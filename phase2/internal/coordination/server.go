package coordination

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/phase2/internal/management"
	"github.com/spud/spudshell/phase2/internal/network"
)

// Server is intentionally a coordination/rendezvous service. It never
// accepts WireGuard private keys or plaintext tunnel payloads.
// TelemetryStore is the optional persistence hook of the frozen v0.1 control
// plane. Phase 1 has no central store, so nothing implements it in the build.
type TelemetryStore interface {
	SaveTelemetry(context.Context, string, string, management.Telemetry, time.Time) error
}

type Server struct {
	mu             sync.Mutex
	networks       map[string]network.Membership
	used           map[string]time.Time
	presence       map[string]map[string]network.PeerPresence
	telemetry      map[string]map[string]json.RawMessage
	actions        map[string][]network.ActionRequest
	statePath      string
	trustProxy     bool
	telemetryStore TelemetryStore
}

func New(statePath string) *Server {
	s := &Server{networks: map[string]network.Membership{}, used: map[string]time.Time{}, presence: map[string]map[string]network.PeerPresence{}, telemetry: map[string]map[string]json.RawMessage{}, actions: map[string][]network.ActionRequest{}, statePath: statePath}
	_ = s.load()
	return s
}

func (s *Server) TrustProxyHeaders(enabled bool) *Server {
	s.trustProxy = enabled
	return s
}
func (s *Server) WithTelemetryStore(store TelemetryStore) *Server {
	s.telemetryStore = store
	return s
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", s.live)
	mux.HandleFunc("GET /health/ready", s.live)
	mux.HandleFunc("POST /v1/networks/register", s.register)
	mux.HandleFunc("POST /v1/enroll", s.enroll)
	mux.HandleFunc("POST /v1/heartbeat", s.heartbeat)
	mux.HandleFunc("GET /v1/networks/{id}", s.membership)
	mux.HandleFunc("GET /v1/networks/{id}/telemetry", s.networkTelemetry)
	mux.HandleFunc("POST /v1/networks/{id}/devices/{deviceID}/actions", s.queueAction)
	return http.MaxBytesHandler(mux, 128<<10)
}
func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	write(w, 200, map[string]string{"status": "ok"})
}
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var m network.Membership
	if json.NewDecoder(r.Body).Decode(&m) != nil || network.VerifyMembership(m) != nil {
		write(w, 400, map[string]string{"error": "invalid signed membership"})
		return
	}
	s.mu.Lock()
	s.networks[m.NetworkID] = m
	err := s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		write(w, 500, map[string]string{"error": "coordination state could not be persisted"})
		return
	}
	write(w, 204, nil)
}

