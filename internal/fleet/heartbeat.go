package fleet

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/tlsutil"
	"github.com/spud/spudshell/internal/transport"
)

const (
	HeartbeatInterval = 30 * time.Second
	// SuspectAfter is three missed heartbeats.
	SuspectAfter = 3 * HeartbeatInterval
	// OfflineAfter is the default offline rule duration.
	OfflineAfter = 10 * time.Minute
	PeerAPIMin   = 1
	PeerAPIMax   = 1
)

// Heartbeat is exchanged both ways over /peer/v1/heartbeat.
type Heartbeat struct {
	From         string            `json:"from"`
	Name         string            `json:"name"`
	AgentVersion string            `json:"agentVersion"`
	PeerAPIMin   int               `json:"peerApiMin"`
	PeerAPIMax   int               `json:"peerApiMax"`
	SentAt       int64             `json:"sentAt"`
	Summary      json.RawMessage   `json:"summary,omitempty"`
	Digest       map[string]uint64 `json:"digest"`
	Observed     map[string]int64  `json:"observed"`
}

// PeerState is what this device knows about another one.
type PeerState struct {
	DeviceID    string
	LastSeen    int64
	LastAttempt int64
	LastError   string
	WatchSince  int64 // when this device last began probing the peer after a gap of its own
	Path        string
	Heartbeat   Heartbeat
}

// Reachability is the fleet-visible state of a peer from this hub.
type Reachability string

const (
	Online      Reachability = "online"
	Stale       Reachability = "stale"
	Offline     Reachability = "offline"
	Unreachable Reachability = "unreachable" // alive per other peers, not reachable from here
	Self        Reachability = "self"
)

func (f *Fleet) State(ctx context.Context, id string) PeerState {
	st := PeerState{DeviceID: id, Path: "unknown"}
	var hb string
	err := f.DB.QueryRowContext(ctx, `SELECT last_seen,last_attempt,last_error,watch_since,path,heartbeat FROM peer_state WHERE device_id=?`, id).Scan(&st.LastSeen, &st.LastAttempt, &st.LastError, &st.WatchSince, &st.Path, &hb)
	if err == nil {
		_ = json.Unmarshal([]byte(hb), &st.Heartbeat)
	}
	return st
}

// Reach classifies a peer. othersSaw reports whether some other peer's
// heartbeat saw it recently.
func (f *Fleet) Reach(ctx context.Context, id string) Reachability {
	if id == f.Self.ID {
		return Self
	}
	st := f.State(ctx, id)
	age := f.Now().Sub(time.Unix(st.LastSeen, 0))
	if st.LastSeen > 0 && age <= SuspectAfter {
		return Online
	}
	if f.othersSaw(ctx, id) {
		return Unreachable
	}
	if st.LastSeen > 0 && age <= OfflineAfter {
		return Stale
	}
	if st.LastSeen == 0 && st.LastAttempt == 0 {
		return Stale // never probed yet
	}
	return Offline
}

func (f *Fleet) othersSaw(ctx context.Context, id string) bool {
	for _, p := range f.Others(ctx) {
		if p.ID == id {
			continue
		}
		st := f.State(ctx, p.ID)
		if seen, ok := st.Heartbeat.Observed[id]; ok && f.Now().Unix()-seen <= int64(SuspectAfter/time.Second) && f.Now().Sub(time.Unix(st.LastSeen, 0)) <= SuspectAfter {
			return true
		}
	}
	return false
}

// SummaryFunc supplies this device's heartbeat summary (opt-in gated).
type SummaryFunc func(ctx context.Context) json.RawMessage

func (f *Fleet) outgoing(ctx context.Context, version string, summary SummaryFunc) Heartbeat {
	hb := Heartbeat{From: f.Self.ID, Name: f.Self.DisplayName, AgentVersion: version, PeerAPIMin: PeerAPIMin, PeerAPIMax: PeerAPIMax,
		SentAt: f.Now().Unix(), Digest: f.Recs.Digest(ctx), Observed: map[string]int64{}}
	if summary != nil {
		hb.Summary = summary(ctx)
	}
	rows, err := f.DB.QueryContext(ctx, `SELECT device_id,last_seen FROM peer_state WHERE last_seen>0`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id string
			var ts int64
			if rows.Scan(&id, &ts) == nil {
				hb.Observed[id] = ts
			}
		}
	}
	return hb
}

