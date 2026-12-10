package collectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Unit is SVC-001: a watched or failed systemd unit.
type Unit struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Watched     bool   `json:"watched"`
	Failed      bool   `json:"failed"`
	Restarts    *int   `json:"restarts,omitempty"`
	Result      string `json:"result,omitempty"`
	ActiveSince string `json:"activeSince,omitempty"`
	Restartable bool   `json:"restartable"` // on the allowlist (set by the API layer)
}

// Timer is SVC-005: last trigger, last result, next run.
type Timer struct {
	Name       string `json:"name"`
	Activates  string `json:"activates"`
	NextUnix   int64  `json:"next,omitempty"`
	LastUnix   int64  `json:"last,omitempty"`
	LastResult string `json:"lastResult,omitempty"`
}

type UnitsSnapshot struct {
	Units  []Unit  `json:"units"`
	Timers []Timer `json:"timers"`
}

type Services struct{}

func (Services) Name() string            { return "services" }
func (Services) OptIn() string           { return "services" }
func (Services) Interval() time.Duration { return 30 * time.Second }
func (Services) Storage() Storage        { return Storage{SnapshotKinds: []string{"units"}} }
func (Services) Platform() (bool, string) {
	if ok, why := Linux(); !ok {
		return false, why
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false, "This host does not run systemd"
	}
	return true, ""
}

func systemctl(ctx context.Context, args ...string) ([]byte, error) {
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(c, "systemctl", append([]string{"--no-pager", "--no-legend", "--plain"}, args...)...).Output()
}

func (Services) Collect(ctx context.Context, env *Env) error {
	rows, err := env.DB.QueryContext(ctx, `SELECT unit FROM watch_units ORDER BY unit`)
	if err != nil {
		return err
	}
	watch := map[string]bool{}
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			watch[u] = true
		}
	}
	rows.Close()
	out, err := systemctl(ctx, "list-units", "--type=service", "--all")
	if err != nil {
		return errors.New("systemctl list-units failed")
	}
	byName := map[string]*Unit{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(strings.TrimLeft(line, "●* "))
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		u := &Unit{Name: f[0], Load: f[1], Active: f[2], Sub: f[3], Watched: watch[f[0]], Failed: f[2] == "failed"}
		if len(f) > 4 {
			u.Description = strings.Join(f[4:], " ")
		}
		if u.Watched || u.Failed {
			byName[u.Name] = u
		}
	}
	// Watched units that systemd does not list at all are still reported.
	for w := range watch {
		if _, ok := byName[w]; !ok {
			byName[w] = &Unit{Name: w, Load: "not-found", Active: "inactive", Sub: "dead", Watched: true}
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) > 0 {
		args := []string{"show", "--property=Id,NRestarts,Result,ActiveEnterTimestamp"}
		args = append(args, names...)
		if b, err := exec.CommandContext(ctx, "systemctl", args...).Output(); err == nil {
			for _, block := range strings.Split(string(b), "\n\n") {
				kv := map[string]string{}
				for _, l := range strings.Split(block, "\n") {
					if k, v, ok := strings.Cut(l, "="); ok {
						kv[k] = v
					}
				}
				if u := byName[kv["Id"]]; u != nil {
					if n, err := strconv.Atoi(kv["NRestarts"]); err == nil {
						u.Restarts = &n
					}
					u.Result, u.ActiveSince = kv["Result"], kv["ActiveEnterTimestamp"]
				}
			}
		}
	}
	snap := UnitsSnapshot{Units: []Unit{}, Timers: collectTimers(ctx)}
	for _, n := range names {
		snap.Units = append(snap.Units, *byName[n])
	}
	return SaveSnapshot(ctx, env.DB, env.Now().Unix(), "units", snap)
}

func collectTimers(ctx context.Context) []Timer {
	out := []Timer{}
	b, err := exec.CommandContext(ctx, "systemctl", "list-timers", "--all", "--output=json", "--no-pager").Output()
	if err != nil {
		return out
	}
	var raw []struct {
		Next      int64  `json:"next"`
		Last      int64  `json:"last"`
		Unit      string `json:"unit"`
		Activates string `json:"activates"`
	}
	if json.NewDecoder(bytes.NewReader(b)).Decode(&raw) != nil {
		return out
	}
	for i, r := range raw {
		t := Timer{Name: r.Unit, Activates: r.Activates, NextUnix: r.Next / 1_000_000, LastUnix: r.Last / 1_000_000}
		if i < 40 && r.Activates != "" {
			if o, err := exec.CommandContext(ctx, "systemctl", "show", "--property=Result", "--value", "--", r.Activates).Output(); err == nil {
				t.LastResult = strings.TrimSpace(string(o))
			}
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
