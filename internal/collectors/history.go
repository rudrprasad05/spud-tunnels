package collectors

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
)

// RawKeep is how long raw samples are kept; longer ranges read rollups.
const RawKeep = 6 * time.Hour

// Resolutions in seconds.
const (
	Res5m = 300
	Res1h = 3600
)

func cpKey(res int) string { return "rollup." + strconv.Itoa(res) }

func checkpoint(ctx context.Context, db *store.DB, res int) int64 {
	v, _ := db.KVGet(ctx, cpKey(res))
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// Rollup aggregates completed buckets of raw samples. It is idempotent.
func Rollup(ctx context.Context, db *store.DB, now time.Time) error {
	for _, res := range []int{Res5m, Res1h} {
		end := now.Unix() / int64(res) * int64(res) // only completed buckets
		start := checkpoint(ctx, db, res)
		if start == 0 {
			_ = db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts),0) FROM series`).Scan(&start)
			start = start / int64(res) * int64(res)
		}
		if start == 0 || start >= end {
			continue
		}
		_, err := db.ExecContext(ctx, `INSERT INTO series_rollup(bucket,res,name,subject,min,max,sum,n)
			SELECT (ts/?)*?, ?, name, subject, MIN(value), MAX(value), SUM(value), COUNT(*) FROM series WHERE ts>=? AND ts<? GROUP BY 1,name,subject
			ON CONFLICT(res,name,subject,bucket) DO UPDATE SET min=excluded.min,max=excluded.max,sum=excluded.sum,n=excluded.n`, res, res, res, start, end)
		if err != nil {
			return err
		}
		if err := db.KVSet(ctx, cpKey(res), strconv.FormatInt(end, 10)); err != nil {
			return err
		}
	}
	return nil
}

// SeriesOut is one named series; each point is [unix, avg, min, max].
type SeriesOut struct {
	Name    string       `json:"name"`
	Subject string       `json:"subject,omitempty"`
	Points  [][4]float64 `json:"points"`
}

// ResolutionFor picks the sample resolution for a window.
func ResolutionFor(d time.Duration) (res int, label string) {
	switch {
	case d <= 6*time.Hour:
		return 0, "raw"
	case d <= 7*24*time.Hour:
		return Res5m, "5m"
	default:
		return Res1h, "1h"
	}
}

// QuerySeries returns series for the given names (exact) and optional subject,
// between from and to. Missing data produces no points (never zeros).
func QuerySeries(ctx context.Context, db *store.DB, names []string, subject string, from, to time.Time) ([]SeriesOut, string, error) {
	if len(names) == 0 {
		return []SeriesOut{}, "", nil
	}
	res, label := ResolutionFor(to.Sub(from))
	ph := strings.TrimRight(strings.Repeat("?,", len(names)), ",")
	var args []any
	var q string
	nameArgs := func() []any {
		a := make([]any, len(names))
		for i, n := range names {
			a[i] = n
		}
		return a
	}
	subj := ""
	if subject != "" {
		subj = " AND subject=?"
	}
	if res == 0 {
		q = `SELECT name,subject,ts,value,value,value FROM series WHERE ts>=? AND ts<=? AND name IN (` + ph + `)` + subj + ` ORDER BY name,subject,ts`
		args = append([]any{from.Unix(), to.Unix()}, nameArgs()...)
		if subject != "" {
			args = append(args, subject)
		}
	} else {
		cp := checkpoint(ctx, db, res)
		q = `SELECT name,subject,bucket,sum/n,min,max FROM series_rollup WHERE res=? AND bucket>=? AND bucket<=? AND bucket<? AND name IN (` + ph + `)` + subj + `
			UNION ALL
			SELECT name,subject,(ts/?)*?,AVG(value),MIN(value),MAX(value) FROM series WHERE ts>=? AND ts>=? AND ts<=? AND name IN (` + ph + `)` + subj + ` GROUP BY 1,2,3
			ORDER BY 1,2,3`
		args = []any{res, from.Unix(), to.Unix(), cp}
		args = append(args, nameArgs()...)
		if subject != "" {
			args = append(args, subject)
		}
		args = append(args, res, res, cp, from.Unix(), to.Unix())
		args = append(args, nameArgs()...)
		if subject != "" {
			args = append(args, subject)
		}
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, label, err
	}
	defer rows.Close()
	var out []SeriesOut
	idx := map[string]int{}
	for rows.Next() {
		var n, s string
		var ts int64
		var avg, mn, mx float64
		if err := rows.Scan(&n, &s, &ts, &avg, &mn, &mx); err != nil {
			return nil, label, err
		}
		k := n + "\x00" + s
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, SeriesOut{Name: n, Subject: s, Points: [][4]float64{}})
		}
		out[i].Points = append(out[i].Points, [4]float64{float64(ts), avg, mn, mx})
	}
	if out == nil {
		out = []SeriesOut{}
	}
	return out, label, rows.Err()
}

// Latest returns the most recent value of a series.
func Latest(ctx context.Context, db *store.DB, name, subject string) (float64, int64, bool) {
	var v float64
	var ts int64
	err := db.QueryRowContext(ctx, `SELECT value,ts FROM series WHERE name=? AND subject=? ORDER BY ts DESC LIMIT 1`, name, subject).Scan(&v, &ts)
	return v, ts, err == nil
}

// ---- retention and quota ---------------------------------------------------------

type ExpireReport struct {
	Deleted   int64 `json:"deleted"`
	QuotaRuns int   `json:"quotaPasses"`
}

// telemetry tables covered by the quota, with their time column. The audit
// log and fleet records are deliberately absent: they are exempt (LOG-007).
var telemetry = []struct{ table, col string }{
	{"series", "ts"}, {"series_rollup", "bucket"}, {"logs", "ts"}, {"security_events", "ts"}, {"check_results", "ts"}, {"snapshots", "ts"},
}

func del(ctx context.Context, db *store.DB, q string, args ...any) int64 {
	r, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0
	}
	n, _ := r.RowsAffected()
	return n
}

// Expire applies retention then enforces the quota, oldest data first.
func Expire(ctx context.Context, db *store.DB, cfg settings.Settings, now time.Time) ExpireReport {
	var rep ExpireReport
	cut := now.Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour).Unix()
	rep.Deleted += del(ctx, db, `DELETE FROM series WHERE ts<?`, now.Add(-RawKeep).Unix())
	rep.Deleted += del(ctx, db, `DELETE FROM series_rollup WHERE bucket<?`, cut)
	rep.Deleted += del(ctx, db, `DELETE FROM logs WHERE ts<?`, cut)
	rep.Deleted += del(ctx, db, `DELETE FROM security_events WHERE ts<?`, cut)
	rep.Deleted += del(ctx, db, `DELETE FROM check_results WHERE ts<?`, cut)
	rep.Deleted += del(ctx, db, `DELETE FROM incidents WHERE state='resolved' AND resolved_at<?`, cut)
	rep.Deleted += del(ctx, db, `DELETE FROM peer_outages WHERE to_ts>0 AND to_ts<?`, now.Add(-400*24*time.Hour).Unix())

	quota := int64(cfg.QuotaMB) * 1024 * 1024
	if quota <= 0 {
		return rep
	}
	for pass := 0; pass < 60 && db.SizeBytes() > quota; pass++ {
		rep.QuotaRuns++
		// Delete the oldest hour of whichever table holds the oldest data.
		var oldest int64 = math.MaxInt64
		for _, t := range telemetry {
			var m sql.NullInt64
			_ = db.QueryRowContext(ctx, `SELECT MIN(`+t.col+`) FROM `+t.table).Scan(&m)
			if m.Valid && m.Int64 < oldest {
				oldest = m.Int64
			}
		}
		if oldest == math.MaxInt64 {
			break
		}
		step := int64(3600)
		var n int64
		for _, t := range telemetry {
			if t.table == "snapshots" {
				n += del(ctx, db, `DELETE FROM snapshots WHERE ts<? AND id NOT IN (SELECT MAX(id) FROM snapshots GROUP BY kind)`, oldest+step)
				continue
			}
			n += del(ctx, db, `DELETE FROM `+t.table+` WHERE `+t.col+`<?`, oldest+step)
		}
		rep.Deleted += n
		if n == 0 {
			// Only the newest snapshots remain; nothing more can be freed.
			break
		}
	}
	return rep
}

// Usage is telemetry storage against the quota (LOG-006, DIAG-001).
type Usage struct {
	DBBytes      int64            `json:"databaseBytes"`
	QuotaBytes   int64            `json:"quotaBytes"`
	Percent      float64          `json:"percent"`
	Tables       map[string]int64 `json:"rows"`
	OldestSample int64            `json:"oldestSample,omitempty"`
	AuditRows    int64            `json:"auditRows"`
}

func MeasureUsage(ctx context.Context, db *store.DB, cfg settings.Settings) Usage {
	u := Usage{DBBytes: db.SizeBytes(), QuotaBytes: int64(cfg.QuotaMB) * 1024 * 1024, Tables: map[string]int64{}}
	if u.QuotaBytes > 0 {
		u.Percent = float64(u.DBBytes) / float64(u.QuotaBytes) * 100
	}
	for _, t := range telemetry {
		var n int64
		_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t.table).Scan(&n)
		u.Tables[t.table] = n
	}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log`).Scan(&u.AuditRows)
	var m sql.NullInt64
	_ = db.QueryRowContext(ctx, `SELECT MIN(bucket) FROM series_rollup`).Scan(&m)
	if m.Valid {
		u.OldestSample = m.Int64
	}
	return u
}

