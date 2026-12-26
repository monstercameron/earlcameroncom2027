//go:build !js || !wasm

package ui

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

func TestPathRoutingAndBundleOwnership(t *testing.T) {
	cases := []struct {
		path    string
		private bool
		watch   bool
		bundle  string
	}{
		{"/", false, false, "public"},
		{"/blog", false, false, "public"},
		{"/blog/hello", false, false, "public"},
		{"/es/encores", false, false, "public"},
		{"/hub", true, false, "private"},
		{"/hub/overview", true, false, "private"},
		{"/admin", true, false, "private"},
		{"/admin/posts", true, false, "private"},
		{"/admin/security", true, false, "private"},
		{"/chat", true, false, "private"},
		{"/chat/123", true, false, "private"},
		{"/jobs", true, false, "private"},
		{"/jobs/triage", true, false, "private"},
		{"/watch/admin", true, false, "private"},
		{"/watch/admin/settings", true, false, "private"},
		{"/watch", false, true, "watch"},
		{"/watch/ABC123", false, true, "watch"},
		{"/watcher", false, false, "public"},
		{"/jobsearch", false, false, "public"},
		{"/hubs", false, false, "public"},
	}
	for _, tc := range cases {
		if got := PrivatePath(tc.path); got != tc.private {
			t.Errorf("PrivatePath(%q) = %v, want %v", tc.path, got, tc.private)
		}
		if got := WatchPath(tc.path); got != tc.watch {
			t.Errorf("WatchPath(%q) = %v, want %v", tc.path, got, tc.watch)
		}
		if got := bundleOf(tc.path); got != tc.bundle {
			t.Errorf("bundleOf(%q) = %q, want %q", tc.path, got, tc.bundle)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "/hub",
		"/hub":                    "/hub",
		"/hub?tab=1":              "/hub?tab=1",
		"/admin/posts":            "/admin/posts",
		"/admin/security":         "/admin/security",
		"/admin/login":            "/hub",
		"/admin/login?next=/hub":  "/hub",
		"/chat":                   "/chat",
		"/chat?view=notebook":     "/chat?view=notebook",
		"/jobs":                   "/jobs",
		"/jobs/pipeline?stage=up": "/jobs/pipeline?stage=up",
		"/watch/admin":            "/watch/admin",
		"/canvas/abc":             "/canvas/abc",
		"/watch":                  "/hub",
		"https://evil.example/":   "/hub",
		"//evil.example/hub":      "/hub",
		"/hub\\evil":              "/hub",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func setupWorkspaceTestStore(t *testing.T) (*blog.Store, string) {
	t.Helper()
	ctx := context.Background()
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	hash, err := blog.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := blog.NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAuthor(ctx, hash, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := UseBlog(ctx, s, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	tok, err := s.StartSession(ctx, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	return s, tok
}

func TestAdminSessionGatesWorkspacePaths(t *testing.T) {
	s, tok := setupWorkspaceTestStore(t)
	ctx := context.Background()
	if _, err := s.SavePost(ctx, blog.Post{Slug: "pub", Title: "Pub", Published: time.Now().UTC().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePost(ctx, blog.Post{Slug: "draft", Title: "Draft"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePost(ctx, blog.Post{Slug: "sched", Title: "Sched", Published: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	var seenOwner bool
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenOwner = IsOwner(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	h := AdminSession(inner)

	// Signed-out requests to owner-gated paths redirect to /admin/login with no-store.
	for _, p := range []string{"/hub", "/admin/security", "/jobs", "/jobs/triage", "/watch/admin"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/admin/login?next=") {
			t.Errorf("signed-out %s: code=%d loc=%q", p, w.Code, w.Header().Get("Location"))
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("signed-out %s headers missing: %v", p, w.Header())
		}
	}

	// /watch stays open (not owner-gated by AdminSession).
	seenOwner = true
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/watch", nil))
	if w.Code != http.StatusOK || seenOwner {
		t.Errorf("signed-out /watch: code=%d seenOwner=%v", w.Code, seenOwner)
	}

	// Signed-in /admin/login defaults to /hub, honors explicit safe ?next=.
	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/hub" {
		t.Errorf("signed-in /admin/login: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}

	req = httptest.NewRequest(http.MethodGet, "/admin/login?next=%2Fjobs%2Ftriage", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/jobs/triage" {
		t.Errorf("signed-in /admin/login?next: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}

	// Signed-in /admin still redirects to /admin/posts.
	req = httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/posts" {
		t.Errorf("signed-in /admin: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}

	// Signed-in /hub passes through with IsOwner(ctx) == true.
	seenOwner = false
	req = httptest.NewRequest(http.MethodGet, "/hub", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !seenOwner {
		t.Errorf("signed-in /hub: code=%d seenOwner=%v", w.Code, seenOwner)
	}
}

func TestWorkspaceRPCs(t *testing.T) {
	_, tok := setupWorkspaceTestStore(t)
	ctx := context.Background()
	s := blogBackend.store
	_, _ = s.SavePost(ctx, blog.Post{Slug: "pub", Title: "Pub", Published: time.Now().UTC().Add(-time.Hour)})
	_, _ = s.SavePost(ctx, blog.Post{Slug: "draft", Title: "Draft"})
	_, _ = s.SavePost(ctx, blog.Post{Slug: "sched", Title: "Sched", Published: time.Now().UTC().Add(time.Hour)})

	h := AdminSession(NewApp().Handler())
	call := func(path, body string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/_fw/rpc/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if signedIn {
			req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// Unauthenticated requests are rejected.
	if w := call("hub.summary", "{}", false); w.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out hub.summary: code=%d body=%s", w.Code, w.Body.String())
	}

	// Signed-in hub.summary returns post counts.
	w := call("hub.summary", "{}", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"published":1`) || !strings.Contains(w.Body.String(), `"draft":1`) || !strings.Contains(w.Body.String(), `"scheduled":1`) {
		t.Fatalf("hub.summary: code=%d body=%s", w.Code, w.Body.String())
	}

	// Wrong password cannot mint a token.
	w = call("admin.createToken", `{"name":"CLI","scopes":["jobs:mcp"],"ttlDays":30,"password":"wrong-password-123"}`, true)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("createToken bad password: code=%d body=%s", w.Code, w.Body.String())
	}

	// Correct password mints a token once.
	w = call("admin.createToken", `{"name":"CLI","scopes":["jobs:mcp"],"ttlDays":30,"password":"correct horse battery staple"}`, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), blog.TokenPrefix) {
		t.Fatalf("createToken valid: code=%d body=%s", w.Code, w.Body.String())
	}

	// ListTokens shows the token metadata without the raw secret.
	w = call("admin.tokens", "{}", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"CLI"`) {
		t.Fatalf("admin.tokens: code=%d body=%s", w.Code, w.Body.String())
	}

	// SignIns endpoint succeeds.
	if w := call("admin.signIns", "{}", true); w.Code != http.StatusOK {
		t.Fatalf("admin.signIns: code=%d body=%s", w.Code, w.Body.String())
	}

	// Revoke token removes it.
	if w := call("admin.revokeToken", `1`, true); w.Code != http.StatusOK {
		t.Fatalf("admin.revokeToken: code=%d body=%s", w.Code, w.Body.String())
	}
}

func TestOwnerNavAndWorkspaceShellSSR(t *testing.T) {
	ctx := context.Background()
	if got := ownerLinks(ctx, false, nil); len(got) != 0 {
		t.Fatalf("signed-out ownerLinks = %d, want 0", len(got))
	}
	links := ownerLinks(ctx, true, nil)
	if len(links) != 1 || links[0].ID != "nav-workspace" || links[0].Href != "/hub" {
		t.Fatalf("signed-in ownerLinks = %+v, want single nav-workspace -> /hub", links)
	}

	_, tok := setupWorkspaceTestStore(t)
	h := AdminSession(NewApp().Handler())
	get := func(path string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if signedIn {
			req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	for _, p := range []string{"/hub", "/admin/posts", "/admin/posts/new", "/admin/security"} {
		w := get(p, true)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, `data-ec="workspace"`) || !strings.Contains(body, `aria-label="Workspace"`) {
			t.Errorf("GET %s: code=%d hasWorkspaceShell=%v", p, w.Code, strings.Contains(body, `aria-label="Workspace"`))
		}
		if strings.Contains(body, `id="nav-editor"`) || strings.Contains(body, `id="nav-chat"`) {
			t.Errorf("GET %s: unexpected separate nav-editor/nav-chat link in header", p)
		}
	}

	// Sign-in page stays outside workspaceShell (global CSS still carries selectors).
	if w := get("/admin/login", false); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `aria-label="Workspace"`) {
		t.Errorf("GET /admin/login: code=%d hasWorkspaceShell=%v", w.Code, strings.Contains(w.Body.String(), `aria-label="Workspace"`))
	}
}

// bodyOf is a page's HTML without its style sheet, which names every hook.
func bodyOf(body string) string {
	if i := strings.Index(body, "<body"); i >= 0 {
		return body[i:]
	}
	return body
}

func workspaceGetter(t *testing.T) func(path string) string {
	t.Helper()
	_, tok := setupWorkspaceTestStore(t)
	h := AdminSession(NewApp().Handler())
	return func(path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("GET %s: code=%d, %d bytes", path, w.Code, w.Body.Len())
		}
		return bodyOf(w.Body.String())
	}
}

// currentSections are the switcher links marked as the page.
func currentSections(body string) (out []string) {
	for _, tag := range strings.Split(body, "<a ")[1:] {
		tag, _, _ = strings.Cut(tag, ">")
		if !strings.Contains(tag, `data-ec="ws-link"`) || !strings.Contains(tag, `aria-current="page"`) {
			continue
		}
		_, key, _ := strings.Cut(tag, `data-ws-accent="`)
		key, _, _ = strings.Cut(key, `"`)
		out = append(out, key)
	}
	return out
}

// Every Workspace page has the one header: a wordmark, seven sections with one
// of them current, one theme toggle, one jump and one sign-out.
func TestWorkspaceHeaderIsTheSameEverywhere(t *testing.T) {
	get := workspaceGetter(t)
	for path, section := range map[string]string{
		"/hub": "hub", "/chat": "chat", "/chat?view=settings": "chat", "/chat?view=notebook": "notebook",
		"/admin/posts": "editor", "/admin/posts/new": "editor", "/admin/security": "security",
	} {
		body := get(path)
		if got := currentSections(body); len(got) != 1 || got[0] != section {
			t.Errorf("%s: current sections %v, want only %s", path, got, section)
		}
		for hook, want := range map[string]int{
			`data-ec="ws-header"`: 1, `data-ec="ws-brand"`: 1, `data-ec="ws-link"`: len(workspaceDests), `data-ec="ws-jump"`: 1,
			`data-ec="act-signout"`: 1, `data-testid="mode-toggle"`: 1, `id="main"`: 1, `data-ec="ws-bar"`: 0,
			`aria-label="Jump`: 0, // its name is its visible word
		} {
			if strings.HasPrefix(path, "/chat") && hook == `id="main"` {
				continue // the browser draws it
			}
			if n := strings.Count(body, hook); n != want {
				t.Errorf("%s: %d of %s, want %d", path, n, hook, want)
			}
		}
	}
}

func TestWorkspaceTrail(t *testing.T) {
	get := workspaceGetter(t)
	if body := get("/admin/posts/new"); !strings.Contains(body, `aria-label="Breadcrumb"`) || !strings.Contains(body, `data-ec="ws-back"`) || !strings.Contains(body, `title="New post"`) {
		t.Error("/admin/posts/new has no way back to the posts")
	}
	for _, path := range []string{"/hub", "/admin/posts", "/admin/security"} {
		if strings.Contains(get(path), `data-ec="ws-back"`) {
			t.Errorf("%s is a section's own page, and has a way back to itself", path)
		}
	}
	for _, d := range workspaceDests {
		if p, _, _ := strings.Cut(d.Href, "?"); !PrivatePath(p) {
			t.Errorf("section %s leads out of the Workspace, to %s", d.Key, d.Href)
		}
	}
}

// Chat's name comes from the server with the header, so the bar is there
// before the chat is.
func TestChatHeader(t *testing.T) {
	get := workspaceGetter(t)
	for path, want := range map[string]string{"/chat": "Chat", "/chat?view=notebook": "Notebook", "/chat?view=settings": "Settings"} {
		_, start, _ := strings.Cut(get(path), `data-ec="ws-header"`)
		start, _, _ = strings.Cut(start, `data-ec="ws-nav"`)
		if !strings.Contains(start, ">"+want+"<") && !strings.Contains(start, "-->"+want+"<") {
			t.Errorf("%s: the header doesn't say %s: %s", path, want, start)
		}
	}
}

// Tries to sign in within one second are alike but for their place in the
// list; the page once came out empty after two.
func TestSecurityPageWithTriesInOneSecond(t *testing.T) {
	s, tok := setupWorkspaceTestStore(t)
	for range 3 {
		if _, err := s.SignIn(context.Background(), &blog.Throttle{}, "not the password", "000000", "one browser"); err == nil {
			t.Fatal("a wrong password signed in")
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/security", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
	w := httptest.NewRecorder()
	AdminSession(NewApp().Handler()).ServeHTTP(w, req)
	if n := strings.Count(w.Body.String(), "one browser"); n < 3 {
		t.Errorf("%d of 3 tries on the page, code=%d, %d bytes", n, w.Code, w.Body.Len())
	}
}
