package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppEnv                  string
	LogLevel                string
	APIHost                 string
	APIPort                 int
	DatabaseEnabled         bool
	DatabaseURL             string
	DatabaseTimeout         time.Duration
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	TelemetrySampleInterval time.Duration
	TelemetryRetentionDays  int
	PostgresDB              string
	PostgresUser            string
	PostgresPassword        string
	PostgresPort            int
	DashboardPort           int
	DashboardProxy          string
	AgentName               string
	EnvFilePath             string
}

func Load() (*Config, error) {
	path := os.Getenv("SPUDSHELL_ENV_FILE")
	if path == "" {
		if root, err := FindRoot(); err == nil {
			path = filepath.Join(root, ".env")
		}
	}
	return LoadFromEnvFile(path)
}

func LoadFromEnvFile(path string) (*Config, error) {
	cfg := defaults()
	cfg.EnvFilePath = path
	fileValues := map[string]string{}
	if path != "" {
		values, err := godotenv.Read(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read environment file: %w", err)
		}
		fileValues = values
	}
	get := func(key string) (string, bool) {
		if value, ok := os.LookupEnv(key); ok {
			return value, true
		}
		value, ok := fileValues[key]
		return value, ok
	}
	if err := apply(cfg, get); err != nil {
		return nil, err
	}
	if err := validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func defaults() *Config {
	return &Config{AppEnv: "development", LogLevel: "info", APIHost: "127.0.0.1", APIPort: 8080, DatabaseEnabled: true, DatabaseTimeout: 5 * time.Second, DatabaseMaxConns: 10, TelemetrySampleInterval: 30 * time.Second, TelemetryRetentionDays: 30, PostgresDB: "spudshell", PostgresUser: "spudshell", PostgresPassword: "spudshell_dev_only", PostgresPort: 5432, DashboardPort: 5173, DashboardProxy: "http://127.0.0.1:8080"}
}

func apply(c *Config, get func(string) (string, bool)) error {
	setString := func(key string, dst *string) {
		if value, ok := get(key); ok {
			*dst = strings.TrimSpace(value)
		}
	}
	setString("APP_ENV", &c.AppEnv)
	setString("LOG_LEVEL", &c.LogLevel)
	setString("API_HOST", &c.APIHost)
	setString("DATABASE_URL", &c.DatabaseURL)
	setString("DASHBOARD_API_PROXY_TARGET", &c.DashboardProxy)
	setString("AGENT_NAME", &c.AgentName)
	setString("POSTGRES_DB", &c.PostgresDB)
	setString("POSTGRES_USER", &c.PostgresUser)
	setString("POSTGRES_PASSWORD", &c.PostgresPassword)
	parseBool := func(key string, dst *bool) error {
		if value, ok := get(key); ok {
			parsed, err := strconv.ParseBool(strings.TrimSpace(value))
			if err != nil {
				return fmt.Errorf("invalid %s: must be true or false", key)
			}
			*dst = parsed
		}
		return nil
	}
	parsePort := func(key string, dst *int) error {
		if value, ok := get(key); ok {
			parsed, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || parsed < 1 || parsed > 65535 {
				return fmt.Errorf("invalid %s: must be an integer between 1 and 65535", key)
			}
			*dst = parsed
		}
		return nil
	}
	parseDuration := func(key string, dst *time.Duration) error {
		if value, ok := get(key); ok {
			parsed, err := time.ParseDuration(strings.TrimSpace(value))
			if err != nil || parsed <= 0 {
				return fmt.Errorf("invalid %s: must be a positive duration", key)
			}
			*dst = parsed
		}
		return nil
	}
	parseConns := func(key string, dst *int32) error {
		if value, ok := get(key); ok {
			parsed, err := strconv.Atoi(strings.TrimSpace(value))
			minimum := 0
			if key == "DATABASE_MAX_CONNS" {
				minimum = 1
			}
			if err != nil || parsed < minimum || parsed > 1000 {
				return fmt.Errorf("invalid %s: must be between %d and 1000", key, minimum)
			}
			*dst = int32(parsed)
		}
		return nil
	}
	if err := parsePort("API_PORT", &c.APIPort); err != nil {
		return err
	}
	if err := parsePort("POSTGRES_PORT", &c.PostgresPort); err != nil {
		return err
	}
	if err := parsePort("DASHBOARD_PORT", &c.DashboardPort); err != nil {
		return err
	}
	if err := parseBool("DATABASE_ENABLED", &c.DatabaseEnabled); err != nil {
		return err
	}
	if err := parseDuration("DATABASE_CONNECT_TIMEOUT", &c.DatabaseTimeout); err != nil {
		return err
	}
	if err := parseDuration("TELEMETRY_SAMPLE_INTERVAL", &c.TelemetrySampleInterval); err != nil {
		return err
	}
	if value, ok := get("TELEMETRY_RETENTION_DAYS"); ok {
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || parsed < 1 || parsed > 3650 {
			return errors.New("invalid TELEMETRY_RETENTION_DAYS: must be between 1 and 3650")
		}
		c.TelemetryRetentionDays = parsed
	}
	if err := parseConns("DATABASE_MAX_CONNS", &c.DatabaseMaxConns); err != nil {
		return err
	}
	if err := parseConns("DATABASE_MIN_CONNS", &c.DatabaseMinConns); err != nil {
		return err
	}
	return nil
}

func validate(c *Config) error {
	if c.AppEnv == "" {
		return errors.New("APP_ENV is required")
	}
	if !isValidLogLevel(c.LogLevel) {
		return errors.New("invalid LOG_LEVEL: must be one of debug, info, warn, error")
	}
	if c.APIHost == "" {
		return errors.New("API_HOST is required")
	}
	if c.APIPort < 1 || c.APIPort > 65535 {
		return errors.New("invalid API_PORT: must be between 1 and 65535")
	}
	if c.PostgresPort < 1 || c.PostgresPort > 65535 {
		return errors.New("invalid POSTGRES_PORT: must be between 1 and 65535")
	}
	if c.DashboardPort < 1 || c.DashboardPort > 65535 {
		return errors.New("invalid DASHBOARD_PORT: must be between 1 and 65535")
	}
	if c.DatabaseMinConns < 0 || c.DatabaseMaxConns < 1 || c.DatabaseMinConns > c.DatabaseMaxConns {
		return errors.New("invalid database connection pool limits")
	}
	if c.DatabaseTimeout <= 0 {
		return errors.New("invalid DATABASE_CONNECT_TIMEOUT: must be positive")
	}
	if c.TelemetrySampleInterval <= 0 {
		return errors.New("invalid TELEMETRY_SAMPLE_INTERVAL: must be positive")
	}
	if c.TelemetryRetentionDays < 1 {
		return errors.New("invalid TELEMETRY_RETENTION_DAYS: must be positive")
	}
	if c.DatabaseEnabled {
		if c.DatabaseURL == "" {
			return errors.New("DATABASE_URL is required when DATABASE_ENABLED=true")
		}
		parsed, err := url.Parse(c.DatabaseURL)
		if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
			return errors.New("invalid DATABASE_URL: must be a PostgreSQL connection string")
		}
	}
	return nil
}

func isValidLogLevel(value string) bool {
	switch strings.ToLower(value) {
	case "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}
func ParseLevel(value string) slog.Level {
	switch strings.ToLower(value) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
func FindRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			return wd, nil
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			return "", errors.New("repository root not found")
		}
		wd = parent
	}
}
