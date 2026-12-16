package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/platform"
	"github.com/spud/spudshell/internal/release"
	"github.com/spud/spudshell/internal/statedir"
)

func helperCall(op string, params, result any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return helper.NewClient("").Call(ctx, op, params, result)
}

func printUpdateState(st helper.UpdateState) {
	fmt.Printf("installed:  %s\n", st.HelperVersion)
	fmt.Printf("state:      %s", st.State)
	if st.Phase != "" {
		fmt.Printf(" (%s)", st.Phase)
	}
	fmt.Println()
	if st.Version != "" {
		fmt.Printf("last:       %s -> %s\n", st.From, st.Version)
	}
	if st.Error != "" {
		fmt.Printf("error:      %s\n", st.Error)
	}
	if !st.Supported {
		fmt.Printf("note:       %s\n", st.Reason)
	}
	if len(st.Bad) > 0 {
		fmt.Printf("held back:  %v (failed their health check here; use apply --force to retry)\n", st.Bad)
	}
	for _, h := range st.History {
		line := fmt.Sprintf("  %s  %s -> %s  %s", time.Unix(h.At, 0).Format("2006-01-02 15:04"), h.From, h.To, h.Outcome)
		if h.Error != "" {
			line += "  (" + h.Error + ")"
		}
		fmt.Println(line)
	}
}

func cmdUpdate(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "status":
		var st helper.UpdateState
		if err := helperCall(helper.OpUpdateStatus, struct{}{}, &st); err != nil {
			return err
		}
		printUpdateState(st)
		return nil
	case "check":
		fs := flag.NewFlagSet("update check", flag.ExitOnError)
		ch := fs.String("channel", "stable", "stable or prerelease")
		_ = fs.Parse(args)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rels, err := release.NewSource().List(ctx)
		if err != nil {
			return err
		}
		l, ok := release.Latest(rels, *ch)
		if !ok {
			fmt.Println("no releases on the", *ch, "channel")
			return nil
		}
		fmt.Printf("installed %s, latest %s (%s)\n", version, l.Tag, l.PublishedAt)
		if release.Newer(l.Tag, version) {
			fmt.Println("an update is available: sudo spudshell update apply")
		} else {
			fmt.Println("up to date")
		}
		return nil
	case "apply":
		if err := requireRoot(); err != nil {
			return err
		}
		fs := flag.NewFlagSet("update apply", flag.ExitOnError)
		force := fs.Bool("force", false, "retry a version that failed its health check on this device")
		ch := fs.String("channel", "stable", "stable or prerelease, when no version is given")
		_ = fs.Parse(args)
		v := fs.Arg(0)
		if v == "" {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			rels, err := release.NewSource().List(ctx)
			cancel()
			if err != nil {
				return err
			}
			l, ok := release.Latest(rels, *ch)
			if !ok || !release.Newer(l.Tag, version) {
				fmt.Println("already up to date")
				return nil
			}
			v = l.Tag
		}
		var st helper.UpdateState
		if err := helperCall(helper.OpUpdateApply, helper.UpdateApplyParams{Version: v, Force: *force}, &st); err != nil {
			return err
		}
		fmt.Printf("updating to %s ", v)
		deadline := time.Now().Add(15 * time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			var cur helper.UpdateState
			if err := helperCall(helper.OpUpdateStatus, struct{}{}, &cur); err != nil {
				fmt.Print(".") // the helper restarts at the end of an update
				continue
			}
			if cur.State == "running" {
				fmt.Print(".")
				continue
			}
			fmt.Println()
			printUpdateState(cur)
			if cur.State != "installed" {
				return errors.New("the update did not complete")
			}
			return nil
		}
		return errors.New("timed out waiting for the update")
	case "rollback":
		if err := requireRoot(); err != nil {
			return err
		}
		var st helper.UpdateState
		if err := helperCall(helper.OpUpdateRollback, struct{}{}, &st); err != nil {
			return err
		}
		fmt.Println("rolled back to the previous version")
		return nil
	}
	return fmt.Errorf("usage: spudshell update status|check|apply [--force] [version]|rollback")
}

// cmdUninstall removes Spudshell from this device. State is kept unless --purge.
func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	purge := fs.Bool("purge", false, "also delete this device's data, identity and the service account")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	_ = fs.Parse(args)
	if runtime.GOOS != "linux" && !platform.Darwin {
		return errors.New("uninstall is only automated on Linux and macOS")
	}
	if err := requireRoot(); err != nil {
		return err
	}
	data := statedir.Default(0)
	what := "binaries, services and configuration (device data in " + data + " is kept)"
	if *purge {
		what = "binaries, services, configuration, ALL device data and identity in " + data + ", and the spudshell user"
	}
	if !*yes && !askYes("Remove Spudshell: "+what+"?") {
		return errors.New("cancelled")
	}
	run := func(name string, a ...string) {
		if out, err := exec.Command(name, a...).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "  (%s %v: %s)\n", name, a, string(out))
		}
	}
	if platform.Darwin {
		uninstallDarwin(run, *purge)
		return nil
	}
	run("systemctl", "disable", "--now", "spudshell-agent.service", "spudshell-helper.service")
	// Wake-on-LAN re-arm units (spudshell-wol@<iface>). The NIC keeps its
	// current setting until the next boot.
	if links, _ := filepath.Glob("/etc/systemd/system/multi-user.target.wants/spudshell-wol@*.service"); len(links) > 0 {
		for _, l := range links {
			run("systemctl", "disable", "--", filepath.Base(l))
		}
	}
	_ = os.Remove("/etc/systemd/system/spudshell-wol@.service")
	for _, f := range []string{"/etc/systemd/system/spudshell-agent.service", "/etc/systemd/system/spudshell-helper.service",
		"/usr/local/bin/spudshell-agent", "/usr/local/bin/spudshell-helper"} {
		_ = os.Remove(f)
	}
	_ = os.RemoveAll("/etc/systemd/system/spudshell-agent.service.d")
	_ = os.RemoveAll("/etc/systemd/system/spudshell-helper.service.d")
	run("systemctl", "daemon-reload")
	_ = os.RemoveAll("/var/lib/spudshell-update")
	_ = os.RemoveAll("/etc/spudshell")
	if *purge {
		_ = os.RemoveAll("/var/lib/spudshell")
		run("userdel", "spudshell")
	}
	removed()
	return nil
}

func removed() {
	_ = os.Remove("/usr/local/bin/spudshell")
	fmt.Println("Spudshell was removed from this device.")
	fmt.Println("Other devices will show it as offline. Remove it from the fleet on another device: Devices > this device > Remove.")
}

func uninstallDarwin(run func(string, ...string), purge bool) {
	for _, unit := range []string{platform.AgentUnit, platform.HelperUnit} {
		run("/bin/launchctl", "bootout", "system/"+strings.TrimSuffix(unit, ".plist"))
		_ = os.Remove(filepath.Join(platform.UnitDir, unit))
	}
	for _, f := range []string{"/usr/local/bin/spudshell-agent", "/usr/local/bin/spudshell-helper", "/etc/newsyslog.d/spudshell.conf"} {
		_ = os.Remove(f)
	}
	_ = os.RemoveAll(platform.UpdateDir)
	_ = os.RemoveAll("/etc/spudshell")
	_ = os.RemoveAll("/usr/local/var/log/spudshell")
	if purge {
		_ = os.RemoveAll(statedir.Default(0))
		run("/usr/bin/dscl", ".", "-delete", "/Users/spudshell")
		run("/usr/bin/dscl", ".", "-delete", "/Groups/spudshell")
	}
	removed()
}
