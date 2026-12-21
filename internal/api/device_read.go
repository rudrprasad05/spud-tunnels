package api

import (
	"context"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/alerts"
	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/transport"
)

func fingerprintOf(pub string) string { return identity.Fingerprint(pub) }

// Collection says whether a data source is on, unsupported, or failing, so
// the UI never has to guess (WID-007, MET-005).
type Collection struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	AsOf   int64  `json:"asOf,omitempty"`
}

func (s *Server) collection(name string) Collection {
	r, ok := s.Collectors.Report(name)
	if !ok {
		return Collection{State: "error", Reason: "unknown collector"}
	}
	return Collection{State: string(r.State), Reason: r.Reason, AsOf: r.LastRun}
}

// usable is true when the collector is supported and not in error.
func (c Collection) usable() bool { return c.State == "supported" || c.State == "error" }

func (s *Server) registerDeviceRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /{$}", s.devSummary)
	m.HandleFunc("GET /metrics", s.devMetrics)
	m.HandleFunc("GET /metrics/history", s.devMetricHistory)
	m.HandleFunc("GET /metrics/series", s.devSeries)
	m.HandleFunc("GET /processes", s.devProcesses)
	m.HandleFunc("GET /storage", s.devStorage)
	m.HandleFunc("GET /storage/map", s.devStorageMap)
	m.HandleFunc("POST /storage/map/scan", s.devStorageScan)
	m.HandleFunc("GET /storage/trash", s.devStorageTrashList)
	m.HandleFunc("POST /actions/trash", s.devTrash)
	m.HandleFunc("POST /actions/trash-restore", s.devTrashRestore)
	m.HandleFunc("POST /actions/trash-purge", s.devTrashPurge)
	m.HandleFunc("GET /network", s.devNetwork)
	m.HandleFunc("GET /battery", s.devBattery)
	m.HandleFunc("GET /security", s.devSecurity)
	m.HandleFunc("GET /logs", s.devLogs)
	m.HandleFunc("GET /logs/units", s.devLogUnits)
	m.HandleFunc("GET /docker", s.devDocker)
	m.HandleFunc("GET /services", s.devServices)
	m.HandleFunc("PUT /services/watch", s.devWatchSet)
	m.HandleFunc("GET /checks", s.devChecks)
	m.HandleFunc("POST /checks", s.devCheckCreate)
	m.HandleFunc("PUT /checks/{cid}", s.devCheckUpdate)
	m.HandleFunc("DELETE /checks/{cid}", s.devCheckDelete)
	m.HandleFunc("POST /checks/{cid}/run", s.devCheckRun)
	m.HandleFunc("GET /os-status", s.devOS)
	m.HandleFunc("GET /tailscale", s.devTailscale)
	m.HandleFunc("GET /uptime/boots", s.devBoots)
	m.HandleFunc("GET /incidents", s.devIncidents)
	m.HandleFunc("GET /updates", s.devUpdates)
	m.HandleFunc("POST /updates/check", s.devUpdatesCheck)
	m.HandleFunc("POST /updates/install", s.devUpdatesInstall)
	m.HandleFunc("POST /updates/rollback", s.devUpdatesRollback)
	m.HandleFunc("GET /audit", s.devAudit)
	m.HandleFunc("GET /diagnostics", s.devDiagnostics)
	m.HandleFunc("GET /diagnostics/bundle", s.devBundle)
	m.HandleFunc("GET /layout", s.devLayoutGet)
	m.HandleFunc("PUT /layout", s.devLayoutPut)
	m.HandleFunc("DELETE /layout", s.devLayoutReset)
	m.HandleFunc("GET /layout/export", s.devLayoutExport)
	m.HandleFunc("POST /layout/import", s.devLayoutImport)
	m.HandleFunc("GET /notes", s.devNotesGet)
	m.HandleFunc("PUT /notes", s.devNotesPut)
	m.HandleFunc("GET /links", s.devLinks)
	m.HandleFunc("POST /links", s.devLinkCreate)
	m.HandleFunc("PUT /links/{lid}", s.devLinkUpdate)
	m.HandleFunc("DELETE /links/{lid}", s.devLinkDelete)
	m.HandleFunc("GET /links/suggestions", s.devLinkSuggestions)
	m.HandleFunc("GET /settings", s.devSettingsGet)
	m.HandleFunc("PUT /settings", s.devSettingsPut)
	m.HandleFunc("PUT /settings/optins/{key}", s.devOptin)
	m.HandleFunc("GET /restart-allowlist", s.devAllowlist)
	m.HandleFunc("GET /wol", s.devWoLGet)
	m.HandleFunc("PUT /wol", s.devWoLPut)
	m.HandleFunc("POST /wol/send", s.devWoLSend)
	m.HandleFunc("POST /actions/reboot", s.devReboot)
	m.HandleFunc("POST /actions/shutdown", s.devShutdown)
	m.HandleFunc("POST /actions/restart-unit", s.devRestartUnit)
	m.HandleFunc("POST /actions/end-process", s.devEndProcess)
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "no such device route") })
}

