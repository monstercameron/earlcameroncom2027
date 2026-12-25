package main

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPostersAllowListAndBound(t *testing.T) {
	ctx := t.Context()
	s, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	const (
		embeddedID = "dQw4w9WgXcQ"
		draftID    = "jNQXAC9IVRw"
		unknownID  = "AAAAAAAAAAA"
		proseWord  = "performance" // 11 chars, matches ValidYouTubeID
	)
	if _, err := s.SavePost(ctx, blog.Post{
		Slug:      "embedded",
		Title:     "Embedded",
		Body:      "![Demo](https://www.youtube.com/watch?v=" + embeddedID + ")\n\nGreat " + proseWord + ".",
		Published: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePost(ctx, blog.Post{
		Slug:  "draft-video",
		Title: "Draft",
		Body:  "![Draft](https://youtu.be/" + draftID + "?t=10)",
	}); err != nil {
		t.Fatal(err)
	}

	var calls []string
	fakeJPEG := bytes.Repeat([]byte{0xff, 0xd8, 0xff, 0xe0}, 400) // >1000 bytes
	p := newPosters(s.EmbedDir(), s.HasYouTubeID, slog.New(slog.DiscardHandler))
	p.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String())
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": {"image/jpeg"}},
			Body:       io.NopCloser(bytes.NewReader(fakeJPEG)),
		}, nil
	})}

	// Unknown ID and prose word return 404 without fetching or writing to disk.
	for _, id := range []string{unknownID, proseWord, "short"} {
		w := httptest.NewRecorder()
		p.serve(id, w, httptest.NewRequest(http.MethodGet, "/blog/embed/youtube/"+id+".jpg", nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", id, w.Code)
		}
		if _, err := os.Stat(filepath.Join(s.EmbedDir(), "youtube-"+id+".jpg")); err == nil {
			t.Errorf("%s: unexpectedly wrote thumbnail to disk", id)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("unexpected upstream fetches for unreferenced IDs: %v", calls)
	}

	// Embedded IDs in published and draft posts are allowed, fetched once, and cached.
	for _, id := range []string{embeddedID, draftID} {
		w := httptest.NewRecorder()
		p.serve(id, w, httptest.NewRequest(http.MethodGet, "/blog/embed/youtube/"+id+".jpg", nil))
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), fakeJPEG) {
			t.Errorf("%s: got %d (%d bytes), want 200 (%d bytes)", id, w.Code, w.Body.Len(), len(fakeJPEG))
		}
	}
	if len(calls) != 2 {
		t.Errorf("upstream fetches: got %d (%v), want 2", len(calls), calls)
	}
	// Second request hits disk cache without fetching again.
	w := httptest.NewRecorder()
	p.serve(embeddedID, w, httptest.NewRequest(http.MethodGet, "/blog/embed/youtube/"+embeddedID+".jpg", nil))
	if w.Code != http.StatusOK || len(calls) != 2 {
		t.Errorf("cached request: code=%d calls=%d", w.Code, len(calls))
	}

	// Failed map stays bounded and drops expired entries.
	p.mu.Lock()
	base := time.Now()
	p.recordFailedLocked("expired0001", base.Add(-failedPosterTTL-time.Minute))
	for i := range maxFailedPosters + 50 {
		p.recordFailedLocked(fmt.Sprintf("id%09d", i), base.Add(time.Duration(i)*time.Millisecond))
	}
	gotLen := len(p.failed)
	_, hasExpired := p.failed["expired0001"]
	p.mu.Unlock()
	if gotLen != maxFailedPosters {
		t.Errorf("failed map size: got %d, want %d", gotLen, maxFailedPosters)
	}
	if hasExpired {
		t.Error("expired entry was not pruned from failed map")
	}
}
