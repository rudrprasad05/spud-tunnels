package network

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls     []string
	responses map[string][]byte
	errors    map[string]error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)
	return f.responses[call], f.errors[call]
}

func (f *fakeRunner) called(fragment string) bool {
	for _, call := range f.calls {
		if strings.Contains(call, fragment) {
			return true
		}
	}
	return false
}

func TestTunnelLifecycleUsesAssignedAddressAndDynamicPeerRoute(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	_, peerPublic, err := GenerateTunnelKey()
	if err != nil {
		t.Fatal(err)
	}
	peer := Device{ID: "dev-debian", Name: "debian", OverlayIP: AddressFor("dev-debian"), TunnelPublicKey: peerPublic}
	id.Membership.Devices = append(id.Membership.Devices, peer)
	runner := &fakeRunner{responses: map[string][]byte{}, errors: map[string]error{"ip link show dev spud0": errors.New("not found")}}
	runner.responses["wg show spud0 peers"] = []byte(peerPublic + "\n")
	manager, err := NewTunnelManager(t.TempDir(), "spud0", 51820)
	if err != nil {
		t.Fatal(err)
	}
	manager.Runner = runner
	if err := manager.EnsureLocal(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if !runner.called("ip link add dev spud0 type wireguard") {
		t.Fatal("WireGuard interface was not created")
	}
	if !runner.called("ip address replace " + id.Membership.Devices[0].OverlayIP + "/32 dev spud0") {
		t.Fatal("assigned overlay address was not installed")
	}
	presence := map[string]PeerPresence{peer.ID: {DeviceID: peer.ID, Endpoint: "203.0.113.8:51820", TunnelPublicKey: peerPublic}}
	if err := manager.ConfigurePeers(context.Background(), id, presence); err != nil {
		t.Fatal(err)
	}
	if !runner.called("ip route replace " + peer.OverlayIP + "/32 dev spud0") {
		t.Fatal("dynamic peer route was not installed")
	}
}

func TestConfigurePeersRemovesRevokedPeerAndRoute(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	_, peerPublic, err := GenerateTunnelKey()
	if err != nil {
		t.Fatal(err)
	}
	peer := Device{ID: "dev-debian", Name: "debian", OverlayIP: AddressFor("dev-debian"), TunnelPublicKey: peerPublic, Revoked: true}
	id.Membership.Devices = append(id.Membership.Devices, peer)
	route := peer.OverlayIP + "/32"
	runner := &fakeRunner{responses: map[string][]byte{
		"wg show spud0 allowed-ips":             []byte(peerPublic + "\t" + route + "\n"),
		"wg show spud0 peers":                   []byte(peerPublic + "\n"),
		"ip route show " + route + " dev spud0": []byte(route + " dev spud0\n"),
	}, errors: map[string]error{}}
	manager, _ := NewTunnelManager(t.TempDir(), "spud0", 51820)
	manager.Runner = runner
	if err := manager.ConfigurePeers(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	if !runner.called("wg set spud0 peer " + peerPublic + " remove") {
		t.Fatal("revoked peer was not removed")
	}
	if !runner.called("ip route delete " + route + " dev spud0") {
		t.Fatal("revoked peer route was not removed")
	}
}

func TestTunnelSetupSurfacesPrivilegeFailure(t *testing.T) {
	id, err := NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{responses: map[string][]byte{}, errors: map[string]error{
		"ip link show dev spud0":               errors.New("not found"),
		"ip link add dev spud0 type wireguard": errors.New("operation not permitted"),
	}}
	manager, _ := NewTunnelManager(t.TempDir(), "spud0", 51820)
	manager.Runner = runner
	err = manager.EnsureLocal(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "CAP_NET_ADMIN") {
		t.Fatalf("expected explicit privilege error, got %v", err)
	}
}
