package collectors

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
	"time"
)

type CpuMetrics struct {
	Model               *string   `json:"model"`
	Architecture        string    `json:"architecture"`
	PhysicalCores       *int      `json:"physicalCores"`
	LogicalCores        int       `json:"logicalCores"`
	UsagePercent        *float64  `json:"usagePercent"`
	CurrentFrequencyMHz *float64  `json:"currentFrequencyMHz"`
	MinFrequencyMHz     *float64  `json:"minFrequencyMHz"`
	MaxFrequencyMHz     *float64  `json:"maxFrequencyMHz"`
	PerCoreUsagePercent []float64 `json:"perCoreUsagePercent,omitempty"`
}
type MemoryMetrics struct {
	TotalBytes     uint64  `json:"totalBytes"`
	UsedBytes      uint64  `json:"usedBytes"`
	AvailableBytes uint64  `json:"availableBytes"`
	UsagePercent   float64 `json:"usagePercent"`
	SwapTotalBytes uint64  `json:"swapTotalBytes,omitempty"`
	SwapUsedBytes  uint64  `json:"swapUsedBytes,omitempty"`
}
type StorageVolume struct {
	Device         *string `json:"device"`
	MountPoint     string  `json:"mountPoint"`
	Filesystem     *string `json:"filesystem"`
	TotalBytes     uint64  `json:"totalBytes"`
	UsedBytes      uint64  `json:"usedBytes"`
	AvailableBytes uint64  `json:"availableBytes"`
	UsagePercent   float64 `json:"usagePercent"`
}
type TemperatureSensor struct {
	Name         string  `json:"name"`
	ValueCelsius float64 `json:"valueCelsius"`
}
type FanSensor struct {
	Name string  `json:"name"`
	RPM  float64 `json:"rpm"`
}
type NetworkInterface struct {
	Name             string   `json:"name"`
	State            string   `json:"state"`
	MAC              string   `json:"mac,omitempty"`
	Addresses        []string `json:"addresses"`
	ReceivedBytes    uint64   `json:"receivedBytes"`
	TransmittedBytes uint64   `json:"transmittedBytes"`
}
type Telemetry struct {
	CollectedAt   time.Time           `json:"collectedAt"`
	CPU           CpuMetrics          `json:"cpu"`
	Memory        MemoryMetrics       `json:"memory"`
	Storage       []StorageVolume     `json:"storage"`
	Temperatures  []TemperatureSensor `json:"temperatures,omitempty"`
	Fans          []FanSensor         `json:"fans,omitempty"`
	UptimeSeconds uint64              `json:"uptimeSeconds"`
	BootTime      *time.Time          `json:"bootTime,omitempty"`
	Hostname      string              `json:"hostname"`
	OS            string              `json:"os"`
	OSVersion     string              `json:"osVersion"`
	Kernel        string              `json:"kernel"`
	Architecture  string              `json:"architecture"`
	AgentVersion  string              `json:"agentVersion"`
	LANIPs        []string            `json:"lanIps"`
	Network       []NetworkInterface  `json:"network"`
	Load          *LoadAverage        `json:"load,omitempty"`
	Pressure      []PressureReading   `json:"pressure,omitempty"`
}

func CollectTelemetry(agentVersion string) (Telemetry, error) {
	t := Telemetry{CollectedAt: time.Now().UTC(), AgentVersion: agentVersion, Architecture: runtime.GOARCH}
	t.Hostname, _ = os.Hostname()
	if runtime.GOOS == "darwin" {
		collectDarwin(&t)
		return t, nil
	}
	t.OS, t.OSVersion = osRelease()
	t.Kernel = kernelVersion()
	t.CPU = collectCPU()
	t.Memory = collectMemory()
	t.Storage = collectStorage()
	t.Temperatures, t.Fans = collectSensors()
	t.Network, t.LANIPs = collectNetwork()
	t.UptimeSeconds, t.BootTime = collectUptime()
	t.Load = collectLoad()
	t.Pressure = collectPSI()
	return t, nil
}

