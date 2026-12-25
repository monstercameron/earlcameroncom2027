//go:build js && wasm

package ui

import (
	"context"
	"errors"
	"math"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/push"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The browser's part of the chat page.

// touchOnly reports a phone or tablet keyboard, where Enter is a new line
// and the Send button sends.
func touchOnly() bool {
	return js.Global().Call("matchMedia", "(hover: none) and (pointer: coarse)").Get("matches").Bool()
}

// wide reports room for a canvas beside the conversation.
func wide() bool {
	return js.Global().Call("matchMedia", wideScreen).Get("matches").Bool()
}

func openTab(path string) {
	u := safeLinkURL(path)
	if u == "#" {
		return
	}
	js.Global().Call("open", u, "_blank", "noopener,noreferrer")
}

// leaveFor loads a page that belongs to the other bundle.
func leaveFor(path string) bool {
	loc := js.Global().Get("location")
	loc.Call("assign", path+loc.Get("search").String()+loc.Get("hash").String())
	return true
}

// menuOpen says whether a menu or a dialog has the focus.
func menuOpen() bool {
	e := js.Global().Get("document").Get("activeElement")
	return !e.IsNull() && !e.Call("closest", `[role="menu"], [role="dialog"], [aria-expanded="true"]`).IsNull()
}

// on adds a listener that goes with the page.
func on(ctx context.Context, target js.Value, event string, fn func(js.Value)) {
	f := js.FuncOf(func(_ js.Value, args []js.Value) any { fn(args[0]); return nil })
	target.Call("addEventListener", event, f)
	rx.OnCleanup(ctx, func() {
		target.Call("removeEventListener", event, f)
		f.Release()
	})
}

// chatHooks wires what isn't an element of ours: the Copy buttons inside
// rendered replies, selecting a passage, the shortcuts, and the manifest
// that makes the page installable.
// boxAtEnd says that the message box has the focus, with the caret after
// the last letter.
func boxAtEnd() bool {
	a := js.Global().Get("document").Get("activeElement")
	return a.Truthy() && a.Get("name").String() == "message" && a.Get("selectionStart").Int() == a.Get("textLength").Int()
}

func boxToEnd() {
	if a := js.Global().Get("document").Get("activeElement"); a.Truthy() && a.Get("name").String() == "message" {
		n := a.Get("textLength")
		a.Call("setSelectionRange", n, n)
		a.Set("scrollTop", a.Get("scrollHeight"))
	}
}

const foldsKey = "ec-chat-folds"

// keepFolds remembers, in this browser, which parts of the list are open.
func keepFolds(v string) {
	defer func() { _ = recover() }() // storage may be off
	js.Global().Get("localStorage").Call("setItem", foldsKey, v)
}

func keptFolds() (v string) {
	defer func() { _ = recover() }()
	if s := js.Global().Get("localStorage").Call("getItem", foldsKey); s.Type() == js.TypeString {
		v = s.String()
	}
	return
}

func chatHooks(ctx context.Context, c *chatState) {
	c.folds.Set(keptFolds())
	c.loadProjects()
	fieldMics(ctx, c)
	pasteText(ctx, c)
	blockHooks(ctx, c)
	doc := js.Global().Get("document")
	inside := 0 // dragenter comes for every element passed over
	files := func(e js.Value) bool {
		t := e.Get("dataTransfer")
		return !t.IsNull() && t.Get("types").Call("includes", "Files").Bool()
	}
	on(ctx, doc, "dragenter", func(e js.Value) {
		if files(e) {
			inside++
			c.dropping.Set(true)
		}
	})
	on(ctx, doc, "dragleave", func(e js.Value) {
		if files(e) {
			if inside = max(0, inside-1); inside == 0 {
				c.dropping.Set(false)
			}
		}
	})
	on(ctx, doc, "drop", func(js.Value) { inside = 0; c.dropping.Set(false) })
	on(ctx, doc, "selectionchange", func(js.Value) {
		sel := doc.Call("getSelection")
		text, inDoc := "", ""
		if !sel.IsNull() && sel.Get("rangeCount").Int() > 0 {
			n := sel.Get("anchorNode")
			if !n.IsNull() && n.Get("nodeType").Int() != 1 {
				n = n.Get("parentElement")
			}
			if !n.IsNull() && !n.Call("closest", `[data-ec="turn"] [data-ec="md"]`).IsNull() {
				text = strings.TrimSpace(sel.Call("toString").String())
			}
			if !n.IsNull() && !n.Call("closest", `[data-ec="doc"] :is([data-ec="md"]:not([data-rich]), pre)`).IsNull() {
				inDoc = strings.TrimSpace(sel.Call("toString").String())
			}
		}
		// A click into the box about the passage takes the selection away.
		if a := doc.Get("activeElement"); inDoc != "" || a.IsNull() || a.Call("closest", `[data-ec="doc-ask"], dialog`).IsNull() {
			if inDoc = cutRunes(inDoc, 4000); inDoc != c.docPick.Peek() {
				c.docPick.Set(inDoc)
			}
		}
		if len(text) > 4000 {
			text = text[:4000]
		}
		if text != c.picked.Peek() {
			c.picked.Set(text)
		}
	})
	on(ctx, doc, "keydown", func(e js.Value) {
		if e.Get("shiftKey").Bool() && e.Get("key").String() == "Escape" {
			e.Call("preventDefault")
			c.box.Focus()
			return
		}
		if !e.Get("ctrlKey").Bool() && !e.Get("metaKey").Bool() {
			return
		}
		switch k := strings.ToLower(e.Get("key").String()); {
		case k == "k" && !e.Get("shiftKey").Bool():
			e.Call("preventDefault")
			if c.rc.PeekQuery("list") == "hidden" {
				c.tidy("list", "")
			}
			c.drawer.Set(true)
			rx.After(ctx, 350*time.Millisecond, c.findBox.Focus)
		case k == "p" && !e.Get("shiftKey").Bool() && c.conv != "" && c.rc.PeekQuery("view") == "":
			e.Call("preventDefault") // the browser would print only what is drawn
			c.print()
		case k == "f" && e.Get("shiftKey").Bool() && c.conv != "":
			e.Call("preventDefault")
			c.findHere()
		case k == "o" && e.Get("shiftKey").Bool():
			e.Call("preventDefault")
			c.newChat()
		case k == "s" && e.Get("shiftKey").Bool():
			e.Call("preventDefault")
			c.hideList(c.rc.PeekQuery("list") != "hidden")
		case k == "c" && e.Get("shiftKey").Bool():
			e.Call("preventDefault")
			c.copyLast(false)
		case (k == ";" || k == ":") && e.Get("shiftKey").Bool():
			e.Call("preventDefault")
			c.copyLast(true)
		case k == "/":
			e.Call("preventDefault")
			c.shortcuts()
		}
	})
	if doc.Call("querySelector", `link[rel="manifest"]`).IsNull() {
		l := doc.Call("createElement", "link")
		l.Set("rel", "manifest")
		l.Set("crossOrigin", "use-credentials") // it is private too
		l.Set("href", "/chat/app.webmanifest")
		doc.Get("head").Call("append", l)
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		s := c.title.Get(t)
		if v := c.rc.Query(t, "view"); v != "" {
			s = panelTitle(v)
		} else if s == "" {
			s = "New chat"
		}
		doc.Set("title", s+", Glimmer")
	})
}

