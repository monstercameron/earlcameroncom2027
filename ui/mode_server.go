//go:build !(js && wasm)

package ui

func ownerCookie() bool { return false }

func rememberOwner() {}

func forgetOwner() {}

func loadPage(string) {}
