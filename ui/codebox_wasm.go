package ui

import (
	"context"
	"syscall/js"
	"unicode/utf16"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// atByte and atUnit turn the browser's places in a text (UTF-16) into ours.
func atByte(s string, unit int) int {
	for i, r := range s {
		if unit <= 0 {
			return i
		}
		unit -= utf16.RuneLen(r)
	}
	return len(s)
}

func atUnit(s string, at int) (n int) {
	for _, r := range s[:at] {
		n += utf16.RuneLen(r)
	}
	return
}

// codeKeys colours a code box as it is typed in, and gives it its keys.
func codeKeys(ctx context.Context, box *h.ElRef, lang string, text *rx.Signal[string], save func()) {
	b, ok := box.JS()
	if !ok {
		return
	}
	area, ink := b.Call("querySelector", "textarea"), b.Call("querySelector", "[data-ink]")
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { ink.Set("innerHTML", tint(lang, text.Get(t))+"\n") })
	free := false // Tab goes to the next control
	on(ctx, area, "blur", func(js.Value) { free = false })
	on(ctx, area, "keydown", func(e js.Value) {
		if e.Get("isComposing").Truthy() || !e.Get("key").Truthy() {
			return
		}
		key, mod := e.Get("key").String(), e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool()
		switch {
		case mod && !e.Get("shiftKey").Bool() && (key == "s" || key == "S"):
			e.Call("preventDefault")
			e.Call("stopPropagation")
			save()
			return
		case key == "Escape" && !free:
			free = true
			e.Call("preventDefault") // a dialog around it stays open the first time
			e.Call("stopPropagation")
			return
		case key == "Shift" || key == "Control":
			return
		case key == "Tab" && !free && !mod && !e.Get("altKey").Bool():
			if e.Get("shiftKey").Bool() {
				key = "Shift+Tab"
			}
		case key == "/" && mod, key == "Enter" && !mod && !e.Get("shiftKey").Bool():
		default:
			free = false
			return
		}
		if free {
			free = false
			return
		}
		src := area.Get("value").String()
		c, ok := codeKey(src, lang, key, atByte(src, area.Get("selectionStart").Int()), atByte(src, area.Get("selectionEnd").Int()))
		if !ok {
			if key != "Enter" {
				e.Call("preventDefault")
			}
			return
		}
		e.Call("preventDefault")
		e.Call("stopPropagation")
		area.Call("setSelectionRange", atUnit(src, c.a), atUnit(src, c.b))
		doc := js.Global().Get("document")
		if c.put == "" {
			doc.Call("execCommand", "delete")
		} else {
			doc.Call("execCommand", "insertText", false, c.put) // which can be undone
		}
		now := area.Get("value").String()
		area.Call("setSelectionRange", atUnit(now, min(c.from, len(now))), atUnit(now, min(c.to, len(now))))
	})
}

// shutMenus closes the menus that are open.
func shutMenus() {
	for l, i := js.Global().Get("document").Call("querySelectorAll", `button[data-menu][aria-expanded="true"]`), 0; i < l.Length(); i++ {
		l.Index(i).Call("click")
	}
}
