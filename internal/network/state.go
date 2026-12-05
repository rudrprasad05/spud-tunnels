package network

// Package network contains the unprivileged, durable part of the Spudshell
// networking protocol.  Linux-specific interface and DNS changes deliberately
// live behind the agent so this package is also useful to the coordinator and
// to unprivileged tests.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/curve25519"
)

const StateVersion = 1

var namePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type Device struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	PublicKey       string `json:"public_key"`
	TunnelPublicKey string `json:"tunnel_public_key,omitempty"`
	OverlayIP       string `json:"overlay_ip"`
	Endpoint        string `json:"endpoint,omitempty"`
	Revoked         bool   `json:"revoked"`
	LastSeen        string `json:"last_seen,omitempty"`
	Enrollment      string `json:"enrollment,omitempty"`
}

type Membership struct {
	Version     int      `json:"version"`
	NetworkID   string   `json:"network_id"`
	NetworkName string   `json:"network_name"`
	OwnerKey    string   `json:"owner_key"`
	Devices     []Device `json:"devices"`
	Revision    uint64   `json:"revision"`
	Signature   string   `json:"signature"`
}

type Identity struct {
	Version    int        `json:"version"`
	DeviceID   string     `json:"device_id"`
	DeviceName string     `json:"device_name"`
	NetworkID  string     `json:"network_id"`
	OwnerKey   string     `json:"owner_key"`
	OwnerSeed  string     `json:"owner_seed,omitempty"`
	DeviceKey  string     `json:"device_key"`
	TunnelKey  string     `json:"tunnel_key,omitempty"`
	ControlURL string     `json:"control_url"`
	Membership Membership `json:"membership"`
}

type Invitation struct {
	Version   int    `json:"version"`
	NetworkID string `json:"network_id"`
	OwnerKey  string `json:"owner_key"`
	Nonce     string `json:"nonce"`
	ExpiresAt string `json:"expires_at"`
	Signature string `json:"signature"`
}

type signedInvitation struct {
	Invitation
	Used bool `json:"used"`
}

var mu sync.Mutex

func StateDir() string {
	if d := os.Getenv("SPUDSHELL_STATE_DIR"); d != "" {
		return d
	}
	if os.Geteuid() == 0 {
		return "/var/lib/spudshell"
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "spudshell")
	}
	return filepath.Join(os.TempDir(), "spudshell")
}

func NewIdentity(name, networkName, controlURL string) (*Identity, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(networkName) == "" {
		return nil, errors.New("network name is required")
	}
	ownerPub, ownerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	devicePub, devicePriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	nid := randomID("net-")
	did := randomID("dev-")
	tunnelPrivate, tunnelPublic, err := GenerateTunnelKey()
	if err != nil {
		return nil, err
	}
	m := Membership{Version: StateVersion, NetworkID: nid, NetworkName: networkName, OwnerKey: b64(ownerPub), Revision: 1}
	m.Devices = []Device{{ID: did, Name: name, PublicKey: b64(devicePub), TunnelPublicKey: tunnelPublic, OverlayIP: AddressFor(did)}}
	if err := SignMembership(&m, ownerPriv); err != nil {
		return nil, err
	}
	return &Identity{Version: StateVersion, DeviceID: did, DeviceName: name, NetworkID: nid, OwnerKey: b64(ownerPub), OwnerSeed: b64(ownerPriv), DeviceKey: b64(devicePriv), TunnelKey: tunnelPrivate, ControlURL: strings.TrimRight(controlURL, "/"), Membership: m}, nil
}

func Load(dir string) (*Identity, error) {
	return loadJSON[Identity](filepath.Join(dir, "identity.json"))
}

func Save(dir string, id *Identity) error {
	if id == nil || id.Version != StateVersion {
		return errors.New("unsupported or missing identity version")
	}
	if err := VerifyMembership(id.Membership); err != nil {
		return fmt.Errorf("refusing invalid membership: %w", err)
	}
	return atomicJSON(filepath.Join(dir, "identity.json"), id, 0600)
}

func LoadOrCreate(dir, name, networkName, controlURL string) (*Identity, error) {
	if _, err := os.Stat(filepath.Join(dir, "identity.json")); err == nil {
		return Load(dir)
	}
	id, err := NewIdentity(name, networkName, controlURL)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := Save(dir, id); err != nil {
		return nil, err
	}
	return id, nil
}

