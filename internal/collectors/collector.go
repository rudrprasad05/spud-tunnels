// Package collectors holds the device data collectors. Each is a plugin: it
// declares its name, opt-in key, platform support, collection function and
// storage, and reports one of supported, unsupported, disabled or error. The
// UI renders those states from the report, never from assumptions.
package collectors

import (
	"context"
	"encoding/json"
	"log/slog"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
	"github.com/spud/spudshell/internal/transport"
)

type State string

const (
	Supported   State = "supported"
	Unsupported State = "unsupported"
	Disabled    State = "disabled"
	Error       State = "error"
)

// Storage declares what a collector stores, so disabling it can delete the
// data and quota enforcement knows what it covers.
type Storage struct {
	SeriesPrefixes []string `json:"seriesPrefixes,omitempty"`
	SnapshotKinds  []string `json:"snapshotKinds,omitempty"`
	Tables         []string `json:"tables,omitempty"`
}

// Env is what collectors may use.
type Env struct {
	DB        *store.DB
	Settings  *settings.Store
	Helper    helper.Caller
	Transport *transport.Mux
	Log       *slog.Logger
	Now       func() time.Time
	Version   string
	StateDir  string
}

type Collector interface {
	Name() string
	// OptIn is the settings key that enables this collector; "" means it is part
	// of the mandatory fleet visibility (MGT-001).
	OptIn() string
	Interval() time.Duration
	// Platform reports whether this host can run the collector at all.
	Platform() (ok bool, reason string)
	Storage() Storage
	Collect(ctx context.Context, env *Env) error
}

// Report is the per-collector status shown in the UI and diagnostics.
type Report struct {
	Name       string  `json:"name"`
	OptIn      string  `json:"optIn"`
	State      State   `json:"state"`
	Reason     string  `json:"reason,omitempty"`
	LastRun    int64   `json:"lastRun,omitempty"`
	DurationMs int64   `json:"durationMs,omitempty"`
	Storage    Storage `json:"storage"`
	Interval   int64   `json:"intervalSeconds"`
}

type Manager struct {
	Env  *Env
	list []Collector
	mu   sync.Mutex
	rep  map[string]Report
}

func NewManager(env *Env, cs ...Collector) *Manager {
	m := &Manager{Env: env, list: cs, rep: map[string]Report{}}
	for _, c := range cs {
		m.rep[c.Name()] = m.evaluate(context.Background(), c)
	}
	return m
}

// evaluate derives the state that does not need a run: unsupported / disabled.
func (m *Manager) evaluate(ctx context.Context, c Collector) Report {
	r := Report{Name: c.Name(), OptIn: c.OptIn(), Storage: c.Storage(), Interval: int64(c.Interval() / time.Second)}
	if ok, why := c.Platform(); !ok {
		r.State, r.Reason = Unsupported, why
		return r
	}
	if !m.Env.Settings.Get(ctx).On(c.OptIn()) {
		r.State, r.Reason = Disabled, "Collection is off for this device"
		return r
	}
	r.State = Supported
	return r
}

