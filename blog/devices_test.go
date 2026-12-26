//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testPassword = "correct horse battery staple"
	// Its hash, at next to no cost: the real one takes seconds with -race.
	// TestSignIn has that.
	testHash = "$argon2id$v=19$m=64,t=1,p=1$MDEyMzQ1Njc4OWFiY2RlZg$aq42HBL+IPAitHspChw/8mx5JRX2jFDkTmlsBskwH/0"
)

// testOwner is a store with an author, a clock and codes that go with it.
type testOwner struct {
	*Store
	t      *testing.T
	th     *Throttle
	secret []byte
	clock  time.Time
}

func newTestOwner(t *testing.T) *testOwner {
	t.Helper()
	o := &testOwner{Store: testStore(t), t: t, th: &Throttle{}, clock: time.Unix(1_800_000_000, 0).UTC()}
	o.now = func() time.Time { return o.clock }
	o.author()
	return o
}

func (o *testOwner) author() {
	o.t.Helper()
	var err error
	if o.secret, err = NewTOTPSecret(); err != nil {
		o.t.Fatal(err)
	}
	if err := o.SetAuthor(o.t.Context(), testHash, o.secret); err != nil {
		o.t.Fatal(err)
	}
}

func (o *testOwner) pass(d time.Duration) { o.clock = o.clock.Add(d) }

// code is a fresh one: the clock moves on, because each works once.
func (o *testOwner) code() string {
	o.pass(totpStep * time.Second)
	return totpAt(o.secret, o.clock.Unix()/totpStep)
}

func (o *testOwner) in(opts SignInOptions) SignedIn {
	o.t.Helper()
	if opts.Password == "" {
		opts.Password = testPassword
	}
	got, err := o.SignInWithOptions(o.t.Context(), o.th, opts)
	if err != nil {
		o.t.Fatalf("sign-in: %v", err)
	}
	return got
}

func (o *testOwner) live(token string) bool {
	o.t.Helper()
	ok, err := o.Session(o.t.Context(), token)
	if err != nil {
		o.t.Fatal(err)
	}
	return ok
}

func (o *testOwner) trusted(token string) bool {
	o.t.Helper()
	_, ok, err := o.TrustedDevice(o.t.Context(), token)
	if err != nil {
		o.t.Fatal(err)
	}
	return ok
}

func TestUntrustedSession(t *testing.T) {
	o := newTestOwner(t)
	in := o.in(SignInOptions{Code: o.code()})
	if in.Trusted || in.Device != "" || !in.Expires.Equal(o.clock.Add(24*time.Hour)) {
		t.Fatalf("%+v", in)
	}
	idle := in.Token
	o.pass(12*time.Hour - time.Second)
	if !o.live(idle) {
		t.Fatal("ended before 12 hours without use")
	}
	o.pass(11 * time.Hour) // used just now, so it isn't idle
	if !o.live(idle) {
		t.Fatal("ended before 24 hours")
	}
	o.pass(time.Hour + time.Second)
	if o.live(idle) {
		t.Fatal("still there after 24 hours of use")
	}
	idle = o.in(SignInOptions{Code: o.code()}).Token
	o.pass(12 * time.Hour)
	if o.live(idle) {
		t.Fatal("still there after 12 hours without use")
	}
	if l, err := o.Logins(t.Context(), ""); err != nil || len(l) != 0 {
		t.Fatalf("dead sessions listed: %+v, %v", l, err)
	}
}