func collectCPU() CpuMetrics {
	c := CpuMetrics{Architecture: runtime.GOARCH, LogicalCores: runtime.NumCPU()}
	var model string
	var physical = map[string]bool{}
	f, err := os.Open("/proc/cpuinfo")
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		processor, physicalID, coreID := "", "", ""
		for scanner.Scan() {
			line := scanner.Text()
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				if strings.TrimSpace(line) == "" {
					processor, physicalID, coreID = "", "", ""
				}
				continue
			}
			key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			switch key {
			case "model name", "Hardware":
				if model == "" {
					model = value
				}
			case "processor":
				processor = value
			case "physical id":
				physicalID = value
			case "core id":
				coreID = value
			}
			if processor != "" && physicalID != "" && coreID != "" {
				physical[physicalID+":"+coreID] = true
			}
		}
	}
	if model != "" {
		t := model
		c.Model = &t
	}
	if len(physical) > 0 {
		n := len(physical)
		c.PhysicalCores = &n
	}
	c.UsagePercent = cpuUsage()
	c.CurrentFrequencyMHz, c.MinFrequencyMHz, c.MaxFrequencyMHz = cpuFrequency()
	return c
}

func cpuFrequency() (*float64, *float64, *float64) {
	var current, minimum, maximum []float64
	for _, path := range mustGlob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq") {
		if value, ok := readFrequency(path); ok {
			current = append(current, value)
		}
	}
	for _, path := range mustGlob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/cpuinfo_min_freq") {
		if value, ok := readFrequency(path); ok {
			minimum = append(minimum, value)
		}
	}
	for _, path := range mustGlob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/cpuinfo_max_freq") {
		if value, ok := readFrequency(path); ok {
			maximum = append(maximum, value)
		}
	}
	if len(current) == 0 {
		current = readProcCPUFrequency()
	}
	return average(current), minimumValue(minimum), maximumValue(maximum)
}

func readFrequency(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	// sysfs cpufreq values are kHz; /proc/cpuinfo values are MHz and are
	// handled separately below.
	return value / 1000, true
}

func readProcCPUFrequency() []float64 {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var values []float64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		parts := strings.SplitN(scanner.Text(), ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) != "cpu MHz" {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err == nil && value > 0 {
			values = append(values, value)
		}
	}
	return values
}

func average(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var total float64
	for _, value := range values {
		total += value
	}
	average := total / float64(len(values))
	return &average
}

func minimumValue(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	value := values[0]
	for _, candidate := range values[1:] {
		if candidate < value {
			value = candidate
		}
	}
	return &value
}

