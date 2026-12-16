package helper

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spud/spudshell/internal/platform"
	"github.com/spud/spudshell/internal/release"
)

// Update operations. The helper (root) performs the whole update itself: it
// does not trust anything the agent downloaded. The agent only asks for a
// version; the helper fetches the signed manifest, verifies it against the
// embedded release key, checks the artifact digest, swaps the binaries,
// restarts the agent, waits for it to report healthy and rolls back if not.
const (
	OpUpdateApply    = "update.apply"
	OpUpdateStatus   = "update.status"
	OpUpdateReady    = "update.ready"
	OpUpdateRollback = "update.rollback"
)

type UpdateApplyParams struct {
	Version string `json:"version"`
	// Force retries a version that previously failed its health gate.
	Force bool `json:"force,omitempty"`
}

type UpdateReadyParams struct {
	Version string `json:"version"`
}

// UpdateEvent is one entry of the update history.
type UpdateEvent struct {
	At      int64  `json:"at"`
	From    string `json:"from"`
	To      string `json:"to"`
	Outcome string `json:"outcome"` // installed | rolled_back | failed
	Error   string `json:"error,omitempty"`
}

// UpdateState is persisted in WorkDir/state.json.
type UpdateState struct {
	State      string        `json:"state"` // idle | running | installed | rolled_back | failed
	Phase      string        `json:"phase,omitempty"`
	Version    string        `json:"version,omitempty"`
	From       string        `json:"from,omitempty"`
	Error      string        `json:"error,omitempty"`
	StartedAt  int64         `json:"startedAt,omitempty"`
	FinishedAt int64         `json:"finishedAt,omitempty"`
	Bad        []string      `json:"badVersions"`
	History    []UpdateEvent `json:"history"`
	// Filled in on read.
	HelperVersion string `json:"helperVersion"`
	Supported     bool   `json:"supported"`
	Reason        string `json:"reason,omitempty"`
}

// Binaries every release artifact must contain.
var releaseBinaries = []string{"spudshell", "spudshell-agent", "spudshell-helper"}

// Unit files a release artifact may contain.
var releaseUnits = []string{platform.AgentUnit, platform.HelperUnit}

var AgentUnit = platform.AgentUnit

// Updater holds the paths and seams for self-update. Zero values fall back to
// production defaults.
type Updater struct {
	Version       string
	Log           *slog.Logger
	DryRun        bool
	BinDir        string // /usr/local/bin
	UnitDir       string // /etc/systemd/system
	WorkDir       string // /var/lib/spudshell-update
	Source        *release.Source
	Keys          []ed25519.PublicKey
	Now           func() time.Time
	Systemctl     func(ctx context.Context, args ...string) error
	RunVersion    func(ctx context.Context, bin string) (string, error)
	ReExec        func(bin string)
	HealthTimeout time.Duration
	Settle        time.Duration
	// AllowNonRoot lets tests run the updater against temporary directories.
	AllowNonRoot bool

	mu      sync.Mutex
	running bool
	ready   map[string]time.Time
	once    sync.Once
}

func (u *Updater) init() {
	u.once.Do(func() {
		if u.Log == nil {
			u.Log = slog.Default()
		}
		if u.BinDir == "" {
			u.BinDir = "/usr/local/bin"
		}
		if u.UnitDir == "" {
			u.UnitDir = platform.UnitDir
		}
		if u.WorkDir == "" {
			u.WorkDir = platform.UpdateDir
		}
		if u.Source == nil {
			u.Source = release.NewSource()
		}
		if u.Now == nil {
			u.Now = time.Now
		}
		if u.Systemctl == nil {
			u.Systemctl = func(ctx context.Context, args ...string) error {
				if platform.Darwin {
					return platform.Launchctl(ctx, args...)
				}
				out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
				if err != nil {
					return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
				}
				return nil
			}
		}
		if u.RunVersion == nil {
			u.RunVersion = func(ctx context.Context, bin string) (string, error) {
				out, err := exec.CommandContext(ctx, bin, "--version").CombinedOutput()
				return string(out), err
			}
		}
		if u.ReExec == nil {
			u.ReExec = func(bin string) {
				// Replace this process with the new helper. The listener is
				// close-on-exec; the new process recreates the socket.
				if err := syscall.Exec(bin, os.Args, os.Environ()); err != nil {
					u.Log.Error("could not restart into the new helper; exiting so the service manager restarts it", "error", err)
					os.Exit(75)
				}
			}
		}
		if u.HealthTimeout == 0 {
			u.HealthTimeout = 120 * time.Second
		}
		if u.Settle == 0 {
			u.Settle = 15 * time.Second
		}
		u.ready = map[string]time.Time{}
	})
}

