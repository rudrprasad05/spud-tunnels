//go:build linux

package helper

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Temporary directories live under /tmp, which is protected, so the tests work
// in a scratch folder inside the package directory.
func storageFixture(t *testing.T) (*Server, string, string) {
	t.Helper()
	base, err := os.MkdirTemp(".", "stm-test-")
	if err != nil {
		t.Fatal(err)
	}
	base, _ = filepath.Abs(base)
	base, _ = filepath.EvalSymlinks(base)
	t.Cleanup(func() { os.RemoveAll(base) })
	if ProtectedPath(base) {
		t.Skip("the checkout is inside a protected folder")
	}
	root := filepath.Join(base, "data")
	list := filepath.Join(base, "allow")
	must(t, os.MkdirAll(filepath.Join(root, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, "sub", "a"), make([]byte, 8192), 0o644))
	must(t, os.WriteFile(filepath.Join(base, "outside"), []byte("keep"), 0o644))
	must(t, os.WriteFile(list, []byte("/\n/etc\n"+root+"\n"), 0o644))
	return &Server{DeleteAllowlistFile: list, Log: slog.Default()}, base, root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func call[T any](t *testing.T, s *Server, op string, params any) (T, error) {
	t.Helper()
	b, _ := json.Marshal(params)
	var out T
	res, err := s.Dispatch(context.Background(), Request{Op: op, Params: b})
	if err != nil {
		return out, err
	}
	b, _ = json.Marshal(res)
	must(t, json.Unmarshal(b, &out))
	return out, nil
}

func idOf(t *testing.T, path string) string {
	t.Helper()
	st, err := os.Lstat(path)
	must(t, err)
	return fileID(st)
}

func TestDeleteRootRefusals(t *testing.T) {
	allow := []string{"/home/a/files", "/home/a/files/keep/deep"}
	for _, p := range []string{"/", "/etc", "/etc/passwd", "/home", "/root", "/usr/bin/x", "/var/lib/spudshell", "/tmp/x",
		"/home/a", "/home/a/files", "/home/a/files/keep", "/home/a/files/../x", "/home/a/filesx", "relative",
		"/home/a/files/.spudshell-trash", "/home/a/files/.spudshell-trash/x"} {
		if _, err := deleteRoot(p, allow); err == nil {
			t.Errorf("%q must be refused", p)
		}
	}
	for _, p := range []string{"/home/a/files/x", "/home/a/files/keep/other", "/home/a/files/keep/deep/x"} {
		if _, err := deleteRoot(p, allow); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"/", "/home", "/etc/x", "/var", "/var/lib/x", "/usr"} {
		if ValidDeleteFolder(p) == nil {
			t.Errorf("%q must not be allowlistable", p)
		}
	}
}

func TestAllowlistMustNotBeWritableByOthers(t *testing.T) {
	s, _, _ := storageFixture(t)
	l, err := ReadDeleteAllowlist(s.DeleteAllowlistFile)
	if err != nil || len(l) != 1 {
		t.Fatalf("protected entries must be dropped: %v %v", l, err)
	}
	must(t, os.Chmod(s.DeleteAllowlistFile, 0o666))
	if _, err := ReadDeleteAllowlist(s.DeleteAllowlistFile); err == nil {
		t.Fatal("a world-writable allowlist must be refused")
	}
}

func TestTrashRestorePurge(t *testing.T) {
	s, _, root := storageFixture(t)
	sub := filepath.Join(root, "sub")
	res, err := call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: sub, ItemID: idOf(t, sub)})
	must(t, err)
	if _, err := os.Lstat(sub); !os.IsNotExist(err) {
		t.Fatal("not moved")
	}
	list, err := call[[]TrashItem](t, s, OpStorageList, nil)
	must(t, err)
	if len(list) != 1 || list[0].Path != sub || list[0].Bytes < 8192 {
		t.Fatalf("list: %+v", list)
	}
	item := StorageItemParams{Root: root, ID: res.Item.ID}

	must(t, os.Mkdir(sub, 0o755))
	if _, err := call[StorageResult](t, s, OpStorageRestore, item); err == nil {
		t.Fatal("restore must not overwrite")
	}
	must(t, os.Remove(sub))
	_, err = call[StorageResult](t, s, OpStorageRestore, item)
	must(t, err)
	_, err = os.Stat(filepath.Join(sub, "a"))
	must(t, err)

	res, err = call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: sub, ItemID: idOf(t, sub)})
	must(t, err)
	item.ID = res.Item.ID
	_, err = call[StorageResult](t, s, OpStoragePurge, item)
	must(t, err)
	list, err = call[[]TrashItem](t, s, OpStorageList, nil)
	must(t, err)
	if len(list) != 0 {
		t.Fatalf("list after purge: %+v", list)
	}
}

