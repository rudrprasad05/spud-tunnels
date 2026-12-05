package management

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectLinuxTelemetryDoesNotRequireOptionalSensors(t *testing.T) {
	telemetry, err := Collect("test", "100.64.1.2")
	if err != nil {
		t.Fatal(err)
	}
	if telemetry.Hostname == "" || telemetry.Architecture == "" {
		t.Fatal("required host metadata missing")
	}
	if telemetry.Memory.TotalBytes == 0 {
		t.Fatal("memory collector returned no total")
	}
	if telemetry.UptimeSeconds == 0 {
		t.Fatal("uptime collector returned no value")
	}
}

func TestTelemetryPersistenceIsAtomicAndReadable(t *testing.T) {
	dir := t.TempDir()
	value := Telemetry{Hostname: "test-host", AgentVersion: "dev"}
	if err := SaveTelemetry(dir, value); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadTelemetry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Hostname != value.Hostname {
		t.Fatalf("hostname = %q", loaded.Hostname)
	}
	info, err := os.Stat(filepath.Join(dir, "telemetry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("mode = %o, want 0644", info.Mode().Perm())
	}
}
