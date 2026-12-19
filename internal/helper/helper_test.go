package helper

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testServer(t *testing.T, allowlist string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	al := filepath.Join(dir, "allowlist")
	os.WriteFile(al, []byte(allowlist), 0o600)
	s := &Server{Version: "test", AllowlistFile: al, AllowUID: uint32(os.Geteuid()), DryRun: true,
		Restart: func(context.Context, string) error { t.Error("restart executed in dry run"); return nil },
		Reboot:  func(context.Context) error { t.Error("reboot executed in dry run"); return nil }}
	return s, filepath.Join(dir, "h.sock")
}

func TestAllowlistEnforcement(t *testing.T) {
	s, _ := testServer(t, "# comment\nnginx.service\nspudshell-agent.service\ntailscaled.service\nweb@*.service\n")
	ctx := context.Background()
	call := func(unit string) error {
		p, _ := json.Marshal(RestartParams{Unit: unit})
		_, err := s.Dispatch(ctx, Request{Op: OpRestartUnit, Params: p})
		return err
	}
	if err := call("nginx.service"); err != nil {
		t.Fatalf("allowlisted unit refused: %v", err)
	}
	refused := []string{
		"sshd.service",            // not listed
		"spudshell-agent.service", // listed, but protected
		"spudshell-helper.service",
		"tailscaled.service",  // listed, but protected
		"nginx",               // not exact
		"nginx.service --now", // injection
		"../nginx.service",
		"web@*.service", // globs never
		"ngin*.service",
		"",
	}
	for _, u := range refused {
		if err := call(u); err == nil {
			t.Errorf("crafted restart of %q was accepted", u)
		}
	}
}

func TestUnknownOpsAndParamsRefused(t *testing.T) {
	s, _ := testServer(t, "")
	ctx := context.Background()
	if _, err := s.Dispatch(ctx, Request{Op: "exec"}); err == nil {
		t.Error("unknown op accepted")
	}
	if _, err := s.Dispatch(ctx, Request{Op: OpReboot, Params: json.RawMessage(`{"requestId":"x","extra":1}`)}); err == nil {
		t.Error("unknown parameter accepted")
	}
	if _, err := s.Dispatch(ctx, Request{Op: OpReboot, Params: json.RawMessage(`{}`)}); err == nil {
		t.Error("reboot without request id accepted")
	}
	r, err := s.Dispatch(ctx, Request{Op: OpReboot, Params: json.RawMessage(`{"requestId":"abc"}`)})
	if err != nil || r.(map[string]any)["dryRun"] != true {
		t.Errorf("dry-run reboot: %v %v", r, err)
	}
	if _, err := s.Dispatch(ctx, Request{Op: OpShutdown, Params: json.RawMessage(`{}`)}); err == nil {
		t.Error("shutdown without request id accepted")
	}
	r, err = s.Dispatch(ctx, Request{Op: OpShutdown, Params: json.RawMessage(`{"requestId":"abc"}`)})
	if err != nil || r.(map[string]any)["dryRun"] != true {
		t.Errorf("dry-run shutdown: %v %v", r, err)
	}
	if _, err := s.Dispatch(ctx, Request{Op: OpDiskHealth, Params: json.RawMessage(`{"device":"/etc/passwd"}`)}); err == nil {
		t.Error("non-disk path accepted for disk.health")
	}
}

// fakeDocker is a docker engine that records every method and path it sees.
func fakeDocker(t *testing.T) (string, *[]string, *atomic.Int32) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	var bad atomic.Int32
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Method != http.MethodGet {
			bad.Add(1)
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/containers/json"):
			w.Write([]byte(`[{"Id":"0123456789abcdef0123","Names":["/web"],"Image":"nginx:1","State":"running","Status":"Up 2 hours (healthy)","Ports":[{"PublicPort":8080,"PrivatePort":80,"Type":"tcp"}]}]`))
		case strings.HasSuffix(r.URL.Path, "/json"):
			w.Write([]byte(`{"Id":"0123456789abcdef","Name":"/web","RestartCount":3,"State":{"Status":"running","Health":{"Status":"healthy"}},"Config":{"Image":"nginx:1","Env":["DB_PASSWORD=hunter2hunter2"]}}`))
		default:
			w.Write([]byte(`{}`))
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock, &seen, &bad
}

