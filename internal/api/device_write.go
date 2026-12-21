package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/settings"
)

// ---- watched units and checks ------------------------------------------------------------

func (s *Server) devWatchSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Units []string `json:"units"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if len(req.Units) > 100 {
		writeError(w, 400, "watch at most 100 units")
		return
	}
	for _, u := range req.Units {
		if !helper.ValidUnitName(u) {
			writeError(w, 400, "“"+u+"” is not an exact unit name such as nginx.service")
			return
		}
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, 500, "internal error")
		return
	}
	_, _ = tx.Exec(`DELETE FROM watch_units`)
	for _, u := range req.Units {
		_, _ = tx.Exec(`INSERT OR IGNORE INTO watch_units(unit) VALUES(?)`, u)
	}
	if err := tx.Commit(); err != nil {
		writeError(w, 500, "internal error")
		return
	}
	s.auditReq(r, "services.watch", fmt.Sprint(len(req.Units)), "ok", "")
	go s.Collectors.RunByName(context.Background(), "services")
	writeJSON(w, 200, map[string]any{"units": req.Units})
}

func (s *Server) devChecks(w http.ResponseWriter, r *http.Request) {
	list, _ := collectors.ListChecks(r.Context(), s.Env)
	writeJSON(w, 200, map[string]any{"checks": list})
}

func newID() string { return identity.NewUUID()[:8] }

func (s *Server) devCheckCreate(w http.ResponseWriter, r *http.Request) {
	var c collectors.Check
	if err := decode(r, &c); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	c.ID, c.Enabled = newID(), true
	if err := collectors.ValidateCheck(&c); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if n := s.countChecks(r.Context()); n >= 50 {
		writeError(w, 400, "a device can have at most 50 checks")
		return
	}
	if err := s.saveCheck(r.Context(), c, true); err != nil {
		writeError(w, 500, "could not save the check")
		return
	}
	s.auditReq(r, "check.create", c.Name, "ok", c.Type+" "+c.Target)
	writeJSON(w, 201, c)
}

func (s *Server) countChecks(ctx context.Context) int {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM checks`).Scan(&n)
	return n
}

