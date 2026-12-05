package network

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/curve25519"
)

var interfacePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,15}$`)

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		return output, fmt.Errorf("%s %s failed: %s", name, strings.Join(args, " "), message)
	}
	return output, nil
}

type TunnelManager struct {
	Interface string
	Port      int
	StateDir  string
	Runner    CommandRunner
}

func NewTunnelManager(stateDir, interfaceName string, port int) (*TunnelManager, error) {
	if !interfacePattern.MatchString(interfaceName) {
		return nil, errors.New("invalid tunnel interface name")
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid tunnel listen port")
	}
	return &TunnelManager{Interface: interfaceName, Port: port, StateDir: stateDir, Runner: ExecRunner{}}, nil
}

func (m *TunnelManager) EnsureLocal(ctx context.Context, id *Identity) error {
	device, err := localDevice(id)
	if err != nil {
		return err
	}
	if device.TunnelPublicKey == "" || id.TunnelKey == "" {
		return errors.New("local WireGuard keypair is missing")
	}
	if err := validateTunnelKey(id.TunnelKey); err != nil {
		return fmt.Errorf("invalid WireGuard private key: %w", err)
	}
	if err := validateOverlayIP(device.OverlayIP); err != nil {
		return err
	}
	if _, err := m.run(ctx, "ip", "link", "show", "dev", m.Interface); err != nil {
		if _, addErr := m.run(ctx, "ip", "link", "add", "dev", m.Interface, "type", "wireguard"); addErr != nil {
			return fmt.Errorf("create %s (CAP_NET_ADMIN/root is required): %w", m.Interface, addErr)
		}
	}
	keyFile, err := m.privateKeyFile(id.TunnelKey)
	if err != nil {
		return err
	}
	defer os.Remove(keyFile)
	if _, err := m.run(ctx, "wg", "set", m.Interface, "listen-port", strconv.Itoa(m.Port), "private-key", keyFile); err != nil {
		return fmt.Errorf("configure WireGuard interface: %w", err)
	}
	if _, err := m.run(ctx, "ip", "address", "replace", device.OverlayIP+"/32", "dev", m.Interface); err != nil {
		return fmt.Errorf("assign overlay address %s: %w", device.OverlayIP, err)
	}
	if _, err := m.run(ctx, "ip", "link", "set", "dev", m.Interface, "mtu", "1280", "up"); err != nil {
		return fmt.Errorf("bring up %s: %w", m.Interface, err)
	}
	return nil
}

func (m *TunnelManager) ConfigurePeers(ctx context.Context, id *Identity, presence map[string]PeerPresence) error {
	desiredKeys := map[string]bool{}
	for _, peer := range id.Membership.Devices {
		if peer.ID == id.DeviceID || peer.Revoked {
			continue
		}
		p := presence[peer.ID]
		publicKey := p.TunnelPublicKey
		if publicKey == "" {
			publicKey = peer.TunnelPublicKey
		}
		if publicKey == "" {
			continue
		}
		if err := validateTunnelKey(publicKey); err != nil {
			return fmt.Errorf("peer %s has invalid WireGuard public key: %w", peer.Name, err)
		}
		desiredKeys[publicKey] = true
		// Retain an already configured peer while its live endpoint is briefly
		// absent (for example immediately after a coordinator restart).
		if p.Endpoint == "" {
			continue
		}
		if err := validateOverlayIP(peer.OverlayIP); err != nil {
			return fmt.Errorf("peer %s: %w", peer.Name, err)
		}
		if _, _, err := net.SplitHostPort(p.Endpoint); err != nil {
			return fmt.Errorf("peer %s has invalid endpoint %q: %w", peer.Name, p.Endpoint, err)
		}
		args := []string{"set", m.Interface, "peer", publicKey, "allowed-ips", peer.OverlayIP + "/32", "endpoint", p.Endpoint, "persistent-keepalive", "25"}
		if _, err := m.run(ctx, "wg", args...); err != nil {
			return fmt.Errorf("configure peer %s: %w", peer.Name, err)
		}
		if _, err := m.run(ctx, "ip", "route", "replace", peer.OverlayIP+"/32", "dev", m.Interface); err != nil {
			return fmt.Errorf("install route for peer %s: %w", peer.Name, err)
		}
	}

	allowedOutput, err := m.run(ctx, "wg", "show", m.Interface, "allowed-ips")
	if err != nil {
		return fmt.Errorf("list configured peer routes: %w", err)
	}
	configuredRoutes := parseAllowedIPs(allowedOutput)
	output, err := m.run(ctx, "wg", "show", m.Interface, "peers")
	if err != nil {
		return fmt.Errorf("list configured peers: %w", err)
	}
	for _, key := range strings.Fields(string(output)) {
		if !desiredKeys[key] {
			if _, err := m.run(ctx, "wg", "set", m.Interface, "peer", key, "remove"); err != nil {
				return fmt.Errorf("remove stale peer: %w", err)
			}
			for _, route := range configuredRoutes[key] {
				existing, err := m.run(ctx, "ip", "route", "show", route, "dev", m.Interface)
				if err != nil {
					return fmt.Errorf("inspect stale peer route %s: %w", route, err)
				}
				if strings.TrimSpace(string(existing)) == "" {
					continue
				}
				if _, err := m.run(ctx, "ip", "route", "delete", route, "dev", m.Interface); err != nil {
					return fmt.Errorf("remove stale peer route %s: %w", route, err)
				}
			}
		}
	}
	return nil
}

func parseAllowedIPs(output []byte) map[string][]string {
	result := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		for _, route := range strings.Split(fields[1], ",") {
			if _, _, err := net.ParseCIDR(route); err == nil {
				result[fields[0]] = append(result[fields[0]], route)
			}
		}
	}
	return result
}

func (m *TunnelManager) LatestHandshakes(ctx context.Context) (map[string]time.Time, error) {
	output, err := m.run(ctx, "wg", "show", m.Interface, "latest-handshakes")
	if err != nil {
		return nil, err
	}
	result := map[string]time.Time{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		seconds, err := strconv.ParseInt(fields[1], 10, 64)
		if err == nil && seconds > 0 {
			result[fields[0]] = time.Unix(seconds, 0).UTC()
		}
	}
	return result, nil
}

func (m *TunnelManager) Cleanup(ctx context.Context) error {
	if _, err := m.run(ctx, "ip", "link", "show", "dev", m.Interface); err != nil {
		return nil
	}
	if _, err := m.run(ctx, "ip", "link", "delete", "dev", m.Interface); err != nil {
		return fmt.Errorf("remove tunnel interface %s: %w", m.Interface, err)
	}
	return nil
}

func (m *TunnelManager) run(parent context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	return m.Runner.Run(ctx, name, args...)
}

func (m *TunnelManager) privateKeyFile(key string) (string, error) {
	if err := os.MkdirAll(m.StateDir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(m.StateDir, ".wg-key-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err := f.Chmod(0600); err != nil {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if _, err := f.WriteString(key + "\n"); err != nil {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return filepath.Clean(name), nil
}

func localDevice(id *Identity) (Device, error) {
	if id == nil {
		return Device{}, errors.New("identity is required")
	}
	for _, d := range id.Membership.Devices {
		if d.ID == id.DeviceID && !d.Revoked {
			return d, nil
		}
	}
	return Device{}, errors.New("local device is missing or revoked")
}

func validateTunnelKey(value string) error {
	b, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(b) != curve25519.ScalarSize {
		return errors.New("key must be a 32-byte standard-base64 value")
	}
	return nil
}

func validateOverlayIP(value string) error {
	ip := net.ParseIP(value)
	_, network, _ := net.ParseCIDR("100.64.0.0/10")
	if ip == nil || ip.To4() == nil || !network.Contains(ip) {
		return fmt.Errorf("overlay address %q is outside 100.64.0.0/10", value)
	}
	return nil
}
