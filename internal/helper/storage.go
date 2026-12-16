package helper

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Storage map and deletion (STM-001..003). The helper enforces every rule
// here itself; the agent's checks only produce clearer messages.
const (
	OpStorageScan    = "storage.scan"
	OpStorageTrash   = "storage.trash"
	OpStorageList    = "storage.trash_list"
	OpStorageRestore = "storage.restore"
	OpStoragePurge   = "storage.purge"
)

// TrashDirName is the per-folder trash inside each allowlisted folder.
const TrashDirName = ".spudshell-trash"

// DefaultDeleteAllowlist is the root-owned list of folders whose contents may
// be deleted.
const DefaultDeleteAllowlist = "/etc/spudshell/delete-allowlist"

type StorageScanParams struct {
	Action string `json:"action"` // start | view
	Path   string `json:"path,omitempty"`
}

type StorageTrashParams struct {
	Path   string `json:"path"`
	ItemID string `json:"itemId"` // device and inode as shown by the scan
}

type StorageItemParams struct {
	Root string `json:"root"` // the allowlisted folder holding the trash
	ID   string `json:"id"`
}

// StorageNode is one file or folder in a scan view.
type StorageNode struct {
	Name      string         `json:"name"`
	Path      string         `json:"path,omitempty"`
	ItemID    string         `json:"itemId,omitempty"`
	Bytes     int64          `json:"bytes"`
	Files     int64          `json:"files"`
	Dir       bool           `json:"dir"`
	Deletable bool           `json:"deletable"`
	Other     bool           `json:"other,omitempty"` // several small entries grouped
	Children  []*StorageNode `json:"children,omitempty"`
}

type StorageView struct {
	State      string       `json:"state"` // none | running | done | failed
	Root       string       `json:"root,omitempty"`
	StartedAt  int64        `json:"startedAt,omitempty"`
	FinishedAt int64        `json:"finishedAt,omitempty"`
	Seen       int64        `json:"seen"`    // entries visited so far
	Skipped    int64        `json:"skipped"` // entries that could not be read
	Truncated  bool         `json:"truncated,omitempty"`
	Error      string       `json:"error,omitempty"`
	Node       *StorageNode `json:"node,omitempty"`
	Roots      []string     `json:"roots"`     // what can be scanned
	Allowlist  []string     `json:"allowlist"` // folders whose contents can be deleted
}

type TrashItem struct {
	ID        string `json:"id"`
	Root      string `json:"root"`
	Path      string `json:"path"` // where it was
	Name      string `json:"name"`
	Dir       bool   `json:"dir"`
	Bytes     int64  `json:"bytes"`
	TrashedAt int64  `json:"trashedAt"`
}

type StorageResult struct {
	Item   TrashItem `json:"item"`
	DryRun bool      `json:"dryRun,omitempty"`
}

// protectedExact are folders that can never be allowlisted or deleted
// themselves, though a folder below them may be listed.
var protectedExact = []string{"/", "/home", "/root", "/var", "/var/home", "/var/roothome", "/srv", "/mnt", "/media", "/opt"}

// protectedTrees are refused entirely: the operating system, Spudshell and
// Tailscale, and the temporary folders (the helper sees a private /tmp).
var protectedTrees = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc", "/run", "/sbin", "/sys", "/usr", "/var/lib", "/tmp", "/var/tmp"}

// within reports whether path is dir or lies below it.
func within(path, dir string) bool {
	return path == dir || dir == "/" || strings.HasPrefix(path, dir+"/")
}

func cleanAbs(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && utf8.ValidString(p) && !strings.ContainsAny(p, "\x00\n")
}

// ProtectedPath reports paths that can never be deleted or allowlisted.
func ProtectedPath(p string) bool {
	for _, d := range protectedExact {
		if p == d {
			return true
		}
	}
	for _, d := range protectedTrees {
		if within(p, d) {
			return true
		}
	}
	return false
}

func inTrash(p string) bool {
	for _, c := range strings.Split(p, "/") {
		if c == TrashDirName {
			return true
		}
	}
	return false
}

// ValidDeleteFolder checks a folder before it is put on the allowlist.
func ValidDeleteFolder(p string) error {
	switch {
	case !cleanAbs(p):
		return errors.New("use an absolute path without '.', '..' or a trailing slash")
	case ProtectedPath(p):
		return fmt.Errorf("%s is a system folder and can never be allowlisted", p)
	case inTrash(p):
		return errors.New("a trash folder cannot be allowlisted")
	}
	return nil
}

// deleteRoot returns the allowlisted folder that permits deleting target.
func deleteRoot(target string, allow []string) (string, error) {
	if !cleanAbs(target) {
		return "", fmt.Errorf("%w: not a clean absolute path", ErrRefused)
	}
	if ProtectedPath(target) {
		return "", fmt.Errorf("%w: %s is protected", ErrRefused, target)
	}
	if inTrash(target) {
		return "", fmt.Errorf("%w: items in a trash folder are purged from the trash list", ErrRefused)
	}
	root := ""
	for _, a := range allow {
		if within(a, target) {
			return "", fmt.Errorf("%w: an allowlisted folder, or a folder containing one, cannot be deleted", ErrRefused)
		}
		if within(target, a) && len(a) > len(root) {
			root = a
		}
	}
	if root == "" {
		return "", fmt.Errorf("%w: this is not inside a folder on the delete allowlist", ErrRefused)
	}
	return root, nil
}

// ReadDeleteAllowlist parses the allowlist. A file that someone other than
// root (or the reading user) could have written is refused.
func ReadDeleteAllowlist(path string) ([]string, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 || !ok || (sys.Uid != 0 && int(sys.Uid) != os.Geteuid()) {
		return nil, fmt.Errorf("%s must be a regular file owned by root and writable only by its owner", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || ValidDeleteFolder(l) != nil {
			continue
		}
		out = append(out, l)
	}
	return out, nil
}
