// Package notify delivers alert emails (ALR, M6). The fleet-wide email
// configuration is a sealed, replicated record, so every device can send its
// own alerts. Delivery goes through the Notifier interface: Resend over HTTPS
// in production, a log notifier in development and a fake in tests.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
)

// Message is one email.
type Message struct {
	Subject string
	Text    string
}

type Notifier interface {
	Send(ctx context.Context, m Message) error
}

// ---- configuration --------------------------------------------------------------

const recordKey = "default"

// Config is the fleet-wide alert email configuration.
type Config struct {
	Enabled  bool     `json:"enabled"`
	APIKey   string   `json:"apiKey"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	DailyCap int      `json:"dailyCap"`
	// MinSeverity is warning or critical.
	MinSeverity string `json:"minSeverity"`
}

// Public is the configuration without the secret, for the UI.
type Public struct {
	Enabled     bool     `json:"enabled"`
	HasKey      bool     `json:"hasKey"`
	KeyHint     string   `json:"keyHint,omitempty"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	DailyCap    int      `json:"dailyCap"`
	MinSeverity string   `json:"minSeverity"`
}

func (c Config) Public() Public {
	p := Public{Enabled: c.Enabled, HasKey: c.APIKey != "", From: c.From, To: c.To, DailyCap: c.DailyCap, MinSeverity: c.MinSeverity}
	if p.To == nil {
		p.To = []string{}
	}
	if len(c.APIKey) > 8 {
		p.KeyHint = "…" + c.APIKey[len(c.APIKey)-4:]
	}
	return p
}

func defaults() Config { return Config{DailyCap: 50, MinSeverity: "warning", To: []string{}} }

// Load reads the replicated configuration.
func Load(ctx context.Context, recs *records.Store) Config {
	c := defaults()
	r, err := recs.Get(ctx, records.KindAlertEmail, recordKey)
	if err == nil {
		_ = json.Unmarshal(r.Value, &c)
	}
	if c.DailyCap <= 0 {
		c.DailyCap = 50
	}
	if c.MinSeverity == "" {
		c.MinSeverity = "warning"
	}
	return c
}

// Validate checks a configuration before it is saved.
func (c Config) Validate() error {
	if c.From != "" {
		if _, err := mail.ParseAddress(c.From); err != nil {
			return errors.New("the sender address is not valid")
		}
	}
	if len(c.To) > 5 {
		return errors.New("use at most 5 recipients")
	}
	for _, t := range c.To {
		if _, err := mail.ParseAddress(t); err != nil {
			return fmt.Errorf("%q is not a valid email address", t)
		}
	}
	if c.Enabled && (c.APIKey == "" || c.From == "" || len(c.To) == 0) {
		return errors.New("an API key, a sender and at least one recipient are required to turn email alerts on")
	}
	if len(c.APIKey) > 200 || strings.ContainsAny(c.APIKey, " \r\n\t") {
		return errors.New("the API key is not valid")
	}
	if c.DailyCap < 1 || c.DailyCap > 1000 {
		return errors.New("the daily cap must be between 1 and 1000")
	}
	if c.MinSeverity != "warning" && c.MinSeverity != "critical" {
		return errors.New("minimum severity must be warning or critical")
	}
	return nil
}

// Save stores a new version of the configuration (replicated to all peers).
func Save(ctx context.Context, recs *records.Store, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	_, err := recs.Put(ctx, records.KindAlertEmail, recordKey, c)
	return err
}

// ---- Resend -----------------------------------------------------------------------

// Resend sends through the Resend HTTPS API (no SDK).
type Resend struct {
	APIKey, From string
	To           []string
	Endpoint     string
	Client       *http.Client
}

func (r Resend) Send(ctx context.Context, m Message) error {
	ep := r.Endpoint
	if ep == "" {
		ep = "https://api.resend.com/emails"
	}
	cl := r.Client
	if cl == nil {
		cl = &http.Client{Timeout: 20 * time.Second}
	}
	body, _ := json.Marshal(map[string]any{"from": r.From, "to": r.To, "subject": m.Subject, "text": m.Text})
	req, err := http.NewRequestWithContext(ctx, "POST", ep, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "spudshell-alerts")
	resp, err := cl.Do(req)
	if err != nil {
		return errors.New("could not reach the email service")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &SendError{Status: resp.StatusCode, Msg: msg}
	}
	return nil
}

