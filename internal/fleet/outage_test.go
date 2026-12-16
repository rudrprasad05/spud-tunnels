package fleet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/store"
)

func outageFleet(t *testing.T) *Fleet {
	t.Helper()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Fleet{DB: db, Now: time.Now}
}

func seen(t *testing.T, f *Fleet, id string, at int64) {
	t.Helper()
	f.storeHeartbeat(context.Background(), Heartbeat{From: id}, "direct", "")
	// storeHeartbeat stamps the wall clock; pin it to the simulated time.
	if _, err := f.DB.Exec(`UPDATE peer_state SET last_seen=?, last_attempt=? WHERE device_id=?`, at, at, id); err != nil {
		t.Fatal(err)
	}
}

func outages(t *testing.T, f *Fleet, id string) []map[string]int64 {
	t.Helper()
	return f.Outages(context.Background(), id, 0)
}

// An observer that sleeps must not blame the peer for the time it was asleep.
func TestObserverSleepIsNotAnOutage(t *testing.T) {
	f := outageFleet(t)
	ctx := context.Background()
	fail := errors.New("dial: network is unreachable")
	const t0 = int64(1_000_000)
	seen(t, f, "hub", t0)
	// Asleep 8 hours. On wake the network is not up yet: two probes fail.
	wake := t0 + 8*3600
	f.recordFailure(ctx, "hub", wake, fail)
	f.recordFailure(ctx, "hub", wake+30, fail)
	seen(t, f, "hub", wake+60)
	if o := outages(t, f, "hub"); len(o) != 0 {
		t.Fatalf("sleep recorded as an outage: %v", o)
	}
}

// A peer that stops answering while the observer keeps probing is an outage
// from its last heartbeat.
func TestRealOutageStartsAtLastSeen(t *testing.T) {
	f := outageFleet(t)
	ctx := context.Background()
	fail := errors.New("timeout")
	const t0 = int64(1_000_000)
	seen(t, f, "hub", t0)
	for ts := t0 + 30; ts <= t0+600; ts += 30 {
		f.recordFailure(ctx, "hub", ts, fail)
	}
	o := outages(t, f, "hub")
	if len(o) != 1 || o[0]["from"] != t0 || o[0]["to"] != 0 {
		t.Fatalf("want one open outage from %d, got %v", t0, o)
	}
}

// After waking, a peer that stays unreachable is an outage from the wake time.
func TestOutageAfterWakeStartsAtWake(t *testing.T) {
	f := outageFleet(t)
	ctx := context.Background()
	fail := errors.New("timeout")
	const t0 = int64(1_000_000)
	seen(t, f, "hub", t0)
	wake := t0 + 8*3600
	for ts := wake; ts <= wake+600; ts += 30 {
		f.recordFailure(ctx, "hub", ts, fail)
	}
	o := outages(t, f, "hub")
	if len(o) != 1 || o[0]["from"] != wake {
		t.Fatalf("want one outage from wake %d, got %v", wake, o)
	}
}