func CreateInvitation(id *Identity, ttl time.Duration) (string, error) {
	if id == nil || ttl <= 0 {
		return "", errors.New("identity and positive expiry are required")
	}
	priv, err := privateKey(id.OwnerSeed)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, 18)
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	inv := Invitation{Version: StateVersion, NetworkID: id.NetworkID, OwnerKey: id.OwnerKey, Nonce: hex.EncodeToString(nonce), ExpiresAt: time.Now().UTC().Add(ttl).Format(time.RFC3339Nano)}
	inv.Signature = b64(ed25519.Sign(priv, invitationBytes(inv)))
	return "spud1." + b64(mustJSON(inv)), nil
}

func ParseInvitation(value string, now time.Time) (Invitation, error) {
	if !strings.HasPrefix(value, "spud1.") {
		return Invitation{}, errors.New("invalid invitation format")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, "spud1."))
	if err != nil {
		return Invitation{}, errors.New("invalid invitation encoding")
	}
	var inv Invitation
	if json.Unmarshal(b, &inv) != nil || inv.Version != StateVersion {
		return Invitation{}, errors.New("unsupported invitation")
	}
	if _, err := time.Parse(time.RFC3339Nano, inv.ExpiresAt); err != nil {
		return Invitation{}, errors.New("invalid invitation expiry")
	}
	expires, _ := time.Parse(time.RFC3339Nano, inv.ExpiresAt)
	if !now.Before(expires) {
		return Invitation{}, errors.New("invitation expired")
	}
	if !verifyInvitation(inv) {
		return Invitation{}, errors.New("invalid invitation signature")
	}
	return inv, nil
}
func verifyInvitation(inv Invitation) bool {
	pub, err := decodeKey(inv.OwnerKey, ed25519.PublicKeySize)
	return err == nil && ed25519.Verify(pub, invitationBytes(Invitation{Version: inv.Version, NetworkID: inv.NetworkID, OwnerKey: inv.OwnerKey, Nonce: inv.Nonce, ExpiresAt: inv.ExpiresAt}), mustDecode(inv.Signature))
}

func ValidateName(name string) error {
	if !namePattern.MatchString(strings.ToLower(name)) {
		return errors.New("name must be 1-63 lowercase letters, digits, or hyphens and cannot start or end with a hyphen")
	}
	return nil
}
func AddressFor(deviceID string) string {
	h := sha256.Sum256([]byte(deviceID))
	// Stay inside RFC 6598 shared address space instead of claiming arbitrary
	// public 100/8 addresses. Each device gets a stable host route.
	return fmt.Sprintf("100.%d.%d.%d", 64+(h[0]%64), h[1], maxByte(h[2]))
}
func maxByte(b byte) byte {
	if b == 0 || b == 255 {
		return 1
	}
	return b
}
func NameAddress(m Membership, name string) (string, bool) {
	for _, d := range m.Devices {
		if !d.Revoked && d.Name == name {
			return d.OverlayIP, true
		}
	}
	return "", false
}

func SignMembership(m *Membership, priv ed25519.PrivateKey) error {
	m.Signature = b64(ed25519.Sign(priv, authorityBytes(*m)))
	return nil
}
func VerifyMembership(m Membership) error {
	if m.Version != StateVersion {
		return errors.New("unsupported membership version")
	}
	pub, err := decodeKey(m.OwnerKey, ed25519.PublicKeySize)
	if err != nil || !ed25519.Verify(pub, authorityBytes(m), mustDecode(m.Signature)) {
		return errors.New("membership signature verification failed")
	}
	for i, d := range m.Devices {
		if i > 0 && !d.Revoked {
			if d.Enrollment == "" {
				return errors.New("device is missing owner enrollment proof")
			}
			raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(d.Enrollment, "spud1."))
			var inv Invitation
			if err != nil || json.Unmarshal(raw, &inv) != nil || !verifyInvitation(inv) || inv.NetworkID != m.NetworkID || inv.OwnerKey != m.OwnerKey {
				return errors.New("invalid enrollment proof")
			}
		}
	}
	return nil
}
func Rename(id *Identity, oldName, newName string) error {
	if err := ValidateName(newName); err != nil {
		return err
	}
	for i := range id.Membership.Devices {
		if id.Membership.Devices[i].Name == newName {
			return errors.New("device name already exists")
		}
		if id.Membership.Devices[i].Name == oldName {
			id.Membership.Devices[i].Name = newName
			id.Membership.Revision++
			priv, err := privateKey(id.OwnerSeed)
			if err != nil {
				return err
			}
			return SignMembership(&id.Membership, priv)
		}
	}
	return errors.New("device not found")
}
func Revoke(id *Identity, deviceID string) error {
	for i := range id.Membership.Devices {
		if id.Membership.Devices[i].ID == deviceID {
			id.Membership.Devices[i].Revoked = true
			id.Membership.Revision++
			priv, err := privateKey(id.OwnerSeed)
			if err != nil {
				return err
			}
			return SignMembership(&id.Membership, priv)
		}
	}
	return errors.New("device not found")
}