func notifications() js.Value { return js.Global().Get("Notification") }

// notifyReply tells the owner a reply is done, if they asked to be told and
// are looking at something else. It says whether they are.
func notifyReply(title, text string) (away bool) {
	if !js.Global().Get("document").Get("hidden").Bool() {
		return false
	}
	n := notifications()
	if n.IsUndefined() || n.Get("permission").String() != "granted" {
		return true
	}
	defer func() { _ = recover() }() // phones only allow this from a service worker, which push uses
	n.New(title, map[string]any{"body": cutText(text, 140), "icon": "/apple-touch-icon.png", "tag": "glimmer"})
	return true
}

// whereAmI asks the browser, which asks the owner. The position is rounded
// to about a kilometre before anything sees it.
func whereAmI(fn func(lat, lon float64, problem string)) {
	geo := js.Global().Get("navigator").Get("geolocation")
	if !geo.Truthy() {
		fn(0, 0, "This browser can't tell where it is.")
		return
	}
	var ok, bad js.Func
	end := func() { ok.Release(); bad.Release() }
	ok = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer end()
		at, round := args[0].Get("coords"), func(n float64) float64 { return math.Round(n*100) / 100 }
		fn(round(at.Get("latitude").Float()), round(at.Get("longitude").Float()), "")
		return nil
	})
	bad = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer end()
		if args[0].Get("code").Int() == 1 {
			fn(0, 0, "The browser isn't letting this site know where you are. Allow it in its site settings, or type the town.")
		} else {
			fn(0, 0, "The browser couldn't find out where you are. Type the town instead.")
		}
		return nil
	})
	geo.Call("getCurrentPosition", ok, bad, map[string]any{"timeout": 15000, "maximumAge": 600000})
}

