//go:build !js || !wasm

package main

import (
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWire/compresshttp"
)

// publicFiles serves the site's public files (fonts, pictures, icons,
// robots.txt, sitemap.xml) with Wire's compresshttp.File, which adds what
// Werks' WithPublicFiles lacks (GoWebFrameWerks#167): a strong ETag per
// representation, 304 for If-None-Match, ranges, and a precompressed
// name.br / name.gz sibling when one exists. Everything else goes to next.
func publicFiles(fsys fs.FS, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if name, ok := publicName(fsys, r.URL.Path); ok {
				compresshttp.File(fsys, negotiateImage(fsys, name, w.Header(), r)).ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// publicName maps a URL path to a regular public file, refusing the
// framework's /_fw/ space, hidden files and the precompressed siblings
// themselves.
func publicName(fsys fs.FS, urlPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" || strings.HasPrefix(name, "_fw/") || strings.HasSuffix(name, ".br") || strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".zst") {
		return "", false
	}
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	fi, err := fs.Stat(fsys, name)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	return name, true
}

// negotiateImage picks the representation of a WebP picture. Every browser
// in use sends image/webp in Accept for images; one that doesn't (an old
// Safari, a feed reader, a crawler) gets the JPEG made at build time from
// the same picture, at the same URL. Both answers vary on Accept, so shared
// caches keep them apart.
func negotiateImage(fsys fs.FS, name string, h http.Header, r *http.Request) string {
	if !strings.HasSuffix(name, ".webp") {
		return name
	}
	h.Add("Vary", "Accept")
	if acceptsWebP(r.Header.Values("Accept")) {
		return name
	}
	jpg := strings.TrimSuffix(name, ".webp") + ".jpg"
	if fi, err := fs.Stat(fsys, jpg); err == nil && fi.Mode().IsRegular() {
		return jpg
	}
	return name
}

// acceptsWebP reports whether Accept names image/webp with a non-zero q.
// Wildcards don't count: browsers without WebP send image/* and */* too.
func acceptsWebP(accept []string) bool {
	for _, line := range accept {
		for _, part := range strings.Split(line, ",") {
			media, params, _ := strings.Cut(strings.TrimSpace(part), ";")
			if !strings.EqualFold(strings.TrimSpace(media), "image/webp") {
				continue
			}
			for _, p := range strings.Split(params, ";") {
				if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "q") {
					if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q <= 0 {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}
