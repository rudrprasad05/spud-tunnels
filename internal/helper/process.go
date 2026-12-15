package helper

import (
	"fmt"
	"strings"
)

// OpSignalProc ends one process (ACT-006). The caller names the process by pid
// and its start time, so a pid the kernel has since reused is never signalled.
const OpSignalProc = "process.signal"

type SignalParams struct {
	PID        int    `json:"pid"`
	StartTicks uint64 `json:"startTicks"` // field 22 of /proc/<pid>/stat
	Signal     string `json:"signal"`     // term | kill
}

// SignalResult reports what the helper did.
type SignalResult struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	Signal string `json:"signal"`
	Exited bool   `json:"exited"` // the process was gone within a few seconds
	DryRun bool   `json:"dryRun,omitempty"`
}

// ValidSignal accepts only the two signals the UI offers.
func ValidSignal(s string) bool { return s == "term" || s == "kill" }

// ProtectedProcess reports processes that can never be ended through
// Spudshell: its own, and Tailscale's, which carry the connection to the UI.
func ProtectedProcess(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "spudshell") || strings.HasPrefix(l, "tailscale")
}

func (s *Server) signalProc(p SignalParams) (any, error) {
	if !ValidSignal(p.Signal) {
		return nil, fmt.Errorf("%w: signal must be term or kill", ErrRefused)
	}
	if p.PID <= 1 || p.StartTicks == 0 {
		return nil, fmt.Errorf("%w: a pid above 1 and its start time are required", ErrRefused)
	}
	return s.signalProcOS(p)
}