func askNotify(fn func(bool)) {
	n := notifications()
	if n.IsUndefined() {
		fn(false)
		return
	}
	var f js.Func
	f = js.FuncOf(func(_ js.Value, args []js.Value) any {
		f.Release()
		fn(args[0].String() == "granted")
		return nil
	})
	n.Call("requestPermission").Call("then", f)
}

func download(path string) {
	doc := js.Global().Get("document")
	a := doc.Call("createElement", "a")
	a.Set("href", path)
	a.Set("download", "")
	doc.Get("body").Call("append", a)
	a.Call("click")
	a.Call("remove")
}

// printFrom prints another page of the site from a frame nobody sees.
func printFrom(path string) {
	doc := js.Global().Get("document")
	if old := doc.Call("getElementById", "ec-print"); !old.IsNull() {
		old.Call("remove")
	}
	f := doc.Call("createElement", "iframe")
	f.Set("id", "ec-print")
	f.Set("hidden", true)
	f.Set("title", "Printing")
	var loaded js.Func
	loaded = js.FuncOf(func(js.Value, []js.Value) any {
		loaded.Release()
		w := f.Get("contentWindow")
		late := time.Duration(0)
		if !w.Get("document").Call("querySelector", "iframe[data-draw]").IsNull() {
			late = 2500 * time.Millisecond // drawings take a moment
		}
		time.AfterFunc(late, func() {
			w.Call("focus")
			w.Call("print")
		})
		return nil
	})
	f.Call("addEventListener", "load", loaded)
	f.Set("src", path)
	doc.Get("body").Call("append", f)
}

// watchRows calls fn with every drawn row, laid out but not yet painted,
// when any of them appears or changes height. The function it returns adds
// a row.
func watchRows(ctx context.Context, box *h.ElRef, fn func([]rowRect)) func(context.Context, *h.ElRef) {
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		b, ok := box.JS()
		if !ok {
			return nil
		}
		var rows []rowRect
		for l, i := b.Get("children"), 0; i < l.Length(); i++ {
			e := l.Index(i)
			if key := e.Call("getAttribute", "data-row"); !key.IsNull() {
				r := e.Call("getBoundingClientRect")
				if v := r.Get("height").Float(); v > 0 { // not while the page hides it
					rows = append(rows, rowRect{key.String(), r.Get("top").Float(), v})
				}
			}
		}
		if len(rows) > 0 {
			fn(rows)
		}
		return nil
	})
	obs := js.Global().Get("ResizeObserver").New(cb)
	rx.OnCleanup(ctx, func() {
		obs.Call("disconnect")
		cb.Release()
	})
	return func(ctx context.Context, row *h.ElRef) {
		if e, ok := row.JS(); ok {
			obs.Call("observe", e)
			rx.OnCleanup(ctx, func() { obs.Call("unobserve", e) })
		}
	}
}

