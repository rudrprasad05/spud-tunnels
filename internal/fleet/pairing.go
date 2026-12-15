package fleet

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/tlsutil"
	"github.com/spud/spudshell/internal/transport"
)

// Pairing codes: 8 groups of 2 characters from a 32-symbol alphabet. The first
// group is a public identifier (so failed attempts are counted against the
// right code); the other seven carry 70 bits of entropy. A code is single
// use, valid 15 minutes, and burned after 5 failed proofs. The code itself is
// never sent: the proof is an HMAC bound to both device keys, so a man in the
// middle that terminates TLS cannot answer it.
const (
	CodeLifetime = 15 * time.Minute
	MaxFailures  = 5
	alphabet     = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

func randGroup() string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return string([]byte{alphabet[int(b[0])%32], alphabet[int(b[1])%32]})
}

// NormaliseCode upper-cases and strips separators.
func NormaliseCode(c string) string {
	c = strings.ToUpper(c)
	var sb strings.Builder
	for _, r := range c {
		if strings.ContainsRune(alphabet, r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func FormatCode(norm string) string {
	var parts []string
	for i := 0; i+2 <= len(norm); i += 2 {
		parts = append(parts, norm[i:i+2])
	}
	return strings.Join(parts, "-")
}

type PairCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

// CreateCode issues a new pairing code on this device.
func (f *Fleet) CreateCode(ctx context.Context, actor string) (PairCode, error) {
	groups := make([]string, 8)
	for i := range groups {
		groups[i] = randGroup()
	}
	norm := strings.Join(groups, "")
	exp := f.Now().Add(CodeLifetime).Unix()
	_, _ = f.DB.ExecContext(ctx, `DELETE FROM pair_codes WHERE expires_at < ? OR used=1`, f.Now().Unix())
	if _, err := f.DB.ExecContext(ctx, `INSERT INTO pair_codes(id,code,expires_at) VALUES(?,?,?)`, groups[0], norm, exp); err != nil {
		return PairCode{}, err
	}
	f.Audit.Write(ctx, actor, "", "pair.code", groups[0], "ok", "")
	return PairCode{Code: FormatCode(norm), ExpiresAt: exp}, nil
}

func proof(code, role string, nonceFirst, nonceSecond, pubA, pubB string) string {
	m := hmac.New(sha256.New, []byte(code))
	fmt.Fprintf(m, "spudshell-pair-v1\x00%s\x00%s\x00%s\x00%s\x00%s", role, nonceFirst, nonceSecond, pubA, pubB)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

type pairSession struct {
	codeID, nonceA, nonceB, pubB, name, deviceID string
	expires                                      time.Time
}

var (
	pairMu       sync.Mutex
	pairSessions = map[string]*pairSession{}
)

type beginReq struct {
	CodeID    string `json:"codeId"`
	DeviceID  string `json:"deviceId"`
	Name      string `json:"name"`
	PublicKey string `json:"publicKey"`
	NonceB    string `json:"nonceB"`
}
type beginResp struct {
	NonceA    string `json:"nonceA"`
	PublicKey string `json:"publicKey"`
	Name      string `json:"name"`
}
type finishReq struct {
	NonceA    string               `json:"nonceA"`
	Proof     string               `json:"proof"`
	Endpoints []transport.Endpoint `json:"endpoints"`
}
type finishResp struct {
	Proof   string           `json:"proof"`
	Records []records.Record `json:"records"`
	Peer    PeerRecord       `json:"peer"`
}

func clientKey(r *http.Request) (string, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", false
	}
	return tlsutil.PublicKeyOf(r.TLS.PeerCertificates[0])
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (f *Fleet) loadCode(ctx context.Context, id string) (code string, failed int, ok bool) {
	var exp int64
	var used int
	err := f.DB.QueryRowContext(ctx, `SELECT code,expires_at,failed,used FROM pair_codes WHERE id=?`, id).Scan(&code, &exp, &failed, &used)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return "", 0, false
	}
	if used == 1 || exp < f.Now().Unix() || failed >= MaxFailures {
		return "", failed, false
	}
	return code, failed, true
}

// PairBegin handles POST /peer/v1/pair/begin (no client pin yet).
func (f *Fleet) PairBegin(w http.ResponseWriter, r *http.Request) {
	var req beginReq
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req) != nil || req.NonceB == "" || req.CodeID == "" {
		jsonErr(w, 400, "bad request")
		return
	}
	pubB, ok := clientKey(r)
	if !ok || pubB != req.PublicKey {
		jsonErr(w, 400, "device key does not match the TLS certificate")
		return
	}
	if _, _, ok := f.loadCode(r.Context(), strings.ToUpper(req.CodeID)); !ok {
		f.Audit.Write(r.Context(), "unpaired", "", "pair.begin", req.CodeID, "refused", "unknown, expired, used or burned code")
		jsonErr(w, 403, "pairing code is not valid")
		return
	}
	if err := identity.ValidateName(req.Name); err != nil {
		jsonErr(w, 400, err.Error())
		return
	}
	nonceA := randNonce()
	pairMu.Lock()
	pairSessions[nonceA] = &pairSession{codeID: strings.ToUpper(req.CodeID), nonceA: nonceA, nonceB: req.NonceB, pubB: pubB, name: req.Name, deviceID: req.DeviceID, expires: f.Now().Add(2 * time.Minute)}
	for k, s := range pairSessions {
		if s.expires.Before(f.Now()) {
			delete(pairSessions, k)
		}
	}
	pairMu.Unlock()
	writeJSON(w, 200, beginResp{NonceA: nonceA, PublicKey: f.Self.PublicKey, Name: f.Self.DisplayName})
}

func randNonce() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// PairFinish handles POST /peer/v1/pair/finish.
func (f *Fleet) PairFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req finishReq
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req) != nil {
		jsonErr(w, 400, "bad request")
		return
	}
	pairMu.Lock()
	s := pairSessions[req.NonceA]
	delete(pairSessions, req.NonceA) // one proof attempt per begin
	pairMu.Unlock()
	pubB, ok := clientKey(r)
	if s == nil || s.expires.Before(f.Now()) || !ok || pubB != s.pubB {
		jsonErr(w, 403, "pairing session expired")
		return
	}
	code, _, ok := f.loadCode(ctx, s.codeID)
	if !ok {
		jsonErr(w, 403, "pairing code is not valid")
		return
	}
	want := proof(code, "B", s.nonceA, s.nonceB, f.Self.PublicKey, s.pubB)
	if !hmac.Equal([]byte(want), []byte(req.Proof)) {
		_, _ = f.DB.ExecContext(ctx, `UPDATE pair_codes SET failed=failed+1 WHERE id=?`, s.codeID)
		f.Audit.Write(ctx, "unpaired", "", "pair.finish", s.codeID, "refused", "wrong proof")
		jsonErr(w, 403, "pairing proof was not accepted")
		return
	}
	// Single use: only the request that flips used=1 may continue.
	res, err := f.DB.ExecContext(ctx, `UPDATE pair_codes SET used=1 WHERE id=? AND used=0`, s.codeID)
	if err != nil {
		jsonErr(w, 500, "internal error")
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		jsonErr(w, 403, "pairing code was already used")
		return
	}
	if err := validEndpoints(req.Endpoints); err != nil {
		jsonErr(w, 400, err.Error())
		return
	}
	peer := PeerRecord{ID: s.deviceID, Name: s.name, PublicKey: s.pubB, Endpoints: req.Endpoints, PairedAt: f.Now().Unix()}
	if err := f.Put(ctx, peer); err != nil {
		jsonErr(w, 500, "internal error")
		return
	}
	f.Audit.Write(ctx, "owner", "", "pair.complete", peer.ID, "ok", peer.Name+" "+identity.Fingerprint(peer.PublicKey))
	all, _ := f.Recs.All(ctx)
	writeJSON(w, 200, finishResp{Proof: proof(code, "A", s.nonceB, s.nonceA, s.pubB, f.Self.PublicKey), Records: all, Peer: peer})
}

