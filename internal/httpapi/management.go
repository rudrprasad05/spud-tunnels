package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/management"
	"github.com/spud/spudshell/internal/network"
)

type DeviceStatus string

const (
	StatusEnrolled     DeviceStatus = "enrolled"
	StatusProvisioning DeviceStatus = "provisioning"
	StatusOnline       DeviceStatus = "online"
	StatusDegraded     DeviceStatus = "degraded"
	StatusOffline      DeviceStatus = "offline"
	StatusError        DeviceStatus = "error"
)

type ManagedDevice struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Hostname      string                `json:"hostname"`
	Status        DeviceStatus          `json:"status"`
	OS            *string               `json:"os"`
	OSVersion     *string               `json:"osVersion"`
	Architecture  *string               `json:"architecture"`
	Kernel        *string               `json:"kernel"`
	AgentVersion  *string               `json:"agentVersion"`
	OverlayIP     *string               `json:"overlayIp"`
	LANIPs        []string              `json:"lanIps"`
	UptimeSeconds *uint64               `json:"uptimeSeconds"`
	LastSeenAt    *string               `json:"lastSeenAt"`
	Metrics       *management.Telemetry `json:"metrics,omitempty"`
	Stale         bool                  `json:"stale"`
}

func (s *Server) registerManagementRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/devices", s.handleDevices)
	mux.HandleFunc("GET /api/v1/devices/{deviceID}", s.handleDevice)
	mux.HandleFunc("GET /api/v1/devices/{deviceID}/metrics", s.handleDeviceMetrics)
	mux.HandleFunc("GET /api/v1/devices/{deviceID}/metrics/history", s.handleDeviceMetricsHistory)
	mux.HandleFunc("GET /api/v1/devices/{deviceID}/logs", s.handleDeviceLogs)
	mux.HandleFunc("POST /api/v1/devices/{deviceID}/actions/reboot", s.handleDeviceReboot)
}

func (s *Server) managementIdentity() (*network.Identity, error) {
	return network.Load(network.StateDir())
}
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "network identity unavailable"})
		return
	}
	result := make([]ManagedDevice, 0, len(id.Membership.Devices))
	for _, d := range id.Membership.Devices {
		result = append(result, s.managedDevice(id, d, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": result})
}
func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "network identity unavailable"})
		return
	}
	for _, d := range id.Membership.Devices {
		if d.ID == r.PathValue("deviceID") {
			writeJSON(w, http.StatusOK, s.managedDevice(id, d, true))
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "device not found"})
}
func (s *Server) handleDeviceMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "network identity unavailable"})
		return
	}
	telemetry, err := s.telemetryFor(id, r.PathValue("deviceID"))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "telemetry has not been reported by this device yet"})
		return
	}
	writeJSON(w, 200, telemetry)
}
func (s *Server) handleDeviceMetricsHistory(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "network identity unavailable"})
		return
	}
	if !deviceInMembership(id, r.PathValue("deviceID")) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "device not found"})
		return
	}
	if s.telemetry == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "historical telemetry storage is not configured"})
		return
	}
	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	resolution := 5 * time.Minute
	if value := r.URL.Query().Get("range"); value != "" {
		var ok bool
		from, resolution, ok = historyRange(value, to)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "range must be one of 1h, 6h, 24h, 7d, or 30d"})
			return
		}
	}
	points, err := s.telemetry.History(r.Context(), id.NetworkID, r.PathValue("deviceID"), from, to, resolution)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "historical telemetry could not be read"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"range": r.URL.Query().Get("range"), "from": from, "to": to, "resolution": resolution.String(), "points": points})
}

func historyRange(value string, to time.Time) (time.Time, time.Duration, bool) {
	switch value {
	case "1h":
		return to.Add(-time.Hour), 30 * time.Second, true
	case "6h":
		return to.Add(-6 * time.Hour), time.Minute, true
	case "24h":
		return to.Add(-24 * time.Hour), 5 * time.Minute, true
	case "7d":
		return to.Add(-7 * 24 * time.Hour), 30 * time.Minute, true
	case "30d":
		return to.Add(-30 * 24 * time.Hour), 2 * time.Hour, true
	default:
		return time.Time{}, 0, false
	}
}
func (s *Server) handleDeviceLogs(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	if err != nil || r.PathValue("deviceID") != id.DeviceID {
		writeJSON(w, 404, map[string]string{"error": "logs are not available for this device"})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := management.CollectLogs(r.URL.Query().Get("source"), limit, r.URL.Query().Get("search"))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "logs could not be read"})
		return
	}
	writeJSON(w, 200, map[string]any{"entries": logs})
}
func (s *Server) handleDeviceReboot(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeManagement(w, r) {
		return
	}
	id, err := s.managementIdentity()
	deviceID := r.PathValue("deviceID")
	var target *network.Device
	for i := range id.Membership.Devices {
		if id.Membership.Devices[i].ID == deviceID {
			target = &id.Membership.Devices[i]
			break
		}
	}
	if err != nil || target == nil || target.Revoked {
		writeJSON(w, 404, map[string]string{"error": "device not found"})
		return
	}
	var bodyRequest struct {
		Action string `json:"action"`
	}
	if json.NewDecoder(r.Body).Decode(&bodyRequest) != nil || bodyRequest.Action != string(management.ActionReboot) {
		writeJSON(w, 400, map[string]string{"error": "only the typed reboot action is allowed"})
		return
	}
	actionRequest, err := network.NewAction(id, deviceID, bodyRequest.Action, time.Now())
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "action could not be authorized"})
		return
	}
	body, _ := json.Marshal(actionRequest)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, id.ControlURL+"/v1/networks/"+url.PathEscape(id.NetworkID)+"/devices/"+url.PathEscape(deviceID)+"/actions", bytes.NewReader(body))
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "control plane unavailable"})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "reboot request could not be delivered"})
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		writeJSON(w, response.StatusCode, map[string]string{"error": "control plane rejected reboot request"})
		return
	}
	writeJSON(w, http.StatusAccepted, management.ActionResult{Action: management.ActionReboot, Status: "sent", Message: "reboot request sent to the agent"})
}

