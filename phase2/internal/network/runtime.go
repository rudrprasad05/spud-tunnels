package network

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

type Heartbeat struct {
	NetworkID       string          `json:"network_id"`
	DeviceID        string          `json:"device_id"`
	TunnelPublicKey string          `json:"tunnel_public_key"`
	ListenPort      int             `json:"listen_port"`
	SentAt          string          `json:"sent_at"`
	Signature       string          `json:"signature"`
	AgentVersion    string          `json:"agent_version,omitempty"`
	Telemetry       json.RawMessage `json:"telemetry,omitempty"`
}

type PeerPresence struct {
	DeviceID        string `json:"device_id"`
	Endpoint        string `json:"endpoint,omitempty"`
	TunnelPublicKey string `json:"tunnel_public_key,omitempty"`
	LastSeen        string `json:"last_seen,omitempty"`
}

type HeartbeatResponse struct {
	Membership Membership                 `json:"membership"`
	Peers      []PeerPresence             `json:"peers"`
	Telemetry  map[string]json.RawMessage `json:"telemetry,omitempty"`
	Actions    []ActionRequest            `json:"actions,omitempty"`
}

type ActionRequest struct {
	ID          string `json:"id"`
	NetworkID   string `json:"network_id"`
	DeviceID    string `json:"device_id"`
	Action      string `json:"action"`
	RequestedAt string `json:"requested_at"`
	Signature   string `json:"signature"`
}

func NewAction(id *Identity, deviceID, action string, now time.Time) (ActionRequest, error) {
	if id == nil || deviceID == "" || action == "" {
		return ActionRequest{}, errors.New("complete action target is required")
	}
	private, err := privateKey(id.OwnerSeed)
	if err != nil {
		return ActionRequest{}, err
	}
	request := ActionRequest{ID: randomID("act-"), NetworkID: id.NetworkID, DeviceID: deviceID, Action: action, RequestedAt: now.UTC().Format(time.RFC3339Nano)}
	request.Signature = b64(ed25519.Sign(private, actionBytes(request)))
	return request, nil
}
func VerifyAction(request ActionRequest, ownerKey string, now time.Time) error {
	if request.NetworkID == "" || request.DeviceID == "" || request.Action == "" {
		return errors.New("invalid action request")
	}
	requestedAt, err := time.Parse(time.RFC3339Nano, request.RequestedAt)
	if err != nil || requestedAt.Before(now.Add(-5*time.Minute)) || requestedAt.After(now.Add(30*time.Second)) {
		return errors.New("action request expired")
	}
	public, err := decodeKey(ownerKey, ed25519.PublicKeySize)
	if err != nil || !ed25519.Verify(public, actionBytes(request), mustDecode(request.Signature)) {
		return errors.New("action authorization failed")
	}
	return nil
}
func actionBytes(request ActionRequest) []byte {
	request.Signature = ""
	b, _ := json.Marshal(request)
	return b
}

type PeerRuntime struct {
	State         string `json:"state"`
	Path          string `json:"path"`
	Endpoint      string `json:"endpoint,omitempty"`
	LastHandshake string `json:"last_handshake,omitempty"`
	Error         string `json:"error,omitempty"`
}

type RuntimeStatus struct {
	Version   int                    `json:"version"`
	UpdatedAt string                 `json:"updated_at"`
	Interface string                 `json:"interface"`
	Local     PeerRuntime            `json:"local"`
	Peers     map[string]PeerRuntime `json:"peers"`
}

func NewHeartbeat(id *Identity, tunnelPublicKey string, listenPort int, now time.Time) (Heartbeat, error) {
	if id == nil || id.DeviceID == "" || id.NetworkID == "" {
		return Heartbeat{}, errors.New("complete identity is required")
	}
	if listenPort < 1 || listenPort > 65535 {
		return Heartbeat{}, errors.New("invalid tunnel listen port")
	}
	private, err := privateKey(id.DeviceKey)
	if err != nil {
		return Heartbeat{}, fmt.Errorf("invalid device signing key: %w", err)
	}
	h := Heartbeat{NetworkID: id.NetworkID, DeviceID: id.DeviceID, TunnelPublicKey: tunnelPublicKey, ListenPort: listenPort, SentAt: now.UTC().Format(time.RFC3339Nano)}
	h.Signature = b64(ed25519.Sign(private, heartbeatBytes(h)))
	return h, nil
}

func SignHeartbeat(h *Heartbeat, id *Identity) error {
	if h == nil || id == nil {
		return errors.New("heartbeat and identity are required")
	}
	private, err := privateKey(id.DeviceKey)
	if err != nil {
		return err
	}
	h.Signature = b64(ed25519.Sign(private, heartbeatBytes(*h)))
	return nil
}

func VerifyHeartbeat(h Heartbeat, device Device, now time.Time) error {
	if h.NetworkID == "" || h.DeviceID == "" || h.DeviceID != device.ID || h.TunnelPublicKey == "" {
		return errors.New("heartbeat identity mismatch")
	}
	if h.ListenPort < 1 || h.ListenPort > 65535 {
		return errors.New("invalid tunnel listen port")
	}
	sentAt, err := time.Parse(time.RFC3339Nano, h.SentAt)
	if err != nil || sentAt.Before(now.Add(-2*time.Minute)) || sentAt.After(now.Add(30*time.Second)) {
		return errors.New("heartbeat timestamp is outside the accepted window")
	}
	public, err := decodeKey(device.PublicKey, ed25519.PublicKeySize)
	if err != nil || !ed25519.Verify(public, heartbeatBytes(h), mustDecode(h.Signature)) {
		return errors.New("heartbeat signature verification failed")
	}
	return nil
}

func heartbeatBytes(h Heartbeat) []byte {
	h.Signature = ""
	b, _ := json.Marshal(h)
	return b
}

func SaveRuntime(dir string, status RuntimeStatus) error {
	status.Version = StateVersion
	status.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if status.Peers == nil {
		status.Peers = map[string]PeerRuntime{}
	}
	// Runtime health contains no key material and is intentionally readable by
	// the unprivileged local API even when the networking agent runs as root.
	return atomicJSON(filepath.Join(dir, "runtime.json"), status, 0644)
}

func LoadRuntime(dir string) (*RuntimeStatus, error) {
	status, err := loadJSON[RuntimeStatus](filepath.Join(dir, "runtime.json"))
	if err != nil {
		return nil, err
	}
	if status.Version != StateVersion {
		return nil, errors.New("unsupported runtime status version")
	}
	return status, nil
}

func SavePresence(dir string, peers map[string]PeerPresence) error {
	return atomicJSON(filepath.Join(dir, "peers.json"), peers, 0600)
}

func LoadPresence(dir string) (map[string]PeerPresence, error) {
	peers, err := loadJSON[map[string]PeerPresence](filepath.Join(dir, "peers.json"))
	if err != nil {
		return nil, err
	}
	return *peers, nil
}
