package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The site is dark unless the visitor picks light, and must never paint
// one theme and then switch to the other.
//
// The Widgets mode toggle renders its first mode on the server, since the
// server can't see local storage or the system setting, and hydration then
// applies the real one (GoWebFrameWidgets#165). So dark comes first, and
// the site follows the visitor's choice, not the system's: the server and
// the client agree for everyone who hasn't chosen.
//
// A visitor who picks light also gets the ModeCookie cookie and ?mode=light
// in the address, and the server sends them the page rendered light
// (prerendered once per mode), so their first paint is light too. The URL
// wins over the cookie, so a link keeps the mode it was shared in.
var siteModes = []string{"dark", "light"}

// ModeCookie carries an explicit light choice to the server.
const ModeCookie = "ec-mode"

type modeKey struct{}

// WithRequestMode tells the renderer the mode a request asked for.
func WithRequestMode(ctx context.Context, mode string) context.Context {
	return context.WithValue(ctx, modeKey{}, mode)
}

// newMode makes the page's mode toggle and the data-theme value for the
// page: the request's mode on the server, the toggle's in the browser. It
// keeps the cookie in step with the visitor's choice.
//
// The toggle itself is never set on the server: its stored choice lives in
// a store every server render shares, so setting it for one request would
// leak into the next (GoWebFrameWerks#178).
func newMode(ctx context.Context) (*widgets.ModeToggle, rx.Getter[string]) {
	mode := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{Modes: siteModes, Bar: true, IconOnly: true})
	// The cookie and local storage can drift apart (storage cleared, cookie
	// kept). The server has already painted the cookie's mode, so the
	// browser adopts it rather than switching away from it.
	//
	// A mode in the URL (?mode=light, ?mode=dark) wins over both: the
	// server painted it, and a shared link should look as it did.
	switch m := urlMode(); {
	case m != "":
		mode.Set(m)
	case cookieMode() == "light" && mode.Preference()(rx.Untracked()) == "":
		mode.Set("light")
	}
	// The choice goes to the cookie and to the address bar; KeepModeInLinks
	// carries it across navigations (the router drops the query string).
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		pref := mode.Preference()(t)
		rememberMode(pref)
		showModeInURL(pref)
	})
	if m, _ := ctx.Value(modeKey{}).(string); m == "light" {
		return mode, func(*rx.Track) string { return m }
	}
	return mode, mode.Mode()
}
