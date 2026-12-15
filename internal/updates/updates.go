// Package updates is the agent side of self-update: it checks the release
// channel, shows the status, and asks the privileged helper to install a
// newer version. The helper downloads and verifies the signed release itself,
// swaps the binaries, health-checks the restarted agent and rolls back on
// failure (see internal/helper/update.go).
package updates

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/release"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
)

type Status struct {
	Installed        string               `json:"installedVersion"`
	Channel          string               `json:"channel"`
	Latest           string               `json:"latestVersion,omitempty"`
	LatestURL        string               `json:"latestUrl,omitempty"`
	Published        string               `json:"publishedAt,omitempty"`
	CheckedAt        int64                `json:"lastChecked,omitempty"`
	LastError        string               `json:"lastError,omitempty"`
	UpdateAvailable  bool                 `json:"updateAvailable"`
	InstallAvailable bool                 `json:"installAvailable"`
	InstallNote      string               `json:"installNote"`
	AutoUpdate       bool                 `json:"autoUpdate"`
	DelayHours       int                  `json:"delayHours"`
	NextAutoInstall  int64                `json:"nextAutoInstall,omitempty"`
	Install          *helper.UpdateState  `json:"install,omitempty"`
	History          []helper.UpdateEvent `json:"history"`
}

type Checker struct {
	DB       *store.DB
	Version  string
	Source   *release.Source
	Helper   helper.Caller
	Settings *settings.Store
	Log      *slog.Logger
	Now      func() time.Time
	// Interval between automatic checks (default 1 hour, with jitter).
	Interval time.Duration
}

func New(db *store.DB, version string) *Checker {
	return &Checker{DB: db, Version: version, Source: release.NewSource(), Now: time.Now, Interval: time.Hour}
}