func (u *Updater) supported() (bool, string) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return false, "Self-update is not available on " + runtime.GOOS + " yet."
	}
	if u.DryRun {
		return false, "The helper is in dry-run mode."
	}
	if os.Geteuid() != 0 && !u.AllowNonRoot {
		return false, "The helper is not running as root."
	}
	return true, ""
}

func (u *Updater) statePath() string { return filepath.Join(u.WorkDir, "state.json") }

func (u *Updater) load() UpdateState {
	st := UpdateState{State: "idle"}
	if b, err := os.ReadFile(u.statePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Bad == nil {
		st.Bad = []string{}
	}
	if st.History == nil {
		st.History = []UpdateEvent{}
	}
	return st
}

func (u *Updater) save(st UpdateState) {
	st.HelperVersion, st.Supported, st.Reason = "", false, ""
	if len(st.History) > 30 {
		st.History = st.History[len(st.History)-30:]
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.MkdirAll(u.WorkDir, 0o755); err != nil {
		u.Log.Error("cannot create the update directory", "error", err)
		return
	}
	if err := writeAtomic(u.statePath(), b, 0o644); err != nil {
		u.Log.Error("cannot save update state", "error", err)
	}
}

// Status returns the persisted state plus what this helper can do.
func (u *Updater) Status() UpdateState {
	u.init()
	u.mu.Lock()
	running := u.running
	u.mu.Unlock()
	st := u.load()
	if st.State == "running" && !running {
		// The helper restarted mid-update (for example the machine lost power).
		st.State, st.Error = "failed", "the update was interrupted"
	}
	st.HelperVersion = u.Version
	st.Supported, st.Reason = u.supported()
	return st
}

// Ready records that an agent of the given version started and is serving.
func (u *Updater) Ready(version string) {
	u.init()
	u.mu.Lock()
	u.ready[strings.TrimPrefix(version, "v")] = u.Now()
	u.mu.Unlock()
}

func (u *Updater) readySince(version string, since time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	t, ok := u.ready[strings.TrimPrefix(version, "v")]
	return ok && !t.Before(since)
}

// Apply validates the request and starts the update in the background.
func (u *Updater) Apply(p UpdateApplyParams) (UpdateState, error) {
	u.init()
	if ok, why := u.supported(); !ok {
		return UpdateState{}, fmt.Errorf("%w: %s", ErrRefused, why)
	}
	if _, ok := release.Parse(p.Version); !ok {
		return UpdateState{}, fmt.Errorf("%w: invalid version", ErrRefused)
	}
	if !release.Newer(p.Version, u.Version) {
		return UpdateState{}, fmt.Errorf("%w: %s is not newer than the installed %s (downgrades are refused)", ErrRefused, p.Version, u.Version)
	}
	st := u.load()
	if !p.Force {
		for _, b := range st.Bad {
			if b == p.Version {
				return UpdateState{}, fmt.Errorf("%w: %s failed its health check on this device before; retry with force", ErrRefused, p.Version)
			}
		}
	}
	if u.Keys == nil {
		ks, err := release.PublicKeys()
		if err != nil {
			return UpdateState{}, err
		}
		u.Keys = ks
	}
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return UpdateState{}, fmt.Errorf("%w: an update is already running", ErrRefused)
	}
	u.running = true
	u.mu.Unlock()
	st.State, st.Phase, st.Version, st.From, st.Error = "running", "downloading", p.Version, u.Version, ""
	st.StartedAt, st.FinishedAt = u.Now().Unix(), 0
	u.save(st)
	go u.run(p.Version)
	return u.Status(), nil
}

func (u *Updater) phase(p string) {
	st := u.load()
	st.Phase = p
	u.save(st)
	u.Log.Info("update", "phase", p)
}

func (u *Updater) finish(version, outcome string, err error) {
	st := u.load()
	st.State, st.Phase, st.FinishedAt = outcome, "", u.Now().Unix()
	st.Error = ""
	ev := UpdateEvent{At: st.FinishedAt, From: st.From, To: version, Outcome: outcome}
	if err != nil {
		st.Error, ev.Error = err.Error(), err.Error()
	}
	if outcome == "rolled_back" {
		st.Bad = append(st.Bad, version)
	}
	st.History = append(st.History, ev)
	u.save(st)
	u.mu.Lock()
	u.running = false
	u.mu.Unlock()
}

func (u *Updater) run(version string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	u.Log.Warn("update starting", "from", u.Version, "to", version)
	files, err := u.download(ctx, version)
	if err != nil {
		u.Log.Error("update failed before installing; nothing changed", "error", err)
		u.finish(version, "failed", err)
		return
	}
	agentWasActive := u.Systemctl(ctx, "is-active", "--quiet", AgentUnit) == nil
	u.phase("installing")
	if err := u.backup(); err != nil {
		u.finish(version, "failed", fmt.Errorf("could not back up the current version: %w", err))
		return
	}
	unitsChanged, err := u.install(files)
	if err == nil {
		err = u.healthGate(ctx, version, agentWasActive, unitsChanged)
	}
	if err != nil {
		u.Log.Error("update failed its health check; rolling back", "version", version, "error", err)
		if rerr := u.restore(ctx, agentWasActive); rerr != nil {
			err = fmt.Errorf("%v; rollback also failed: %v", err, rerr)
		}
		u.finish(version, "rolled_back", err)
		return
	}
	u.finish(version, "installed", nil)
	u.Log.Warn("update installed; restarting the helper", "version", version)
	time.Sleep(500 * time.Millisecond)
	u.ReExec(filepath.Join(u.BinDir, "spudshell-helper"))
}

// download fetches and verifies the release and returns the files to install.
func (u *Updater) download(ctx context.Context, version string) (map[string][]byte, error) {
	u.phase("verifying")
	man, err := u.Source.FetchManifest(ctx, version, u.Keys, u.Now())
	if err != nil {
		return nil, err
	}
	if !release.Newer(man.Version, u.Version) {
		return nil, errors.New("the signed release is not newer than the installed version")
	}
	plat := runtime.GOOS + "-" + runtime.GOARCH
	art, ok := man.Artifacts[plat]
	if !ok {
		return nil, fmt.Errorf("release %s has no build for %s", version, plat)
	}
	if strings.ContainsAny(art.File, "/\\") || art.File == "" {
		return nil, errors.New("the manifest names an invalid artifact")
	}
	u.phase("downloading")
	data, err := u.Source.Asset(ctx, version, art.File, 256<<20)
	if err != nil {
		return nil, err
	}
	if err := release.CheckDigest(data, art); err != nil {
		return nil, err
	}
	return extract(data)
}

// extract reads only the expected flat file names from the artifact.
func extract(data []byte) (map[string][]byte, error) {
	allowed := map[string]bool{}
	for _, n := range append(append([]string{}, releaseBinaries...), releaseUnits...) {
		allowed[n] = true
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the artifact is not a gzip archive")
	}
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("the artifact archive is corrupt")
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || !allowed[name] {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 200<<20))
		if err != nil {
			return nil, errors.New("the artifact archive is corrupt")
		}
		out[name] = b
	}
	for _, n := range releaseBinaries {
		if len(out[n]) == 0 {
			return nil, fmt.Errorf("the artifact is missing %s", n)
		}
	}
	return out, nil
}

