package fleet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
)

func clientFleet(t *testing.T) *Fleet {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	self, err := identity.New("hub")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := records.LoadSealer(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := audit.New(db)
	return New(self, db, records.New(db, self, sealer, a), a, nil)
}

func pairPhone(t *testing.T, f *Fleet, codeTweak string, authorise func() error) (ClientRecord, string, error) {
	t.Helper()
	ctx := context.Background()
	pc, err := f.CreateCode(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	code := NormaliseCode(pc.Code)
	nonceA, err := f.ClientPairBegin(ctx, code[:2], "pixel", "key-1", "nonce-b")
	if err != nil {
		t.Fatal(err)
	}
	p := proof(code+codeTweak, "phone", nonceA, "nonce-b", f.Self.PublicKey, "key-1")
	return f.ClientPairFinish(ctx, nonceA, "key-1", p, 3, authorise)
}

func TestPhonePairs(t *testing.T) {
	f := clientFleet(t)
	c, hubProof, err := pairPhone(t, f, "", func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if hubProof == "" || c.Epoch != 3 || c.ExpiresAt-c.PairedAt != int64(ClientLifetime/time.Second) {
		t.Fatalf("unexpected record %+v", c)
	}
	got, err := f.ClientByKey(context.Background(), "key-1")
	if err != nil || got.ID != c.ID {
		t.Fatalf("lookup: %v %+v", err, got)
	}
	got.Removed = true
	if err := f.PutClient(context.Background(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ClientByKey(context.Background(), "key-1"); !errors.Is(err, ErrClientRevoked) {
		t.Fatalf("removed phone still accepted: %v", err)
	}
	if cs, _ := f.Clients(context.Background()); len(cs) != 0 {
		t.Fatalf("removed phone listed: %v", cs)
	}
}

func TestPhoneWrongCodeRefused(t *testing.T) {
	f := clientFleet(t)
	called := false
	if _, _, err := pairPhone(t, f, "X", func() error { called = true; return nil }); err == nil {
		t.Fatal("wrong code accepted")
	}
	if called {
		t.Fatal("password checked before the code proof")
	}
}

// A wrong password must not burn the code: the owner retries with the same one.
func TestPhoneWrongPasswordKeepsCode(t *testing.T) {
	f := clientFleet(t)
	if _, _, err := pairPhone(t, f, "", func() error { return errors.New("bad password") }); err == nil {
		t.Fatal("bad password accepted")
	}
	var used int
	if err := f.DB.QueryRow(`SELECT used FROM pair_codes`).Scan(&used); err != nil || used != 0 {
		t.Fatalf("code burned after a bad password: used=%d err=%v", used, err)
	}
}
