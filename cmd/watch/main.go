//go:build js && wasm

// Command watch is the production client for the Screening Room (/watch and
// /watch/*, excluding /watch/admin which lives in cmd/private).
package main

import (
	"syscall/js"

	"github.com/monstercameron/earlcameroncom2027/ui"
)

func main() {
	win := js.Global()
	var once js.Func
	once = js.FuncOf(func(js.Value, []js.Value) any { // retires the boot bar
		once.Release()
		win.Get("document").Get("documentElement").Call("setAttribute", "data-ec-ready", "")
		return nil
	})
	win.Call("addEventListener", "fw:ready", once, map[string]any{"once": true})
	_ = ui.NewWatchApp().Mount("#app")
}
