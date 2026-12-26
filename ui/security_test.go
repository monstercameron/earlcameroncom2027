//go:build !js || !wasm

package ui

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	mimemultipart "mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/jobs"
)

const (
	ownerPassword = "correct horse battery staple"
	// Its hash, at next to no cost: the real one takes seconds with -race.
	ownerHash = "$argon2id$v=19$m=64,t=1,p=1$MDEyMzQ1Njc4OWFiY2RlZg$aq42HBL+IPAitHspChw/8mx5JRX2jFDkTmlsBskwH/0"
)

// browser keeps cookies as one does, and speaks to the site.
type browser struct {
	t       *testing.T
	h       http.Handler
	agent   string
	cookies map[string]string
	set     map[string]*http.Cookie // by the last answer
}

func newBrowser(t *testing.T, agent string) *browser {
	return &browser{t: t, h: OwnerHint(AdminSession(NewApp().Handler())), agent: agent, cookies: map[string]string{}}
}

func (b *browser) do(r *http.Request) *httptest.ResponseRecorder {
	r.Header.Set("User-Agent", b.agent)
	for k, v := range b.cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	b.set = map[string]*http.Cookie{}
	for _, c := range w.Result().Cookies() {
		b.set[c.Name] = c
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return w
}

func (b *browser) page(path string) string {
	b.t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Accept", "text/html")
	w := b.do(r)
	if w.Code != http.StatusOK {
		b.t.Fatalf("%s: %d", path, w.Code)
	}
	return w.Body.String()
}

// call uses a procedure and returns the status, with the answer in out.
func (b *browser) call(proc string, in, out any) int {
	b.t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		b.t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/_fw/rpc/"+proc, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := b.do(r)
	if out != nil && w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			b.t.Fatalf("%s: %v: %s", proc, err, w.Body)
		}
	}
	return w.Code
}

// testAuthor gives the store an author with a known authenticator. code(0) is
// the one it shows and code(1) the next, which works too; each does so once.
func testAuthor(t *testing.T) (s *blog.Store, code func(step int64) string) {
	t.Helper()
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	secret, err := blog.NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAuthor(t.Context(), ownerHash, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := UseBlog(t.Context(), s, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return s, func(step int64) string { return testCode(secret, step) }
}

func testCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, time.Now().Unix()/30+step)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff%1_000_000)
}

func checkCookie(t *testing.T, c *http.Cookie, name string, age int) {
	t.Helper()
	if c == nil {
		t.Fatalf("%s isn't set", name)
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.MaxAge > age || c.MaxAge < age-120 || !c.Expires.IsZero() {
		t.Errorf("%s: %+v, want MaxAge %d", name, c, age)
	}
}

func TestUntrustedSignInCookies(t *testing.T) {
	_, code := testAuthor(t)
	b := newBrowser(t, "library")
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword}, nil); got != http.StatusUnauthorized || len(b.set) != 0 {
		t.Fatalf("without a code: %d, %v", got, b.set)
	}
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Trust: true}, nil); got != http.StatusUnauthorized || len(b.set) != 0 {
		t.Fatalf("trusted without a code: %d, %v", got, b.set)
	}
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(0)}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	checkCookie(t, b.set[AdminCookie], AdminCookie, 0) // goes when the browser closes
	if b.set[DeviceCookie] != nil {
		t.Error("a device cookie without the box ticked")
	}
	if c := b.set[OwnerCookie]; c == nil || c.MaxAge != 0 || c.HttpOnly {
		t.Errorf("the hint outlives the session: %+v", c)
	}
	// The hint comes back for as long as the session, not longer.
	delete(b.cookies, OwnerCookie)
	b.page("/hub")
	if c := b.set[OwnerCookie]; c == nil || c.MaxAge != 0 {
		t.Errorf("%+v", c)
	}
}

