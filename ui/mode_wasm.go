//go:build js && wasm

package ui

import (
	"context"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/storage"
)

func isHTTPS() bool {
	return js.Global().Get("location").Get("protocol").String() == "https:"
}

// ownerCookie reports whether the owner is signed in on this browser. It
// only decides whether the menu shows a link; the server checks the session.
func ownerCookie() bool {
	v, _ := storage.Cookie(context.Background(), OwnerCookie)
	return v != ""
}

// rememberOwner is for a sign-in, which loads no page for the server to set it on.
func rememberOwner() {
	_ = storage.SetCookie(context.Background(), OwnerCookie, "1", storage.CookieOptions{Path: "/", MaxAge: 30 * 24 * 3600, HasMaxAge: true, Secure: isHTTPS(), SameSite: storage.SameSiteLax})
	ownerSeen = true
}

// loadPage leaves for a page the client doesn't draw.
func loadPage(path string) { js.Global().Get("location").Call("replace", path) }

func forgetOwner() {
	_ = storage.SetCookie(context.Background(), OwnerCookie, "", storage.CookieOptions{Path: "/", MaxAge: -1, HasMaxAge: true, Expires: time.Unix(0, 0).UTC(), Secure: isHTTPS(), SameSite: storage.SameSiteLax})
	ownerSeen = false
}
