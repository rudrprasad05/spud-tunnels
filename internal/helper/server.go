package helper

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spud/spudshell/internal/platform"
)

// Server is the helper. Zero-value fields fall back to production defaults.
type Server struct {
	Version       string
	Log           *slog.Logger
	DryRun        bool
	AllowUID      uint32 // the only uid that may connect
	AllowlistFile string // root-owned restart allowlist
	DockerSocket  string
	// DeleteAllowlistFile is the root-owned delete allowlist (STM-003).
	DeleteAllowlistFile string
	// Exec runs a fixed command and returns stdout. Tests replace it.
	Exec func(ctx context.Context, name string, args ...string) ([]byte, error)
	// Reboot / Shutdown / Restart perform the action; tests replace them.
	Reboot   func(ctx context.Context) error
	Shutdown func(ctx context.Context) error
	Restart  func(ctx context.Context, unit string) error
	// PeerUID extracts the connecting uid; tests replace it.
	PeerUID func(c net.Conn) (uint32, error)
	// Updates performs self-update; nil means a default Updater.
	Updates *Updater

	mu      sync.Mutex
	trashMu sync.Mutex // one trash change at a time
	storage storageState

	dockerOnce sync.Once
	dockerHTTP *http.Client
}

func (s *Server) updater() *Updater {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Updates == nil {
		s.Updates = &Updater{Version: s.Version, Log: s.Log, DryRun: s.DryRun}
	}
	return s.Updates
}

func (s *Server) defaults() {
	if s.Log == nil {
		s.Log = slog.Default()
	}
	if s.AllowlistFile == "" {
		s.AllowlistFile = "/etc/spudshell/restart-allowlist"
	}
	if s.DeleteAllowlistFile == "" {
		s.DeleteAllowlistFile = DefaultDeleteAllowlist
	}
	if s.DockerSocket == "" {
		s.DockerSocket = "/var/run/docker.sock"
	}
	if s.Exec == nil {
		s.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).Output()
		}
	}
	if s.PeerUID == nil {
		s.PeerUID = peerUID
	}
	if s.Reboot == nil {
		s.Reboot = func(ctx context.Context) error {
			if platform.Darwin {
				return exec.CommandContext(ctx, "/sbin/shutdown", "-r", "now").Run()
			}
			return exec.CommandContext(ctx, "systemctl", "reboot").Run()
		}
	}
	if s.Shutdown == nil {
		s.Shutdown = func(ctx context.Context) error {
			if platform.Darwin {
				return exec.CommandContext(ctx, "/sbin/shutdown", "-h", "now").Run()
			}
			return exec.CommandContext(ctx, "systemctl", "poweroff").Run()
		}
	}
	if s.Restart == nil {
		s.Restart = func(ctx context.Context, unit string) error {
			if platform.Darwin {
				return errors.New("restarting services is not supported on macOS")
			}
			return exec.CommandContext(ctx, "systemctl", "restart", "--", unit).Run()
		}
	}
}

// Listen creates the socket (mode 0660) and serves until ctx ends.
func (s *Server) Listen(ctx context.Context, path string) error {
	s.defaults()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o660)
	// The agent runs as the service account; it must be able to connect.
	// Every connection is still checked against AllowUID (SO_PEERCRED).
	if os.Geteuid() == 0 && s.AllowUID != 0 {
		if err := os.Chown(path, int(s.AllowUID), -1); err != nil {
			ln.Close()
			return fmt.Errorf("cannot hand the socket to uid %d: %w", s.AllowUID, err)
		}
	}
	go func() { <-ctx.Done(); ln.Close() }()
	return s.Serve(ln)
}

func (s *Server) Serve(ln net.Listener) error {
	s.defaults()
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handle(c)
	}
}

func peerUID(c net.Conn) (uint32, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a unix connection")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid uint32
	var gerr error
	if err := raw.Control(func(fd uintptr) { uid, gerr = peerCred(int(fd)) }); err != nil {
		return 0, err
	}
	return uid, gerr
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	// Credentials are checked on every connection, before any byte is read.
	uid, err := s.PeerUID(c)
	if err != nil || (uid != s.AllowUID && uid != 0) {
		s.Log.Warn("helper connection refused", "uid", uid)
		return
	}
	c.SetDeadline(time.Now().Add(2 * time.Minute))
	r := bufio.NewReaderSize(c, 1<<16)
	enc := json.NewEncoder(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var h Hello
	if json.Unmarshal(line, &h) != nil || h.Hello != ProtocolVersion {
		_ = enc.Encode(Response{Error: fmt.Sprintf("unsupported protocol; this helper speaks v%d", ProtocolVersion)})
		return
	}
	_ = enc.Encode(Hello{Hello: ProtocolVersion, Version: s.Version, Ops: Ops})
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req Request
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			_ = enc.Encode(Response{Error: "malformed request"})
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		res, err := s.Dispatch(ctx, req)
		cancel()
		if err != nil {
			s.Log.Info("helper request refused", "op", req.Op, "error", err)
			_ = enc.Encode(Response{Error: err.Error()})
			continue
		}
		b, _ := json.Marshal(res)
		_ = enc.Encode(Response{OK: true, Result: b})
	}
}

