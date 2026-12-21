//go:build !js || !wasm

package blog

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

// Sign-in is a password plus a code from an authenticator app (TOTP,
// RFC 6238: SHA-1, 6 digits, 30 seconds). There is one author.

// ErrBadCredentials is the only sign-in failure a visitor ever sees: it
// doesn't say whether the password or the code was wrong.
var ErrBadCredentials = errors.New("blog: the password or code is wrong")

// ErrThrottled is returned while sign-in is locked after repeated failures.
var ErrThrottled = errors.New("blog: too many attempts")

// ErrNoAuthor is returned before the author has been set up.
var ErrNoAuthor = errors.New("blog: no author yet")

const (
	MinPassword    = 12
	MaxPassword    = 256
	sessionTTL     = 30 * 24 * time.Hour
	sessionIdle    = 7 * 24 * time.Hour
	totpStep       = 30
	totpDigits     = 6
	argonTime      = 3
	argonMemoryKiB = 64 * 1024
	argonThreads   = 2
	argonKeyLen    = 32
)

// HashPassword returns an encoded argon2id hash with a random salt.
func HashPassword(pw string) (string, error) {
	if len(pw) < MinPassword {
		return "", fmt.Errorf("the password needs at least %d characters", MinPassword)
	}
	if len(pw) > MaxPassword {
		return "", errors.New("the password is too long")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemoryKiB, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// checkPassword compares pw with an encoded argon2id hash in constant time.
func checkPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(pw) > MaxPassword {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash makes a failed lookup cost the same as a real password check.
var dummyHash = sync.OnceValue(func() string { h, _ := HashPassword("not-the-password-0000"); return h })

// NewTOTPSecret returns 20 random bytes for an authenticator.
func NewTOTPSecret() ([]byte, error) {
	b := make([]byte, 20)
	_, err := rand.Read(b)
	return b, err
}

// TOTPKey is the secret as people type it into an authenticator app.
func TOTPKey(secret []byte) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
}

// TOTPURI is the otpauth:// address an authenticator app scans.
func TOTPURI(secret []byte, issuer, account string) string {
	v := url.Values{}
	v.Set("secret", TOTPKey(secret))
	v.Set("issuer", issuer)
	v.Set("algorithm", "SHA1")
	v.Set("digits", strconv.Itoa(totpDigits))
	v.Set("period", strconv.Itoa(totpStep))
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
}

func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, code%1_000_000)
}

// matchTOTP returns the time step the code belongs to (now, or one step
// either side for clock drift) and whether it matched.
func matchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	step := now.Unix() / totpStep
	for _, s := range []int64{step, step - 1, step + 1} {
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, s)), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}

// HasAuthor reports whether setup has been done.
func (s *Store) HasAuthor(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM author`).Scan(&n)
	return n > 0, err
}

// SetAuthor stores the author's password hash and authenticator secret,
// replacing any earlier ones and signing out every session.
func (s *Store) SetAuthor(ctx context.Context, passwordHash string, totpSecret []byte) error {
	now := s.now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO author (id, password_hash, totp_secret, totp_last_step, created_at, updated_at)
		VALUES (1, ?, ?, 0, ?, ?) ON CONFLICT(id) DO UPDATE SET password_hash = excluded.password_hash,
		totp_secret = excluded.totp_secret, totp_last_step = 0, updated_at = excluded.updated_at`,
		passwordHash, totpSecret, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	return tx.Commit()
}

// Throttle slows down password guessing: after 5 failures in 15 minutes
// sign-in waits, doubling up to 15 minutes. It is global rather than per
// address, because there is one account and an attacker can change address.
type Throttle struct {
	mu       sync.Mutex
	fails    []time.Time
	until    time.Time
	lockouts int
}

func (t *Throttle) allowed(now time.Time) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now.Before(t.until) {
		return t.until.Sub(now), false
	}
	return 0, true
}

func (t *Throttle) fail(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	keep := t.fails[:0]
	for _, f := range t.fails {
		if now.Sub(f) < 15*time.Minute {
			keep = append(keep, f)
		}
	}
	t.fails = append(keep, now)
	if len(t.fails) >= 5 {
		t.lockouts++
		wait := min(time.Minute<<min(t.lockouts-1, 4), 15*time.Minute)
		t.until = now.Add(wait)
		t.fails = t.fails[:0]
	}
}

func (t *Throttle) succeed() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fails, t.lockouts, t.until = nil, 0, time.Time{}
}

