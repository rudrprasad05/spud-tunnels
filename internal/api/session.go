package api

import (
	"net"
	"net/http"
	"strconv"
	"time"
)

type sessionInfo struct {
	Initialised   bool   `json:"initialised"`
	Authenticated bool   `json:"authenticated"`
	CSRF          string `json:"csrfToken,omitempty"`
	DeviceID      string `json:"deviceId"`
	DeviceName    string `json:"deviceName"`
	Version       string `json:"version"`
	APIVersion    int    `json:"apiVersion"`
	DevMode       bool   `json:"devMode"`
	CertWarning   string `json:"certWarning,omitempty"`
}

func (s *Server) sessionInfo(r *http.Request) sessionInfo {
	info := sessionInfo{Initialised: s.Creds.Initialised(r.Context()), DeviceID: s.Self.ID, DeviceName: s.Self.DisplayName, Version: s.Build.Version, APIVersion: APIVersion, DevMode: s.DevMode}
	if sess, ok := s.sessionFrom(r); ok {
		info.Authenticated, info.CSRF = true, sess.CSRF
	}
	if s.Cert != nil {
		if c := s.Cert(); c.Source != "tailscale" {
			info.CertWarning = "This device is using a self-signed certificate, so your browser will warn about it. Enable HTTPS certificates in your Tailscale admin console, then restart the agent."
		}
	}
	return info
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.sessionInfo(r))
}

func clientSource(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

type loginReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// login verifies password plus TOTP or recovery code, with rate limiting and
// audit of every attempt (AUTH-001, AUTH-006).
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req loginReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !s.Creds.Initialised(ctx) {
		writeError(w, 409, "this fleet has no owner yet; run `spudshell init` on a device")
		return
	}
	src := clientSource(r)
	if wait := s.Limiter.Check(ctx, src); wait > 0 {
		secs := int(wait.Round(time.Second).Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.Audit.Write(ctx, "unknown", "", "auth.login", src, "rate-limited", "")
		writeError(w, 429, "too many attempts; try again in "+strconv.Itoa(secs)+" seconds")
		return
	}
	usedRecovery, err := s.Creds.Verify(ctx, req.Password, req.Code)
	if err != nil {
		s.Limiter.Record(ctx, src, false)
		s.Audit.Write(ctx, "unknown", "", "auth.login", src, "failed", "")
		writeError(w, 401, "that password or code is not right")
		return
	}
	s.Limiter.Record(ctx, src, true)
	creds, _ := s.Creds.Get(ctx)
	cookie, sess, err := s.Sessions.Create(ctx, creds.Epoch, src)
	if err != nil {
		writeError(w, 500, "could not create a session")
		return
	}
	detail := ""
	if usedRecovery {
		detail = "recovery code used"
	}
	s.Audit.Write(ctx, "owner", "", "auth.login", src, "ok", detail)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: cookie, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(s.Sessions.Absolute.Seconds())})
	info := s.sessionInfo(r)
	info.Authenticated, info.CSRF = true, sess.CSRF
	writeJSON(w, 200, info)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		_ = s.Sessions.Delete(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	s.Audit.Write(r.Context(), "owner", "", "auth.logout", clientSource(r), "ok", "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

type pwReq struct {
	Current string `json:"currentPassword"`
	New     string `json:"newPassword"`
}

// changePassword requires re-authentication, bumps the credential epoch (which
// invalidates sessions on every device) and shows new recovery codes once.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req pwReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	src := clientSource(r)
	if wait := s.Limiter.Check(ctx, src); wait > 0 {
		writeError(w, 429, "too many attempts; wait and try again")
		return
	}
	if !s.Creds.VerifyPassword(ctx, req.Current) {
		s.Limiter.Record(ctx, src, false)
		s.Audit.Write(ctx, "owner", "", "auth.password", src, "failed", "re-authentication failed")
		writeError(w, 401, "the current password is not right")
		return
	}
	setup, err := s.Creds.ChangePassword(ctx, req.New)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	s.Sessions.DeleteAll(ctx)
	s.Audit.Write(ctx, "owner", "", "auth.password", src, "ok", "credentials changed; all sessions invalidated")
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	writeJSON(w, 200, map[string]any{"recoveryCodes": setup.RecoveryCodes, "signedOut": true})
}

func (s *Server) systemInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"hub": s.Build, "hubDeviceId": s.Self.ID, "hubDeviceName": s.Self.DisplayName, "apiVersion": APIVersion, "peerApiVersion": PeerAPIVersion, "devMode": s.DevMode, "startedAt": s.StartedAt.Unix()})
}