func TestTrustedDeviceSignIn(t *testing.T) {
	const month = 30 * 24 * 3600
	_, code := testAuthor(t)
	b := newBrowser(t, "Mozilla/5.0 (Windows NT 10.0) Chrome/140.0 Safari/537.36")

	page := b.page("/admin/login")
	if !strings.Contains(page, "Trust this device for 30 days") || !strings.Contains(page, `name="code"`) || strings.Contains(page, "This device is trusted until") || regexp.MustCompile(`name="trust"[^>]* checked`).MatchString(page) {
		t.Error("the form doesn't ask for the code, with the box empty")
	}
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(0), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	checkCookie(t, b.set[AdminCookie], AdminCookie, month)
	checkCookie(t, b.set[DeviceCookie], DeviceCookie, month)
	if c := b.set[OwnerCookie]; c == nil || c.MaxAge < month-120 {
		t.Errorf("%+v", c)
	}
	first, device := b.cookies[AdminCookie], b.cookies[DeviceCookie]
	if first == device || len(device) != 43 {
		t.Errorf("device cookie %q", device)
	}

	// Signing out keeps the device, and no more.
	if got := b.call("admin.signOut", struct{}{}, nil); got != http.StatusOK || b.set[AdminCookie].MaxAge >= 0 || b.set[OwnerCookie].MaxAge >= 0 || b.set[DeviceCookie] != nil {
		t.Fatalf("%d, %v", got, b.set)
	}
	if got := b.call("admin.sessions", struct{}{}, nil); got != http.StatusUnauthorized {
		t.Errorf("the device alone is signed in: %d", got)
	}
	var st AdminStatus
	if b.call("admin.state", struct{}{}, &st); !st.TrustedDevice || st.SignedIn || st.TrustedUntil == "" {
		t.Fatalf("%+v", st)
	}
	page = b.page("/admin/login")
	if !strings.Contains(page, "This device is trusted until "+longDate(st.TrustedUntil)) || strings.Contains(page, `name="code"`) || !strings.Contains(page, "Forget this device") || !strings.Contains(page, "Enter an authenticator code instead") {
		t.Error("the form doesn't say that the password is enough")
	}

	// A wrong password counts, and the right one is enough.
	if got := b.call("admin.signIn", SignInIn{Password: "not the password"}, nil); got != http.StatusUnauthorized {
		t.Fatal(got)
	}
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Trust: true}, nil); got != http.StatusOK || b.set[DeviceCookie] != nil {
		t.Fatalf("%d, %v", got, b.set)
	}
	checkCookie(t, b.set[AdminCookie], AdminCookie, month)
	var after AdminStatus
	if b.call("admin.state", struct{}{}, &after); after.TrustedUntil != st.TrustedUntil {
		t.Errorf("the password moved the end from %s to %s", st.TrustedUntil, after.TrustedUntil)
	}

	// Another browser with the password alone gets nowhere.
	if got := newBrowser(t, "thief").call("admin.signIn", SignInIn{Password: ownerPassword}, nil); got != http.StatusUnauthorized {
		t.Errorf("another browser: %d", got)
	}
	// A code and the box start again, with another cookie.
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(1), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	checkCookie(t, b.set[DeviceCookie], DeviceCookie, month)
	if b.cookies[DeviceCookie] == device {
		t.Error("the device cookie wasn't replaced")
	}

	for range 5 {
		b.call("admin.signIn", SignInIn{Password: "not the password"}, nil)
	}
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword}, nil); got != http.StatusTooManyRequests {
		t.Errorf("a trusted device isn't throttled: %d", got)
	}
}