// SendError is an error answer from the email service. 4xx other than 429 is
// permanent (bad key or address) and is not retried.
type SendError struct {
	Status int
	Msg    string
}

func (e *SendError) Error() string {
	return fmt.Sprintf("the email service refused the message (%d): %s", e.Status, e.Msg)
}

func permanent(err error) bool {
	var se *SendError
	return errors.As(err, &se) && se.Status >= 400 && se.Status < 500 && se.Status != 429
}

// LogNotifier writes messages to the log (development).
type LogNotifier struct{ Log *slog.Logger }

func (l LogNotifier) Send(ctx context.Context, m Message) error {
	l.Log.Info("DEV EMAIL (not sent)", "subject", m.Subject, "text", m.Text)
	return nil
}

// ---- dispatcher ----------------------------------------------------------------

// Event is an incident transition to deliver.
type Event struct {
	Device   string
	Rule     string
	Subject  string
	Severity string // info | warning | critical
	Kind     string // opened | resolved | changed
	Message  string
	Since    int64
}

// Delivery is the state shown in the UI and diagnostics.
type Delivery struct {
	State      string `json:"state"` // not-configured | disabled | ok | failing | capped
	Note       string `json:"note"`
	LastSentAt int64  `json:"lastSentAt,omitempty"`
	LastError  string `json:"lastError,omitempty"`
	SentToday  int    `json:"sentToday"`
}

type Dispatcher struct {
	Recs *records.Store
	DB   *store.DB
	Log  *slog.Logger
	Now  func() time.Time
	// NotifierFor builds the notifier for a configuration. Tests replace it.
	NotifierFor func(Config) Notifier
	// Backoff between delivery attempts.
	Backoff []time.Duration

	mu sync.Mutex
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Dispatcher) notifier(c Config) Notifier {
	if d.NotifierFor != nil {
		return d.NotifierFor(c)
	}
	if os.Getenv("SPUDSHELL_DEV_NOTIFIER") == "1" {
		return LogNotifier{Log: d.Log}
	}
	return Resend{APIKey: c.APIKey, From: c.From, To: c.To}
}

func sevRank(s string) int {
	switch s {
	case "critical":
		return 2
	case "warning":
		return 1
	}
	return 0
}

