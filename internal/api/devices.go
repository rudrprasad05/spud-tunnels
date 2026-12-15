package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/auth"
	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/transport"
)

// Device is one entry in the fleet list. It always says how the hub reaches
// the device: online, stale, offline, or unreachable from this hub (UI-007/008).
type Device struct {
	Summary
	Reachability string               `json:"reachability"`
	Path         string               `json:"path"`
	IsHub        bool                 `json:"isHub"`
	LastSeenAt   int64                `json:"lastSeenAt,omitempty"`
	LastError    string               `json:"lastError,omitempty"`
	Endpoints    []transport.Endpoint `json:"endpoints"`
	VersionSkew  bool                 `json:"versionSkew"`
	SkewNote     string               `json:"skewNote,omitempty"`
	Fingerprint  string               `json:"fingerprint"`
	PairedAt     int64                `json:"pairedAt"`
	Icon         string               `json:"icon,omitempty"`
	// WoL is true when the device is armed for Wake-on-LAN.
	WoL bool `json:"wol,omitempty"`
}

func (s *Server) deviceEntry(ctx context.Context, p fleet.PeerRecord) Device {
	d := Device{Endpoints: p.Endpoints, PairedAt: p.PairedAt, IsHub: p.ID == s.Self.ID, Path: "unknown", Icon: p.Icon, WoL: p.WoL != ""}
	if p.Endpoints == nil {
		d.Endpoints = []transport.Endpoint{}
	}
	d.Fingerprint = fingerprintOf(p.PublicKey)
	if p.ID == s.Self.ID {
		d.Summary = s.buildSummary(ctx)
		d.Reachability = "online"
		d.LastSeenAt = s.now().Unix()
		d.Path = "self"
		return d
	}
	st := s.Fleet.State(ctx, p.ID)
	if len(st.Heartbeat.Summary) > 0 {
		_ = json.Unmarshal(st.Heartbeat.Summary, &d.Summary)
	}
	d.ID, d.Name = p.ID, p.Name
	if d.Optins == nil {
		d.Optins = map[string]bool{}
	}
	if d.Collectors == nil {
		d.Collectors = map[string]string{}
	}
	d.Reachability = string(s.Fleet.Reach(ctx, p.ID))
	d.Path, d.LastSeenAt, d.LastError = st.Path, st.LastSeen, st.LastError
	if st.Heartbeat.PeerAPIMax != 0 && st.Heartbeat.PeerAPIMax < fleet.PeerAPIMax {
		d.VersionSkew, d.SkewNote = true, "This device runs an older Spudshell, so some features are unavailable."
	}
	if st.Heartbeat.PeerAPIMin > fleet.PeerAPIMax {
		d.VersionSkew, d.SkewNote = true, "This device runs a newer Spudshell. Update this hub to use all of its features."
	}
	return d
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	peers, err := s.Fleet.Peers(ctx)
	if err != nil {
		writeError(w, 500, "could not read the fleet")
		return
	}
	out := make([]Device, 0, len(peers))
	for _, p := range peers {
		out = append(out, s.deviceEntry(ctx, p))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsHub != out[j].IsHub {
			return out[i].IsHub
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	writeJSON(w, 200, map[string]any{"devices": out, "hubId": s.Self.ID, "generatedAt": s.now().Unix()})
}

func (s *Server) createPairingCode(w http.ResponseWriter, r *http.Request) {
	code, err := s.Fleet.CreateCode(r.Context(), "owner")
	if err != nil {
		writeError(w, 500, "could not create a pairing code")
		return
	}
	var addrs []string
	if sum := s.buildSummary(r.Context()); sum.Transport != nil {
		for _, a := range sum.Transport.Addresses {
			addrs = append(addrs, a+":7443")
		}
		if sum.Transport.DNSName != "" {
			addrs = append([]string{sum.Transport.DNSName + ":7443"}, addrs...)
		}
	}
	writeJSON(w, 200, map[string]any{"code": code.Code, "expiresAt": code.ExpiresAt, "joinAddresses": addrs, "fingerprint": fingerprintOf(s.Self.PublicKey)})
}

type patchReq struct {
	Name      *string               `json:"name"`
	Endpoints *[]transport.Endpoint `json:"endpoints"`
	Icon      *string               `json:"icon"`
}

// patchDevice renames a device, sets its icon or edits its typed endpoints (fleet records).
func (s *Server) patchDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req patchReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if req.Name != nil {
		if err := s.Fleet.Rename(r.Context(), id, *req.Name, "owner"); err != nil {
			writeError(w, statusFor(err), err.Error())
			return
		}
	}
	if req.Endpoints != nil {
		if err := s.Fleet.SetEndpoints(r.Context(), id, *req.Endpoints, "owner"); err != nil {
			writeError(w, statusFor(err), err.Error())
			return
		}
	}
	if req.Icon != nil {
		if err := s.Fleet.SetIcon(r.Context(), id, *req.Icon, "owner"); err != nil {
			writeError(w, statusFor(err), err.Error())
			return
		}
	}
	p, err := s.Fleet.Peer(r.Context(), id)
	if err != nil {
		writeError(w, 404, "unknown device")
		return
	}
	s.pushRecords(r.Context())
	writeJSON(w, 200, s.deviceEntry(r.Context(), p))
}

func statusFor(err error) int {
	if errors.Is(err, fleet.ErrUnknownDevice) {
		return 404
	}
	return 400
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Fleet.Remove(r.Context(), id, "owner"); err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	s.pushRecords(r.Context())
	writeJSON(w, 200, map[string]bool{"removed": true})
}

// pushRecords nudges peers right after a fleet change instead of waiting for
// the next heartbeat.
func (s *Server) pushRecords(ctx context.Context) {
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		s.Heartbeat.Once(c)
	}()
}