func (s *Server) saveCheck(ctx context.Context, c collectors.Check, insert bool) error {
	en := 0
	if c.Enabled {
		en = 1
	}
	if insert {
		_, err := s.DB.ExecContext(ctx, `INSERT INTO checks(id,name,type,target,interval_s,timeout_s,expect,warn_days,fail_days,enabled) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			c.ID, c.Name, c.Type, c.Target, c.Interval, c.Timeout, c.Expect, c.WarnDays, c.FailDays, en)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE checks SET name=?,type=?,target=?,interval_s=?,timeout_s=?,expect=?,warn_days=?,fail_days=?,enabled=? WHERE id=?`,
		c.Name, c.Type, c.Target, c.Interval, c.Timeout, c.Expect, c.WarnDays, c.FailDays, en, c.ID)
	return err
}

func (s *Server) getCheck(ctx context.Context, id string) (collectors.Check, bool) {
	list, _ := collectors.ListChecks(ctx, s.Env)
	for _, c := range list {
		if c.ID == id {
			return c, true
		}
	}
	return collectors.Check{}, false
}

func (s *Server) devCheckUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("cid")
	if _, ok := s.getCheck(r.Context(), id); !ok {
		writeError(w, 404, "no such check")
		return
	}
	var c collectors.Check
	if err := decode(r, &c); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	c.ID = id
	if err := collectors.ValidateCheck(&c); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err := s.saveCheck(r.Context(), c, false); err != nil {
		writeError(w, 500, "could not save the check")
		return
	}
	_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM check_results WHERE check_id=?`, id)
	s.auditReq(r, "check.update", c.Name, "ok", "")
	writeJSON(w, 200, c)
}

func (s *Server) devCheckDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("cid")
	c, ok := s.getCheck(r.Context(), id)
	if !ok {
		writeError(w, 404, "no such check")
		return
	}
	_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM checks WHERE id=?`, id)
	_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM check_results WHERE check_id=?`, id)
	s.auditReq(r, "check.delete", c.Name, "ok", "")
	writeJSON(w, 200, map[string]bool{"deleted": true})
}

func (s *Server) devCheckRun(w http.ResponseWriter, r *http.Request) {
	c, ok := s.getCheck(r.Context(), r.PathValue("cid"))
	if !ok {
		writeError(w, 404, "no such check")
		return
	}
	res := collectors.RunCheck(r.Context(), c, s.now())
	collectors.StoreResult(r.Context(), s.Env, res)
	writeJSON(w, 200, res)
}

// ---- layout (WID-004..006) --------------------------------------------------------------------

// WidgetTypes is the fixed catalog compiled into the agent (WID-002).
var WidgetTypes = []string{
	"cpu-now", "memory-now", "storage-now", "uptime", "temperature", "cpu-chart", "memory-chart", "storage-chart", "network", "logs-tail",
	"docker-summary", "checks-summary", "updates-summary", "alerts-summary", "links", "uptime-history",
	"processes", "disk-health", "storage-forecast", "throughput", "ports", "battery", "failed-units", "timers", "security-events", "notes", "load-pressure",
}

const LayoutFormat = "spudshell-layout"

type Widget struct {
	ID     string            `json:"id"`
	Type   string            `json:"type"`
	Span   int               `json:"span"`
	Rows   int               `json:"rows"`
	Title  string            `json:"title,omitempty"`
	Config map[string]string `json:"config,omitempty"`
}

type Layout struct {
	Version int      `json:"version"`
	Widgets []Widget `json:"widgets"`
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// ValidateLayout enforces WID-003: fixed widget types, plain-string config,
// no code or remote content.
func ValidateLayout(l *Layout) error {
	if l.Version != 1 {
		return errors.New("unsupported layout version")
	}
	if len(l.Widgets) == 0 || len(l.Widgets) > 60 {
		return errors.New("a layout needs between 1 and 60 widgets")
	}
	known := map[string]bool{}
	for _, t := range WidgetTypes {
		known[t] = true
	}
	seen := map[string]bool{}
	for i := range l.Widgets {
		w := &l.Widgets[i]
		switch {
		case !idRe.MatchString(w.ID) || seen[w.ID]:
			return errors.New("widget ids must be unique and simple")
		case !known[w.Type]:
			return fmt.Errorf("unknown widget type %q", w.Type)
		case w.Span < 1 || w.Span > 12 || w.Rows < 1 || w.Rows > 8:
			return errors.New("widget size is out of range")
		case len(w.Title) > 80:
			return errors.New("widget titles are limited to 80 characters")
		case len(w.Config) > 8:
			return errors.New("too many widget settings")
		}
		for k, v := range w.Config {
			if !regexp.MustCompile(`^[a-zA-Z]{1,24}$`).MatchString(k) || len(v) > 200 || strings.ContainsAny(v, "<>") || strings.Contains(strings.ToLower(v), "javascript:") {
				return errors.New("a widget setting is not allowed")
			}
		}
		seen[w.ID] = true
	}
	return nil
}

func (s *Server) defaultLayout() Layout {
	ws := []Widget{
		{ID: "w-cpu", Type: "cpu-now", Span: 3, Rows: 1}, {ID: "w-mem", Type: "memory-now", Span: 3, Rows: 1},
		{ID: "w-disk", Type: "storage-now", Span: 3, Rows: 1}, {ID: "w-up", Type: "uptime", Span: 3, Rows: 1},
		{ID: "w-cpu-chart", Type: "cpu-chart", Span: 6, Rows: 2}, {ID: "w-mem-chart", Type: "memory-chart", Span: 6, Rows: 2},
		{ID: "w-net", Type: "throughput", Span: 6, Rows: 2}, {ID: "w-alerts", Type: "alerts-summary", Span: 6, Rows: 2},
		{ID: "w-docker", Type: "docker-summary", Span: 4, Rows: 2}, {ID: "w-checks", Type: "checks-summary", Span: 4, Rows: 2}, {ID: "w-units", Type: "failed-units", Span: 4, Rows: 2},
	}
	if r, ok := s.Collectors.Report("battery"); ok && r.State != collectors.Unsupported {
		ws = append(ws, Widget{ID: "w-battery", Type: "battery", Span: 3, Rows: 1})
	}
	return Layout{Version: 1, Widgets: ws}
}

func (s *Server) loadLayout(ctx context.Context) (Layout, int64, int64, bool) {
	var data string
	var ver, upd int64
	err := s.DB.QueryRowContext(ctx, `SELECT data,version,updated_at FROM layouts WHERE scope='device'`).Scan(&data, &ver, &upd)
	if err == nil {
		var l Layout
		if json.Unmarshal([]byte(data), &l) == nil && ValidateLayout(&l) == nil {
			return l, ver, upd, true
		}
	}
	return s.defaultLayout(), 0, 0, false
}

func (s *Server) devLayoutGet(w http.ResponseWriter, r *http.Request) {
	l, ver, upd, custom := s.loadLayout(r.Context())
	writeJSON(w, 200, map[string]any{"layout": l, "custom": custom, "revision": ver, "updatedAt": upd, "default": s.defaultLayout(), "widgetTypes": WidgetTypes})
}

type layoutPut struct {
	Layout   Layout `json:"layout"`
	Revision int64  `json:"revision"` // the revision the editor started from
}

func (s *Server) devLayoutPut(w http.ResponseWriter, r *http.Request) {
	var req layoutPut
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err := ValidateLayout(&req.Layout); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	_, cur, _, _ := s.loadLayout(r.Context())
	if cur != req.Revision {
		writeError(w, 409, "this dashboard was changed from another browser; reload to see the latest layout")
		return
	}
	b, _ := json.Marshal(req.Layout)
	rev := cur + 1
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO layouts(scope,version,data,updated_at) VALUES('device',?,?,?) ON CONFLICT(scope) DO UPDATE SET version=excluded.version,data=excluded.data,updated_at=excluded.updated_at`, rev, string(b), s.now().Unix()); err != nil {
		writeError(w, 500, "could not save the layout")
		return
	}
	s.auditReq(r, "layout.save", "device", "ok", fmt.Sprintf("%d widgets", len(req.Layout.Widgets)))
	writeJSON(w, 200, map[string]any{"layout": req.Layout, "custom": true, "revision": rev, "updatedAt": s.now().Unix()})
}