func TestTrashRefusesSymlinksAndStaleItems(t *testing.T) {
	s, base, root := storageFixture(t)
	must(t, os.Symlink(base, filepath.Join(root, "link")))
	through := filepath.Join(root, "link", "outside")
	if _, err := call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: through, ItemID: idOf(t, through)}); err == nil {
		t.Fatal("a path through a symlink must be refused")
	}
	sub := filepath.Join(root, "sub")
	if _, err := call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: sub, ItemID: "1:1"}); err == nil {
		t.Fatal("a changed item must be refused")
	}
	// The link itself may go; purging it must leave its target alone.
	link := filepath.Join(root, "link")
	res, err := call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: link, ItemID: idOf(t, link)})
	must(t, err)
	_, err = call[StorageResult](t, s, OpStoragePurge, StorageItemParams{Root: root, ID: res.Item.ID})
	must(t, err)
	_, err = os.Stat(filepath.Join(base, "outside"))
	must(t, err)
}

func TestTrashRefusesForeignTrashFolder(t *testing.T) {
	s, base, root := storageFixture(t)
	must(t, os.Symlink(base, filepath.Join(root, TrashDirName)))
	sub := filepath.Join(root, "sub")
	if _, err := call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: sub, ItemID: idOf(t, sub)}); err == nil {
		t.Fatal("a symlinked trash folder must be refused")
	}
	_, err := os.Stat(sub)
	must(t, err)
}

func TestScan(t *testing.T) {
	s, base, root := storageFixture(t)
	must(t, os.Symlink(base, filepath.Join(root, "link")))
	if _, err := call[StorageView](t, s, OpStorageScan, StorageScanParams{Action: "start", Path: base}); err == nil {
		t.Fatal("only filesystems and allowlisted folders can be scanned")
	}
	v, err := call[StorageView](t, s, OpStorageScan, StorageScanParams{Action: "start", Path: root})
	must(t, err)
	for i := 0; v.State == "running" && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
		v, err = call[StorageView](t, s, OpStorageScan, StorageScanParams{Action: "view"})
		must(t, err)
	}
	if v.State != "done" || v.Node == nil || v.Node.Files != 2 || v.Node.Deletable {
		t.Fatalf("view: %+v %+v", v, v.Node)
	}
	var sub *StorageNode
	for _, c := range v.Node.Children {
		if c.Name == "sub" {
			sub = c
		}
	}
	if sub == nil || !sub.Deletable || sub.Bytes < 8192 {
		t.Fatalf("sub: %+v", sub)
	}
	before := v.Node.Bytes
	_, err = call[StorageResult](t, s, OpStorageTrash, StorageTrashParams{Path: sub.Path, ItemID: sub.ItemID})
	must(t, err)
	v, err = call[StorageView](t, s, OpStorageScan, StorageScanParams{Action: "view"})
	must(t, err)
	if v.Node.Bytes >= before {
		t.Fatal("the cached scan must drop the trashed item")
	}
}

func fileID(st os.FileInfo) string {
	sys := st.Sys().(*syscall.Stat_t)
	return itemID(uint64(sys.Dev), sys.Ino)
}
