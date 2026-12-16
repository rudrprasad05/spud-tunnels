//go:build linux

package helper

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Bounds on the retained scan tree (REL-003).
const (
	maxNodes     = 200_000
	maxFiles     = 50  // largest files kept per folder
	maxDepth     = 200 // folders nested deeper are counted as skipped
	viewDepth    = 3
	viewChildren = 100
)

const (
	beneath = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV
	dirFlag = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
)

var trashID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type storageState struct {
	mu   sync.Mutex // guards everything below
	view StorageView
	tree *node
}

type node struct {
	name     string
	ino, dev uint64
	bytes    int64
	files    int64
	dir      bool
	other    bool
	children []*node
}

func (s *Server) storageOp(req Request) (any, error) {
	switch req.Op {
	case OpStorageScan:
		var p StorageScanParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		switch p.Action {
		case "start":
			return s.startScan(p.Path)
		case "view":
			return s.viewScan(p.Path)
		}
		return nil, fmt.Errorf("%w: action must be start or view", ErrRefused)
	case OpStorageTrash:
		var p StorageTrashParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.trash(p)
	case OpStorageList:
		return s.trashList()
	case OpStorageRestore, OpStoragePurge:
		var p StorageItemParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.trashAct(p, req.Op == OpStoragePurge)
	}
	return nil, fmt.Errorf("%w: unknown operation", ErrRefused)
}

func (s *Server) deleteAllowlist() ([]string, error) {
	l, err := ReadDeleteAllowlist(s.DeleteAllowlistFile)
	if err != nil {
		return nil, fmt.Errorf("%w: delete allowlist: %v", ErrRefused, err)
	}
	return l, nil
}

// ---- opening --------------------------------------------------------------

func openat2(dirfd int, path string, flags int, resolve uint64) (int, error) {
	how := unix.OpenHow{Flags: uint64(flags), Resolve: resolve}
	for i := 0; ; i++ {
		fd, err := unix.Openat2(dirfd, path, &how)
		if (errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR)) && i < 16 {
			continue
		}
		return fd, err
	}
}

// openAbs opens a folder by absolute path, refusing any symlink on the way.
func openAbs(path string) (int, error) {
	return openat2(unix.AT_FDCWD, path, dirFlag, unix.RESOLVE_NO_SYMLINKS)
}

// openBelow opens a folder under dirfd without leaving it or its mount.
func openBelow(dirfd int, rel string) (int, error) {
	return openat2(dirfd, rel, dirFlag, beneath)
}

func readNames(fd int) ([]string, error) {
	// A fresh descriptor, so that reading does not move fd's offset.
	d, err := openat2(fd, ".", dirFlag, beneath)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(d), "dir")
	defer f.Close()
	return f.Readdirnames(-1)
}

func statAt(fd int, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	return st, err
}

func isDir(st unix.Stat_t) bool { return st.Mode&unix.S_IFMT == unix.S_IFDIR }

func itemID(dev, ino uint64) string {
	return strconv.FormatUint(dev, 10) + ":" + strconv.FormatUint(ino, 10)
}

// ---- mounts ---------------------------------------------------------------

var pseudoFS = map[string]bool{"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true, "tmpfs": true, "cgroup": true,
	"cgroup2": true, "securityfs": true, "debugfs": true, "tracefs": true, "bpf": true, "pstore": true, "mqueue": true,
	"hugetlbfs": true, "configfs": true, "fusectl": true, "squashfs": true, "overlay": true, "nsfs": true, "ramfs": true,
	"autofs": true, "efivarfs": true, "binfmt_misc": true, "selinuxfs": true, "rpc_pipefs": true, "fuse.portal": true}

type mount struct{ point, fstype string }

func mounts() ([]mount, error) {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var out []mount
	for _, l := range strings.Split(string(b), "\n") {
		before, after, ok := strings.Cut(l, " - ")
		f, g := strings.Fields(before), strings.Fields(after)
		if !ok || len(f) < 5 || len(g) < 1 {
			continue
		}
		out = append(out, mount{point: unescape.Replace(f[4]), fstype: g[0]})
	}
	return out, nil
}

// mountWithin reports a mount point at or below path.
func mountWithin(path string) (bool, error) {
	ms, err := mounts()
	if err != nil {
		return false, err
	}
	for _, m := range ms {
		if within(m.point, path) {
			return true, nil
		}
	}
	return false, nil
}