func nextFrame(fn func()) {
	var f js.Func
	f = js.FuncOf(func(js.Value, []js.Value) any { f.Release(); fn(); return nil })
	js.Global().Call("requestAnimationFrame", f)
}

// rowsInUse is the row in the box that has the keyboard's focus, and whether
// text in the box is selected.
func rowsInUse(box *h.ElRef) (focused string, selecting bool) {
	b, ok := box.JS()
	if !ok {
		return "", false
	}
	doc := js.Global().Get("document")
	if e := doc.Get("activeElement"); !e.IsNull() && b.Call("contains", e).Bool() {
		if row := e.Call("closest", "[data-row]"); !row.IsNull() {
			focused = row.Call("getAttribute", "data-row").String()
		}
	}
	if s := doc.Call("getSelection"); !s.IsNull() && !s.Get("isCollapsed").Bool() {
		selecting = b.Call("contains", s.Get("anchorNode")).Bool()
	}
	return focused, selecting
}

func pageOrigin() string { return js.Global().Get("location").Get("origin").String() }

func localZone() string {
	return js.Global().Get("Intl").Get("DateTimeFormat").New().Call("resolvedOptions").Get("timeZone").String()
}

// ---- Voice: the browser's own recogniser and voices ----

// voices are the browser's, now and whenever it finds more.
func voices(ctx context.Context, fn func([]kit.Option)) {
	syn := js.Global().Get("speechSynthesis")
	if syn.IsUndefined() {
		return
	}
	give := func() {
		out := []kit.Option{}
		for l, i := syn.Call("getVoices"), 0; i < l.Length(); i++ {
			v := l.Index(i)
			out = append(out, kit.Option{Value: v.Get("voiceURI").String(), Label: kit.Lit(v.Get("name").String() + ", " + v.Get("lang").String())})
		}
		fn(out)
	}
	give()
	if !syn.Get("addEventListener").IsUndefined() {
		on(ctx, syn, "voiceschanged", func(js.Value) { give() })
	}
}

// deviceMode is light or dark, as the device is set, now and when it changes.
func deviceMode(ctx context.Context, fn func(string)) {
	q := js.Global().Call("matchMedia", "(prefers-color-scheme: light)")
	give := func() {
		if q.Get("matches").Bool() {
			fn("light")
		} else {
			fn("dark")
		}
	}
	give()
	on(ctx, q, "change", func(js.Value) { give() })
}

// ---- Being told, with the page closed ----

func onVisible(ctx context.Context, fn func(bool)) {
	doc := js.Global().Get("document")
	on(ctx, doc, "visibilitychange", func(js.Value) { fn(!doc.Get("hidden").Bool()) })
}

func onOnline(ctx context.Context, fn func()) {
	win := js.Global().Get("window")
	if win.IsUndefined() || win.Get("addEventListener").IsUndefined() {
		return
	}
	on(ctx, win, "online", func(js.Value) { fn() })
}

// worker registers the script that shows notifications. It does nothing
// else, and keeps no copies of pages.
func worker(ctx context.Context) error {
	sw := js.Global().Get("navigator").Get("serviceWorker")
	if sw.IsUndefined() {
		return push.ErrPushUnsupported
	}
	_, err := await(ctx, sw.Call("register", "/chat/worker.js", map[string]any{"scope": "/chat"}))
	return err
}

// await waits for a promise.
func await(ctx context.Context, p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	var good, bad js.Func
	over := func(r result) any { // only now: a promise may settle after ctx has given up
		good.Release()
		bad.Release()
		ch <- r
		return nil
	}
	good = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v := js.Undefined()
		if len(a) > 0 {
			v = a[0]
		}
		return over(result{v: v})
	})
	bad = js.FuncOf(func(_ js.Value, a []js.Value) any {
		return over(result{err: errors.New(js.Global().Get("String").Invoke(a[0]).String())})
	})
	p.Call("then", good, bad)
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}