func (u *Updater) prevDir() string { return filepath.Join(u.WorkDir, "prev") }

func (u *Updater) backup() error {
	dir := u.prevDir()
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, n := range releaseBinaries {
		if err := copyFile(filepath.Join(u.BinDir, n), filepath.Join(dir, n), 0o755); err != nil {
			return err
		}
	}
	for _, n := range releaseUnits {
		if _, err := os.Stat(filepath.Join(u.UnitDir, n)); err == nil {
			if err := copyFile(filepath.Join(u.UnitDir, n), filepath.Join(dir, n), 0o644); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(dir, "version"), []byte(u.Version), 0o600)
}

// install writes the new files atomically and reports whether unit files changed.
func (u *Updater) install(files map[string][]byte) (bool, error) {
	for _, n := range releaseBinaries {
		if err := writeAtomic(filepath.Join(u.BinDir, n), files[n], 0o755); err != nil {
			return false, err
		}
	}
	changed := false
	for _, n := range releaseUnits {
		b, ok := files[n]
		if !ok {
			continue
		}
		cur, _ := os.ReadFile(filepath.Join(u.UnitDir, n))
		if bytes.Equal(cur, b) {
			continue
		}
		if err := writeAtomic(filepath.Join(u.UnitDir, n), b, 0o644); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

func (u *Updater) healthGate(ctx context.Context, version string, agentWasActive, unitsChanged bool) error {
	u.phase("health-check")
	want := strings.TrimPrefix(version, "v")
	for _, n := range releaseBinaries {
		out, err := u.RunVersion(ctx, filepath.Join(u.BinDir, n))
		if err != nil || !strings.Contains(out, want) {
			return fmt.Errorf("the new %s does not run or reports the wrong version", n)
		}
	}
	if unitsChanged {
		if err := u.Systemctl(ctx, "daemon-reload"); err != nil {
			return err
		}
	}
	if !agentWasActive {
		return nil // nothing to restart (for example before `spudshell init`)
	}
	since := u.Now()
	if err := u.Systemctl(ctx, "restart", AgentUnit); err != nil {
		return err
	}
	deadline := time.Now().Add(u.HealthTimeout)
	for !u.readySince(version, since) {
		if time.Now().After(deadline) {
			return errors.New("the new agent did not report healthy in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(u.Settle):
	}
	if err := u.Systemctl(ctx, "is-active", "--quiet", AgentUnit); err != nil {
		return errors.New("the new agent stopped shortly after starting")
	}
	return nil
}

func (u *Updater) restore(ctx context.Context, agentWasActive bool) error {
	dir := u.prevDir()
	for _, n := range releaseBinaries {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return err
		}
		if err := writeAtomic(filepath.Join(u.BinDir, n), b, 0o755); err != nil {
			return err
		}
	}
	for _, n := range releaseUnits {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			_ = writeAtomic(filepath.Join(u.UnitDir, n), b, 0o644)
		}
	}
	_ = u.Systemctl(ctx, "daemon-reload")
	if agentWasActive {
		return u.Systemctl(ctx, "restart", AgentUnit)
	}
	return nil
}

// Rollback restores the previous version on the owner's request.
func (u *Updater) Rollback(ctx context.Context) (UpdateState, error) {
	u.init()
	if ok, why := u.supported(); !ok {
		return UpdateState{}, fmt.Errorf("%w: %s", ErrRefused, why)
	}
	prev, err := os.ReadFile(filepath.Join(u.prevDir(), "version"))
	if err != nil {
		return UpdateState{}, fmt.Errorf("%w: there is no previous version to roll back to", ErrRefused)
	}
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return UpdateState{}, fmt.Errorf("%w: an update is running", ErrRefused)
	}
	u.running = true
	u.mu.Unlock()
	active := u.Systemctl(ctx, "is-active", "--quiet", AgentUnit) == nil
	err = u.restore(ctx, active)
	st := u.load()
	st.State, st.Phase, st.FinishedAt = "rolled_back", "", u.Now().Unix()
	st.Bad = append(st.Bad, u.Version)
	ev := UpdateEvent{At: st.FinishedAt, From: u.Version, To: string(prev), Outcome: "rolled_back", Error: "rolled back by the owner"}
	if err != nil {
		ev.Error = err.Error()
	}
	st.History = append(st.History, ev)
	u.save(st)
	u.mu.Lock()
	u.running = false
	u.mu.Unlock()
	if err != nil {
		return u.Status(), err
	}
	go func() { time.Sleep(time.Second); u.ReExec(filepath.Join(u.BinDir, "spudshell-helper")) }()
	return u.Status(), nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeAtomic(dst, b, mode)
}

// writeAtomic writes to a temporary file in the same directory, syncs it and
// renames it over the target, so a running binary is replaced, not modified.
func writeAtomic(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".new-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
