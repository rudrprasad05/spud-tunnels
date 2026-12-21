package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/tlsutil"
)

// Phone clients (see internal/fleet/clients.go). A phone authenticates every
// request with its keystore-held client certificate. Its record expires after
// fleet.ClientLifetime; renewing needs the owner's password and TOTP code but
// no new pairing code, because the key never left the phone.

// clientHeader must accompany every phone request. Phone auth is a client
// certificate, which a browser could present on its own; requiring a custom
// header keeps cross-site requests from riding on it.
const clientHeader = "X-Spudshell-Client"

func phoneKey(r *http.Request) (string, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", false
	}
	return tlsutil.ClientKeyID(r.TLS.PeerCertificates[0])
}

// phoneAuth is the reason a phone request can't be authenticated.
type phoneAuth struct {
	code    int
	msg     string
	renew   bool // the phone must sign in again with password and TOTP
	revoked bool
}

// clientFrom authenticates a phone request. ok is false with no reason when
// the request isn't from a phone at all.
func (s *Server) clientFrom(r *http.Request) (fleet.ClientRecord, *phoneAuth, bool) {
	if r.Header.Get(clientHeader) == "" {
		return fleet.ClientRecord{}, nil, false
	}
	key, ok := phoneKey(r)
	if !ok {
		return fleet.ClientRecord{}, &phoneAuth{code: 401, msg: "a phone certificate is required"}, false
	}
	c, err := s.Fleet.ClientByKey(r.Context(), key)
	if errors.Is(err, fleet.ErrClientRevoked) {
		return c, &phoneAuth{code: 403, msg: "This phone was removed from the fleet. Pair it again.", revoked: true}, false
	}
	if err != nil {
		return c, &phoneAuth{code: 403, msg: "This phone is not paired with the fleet.", revoked: true}, false
	}
	if s.now().Unix() >= c.ExpiresAt {
		return c, &phoneAuth{code: 401, msg: "Your sign-in on this phone expired. Enter your password and code.", renew: true}, false
	}
	creds, err := s.Creds.Get(r.Context())
	if err != nil || c.Epoch < creds.Epoch {
		return c, &phoneAuth{code: 401, msg: "Your password changed. Sign in again on this phone.", renew: true}, false
	}
	// Last-seen is local only: replicating it would rewrite a fleet record on
	// every request.
	seenKey := "client.seen." + c.ID
	if v, ok := s.DB.KVGet(r.Context(), seenKey); !ok || v < strconv.FormatInt(s.now().Unix()-60, 10) {
		_ = s.DB.KVSet(r.Context(), seenKey, strconv.FormatInt(s.now().Unix(), 10))
	}
	return c, nil, true
}

// spreadClients runs a heartbeat round now, so other agents learn of a new,
// renewed or removed phone in a second rather than at the next 30-second
// heartbeat. A removal must take effect fleet-wide quickly.
func (s *Server) spreadClients() {
	if s.Heartbeat != nil {
		go s.Heartbeat.Once(context.Background())
	}
}

func writePhoneAuth(w http.ResponseWriter, a *phoneAuth) {
	writeJSON(w, a.code, map[string]any{"error": a.msg, "renew": a.renew, "revoked": a.revoked})
}

type clientBeginReq struct {
	CodeID string `json:"codeId"`
	Name   string `json:"name"`
	NonceB string `json:"nonceB"`
}

func (s *Server) clientPairBegin(w http.ResponseWriter, r *http.Request) {
	var req clientBeginReq
	if err := decode(r, &req); err != nil || req.CodeID == "" || req.NonceB == "" {
		writeError(w, 400, "bad request")
		return
	}
	key, ok := phoneKey(r)
	if !ok {
		writeError(w, 400, "a phone certificate (ECDSA P-256) is required")
		return
	}
	nonceA, err := s.Fleet.ClientPairBegin(r.Context(), req.CodeID, req.Name, key, req.NonceB)
	if err != nil {
		writeError(w, 403, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"nonceA": nonceA, "hubId": s.Self.ID, "hubName": s.Self.DisplayName, "hubKey": s.Self.PublicKey, "keyId": key})
}

