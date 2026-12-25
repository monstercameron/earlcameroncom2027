//go:build !(js && wasm)

package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/router"
)

// detachLoad is a no-op outside js/wasm; see load_wasm.go (GoWebFrameWerks#273).
func detachLoad[T any](fn func(context.Context, *router.Context) (T, error)) func(context.Context, *router.Context) (T, error) {
	return fn
}
