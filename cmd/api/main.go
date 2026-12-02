package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/spud/spudshell/internal/config"
	"github.com/spud/spudshell/internal/database"
	"github.com/spud/spudshell/internal/httpapi"
)

var version = "dev"
var commit = "unknown"
var buildTime = "unknown"

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: config.ParseLevel(cfg.LogLevel)}))
	logger.Info("starting API", "environment", cfg.AppEnv, "address", fmt.Sprintf("%s:%d", cfg.APIHost, cfg.APIPort), "database_enabled", cfg.DatabaseEnabled)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var db *database.Client
	if cfg.DatabaseEnabled {
		connectCtx, cancel := context.WithTimeout(ctx, cfg.DatabaseTimeout)
		db, err = database.Open(connectCtx, cfg)
		cancel()
		if err != nil {
			logger.Error("database startup failed", "reason", err.Error())
			os.Exit(1)
		}
		defer db.Close()
	}
	var pinger database.Pinger
	if db != nil {
		pinger = db
	}
	server := httpapi.New(cfg, logger, pinger, httpapi.BuildInfo{Version: version, Commit: commit, BuildTime: buildTime})
	if err := server.Run(ctx); err != nil {
		logger.Error("server stopped unexpectedly", "reason", err.Error())
		os.Exit(1)
	}
	logger.Info("API stopped")
}