func membershipBytes(m Membership) []byte { m.Signature = ""; return mustJSON(m) }
func authorityBytes(m Membership) []byte {
	m.Devices = nil
	m.Revision = 0
	m.Signature = ""
	return mustJSON(m)
}
func invitationBytes(i Invitation) []byte { i.Signature = ""; return mustJSON(i) }
func privateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key")
	}
	return ed25519.PrivateKey(b), nil
}
func decodeKey(s string, n int) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != n {
		return nil, errors.New("invalid key")
	}
	return b, nil
}
func b64(b []byte) string        { return base64.RawURLEncoding.EncodeToString(b) }
func mustDecode(s string) []byte { b, _ := base64.RawURLEncoding.DecodeString(s); return b }
func mustJSON(v any) []byte      { b, _ := json.Marshal(v); return b }
func randomID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// GenerateTunnelKey returns a WireGuard-compatible base64 private/public key
// pair. X25519 applies the required scalar clamping during public derivation.
func GenerateTunnelKey() (string, string, error) {
	private := make([]byte, curve25519.ScalarSize)
	if _, err := rand.Read(private); err != nil {
		return "", "", err
	}
	public, err := curve25519.X25519(private, curve25519.Basepoint)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(private), base64.StdEncoding.EncodeToString(public), nil
}

// EnsureTunnelKey upgrades identities created before tunnel keys were added.
// The caller must persist the returned identity before configuring an interface.
func EnsureTunnelKey(id *Identity) (bool, error) {
	if id == nil {
		return false, errors.New("identity is required")
	}
	if id.TunnelKey != "" {
		for _, d := range id.Membership.Devices {
			if d.ID == id.DeviceID && d.TunnelPublicKey != "" {
				return false, nil
			}
		}
	}
	private, public := id.TunnelKey, ""
	var err error
	if private == "" {
		private, public, err = GenerateTunnelKey()
	} else {
		public, err = TunnelPublicKey(private)
	}
	if err != nil {
		return false, err
	}
	id.TunnelKey = private
	found := false
	for i := range id.Membership.Devices {
		if id.Membership.Devices[i].ID == id.DeviceID {
			id.Membership.Devices[i].TunnelPublicKey = public
			found = true
			break
		}
	}
	if !found {
		return false, errors.New("local device is missing from membership")
	}
	if id.OwnerSeed != "" {
		priv, err := privateKey(id.OwnerSeed)
		if err != nil {
			return false, err
		}
		id.Membership.Revision++
		if err := SignMembership(&id.Membership, priv); err != nil {
			return false, err
		}
	}
	return true, nil
}

func TunnelPublicKey(private string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(private)
	if err != nil || len(raw) != curve25519.ScalarSize {
		return "", errors.New("invalid WireGuard private key")
	}
	public, err := curve25519.X25519(raw, curve25519.Basepoint)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(public), nil
}

func atomicJSON(path string, value any, mode os.FileMode) error {
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if existing, err := os.Stat(path); err == nil {
		if stat, ok := existing.Sys().(*syscall.Stat_t); ok {
			if err := tmp.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
				tmp.Close()
				return err
			}
		}
	}
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func loadJSON[T any](path string) (*T, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	var v T
	if json.Unmarshal(b, &v) != nil {
		return nil, errors.New("state is corrupt; identity was not replaced")
	}
	return &v, nil
}

func DNSRecords(m Membership) []string {
	names := make([]string, 0)
	for _, d := range m.Devices {
		if !d.Revoked {
			names = append(names, fmt.Sprintf("%s.spud %s", d.Name, d.OverlayIP))
		}
	}
	sort.Strings(names)
	return names
}
func ValidateRouteConflict(existing []string, address string) error {
	_, ip, err := net.ParseCIDR(address + "/32")
	if err != nil {
		return err
	}
	for _, route := range existing {
		_, n, err := net.ParseCIDR(route)
		if err == nil && n.Contains(ip.IP) {
			return fmt.Errorf("overlay address %s conflicts with host route %s", address, route)
		}
	}
	return nil
}
