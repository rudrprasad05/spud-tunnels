package collectors

// macOS metrics (MET-002), read with the system's own tools so the binaries
// still cross-compile without cgo. Parsers are separate from execution so
// they are tested on any platform.

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func darwinRun(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func sysctl(name string) string { return darwinRun("/usr/sbin/sysctl", "-n", name) }

func collectDarwin(t *Telemetry) {
	t.OS, t.OSVersion = darwinRelease()
	t.Kernel = kernelVersion()
	t.CPU = CpuMetrics{Architecture: runtime.GOARCH, LogicalCores: runtime.NumCPU()}
	if m := sysctl("machdep.cpu.brand_string"); m != "" {
		t.CPU.Model = &m
	}
	if n, err := strconv.Atoi(sysctl("hw.physicalcpu")); err == nil {
		t.CPU.PhysicalCores = &n
	}
	// The first sample of top covers the time since boot; the second is current.
	t.CPU.UsagePercent = parseTopCPU(darwinRun("/usr/bin/top", "-l", "2", "-n", "0", "-s", "1"))
	total, _ := strconv.ParseUint(sysctl("hw.memsize"), 10, 64)
	t.Memory = parseVMStat(darwinRun("/usr/bin/vm_stat"), total)
	t.Memory.SwapTotalBytes, t.Memory.SwapUsedBytes = parseSwapUsage(sysctl("vm.swapusage"))
	t.Storage = parseDF(darwinRun("/bin/df", "-kPl"))
	t.Network, t.LANIPs = collectNetwork()
	t.UptimeSeconds, t.BootTime = darwinUptime()
	t.Load = parseLoadAvg(sysctl("vm.loadavg"))
}

func darwinRelease() (string, string) {
	v := darwinRun("/usr/bin/sw_vers", "-productVersion")
	return strings.TrimSpace("macOS " + v), v
}

func darwinUptime() (uint64, *time.Time) {
	boot, ok := parseBootTime(sysctl("kern.boottime"))
	if !ok {
		return 0, nil
	}
	return uint64(max(0, time.Since(boot).Seconds())), &boot
}

// parseBootTime reads "{ sec = 1700000000, usec = 0 } Tue Nov 14 ...".
func parseBootTime(s string) (time.Time, bool) {
	_, rest, ok := strings.Cut(s, "sec = ")
	if !ok {
		return time.Time{}, false
	}
	num, _, _ := strings.Cut(rest, ",")
	sec, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(sec, 0).UTC(), true
}

// parseTopCPU returns user+sys from the last "CPU usage:" line.
func parseTopCPU(s string) *float64 {
	var out *float64
	for _, line := range strings.Split(s, "\n") {
		rest, ok := strings.CutPrefix(line, "CPU usage:")
		if !ok {
			continue
		}
		var busy float64
		n := 0
		for _, part := range strings.Split(rest, ",") {
			f := strings.Fields(part)
			if len(f) == 2 && (f[1] == "user" || f[1] == "sys") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(f[0], "%"), 64); err == nil {
					busy += v
					n++
				}
			}
		}
		if n == 2 {
			out = &busy
		}
	}
	return out
}

// parseVMStat counts app (anonymous minus purgeable), wired and compressed
// pages as used, which matches Activity Monitor's "Memory Used".
func parseVMStat(s string, total uint64) MemoryMetrics {
	var pageSize uint64
	pages := map[string]uint64{}
	for _, line := range strings.Split(s, "\n") {
		if _, rest, ok := strings.Cut(line, "page size of "); ok {
			num, _, _ := strings.Cut(rest, " ")
			pageSize, _ = strconv.ParseUint(num, 10, 64)
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), "."), 10, 64)
		if err == nil {
			pages[k] = n
		}
	}
	if total == 0 || pageSize == 0 {
		return MemoryMetrics{}
	}
	anon, purgeable := pages["Anonymous pages"], pages["Pages purgeable"]
	used := (anon - min(anon, purgeable) + pages["Pages wired down"] + pages["Pages occupied by compressor"]) * pageSize
	used = min(used, total)
	return MemoryMetrics{TotalBytes: total, UsedBytes: used, AvailableBytes: total - used, UsagePercent: float64(used) / float64(total) * 100}
}

// parseSwapUsage reads "total = 2048.00M  used = 1024.00M  free = ...".
func parseSwapUsage(s string) (total, used uint64) {
	f := strings.Fields(s)
	for i := 0; i+2 < len(f); i++ {
		n, err := strconv.ParseFloat(strings.TrimSuffix(f[i+2], "M"), 64)
		if err != nil || f[i+1] != "=" {
			continue
		}
		switch f[i] {
		case "total":
			total = uint64(n * (1 << 20))
		case "used":
			used = uint64(n * (1 << 20))
		}
	}
	return total, used
}

// parseLoadAvg reads "{ 1.50 1.20 1.00 }".
func parseLoadAvg(s string) *LoadAverage {
	f := strings.Fields(strings.Trim(s, "{} "))
	if len(f) != 3 {
		return nil
	}
	var v [3]float64
	for i := range v {
		n, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return nil
		}
		v[i] = n
	}
	return &LoadAverage{One: v[0], Five: v[1], Fifteen: v[2]}
}

// parseDF reads `df -kP`. It reports the root volume and volumes under
// /Volumes. On APFS the system and data volumes share one container, so root
// usage is taken as size minus available.
func parseDF(s string) []StorageVolume {
	var out []StorageVolume
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || !strings.HasPrefix(f[0], "/dev/") {
			continue
		}
		mount := strings.Join(f[5:], " ")
		if mount != "/" && !strings.HasPrefix(mount, "/Volumes/") {
			continue
		}
		total, e1 := strconv.ParseUint(f[1], 10, 64)
		avail, e2 := strconv.ParseUint(f[3], 10, 64)
		if e1 != nil || e2 != nil || total == 0 || avail > total {
			continue
		}
		dev := f[0]
		used := total - avail
		out = append(out, StorageVolume{Device: &dev, MountPoint: mount, TotalBytes: total * 1024, UsedBytes: used * 1024,
			AvailableBytes: avail * 1024, UsagePercent: float64(used) / float64(total) * 100})
	}
	return out
}
