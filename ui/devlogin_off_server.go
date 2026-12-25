//go:build (!js || !wasm) && (!fwdev || production)

package ui

import "net/http"

// isDevLoopbackRequest always returns false outside local dev builds.
func isDevLoopbackRequest(*http.Request) bool { return false }