func decodeStrict(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: invalid parameters", ErrRefused)
	}
	return nil
}

// Dispatch executes one typed request. Unknown operations and parameters are
// refused.
func (s *Server) Dispatch(ctx context.Context, req Request) (any, error) {
	s.defaults()
	switch req.Op {
	case OpReboot:
		var p RebootParams
		if err := decodeStrict(req.Params, &p); err != nil || p.RequestID == "" {
			return nil, fmt.Errorf("%w: requestId is required", ErrRefused)
		}
		if s.DryRun {
			s.Log.Warn("DRY RUN: would reboot", "request", p.RequestID)
			return map[string]any{"dryRun": true, "action": "reboot"}, nil
		}
		s.Log.Warn("rebooting", "request", p.RequestID)
		go func() { time.Sleep(2 * time.Second); _ = s.Reboot(context.Background()) }()
		return map[string]any{"scheduled": true}, nil
	case OpShutdown:
		var p RebootParams
		if err := decodeStrict(req.Params, &p); err != nil || p.RequestID == "" {
			return nil, fmt.Errorf("%w: requestId is required", ErrRefused)
		}
		if s.DryRun {
			s.Log.Warn("DRY RUN: would shut down", "request", p.RequestID)
			return map[string]any{"dryRun": true, "action": "shutdown"}, nil
		}
		s.Log.Warn("shutting down", "request", p.RequestID)
		go func() { time.Sleep(2 * time.Second); _ = s.Shutdown(context.Background()) }()
		return map[string]any{"scheduled": true}, nil
	case OpRestartUnit:
		var p RestartParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.restart(ctx, p.Unit)
	case OpStorageScan, OpStorageTrash, OpStorageList, OpStorageRestore, OpStoragePurge:
		return s.storageOp(req)
	case OpSignalProc:
		var p SignalParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.signalProc(p)
	case OpUnitStatus:
		var p UnitParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.unitStatus(ctx, p.Units)
	case OpDockerQuery:
		var p DockerParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.docker(ctx, p)
	case OpWoL:
		var p WoLParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.wol(ctx, p)
	case OpDiskHealth:
		var p DiskParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.diskHealth(ctx, p)
	case OpReadAuth:
		var p AuthParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.readAuth(ctx, p)
	case OpReadSockets:
		return s.readSockets()
	case OpUpdateStatus:
		if err := decodeStrict(req.Params, &struct{}{}); err != nil {
			return nil, err
		}
		return s.updater().Status(), nil
	case OpUpdateReady:
		var p UpdateReadyParams
		if err := decodeStrict(req.Params, &p); err != nil || p.Version == "" || len(p.Version) > 64 {
			return nil, fmt.Errorf("%w: version is required", ErrRefused)
		}
		s.updater().Ready(p.Version)
		return map[string]any{"ok": true}, nil
	case OpUpdateApply:
		var p UpdateApplyParams
		if err := decodeStrict(req.Params, &p); err != nil {
			return nil, err
		}
		return s.updater().Apply(p)
	case OpUpdateRollback:
		if err := decodeStrict(req.Params, &struct{}{}); err != nil {
			return nil, err
		}
		return s.updater().Rollback(ctx)
	}
	return nil, fmt.Errorf("%w: unknown operation", ErrRefused)
}

// Allowlist -----------------------------------------------------------------

