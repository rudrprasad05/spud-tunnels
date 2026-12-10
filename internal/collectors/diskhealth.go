package collectors

import (
	"context"
	"errors"
	"time"

	"github.com/spud/spudshell/internal/helper"
)

// DiskHealth reads SMART / NVMe health through the helper (INS-002).
type DiskHealth struct{}

func (DiskHealth) Name() string             { return "disk_health" }
func (DiskHealth) OptIn() string            { return "disk_health" }
func (DiskHealth) Interval() time.Duration  { return 30 * time.Minute }
func (DiskHealth) Platform() (bool, string) { return Linux() }
func (DiskHealth) Storage() Storage {
	return Storage{SeriesPrefixes: []string{"disk.temp"}, SnapshotKinds: []string{"disk_health"}}
}

func (DiskHealth) Collect(ctx context.Context, env *Env) error {
	if env.Helper == nil || !env.Helper.Available() {
		return errors.New("the privileged helper is not running; disk health is read through it")
	}
	var disks []helper.DiskHealth
	if err := env.Helper.Call(ctx, helper.OpDiskHealth, helper.DiskParams{}, &disks); err != nil {
		return err
	}
	now := env.Now().Unix()
	var pts []Point
	for _, d := range disks {
		if d.TempC != nil {
			pts = append(pts, Point{"disk.temp", d.Device, *d.TempC})
		}
	}
	if err := AddSeries(ctx, env.DB, now, pts); err != nil {
		return err
	}
	if disks == nil {
		disks = []helper.DiskHealth{}
	}
	return SaveSnapshot(ctx, env.DB, now, "disk_health", disks)
}
