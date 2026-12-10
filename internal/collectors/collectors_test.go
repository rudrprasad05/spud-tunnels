package collectors

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
)

func testEnv(t *testing.T) *Env {
	t.Helper()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Env{DB: db, Settings: settings.NewStore(db), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now, Version: "test"}
}

func enable(t *testing.T, env *Env, keys ...string) {
	c := env.Settings.Get(context.Background())
	for _, k := range keys {
		c.Optins[k] = true
	}
	if err := env.Settings.Save(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func TestEveryCollectorReportsDisabledByDefault(t *testing.T) {
	env := testEnv(t)
	m := NewManager(env, SystemMetrics{}, &Throughput{}, Battery{}, &Processes{}, Docker{}, Services{}, Checks{}, OSUpdates{}, DiskHealth{}, Security{}, Ports{}, LogsCollector{Sink: NewAgentLogSink(nil, nil)}, Host{}, TransportStatus{})
	for _, r := range m.Reports() {
		switch r.OptIn {
		case "":
			if r.State == Disabled {
				t.Errorf("%s is mandatory visibility and must not be disabled", r.Name)
			}
		default:
			if r.State != Disabled && r.State != Unsupported {
				t.Errorf("%s must default to off, got %s", r.Name, r.State)
			}
		}
	}
}

func TestDisabledCollectorDoesNotCollect(t *testing.T) {
	env := testEnv(t)
	m := NewManager(env, SystemMetrics{})
	m.RunOnce(context.Background(), SystemMetrics{})
	var n int
	env.DB.QueryRow(`SELECT COUNT(*) FROM series`).Scan(&n)
	if n != 0 {
		t.Fatalf("collected %d samples while disabled", n)
	}
	if r, _ := m.Report("metrics"); r.State != Disabled {
		t.Fatalf("state %s", r.State)
	}
}

func TestMetricsCollectsWhenEnabled(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	env := testEnv(t)
	enable(t, env, "metrics")
	m := NewManager(env, SystemMetrics{})
	m.RunOnce(context.Background(), SystemMetrics{})
	var n int
	env.DB.QueryRow(`SELECT COUNT(*) FROM series WHERE name='mem.usage'`).Scan(&n)
	if n == 0 {
		t.Fatal("no memory samples")
	}
	var tel Telemetry
	if _, ok := LatestSnapshot(context.Background(), env.DB, "telemetry", &tel); !ok || tel.Memory.TotalBytes == 0 || tel.Load == nil {
		t.Fatalf("snapshot %+v", tel)
	}
}

func TestUnsupportedPlatformIsLabelledNotZero(t *testing.T) {
	env := testEnv(t)
	enable(t, env, "metrics")
	if ok, why := (Battery{}).Platform(); !ok && why == "" {
		t.Fatal("unsupported needs a reason")
	}
	// A collector whose platform check fails is reported unsupported, never run.
	m := NewManager(env, fakeUnsupported{})
	m.RunOnce(context.Background(), fakeUnsupported{})
	r, _ := m.Report("fake")
	if r.State != Unsupported || r.Reason == "" {
		t.Fatalf("%+v", r)
	}
}

type fakeUnsupported struct{}

func (fakeUnsupported) Name() string                                    { return "fake" }
func (fakeUnsupported) OptIn() string                                   { return "metrics" }
func (fakeUnsupported) Interval() time.Duration                         { return time.Minute }
func (fakeUnsupported) Platform() (bool, string)                        { return false, "Not available on this platform" }
func (fakeUnsupported) Storage() Storage                                { return Storage{} }
func (fakeUnsupported) Collect(context.Context, *Env) error             { panic("must not run") }

func TestErrorStateCarriesReason(t *testing.T) {
	env := testEnv(t)
	enable(t, env, "docker")
	m := NewManager(env, Docker{})
	m.RunOnce(context.Background(), Docker{}) // no helper configured
	if runtime.GOOS == "linux" {
		r, _ := m.Report("docker")
		if r.State != Error || !strings.Contains(r.Reason, "helper") {
			t.Fatalf("%+v", r)
		}
	}
}

func seed(t *testing.T, env *Env, name, subject string, start time.Time, n int, step time.Duration, f func(i int) float64) {
	var pts []Point
	_ = pts
	for i := 0; i < n; i++ {
		ts := start.Add(time.Duration(i) * step).Unix()
		env.DB.Exec(`INSERT INTO series(ts,name,subject,value) VALUES(?,?,?,?)`, ts, name, subject, f(i))
	}
}

func TestRollupsAndGaps(t *testing.T) {
	env := testEnv(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	start := now.Add(-3 * time.Hour)
	// 30s samples for 3h, with a 40 minute hole in the middle.
	for i := 0; i < 360; i++ {
		ts := start.Add(time.Duration(i) * 30 * time.Second)
		if ts.After(now.Add(-100*time.Minute)) && ts.Before(now.Add(-60*time.Minute)) {
			continue
		}
		env.DB.Exec(`INSERT INTO series(ts,name,subject,value) VALUES(?,?,?,?)`, ts.Unix(), "cpu.usage", "", float64(i%10))
	}
	if err := Rollup(ctx, env.DB, now); err != nil {
		t.Fatal(err)
	}
	if err := Rollup(ctx, env.DB, now); err != nil { // idempotent
		t.Fatal(err)
	}
	var n int
	env.DB.QueryRow(`SELECT COUNT(*) FROM series_rollup WHERE res=300`).Scan(&n)
	if n < 20 || n > 36 {
		t.Fatalf("5m buckets: %d", n)
	}
	var sum, cnt float64
	env.DB.QueryRow(`SELECT SUM(sum),SUM(n) FROM series_rollup WHERE res=300`).Scan(&sum, &cnt)
	var rawSum, rawCnt float64
	env.DB.QueryRow(`SELECT SUM(value),COUNT(*) FROM series WHERE ts < ?`, now.Unix()/300*300).Scan(&rawSum, &rawCnt)
	if sum != rawSum || cnt != rawCnt {
		t.Fatalf("rollup lost data: %v/%v vs %v/%v", sum, cnt, rawSum, rawCnt)
	}
	// 24h query reads rollups; the hole must stay a hole (no zero points).
	out, res, err := QuerySeries(ctx, env.DB, []string{"cpu.usage"}, "", now.Add(-24*time.Hour), now)
	if err != nil || res != "5m" || len(out) != 1 {
		t.Fatal(err, res, out)
	}
	pts := out[0].Points
	var maxGap float64
	for i := 1; i < len(pts); i++ {
		if g := pts[i][0] - pts[i-1][0]; g > maxGap {
			maxGap = g
		}
	}
	if maxGap < 35*60 {
		t.Fatalf("gap was filled: max gap %.0fs", maxGap)
	}
	// 1h query reads raw.
	out, res, _ = QuerySeries(ctx, env.DB, []string{"cpu.usage"}, "", now.Add(-time.Hour), now)
	if res != "raw" || len(out) != 0 && len(out[0].Points) == 0 {
		t.Fatal(res, out)
	}
}

func TestForecast(t *testing.T) {
	day := 86400.0
	var ts, used []float64
	for i := 0; i <= 7*24; i++ { // hourly for 7 days, +10 GB/day
		ts = append(ts, 1e9+float64(i)*3600)
		used = append(used, 100e9+float64(i)/24*10e9)
	}
	f := ForecastFrom("/", ts, used, 400e9)
	if f.State != "filling" || f.DaysUntilFull == nil {
		t.Fatalf("%+v", f)
	}
	// remaining = 400-(100+70)=230 GB at 10 GB/day → 23 days
	if d := *f.DaysUntilFull; d < 22 || d > 24 {
		t.Fatalf("days until full %.1f", d)
	}
	flat := make([]float64, len(ts))
	for i := range flat {
		flat[i] = 100e9
	}
	if f := ForecastFrom("/", ts, flat, 400e9); f.State != "not_filling" || f.DaysUntilFull != nil {
		t.Fatalf("flat: %+v", f)
	}
	falling := make([]float64, len(ts))
	for i := range falling {
		falling[i] = 200e9 - float64(i)*1e8
	}
	if f := ForecastFrom("/", ts, falling, 400e9); f.State != "not_filling" {
		t.Fatalf("falling: %+v", f)
	}
	if f := ForecastFrom("/", ts[:10], used[:10], 400e9); f.State != "insufficient_history" {
		t.Fatalf("short: %+v", f)
	}
	_ = day
}

func TestRetentionAndQuotaKeepAuditAndDeleteOldestFirst(t *testing.T) {
	env := testEnv(t)
	ctx := context.Background()
	now := time.Now()
	a := audit.New(env.DB)
	for i := 0; i < 50; i++ {
		a.Write(ctx, "owner", "", "test.event", "x", "ok", "")
	}
	// 9 days of rollups, one row per hour, plus logs.
	for h := 0; h < 9*24; h++ {
		b := now.Add(-time.Duration(h) * time.Hour).Unix()
		env.DB.Exec(`INSERT INTO series_rollup(bucket,res,name,subject,min,max,sum,n) VALUES(?,?,?,?,?,?,?,?)`, b/3600*3600, 3600, "cpu.usage", "", 1, 2, 3, 2)
		env.DB.Exec(`INSERT INTO logs(ts,source,unit,level,message) VALUES(?,?,?,?,?)`, b, "agent", "u", "info", "line")
	}
	cfg := settings.Defaults()
	cfg.RetentionDays = 7
	cfg.QuotaMB = 512
	Expire(ctx, env.DB, cfg, now)
	var oldest int64
	env.DB.QueryRow(`SELECT MIN(bucket) FROM series_rollup`).Scan(&oldest)
	if time.Since(time.Unix(oldest, 0)) > 7*24*time.Hour+time.Hour {
		t.Fatalf("retention not applied: oldest %v ago", time.Since(time.Unix(oldest, 0)))
	}
	// Quota: shrink to the minimum and make sure the oldest rows go, audit stays.
	for i := 0; i < 20000; i++ {
		env.DB.Exec(`INSERT INTO logs(ts,source,unit,level,message) VALUES(?,?,?,?,?)`, now.Add(-time.Duration(i)*time.Second).Unix(), "agent", "u", "info", strings.Repeat("x", 200))
	}
	before := env.DB.SizeBytes()
	cfg.QuotaMB = 1
	rep := Expire(ctx, env.DB, cfg, now)
	after := env.DB.SizeBytes()
	if after >= before || rep.QuotaRuns == 0 {
		t.Fatalf("quota did not shrink the database: %d -> %d (%+v)", before, after, rep)
	}
	var audits int
	env.DB.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&audits)
	if audits != 50 {
		t.Fatalf("audit rows were expired: %d", audits)
	}
	var newest int64
	env.DB.QueryRow(`SELECT COALESCE(MAX(ts),0) FROM logs`).Scan(&newest)
	if newest == 0 || time.Since(time.Unix(newest, 0)) > time.Hour {
		t.Fatal("newest data was deleted before the oldest")
	}
}

func TestLogQueryFiltersOnTheServer(t *testing.T) {
	env := testEnv(t)
	ctx := context.Background()
	enable(t, env, "logs")
	now := time.Now()
	dir := t.TempDir()
	file := filepath.Join(dir, "app.log")
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		ts := now.Add(-time.Duration(60-i) * time.Minute).UTC().Format(time.RFC3339)
		lvl := "INFO"
		switch i % 3 {
		case 1:
			lvl = "ERROR"
		case 2:
			lvl = "WARN"
		}
		sb.WriteString(ts + " " + lvl + " request " + string(rune('a'+i%26)) + " password=hunter2hunter2\n")
	}
	os.WriteFile(file, []byte(sb.String()), 0o600)
	c := env.Settings.Get(ctx)
	c.LogFiles = []string{file}
	env.Settings.Save(ctx, c)

	all := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, Limit: 500})
	if len(all.Entries) != 60 {
		t.Fatalf("got %d", len(all.Entries))
	}
	for _, e := range all.Entries {
		if strings.Contains(e.Message, "hunter2") {
			t.Fatal("secret not redacted in log line")
		}
	}
	errs := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, Levels: []string{"error"}, Limit: 500})
	if len(errs.Entries) != 20 {
		t.Fatalf("severity filter: %d", len(errs.Entries))
	}
	rng := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, From: now.Add(-30 * time.Minute), To: now, Limit: 500})
	if len(rng.Entries) < 28 || len(rng.Entries) > 31 {
		t.Fatalf("time range filter: %d", len(rng.Entries))
	}
	page := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, Limit: 25})
	if len(page.Entries) != 25 || !page.HasMore {
		t.Fatalf("page 1: %d %v", len(page.Entries), page.HasMore)
	}
	page2 := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, Limit: 25, Before: page.NextBefore})
	if len(page2.Entries) != 25 || page2.Entries[0].Ts >= page.Entries[len(page.Entries)-1].Ts {
		t.Fatalf("page 2 overlaps: %d", len(page2.Entries))
	}
	srch := QueryLogs(ctx, env, LogQuery{Sources: []string{"file"}, Search: "request c", Limit: 500})
	for _, e := range srch.Entries {
		if !strings.Contains(e.Message, "request c") {
			t.Fatal("search returned a non-match")
		}
	}
	if len(srch.Entries) == 0 {
		t.Fatal("search found nothing")
	}
	// Disabled source is reported as disabled, not empty.
	c.Optins["logs"] = false
	env.Settings.Save(ctx, c)
	off := QueryLogs(ctx, env, LogQuery{Sources: []string{"file", "agent"}})
	if off.Sources["file"].State != Disabled || len(off.Entries) != 0 {
		t.Fatalf("%+v", off.Sources)
	}
}