// ReadAllowlist parses the root-owned allowlist: one exact unit per line,
// `#` comments. Globs and templates are only honoured if listed literally.
func ReadAllowlist(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if ValidUnitName(l) && !ProtectedUnit(l) {
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *Server) restart(ctx context.Context, unit string) (any, error) {
	if !ValidUnitName(unit) {
		return nil, fmt.Errorf("%w: not an exact unit name", ErrRefused)
	}
	if ProtectedUnit(unit) {
		return nil, fmt.Errorf("%w: Spudshell and Tailscale units cannot be restarted this way", ErrRefused)
	}
	list, err := ReadAllowlist(s.AllowlistFile)
	if err != nil {
		return nil, fmt.Errorf("%w: allowlist unreadable", ErrRefused)
	}
	ok := false
	for _, u := range list {
		if u == unit {
			ok = true
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: unit is not on this device's restart allowlist", ErrRefused)
	}
	if s.DryRun {
		s.Log.Warn("DRY RUN: would restart unit", "unit", unit)
		return map[string]any{"dryRun": true, "unit": unit}, nil
	}
	if err := s.Restart(ctx, unit); err != nil {
		return nil, fmt.Errorf("restart failed: %v", err)
	}
	st, _ := s.unitStatus(ctx, []string{unit})
	return map[string]any{"restarted": true, "unit": unit, "status": st}, nil
}

type UnitState struct {
	Unit   string `json:"unit"`
	Active string `json:"active"`
	Sub    string `json:"sub"`
}

func (s *Server) unitStatus(ctx context.Context, units []string) ([]UnitState, error) {
	var out []UnitState
	for _, u := range units {
		if !ValidUnitName(u) {
			return nil, fmt.Errorf("%w: not an exact unit name", ErrRefused)
		}
		b, _ := s.Exec(ctx, "systemctl", "show", "--property=ActiveState,SubState", "--", u)
		st := UnitState{Unit: u}
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "ActiveState="); ok {
				st.Active = v
			}
			if v, ok := strings.CutPrefix(l, "SubState="); ok {
				st.Sub = v
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// Docker ----------------------------------------------------------------------

// dockerPath builds the one GET path for a query. The helper never forwards a
// caller-supplied path, and there is no code path for any other HTTP method.
func dockerPath(p DockerParams) (string, error) {
	needID := func() error {
		if !dockerID.MatchString(p.ID) {
			return fmt.Errorf("%w: invalid container id", ErrRefused)
		}
		return nil
	}
	tail := p.Tail
	if tail <= 0 || tail > 2000 {
		tail = 200
	}
	switch p.Query {
	case "ping":
		return "/_ping", nil
	case "list":
		return "/containers/json?all=1", nil
	case "inspect":
		if err := needID(); err != nil {
			return "", err
		}
		return "/containers/" + p.ID + "/json", nil
	case "stats":
		if err := needID(); err != nil {
			return "", err
		}
		return "/containers/" + p.ID + "/stats?stream=false&one-shot=true", nil
	case "logs":
		if err := needID(); err != nil {
			return "", err
		}
		return fmt.Sprintf("/containers/%s/logs?stdout=1&stderr=1&timestamps=1&tail=%d&since=%d", p.ID, tail, p.Since), nil
	case "events":
		until := p.Until
		if until <= 0 {
			until = time.Now().Unix()
		}
		since := p.Since
		if since <= 0 {
			since = until - 3600
		}
		return fmt.Sprintf("/events?since=%d&until=%d", since, until), nil
	}
	return "", fmt.Errorf("%w: unknown docker query", ErrRefused)
}

// dockerClient returns the one Docker client the helper keeps for its whole
// life. A new http.Transport per request leaked: each kept its idle socket to
// dockerd and two goroutines forever (IdleConnTimeout is zero on a bare
// Transport), about 20 KB per query, which grew to 1.3 GB in 18 hours.
func (s *Server) dockerClient() *http.Client {
	s.dockerOnce.Do(func() {
		socket := s.DockerSocket
		s.dockerHTTP = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", socket)
			},
			MaxIdleConns:        2,
			MaxIdleConnsPerHost: 2,
			IdleConnTimeout:     30 * time.Second,
		}, Timeout: 20 * time.Second}
	})
	return s.dockerHTTP
}

func (s *Server) dockerGET(ctx context.Context, path string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	resp, err := s.dockerClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker is not reachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("docker answered %d", resp.StatusCode)
	}
	return b, nil
}

// ContainerSummary is the projection returned for list/inspect: never the raw
// API object, which can contain environment variables and secrets.
type ContainerSummary struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	State        string   `json:"state"`
	Status       string   `json:"status"`
	Health       string   `json:"health,omitempty"`
	RestartCount int      `json:"restartCount"`
	Ports        []string `json:"ports"`
	StartedAt    string   `json:"startedAt,omitempty"`
}

type StatsSummary struct {
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes uint64  `json:"memoryBytes"`
	MemoryLimit uint64  `json:"memoryLimit"`
}

