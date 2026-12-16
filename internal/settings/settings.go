// Package settings holds the device-local opt-ins and retention (MGT-001..005).
package settings

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/spud/spudshell/internal/store"
)

// Opt-in keys (MGT-003). Everything defaults to off.
const (
	Metrics    = "metrics"
	Logs       = "logs"
	Docker     = "docker"
	Services   = "services"
	OSUpdates  = "os_updates"
	Processes  = "processes"
	DiskHealth = "disk_health"
	Ports      = "ports"
	Security   = "security"
	Reboot     = "reboot"
	Restart    = "restart"
	EndProcess = "end_process"
	// StorageMap shows file and folder names; DeleteFiles trashes them.
	StorageMap  = "storage_map"
	DeleteFiles = "delete_files"
)

var Keys = []string{Metrics, Logs, Docker, Services, OSUpdates, Processes, DiskHealth, Ports, Security, Reboot, Restart, EndProcess, StorageMap, DeleteFiles}

// Info explains each source before it is enabled (MGT-005).
type Info struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Privacy     string `json:"privacy"`
	BytesPerDay int64  `json:"estimatedBytesPerDay"`
	Sensitive   bool   `json:"sensitive"`
}

var Catalog = []Info{
	{Metrics, "System metrics", "CPU, memory, storage, load, pressure, temperatures, network and disk throughput, battery.", "Numbers only. No file names or process data.", 6_000_000, false},
	{Logs, "Logs", "System journal, application log files, Docker logs and Spudshell's own logs, searchable from the UI.", "Log lines can contain names, addresses and occasionally secrets. Known secret patterns are redacted before display.", 20_000_000, true},
	{Docker, "Docker", "Read-only list of containers with state, health, restarts, CPU and memory.", "Container names, images and published ports. Environment variables are never read. Spudshell cannot start, stop or change containers.", 1_500_000, false},
	{Services, "Services and checks", "Watched and failed systemd units, timers, and your HTTP, TCP and certificate checks.", "Unit names and the targets you configure.", 800_000, false},
	{OSUpdates, "OS update status", "Pending package updates, security update count, reboot-required and time sync. Read-only.", "Package names and versions.", 200_000, false},
	{Processes, "Processes", "The top processes by CPU and memory.", "Process names and users. Command lines stay hidden unless you enable them separately, and are redacted.", 400_000, true},
	{DiskHealth, "Disk health", "SMART / NVMe health, temperature, power-on hours and failure indicators, read through the privileged helper.", "Disk model and health counters.", 50_000, false},
	{Ports, "Listening ports", "Which TCP and UDP ports are listening, on which addresses, and which program owns them. Probes local web ports to suggest links.", "Port numbers and program names.", 300_000, false},
	{Security, "Login and security events", "Recent successful logins and authentication-failure counts, read from the journal or auth log.", "Usernames and source addresses of logins. Sensitive: off by default.", 1_000_000, true},
	{Reboot, "Allow reboot and shutdown", "Lets the owner reboot or shut down this device from the UI after typing its name.", "No data is collected.", 0, false},
	{Restart, "Allow unit restart", "Lets the owner restart units on this device's restart allowlist. The allowlist is edited only with the local CLI.", "No data is collected.", 0, false},
	{EndProcess, "Allow ending processes", "Lets the owner end a process from the Processes page with SIGTERM or SIGKILL. Spudshell, Tailscale, PID 1 and kernel threads are always refused.", "No data is collected.", 0, false},
	{StorageMap, "Storage map", "A map of which folders and files use the disk, scanned on request by the privileged helper.", "Shows file and folder names, including those in home folders, to the owner. File contents are never read. Nothing is stored on disk.", 0, true},
	{DeleteFiles, "Allow deleting files", "Lets the owner move files and folders to a trash, restore them or purge them. Only inside folders on this device's delete allowlist, which is edited only with the local CLI.", "No data is collected.", 0, false},
}

type Settings struct {
	Optins        map[string]bool `json:"optins"`
	RetentionDays int             `json:"retentionDays"`
	QuotaMB       int             `json:"quotaMb"`
	CommandLines  bool            `json:"commandLines"`
	LogFiles      []string        `json:"logFiles"`
	UpdateChannel string          `json:"updateChannel"`
	// AutoUpdate installs new releases automatically (default on).
	AutoUpdate bool `json:"autoUpdate"`
	// UpdateDelayHours waits this long after a release is published before
	// installing it automatically: 0 on a canary device, more on the rest.
	UpdateDelayHours int  `json:"updateDelayHours"`
	Confirmed        bool `json:"setupConfirmed"`
}

func Defaults() Settings {
	return Settings{Optins: map[string]bool{}, RetentionDays: 7, QuotaMB: 512, LogFiles: []string{}, UpdateChannel: "stable", AutoUpdate: true}
}

type Store struct {
	db  *store.DB
	mu  sync.RWMutex
	cur *Settings
}

func NewStore(db *store.DB) *Store { return &Store{db: db} }

const kvKey = "settings.v1"

func (s *Store) Get(ctx context.Context) Settings {
	s.mu.RLock()
	if s.cur != nil {
		c := clone(*s.cur)
		s.mu.RUnlock()
		return c
	}
	s.mu.RUnlock()
	cur := Defaults()
	if v, ok := s.db.KVGet(ctx, kvKey); ok {
		_ = json.Unmarshal([]byte(v), &cur)
	}
	if cur.Optins == nil {
		cur.Optins = map[string]bool{}
	}
	if cur.RetentionDays <= 0 {
		cur.RetentionDays = 7
	}
	s.mu.Lock()
	s.cur = &cur
	s.mu.Unlock()
	return clone(cur)
}

func clone(c Settings) Settings {
	o := make(map[string]bool, len(c.Optins))
	for k, v := range c.Optins {
		o[k] = v
	}
	c.Optins = o
	c.LogFiles = append([]string{}, c.LogFiles...)
	return c
}

func (s *Store) Save(ctx context.Context, c Settings) error {
	b, _ := json.Marshal(c)
	if err := s.db.KVSet(ctx, kvKey, string(b)); err != nil {
		return err
	}
	s.mu.Lock()
	s.cur = &c
	s.mu.Unlock()
	return nil
}

// Invalidate drops the cache (another process, such as the CLI, wrote it).
func (s *Store) Invalidate() { s.mu.Lock(); s.cur = nil; s.mu.Unlock() }

func (c Settings) On(key string) bool { return key == "" || c.Optins[key] }

// EstimateBytes estimates storage for the enabled sources over the retention
// period. It is labelled an estimate in the UI (LOG-006).
func EstimateBytes(c Settings) int64 {
	var perDay int64
	for _, i := range Catalog {
		if c.Optins[i.Key] {
			perDay += i.BytesPerDay
		}
	}
	return perDay * int64(c.RetentionDays)
}
