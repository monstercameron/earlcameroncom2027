//go:build !(js && wasm)

package ui

func rememberMode(string) {}

// cookieMode is empty on the server, where the request's mode comes in the
// context instead (WithRequestMode).
func cookieMode() string { return "" }

func urlMode() string { return "" }

func showModeInURL(string) {}
