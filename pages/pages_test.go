//go:build !js || !wasm

package pages

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func site(t *testing.T) (*Manifest, fstest.MapFS) {
	csp := map[string]string{"Content-Security-Policy": "style-src 'self' 'nonce-abc'"}
	m := Manifest{
		Pages: map[string]Page{
			"/":   {File: "index.html", Status: 200, Header: csp},
			"/es": {File: "es/index.html", Status: 200, Header: csp},
		},
		NotFound: map[string]Page{
			"/":    {File: "404.html", Status: 404, Header: csp},
			"/es/": {File: "es/404.html", Status: 404, Header: csp},
		},
	}
	b, _ := json.Marshal(m)
	fsys := fstest.MapFS{
		ManifestName:    {Data: b},
		"index.html":    {Data: []byte("<p>home</p>")},
		"index.html.br": {Data: []byte("BR-home")},
		"index.html.gz": {Data: []byte("GZ-home")},
		"es/index.html": {Data: []byte("<p>inicio</p>")},
		"404.html":      {Data: []byte("<p>lost</p>")},
		"404.html.br":   {Data: []byte("BR-lost")},
		"es/404.html":   {Data: []byte("<p>perdido</p>")},
	}
	got, ok, err := Load(fsys)
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}
	return got, fsys
}

func TestServesPrecompressedPages(t *testing.T) {
	m, fsys := site(t)
	liveHit := ""
	live := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { liveHit = r.URL.Path })
	h := m.Handler(fsys, func(p string) bool { return p == "/readyz" || p == "/_fw/assets/x.wasm" }, live)
	do := func(method, path string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	for accept, want := range map[string]string{"br, gzip": "BR-home", "gzip": "GZ-home", "": "<p>home</p>", "br;q=0.1, gzip": "GZ-home"} {
		w := do("GET", "/", "Accept-Encoding", accept)
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("Accept-Encoding %q: %d %q, want %q", accept, w.Code, w.Body.String(), want)
		}
		if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-cache" ||
			w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("ETag") == "" {
			t.Errorf("headers for %q: %v", accept, w.Header())
		}
	}
	w := do("GET", "/", "Accept-Encoding", "br")
	if w2 := do("GET", "/", "Accept-Encoding", "br", "If-None-Match", w.Header().Get("ETag")); w2.Code != http.StatusNotModified {
		t.Errorf("revalidation: %d", w2.Code)
	}
	if w := do("HEAD", "/es"); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD /es: %d %d bytes", w.Code, w.Body.Len())
	}

	// Unknown paths get the prerendered 404 in the path's language, whole.
	for path, want := range map[string]string{"/nope": "BR-lost", "/es/nada": "<p>perdido</p>", "/esx": "BR-lost"} {
		w := do("GET", path, "Accept-Encoding", "br", "If-None-Match", "*")
		if w.Code != 404 || w.Body.String() != want || w.Header().Get("ETag") != "" {
			t.Errorf("%s: %d %q etag=%q, want 404 %q", path, w.Code, w.Body.String(), w.Header().Get("ETag"), want)
		}
	}
	// Probes, framework assets and non-GET methods stay live.
	for _, c := range []struct{ method, path string }{{"GET", "/readyz"}, {"GET", "/_fw/assets/x.wasm"}, {"POST", "/"}} {
		liveHit = ""
		do(c.method, c.path)
		if liveHit != c.path {
			t.Errorf("%s %s not passed to the live handler", c.method, c.path)
		}
	}
}

func TestLoadWithoutPrerender(t *testing.T) {
	if _, ok, err := Load(fstest.MapFS{".keep": {}}); ok || err != nil {
		t.Fatalf("empty tree: ok=%v err=%v", ok, err)
	}
	if _, _, err := Load(fstest.MapFS{ManifestName: {Data: []byte(`{"pages":{"/":{"file":"missing.html"}}}`)}}); err == nil {
		t.Fatal("manifest naming a missing file loaded")
	}
}

// Two builds of the same size must not share validators.
func TestStampChangesETagPerBuild(t *testing.T) {
	m, fsys := site(t)
	fsys2 := fstest.MapFS{}
	for k, v := range fsys {
		fsys2[k] = v
	}
	fsys2["index.html.br"] = &fstest.MapFile{Data: []byte("BR-hom3")} // same size, new content
	etag := func(f fs.FS) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", "br")
		m.Handler(f, func(string) bool { return false }, http.NotFoundHandler()).ServeHTTP(w, r)
		return w.Header().Get("ETag")
	}
	t1 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	a, b := etag(Stamp(fsys, t1)), etag(Stamp(fsys2, t1.Add(time.Minute)))
	if a == "" || a == b {
		t.Fatalf("builds share ETag %q", a)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "br")
	r.Header.Set("Range", "bytes=0-1")
	m.Handler(Stamp(fsys, t1), func(string) bool { return false }, http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "BR" {
		t.Fatalf("range through Stamp: %d %q", w.Code, w.Body.String())
	}
}

func TestModeVariant(t *testing.T) {
	m := &Manifest{Pages: map[string]Page{"/": {File: "index.html", Status: 200,
		Variants: map[string]Page{"light": {File: "index.light.html", Status: 200}}}}}
	fsys := fstest.MapFS{"index.html": {Data: []byte("dark")}, "index.light.html": {Data: []byte("light")}}
	for cookie, want := range map[string]string{"": "dark", "ec-mode=light": "light", "ec-mode=bogus": "dark"} {
		r := httptest.NewRequest("GET", "/", nil)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		m.Handler(fsys, func(string) bool { return false }, http.NotFoundHandler()).ServeHTTP(w, r)
		if w.Body.String() != want || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Cookie") {
			t.Errorf("cookie %q: %q vary=%v, want %q", cookie, w.Body.String(), w.Header().Values("Vary"), want)
		}
	}
}