// pushOn says whether this device gets notifications.
func pushOn(ctx context.Context) bool {
	if !push.Supported() {
		return false
	}
	reg, err := await(ctx, js.Global().Get("navigator").Get("serviceWorker").Call("getRegistration", "/chat"))
	if err != nil || reg.IsUndefined() || reg.IsNull() { // with none, the next call would wait for ever
		return false
	}
	s, err := push.Subscription(ctx)
	return err == nil && s != nil
}

func pushStart(ctx context.Context) error {
	if !push.Supported() {
		return errors.New("it doesn't support them")
	}
	if err := worker(ctx); err != nil {
		return err
	}
	key, err := ChatPushKey.Call(ctx, struct{}{})
	if err != nil {
		return err
	}
	s, err := push.Subscribe(ctx, key)
	if err != nil {
		return err
	}
	_, err = ChatPush.Call(ctx, ChatPushIn{Endpoint: s.Endpoint, P256DH: s.P256DH, Auth: s.Auth})
	return err
}

func pushOff(ctx context.Context) error {
	s, err := push.Subscription(ctx)
	if err != nil || s == nil {
		return err
	}
	if _, err := ChatPush.Call(ctx, ChatPushIn{Endpoint: s.Endpoint, Off: true}); err != nil {
		return err
	}
	_, err = push.Unsubscribe(ctx)
	return err
}

// ---- Pasting ----

func pasted(kind string) string {
	e := js.Global().Get("event") // the one being handled
	if e.IsUndefined() || e.Get("clipboardData").IsUndefined() || e.Get("clipboardData").IsNull() {
		return ""
	}
	return e.Get("clipboardData").Call("getData", kind).String()
}

// pastesText says whether what is being pasted has text. Office programs
// add a picture of it, which nobody wants.
func pastesText(h.Event) bool { return strings.TrimSpace(pasted("text/plain")) != "" }

// pasteText takes over pasting where the browser would lose something: long
// text becomes a file, and formatted text becomes Markdown.
func pasteText(ctx context.Context, c *chatState) {
	doc := js.Global().Get("document")
	on(ctx, doc, "paste", func(e js.Value) {
		if e.Get("target").Call("closest", `[data-ec="composer"] textarea`).IsNull() || e.Get("defaultPrevented").Bool() {
			return
		}
		text := pasted("text/plain")
		if len([]rune(text)) > longPaste {
			e.Call("preventDefault")
			c.pasteFile(text)
			return
		}
		src := pasted("text/html")
		if src == "" || len(src) > 2_000_000 {
			return
		}
		m := toMarkup(js.Global().Get("DOMParser").New().Call("parseFromString", src, "text/html").Get("body"), 0)
		if !m.formatted() {
			return
		}
		if md := m.markdown(); strings.TrimSpace(md) != "" {
			e.Call("preventDefault")
			doc.Call("execCommand", "insertText", false, md) // the only way that can be undone
		}
	})
}

// ownMarkdown is the Markdown of an element that chat/render.go drew from
// something HTML can't say.
func ownMarkdown(n js.Value) (string, bool) {
	get := func(k string) string {
		if v := n.Call("getAttribute", k); !v.IsNull() {
			return v.String()
		}
		return ""
	}
	if n.Get("type").Equal(js.ValueOf("checkbox")) {
		if n.Call("hasAttribute", "checked").Bool() {
			return "[x]", true
		}
		return "[ ]", true
	}
	switch get("data-md") {
	case "tex":
		return "$" + get("data-tex") + "$", get("data-tex") != ""
	case "math":
		return "$$\n" + get("data-tex") + "\n$$", get("data-tex") != ""
	case "cite":
		if get("data-n") == "" { // a file; the first of several names them all
			if get("data-mark") == "" {
				return "", true
			}
			return "[" + get("data-mark") + "]", true
		}
		return "[" + get("data-n") + "]", true
	case "pic":
		src := get("data-src")
		return "![" + get("data-alt") + "](" + src + ")", src != ""
	case "code", "drawing", "draft":
		code := n.Call("querySelector", "code")
		if code.IsNull() {
			return "", false
		}
		text, fence := strings.TrimRight(code.Get("textContent").String(), "\n"), "```"
		for strings.Contains(text, fence) {
			fence += "`"
		}
		return fence + get("data-lang") + "\n" + text + "\n" + fence, true
	}
	return "", false
}

