package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spud/spudshell/internal/config"
)

type Pinger interface{ Ping(context.Context) error }

type Client struct {
	Pool                    *pgxpool.Pool
	TelemetrySampleInterval time.Duration
	TelemetryRetentionDays  int
}

func Open(ctx context.Context, cfg *config.Config) (*Client, error) {
	if !cfg.DatabaseEnabled {
		return nil, nil
	}
	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required when database support is enabled")
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	poolCfg.MaxConns = cfg.DatabaseMaxConns
	poolCfg.MinConns = cfg.DatabaseMinConns
	poolCfg.ConnConfig.ConnectTimeout = cfg.DatabaseTimeout
	poolCfg.MaxConnLifetime = time.Hour
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, errors.New("could not create PostgreSQL connection pool")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("PostgreSQL is unavailable")
	}
	return &Client{Pool: pool, TelemetrySampleInterval: cfg.TelemetrySampleInterval, TelemetryRetentionDays: cfg.TelemetryRetentionDays}, nil
}

func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.Pool == nil {
		return nil
	}
	return c.Pool.Ping(ctx)
}

func (c *Client) Check(ctx context.Context) error {
	if c == nil || c.Pool == nil {
		return errors.New("database is not configured")
	}
	var result int
	return c.Pool.QueryRow(ctx, "SELECT 1").Scan(&result)
}
func (c *Client) Close() {
	if c != nil && c.Pool != nil {
		c.Pool.Close()
	}
}
