//go:build js && wasm

package ui

import (
	"context"
	"path"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// The browser's part of chat_blocks.go and canvas.go.

func elText(el *h.ElRef, sel string) string {
	v, ok := el.JS()
	if !ok {
		return ""
	}
	if v = v.Call("querySelector", sel); v.IsNull() {
		return ""
	}
	return v.Get("textContent").String()
}

func tableCells(box *h.ElRef) (out [][]string) {
	v, ok := box.JS()
	if !ok {
		return nil
	}
	for rows, i := v.Call("querySelectorAll", "tr"), 0; i < rows.Length(); i++ {
		var r []string
		for cells, j := rows.Index(i).Get("cells"), 0; j < cells.Length(); j++ {
			r = append(r, strings.TrimSpace(cells.Index(j).Get("innerText").String()))
		}
		out = append(out, r)
	}
	return out
}

// flash shows a button's answer in its place for a moment.
func flash(b *h.ElRef, said string) {
	v, ok := b.JS()
	if !ok || !v.Get("dataset").Get("was").IsUndefined() {
		return
	}
	was := v.Get("textContent").String()
	v.Get("dataset").Set("was", was)
	v.Set("textContent", said)
	time.AfterFunc(2*time.Second, func() {
		v.Set("textContent", was)
		v.Get("dataset").Delete("was")
	})
}

func saveBlob(name string, blob js.Value) {
	u := js.Global().Get("URL").Call("createObjectURL", blob)
	a := js.Global().Get("document").Call("createElement", "a")
	a.Set("href", u)
	a.Set("download", name)
	a.Call("click")
	time.AfterFunc(10*time.Second, func() { js.Global().Get("URL").Call("revokeObjectURL", u) })
}

func saveText(name, mime, text string) {
	saveBlob(name, js.Global().Get("Blob").New([]any{text}, map[string]any{"type": mime}))
}

// savePicture draws an SVG of ours at twice its size and saves it as a PNG.
func savePicture(src, name string, done func(bool)) {
	img := js.Global().Get("Image").New()
	var load, fail, made js.Func
	end := func(ok bool) {
		load.Release()
		fail.Release()
		made.Release()
		done(ok)
	}
	made = js.FuncOf(func(_ js.Value, a []js.Value) any {
		if a[0].IsNull() {
			end(false)
			return nil
		}
		saveBlob(name, a[0])
		end(true)
		return nil
	})
	load = js.FuncOf(func(js.Value, []js.Value) any {
		w, ht := img.Get("naturalWidth").Int()*2, img.Get("naturalHeight").Int()*2
		cv := js.Global().Get("document").Call("createElement", "canvas")
		cv.Set("width", w)
		cv.Set("height", ht)
		x := cv.Call("getContext", "2d")
		x.Set("fillStyle", "white")
		x.Call("fillRect", 0, 0, w, ht)
		x.Call("drawImage", img, 0, 0, w, ht)
		cv.Call("toBlob", made, "image/png")
		return nil
	})
	fail = js.FuncOf(func(js.Value, []js.Value) any { end(false); return nil })
	img.Set("onload", load)
	img.Set("onerror", fail)
	img.Set("src", src)
}

// frameDo tells the page in the frame that sel finds to do something, such
// as to let the owner point at a part of it.
func frameDo(sel, what string, on bool) {
	f := js.Global().Get("document").Call("querySelector", sel)
	if f.IsNull() {
		return
	}
	if on && what == "point" {
		f.Call("focus")
	}
	f.Get("contentWindow").Call("postMessage", map[string]any{"canvasDo": map[string]any{what: on}}, pageOrigin())
}

// frameNotes tells a sheet which of its cells have open notes.
func frameNotes(id string, l []ChatRemark) {
	f := js.Global().Get("document").Call("querySelector", `[data-ec="doc"] iframe[data-canvas="`+id+`"]`)
	if f.IsNull() {
		return // it isn't there yet, and knows them itself when it is
	}
	out := []any{}
	for _, n := range l {
		if at, _, _ := strings.Cut(n.Quote, "\n"); !n.Done {
			out = append(out, map[string]any{"at": at, "text": n.Text})
		}
	}
	f.Get("contentWindow").Call("postMessage", map[string]any{"canvasDo": map[string]any{"notes": out}}, pageOrigin())
}

// frameSave has the page around a canvas save it as a picture or a video.
func frameSave(id, as string) bool {
	f := js.Global().Get("document").Call("querySelector", `[data-ec="doc"] iframe[data-canvas="`+id+`"]`)
	if f.IsNull() {
		return false
	}
	f.Get("contentWindow").Call("postMessage", map[string]any{"canvasDo": map[string]any{"save": as}}, pageOrigin())
	return true
}

// fullScreen shows a canvas in the thread over the whole screen, or, where
// a browser can't, in a tab.
func fullScreen(id string) {
	f := js.Global().Get("document").Call("querySelector", `iframe[data-canvas="`+id+`"][data-fit]`)
	if f.IsNull() || f.Get("requestFullscreen").IsUndefined() {
		openTab(frameURL(id))
		return
	}
	f.Call("requestFullscreen")
}

// blockHooks listens to the frames, and shows what a citation rests on.
// linkSelector is the links in a reply that get a card when they are pointed
// at.
const linkSelector = `a[data-md="cite"], [data-ec="turn"] [data-ec="md"]:not([data-rich]) a[href^="http"]`

func blockHooks(ctx context.Context, c *chatState) {
	doc := js.Global().Get("document")
	str := func(v js.Value, k string) string {
		if s := v.Get(k); s.Type() == js.TypeString {
			return s.String()
		}
		return ""
	}
	on(ctx, js.Global(), "message", func(e js.Value) {
		d := e.Get("data")
		if d.Type() != js.TypeObject || d.IsNull() {
			return
		}
		var f js.Value
		for l, i := doc.Call("querySelectorAll", "iframe[data-canvas], iframe[data-draw], iframe[data-bench]"), 0; i < l.Length(); i++ {
			if l.Index(i).Get("contentWindow").Equal(e.Get("source")) {
				f = l.Index(i)
			}
		}
		if f.IsUndefined() {
			return
		}
		has := func(attr string) bool { return f.Call("hasAttribute", attr).Bool() }
		tall, wrong := d.Get("canvasHeight"), str(d, "canvasError")
		if has("data-canvas") { // our own page around the canvas
			if e.Get("origin").String() != pageOrigin() {
				return
			}
			if s := str(d, "editor"); s != "" && c.docOpen != nil && c.docOpen.id == f.Call("getAttribute", "data-canvas").String() {
				c.docOpen.frame = s
				return
			}
			if n := d.Get("saved"); n.Type() == js.TypeNumber {
				c.docSaved(f.Call("getAttribute", "data-canvas").String(), n.Int(), str(d, "text"))
			}
			tall, wrong = d.Get("height"), str(d, "error")
			id := f.Call("getAttribute", "data-canvas").String()
			if s := str(d, "send"); s != "" {
				c.frameSaid(id, "send", s)
			}
			if s := str(d, "say"); s != "" {
				c.say(s)
			}
			if s := str(d, "submit"); s != "" {
				c.frameSaid(id, "submit", s)
			}
			if d.Get("pointed").Type() == js.TypeString {
				c.frameSaid(id, "pointed", str(d, "pointed"))
			}
			if call := f.Get("dataset").Get("look"); call.Type() == js.TypeString {
				if s := str(d, "snap"); s != "" {
					c.looked(call.String(), s)
				}
				if tall.Type() == js.TypeNumber && !has("data-seen") { // it is there; let it settle
					f.Call("setAttribute", "data-seen", "")
					rx.After(ctx, 1200*time.Millisecond, func() { frameDo(`iframe[data-look="`+call.String()+`"]`, "snap", true) })
				}
			}
			if wrong != "" {
				c.frameSaid(id, "error", wrong)
			}
		}
		if tall.Type() == js.TypeNumber && tall.Float() > 0 && !has("data-bench") && (!has("data-canvas") || has("data-fit")) {
			f.Get("style").Set("height", strconv.Itoa(int(min(max(tall.Float(), 60), 4000))+2)+"px")
		}
		if wrong != "" && has("data-bench") {
			c.frameSaid("", "bench", wrong)
		}
		if wrong != "" && has("data-draw") {
			if fig := f.Call("closest", "figure"); !fig.IsNull() {
				fig.Get("dataset").Set("failed", wrong)
			}
		}
	})

	// The card stays while the pointer is on it, and goes with Escape.
	due := 0
	var at js.Value
	hide := func() {
		if c.cite.Peek().Title != "" {
			c.cite.Set(citeCard{})
		}
		if !at.IsUndefined() {
			at.Call("removeAttribute", "aria-describedby")
			at = js.Undefined()
		}
	}
	near := func(e js.Value, sel string) js.Value {
		t := e.Get("target")
		if t.IsNull() || t.Get("closest").IsUndefined() {
			return js.Null()
		}
		return t.Call("closest", sel)
	}
	show := func(e js.Value) {
		a := near(e, linkSelector)
		if a.IsNull() {
			if !near(e, "#cite-card").IsNull() {
				due++ // it stays
			}
			return
		}
		due++
		n := due
		cited := a.Call("matches", `[data-md="cite"]`).Bool()
		wait := 150 * time.Millisecond
		if !cited {
			wait = 500 * time.Millisecond // a page is fetched for it, so be sure
		}
		rx.After(ctx, wait, func() {
			if n != due || !a.Get("isConnected").Bool() {
				return
			}
			hide()
			set, r := a.Get("dataset"), a.Call("getBoundingClientRect")
			v := citeCard{Title: str(set, "title"), Text: str(set, "text"), Date: str(set, "date"), Site: a.Get("textContent").String()}
			if v.Title == "" {
				v.Title = v.Site
			}
			if id, page := chatFileAt(a.Call("getAttribute", "href").String()); id != "" {
				v.Title, v.Site, v.File = str(set, "file"), "Your file", id
				if page > 0 {
					v.Site = "Page " + strconv.Itoa(page)
				}
				c.lookIn(id, page, saidBefore(a))
			}
			if !cited {
				v.Link = a.Get("href").String()
				if v.Site = a.Get("hostname").String(); v.Site == js.Global().Get("location").Get("hostname").String() {
					return
				}
				c.lookUp(v.Link)
			}
			win := js.Global()
			width := win.Get("innerWidth").Float()
			v.X = max(8, min(r.Get("left").Float(), width-min(352, width-16)-8))
			if v.Y = r.Get("bottom").Float() + 6; v.Y > win.Get("innerHeight").Float()*0.65 {
				v.Y, v.Above = r.Get("top").Float()-6, true
			}
			at = a
			a.Call("setAttribute", "aria-describedby", "cite-card")
			c.cite.Set(v)
		})
	}
	leave := func(e js.Value) {
		if near(e, linkSelector+", #cite-card").IsNull() {
			return
		}
		due++
		n := due
		rx.After(ctx, 250*time.Millisecond, func() {
			if n == due {
				hide()
			}
		})
	}
	on(ctx, doc, "pointerover", func(e js.Value) {
		if e.Get("pointerType").String() != "touch" {
			show(e)
		}
	})
	on(ctx, doc, "pointerout", leave)
	on(ctx, doc, "focusin", func(e js.Value) {
		if a := near(e, linkSelector); !a.IsNull() && a.Call("matches", ":focus-visible").Bool() {
			show(e)
		}
	})
	on(ctx, doc, "focusout", leave)
	on(ctx, doc, "keydown", func(e js.Value) {
		if e.Get("key").String() == "Escape" && c.cite.Peek().Title != "" {
			due++
			hide()
		}
	})
	on(ctx, js.Global(), "resize", func(js.Value) { hide() })
	if s, ok := c.scroll.JS(); ok {
		on(ctx, s, "scroll", func(js.Value) { hide() })
	}
}

// ---- Editing a document as it looks ----

// richText fills box with a document's blocks, to be typed in, and returns a
// function that reads it back as Markdown. Blocks nobody touched keep the
// Markdown they had.
func richText(ctx context.Context, box *h.ElRef, blocks, parts []string, changed func()) func() string {
	b, ok := box.JS()
	if !ok {
		return func() string { return strings.Join(parts, "\n\n") }
	}
	html := ""
	for i, s := range blocks {
		html += `<div data-i="` + strconv.Itoa(i) + `">` + s + `</div>`
	}
	if len(blocks) == 0 {
		html = "<p><br></p>"
	}
	b.Set("innerHTML", html)
	each := func(sel string, fn func(js.Value)) {
		for l, i := b.Call("querySelectorAll", sel), 0; i < l.Length(); i++ {
			fn(l.Index(i))
		}
	}
	each("p[data-tools], span[data-tools]", func(e js.Value) { e.Call("remove") })
	each(`figure, [data-md="math"], [data-md="tex"], [data-md="cite"], [data-md="pic"], iframe`, func(e js.Value) { e.Call("setAttribute", "contenteditable", "false") })
	each(`input[type="checkbox"]`, func(e js.Value) { e.Call("removeAttribute", "disabled") })
	start := make([]string, len(blocks))
	for i := range blocks {
		start[i] = b.Get("children").Index(i).Get("innerHTML").String()
	}
	js.Global().Get("document").Call("execCommand", "defaultParagraphSeparator", false, "p")
	on(ctx, b, "input", func(js.Value) { changed() })
	on(ctx, b, "change", func(e js.Value) { // what is ticked isn't in the HTML
		if t := e.Get("target"); t.Get("type").String() == "checkbox" {
			t.Call("toggleAttribute", "checked", t.Get("checked"))
			changed()
		}
	})
	return func() string {
		var out []string
		for l, i := b.Get("childNodes"), 0; i < l.Length(); i++ {
			n, s := l.Index(i), ""
			k := -1
			if n.Get("nodeType").Int() == 1 && n.Call("hasAttribute", "data-i").Bool() {
				k, _ = strconv.Atoi(n.Call("getAttribute", "data-i").String())
			}
			if k >= 0 && k < len(parts) && n.Get("innerHTML").String() == start[k] {
				s = parts[k]
			} else {
				s = markup{Tag: "div", Kids: []markup{toMarkup(n, 0)}}.markdown()
			}
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, "\n\n")
	}
}

func richDo(box *h.ElRef, cmd, arg string) {
	b, ok := box.JS()
	if !ok {
		return
	}
	doc := js.Global().Get("document")
	if !b.Call("contains", doc.Get("activeElement")).Bool() {
		b.Call("focus")
	}
	switch cmd {
	case "picture":
		id, name, _ := strings.Cut(arg, " ")
		name = strings.NewReplacer("[", "", "]", "", "<", "", ">", "", `"`, "", "&", "+").Replace(strings.TrimSuffix(name, path.Ext(name)))
		src := "/chat/file/" + id
		doc.Call("execCommand", "insertHTML", false, `<p><a data-md="pic" data-src="`+src+`" data-alt="`+name+`" href="`+src+`" contenteditable="false"><img src="`+src+`" alt="`+name+`"></a></p><p><br></p>`)
	case "checklist":
		doc.Call("execCommand", "insertHTML", false, `<ul><li><input type="checkbox"> New item</li></ul>`)
	case "formatBlock":
		doc.Call("execCommand", cmd, false, "<"+arg+">")
	default:
		doc.Call("execCommand", cmd, false, arg)
	}
}

// richTable puts in a table, or changes the one the cursor is in. It says
// whether it could.
func richTable(box *h.ElRef, how string) bool {
	b, ok := box.JS()
	doc := js.Global().Get("document")
	if !ok {
		return false
	}
	put := func(html string) { doc.Call("execCommand", "insertHTML", false, html) } // which can be undone
	if how == "new" {
		if !b.Call("contains", doc.Get("activeElement")).Bool() {
			b.Call("focus")
		}
		row := "<tr>" + strings.Repeat("<td><br></td>", 3) + "</tr>"
		put(`<table><thead><tr><th>One</th><th>Two</th><th>Three</th></tr></thead><tbody>` + row + row + `</tbody></table><p><br></p>`)
		return true
	}
	sel := doc.Call("getSelection")
	at := sel.Get("anchorNode")
	if at.IsNull() || !b.Call("contains", at).Bool() {
		return false
	}
	if at.Get("nodeType").Int() != 1 {
		at = at.Get("parentElement")
	}
	cell := at.Call("closest", "td, th")
	if cell.IsNull() {
		return false
	}
	table, tr := cell.Call("closest", "table"), cell.Get("parentElement")
	r, k := tr.Get("rowIndex").Int(), cell.Get("cellIndex").Int()
	nu := table.Call("cloneNode", true)
	rows := nu.Get("rows")
	switch how {
	case "row+":
		body := rows.Call("item", r).Get("parentElement")
		fresh := rows.Call("item", r).Call("cloneNode", true)
		for i := fresh.Get("cells").Length() - 1; i >= 0; i-- {
			td := doc.Call("createElement", "td")
			td.Set("innerHTML", "<br>")
			fresh.Get("cells").Index(i).Call("replaceWith", td)
		}
		if strings.EqualFold(body.Get("tagName").String(), "thead") {
			if body = nu.Call("querySelector", "tbody"); body.IsNull() {
				body = nu.Call("appendChild", doc.Call("createElement", "tbody"))
			}
			body.Call("prepend", fresh)
		} else {
			rows.Call("item", r).Call("after", fresh)
		}
		r, k = r+1, 0
	case "col+":
		for i := range rows.Length() {
			old := rows.Call("item", i).Get("cells").Call("item", k)
			if old.IsNull() {
				continue
			}
			c := doc.Call("createElement", old.Get("tagName"))
			c.Set("innerHTML", "<br>")
			old.Call("after", c)
		}
		k++
	case "row-":
		if rows.Length() < 3 && r > 0 || r == 0 && rows.Length() < 2 {
			how = "all-"
			break
		}
		nu.Call("deleteRow", r)
		r = max(0, min(r, rows.Length()-1))
	case "col-":
		if tr.Get("cells").Length() < 2 {
			how = "all-"
			break
		}
		for i := range rows.Length() {
			if c := rows.Call("item", i).Get("cells").Call("item", k); !c.IsNull() {
				c.Call("remove")
			}
		}
		k = max(0, k-1)
	}
	whole := doc.Call("createRange")
	whole.Call("selectNode", table)
	sel.Call("removeAllRanges")
	sel.Call("addRange", whole)
	if how == "all-" {
		doc.Call("execCommand", "delete")
		return true
	}
	all := b.Call("querySelectorAll", "table")
	n := 0
	for i := range all.Length() {
		if all.Index(i).Equal(table) {
			n = i
		}
	}
	nu.Call("setAttribute", "data-new", "")
	put(nu.Get("outerHTML").String())
	if t := b.Call("querySelector", "table[data-new]"); !t.IsNull() {
		table = t
		t.Call("removeAttribute", "data-new")
	} else if table = b.Call("querySelectorAll", "table").Index(n); table.IsUndefined() {
		return true
	}
	richCell(table, r, k)
	return true
}

// richCell puts the cursor in a cell of a table.
func richCell(table js.Value, r, k int) {
	row := table.Get("rows").Call("item", r)
	if row.IsNull() {
		return
	}
	if c := row.Get("cells").Call("item", k); !c.IsNull() {
		sel := js.Global().Get("document").Call("getSelection")
		sel.Call("selectAllChildren", c)
		if c.Get("textContent").String() == "" {
			sel.Call("collapse", c, 0)
		}
	}
}

// richFiles takes pictures that are pasted or dropped into a document, and
// has Tab go through its tables.
func richFiles(ctx context.Context, box *h.ElRef, got func([]device.File)) {
	b, ok := box.JS()
	if !ok {
		return
	}
	on(ctx, b, "keydown", func(e js.Value) {
		if e.Get("key").String() != "Tab" || e.Get("ctrlKey").Bool() || e.Get("altKey").Bool() {
			return
		}
		at := js.Global().Get("document").Call("getSelection").Get("anchorNode")
		if at.IsNull() {
			return
		}
		if at.Get("nodeType").Int() != 1 {
			at = at.Get("parentElement")
		}
		cell := at.Call("closest", "td, th")
		if cell.IsNull() || !b.Call("contains", cell).Bool() {
			return
		}
		table, r, k := cell.Call("closest", "table"), cell.Get("parentElement").Get("rowIndex").Int(), cell.Get("cellIndex").Int()
		wide, tall := cell.Get("parentElement").Get("cells").Length(), table.Get("rows").Length()
		if e.Get("shiftKey").Bool() {
			if k--; k < 0 {
				r, k = r-1, wide-1
			}
		} else if k++; k >= wide {
			r, k = r+1, 0
		}
		if r < 0 {
			return // on to what is before the document
		}
		e.Call("preventDefault")
		if r >= tall {
			richTable(box, "row+")
			return
		}
		richCell(table, r, k)
	})
}

// keepSelection returns a function that selects again what is selected now.
func keepSelection() func() {
	sel := js.Global().Get("document").Call("getSelection")
	if sel.IsNull() || sel.Get("rangeCount").Int() == 0 {
		return func() {}
	}
	r := sel.Call("getRangeAt", 0).Call("cloneRange")
	return func() {
		sel.Call("removeAllRanges")
		sel.Call("addRange", r)
	}
}

// markNotes marks the passages that notes are about, where the browser can.
func markNotes(ctx context.Context, box *h.ElRef, quotes []string) {
	markText(ctx, box, quotes, "ec-notes")
}

// saidBefore is the text of its paragraph up to a citation.
func saidBefore(a js.Value) string {
	p := a.Call("closest", "li, td, p, blockquote, h1, h2, h3, h4, div")
	if p.IsNull() {
		return ""
	}
	r := js.Global().Get("document").Call("createRange")
	r.Call("setStart", p, 0)
	r.Call("setEndBefore", a)
	s := strings.TrimSpace(r.Call("toString").String())
	if i := strings.LastIndexAny(strings.TrimRight(s, ".!? "), ".!?\n"); i >= 0 && len(s)-i > 25 {
		s = s[i+1:]
	}
	if n := len(s) - 900; n > 0 {
		s = strings.ToValidUTF8(s[n:], "")
	}
	return s
}

func saidAt(el *h.ElRef) string {
	if e, ok := el.JS(); ok {
		return saidBefore(e)
	}
	return ""
}

// showPlace marks a passage in a file that is open, and goes to it, or else
// to the page.
func showPlace(ctx context.Context, box *h.ElRef, page int, text string) {
	b, ok := box.JS()
	if !ok {
		return
	}
	if page > 0 {
		if l := b.Call("querySelector", `li[data-page="`+strconv.Itoa(page)+`"]`); !l.IsNull() {
			l.Call("setAttribute", "data-here", "")
			rx.After(ctx, 80*time.Millisecond, func() { l.Call("scrollIntoView", map[string]any{"block": "start"}) }) // once it is laid out
		}
		return
	}
	if r := markText(ctx, box, []string{text}, "ec-place"); r.Truthy() {
		rx.After(ctx, 80*time.Millisecond, func() {
			r.Get("startContainer").Get("parentElement").Call("scrollIntoView", map[string]any{"block": "center"})
		})
	}
}

// markText marks the first place of each text, and returns the first one.
func markText(ctx context.Context, box *h.ElRef, quotes []string, name string) (first js.Value) {
	b, ok := box.JS()
	all := js.Global().Get("CSS").Get("highlights")
	if !ok || all.IsUndefined() {
		return
	}
	doc := js.Global().Get("document")
	var nodes []js.Value
	var starts []int // of each node in text, in UTF-16 units
	var text []rune
	units := 0
	const inner = `[data-ec="md"], pre`
	for w := doc.Call("createTreeWalker", b, 4); ; {
		n := w.Call("nextNode")
		if n.IsNull() {
			break
		}
		if p := n.Get("parentElement"); p.Call("closest", inner).IsNull() {
			continue
		}
		nodes, starts = append(nodes, n), append(starts, units)
		s := n.Get("data").String()
		text = append(text, []rune(s)...)
		units += n.Get("length").Int()
	}
	hl := js.Global().Get("Highlight").New()
	whole := string(text)
	utf16 := func(s string) (n int) {
		for _, r := range s {
			n++
			if r > 0xFFFF {
				n++
			}
		}
		return n
	}
	place := func(at int, end bool) (js.Value, int) {
		for i := len(nodes) - 1; i >= 0; i-- {
			if starts[i] < at || !end && starts[i] == at {
				return nodes[i], at - starts[i]
			}
		}
		return js.Undefined(), 0
	}
	for _, q := range quotes {
		i := strings.Index(whole, q)
		if i < 0 {
			continue
		}
		from := utf16(whole[:i])
		n1, o1 := place(from, false)
		n2, o2 := place(from+utf16(q), true)
		if n1.IsUndefined() || n2.IsUndefined() {
			continue
		}
		r := doc.Call("createRange")
		r.Call("setStart", n1, o1)
		r.Call("setEnd", n2, o2)
		hl.Call("add", r)
		if first.IsUndefined() {
			first = r
		}
	}
	all.Call("set", name, hl)
	rx.OnCleanup(ctx, func() { all.Call("delete", name) })
	return first
}

// frameFocused says whether the reader is typing in this canvas's frame.
func frameFocused(id string) bool {
	e := js.Global().Get("document").Get("activeElement")
	return e.Truthy() && e.Get("dataset").Truthy() && e.Get("dataset").Get("canvas").Truthy() && e.Get("dataset").Get("canvas").String() == id
}
