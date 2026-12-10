package collectors

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/helper"
)

// SecurityEvent is INS-008. These are sensitive; the source defaults to off.
type SecurityEvent struct {
	Time   int64  `json:"time"`
	Kind   string `json:"kind"` // login_ok | login_fail
	User   string `json:"user"`
	Source string `json:"source"`
	Method string `json:"method,omitempty"`
}

type Security struct{}

func (Security) Name() string             { return "security" }
func (Security) OptIn() string            { return "security" }
func (Security) Interval() time.Duration  { return 5 * time.Minute }
func (Security) Platform() (bool, string) { return Linux() }
func (Security) Storage() Storage         { return Storage{Tables: []string{"security_events"}} }

var (
	acceptedRe = regexp.MustCompile(`Accepted (\S+) for (\S+) from (\S+) port`)
	failedRe   = regexp.MustCompile(`Failed (\S+) for (?:invalid user )?(\S+) from (\S+) port`)
	invalidRe  = regexp.MustCompile(`Invalid user (\S*) from (\S+)`)
)

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ParseAuthLine extracts a security event from a journal (short-unix) or
// classic syslog auth line.
func ParseAuthLine(line string, year int, loc *time.Location) (SecurityEvent, bool) {
	var ts int64
	rest := line
	if i := strings.IndexByte(line, ' '); i > 0 {
		if f, err := strconv.ParseFloat(line[:i], 64); err == nil {
			ts = int64(f)
			rest = line[i+1:]
		}
	}
	if ts == 0 && len(line) > 15 {
		if t, err := time.ParseInLocation("Jan _2 15:04:05", line[:15], loc); err == nil {
			ts = time.Date(year, t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc).Unix()
			rest = line[16:]
		}
	}
	if ts == 0 {
		return SecurityEvent{}, false
	}
	if m := acceptedRe.FindStringSubmatch(rest); m != nil {
		return SecurityEvent{Time: ts, Kind: "login_ok", Method: clip(m[1], 32), User: clip(m[2], 64), Source: clip(m[3], 64)}, true
	}
	if m := failedRe.FindStringSubmatch(rest); m != nil {
		return SecurityEvent{Time: ts, Kind: "login_fail", Method: clip(m[1], 32), User: clip(m[2], 64), Source: clip(m[3], 64)}, true
	}
	if m := invalidRe.FindStringSubmatch(rest); m != nil {
		return SecurityEvent{Time: ts, Kind: "login_fail", Method: "invalid user", User: clip(m[1], 64), Source: clip(m[2], 64)}, true
	}
	return SecurityEvent{}, false
}

func (Security) Collect(ctx context.Context, env *Env) error {
	if env.Helper == nil || !env.Helper.Available() {
		return errors.New("the privileged helper is not running; the auth log is read through it")
	}
	var since int64
	_ = env.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(ts),0) FROM security_events`).Scan(&since)
	if since == 0 {
		since = env.Now().Add(-7 * 24 * time.Hour).Unix()
	}
	var res struct {
		Lines []string `json:"lines"`
	}
	if err := env.Helper.Call(ctx, helper.OpReadAuth, helper.AuthParams{Since: since - 1, Limit: 5000}, &res); err != nil {
		return err
	}
	now := env.Now()
	for _, l := range res.Lines {
		if ev, ok := ParseAuthLine(l, now.Year(), time.Local); ok {
			_, _ = env.DB.ExecContext(ctx, `INSERT OR IGNORE INTO security_events(ts,kind,user,source,method) VALUES(?,?,?,?,?)`, ev.Time, ev.Kind, ev.User, ev.Source, ev.Method)
		}
	}
	return nil
}

// SecuritySummary is what the Security page shows.
type SecuritySummary struct {
	Logins      []SecurityEvent `json:"recentLogins"`
	Failures24h []SourceCount   `json:"failures24h"`
	Failures7d  []SourceCount   `json:"failures7d"`
}

type SourceCount struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
}

func Summarise(ctx context.Context, env *Env) (SecuritySummary, error) {
	s := SecuritySummary{Logins: []SecurityEvent{}, Failures24h: []SourceCount{}, Failures7d: []SourceCount{}}
	rows, err := env.DB.QueryContext(ctx, `SELECT ts,kind,user,source,method FROM security_events WHERE kind='login_ok' ORDER BY ts DESC LIMIT 25`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var e SecurityEvent
		if rows.Scan(&e.Time, &e.Kind, &e.User, &e.Source, &e.Method) == nil {
			s.Logins = append(s.Logins, e)
		}
	}
	rows.Close()
	count := func(since int64) []SourceCount {
		out := []SourceCount{}
		r, err := env.DB.QueryContext(ctx, `SELECT source,COUNT(*) c FROM security_events WHERE kind='login_fail' AND ts>=? GROUP BY source ORDER BY c DESC LIMIT 20`, since)
		if err != nil {
			return out
		}
		defer r.Close()
		for r.Next() {
			var sc SourceCount
			if r.Scan(&sc.Source, &sc.Count) == nil {
				out = append(out, sc)
			}
		}
		return out
	}
	now := env.Now()
	s.Failures24h = count(now.Add(-24 * time.Hour).Unix())
	s.Failures7d = count(now.Add(-7 * 24 * time.Hour).Unix())
	return s, nil
}
