package collectors

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Check is SVC-002 / SVC-004. Definitions live on the device that runs them.
type Check struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // http | tcp | tls
	Target   string `json:"target"`
	Interval int    `json:"intervalSeconds"`
	Timeout  int    `json:"timeoutSeconds"`
	Expect   string `json:"expect,omitempty"`
	WarnDays int    `json:"warnDays"`
	FailDays int    `json:"failDays"`
	Enabled  bool   `json:"enabled"`
}

// Result states.
const (
	ResultFail = 0
	ResultOK   = 1
	ResultWarn = 2
)

type CheckResult struct {
	CheckID   string   `json:"checkId"`
	Time      int64    `json:"time"`
	State     string   `json:"state"` // passing | warning | failing
	LatencyMs int64    `json:"latencyMs"`
	Detail    string   `json:"detail"`
	Value     *float64 `json:"value,omitempty"` // days left for tls
}

func ValidateCheck(c *Check) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len(c.Name) > 80 {
		return errors.New("a check needs a name (up to 80 characters)")
	}
	switch c.Type {
	case "http":
		u, err := url.Parse(c.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("an HTTP check needs a full http:// or https:// URL")
		}
	case "tcp":
		if _, _, err := net.SplitHostPort(c.Target); err != nil {
			return errors.New("a TCP check needs host:port")
		}
	case "tls":
		h, _, err := net.SplitHostPort(c.Target)
		if err != nil || h == "" {
			return errors.New("a certificate check needs host:port")
		}
	default:
		return errors.New("check type must be http, tcp or tls")
	}
	if c.Interval == 0 {
		c.Interval = 60
	}
	if c.Interval < 10 || c.Interval > 86400 {
		return errors.New("interval must be between 10 seconds and 24 hours")
	}
	if c.Timeout == 0 {
		c.Timeout = 5
	}
	if c.Timeout < 1 || c.Timeout > 60 {
		return errors.New("timeout must be between 1 and 60 seconds")
	}
	if c.Type == "tls" {
		if c.WarnDays == 0 {
			c.WarnDays = 21
		}
		if c.FailDays == 0 {
			c.FailDays = 7
		}
		if c.FailDays >= c.WarnDays {
			return errors.New("the failure threshold must be lower than the warning threshold")
		}
	}
	if c.Type == "http" && c.Expect != "" {
		if _, _, err := parseExpect(c.Expect); err != nil {
			return err
		}
	}
	return nil
}

// parseExpect understands "200", "2xx" and an optional "body:text".
func parseExpect(e string) (status string, body string, err error) {
	for _, part := range strings.Fields(e) {
		if b, ok := strings.CutPrefix(part, "body:"); ok {
			body = b
			continue
		}
		if len(part) == 3 && (part[1:] == "xx" || isNum(part)) {
			status = part
			continue
		}
		return "", "", fmt.Errorf("unrecognised expectation %q (use 200, 2xx or body:text)", part)
	}
	return status, body, nil
}

func isNum(s string) bool { _, err := strconv.Atoi(s); return err == nil }

