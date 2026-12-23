package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The site is dark unless the visitor picks light, and must never paint
// one theme and then switch to the other.
//
// The server can't see local storage or the system setting. So dark comes
// first, and the site follows the visitor's choice, not the system's: the
// server and the client agree for everyone who hasn't chosen.
//
// A visitor who picks light also gets the ModeCookie cookie and ?mode=light
// in the address, and the server sends them the page rendered light
// (prerendered once per mode; widgets.WithMode seeds the toggle), so their
// first paint is light too. The URL wins over the cookie, so a link keeps
// the mode it was shared in.
var siteModes = []string{"dark", "light"}

// ModeCookie carries an explicit choice to the server. The toggle writes it.
const ModeCookie = "ec-mode"

// modeParam is the query parameter that carries the mode; the router keeps
// it across navigations (router.StickyQuery in newApp).
const modeParam = "mode"

// newMode makes the page's mode toggle and the data-theme value for the
// page, and keeps the address in step with the visitor's choice.
func newMode(ctx context.Context) (*widgets.ModeToggle, rx.Getter[string]) {
	// Read first: the new toggle makes the cookie agree with local storage,
	// so it removes the cookie of a visitor whose storage is empty.
	kept, _ := storage.Cookie(ctx, ModeCookie)
	rc := router.From(ctx)
	var mode *widgets.ModeToggle
	// The choice goes to the address bar, through the router, so that the
	// next link carries the new mode and not the one the page came with. This
	// waits until the toggle is on the page: on the first page an effect of
	// the render itself runs before the router has settled, and navigating
	// then builds the page again (without end where it has a loader).
	show := h.OnMount(func(ctx context.Context, _ *h.ElRef) {
		rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
			if pref := mode.Preference()(t); pref != "" && rc.PeekQuery(modeParam) != pref {
				rc.SetQuery(modeParam, pref, router.WithReplace(), router.WithScroll(false))
			}
		})
	})
	mode = widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{Modes: siteModes, Bar: true, IconOnly: true, Cookie: ModeCookie,
		Common: kit.Common{Attrs: []h.Item{show}}})
	// The cookie and local storage can drift apart (storage cleared, cookie
	// kept). The server has already painted the cookie's mode, so the
	// browser adopts it rather than switching away from it.
	//
	// A mode in the URL (?mode=light, ?mode=dark) wins over both: the
	// server painted it, and a shared link should look as it did.
	//
	// On the server Set does nothing: the request's mode is seeded.
	switch m := rc.PeekQuery(modeParam); {
	case m == "light", m == "dark":
		mode.Set(m)
	case kept == "light" && mode.Preference()(rx.Untracked()) == "":
		mode.Set(kept)
	}
	return mode, mode.Mode()
}