func TestDockerIsGETOnlyAndProjected(t *testing.T) {
	sock, seen, bad := fakeDocker(t)
	s, _ := testServer(t, "")
	s.DockerSocket = sock
	ctx := context.Background()
	for _, q := range []DockerParams{{Query: "ping"}, {Query: "list"}, {Query: "inspect", ID: "web"}, {Query: "stats", ID: "web"}, {Query: "logs", ID: "web"}, {Query: "events"}} {
		p, _ := json.Marshal(q)
		if _, err := s.Dispatch(ctx, Request{Op: OpDockerQuery, Params: p}); err != nil {
			t.Fatalf("%s: %v", q.Query, err)
		}
	}
	if bad.Load() != 0 {
		t.Fatalf("non-GET request reached docker: %v", *seen)
	}
	// Mutating or arbitrary queries cannot even be expressed.
	for _, q := range []DockerParams{{Query: "start", ID: "web"}, {Query: "inspect", ID: "../../images/json"}, {Query: "inspect", ID: "a/b"}, {Query: "exec", ID: "web"}, {Query: "inspect", ID: ""}} {
		p, _ := json.Marshal(q)
		if _, err := s.Dispatch(ctx, Request{Op: OpDockerQuery, Params: p}); err == nil {
			t.Errorf("query %+v accepted", q)
		}
	}
	p, _ := json.Marshal(DockerParams{Query: "inspect", ID: "web"})
	res, _ := s.Dispatch(ctx, Request{Op: OpDockerQuery, Params: p})
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "Env") {
		t.Fatalf("environment leaked through inspect projection: %s", b)
	}
}

// Every Docker query used to build its own http.Transport, which kept an idle
// socket and two goroutines alive forever. Hundreds of queries must not grow
// the goroutine count.
func TestDockerQueriesDoNotLeakConnections(t *testing.T) {
	sock, _, _ := fakeDocker(t)
	s, _ := testServer(t, "")
	s.DockerSocket = sock
	ctx := context.Background()
	p, _ := json.Marshal(DockerParams{Query: "ping"})
	if _, err := s.Dispatch(ctx, Request{Op: OpDockerQuery, Params: p}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()
	for i := 0; i < 500; i++ {
		if _, err := s.Dispatch(ctx, Request{Op: OpDockerQuery, Params: p}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+10 {
		t.Fatalf("goroutines grew from %d to %d after 500 docker queries: connections are leaking", before, after)
	}
}

func TestSocketPeerCredentialCheck(t *testing.T) {
	s, sock := testServer(t, "")
	s.PeerUID = func(net.Conn) (uint32, error) { return 4242, nil } // someone else
	s.AllowUID = 1000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Listen(ctx, sock)
	time.Sleep(150 * time.Millisecond)
	c := NewClient(sock)
	err := c.Call(ctx, OpUnitStatus, UnitParams{Units: []string{"nginx.service"}}, nil)
	if err == nil {
		t.Fatal("connection from a foreign uid was served")
	}
	s.PeerUID = func(net.Conn) (uint32, error) { return 1000, nil }
	var out []UnitState
	s.Exec = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("ActiveState=active\nSubState=running\n"), nil
	}
	if err := c.Call(ctx, OpUnitStatus, UnitParams{Units: []string{"nginx.service"}}, &out); err != nil || len(out) != 1 || out[0].Active != "active" {
		t.Fatalf("allowed uid refused: %v %v", err, out)
	}
	if err := c.Call(ctx, "bogus", nil, nil); err == nil {
		t.Fatal("unknown op over the socket accepted")
	}
}
