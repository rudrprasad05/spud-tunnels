package api

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"time"

	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/logx"
	"github.com/spud/spudshell/internal/store"
)

// DiagnosticsFormat versions the bundle (INS-011).
const DiagnosticsFormat = "spudshell-diagnostics/v1"

type helperInfo struct {
	Available bool   `json:"available"`
	Socket    string `json:"socket,omitempty"`
	Note      string `json:"note,omitempty"`
}

// diagnostics gathers DIAG-001 for THIS device. The hub's own build is served
// separately by /api/v1/system/info so the two are never mixed up.
func (s *Server) diagnostics(ctx context.Context) map[string]any {
	cfg := s.Settings.Get(ctx)
	h := helperInfo{}
	if s.Helper != nil && s.Helper.Available() {
		h.Available = true
	} else {
		h.Note = "The privileged helper is not running. Reboot, unit restart, Docker, disk health and security events need it."
	}
	var tsList any
	var ts []map[string]any
	_ = ts
	tsList = s.devTransportStatus(ctx)
	peers := []map[string]any{}
	for _, p := range s.Fleet.Others(ctx) {
		st := s.Fleet.State(ctx, p.ID)
		peers = append(peers, map[string]any{"id": p.ID, "name": p.Name, "reachability": string(s.Fleet.Reach(ctx, p.ID)), "path": st.Path,
			"lastSeen": st.LastSeen, "lastError": st.LastError, "agentVersion": st.Heartbeat.AgentVersion, "peerApiMax": st.Heartbeat.PeerAPIMax})
	}
	var cert any
	if s.Cert != nil {
		cert = s.Cert()
	}
	recent := collectors.QueryLogs(ctx, s.Env, collectors.LogQuery{Sources: []string{"agent"}, Levels: []string{"error", "warning", "critical"}, Limit: 20})
	boot := s.currentBoot(ctx)
	uptime := int64(0)
	if boot > 0 {
		uptime = s.now().Unix() - boot
	}
	return map[string]any{
		"format": DiagnosticsFormat, "generatedAt": s.now().UTC().Format(time.RFC3339),
		"device": map[string]any{"id": s.Self.ID, "name": s.Self.DisplayName, "fingerprint": fingerprintOf(s.Self.PublicKey)},
		"agent": map[string]any{"build": s.Build, "startedAt": s.StartedAt.Unix(), "agentUptimeSeconds": int64(time.Since(s.StartedAt).Seconds()), "hostUptimeSeconds": uptime,
			"schemaVersion": s.DB.Version(), "apiVersion": APIVersion, "peerApiVersion": PeerAPIVersion, "devMode": s.DevMode, "stateDir": s.StateDir()},
		"helper":        h,
		"collectors":    s.Collectors.Reports(),
		"storage":       collectors.MeasureUsage(ctx, s.DB, cfg),
		"retention":     map[string]any{"days": cfg.RetentionDays, "quotaMb": cfg.QuotaMB},
		"certificate":   cert,
		"transport":     tsList,
		"peers":         peers,
		"recentErrors":  recent.Entries,
		"alertDelivery": map[string]string{"state": "not-configured", "note": "Alert email delivery is not set up yet; incidents are still evaluated on this device."},
		"updates":       s.Updates.Status(ctx, cfg.UpdateChannel),
		"updateHistory": []any{},
	}
}

func (s *Server) devTransportStatus(ctx context.Context) any {
	var out []any
	for _, t := range s.Tr.Transports() {
		out = append(out, t.Status(ctx))
	}
	if out == nil {
		out = []any{}
	}
	return out
}

func (s *Server) StateDir() string { return s.Env.StateDir }

func (s *Server) devDiagnostics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.diagnostics(r.Context()))
}

// bundle is INS-011: versions, configuration without secrets, recent agent
// logs, collector status and storage usage, all passed through redaction. The
// download is audited.
func (s *Server) devBundle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d := s.diagnostics(ctx)
	cfg := s.Settings.Get(ctx)
	logs := collectors.QueryLogs(ctx, s.Env, collectors.LogQuery{Sources: []string{"agent", "audit"}, Limit: 200})
	for i := range logs.Entries {
		logs.Entries[i].Message = logx.Redact(logs.Entries[i].Message)
	}
	// Configuration: values only, never keys, hashes, tokens or the state files.
	d["configuration"] = map[string]any{
		"optins": cfg.Optins, "retentionDays": cfg.RetentionDays, "quotaMb": cfg.QuotaMB, "commandLinesEnabled": cfg.CommandLines,
		"logFileCount": len(cfg.LogFiles), "updateChannel": cfg.UpdateChannel, "restartAllowlistCount": len(firstOf(s.allowlist())),
		"environment": map[string]any{"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH},
	}
	d["recentLogs"] = logs.Entries
	d["bundleNote"] = "This file contains no passwords, keys, tokens, session data or recovery codes. Review it before sharing."
	d = redactTree(d).(map[string]any)
	s.auditReq(r, "diagnostics.bundle", s.Self.DisplayName, "ok", "")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="spudshell-diagnostics-%s.json"`, s.now().UTC().Format("20060102-150405")))
	writeJSON(w, 200, d)
}

func firstOf(a []string, _ string) []string { return a }

// redactTree redacts every string in a JSON-like tree, keeping its structure
// (so the bundle stays valid JSON).
func redactTree(v any) any {
	switch x := v.(type) {
	case nil, bool, float64, int, int64, uint64:
		return v
	case string:
		return logx.Redact(x)
	case map[string]any:
		for k, e := range x {
			x[k] = redactTree(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = redactTree(e)
		}
		return x
	default:
		// Typed structs: round-trip through JSON to reach their strings.
		b, err := marshal(v)
		if err != nil {
			return v
		}
		var generic any
		if unmarshal(b, &generic) != nil {
			return v
		}
		return redactTree(generic)
	}
}

var _ = store.SchemaVersion

func marshal(v any) ([]byte, error)   { return jsonMarshal(v) }
func unmarshal(b []byte, v any) error { return jsonUnmarshal(b, v) }