func TestForgetDevice(t *testing.T) {
	_, code := testAuthor(t)
	b := newBrowser(t, "laptop")
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(0), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	// While signed in: the session goes on, as an ordinary one.
	if got := b.call("admin.forgetDevice", struct{}{}, nil); got != http.StatusOK || b.set[DeviceCookie] == nil || b.set[DeviceCookie].MaxAge >= 0 {
		t.Fatalf("%d, %v", got, b.set)
	}
	checkCookie(t, b.set[AdminCookie], AdminCookie, 0)
	if got := b.call("admin.sessions", struct{}{}, nil); got != http.StatusOK {
		t.Errorf("forgetting the device signed its owner out: %d", got)
	}
	// Signed out, from the sign-in page.
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(1), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	device := b.cookies[DeviceCookie]
	b.call("admin.signOut", struct{}{}, nil)
	if got := b.call("admin.forgetDevice", struct{}{}, nil); got != http.StatusOK || b.cookies[DeviceCookie] != "" {
		t.Fatalf("%d, %v", got, b.cookies)
	}
	b.cookies[DeviceCookie] = device // a copy of it is worth nothing
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword}, nil); got != http.StatusUnauthorized {
		t.Errorf("a forgotten device signed in: %d", got)
	}
	if !strings.Contains(b.page("/admin/login"), `name="code"`) {
		t.Error("a forgotten device isn't asked for the code")
	}
}

