package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/spud/spudshell/internal/config"
	"github.com/spud/spudshell/internal/database"
	"github.com/spud/spudshell/internal/network"
)

type BuildInfo struct{ Version, Commit, BuildTime string }
type Server struct {
	cfg       *config.Config
	logger    *slog.Logger
	db        database.Pinger
	telemetry database.TelemetryStore
	http      *http.Server
}

func New(cfg *config.Config, logger *slog.Logger, db database.Pinger, info BuildInfo) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{cfg: cfg, logger: logger, db: db}
	if store, ok := db.(database.TelemetryStore); ok {
		s.telemetry = store
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", s.handleLive)
	mux.HandleFunc("GET /health/ready", s.handleReady)
	mux.HandleFunc("GET /api/v1/system/info", func(w http.ResponseWriter, r *http.Request) { s.handleSystemInfo(w, r, info) })
	mux.HandleFunc("GET /api/v1/network/status", s.handleNetworkStatus)
	mux.HandleFunc("GET /api/v1/network/peers", s.handleNetworkPeers)
	s.registerManagementRoutes(mux)
	s.http = &http.Server{Addr: fmt.Sprintf("%s:%d", cfg.APIHost, cfg.APIPort), Handler: s.middleware(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	return s
}

func (s *Server) handleNetworkStatus(w http.ResponseWriter, _ *http.Request) {
	id, err := network.Load(network.StateDir())
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "network identity unavailable"})
		return
	}
	state, path, interfaceName, agentError := "agent_offline", "none", "", ""
	if runtime, runtimeErr := network.LoadRuntime(network.StateDir()); runtimeErr == nil {
		state, path, interfaceName, agentError = runtime.Local.State, runtime.Local.Path, runtime.Interface, runtime.Local.Error
		if staleRuntime(runtime.UpdatedAt) && state == "connected" {
			state = "stale"
		}
	}
	overlay := "unknown"
	for _, device := range id.Membership.Devices {
		if device.ID == id.DeviceID {
			overlay = device.OverlayIP
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"network": id.Membership.NetworkName, "device": id.DeviceName, "device_id": id.DeviceID, "overlay": overlay, "control": id.ControlURL, "revision": id.Membership.Revision, "state": state, "path": path, "interface": interfaceName, "agent_error": agentError})
}
func (s *Server) handleNetworkPeers(w http.ResponseWriter, _ *http.Request) {
	id, err := network.Load(network.StateDir())
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "network identity unavailable"})
		return
	}
	type peer struct {
		ID, Name, Overlay, State, Path string
		Revoked                        bool
	}
	runtime, _ := network.LoadRuntime(network.StateDir())
	peers := make([]peer, 0, len(id.Membership.Devices))
	for _, d := range id.Membership.Devices {
		state, path := "agent_offline", "none"
		if runtime != nil {
			if d.ID == id.DeviceID {
				state, path = runtime.Local.State, runtime.Local.Path
			} else if value, ok := runtime.Peers[d.ID]; ok {
				state, path = value.State, value.Path
			} else {
				state, path = "waiting_for_endpoint", "unknown"
			}
			if staleRuntime(runtime.UpdatedAt) && state == "connected" {
				state = "stale"
			}
		}
		if d.Revoked {
			state, path = "revoked", "none"
		}
		peers = append(peers, peer{d.ID, d.Name, d.OverlayIP, state, path, d.Revoked})
	}
	writeJSON(w, http.StatusOK, map[string]any{"peers": peers, "cached_revision": id.Membership.Revision})
}

func staleRuntime(value string) bool {
	updated, err := time.Parse(time.RFC3339Nano, value)
	return err != nil || time.Since(updated) > 45*time.Second
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		if err := s.http.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(shutdownCtx)
	}
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = newRequestID()
		}
		w.Header().Set("X-Request-ID", requestID)
		started := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("panic recovered", "request_id", requestID)
				writeJSON(sw, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
			}
			s.logger.Info("http request", "request_id", requestID, "method", r.Method, "path", r.URL.Path, "status", sw.status(), "duration_ms", time.Since(started).Milliseconds())
		}()
		next.ServeHTTP(sw, r)
	})
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return "req-" + hex.EncodeToString(b[:])
}
func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "disabled"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "available"})
}
func (s *Server) handleSystemInfo(w http.ResponseWriter, _ *http.Request, info BuildInfo) {
	writeJSON(w, http.StatusOK, map[string]string{"application": "spudshell", "version": fallback(info.Version, "dev"), "build_commit": fallback(info.Commit, "unknown"), "build_time": fallback(info.BuildTime, "unknown"), "environment": s.cfg.AppEnv})
}
func fallback(value, defaultValue string) string {
	if value == "" {
		return defaultValue
	}
	return value
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) { w.code = code; w.ResponseWriter.WriteHeader(code) }
func (w *statusWriter) Write(body []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}
func (w *statusWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