type enrollRequest struct {
	Invitation string         `json:"invitation"`
	Device     network.Device `json:"device"`
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	var req enrollRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		write(w, 400, map[string]string{"error": "invalid request"})
		return
	}
	inv, err := network.ParseInvitation(req.Invitation, time.Now())
	if err != nil {
		write(w, 401, map[string]string{"error": err.Error()})
		return
	}
	if err := network.ValidateName(req.Device.Name); err != nil {
		write(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.used[inv.Nonce]; ok {
		write(w, 409, map[string]string{"error": "invitation already used"})
		return
	}
	m, ok := s.networks[inv.NetworkID]
	if !ok || m.OwnerKey != inv.OwnerKey {
		write(w, 404, map[string]string{"error": "network not found"})
		return
	}
	for _, d := range m.Devices {
		if d.Name == req.Device.Name {
			write(w, 409, map[string]string{"error": "device name already exists"})
			return
		}
	}
	req.Device.ID = fmt.Sprintf("dev-%x", time.Now().UnixNano())
	req.Device.OverlayIP = network.AddressFor(req.Device.ID)
	m.Devices = append(m.Devices, req.Device)
	m.Revision++
	s.used[inv.Nonce] = time.Now()
	s.networks[m.NetworkID] = m
	if err := s.persistLocked(); err != nil {
		delete(s.used, inv.Nonce)
		write(w, 500, map[string]string{"error": "coordination state could not be persisted"})
		return
	}
	write(w, 200, m)
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	var heartbeat network.Heartbeat
	if json.NewDecoder(r.Body).Decode(&heartbeat) != nil {
		write(w, 400, map[string]string{"error": "invalid request"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	membership, ok := s.networks[heartbeat.NetworkID]
	if !ok {
		write(w, 404, map[string]string{"error": "network not found"})
		return
	}
	var device network.Device
	found := false
	for _, candidate := range membership.Devices {
		if candidate.ID == heartbeat.DeviceID && !candidate.Revoked {
			device, found = candidate, true
			break
		}
	}
	if !found {
		write(w, 403, map[string]string{"error": "device is not an active network member"})
		return
	}
	if err := network.VerifyHeartbeat(heartbeat, device, time.Now()); err != nil {
		write(w, 401, map[string]string{"error": err.Error()})
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		write(w, 400, map[string]string{"error": "could not determine device endpoint"})
		return
	}
	if s.trustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			candidate := strings.TrimSpace(strings.Split(forwarded, ",")[0])
			if net.ParseIP(candidate) == nil {
				write(w, 400, map[string]string{"error": "invalid forwarded device address"})
				return
			}
			host = candidate
		}
	}
	if s.presence[heartbeat.NetworkID] == nil {
		s.presence[heartbeat.NetworkID] = map[string]network.PeerPresence{}
	}
	if s.telemetry[heartbeat.NetworkID] == nil {
		s.telemetry[heartbeat.NetworkID] = map[string]json.RawMessage{}
	}
	if len(heartbeat.Telemetry) > 0 {
		s.telemetry[heartbeat.NetworkID][heartbeat.DeviceID] = append(json.RawMessage(nil), heartbeat.Telemetry...)
		if s.telemetryStore != nil {
			var telemetry management.Telemetry
			if err := json.Unmarshal(heartbeat.Telemetry, &telemetry); err != nil {
				write(w, http.StatusBadRequest, map[string]string{"error": "invalid telemetry payload"})
				return
			}
			receivedAt := time.Now().UTC()
			if !telemetry.CollectedAt.IsZero() {
				receivedAt = telemetry.CollectedAt
			}
			if err := s.telemetryStore.SaveTelemetry(r.Context(), heartbeat.NetworkID, heartbeat.DeviceID, telemetry, receivedAt); err != nil {
				write(w, http.StatusServiceUnavailable, map[string]string{"error": fmt.Sprintf("telemetry could not be persisted: %v", err)})
				return
			}
		}
	}
	now := time.Now().UTC()
	for i := range membership.Devices {
		if membership.Devices[i].ID == heartbeat.DeviceID {
			membership.Devices[i].LastSeen = now.Format(time.RFC3339Nano)
			break
		}
	}
	s.networks[heartbeat.NetworkID] = membership
	if err := s.persistLocked(); err != nil {
		write(w, http.StatusInternalServerError, map[string]string{"error": "coordination state could not be persisted"})
		return
	}
	s.presence[heartbeat.NetworkID][heartbeat.DeviceID] = network.PeerPresence{
		DeviceID: heartbeat.DeviceID, TunnelPublicKey: heartbeat.TunnelPublicKey,
		Endpoint: net.JoinHostPort(host, fmt.Sprint(heartbeat.ListenPort)), LastSeen: now.Format(time.RFC3339Nano),
	}
	peers := make([]network.PeerPresence, 0, len(s.presence[heartbeat.NetworkID]))
	for _, peer := range s.presence[heartbeat.NetworkID] {
		peers = append(peers, peer)
	}
	actions := s.actions[heartbeat.NetworkID+":"+heartbeat.DeviceID]
	delete(s.actions, heartbeat.NetworkID+":"+heartbeat.DeviceID)
	write(w, 200, network.HeartbeatResponse{Membership: membership, Peers: peers, Telemetry: s.telemetry[heartbeat.NetworkID], Actions: actions})
}

func (s *Server) membership(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	m, ok := s.networks[r.PathValue("id")]
	s.mu.Unlock()
	if !ok {
		write(w, 404, map[string]string{"error": "network not found"})
		return
	}
	write(w, 200, m)
}
func (s *Server) networkTelemetry(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	values := s.telemetry[r.PathValue("id")]
	s.mu.Unlock()
	if values == nil {
		values = map[string]json.RawMessage{}
	}
	write(w, 200, map[string]any{"telemetry": values})
}
func (s *Server) queueAction(w http.ResponseWriter, r *http.Request) {
	var request network.ActionRequest
	if json.NewDecoder(r.Body).Decode(&request) != nil {
		write(w, 400, map[string]string{"error": "invalid action request"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	membership, ok := s.networks[r.PathValue("id")]
	if !ok || request.NetworkID != membership.NetworkID || request.DeviceID != r.PathValue("deviceID") {
		write(w, 404, map[string]string{"error": "device not found"})
		return
	}
	if err := network.VerifyAction(request, membership.OwnerKey, time.Now()); err != nil {
		write(w, 401, map[string]string{"error": err.Error()})
		return
	}
	for _, d := range membership.Devices {
		if d.ID == request.DeviceID && !d.Revoked {
			key := request.NetworkID + ":" + request.DeviceID
			s.actions[key] = append(s.actions[key], request)
			write(w, 202, request)
			return
		}
	}
	write(w, 403, map[string]string{"error": "device is not active"})
}

type persistedState struct {
	Networks map[string]network.Membership `json:"networks"`
	Used     map[string]time.Time          `json:"used_invitations"`
}

func (s *Server) persistLocked() error {
	if s.statePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(persistedState{Networks: s.networks, Used: s.used})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.statePath), ".control-state-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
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
	return os.Rename(name, s.statePath)
}

func (s *Server) load() error {
	if s.statePath == "" {
		return nil
	}
	b, err := os.ReadFile(s.statePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var state persistedState
	if err := json.Unmarshal(b, &state); err == nil && state.Networks != nil {
		s.networks = state.Networks
		if state.Used != nil {
			s.used = state.Used
		}
		return nil
	}
	// Backwards compatibility with the original map-only state file.
	var legacy map[string]network.Membership
	if err := json.Unmarshal(b, &legacy); err != nil {
		return err
	}
	s.networks = legacy
	return nil
}
func write(w http.ResponseWriter, code int, v any) {
	if code == 204 {
		w.WriteHeader(code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