func (s *Server) devLayoutReset(w http.ResponseWriter, r *http.Request) {
	_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM layouts WHERE scope='device'`)
	s.auditReq(r, "layout.reset", "device", "ok", "")
	writeJSON(w, 200, map[string]any{"layout": s.defaultLayout(), "custom": false, "revision": 0})
}

type layoutExport struct {
	Format  string `json:"format"`
	Version int    `json:"formatVersion"`
	Layout  Layout `json:"layout"`
}

func (s *Server) devLayoutExport(w http.ResponseWriter, r *http.Request) {
	l, _, _, _ := s.loadLayout(r.Context())
	w.Header().Set("Content-Disposition", `attachment; filename="spudshell-layout.json"`)
	writeJSON(w, 200, layoutExport{Format: LayoutFormat, Version: 1, Layout: l})
}

func (s *Server) devLayoutImport(w http.ResponseWriter, r *http.Request) {
	var in layoutExport
	if err := decode(r, &in); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if in.Format != LayoutFormat || in.Version != 1 {
		writeError(w, 400, "this file is not a Spudshell layout (format "+LayoutFormat+" v1)")
		return
	}
	if err := ValidateLayout(&in.Layout); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	_, cur, _, _ := s.loadLayout(r.Context())
	b, _ := json.Marshal(in.Layout)
	rev := cur + 1
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO layouts(scope,version,data,updated_at) VALUES('device',?,?,?) ON CONFLICT(scope) DO UPDATE SET version=excluded.version,data=excluded.data,updated_at=excluded.updated_at`, rev, string(b), s.now().Unix()); err != nil {
		writeError(w, 500, "could not save the layout")
		return
	}
	s.auditReq(r, "layout.import", "device", "ok", "")
	writeJSON(w, 200, map[string]any{"layout": in.Layout, "custom": true, "revision": rev})
}

// ---- notes (INS-009) -----------------------------------------------------------------------------