// ---- proxy -----------------------------------------------------------------------------

// proxy forwards a browser device request to a peer over /peer/v1 with a signed
// owner assertion. The target runs the same handlers.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	p, err := s.Fleet.Peer(ctx, id)
	if err != nil || p.Removed {
		writeError(w, 404, "unknown device")
		return
	}
	reach := s.Fleet.Reach(ctx, id)
	cl, err := s.Fleet.Client(p, 20*time.Second)
	if err != nil {
		writeError(w, 500, "internal error")
		return
	}
	defer cl.CloseIdleConnections()
	pr := principalOf(r)
	tok, err := auth.SignAssertion(s.Self, pr.Session, pr.Epoch, s.now())
	if err != nil {
		writeError(w, 500, "internal error")
		return
	}
	target := "https://" + peerAddr(p) + "/peer/v1/devices/" + id + strings.TrimPrefix(r.URL.Path, "/api/v1/devices/"+id)
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Body != nil && r.Method != "GET" {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, r.Method, target, body)
	req.Header.Set("X-Spudshell-Assertion", tok)
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	resp, err := cl.Do(req)
	if err != nil {
		state := string(reach)
		msg := "This device can't be reached from this hub right now."
		if reach == fleet.Offline {
			msg = "This device is offline."
		}
		if reach == fleet.Unreachable {
			msg = "Other devices can see this one, but this hub can't reach it."
		}
		writeJSON(w, 502, map[string]any{"error": msg, "reachability": state, "unreachable": true})
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Disposition", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 64<<20))
}

func peerAddr(p fleet.PeerRecord) string {
	if len(p.Endpoints) > 0 {
		return p.Endpoints[0].Address
	}
	return "unknown.invalid"
}

// ---- peer endpoints ---------------------------------------------------------------------

func (s *Server) peerRecords(w http.ResponseWriter, r *http.Request, from fleet.PeerRecord) {
	var in struct {
		Records []records.Record `json:"records"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in) != nil {
		writeError(w, 400, "bad request")
		return
	}
	s.Fleet.ApplyBatch(r.Context(), in.Records, from.ID)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) peerPull(w http.ResponseWriter, r *http.Request, _ fleet.PeerRecord) {
	var in struct {
		Keys []string `json:"keys"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		writeError(w, 400, "bad request")
		return
	}
	want := map[string]bool{}
	for _, k := range in.Keys {
		want[k] = true
	}
	all, _ := s.Records.All(r.Context())
	out := []records.Record{}
	for _, rec := range all {
		if want[rec.Kind+"/"+rec.Key] {
			out = append(out, rec)
		}
	}
	writeJSON(w, 200, map[string]any{"records": out})
}

func (s *Server) peerOutages(w http.ResponseWriter, r *http.Request, _ fleet.PeerRecord) {
	since := int64(0)
	writeJSON(w, 200, map[string]any{"outages": s.Fleet.Outages(r.Context(), r.URL.Query().Get("device"), since)})
}