func maximumValue(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	value := values[0]
	for _, candidate := range values[1:] {
		if candidate > value {
			value = candidate
		}
	}
	return &value
}
func cpuUsage() *float64 {
	read := func() (uint64, uint64, bool) {
		f, err := os.Open("/proc/stat")
		if err != nil {
			return 0, 0, false
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		if !scanner.Scan() {
			return 0, 0, false
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			return 0, 0, false
		}
		var total, idle uint64
		for _, v := range fields[1:] {
			n, e := strconv.ParseUint(v, 10, 64)
			if e == nil {
				total += n
			}
		}
		idle, _ = strconv.ParseUint(fields[4], 10, 64)
		return total, idle, true
	}
	t1, i1, ok := read()
	if !ok {
		return nil
	}
	time.Sleep(100 * time.Millisecond)
	t2, i2, ok := read()
	if !ok || t2 <= t1 {
		return nil
	}
	busy := float64((t2-t1)-(i2-i1)) / float64(t2-t1) * 100
	return &busy
}
func collectMemory() MemoryMetrics {
	m := MemoryMetrics{}
	values := map[string]uint64{}
	f, err := os.Open("/proc/meminfo")
	if err == nil {
		defer f.Close()
		s := bufio.NewScanner(f)
		for s.Scan() {
			p := strings.Fields(s.Text())
			if len(p) >= 2 {
				n, _ := strconv.ParseUint(p[1], 10, 64)
				values[strings.TrimSuffix(p[0], ":")] = n * 1024
			}
		}
	}
	m.TotalBytes = values["MemTotal"]
	m.AvailableBytes = values["MemAvailable"]
	if m.TotalBytes > m.AvailableBytes {
		m.UsedBytes = m.TotalBytes - m.AvailableBytes
	}
	if m.TotalBytes > 0 {
		m.UsagePercent = float64(m.UsedBytes) / float64(m.TotalBytes) * 100
	}
	m.SwapTotalBytes = values["SwapTotal"]
	if m.SwapTotalBytes > values["SwapFree"] {
		m.SwapUsedBytes = m.SwapTotalBytes - values["SwapFree"]
	}
	return m
}
func collectStorage() []StorageVolume {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []StorageVolume
	seen := map[string]bool{}
	seenDev := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		p := strings.Fields(s.Text())
		if len(p) < 3 || seen[p[1]] || pseudoFS(p[2]) {
			continue
		}
		// Subvolumes and bind mounts share one filesystem; list it once, like df.
		if strings.HasPrefix(p[0], "/dev/") && seenDev[p[0]] {
			continue
		}
		seenDev[p[0]] = true
		var stat syscall.Statfs_t
		if syscall.Statfs(p[1], &stat) != nil || stat.Blocks == 0 {
			continue
		}
		seen[p[1]] = true
		total := stat.Blocks * uint64(stat.Bsize)
		avail := stat.Bavail * uint64(stat.Bsize)
		used := total - stat.Bfree*uint64(stat.Bsize)
		percent := float64(used) / float64(total) * 100
		dev := p[0]
		fs := p[2]
		out = append(out, StorageVolume{Device: &dev, MountPoint: p[1], Filesystem: &fs, TotalBytes: total, UsedBytes: used, AvailableBytes: avail, UsagePercent: percent})
	}
	return out
}
func pseudoFS(fs string) bool {
	switch fs {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "cgroup", "cgroup2", "overlay", "squashfs", "pstore", "debugfs", "securityfs", "tracefs", "configfs", "fusectl":
		return true
	}
	return false
}
func collectSensors() ([]TemperatureSensor, []FanSensor) {
	var temps []TemperatureSensor
	var fans []FanSensor
	zones := map[string]bool{}
	entries, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	for _, path := range entries {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil {
			continue
		}
		name := filepath.Base(filepath.Dir(path))
		if label, e := os.ReadFile(filepath.Join(filepath.Dir(path), "type")); e == nil && strings.TrimSpace(string(label)) != "" {
			name = strings.TrimSpace(string(label))
		}
		if v > 1000 {
			v /= 1000
		}
		temps = append(temps, TemperatureSensor{Name: name, ValueCelsius: v})
		zones[strings.ToLower(name)] = true
	}
	temps = append(temps, hwmonTemps(zones)...)
	for _, path := range mustGlob("/sys/class/hwmon/hwmon*/fan*_input") {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err == nil {
			fans = append(fans, FanSensor{Name: filepath.Base(path), RPM: v})
		}
	}
	return temps, fans
}
func mustGlob(pattern string) []string { v, _ := filepath.Glob(pattern); return v }
func collectNetwork() ([]NetworkInterface, []string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}
	counters := map[string][2]uint64{}
	if f, e := os.Open("/proc/net/dev"); e == nil {
		defer f.Close()
		s := bufio.NewScanner(f)
		for s.Scan() {
			p := strings.SplitN(s.Text(), ":", 2)
			if len(p) != 2 {
				continue
			}
			fields := strings.Fields(p[1])
			if len(fields) >= 9 {
				rx, _ := strconv.ParseUint(fields[0], 10, 64)
				tx, _ := strconv.ParseUint(fields[8], 10, 64)
				counters[strings.TrimSpace(p[0])] = [2]uint64{rx, tx}
			}
		}
	}
	var out []NetworkInterface
	var ips []string
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		values := make([]string, 0, len(addrs))
		for _, a := range addrs {
			value := strings.Split(a.String(), "/")[0]
			values = append(values, value)
			if !strings.HasPrefix(value, "127.") && value != "::1" {
				ips = append(ips, value)
			}
		}
		state := "DOWN"
		if iface.Flags&net.FlagUp != 0 {
			state = "UP"
		}
		c := counters[iface.Name]
		out = append(out, NetworkInterface{Name: iface.Name, State: state, MAC: iface.HardwareAddr.String(), Addresses: values, ReceivedBytes: c[0], TransmittedBytes: c[1]})
	}
	return out, ips
}
func collectUptime() (uint64, *time.Time) {
	if runtime.GOOS == "darwin" {
		return darwinUptime()
	}
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, nil
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0, nil
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, nil
	}
	uptime := uint64(seconds)
	boot := time.Now().Add(-time.Duration(seconds * float64(time.Second))).UTC()
	return uptime, &boot
}
func osRelease() (string, string) {
	if runtime.GOOS == "darwin" {
		return darwinRelease()
	}
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return runtime.GOOS, ""
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		p := strings.SplitN(line, "=", 2)
		if len(p) == 2 {
			vals[p[0]] = strings.Trim(strings.TrimSpace(p[1]), `"`)
		}
	}
	name := vals["PRETTY_NAME"]
	if name == "" {
		name = vals["NAME"]
	}
	return name, vals["VERSION_ID"]
}
func kernelVersion() string {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return ""
	}
	return unix.ByteSliceToString(u.Release[:])
}

