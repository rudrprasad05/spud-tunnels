// Package helper defines the privileged-helper protocol (v1) and server. The
// helper is a separate root service on a Unix socket. It speaks a fixed set of
// typed operations and has no shell, no arbitrary exec and no file writes
// (architecture §6).
package helper

import (
	"encoding/json"
	"errors"
	"github.com/spud/spudshell/internal/platform"
	"regexp"
	"strings"
)

// ProtocolVersion is negotiated in the hello handshake.
const ProtocolVersion = 1

// DefaultSocket is where the helper listens in production.
var DefaultSocket = platform.HelperSocket

// Operation names.
const (
	OpReboot      = "system.reboot"
	OpShutdown    = "system.shutdown"
	OpRestartUnit = "systemd.restart"
	OpDockerQuery = "docker.query"
	OpDiskHealth  = "disk.health"
	OpReadAuth    = "read.auth_events"
	OpReadSockets = "read.sockets"
	OpReadProcs   = "read.processes"
	OpUnitStatus  = "systemd.status"
)

// Ops lists every operation the helper accepts. Anything else is refused.
var Ops = []string{OpReboot, OpShutdown, OpRestartUnit, OpDockerQuery, OpDiskHealth, OpReadAuth, OpReadSockets, OpUnitStatus, OpWoL, OpSignalProc,
	OpUpdateStatus, OpUpdateReady, OpUpdateApply, OpUpdateRollback,
	OpStorageScan, OpStorageTrash, OpStorageList, OpStorageRestore, OpStoragePurge}

type Hello struct {
	Hello   int      `json:"hello"`
	Version string   `json:"version,omitempty"`
	Ops     []string `json:"ops,omitempty"`
}

type Request struct {
	Op     string          `json:"op"`
	Params json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	OK     bool            `json:"ok"`
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

// Typed parameters --------------------------------------------------------

type RebootParams struct {
	RequestID string `json:"requestId"`
}

type RestartParams struct {
	Unit string `json:"unit"`
}

type DockerParams struct {
	Query string `json:"query"` // ping|list|inspect|stats|events|logs
	ID    string `json:"id,omitempty"`
	Tail  int    `json:"tail,omitempty"`
	Since int64  `json:"since,omitempty"`
	Until int64  `json:"until,omitempty"`
}

type DiskParams struct {
	Device string `json:"device,omitempty"` // from the helper's own enumeration; empty = all
}

type AuthParams struct {
	Since int64 `json:"since"`
	Limit int   `json:"limit"`
}

type UnitParams struct {
	Units []string `json:"units"`
}

// Validation ----------------------------------------------------------------

var (
	unitRe   = regexp.MustCompile(`^[A-Za-z0-9:_.@\\-]{1,200}\.(service|timer|socket|mount|path)$`)
	dockerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	diskRe   = regexp.MustCompile(`^/dev/(sd[a-z]+|vd[a-z]+|hd[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|disk[0-9]+)$`)
)

var ErrRefused = errors.New("refused")

// ValidUnitName accepts only exact unit names: no globs or whitespace.
func ValidUnitName(u string) bool {
	return unitRe.MatchString(u) && !strings.ContainsAny(u, "*?[] ")
}

// ProtectedUnit reports units that can never be restarted through Spudshell
// (ACT-005): Spudshell's own and Tailscale's.
func ProtectedUnit(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "spudshell") || strings.HasPrefix(l, "tailscale")
}