func TestTrustedDevice(t *testing.T) {
	o := newTestOwner(t)
	ctx := t.Context()

	// Trust takes the code as well as the password.
	if _, err := o.SignInWithOptions(ctx, o.th, SignInOptions{Password: testPassword, Trust: true}); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("trusted without a code: %v", err)
	}
	first := o.in(SignInOptions{Code: o.code(), Trust: true, Agent: "laptop"})
	until := o.clock.Add(30 * 24 * time.Hour)
	if !first.Trusted || len(first.Device) != 43 || first.Device == first.Token || !first.Expires.Equal(until) {
		t.Fatalf("%+v", first)
	}
	var stored []byte
	if err := o.db.QueryRow(`SELECT token_hash FROM trusted_devices`).Scan(&stored); err != nil || !bytes.Equal(stored, tokenHash(first.Device)) {
		t.Fatalf("stored %x, %v", stored, err)
	}

	// The session outlasts the old week without use, to the last second.
	o.pass(20 * 24 * time.Hour)
	if !o.live(first.Token) {
		t.Fatal("signed out after 20 idle days")
	}
	// The password alone is enough, and never moves the end.
	second := o.in(SignInOptions{Device: first.Device, Trust: true, Session: first.Token})
	if !second.Trusted || second.Device != "" || !second.Expires.Equal(until) {
		t.Fatalf("a password moved the end: %+v, want %v", second, until)
	}
	if o.live(first.Token) {
		t.Error("the session that this one replaced is still there")
	}
	d, ok, err := o.TrustedDevice(ctx, first.Device)
	if err != nil || !ok || !d.ExpiresAt.Equal(until) || !d.LastUsedAt.Equal(o.clock) {
		t.Fatalf("%+v, %v, %v", d, ok, err)
	}

	// A wrong code isn't overlooked because the device is trusted.
	if _, err := o.SignInWithOptions(ctx, o.th, SignInOptions{Password: testPassword, Code: "000000", Device: first.Device}); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("wrong code from a trusted device: %v", err)
	}
	// A code without the box is an ordinary session, and the trust stays as it was.
	plain := o.in(SignInOptions{Code: o.code(), Device: first.Device})
	if plain.Trusted || plain.Device != "" || !plain.Expires.Equal(o.clock.Add(24*time.Hour)) || !o.trusted(first.Device) {
		t.Fatalf("%+v", plain)
	}

	// A code and the box start 30 new days with a new cookie; the old one is void.
	again := o.in(SignInOptions{Code: o.code(), Trust: true, Device: first.Device})
	if again.Device == "" || again.Device == first.Device || !again.Expires.Equal(o.clock.Add(TrustTTL)) {
		t.Fatalf("%+v", again)
	}
	if o.trusted(first.Device) || o.live(second.Token) {
		t.Error("the replaced device still opens something")
	}

	// After 30 days it takes a code again, whatever was used in between.
	o.pass(TrustTTL - time.Second)
	last := o.in(SignInOptions{Device: again.Device})
	o.pass(time.Second)
	if o.live(last.Token) || o.live(again.Token) || o.trusted(again.Device) {
		t.Fatal("something outlived the 30 days")
	}
	if _, err := o.SignInWithOptions(ctx, o.th, SignInOptions{Password: testPassword, Device: again.Device}); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("after 30 days: %v", err)
	}
	var left int
	if err := o.db.QueryRow(`SELECT COUNT(*) FROM trusted_devices`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d expired rows left, %v", left, err)
	}
}

func TestTrustedDeviceIsThrottled(t *testing.T) {
	o := newTestOwner(t)
	device := o.in(SignInOptions{Code: o.code(), Trust: true}).Device
	for range 5 {
		if _, err := o.SignInWithOptions(t.Context(), o.th, SignInOptions{Password: "not the password", Device: device, Agent: "guess"}); !errors.Is(err, ErrBadCredentials) {
			t.Fatal(err)
		}
	}
	if _, err := o.SignInWithOptions(t.Context(), o.th, SignInOptions{Password: testPassword, Device: device}); !errors.Is(err, ErrThrottled) {
		t.Fatalf("the right password while locked: %v", err)
	}
	tries, err := o.Tries(t.Context())
	if err != nil || len(tries) != 6 || tries[0].OK || tries[0].Agent != "guess" {
		t.Fatalf("not all noted: %+v, %v", tries, err)
	}
	for _, bad := range []string{"", "x", strings.Repeat("a", 65), strings.Repeat("A", 43)} {
		if o.trusted(bad) {
			t.Errorf("%q is trusted", bad)
		}
	}
}

