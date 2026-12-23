//go:build js && wasm

package main

import (
	"syscall/js"

	"github.com/monstercameron/earlcameroncom2027/ui"
)

func main() {
	markReady()
	ui.WatchSections()
	ui.RevealMovements()
	_ = newApp().Mount("#app")
}

// markReady sets data-ec-ready on the html element when the app has mounted
// and dispatched fw:ready, which retires the boot bar (bootBar in ui/style.go).
func markReady() {
	win := js.Global()
	var once js.Func
	once = js.FuncOf(func(js.Value, []js.Value) any {
		once.Release()
		win.Get("document").Get("documentElement").Call("setAttribute", "data-ec-ready", "")
		return nil
	})
	win.Call("addEventListener", "fw:ready", once, map[string]any{"once": true})
}
