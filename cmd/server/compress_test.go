//go:build !js || !wasm

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRedirectKeepsProbes(t *testing.T) {
	probes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ready") })
	h := redirectToHTTPS(8443, probes)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://example.test:8080/es/encores?x=1", nil))
	if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != "https://example.test:8443/es/encores?x=1" {
		t.Fatalf("redirect %d %q", w.Code, w.Header().Get("Location"))
	}
	w = httptest.NewRecorder()
	redirectToHTTPS(443, probes).ServeHTTP(w, httptest.NewRequest("GET", "http://example.test/", nil))
	if w.Header().Get("Location") != "https://example.test/" {
		t.Fatalf("443 redirect %q", w.Header().Get("Location"))
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://example.test:8080/readyz", nil))
	if w.Code != 200 || w.Body.String() != "ready" {
		t.Fatalf("probe redirected: %d", w.Code)
	}
}

func TestPublicFilesRevalidate(t *testing.T) {
	fsys := fstest.MapFS{
		"fonts/a.woff2":    {Data: []byte("woff2 bytes")},
		"sitemap.xml":      {Data: []byte(strings.Repeat("<url/>", 200))},
		"sitemap.xml.br":   {Data: []byte("prebuilt brotli")},
		".secret":          {Data: []byte("no")},
		"fonts/a.woff2.br": {Data: []byte("sibling")},
	}
	appHit := false
	h := cacheControl(publicFiles(fsys, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { appHit = true })))
	do := func(path string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := do("/fonts/a.woff2")
	etag := w.Header().Get("ETag")
	if w.Code != 200 || etag == "" || w.Header().Get("Cache-Control") != publicMaxAge("/fonts/a.woff2") {
		t.Fatalf("font: %d etag=%q cache=%q", w.Code, etag, w.Header().Get("Cache-Control"))
	}
	if w := do("/fonts/a.woff2", "If-None-Match", etag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("revalidation: %d with %d bytes", w.Code, w.Body.Len())
	}
	// The prebuilt sibling is served as is; nothing is compressed here.
	w = do("/sitemap.xml", "Accept-Encoding", "gzip, br")
	if w.Header().Get("Content-Encoding") != "br" || w.Body.String() != "prebuilt brotli" {
		t.Fatalf("sitemap: enc=%q body=%q", w.Header().Get("Content-Encoding"), w.Body.String())
	}
	if w = do("/sitemap.xml", "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "" || w.Body.Len() != 1200 {
		t.Fatalf("no gzip sibling: want identity, got enc=%q %d bytes", w.Header().Get("Content-Encoding"), w.Body.Len())
	}
	for _, p := range []string{"/.secret", "/fonts/a.woff2.br", "/_fw/assets/x", "/encores"} {
		appHit = false
		do(p)
		if !appHit {
			t.Errorf("%s served as a public file", p)
		}
	}
}
