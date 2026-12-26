//go:build !js || !wasm

package ui

import "context"

func jobsPrint()                       {}
func jobsPrintLight(_ context.Context) {}
