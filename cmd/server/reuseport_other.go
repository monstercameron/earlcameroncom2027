//go:build !linux && (!js || !wasm)

package main

import "errors"

func setReusePort(uintptr) error { return errors.New("REUSE_PORT is only supported on Linux") }
