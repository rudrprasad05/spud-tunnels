package collectors

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Throughput records network and disk I/O *rates* (INS-005). Cumulative
// counters alone are not enough, so the first sample only primes the baseline.
type Throughput struct {
	mu   sync.Mutex
	prev map[string][2]uint64
	at   time.Time
}

func (*Throughput) Name() string             { return "throughput" }
func (*Throughput) OptIn() string            { return "metrics" }
func (*Throughput) Interval() time.Duration  { return 30 * time.Second }
func (*Throughput) Platform() (bool, string) { return Linux() }
func (*Throughput) Storage() Storage {
	return Storage{SeriesPrefixes: []string{"net.", "diskio."}}
}

var skipIface = regexp.MustCompile(`^(lo|veth|docker|br-|virbr|cni|flannel)`)

func readNetDev() map[string][2]uint64 {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string][2]uint64{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		name, rest, ok := strings.Cut(s.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if len(f) < 9 || skipIface.MatchString(name) {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		out["net:"+name] = [2]uint64{rx, tx}
	}
	return out
}

var physDisk = regexp.MustCompile(`^(sd[a-z]+|vd[a-z]+|hd[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|xvd[a-z]+)$`)

// readDiskStats returns sectors read/written (512-byte units) per whole disk.
func readDiskStats() map[string][2]uint64 {
	f, err := os.Open("/proc/diskstats")
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string][2]uint64{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		fl := strings.Fields(s.Text())
		if len(fl) < 10 || !physDisk.MatchString(fl[2]) {
			continue
		}
		if _, err := os.Stat(filepath.Join("/sys/block", fl[2])); err != nil {
			continue // a partition, not a physical disk
		}
		rd, _ := strconv.ParseUint(fl[5], 10, 64)
		wr, _ := strconv.ParseUint(fl[9], 10, 64)
		out["disk:"+fl[2]] = [2]uint64{rd * 512, wr * 512}
	}
	return out
}

func (t *Throughput) Collect(ctx context.Context, env *Env) error {
	cur := readNetDev()
	for k, v := range readDiskStats() {
		cur[k] = v
	}
	now := env.Now()
	t.mu.Lock()
	prev, at := t.prev, t.at
	t.prev, t.at = cur, now
	t.mu.Unlock()
	if prev == nil || now.Sub(at) < time.Second {
		return nil // baseline only; never invent a zero rate
	}
	dt := now.Sub(at).Seconds()
	var pts []Point
	for k, v := range cur {
		p, ok := prev[k]
		if !ok || v[0] < p[0] || v[1] < p[1] { // counter reset
			continue
		}
		a, b := float64(v[0]-p[0])/dt, float64(v[1]-p[1])/dt
		kind, name, _ := strings.Cut(k, ":")
		if kind == "net" {
			pts = append(pts, Point{SeriesNetRx, name, a}, Point{SeriesNetTx, name, b})
		} else {
			pts = append(pts, Point{SeriesDiskRead, name, a}, Point{SeriesDiskWrite, name, b})
		}
	}
	return AddSeries(ctx, env.DB, now.Unix(), pts)
}
