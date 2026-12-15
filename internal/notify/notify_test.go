package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
)

type fake struct {
	mu   sync.Mutex
	sent []Message
	errs []error
}

func (f *fake) Send(ctx context.Context, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.errs) > 0 {
		e := f.errs[0]
		f.errs = f.errs[1:]
		return e
	}
	f.sent = append(f.sent, m)
	return nil
}

func (f *fake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

func setup(t *testing.T, f *fake) (*Dispatcher, *records.Store) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	id, _ := identity.New("a")
	sl, _ := records.LoadSealer(dir)
	recs := records.New(db, id, sl, audit.New(db))
	d := &Dispatcher{Recs: recs, DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Backoff: []time.Duration{time.Millisecond, time.Millisecond},
		NotifierFor: func(Config) Notifier { return f }}
	return d, recs
}

func wait(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestValidateAndSecretNeverPublic(t *testing.T) {
	c := Config{Enabled: true, APIKey: "re_secretkey1234", From: "Spud <alerts@example.com>", To: []string{"owner@example.com"}, DailyCap: 10, MinSeverity: "warning"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(c.Public())
	if strings.Contains(string(b), "secretkey") {
		t.Fatal("API key leaked into the public view")
	}
	bad := c
	bad.To = []string{"not an address"}
	if bad.Validate() == nil {
		t.Fatal("invalid recipient accepted")
	}
	bad = c
	bad.APIKey = ""
	if bad.Validate() == nil {
		t.Fatal("enabled without a key accepted")
	}
}

func TestNotifyFiltersRetriesAndCaps(t *testing.T) {
	f := &fake{errs: []error{errors.New("temporary")}}
	d, recs := setup(t, f)
	ctx := context.Background()
	d.Notify(ctx, Event{Device: "a", Rule: "disk_usage", Severity: "warning", Kind: "opened", Message: "/ is 91% full"})
	time.Sleep(20 * time.Millisecond)
	if f.count() != 0 {
		t.Fatal("sent while not configured")
	}
	if err := Save(ctx, recs, Config{Enabled: true, APIKey: "re_x123456789", From: "a@example.com", To: []string{"b@example.com"}, DailyCap: 2, MinSeverity: "warning"}); err != nil {
		t.Fatal(err)
	}
	d.Notify(ctx, Event{Device: "a", Rule: "x", Severity: "info", Kind: "opened", Message: "info"})
	d.Notify(ctx, Event{Device: "a", Rule: "disk_usage", Severity: "warning", Kind: "opened", Message: "/ is 91% full"})
	wait(t, func() bool { return f.count() == 1 }) // retried after the temporary failure
	if !strings.Contains(f.sent[0].Subject, "ALERT a: / is 91% full") {
		t.Fatalf("subject %q", f.sent[0].Subject)
	}
	d.Notify(ctx, Event{Device: "a", Rule: "disk_usage", Severity: "warning", Kind: "resolved", Message: "/ is 91% full"})
	wait(t, func() bool { return f.count() == 2 })
	if !strings.Contains(f.sent[1].Subject, "RESOLVED") {
		t.Fatalf("subject %q", f.sent[1].Subject)
	}
	d.Notify(ctx, Event{Device: "a", Rule: "cpu", Severity: "critical", Kind: "opened", Message: "cpu"})
	wait(t, func() bool { return d.Status(ctx).State == "capped" })
	if f.count() != 2 {
		t.Fatal("daily cap not enforced")
	}
}

func TestPermanentErrorNotRetried(t *testing.T) {
	f := &fake{errs: []error{&SendError{Status: 401, Msg: "bad key"}}}
	d, recs := setup(t, f)
	ctx := context.Background()
	_ = Save(ctx, recs, Config{Enabled: true, APIKey: "re_x123456789", From: "a@example.com", To: []string{"b@example.com"}, DailyCap: 5, MinSeverity: "warning"})
	d.Notify(ctx, Event{Device: "a", Severity: "critical", Kind: "opened", Message: "m"})
	wait(t, func() bool { return d.Status(ctx).State == "failing" })
	if f.count() != 0 || len(f.errs) != 0 {
		t.Fatal("unexpected sends")
	}
}

func TestResendRequest(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"1"}`))
	}))
	defer srv.Close()
	r := Resend{APIKey: "re_k", From: "a@example.com", To: []string{"b@example.com"}, Endpoint: srv.URL, Client: srv.Client()}
	if err := r.Send(context.Background(), Message{Subject: "s", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer re_k" || got["subject"] != "s" || got["from"] != "a@example.com" {
		t.Fatalf("%v %v", auth, got)
	}
}
