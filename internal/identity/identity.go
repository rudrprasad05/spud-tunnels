// Package identity holds a device's permanent identity: an immutable UUID and
// an Ed25519 key pair. Phase 2 reuses this file unchanged; the format is
// versioned and migrates the v0.1 identity.json.
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const FileName = "device.json"
const Version = 1

// Device is the on-disk identity. DisplayName is an editable attribute, never
// identity (architecture §3).
type Device struct {
	Version     int    `json:"version"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	PublicKey   string `json:"public_key"`
	PrivateKey  string `json:"private_key"`
	FleetID     string `json:"fleet_id,omitempty"`
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// NewUUID returns a random RFC 4122 version 4 UUID.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// New creates a fresh identity.
func New(displayName string) (*Device, error) {
	if err := ValidateName(displayName); err != nil {
		return nil, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Device{Version: Version, ID: NewUUID(), DisplayName: displayName, PublicKey: b64(pub), PrivateKey: b64(priv)}, nil
}

// ValidateName accepts the short names used in the UI and CLI.
func ValidateName(n string) error {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 63 {
		return errors.New("device name must be 1–63 characters")
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return errors.New("device name contains invalid characters")
		}
	}
	return nil
}

func (d *Device) Private() (ed25519.PrivateKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(d.PrivateKey)
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key")
	}
	return ed25519.PrivateKey(b), nil
}

func (d *Device) Public() (ed25519.PublicKey, error) { return ParsePublic(d.PublicKey) }

// ParsePublic decodes a base64url public key.
func ParsePublic(s string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid public key")
	}
	return ed25519.PublicKey(b), nil
}

// Sign signs msg with the device key and returns base64url.
func (d *Device) Sign(msg []byte) (string, error) {
	p, err := d.Private()
	if err != nil {
		return "", err
	}
	return b64(ed25519.Sign(p, msg)), nil
}

// Verify checks a base64url signature against a base64url public key.
func Verify(pub string, msg []byte, sig string) bool {
	pk, err := ParsePublic(pub)
	if err != nil {
		return false
	}
	s, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	return ed25519.Verify(pk, msg, s)
}

// Fingerprint is the SHA-256 of the raw public key, as colon-separated hex
// groups, for people to compare on both sides at pairing.
func Fingerprint(pub string) string {
	b, err := base64.RawURLEncoding.DecodeString(pub)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	h := hex.EncodeToString(sum[:16])
	var parts []string
	for i := 0; i < len(h); i += 4 {
		parts = append(parts, h[i:i+4])
	}
	return strings.ToUpper(strings.Join(parts, ":"))
}

// Load reads device.json, migrating the v0.1 identity.json when needed.
func Load(dir string) (*Device, error) {
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, os.ErrNotExist) {
		return migrateLegacy(dir)
	}
	if err != nil {
		return nil, err
	}
	var d Device
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("device identity is corrupt: %w", err)
	}
	if d.Version != Version || d.ID == "" {
		return nil, errors.New("unsupported device identity version")
	}
	return &d, nil
}

func migrateLegacy(dir string) (*Device, error) {
	b, err := os.ReadFile(filepath.Join(dir, "identity.json"))
	if err != nil {
		return nil, os.ErrNotExist
	}
	var legacy struct {
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
		DeviceKey  string `json:"device_key"`
	}
	if json.Unmarshal(b, &legacy) != nil || legacy.DeviceID == "" || legacy.DeviceKey == "" {
		return nil, errors.New("legacy identity.json is not usable")
	}
	raw, err := base64.RawURLEncoding.DecodeString(legacy.DeviceKey)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New("legacy device key is invalid")
	}
	priv := ed25519.PrivateKey(raw)
	d := &Device{Version: Version, ID: legacy.DeviceID, DisplayName: legacy.DeviceName,
		PublicKey: b64(priv.Public().(ed25519.PublicKey)), PrivateKey: legacy.DeviceKey}
	if err := Save(dir, d); err != nil {
		return nil, err
	}
	return d, nil
}

// Save writes device.json atomically with mode 0600.
func Save(dir string, d *Device) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(d, "", "  ")
	tmp, err := os.CreateTemp(dir, ".device-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, FileName))
}

// LoadOrCreate returns the identity, creating one with name when absent.
func LoadOrCreate(dir, name string) (*Device, bool, error) {
	d, err := Load(dir)
	if err == nil {
		return d, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	d, err = New(name)
	if err != nil {
		return nil, false, err
	}
	if err := Save(dir, d); err != nil {
		return nil, false, err
	}
	return d, true, nil
}