// scanRoots are the real filesystems plus the allowlisted folders.
func scanRoots(allow []string) []string {
	set := map[string]bool{"/": true}
	ms, _ := mounts()
	for _, m := range ms {
		if !pseudoFS[m.fstype] && !within(m.point, "/proc") && !within(m.point, "/sys") && !within(m.point, "/dev") &&
			!within(m.point, "/tmp") && !within(m.point, "/var/tmp") && !within(m.point, "/run/credentials") {
			if st, err := os.Stat(m.point); err == nil && st.IsDir() {
				set[m.point] = true
			}
		}
	}
	for _, a := range allow {
		set[a] = true
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ---- scan -----------------------------------------------------------------

type scanner struct {
	s     *storageState
	seen  map[[2]uint64]bool // hard links already counted
	nodes int
}

func (s *Server) startScan(root string) (any, error) {
	allow, err := s.deleteAllowlist()
	if err != nil {
		return nil, err
	}
	ok := false
	for _, r := range scanRoots(allow) {
		ok = ok || r == root
	}
	if !ok {
		return nil, fmt.Errorf("%w: choose a filesystem or an allowlisted folder to scan", ErrRefused)
	}
	st := &s.storage
	st.mu.Lock()
	if st.view.State == "running" {
		st.mu.Unlock()
		return nil, fmt.Errorf("%w: a scan is already running", ErrRefused)
	}
	fd, err := openAbs(root)
	if err != nil {
		st.mu.Unlock()
		return nil, fmt.Errorf("%w: cannot open %s: %v", ErrRefused, root, err)
	}
	var rs unix.Stat_t
	if err := unix.Fstat(fd, &rs); err != nil {
		unix.Close(fd)
		st.mu.Unlock()
		return nil, err
	}
	st.view = StorageView{State: "running", Root: root, StartedAt: time.Now().Unix()}
	st.tree = nil
	st.mu.Unlock()
	go func() {
		defer unix.Close(fd)
		sc := &scanner{s: st, seen: map[[2]uint64]bool{}}
		n := &node{name: root, dir: true, dev: rs.Dev, ino: rs.Ino, bytes: rs.Blocks * 512}
		err := sc.walk(fd, n, 0)
		st.mu.Lock()
		defer st.mu.Unlock()
		st.view.FinishedAt = time.Now().Unix()
		if err != nil {
			st.view.State, st.view.Error = "failed", err.Error()
			return
		}
		st.view.State, st.tree = "done", n
	}()
	return s.viewScan("")
}

// walk sizes the folder open at fd, staying on its filesystem.
func (sc *scanner) walk(fd int, n *node, depth int) error {
	names, err := readNames(fd)
	if err != nil {
		return err
	}
	var files []*node
	rest := &node{name: "small files", other: true}
	var seen, skipped int64
	for _, name := range names {
		st, err := statAt(fd, name)
		if err != nil {
			skipped++
			continue
		}
		seen++
		c := &node{name: name, dev: st.Dev, ino: st.Ino, bytes: st.Blocks * 512, dir: isDir(st)}
		if c.dir {
			if st.Dev != n.dev {
				continue // another filesystem or subvolume
			}
			cfd, err := openBelow(fd, name)
			if err != nil {
				if !errors.Is(err, unix.EXDEV) {
					skipped++
				}
				continue
			}
			if depth >= maxDepth {
				skipped++
			} else if err := sc.walk(cfd, c, depth+1); err != nil {
				skipped++
			}
			unix.Close(cfd)
			if sc.nodes < maxNodes {
				sc.nodes++
				n.children = append(n.children, c)
			} else {
				rest.bytes, rest.files = rest.bytes+c.bytes, rest.files+c.files
				sc.s.mu.Lock()
				sc.s.view.Truncated = true
				sc.s.mu.Unlock()
			}
		} else {
			if st.Nlink > 1 {
				k := [2]uint64{st.Dev, st.Ino}
				if sc.seen[k] {
					c.bytes = 0
				}
				sc.seen[k] = true
			}
			c.files = 1
			files = append(files, c)
		}
		n.bytes, n.files = n.bytes+c.bytes, n.files+c.files
	}
	sort.Slice(files, func(i, j int) bool { return files[i].bytes > files[j].bytes })
	for i, f := range files {
		if i < maxFiles && sc.nodes < maxNodes {
			sc.nodes++
			n.children = append(n.children, f)
		} else {
			rest.bytes, rest.files = rest.bytes+f.bytes, rest.files+1
		}
	}
	if rest.files > 0 || rest.bytes > 0 {
		n.children = append(n.children, rest)
	}
	sort.Slice(n.children, func(i, j int) bool { return n.children[i].bytes > n.children[j].bytes })
	sc.s.mu.Lock()
	sc.s.view.Seen += seen
	sc.s.view.Skipped += skipped
	sc.s.mu.Unlock()
	return nil
}

// find returns the chain of nodes from the scan root to path.
func find(tree *node, root, path string) []*node {
	if tree == nil || !within(path, root) {
		return nil
	}
	chain := []*node{tree}
	rel := strings.TrimPrefix(strings.TrimPrefix(path, root), "/")
	if rel == "" {
		return chain
	}
next:
	for _, part := range strings.Split(rel, "/") {
		for _, c := range chain[len(chain)-1].children {
			if !c.other && c.name == part {
				chain = append(chain, c)
				continue next
			}
		}
		return nil
	}
	return chain
}

func (s *Server) viewScan(path string) (any, error) {
	allow, err := s.deleteAllowlist()
	if err != nil {
		return nil, err
	}
	st := &s.storage
	st.mu.Lock()
	defer st.mu.Unlock()
	v := st.view
	if v.State == "" {
		v.State = "none"
	}
	v.Roots, v.Allowlist = scanRoots(allow), append([]string{}, allow...)
	if st.tree == nil {
		return v, nil
	}
	if path == "" {
		path = v.Root
	}
	chain := find(st.tree, v.Root, path)
	if chain == nil {
		path, chain = v.Root, []*node{st.tree}
	}
	n := chain[len(chain)-1]
	v.Node = render(n, path, allow, 0, n.bytes/200)
	return v, nil
}

// render copies part of the tree, grouping entries smaller than min.
func render(n *node, path string, allow []string, depth int, min int64) *StorageNode {
	out := &StorageNode{Name: n.name, Bytes: n.bytes, Files: n.files, Dir: n.dir, Other: n.other}
	if n.other {
		return out
	}
	if utf8.ValidString(path) {
		out.Path, out.ItemID = path, itemID(n.dev, n.ino)
		_, err := deleteRoot(path, allow)
		out.Deletable = err == nil
	}
	if depth >= viewDepth {
		return out
	}
	rest := &StorageNode{Name: "small entries", Other: true}
	for _, c := range n.children {
		if len(out.Children) >= viewChildren || (depth > 0 && c.bytes < min) || c.other {
			rest.Bytes, rest.Files = rest.Bytes+c.bytes, rest.Files+c.files
			continue
		}
		out.Children = append(out.Children, render(c, filepath.Join(path, c.name), allow, depth+1, min))
	}
	if rest.Bytes > 0 || rest.Files > 0 {
		out.Children = append(out.Children, rest)
	}
	return out
}

// dropFromTree removes a trashed item from the cached scan.
func (s *Server) dropFromTree(path string) {
	st := &s.storage
	st.mu.Lock()
	defer st.mu.Unlock()
	chain := find(st.tree, st.view.Root, path)
	if len(chain) < 2 {
		return
	}
	gone, parent := chain[len(chain)-1], chain[len(chain)-2]
	for i, c := range parent.children {
		if c == gone {
			parent.children = append(parent.children[:i], parent.children[i+1:]...)
			break
		}
	}
	for _, n := range chain[:len(chain)-1] {
		n.bytes, n.files = n.bytes-gone.bytes, n.files-gone.files
	}
}

// ---- trash ----------------------------------------------------------------

// openTrash opens root's trash, creating it when asked. It refuses one that
// the helper did not make.
func openTrash(rootfd int, create bool) (int, error) {
	if create {
		if err := unix.Mkdirat(rootfd, TrashDirName, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			return -1, err
		}
	}
	fd, err := openBelow(rootfd, TrashDirName)
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || int(st.Uid) != os.Geteuid() || st.Mode&0o077 != 0 {
		unix.Close(fd)
		return -1, fmt.Errorf("%w: the trash folder has the wrong owner or permissions", ErrRefused)
	}
	return fd, nil
}

// sizeAt totals an item and fails if it reaches into another mount.
func sizeAt(dirfd int, name string, depth int) (int64, error) {
	st, err := statAt(dirfd, name)
	if err != nil {
		return 0, err
	}
	total := st.Blocks * 512
	if !isDir(st) {
		return total, nil
	}
	if depth > maxDepth {
		return 0, fmt.Errorf("%w: folders are nested too deeply", ErrRefused)
	}
	fd, err := openBelow(dirfd, name)
	if errors.Is(err, unix.EXDEV) {
		return 0, fmt.Errorf("%w: it contains a mount point", ErrRefused)
	}
	if err != nil {
		return 0, err
	}
	defer unix.Close(fd)
	names, err := readNames(fd)
	if err != nil {
		return 0, err
	}
	for _, n := range names {
		b, err := sizeAt(fd, n, depth+1)
		if err != nil {
			return 0, err
		}
		total += b
	}
	return total, nil
}

// removeAt deletes an item without following symlinks or crossing mounts.
func removeAt(dirfd int, name string, depth int) error {
	st, err := statAt(dirfd, name)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	if !isDir(st) {
		return unix.Unlinkat(dirfd, name, 0)
	}
	if depth > maxDepth+2 {
		return fmt.Errorf("%w: folders are nested too deeply", ErrRefused)
	}
	fd, err := openBelow(dirfd, name)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	names, err := readNames(fd)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := removeAt(fd, n, depth+1); err != nil {
			return err
		}
	}
	return unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
}

func (s *Server) trash(p StorageTrashParams) (any, error) {
	s.trashMu.Lock()
	defer s.trashMu.Unlock()
	allow, err := s.deleteAllowlist()
	if err != nil {
		return nil, err
	}
	root, err := deleteRoot(p.Path, allow)
	if err != nil {
		return nil, err
	}
	rootfd, err := openAbs(root)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open %s: %v", ErrRefused, root, err)
	}
	defer unix.Close(rootfd)
	rel, err := filepath.Rel(root, p.Path)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid path", ErrRefused)
	}
	parent, err := openBelow(rootfd, filepath.Dir(rel))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open the containing folder (symlinks and mounts are refused): %v", ErrRefused, err)
	}
	defer unix.Close(parent)
	name := filepath.Base(rel)
	st, err := statAt(parent, name)
	if err != nil || itemID(st.Dev, st.Ino) != p.ItemID {
		return nil, fmt.Errorf("%w: this is no longer the item shown; scan again", ErrRefused)
	}
	if m, err := mountWithin(p.Path); err != nil || m {
		return nil, fmt.Errorf("%w: it is, or contains, a mount point", ErrRefused)
	}
	bytes, err := sizeAt(parent, name, 0)
	if err != nil {
		return nil, err
	}
	var idb [16]byte
	if _, err := rand.Read(idb[:]); err != nil {
		return nil, err
	}
	item := TrashItem{ID: hex.EncodeToString(idb[:]), Root: root, Path: p.Path, Name: name, Dir: isDir(st), Bytes: bytes, TrashedAt: time.Now().Unix()}
	if s.DryRun {
		s.Log.Warn("DRY RUN: would trash", "path", p.Path)
		return StorageResult{Item: item, DryRun: true}, nil
	}
	trash, err := openTrash(rootfd, true)
	if err != nil {
		return nil, fmt.Errorf("cannot use the trash folder: %w", err)
	}
	defer unix.Close(trash)
	if err := unix.Mkdirat(trash, item.ID, 0o700); err != nil {
		return nil, err
	}
	slot, err := openBelow(trash, item.ID)
	if err != nil {
		return nil, err
	}
	defer unix.Close(slot)
	// Metadata first: an interrupted move then leaves a listed, purgeable entry.
	if err := writeMeta(slot, item); err != nil {
		_ = removeAt(trash, item.ID, 0)
		return nil, err
	}
	s.Log.Warn("moving to trash", "path", p.Path, "id", item.ID)
	if err := unix.Renameat2(parent, name, slot, "item", unix.RENAME_NOREPLACE); err != nil {
		_ = removeAt(trash, item.ID, 0)
		if errors.Is(err, unix.EXDEV) {
			return nil, fmt.Errorf("%w: it is on a different filesystem or subvolume from %s", ErrRefused, root)
		}
		return nil, fmt.Errorf("move failed: %v", err)
	}
	// The name may have been swapped between the check and the move.
	if now, err := statAt(slot, "item"); err != nil || itemID(now.Dev, now.Ino) != p.ItemID {
		if rerr := unix.Renameat2(slot, "item", parent, name, unix.RENAME_NOREPLACE); rerr == nil {
			_ = removeAt(trash, item.ID, 0)
		}
		return nil, fmt.Errorf("%w: the item changed while being moved; scan again", ErrRefused)
	}
	s.dropFromTree(p.Path)
	return StorageResult{Item: item}, nil
}