func (s *Server) devNotesGet(w http.ResponseWriter, r *http.Request) {
	v, _ := s.DB.KVGet(r.Context(), "notes.text")
	var upd string
	upd, _ = s.DB.KVGet(r.Context(), "notes.updated")
	writeJSON(w, 200, map[string]any{"text": v, "updatedAt": upd, "format": "plain"})
}

func (s *Server) devNotesPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if len(req.Text) > 20000 {
		writeError(w, 400, "notes are limited to 20,000 characters")
		return
	}
	now := fmt.Sprint(s.now().Unix())
	_ = s.DB.KVSet(r.Context(), "notes.text", req.Text)
	_ = s.DB.KVSet(r.Context(), "notes.updated", now)
	s.auditReq(r, "notes.save", "", "ok", fmt.Sprintf("%d characters", len(req.Text)))
	writeJSON(w, 200, map[string]any{"text": req.Text, "updatedAt": now, "format": "plain"})
}

// ---- links (UI-011) ------------------------------------------------------------------------------------

type Link struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Scheme string `json:"scheme"`
	Port   int    `json:"port"`
	Path   string `json:"path"`
}

func validateLink(l *Link) error {
	l.Label = strings.TrimSpace(l.Label)
	if l.Label == "" || len(l.Label) > 60 {
		return errors.New("a link needs a label (up to 60 characters)")
	}
	if l.Scheme != "http" && l.Scheme != "https" {
		return errors.New("the scheme must be http or https")
	}
	if l.Port < 1 || l.Port > 65535 {
		return errors.New("the port must be between 1 and 65535")
	}
	if l.Path == "" {
		l.Path = "/"
	}
	if !strings.HasPrefix(l.Path, "/") || len(l.Path) > 200 || strings.ContainsAny(l.Path, " <>\"'") {
		return errors.New("the path must start with / and contain no spaces")
	}
	return nil
}

func (s *Server) listLinks(ctx context.Context) []Link {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,label,scheme,port,path FROM links ORDER BY label`)
	out := []Link{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var l Link
		if rows.Scan(&l.ID, &l.Label, &l.Scheme, &l.Port, &l.Path) == nil {
			out = append(out, l)
		}
	}
	return out
}

func (s *Server) devLinks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"links": s.listLinks(r.Context())})
}

func (s *Server) devLinkCreate(w http.ResponseWriter, r *http.Request) {
	var l Link
	if err := decode(r, &l); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err := validateLink(&l); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if len(s.listLinks(r.Context())) >= 50 {
		writeError(w, 400, "a device can have at most 50 links")
		return
	}
	l.ID = newID()
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO links(id,label,scheme,port,path) VALUES(?,?,?,?,?)`, l.ID, l.Label, l.Scheme, l.Port, l.Path); err != nil {
		writeError(w, 500, "could not save the link")
		return
	}
	s.auditReq(r, "link.create", l.Label, "ok", "")
	writeJSON(w, 201, l)
}

func (s *Server) devLinkUpdate(w http.ResponseWriter, r *http.Request) {
	var l Link
	if err := decode(r, &l); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err := validateLink(&l); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	l.ID = r.PathValue("lid")
	res, err := s.DB.ExecContext(r.Context(), `UPDATE links SET label=?,scheme=?,port=?,path=? WHERE id=?`, l.Label, l.Scheme, l.Port, l.Path, l.ID)
	if n, _ := res.RowsAffected(); err != nil || n == 0 {
		writeError(w, 404, "no such link")
		return
	}
	s.auditReq(r, "link.update", l.Label, "ok", "")
	writeJSON(w, 200, l)
}

func (s *Server) devLinkDelete(w http.ResponseWriter, r *http.Request) {
	res, _ := s.DB.ExecContext(r.Context(), `DELETE FROM links WHERE id=?`, r.PathValue("lid"))
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, 404, "no such link")
		return
	}
	s.auditReq(r, "link.delete", r.PathValue("lid"), "ok", "")
	writeJSON(w, 200, map[string]bool{"deleted": true})
}

