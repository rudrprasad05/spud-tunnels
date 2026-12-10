// Package auth implements owner authentication: Argon2id passwords, RFC 6238
// TOTP, recovery codes, server-side sessions with CSRF tokens, rate limiting
// and the hub's signed proxy assertion (SRS §5.3).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"

	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
)

const credKey = "owner"

// Credentials is the fleet-shared owner credential record (sealed at rest).
type Credentials struct {
	PasswordHash   string   `json:"passwordHash"`
	TOTPSecret     string   `json:"totpSecret"`
	RecoveryHashes []string `json:"recoveryHashes"`
	Epoch          uint64   `json:"epoch"`
	UpdatedAt      int64    `json:"updatedAt"`
}

var ErrNotInitialised = errors.New("owner credentials are not set up; run `spudshell init`")

const (
	aTime    = 2
	aMemory  = 19 * 1024
	aThreads = 1
	aKeyLen  = 32
)

func HashSecret(secret string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	h := argon2.IDKey([]byte(secret), salt, aTime, aMemory, aThreads, aKeyLen)
	return fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", aMemory, aTime, aThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(h))
}

func VerifySecret(encoded, secret string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[2], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[3])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[4])
	if err1 != nil || err2 != nil || m > 1<<20 || t > 10 {
		return false
	}
	got := argon2.IDKey([]byte(secret), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

const recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newRecoveryCode() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	var sb strings.Builder
	for i, v := range b {
		if i == 5 {
			sb.WriteByte('-')
		}
		sb.WriteByte(recoveryAlphabet[int(v)%len(recoveryAlphabet)])
	}
	return sb.String()
}

func normaliseRecovery(c string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(c), " ", ""))
}

// Setup is everything shown once at `init`.
type Setup struct {
	TOTPSecret    string   `json:"totpSecret"`
	OtpauthURL    string   `json:"otpauthUrl"`
	RecoveryCodes []string `json:"recoveryCodes"`
}

const MinPasswordLength = 12

// Manager owns credential lifecycle on one device.
type Manager struct {
	db     *store.DB
	recs   *records.Store
	Issuer string
	Now    func() time.Time
}

func NewManager(db *store.DB, r *records.Store) *Manager {
	return &Manager{db: db, recs: r, Issuer: "Spudshell", Now: time.Now}
}

func (m *Manager) Get(ctx context.Context) (Credentials, error) {
	r, err := m.recs.Get(ctx, records.KindOwnerCredentials, credKey)
	if errors.Is(err, records.ErrNotFound) {
		return Credentials{}, ErrNotInitialised
	}
	if err != nil {
		return Credentials{}, err
	}
	var c Credentials
	if err := json.Unmarshal(r.Value, &c); err != nil {
		return Credentials{}, err
	}
	return c, nil
}

func (m *Manager) Initialised(ctx context.Context) bool {
	_, err := m.Get(ctx)
	return err == nil
}

func generateTOTP(issuer, account string) (*otp.Key, error) {
	return totp.Generate(totp.GenerateOpts{Issuer: issuer, AccountName: account, Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1, SecretSize: 20})
}

// Create writes fresh credentials (init, `auth reset`, and credential
// changes). The epoch always increases, which invalidates every session.
func (m *Manager) Create(ctx context.Context, password, account string) (Setup, error) {
	if len(password) < MinPasswordLength {
		return Setup{}, fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	key, err := generateTOTP(m.Issuer, account)
	if err != nil {
		return Setup{}, err
	}
	return m.write(ctx, password, key.Secret(), key.URL())
}

func (m *Manager) write(ctx context.Context, password, secret, url string) (Setup, error) {
	var epoch uint64 = 1
	if old, err := m.Get(ctx); err == nil {
		epoch = old.Epoch + 1
	}
	codes := make([]string, 10)
	hashes := make([]string, 10)
	for i := range codes {
		codes[i] = newRecoveryCode()
		hashes[i] = HashSecret(normaliseRecovery(codes[i]))
	}
	c := Credentials{PasswordHash: HashSecret(password), TOTPSecret: secret, RecoveryHashes: hashes, Epoch: epoch, UpdatedAt: m.Now().Unix()}
	if _, err := m.recs.Put(ctx, records.KindOwnerCredentials, credKey, c); err != nil {
		return Setup{}, err
	}
	return Setup{TOTPSecret: secret, OtpauthURL: url, RecoveryCodes: codes}, nil
}

// ChangePassword keeps TOTP and regenerates recovery codes.
func (m *Manager) ChangePassword(ctx context.Context, newPassword string) (Setup, error) {
	if len(newPassword) < MinPasswordLength {
		return Setup{}, fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	old, err := m.Get(ctx)
	if err != nil {
		return Setup{}, err
	}
	return m.write(ctx, newPassword, old.TOTPSecret, "")
}

var (
	ErrInvalid = errors.New("invalid credentials")
)

// totpStep returns the matching 30-second step within ±1, or false.
func (m *Manager) totpStep(secret, code string) (int64, bool) {
	now := m.Now()
	for _, off := range []int64{0, -1, 1} {
		t := now.Add(time.Duration(off) * 30 * time.Second)
		want, err := totp.GenerateCodeCustom(secret, t, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(strings.TrimSpace(code))) == 1 {
			return t.Unix() / 30, true
		}
	}
	return 0, false
}

// Verify checks password plus either a TOTP code or a recovery code. The
// second factor is single use: a TOTP step cannot be replayed within its
// window, and a recovery code is removed (which propagates fleet-wide).
func (m *Manager) Verify(ctx context.Context, password, code string) (usedRecovery bool, err error) {
	c, err := m.Get(ctx)
	if err != nil {
		return false, err
	}
	pwOK := VerifySecret(c.PasswordHash, password)
	code = strings.TrimSpace(code)
	if len(code) == 6 && isDigits(code) {
		step, ok := m.totpStep(c.TOTPSecret, code)
		if !ok || !pwOK {
			return false, ErrInvalid
		}
		if !m.markStep(ctx, step) {
			return false, ErrInvalid // replay
		}
		return false, nil
	}
	norm := normaliseRecovery(code)
	for i, h := range c.RecoveryHashes {
		if VerifySecret(h, norm) && pwOK {
			c.RecoveryHashes = append(append([]string{}, c.RecoveryHashes[:i]...), c.RecoveryHashes[i+1:]...)
			c.UpdatedAt = m.Now().Unix()
			if _, err := m.recs.Put(ctx, records.KindOwnerCredentials, credKey, c); err != nil {
				return true, err
			}
			return true, nil
		}
	}
	return false, ErrInvalid
}

// VerifyPassword checks the password only (re-authentication, AUTH-005).
func (m *Manager) VerifyPassword(ctx context.Context, password string) bool {
	c, err := m.Get(ctx)
	return err == nil && VerifySecret(c.PasswordHash, password)
}

func (m *Manager) markStep(ctx context.Context, step int64) bool {
	db := m.db
	_, _ = db.ExecContext(ctx, `DELETE FROM totp_used WHERE step < ?`, step-10)
	res, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO totp_used(step) VALUES(?)`, step)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
