package identity

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateLoadSignVerify(t *testing.T) {
	dir := t.TempDir()
	d, created, err := LoadOrCreate(dir, "pi-home")
	if err != nil || !created {
		t.Fatal(err, created)
	}
	d2, created, err := LoadOrCreate(dir, "other")
	if err != nil || created || d2.ID != d.ID {
		t.Fatal("identity must be reused", err)
	}
	sig, _ := d.Sign([]byte("hello"))
	if !Verify(d.PublicKey, []byte("hello"), sig) || Verify(d.PublicKey, []byte("hellO"), sig) {
		t.Fatal("verify")
	}
	st, _ := os.Stat(filepath.Join(dir, FileName))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestMigratesLegacyIdentity(t *testing.T) {
	dir := t.TempDir()
	_, priv, _ := ed25519.GenerateKey(nil)
	legacy := map[string]string{"device_id": "dev-abc", "device_name": "nas", "device_key": base64.RawURLEncoding.EncodeToString(priv)}
	b, _ := json.Marshal(legacy)
	os.WriteFile(filepath.Join(dir, "identity.json"), b, 0o600)
	d, err := Load(dir)
	if err != nil || d.ID != "dev-abc" || d.DisplayName != "nas" {
		t.Fatal(err, d)
	}
	sig, _ := d.Sign([]byte("x"))
	if !Verify(d.PublicKey, []byte("x"), sig) {
		t.Fatal("migrated key must sign")
	}
}

func TestUUIDShape(t *testing.T) {
	u := NewUUID()
	if len(u) != 36 || u[14] != '4' {
		t.Fatal(u)
	}
}