func (s *Server) devSummary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.buildSummary(r.Context()))
}

func (s *Server) devMetrics(w http.ResponseWriter, r *http.Request) {
	c := s.collection("metrics")
	out := map[string]any{"collection": c}
	if c.usable() {
		var t collectors.Telemetry
		if ts, ok := collectors.LatestSnapshot(r.Context(), s.DB, "telemetry", &t); ok {
			c.AsOf = ts
			out["collection"] = c
			out["telemetry"] = t
		}
	}
	writeJSON(w, 200, out)
}

// MetricPoint keeps the shape the dashboard's charts already use.
type MetricPoint struct {
	Timestamp             string   `json:"timestamp"`
	CPUUsagePercent       *float64 `json:"cpuUsagePercent"`
	CPUFrequencyMHz       *float64 `json:"cpuFrequencyMHz"`
	MemoryUsedBytes       *float64 `json:"memoryUsedBytes"`
	MemoryAvailableBytes  *float64 `json:"memoryAvailableBytes"`
	MemoryUsagePercent    *float64 `json:"memoryUsagePercent"`
	StorageUsedBytes      *float64 `json:"storageUsedBytes"`
	StorageAvailableBytes *float64 `json:"storageAvailableBytes"`
	StorageUsagePercent   *float64 `json:"storageUsagePercent"`
	CPUTemperatureCelsius *float64 `json:"cpuTemperatureCelsius"`
	FanRPM                *float64 `json:"fanRpm"`
	Load1                 *float64 `json:"load1"`
	Load5                 *float64 `json:"load5"`
	Load15                *float64 `json:"load15"`
}

func parseRange(r *http.Request) (string, time.Duration, bool) {
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "6h"
	}
	d, ok := rangeDur(rng)
	return rng, d, ok
}

