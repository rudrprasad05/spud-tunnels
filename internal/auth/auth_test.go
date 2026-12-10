package auth

import (
	"context"
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
)

func setup(t *testing.T) (*Manager, *store.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	id, _ := identity.New("a")
	sl, _ := records.LoadSealer(dir)
	return NewManager(db, records.New(db, id, sl, audit.New(db))), db
}

func code(t *testing.T, secret string, at time.Time) string {
	c, err := totp.GenerateCodeCustom(secret, at, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLoginTOTPRecoveryAndReplay(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	if m.Initialised(ctx) {
		t.Fatal("must start uninitialised")
	}
	if _, err := m.Create(ctx, "short", "owner"); err == nil {
		t.Fatal("short password accepted")
	}
	setup, err := m.Create(ctx, "correct horse battery", "owner")
	if err != nil || len(setup.RecoveryCodes) != 10 {
		t.Fatal(err)
	}
	now := time.Now()
	good := code(t, setup.TOTPSecret, now)
	if _, err := m.Verify(ctx, "wrong password!!", good); err == nil {
		t.Fatal("wrong password accepted")
	}
	if _, err := m.Verify(ctx, "correct horse battery", good); err != nil {
		t.Fatalf("valid login refused: %v", err)
	}
	if _, err := m.Verify(ctx, "correct horse battery", good); err == nil {
		t.Fatal("TOTP code replayed within its window")
	}
	// Recovery code works once.
	rc := setup.RecoveryCodes[0]
	if used, err := m.Verify(ctx, "correct horse battery", rc); err != nil || !used {
		t.Fatalf("recovery refused: %v", err)
	}
	if _, err := m.Verify(ctx, "correct horse battery", rc); err == nil {
		t.Fatal("recovery code reused")
	}
	// A wrong password never consumes a recovery code.
	if _, err := m.Verify(ctx, "nope nope nope nope", setup.RecoveryCodes[1]); err == nil {
		t.Fatal("recovery accepted with wrong password")
	}
	if _, err := m.Verify(ctx, "correct horse battery", setup.RecoveryCodes[1]); err != nil {
		t.Fatal("recovery code was consumed by a failed attempt")
	}
}

func TestEpochInvalidatesSessions(t *testing.T) {
	m, db := setup(t)
	ctx := context.Background()
	m.Create(ctx, "correct horse battery", "owner")
	c1, _ := m.Get(ctx)
	s := NewSessions(db)
	cookie, _, _ := s.Create(ctx, c1.Epoch, "127.0.0.1")
	if _, err := s.Lookup(ctx, cookie, c1.Epoch); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChangePassword(ctx, "another long password"); err != nil {
		t.Fatal(err)
	}
	c2, _ := m.Get(ctx)
	if c2.Epoch <= c1.Epoch {
		t.Fatal("epoch must increase")
	}
	if _, err := s.Lookup(ctx, cookie, c2.Epoch); err == nil {
		t.Fatal("old-epoch session still valid")
	}
}

func TestSessionLifetimes(t *testing.T) {
	_, db := setup(t)
	ctx := context.Background()
	s := NewSessions(db)
	base := time.Now()
	s.Now = func() time.Time { return base }
	cookie, _, _ := s.Create(ctx, 1, "x")
	s.Now = func() time.Time { return base.Add(13 * time.Hour) }
	if _, err := s.Lookup(ctx, cookie, 1); err == nil {
		t.Fatal("idle timeout not enforced")
	}
	s.Now = func() time.Time { return base }
	cookie, _, _ = s.Create(ctx, 1, "x")
	for i := 1; i <= 16; i++ {
		s.Now = func() time.Time { return base.Add(time.Duration(i) * 11 * time.Hour) }
		if _, err := s.Lookup(ctx, cookie, 1); err != nil {
			if i*11 < 7*24 {
				t.Fatalf("expired early at %dh", i*11)
			}
			return
		}
	}
	t.Fatal("absolute lifetime not enforced")
}

func TestLimiterProgressiveButNeverPermanent(t *testing.T) {
	_, db := setup(t)
	ctx := context.Background()
	l := NewLimiter(db)
	now := time.Now()
	l.Now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		l.Record(ctx, "1.2.3.4", false)
	}
	if l.Check(ctx, "1.2.3.4") != 0 {
		t.Fatal("first failures must be free")
	}
	for i := 0; i < 4; i++ {
		l.Record(ctx, "1.2.3.4", false)
	}
	if l.Check(ctx, "1.2.3.4") <= 0 {
		t.Fatal("expected delay")
	}
	if l.Check(ctx, "9.9.9.9") != 0 {
		t.Fatal("other source must not be delayed")
	}
	now = now.Add(20 * time.Minute)
	if l.Check(ctx, "1.2.3.4") != 0 {
		t.Fatal("lockout must expire")
	}
}

func TestAssertion(t *testing.T) {
	hub, _ := identity.New("hub")
	resolve := func(id string) (string, bool) {
		if id == hub.ID {
			return hub.PublicKey, true
		}
		return "", false
	}
	now := time.Now()
	tok, _ := SignAssertion(hub, "sid", 3, now)
	a, err := VerifyAssertion(tok, resolve, now)
	if err != nil || a.Epoch != 3 {
		t.Fatal(err)
	}
	if _, err := VerifyAssertion(tok, resolve, now.Add(time.Minute)); err == nil {
		t.Fatal("expired assertion accepted")
	}
	if _, err := VerifyAssertion(tok, func(string) (string, bool) { return "", false }, now); err == nil {
		t.Fatal("unpaired hub accepted")
	}
	other, _ := identity.New("evil")
	bad, _ := SignAssertion(other, "sid", 3, now)
	forged := bad[:len(bad)-3] + "AAA"
	if _, err := VerifyAssertion(forged, resolve, now); err == nil {
		t.Fatal("forged accepted")
	}
}