// RetryAfter is how long sign-in stays locked, if it is.
func (t *Throttle) RetryAfter(now time.Time) time.Duration {
	d, _ := t.allowed(now)
	return d
}

// SignIn checks the password and code and, if both match, starts a session.
// It returns the cookie value; only its hash is stored.
func (s *Store) SignIn(ctx context.Context, th *Throttle, password, code, agent string) (string, error) {
	now := s.now()
	if _, ok := th.allowed(now); !ok {
		return "", ErrThrottled
	}
	var hash string
	var secret []byte
	var last int64
	err := s.db.QueryRowContext(ctx, `SELECT password_hash, totp_secret, totp_last_step FROM author WHERE id = 1`).Scan(&hash, &secret, &last)
	if errors.Is(err, sql.ErrNoRows) {
		checkPassword(dummyHash(), password)
		return "", ErrNoAuthor
	}
	if err != nil {
		return "", err
	}
	pwOK := checkPassword(hash, password)
	step, codeOK := matchTOTP(secret, code, now)
	// A code can be used once: replaying the last accepted one fails.
	if !pwOK || !codeOK || step <= last {
		th.fail(now)
		return "", ErrBadCredentials
	}
	res, err := s.db.ExecContext(ctx, `UPDATE author SET totp_last_step = ? WHERE id = 1 AND totp_last_step < ?`, step, step)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		th.fail(now)
		return "", ErrBadCredentials // a concurrent sign-in used the same code
	}
	th.succeed()
	return s.StartSession(ctx, agent)
}

// StartSession begins a session and returns its cookie value.
func (s *Store) StartSession(ctx context.Context, agent string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	if len(agent) > 200 {
		agent = agent[:200]
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (id_hash, created_at, seen_at, expires_at, agent) VALUES (?, ?, ?, ?, ?)`,
		tokenHash(token), now.Unix(), now.Unix(), now.Add(sessionTTL).Unix(), agent)
	if err != nil {
		return "", err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ? OR seen_at < ?`, now.Unix(), now.Add(-sessionIdle).Unix())
	return token, nil
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Session reports whether a cookie value is a live session, and refreshes
// its last-seen time (at most once a minute).
func (s *Store) Session(ctx context.Context, token string) (bool, error) {
	if token == "" || len(token) > 64 {
		return false, nil
	}
	now := s.now().Unix()
	var seen int64
	err := s.db.QueryRowContext(ctx, `SELECT seen_at FROM sessions WHERE id_hash = ? AND expires_at > ? AND seen_at > ?`,
		tokenHash(token), now, now-int64(sessionIdle/time.Second)).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if now-seen > 60 {
		_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET seen_at = ? WHERE id_hash = ?`, now, tokenHash(token))
	}
	return true, nil
}

// SignOut ends one session.
func (s *Store) SignOut(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, tokenHash(token))
	return err
}

// SignOutEverywhere ends every session.
func (s *Store) SignOutEverywhere(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions`)
	return err
}

// SetupToken is a one-time code, printed in the server log at start while
// there is no author, that unlocks /admin/setup for SetupTTL. It lives in
// memory only.
type SetupToken struct {
	mu      sync.Mutex
	token   string
	secret  []byte    // the authenticator secret offered with this token
	expires time.Time // zero means it never expires (tests)
	now     func() time.Time
}

// SetupTTL is how long a setup link works.
const SetupTTL = time.Hour

// Issue makes a new token and returns it.
func (t *SetupToken) Issue() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	secret, _ := NewTOTPSecret()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.token = base64.RawURLEncoding.EncodeToString(b)
	t.secret = secret
	t.expires = t.clock().Add(SetupTTL)
	return t.token
}

func (t *SetupToken) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// Check compares in constant time; it never matches when no token is set.
func (t *SetupToken) Check(v string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token == "" || (!t.expires.IsZero() && t.clock().After(t.expires)) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(t.token), []byte(v)) == 1
}

// Spend clears the token after a successful setup.
func (t *SetupToken) Spend() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.token, t.secret = "", nil
}

// Secret is the authenticator secret that goes with a valid token.
func (t *SetupToken) Secret(token string) ([]byte, bool) {
	if !t.Check(token) {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.secret...), true
}

// MatchTOTP checks a code against a secret that isn't stored yet (setup).
func MatchTOTP(secret []byte, code string, now time.Time) bool {
	_, ok := matchTOTP(secret, code, now)
	return ok
}

// ResetAuthor removes the author and every session, so the next start
// offers setup again (for a lost password or authenticator).
func (s *Store) ResetAuthor(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM author`)
	return err
}
