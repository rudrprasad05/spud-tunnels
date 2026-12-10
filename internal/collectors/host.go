package collectors

import (
	"context"
	"os"
	"runtime"
	"time"
)

// HostInfo is the mandatory fleet-visibility snapshot (MGT-001): identity of
// the machine and its boot time. No metrics.
type HostInfo struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	OSVersion    string `json:"osVersion"`
	Kernel       string `json:"kernel"`
	Architecture string `json:"architecture"`
	BootTime     int64  `json:"bootTime,omitempty"`
	UptimeSecs   uint64 `json:"uptimeSeconds"`
	AgentVersion string `json:"agentVersion"`
}

// Host also records boot times for uptime history (OSS-004).
type Host struct{}

func (Host) Name() string             { return "host" }
func (Host) OptIn() string            { return "" }
func (Host) Interval() time.Duration  { return time.Minute }
func (Host) Platform() (bool, string) { return Always() }
func (Host) Storage() Storage         { return Storage{SnapshotKinds: []string{"host"}} }

func CollectHost(version string) HostInfo {
	h := HostInfo{Architecture: runtime.GOARCH, AgentVersion: version}
	h.Hostname, _ = os.Hostname()
	h.OS, h.OSVersion = osRelease()
	h.Kernel = kernelVersion()
	up, boot := collectUptime()
	h.UptimeSecs = up
	if boot != nil {
		h.BootTime = boot.Unix()
	}
	return h
}

func (Host) Collect(ctx context.Context, env *Env) error {
	h := CollectHost(env.Version)
	now := env.Now().Unix()
	if h.BootTime > 0 {
		// Boot time jitters by a second between reads; treat boots within 30s as one.
		var n int
		_ = env.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM boots WHERE ABS(boot_time-?) < 30`, h.BootTime).Scan(&n)
		if n == 0 {
			if _, err := env.DB.ExecContext(ctx, `INSERT OR IGNORE INTO boots(boot_time,seen_at) VALUES(?,?)`, h.BootTime, now); err != nil {
				return err
			}
		}
	}
	return SaveSnapshot(ctx, env.DB, now, "host", h)
}

// TransportStatus stores the overlay transport's status (OSS-001).
type TransportStatus struct{}

func (TransportStatus) Name() string             { return "tailscale" }
func (TransportStatus) OptIn() string            { return "" }
func (TransportStatus) Interval() time.Duration  { return 30 * time.Second }
func (TransportStatus) Platform() (bool, string) { return Always() }
func (TransportStatus) Storage() Storage         { return Storage{SnapshotKinds: []string{"transport"}} }

func (TransportStatus) Collect(ctx context.Context, env *Env) error {
	var out []any
	for _, t := range env.Transport.Transports() {
		out = append(out, t.Status(ctx))
	}
	return SaveSnapshot(ctx, env.DB, env.Now().Unix(), "transport", out)
}