func TestSecurityPageRevokes(t *testing.T) {
	s, code := testAuthor(t)
	phone, laptop := newBrowser(t, "phone-agent (iPhone) Safari/1"), newBrowser(t, "laptop-agent (Windows) Firefox/1")
	if got := phone.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(0), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	if got := laptop.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(1), Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	page := laptop.page("/admin/security")
	for _, want := range []string{"Security policy", "Argon2id", "Trusted devices", "Current device", "Active sessions", "Current session", "Safari on an iPhone", "Firefox on Windows", "Revoke all trusted devices", "Sign out other devices", "No API tokens minted yet."} {
		if !strings.Contains(page, want) {
			t.Errorf("the page doesn't say %q", want)
		}
	}
	if regexp.MustCompile(`<[^>]+ style="`).MatchString(page) {
		t.Error("an inline style")
	}
	for _, secret := range []string{phone.cookies[DeviceCookie], laptop.cookies[DeviceCookie], laptop.cookies[AdminCookie]} {
		if strings.Contains(page, secret) {
			t.Error("a cookie's value is on the page")
		}
	}

	var devices []DeviceOut
	if laptop.call("admin.devices", struct{}{}, &devices); len(devices) != 2 || !devices[0].Current || devices[1].Current {
		t.Fatalf("%+v", devices)
	}
	if got := laptop.call("admin.revokeDevice", 0, nil); got != http.StatusUnprocessableEntity {
		t.Errorf("device 0: %d", got)
	}
	if got := laptop.call("admin.revokeDevice", devices[1].ID, nil); got != http.StatusOK || laptop.set[AdminCookie] != nil {
		t.Fatalf("%d, %v", got, laptop.set)
	}
	if got := phone.call("admin.sessions", struct{}{}, nil); got != http.StatusUnauthorized {
		t.Errorf("a revoked phone is still signed in: %d", got)
	}
	if got := phone.call("admin.signIn", SignInIn{Password: ownerPassword}, nil); got != http.StatusUnauthorized {
		t.Errorf("a revoked phone signed in without a code: %d", got)
	}

	// Other sessions end; this one can't be ended by leaving the ID out.
	tok, err := s.StartSession(context.Background(), "another")
	if err != nil {
		t.Fatal(err)
	}
	if got := laptop.call("admin.endSession", "", nil); got != http.StatusUnprocessableEntity {
		t.Errorf("no session named: %d", got)
	}
	if ok, _ := s.Session(t.Context(), tok); !ok {
		t.Fatal("naming no session ended one")
	}
	if got := laptop.call("admin.endSessions", struct{}{}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	if ok, _ := s.Session(t.Context(), tok); ok {
		t.Error("another session goes on")
	}

	// Revoking all of them, this one too, leaves its owner signed in.
	if got := laptop.call("admin.revokeDevices", struct{}{}, nil); got != http.StatusOK || laptop.cookies[DeviceCookie] != "" {
		t.Fatalf("%d, %v", got, laptop.cookies)
	}
	checkCookie(t, laptop.set[AdminCookie], AdminCookie, 0)
	if page := laptop.page("/admin/security"); !strings.Contains(page, "No trusted devices.") {
		t.Error("the page doesn't say that there are none")
	}

	// None of it is for anyone else.
	stranger := newBrowser(t, "stranger")
	for _, proc := range []string{"admin.devices", "admin.revokeDevices", "admin.sessions", "admin.endSessions"} {
		if got := stranger.call(proc, struct{}{}, nil); got != http.StatusUnauthorized {
			t.Errorf("%s for a stranger: %d", proc, got)
		}
	}
	if got := stranger.call("admin.revokeDevice", 1, nil); got != http.StatusUnauthorized {
		t.Errorf("admin.revokeDevice for a stranger: %d", got)
	}
}

func TestSetupCanTrustTheDevice(t *testing.T) {
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	link, err := UseBlog(t.Context(), s, slog.New(slog.DiscardHandler))
	if err != nil || link == "" {
		t.Fatal(link, err)
	}
	secret, _ := blogBackend.setup.Secret(link)
	b := newBrowser(t, "first browser")
	if !strings.Contains(b.page("/admin/setup?token="+link), "Trust this device for 30 days") {
		t.Error("the setup doesn't offer it")
	}
	code := testCode(secret, 0)
	if got := b.call("admin.setup", SetupIn{Token: link, Password: ownerPassword, Confirm: ownerPassword, Code: code, Trust: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	checkCookie(t, b.set[DeviceCookie], DeviceCookie, 30*24*3600)
	// The code that set it up is spent.
	if got := newBrowser(t, "other").call("admin.signIn", SignInIn{Password: ownerPassword, Code: code}, nil); got != http.StatusUnauthorized {
		t.Errorf("the setup's code worked again: %d", got)
	}
}

// The owner's cookie comes along from other hosts under the same domain, so
// what isn't an RPC looks at where a request comes from as well.
func TestJobsRefuseOtherSites(t *testing.T) {
	s, code := testAuthor(t)
	js, err := jobs.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	UseJobs(js)
	t.Cleanup(func() { UseJobs(nil); js.Close() })
	b := newBrowser(t, "owner")
	if got := b.call("admin.signIn", SignInIn{Password: ownerPassword, Code: code(0)}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	b.h = JobsMCPMiddleware(AdminSession(JobsHTTPMiddleware(http.NotFoundHandler())))
	var form bytes.Buffer
	m := mimemultipart.NewWriter(&form)
	f, _ := m.CreateFormFile("file", "resume.txt")
	fmt.Fprint(f, "Not a database, and hardly a résumé.")
	m.Close()
	const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	send := func(path, header, value, bearer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(form.Bytes()))
		r.Header.Set("Content-Type", m.FormDataContentType())
		if path == "/jobs/mcp" {
			r = httptest.NewRequest(http.MethodPost, path, strings.NewReader(hello))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
		}
		r.Header.Set(header, value)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := b.do(r)
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Cache-Control"), "no-") {
			t.Errorf("%s: headers %v", path, w.Header())
		}
		return w
	}
	for path, refused := range map[string]int{"/jobs/import": http.StatusForbidden, "/jobs/upload-base-resume": http.StatusForbidden, "/jobs/mcp": http.StatusUnauthorized} {
		for _, from := range [][2]string{{"Sec-Fetch-Site", "same-site"}, {"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://other.example"}} {
			if w := send(path, from[0], from[1], ""); w.Code != refused {
				t.Errorf("%s with %s: %s = %d, want %d", path, from[0], from[1], w.Code, refused)
			}
		}
		if w := send(path, "Sec-Fetch-Site", "same-origin", ""); w.Code == refused {
			t.Errorf("%s from its own page was refused: %s", path, w.Body)
		}
	}
	tok, _, err := s.CreateToken(t.Context(), "assistant", []string{blog.ScopeJobsMCP}, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.cookies = map[string]string{}
	if w := send("/jobs/mcp", "Sec-Fetch-Site", "cross-site", tok); w.Code != http.StatusOK {
		t.Errorf("a bearer token was refused: %d %s", w.Code, w.Body)
	}
}
