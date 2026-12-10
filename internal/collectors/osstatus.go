package collectors

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// PackageUpdate is read-only OS package information (OSS-002/003).
type PackageUpdate struct {
	Name      string `json:"name"`
	Available string `json:"available"`
	Security  bool   `json:"security"`
}

type OSStatus struct {
	Manager        string          `json:"packageManager"` // apt | dnf | none
	Pending        *int            `json:"pendingUpdates"`
	Security       *int            `json:"securityUpdates"`
	RebootRequired *bool           `json:"rebootRequired"`
	RebootNote     string          `json:"rebootNote,omitempty"`
	Packages       []PackageUpdate `json:"packages"`
	Timezone       string          `json:"timezone,omitempty"`
	NTPSynced      *bool           `json:"ntpSynced"`
	PackagesNote   string          `json:"packagesNote,omitempty"`
}

type OSUpdates struct{}

func (OSUpdates) Name() string             { return "os_status" }
func (OSUpdates) OptIn() string            { return "os_updates" }
func (OSUpdates) Interval() time.Duration  { return 30 * time.Minute }
func (OSUpdates) Platform() (bool, string) { return Linux() }
func (OSUpdates) Storage() Storage         { return Storage{SnapshotKinds: []string{"os_status"}} }

func run(ctx context.Context, d time.Duration, name string, args ...string) ([]byte, int, error) {
	c, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	cmd := exec.CommandContext(c, name, args...)
	out, err := cmd.Output()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		code = -1
	}
	return out, code, err
}

func have(name string) bool { _, err := exec.LookPath(name); return err == nil }

func (OSUpdates) Collect(ctx context.Context, env *Env) error {
	st := OSStatus{Manager: "none", Packages: []PackageUpdate{}}
	switch {
	case have("apt-get"):
		st.Manager = "apt"
		collectApt(ctx, &st)
	case have("dnf"):
		st.Manager = "dnf"
		collectDnf(ctx, &st)
	default:
		st.PackagesNote = "This distribution's package manager is not supported yet"
	}
	if have("timedatectl") {
		if b, _, err := run(ctx, 10*time.Second, "timedatectl", "show", "--property=Timezone", "--property=NTPSynchronized"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "Timezone="); ok {
					st.Timezone = v
				}
				if v, ok := strings.CutPrefix(l, "NTPSynchronized="); ok {
					synced := v == "yes"
					st.NTPSynced = &synced
				}
			}
		}
	}
	return SaveSnapshot(ctx, env.DB, env.Now().Unix(), "os_status", st)
}

func collectApt(ctx context.Context, st *OSStatus) {
	if _, err := os.Stat("/var/run/reboot-required"); err == nil {
		t := true
		st.RebootRequired = &t
	} else {
		f := false
		st.RebootRequired = &f
	}
	// A simulated upgrade changes nothing on disk.
	b, _, err := run(ctx, 60*time.Second, "apt-get", "-s", "upgrade")
	if err != nil {
		st.PackagesNote = "Could not read pending updates (apt-get failed)"
		return
	}
	n, sec := 0, 0
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "Inst ") {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		isSec := strings.Contains(l, "-security")
		pu := PackageUpdate{Name: f[1], Security: isSec}
		if i := strings.Index(l, "("); i >= 0 {
			pu.Available = strings.Fields(l[i+1:])[0]
		}
		n++
		if isSec {
			sec++
		}
		if len(st.Packages) < 200 {
			st.Packages = append(st.Packages, pu)
		}
	}
	st.Pending, st.Security = &n, &sec
}

func collectDnf(ctx context.Context, st *OSStatus) {
	// needs-restarting -r exits 1 when a reboot is needed.
	if _, code, err := run(ctx, 30*time.Second, "dnf", "needs-restarting", "-r"); err == nil || code == 1 {
		v := code == 1
		st.RebootRequired = &v
	} else {
		st.RebootNote = "Reboot status is unknown: install dnf-plugins-core (needs-restarting) to enable it"
	}
	// Cache-only so a status read never touches the network or changes anything.
	b, code, _ := run(ctx, 90*time.Second, "dnf", "-q", "--cacheonly", "check-update")
	if code != 0 && code != 100 {
		st.PackagesNote = "Could not read pending updates from the dnf cache; run `dnf makecache` or wait for the next scheduled refresh"
		return
	}
	secSet := map[string]bool{}
	if sb, _, err := run(ctx, 90*time.Second, "dnf", "-q", "--cacheonly", "updateinfo", "list", "--security"); err == nil {
		for _, l := range strings.Split(string(sb), "\n") {
			f := strings.Fields(l)
			if len(f) >= 3 {
				// "FEDORA-... Important/Sec. pkg-1.2-3.x86_64"
				secSet[pkgBase(f[len(f)-1])] = true
			}
		}
	}
	n, sec := 0, 0
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || !strings.Contains(f[0], ".") || strings.HasPrefix(l, "Obsoleting") {
			continue
		}
		name := f[0][:strings.LastIndex(f[0], ".")]
		isSec := secSet[name]
		n++
		if isSec {
			sec++
		}
		if len(st.Packages) < 200 {
			st.Packages = append(st.Packages, PackageUpdate{Name: name, Available: f[1], Security: isSec})
		}
	}
	st.Pending, st.Security = &n, &sec
}

// pkgBase turns name-version-release.arch into name.
func pkgBase(nevra string) string {
	if i := strings.LastIndex(nevra, "."); i > 0 {
		nevra = nevra[:i]
	}
	for k := 0; k < 2; k++ {
		if i := strings.LastIndex(nevra, "-"); i > 0 {
			nevra = nevra[:i]
		}
	}
	return nevra
}
