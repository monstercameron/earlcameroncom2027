//go:build !(js && wasm)

package ui

import "github.com/monstercameron/GoWebFrameWerks/rx"

// currentSection is the home-page section being read. The server renders
// every page unscrolled, so no section is current there.
func currentSection(*rx.Track) string { return "" }
