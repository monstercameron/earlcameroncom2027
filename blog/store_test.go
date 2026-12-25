//go:build !js || !wasm

package blog

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPostsLifecycle(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	draft, err := s.SavePost(ctx, Post{Slug: "hello", Title: "Hello", Body: "# Hi", Tags: NormalizeTags([]string{"Go", "go", "Wasm"})})
	if err != nil {
		t.Fatal(err)
	}
	if !draft.Draft() || len(draft.Tags) != 2 || draft.Tags[0] != "go" {
		t.Fatalf("draft: %+v", draft)
	}
	if _, err := s.PostBySlug(ctx, "hello", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("draft visible to the public: %v", err)
	}
	if list, total, _ := s.Posts(ctx, ListQuery{}); total != 0 || len(list) != 0 {
		t.Fatalf("public list has the draft: %d", total)
	}
	draft.Published = now.Add(-time.Hour)
	pub, err := s.SavePost(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.PostBySlug(ctx, "hello", false)
	if err != nil || got.ID != pub.ID || got.Body != "# Hi" {
		t.Fatalf("published: %+v %v", got, err)
	}
	// Scheduled posts stay hidden until their time.
	if _, err := s.SavePost(ctx, Post{Slug: "later", Title: "Later", Published: now.Add(time.Hour), Tags: []string{"go"}}); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := s.Posts(ctx, ListQuery{Tag: "go"}); total != 1 {
		t.Fatalf("tag list: %d", total)
	}
	if _, total, _ := s.Posts(ctx, ListQuery{WithDrafts: true}); total != 2 {
		t.Fatalf("editor list: %d", total)
	}
	tags, _ := s.Tags(ctx)
	if len(tags) != 2 || tags[0].Tag != "go" || tags[0].Count != 1 {
		t.Fatalf("tags: %+v", tags)
	}
	if _, err := s.SavePost(ctx, Post{Slug: "hello", Title: "Again"}); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("duplicate slug: %v", err)
	}
	if err := s.DeletePost(ctx, pub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PostByID(ctx, pub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

func TestValidate(t *testing.T) {
	for in, want := range map[string]string{
		"Hello, World!":          "hello-world",
		"  Diseño   del sitio  ": "diseno-del-sitio",
		"Go 1.28 — what's new?":  "go-1-28-what-s-new",
		"---":                    "",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
	if err := ValidatePost(Post{Slug: "Bad Slug", Title: ""}); err == nil {
		t.Error("want errors")
	}
	if err := ValidatePost(Post{Slug: "ok", Title: "Ok", Cover: "../etc/passwd"}); err == nil {
		t.Error("cover path accepted")
	}
}

func TestSignIn(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	th := &Throttle{}
	if _, err := s.SignIn(ctx, th, "x", "000000", ""); !errors.Is(err, ErrNoAuthor) {
		t.Fatalf("no author: %v", err)
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	hash, _ := HashPassword("correct horse battery staple")
	secret, _ := NewTOTPSecret()
	if err := s.SetAuthor(ctx, hash, secret); err != nil {
		t.Fatal(err)
	}
	code := totpAt(secret, now.Unix()/totpStep)
	if _, err := s.SignIn(ctx, th, "wrong password!!", code, ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	tok, err := s.SignIn(ctx, th, "correct horse battery staple", code, "test")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Session(ctx, tok); !ok {
		t.Fatal("session not live")
	}
	if l, err := s.Tries(ctx); err != nil || len(l) != 2 || !l[0].OK || l[0].Agent != "test" || l[1].OK {
		t.Fatalf("%+v %v", l, err)
	}
	old, _ := s.StartSession(ctx, "an old phone")
	third, _ := s.StartSession(ctx, "a library")
	l, err := s.Logins(ctx, tok)
	if err != nil || len(l) != 3 || !l[0].Mine || l[0].Agent != "test" || l[1].Mine {
		t.Fatalf("%+v %v", l, err)
	}
	for _, v := range l {
		if v.Agent == "an old phone" {
			_ = s.EndLogin(ctx, v.ID, tok)
		}
	}
	if ok, _ := s.Session(ctx, old); ok {
		t.Fatal("the phone is still signed in")
	}
	_ = s.EndLogin(ctx, "", tok)
	if ok, _ := s.Session(ctx, third); ok {
		t.Fatal("the library is still signed in")
	}
	if ok, _ := s.Session(ctx, tok); !ok {
		t.Fatal("this one was signed out")
	}
	// The same code can't be used twice.
	if _, err := s.SignIn(ctx, th, "correct horse battery staple", code, ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("replayed code: %v", err)
	}
	// Five failures lock sign-in, even with the right answer.
	for range 5 {
		s.SignIn(ctx, th, "nope nope nope", "123456", "")
	}
	now = now.Add(totpStep * time.Second)
	if _, err := s.SignIn(ctx, th, "correct horse battery staple", totpAt(secret, now.Unix()/totpStep), ""); !errors.Is(err, ErrThrottled) {
		t.Fatalf("not throttled: %v", err)
	}
	if err := s.SignOut(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Session(ctx, tok); ok {
		t.Fatal("signed-out session still live")
	}
	// Sessions expire after a week idle.
	now = now.Add(2 * time.Minute)
	th.succeed()
	tok, err = s.SignIn(ctx, th, "correct horse battery staple", totpAt(secret, now.Unix()/totpStep), "")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(8 * 24 * time.Hour)
	if ok, _ := s.Session(ctx, tok); ok {
		t.Fatal("idle session still live")
	}
}

func TestTOTPVectors(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, truncated to 6 digits.
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpAt(secret, unix/totpStep); got != want {
			t.Errorf("T=%d: %s, want %s", unix, got, want)
		}
		if step, ok := matchTOTP(secret, want[:3]+" "+want[3:], time.Unix(unix, 0)); !ok || step != unix/totpStep {
			t.Errorf("T=%d: %s doesn't match (%d, %v)", unix, want, step, ok)
		}
	}
}

func TestAtom(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.SavePost(ctx, Post{Slug: "a", Title: "A & B", Body: "Hi ![x](/blog/img/0123456789abcdef01234567.webp)", Tags: []string{"go"}, Published: now.Add(-time.Hour)})
	s.SavePost(ctx, Post{Slug: "draft", Title: "Draft"})
	out, updated, err := s.Atom(ctx, "https://www.earlcameron.com", "Earl Cameron", 20)
	if err != nil {
		t.Fatal(err)
	}
	x := string(out)
	for _, want := range []string{`<title>A &amp; B</title>`, `https://www.earlcameron.com/blog/a`, `src=&#34;https://www.earlcameron.com/blog/img/`, `<category term="go">`} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
	if strings.Contains(x, "Draft") || !updated.Equal(now) {
		t.Errorf("draft in feed, or updated %v", updated)
	}
}

func TestRSS(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.SavePost(ctx, Post{Slug: "a", Title: "A & B", Body: "Hi ![x](/blog/img/0123456789abcdef01234567.webp)", Tags: []string{"go"}, Published: now.Add(-time.Hour)})
	s.SavePost(ctx, Post{Slug: "draft", Title: "Draft"})
	out, updated, err := s.RSS(ctx, "https://www.earlcameron.com", "Earl Cameron", 20)
	if err != nil {
		t.Fatal(err)
	}
	x := string(out)
	for _, want := range []string{
		`<rss version="2.0"`,
		`href="https://www.earlcameron.com/blog/rss.xml"`,
		`<title>A &amp; B</title>`,
		`<guid isPermaLink="true">https://www.earlcameron.com/blog/a</guid>`,
		`src="https://www.earlcameron.com/blog/img/`,
		`<category>go</category>`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
	if strings.Contains(x, "Draft") || !updated.Equal(now) {
		t.Errorf("draft in feed, or updated %v", updated)
	}
}

func TestSetupTokenExpires(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tok := &SetupToken{now: func() time.Time { return now }}
	v := tok.Issue()
	if !tok.Check(v) || tok.Check(v+"x") {
		t.Fatal("fresh token")
	}
	now = now.Add(SetupTTL + time.Second)
	if tok.Check(v) {
		t.Fatal("expired token still works")
	}
	if _, ok := tok.Secret(v); ok {
		t.Fatal("expired token still gives the secret")
	}
}

// totpAt is RFC 6238 written out, so the tests don't check Werks' code
// against itself.
func totpAt(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff%1_000_000)
}

// A password set before the site used Werks' auth (two threads, not four)
// still signs in.
func TestOldPasswordHash(t *testing.T) {
	const old = "$argon2id$v=19$m=65536,t=3,p=2$45s0wuM3jX3BxONMMujE8g$Urju8EabLYRsTu116H5YFlxkaj04dPuxrzT/lOwJnCg"
	if !checkPassword(old, "correct horse battery staple") {
		t.Error("the old hash no longer matches")
	}
	if checkPassword(old, "correct horse battery stable") || checkPassword("", "correct horse battery staple") {
		t.Error("a wrong password or no hash matched")
	}
}
