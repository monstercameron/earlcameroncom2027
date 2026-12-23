//go:build !js || !wasm

// Package pages serves the pages cmd/prebuild rendered and compressed at
// build time, so no request renders or compresses a page. Werks' own export
// (fw export --target static --ssr) has one copy of each page, and this site
// needs one per colour mode, chosen by the address or a cookie.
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
	// Built is when cmd/prebuild ran.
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
	files := m.files(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if page, ok := m.Pages[p]; ok {
			serve(w, r, files, page)
			return
		}
		if live(p) {
			next.ServeHTTP(w, r)
			return
		}
		if page, ok := m.notFound(path.Clean("/" + p)); ok {
			serve(w, r, files, page)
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

// files is a handler for every page, by file name. Each remembers its page's
// hash, so they are made once. Pages change with every deploy: always
// revalidate (a 304 is cheap). An error page is sent whole with its own
// status, never as a 304 or a range.
func (m *Manifest) files(fsys fs.FS) map[string]http.Handler {
	out := map[string]http.Handler{}
	for _, set := range []map[string]Page{m.Pages, m.NotFound} {
		for _, p := range set {
			for _, f := range append([]Page{p}, variantList(p)...) {
				opts := []compresshttp.FileOption{compresshttp.WithCacheControl("no-cache")}
				if f.Status != 0 {
					opts = append(opts, compresshttp.WithStatus(f.Status))
				}
				out[f.File] = compresshttp.File(fsys, f.File, opts...)
			}
		}
	}
	return out
}

func serve(w http.ResponseWriter, r *http.Request, files map[string]http.Handler, page Page) {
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
	files[page.File].ServeHTTP(w, r)
}

func variantList(p Page) []Page {
	out := make([]Page, 0, len(p.Variants))
	for _, v := range p.Variants {
		out = append(out, v)
	}
	return out
}