func writeMeta(slot int, item TrashItem) error {
	fd, err := unix.Openat(slot, "meta.json", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "meta.json")
	defer f.Close()
	if err := json.NewEncoder(f).Encode(item); err != nil {
		return err
	}
	return f.Sync()
}

// readItem reads one trash entry. Root comes from the allowlist, never the file.
func readItem(trash int, root, id string) (TrashItem, error) {
	var it TrashItem
	fd, err := openat2(trash, id+"/meta.json", unix.O_RDONLY|unix.O_CLOEXEC, beneath)
	if err != nil {
		return it, err
	}
	f := os.NewFile(uintptr(fd), "meta.json")
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, 1<<16)).Decode(&it); err != nil {
		return it, err
	}
	it.ID, it.Root = id, root
	if !cleanAbs(it.Path) || !within(it.Path, root) || it.Path == root || inTrash(it.Path) {
		return it, errors.New("invalid trash metadata")
	}
	it.Name = filepath.Base(it.Path)
	return it, nil
}

func (s *Server) trashList() (any, error) {
	allow, err := s.deleteAllowlist()
	if err != nil {
		return nil, err
	}
	out := []TrashItem{}
	for _, root := range allow {
		rootfd, err := openAbs(root)
		if err != nil {
			continue
		}
		trash, err := openTrash(rootfd, false)
		unix.Close(rootfd)
		if err != nil {
			continue
		}
		names, _ := readNames(trash)
		for _, id := range names {
			if it, err := readItem(trash, root, id); err == nil && trashID.MatchString(id) {
				out = append(out, it)
			}
		}
		unix.Close(trash)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TrashedAt > out[j].TrashedAt })
	return out, nil
}

