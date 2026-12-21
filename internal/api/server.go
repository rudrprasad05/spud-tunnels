// Package api serves the browser API (/api/v1), the agent-to-agent API
// (/peer/v1) and the embedded UI. Device endpoints are device-addressed:
// the hub serves its own device locally and proxies to peers with the same
// handler code (architecture §2).
package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/alerts"
	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/auth"
	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/notify"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
	"github.com/spud/spudshell/internal/tlsutil"
	"github.com/spud/spudshell/internal/transport"
	"github.com/spud/spudshell/internal/updates"
)

// APIVersion of the browser API and PeerAPIVersion of /peer/v1.
const (
	APIVersion     = 1
	PeerAPIVersion = 1
)

type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
	GoVersion string `json:"goVersion"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

type Server struct {
	Self       *identity.Device
	Build      BuildInfo
	DevMode    bool
	DB         *store.DB
	Settings   *settings.Store
	Records    *records.Store
	Audit      *audit.Log
	Fleet      *fleet.Fleet
	Heartbeat  *fleet.Heartbeater
	Creds      *auth.Manager
	Sessions   *auth.Sessions
	Limiter    *auth.Limiter
	Collectors *collectors.Manager
	Env        *collectors.Env
	Helper     helper.Caller
	Eval       *alerts.Evaluator
	Notify     *notify.Dispatcher
	Updates    *updates.Checker
	Tr         *transport.Mux
	UI         fs.FS
	Log        *slog.Logger
	StartedAt  time.Time
	// AllowlistFile is the root-owned restart allowlist (read only here).
	AllowlistFile string
	// Cert describes the browser certificate, for diagnostics and the warning.
	Cert func() tlsutil.CertInfo
	// Reboot is replaceable in tests (the helper does the real work).
	Now func() time.Time

	devMux *http.ServeMux
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Principal is the authenticated caller of a device handler.
type Principal struct {
	Actor     string // "owner"
	OriginHub string // device ID of the hub for proxied calls, "" when direct
	HubName   string
	Session   string
	Epoch     uint64
	// Client is the phone's client ID when a paired phone made the request.
	Client string
}

type ctxKey int

const principalKey ctxKey = 1

func principalOf(r *http.Request) Principal {
	p, _ := r.Context().Value(principalKey).(Principal)
	return p
}

// Handler builds the full HTTP handler.
func (s *Server) Handler() http.Handler {
	s.devMux = http.NewServeMux()
	s.registerDeviceRoutes(s.devMux)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		if err := s.DB.PingContext(r.Context()); err != nil {
			writeError(w, 503, "database unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})

	// Browser API.
	mux.HandleFunc("GET /api/v1/session", s.getSession)
	mux.HandleFunc("POST /api/v1/session", s.login)
	mux.Handle("DELETE /api/v1/session", s.owner(http.HandlerFunc(s.logout)))
	mux.Handle("POST /api/v1/session/password", s.owner(http.HandlerFunc(s.changePassword)))
	mux.Handle("GET /api/v1/system/info", s.owner(http.HandlerFunc(s.systemInfo)))
	mux.Handle("GET /api/v1/devices", s.owner(http.HandlerFunc(s.listDevices)))
	mux.Handle("POST /api/v1/fleet/pairing-codes", s.owner(http.HandlerFunc(s.createPairingCode)))
	mux.Handle("GET /api/v1/fleet/alert-email", s.owner(http.HandlerFunc(s.getAlertEmail)))
	mux.Handle("PUT /api/v1/fleet/alert-email", s.owner(http.HandlerFunc(s.putAlertEmail)))
	mux.Handle("POST /api/v1/fleet/alert-email/test", s.owner(http.HandlerFunc(s.testAlertEmail)))
	mux.Handle("GET /api/v1/wol", s.owner(http.HandlerFunc(s.wolList)))
	mux.Handle("POST /api/v1/wol/wake", s.owner(http.HandlerFunc(s.wolWake)))
	mux.Handle("POST /api/v1/wol/targets", s.owner(http.HandlerFunc(s.wolTargetCreate)))
	mux.Handle("PUT /api/v1/wol/targets/{tid}", s.owner(http.HandlerFunc(s.wolTargetUpdate)))
	mux.Handle("DELETE /api/v1/wol/targets/{tid}", s.owner(http.HandlerFunc(s.wolTargetDelete)))
	mux.HandleFunc("POST /api/v1/clients/pair/begin", s.clientPairBegin)
	mux.HandleFunc("POST /api/v1/clients/pair/finish", s.clientPairFinish)
	mux.HandleFunc("POST /api/v1/clients/renew", s.clientRenew)
	mux.HandleFunc("GET /api/v1/clients/me", s.clientMe)
	mux.Handle("GET /api/v1/clients", s.owner(http.HandlerFunc(s.listClients)))
	mux.Handle("DELETE /api/v1/clients/{cid}", s.owner(http.HandlerFunc(s.removeClient)))
	mux.Handle("GET /api/v1/compare", s.owner(http.HandlerFunc(s.compare)))
	mux.Handle("PATCH /api/v1/devices/{id}", s.owner(http.HandlerFunc(s.patchDevice)))
	mux.Handle("DELETE /api/v1/devices/{id}", s.owner(http.HandlerFunc(s.removeDevice)))
	mux.Handle("GET /api/v1/devices/{id}/uptime", s.owner(http.HandlerFunc(s.uptime)))
	mux.Handle("/api/v1/devices/{id}/", s.owner(http.HandlerFunc(s.deviceBrowser)))
	mux.Handle("GET /api/v1/devices/{id}", s.owner(http.HandlerFunc(s.deviceBrowser)))

	// Agent-to-agent API.
	mux.HandleFunc("POST /peer/v1/pair/begin", s.Fleet.PairBegin)
	mux.HandleFunc("POST /peer/v1/pair/finish", s.Fleet.PairFinish)
	mux.Handle("POST /peer/v1/heartbeat", s.peer(func(w http.ResponseWriter, r *http.Request, p fleet.PeerRecord) {
		s.Heartbeat.HandleHeartbeat(w, r, p.ID)
	}))
	mux.Handle("POST /peer/v1/records", s.peer(s.peerRecords))
	mux.Handle("POST /peer/v1/records/pull", s.peer(s.peerPull))
	mux.Handle("GET /peer/v1/outages", s.peer(s.peerOutages))
	mux.Handle("/peer/v1/devices/{id}/", s.peer(s.peerDevice))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "no such API route") })
	mux.HandleFunc("/peer/", func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "no such peer route") })
	mux.Handle("/", s.spa())
	return s.secure(mux)
}

// secure adds headers every response carries.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/peer/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// spa serves the embedded dashboard with an SPA fallback to index.html.
func (s *Server) spa() http.Handler {
	if s.UI == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, 404, "this build has no embedded UI")
		})
	}
	files := http.FileServerFS(s.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := s.UI.Open(p); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		if strings.Contains(path.Base(p), ".") && !strings.HasSuffix(p, ".html") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		r2 := r.Clone(r.Context())
		r2.URL = &url.URL{Path: "/"}
		files.ServeHTTP(w, r2)
	})
}

// ---- JSON helpers ----------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("the request body is not valid for this endpoint")
	}
	return nil
}

// ---- authentication middleware -------------------------------------------------------

const cookieName = "spudshell_session"

func (s *Server) sessionFrom(r *http.Request) (auth.Session, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return auth.Session{}, false
	}
	creds, err := s.Creds.Get(r.Context())
	if err != nil {
		return auth.Session{}, false
	}
	sess, err := s.Sessions.Lookup(r.Context(), c.Value, creds.Epoch)
	if err != nil {
		return auth.Session{}, false
	}
	return sess, true
}

// owner requires a valid session (and CSRF for state-changing requests).
func (s *Server) owner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, denied, ok := s.clientFrom(r); ok || denied != nil {
			if !ok {
				writePhoneAuth(w, denied)
				return
			}
			// A phone authenticates with its certificate, not an ambient
			// cookie, so CSRF tokens don't apply.
			p := Principal{Actor: "owner (phone " + c.Name + ")", Session: "client:" + c.ID, Epoch: c.Epoch, Client: c.ID}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
			return
		}
		sess, ok := s.sessionFrom(r)
		if !ok {
			writeError(w, 401, "sign in required")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if !auth.CSRFEqual(r.Header.Get("X-CSRF-Token"), sess.CSRF) {
				writeError(w, 403, "missing or invalid CSRF token")
				return
			}
			// Same-origin only for browsers that send Origin.
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					writeError(w, 403, "cross-origin request refused")
					return
				}
			}
		}
		p := Principal{Actor: "owner", Session: sess.IDHash, Epoch: sess.Epoch}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// peer requires a pinned client certificate belonging to a paired, non-removed device.
func (s *Server) peer(h func(http.ResponseWriter, *http.Request, fleet.PeerRecord)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			writeError(w, 401, "a device certificate is required")
			return
		}
		pub, ok := tlsutil.PublicKeyOf(r.TLS.PeerCertificates[0])
		if !ok {
			writeError(w, 401, "not a device certificate")
			return
		}
		p, ok := s.Fleet.PeerByKey(r.Context(), pub)
		if !ok {
			s.Audit.Write(r.Context(), "unpaired", "", "peer.rejected", r.URL.Path, "refused", identity.Fingerprint(pub))
			writeError(w, 403, "this device key is not paired")
			return
		}
		h(w, r, p)
	})
}

// peerDevice verifies the hub's owner assertion and runs the device handler.
func (s *Server) peerDevice(w http.ResponseWriter, r *http.Request, hub fleet.PeerRecord) {
	if r.PathValue("id") != s.Self.ID {
		writeError(w, 404, "this device does not host that device")
		return
	}
	tok := r.Header.Get("X-Spudshell-Assertion")
	a, err := auth.VerifyAssertion(tok, func(id string) (string, bool) {
		if id != hub.ID {
			return "", false // the assertion must come from the peer that sent it
		}
		return hub.PublicKey, true
	}, s.now())
	if err != nil {
		s.Audit.Write(r.Context(), "unknown", hub.ID, "peer.assertion", r.URL.Path, "refused", err.Error())
		writeError(w, 401, "invalid owner assertion")
		return
	}
	creds, err := s.Creds.Get(r.Context())
	if err != nil || a.Epoch < creds.Epoch {
		writeError(w, 401, "the owner session predates a credential change")
		return
	}
	p := Principal{Actor: "owner", OriginHub: hub.ID, HubName: hub.Name, Session: a.SessionHash, Epoch: a.Epoch}
	r = r.WithContext(context.WithValue(r.Context(), principalKey, p))
	s.serveDevice(w, r, "/peer/v1/devices/"+s.Self.ID)
}

// serveDevice strips the device prefix and dispatches to the shared handlers.
func (s *Server) serveDevice(w http.ResponseWriter, r *http.Request, prefix string) {
	r2 := r.Clone(r.Context())
	r2.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
	if r2.URL.Path == "" {
		r2.URL.Path = "/"
	}
	r2.URL.RawPath = ""
	s.devMux.ServeHTTP(w, r2)
}

// deviceBrowser routes a browser device request: local or proxied.
func (s *Server) deviceBrowser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == s.Self.ID {
		s.serveDevice(w, r, "/api/v1/devices/"+id)
		return
	}
	s.proxy(w, r, id)
}

// TLSConfig is the listener configuration.
func (s *Server) TLSConfig(device tls.Certificate, browser func() (*tls.Certificate, error)) *tls.Config {
	return tlsutil.ServerConfig(device, browser)
}
