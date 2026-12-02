package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessEnvironmentOverridesDotenv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("DATABASE_ENABLED=false\nAPI_PORT=9000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("API_PORT", "9100")
	t.Setenv("DATABASE_ENABLED", "false")
	cfg, err := LoadFromEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIPort != 9100 {
		t.Fatalf("API_PORT = %d, want process value 9100", cfg.APIPort)
	}
	if cfg.DatabaseEnabled {
		t.Fatal("DATABASE_ENABLED should be false")
	}
}

func TestInvalidConfigurationDoesNotEchoSecrets(t *testing.T) {
	t.Setenv("DATABASE_ENABLED", "true")
	t.Setenv("DATABASE_URL", "postgres://user:super-secret@127.0.0.1/db")
	t.Setenv("API_PORT", "invalid")
	_, err := LoadFromEnvFile(filepath.Join(t.TempDir(), "missing.env"))
	if err == nil {
		t.Fatal("expected validation error")
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}

func TestDatabaseURLRequiredOnlyWhenEnabled(t *testing.T) {
	t.Setenv("DATABASE_ENABLED", "false")
	t.Setenv("DATABASE_URL", "")
	if _, err := LoadFromEnvFile(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_ENABLED", "true")
	if _, err := LoadFromEnvFile(filepath.Join(t.TempDir(), "missing.env")); err == nil {
		t.Fatal("expected missing DATABASE_URL error")
	}
}
