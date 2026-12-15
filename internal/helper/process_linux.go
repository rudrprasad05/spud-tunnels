//go:build linux

package helper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const pfKthread = 0x00200000

type procInfo struct {
	name   string
	state  string
	ppid   int
	flags  uint64
	start  uint64
	exists bool
}

func readProcInfo(pid int) procInfo {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procInfo{}
	}
	s := string(b)
	l, r := strings.Index(s, "("), strings.LastIndex(s, ")")
	if l < 0 || r < l || r+2 > len(s) {
		return procInfo{}
	}
	f := strings.Fields(s[r+2:])
	if len(f) < 20 {
		return procInfo{}
	}
	// f[0] is field 3 (state): ppid=4 → f[1], flags=9 → f[6], starttime=22 → f[19].
	ppid, _ := strconv.Atoi(f[1])
	flags, _ := strconv.ParseUint(f[6], 10, 64)
	start, _ := strconv.ParseUint(f[19], 10, 64)
	return procInfo{name: s[l+1 : r], state: f[0], ppid: ppid, flags: flags, start: start, exists: true}
}

func (s *Server) signalProcOS(p SignalParams) (any, error) {
	// Hold a pidfd first: from here on the signal can only reach the process
	// whose start time is checked below, even if the pid is reused.
	fd, err := unix.PidfdOpen(p.PID, 0)
	if err != nil {
		if errors.Is(err, unix.ESRCH) {
			return nil, fmt.Errorf("%w: process %d is no longer running", ErrRefused, p.PID)
		}
		return nil, fmt.Errorf("cannot open process %d: %v", p.PID, err)
	}
	defer unix.Close(fd)
	info := readProcInfo(p.PID)
	if !info.exists || info.start != p.StartTicks {
		return nil, fmt.Errorf("%w: process %d is no longer the one shown; refresh and try again", ErrRefused, p.PID)
	}
	if info.flags&pfKthread != 0 || p.PID == 2 || info.ppid == 2 {
		return nil, fmt.Errorf("%w: kernel threads cannot be ended", ErrRefused)
	}
	exe, _ := os.Readlink("/proc/" + strconv.Itoa(p.PID) + "/exe")
	if p.PID == os.Getpid() || ProtectedProcess(info.name) || ProtectedProcess(filepath.Base(strings.TrimSuffix(exe, " (deleted)"))) {
		return nil, fmt.Errorf("%w: Spudshell and Tailscale processes cannot be ended this way", ErrRefused)
	}
	res := SignalResult{PID: p.PID, Name: info.name, Signal: p.Signal}
	if s.DryRun {
		s.Log.Warn("DRY RUN: would signal process", "pid", p.PID, "name", info.name, "signal", p.Signal)
		res.DryRun = true
		return res, nil
	}
	sig := unix.SIGTERM
	if p.Signal == "kill" {
		sig = unix.SIGKILL
	}
	s.Log.Warn("signalling process", "pid", p.PID, "name", info.name, "signal", p.Signal)
	if err := unix.PidfdSendSignal(fd, sig, nil, 0); err != nil {
		if errors.Is(err, unix.ESRCH) {
			res.Exited = true
			return res, nil
		}
		return nil, fmt.Errorf("signal failed: %v", err)
	}
	// Wait briefly so the UI can say whether it actually went away.
	for i := 0; i < 15 && !res.Exited; i++ {
		time.Sleep(200 * time.Millisecond)
		now := readProcInfo(p.PID)
		// A zombie has exited; only its parent has not collected it yet.
		res.Exited = !now.exists || now.start != p.StartTicks || now.state == "Z" || now.state == "X"
	}
	return res, nil
}