// ---- storage forecast (INS-003) ------------------------------------------------------

type Forecast struct {
	Mount         string   `json:"mount"`
	UsedBytes     float64  `json:"usedBytes"`
	TotalBytes    float64  `json:"totalBytes"`
	SlopePerDay   float64  `json:"slopeBytesPerDay"`
	DaysUntilFull *float64 `json:"daysUntilFull"`
	State         string   `json:"state"` // filling | not_filling | insufficient_history
	HistoryHours  float64  `json:"historyHours"`
	Note          string   `json:"note"`
}

// LinearFit returns slope (y per x) and r² for least squares.
func LinearFit(xs, ys []float64) (slope, r2 float64) {
	n := float64(len(xs))
	if n < 2 {
		return 0, 0
	}
	var sx, sy, sxx, sxy, syy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
		syy += ys[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, 0
	}
	slope = (n*sxy - sx*sy) / den
	num := n*sxy - sx*sy
	dd := (n*sxx - sx*sx) * (n*syy - sy*sy)
	if dd > 0 {
		r2 = num * num / dd
	}
	return slope, r2
}

// ForecastFrom computes the projection from (unix, used) samples.
func ForecastFrom(mount string, ts, used []float64, total float64) Forecast {
	f := Forecast{Mount: mount, TotalBytes: total, State: "insufficient_history", Note: "Estimate from the last 7 days of usage"}
	if len(ts) < 2 {
		return f
	}
	f.HistoryHours = (ts[len(ts)-1] - ts[0]) / 3600
	f.UsedBytes = used[len(used)-1]
	if f.HistoryHours < 24 {
		f.Note = "Needs at least 24 hours of history"
		return f
	}
	x := make([]float64, len(ts))
	for i := range ts {
		x[i] = (ts[i] - ts[0]) / 86400 // days
	}
	slope, r2 := LinearFit(x, used)
	f.SlopePerDay = slope
	remaining := total - f.UsedBytes
	// "not filling" when flat, falling, or far beyond any useful horizon.
	if slope <= total*0.0001 || remaining/slope > 3650 {
		f.State = "not_filling"
		f.Note = "Usage is flat or falling"
		return f
	}
	d := remaining / slope
	f.DaysUntilFull, f.State = &d, "filling"
	if r2 < 0.3 {
		f.Note = "Estimate from the last 7 days; usage is irregular, so treat it as rough"
	}
	return f
}

