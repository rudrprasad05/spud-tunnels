package coordination

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/network"
)

// Server is intentionally a coordination/rendezvous service. It never
// accepts WireGuard private keys or plaintext tunnel payloads.
type Server struct {
	mu        sync.Mutex
	networks  map[string]network.Membership
	used      map[string]time.Time
	statePath string
}

func New(statePath string) *Server {
	return &Server{networks: map[string]network.Membership{}, used: map[string]time.Time{}, statePath: statePath}
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", s.live)
	mux.HandleFunc("GET /health/ready", s.live)
	mux.HandleFunc("POST /v1/networks/register", s.register)
	mux.HandleFunc("POST /v1/enroll", s.enroll)
	mux.HandleFunc("GET /v1/networks/{id}", s.membership)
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
	s.mu.Unlock()
	_ = s.persist()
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
	_ = s.persist()
	write(w, 200, m)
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
func (s *Server) persist() error {
	if s.statePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(s.networks)
	if err != nil {
		return err
	}
	return os.WriteFile(s.statePath, b, 0600)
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
