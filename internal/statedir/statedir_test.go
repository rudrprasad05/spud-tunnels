package statedir

import "testing"

func TestEnvOverrideWins(t *testing.T) {
	t.Setenv(EnvVar, "/tmp/spud-test")
	if got := Resolve(); got != "/tmp/spud-test" {
		t.Fatalf("got %q", got)
	}
}

func TestRootDefault(t *testing.T) {
	if got := Default(0); got != "/var/lib/spudshell" && got != "/usr/local/var/spudshell" {
		t.Fatalf("got %q", got)
	}
}