// Heartbeater runs the 30-second exchange with every peer.
type Heartbeater struct {
	F       *Fleet
	Version string
	Summary SummaryFunc
	Timeout time.Duration
	mu      sync.Mutex
}

// HandleHeartbeat is the /peer/v1/heartbeat handler. peerID comes from the
// pinned client key, never from the body.
func (h *Heartbeater) HandleHeartbeat(w http.ResponseWriter, r *http.Request, peerID string) {
	var in Heartbeat
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil || in.From != peerID {
		jsonErr(w, 400, "bad heartbeat")
		return
	}
	h.F.storeHeartbeat(r.Context(), in, "unknown", "")
	writeJSON(w, 200, h.F.outgoing(r.Context(), h.Version, h.Summary))
}

func (f *Fleet) storeHeartbeat(ctx context.Context, in Heartbeat, path, errMsg string) {
	b, _ := json.Marshal(in)
	now := f.Now().Unix()
	_, _ = f.DB.ExecContext(ctx, `INSERT INTO peer_state(device_id,last_seen,last_attempt,last_error,path,heartbeat) VALUES(?,?,?,?,?,?)
		ON CONFLICT(device_id) DO UPDATE SET last_seen=excluded.last_seen,last_attempt=excluded.last_attempt,last_error='',path=CASE WHEN excluded.path='unknown' THEN peer_state.path ELSE excluded.path END,heartbeat=excluded.heartbeat`,
		in.From, now, now, errMsg, path, string(b))
	// Close an open outage.
	_, _ = f.DB.ExecContext(ctx, `UPDATE peer_outages SET to_ts=? WHERE device_id=? AND to_ts=0`, now, in.From)
}

// Client returns an HTTP client for one peer: dials through the transport and
// pins the peer's device key.
func (f *Fleet) Client(p PeerRecord, timeout time.Duration) (*http.Client, error) {
	cert, err := tlsutil.DeviceCertificate(f.Self)
	if err != nil {
		return nil, err
	}
	cfg := tlsutil.ClientConfig(cert, p.PublicKey, nil)
	tp := &http.Transport{
		TLSClientConfig: cfg,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return f.Tr.DialContext(ctx, p.TransportPeer())
		},
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	return &http.Client{Transport: tp, Timeout: timeout}, nil
}

var ErrPeerUnreachable = errors.New("peer unreachable from this hub")

// Probe performs one heartbeat exchange and record sync with a peer.
func (h *Heartbeater) Probe(ctx context.Context, p PeerRecord) error {
	f := h.F
	timeout := h.Timeout
	if timeout == 0 {
		timeout = 8 * time.Second
	}
	now := f.Now().Unix()
	cl, err := f.Client(p, timeout)
	if err != nil {
		return err
	}
	defer cl.CloseIdleConnections()
	var in Heartbeat
	err = peerCall(ctx, cl, p, "POST", "/peer/v1/heartbeat", f.outgoing(ctx, h.Version, h.Summary), &in)
	if err != nil {
		f.recordFailure(ctx, p.ID, now, err)
		return err
	}
	if in.From != p.ID {
		err = errors.New("peer identity mismatch")
		f.recordFailure(ctx, p.ID, now, err)
		return err
	}
	f.storeHeartbeat(ctx, in, string(f.Tr.Path(ctx, p.TransportPeer())), "")
	h.syncRecords(ctx, cl, p, in)
	return nil
}

