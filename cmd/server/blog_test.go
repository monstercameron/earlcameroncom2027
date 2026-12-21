package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/monstercameron/earlcameroncom2027/pages"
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
	base := "default-src 'self'; script-src 'self'; img-src 'self' blob:; frame-ancestors 'none'"
	h := mediaCSP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", base)
		w.Write([]byte("ok"))
	}))
	for path, widened := range map[string]bool{"/blog/x": true, "/es/blog": true, "/admin/posts/1": true, "/": false, "/encores": false} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		csp := w.Header().Get("Content-Security-Policy")
		if !widened {
			if csp != base {
				t.Errorf("%s: %q", path, csp)
			}
			continue
		}
		for _, want := range []string{"frame-src https://www.youtube-nocookie.com https://player.vimeo.com", "media-src 'self' https:", "img-src 'self' blob: https: data:", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: %q lacks %q", path, csp, want)
			}
		}
		if strings.Count(csp, "img-src") != 1 {
			t.Errorf("%s: img-src twice: %q", path, csp)
		}
	}
}
