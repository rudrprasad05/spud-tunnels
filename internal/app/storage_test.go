//go:build linux

package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/spud/spudshell/internal/helper"
)

// TestStorageMapEndToEnd drives the storage map through the owner API, a real
// agent and a real helper (STM-001..003).
func TestStorageMapEndToEnd(t *testing.T) {
	// /tmp is protected, so the deletable data lives beside the package.
	data, err := os.MkdirTemp(".", "stm-test-")
	if err != nil {
		t.Fatal(err)
	}
	data, _ = filepath.Abs(data)
	data, _ = filepath.EvalSymlinks(data)
	t.Cleanup(func() { os.RemoveAll(data) })
	if helper.ProtectedPath(data) {
		t.Skip("the checkout is inside a protected folder")
	}
	victim := filepath.Join(data, "victim")
	if err := os.WriteFile(victim, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}

	side := t.TempDir()
	list, sock := filepath.Join(side, "delete-allowlist"), filepath.Join(side, "h.sock")
	if err := os.WriteFile(list, []byte(data+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	h := &helper.Server{Version: "test", Log: slog.Default(), AllowUID: uint32(os.Getuid()), DeleteAllowlistFile: list}
	go func() { _ = h.Serve(ln) }()
	t.Setenv("SPUDSHELL_HELPER_SOCKET", sock)

	base, n, stop := startAgent(t)
	defer stop()
	setup, err := n.Creds.Create(context.Background(), "correct horse battery staple", "test-hub")
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(setup.TOTPSecret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := client(t, nil, "")
	login, _ := json.Marshal(map[string]string{"password": "correct horse battery staple", "code": code})
	status, body := do(t, c, "POST", base+"/api/v1/session", string(login), map[string]string{"Origin": base})
	var sess struct{ CSRFToken string }
	if status != 200 || json.Unmarshal([]byte(body), &sess) != nil {
		t.Fatalf("login = %d %s", status, body)
	}
	dev := base + "/api/v1/devices/" + n.Self.ID
	call := func(method, path string, in any, want int) []byte {
		t.Helper()
		b := ""
		if in != nil {
			j, _ := json.Marshal(in)
			b = string(j)
		}
		status, out := do(t, c, method, dev+path, b, map[string]string{"Origin": base, "X-CSRF-Token": sess.CSRFToken})
		if status != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, status, out, want)
		}
		return []byte(out)
	}

	// Both opt-ins start off.
	call("POST", "/storage/map/scan", map[string]string{"path": data}, 403)
	call("GET", "/storage/trash", nil, 403)
	call("PUT", "/settings/optins/storage_map", map[string]any{"enabled": true, "acknowledged": true}, 200)
	call("PUT", "/settings/optins/delete_files", map[string]any{"enabled": true}, 200)

	call("POST", "/storage/map/scan", map[string]string{"path": data}, 200)
	var m struct{ View helper.StorageView }
	for i := 0; ; i++ {
		if err := json.Unmarshal(call("GET", "/storage/map", nil, 200), &m); err != nil {
			t.Fatal(err)
		}
		if m.View.State == "done" {
			break
		}
		if i > 200 {
			t.Fatalf("scan did not finish: %+v", m.View)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(m.View.Node.Children) != 1 || !m.View.Node.Children[0].Deletable {
		t.Fatalf("view: %+v", m.View.Node)
	}
	item := m.View.Node.Children[0]
	req := map[string]string{"path": item.Path, "itemId": item.ItemID, "confirm": "wrong", "deviceId": n.Self.ID}
	call("POST", "/actions/trash", req, 400)
	req["confirm"] = "victim"
	call("POST", "/actions/trash", req, 200)

	var tr struct{ Items []helper.TrashItem }
	if err := json.Unmarshal(call("GET", "/storage/trash", nil, 200), &tr); err != nil || len(tr.Items) != 1 {
		t.Fatalf("trash: %v %+v", err, tr)
	}
	act := map[string]string{"root": tr.Items[0].Root, "id": tr.Items[0].ID, "deviceId": n.Self.ID}
	call("POST", "/actions/trash-restore", act, 200)
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("not restored")
	}

	var res helper.StorageResult
	if err := json.Unmarshal(call("POST", "/actions/trash", req, 200), &res); err != nil {
		t.Fatal(err)
	}
	act["id"] = res.Item.ID
	call("POST", "/actions/trash-purge", act, 400) // needs the typed name
	act["confirm"] = "victim"
	call("POST", "/actions/trash-purge", act, 200)
	if _, err := os.Stat(victim); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
}
