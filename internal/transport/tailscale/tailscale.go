// Package tailscale is the Phase 1 PeerTransport. It reads the local daemon's
// state with `tailscale status --json` under a bounded timeout and has no
// dependency on any Tailscale Go module.
package tailscale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/transport"
)

const Kind = "tailscale"

// Runner abstracts command execution so tests can feed canned output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

func execRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// The macOS app's binary only acts as a CLI when told to.
	cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1")
	return cmd.CombinedOutput()
}

// findBinary locates the CLI. launchd services get a minimal PATH, so the
// usual macOS install locations are checked too.
func findBinary() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	if runtime.GOOS == "darwin" {
		for _, p := range []string{"/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return "tailscale"
}

type Transport struct {
	Binary  string
	Timeout time.Duration
	Run     Runner
	Dialer  net.Dialer

	mu     sync.Mutex
	cached transport.Status
	raw    *statusJSON
	at     time.Time
}

func New() *Transport {
	return &Transport{Binary: findBinary(), Timeout: 4 * time.Second, Run: execRunner, Dialer: net.Dialer{Timeout: 5 * time.Second}}
}

func (t *Transport) Kind() string { return Kind }

type statusJSON struct {
	Version        string   `json:"Version"`
	BackendState   string   `json:"BackendState"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	CurrentTailnet *struct {
		MagicDNSSuffix string `json:"MagicDNSSuffix"`
	} `json:"CurrentTailnet"`
	Self   peerJSON            `json:"Self"`
	Peer   map[string]peerJSON `json:"Peer"`
	Health []string            `json:"Health"`
}

type peerJSON struct {
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	OS           string   `json:"OS"`
	TailscaleIPs []string `json:"TailscaleIPs"`
	Online       bool     `json:"Online"`
	CurAddr      string   `json:"CurAddr"`
	Relay        string   `json:"Relay"`
	Active       bool     `json:"Active"`
	LastSeen     string   `json:"LastSeen"`
}

// ParseStatus converts `tailscale status --json` output.
func ParseStatus(out []byte) (transport.Status, error) {
	var s statusJSON
	if err := json.Unmarshal(out, &s); err != nil {
		return transport.Status{}, fmt.Errorf("unreadable tailscale status: %w", err)
	}
	return convert(&s), nil
}

func convert(s *statusJSON) transport.Status {
	st := transport.Status{Kind: Kind, Available: true, State: s.BackendState, Running: s.BackendState == "Running",
		Addresses: s.TailscaleIPs, DNSName: strings.TrimSuffix(s.Self.DNSName, "."), Version: s.Version, Peers: []transport.PeerInfo{}}
	for _, p := range s.Peer {
		st.Peers = append(st.Peers, transport.PeerInfo{Name: p.HostName, Addresses: p.TailscaleIPs, Path: pathOf(p), Online: p.Online, OS: p.OS,
			LastSeen: strings.TrimPrefix(p.LastSeen, "0001-01-01T00:00:00Z")})
	}
	return st
}

func pathOf(p peerJSON) transport.Path {
	switch {
	case !p.Online:
		return transport.PathOffline
	case p.CurAddr != "":
		return transport.PathDirect
	case p.Relay != "":
		return transport.PathRelayed
	default:
		return transport.PathUnknown
	}
}

func (t *Transport) fetch(ctx context.Context) (*statusJSON, transport.Status) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.raw != nil && time.Since(t.at) < 5*time.Second {
		return t.raw, t.cached
	}
	cctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	out, err := t.Run(cctx, t.Binary, "status", "--json")
	if err != nil {
		reason := "tailscale is not installed or not running"
		if errors.Is(err, exec.ErrNotFound) {
			reason = "the tailscale command was not found"
		}
		st := transport.Status{Kind: Kind, Available: false, State: "Unavailable", Error: reason, Addresses: []string{}, Peers: []transport.PeerInfo{}}
		return nil, st
	}
	var s statusJSON
	if err := json.Unmarshal(out, &s); err != nil {
		return nil, transport.Status{Kind: Kind, Available: false, State: "Unavailable", Error: "unreadable tailscale status", Addresses: []string{}, Peers: []transport.PeerInfo{}}
	}
	t.raw, t.cached, t.at = &s, convert(&s), time.Now()
	return t.raw, t.cached
}

func (t *Transport) Status(ctx context.Context) transport.Status {
	_, st := t.fetch(ctx)
	return st
}

func (t *Transport) ListenAddresses(ctx context.Context) ([]string, error) {
	raw, st := t.fetch(ctx)
	if raw == nil || !st.Running {
		return nil, errors.New("tailscale is not running; the agent only listens on Tailscale addresses")
	}
	return st.Addresses, nil
}

func (t *Transport) DialContext(ctx context.Context, p transport.Peer) (net.Conn, error) {
	for _, e := range p.Endpoints {
		if e.Kind != Kind {
			continue
		}
		return t.Dialer.DialContext(ctx, "tcp", e.Address)
	}
	return nil, transport.ErrNoEndpoint
}

// Path matches the peer's endpoint address against the daemon's peer list.
func (t *Transport) Path(ctx context.Context, p transport.Peer) transport.Path {
	raw, _ := t.fetch(ctx)
	if raw == nil {
		return transport.PathUnknown
	}
	for _, e := range p.Endpoints {
		if e.Kind != Kind {
			continue
		}
		host, _, err := net.SplitHostPort(e.Address)
		if err != nil {
			host = e.Address
		}
		for _, pe := range raw.Peer {
			for _, ip := range pe.TailscaleIPs {
				if ip == host || strings.TrimSuffix(pe.DNSName, ".") == host {
					return pathOf(pe)
				}
			}
		}
	}
	return transport.PathUnknown
}

// BrowserCertificate runs `tailscale cert` for this node's MagicDNS name. The
// daemon renews certificates on request, so the caller invokes this again
// before expiry.
func (t *Transport) BrowserCertificate(ctx context.Context, dir string) (string, string, string, error) {
	raw, st := t.fetch(ctx)
	if raw == nil || st.DNSName == "" {
		return "", "", "", errors.New("no MagicDNS name available")
	}
	crt, key := filepath.Join(dir, "browser.crt"), filepath.Join(dir, "browser.key")
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if out, err := t.Run(cctx, t.Binary, "cert", "--cert-file", crt, "--key-file", key, st.DNSName); err != nil {
		return "", "", "", fmt.Errorf("tailscale cert failed: %s", strings.TrimSpace(string(out)))
	}
	return crt, key, st.DNSName, nil
}

var _ transport.PeerTransport = (*Transport)(nil)