type clientFinishReq struct {
	NonceA   string `json:"nonceA"`
	Proof    string `json:"proof"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// verifyOwner checks the owner's password and TOTP code under the login rate
// limit.
func (s *Server) verifyOwner(r *http.Request, password, code string) *phoneAuth {
	ctx := r.Context()
	src := clientSource(r)
	if wait := s.Limiter.Check(ctx, src); wait > 0 {
		secs := max(1, int(wait.Round(time.Second).Seconds()))
		s.Audit.Write(ctx, "unknown", "", "auth.phone", src, "rate-limited", "")
		return &phoneAuth{code: 429, msg: "too many attempts; try again in " + strconv.Itoa(secs) + " seconds"}
	}
	if _, err := s.Creds.Verify(ctx, password, code); err != nil {
		s.Limiter.Record(ctx, src, false)
		s.Audit.Write(ctx, "unknown", "", "auth.phone", src, "failed", "")
		return &phoneAuth{code: 401, msg: "that password or code is not right"}
	}
	s.Limiter.Record(ctx, src, true)
	return nil
}

func (s *Server) clientPairFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req clientFinishReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, "bad request")
		return
	}
	key, ok := phoneKey(r)
	if !ok {
		writeError(w, 400, "a phone certificate (ECDSA P-256) is required")
		return
	}
	if !s.Creds.Initialised(ctx) {
		writeError(w, 409, "this fleet has no owner yet; run `spudshell init` on a device")
		return
	}
	creds, _ := s.Creds.Get(ctx)
	var denied *phoneAuth
	c, hubProof, err := s.Fleet.ClientPairFinish(ctx, req.NonceA, key, req.Proof, creds.Epoch, func() error {
		if denied = s.verifyOwner(r, req.Password, req.Code); denied != nil {
			return errors.New(denied.msg)
		}
		return nil
	})
	if denied != nil {
		writePhoneAuth(w, denied)
		return
	}
	if err != nil {
		writeError(w, 403, err.Error())
		return
	}
	s.spreadClients()
	writeJSON(w, 200, map[string]any{"proof": hubProof, "client": c})
}

type clientRenewReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// clientRenew signs a paired phone in again: expired or behind a password
// change, but not removed.
func (s *Server) clientRenew(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req clientRenewReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, "bad request")
		return
	}
	key, ok := phoneKey(r)
	if !ok {
		writeError(w, 401, "a phone certificate is required")
		return
	}
	c, err := s.Fleet.ClientByKey(ctx, key)
	if err != nil {
		writePhoneAuth(w, &phoneAuth{code: 403, msg: "This phone is not paired with the fleet. Pair it again.", revoked: true})
		return
	}
	if denied := s.verifyOwner(r, req.Password, req.Code); denied != nil {
		writePhoneAuth(w, denied)
		return
	}
	creds, _ := s.Creds.Get(ctx)
	c.ExpiresAt, c.Epoch = s.now().Add(fleet.ClientLifetime).Unix(), creds.Epoch
	if err := s.Fleet.PutClient(ctx, c); err != nil {
		writeError(w, 500, "could not renew this phone")
		return
	}
	s.Audit.Write(ctx, "owner", "", "client.renew", c.ID, "ok", c.Name)
	s.spreadClients()
	writeJSON(w, 200, map[string]any{"client": c})
}

// clientMe tells a phone who it is and when its sign-in expires.
func (s *Server) clientMe(w http.ResponseWriter, r *http.Request) {
	c, denied, ok := s.clientFrom(r)
	if !ok {
		if denied == nil {
			denied = &phoneAuth{code: 401, msg: "not a phone request"}
		}
		writePhoneAuth(w, denied)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c, "hubId": s.Self.ID, "hubName": s.Self.DisplayName})
}

type clientEntry struct {
	fleet.ClientRecord
	// LastSeenHere is when the phone last called this device.
	LastSeenHere int64 `json:"lastSeenHere,omitempty"`
	Expired      bool  `json:"expired"`
}

func (s *Server) listClients(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Fleet.Clients(r.Context())
	if err != nil {
		writeError(w, 500, "could not read paired phones")
		return
	}
	out := make([]clientEntry, 0, len(cs))
	for _, c := range cs {
		e := clientEntry{ClientRecord: c, Expired: s.now().Unix() >= c.ExpiresAt}
		if v, ok := s.DB.KVGet(r.Context(), "client.seen."+c.ID); ok {
			e.LastSeenHere, _ = strconv.ParseInt(v, 10, 64)
		}
		out = append(out, e)
	}
	writeJSON(w, 200, out)
}

func (s *Server) removeClient(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := s.Fleet.Phone(ctx, r.PathValue("cid"))
	if err != nil || c.Removed {
		writeError(w, 404, "unknown phone")
		return
	}
	c.Removed = true
	if err := s.Fleet.PutClient(ctx, c); err != nil {
		writeError(w, 500, "could not remove the phone")
		return
	}
	s.auditReq(r, "client.remove", c.Name, "ok", c.ID)
	s.spreadClients()
	writeJSON(w, 200, map[string]bool{"ok": true})
}
