package helper

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DiskHealth is one physical disk's health (INS-002).
type DiskHealth struct {
	Device       string   `json:"device"`
	Model        string   `json:"model,omitempty"`
	Supported    bool     `json:"supported"`
	Reason       string   `json:"reason,omitempty"`
	Passed       *bool    `json:"passed,omitempty"`
	TempC        *float64 `json:"temperatureCelsius,omitempty"`
	PowerOnHours *int64   `json:"powerOnHours,omitempty"`
	Reallocated  *int64   `json:"reallocatedSectors,omitempty"`
	Pending      *int64   `json:"pendingSectors,omitempty"`
	Uncorrect    *int64   `json:"uncorrectableSectors,omitempty"`
	PercentUsed  *int64   `json:"percentageUsed,omitempty"`
	MediaErrors  *int64   `json:"mediaErrors,omitempty"`
}

// physicalDisks enumerates whole disks from /sys/block (never from the caller).
func physicalDisks() []string {
	ents, _ := os.ReadDir("/sys/block")
	var out []string
	for _, e := range ents {
		n := e.Name()
		if regexp.MustCompile(`^(loop|ram|dm-|zram|sr|md|nbd)`).MatchString(n) {
			continue
		}
		if _, err := os.Stat(filepath.Join("/sys/block", n, "device")); err != nil {
			continue
		}
		out = append(out, "/dev/"+n)
	}
	return out
}

func (s *Server) diskHealth(ctx context.Context, p DiskParams) ([]DiskHealth, error) {
	disks := physicalDisks()
	if p.Device != "" {
		if !diskRe.MatchString(p.Device) {
			return nil, fmt.Errorf("%w: not a disk device", ErrRefused)
		}
		found := false
		for _, d := range disks {
			found = found || d == p.Device
		}
		if !found {
			return nil, fmt.Errorf("%w: not a physical disk on this host", ErrRefused)
		}
		disks = []string{p.Device}
	}
	out := []DiskHealth{}
	for _, d := range disks {
		out = append(out, s.smart(ctx, d))
	}
	return out, nil
}

func (s *Server) smart(ctx context.Context, dev string) DiskHealth {
	h := DiskHealth{Device: dev}
	b, err := s.Exec(ctx, "smartctl", "-j", "-a", dev)
	if len(b) == 0 {
		h.Reason = "smartctl is not installed or returned nothing"
		if err != nil {
			h.Reason = "smartctl failed: " + err.Error()
		}
		return h
	}
	var j struct {
		ModelName   string `json:"model_name"`
		SmartStatus *struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Temperature *struct {
			Current float64 `json:"current"`
		} `json:"temperature"`
		PowerOnTime *struct {
			Hours int64 `json:"hours"`
		} `json:"power_on_time"`
		ATA *struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		NVMe *struct {
			PercentageUsed int64 `json:"percentage_used"`
			MediaErrors    int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
		Smartctl struct {
			Messages []struct {
				String string `json:"string"`
			} `json:"messages"`
		} `json:"smartctl"`
	}
	if json.Unmarshal(b, &j) != nil {
		h.Reason = "unreadable smartctl output"
		return h
	}
	if j.SmartStatus == nil {
		h.Reason = "no SMART data available"
		if len(j.Smartctl.Messages) > 0 {
			h.Reason = j.Smartctl.Messages[0].String
		}
		return h
	}
	h.Supported, h.Model = true, j.ModelName
	ok := j.SmartStatus.Passed
	h.Passed = &ok
	if j.Temperature != nil {
		t := j.Temperature.Current
		h.TempC = &t
	}
	if j.PowerOnTime != nil {
		v := j.PowerOnTime.Hours
		h.PowerOnHours = &v
	}
	if j.ATA != nil {
		for _, a := range j.ATA.Table {
			v := a.Raw.Value
			switch a.ID {
			case 5:
				h.Reallocated = &v
			case 197:
				h.Pending = &v
			case 198:
				h.Uncorrect = &v
			}
		}
	}
	if j.NVMe != nil {
		pu, me := j.NVMe.PercentageUsed, j.NVMe.MediaErrors
		h.PercentUsed, h.MediaErrors = &pu, &me
	}
	return h
}

// readAuth returns raw authentication log lines for the agent to parse and
// redact. Only this fixed set of programs and files is read.
func (s *Server) readAuth(ctx context.Context, p AuthParams) (map[string]any, error) {
	limit := p.Limit
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	since := p.Since
	if since <= 0 {
		since = 0
	}
	b, err := s.Exec(ctx, "journalctl", "--no-pager", "-o", "short-unix", "-t", "sshd", "-t", "sshd-session", "-t", "sudo", "-t", "login", "-t", "su",
		"--since", "@"+strconv.FormatInt(since, 10), "-n", strconv.Itoa(limit))
	lines := splitLines(string(b))
	if err != nil || len(lines) == 0 {
		for _, f := range []string{"/var/log/auth.log", "/var/log/secure"} {
			if data, e := os.ReadFile(f); e == nil {
				lines = tailLines(splitLines(string(data)), limit)
				break
			}
		}
	}
	return map[string]any{"lines": lines}, nil
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "-- ") {
			out = append(out, l)
		}
	}
	return out
}

func tailLines(l []string, n int) []string {
	if len(l) > n {
		return l[len(l)-n:]
	}
	return l
}

// SocketOwner maps a socket inode to the owning process.
type SocketOwner struct {
	Inode uint64 `json:"inode"`
	PID   int    `json:"pid"`
	Name  string `json:"name"`
}

// readSockets resolves socket inodes to process names across all users.
func (s *Server) readSockets() ([]SocketOwner, error) {
	var out []SocketOwner
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		pid, _ := strconv.Atoi(filepath.Base(d))
		fds, err := os.ReadDir(filepath.Join(d, "fd"))
		if err != nil {
			continue
		}
		comm, _ := os.ReadFile(filepath.Join(d, "comm"))
		name := strings.TrimSpace(string(comm))
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(d, "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]"), 10, 64)
			out = append(out, SocketOwner{Inode: n, PID: pid, Name: name})
		}
	}
	return out, nil
}
