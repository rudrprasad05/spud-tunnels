package collectors

import (
	"bufio"
	"context"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/logx"
)

// Process is one row of INS-001. Command lines are absent unless the owner
// enabled them, and are redacted when present.
type Process struct {
	PID        int     `json:"pid"`
	User       string  `json:"user"`
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpuPercent"`
	MemBytes   uint64  `json:"memoryBytes"`
	Uptime     uint64  `json:"uptimeSeconds"`
	Cmdline    string  `json:"cmdline,omitempty"`
	// StartTicks identifies this process across pid reuse (ACT-006).
	StartTicks uint64 `json:"startTicks"`
}

type ProcessSnapshot struct {
	TopCPU       []Process `json:"topCpu"`
	TopMem       []Process `json:"topMemory"`
	CPUKnown     bool      `json:"cpuKnown"`
	CommandLines bool      `json:"commandLines"`
	Total        int       `json:"total"`
}

const topN = 10

type Processes struct {
	mu    sync.Mutex
	prev  map[int]uint64
	prevT time.Time
	users map[string]string
}

func (*Processes) Name() string             { return "processes" }
func (*Processes) OptIn() string            { return "processes" }
func (*Processes) Interval() time.Duration  { return 30 * time.Second }
func (*Processes) Platform() (bool, string) { return Linux() }
func (*Processes) Storage() Storage         { return Storage{SnapshotKinds: []string{"processes"}} }

type procStat struct {
	pid                    int
	comm                   string
	ticks, start, rssPages uint64
	uid                    string
}

func readProc(pid int) (procStat, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procStat{}, false
	}
	s := string(b)
	l, r := strings.Index(s, "("), strings.LastIndex(s, ")")
	if l < 0 || r < l {
		return procStat{}, false
	}
	f := strings.Fields(s[r+2:])
	if len(f) < 22 {
		return procStat{}, false
	}
	u := func(i int) uint64 { n, _ := strconv.ParseUint(f[i], 10, 64); return n }
	// f[0] is field 3 (state); utime=14 → f[11], stime=15 → f[12], starttime=22 → f[19], rss=24 → f[21]
	ps := procStat{pid: pid, comm: s[l+1 : r], ticks: u(11) + u(12), start: u(19), rssPages: u(21)}
	if st, err := os.Stat("/proc/" + strconv.Itoa(pid)); err == nil {
		ps.uid = uidOf(st)
	}
	return ps, true
}

func (p *Processes) userName(uid string) string {
	if n, ok := p.users[uid]; ok {
		return n
	}
	name := uid
	if u, err := user.LookupId(uid); err == nil {
		name = u.Username
	}
	p.users[uid] = name
	return name
}

func (p *Processes) Collect(ctx context.Context, env *Env) error {
	cfg := env.Settings.Get(ctx)
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	now := time.Now()
	cur := map[int]uint64{}
	var all []Process
	up, _ := collectUptime()
	page := uint64(os.Getpagesize())
	p.mu.Lock()
	if p.users == nil {
		p.users = map[string]string{}
	}
	prev, prevT := p.prev, p.prevT
	dt := now.Sub(prevT).Seconds()
	cpuKnown := prev != nil && dt >= 1
	for _, d := range dirs {
		pid, _ := strconv.Atoi(filepath.Base(d))
		ps, ok := readProc(pid)
		if !ok || ps.rssPages == 0 && ps.ticks == 0 {
			continue
		}
		cur[pid] = ps.ticks
		pr := Process{PID: pid, User: p.userName(ps.uid), Name: ps.comm, MemBytes: ps.rssPages * page, StartTicks: ps.start}
		if st := ps.start / 100; up > st {
			pr.Uptime = up - st
		}
		if cpuKnown {
			if old, ok := prev[pid]; ok && ps.ticks >= old {
				pr.CPUPercent = float64(ps.ticks-old) / 100 / dt * 100
			}
		}
		if cfg.CommandLines {
			if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline"); err == nil {
				c := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
				if len(c) > 300 {
					c = c[:300]
				}
				pr.Cmdline = logx.Redact(c)
			}
		}
		all = append(all, pr)
	}
	p.prev, p.prevT = cur, now
	p.mu.Unlock()
	snap := ProcessSnapshot{CPUKnown: cpuKnown, CommandLines: cfg.CommandLines, Total: len(all), TopCPU: []Process{}, TopMem: []Process{}}
	sort.Slice(all, func(i, j int) bool { return all[i].MemBytes > all[j].MemBytes })
	snap.TopMem = append(snap.TopMem, all[:min(topN, len(all))]...)
	if cpuKnown {
		sort.Slice(all, func(i, j int) bool { return all[i].CPUPercent > all[j].CPUPercent })
		snap.TopCPU = append(snap.TopCPU, all[:min(topN, len(all))]...)
	}
	return SaveSnapshot(ctx, env.DB, env.Now().Unix(), "processes", snap)
}

// keep bufio imported for platform files
var _ = bufio.NewReader