// RunCheck executes one check now.
func RunCheck(ctx context.Context, c Check, now time.Time) CheckResult {
	r := CheckResult{CheckID: c.ID, Time: now.Unix(), State: "failing"}
	timeout := time.Duration(c.Timeout) * time.Second
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	switch c.Type {
	case "tcp":
		conn, err := (&net.Dialer{}).DialContext(cctx, "tcp", c.Target)
		if err != nil {
			r.Detail = shortErr(err)
		} else {
			conn.Close()
			r.State, r.Detail = "passing", "Connected"
		}
	case "http":
		status, body, _ := parseExpect(c.Expect)
		if status == "" {
			status = "2xx"
		}
		cl := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequestWithContext(cctx, "GET", c.Target, nil)
		req.Header.Set("User-Agent", "spudshell-check/1")
		resp, err := cl.Do(req)
		if err != nil {
			r.Detail = shortErr(err)
			break
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		code := strconv.Itoa(resp.StatusCode)
		okStatus := code == status || (strings.HasSuffix(status, "xx") && code[:1] == status[:1])
		switch {
		case !okStatus:
			r.Detail = "Status " + code + ", expected " + status
		case body != "" && !strings.Contains(string(b), body):
			r.Detail = "Response did not contain the expected text"
		default:
			r.State, r.Detail = "passing", "Status "+code
		}
	case "tls":
		host, _, _ := net.SplitHostPort(c.Target)
		d := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{InsecureSkipVerify: true, ServerName: host}}
		conn, err := d.DialContext(cctx, "tcp", c.Target)
		if err != nil {
			r.Detail = shortErr(err)
			break
		}
		defer conn.Close()
		st := conn.(*tls.Conn).ConnectionState()
		if len(st.PeerCertificates) == 0 {
			r.Detail = "No certificate presented"
			break
		}
		leaf := st.PeerCertificates[0]
		days := time.Until(leaf.NotAfter).Hours() / 24
		r.Value = &days
		pool := x509.NewCertPool()
		for _, ic := range st.PeerCertificates[1:] {
			pool.AddCert(ic)
		}
		_, verr := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: pool})
		switch {
		case verr != nil:
			r.Detail = "Certificate chain is not valid for " + host + ": " + shortErr(verr)
		case days <= float64(c.FailDays):
			r.Detail = fmt.Sprintf("Certificate expires in %.0f days", days)
		case days <= float64(c.WarnDays):
			r.State, r.Detail = "warning", fmt.Sprintf("Certificate expires in %.0f days", days)
		default:
			r.State, r.Detail = "passing", fmt.Sprintf("Valid for %.0f more days", days)
		}
	}
	r.LatencyMs = time.Since(start).Milliseconds()
	return r
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s) > 120 {
		s = s[i+2:]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func stateInt(s string) int {
	switch s {
	case "passing":
		return ResultOK
	case "warning":
		return ResultWarn
	}
	return ResultFail
}

// StateName converts a stored result back.
func StateName(v int) string {
	switch v {
	case ResultOK:
		return "passing"
	case ResultWarn:
		return "warning"
	}
	return "failing"
}

// Checks runs the owner's configured checks (SVC-002).
type Checks struct{}

func (Checks) Name() string             { return "checks" }
func (Checks) OptIn() string            { return "services" }
func (Checks) Interval() time.Duration  { return 10 * time.Second }
func (Checks) Platform() (bool, string) { return Always() }
func (Checks) Storage() Storage         { return Storage{Tables: []string{"check_results"}} }

func ListChecks(ctx context.Context, env *Env) ([]Check, error) {
	rows, err := env.DB.QueryContext(ctx, `SELECT id,name,type,target,interval_s,timeout_s,expect,warn_days,fail_days,enabled FROM checks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Check{}
	for rows.Next() {
		var c Check
		var en int
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Target, &c.Interval, &c.Timeout, &c.Expect, &c.WarnDays, &c.FailDays, &en); err != nil {
			return nil, err
		}
		c.Enabled = en == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

func StoreResult(ctx context.Context, env *Env, r CheckResult) {
	var v any
	if r.Value != nil {
		v = *r.Value
	}
	_, _ = env.DB.ExecContext(ctx, `INSERT INTO check_results(check_id,ts,ok,latency_ms,detail,value) VALUES(?,?,?,?,?,?)`, r.CheckID, r.Time, stateInt(r.State), r.LatencyMs, r.Detail, v)
}

func (Checks) Collect(ctx context.Context, env *Env) error {
	list, err := ListChecks(ctx, env)
	if err != nil {
		return err
	}
	now := env.Now()
	for _, c := range list {
		if !c.Enabled {
			continue
		}
		var last int64
		_ = env.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(ts),0) FROM check_results WHERE check_id=?`, c.ID).Scan(&last)
		if now.Unix()-last < int64(c.Interval) {
			continue
		}
		StoreResult(ctx, env, RunCheck(ctx, c, now))
	}
	return nil
}

// LatestResults returns the newest result per check.
func LatestResults(ctx context.Context, env *Env) (map[string]CheckResult, error) {
	rows, err := env.DB.QueryContext(ctx, `SELECT r.check_id,r.ts,r.ok,r.latency_ms,r.detail,r.value FROM check_results r
		JOIN (SELECT check_id,MAX(ts) m FROM check_results GROUP BY check_id) x ON x.check_id=r.check_id AND x.m=r.ts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CheckResult{}
	for rows.Next() {
		var r CheckResult
		var ok int
		var v *float64
		if err := rows.Scan(&r.CheckID, &r.Time, &ok, &r.LatencyMs, &r.Detail, &v); err != nil {
			return nil, err
		}
		r.State, r.Value = StateName(ok), v
		out[r.CheckID] = r
	}
	return out, rows.Err()
}
