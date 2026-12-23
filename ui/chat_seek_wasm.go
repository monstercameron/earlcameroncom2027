//go:build js && wasm

package ui

import (
	"strings"
	"syscall/js"
	"unicode"
)

// lightUp marks a word in the messages that are drawn, and the k-th match in
// one message in a stronger colour. With show it also brings that one into
// view. It says whether that match is on the page.
func lightUp(word, id string, k int, show bool) bool {
	reg, kind := js.Global().Get("CSS").Get("highlights"), js.Global().Get("Highlight")
	marks := !reg.IsUndefined() && !kind.IsUndefined()
	if marks {
		reg.Call("delete", "ec-find")
		reg.Call("delete", "ec-find-now")
	}
	if word == "" {
		return false
	}
	doc := js.Global().Get("document")
	var all, now js.Value
	if marks {
		all, now = kind.New(), kind.New()
		now.Set("priority", 1)
	}
	found := false
	rows := doc.Call("querySelectorAll", `[data-ec="thread"] [data-row]`)
	for r := range rows.Length() {
		row := rows.Index(r)
		mine, n := row.Call("getAttribute", "data-row").Equal(js.ValueOf(id)), 0
		boxes := row.Call("querySelectorAll", `[data-ec="md"], [data-ec="said"]`)
		for b := range boxes.Length() {
			eachMatch(doc, boxes.Index(b), word, func(rng js.Value) {
				this := mine && n == k
				n++
				if this {
					found = true
					if show {
						intoView(rng)
					}
				}
				if marks && this {
					now.Call("add", rng)
				} else if marks {
					all.Call("add", rng)
				}
			})
		}
	}
	if marks {
		reg.Call("set", "ec-find", all)
		reg.Call("set", "ec-find-now", now)
	}
	return found
}

// eachMatch gives a range for every place in e with the word, whatever the
// elements it runs through.
func eachMatch(doc, e js.Value, word string, fn func(js.Value)) {
	whole, needle := lower(e.Get("textContent").String()), lower(word)
	if !strings.Contains(whole, needle) {
		return
	}
	long, passed := utf16Len(needle), 0
	next := func() int { // the browser counts in UTF-16
		i := strings.Index(whole, needle)
		if i < 0 {
			return -1
		}
		at := passed + utf16Len(whole[:i])
		passed, whole = at+long, whole[i+len(needle):]
		return at
	}
	type part struct {
		node     js.Value
		from, to int
	}
	var parts []part
	end := 0
	for walk := doc.Call("createTreeWalker", e, 4); ; {
		n := walk.Call("nextNode")
		if n.IsNull() {
			break
		}
		l := n.Get("length").Int()
		parts = append(parts, part{n, end, end + l})
		end += l
	}
	i := 0
	for at := next(); at >= 0 && at+long <= end; at = next() {
		for i < len(parts) && parts[i].to <= at {
			i++
		}
		j := i
		for j < len(parts) && parts[j].to < at+long {
			j++
		}
		if j >= len(parts) {
			return
		}
		r := doc.Call("createRange")
		r.Call("setStart", parts[i].node, at-parts[i].from)
		r.Call("setEnd", parts[j].node, at+long-parts[j].from)
		fn(r)
	}
}

// lower keeps the number of letters, which strings.ToLower may not.
func lower(s string) string { return strings.Map(unicode.ToLower, s) }

func utf16Len(s string) (n int) {
	for _, r := range s {
		if n++; r > 0xFFFF {
			n++
		}
	}
	return n
}

// intoView scrolls the conversation so that a range is in its upper half.
func intoView(rng js.Value) {
	e := rng.Get("startContainer").Get("parentElement")
	if d := e.Call("closest", "details:not([open])"); !d.IsNull() {
		d.Set("open", true)
	}
	s := e.Call("closest", `[role="region"]`)
	if s.IsNull() {
		return
	}
	at, box := rng.Call("getBoundingClientRect"), s.Call("getBoundingClientRect")
	top, foot := box.Get("top").Float(), box.Get("bottom").Float()
	if y := at.Get("top").Float(); y < top+40 || at.Get("bottom").Float() > foot-40 {
		s.Set("scrollTop", s.Get("scrollTop").Float()+y-top-(foot-top)*0.35)
	}
}
