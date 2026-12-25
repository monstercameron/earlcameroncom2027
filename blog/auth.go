//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/auth"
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
	MinPassword = 12
	MaxPassword = 256
	sessionTTL  = 30 * 24 * time.Hour
	sessionIdle = 7 * 24 * time.Hour
	totpStep    = 30
	totpDigits  = 6
)

// HashPassword returns an encoded argon2id hash with a random salt.
func HashPassword(pw string) (string, error) {
	if len(pw) < MinPassword {
		return "", fmt.Errorf("the password needs at least %d characters", MinPassword)
	}
	if len(pw) > MaxPassword {
		return "", errors.New("the password is too long")
	}
	return auth.HashPassword(pw)
}

// hashGate bounds concurrent Argon2id verifications so parallel sign-in or
// confirmation attempts cannot spike memory (~64 MiB per call).
var hashGate = make(chan struct{}, 2)

func acquireHash(ctx context.Context) error {
	select {
	case hashGate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// checkPassword compares pw with an encoded argon2id hash in constant time.
// The hash carries its own cost settings, so older ones keep working.
func checkPassword(encoded, pw string) bool {
	if len(pw) > MaxPassword {
		return false
	}
	ok, _, err := auth.VerifyPassword(encoded, pw)
	return err == nil && ok
}

func checkPasswordCtx(ctx context.Context, encoded, pw string) (bool, error) {
	if len(pw) > MaxPassword {
		return false, nil
	}
	if err := acquireHash(ctx); err != nil {
		return false, err
	}
	defer func() { <-hashGate }()
	return checkPassword(encoded, pw), nil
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

// matchTOTP returns the time step the code belongs to (now, or one step
// either side for clock drift) and whether it matched.
func matchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	return auth.VerifyTOTP(TOTPKey(secret), strings.ReplaceAll(strings.TrimSpace(code), " ", ""), now, 0)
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
		_, err = checkPasswordCtx(ctx, dummyHash(), password)
		if err != nil {
			return "", err
		}
		return "", ErrNoAuthor
	}
	if err != nil {
		return "", err
	}
	pwOK, err := checkPasswordCtx(ctx, hash, password)
	if err != nil {
		return "", err
	}
	step, codeOK := matchTOTP(secret, code, now)
	// A code can be used once: replaying the last accepted one fails.
	if !pwOK || !codeOK || step <= last {
		th.fail(now)
		s.noteSignIn(ctx, false, agent)
		return "", ErrBadCredentials
	}
	res, err := s.db.ExecContext(ctx, `UPDATE author SET totp_last_step = ? WHERE id = 1 AND totp_last_step < ?`, step, step)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		th.fail(now)
		s.noteSignIn(ctx, false, agent)
		return "", ErrBadCredentials // a concurrent sign-in used the same code
	}
	th.succeed()
	s.noteSignIn(ctx, true, agent)
	return s.StartSession(ctx, agent)
}

// Try is a time that someone signed in, or gave a wrong password or code.
type Try struct {
	At    time.Time
	OK    bool
	Agent string
}

// noteSignIn keeps the last 200 tries. The throttle bounds how fast they come.
func (s *Store) noteSignIn(ctx context.Context, ok bool, agent string) {
	if len(agent) > 200 {
		agent = agent[:200]
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO sign_ins (at, ok, agent) VALUES (?, ?, ?)`, s.now().Unix(), ok, strings.ToValidUTF8(agent, ""))
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sign_ins WHERE rowid NOT IN (SELECT rowid FROM sign_ins ORDER BY rowid DESC LIMIT 200)`)
}

// Tries are the last times that someone signed in or tried to, latest first.
func (s *Store) Tries(ctx context.Context) ([]Try, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, ok, agent FROM sign_ins ORDER BY rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Try
	for rows.Next() {
		var t Try
		var at int64
		if err := rows.Scan(&at, &t.OK, &t.Agent); err != nil {
			return nil, err
		}
		t.At = time.Unix(at, 0)
		out = append(out, t)
	}
	return out, rows.Err()
}

// Confirm checks the password alone, for someone already signed in.
func (s *Store) Confirm(ctx context.Context, th *Throttle, password string) error {
	now := s.now()
	if _, ok := th.allowed(now); !ok {
		return ErrThrottled
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM author WHERE id = 1`).Scan(&hash); errors.Is(err, sql.ErrNoRows) {
		return ErrNoAuthor
	} else if err != nil {
		return err
	}
	pwOK, err := checkPasswordCtx(ctx, hash, password)
	if err != nil {
		return err
	}
	if !pwOK {
		th.fail(now)
		return ErrBadCredentials
	}
	return nil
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

// Login is one place where the author is signed in.
type Login struct {
	ID      string // of the session, which opens nothing
	Agent   string // what the browser calls itself
	Created time.Time
	Seen    time.Time
	Mine    bool // the one that asks
}

// Logins are the live sessions, the one with this token and then the latest
// first.
func (s *Store) Logins(ctx context.Context, token string) ([]Login, error) {
	now := s.now()
	rows, err := s.db.QueryContext(ctx, `SELECT id_hash, agent, created_at, seen_at FROM sessions WHERE expires_at > ? AND seen_at > ? ORDER BY id_hash = ? DESC, seen_at DESC LIMIT 200`,
		now.Unix(), now.Add(-sessionIdle).Unix(), tokenHash(token))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Login
	for rows.Next() {
		var id []byte
		var l Login
		var made, seen int64
		if err := rows.Scan(&id, &l.Agent, &made, &seen); err != nil {
			return nil, err
		}
		l.ID, l.Created, l.Seen, l.Mine = hex.EncodeToString(id), time.Unix(made, 0), time.Unix(seen, 0), bytes.Equal(id, tokenHash(token))
		out = append(out, l)
	}
	return out, rows.Err()
}

// EndLogin ends the session with this ID, or with "" all but the one with
// this token.
func (s *Store) EndLogin(ctx context.Context, id, token string) error {
	if id == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash != ?`, tokenHash(token))
		return err
	}
	b, err := hex.DecodeString(id)
	if err != nil {
		return ErrNotFound
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, b)
	return err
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
