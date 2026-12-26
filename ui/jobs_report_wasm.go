//go:build js && wasm

package ui

import (
	"context"
	"syscall/js"
)

// jobsPrint opens the browser's own print window, which also saves a PDF.
func jobsPrint() { js.Global().Call("print") }

// jobsPrintLight prints the page in its light colours, however it was started:
// browsers leave out backgrounds, and the light text of the dark mode would be
// lost on white paper. The mode the owner chose comes back afterwards.
func jobsPrintLight(ctx context.Context) {
	win, was := js.Global(), ""
	shell := func() js.Value {
		return js.Global().Get("document").Call("querySelector", `[data-ec="workspace"]`)
	}
	on(ctx, win, "beforeprint", func(js.Value) {
		if el := shell(); !el.IsNull() && was == "" {
			was = el.Call("getAttribute", "data-theme").String()
			el.Call("setAttribute", "data-theme", "light")
		}
	})
	on(ctx, win, "afterprint", func(js.Value) {
		if el := shell(); !el.IsNull() && was != "" {
			el.Call("setAttribute", "data-theme", was)
		}
		was = ""
	})
}
