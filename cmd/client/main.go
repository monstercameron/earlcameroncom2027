//go:build js && wasm

package main

import (
	"strings"
	"syscall/js"

	"github.com/monstercameron/earlcameroncom2027/ui"
)

func main() {
	markReady()
	scrollSamePageFragments()
	ui.KeepModeInURL()
	ui.WatchSections()
	ui.RevealMovements()
	_ = ui.NewApp().Mount("#app")
}

// scrollSamePageFragments scrolls to the target of a same-page "#id" link.
// The router turns a click that changes only the hash into a history entry
// without scrolling, so the jump is made here once the router has handled
// the click. Remove when GoWebFrameWerks scrolls on hash-only navigation.
func scrollSamePageFragments() {
	win := js.Global()
	doc := win.Get("document")
	onClick := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ev := args[0]
		if ev.Get("button").Int() != 0 || ev.Get("metaKey").Bool() || ev.Get("ctrlKey").Bool() || ev.Get("shiftKey").Bool() || ev.Get("altKey").Bool() {
			return nil
		}
		a := ev.Get("target").Call("closest", "a[href]")
		if a.IsNull() {
			return nil
		}
		u := win.Get("URL").New(a.Get("href").String(), win.Get("location").Get("href").String())
		id := strings.TrimPrefix(u.Get("hash").String(), "#")
		if id == "" || u.Get("pathname").String() != win.Get("location").Get("pathname").String() {
			return nil
		}
		var later js.Func
		later = js.FuncOf(func(js.Value, []js.Value) any {
			later.Release()
			if el := doc.Call("getElementById", id); !el.IsNull() {
				el.Call("scrollIntoView")
			}
			return nil
		})
		win.Call("setTimeout", later, 0)
		return nil
	})
	doc.Call("addEventListener", "click", onClick, true)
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
