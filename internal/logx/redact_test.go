package logx

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	secrets := []string{
		"hunter2hunter2", "s3cr3tvalue", "abcDEF123456xyz", "sk-live_abcdefghijklmnop1234",
		"ghp_abcdefghijklmnopqrstuvwx", "AKIAABCDEFGHIJKLMNOP", "p@ssw0rd!x",
	}
	lines := []string{
		"login password=hunter2hunter2 ok",
		`{"api_key": "s3cr3tvalue"}`,
		"Authorization: Bearer abcDEF123456xyz",
		"curl --token abcDEF123456xyz https://x",
		"key sk-live_abcdefghijklmnop1234 used",
		"push ghp_abcdefghijklmnopqrstuvwx",
		"aws AKIAABCDEFGHIJKLMNOP",
		"connect postgres://app:p@ssw0rd!x@db/prod",
		"-----BEGIN PRIVATE KEY-----\nMIIabc\n-----END PRIVATE KEY-----",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghij",
	}
	for _, l := range lines {
		out := Redact(l)
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("secret %q leaked in %q -> %q", s, l, out)
			}
		}
		if !strings.Contains(out, Mask) {
			t.Errorf("nothing redacted in %q -> %q", l, out)
		}
	}
	if Redact("disk sda is 91% full") != "disk sda is 91% full" {
		t.Error("benign text changed")
	}
}

func TestLoggerRedactsAttrs(t *testing.T) {
	var b bytes.Buffer
	l := New(&b, slog.LevelInfo)
	l.Info("hello", "password", "topsecret", "note", "token=abcdefgh12345678")
	out := b.String()
	if strings.Contains(out, "topsecret") || strings.Contains(out, "abcdefgh12345678") {
		t.Fatal(out)
	}
}
