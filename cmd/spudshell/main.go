package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/spud/spudshell/internal/config"
	"github.com/spud/spudshell/internal/database"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Printf("Spudshell\nVersion: %s\n", version)
	case "doctor":
		doctor()
	case "db-check":
		dbCheck()
	default:
		usage()
		os.Exit(2)
	}
}

func loadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	return cfg
}
func doctor() {
	cfg := loadConfig()
	fmt.Printf("environment=%s\napi=%s:%d\ndatabase_enabled=%t\n", cfg.AppEnv, cfg.APIHost, cfg.APIPort, cfg.DatabaseEnabled)
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(fmt.Sprintf("http://%s:%d/health/ready", cfg.APIHost, cfg.APIPort))
	if err != nil {
		fmt.Println("api_reachability=unavailable")
		os.Exit(1)
	}
	defer response.Body.Close()
	fmt.Printf("api_reachability=%s\n", response.Status)
	if response.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}
func dbCheck() {
	cfg := loadConfig()
	if !cfg.DatabaseEnabled {
		fmt.Fprintln(os.Stderr, "database is disabled")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.DatabaseTimeout)
	defer cancel()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database check failed: PostgreSQL is unavailable")
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Check(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "database check failed: PostgreSQL query was unsuccessful")
		os.Exit(1)
	}
	fmt.Println("database ok")
}
func usage() { fmt.Println("usage: spudshell <version|doctor|db-check>") }
