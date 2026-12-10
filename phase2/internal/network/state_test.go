package network

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIdentitySecurePersistenceAndCorruption(t *testing.T) {
	dir := t.TempDir()
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, id); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "identity.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DeviceID != id.DeviceID {
		t.Fatal("identity changed after reload")
	}
	if err := os.WriteFile(filepath.Join(dir, "identity.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("unexpected corruption error: %v", err)
	}
}

func TestMembershipTamperAndScope(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMembership(id.Membership); err != nil {
		t.Fatal(err)
	}
	id.Membership.NetworkName = "other"
	if err := VerifyMembership(id.Membership); err == nil {
		t.Fatal("tampered membership verified")
	}
}

func TestInvitationExpiryAndReplayShape(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	token, err := CreateInvitation(id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseInvitation(token, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseInvitation(token, time.Now().Add(2*time.Minute)); err == nil {
		t.Fatal("expired invitation accepted")
	}
	if strings.Contains(token, id.OwnerSeed) {
		t.Fatal("invitation contains owner private key")
	}
}

func TestStableAddressAndNames(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	if AddressFor(id.DeviceID) != AddressFor(id.DeviceID) {
		t.Fatal("address is not stable")
	}
	if err := Rename(id, "fedora", "debian"); err != nil {
		t.Fatal(err)
	}
	if id.Membership.Devices[0].OverlayIP != AddressFor(id.DeviceID) {
		t.Fatal("rename changed address")
	}
	if err := Rename(id, "debian", "bad name"); err == nil {
		t.Fatal("invalid name accepted")
	}
}

func TestAddressStaysInsideCGNATRange(t *testing.T) {
	for _, id := range []string{"one", "two", "three", "dev-de2da133e7e9bab5be01b73377e2e540"} {
		if err := validateOverlayIP(AddressFor(id)); err != nil {
			t.Fatalf("AddressFor(%q): %v", id, err)
		}
	}
}

func TestHeartbeatAuthentication(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	public, err := TunnelPublicKey(id.TunnelKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	heartbeat, err := NewHeartbeat(id, public, 51820, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyHeartbeat(heartbeat, id.Membership.Devices[0], now); err != nil {
		t.Fatal(err)
	}
	heartbeat.ListenPort++
	if err := VerifyHeartbeat(heartbeat, id.Membership.Devices[0], now); err == nil {
		t.Fatal("tampered heartbeat verified")
	}
}
