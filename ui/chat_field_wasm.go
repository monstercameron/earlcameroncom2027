//go:build js && wasm

package ui

import (
	"context"
	"strings"
	"syscall/js"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// micAt is the Dictate button of the field that has the focus.
type micAt struct {
	c          *chatState
	box        js.Value   // the button with its note; undefined while there is none
	field      js.Value   // the field it is for
	frame      js.Value   // the canvas that is in: a page of ours in this one
	clips      []js.Value // what the field can be scrolled out of
	run        *fieldRun  // while it listens
	dirty      bool       // the field was changed by us, which browsers don't tell of
	turn, note int
}

// fieldRun is one stretch of speaking into a field.
type fieldRun struct {
	field         js.Value
	rich          bool     // a page that is edited, not a field
	at            js.Value // where in it
	before, after string
	wrote         string // what the field should still say
	said, all     string
	over          bool // the field was changed by somebody else, or is gone
	writing       bool // the change is ours
}

const micWho = "field"

// microphoneOn says whether something is listening.
func microphoneOn() bool { return listening != nil && !listening.stop }

// fieldMics gives every field its Dictate button.
func fieldMics(ctx context.Context, c *chatState) {
	m, doc := &micAt{c: c}, js.Global().Get("document")
	look := func() {
		a, frame := doc.Get("activeElement"), js.Undefined()
		if a.Truthy() && a.Get("tagName").String() == "IFRAME" && a.Call("hasAttribute", "data-canvas").Bool() {
			if in := a.Get("contentDocument"); in.Truthy() { // not one of somebody else's
				frame, a = a, in.Get("activeElement")
			}
		}
		switch {
		case m.has(a): // the button itself
		case takesSpeech(a) && canListen():
			m.show(a, frame)
		default:
			m.hide()
		}
	}
	on(ctx, doc, "focusin", func(js.Value) { look() })
	on(ctx, doc, "focusout", func(e js.Value) {
		if !e.Get("relatedTarget").Truthy() { // or focusin says where it went
			time.AfterFunc(50*time.Millisecond, look)
		}
	})
	place := func(js.Value) { m.place() }
	onCapture(ctx, js.Global(), "scroll", place)
	on(ctx, js.Global(), "resize", place)
	onCapture(ctx, doc, "keydown", m.key)
	onCapture(ctx, doc, "input", func(e js.Value) { // the owner types on
		if r := m.run; r != nil && !r.writing && r.field.Equal(e.Get("target")) {
			r.lost()
		}
	})
	look()
	go func() { // dialogs slide in, what is above a field grows, and nobody tells what goes on in a canvas
		for rest(ctx, 200*time.Millisecond) {
			look()
			m.place()
		}
		m.hide()
	}()
}

// takesSpeech says whether an element is a field for words. Numbers, times,
// addresses of the web and secrets are typed, and the message box has its own
// button.
func takesSpeech(e js.Value) bool {
	if !e.Truthy() || e.Get("nodeType").Int() != 1 {
		return false
	}
	if e.Get("isContentEditable").Truthy() { // a drawing has no such thing
		return true
	}
	switch e.Get("tagName").String() {
	case "TEXTAREA":
	case "INPUT":
		if t := e.Get("type").String(); t != "text" && t != "search" {
			return false
		}
	default:
		return false
	}
	switch e.Get("name").String() {
	case "access-token", "extra-headers", "uri", "server-address":
		return false
	}
	switch e.Get("inputMode").String() {
	case "numeric", "decimal", "tel", "email", "url":
		return false
	}
	return !e.Get("readOnly").Bool() && !e.Get("disabled").Bool() && e.Call("closest", `[data-ec="composer"]`).IsNull()
}

func (m *micAt) has(e js.Value) bool {
	return m.box.Truthy() && e.Truthy() && m.box.Call("contains", e).Bool()
}

func (m *micAt) button() js.Value { return m.box.Call("querySelector", "button") }

func (m *micAt) show(field, frame js.Value) {
	if m.box.Truthy() && m.field.Equal(field) && m.box.Get("isConnected").Bool() {
		return
	}
	m.hide()
	mold := js.Global().Get("document").Call("querySelector", `[data-ec="mic-mold"] > *`)
	if mold.IsNull() {
		return
	}
	m.field, m.frame, m.box = field, frame, mold.Call("cloneNode", true)
	m.box.Call("setAttribute", "data-ec", "mic")
	m.clips = nil
	for p := flip(frame.Truthy(), frame, field).Get("parentElement"); p.Truthy(); p = p.Get("parentElement") {
		if js.Global().Call("getComputedStyle", p).Get("overflowY").String() != "visible" {
			m.clips = append(m.clips, p)
		}
	}
	name := fieldName(field)
	b := m.button()
	b.Call("setAttribute", "aria-label", strings.TrimSpace("Dictate "+name))
	press, keep := js.FuncOf(func(js.Value, []js.Value) any { m.press(); return nil }), js.FuncOf(func(_ js.Value, a []js.Value) any {
		a[0].Call("preventDefault") // the field keeps the focus, and its caret
		return nil
	})
	b.Call("addEventListener", "click", press)
	m.box.Call("addEventListener", "mousedown", keep)
	box := m.box
	flip(frame.Truthy(), frame, field).Call("after", box) // so that Tab leads to it
	go func() {                                           // they go with it
		for box.Get("isConnected").Bool() {
			time.Sleep(time.Second)
		}
		press.Release()
		keep.Release()
	}()
	m.place()
}

func fieldName(e js.Value) string {
	if l := e.Get("labels"); l.Truthy() && l.Length() > 0 {
		return "into " + cutText(l.Index(0).Get("textContent").String(), 60)
	}
	if s := e.Call("getAttribute", "aria-label"); s.Type() == js.TypeString {
		return "into " + cutText(s.String(), 60)
	}
	return ""
}

// hide takes the button away. What is still being heard goes into the field.
func (m *micAt) hide() {
	if !m.box.Truthy() {
		return
	}
	if m.run != nil {
		stopListening()
	} else {
		m.tellChange()
	}
	m.box.Call("remove")
	m.box, m.clips = js.Undefined(), nil
}

// tellChange says that the field has another value, as the browser does when
// one that was typed into is left.
func (m *micAt) tellChange() {
	if m.dirty && m.field.Truthy() && m.field.Get("isConnected").Bool() {
		m.field.Call("dispatchEvent", js.Global().Get("Event").New("change", map[string]any{"bubbles": true}))
	}
	m.dirty = false
}

// place keeps the button at the field's upper right: in the line of its
// label, or inside where there is no room above.
func (m *micAt) place() {
	if !m.box.Truthy() {
		return
	}
	if !m.box.Get("isConnected").Bool() || !m.field.Get("isConnected").Bool() {
		m.hide()
		return
	}
	style := m.box.Get("style")
	f, b := m.field.Call("getBoundingClientRect"), m.box.Call("getBoundingClientRect")
	num := func(v js.Value, k string) float64 { return v.Get(k).Float() }
	left, top := num(f, "right")-num(b, "width"), num(f, "top")-num(b, "height")-2
	fieldTop := num(f, "top")
	switch {
	case m.frame.Truthy(): // over the cell, the note or the line, or else under it
		o := m.frame.Call("getBoundingClientRect")
		if top < 0 {
			top = min(num(f, "bottom")+2, num(o, "height")-num(b, "height")-2)
		}
		left = min(max(left, 0), num(o, "width")-num(b, "width")-2) + num(o, "left")
		top += num(o, "top")
		fieldTop = num(o, "top") + 1
	case !m.roomAbove(f, left):
		top, left = num(f, "top")+3, left-3
		if m.field.Get("tagName").String() == "INPUT" {
			top = num(f, "top") + (num(f, "height")-num(b, "height"))/2
		}
		if x := m.field.Get("parentElement").Call("querySelector", ":scope > button"); x.Truthy() && !m.has(x) { // the one that empties a search
			if r := x.Call("getBoundingClientRect"); num(r, "width") > 0 && num(r, "top") < num(f, "bottom") && num(r, "left") > num(f, "left") && num(r, "left") < num(f, "right") {
				left = min(left, num(r, "left")-num(b, "width")-3)
			}
		}
	}
	// Fixed is to the window, except inside of what is moved or contained: so
	// it goes by how far it is off.
	at := func(k string) float64 { return js.Global().Call("parseFloat", style.Get(k)).Float() }
	x, y := at("left"), at("top")
	if x != x || y != y {
		x, y = num(b, "left"), num(b, "top")
		style.Set("left", px(x))
		style.Set("top", px(y))
		b = m.box.Call("getBoundingClientRect")
	}
	if dx, dy := left-num(b, "left"), top-num(b, "top"); dx*dx+dy*dy > 0.3 {
		style.Set("left", px(x+dx))
		style.Set("top", px(y+dy))
	}
	seen := "visible"
	for _, p := range m.clips { // scrolled away with its field
		if r := p.Call("getBoundingClientRect"); fieldTop < num(r, "top")-1 || fieldTop > num(r, "bottom")-8 {
			seen = "hidden"
		}
	}
	if style.Get("visibility").String() != seen && !m.has(js.Global().Get("document").Get("activeElement")) {
		style.Set("visibility", seen)
	}
}

func px(v float64) string { return js.Global().Get("String").Invoke(v).String() + "px" }

// roomAbove says whether the line over a field has its label in it, and room
// for the button beside that.
func (m *micAt) roomAbove(f js.Value, left float64) bool {
	l := m.field.Get("labels")
	if !l.Truthy() || l.Length() == 0 {
		return false
	}
	doc := js.Global().Get("document")
	words := doc.Call("createRange") // the label's box can be as wide as the field
	words.Call("selectNodeContents", l.Index(0))
	r := words.Call("getBoundingClientRect")
	return r.Get("width").Float() > 8 && r.Get("height").Float() > 8 && r.Get("bottom").Float() <= f.Get("top").Float()+2 && r.Get("top").Float() > f.Get("top").Float()-60 && r.Get("right").Float() < left-8
}

// say shows a note at the button for a while.
func (m *micAt) say(s string, long time.Duration) {
	if !m.box.Truthy() {
		return
	}
	p := m.box.Call("querySelector", "p")
	p.Set("textContent", s)
	p.Set("hidden", s == "")
	if m.note++; long > 0 {
		n := m.note
		time.AfterFunc(long, func() {
			if n == m.note {
				m.say("", 0)
			}
		})
	}
}

func (m *micAt) key(e js.Value) {
	if !m.box.Truthy() {
		return
	}
	switch k := e.Get("key").String(); {
	case k == "Escape" && m.run != nil: // it ends that, and not the dialog too
		e.Call("preventDefault")
		e.Call("stopPropagation")
		stopListening()
	case k == "Enter" && m.dirty && m.field.Equal(e.Get("target")) && m.field.Get("tagName").String() == "INPUT":
		time.AfterFunc(50*time.Millisecond, m.tellChange)
	}
}

// press starts listening, or ends it.
func (m *micAt) press() {
	c := m.c
	if m.run != nil {
		stopListening()
		return
	}
	if listening != nil && !c.hearing.Peek() && listening.Who != micWho {
		m.say("The microphone is in use. End that first.", 5*time.Second)
		return
	}
	c.stopReading()
	r := &fieldRun{field: m.field, rich: m.field.Get("isContentEditable").Truthy()}
	if r.rich {
		r.at = caretIn(r.field)
	} else {
		r.wrote = r.field.Get("value").String()
		u := utf16.Encode([]rune(r.wrote)) // browsers count in these
		from, to := min(r.field.Get("selectionStart").Int(), len(u)), min(r.field.Get("selectionEnd").Int(), len(u))
		r.before, r.after = string(utf16.Decode(u[:from])), string(utf16.Decode(u[to:]))
	}
	m.say("", 0)
	m.turn++
	turn := m.turn
	m.run = r
	m.label(true)
	listen(hearing{Who: micWho, Lang: c.myLang(), Quiet: 2 * time.Minute, Heard: func(all string) {
		if r.all = all; r.rich {
			if turn == m.turn {
				m.say(strings.TrimSpace(strings.TrimPrefix(all, r.said)), 0)
			}
			return
		}
		r.write(m, all)
	}, Said: func(p string) {
		if r.rich {
			r.put(m, p)
			r.said = strings.TrimSpace(r.said + " " + p)
		}
	}, Done: func(problem string) {
		if left, ok := strings.CutPrefix(r.all, r.said); r.rich && ok && strings.TrimSpace(left) != "" {
			r.put(m, strings.TrimSpace(left))
		}
		if turn != m.turn {
			return
		}
		m.run = nil
		if m.box.Truthy() && m.field.Equal(r.field) {
			m.label(false)
			m.say(problem, 8*time.Second)
			if a := js.Global().Get("document").Get("activeElement"); m.has(a) && r.field.Get("isConnected").Bool() {
				r.field.Call("focus", map[string]any{"preventScroll": true})
			}
			return
		}
		m.tellChange() // the field was left while the last words were on their way
		if problem != "" {
			c.problem.Set(problem)
		}
	}})
}

func (m *micAt) label(on bool) {
	b := m.button()
	b.Set("textContent", flip(on, "Stop dictating", "Dictate"))
	b.Call("setAttribute", "aria-label", strings.TrimSpace(flip(on, "Stop dictating ", "Dictate ")+fieldName(m.field)))
	if on {
		b.Call("setAttribute", "data-on", "")
	} else {
		b.Call("removeAttribute", "data-on")
	}
	m.place()
}

// lost says whether the field no longer is as we left it. Then what is said
// has no place there any more.
func (r *fieldRun) lost() bool {
	if !r.over && (!r.field.Get("isConnected").Bool() || !r.rich && r.field.Get("value").String() != r.wrote) {
		r.over = true
		stopListening()
	}
	return r.over
}

// write puts what was heard so far into the field.
func (r *fieldRun) write(m *micAt, heard string) {
	if r.lost() {
		return
	}
	text, at := spliced(r.before, heard, r.after)
	if most := r.field.Get("maxLength").Int(); most > 0 && units(text) > most {
		return // the field is full
	}
	if text == r.wrote {
		return
	}
	of := flip(r.field.Get("tagName").String() == "INPUT", "HTMLInputElement", "HTMLTextAreaElement")
	js.Global().Get("Object").Call("getOwnPropertyDescriptor", js.Global().Get(of).Get("prototype"), "value").Get("set").Call("call", r.field, text)
	m.dirty, r.writing = true, true
	r.field.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
	r.writing = false
	r.wrote = r.field.Get("value").String()
	if a := r.field.Get("ownerDocument").Get("activeElement"); a.Equal(r.field) || m.has(a) {
		n := units(text[:at])
		r.field.Call("setSelectionRange", n, n)
	}
}

// units is how long a browser takes a text to be.
func units(s string) int { return len(utf16.Encode([]rune(s))) }

// caretIn is where the caret is inside of an element, or undefined.
func caretIn(e js.Value) js.Value {
	s := e.Get("ownerDocument").Call("getSelection")
	if s.IsNull() || s.Get("rangeCount").Int() == 0 {
		return js.Undefined()
	}
	g := s.Call("getRangeAt", 0)
	if !e.Call("contains", g.Get("commonAncestorContainer")).Bool() {
		return js.Undefined()
	}
	return g.Call("cloneRange")
}

// put writes a phrase where the caret of an edited page is, as if typed.
func (r *fieldRun) put(m *micAt, phrase string) {
	if r.lost() {
		return
	}
	doc := r.field.Get("ownerDocument")
	if a := doc.Get("activeElement"); !a.Equal(r.field) {
		if a.Truthy() && !m.has(a) && !a.Equal(doc.Get("body")) {
			r.over = true // the owner writes somewhere else by now
			stopListening()
			return
		}
		r.field.Call("focus", map[string]any{"preventScroll": true})
		if r.at.Truthy() {
			s := doc.Call("getSelection")
			s.Call("removeAllRanges")
			s.Call("addRange", r.at)
		}
	}
	if g := caretIn(r.field); g.Truthy() {
		if n, i := g.Get("startContainer"), g.Get("startOffset").Int(); n.Get("nodeType").Int() == 3 && i > 0 {
			if u := utf16.Encode([]rune(n.Get("data").String())); i <= len(u) && !unicode.IsSpace(rune(u[i-1])) {
				phrase = " " + phrase
			}
		}
	}
	doc.Call("execCommand", "insertText", false, phrase)
	r.at = caretIn(r.field)
}

// onCapture is on, before anything on the page is told.
func onCapture(ctx context.Context, target js.Value, event string, fn func(js.Value)) {
	f := js.FuncOf(func(_ js.Value, args []js.Value) any { fn(args[0]); return nil })
	target.Call("addEventListener", event, f, true)
	rx.OnCleanup(ctx, func() {
		target.Call("removeEventListener", event, f, true)
		f.Release()
	})
}
