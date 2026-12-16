package collectors

import (
	"context"
	"fmt"
	"runtime"
	"time"
)

const (
	SeriesCPU       = "cpu.usage"
	SeriesCPUFreq   = "cpu.freq"
	SeriesMemUsage  = "mem.usage"
	SeriesMemUsed   = "mem.used"
	SeriesMemAvail  = "mem.available"
	SeriesSwapUsed  = "mem.swap_used"
	SeriesDiskUsage = "disk.usage"
	SeriesDiskUsed  = "disk.used"
	SeriesDiskAvail = "disk.available"
	SeriesDiskTotal = "disk.total"
	SeriesTemp      = "temp"
	SeriesFan       = "fan"
	SeriesLoad1     = "load.1"
	SeriesLoad5     = "load.5"
	SeriesLoad15    = "load.15"
	SeriesPSI       = "psi" // psi.<resource>.<kind>
	SeriesNetRx     = "net.rx_rate"
	SeriesNetTx     = "net.tx_rate"
	SeriesDiskRead  = "diskio.read_rate"
	SeriesDiskWrite = "diskio.write_rate"
	SeriesBattery   = "battery.charge"
)

// SystemMetrics is MET-001/002 plus INS-004. Raw samples go to the series
// table; the latest full reading is kept as a snapshot for the live view.
type SystemMetrics struct{}

func (SystemMetrics) Name() string            { return "metrics" }
func (SystemMetrics) OptIn() string           { return "metrics" }
func (SystemMetrics) Interval() time.Duration { return 30 * time.Second }
func (SystemMetrics) Platform() (bool, string) {
	if runtime.GOOS == "darwin" {
		return true, ""
	}
	return Linux()
}
func (SystemMetrics) Storage() Storage {
	return Storage{SeriesPrefixes: []string{"cpu.", "mem.", "disk.", "temp", "fan", "load.", "psi"}, SnapshotKinds: []string{"telemetry"}}
}

func (SystemMetrics) Collect(ctx context.Context, env *Env) error {
	t, err := CollectTelemetry(env.Version)
	if err != nil {
		return err
	}
	now := env.Now().Unix()
	pts := []Point{}
	if t.CPU.UsagePercent != nil {
		pts = append(pts, Point{Name: SeriesCPU, Value: *t.CPU.UsagePercent})
	}
	if t.CPU.CurrentFrequencyMHz != nil {
		pts = append(pts, Point{Name: SeriesCPUFreq, Value: *t.CPU.CurrentFrequencyMHz})
	}
	if t.Memory.TotalBytes > 0 {
		pts = append(pts, Point{Name: SeriesMemUsage, Value: t.Memory.UsagePercent}, Point{Name: SeriesMemUsed, Value: float64(t.Memory.UsedBytes)}, Point{Name: SeriesMemAvail, Value: float64(t.Memory.AvailableBytes)})
		if t.Memory.SwapTotalBytes > 0 {
			pts = append(pts, Point{Name: SeriesSwapUsed, Value: float64(t.Memory.SwapUsedBytes)})
		}
	}
	for _, v := range t.Storage {
		pts = append(pts, Point{SeriesDiskUsage, v.MountPoint, v.UsagePercent}, Point{SeriesDiskUsed, v.MountPoint, float64(v.UsedBytes)},
			Point{SeriesDiskAvail, v.MountPoint, float64(v.AvailableBytes)}, Point{SeriesDiskTotal, v.MountPoint, float64(v.TotalBytes)})
	}
	for _, s := range t.Temperatures {
		pts = append(pts, Point{SeriesTemp, s.Name, s.ValueCelsius})
	}
	for _, f := range t.Fans {
		pts = append(pts, Point{SeriesFan, f.Name, f.RPM})
	}
	if t.Load != nil {
		pts = append(pts, Point{Name: SeriesLoad1, Value: t.Load.One}, Point{Name: SeriesLoad5, Value: t.Load.Five}, Point{Name: SeriesLoad15, Value: t.Load.Fifteen})
	}
	for _, p := range t.Pressure {
		pts = append(pts, Point{Name: fmt.Sprintf("%s.%s.%s", SeriesPSI, p.Resource, p.Kind), Value: p.Avg10})
	}
	if err := AddSeries(ctx, env.DB, now, pts); err != nil {
		return err
	}
	return SaveSnapshot(ctx, env.DB, now, "telemetry", t)
}
