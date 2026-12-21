//go:build !js || !wasm

package main

import (
	"net/http"
	"strings"
)

// Nothing is compressed per request. cmd/prebuild writes brotli (quality 11)
// and gzip (level 9) siblings for pages, public files and the client bundle
// at build time; Wire's compresshttp.File (pages and public files) and
// Werks' WithAssets (/_fw/assets) only pick one by Accept-Encoding
// (GoWebFrameWerks#166).

// cacheControl lets browsers keep fonts and pictures for a week: they are
// not content hashed, but rarely change, and Werks would revalidate them on
// every view (GoWebFrameWerks#167).
func cacheControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	for _, p := range []string{"/fonts/", "/img/", "/og/"} {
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
