// Package alerts evaluates device-local alert rules and keeps incident state
// (ALR, device-local part). Delivery is deliberately separate: the evaluator
// returns transitions and a Notifier (added in milestone M6) consumes them.
package alerts

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/store"
)

type Severity string

const (
	Info     Severity = "info"
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

// Rule describes one built-in rule for the UI.
type Rule struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Source      string   `json:"source"` // opt-in key whose data feeds it
	Threshold   *float64 `json:"threshold,omitempty"`
	ForSeconds  int      `json:"forSeconds,omitempty"`
}

func f(v float64) *float64 { return &v }

// Rules is the built-in rule set. Thresholds are Phase 1 defaults.
var Rules = []Rule{
	{"disk_usage", "Disk usage", "A filesystem is at or above 90% used (critical at 95%).", "metrics", f(90), 0},
	{"cpu_high", "CPU", "CPU stays at or above 90% for 10 minutes.", "metrics", f(90), 600},
	{"memory_high", "Memory", "Memory use stays at or above 90% for 10 minutes.", "metrics", f(90), 600},
	{"temperature_high", "Temperature", "A temperature sensor is at or above 85 °C.", "metrics", f(85), 0},
	{"container_down", "Containers", "A container is stopped, restarting or unhealthy.", "docker", nil, 0},
	{"unit_failed", "Systemd units", "A unit is in the failed state.", "services", nil, 0},
	{"check_failing", "Health checks", "A health check is failing.", "services", nil, 0},
	{"cert_expiry", "Certificate expiry", "A certificate is within its warning or failure window.", "services", nil, 0},
	{"disk_health", "Disk health", "SMART/NVMe health failed or the disk is worn out.", "disk_health", nil, 0},
	{"reboot_required", "Reboot required", "Updates are installed but a reboot is pending.", "os_updates", nil, 0},
	{"update_failed", "Spudshell update failed", "The last automatic update failed or failed its health check and was rolled back. The release is held back on this device.", "", nil, 0},
	{"device_offline", "Device offline", "Another device in the fleet stopped answering. Exactly one online device (the one with the lowest ID) raises it.", "", nil, 0},
}

// PeerView is what the evaluator needs to know about another device.
type PeerView struct {
	ID, Name string
	Online   bool // reachable from here, or seen by another peer
	Offline  bool // not seen by anyone for longer than the offline threshold
	LastSeen int64
}

// Finding is one condition that is currently true.
type Finding struct {
	Rule     string
	Subject  string
	Severity Severity
	Message  string
	Value    *float64
}

type Incident struct {
	ID         int64    `json:"id"`
	Rule       string   `json:"rule"`
	Subject    string   `json:"subject,omitempty"`
	Severity   Severity `json:"severity"`
	State      string   `json:"state"` // firing | resolved
	Message    string   `json:"message"`
	Since      int64    `json:"since"`
	ResolvedAt int64    `json:"resolvedAt,omitempty"`
	Value      *float64 `json:"value,omitempty"`
}

// Transition is what a Notifier receives.
type Transition struct {
	Incident Incident
	Kind     string // opened | resolved | changed
}

type Evaluator struct {
	Env *collectors.Env
	// OnTransition is the seam for delivery (M6). Nil in this milestone.
	OnTransition func(context.Context, Transition)
	Now          func() time.Time
	// Fleet reports this device's ID and the other devices. Nil disables
	// the device_offline rule.
	Fleet func(ctx context.Context) (self string, peers []PeerView)
}

const freshness = 5 * time.Minute

func (e *Evaluator) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return e.Env.Now()
}