// ---- compare (INS-010) ---------------------------------------------------------------------

type compareSeries struct {
	DeviceID string       `json:"deviceId"`
	Name     string       `json:"name"`
	State    string       `json:"state"` // ok | unreachable | disabled | error
	Reason   string       `json:"reason,omitempty"`
	Points   [][4]float64 `json:"points"`
}

// compare fans out to 2–4 devices and returns aligned series for one metric.
func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	ids := strings.Split(r.URL.Query().Get("devices"), ",")
	if len(ids) < 2 || len(ids) > 4 {
		writeError(w, 400, "choose between 2 and 4 devices")
		return
	}
	metric, subject, rng := r.URL.Query().Get("metric"), r.URL.Query().Get("subject"), r.URL.Query().Get("range")
	if metric == "" {
		metric = "cpu.usage"
	}
	if rng == "" {
		rng = "6h"
	}
	if _, ok := rangeDur(rng); !ok {
		writeError(w, 400, "unknown range")
		return
	}
	out := make([]compareSeries, len(ids))
	cur := make([]Device, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		i, id := i, strings.TrimSpace(id)
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := s.Fleet.Peer(r.Context(), id)
			if err != nil {
				out[i] = compareSeries{DeviceID: id, Name: id, State: "error", Reason: "unknown device", Points: [][4]float64{}}
				return
			}
			cur[i] = s.deviceEntry(r.Context(), p)
			cs := compareSeries{DeviceID: id, Name: p.Name, State: "ok", Points: [][4]float64{}}
			path := "/metrics/series?names=" + metric + "&range=" + rng
			if subject != "" {
				path += "&subject=" + subject
			}
			body, status, err := s.deviceGET(r, id, path)
			switch {
			case err != nil:
				cs.State, cs.Reason = "unreachable", "Can't be reached from this hub"
			case status != 200:
				cs.State, cs.Reason = "error", "The device answered "+http.StatusText(status)
			default:
				var res seriesResponse
				if json.Unmarshal(body, &res) == nil {
					if res.Collection.State == "disabled" {
						cs.State, cs.Reason = "disabled", "Metrics are off for this device"
					} else if len(res.Series) > 0 {
						cs.Points = res.Series[0].Points
					}
				}
			}
			out[i] = cs
		}()
	}
	wg.Wait()
	cur2 := make([]map[string]any, 0, len(ids))
	for _, d := range cur {
		if d.ID != "" {
			cur2 = append(cur2, map[string]any{"id": d.ID, "name": d.Name, "reachability": d.Reachability, "cpuUsagePercent": d.CPU, "memoryUsagePercent": d.Memory, "storageUsagePercent": d.Storage, "uptimeSeconds": d.UptimeSecs, "os": d.OS, "architecture": d.Architecture, "agentVersion": d.AgentVersion, "counts": d.Counts})
		}
	}
	writeJSON(w, 200, map[string]any{"metric": metric, "range": rng, "series": out, "current": cur2})
}

// deviceGET performs a read against a device through the same path a browser
// request would take (local handler or proxy), for hub-side aggregation.
func (s *Server) deviceGET(r *http.Request, id, path string) ([]byte, int, error) {
	if id == s.Self.ID {
		rec := newRecorder()
		rr, _ := http.NewRequestWithContext(r.Context(), "GET", "/api/v1/devices/"+id+path, nil)
		rr = rr.WithContext(r.Context())
		s.serveDevice(rec, rr, "/api/v1/devices/"+id)
		return rec.body.Bytes(), rec.code, nil
	}
	p, err := s.Fleet.Peer(r.Context(), id)
	if err != nil {
		return nil, 0, err
	}
	cl, err := s.Fleet.Client(p, 15*time.Second)
	if err != nil {
		return nil, 0, err
	}
	defer cl.CloseIdleConnections()
	pr := principalOf(r)
	tok, _ := auth.SignAssertion(s.Self, pr.Session, pr.Epoch, s.now())
	req, _ := http.NewRequestWithContext(r.Context(), "GET", "https://"+peerAddr(p)+"/peer/v1/devices/"+id+path, nil)
	req.Header.Set("X-Spudshell-Assertion", tok)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return b, resp.StatusCode, nil
}

type recorder struct {
	h    http.Header
	body bytes.Buffer
	code int
}