func (s *Server) devMetricHistory(w http.ResponseWriter, r *http.Request) {
	rng, d, ok := parseRange(r)
	if !ok {
		writeError(w, 400, "unknown range")
		return
	}
	c := s.collection("metrics")
	now := s.now()
	from := now.Add(-d)
	resp := map[string]any{"collection": c, "range": rng, "from": from.UTC().Format(time.RFC3339), "to": now.UTC().Format(time.RFC3339), "points": []MetricPoint{}}
	if !c.usable() {
		writeJSON(w, 200, resp)
		return
	}
	names := []string{collectors.SeriesCPU, collectors.SeriesCPUFreq, collectors.SeriesMemUsage, collectors.SeriesMemUsed, collectors.SeriesMemAvail,
		collectors.SeriesDiskUsage, collectors.SeriesDiskUsed, collectors.SeriesDiskAvail, collectors.SeriesTemp, collectors.SeriesFan, collectors.SeriesLoad1, collectors.SeriesLoad5, collectors.SeriesLoad15}
	series, label, err := collectors.QuerySeries(r.Context(), s.DB, names, "", from, now)
	if err != nil {
		writeError(w, 500, "could not read history")
		return
	}
	resp["resolution"] = label
	root := rootMount(series)
	by := map[int64]*MetricPoint{}
	get := func(ts float64) *MetricPoint {
		k := int64(ts)
		if p, ok := by[k]; ok {
			return p
		}
		p := &MetricPoint{Timestamp: time.Unix(k, 0).UTC().Format(time.RFC3339)}
		by[k] = p
		return p
	}
	tempBest := map[int64]float64{}
	for _, se := range series {
		for _, pt := range se.Points {
			v := pt[1]
			p := get(pt[0])
			switch se.Name {
			case collectors.SeriesCPU:
				p.CPUUsagePercent = &v
			case collectors.SeriesCPUFreq:
				p.CPUFrequencyMHz = &v
			case collectors.SeriesMemUsage:
				p.MemoryUsagePercent = &v
			case collectors.SeriesMemUsed:
				p.MemoryUsedBytes = &v
			case collectors.SeriesMemAvail:
				p.MemoryAvailableBytes = &v
			case collectors.SeriesLoad1:
				p.Load1 = &v
			case collectors.SeriesLoad5:
				p.Load5 = &v
			case collectors.SeriesLoad15:
				p.Load15 = &v
			case collectors.SeriesDiskUsage, collectors.SeriesDiskUsed, collectors.SeriesDiskAvail:
				if se.Subject != root {
					continue
				}
				switch se.Name {
				case collectors.SeriesDiskUsage:
					p.StorageUsagePercent = &v
				case collectors.SeriesDiskUsed:
					p.StorageUsedBytes = &v
				default:
					p.StorageAvailableBytes = &v
				}
			case collectors.SeriesTemp:
				// The CPU package/core sensor is the one the chart wants: take the hottest.
				if cur, ok := tempBest[int64(pt[0])]; !ok || v > cur {
					tempBest[int64(pt[0])] = v
					vv := v
					p.CPUTemperatureCelsius = &vv
				}
			case collectors.SeriesFan:
				p.FanRPM = &v
			}
		}
	}
	keys := make([]int64, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	pts := make([]MetricPoint, 0, len(keys))
	for _, k := range keys {
		pts = append(pts, *by[k])
	}
	resp["points"] = pts
	writeJSON(w, 200, resp)
}

func rootMount(series []collectors.SeriesOut) string {
	first := ""
	for _, se := range series {
		if se.Name == collectors.SeriesDiskUsage {
			if se.Subject == "/" {
				return "/"
			}
			if first == "" {
				first = se.Subject
			}
		}
	}
	return first
}

// allowed series names are validated so a query cannot reach unrelated rows.
func validSeriesName(n string) bool {
	if n == "" || len(n) > 64 {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_') {
			return false
		}
	}
	return true
}

func (s *Server) devSeries(w http.ResponseWriter, r *http.Request) {
	rng, d, ok := parseRange(r)
	if !ok {
		writeError(w, 400, "unknown range")
		return
	}
	var names []string
	for _, n := range strings.Split(r.URL.Query().Get("names"), ",") {
		if !validSeriesName(n) {
			writeError(w, 400, "invalid series name")
			return
		}
		names = append(names, n)
	}
	// A series belongs to the collector that writes it; honour that opt-in.
	c := s.collection("metrics")
	for _, n := range names {
		if strings.HasPrefix(n, "docker.") {
			c = s.collection("docker")
		}
	}
	if !c.usable() {
		writeJSON(w, 200, map[string]any{"collection": c, "range": rng, "series": []any{}})
		return
	}
	now := s.now()
	out, label, err := collectors.QuerySeries(r.Context(), s.DB, names, r.URL.Query().Get("subject"), now.Add(-d), now)
	if err != nil {
		writeError(w, 500, "could not read series")
		return
	}
	writeJSON(w, 200, map[string]any{"collection": c, "range": rng, "resolution": label, "from": now.Add(-d).Unix(), "to": now.Unix(), "series": out})
}