func (s *Server) managedDevice(id *network.Identity, d network.Device, detail bool) ManagedDevice {
	result := ManagedDevice{ID: d.ID, Name: d.Name, Hostname: d.Name, OverlayIP: &d.OverlayIP, LANIPs: []string{}, LastSeenAt: nil, Status: StatusEnrolled}
	if d.Revoked {
		result.Status = StatusError
		return result
	}
	if d.LastSeen != "" {
		result.LastSeenAt = &d.LastSeen
		if parsed, err := time.Parse(time.RFC3339Nano, d.LastSeen); err == nil {
			if time.Since(parsed) < 45*time.Second {
				result.Status = StatusOnline
			} else {
				result.Status = StatusOffline
				result.Stale = true
			}
		}
	}
	if telemetry, err := s.telemetryFor(id, d.ID); err == nil {
		result.Hostname = telemetry.Hostname
		result.OS = &telemetry.OS
		result.OSVersion = &telemetry.OSVersion
		result.Architecture = &telemetry.Architecture
		result.Kernel = &telemetry.Kernel
		result.AgentVersion = &telemetry.AgentVersion
		result.LANIPs = telemetry.LANIPs
		result.UptimeSeconds = &telemetry.UptimeSeconds
		result.Metrics = telemetry
		if result.LastSeenAt == nil || telemetry.CollectedAt.After(parseTimeOrZero(result.LastSeenAt)) {
			lastSeen := telemetry.CollectedAt.Format(time.RFC3339Nano)
			result.LastSeenAt = &lastSeen
		}
		if result.Status == StatusEnrolled || result.Status == StatusProvisioning || result.Status == StatusOffline {
			age := time.Since(telemetry.CollectedAt)
			if age < 60*time.Second {
				result.Status = StatusOnline
			} else if age < 5*time.Minute {
				result.Status = StatusDegraded
			} else {
				result.Status = StatusOffline
				result.Stale = true
			}
		}
	}
	if d.ID == id.DeviceID {
		if runtime, err := network.LoadRuntime(network.StateDir()); err == nil {
			if runtime.Local.State == "connected" && !staleRuntime(runtime.UpdatedAt) {
				result.Status = StatusOnline
			} else if runtime.Local.State == "error" && result.Metrics == nil {
				result.Status = StatusError
			} else if result.Status == StatusEnrolled {
				result.Status = StatusProvisioning
			}
		}
	}
	if !detail {
		result.Metrics = nil
	}
	return result
}
func parseTimeOrZero(value *string) time.Time {
	if value == nil {
		return time.Time{}
	}
	parsed, _ := time.Parse(time.RFC3339Nano, *value)
	return parsed
}
func (s *Server) telemetryFor(id *network.Identity, deviceID string) (*management.Telemetry, error) {
	if s.telemetry != nil {
		if telemetry, err := s.telemetry.LatestTelemetry(context.Background(), id.NetworkID, deviceID); err == nil {
			return telemetry, nil
		}
	}
	if deviceID == id.DeviceID {
		return management.LoadTelemetry(network.StateDir())
	}
	req, err := http.NewRequest(http.MethodGet, id.ControlURL+"/v1/networks/"+url.PathEscape(id.NetworkID)+"/telemetry", nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("control plane telemetry unavailable")
	}
	var payload struct {
		Telemetry map[string]json.RawMessage `json:"telemetry"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return nil, err
	}
	raw, ok := payload.Telemetry[deviceID]
	if !ok {
		return nil, errors.New("telemetry has not been reported")
	}
	var telemetry management.Telemetry
	if err := json.Unmarshal(raw, &telemetry); err != nil {
		return nil, err
	}
	return &telemetry, nil
}
func deviceInMembership(id *network.Identity, deviceID string) bool {
	for _, d := range id.Membership.Devices {
		if d.ID == deviceID && !d.Revoked {
			return true
		}
	}
	return false
}
func (s *Server) authorizeManagement(w http.ResponseWriter, r *http.Request) bool {
	token := strings.TrimSpace(getEnv("SPUDSHELL_MANAGEMENT_TOKEN"))
	if token == "" {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if s.cfg.AppEnv == "development" && net.ParseIP(host).IsLoopback() {
			return true
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "management authentication is not configured"})
		return false
	}
	if r.Header.Get("Authorization") != "Bearer "+token {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "management authentication required"})
		return false
	}
	return true
}
func getEnv(key string) string { return strings.TrimSpace(os.Getenv(key)) }