// Evaluate computes findings from stored data and reconciles incidents.
func (e *Evaluator) Evaluate(ctx context.Context) ([]Transition, error) {
	cfg := e.Env.Settings.Get(ctx)
	findings := []Finding{}
	evaluated := map[string]bool{}
	var tel collectors.Telemetry
	if cfg.On("metrics") {
		if ts, ok := collectors.LatestSnapshot(ctx, e.Env.DB, "telemetry", &tel); ok && e.fresh(ts) {
			evaluated["disk_usage"], evaluated["temperature_high"] = true, true
			findings = append(findings, diskFindings(tel)...)
			findings = append(findings, tempFindings(tel)...)
			evaluated["cpu_high"], evaluated["memory_high"] = true, true
			findings = append(findings, e.sustained(ctx, "cpu_high", collectors.SeriesCPU, "CPU", 90, 600)...)
			findings = append(findings, e.sustained(ctx, "memory_high", collectors.SeriesMemUsage, "Memory", 90, 600)...)
		}
	}
	if cfg.On("docker") {
		var d collectors.DockerSnapshot
		if ts, ok := collectors.LatestSnapshot(ctx, e.Env.DB, "docker", &d); ok && e.fresh(ts) {
			evaluated["container_down"] = true
			for _, c := range d.Containers {
				if c.State != "running" && c.State != "created" || c.Health == "unhealthy" {
					findings = append(findings, Finding{"container_down", c.Name, Warning, fmt.Sprintf("Container %s is %s", c.Name, firstNonEmpty(c.Health, c.State)), nil})
				}
			}
		}
	}
	if cfg.On("services") {
		var u collectors.UnitsSnapshot
		if ts, ok := collectors.LatestSnapshot(ctx, e.Env.DB, "units", &u); ok && e.fresh(ts) {
			evaluated["unit_failed"] = true
			for _, x := range u.Units {
				if x.Failed || (x.Watched && x.Active != "active" && x.Load != "not-found") {
					sev := Warning
					if x.Watched {
						sev = Critical
					}
					findings = append(findings, Finding{"unit_failed", x.Name, sev, fmt.Sprintf("Unit %s is %s (%s)", x.Name, x.Active, x.Sub), nil})
				}
			}
		}
		evaluated["check_failing"], evaluated["cert_expiry"] = true, true
		findings = append(findings, e.checkFindings(ctx)...)
	}
	if cfg.On("disk_health") {
		var ds []helper.DiskHealth
		if ts, ok := collectors.LatestSnapshot(ctx, e.Env.DB, "disk_health", &ds); ok && e.fresh(ts) {
			evaluated["disk_health"] = true
			for _, d := range ds {
				if !d.Supported {
					continue
				}
				if d.Passed != nil && !*d.Passed {
					findings = append(findings, Finding{"disk_health", d.Device, Critical, fmt.Sprintf("Disk %s reports SMART health FAILED", d.Device), nil})
				} else if d.PercentUsed != nil && *d.PercentUsed >= 90 {
					v := float64(*d.PercentUsed)
					findings = append(findings, Finding{"disk_health", d.Device, Warning, fmt.Sprintf("Disk %s has used %d%% of its rated endurance", d.Device, *d.PercentUsed), &v})
				} else if d.Pending != nil && *d.Pending > 0 || d.Uncorrect != nil && *d.Uncorrect > 0 {
					findings = append(findings, Finding{"disk_health", d.Device, Warning, fmt.Sprintf("Disk %s has pending or uncorrectable sectors", d.Device), nil})
				}
			}
		}
	}
	if cfg.On("os_updates") {
		var o collectors.OSStatus
		if ts, ok := collectors.LatestSnapshot(ctx, e.Env.DB, "os_status", &o); ok && e.fresh(ts, 2*time.Hour) {
			evaluated["reboot_required"] = true
			if o.RebootRequired != nil && *o.RebootRequired {
				findings = append(findings, Finding{"reboot_required", "", Warning, "A reboot is required to finish installing updates", nil})
			}
		}
	}
	if e.Env.Helper != nil {
		var st helper.UpdateState
		hctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := e.Env.Helper.Call(hctx, helper.OpUpdateStatus, struct{}{}, &st)
		cancel()
		if err == nil {
			evaluated["update_failed"] = true
			if st.State == "rolled_back" || st.State == "failed" {
				what := "failed"
				if st.State == "rolled_back" {
					what = "was rolled back"
				}
				findings = append(findings, Finding{"update_failed", st.Version, Warning, fmt.Sprintf("Update to Spudshell %s %s: %s", st.Version, what, st.Error), nil})
			}
		}
	}
	if e.Fleet != nil {
		self, peers := e.Fleet(ctx)
		leader := true
		for _, p := range peers {
			if p.Online && p.ID < self {
				leader = false
			}
		}
		if leader {
			evaluated["device_offline"] = true
			for _, p := range peers {
				if p.Offline {
					msg := fmt.Sprintf("Device %s is offline", p.Name)
					if p.LastSeen > 0 {
						msg += fmt.Sprintf(" (last seen %s)", time.Unix(p.LastSeen, 0).UTC().Format("2006-01-02 15:04 UTC"))
					}
					findings = append(findings, Finding{"device_offline", p.Name, Critical, msg, nil})
				}
			}
		} else {
			// Another device is responsible now; drop ours without emailing.
			_, _ = e.Env.DB.ExecContext(ctx, `UPDATE incidents SET state='resolved',resolved_at=? WHERE rule='device_offline' AND state='firing'`, e.now().Unix())
		}
	}
	// Rules whose source is off resolve their incidents (nothing is left firing
	// on data that is no longer collected).
	disabled := map[string]bool{}
	for _, r := range Rules {
		if !cfg.On(r.Source) {
			disabled[r.ID] = true
		}
	}
	return e.reconcile(ctx, findings, evaluated, disabled)
}

