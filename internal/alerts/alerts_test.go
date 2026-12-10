package alerts

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
)

func env(t *testing.T) *collectors.Env {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &collectors.Env{DB: db, Settings: settings.NewStore(db), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now}
	c := e.Settings.Get(context.Background())
	for _, k := range settings.Keys {
		c.Optins[k] = true
	}
	e.Settings.Save(context.Background(), c)
	return e
}

func TestDiskIncidentOpensUpdatesAndResolves(t *testing.T) {
	e := env(t)
	ctx := context.Background()
	ev := &Evaluator{Env: e}
	set := func(pct float64) {
		collectors.SaveSnapshot(ctx, e.DB, time.Now().Unix(), "telemetry", collectors.Telemetry{Storage: []collectors.StorageVolume{{MountPoint: "/", UsagePercent: pct}}})
	}
	set(50)
	if tr, _ := ev.Evaluate(ctx); len(tr) != 0 {
		t.Fatalf("unexpected: %+v", tr)
	}
	set(92)
	tr, _ := ev.Evaluate(ctx)
	if len(tr) != 1 || tr[0].Kind != "opened" || tr[0].Incident.Severity != Warning {
		t.Fatalf("%+v", tr)
	}
	// Re-evaluating the same condition must not open a second incident.
	if tr, _ := ev.Evaluate(ctx); len(tr) != 0 {
		t.Fatalf("duplicate: %+v", tr)
	}
	set(97)
	ev.Evaluate(ctx)
	inc, _ := ListIncidents(ctx, e.DB, true, 0)
	if len(inc) != 1 || inc[0].Severity != Critical {
		t.Fatalf("%+v", inc)
	}
	set(40)
	tr, _ = ev.Evaluate(ctx)
	if len(tr) != 1 || tr[0].Kind != "resolved" {
		t.Fatalf("%+v", tr)
	}
	if inc, _ := ListIncidents(ctx, e.DB, true, 0); len(inc) != 0 {
		t.Fatal("still firing")
	}
	hist, _ := ListIncidents(ctx, e.DB, false, 10)
	if len(hist) != 1 || hist[0].State != "resolved" || hist[0].ResolvedAt == 0 {
		t.Fatalf("%+v", hist)
	}
}

func TestDockerUnitCheckAndRebootRules(t *testing.T) {
	e := env(t)
	ctx := context.Background()
	ev := &Evaluator{Env: e}
	now := time.Now().Unix()
	collectors.SaveSnapshot(ctx, e.DB, now, "docker", collectors.DockerSnapshot{Available: true, Containers: []collectors.DockerContainer{{Name: "web", State: "exited"}, {Name: "db", State: "running", Health: "unhealthy"}, {Name: "ok", State: "running"}}})
	collectors.SaveSnapshot(ctx, e.DB, now, "units", collectors.UnitsSnapshot{Units: []collectors.Unit{{Name: "x.service", Failed: true, Active: "failed", Sub: "failed"}}})
	yes := true
	collectors.SaveSnapshot(ctx, e.DB, now, "os_status", collectors.OSStatus{RebootRequired: &yes})
	e.DB.Exec(`INSERT INTO checks(id,name,type,target,interval_s,timeout_s,expect,warn_days,fail_days,enabled) VALUES('c1','site','http','http://x',60,5,'',21,7,1),('c2','cert','tls','x:443',60,5,'',21,7,1)`)
	days := 3.0
	e.DB.Exec(`INSERT INTO check_results(check_id,ts,ok,latency_ms,detail,value) VALUES('c1',?,0,1,'Status 500',NULL),('c2',?,0,1,'Certificate expires in 3 days',?)`, now, now, days)
	tr, err := ev.Evaluate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Severity{}
	for _, x := range tr {
		got[x.Incident.Rule+"/"+x.Incident.Subject] = x.Incident.Severity
	}
	want := []string{"container_down/web", "container_down/db", "unit_failed/x.service", "reboot_required/", "check_failing/site", "cert_expiry/cert"}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %s in %v", w, got)
		}
	}
	if _, ok := got["container_down/ok"]; ok {
		t.Error("healthy container alerted")
	}
	// Turning a source off resolves its incidents.
	c := e.Settings.Get(ctx)
	c.Optins["docker"] = false
	e.Settings.Save(ctx, c)
	tr, _ = ev.Evaluate(ctx)
	resolved := 0
	for _, x := range tr {
		if x.Kind == "resolved" && x.Incident.Rule == "container_down" {
			resolved++
		}
	}
	if resolved != 2 {
		t.Fatalf("resolved %d", resolved)
	}
}

func TestStaleDataDoesNotFire(t *testing.T) {
	e := env(t)
	ctx := context.Background()
	collectors.SaveSnapshot(ctx, e.DB, time.Now().Add(-time.Hour).Unix(), "telemetry", collectors.Telemetry{Storage: []collectors.StorageVolume{{MountPoint: "/", UsagePercent: 99}}})
	if tr, _ := (&Evaluator{Env: e}).Evaluate(ctx); len(tr) != 0 {
		t.Fatalf("stale snapshot fired: %+v", tr)
	}
}

func TestSustainedCPU(t *testing.T) {
	e := env(t)
	ctx := context.Background()
	now := time.Now()
	collectors.SaveSnapshot(ctx, e.DB, now.Unix(), "telemetry", collectors.Telemetry{})
	for i := 0; i < 24; i++ {
		e.DB.Exec(`INSERT INTO series(ts,name,subject,value) VALUES(?,?,?,?)`, now.Add(-time.Duration(i)*30*time.Second).Unix()-1, "cpu.usage", "", 95)
	}
	// Only 12 minutes would count; we have 11.5 minutes of samples, so it covers >80% of 10 min.
	tr, _ := (&Evaluator{Env: e}).Evaluate(ctx)
	if len(tr) != 1 || tr[0].Incident.Rule != "cpu_high" {
		t.Fatalf("%+v", tr)
	}
	e.DB.Exec(`UPDATE series SET value=10 WHERE ts=(SELECT ts FROM series ORDER BY ts DESC LIMIT 1 OFFSET 5)`)
	tr, _ = (&Evaluator{Env: e}).Evaluate(ctx)
	if len(tr) != 1 || tr[0].Kind != "resolved" {
		t.Fatalf("one dip must break the streak: %+v", tr)
	}
}
