package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/store"
)

// Sessions are server-side. The cookie carries a random ID; only its hash is
// stored (AUTH-008).
type Sessions struct {
	db       *store.DB
	Idle     time.Duration
	Absolute time.Duration
	Now      func() time.Time
}

func NewSessions(db *store.DB) *Sessions {
	return &Sessions{db: db, Idle: 12 * time.Hour, Absolute: 7 * 24 * time.Hour, Now: time.Now}
}

type Session struct {
	IDHash string
	CSRF   string
	Epoch  uint64
}

func hashID(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:])
}

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Create returns the cookie value (shown once) and the session.
func (s *Sessions) Create(ctx context.Context, epoch uint64, source string) (string, Session, error) {
	id := randToken(32)
	sess := Session{IDHash: hashID(id), CSRF: randToken(24), Epoch: epoch}
	now := s.Now().Unix()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions(id_hash,csrf,epoch,created_at,last_seen,source) VALUES(?,?,?,?,?,?)`, sess.IDHash, sess.CSRF, epoch, now, now, source)
	return id, sess, err
}

var ErrNoSession = errors.New("no valid session")

// Lookup validates a cookie value against idle/absolute lifetimes and the
// current credential epoch (older epochs are invalid, AUTH-005).
func (s *Sessions) Lookup(ctx context.Context, cookie string, currentEpoch uint64) (Session, error) {
	if cookie == "" {
		return Session{}, ErrNoSession
	}
	h := hashID(cookie)
	var sess Session
	var created, last int64
	err := s.db.QueryRowContext(ctx, `SELECT csrf,epoch,created_at,last_seen FROM sessions WHERE id_hash=?`, h).Scan(&sess.CSRF, &sess.Epoch, &created, &last)
	if err != nil {
		return Session{}, ErrNoSession
	}
	now := s.Now()
	if sess.Epoch < currentEpoch || now.Sub(time.Unix(created, 0)) > s.Absolute || now.Sub(time.Unix(last, 0)) > s.Idle {
		_ = s.Delete(ctx, cookie)
		return Session{}, ErrNoSession
	}
	sess.IDHash = h
	if now.Unix()-last > 60 {
		_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET last_seen=? WHERE id_hash=?`, now.Unix(), h)
	}
	return sess, nil
}

func (s *Sessions) Delete(ctx context.Context, cookie string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash=?`, hashID(cookie))
	return err
}

func (s *Sessions) DeleteAll(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions`)
}

func CSRFEqual(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ---- Rate limiting --------------------------------------------------------

// Limiter applies progressive delay per source and per device, never a
// permanent lockout (AUTH-006).
type Limiter struct {
	db  *store.DB
	Now func() time.Time
}

func NewLimiter(db *store.DB) *Limiter { return &Limiter{db: db, Now: time.Now} }

const window = 15 * time.Minute

func (l *Limiter) failures(ctx context.Context, source string) int {
	var n int
	since := l.Now().Add(-window).Unix()
	if source == "" {
		_ = l.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_attempts WHERE ok=0 AND ts>=?`, since).Scan(&n)
	} else {
		_ = l.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_attempts WHERE ok=0 AND ts>=? AND source=?`, since, source).Scan(&n)
	}
	return n
}

func delayFor(n, free int) time.Duration {
	if n <= free {
		return 0
	}
	d := time.Second << uint(min(n-free-1, 9))
	if d > 5*time.Minute {
		d = 5 * time.Minute
	}
	return d
}

// Check returns how long the caller must wait before another attempt.
func (l *Limiter) Check(ctx context.Context, source string) time.Duration {
	perSource := delayFor(l.failures(ctx, source), 3)
	perDevice := delayFor(l.failures(ctx, ""), 10)
	d := max(perSource, perDevice)
	if d == 0 {
		return 0
	}
	var last int64
	_ = l.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(ts),0) FROM login_attempts WHERE ok=0`).Scan(&last)
	wait := time.Unix(last, 0).Add(d).Sub(l.Now())
	if wait < 0 {
		return 0
	}
	return wait
}

func (l *Limiter) Record(ctx context.Context, source string, ok bool) {
	v := 0
	if ok {
		v = 1
	}
	_, _ = l.db.ExecContext(ctx, `INSERT INTO login_attempts(ts,source,ok) VALUES(?,?,?)`, l.Now().Unix(), source, v)
	_, _ = l.db.ExecContext(ctx, `DELETE FROM login_attempts WHERE ts < ?`, l.Now().Add(-24*time.Hour).Unix())
}

// ---- Hub assertion --------------------------------------------------------

// Assertion is attached by the hub to every proxied request. The target
// verifies the hub is a paired peer, the signature, freshness and the epoch
// (architecture §5).
type Assertion struct {
	SessionHash string `json:"sid"`
	Epoch       uint64 `json:"epoch"`
	HubID       string `json:"hub"`
	Expires     int64  `json:"exp"`
	Nonce       string `json:"nonce"`
}

func (a Assertion) bytes() []byte {
	return []byte(fmt.Sprintf("spudshell-assert-v1\x00%s\x00%d\x00%s\x00%d\x00%s", a.SessionHash, a.Epoch, a.HubID, a.Expires, a.Nonce))
}

// SignAssertion returns "payload.signature" (both base64url).
func SignAssertion(hub *identity.Device, sessionHash string, epoch uint64, now time.Time) (string, error) {
	a := Assertion{SessionHash: sessionHash, Epoch: epoch, HubID: hub.ID, Expires: now.Add(30 * time.Second).Unix(), Nonce: randToken(12)}
	sig, err := hub.Sign(a.bytes())
	if err != nil {
		return "", err
	}
	p, _ := json.Marshal(a)
	return base64.RawURLEncoding.EncodeToString(p) + "." + sig, nil
}

var ErrAssertion = errors.New("invalid owner assertion")

// VerifyAssertion checks signature and freshness. hubKey resolves the hub's
// pinned public key. The returned assertion's epoch must be compared by the
// caller with the local credential epoch.
func VerifyAssertion(token string, hubKey func(id string) (string, bool), now time.Time) (Assertion, error) {
	var payload, sig string
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			payload, sig = token[:i], token[i+1:]
			break
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || sig == "" {
		return Assertion{}, ErrAssertion
	}
	var a Assertion
	if json.Unmarshal(raw, &a) != nil {
		return Assertion{}, ErrAssertion
	}
	pub, ok := hubKey(a.HubID)
	if !ok || !identity.Verify(pub, a.bytes(), sig) {
		return Assertion{}, ErrAssertion
	}
	if now.Unix() > a.Expires || a.Expires-now.Unix() > 120 {
		return Assertion{}, ErrAssertion
	}
	return a, nil
}
