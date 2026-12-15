package api

import (
	"net/http"
	"strings"

	"github.com/spud/spudshell/internal/notify"
)

// ---- alert email (fleet-wide, replicated) -----------------------------------------------------

func (s *Server) alertEmailView(r *http.Request) map[string]any {
	ctx := r.Context()
	return map[string]any{"config": notify.Load(ctx, s.Records).Public(), "delivery": s.Notify.Status(ctx)}
}

func (s *Server) getAlertEmail(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.alertEmailView(r))
}

type alertEmailPut struct {
	Enabled     *bool     `json:"enabled"`
	APIKey      *string   `json:"apiKey"` // omitted or empty keeps the stored key
	ClearKey    bool      `json:"clearKey"`
	From        *string   `json:"from"`
	To          *[]string `json:"to"`
	DailyCap    *int      `json:"dailyCap"`
	MinSeverity *string   `json:"minSeverity"`
}

func (s *Server) putAlertEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req alertEmailPut
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	c := notify.Load(ctx, s.Records)
	var changed []string
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		c.APIKey = strings.TrimSpace(*req.APIKey)
		changed = append(changed, "apiKey")
	}
	if req.ClearKey {
		c.APIKey, c.Enabled = "", false
		changed = append(changed, "apiKey")
	}
	if req.From != nil {
		c.From = strings.TrimSpace(*req.From)
		changed = append(changed, "from")
	}
	if req.To != nil {
		c.To = []string{}
		for _, t := range *req.To {
			if t = strings.TrimSpace(t); t != "" {
				c.To = append(c.To, t)
			}
		}
		changed = append(changed, "to")
	}
	if req.DailyCap != nil {
		c.DailyCap = *req.DailyCap
		changed = append(changed, "dailyCap")
	}
	if req.MinSeverity != nil {
		c.MinSeverity = *req.MinSeverity
		changed = append(changed, "minSeverity")
	}
	if req.Enabled != nil {
		c.Enabled = *req.Enabled
		changed = append(changed, "enabled")
	}
	if err := notify.Save(ctx, s.Records, c); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	// The key itself is never written to the audit log.
	s.auditReq(r, "alerts.email.update", strings.Join(changed, ","), "ok", "")
	s.pushRecords(ctx)
	writeJSON(w, 200, s.alertEmailView(r))
}

func (s *Server) testAlertEmail(w http.ResponseWriter, r *http.Request) {
	err := s.Notify.Test(r.Context(), s.Self.DisplayName)
	s.auditReq(r, "alerts.email.test", "", outcome(err), errText(err))
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, s.alertEmailView(r))
}
