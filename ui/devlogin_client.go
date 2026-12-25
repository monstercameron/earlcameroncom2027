//go:build fwdev && !production

package ui

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// devLoginSection renders the local-only dev sign-in button below the normal
// login form. Compiled only with fwdev && !production.
func devLoginSection(ctx context.Context, rc *router.Context, busy *rx.Signal[bool], failed *rx.Signal[string]) h.Node {
	devBusy := rx.New(false)
	anyBusy := func(t *rx.Track) bool { return busy.Get(t) || devBusy.Get(t) }
	signIn := func() {
		if busy.Peek() || devBusy.Peek() {
			return
		}
		devBusy.Set(true)
		failed.Set("")
		app.Go(ctx, func(ctx context.Context) {
			_, err := AdminDevSignIn.Call(ctx, struct{}{})
			devBusy.Set(false)
			if err != nil {
				failed.Set(messageOf(err))
				return
			}
			rememberOwner()
			next := safeNext(rc.PeekQuery("next"))
			if strings.HasPrefix(next, "/canvas/") {
				loadPage(next)
				return
			}
			rc.Navigate(next, router.WithReplace())
		})
	}
	return h.Div(devLoginBox.Sheet(),
		kit.Button(ctx, kit.ButtonOpts{
			Label:     kit.Lit("Dev sign-in (local only)"),
			Variant:   kit.Secondary,
			Busy:      anyBusy,
			BusyLabel: kit.Lit("Signing in…"),
			OnClick:   signIn,
		}),
		h.P(meta.Sheet(), h.T("Available only in local dev builds on loopback.")),
	)
}