// JoinResult is returned to the CLI.
type JoinResult struct {
	HubName        string
	HubFingerprint string
	OwnFingerprint string
	HubID          string
}

// Join pairs this device with the device at addr using a code the owner got
// from that device. It runs before this device's agent is configured, and
// stores the received fleet state in this device's database.
func (f *Fleet) Join(ctx context.Context, addr, code string, ownEndpoints []transport.Endpoint, dialer *net.Dialer) (JoinResult, error) {
	norm := NormaliseCode(code)
	if len(norm) != 16 {
		return JoinResult{}, errors.New("a pairing code has 8 groups of 2 characters")
	}
	cert, err := tlsutil.DeviceCertificate(f.Self)
	if err != nil {
		return JoinResult{}, err
	}
	var pubA string
	cfg := tlsutil.ClientConfig(cert, "", func(p string) { pubA = p })
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		TLSClientConfig:   cfg,
		DialContext:       func(c context.Context, n, a string) (net.Conn, error) { return dialer.DialContext(c, n, addr) },
		DisableKeepAlives: false,
	}}
	defer cl.CloseIdleConnections()
	base := "https://" + addr
	nonceB := randNonce()
	var br beginResp
	if err := postJSON(ctx, cl, base+"/peer/v1/pair/begin", beginReq{CodeID: norm[:2], DeviceID: f.Self.ID, Name: f.Self.DisplayName, PublicKey: f.Self.PublicKey, NonceB: nonceB}, &br); err != nil {
		return JoinResult{}, err
	}
	if pubA == "" || pubA != br.PublicKey {
		return JoinResult{}, errors.New("the hub's key does not match its TLS certificate")
	}
	var fr finishResp
	if err := postJSON(ctx, cl, base+"/peer/v1/pair/finish", finishReq{NonceA: br.NonceA, Proof: proof(norm, "B", br.NonceA, nonceB, pubA, f.Self.PublicKey), Endpoints: ownEndpoints}, &fr); err != nil {
		return JoinResult{}, err
	}
	// The hub must prove it knows the code too, bound to the keys we saw.
	if !hmac.Equal([]byte(proof(norm, "A", nonceB, br.NonceA, f.Self.PublicKey, pubA)), []byte(fr.Proof)) {
		return JoinResult{}, errors.New("the hub did not prove knowledge of the pairing code; aborting (possible interception)")
	}
	// Bootstrap trust: the code-authenticated hub's own record, then the rest.
	for _, rec := range fr.Records {
		if rec.Kind == records.KindPeer {
			if _, err := f.Recs.Apply(ctx, rec, true); err != nil {
				return JoinResult{}, err
			}
		}
	}
	for _, rec := range fr.Records {
		if rec.Kind != records.KindPeer {
			if _, err := f.Recs.Apply(ctx, rec, true); err != nil {
				return JoinResult{}, err
			}
		}
	}
	f.Audit.Write(ctx, "owner", "", "pair.join", br.PublicKey, "ok", br.Name)
	return JoinResult{HubName: br.Name, HubFingerprint: identity.Fingerprint(pubA), OwnFingerprint: identity.Fingerprint(f.Self.PublicKey), HubID: fr.Peer.ID}, nil
}

func postJSON(ctx context.Context, cl *http.Client, url string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("bad hub address: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the hub: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return errors.New(e.Error)
	}
	return json.Unmarshal(body, out)
}

var _ = x509.ParseCertificate
var _ tls.Config