func (s *Server) docker(ctx context.Context, p DockerParams) (any, error) {
	path, err := dockerPath(p)
	if err != nil {
		return nil, err
	}
	b, err := s.dockerGET(ctx, path)
	if err != nil {
		return nil, err
	}
	switch p.Query {
	case "ping":
		return map[string]any{"ok": true}, nil
	case "list":
		return projectList(b)
	case "inspect":
		return projectInspect(b)
	case "stats":
		return projectStats(b)
	case "logs":
		return demuxLogs(b), nil
	default: // events: pass through bounded newline-delimited JSON
		return map[string]any{"events": strings.Split(strings.TrimSpace(string(b)), "\n")}, nil
	}
}

func projectList(b []byte) ([]ContainerSummary, error) {
	var raw []struct {
		ID, Image, State, Status string
		Names                    []string
		Ports                    []struct {
			IP          string
			PrivatePort int
			PublicPort  int
			Type        string
		}
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	out := make([]ContainerSummary, 0, len(raw))
	for _, c := range raw {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		cs := ContainerSummary{ID: short(c.ID), Name: name, Image: c.Image, State: c.State, Status: c.Status, Ports: []string{}}
		for _, p := range c.Ports {
			if p.PublicPort > 0 {
				cs.Ports = append(cs.Ports, fmt.Sprintf("%d→%d/%s", p.PublicPort, p.PrivatePort, p.Type))
			}
		}
		if strings.Contains(c.Status, "(unhealthy)") {
			cs.Health = "unhealthy"
		} else if strings.Contains(c.Status, "(healthy)") {
			cs.Health = "healthy"
		}
		out = append(out, cs)
	}
	return out, nil
}

func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func projectInspect(b []byte) (ContainerSummary, error) {
	var raw struct {
		ID           string
		Name         string
		RestartCount int
		State        struct {
			Status    string
			StartedAt string
			Health    *struct{ Status string }
		}
		Config struct{ Image string }
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return ContainerSummary{}, err
	}
	cs := ContainerSummary{ID: short(raw.ID), Name: strings.TrimPrefix(raw.Name, "/"), Image: raw.Config.Image, State: raw.State.Status,
		RestartCount: raw.RestartCount, StartedAt: raw.State.StartedAt, Ports: []string{}}
	if raw.State.Health != nil {
		cs.Health = raw.State.Health.Status
	}
	return cs, nil
}

func projectStats(b []byte) (StatsSummary, error) {
	var raw struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemUsage uint64 `json:"system_cpu_usage"`
			OnlineCPUs  int    `json:"online_cpus"`
		} `json:"cpu_stats"`
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemUsage uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		MemoryStats struct {
			Usage uint64            `json:"usage"`
			Limit uint64            `json:"limit"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return StatsSummary{}, err
	}
	var st StatsSummary
	cpuDelta := float64(raw.CPUStats.CPUUsage.TotalUsage) - float64(raw.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(raw.CPUStats.SystemUsage) - float64(raw.PreCPUStats.SystemUsage)
	if sysDelta > 0 && cpuDelta >= 0 {
		n := raw.CPUStats.OnlineCPUs
		if n == 0 {
			n = 1
		}
		st.CPUPercent = cpuDelta / sysDelta * float64(n) * 100
	}
	mem := raw.MemoryStats.Usage
	if c, ok := raw.MemoryStats.Stats["inactive_file"]; ok && c < mem {
		mem -= c
	} else if c, ok := raw.MemoryStats.Stats["cache"]; ok && c < mem {
		mem -= c
	}
	st.MemoryBytes, st.MemoryLimit = mem, raw.MemoryStats.Limit
	return st, nil
}

// LogLine is one decoded container log line.
type LogLine struct {
	Time   string `json:"time"`
	Stream string `json:"stream"`
	Text   string `json:"text"`
}

// demuxLogs decodes Docker's multiplexed stream (8-byte frame headers).
func demuxLogs(b []byte) []LogLine {
	out := []LogLine{}
	for len(b) >= 8 {
		stream := "stdout"
		if b[0] == 2 {
			stream = "stderr"
		}
		n := int(binary.BigEndian.Uint32(b[4:8]))
		b = b[8:]
		if n > len(b) {
			n = len(b)
		}
		for _, l := range strings.Split(strings.TrimRight(string(b[:n]), "\n"), "\n") {
			ts, text, _ := strings.Cut(l, " ")
			out = append(out, LogLine{Time: ts, Stream: stream, Text: text})
		}
		b = b[n:]
	}
	return out
}

var _ = syscall.Getuid