func (s *Server) devProcesses(w http.ResponseWriter, r *http.Request) {
	c := s.collection("processes")
	out := map[string]any{"collection": c, "endEnabled": s.Settings.Get(r.Context()).On(settings.EndProcess)}
	if c.usable() {
		var p collectors.ProcessSnapshot
		if ts, ok := collectors.LatestSnapshot(r.Context(), s.DB, "processes", &p); ok {
			c.AsOf = ts
			out["collection"], out["processes"] = c, p
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devStorage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"metrics": s.collection("metrics"), "health": s.collection("disk_health")}
	if out["metrics"].(Collection).usable() {
		var t collectors.Telemetry
		if ts, ok := collectors.LatestSnapshot(ctx, s.DB, "telemetry", &t); ok {
			out["volumes"], out["asOf"] = t.Storage, ts
		}
		if f, err := collectors.Forecasts(ctx, s.DB, s.now()); err == nil {
			out["forecast"] = f
		}
	}
	if out["health"].(Collection).usable() {
		var d []helper.DiskHealth
		if ts, ok := collectors.LatestSnapshot(ctx, s.DB, "disk_health", &d); ok {
			out["disks"], out["healthAsOf"] = d, ts
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devNetwork(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"metrics": s.collection("metrics"), "throughput": s.collection("throughput"), "ports": s.collection("ports")}
	if out["metrics"].(Collection).usable() {
		var t collectors.Telemetry
		if _, ok := collectors.LatestSnapshot(ctx, s.DB, "telemetry", &t); ok {
			out["interfaces"] = t.Network
		}
	}
	if out["throughput"].(Collection).usable() {
		rates := map[string]map[string]float64{}
		for _, n := range []string{collectors.SeriesNetRx, collectors.SeriesNetTx, collectors.SeriesDiskRead, collectors.SeriesDiskWrite} {
			rows, err := s.DB.QueryContext(ctx, `SELECT subject,value FROM series WHERE name=? AND ts>=? ORDER BY ts`, n, s.now().Add(-5*time.Minute).Unix())
			if err != nil {
				continue
			}
			for rows.Next() {
				var sub string
				var v float64
				if rows.Scan(&sub, &v) == nil {
					if rates[n] == nil {
						rates[n] = map[string]float64{}
					}
					rates[n][sub] = v
				}
			}
			rows.Close()
		}
		out["currentRates"] = rates
	}
	if out["ports"].(Collection).usable() {
		var p collectors.PortsSnapshot
		if ts, ok := collectors.LatestSnapshot(ctx, s.DB, "ports", &p); ok {
			out["listeners"], out["portsAsOf"] = p.Listeners, ts
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devBattery(w http.ResponseWriter, r *http.Request) {
	c := s.collection("battery")
	out := map[string]any{"collection": c}
	if c.usable() && c.State == "supported" {
		var b collectors.BatteryInfo
		if ts, ok := collectors.LatestSnapshot(r.Context(), s.DB, "battery", &b); ok {
			c.AsOf = ts
			out["collection"], out["battery"] = c, b
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devSecurity(w http.ResponseWriter, r *http.Request) {
	c := s.collection("security")
	out := map[string]any{"collection": c}
	if c.usable() {
		if sum, err := collectors.Summarise(r.Context(), s.Env); err == nil {
			out["summary"] = sum
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lq := collectors.LogQuery{Unit: q.Get("unit"), Container: q.Get("container"), File: q.Get("file"), Search: q.Get("search")}
	if v := q.Get("source"); v != "" && v != "all" {
		for _, x := range strings.Split(v, ",") {
			ok := false
			for _, k := range collectors.AllLogSources {
				ok = ok || k == x
			}
			if !ok {
				writeError(w, 400, "unknown log source")
				return
			}
			lq.Sources = append(lq.Sources, x)
		}
	}
	if v := q.Get("level"); v != "" {
		for _, x := range strings.Split(v, ",") {
			switch x {
			case "debug", "info", "warning", "error", "critical":
				lq.Levels = append(lq.Levels, x)
			default:
				writeError(w, 400, "unknown severity")
				return
			}
		}
	}
	if v := q.Get("limit"); v != "" {
		lq.Limit, _ = strconv.Atoi(v)
	}
	if v := q.Get("range"); v != "" {
		d, ok := rangeDur(v)
		if !ok {
			writeError(w, 400, "unknown range")
			return
		}
		lq.From = s.now().Add(-d)
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, 400, "from must be RFC 3339")
			return
		}
		lq.From = t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, 400, "to must be RFC 3339")
			return
		}
		lq.To = t
	}
	if v := q.Get("before"); v != "" {
		lq.Before, _ = strconv.ParseInt(v, 10, 64)
	}
	res := collectors.QueryLogs(r.Context(), s.Env, lq)
	writeJSON(w, 200, map[string]any{"collection": s.collection("logs"), "entries": res.Entries, "hasMore": res.HasMore, "nextBefore": res.NextBefore, "sources": res.Sources})
}

func (s *Server) devLogUnits(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"units": []string{}, "containers": []string{}, "files": s.Settings.Get(r.Context()).LogFiles}
	if s.collection("logs").State == "supported" {
		out["units"] = collectors.JournalUnits(r.Context())
		var d collectors.DockerSnapshot
		if _, ok := collectors.LatestSnapshot(r.Context(), s.DB, "docker", &d); ok && s.Settings.Get(r.Context()).On("docker") {
			names := []string{}
			for _, c := range d.Containers {
				names = append(names, c.Name)
			}
			out["containers"] = names
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devDocker(w http.ResponseWriter, r *http.Request) {
	c := s.collection("docker")
	out := map[string]any{"collection": c}
	if c.usable() {
		var d collectors.DockerSnapshot
		if ts, ok := collectors.LatestSnapshot(r.Context(), s.DB, "docker", &d); ok {
			c.AsOf = ts
			out["collection"], out["docker"] = c, d
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) allowlist() ([]string, string) {
	if s.AllowlistFile == "" {
		return []string{}, "No restart allowlist is configured on this device"
	}
	l, err := helper.ReadAllowlist(s.AllowlistFile)
	if err != nil {
		return []string{}, "The restart allowlist is not readable by the agent"
	}
	if l == nil {
		l = []string{}
	}
	return l, ""
}

func (s *Server) devAllowlist(w http.ResponseWriter, r *http.Request) {
	l, note := s.allowlist()
	writeJSON(w, 200, map[string]any{"units": l, "note": note, "editable": false,
		"howToEdit": "Run `sudo spudshell actions allow-restart <unit>` on this device. The allowlist cannot be changed from the UI or through another device."})
}

func (s *Server) devServices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := s.collection("services")
	out := map[string]any{"collection": c, "checksCollection": s.collection("checks")}
	allow, _ := s.allowlist()
	out["restartAllowlist"] = allow
	out["restartEnabled"] = s.Settings.Get(ctx).On("restart")
	if c.usable() {
		var u collectors.UnitsSnapshot
		if ts, ok := collectors.LatestSnapshot(ctx, s.DB, "units", &u); ok {
			allowed := map[string]bool{}
			for _, a := range allow {
				allowed[a] = true
			}
			for i := range u.Units {
				u.Units[i].Restartable = allowed[u.Units[i].Name]
			}
			c.AsOf = ts
			out["collection"], out["units"], out["timers"] = c, u.Units, u.Timers
		}
	}
	list, _ := collectors.ListChecks(ctx, s.Env)
	res, _ := collectors.LatestResults(ctx, s.Env)
	checks := []map[string]any{}
	for _, ch := range list {
		e := map[string]any{"check": ch}
		if r, ok := res[ch.ID]; ok {
			e["result"] = r
		}
		checks = append(checks, e)
	}
	out["checks"] = checks
	rows, _ := s.DB.QueryContext(ctx, `SELECT unit FROM watch_units ORDER BY unit`)
	watch := []string{}
	if rows != nil {
		for rows.Next() {
			var u string
			if rows.Scan(&u) == nil {
				watch = append(watch, u)
			}
		}
		rows.Close()
	}
	out["watched"] = watch
	writeJSON(w, 200, out)
}

func (s *Server) devOS(w http.ResponseWriter, r *http.Request) {
	c := s.collection("os_status")
	out := map[string]any{"collection": c}
	if c.usable() {
		var o collectors.OSStatus
		if ts, ok := collectors.LatestSnapshot(r.Context(), s.DB, "os_status", &o); ok {
			c.AsOf = ts
			out["collection"], out["status"] = c, o
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) devTailscale(w http.ResponseWriter, r *http.Request) {
	var ts []transport.Status
	out := map[string]any{"transports": []transport.Status{}}
	if at, ok := collectors.LatestSnapshot(r.Context(), s.DB, "transport", &ts); ok {
		out["transports"], out["asOf"] = ts, at
	}
	// Per-peer connection path from this device's own view (OSS-001).
	peers := []map[string]any{}
	for _, p := range s.Fleet.Others(r.Context()) {
		st := s.Fleet.State(r.Context(), p.ID)
		peers = append(peers, map[string]any{"id": p.ID, "name": p.Name, "reachability": string(s.Fleet.Reach(r.Context(), p.ID)), "path": st.Path, "lastSeen": st.LastSeen, "agentVersion": st.Heartbeat.AgentVersion})
	}
	out["fleetPeers"] = peers
	writeJSON(w, 200, out)
}

func (s *Server) devBoots(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	rows, err := s.DB.QueryContext(r.Context(), `SELECT boot_time FROM boots WHERE boot_time>=? ORDER BY boot_time`, since)
	boots := []int64{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var b int64
			if rows.Scan(&b) == nil {
				boots = append(boots, b)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"boots": boots})
}

func (s *Server) devIncidents(w http.ResponseWriter, r *http.Request) {
	firing, _ := alerts.ListIncidents(r.Context(), s.DB, true, 200)
	hist, _ := alerts.ListIncidents(r.Context(), s.DB, false, 100)
	cfg := s.Settings.Get(r.Context())
	rules := []map[string]any{}
	for _, ru := range alerts.Rules {
		rules = append(rules, map[string]any{"rule": ru, "active": cfg.On(ru.Source)})
	}
	writeJSON(w, 200, map[string]any{"firing": firing, "history": hist, "rules": rules,
		"delivery": s.deliveryState(r.Context())})
}

func (s *Server) devUpdates(w http.ResponseWriter, r *http.Request) {
	cfg := s.Settings.Get(r.Context())
	writeJSON(w, 200, s.Updates.Status(r.Context(), cfg.UpdateChannel))
}

func (s *Server) devUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	cfg := s.Settings.Get(r.Context())
	st, err := s.Updates.Check(r.Context(), cfg.UpdateChannel)
	s.auditReq(r, "update.check", cfg.UpdateChannel, outcome(err), errText(err))
	writeJSON(w, 200, map[string]any{"status": st, "ok": err == nil})
}

func (s *Server) devUpdatesInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &req); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	cfg := s.Settings.Get(r.Context())
	st, err := s.Updates.Install(r.Context(), cfg.UpdateChannel, req.Force)
	s.auditReq(r, "update.install", st.Latest, outcome(err), errText(err))
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 202, st)
}

func (s *Server) devUpdatesRollback(w http.ResponseWriter, r *http.Request) {
	err := s.Updates.Rollback(r.Context())
	s.auditReq(r, "update.rollback", s.Build.Version, outcome(err), errText(err))
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	cfg := s.Settings.Get(r.Context())
	writeJSON(w, 202, s.Updates.Status(r.Context(), cfg.UpdateChannel))
}

func (s *Server) deliveryState(ctx context.Context) map[string]string {
	if s.Notify == nil {
		return map[string]string{"state": "not-configured", "note": "Alert email delivery is not available in this build."}
	}
	d := s.Notify.Status(ctx)
	return map[string]string{"state": d.State, "note": d.Note}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func outcome(err error) string {
	if err != nil {
		return "failed"
	}
	return "ok"
}

func (s *Server) devAudit(w http.ResponseWriter, r *http.Request) {
	lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	es, err := audit.New(s.DB).List(r.Context(), audit.Query{Action: r.URL.Query().Get("action"), Limit: lim, Before: before})
	if err != nil {
		writeError(w, 500, "could not read the audit log")
		return
	}
	next := int64(0)
	if len(es) > 0 && (lim == 0 && len(es) == 100 || lim > 0 && len(es) == lim) {
		next = es[len(es)-1].ID
	}
	writeJSON(w, 200, map[string]any{"entries": es, "nextBefore": next})
}

// auditReq records an owner action on this device including the originating hub.
func (s *Server) auditReq(r *http.Request, action, subject, outcome, detail string) {
	p := principalOf(r)
	hub := ""
	if p.OriginHub != "" {
		hub = p.HubName + " (" + p.OriginHub + ")"
	}
	actor := "owner"
	if p.Actor != "" {
		actor = p.Actor
	}
	s.Audit.Write(r.Context(), actor, hub, action, subject, outcome, detail)
}

var _ = context.Background
var _ = os.Stat
