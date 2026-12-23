//go:build !js || !wasm

package main

import (
	"net/http"
	"strings"
)

// Nothing is compressed per request. cmd/prebuild writes brotli (quality 11)
// and gzip (level 9) siblings for pages, public files and the client bundle
// at build time; Wire's compresshttp.File (pages and public files) and
// Werks' WithAssets (/_fw/assets) only pick one by Accept-Encoding. The live
// pages (the blog) are the exception: Werks gzips those as it writes them.

// cacheControl lets browsers keep fonts and pictures for a week: they are
// not content hashed, but rarely change, so they needn't be revalidated on
// every view.
func cacheControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/canvas/lib/"); ok {
			// The libraries of canvas pages, which have an origin of their own.
			r = r.Clone(r.Context())
			if r.URL.Path, r.URL.RawPath = "/lib/"+name, ""; strings.HasPrefix(name, "fonts/") {
				r.URL.Path = "/" + name
			}
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		if v := publicMaxAge(r.URL.Path); v != "" {
			w.Header().Set("Cache-Control", v)
		}
		next.ServeHTTP(w, r)
	})
}

// publicMaxAge is the cache policy for public files that aren't content
// hashed but change rarely: a week, then a day of serving the old copy while
// fetching the new one.
func publicMaxAge(path string) string {
	const week = "public, max-age=604800, stale-while-revalidate=86400"
	for _, p := range []string{"/fonts/", "/img/", "/og/", "/lib/"} {
		if strings.HasPrefix(path, p) {
			return week
		}
	}
	switch path {
	case "/favicon.ico", "/favicon.svg", "/apple-touch-icon.png":
		return week
	}
	return ""
}