func TestRevokeTrustedDevices(t *testing.T) {
	o := newTestOwner(t)
	ctx := t.Context()
	a := o.in(SignInOptions{Code: o.code(), Trust: true, Agent: "a"})
	b := o.in(SignInOptions{Code: o.code(), Trust: true, Agent: "b"})
	plain := o.in(SignInOptions{Code: o.code(), Agent: "library"})
	list, err := o.ListTrustedDevices(ctx, a.Device)
	if err != nil || len(list) != 2 || !list[0].Current || list[0].Agent != "a" || list[1].Current {
		t.Fatalf("%+v, %v", list, err)
	}
	if err := o.RevokeTrustedDevice(ctx, list[1].ID); err != nil {
		t.Fatal(err)
	}
	if o.trusted(b.Device) || o.live(b.Token) {
		t.Fatal("a revoked device still opens something")
	}
	if !o.trusted(a.Device) || !o.live(a.Token) || !o.live(plain.Token) {
		t.Fatal("revoking one device touched another")
	}
	// The one that revokes itself stays, on an ordinary session's terms.
	if ok, err := o.DetachSession(ctx, plain.Token, 0); ok || err != nil {
		t.Fatalf("detached an ordinary session: %v, %v", ok, err)
	}
	if ok, err := o.DetachSession(ctx, a.Token, list[0].ID); !ok || err != nil {
		t.Fatalf("%v, %v", ok, err)
	}
	if err := o.RevokeAllTrustedDevices(ctx); err != nil {
		t.Fatal(err)
	}
	info, ok, err := o.SessionInfo(ctx, a.Token)
	if err != nil || !ok || info.Trusted || !info.Expires.Equal(o.clock.Add(24*time.Hour)) || o.trusted(a.Device) {
		t.Fatalf("%+v, %v, %v", info, ok, err)
	}
	c := o.in(SignInOptions{Code: o.code(), Trust: true})
	if err := o.ForgetTrustedDevice(ctx, c.Device); err != nil || o.trusted(c.Device) || o.live(c.Token) {
		t.Fatalf("not forgotten: %v", err)
	}
}

func TestNewAuthorForgetsDevices(t *testing.T) {
	for name, change := range map[string]func(*testOwner) error{
		"SetAuthor":   func(o *testOwner) error { o.author(); return nil },
		"ResetAuthor": func(o *testOwner) error { return o.ResetAuthor(context.Background()) },
	} {
		o := newTestOwner(t)
		in := o.in(SignInOptions{Code: o.code(), Trust: true})
		if err := change(o); err != nil {
			t.Fatal(err)
		}
		if o.live(in.Token) || o.trusted(in.Device) {
			t.Errorf("%s: the old device or session still opens something", name)
		}
	}
}

// A code that set the editor up is spent.
func TestSpendCode(t *testing.T) {
	o := newTestOwner(t)
	code := o.code()
	if err := o.SpendCode(t.Context(), code); err != nil {
		t.Fatal(err)
	}
	if _, err := o.SignIn(t.Context(), o.th, testPassword, code, ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("the code worked twice: %v", err)
	}
}

// Tries sent all at once can't get past the throttle by asking before any of
// them has failed.
func TestThrottleHoldsAgainstParallelTries(t *testing.T) {
	o := newTestOwner(t)
	for name, try := range map[string]func(*Throttle) error{
		"SignIn": func(th *Throttle) error {
			_, err := o.SignIn(t.Context(), th, "not the password", "000000", "")
			return err
		},
		"Confirm": func(th *Throttle) error { return o.Confirm(t.Context(), th, "not the password") },
	} {
		th := &Throttle{}
		errs := make([]error, 24)
		// Nobody gets a turn until all of them have been let in.
		hashGate <- struct{}{}
		hashGate <- struct{}{}
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { errs[i] = try(th) })
		}
		time.Sleep(300 * time.Millisecond)
		<-hashGate
		<-hashGate
		wg.Wait()
		checked := 0
		for _, err := range errs {
			if errors.Is(err, ErrBadCredentials) {
				checked++
			} else if !errors.Is(err, ErrThrottled) {
				t.Fatal(name, err)
			}
		}
		// Five, and the one that may share the gate with the fifth.
		if checked < 5 || checked > 6 {
			t.Errorf("%s: %d passwords checked at once, want 5 or 6", name, checked)
		}
	}
}

// A database from before trusted devices keeps its sessions, on the terms
// they began with.
func TestSessionsSurviveTheUpdate(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for _, q := range []string{
		`ALTER TABLE sessions DROP COLUMN idle_seconds`,
		`ALTER TABLE sessions DROP COLUMN device_id`,
		`DROP TABLE trusted_devices`,
		`DELETE FROM schema_version WHERE v = 5`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO sessions (id_hash, created_at, seen_at, expires_at, agent) VALUES (?, ?, ?, ?, 'old')`,
		tokenHash("old"), now-6*86400, now-6*86400, now+24*86400); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for range 2 { // and again: opening it twice changes nothing more
		if s, err = Open(dir); err != nil {
			t.Fatalf("%s: %v", filepath.Base(dir), err)
		}
		if ok, err := s.Session(t.Context(), "old"); !ok || err != nil {
			t.Fatalf("the update signed the owner out: %v", err)
		}
		if _, err := s.ListTrustedDevices(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}
