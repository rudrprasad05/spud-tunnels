// spudshell-helper is the privileged helper: a small root service that only
// understands typed requests from the spudshell service account.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/logx"
	"github.com/spud/spudshell/internal/platform"
	"log/slog"
)

var version = "dev"

func main() {
	var (
		socket     = flag.String("socket", envOr("SPUDSHELL_HELPER_SOCKET", helper.DefaultSocket), "unix socket path")
		allowUser  = flag.String("user", "spudshell", "service account allowed to connect")
		allowUID   = flag.Int("uid", -1, "allowed uid (overrides -user; development)")
		allowlist  = flag.String("allowlist", envOr("SPUDSHELL_ALLOWLIST_FILE", "/etc/spudshell/restart-allowlist"), "root-owned restart allowlist")
		deletes    = flag.String("delete-allowlist", envOr("SPUDSHELL_DELETE_ALLOWLIST_FILE", helper.DefaultDeleteAllowlist), "root-owned delete allowlist")
		dry        = flag.Bool("dry-run", false, "log reboot, shutdown and restart requests instead of acting")
		dockerSock = flag.String("docker-socket", "/var/run/docker.sock", "docker engine socket")
		showVer    = flag.Bool("version", false, "print version")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("spudshell-helper", version)
		return
	}
	uid := uint32(0)
	if *allowUID >= 0 {
		uid = uint32(*allowUID)
	} else if u, err := user.Lookup(*allowUser); err == nil {
		n, _ := strconv.Atoi(u.Uid)
		uid = uint32(n)
	} else if os.Geteuid() == 0 {
		fmt.Fprintf(os.Stderr, "service account %q does not exist\n", *allowUser)
		os.Exit(1)
	} else {
		uid = uint32(os.Geteuid())
	}
	log := logx.New(os.Stderr, slog.LevelInfo)
	s := &helper.Server{Version: version, Log: log, DryRun: *dry, AllowUID: uid, AllowlistFile: *allowlist, DeleteAllowlistFile: *deletes, DockerSocket: *dockerSock}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("helper starting", "socket", *socket, "allowedUid", uid, "dryRun", *dry)
	if os.Geteuid() == 0 && !*dry && !platform.Darwin {
		go helper.EnsureTools(ctx, log, platform.UpdateDir)
	}
	if err := s.Listen(ctx, *socket); err != nil {
		fmt.Fprintln(os.Stderr, "helper error:", err)
		os.Exit(1)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