// Format builds the email for an event. Secrets never appear: the message is
// the incident text the UI already shows.
func Format(e Event) Message {
	state := "ALERT"
	if e.Kind == "resolved" {
		state = "RESOLVED"
	}
	subj := fmt.Sprintf("[Spudshell] %s %s: %s", state, e.Device, e.Message)
	if len(subj) > 160 {
		subj = subj[:157] + "..."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s on %s\n\n%s\n\n", state, e.Device, e.Message)
	fmt.Fprintf(&b, "Rule: %s\n", e.Rule)
	if e.Subject != "" {
		fmt.Fprintf(&b, "Subject: %s\n", e.Subject)
	}
	fmt.Fprintf(&b, "Severity: %s\n", e.Severity)
	if e.Since > 0 {
		fmt.Fprintf(&b, "Since: %s\n", time.Unix(e.Since, 0).UTC().Format(time.RFC1123))
	}
	b.WriteString("\nOpen Spudshell on any of your devices for details.\n")
	return Message{Subject: subj, Text: b.String()}
}

// Notify delivers an event in the background, with retries.
func (d *Dispatcher) Notify(ctx context.Context, e Event) {
	cfg := Load(ctx, d.Recs)
	if !cfg.Enabled || cfg.APIKey == "" {
		return
	}
	if e.Kind == "changed" && e.Severity != "critical" {
		return
	}
	if sevRank(e.Severity) < sevRank(cfg.MinSeverity) {
		return
	}
	go d.deliver(cfg, Format(e), false)
}

// Test sends a test message now and returns the result.
func (d *Dispatcher) Test(ctx context.Context, device string) error {
	cfg := Load(ctx, d.Recs)
	if cfg.APIKey == "" || cfg.From == "" || len(cfg.To) == 0 {
		return errors.New("email alerts are not configured")
	}
	m := Message{Subject: "[Spudshell] Test alert from " + device, Text: "This is a test alert from Spudshell on " + device + ".\n\nIf you can read this, alert emails work.\n"}
	err := d.notifier(cfg).Send(ctx, m)
	d.record(err, true)
	return err
}

func (d *Dispatcher) day() string { return d.now().UTC().Format("2006-01-02") }

// take reserves one message from today's cap.
func (d *Dispatcher) take(cap int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	ctx := context.Background()
	day, _ := d.DB.KVGet(ctx, "notify.day")
	n := 0
	if day == d.day() {
		v, _ := d.DB.KVGet(ctx, "notify.count")
		n, _ = strconv.Atoi(v)
	}
	if n >= cap {
		return false
	}
	_ = d.DB.KVSet(ctx, "notify.day", d.day())
	_ = d.DB.KVSet(ctx, "notify.count", strconv.Itoa(n+1))
	return true
}

func (d *Dispatcher) deliver(cfg Config, m Message, test bool) {
	if !d.take(cfg.DailyCap) {
		d.Log.Warn("alert email not sent: daily cap reached", "cap", cfg.DailyCap)
		d.setState("capped", "")
		return
	}
	backoff := d.Backoff
	if backoff == nil {
		backoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute}
	}
	n := d.notifier(cfg)
	var err error
	for i := 0; ; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = n.Send(ctx, m)
		cancel()
		if err == nil || permanent(err) || i >= len(backoff) {
			break
		}
		d.Log.Warn("alert email failed; retrying", "error", err, "in", backoff[i])
		time.Sleep(backoff[i])
	}
	if err != nil {
		d.Log.Error("alert email could not be delivered", "error", err)
	}
	d.record(err, test)
}

func (d *Dispatcher) setState(state, errMsg string) {
	ctx := context.Background()
	cur := d.loadDelivery(ctx)
	cur.State, cur.LastError = state, errMsg
	b, _ := json.Marshal(cur)
	_ = d.DB.KVSet(ctx, "notify.delivery", string(b))
}

func (d *Dispatcher) record(err error, test bool) {
	ctx := context.Background()
	cur := d.loadDelivery(ctx)
	if err != nil {
		cur.State, cur.LastError = "failing", err.Error()
	} else {
		cur.State, cur.LastError, cur.LastSentAt = "ok", "", d.now().Unix()
	}
	b, _ := json.Marshal(cur)
	_ = d.DB.KVSet(ctx, "notify.delivery", string(b))
}

func (d *Dispatcher) loadDelivery(ctx context.Context) Delivery {
	var cur Delivery
	if v, ok := d.DB.KVGet(ctx, "notify.delivery"); ok {
		_ = json.Unmarshal([]byte(v), &cur)
	}
	return cur
}

// Status reports the delivery state for the UI.
func (d *Dispatcher) Status(ctx context.Context) Delivery {
	cfg := Load(ctx, d.Recs)
	cur := d.loadDelivery(ctx)
	if day, _ := d.DB.KVGet(ctx, "notify.day"); day == d.day() {
		v, _ := d.DB.KVGet(ctx, "notify.count")
		cur.SentToday, _ = strconv.Atoi(v)
	}
	switch {
	case cfg.APIKey == "" || len(cfg.To) == 0:
		cur.State, cur.Note = "not-configured", "Set up alert emails in Fleet settings. Incidents are still evaluated and shown."
	case !cfg.Enabled:
		cur.State, cur.Note = "disabled", "Alert emails are turned off in Fleet settings."
	case cur.State == "":
		cur.State, cur.Note = "ok", "Alert emails are on. Nothing has been sent from this device yet."
	case cur.State == "failing":
		cur.Note = "The last alert email from this device failed: " + cur.LastError
	case cur.State == "capped":
		cur.Note = "Today's email cap was reached; further alerts are shown in the UI only."
	default:
		cur.Note = "Alert emails are on."
	}
	return cur
}