// devLinkSuggestions proposes links for ports that answered HTTP(S). The owner
// confirms; nothing is saved here (INS-006).
func (s *Server) devLinkSuggestions(w http.ResponseWriter, r *http.Request) {
	c := s.collection("ports")
	out := map[string]any{"collection": c, "suggestions": []collectors.LinkSuggestion{}}
	if c.usable() {
		var p collectors.PortsSnapshot
		if _, ok := collectors.LatestSnapshot(r.Context(), s.DB, "ports", &p); ok {
			have := map[int]bool{}
			for _, l := range s.listLinks(r.Context()) {
				have[l.Port] = true
			}
			sug := []collectors.LinkSuggestion{}
			for _, x := range p.Suggestions {
				if !have[x.Port] {
					sug = append(sug, x)
				}
			}
			out["suggestions"] = sug
		}
	}
	writeJSON(w, 200, out)
}

// ---- settings and opt-ins (MGT) -----------------------------------------------------------------------------

func (s *Server) settingsView(ctx context.Context) map[string]any {
	cfg := s.Settings.Get(ctx)
	return map[string]any{
		"displayName": s.Self.DisplayName, "optins": cfg.Optins, "catalog": settings.Catalog, "retentionDays": cfg.RetentionDays,
		"quotaMb": cfg.QuotaMB, "commandLines": cfg.CommandLines, "logFiles": cfg.LogFiles, "updateChannel": cfg.UpdateChannel,
		"autoUpdate": cfg.AutoUpdate, "updateDelayHours": cfg.UpdateDelayHours,
		"estimateBytes": settings.EstimateBytes(cfg), "usage": collectors.MeasureUsage(ctx, s.DB, cfg),
		"collectors": s.Collectors.Reports(), "setupConfirmed": cfg.Confirmed,
	}
}

func (s *Server) devSettingsGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.settingsView(r.Context()))
}

type settingsPut struct {
	DisplayName   *string   `json:"displayName"`
	RetentionDays *int      `json:"retentionDays"`
	QuotaMB       *int      `json:"quotaMb"`
	CommandLines  *bool     `json:"commandLines"`
	LogFiles      *[]string `json:"logFiles"`
	UpdateChannel *string   `json:"updateChannel"`
	AutoUpdate    *bool     `json:"autoUpdate"`
	UpdateDelay   *int      `json:"updateDelayHours"`
}

func (s *Server) devSettingsPut(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req settingsPut
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	cfg := s.Settings.Get(ctx)
	var changed []string
	if req.RetentionDays != nil {
		if *req.RetentionDays < 1 || *req.RetentionDays > 90 {
			writeError(w, 400, "retention must be between 1 and 90 days")
			return
		}
		cfg.RetentionDays = *req.RetentionDays
		changed = append(changed, "retention")
	}
	if req.QuotaMB != nil {
		if *req.QuotaMB < 16 || *req.QuotaMB > 8192 {
			writeError(w, 400, "the quota must be between 16 MB and 8192 MB")
			return
		}
		cfg.QuotaMB = *req.QuotaMB
		changed = append(changed, "quota")
	}
	if req.CommandLines != nil {
		cfg.CommandLines = *req.CommandLines
		changed = append(changed, "commandLines")
	}
	if req.LogFiles != nil {
		if len(*req.LogFiles) > 10 {
			writeError(w, 400, "configure at most 10 log files")
			return
		}
		for _, p := range *req.LogFiles {
			if !filepath.IsAbs(p) || filepath.Clean(p) != p || len(p) > 300 {
				writeError(w, 400, "log files must be absolute paths")
				return
			}
		}
		cfg.LogFiles = *req.LogFiles
		changed = append(changed, "logFiles")
	}
	if req.UpdateChannel != nil {
		if *req.UpdateChannel != "stable" && *req.UpdateChannel != "prerelease" {
			writeError(w, 400, "channel must be stable or prerelease")
			return
		}
		cfg.UpdateChannel = *req.UpdateChannel
		changed = append(changed, "channel")
	}
	if req.AutoUpdate != nil {
		cfg.AutoUpdate = *req.AutoUpdate
		changed = append(changed, "autoUpdate")
	}
	if req.UpdateDelay != nil {
		if *req.UpdateDelay < 0 || *req.UpdateDelay > 24*14 {
			writeError(w, 400, "the update delay must be between 0 and 336 hours")
			return
		}
		cfg.UpdateDelayHours = *req.UpdateDelay
		changed = append(changed, "updateDelay")
	}
	if err := s.Settings.Save(ctx, cfg); err != nil {
		writeError(w, 500, "could not save settings")
		return
	}
	if req.DisplayName != nil {
		if err := s.Fleet.Rename(ctx, s.Self.ID, *req.DisplayName, "owner"); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		changed = append(changed, "displayName")
		s.pushRecords(ctx)
	}
	if len(changed) > 0 {
		s.auditReq(r, "settings.update", strings.Join(changed, ","), "ok", "")
	}
	writeJSON(w, 200, s.settingsView(ctx))
}

