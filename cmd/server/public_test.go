//go:build !js || !wasm

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"
)

func TestAcceptsWebP(t *testing.T) {
	for accept, want := range map[string]bool{
		"image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8": true, // Chrome
		"image/avif,image/webp,*/*":                                        true, // Firefox
		"image/webp,image/avif,image/jxl,image/heic,image/heic-sequence,video/*;q=0.8,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5": true,  // Safari 17
		"image/png,image/svg+xml,image/*;q=0.8,video/*;q=0.8,*/*;q=0.5":                                                                false, // Safari 13
		"*/*":                false,
		"":                   false,
		"image/webp;q=0":     false,
		"IMAGE/WEBP ; q=0.5": true,
	} {
		if got := acceptsWebP([]string{accept}); got != want {
			t.Errorf("%q: %v, want %v", accept, got, want)
		}
	}
}

func TestWebPFallsBackToJPEG(t *testing.T) {
	mod := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	fsys := fstest.MapFS{
		"img/a.webp": {Data: []byte("RIFF....WEBPVP8 "), ModTime: mod},
		"img/a.jpg":  {Data: []byte("\xff\xd8\xff\xe0jpeg"), ModTime: mod},
		"img/b.webp": {Data: []byte("RIFF....WEBPVP8 "), ModTime: mod},
	}
	h := publicFiles(fsys, http.NotFoundHandler())
	for _, c := range []struct{ path, accept, wantType string }{
		{"/img/a.webp", "image/avif,image/webp,*/*", "image/webp"},
		{"/img/a.webp", "image/png,image/*;q=0.8,*/*;q=0.5", "image/jpeg"},
		{"/img/a.webp", "", "image/jpeg"},
		{"/img/b.webp", "*/*", "image/webp"}, // no fallback made: the WebP is all there is
	} {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		if c.accept != "" {
			req.Header.Set("Accept", c.accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != c.wantType {
			t.Errorf("%s with %q: %d %s, want %s", c.path, c.accept, rec.Code, rec.Header().Get("Content-Type"), c.wantType)
		}
		if vary := rec.Header().Values("Vary"); len(vary) == 0 || vary[0] != "Accept" {
			t.Errorf("%s: Vary %q, want Accept first", c.path, vary)
		}
	}
}
