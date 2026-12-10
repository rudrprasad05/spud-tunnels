// Package statedir resolves the one state directory used by every Spudshell
// binary (CLI, agent and helper). It never reads .env files, so the answer is
// the same whether or not a development environment file is loaded.
package statedir

import (
	"os"
	"path/filepath"
	"runtime"
)

// EnvVar overrides the state directory. It is the only knob.
const EnvVar = "SPUDSHELL_STATE_DIR"

// Resolve returns the state directory for this process.
//
//  1. $SPUDSHELL_STATE_DIR when set;
//  2. the system location when running as root (/var/lib/spudshell, or
//     /usr/local/var/spudshell on macOS);
//  3. the per-user config directory otherwise (development).
//
// The service account `spudshell` has no home directory, so the installer
// always sets the override or runs the agent as the system location owner.
func Resolve() string {
	if d := os.Getenv(EnvVar); d != "" {
		return d
	}
	return Default(os.Geteuid())
}

// Default is Resolve without the environment override.
func Default(euid int) string {
	if euid == 0 {
		if runtime.GOOS == "darwin" {
			return "/usr/local/var/spudshell"
		}
		return "/var/lib/spudshell"
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "spudshell")
	}
	return filepath.Join(os.TempDir(), "spudshell")
}

// Ensure resolves the directory and creates it (0700) when missing.
func Ensure() (string, error) {
	d := Resolve()
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, nil
}