// trashAct restores or permanently deletes one item that is in a trash.
func (s *Server) trashAct(p StorageItemParams, purge bool) (any, error) {
	s.trashMu.Lock()
	defer s.trashMu.Unlock()
	allow, err := s.deleteAllowlist()
	if err != nil {
		return nil, err
	}
	listed := false
	for _, a := range allow {
		listed = listed || a == p.Root
	}
	if !listed || !trashID.MatchString(p.ID) {
		return nil, fmt.Errorf("%w: no such item in the trash", ErrRefused)
	}
	rootfd, err := openAbs(p.Root)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open %s: %v", ErrRefused, p.Root, err)
	}
	defer unix.Close(rootfd)
	trash, err := openTrash(rootfd, false)
	if err != nil {
		return nil, fmt.Errorf("%w: no such item in the trash", ErrRefused)
	}
	defer unix.Close(trash)
	item, err := readItem(trash, p.Root, p.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: no such item in the trash", ErrRefused)
	}
	if s.DryRun {
		s.Log.Warn("DRY RUN: would change trash", "path", item.Path, "purge", purge)
		return StorageResult{Item: item, DryRun: true}, nil
	}
	if purge {
		if m, err := mountWithin(filepath.Join(p.Root, TrashDirName, p.ID)); err != nil || m {
			return nil, fmt.Errorf("%w: it contains a mount point", ErrRefused)
		}
		s.Log.Warn("purging from trash", "path", item.Path, "id", item.ID)
		if err := removeAt(trash, p.ID, 0); err != nil {
			return nil, fmt.Errorf("purge failed: %v", err)
		}
		return StorageResult{Item: item}, nil
	}
	slot, err := openBelow(trash, p.ID)
	if err != nil {
		return nil, err
	}
	defer unix.Close(slot)
	rel, err := filepath.Rel(p.Root, item.Path)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid path", ErrRefused)
	}
	parent, err := openBelow(rootfd, filepath.Dir(rel))
	if err != nil {
		return nil, fmt.Errorf("%w: the original folder %s is not available; recreate it first", ErrRefused, filepath.Dir(item.Path))
	}
	defer unix.Close(parent)
	s.Log.Warn("restoring from trash", "path", item.Path, "id", item.ID)
	if err := unix.Renameat2(slot, "item", parent, filepath.Base(rel), unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("%w: something already exists at %s", ErrRefused, item.Path)
		}
		return nil, fmt.Errorf("restore failed: %v", err)
	}
	_ = removeAt(trash, p.ID, 0)
	return StorageResult{Item: item}, nil
}
