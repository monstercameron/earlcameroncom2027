//go:build !js || !wasm

// Package pages serves the pages cmd/prebuild rendered and compressed at
// build time, so no request renders or compresses a page. Werks has no
// static export for SSR apps yet (GoWebFrameWerks#177).
package pages

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWire/compresshttp"
)

// ManifestName is the manifest's file name inside the prerendered tree.
const ManifestName = "pages.json"

// Manifest maps URL paths to prerendered pages.
type Manifest struct {
	// Built is when cmd/prebuild ran; it stamps every served file (Stamp).
	Built time.Time       `json:"built"`
	Pages map[string]Page `json:"pages"`
	// NotFound maps a path prefix ("/", "/es/") to its 404 page; the longest
	// matching prefix wins.
	NotFound map[string]Page `json:"notFound"`
}

// Page is one prerendered response.
type Page struct {
	File   string            `json:"file"`
	Status int               `json:"status"`
	Header map[string]string `json:"header"`
	// Variants are the same page rendered in another colour mode, chosen by
	// the ModeCookie cookie.
	Variants map[string]Page `json:"variants,omitempty"`
}

// RequestMode is the colour mode a request asks for: the mode query
// parameter (light or dark) if the URL has one, so a link keeps its mode,
// else the ModeCookie cookie. Empty means the default.
func RequestMode(r *http.Request) string {
	switch m := r.URL.Query().Get("mode"); m {
	case "light", "dark":
		return m
	}
	if c, err := r.Cookie(ModeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		return c.Value
	}
	return ""
}

// ModeCookie is the cookie that picks a page's colour-mode variant.
var ModeCookie = "ec-mode"

// Load reads the manifest; ok is false when nothing was prerendered (a dev
// build), and the caller should render live instead.
func Load(fsys fs.FS) (m *Manifest, ok bool, err error) {
	b, err := fs.ReadFile(fsys, ManifestName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	m = new(Manifest)
	if err := json.Unmarshal(b, m); err != nil {
		return nil, false, err
	}
	for _, p := range m.Pages {
		for _, f := range append([]Page{p}, variantList(p)...) {
			if _, err := fs.Stat(fsys, f.File); err != nil {
				return nil, false, err
			}
		}
	}
	return m, len(m.Pages) > 0, nil
}

// Handler serves GET and HEAD for prerendered pages from fsys, picking the
// .br or .gz sibling by Accept-Encoding, with a strong ETag per variant and
// 304s. Unknown paths get the prerendered 404 page, except paths live
// passes on (probes, framework assets); everything else goes to next.
func (m *Manifest) Handler(fsys fs.FS, live func(path string) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if page, ok := m.Pages[p]; ok {
			serve(w, r, fsys, page)
			return
		}
		if live(p) {
			next.ServeHTTP(w, r)
			return
		}
		if page, ok := m.notFound(path.Clean("/" + p)); ok {
			serve(w, r, fsys, page)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manifest) notFound(p string) (Page, bool) {
	best, found := "", false
	var page Page
	for prefix, pg := range m.NotFound {
		if (strings.HasPrefix(p, prefix) || p+"/" == prefix) && len(prefix) >= len(best) {
			best, page, found = prefix, pg, true
		}
	}
	return page, found
}

func serve(w http.ResponseWriter, r *http.Request, fsys fs.FS, page Page) {
	h := w.Header()
	if len(page.Variants) > 0 {
		h.Add("Vary", "Cookie")
		if v, ok := page.Variants[RequestMode(r)]; ok {
			page = v
		}
	}
	for k, v := range page.Header {
		h.Set(k, v)
	}
	// Pages change with every deploy: always revalidate (a 304 is cheap).
	h.Set("Cache-Control", "no-cache")
	if page.Status == http.StatusOK || page.Status == 0 {
		compresshttp.File(fsys, page.File).ServeHTTP(w, r)
		return
	}
	// An error page is sent whole with its own status, never as a 304 or a
	// range.
	r = r.Clone(r.Context())
	for _, k := range []string{"If-None-Match", "If-Modified-Since", "If-Range", "Range"} {
		r.Header.Del(k)
	}
	compresshttp.File(fsys, page.File).ServeHTTP(&statusWriter{ResponseWriter: w, status: page.Status}, r)
}

// statusWriter replaces a 200 with the page's own status.
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	if code == http.StatusOK {
		code = w.status
	}
	w.Header().Del("ETag")
	w.Header().Del("Last-Modified")
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func variantList(p Page) []Page {
	out := make([]Page, 0, len(p.Variants))
	for _, v := range p.Variants {
		out = append(out, v)
	}
	return out
}
