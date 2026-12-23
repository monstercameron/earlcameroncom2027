package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/pages"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

func TestLangRedirect(t *testing.T) {
	for in, want := range map[string]string{
		"/encores?lang=es&mode=light": "/es/encores?mode=light",
		"/?lang=es":                   "/es",
		"/es/blog/a?lang=en":          "/blog/a",
		"/es?lang=en":                 "/",
		"/es/blog?lang=es":            "/es/blog",
		"/blog?lang=fr":               "",
		"/_fw/rpc/x?lang=es":          "",
		"/blog":                       "",
	} {
		got, ok := langRedirect(httptest.NewRequest(http.MethodGet, in, nil))
		if !ok {
			got = ""
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestRequestMode(t *testing.T) {
	cases := []struct {
		url, cookie, want string
	}{
		{"/", "", ""},
		{"/", "light", "light"},
		{"/?mode=dark", "light", "dark"},
		{"/?mode=light", "", "light"},
		{"/?mode=pink", "", ""},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, c.url, nil)
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: pages.ModeCookie, Value: c.cookie})
		}
		if got := pages.RequestMode(r); got != c.want {
			t.Errorf("%s cookie=%q: got %q, want %q", c.url, c.cookie, got, c.want)
		}
	}
}

func TestPictureDisplayCopy(t *testing.T) {
	full, small := "aaaaaaaaaaaaaaaaaaaaaaaa.webp", "aaaaaaaaaaaaaaaaaaaaaaaa-1200.webp"
	old := "bbbbbbbbbbbbbbbbbbbbbbbb.webp"
	images := fstest.MapFS{
		full:                           {Data: []byte("full")},
		small:                          {Data: []byte("small")},
		old:                            {Data: []byte("old full")},
		"bbbbbbbbbbbbbbbbbbbbbbbb.jpg": {Data: []byte("old jpeg")},
	}
	for _, c := range []struct{ name, accept, want string }{
		{small, "image/webp", "small"},
		{full, "image/webp", "full"},
		{"bbbbbbbbbbbbbbbbbbbbbbbb-1200.webp", "image/webp", "old full"}, // no copy: the full size stands in
		{"bbbbbbbbbbbbbbbbbbbbbbbb-1200.webp", "image/jpeg", "old jpeg"},
		{"aaaaaaaaaaaaaaaaaaaaaaaa-800.webp", "image/webp", "404"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/blog/img/"+c.name, nil)
		r.Header.Set("Accept", c.accept)
		picture(images, c.name, w, r)
		got := w.Body.String()
		if w.Code == 404 {
			got = "404"
		}
		if got != c.want {
			t.Errorf("%s (%s): got %q, want %q", c.name, c.accept, got, c.want)
		}
	}
}

func TestMediaCSP(t *testing.T) {
	h := ui.NewApp().Handler(contentPolicy()...)
	policy := func(path string) map[string]string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		out := map[string]string{}
		for _, d := range strings.Split(w.Header().Get("Content-Security-Policy"), ";") {
			name, src, _ := strings.Cut(strings.TrimSpace(d), " ")
			if _, twice := out[name]; twice {
				t.Errorf("%s: %s twice", path, name)
			}
			out[name] = " " + src + " "
		}
		if out["default-src"] == "" {
			t.Fatalf("%s: no policy", path)
		}
		return out
	}
	for path, widened := range map[string]bool{"/blog/x": true, "/es/blog": true, "/admin/login": true, "/": false, "/encores": false, "/blogs": false} {
		p := policy(path)
		for name, sources := range map[string][]string{
			"frame-src": {"https://www.youtube-nocookie.com", "https://player.vimeo.com"},
			"media-src": {"'self'", "https:"},
			"img-src":   {"'self'", "https:", "data:"},
		} {
			for _, src := range sources {
				if got := strings.Contains(p[name], " "+src+" "); got != widened && (widened || src != "'self'" && src != "data:") {
					t.Errorf("%s: %s has %s: %v in %q", path, name, src, got, p[name])
				}
			}
		}
	}
	if p := policy("/chat"); !strings.Contains(p["media-src"], " blob: ") || p["frame-src"] != "" {
		t.Errorf("chat: %v", p)
	}
}

// The chat and its attachments are for the signed-in owner only.
func TestChatIsPrivate(t *testing.T) {
	h := ui.AdminSession(ui.ChatFiles(ui.NewApp().Handler()))
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := ui.UseBlog(t.Context(), s, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/chat": http.StatusSeeOther, "/chat/abc": http.StatusSeeOther, "/chat/file/abc": http.StatusSeeOther} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, proc := range []string{"chat.list", "chat.send", "chat.open", "chat.watch", "chat.delete"} {
		req := httptest.NewRequest("POST", "http://example.com/_fw/rpc/"+proc, strings.NewReader(`""`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code < 400 && !strings.Contains(rec.Body.String(), "signed_out") {
			t.Errorf("%s answered %d without a session: %s", proc, rec.Code, rec.Body)
		}
	}
	// When nobody can say whether a session is live, it isn't used, and it isn't over.
	s.Close()
	for _, path := range []string{"/chat", "/chat/file/abc"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: ui.AdminCookie, Value: "x"})
		rec := httptest.NewRecorder()
		if h.ServeHTTP(rec, req); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

// The menu's hint appears only with a live session, and never opens the chat.
func TestOwnerHint(t *testing.T) {
	h := ui.OwnerHint(ui.AdminSession(ui.NewApp().Handler()))
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := ui.UseBlog(t.Context(), s, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	token, err := s.StartSession(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	hint := &http.Cookie{Name: ui.OwnerCookie, Value: "1"}
	for _, c := range []struct {
		name, path string
		cookies    []*http.Cookie
		code       int
		set        string // "", "1" to set the hint or "gone" to take it back
	}{
		{"visitor on the home page", "/", nil, 200, ""},
		{"visitor on the chat", "/chat", nil, 303, ""},
		{"forged hint", "/chat", []*http.Cookie{hint}, 303, "gone"},
		{"forged session", "/chat", []*http.Cookie{hint, {Name: ui.AdminCookie, Value: "nope"}}, 303, "gone"},
		{"owner on the chat", "/chat", []*http.Cookie{{Name: ui.AdminCookie, Value: token}}, 200, "1"},
		{"owner with the hint", "/chat", []*http.Cookie{hint, {Name: ui.AdminCookie, Value: token}}, 200, ""},
		{"owner on the home page", "/", []*http.Cookie{{Name: ui.AdminCookie, Value: token}}, 200, "1"},
		{"session ended, on the home page", "/", []*http.Cookie{hint}, 200, "gone"},
	} {
		req := httptest.NewRequest("GET", c.path, nil)
		req.Header.Set("Accept", "text/html")
		for _, k := range c.cookies {
			req.AddCookie(k)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := ""
		for _, k := range rec.Result().Cookies() {
			if k.Name == ui.OwnerCookie {
				if got = k.Value; k.MaxAge < 0 {
					got = "gone"
				}
			}
		}
		if rec.Code != c.code || got != c.set {
			t.Errorf("%s: %d, hint %q; want %d, %q", c.name, rec.Code, got, c.code, c.set)
		}
		if c.path == "/" && strings.Contains(rec.Body.String(), `href="/chat`) {
			t.Error("the public page links to the chat")
		}
	}
}
