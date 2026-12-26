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
	totpStep    = 30
	totpDigits  = 6

	// A session ends a day after the sign-in, or after half a day unused.
	sessionTTL  = 24 * time.Hour
	sessionIdle = 12 * time.Hour

	// TrustTTL is how long a trusted device needs no authenticator code. Its
	// sessions last as long, used or not. Only a new code starts it again.
	TrustTTL = 30 * 24 * time.Hour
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

// guess checks a password, and then whatever ok checks, against the
// throttle. It looks at the throttle once it has its turn at hashGate and
// counts a failure before it gives that up: tries sent all at once would
// otherwise each pass a throttle that none of them had reached yet.
func (s *Store) guess(ctx context.Context, th *Throttle, encoded, pw string, ok func() bool) error {
	if _, open := th.allowed(s.now()); !open {
		return ErrThrottled
	}
	if err := acquireHash(ctx); err != nil {
		return err
	}
	defer func() { <-hashGate }()
	now := s.now()
	if _, open := th.allowed(now); !open {
		return ErrThrottled
	}
	pwOK := checkPassword(encoded, pw)
	if !ok() || !pwOK {
		th.fail(now)
		return ErrBadCredentials
	}
	return nil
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
// replacing any earlier ones, signing out every session and forgetting every
// trusted device.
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
	if err := forgetAll(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// forgetAll ends every session and forgets every trusted device.
func forgetAll(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM trusted_devices`)
	return err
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

// SignIn checks the password and code and, if both match, starts a session
// in a browser that isn't trusted. It returns the cookie value; only its hash
// is stored.
func (s *Store) SignIn(ctx context.Context, th *Throttle, password, code, agent string) (string, error) {
	in, err := s.SignInWithOptions(ctx, th, SignInOptions{Password: password, Code: code, Agent: agent})
	return in.Token, err
}

// SignInOptions is what a browser signs in with.
type SignInOptions struct {
	Password string
	Code     string // from the authenticator; a trusted device may leave it out
	Agent    string // what the browser calls itself
	Device   string // its trusted-device cookie, if it has one
	Session  string // the session it had, which the new one replaces
	Trust    bool   // trust this device from now on, which takes a code
}

// SignedIn is a session that has begun.
type SignedIn struct {
	Token   string    // the session cookie's value
	Expires time.Time // when the session ends, however much it is used
	Trusted bool      // it belongs to a trusted device
	Device  string    // a new trusted-device cookie's value, or "" to leave that cookie alone
}

// SignInWithOptions checks the password, and the code unless the browser is a
// trusted device that leaves it out, and starts a session. A wrong code is
// refused from a trusted device too.
func (s *Store) SignInWithOptions(ctx context.Context, th *Throttle, o SignInOptions) (SignedIn, error) {
	now := s.now()
	o.Code = strings.TrimSpace(o.Code)
	var hash string
	var secret []byte
	var last int64
	err := s.db.QueryRowContext(ctx, `SELECT password_hash, totp_secret, totp_last_step FROM author WHERE id = 1`).Scan(&hash, &secret, &last)
	if errors.Is(err, sql.ErrNoRows) {
		if _, open := th.allowed(now); !open {
			return SignedIn{}, ErrThrottled
		}
		if _, err = checkPasswordCtx(ctx, dummyHash(), o.Password); err != nil {
			return SignedIn{}, err
		}
		return SignedIn{}, ErrNoAuthor
	}
	if err != nil {
		return SignedIn{}, err
	}
	var device TrustedDeviceInfo
	var trusted bool
	if o.Code == "" {
		if device, trusted, err = s.TrustedDevice(ctx, o.Device); err != nil {
			return SignedIn{}, err
		}
	}
	var step int64
	err = s.guess(ctx, th, hash, o.Password, func() bool {
		if o.Code == "" {
			return trusted
		}
		var ok bool
		step, ok = matchTOTP(secret, o.Code, now)
		return ok && step > last // a code works once: the last one again fails
	})
	if errors.Is(err, ErrBadCredentials) {
		s.noteSignIn(ctx, false, o.Agent)
	}
	if err != nil {
		return SignedIn{}, err
	}
	in, err := s.begin(ctx, o, func(tx *sql.Tx) (int64, error) {
		if o.Code == "" {
			// The device may have been revoked while the password was checked.
			return device.ID, one(tx.ExecContext(ctx, `UPDATE trusted_devices SET last_used_at = ? WHERE id = ? AND expires_at > ?`, now.Unix(), device.ID, now.Unix()))
		}
		// Another sign-in may have used the code, or a reset changed the password.
		return 0, one(tx.ExecContext(ctx, `UPDATE author SET totp_last_step = ? WHERE id = 1 AND totp_last_step < ? AND password_hash = ?`, step, step, hash))
	})
	if errors.Is(err, ErrBadCredentials) {
		th.fail(now)
		s.noteSignIn(ctx, false, o.Agent)
	}
	if err != nil {
		return SignedIn{}, err
	}
	th.succeed()
	s.noteSignIn(ctx, true, o.Agent)
	return in, nil
}

// one is ErrBadCredentials unless a statement changed a row.
func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrBadCredentials
	}
	return nil
}

// Try is a time that someone signed in, or gave a wrong password or code.
type Try struct {
	At    time.Time
	OK    bool
	Agent string
}

// shortAgent is as much of a browser's name for itself as is kept.
func shortAgent(agent string) string {
	if len(agent) > 200 {
		agent = agent[:200]
	}
	return strings.ToValidUTF8(agent, "")
}

// noteSignIn keeps the last 200 tries. The throttle bounds how fast they come.
func (s *Store) noteSignIn(ctx context.Context, ok bool, agent string) {
	_, _ = s.db.ExecContext(ctx, `INSERT INTO sign_ins (at, ok, agent) VALUES (?, ?, ?)`, s.now().Unix(), ok, shortAgent(agent))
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
	var hash string
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM author WHERE id = 1`).Scan(&hash); errors.Is(err, sql.ErrNoRows) {
		return ErrNoAuthor
	} else if err != nil {
		return err
	}
	return s.guess(ctx, th, hash, password, func() bool { return true })
}

// SpendCode marks a code as used, for the setup, which checks one before
// there is an author to sign in.
func (s *Store) SpendCode(ctx context.Context, code string) error {
	var secret []byte
	if err := s.db.QueryRowContext(ctx, `SELECT totp_secret FROM author WHERE id = 1`).Scan(&secret); err != nil {
		return err
	}
	step, ok := matchTOTP(secret, code, s.now())
	if !ok {
		return ErrBadCredentials
	}
	return one(s.db.ExecContext(ctx, `UPDATE author SET totp_last_step = ? WHERE id = 1 AND totp_last_step < ?`, step, step))
}

// StartSession begins a session in a browser that isn't trusted and returns
// its cookie value. Whoever calls it has checked who asks.
func (s *Store) StartSession(ctx context.Context, agent string) (string, error) {
	in, err := s.StartSessionWithOptions(ctx, SignInOptions{Agent: agent})
	return in.Token, err
}

// StartSessionWithOptions is StartSession for a browser that may ask to be
// trusted. Whoever calls it has checked the password and a code.
func (s *Store) StartSessionWithOptions(ctx context.Context, o SignInOptions) (SignedIn, error) {
	return s.begin(ctx, o, nil)
}

// begin starts a session in one transaction with check, which has the last
// word on whether it may and names the trusted device that signs in without a
// code, if one does.
func (s *Store) begin(ctx context.Context, o SignInOptions, check func(*sql.Tx) (int64, error)) (SignedIn, error) {
	token, err := newToken()
	if err != nil {
		return SignedIn{}, err
	}
	now := s.now()
	in := SignedIn{Token: token, Expires: now.Add(sessionTTL)}
	idle := sessionIdle
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SignedIn{}, err
	}
	defer tx.Rollback()
	var device int64
	if check != nil {
		if device, err = check(tx); err != nil {
			return SignedIn{}, err
		}
	}
	switch {
	case device != 0:
		// The password alone never makes the 30 days longer.
		var until int64
		if err := tx.QueryRowContext(ctx, `SELECT expires_at FROM trusted_devices WHERE id = ?`, device).Scan(&until); err != nil {
			return SignedIn{}, err
		}
		in.Trusted, in.Expires, idle = true, time.Unix(until, 0).UTC(), TrustTTL
	case o.Trust:
		if in.Device, err = newToken(); err != nil {
			return SignedIn{}, err
		}
		in.Trusted, in.Expires, idle = true, now.Add(TrustTTL), TrustTTL
		// The new cookie replaces the one that the browser had.
		if err := revokeDevices(ctx, tx, `token_hash = ?`, tokenHash(o.Device)); err != nil {
			return SignedIn{}, err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO trusted_devices (token_hash, agent, created_at, last_used_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			tokenHash(in.Device), shortAgent(o.Agent), now.Unix(), now.Unix(), in.Expires.Unix())
		if err != nil {
			return SignedIn{}, err
		}
		if device, err = res.LastInsertId(); err != nil {
			return SignedIn{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ? OR expires_at <= ? OR seen_at <= ? - idle_seconds`, tokenHash(o.Session), now.Unix(), now.Unix()); err != nil {
		return SignedIn{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions (id_hash, created_at, seen_at, expires_at, agent, idle_seconds, device_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tokenHash(token), now.Unix(), now.Unix(), in.Expires.Unix(), shortAgent(o.Agent), int64(idle/time.Second), device); err != nil {
		return SignedIn{}, err
	}
	return in, tx.Commit()
}

// newToken is a cookie value: 32 random bytes.
func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Session reports whether a cookie value is a live session, and refreshes
// its last-seen time (at most once a minute).
func (s *Store) Session(ctx context.Context, token string) (bool, error) {
	_, ok, err := s.SessionInfo(ctx, token)
	return ok, err
}

// SessionInfo is what a live session is allowed.
type SessionInfo struct {
	Trusted bool // it belongs to a trusted device
	Expires time.Time
}

// SessionInfo is Session, with how long the session lasts.
func (s *Store) SessionInfo(ctx context.Context, token string) (SessionInfo, bool, error) {
	if token == "" || len(token) > 64 {
		return SessionInfo{}, false, nil
	}
	now := s.now().Unix()
	var seen, until, device int64
	err := s.db.QueryRowContext(ctx, `SELECT seen_at, expires_at, device_id FROM sessions WHERE id_hash = ? AND expires_at > ? AND seen_at > ? - idle_seconds`,
		tokenHash(token), now, now).Scan(&seen, &until, &device)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionInfo{}, false, nil
	}
	if err != nil {
		return SessionInfo{}, false, err
	}
	if now-seen > 60 {
		_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET seen_at = ? WHERE id_hash = ?`, now, tokenHash(token))
	}
	return SessionInfo{Trusted: device != 0, Expires: time.Unix(until, 0).UTC()}, true, nil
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
	rows, err := s.db.QueryContext(ctx, `SELECT id_hash, agent, created_at, seen_at FROM sessions WHERE expires_at > ? AND seen_at > ? - idle_seconds ORDER BY id_hash = ? DESC, seen_at DESC LIMIT 200`,
		now.Unix(), now.Unix(), tokenHash(token))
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

// ResetAuthor removes the author, every session and every trusted device, so
// the next start offers setup again (for a lost password or authenticator).
func (s *Store) ResetAuthor(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := forgetAll(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM author`); err != nil {
		return err
	}
	return tx.Commit()
}