type optinReq struct {
	Enabled      bool   `json:"enabled"`
	Data         string `json:"data"`         // keep | delete, required when disabling
	Acknowledged bool   `json:"acknowledged"` // required for sensitive sources
}

func (s *Server) devOptin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	var info *settings.Info
	for i := range settings.Catalog {
		if settings.Catalog[i].Key == key {
			info = &settings.Catalog[i]
		}
	}
	if info == nil {
		writeError(w, 404, "unknown data source")
		return
	}
	var req optinReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	cfg := s.Settings.Get(ctx)
	if req.Enabled {
		if info.Sensitive && !req.Acknowledged {
			writeError(w, 400, "this source is sensitive; confirm that you have read what it collects")
			return
		}
		cfg.Optins[key] = true
	} else {
		if cfg.Optins[key] && req.Data != "keep" && req.Data != "delete" {
			writeError(w, 400, "choose whether to keep or delete the data already collected")
			return
		}
		cfg.Optins[key] = false
		if req.Data == "delete" {
			if err := s.Collectors.Purge(ctx, key); err != nil {
				writeError(w, 500, "could not delete the stored data")
				return
			}
			if key == "services" {
				_, _ = s.DB.ExecContext(ctx, `DELETE FROM check_results`)
			}
		}
	}
	if err := s.Settings.Save(ctx, cfg); err != nil {
		writeError(w, 500, "could not save settings")
		return
	}
	detail := "enabled"
	if !req.Enabled {
		detail = "disabled, data " + req.Data
	}
	s.auditReq(r, "optin."+key, key, "ok", detail)
	if req.Enabled {
		go func() {
			for _, c := range s.collectorsFor(key) {
				s.Collectors.RunByName(context.Background(), c)
			}
		}()
	}
	// Alerts for a source that just turned off should resolve promptly.
	go func() { _, _ = s.Eval.Evaluate(context.Background()) }()
	writeJSON(w, 200, s.settingsView(ctx))
}

func (s *Server) collectorsFor(optIn string) []string {
	var out []string
	for _, r := range s.Collectors.Reports() {
		if r.OptIn == optIn {
			out = append(out, r.Name)
		}
	}
	return out
}

// ---- actions (ACT-002..005) --------------------------------------------------------------------------------------

type rebootReq struct {
	Action   string `json:"action"`
	DeviceID string `json:"deviceId"`
	Confirm  string `json:"confirm"` // the device's display name, retyped
}

// MaintenanceWindow suppresses alerts while a device reboots (ALR-006).
const MaintenanceWindow = 15 * time.Minute

func (s *Server) devReboot(w http.ResponseWriter, r *http.Request)   { s.devPower(w, r, "reboot") }
func (s *Server) devShutdown(w http.ResponseWriter, r *http.Request) { s.devPower(w, r, "shutdown") }

