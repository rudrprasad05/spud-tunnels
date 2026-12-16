// Package platform holds what differs between Linux (systemd) and macOS
// (launchd): system paths, service names and service manager commands.
package platform

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Darwin reports whether this build runs on macOS.
const Darwin = runtime.GOOS == "darwin"

const (
	agentLabel  = "com.spudshell.agent"
	helperLabel = "com.spudshell.helper"
)

var (
	// AgentUnit and HelperUnit are the service definition file names.
	AgentUnit  = pick("spudshell-agent.service", agentLabel+".plist")
	HelperUnit = pick("spudshell-helper.service", helperLabel+".plist")
	// UnitDir holds the service definitions.
	UnitDir = pick("/etc/systemd/system", "/Library/LaunchDaemons")
	// HelperSocket is the privileged helper's unix socket. macOS has no /run.
	HelperSocket = pick("/run/spudshell/helper.sock", "/var/run/spudshell/helper.sock")
	// UpdateDir holds self-update state and the previous version.
	UpdateDir = pick("/var/lib/spudshell-update", "/usr/local/var/spudshell-update")
)

func pick(linux, darwin string) string {
	if Darwin {
		return darwin
	}
	return linux
}

// Launchctl runs the subset of systemctl the updater uses on launchd:
// "is-active --quiet <unit>", "restart <unit>" and "daemon-reload".
// Restart reloads the plist from disk, so daemon-reload has nothing to do.
func Launchctl(ctx context.Context, args ...string) error {
	run := func(a ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "/bin/launchctl", a...).CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("launchctl %s: %s", strings.Join(a, " "), strings.TrimSpace(string(out)))
		}
		return string(out), nil
	}
	if len(args) == 0 {
		return fmt.Errorf("launchctl: no operation")
	}
	op, unit := args[0], args[len(args)-1]
	label := strings.TrimSuffix(unit, ".plist")
	target := "system/" + label
	switch op {
	case "daemon-reload":
		return nil
	case "is-active":
		out, err := run("print", target)
		if err != nil {
			return err
		}
		if !strings.Contains(out, "state = running") {
			return fmt.Errorf("%s is not running", label)
		}
		return nil
	case "restart":
		if _, err := run("enable", target); err != nil {
			return err
		}
		_, _ = run("bootout", target) // fails when not loaded, which is fine
		// bootout returns before launchd has finished removing the service.
		var err error
		for i := 0; i < 20; i++ {
			if _, err = run("bootstrap", "system", UnitDir+"/"+unit); err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		return err
	}
	return fmt.Errorf("launchctl: unsupported operation %q", op)
}