func TestChecks(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello world")) }))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	now := time.Now()
	run := func(c Check) CheckResult {
		if err := ValidateCheck(&c); err != nil {
			t.Fatal(err)
		}
		return RunCheck(context.Background(), c, now)
	}
	if r := run(Check{Name: "ok", Type: "http", Target: ok.URL}); r.State != "passing" {
		t.Fatalf("%+v", r)
	}
	if r := run(Check{Name: "body", Type: "http", Target: ok.URL, Expect: "200 body:hello"}); r.State != "passing" {
		t.Fatalf("%+v", r)
	}
	if r := run(Check{Name: "body", Type: "http", Target: ok.URL, Expect: "body:nope"}); r.State != "failing" {
		t.Fatalf("%+v", r)
	}
	if r := run(Check{Name: "bad", Type: "http", Target: bad.URL}); r.State != "failing" || !strings.Contains(r.Detail, "500") {
		t.Fatalf("%+v", r)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	if r := run(Check{Name: "tcp", Type: "tcp", Target: ln.Addr().String()}); r.State != "passing" {
		t.Fatalf("%+v", r)
	}
	if r := run(Check{Name: "tcp", Type: "tcp", Target: "127.0.0.1:1", Timeout: 1}); r.State != "failing" {
		t.Fatalf("%+v", r)
	}
	// TLS: the httptest certificate is self-signed, so the chain is invalid, but days left are reported.
	ts := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer ts.Close()
	r := run(Check{Name: "tls", Type: "tls", Target: strings.TrimPrefix(ts.URL, "https://")})
	if r.State != "failing" || r.Value == nil || *r.Value < 1 || !strings.Contains(r.Detail, "chain") {
		t.Fatalf("%+v", r)
	}
	for _, bad := range []Check{{Name: "", Type: "tcp", Target: "a:1"}, {Name: "x", Type: "ftp", Target: "a"}, {Name: "x", Type: "http", Target: "file:///etc/passwd"}, {Name: "x", Type: "tls", Target: "host", WarnDays: 5, FailDays: 9}} {
		if ValidateCheck(&bad) == nil {
			t.Errorf("invalid check accepted: %+v", bad)
		}
	}
}

func TestThroughputNeverReportsZeroFromBaseline(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip()
	}
	env := testEnv(t)
	tp := &Throughput{}
	if err := tp.Collect(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	var n int
	env.DB.QueryRow(`SELECT COUNT(*) FROM series`).Scan(&n)
	if n != 0 {
		t.Fatalf("first sample wrote %d rows; it must only prime the baseline", n)
	}
}

func TestParseAuthLines(t *testing.T) {
	ev, ok := ParseAuthLine("1717171717.5 host sshd[1]: Accepted publickey for alice from 203.0.113.9 port 5555 ssh2", 2026, time.UTC)
	if !ok || ev.Kind != "login_ok" || ev.User != "alice" || ev.Source != "203.0.113.9" || ev.Method != "publickey" {
		t.Fatalf("%+v", ev)
	}
	ev, ok = ParseAuthLine("Jun  3 12:00:00 host sshd[2]: Failed password for invalid user bob from 198.51.100.7 port 22 ssh2", 2026, time.UTC)
	if !ok || ev.Kind != "login_fail" || ev.User != "bob" || ev.Source != "198.51.100.7" {
		t.Fatalf("%+v", ev)
	}
	if _, ok := ParseAuthLine("1717171717 host cron[1]: something else", 2026, time.UTC); ok {
		t.Fatal("unrelated line parsed")
	}
}

func TestPortParsing(t *testing.T) {
	if ip := parseHexIP("0100007F"); ip.String() != "127.0.0.1" {
		t.Fatal(ip)
	}
	if ip := parseHexIP("00000000000000000000000001000000"); ip.String() != "::1" {
		t.Fatal(ip)
	}
}

func TestPurgeDeletesOnlyThatCollectorsData(t *testing.T) {
	env := testEnv(t)
	ctx := context.Background()
	env.DB.Exec(`INSERT INTO series(ts,name,subject,value) VALUES(1,'cpu.usage','',1),(1,'net.rx_rate','eth0',1)`)
	env.DB.Exec(`INSERT INTO logs(ts,source,unit,level,message) VALUES(1,'agent','','info','x')`)
	m := NewManager(env, SystemMetrics{}, &Throughput{}, LogsCollector{Sink: NewAgentLogSink(nil, nil)})
	if err := m.Purge(ctx, "metrics"); err != nil {
		t.Fatal(err)
	}
	var s, l int
	env.DB.QueryRow(`SELECT COUNT(*) FROM series`).Scan(&s)
	env.DB.QueryRow(`SELECT COUNT(*) FROM logs`).Scan(&l)
	if s != 0 || l != 1 {
		t.Fatalf("series=%d logs=%d", s, l)
	}
}