func (m *Manager) Get(name string) Collector {
	for _, c := range m.list {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

// Reports returns the current status of every collector.
func (m *Manager) Reports() []Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Report, 0, len(m.list))
	for _, c := range m.list {
		r := m.rep[c.Name()]
		base := m.evaluate(context.Background(), c)
		// Unsupported and disabled always reflect current platform/settings.
		if base.State == Unsupported || base.State == Disabled {
			base.LastRun, base.DurationMs = r.LastRun, r.DurationMs
			r = base
		} else if r.State == Unsupported || r.State == Disabled {
			r = base
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Report returns one collector's status.
func (m *Manager) Report(name string) (Report, bool) {
	for _, r := range m.Reports() {
		if r.Name == name {
			return r, true
		}
	}
	return Report{}, false
}

// RunOnce executes one collector now if it is supported and enabled.
func (m *Manager) RunOnce(ctx context.Context, c Collector) {
	base := m.evaluate(ctx, c)
	if base.State != Supported {
		m.mu.Lock()
		m.rep[c.Name()] = base
		m.mu.Unlock()
		m.persist(ctx, base)
		return
	}
	start := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	err := c.Collect(cctx, m.Env)
	cancel()
	base.LastRun = m.Env.Now().Unix()
	base.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		base.State, base.Reason = Error, err.Error()
		m.Env.Log.Warn("collector failed", "collector", c.Name(), "error", err)
	}
	m.mu.Lock()
	m.rep[c.Name()] = base
	m.mu.Unlock()
	m.persist(ctx, base)
}

func (m *Manager) persist(ctx context.Context, r Report) {
	_, _ = m.Env.DB.ExecContext(ctx, `INSERT INTO collector_status(name,state,reason,last_run,duration_ms) VALUES(?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET state=excluded.state,reason=excluded.reason,last_run=excluded.last_run,duration_ms=excluded.duration_ms`,
		r.Name, string(r.State), r.Reason, r.LastRun, r.DurationMs)
}

// RunByName triggers a collection immediately (used after opt-in changes).
func (m *Manager) RunByName(ctx context.Context, name string) {
	if c := m.Get(name); c != nil {
		m.RunOnce(ctx, c)
	}
}

// Run starts one goroutine per collector and blocks until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, c := range m.list {
		wg.Add(1)
		go func(c Collector) {
			defer wg.Done()
			// Stagger starts a little so the agent does not spike at boot.
			select {
			case <-time.After(time.Duration(len(c.Name())%5) * 400 * time.Millisecond):
			case <-ctx.Done():
				return
			}
			t := time.NewTicker(c.Interval())
			defer t.Stop()
			m.RunOnce(ctx, c)
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					m.RunOnce(ctx, c)
				}
			}
		}(c)
	}
	wg.Wait()
}

// Purge deletes everything a collector stored (MGT-004 "delete").
func (m *Manager) Purge(ctx context.Context, optIn string) error {
	for _, c := range m.list {
		if c.OptIn() != optIn || optIn == "" {
			continue
		}
		st := c.Storage()
		for _, p := range st.SeriesPrefixes {
			if _, err := m.Env.DB.ExecContext(ctx, `DELETE FROM series WHERE name LIKE ?`, p+"%"); err != nil {
				return err
			}
			if _, err := m.Env.DB.ExecContext(ctx, `DELETE FROM series_rollup WHERE name LIKE ?`, p+"%"); err != nil {
				return err
			}
		}
		for _, k := range st.SnapshotKinds {
			if _, err := m.Env.DB.ExecContext(ctx, `DELETE FROM snapshots WHERE kind=?`, k); err != nil {
				return err
			}
		}
		for _, t := range st.Tables {
			switch t { // fixed list, never caller-supplied
			case "logs", "security_events", "check_results":
				if _, err := m.Env.DB.ExecContext(ctx, `DELETE FROM `+t); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ---- shared helpers for implementations ------------------------------------

// Linux reports whether this is a Linux host.
func Linux() (bool, string) {
	if runtime.GOOS == "linux" {
		return true, ""
	}
	return false, "Not available on " + runtime.GOOS + " yet"
}

func Always() (bool, string) { return true, "" }

// SaveSnapshot stores a snapshot and trims old ones for the kind.
func SaveSnapshot(ctx context.Context, db *store.DB, ts int64, kind string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO snapshots(ts,kind,data) VALUES(?,?,?)`, ts, kind, string(b)); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `DELETE FROM snapshots WHERE kind=? AND id NOT IN (SELECT id FROM snapshots WHERE kind=? ORDER BY id DESC LIMIT 5)`, kind, kind)
	return err
}

// LatestSnapshot returns the newest snapshot of a kind and its timestamp.
func LatestSnapshot(ctx context.Context, db *store.DB, kind string, out any) (int64, bool) {
	var ts int64
	var data string
	if err := db.QueryRowContext(ctx, `SELECT ts,data FROM snapshots WHERE kind=? ORDER BY id DESC LIMIT 1`, kind).Scan(&ts, &data); err != nil {
		return 0, false
	}
	if json.Unmarshal([]byte(data), out) != nil {
		return 0, false
	}
	return ts, true
}

// Point is one raw series sample.
type Point struct {
	Name    string
	Subject string
	Value   float64
}

// AddSeries inserts raw samples in one transaction.
func AddSeries(ctx context.Context, db *store.DB, ts int64, pts []Point) error {
	if len(pts) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO series(ts,name,subject,value) VALUES(?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer st.Close()
	for _, p := range pts {
		if _, err := st.ExecContext(ctx, ts, p.Name, p.Subject, p.Value); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func FirstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}