func toMarkup(n js.Value, depth int) markup {
	if n.Get("nodeType").Int() == 3 {
		return markup{Text: n.Get("nodeValue").String()}
	}
	m := markup{Tag: strings.ToLower(n.Get("nodeName").String())}
	if n.Get("nodeType").Int() != 1 || depth > 60 {
		return markup{}
	}
	if raw, ok := ownMarkdown(n); ok {
		return markup{Tag: m.Tag, Raw: raw}
	}
	if a := n.Call("getAttribute", "href"); m.Tag == "a" && !a.IsNull() {
		m.Href = a.String()
	}
	if s := n.Call("getAttribute", "style"); !s.IsNull() {
		m.styled(s.String())
	} else {
		m.styled("")
	}
	for l, i := n.Get("childNodes"), 0; i < l.Length(); i++ {
		m.Kids = append(m.Kids, toMarkup(l.Index(i), depth+1))
	}
	return m
}

// speakIn reads a short text out in a language, with a voice for it if the
// browser has one.
func speakIn(text, lang string, rate float64) {
	if ownSays(lang) {
		speak(text, "", lang, rate, true, func() {})
		return
	}
	hush()
	syn := js.Global().Get("speechSynthesis")
	u := js.Global().Get("SpeechSynthesisUtterance").New(text)
	u.Set("lang", lang)
	u.Set("rate", rate)
	short, _, _ := strings.Cut(strings.ToLower(lang), "-")
	if speechHere {
		v := voiceFor("", lang)
		if !v.Truthy() {
			return
		}
		u.Set("voice", v)
		syn.Call("speak", u)
		return
	}
	for l, i := syn.Call("getVoices"), 0; i < l.Length(); i++ {
		if v := strings.ToLower(l.Index(i).Get("lang").String()); v == strings.ToLower(lang) || strings.HasPrefix(v, short+"-") || v == short {
			u.Set("voice", l.Index(i))
			break
		}
	}
	syn.Call("speak", u)
}

// chime plays three soft notes.
func chime() {
	kind := js.Global().Get("AudioContext")
	if kind.IsUndefined() {
		return
	}
	defer func() { _ = recover() }()
	ac := kind.New()
	for i, hz := range []float64{660, 830, 990} {
		at := ac.Get("currentTime").Float() + float64(i)*0.35
		osc, gain := ac.Call("createOscillator"), ac.Call("createGain")
		osc.Get("frequency").Set("value", hz)
		g := gain.Get("gain")
		g.Call("setValueAtTime", 0.0001, at)
		g.Call("exponentialRampToValueAtTime", 0.25, at+0.03)
		g.Call("exponentialRampToValueAtTime", 0.0001, at+0.9)
		osc.Call("connect", gain)
		gain.Call("connect", ac.Get("destination"))
		osc.Call("start", at)
		osc.Call("stop", at+1)
	}
}

var awake struct {
	n    int
	lock js.Value
}

// keepAwake keeps the screen on while at least one timer runs.
func keepAwake(on bool) {
	if awake.n = max(0, awake.n-1); on {
		awake.n += 2
	}
	nav := js.Global().Get("navigator").Get("wakeLock")
	if nav.IsUndefined() {
		return
	}
	if awake.n == 0 && !awake.lock.IsUndefined() {
		awake.lock.Call("release")
		awake.lock = js.Undefined()
	} else if awake.n > 0 && awake.lock.IsUndefined() {
		go func() {
			if l, err := await(context.Background(), nav.Call("request", "screen")); err == nil {
				awake.lock = l
			}
		}()
	}
}