// devPower reboots or shuts down this device through the helper. Both are
// gated by the "reboot" opt-in and need the device's name retyped. Shutdown is
// refused on the device serving the dashboard (a direct browser request): it
// cannot turn itself back on, and the fleet would lose its hub. A phone may
// shut down the device it talks to: it doesn't depend on that dashboard.
func (s *Server) devPower(w http.ResponseWriter, r *http.Request, action string) {
	ctx := r.Context()
	verb := map[string]string{"reboot": "reboot", "shutdown": "shut down"}[action]
	var req rebootReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if req.Action != action {
		writeError(w, 400, "unsupported action")
		return
	}
	if p := principalOf(r); action == "shutdown" && p.OriginHub == "" && p.Client == "" {
		s.auditReq(r, "action.shutdown", s.Self.DisplayName, "refused", "this device serves the dashboard")
		writeError(w, 409, "This device serves the dashboard and can't be shut down from it. Reboot it instead.")
		return
	}
	if !s.Settings.Get(ctx).On("reboot") {
		s.auditReq(r, "action."+action, s.Self.DisplayName, "refused", action+" is not enabled on this device")
		writeError(w, 403, "Power actions are turned off for this device. Enable them in the device's settings first.")
		return
	}
	if req.DeviceID != s.Self.ID || req.Confirm != s.Self.DisplayName {
		s.auditReq(r, "action."+action, s.Self.DisplayName, "refused", "confirmation did not match")
		writeError(w, 400, "Type the device's name exactly to confirm.")
		return
	}
	if s.Helper == nil || !s.Helper.Available() {
		s.auditReq(r, "action."+action, s.Self.DisplayName, "failed", "helper unavailable")
		writeError(w, 503, "The privileged helper is not running on this device, so it can't "+verb+" it.")
		return
	}
	op := helper.OpReboot
	if action == "shutdown" {
		op = helper.OpShutdown
	}
	id := identity.NewUUID()
	var res map[string]any
	if err := s.Helper.Call(ctx, op, helper.RebootParams{RequestID: id}, &res); err != nil {
		s.auditReq(r, "action."+action, s.Self.DisplayName, "failed", err.Error())
		writeError(w, 502, "The helper refused to "+verb+": "+err.Error())
		return
	}
	dry, _ := res["dryRun"].(bool)
	detail := "request " + id
	if dry {
		detail += " (helper dry-run: nothing performed)"
	}
	out := map[string]any{"action": action, "status": "accepted", "dryRun": dry}
	if action == "reboot" {
		until := s.now().Add(MaintenanceWindow).Unix()
		b, _ := json.Marshal(until)
		_ = s.DB.KVSet(ctx, "maintenance.until", string(b))
		_ = s.DB.KVSet(ctx, "reboot.pending", id)
		_ = s.DB.KVSet(ctx, "reboot.boot_before", fmt.Sprint(s.currentBoot(ctx)))
		out["maintenanceUntil"] = until
		out["message"] = "The device is rebooting. It will report back when it returns."
	} else {
		out["message"] = "The device is shutting down. Wake it with Wake-on-LAN or its power button."
	}
	if dry {
		out["message"] = "The helper is in dry-run mode: the " + action + " was logged but not performed."
	}
	s.auditReq(r, "action."+action, s.Self.DisplayName, "ok", detail)
	writeJSON(w, 200, out)
}

func (s *Server) currentBoot(ctx context.Context) int64 {
	var h collectors.HostInfo
	collectors.LatestSnapshot(ctx, s.DB, "host", &h)
	return h.BootTime
}

// ReconcileReboot runs at startup: if a reboot was requested and the boot time
// changed, report back (ACT-004) and clear maintenance.
func (s *Server) ReconcileReboot(ctx context.Context) {
	id, ok := s.DB.KVGet(ctx, "reboot.pending")
	if !ok {
		return
	}
	before, _ := s.DB.KVGet(ctx, "reboot.boot_before")
	h := collectors.CollectHost(s.Build.Version)
	if fmt.Sprint(h.BootTime) != before && h.BootTime > 0 {
		s.Audit.Write(ctx, "system", "", "action.reboot.return", s.Self.DisplayName, "ok", "device is back up; request "+id)
		_ = s.DB.KVDelete(ctx, "reboot.pending")
		_ = s.DB.KVDelete(ctx, "reboot.boot_before")
		_ = s.DB.KVDelete(ctx, "maintenance.until")
	}
}

type restartReq struct {
	Unit     string `json:"unit"`
	DeviceID string `json:"deviceId"`
	Confirm  string `json:"confirm"` // the unit name, retyped
}

