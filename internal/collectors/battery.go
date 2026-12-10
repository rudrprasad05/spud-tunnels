package collectors

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// BatteryInfo is INS-007. Devices without a battery report unsupported.
type BatteryInfo struct {
	Present       bool     `json:"present"`
	ChargePercent *float64 `json:"chargePercent,omitempty"`
	Status        string   `json:"status,omitempty"`
	HealthPercent *float64 `json:"healthPercent,omitempty"` // full / design capacity
	CycleCount    *int64   `json:"cycleCount,omitempty"`
}

type Battery struct{}

func (Battery) Name() string            { return "battery" }
func (Battery) OptIn() string           { return "metrics" }
func (Battery) Interval() time.Duration { return time.Minute }
func (Battery) Storage() Storage {
	return Storage{SeriesPrefixes: []string{"battery."}, SnapshotKinds: []string{"battery"}}
}

func batteryPath() string {
	m, _ := filepath.Glob("/sys/class/power_supply/BAT*")
	if len(m) > 0 {
		return m[0]
	}
	return ""
}

func (Battery) Platform() (bool, string) {
	if ok, why := Linux(); !ok {
		return false, why
	}
	if batteryPath() == "" {
		return false, "This device has no battery"
	}
	return true, ""
}

func readInt(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

func (Battery) Collect(ctx context.Context, env *Env) error {
	p := batteryPath()
	if p == "" {
		return errors.New("battery disappeared")
	}
	info := BatteryInfo{Present: true}
	if c, ok := readInt(filepath.Join(p, "capacity")); ok {
		v := float64(c)
		info.ChargePercent = &v
	}
	if b, err := os.ReadFile(filepath.Join(p, "status")); err == nil {
		info.Status = strings.TrimSpace(string(b))
	}
	full, ok1 := readInt(filepath.Join(p, "energy_full"))
	design, ok2 := readInt(filepath.Join(p, "energy_full_design"))
	if !ok1 || !ok2 {
		full, ok1 = readInt(filepath.Join(p, "charge_full"))
		design, ok2 = readInt(filepath.Join(p, "charge_full_design"))
	}
	if ok1 && ok2 && design > 0 {
		v := float64(full) / float64(design) * 100
		info.HealthPercent = &v
	}
	if c, ok := readInt(filepath.Join(p, "cycle_count")); ok && c > 0 {
		info.CycleCount = &c
	}
	now := env.Now().Unix()
	if info.ChargePercent != nil {
		_ = AddSeries(ctx, env.DB, now, []Point{{Name: SeriesBattery, Value: *info.ChargePercent}})
	}
	return SaveSnapshot(ctx, env.DB, now, "battery", info)
}
