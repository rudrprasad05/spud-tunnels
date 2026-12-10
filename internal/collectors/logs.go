package collectors

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/logx"
)

// LogEntry keeps timestamp, device (added by the API), source and severity
// (LOG-004).
type LogEntry struct {
	Time    string `json:"timestamp"`
	Ts      int64  `json:"ts"` // unix nanoseconds, the pagination key
	Level   string `json:"level,omitempty"`
	Source  string `json:"source"`
	Unit    string `json:"unit,omitempty"`
	Message string `json:"message"`
}

type LogQuery struct {
	Sources   []string // journal, file, docker, agent, security, audit
	Unit      string
	Container string
	File      string
	Levels    []string // debug, info, warning, error, critical
	From, To  time.Time
	Search    string
	Limit     int
	Before    int64 // unix nanoseconds, exclusive
}

type SourceState struct {
	State  State  `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type LogResult struct {
	Entries    []LogEntry             `json:"entries"`
	HasMore    bool                   `json:"hasMore"`
	NextBefore int64                  `json:"nextBefore,omitempty"`
	Sources    map[string]SourceState `json:"sources"`
}

var AllLogSources = []string{"journal", "file", "docker", "agent", "security", "audit"}

func prioLevel(p int) string {
	switch {
	case p <= 2:
		return "critical"
	case p == 3:
		return "error"
	case p == 4:
		return "warning"
	case p <= 6:
		return "info"
	}
	return "debug"
}

var levelWords = []struct {
	re    *regexp.Regexp
	level string
}{
	{regexp.MustCompile(`(?i)\b(fatal|panic|critical|crit|emerg|alert)\b`), "critical"},
	{regexp.MustCompile(`(?i)\b(error|err|fail(ed|ure)?)\b`), "error"},
	{regexp.MustCompile(`(?i)\b(warn(ing)?)\b`), "warning"},
	{regexp.MustCompile(`(?i)\b(debug|trace)\b`), "debug"},
	{regexp.MustCompile(`(?i)\b(info|notice)\b`), "info"},
}

func guessLevel(s string) string {
	if len(s) > 200 {
		s = s[:200]
	}
	for _, w := range levelWords {
		if w.re.MatchString(s) {
			return w.level
		}
	}
	return ""
}

func wantLevel(q LogQuery, l string) bool {
	if len(q.Levels) == 0 {
		return true
	}
	if l == "" {
		return false
	}
	for _, x := range q.Levels {
		if x == l {
			return true
		}
	}
	return false
}

func inRange(q LogQuery, ns int64) bool {
	if !q.From.IsZero() && ns < q.From.UnixNano() {
		return false
	}
	if !q.To.IsZero() && ns > q.To.UnixNano() {
		return false
	}
	return q.Before == 0 || ns < q.Before
}

func matchSearch(q LogQuery, msg, unit string) bool {
	if q.Search == "" {
		return true
	}
	s := strings.ToLower(q.Search)
	return strings.Contains(strings.ToLower(msg), s) || strings.Contains(strings.ToLower(unit), s)
}

func entry(ns int64, level, source, unit, msg string) LogEntry {
	msg = logx.Redact(strings.TrimRight(msg, "\r\n"))
	if len(msg) > 4000 {
		msg = msg[:4000] + "…"
	}
	return LogEntry{Ts: ns, Time: time.Unix(0, ns).UTC().Format(time.RFC3339Nano), Level: level, Source: source, Unit: unit, Message: msg}
}

// QueryLogs filters on the server: severity, time range, source, unit,
// container, search and pagination all happen here (LOG-003).
func QueryLogs(ctx context.Context, env *Env, q LogQuery) LogResult {
	cfg := env.Settings.Get(ctx)
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	res := LogResult{Entries: []LogEntry{}, Sources: map[string]SourceState{}}
	srcs := q.Sources
	if len(srcs) == 0 {
		srcs = AllLogSources
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	add := func(name string, es []LogEntry, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			res.Sources[name] = SourceState{State: Error, Reason: err.Error()}
			return
		}
		res.Sources[name] = SourceState{State: Supported}
		res.Entries = append(res.Entries, es...)
	}
	if !cfg.On("logs") {
		for _, s := range srcs {
			res.Sources[s] = SourceState{State: Disabled, Reason: "Log collection is off for this device"}
		}
		return res
	}
	for _, s := range srcs {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch s {
			case "journal":
				es, err := queryJournal(ctx, q)
				add(s, es, err)
			case "file":
				es, err := queryFiles(q, cfg.LogFiles)
				if len(cfg.LogFiles) == 0 {
					mu.Lock()
					res.Sources[s] = SourceState{State: Unsupported, Reason: "No application log files are configured on this device"}
					mu.Unlock()
					return
				}
				add(s, es, err)
			case "docker":
				if q.Container == "" && len(srcs) > 1 {
					mu.Lock()
					res.Sources[s] = SourceState{State: Supported, Reason: "Pick a container to read its logs"}
					mu.Unlock()
					return
				}
				es, err := queryDocker(ctx, env, q)
				add(s, es, err)
			case "agent":
				es, err := queryDBLogs(ctx, env, q)
				add(s, es, err)
			case "security":
				if !cfg.On("security") {
					mu.Lock()
					res.Sources[s] = SourceState{State: Disabled, Reason: "Security events are off for this device"}
					mu.Unlock()
					return
				}
				es, err := querySecurity(ctx, env, q)
				add(s, es, err)
			case "audit":
				es, err := queryAudit(ctx, env, q)
				add(s, es, err)
			}
		}()
	}
	wg.Wait()
	sort.Slice(res.Entries, func(i, j int) bool { return res.Entries[i].Ts > res.Entries[j].Ts })
	if len(res.Entries) > q.Limit {
		res.Entries = res.Entries[:q.Limit]
		res.HasMore = true
	}
	if res.HasMore && len(res.Entries) > 0 {
		res.NextBefore = res.Entries[len(res.Entries)-1].Ts
	}
	return res
}

// ---- journal ---------------------------------------------------------------

var errJournalDenied = errors.New("The journal is not readable by the Spudshell account. Add it to the systemd-journal group.")

func queryJournal(ctx context.Context, q LogQuery) ([]LogEntry, error) {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return nil, errors.New("journalctl is not available on this host")
	}
	args := []string{"--no-pager", "-o", "json", "-r", "-n", strconv.Itoa(q.Limit * 2)}
	if !q.From.IsZero() {
		args = append(args, "--since", "@"+strconv.FormatInt(q.From.Unix(), 10))
	}
	until := q.To
	if q.Before > 0 {
		if b := time.Unix(0, q.Before); until.IsZero() || b.Before(until) {
			until = b
		}
	}
	if !until.IsZero() {
		args = append(args, "--until", "@"+strconv.FormatInt(until.Unix()+1, 10))
	}
	if q.Unit != "" {
		if !regexp.MustCompile(`^[A-Za-z0-9:_.@\\-]{1,200}$`).MatchString(q.Unit) {
			return nil, errors.New("invalid unit name")
		}
		args = append(args, "-u", q.Unit)
	}
	if q.Search != "" {
		args = append(args, "--case-sensitive=no", "-g", regexp.QuoteMeta(q.Search))
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "journalctl", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		if strings.Contains(stderr.String(), "No journal files") || strings.Contains(stderr.String(), "not seeing messages") {
			return nil, errJournalDenied
		}
		if strings.Contains(stderr.String(), "no matches") {
			return nil, nil
		}
	}
	if len(out) == 0 && strings.Contains(stderr.String(), "not seeing messages from other users") {
		return nil, errJournalDenied
	}
	var es []LogEntry
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	for sc.Scan() {
		var j map[string]any
		if json.Unmarshal(sc.Bytes(), &j) != nil {
			continue
		}
		usec, _ := strconv.ParseInt(fmt.Sprint(j["__REALTIME_TIMESTAMP"]), 10, 64)
		ns := usec * 1000
		msg := ""
		switch m := j["MESSAGE"].(type) {
		case string:
			msg = m
		case []any:
			msg = "(binary message)"
		}
		p := 6
		if ps, ok := j["PRIORITY"].(string); ok {
			p, _ = strconv.Atoi(ps)
		}
		lvl := prioLevel(p)
		unit, _ := j["_SYSTEMD_UNIT"].(string)
		if unit == "" {
			unit, _ = j["SYSLOG_IDENTIFIER"].(string)
		}
		if !inRange(q, ns) || !wantLevel(q, lvl) {
			continue
		}
		es = append(es, entry(ns, lvl, "journal", unit, msg))
	}
	return es, nil
}

// JournalUnits lists units that have journal entries (for the filter).
func JournalUnits(ctx context.Context) []string {
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "journalctl", "-F", "_SYSTEMD_UNIT", "--no-pager").Output()
	if err != nil {
		return []string{}
	}
	var us []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "session-") && !strings.HasPrefix(l, "user@") {
			us = append(us, l)
		}
	}
	sort.Strings(us)
	if len(us) > 300 {
		us = us[:300]
	}
	return us
}

// ---- files -----------------------------------------------------------------

var tsPrefix = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)

func parseTS(line string) (time.Time, bool) {
	m := tsPrefix.FindString(line)
	if m == "" {
		return time.Time{}, false
	}
	m = strings.Replace(strings.Replace(m, ",", ".", 1), " ", "T", 1)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.ParseInLocation(layout, m, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func tailFile(path string, maxBytes int64) ([]string, time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	st, _ := f.Stat()
	if st.Size() > maxBytes {
		_, _ = f.Seek(st.Size()-maxBytes, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	lines := strings.Split(string(b), "\n")
	if st.Size() > maxBytes && len(lines) > 0 {
		lines = lines[1:]
	}
	return lines, st.ModTime(), nil
}

func queryFiles(q LogQuery, files []string) ([]LogEntry, error) {
	var es []LogEntry
	var errs []string
	for _, p := range files {
		if q.File != "" && q.File != p {
			continue
		}
		lines, mtime, err := tailFile(p, 512<<10)
		if err != nil {
			errs = append(errs, p+": "+errors.Unwrap(err).Error())
			continue
		}
		last := mtime
		base := p[strings.LastIndex(p, "/")+1:]
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			ts := last
			if t, ok := parseTS(l); ok {
				ts, last = t, t
			}
			lvl := guessLevel(l)
			ns := ts.UnixNano()
			if !inRange(q, ns) || !wantLevel(q, lvl) || !matchSearch(q, l, base) {
				continue
			}
			es = append(es, entry(ns, lvl, "file", base, l))
		}
	}
	if len(errs) > 0 && len(es) == 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	return es, nil
}

// ---- docker (through the helper) --------------------------------------------

func queryDocker(ctx context.Context, env *Env, q LogQuery) ([]LogEntry, error) {
	if env.Helper == nil || !env.Helper.Available() {
		return nil, errors.New("the privileged helper is not running; Docker logs are read through it")
	}
	if !env.Settings.Get(ctx).On("docker") {
		return nil, errors.New("Docker visibility is off for this device")
	}
	if q.Container == "" {
		return nil, errors.New("choose a container")
	}
	var lines []helper.LogLine
	p := helper.DockerParams{Query: "logs", ID: q.Container, Tail: q.Limit * 2}
	if !q.From.IsZero() {
		p.Since = q.From.Unix()
	}
	if err := env.Helper.Call(ctx, helper.OpDockerQuery, p, &lines); err != nil {
		return nil, err
	}
	var es []LogEntry
	for _, l := range lines {
		t, err := time.Parse(time.RFC3339Nano, l.Time)
		if err != nil {
			continue
		}
		lvl := guessLevel(l.Text)
		if l.Stream == "stderr" && lvl == "" {
			lvl = "error"
		}
		ns := t.UnixNano()
		if !inRange(q, ns) || !wantLevel(q, lvl) || !matchSearch(q, l.Text, q.Container) {
			continue
		}
		es = append(es, entry(ns, lvl, "docker", q.Container, l.Text))
	}
	return es, nil
}

// ---- agent logs, security, audit (device database) -----------------------------

func levelClause(levels []string) (string, []any) {
	if len(levels) == 0 {
		return "", nil
	}
	ph := make([]string, len(levels))
	args := make([]any, len(levels))
	for i, l := range levels {
		ph[i], args[i] = "?", l
	}
	return " AND level IN (" + strings.Join(ph, ",") + ")", args
}

func queryDBLogs(ctx context.Context, env *Env, q LogQuery) ([]LogEntry, error) {
	where, args := "ts>=? AND ts<=?", []any{rangeLo(q) / 1e9, rangeHi(q) / 1e9}
	if q.Before > 0 {
		where += " AND ts<?"
		args = append(args, q.Before/1e9+1)
	}
	lc, la := levelClause(q.Levels)
	where += lc
	args = append(args, la...)
	if q.Search != "" {
		where += ` AND LOWER(message) LIKE ? ESCAPE '\'`
		args = append(args, "%"+strings.ToLower(escapeLike(q.Search))+"%")
	}
	args = append(args, q.Limit)
	rows, err := env.DB.QueryContext(ctx, `SELECT ts,level,source,unit,message FROM logs WHERE `+where+` ORDER BY ts DESC,id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var es []LogEntry
	for rows.Next() {
		var ts int64
		var lvl, src, unit, msg string
		if rows.Scan(&ts, &lvl, &src, &unit, &msg) == nil {
			es = append(es, entry(ts*1e9, lvl, src, unit, msg))
		}
	}
	return es, rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func rangeLo(q LogQuery) int64 {
	if q.From.IsZero() {
		return 0
	}
	return q.From.UnixNano()
}

func rangeHi(q LogQuery) int64 {
	if q.To.IsZero() {
		return time.Now().Add(time.Hour).UnixNano()
	}
	return q.To.UnixNano()
}

func querySecurity(ctx context.Context, env *Env, q LogQuery) ([]LogEntry, error) {
	rows, err := env.DB.QueryContext(ctx, `SELECT ts,kind,user,source,method FROM security_events WHERE ts>=? AND ts<=? ORDER BY ts DESC LIMIT ?`, rangeLo(q)/1e9, rangeHi(q)/1e9, q.Limit*2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var es []LogEntry
	for rows.Next() {
		var ts int64
		var kind, user, src, method string
		if rows.Scan(&ts, &kind, &user, &src, &method) != nil {
			continue
		}
		lvl, msg := "info", fmt.Sprintf("Accepted %s for %s from %s", method, user, src)
		if kind == "login_fail" {
			lvl, msg = "warning", fmt.Sprintf("Failed %s for %s from %s", method, user, src)
		}
		if inRange(q, ts*1e9) && wantLevel(q, lvl) && matchSearch(q, msg, "") {
			es = append(es, entry(ts*1e9, lvl, "security", "auth", msg))
		}
	}
	return es, rows.Err()
}

func queryAudit(ctx context.Context, env *Env, q LogQuery) ([]LogEntry, error) {
	rows, err := env.DB.QueryContext(ctx, `SELECT ts,actor,origin_hub,action,subject,outcome,detail FROM audit_log WHERE ts>=? AND ts<=? ORDER BY id DESC LIMIT ?`, rangeLo(q)/1e9, rangeHi(q)/1e9, q.Limit*2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var es []LogEntry
	for rows.Next() {
		var ts int64
		var actor, hub, action, subject, outcome, detail string
		if rows.Scan(&ts, &actor, &hub, &action, &subject, &outcome, &detail) != nil {
			continue
		}
		msg := fmt.Sprintf("%s %s %s", action, subject, outcome)
		if hub != "" {
			msg += " via " + hub
		}
		if detail != "" {
			msg += " — " + detail
		}
		lvl := "info"
		if outcome != "ok" {
			lvl = "warning"
		}
		if inRange(q, ts*1e9) && wantLevel(q, lvl) && matchSearch(q, msg, actor) {
			es = append(es, entry(ts*1e9, lvl, "audit", actor, msg))
		}
	}
	return es, rows.Err()
}

// ---- the agent's own log sink -------------------------------------------------

// AgentLogSink receives the agent's already-redacted log lines (as an
// io.Writer behind slog) and the logs collector flushes them to the database.
type AgentLogSink struct {
	mu    sync.Mutex
	buf   []LogEntry
	Keep  func() bool // true when log collection is on
	extra io.Writer
}

func NewAgentLogSink(also io.Writer, keep func() bool) *AgentLogSink {
	return &AgentLogSink{extra: also, Keep: keep}
}

func (s *AgentLogSink) Write(p []byte) (int, error) {
	if s.extra != nil {
		_, _ = s.extra.Write(p)
	}
	if s.Keep != nil && !s.Keep() {
		return len(p), nil
	}
	line := strings.TrimRight(string(p), "\n")
	lvl := "info"
	switch {
	case strings.Contains(line, "level=ERROR"):
		lvl = "error"
	case strings.Contains(line, "level=WARN"):
		lvl = "warning"
	case strings.Contains(line, "level=DEBUG"):
		lvl = "debug"
	}
	s.mu.Lock()
	if len(s.buf) < 2000 {
		s.buf = append(s.buf, LogEntry{Ts: time.Now().UnixNano(), Level: lvl, Source: "agent", Unit: "spudshell-agent", Message: line})
	}
	s.mu.Unlock()
	return len(p), nil
}

func (s *AgentLogSink) drain() []LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buf
	s.buf = nil
	return b
}

// LogsCollector persists the agent's own logs (LOG-001, the fourth source).
type LogsCollector struct{ Sink *AgentLogSink }

func (LogsCollector) Name() string             { return "logs" }
func (LogsCollector) OptIn() string            { return "logs" }
func (LogsCollector) Interval() time.Duration  { return 10 * time.Second }
func (LogsCollector) Platform() (bool, string) { return Always() }
func (LogsCollector) Storage() Storage         { return Storage{Tables: []string{"logs"}} }

func (c LogsCollector) Collect(ctx context.Context, env *Env) error {
	es := c.Sink.drain()
	if len(es) == 0 {
		return nil
	}
	tx, err := env.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, e := range es {
		if _, err := tx.ExecContext(ctx, `INSERT INTO logs(ts,source,unit,level,message) VALUES(?,?,?,?,?)`, e.Ts/1e9, e.Source, e.Unit, e.Level, e.Message); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
