package helper

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Self-update only swaps binaries, so packages the installer adds must also be
// ensured here for devices installed by an older release. The helper runs as
// root and restarts after every update, which makes startup the right place.

// installRetry is how long to wait after a failed install before trying again,
// so a host without network access does not run the package manager on every
// helper restart.
const installRetry = 24 * time.Hour

// pkgInstall lists package managers in the order they are tried; "PKG" is
// replaced by the package name, which is the same on every one of them for
// the packages installed here (smartmontools, ethtool).
var pkgInstall = []struct {
	bin  string
	args [][]string
}{
	// --no-install-recommends: Debian recommends a mail server with smartmontools.
	{"apt-get", [][]string{{"update", "-qq"}, {"install", "-y", "-qq", "--no-install-recommends", "PKG"}}},
	{"dnf", [][]string{{"install", "-y", "-q", "PKG"}}},
	{"yum", [][]string{{"install", "-y", "-q", "PKG"}}},
	{"zypper", [][]string{{"--non-interactive", "-q", "install", "PKG"}}},
	{"pacman", [][]string{{"-S", "--noconfirm", "--needed", "PKG"}}},
	{"apk", [][]string{{"add", "-q", "PKG"}}},
}

// toolPackages maps tools the helper uses to the package that provides them.
var toolPackages = []struct{ tool, pkg, why string }{
	{"smartctl", "smartmontools", "disk health"},
	{"ethtool", "ethtool", "Wake-on-LAN"},
}

// EnsureTools installs the packages of missing tools. markerDir holds the
// time of the last failed attempt per package. It only logs: each feature
// reports its own "not installed" reason.
func EnsureTools(ctx context.Context, log *slog.Logger, markerDir string) {
	for _, t := range toolPackages {
		if findTool(t.tool) != "" {
			continue
		}
		marker := filepath.Join(markerDir, t.pkg+"-attempt")
		if st, err := os.Stat(marker); err == nil && time.Since(st.ModTime()) < installRetry {
			continue
		}
		log.Info(t.tool+" not found; installing "+t.pkg, "for", t.why)
		err := installPackage(ctx, t.pkg)
		if err == nil && findTool(t.tool) != "" {
			_ = os.Remove(marker)
			log.Info(t.pkg + " installed")
			continue
		}
		if err == nil {
			err = errors.New(t.tool + " still not found after install")
		}
		log.Warn("could not install "+t.pkg, "for", t.why, "err", err, "retryIn", installRetry.String())
		_ = os.MkdirAll(markerDir, 0o755)
		_ = os.WriteFile(marker, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644)
	}
}

// findTool looks a binary up on PATH and in the sbin directories, which are
// not on PATH for every service.
func findTool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range []string{"/usr/sbin", "/sbin"} {
		if _, err := os.Stat(filepath.Join(d, name)); err == nil {
			return filepath.Join(d, name)
		}
	}
	return ""
}

func installPackage(ctx context.Context, pkg string) error {
	for _, pm := range pkgInstall {
		if _, err := exec.LookPath(pm.bin); err != nil {
			continue
		}
		for _, tmpl := range pm.args {
			a := make([]string, len(tmpl))
			for i, x := range tmpl {
				if x == "PKG" {
					x = pkg
				}
				a[i] = x
			}
			// Not cancelled with the helper: killing dpkg midway leaves its
			// database locked. The timeout still bounds a hung run.
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
			cmd := exec.CommandContext(c, pm.bin, a...)
			cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			out, err := cmd.CombinedOutput()
			cancel()
			if err != nil {
				if len(out) > 500 {
					out = out[len(out)-500:]
				}
				return errors.New(pm.bin + " failed: " + err.Error() + ": " + string(out))
			}
		}
		return nil
	}
	return errors.New("no supported package manager found")
}