func (f *Fleet) recordFailure(ctx context.Context, id string, now int64, err error) {
	prev := f.State(ctx, id)
	// A gap in our own attempts means this device was asleep or stopped: it
	// was not watching the peer then, so any outage starts no earlier than now.
	watchSince := `peer_state.watch_since`
	if prev.LastAttempt == 0 || time.Duration(now-prev.LastAttempt)*time.Second > SuspectAfter {
		watchSince = `excluded.watch_since`
	}
	_, _ = f.DB.ExecContext(ctx, `INSERT INTO peer_state(device_id,last_attempt,last_error,watch_since) VALUES(?,?,?,?)
		ON CONFLICT(device_id) DO UPDATE SET last_attempt=excluded.last_attempt,last_error=excluded.last_error,watch_since=`+watchSince, id, now, err.Error(), now)
	st := f.State(ctx, id)
	from := max(st.LastSeen, st.WatchSince)
	if st.LastSeen > 0 && time.Duration(now-from)*time.Second > SuspectAfter {
		_, _ = f.DB.ExecContext(ctx, `INSERT OR IGNORE INTO peer_outages(device_id,from_ts,to_ts) SELECT ?,?,0 WHERE NOT EXISTS (SELECT 1 FROM peer_outages WHERE device_id=? AND to_ts=0)`, id, from, id)
	}
}

func peerCall(ctx context.Context, cl *http.Client, p PeerRecord, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, "https://"+peerHost(p)+path, body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPeerUnreachable, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("peer answered %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func peerHost(p PeerRecord) string {
	if len(p.Endpoints) > 0 {
		return p.Endpoints[0].Address
	}
	return "unknown.invalid"
}

// syncRecords pushes records the peer lacks and pulls newer ones.
func (h *Heartbeater) syncRecords(ctx context.Context, cl *http.Client, p PeerRecord, in Heartbeat) {
	mine := h.F.Recs.Digest(ctx)
	var push []string
	var pull []string
	for k, v := range mine {
		if tv, ok := in.Digest[k]; !ok || tv < v {
			push = append(push, k)
		}
	}
	for k, v := range in.Digest {
		if mv, ok := mine[k]; !ok || mv < v {
			pull = append(pull, k)
		}
	}
	if len(push) > 0 {
		all, _ := h.F.Recs.All(ctx)
		var send []records.Record
		set := map[string]bool{}
		for _, k := range push {
			set[k] = true
		}
		for _, r := range all {
			if set[r.Kind+"/"+r.Key] {
				send = append(send, r)
			}
		}
		_ = peerCall(ctx, cl, p, "POST", "/peer/v1/records", map[string]any{"records": send}, nil)
	}
	if len(pull) > 0 {
		var out struct {
			Records []records.Record `json:"records"`
		}
		if peerCall(ctx, cl, p, "POST", "/peer/v1/records/pull", map[string]any{"keys": pull}, &out) == nil {
			h.F.ApplyBatch(ctx, out.Records, p.ID)
		}
	}
}

// ApplyBatch applies records received from a peer. Peer records first, so
// signatures from newly introduced devices verify.
func (f *Fleet) ApplyBatch(ctx context.Context, rs []records.Record, fromID string) {
	for pass := 0; pass < 2; pass++ {
		for _, r := range rs {
			if (pass == 0) != (r.Kind == records.KindPeer) {
				continue
			}
			if _, err := f.Recs.Apply(ctx, r, false); err != nil {
				f.Audit.Write(ctx, "system", fromID, "fleet.record.rejected", r.Kind+"/"+r.Key, "refused", err.Error())
			}
		}
	}
}

// Run sends heartbeats until ctx ends.
func (h *Heartbeater) Run(ctx context.Context) {
	tick := time.NewTicker(HeartbeatInterval)
	defer tick.Stop()
	h.Once(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.Once(ctx)
		}
	}
}

// Once probes every peer in parallel.
func (h *Heartbeater) Once(ctx context.Context) {
	var wg sync.WaitGroup
	for _, p := range h.F.Others(ctx) {
		wg.Add(1)
		go func(p PeerRecord) {
			defer wg.Done()
			_ = h.Probe(ctx, p)
		}(p)
	}
	wg.Wait()
}

// Outages returns outage periods this device observed for a peer.
func (f *Fleet) Outages(ctx context.Context, id string, since int64) []map[string]int64 {
	out := []map[string]int64{}
	rows, err := f.DB.QueryContext(ctx, `SELECT from_ts,to_ts FROM peer_outages WHERE device_id=? AND (to_ts=0 OR to_ts>=?) ORDER BY from_ts`, id, since)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a, b int64
		if rows.Scan(&a, &b) == nil {
			out = append(out, map[string]int64{"from": a, "to": b})
		}
	}
	return out
}

var _ = tls.VersionTLS13
var _ transport.Path