func (s *Server) devRestartUnit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req restartReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !s.Settings.Get(ctx).On("restart") {
		s.auditReq(r, "action.restart", req.Unit, "refused", "unit restart is not enabled")
		writeError(w, 403, "Unit restart is turned off for this device.")
		return
	}
	if req.DeviceID != s.Self.ID || req.Confirm != req.Unit {
		s.auditReq(r, "action.restart", req.Unit, "refused", "confirmation did not match")
		writeError(w, 400, "Type the unit name exactly to confirm.")
		return
	}
	allow, _ := s.allowlist()
	listed := false
	for _, a := range allow {
		listed = listed || a == req.Unit
	}
	if !helper.ValidUnitName(req.Unit) || helper.ProtectedUnit(req.Unit) || !listed {
		s.auditReq(r, "action.restart", req.Unit, "refused", "not on the restart allowlist")
		writeError(w, 403, "That unit is not on this device's restart allowlist.")
		return
	}
	if s.Helper == nil || !s.Helper.Available() {
		s.auditReq(r, "action.restart", req.Unit, "failed", "helper unavailable")
		writeError(w, 503, "The privileged helper is not running on this device.")
		return
	}
	// The helper re-checks the allowlist itself; this check only gives a clear message.
	var res map[string]any
	if err := s.Helper.Call(ctx, helper.OpRestartUnit, helper.RestartParams{Unit: req.Unit}, &res); err != nil {
		s.auditReq(r, "action.restart", req.Unit, "failed", err.Error())
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	dry, _ := res["dryRun"].(bool)
	detail := ""
	if dry {
		detail = "helper dry-run: no restart performed"
	}
	s.auditReq(r, "action.restart", req.Unit, "ok", detail)
	writeJSON(w, 200, map[string]any{"unit": req.Unit, "status": "accepted", "dryRun": dry, "result": res})
}

type endProcessReq struct {
	PID        int    `json:"pid"`
	StartTicks uint64 `json:"startTicks"`
	Name       string `json:"name"` // the process name shown in the confirmation
	Signal     string `json:"signal"`
	DeviceID   string `json:"deviceId"`
}

// devEndProcess sends SIGTERM or SIGKILL to one process (ACT-006).
func (s *Server) devEndProcess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req endProcessReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	target := fmt.Sprintf("%s (pid %d)", req.Name, req.PID)
	if !s.Settings.Get(ctx).On(settings.EndProcess) {
		s.auditReq(r, "action.end_process", target, "refused", "ending processes is not enabled")
		writeError(w, 403, "Ending processes is turned off for this device. Enable it in the device's settings first.")
		return
	}
	if req.DeviceID != s.Self.ID {
		s.auditReq(r, "action.end_process", target, "refused", "confirmation did not match")
		writeError(w, 400, "The confirmation was for a different device.")
		return
	}
	if !helper.ValidSignal(req.Signal) || req.PID <= 1 || req.StartTicks == 0 {
		writeError(w, 400, "Choose a process and a signal (term or kill). Refresh if the list is old.")
		return
	}
	if helper.ProtectedProcess(req.Name) {
		s.auditReq(r, "action.end_process", target, "refused", "protected process")
		writeError(w, 403, "Spudshell and Tailscale processes cannot be ended from the UI.")
		return
	}
	if s.Helper == nil || !s.Helper.Available() {
		s.auditReq(r, "action.end_process", target, "failed", "helper unavailable")
		writeError(w, 503, "The privileged helper is not running on this device.")
		return
	}
	// The helper re-checks everything against the live process; this only gives clear messages.
	var res helper.SignalResult
	if err := s.Helper.Call(ctx, helper.OpSignalProc, helper.SignalParams{PID: req.PID, StartTicks: req.StartTicks, Signal: req.Signal}, &res); err != nil {
		s.auditReq(r, "action.end_process", target, "failed", err.Error())
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	target = fmt.Sprintf("%s (pid %d)", res.Name, res.PID)
	detail := "SIG" + strings.ToUpper(req.Signal)
	switch {
	case res.DryRun:
		detail += "; helper dry-run: no signal sent"
	case res.Exited:
		detail += "; exited"
	default:
		detail += "; still running"
	}
	s.auditReq(r, "action.end_process", target, "ok", detail)
	go s.Collectors.RunByName(context.Background(), "processes")
	writeJSON(w, 200, res)
}

var _ = sql.ErrNoRows