func (e *Evaluator) fresh(ts int64, within ...time.Duration) bool {
	w := freshness
	if len(within) > 0 {
		w = within[0]
	}
	return e.now().Sub(time.Unix(ts, 0)) <= w
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func diskFindings(t collectors.Telemetry) []Finding {
	var out []Finding
	for _, s := range t.Storage {
		v := s.UsagePercent
		switch {
		case v >= 95:
			out = append(out, Finding{"disk_usage", s.MountPoint, Critical, fmt.Sprintf("%s is %.0f%% full", s.MountPoint, v), &v})
		case v >= 90:
			out = append(out, Finding{"disk_usage", s.MountPoint, Warning, fmt.Sprintf("%s is %.0f%% full", s.MountPoint, v), &v})
		}
	}
	return out
}

func tempFindings(t collectors.Telemetry) []Finding {
	var out []Finding
	for _, s := range t.Temperatures {
		if s.ValueCelsius >= 85 {
			v := s.ValueCelsius
			sev := Warning
			if v >= 95 {
				sev = Critical
			}
			out = append(out, Finding{"temperature_high", s.Name, sev, fmt.Sprintf("%s is at %.0f °C", s.Name, v), &v})
		}
	}
	return out
}

// sustained fires when every sample over the window is at or above the
// threshold and the samples cover most of the window.
func (e *Evaluator) sustained(ctx context.Context, rule, series, label string, threshold float64, forSec int) []Finding {
	now := e.now()
	win := time.Duration(forSec) * time.Second
	out, _, err := collectors.QuerySeries(ctx, e.Env.DB, []string{series}, "", now.Add(-win), now)
	if err != nil || len(out) == 0 || len(out[0].Points) < 3 {
		return nil
	}
	pts := out[0].Points
	if pts[len(pts)-1][0]-pts[0][0] < win.Seconds()*0.8 {
		return nil
	}
	var sum float64
	for _, p := range pts {
		if p[1] < threshold {
			return nil
		}
		sum += p[1]
	}
	avg := sum / float64(len(pts))
	return []Finding{{rule, "", Warning, fmt.Sprintf("%s has been at or above %.0f%% for %d minutes (now %.0f%%)", label, threshold, forSec/60, avg), &avg}}
}

func (e *Evaluator) checkFindings(ctx context.Context) []Finding {
	list, err := collectors.ListChecks(ctx, e.Env)
	if err != nil {
		return nil
	}
	res, _ := collectors.LatestResults(ctx, e.Env)
	var out []Finding
	for _, c := range list {
		r, ok := res[c.ID]
		if !c.Enabled || !ok {
			continue
		}
		if c.Type == "tls" && r.Value != nil && (r.State == "warning" || (r.State == "failing" && *r.Value <= float64(c.FailDays))) {
			sev := Warning
			if r.State == "failing" {
				sev = Critical
			}
			out = append(out, Finding{"cert_expiry", c.Name, sev, fmt.Sprintf("%s: %s", c.Name, r.Detail), r.Value})
			continue
		}
		if r.State == "failing" {
			out = append(out, Finding{"check_failing", c.Name, Critical, fmt.Sprintf("%s is failing: %s", c.Name, r.Detail), nil})
		}
	}
	return out
}

// reconcile opens, updates and resolves incidents, keyed by (rule, subject).
func (e *Evaluator) reconcile(ctx context.Context, findings []Finding, evaluated, disabled map[string]bool) ([]Transition, error) {
	db := e.Env.DB
	now := e.now().Unix()
	current, err := ListIncidents(ctx, db, true, 0)
	if err != nil {
		return nil, err
	}
	have := map[string]Incident{}
	for _, i := range current {
		have[i.Rule+"\x00"+i.Subject] = i
	}
	var out []Transition
	seen := map[string]bool{}
	for _, fd := range findings {
		k := fd.Rule + "\x00" + fd.Subject
		seen[k] = true
		if inc, ok := have[k]; ok {
			if inc.Severity != fd.Severity || inc.Message != fd.Message {
				_, _ = db.ExecContext(ctx, `UPDATE incidents SET severity=?,message=?,last_value=? WHERE id=?`, string(fd.Severity), fd.Message, fd.Value, inc.ID)
				inc.Severity, inc.Message, inc.Value = fd.Severity, fd.Message, fd.Value
				if inc.Severity != fd.Severity {
					out = append(out, Transition{inc, "changed"})
				}
			}
			continue
		}
		r, err := db.ExecContext(ctx, `INSERT INTO incidents(rule,subject,severity,state,message,since,last_value) VALUES(?,?,?,?,?,?,?)`, fd.Rule, fd.Subject, string(fd.Severity), "firing", fd.Message, now, fd.Value)
		if err != nil {
			return out, err
		}
		id, _ := r.LastInsertId()
		out = append(out, Transition{Incident{ID: id, Rule: fd.Rule, Subject: fd.Subject, Severity: fd.Severity, State: "firing", Message: fd.Message, Since: now, Value: fd.Value}, "opened"})
	}
	for k, inc := range have {
		if seen[k] || !(evaluated[inc.Rule] || disabled[inc.Rule]) {
			continue
		}
		_, _ = db.ExecContext(ctx, `UPDATE incidents SET state='resolved',resolved_at=? WHERE id=?`, now, inc.ID)
		inc.State, inc.ResolvedAt = "resolved", now
		out = append(out, Transition{inc, "resolved"})
	}
	if e.OnTransition != nil {
		for _, t := range out {
			e.OnTransition(ctx, t)
		}
	}
	return out, nil
}

// ListIncidents returns firing incidents (firingOnly) or recent history.
func ListIncidents(ctx context.Context, db *store.DB, firingOnly bool, limit int) ([]Incident, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,rule,subject,severity,state,message,since,resolved_at,last_value FROM incidents`
	if firingOnly {
		q += ` WHERE state='firing'`
	}
	q += ` ORDER BY CASE state WHEN 'firing' THEN 0 ELSE 1 END, since DESC LIMIT ?`
	rows, err := db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Incident{}
	for rows.Next() {
		var i Incident
		var sev string
		var v *float64
		if err := rows.Scan(&i.ID, &i.Rule, &i.Subject, &sev, &i.State, &i.Message, &i.Since, &i.ResolvedAt, &v); err != nil {
			return nil, err
		}
		i.Severity, i.Value = Severity(sev), v
		out = append(out, i)
	}
	sort.SliceStable(out, func(a, b int) bool { return false })
	return out, rows.Err()
}

// Run evaluates every 30 seconds.
func (e *Evaluator) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := e.Evaluate(ctx); err != nil {
				e.Env.Log.Warn("alert evaluation failed", "error", err)
			}
		}
	}
}
