package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/spud/spudshell/internal/alerts"
	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/transport"
)

// Counts are device-derived exceptions for the fleet overview. A nil field
// means "not collected" (the source is off or unsupported), never zero.
type Counts struct {
	FailedUnits     *int  `json:"failedUnits"`
	FailingChecks   *int  `json:"failingChecks"`
	ContainersDown  *int  `json:"containersDown"`
	ContainersTotal *int  `json:"containersTotal"`
	PendingUpdates  *int  `json:"pendingUpdates"`
	RebootRequired  *bool `json:"rebootRequired"`
	IncidentsFiring int   `json:"incidentsFiring"`
	IncidentsCrit   int   `json:"incidentsCritical"`
}

// Summary is what a device says about itself in heartbeats and on
// GET /devices/{id}. Fleet visibility (MGT-001) is always present; metric
// values only when the metrics source is on.
type Summary struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Hostname     string   `json:"hostname,omitempty"`
	OS           string   `json:"os,omitempty"`
	OSVersion    string   `json:"osVersion,omitempty"`
	Architecture string   `json:"architecture,omitempty"`
	Kernel       string   `json:"kernel,omitempty"`
	AgentVersion string   `json:"agentVersion"`
	PeerAPIMax   int      `json:"peerApiMax"`
	UptimeSecs   *uint64  `json:"uptimeSeconds"`
	BootTime     *int64   `json:"bootTime,omitempty"`
	CPU          *float64 `json:"cpuUsagePercent"`
	Memory       *float64 `json:"memoryUsagePercent"`
	Storage      *float64 `json:"storageUsagePercent"`
	// TempMax is the hottest temperature sensor, when the device has any.
	TempMax          *float64          `json:"temperatureMaxCelsius,omitempty"`
	Optins           map[string]bool   `json:"optins"`
	Collectors       map[string]string `json:"collectors"` // collector name -> state
	Counts           Counts            `json:"counts"`
	Transport        *TransportBrief   `json:"transport,omitempty"`
	MaintenanceUntil int64             `json:"maintenanceUntil,omitempty"`
	CertWarning      bool              `json:"certWarning,omitempty"`
	Time             int64             `json:"collectedAt"`
}

type TransportBrief struct {
	Kind      string   `json:"kind"`
	Running   bool     `json:"running"`
	State     string   `json:"state"`
	Addresses []string `json:"addresses"`
	DNSName   string   `json:"dnsName,omitempty"`
}

func ip(n int) *int { return &n }

// buildSummary assembles the local summary from stored snapshots only (no
// collection happens on request).
func (s *Server) buildSummary(ctx context.Context) Summary {
	cfg := s.Settings.Get(ctx)
	sum := Summary{ID: s.Self.ID, Name: s.Self.DisplayName, AgentVersion: s.Build.Version, PeerAPIMax: PeerAPIVersion, Optins: cfg.Optins, Collectors: map[string]string{}, Time: s.now().Unix()}
	for _, r := range s.Collectors.Reports() {
		sum.Collectors[r.Name] = string(r.State)
	}
	var h collectors.HostInfo
	if _, ok := collectors.LatestSnapshot(ctx, s.DB, "host", &h); ok {
		sum.Hostname, sum.OS, sum.OSVersion, sum.Architecture, sum.Kernel = h.Hostname, h.OS, h.OSVersion, h.Architecture, h.Kernel
		up := h.UptimeSecs
		sum.UptimeSecs = &up
		if h.BootTime > 0 {
			sum.BootTime = &h.BootTime
		}
	}
	if cfg.On("metrics") {
		var t collectors.Telemetry
		if ts, ok := collectors.LatestSnapshot(ctx, s.DB, "telemetry", &t); ok && s.now().Sub(time.Unix(ts, 0)) < 5*time.Minute {
			sum.CPU, sum.Memory = t.CPU.UsagePercent, &t.Memory.UsagePercent
			sum.Storage = rootStorage(t)
			for _, x := range t.Temperatures {
				if v := x.ValueCelsius; sum.TempMax == nil || v > *sum.TempMax {
					sum.TempMax = &v
				}
			}
		}
	}
	if cfg.On("services") {
		var u collectors.UnitsSnapshot
		if _, ok := collectors.LatestSnapshot(ctx, s.DB, "units", &u); ok {
			n := 0
			for _, x := range u.Units {
				if x.Failed {
					n++
				}
			}
			sum.Counts.FailedUnits = ip(n)
		}
		if list, err := collectors.ListChecks(ctx, s.Env); err == nil && len(list) > 0 {
			res, _ := collectors.LatestResults(ctx, s.Env)
			n := 0
			for _, c := range list {
				if r, ok := res[c.ID]; c.Enabled && ok && r.State == "failing" {
					n++
				}
			}
			sum.Counts.FailingChecks = ip(n)
		}
	}
	if cfg.On("docker") {
		var d collectors.DockerSnapshot
		if _, ok := collectors.LatestSnapshot(ctx, s.DB, "docker", &d); ok && d.Available {
			down := 0
			for _, c := range d.Containers {
				if c.State != "running" || c.Health == "unhealthy" {
					down++
				}
			}
			sum.Counts.ContainersDown, sum.Counts.ContainersTotal = ip(down), ip(len(d.Containers))
		}
	}
	if cfg.On("os_updates") {
		var o collectors.OSStatus
		if _, ok := collectors.LatestSnapshot(ctx, s.DB, "os_status", &o); ok {
			sum.Counts.PendingUpdates, sum.Counts.RebootRequired = o.Pending, o.RebootRequired
		}
	}
	if inc, err := alerts.ListIncidents(ctx, s.DB, true, 200); err == nil {
		for _, i := range inc {
			sum.Counts.IncidentsFiring++
			if i.Severity == alerts.Critical {
				sum.Counts.IncidentsCrit++
			}
		}
	}
	var ts []transport.Status
	if _, ok := collectors.LatestSnapshot(ctx, s.DB, "transport", &ts); ok && len(ts) > 0 {
		sum.Transport = &TransportBrief{Kind: ts[0].Kind, Running: ts[0].Running, State: ts[0].State, Addresses: ts[0].Addresses, DNSName: ts[0].DNSName}
	}
	sum.MaintenanceUntil = s.maintenanceUntil(ctx)
	if s.Cert != nil && s.Cert().Source != "tailscale" {
		sum.CertWarning = true
	}
	return sum
}

func rootStorage(t collectors.Telemetry) *float64 {
	for _, v := range t.Storage {
		if v.MountPoint == "/" {
			p := v.UsagePercent
			return &p
		}
	}
	if len(t.Storage) > 0 {
		p := t.Storage[0].UsagePercent
		return &p
	}
	return nil
}

// HeartbeatSummary is the fleet.SummaryFunc.
func (s *Server) HeartbeatSummary(ctx context.Context) json.RawMessage {
	b, _ := json.Marshal(s.buildSummary(ctx))
	return b
}

func (s *Server) maintenanceUntil(ctx context.Context) int64 {
	v, ok := s.DB.KVGet(ctx, "maintenance.until")
	if !ok {
		return 0
	}
	var n int64
	_ = json.Unmarshal([]byte(v), &n)
	if n < s.now().Unix() {
		return 0
	}
	return n
}

var _ = helper.ProtocolVersion
