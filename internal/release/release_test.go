package release

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func signed(t *testing.T, priv ed25519.PrivateKey, m Manifest) ([]byte, []byte) {
	t.Helper()
	b, _ := json.Marshal(m)
	return b, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b)))
}

func TestVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now()
	m := Manifest{Version: "v1.2.3", Expires: now.Add(time.Hour).Format(time.RFC3339), Artifacts: map[string]Artifact{}}
	b, sig := signed(t, priv, m)
	if _, err := Verify(b, sig, []ed25519.PublicKey{pub}, now); err != nil {
		t.Fatalf("valid manifest refused: %v", err)
	}
	tampered := append([]byte{}, b...)
	tampered[len(tampered)-2] ^= 1
	if _, err := Verify(tampered, sig, []ed25519.PublicKey{pub}, now); err != ErrSignature {
		t.Fatalf("tampered manifest: %v", err)
	}
	_, wrong := signed(t, other, m)
	if _, err := Verify(b, wrong, []ed25519.PublicKey{pub}, now); err != ErrSignature {
		t.Fatalf("wrongly signed manifest: %v", err)
	}
	if _, err := Verify(b, []byte("garbage"), []ed25519.PublicKey{pub}, now); err != ErrSignature {
		t.Fatalf("unsigned manifest: %v", err)
	}
	if _, err := Verify(b, sig, []ed25519.PublicKey{pub}, now.Add(2*time.Hour)); err != ErrExpired {
		t.Fatalf("expired manifest: %v", err)
	}
}

func TestEmbeddedKey(t *testing.T) {
	ks, err := PublicKeys()
	if err != nil || len(ks) == 0 {
		t.Fatalf("embedded keys: %v", err)
	}
}

func TestDigest(t *testing.T) {
	data := []byte("artifact")
	sum := sha256.Sum256(data)
	a := Artifact{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	if err := CheckDigest(data, a); err != nil {
		t.Fatal(err)
	}
	if err := CheckDigest([]byte("artifacT"), a); err == nil {
		t.Fatal("tampered artifact accepted")
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.0.1", "v1.0.0", true}, {"v1.0.0", "v1.0.1", false}, {"v1.0.0", "dev", true},
		{"dev", "v1.0.0", false}, {"v1.0.0", "v1.0.0-rc.1", true}, {"v1.0.0-rc.2", "v1.0.0-rc.1", true}, {"v1.0.0", "v1.0.0", false},
	}
	for _, c := range cases {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%s,%s) != %v", c.a, c.b, c.want)
		}
	}
}

func TestSourceBaseURL(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	m := Manifest{Version: "v2.0.0", Expires: time.Now().Add(time.Hour).Format(time.RFC3339)}
	b, sig := signed(t, priv, m)
	mux := http.NewServeMux()
	mux.HandleFunc("/v2.0.0/manifest.json", func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	mux.HandleFunc("/v2.0.0/manifest.json.sig", func(w http.ResponseWriter, r *http.Request) { w.Write(sig) })
	mux.HandleFunc("/v9.0.0/manifest.json", func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	mux.HandleFunc("/v9.0.0/manifest.json.sig", func(w http.ResponseWriter, r *http.Request) { w.Write(sig) })
	mux.HandleFunc("/releases.json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"tag_name":"v2.0.0"},{"tag_name":"v3.0.0-rc.1","prerelease":true},{"tag_name":"v9.9.9","draft":true}]`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := &Source{BaseURL: srv.URL, Client: srv.Client()}
	ctx := context.Background()
	if _, err := s.FetchManifest(ctx, "v2.0.0", []ed25519.PublicKey{pub}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A validly signed manifest served under another tag is refused (replay).
	if _, err := s.FetchManifest(ctx, "v9.0.0", []ed25519.PublicKey{pub}, time.Now()); err == nil {
		t.Fatal("manifest for another version accepted")
	}
	rels, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := Latest(rels, "stable"); l.Tag != "v2.0.0" {
		t.Fatalf("stable latest = %s", l.Tag)
	}
	if l, _ := Latest(rels, "prerelease"); l.Tag != "v3.0.0-rc.1" {
		t.Fatalf("prerelease latest = %s", l.Tag)
	}
}
