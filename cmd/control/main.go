package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/spud/spudshell/internal/coordination"
)

func main() {
	addr := os.Getenv("SPUDSHELL_CONTROL_ADDR")
	if addr == "" {
		addr = ":8443"
	}
	state := os.Getenv("SPUDSHELL_CONTROL_STATE")
	if state == "" {
		state = "/var/lib/spudshell-control/state.json"
	}
	srv := &http.Server{Addr: addr, Handler: coordination.New(state).Handler(), ReadHeaderTimeout: 5e9, ReadTimeout: 10e9, WriteTimeout: 10e9}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	fmt.Printf("spudshell-control listening on %s\n", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
