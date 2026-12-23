//go:build js && wasm

package ui

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/web/storage"
)

// ownerCookie reports whether the owner is signed in on this browser. It
// only decides whether the menu shows a link; the server checks the session.
func ownerCookie() bool {
	v, _ := storage.Cookie(context.Background(), OwnerCookie)
	return v != ""
}

// rememberOwner is for a sign-in, which loads no page for the server to set it on.
func rememberOwner() {
	_ = storage.SetCookie(context.Background(), OwnerCookie, "1", storage.CookieOptions{Path: "/", MaxAge: 30 * 24 * 3600, HasMaxAge: true, Secure: true, SameSite: storage.SameSiteLax})
	ownerSeen = true
}

// loadPage leaves for a page the client doesn't draw.
func loadPage(path string) { js.Global().Get("location").Call("replace", path) }

func forgetOwner() { _ = storage.DeleteCookie(context.Background(), OwnerCookie); ownerSeen = false }
