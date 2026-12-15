//go:build linux

package helper

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"
)

func TestSignalProc(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip("sleep unavailable:", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer func() { _ = cmd.Process.Kill() }()
	pid := cmd.Process.Pid
	start := readProcInfo(pid).start
	if start == 0 {
		t.Fatal("no start time for child")
	}
	s, _ := testServer(t, "")
	call := func(p SignalParams) (SignalResult, error) {
		b, _ := json.Marshal(p)
		out, err := s.Dispatch(context.Background(), Request{Op: OpSignalProc, Params: b})
		r, _ := out.(SignalResult)
		return r, err
	}
	for _, p := range []SignalParams{
		{PID: 1, StartTicks: 1, Signal: "term"},           // init
		{PID: pid, StartTicks: start + 1, Signal: "term"}, // stale start time (pid reuse)
		{PID: pid, StartTicks: start, Signal: "hup"},      // unsupported signal
		{PID: pid, Signal: "term"},                        // no start time
	} {
		if _, err := call(p); err == nil {
			t.Errorf("%+v accepted", p)
		}
	}
	r, err := call(SignalParams{PID: pid, StartTicks: start, Signal: "term"})
	if err != nil || !r.DryRun || r.Name != "sleep" {
		t.Fatalf("dry run: %+v %v", r, err)
	}
	s.DryRun = false
	// The child stays a zombie until reaped by Wait, which runs concurrently.
	r, err = call(SignalParams{PID: pid, StartTicks: start, Signal: "term"})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if r.Signal != "term" || !r.Exited {
		t.Fatalf("result %+v", r)
	}
}
