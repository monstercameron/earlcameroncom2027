//go:build js && wasm

// Command private is the production client for the pages only Earl uses: the
// blog editor and the chat.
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
	_ = ui.NewPrivateApp().Mount("#app")
}
