//go:build !js || !wasm

package main

import "testing"

func TestFixCSP(t *testing.T) {
	in := "default-src 'self'; script-src 'self' 'nonce-REQ' 'wasm-unsafe-eval'; style-src 'self' 'nonce-REQ'; object-src 'none'"
	want := "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'nonce-BUILD'; object-src 'none'"
	if got := fixCSP(in, "BUILD"); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
