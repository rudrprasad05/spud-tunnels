package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/spud/spudshell/internal/config"
	"github.com/spud/spudshell/internal/coordination"
	"github.com/spud/spudshell/internal/database"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	addr := os.Getenv("SPUDSHELL_CONTROL_ADDR")
	if addr == "" {
		addr = ":8443"
	}
	state := os.Getenv("SPUDSHELL_CONTROL_STATE")
	if state == "" {
		state = "/var/lib/spudshell-control/state.json"
	}
	trustProxy, _ := strconv.ParseBool(os.Getenv("SPUDSHELL_TRUST_PROXY"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var db *database.Client
	if cfg.DatabaseEnabled {
		connectCtx, cancel := context.WithTimeout(ctx, cfg.DatabaseTimeout)
		db, err = database.Open(connectCtx, cfg)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "database startup failed: %v\n", err)
			os.Exit(1)
		}
		defer db.Close()
	}
	control := coordination.New(state).TrustProxyHeaders(trustProxy)
	if db != nil {
		control.WithTelemetryStore(db)
	}
	srv := &http.Server{Addr: addr, Handler: control.Handler(), ReadHeaderTimeout: 5e9, ReadTimeout: 10e9, WriteTimeout: 10e9}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	fmt.Printf("spudshell-control listening on %s\n", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