// LoadAverage is the 1, 5 and 15 minute load (INS-004).
type LoadAverage struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

// PressureReading is one PSI line: resource (cpu|memory|io), kind (some|full)
// and the 10, 60 and 300 second averages in percent.
type PressureReading struct {
	Resource string  `json:"resource"`
	Kind     string  `json:"kind"`
	Avg10    float64 `json:"avg10"`
	Avg60    float64 `json:"avg60"`
	Avg300   float64 `json:"avg300"`
}

func collectLoad() *LoadAverage {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return nil
	}
	a, e1 := strconv.ParseFloat(f[0], 64)
	b5, e2 := strconv.ParseFloat(f[1], 64)
	c, e3 := strconv.ParseFloat(f[2], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return nil
	}
	return &LoadAverage{One: a, Five: b5, Fifteen: c}
}

// collectPSI reads /proc/pressure; nil when the kernel does not provide it.
func collectPSI() []PressureReading {
	var out []PressureReading
	for _, res := range []string{"cpu", "memory", "io"} {
		b, err := os.ReadFile("/proc/pressure/" + res)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			f := strings.Fields(line)
			if len(f) < 4 || (f[0] != "some" && f[0] != "full") {
				continue
			}
			r := PressureReading{Resource: res, Kind: f[0]}
			for _, kv := range f[1:] {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					continue
				}
				n, _ := strconv.ParseFloat(v, 64)
				switch k {
				case "avg10":
					r.Avg10 = n
				case "avg60":
					r.Avg60 = n
				case "avg300":
					r.Avg300 = n
				}
			}
			out = append(out, r)
		}
	}
	return out
}

// hwmonTemps reads /sys/class/hwmon temperatures (coretemp, k10temp, nvme,
// drivetemp, ...). Many x86 machines expose CPU temperatures only here, not
// as thermal zones. Chips whose name matches a thermal zone already read
// (acpitz, cpu_thermal) are skipped so nothing is reported twice.
func hwmonTemps(zones map[string]bool) []TemperatureSensor {
	var out []TemperatureSensor
	for _, path := range mustGlob("/sys/class/hwmon/hwmon*/temp*_input") {
		dir := filepath.Dir(path)
		chip := filepath.Base(dir)
		if b, err := os.ReadFile(filepath.Join(dir, "name")); err == nil && strings.TrimSpace(string(b)) != "" {
			chip = strings.TrimSpace(string(b))
		}
		if zones[strings.ToLower(chip)] {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil || v <= 0 {
			continue
		}
		v /= 1000
		if v < -40 || v > 150 {
			continue // disconnected or nonsensical sensor
		}
		label := strings.TrimSuffix(filepath.Base(path), "_input")
		if b, err := os.ReadFile(strings.TrimSuffix(path, "_input") + "_label"); err == nil && strings.TrimSpace(string(b)) != "" {
			label = strings.TrimSpace(string(b))
		}
		out = append(out, TemperatureSensor{Name: chip + " " + label, ValueCelsius: v})
	}
	return out
}