func newRecorder() *recorder                    { return &recorder{h: http.Header{}, code: 200} }
func (r *recorder) Header() http.Header         { return r.h }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *recorder) WriteHeader(c int)           { r.code = c }

// ---- uptime history (OSS-004) ---------------------------------------------------------------

type Outage struct {
	From     int64  `json:"from"`
	To       int64  `json:"to"` // 0 = ongoing
	Observer string `json:"observer,omitempty"`
}

// uptime merges the device's own boot records with offline periods that this
// hub and every reachable peer observed for it.
func (s *Server) uptime(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.Fleet.Peer(r.Context(), id); err != nil {
		writeError(w, 404, "unknown device")
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "7d"
	}
	d, ok := rangeDur(rng)
	if !ok {
		writeError(w, 400, "unknown range")
		return
	}
	now := s.now()
	from := now.Add(-d).Unix()
	res := map[string]any{"range": rng, "from": from, "to": now.Unix()}
	// Boot records come from the device itself.
	body, status, err := s.deviceGET(r, id, "/uptime/boots?since="+itoa(from))
	boots := []int64{}
	selfReported := false
	if err == nil && status == 200 {
		var b struct {
			Boots []int64 `json:"boots"`
		}
		if json.Unmarshal(body, &b) == nil {
			boots, selfReported = b.Boots, true
		}
	}
	res["boots"], res["bootsAvailable"] = boots, selfReported
	// Outages observed by this hub and its reachable peers.
	var outages []Outage
	for _, o := range s.Fleet.Outages(r.Context(), id, from) {
		outages = append(outages, Outage{From: o["from"], To: o["to"], Observer: s.Self.ID})
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range s.Fleet.Others(r.Context()) {
		if p.ID == id || s.Fleet.Reach(r.Context(), p.ID) != fleet.Online {
			continue
		}
		wg.Add(1)
		go func(p fleet.PeerRecord) {
			defer wg.Done()
			cl, err := s.Fleet.Client(p, 6*time.Second)
			if err != nil {
				return
			}
			defer cl.CloseIdleConnections()
			req, _ := http.NewRequestWithContext(r.Context(), "GET", "https://"+peerAddr(p)+"/peer/v1/outages?device="+id, nil)
			resp, err := cl.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			var o struct {
				Outages []map[string]int64 `json:"outages"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&o) == nil {
				mu.Lock()
				for _, x := range o.Outages {
					outages = append(outages, Outage{From: x["from"], To: x["to"], Observer: p.ID})
				}
				mu.Unlock()
			}
		}(p)
	}
	wg.Wait()
	merged := mergeOutages(outages, from, now.Unix())
	var down int64
	for _, o := range merged {
		down += o.To - o.From
	}
	total := now.Unix() - from
	res["outages"] = merged
	if len(outages) == 0 && !selfReported && id != s.Self.ID {
		res["availabilityPercent"] = nil
	} else {
		res["availabilityPercent"] = 100 * float64(total-down) / float64(total)
	}
	writeJSON(w, 200, res)
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// mergeOutages unions overlapping periods and clips to the window. An ongoing
// outage (To==0) ends at the window end.
func mergeOutages(in []Outage, from, to int64) []Outage {
	var xs []Outage
	for _, o := range in {
		e := o.To
		if e == 0 || e > to {
			e = to
		}
		s := o.From
		if s < from {
			s = from
		}
		if e > s {
			xs = append(xs, Outage{From: s, To: e})
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].From < xs[j].From })
	var out []Outage
	for _, x := range xs {
		if n := len(out); n > 0 && x.From <= out[n-1].To {
			if x.To > out[n-1].To {
				out[n-1].To = x.To
			}
			continue
		}
		out = append(out, x)
	}
	if out == nil {
		out = []Outage{}
	}
	return out
}

func rangeDur(r string) (time.Duration, bool) {
	switch r {
	case "1h":
		return time.Hour, true
	case "6h":
		return 6 * time.Hour, true
	case "24h":
		return 24 * time.Hour, true
	case "7d":
		return 7 * 24 * time.Hour, true
	case "30d":
		return 30 * 24 * time.Hour, true
	}
	return 0, false
}

type seriesResponse struct {
	Collection struct {
		State string `json:"state"`
	} `json:"collection"`
	Series []struct {
		Name    string       `json:"name"`
		Subject string       `json:"subject"`
		Points  [][4]float64 `json:"points"`
	} `json:"series"`
}
