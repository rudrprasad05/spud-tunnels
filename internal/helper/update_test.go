package helper

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/release"
)

type fakeRelease struct {
	srv  *httptest.Server
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for n, c := range files {
		_ = tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(c)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(c))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// newFakeRelease serves one release (version) whose binaries contain "bin <version>".
func newFakeRelease(t *testing.T, version string, tamper bool) *fakeRelease {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	art := tarball(t, map[string]string{
		"spudshell": "bin " + version, "spudshell-agent": "bin " + version, "spudshell-helper": "bin " + version,
		"spudshell-agent.service": "[Unit]\n", "../evil": "x",
	})
	sum := sha256.Sum256(art)
	file := "spudshell-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	man, _ := json.Marshal(release.Manifest{Version: version, Expires: time.Now().Add(time.Hour).Format(time.RFC3339),
		Artifacts: map[string]release.Artifact{runtime.GOOS + "-" + runtime.GOARCH: {File: file, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(art))}}})
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, man))
	if tamper {
		art = append(art, 0)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/"+version+"/manifest.json", func(w http.ResponseWriter, r *http.Request) { w.Write(man) })
	mux.HandleFunc("/"+version+"/manifest.json.sig", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sig)) })
	mux.HandleFunc("/"+version+"/"+file, func(w http.ResponseWriter, r *http.Request) { w.Write(art) })
	f := &fakeRelease{srv: httptest.NewServer(mux), pub: pub, priv: priv}
	t.Cleanup(f.srv.Close)
	return f
}

type harness struct {
	u      *Updater
	bin    string
	reexec chan string
	mu     sync.Mutex
	calls  []string
}

func newHarness(t *testing.T, f *fakeRelease, agentHealthy bool) *harness {
	root := t.TempDir()
	h := &harness{bin: filepath.Join(root, "bin"), reexec: make(chan string, 1)}
	for _, d := range []string{"bin", "units", "work"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	for _, n := range releaseBinaries {
		os.WriteFile(filepath.Join(h.bin, n), []byte("bin v1.0.0"), 0o755)
	}
	u := &Updater{Version: "v1.0.0", AllowNonRoot: true, BinDir: h.bin, UnitDir: filepath.Join(root, "units"), WorkDir: filepath.Join(root, "work"),
		Source: &release.Source{BaseURL: f.srv.URL, Client: f.srv.Client()}, Keys: []ed25519.PublicKey{f.pub},
		HealthTimeout: 2 * time.Second, Settle: 10 * time.Millisecond}
	u.RunVersion = func(ctx context.Context, bin string) (string, error) {
		b, err := os.ReadFile(bin)
		return string(b), err
	}
	u.ReExec = func(bin string) { h.reexec <- bin }
	u.Systemctl = func(ctx context.Context, args ...string) error {
		h.mu.Lock()
		h.calls = append(h.calls, strings.Join(args, " "))
		h.mu.Unlock()
		if args[0] == "restart" && agentHealthy {
			b, _ := os.ReadFile(filepath.Join(h.bin, "spudshell-agent"))
			go u.Ready(strings.TrimPrefix(string(b), "bin "))
		}
		return nil
	}
	h.u = u
	return h
}

func (h *harness) wait(t *testing.T) UpdateState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := h.u.Status()
		if st.State != "running" {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("update did not finish")
	return UpdateState{}
}

func TestUpdateInstalls(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", false)
	h := newHarness(t, f, true)
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v1.1.0"}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.State != "installed" {
		t.Fatalf("state %s: %s", st.State, st.Error)
	}
	b, _ := os.ReadFile(filepath.Join(h.bin, "spudshell-agent"))
	if string(b) != "bin v1.1.0" {
		t.Fatalf("agent binary not replaced: %q", b)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(h.bin), "evil")); err == nil {
		t.Fatal("path traversal entry was written")
	}
	select {
	case <-h.reexec:
	case <-time.After(3 * time.Second):
		t.Fatal("helper did not restart into the new version")
	}
}

func TestUpdateRollsBackWhenUnhealthy(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", false)
	h := newHarness(t, f, false)
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v1.1.0"}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.State != "rolled_back" {
		t.Fatalf("state %s", st.State)
	}
	b, _ := os.ReadFile(filepath.Join(h.bin, "spudshell-agent"))
	if string(b) != "bin v1.0.0" {
		t.Fatalf("binary not restored: %q", b)
	}
	if len(st.Bad) != 1 || st.Bad[0] != "v1.1.0" {
		t.Fatalf("bad versions %v", st.Bad)
	}
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v1.1.0"}); err == nil {
		t.Fatal("a version that failed its health gate was retried automatically")
	}
}

func TestUpdateRefusesTamperedAndDowngrade(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", true)
	h := newHarness(t, f, true)
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v1.1.0"}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.State != "failed" || !strings.Contains(st.Error, "checksum") && !strings.Contains(st.Error, "size") {
		t.Fatalf("tampered artifact: state %s err %s", st.State, st.Error)
	}
	b, _ := os.ReadFile(filepath.Join(h.bin, "spudshell-agent"))
	if string(b) != "bin v1.0.0" {
		t.Fatal("tampered artifact changed the installed binary")
	}
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v0.9.0"}); err == nil {
		t.Fatal("downgrade accepted")
	}
	// Wrong key.
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	h.u.Keys = []ed25519.PublicKey{other}
	f2 := newFakeRelease(t, "v1.2.0", false)
	h.u.Source = &release.Source{BaseURL: f2.srv.URL, Client: f2.srv.Client()}
	if _, err := h.u.Apply(UpdateApplyParams{Version: "v1.2.0"}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.State != "failed" || st.Error != release.ErrSignature.Error() {
		t.Fatalf("wrongly signed release: %s %s", st.State, st.Error)
	}
}

func TestUpdateOpsAreTyped(t *testing.T) {
	s := &Server{DryRun: true}
	if _, err := s.Dispatch(context.Background(), Request{Op: OpUpdateApply, Params: json.RawMessage(`{"version":"v9.9.9","url":"http://evil"}`)}); err == nil {
		t.Fatal("unknown update parameter accepted")
	}
	if _, err := s.Dispatch(context.Background(), Request{Op: OpUpdateApply, Params: json.RawMessage(`{"version":"v9.9.9"}`)}); err == nil {
		t.Fatal("dry-run helper accepted an update")
	}
}
