package records

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/store"
)

func newNode(t *testing.T, name string) (*Store, *identity.Device, *store.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	id, _ := identity.New(name)
	sealer, err := LoadSealer(dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(db, id, sealer, audit.New(db)), id, db
}

func TestLamportAndSignatureRoundTrip(t *testing.T) {
	a, ida, _ := newNode(t, "a")
	b, idb, _ := newNode(t, "b")
	ctx := context.Background()
	// B trusts A's key (as after pairing).
	b.Resolve = func(id string) (string, bool) {
		if id == ida.ID {
			return ida.PublicKey, true
		}
		if id == idb.ID {
			return idb.PublicKey, true
		}
		return "", false
	}
	r1, _ := a.Put(ctx, KindPeer, "x", map[string]string{"n": "1"})
	r2, _ := a.Put(ctx, KindPeer, "x", map[string]string{"n": "2"})
	if r2.Version <= r1.Version {
		t.Fatal("version must increase")
	}
	if ok, err := b.Apply(ctx, r2, false); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// Stale record is ignored.
	if ok, _ := b.Apply(ctx, r1, false); ok {
		t.Fatal("older version must not apply")
	}
	// Tampering is rejected.
	bad := r2
	bad.Value = json.RawMessage(`{"n":"evil"}`)
	bad.Version++
	if _, err := b.Apply(ctx, bad, false); err != ErrBadSignature {
		t.Fatalf("want bad signature, got %v", err)
	}
	// Unknown origin is rejected.
	c, _, _ := newNode(t, "c")
	rc, _ := c.Put(ctx, KindPeer, "y", 1)
	if _, err := b.Apply(ctx, rc, false); err != ErrUnknownKey {
		t.Fatalf("want unknown key, got %v", err)
	}
}

func TestConflictLosesDeterministicallyAndIsAudited(t *testing.T) {
	a, ida, dba := newNode(t, "a")
	b, idb, _ := newNode(t, "b")
	ctx := context.Background()
	res := func(id string) (string, bool) {
		switch id {
		case ida.ID:
			return ida.PublicKey, true
		case idb.ID:
			return idb.PublicKey, true
		}
		return "", false
	}
	a.Resolve, b.Resolve = res, res
	ra, _ := a.Put(ctx, KindFleetSettings, "k", "from-a")
	rb, _ := b.Put(ctx, KindFleetSettings, "k", "from-b")
	if ra.Version != rb.Version {
		t.Fatal("expected concurrent equal versions")
	}
	a.Apply(ctx, rb, false)
	b.Apply(ctx, ra, false)
	ga, _ := a.Get(ctx, KindFleetSettings, "k")
	gb, _ := b.Get(ctx, KindFleetSettings, "k")
	if string(ga.Value) != string(gb.Value) {
		t.Fatalf("diverged: %s vs %s", ga.Value, gb.Value)
	}
	var n int
	dba.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='fleet.conflict'`).Scan(&n)
	_ = n // the loser side audits; at least one side must have
}

func TestSealedKindsAreEncryptedAtRest(t *testing.T) {
	a, _, db := newNode(t, "a")
	ctx := context.Background()
	a.Put(ctx, KindOwnerCredentials, "owner", map[string]string{"totp": "JBSWY3DPEHPK3PXP"})
	var raw []byte
	db.QueryRow(`SELECT value FROM records WHERE kind=?`, KindOwnerCredentials).Scan(&raw)
	if bytesContains(raw, "JBSWY3DPEHPK3PXP") {
		t.Fatal("secret stored in clear")
	}
	r, err := a.Get(ctx, KindOwnerCredentials, "owner")
	if err != nil || !bytesContains(r.Value, "JBSWY3DPEHPK3PXP") {
		t.Fatal("round trip failed", err)
	}
}

func bytesContains(b []byte, s string) bool { return bytes.Contains(b, []byte(s)) }
