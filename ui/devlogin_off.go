//go:build !fwdev || production

package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// devLoginSection is compiled out outside local dev builds.
func devLoginSection(context.Context, *router.Context, *rx.Signal[bool], *rx.Signal[string]) h.Node {
	return h.None()
}
