//go:build js && wasm

package ui

import (
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// section is the home-page section being read, so the menu can underline its
// link. Only the browser has one: there is one reader per client, and
// WatchSections sets it as the page scrolls.
var section = rx.New("")

func currentSection(t *rx.Track) string { return section.Get(t) }

// WatchSections keeps section in step with the scroll position: the current
// section is the last one whose top has passed a third of the way down the
// window, or the last section once the page is scrolled to the end. Off the
// home page it is empty.
func WatchSections() {
	win := js.Global()
	doc := win.Get("document")
	pending := false
	var measure js.Func
	measure = js.FuncOf(func(js.Value, []js.Value) any {
		pending = false
		cur := ""
		if _, p := splitLang(win.Get("location").Get("pathname").String()); p == "/" {
			line := win.Get("innerHeight").Float() / 3
			end := win.Get("scrollY").Float()+win.Get("innerHeight").Float() >= doc.Get("documentElement").Get("scrollHeight").Float()-2
			for _, id := range sections {
				el := doc.Call("getElementById", id)
				if el.IsNull() {
					continue
				}
				if end || el.Call("getBoundingClientRect").Get("top").Float() <= line {
					cur = id
				}
			}
		}
		section.Set(cur)
		return nil
	})
	schedule := js.FuncOf(func(js.Value, []js.Value) any {
		if !pending {
			pending = true
			win.Call("requestAnimationFrame", measure)
		}
		return nil
	})
	opts := map[string]any{"passive": true}
	win.Call("addEventListener", "scroll", schedule, js.ValueOf(opts))
	win.Call("addEventListener", "resize", schedule, js.ValueOf(opts))
	win.Call("addEventListener", "popstate", schedule)
	win.Call("setTimeout", schedule, 500)
}

// RevealMovements turns on the arrival motion: each [data-move] section is
// marked data-seen as it scrolls into view, which draws its hairline and
// settles its heading (see revealHide in style.go). Sections already on
// screen are marked before the switch, so nothing visible is hidden. Readers
// who ask for reduced motion, and browsers without IntersectionObserver, get
// the finished page.
func RevealMovements() {
	win := js.Global()
	if win.Get("IntersectionObserver").IsUndefined() || win.Call("matchMedia", "(prefers-reduced-motion: reduce)").Get("matches").Bool() {
		return
	}
	doc := win.Get("document")
	seen := func(el js.Value) { el.Call("setAttribute", "data-seen", "") }
	var io js.Value
	onSeen := js.FuncOf(func(_ js.Value, args []js.Value) any {
		entries := args[0]
		for i := 0; i < entries.Length(); i++ {
			e := entries.Index(i)
			if e.Get("isIntersecting").Bool() {
				seen(e.Get("target"))
				io.Call("unobserve", e.Get("target"))
			}
		}
		return nil
	})
	io = win.Get("IntersectionObserver").New(onSeen, map[string]any{"rootMargin": "0px 0px -12% 0px"})
	// watch marks what is already in view and observes the rest. It runs
	// again whenever the page changes, for client-side navigation.
	watch := func() {
		h := win.Get("innerHeight").Float()
		list := doc.Call("querySelectorAll", "[data-move]:not([data-seen])")
		for i := 0; i < list.Length(); i++ {
			el := list.Index(i)
			if el.Get("dataset").Get("watched").Truthy() {
				continue
			}
			el.Get("dataset").Set("watched", "1")
			if el.Call("getBoundingClientRect").Get("top").Float() < h*0.88 {
				seen(el)
				continue
			}
			io.Call("observe", el)
		}
	}
	watch()
	doc.Get("documentElement").Call("setAttribute", "data-reveal", "on")
	pending := false
	var run js.Func
	run = js.FuncOf(func(js.Value, []js.Value) any { pending = false; watch(); return nil })
	mo := win.Get("MutationObserver").New(js.FuncOf(func(js.Value, []js.Value) any {
		if !pending {
			pending = true
			win.Call("requestAnimationFrame", run)
		}
		return nil
	}))
	mo.Call("observe", doc.Get("body"), map[string]any{"childList": true, "subtree": true, "attributes": true, "attributeFilter": []any{"aria-label"}})
}
