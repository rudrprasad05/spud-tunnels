package collectors

import "testing"

func TestDarwinParsers(t *testing.T) {
	cpu := parseTopCPU("CPU usage: 50.0% user, 40.0% sys, 10.0% idle\nx\nCPU usage: 3.5% user, 1.5% sys, 95.0% idle")
	if cpu == nil || *cpu != 5 {
		t.Fatalf("cpu = %v", cpu)
	}
	m := parseVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\n"+
		"Pages wired down: 100.\nPages purgeable: 50.\nAnonymous pages: 250.\nPages occupied by compressor: 100.\n", 16384*1000)
	if m.UsedBytes != 16384*400 || m.UsagePercent != 40 {
		t.Fatalf("memory = %+v", m)
	}
	total, used := parseSwapUsage("total = 2048.00M  used = 1024.00M  free = 1024.00M  (encrypted)")
	if total != 2<<30 || used != 1<<30 {
		t.Fatalf("swap = %d %d", total, used)
	}
	if l := parseLoadAvg("{ 1.50 1.20 1.00 }"); l == nil || l.Five != 1.2 {
		t.Fatalf("load = %v", l)
	}
	if b, ok := parseBootTime("{ sec = 1700000000, usec = 5 } Tue Nov 14"); !ok || b.Unix() != 1700000000 {
		t.Fatalf("boot = %v", b)
	}
	v := parseDF("Filesystem 1024-blocks Used Available Capacity Mounted on\n" +
		"/dev/disk3s1s1 1000 100 600 15% /\n/dev/disk3s5 1000 300 600 34% /System/Volumes/Data\n" +
		"/dev/disk4s1 2000 500 1500 25% /Volumes/My Disk\ndevfs 1 1 0 100% /dev\n")
	if len(v) != 2 || v[0].UsedBytes != 400*1024 || v[1].MountPoint != "/Volumes/My Disk" {
		t.Fatalf("df = %+v", v)
	}
}