func (c *Checker) helperState(ctx context.Context) (*helper.UpdateState, error) {
	if c.Helper == nil {
		return nil, helper.ErrUnavailable
	}
	var st helper.UpdateState
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.Helper.Call(hctx, helper.OpUpdateStatus, struct{}{}, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Status reads the stored check result and the helper's install state.
func (c *Checker) Status(ctx context.Context, channel string) Status {
	s := Status{Installed: c.Version, Channel: channel, History: []helper.UpdateEvent{}}
	var ch string
	_ = c.DB.QueryRowContext(ctx, `SELECT checked_at,channel,latest,url,published,error FROM update_status WHERE id=1`).Scan(&s.CheckedAt, &ch, &s.Latest, &s.LatestURL, &s.Published, &s.LastError)
	if ch != channel && s.CheckedAt > 0 {
		// The channel changed since the last check; the stored result is not for it.
		s.Latest, s.LatestURL, s.Published, s.CheckedAt = "", "", "", 0
	}
	s.UpdateAvailable = s.Latest != "" && release.Newer(s.Latest, c.Version)
	if c.Settings != nil {
		cfg := c.Settings.Get(ctx)
		s.AutoUpdate, s.DelayHours = cfg.AutoUpdate, cfg.UpdateDelayHours
	}
	hs, err := c.helperState(ctx)
	switch {
	case err != nil:
		s.InstallNote = "The privileged helper is not reachable, so updates cannot be installed. Start spudshell-helper."
	case !hs.Supported:
		s.InstallNote = hs.Reason
		s.Install, s.History = hs, hs.History
	default:
		s.Install, s.History = hs, hs.History
		s.InstallAvailable = true
		s.InstallNote = "Updates are signed, verified by the helper, health-checked and rolled back automatically if the new version fails."
	}
	if s.UpdateAvailable && s.AutoUpdate && s.InstallAvailable {
		if t, ok := c.dueAt(s.Published, s.DelayHours); ok {
			s.NextAutoInstall = t.Unix()
		}
	}
	return s
}

func (c *Checker) dueAt(published string, delayHours int) (time.Time, bool) {
	p, err := time.Parse(time.RFC3339, published)
	if err != nil {
		return time.Time{}, false
	}
	return p.Add(time.Duration(delayHours) * time.Hour), true
}

// Check fetches the release list. No device identifiers are sent (UPD-001).
func (c *Checker) Check(ctx context.Context, channel string) (Status, error) {
	rels, err := c.Source.List(ctx)
	now := c.Now().Unix()
	if err != nil {
		_, _ = c.DB.ExecContext(ctx, `UPDATE update_status SET checked_at=?,channel=?,error=? WHERE id=1`, now, channel, err.Error())
		return c.Status(ctx, channel), err
	}
	best, _ := release.Latest(rels, channel)
	_, err = c.DB.ExecContext(ctx, `UPDATE update_status SET checked_at=?,channel=?,latest=?,url=?,published=?,error='' WHERE id=1`, now, channel, best.Tag, best.HTMLURL, best.PublishedAt)
	return c.Status(ctx, channel), err
}

var ErrNothing = errors.New("no newer version is available")

// Install asks the helper to install the latest known version.
func (c *Checker) Install(ctx context.Context, channel string, force bool) (Status, error) {
	st := c.Status(ctx, channel)
	if !st.UpdateAvailable {
		return st, ErrNothing
	}
	if !st.InstallAvailable {
		return st, errors.New(st.InstallNote)
	}
	var hs helper.UpdateState
	if err := c.Helper.Call(ctx, helper.OpUpdateApply, helper.UpdateApplyParams{Version: st.Latest, Force: force}, &hs); err != nil {
		return st, err
	}
	return c.Status(ctx, channel), nil
}

// Rollback asks the helper to restore the previous version.
func (c *Checker) Rollback(ctx context.Context) error {
	if c.Helper == nil {
		return helper.ErrUnavailable
	}
	return c.Helper.Call(ctx, helper.OpUpdateRollback, struct{}{}, nil)
}

// ReportReady tells the helper this agent started; the helper's health gate
// waits for it after an update. It retries while the helper restarts.
func (c *Checker) ReportReady(ctx context.Context) {
	if c.Helper == nil {
		return
	}
	for i := 0; i < 30; i++ {
		hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := c.Helper.Call(hctx, helper.OpUpdateReady, helper.UpdateReadyParams{Version: c.Version}, nil)
		cancel()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// autoInstall installs the latest version when automatic updates are on, the
// per-device delay (soak) has passed and the version has not failed here before.
func (c *Checker) autoInstall(ctx context.Context, channel string) {
	st := c.Status(ctx, channel)
	if !st.UpdateAvailable || !st.AutoUpdate || !st.InstallAvailable || st.Install == nil || st.Install.State == "running" {
		return
	}
	for _, b := range st.Install.Bad {
		if b == st.Latest {
			return
		}
	}
	if due, ok := c.dueAt(st.Published, st.DelayHours); !ok || c.Now().Before(due) {
		return
	}
	if c.Log != nil {
		c.Log.Info("installing update automatically", "from", c.Version, "to", st.Latest)
	}
	var hs helper.UpdateState
	if err := c.Helper.Call(ctx, helper.OpUpdateApply, helper.UpdateApplyParams{Version: st.Latest}, &hs); err != nil && c.Log != nil {
		c.Log.Warn("automatic update could not start", "error", err)
	}
}

// Run checks every Interval (jittered ±25%) and installs automatically.
func (c *Checker) Run(ctx context.Context, channel func() string) {
	// First check soon after start, so a fresh install sees releases quickly.
	wait := time.Duration(30+rand.IntN(60)) * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		ch := channel()
		_, _ = c.Check(ctx, ch)
		c.autoInstall(ctx, ch)
		iv := c.Interval
		if iv <= 0 {
			iv = time.Hour
		}
		wait = iv*3/4 + time.Duration(rand.Int64N(int64(iv/2)))
	}
}

// Newer is kept for callers that compare versions.
func Newer(a, b string) bool { return release.Newer(a, b) }
