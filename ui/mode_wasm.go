//go:build js && wasm

package ui

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/web/storage"
)

// rememberMode keeps the light choice in a cookie the server can read; dark
// is the default and needs none.
func rememberMode(pref string) {
	ctx := context.Background()
	if pref == "light" {
		_ = storage.SetCookie(ctx, ModeCookie, "light", storage.CookieOptions{Path: "/", MaxAge: 31536000, HasMaxAge: true, Secure: true, SameSite: storage.SameSiteLax})
		return
	}
	_ = storage.DeleteCookie(ctx, ModeCookie)
}

// cookieMode is the mode the server was told by the cookie.
func cookieMode() string {
	v, _ := storage.Cookie(context.Background(), ModeCookie)
	return v
}

// urlMode is the mode the address asks for, if any.
func urlMode() string {
	q := js.Global().Get("URLSearchParams").New(js.Global().Get("location").Get("search"))
	switch m := q.Call("get", "mode"); {
	case m.IsNull():
		return ""
	case m.String() == "light", m.String() == "dark":
		return m.String()
	}
	return ""
}

// showModeInURL writes the visitor's choice into the address without a
// navigation: ?mode=light, ?mode=dark, or nothing while they haven't
// chosen. It waits a tick, so after a navigation it edits the new entry.
func showModeInURL(pref string) {
	var later js.Func
	later = js.FuncOf(func(js.Value, []js.Value) any {
		later.Release()
		win := js.Global()
		u := win.Get("URL").New(win.Get("location").Get("href"))
		q := u.Get("searchParams")
		if pref == "light" || pref == "dark" {
			if q.Call("get", "mode").String() == pref {
				return nil
			}
			q.Call("set", "mode", pref)
		} else {
			if !q.Call("has", "mode").Bool() {
				return nil
			}
			q.Call("delete", "mode")
		}
		h := win.Get("history")
		h.Call("replaceState", h.Get("state"), "", u.Call("toString"))
		return nil
	})
	js.Global().Call("setTimeout", later, 0)
}

// KeepModeInURL keeps the address's ?mode= across client navigations: the
// router pushes each new address without the query string, and this adds
// the mode back to whatever it pushes. (GoWebFrameWerks has no sticky query
// parameters; this wraps history.pushState for want of one.)
func KeepModeInURL() {
	win := js.Global()
	h := win.Get("history")
	push := h.Get("pushState").Call("bind", h)
	h.Set("pushState", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if mode := urlMode(); mode != "" && len(args) >= 3 && args[2].Type() == js.TypeString {
			u := win.Get("URL").New(args[2].String(), win.Get("location").Get("href").String())
			q := u.Get("searchParams")
			if u.Get("origin").String() == win.Get("location").Get("origin").String() && !q.Call("has", "mode").Bool() {
				q.Call("set", "mode", mode)
				args[2] = js.ValueOf(u.Get("pathname").String() + u.Get("search").String() + u.Get("hash").String())
			}
		}
		vals := make([]any, len(args))
		for i, a := range args {
			vals[i] = a
		}
		return push.Invoke(vals...)
	}))
}