func Forecasts(ctx context.Context, db *store.DB, now time.Time) ([]Forecast, error) {
	from := now.Add(-7 * 24 * time.Hour)
	used, _, err := QuerySeries(ctx, db, []string{SeriesDiskUsed}, "", from, now)
	if err != nil {
		return nil, err
	}
	total, _, _ := QuerySeries(ctx, db, []string{SeriesDiskTotal}, "", now.Add(-time.Hour), now)
	tot := map[string]float64{}
	for _, t := range total {
		if len(t.Points) > 0 {
			tot[t.Subject] = t.Points[len(t.Points)-1][1]
		}
	}
	out := []Forecast{}
	for _, u := range used {
		var ts, ys []float64
		for _, p := range u.Points {
			ts, ys = append(ts, p[0]), append(ys, p[1])
		}
		if t, ok := tot[u.Subject]; ok && t > 0 {
			out = append(out, ForecastFrom(u.Subject, ts, ys, t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out, nil
}

// ---- maintenance loop ------------------------------------------------------------------

// Maintenance runs rollups and expiry on a schedule.
type Maintenance struct{ Env *Env }

func (m Maintenance) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := Rollup(ctx, m.Env.DB, m.Env.Now()); err != nil {
				m.Env.Log.Warn("rollup failed", "error", err)
			}
			if n++; n%5 == 0 {
				r := Expire(ctx, m.Env.DB, m.Env.Settings.Get(ctx), m.Env.Now())
				if r.QuotaRuns > 0 {
					m.Env.Log.Info("quota enforced", "passes", r.QuotaRuns, "deleted", r.Deleted)
				}
			}
		}
	}
}

var _ = fmt.Sprintf
