//go:build !js || !wasm

package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// Slides in a canvas: shown one under the other, presented full screen, with
// the notes in a window of their own, and changed in place by the owner
// (frame/deck.js).

const deckCSS = `[data-deck]{display:grid;gap:1.25rem;max-width:62rem;margin:0 auto;padding:1.25rem}[data-slide]{container-type:size;aspect-ratio:16/9;background:var(--s-bg);color:var(--s-fg);--soft:var(--s-soft);border:1px solid var(--line);border-radius:6px;overflow:hidden}[data-slide] a{color:var(--s-accent)}` +
	`[data-slide]>div{--k:1;box-sizing:border-box;height:100%;overflow:hidden;padding:7cqh 6cqw;font-size:calc(2.5cqw*var(--k));line-height:1.45;display:flex;flex-direction:column;justify-content:center}[data-slide]>div>*,[data-cols]>div>*{margin:0 0 .6em;flex:none}[data-slide] :is(h1,h2,h3){font:400 1.9em/1.1 var(--s-head);margin:0 0 .5em}[data-slide] h1{font-size:2.7em}[data-slide] h3{font:600 1.1em/1.3 Garamond,Georgia,serif}[data-slide] :is(ul,ol){padding-left:1.3em}[data-slide] li{margin:.25em 0}[data-slide] img{max-height:52cqh;width:auto;border-radius:6px}[data-slide] pre{font-size:.8em}[data-slide] figure{color:#E8ECEA}` +
	`[data-slide]>div>[data-cols]{display:grid;grid-auto-flow:column;grid-auto-columns:minmax(0,1fr);gap:4cqw;align-items:start;margin:0}[data-cols]>[data-pic]{display:grid;place-items:center}[data-cols] img{max-height:68cqh;max-width:100%;object-fit:contain}` +
	`[data-layout=title] h1{font-size:4em;margin-bottom:.35em}[data-layout=title] p{font-size:1.25em;color:var(--s-soft)}[data-layout=section]{background:var(--s-fill,var(--s-accent));color:var(--s-on)}[data-layout=section] :is(h1,h2){font-size:4em}[data-layout=section] a{color:inherit}[data-layout=quote]>div{text-align:center;padding-inline:12cqw}[data-layout=quote] blockquote{font:400 1.7em/1.3 var(--s-head);border:0;padding:0;color:inherit}[data-layout=quote] p{margin:0}[data-layout=big]>div{text-align:center}[data-layout=big] :is(h1,h2){font-size:7.5em;line-height:1;color:var(--s-accent);margin-bottom:.15em}` +
	`[data-notes]{margin:-.75rem 0 0;color:var(--soft);font-size:1rem}[data-notes] p{white-space:pre-wrap;margin:.3em 0}[data-notes] textarea,dialog textarea{font:inherit;box-sizing:border-box;width:100%;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.5rem .7rem;margin-top:.4rem;resize:vertical}dialog:has(textarea){width:min(44rem,92vw);max-width:none}[data-notes] summary{cursor:pointer;min-height:1.5rem}` +
	`[data-under]{display:flex;flex-wrap:wrap;gap:.25rem;margin-top:-.75rem}[data-under] :is(button,select){font:inherit;font-size:1rem;color:var(--soft);background:none;border:1px solid transparent;border-radius:6px;padding:.2rem .6rem;min-height:2.25rem;cursor:pointer}[data-under] :is(button,select):hover{color:var(--fg);background:light-dark(#0001,#fff2)}[data-under] :is(button,select):focus-visible{outline:2px solid var(--fg)}[data-under] button:disabled{opacity:.45;cursor:default}` +
	`[data-can] [data-at]{cursor:text;border-radius:3px}[data-can] [data-at]:hover{outline:1px dashed currentcolor;outline-offset:3px}[data-can] [data-at]:focus{outline:2px solid currentcolor;outline-offset:3px;white-space:pre-wrap}` + toolsCSS + `[data-tools-row]{max-width:62rem;margin:0 auto}[data-tools-row] [data-present]{background:var(--fg);color:var(--bg)}` +
	`[data-deck][data-on]{position:fixed;inset:0;max-width:none;padding:0;background:var(--s-bg);place-items:center;z-index:1;cursor:default}[data-on] :is([data-slide]:not([data-now]),[data-notes],[data-under]){display:none}[data-on] [data-slide]{width:min(100vw,177.78vh);border:0;border-radius:0;outline:0}[data-on] [data-at]{cursor:default;outline:0!important}` +
	`[data-fill]{position:fixed;inset:auto 1rem 1rem auto;z-index:2;font:inherit;font-size:1rem;color:#fff;background:#000b;border:1px solid #fff8;border-radius:6px;padding:.4rem 1rem;min-height:2.75rem;cursor:pointer}[data-fill]:focus-visible{outline:2px solid #fff;outline-offset:2px}` +
	`[data-speaker] :is([data-bar],[data-tools-row],[data-under],[data-notes],[data-slide]){display:none}[data-speaker] [data-deck]{display:block;max-width:none;padding:0}[data-speaker] main{display:grid;grid-template:auto auto 1fr/minmax(0,1.7fr) minmax(0,1fr);gap:1rem;padding:1rem;height:100dvh;box-sizing:border-box}[data-speaker] :is([data-deck],[data-panel]){display:contents}[data-speaker] :is([data-now],[data-next]){display:block;align-self:start}[data-speaker] [data-now]{grid-area:2/1}[data-speaker] [data-next]{grid-area:2/2}[data-clock]{grid-area:1/1/auto/-1;display:flex;flex-wrap:wrap;gap:.5rem 1rem;align-items:center}[data-clock] output{font:600 1.6rem/1.2 system-ui,sans-serif;font-variant-numeric:tabular-nums}[data-clock] button{font:inherit;font-size:1rem;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:.3rem .9rem;min-height:2.5rem;cursor:pointer}[data-clock] button:focus-visible{outline:2px solid var(--fg);outline-offset:2px}[data-words]{grid-area:3/1/auto/-1;overflow:auto;white-space:pre-wrap;font-size:1.5rem;line-height:1.5;margin:0;max-width:60rem}` +
	`[data-on] [data-wait]{visibility:hidden}[data-on] [data-new]{outline:0}[data-speaker] [data-wait]{opacity:.4}[data-tools-row] [data-do=steps][aria-pressed=true]{background:var(--fg);color:var(--bg)}@media (prefers-reduced-motion:no-preference){[data-on] [data-now]>div{animation:come .25s ease-out}[data-on] [data-new]{animation:come .3s ease-out}}@keyframes come{from{opacity:0;transform:translateY(.5em)}}` +
	`@media print{[data-go],[data-notes],[data-tools-row],[data-under]{display:none}[data-slide]{break-inside:avoid}}`

// deckTheme is the colours of a deck's themes. The plain one goes with the
// page's own light or dark mode.
func deckTheme() string {
	s := `[data-deck]{--s-bg:light-dark(#fff,#1B2023);--s-fg:light-dark(#1D2327,#E8ECEA);--s-soft:light-dark(#4A555B,#B4BDB8);--s-accent:light-dark(#2A55C8,#8FB4FF);--s-on:light-dark(#fff,#14181B);--s-head:Italiana,Didot,serif}`
	for _, t := range chat.Themes()[1:] {
		face, mode, more := "Italiana,Didot,serif", "light", ""
		if t.Head != "Georgia" {
			face = "system-ui,sans-serif"
		}
		if t.Ink > "8" {
			mode = "dark"
		}
		if house, ok := chat.HouseStyle(); ok && t.Name == "house" {
			face, mode = houseFace(t.Head), "light"
			if chat.Dark(t.Paper) {
				mode = "dark"
			}
			more = `[data-theme=house]{--s-fill:#` + t.Fill + `;font-family:` + houseFace(t.Body) + `}[data-theme=house] :is(p,li,td,th,h3,blockquote){font-family:inherit}`
			if u := house.MarkURL(); u != "" {
				more += `[data-theme=house] [data-slide]{position:relative}[data-theme=house] [data-slide]:not([data-layout=section])::after{content:"";position:absolute;right:2.2cqw;bottom:3cqh;width:13cqw;height:5.5cqh;background:url(` + u + `) right bottom/contain no-repeat}`
			}
		}
		s += more + `[data-theme=` + t.Name + `]{--s-bg:#` + t.Paper + `;--s-fg:#` + t.Ink + `;--s-soft:#` + t.Soft + `;--s-accent:#` + t.Accent + `;--s-on:#` + t.OnAccent + `;--s-head:` + face + `}[data-theme=` + t.Name + `] [data-slide]{color-scheme:` + mode + `}`
	}
	return s
}

// houseFace is a typeface of the house style with ones like it to fall back on.
func houseFace(name string) string {
	like := "system-ui,sans-serif"
	if slices.Contains([]string{"Georgia", "Garamond", "Cambria", "Times New Roman"}, name) {
		like = "Georgia,serif"
	}
	return `"` + name + `",` + like
}

func options(label, do, now string, l [][2]string) string {
	s := `<select data-do="` + do + `" aria-label="` + label + `">`
	if now == "?" {
		s += `<option value="?">` + label + `</option>`
	}
	for _, o := range l {
		s += `<option value="` + o[0] + `"`
		if o[0] == now {
			s += ` selected`
		}
		s += `>` + o[1] + `</option>`
	}
	return s + `</select>`
}

// deckPage is the inside of a deck's page.
func deckPage(text string, src []chat.Source, base string, owner, edit bool) string {
	b := func(do, label string) string {
		return `<button type="button" data-do="` + do + `">` + label + `</button>`
	}
	s := `<main><div data-tools-row role="toolbar" aria-label="Slides"><button type="button" data-present>Present</button><button type="button" data-do="steps" aria-pressed="false">Step by step</button>`
	if owner {
		s += b("speaker", "Present with notes")
	}
	if edit {
		theme, _ := chat.Deck(text)
		themes := [][2]string{}
		for _, t := range chat.Themes() {
			themes = append(themes, [2]string{t.Name, t.Label})
		}
		s += b("undo", "Undo") + b("redo", "Redo") + `<label>Theme ` + options("Theme", "theme", cmp.Or(theme, "plain"), themes) + `</label>`
	}
	return s + `<span data-said role="status"></span></div>` + deckHTML(text, src, base, owner, edit) + `</main>`
}

// deckHTML is the slides. The owner also gets the notes, and with edit the
// means to change it all.
func deckHTML(text string, src []chat.Source, base string, owner, edit bool) string {
	var b strings.Builder
	esc := html.EscapeString
	theme, l := chat.Deck(text)
	b.WriteString(`<div data-deck data-theme="` + cmp.Or(theme, "plain") + `"`)
	if edit {
		b.WriteString(` data-can`)
	}
	b.WriteString(`>`)
	for i, s := range l {
		n := strconv.Itoa(i + 1)
		b.WriteString(`<section data-slide tabindex="-1" data-layout="` + s.Layout + `" aria-label="Slide ` + n + ` of ` + strconv.Itoa(len(l)) + `"><div>` + strings.ReplaceAll(slideHTML(s, src, edit), `="`+chat.FilePrefix, `="`+base) + `</div></section>`)
		if edit {
			do := func(what, label string, off bool) {
				b.WriteString(`<button type="button" data-do="` + what + `"`)
				if off {
					b.WriteString(` disabled`)
				}
				b.WriteString(`>` + label + `</button>`)
			}
			b.WriteString(`<div data-under role="toolbar" aria-label="Slide ` + n + `">` + options("Layout", "layout", s.Layout, chat.SlideLayouts))
			do("up", "Move up", i == 0)
			do("down", "Move down", i == len(l)-1)
			do("text", "Edit the text", false)
			b.WriteString(options("Put on it", "put", "?", [][2]string{{"picture", "Picture…"}, {"table", "Table"}, {"list", "List"}, {"text", "Text"}, {"quote", "Quote"}, {"column", "Second column"}}))
			b.WriteString(options("Add a slide", "add", "?", chat.SlideLayouts))
			do("copy", "Copy", false)
			do("ask", "Ask Glimmer", false)
			do("delete", "Delete", len(l) == 1)
			b.WriteString(`</div><details data-notes><summary>Notes for slide ` + n + `</summary><textarea rows="4" aria-label="Notes for slide ` + n + `">` + "\n" + esc(s.Notes) + `</textarea></details>`)
		} else if owner && s.Notes != "" {
			b.WriteString(`<details data-notes><summary>Notes for slide ` + n + `</summary><p>` + esc(s.Notes) + `</p></details>`)
		}
	}
	b.WriteString(`</div>`)
	return b.String()
}

// slideHTML is what is on a slide.
func slideHTML(s chat.Slide, src []chat.Source, edit bool) string {
	cols := [][]string{}
	for _, c := range s.Cols() {
		if edit {
			cols = append(cols, chat.EditableBlocks(c.Text, src, c.At))
		} else {
			cols = append(cols, chat.Blocks(c.Text, src))
		}
	}
	beside := strings.HasPrefix(s.Layout, "picture")
	if len(cols) == 1 && !beside {
		return strings.Join(cols[0], "\n")
	}
	head := ""
	if len(cols[0]) > 0 && strings.HasPrefix(cols[0][0], "<h") {
		head, cols[0] = cols[0][0], cols[0][1:]
	}
	out := ""
	if beside {
		text, pic := "", ""
		for _, c := range cols {
			for _, b := range c {
				if strings.Contains(b, chat.PicOpen) || strings.HasPrefix(b, "<p><img") {
					pic += b
				} else {
					text += b
				}
			}
		}
		text, pic = `<div>`+text+`</div>`, `<div data-pic>`+pic+`</div>`
		if out = text + pic; s.Layout == "picture-left" {
			out = pic + text
		}
	} else {
		for _, c := range cols {
			out += `<div>` + strings.Join(c, "\n") + `</div>`
		}
	}
	return head + `<div data-cols>` + out + `</div>`
}

// editDeck makes a change to a deck, for its owner.
func editDeck(w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool) {
	editCanvas(w, r, a, owner, "slides", func(in chat.SlideEdit) chat.CanvasEdit {
		return chat.CanvasEdit{Deck: &in}
	}, func(_ chat.SlideEdit, d chat.CanvasSaved) string {
		return deckHTML(d.Text, canvasSources(r, a), CanvasPath+a.ID+"/file/", true, true)
	})
}

// keepPicture stores a picture that the owner puts into a canvas, and answers
// with its file ID.
func keepPicture(w http.ResponseWriter, r *http.Request, owner bool) {
	if !owner || !sameSite(r) {
		failJSON(w, http.StatusForbidden, "only the owner can change this")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chat.MaxFile))
	if err != nil {
		failJSON(w, http.StatusRequestEntityTooLarge, "it can be up to 50 MB")
		return
	}
	f, err := chatBackend.Attach(r.Context(), cmp.Or(r.URL.Query().Get("name"), "picture"), data)
	if err != nil || !f.Image {
		failJSON(w, http.StatusBadRequest, "that isn't a picture")
		return
	}
	answerJSON(w, http.StatusOK, map[string]string{"id": f.ID})
}

// sentEdit is a change as an editor sends it (frame/edit.js): At stands for
// the text that it was made to, and Base is that text, if it was asked for.
type sentEdit struct {
	ID, At string
	Base   *string
	Edit   json.RawMessage
}

// editCanvas makes the changes that an editor sends, one after another, and
// answers with the document as it is then, and the text it had, to undo the
// last of them with.
func editCanvas[T any](w http.ResponseWriter, r *http.Request, a chat.Canvas, owner bool, kind string, change func(T) chat.CanvasEdit, show func(T, chat.CanvasSaved) string) {
	if !owner || !sameSite(r) || a.Kind != kind {
		failJSON(w, http.StatusForbidden, "only the owner can change this")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 24<<20))
	if err != nil {
		failJSON(w, http.StatusBadRequest, "that is too long")
		return
	}
	q := r.URL.Query()
	var sent struct{ Queue []sentEdit }
	if json.Unmarshal(body, &sent) != nil || len(sent.Queue) == 0 {
		sent.Queue = []sentEdit{{At: q.Get("at"), Edit: body}}
	}
	on, shown := chatBackend.Store.Seen(a.ID, q.Get("at"))
	var in T
	var d chat.CanvasSaved
	var not error // the first change that couldn't be made
	told := false
	defer func() {
		if told {
			chatBackend.Tell(chat.Event{Kind: "doc"})
		}
	}()
	for i, one := range sent.Queue[:min(len(sent.Queue), 1000)] {
		var next T
		if json.Unmarshal(one.Edit, &next) != nil {
			if in = next; i < len(sent.Queue)-1 {
				continue
			}
			failJSON(w, http.StatusBadRequest, "that can't be read")
			return
		}
		e := change(next)
		in, e.ID, e.By, e.Amend, e.At, e.Base = next, clipText(one.ID, 40), clipText(q.Get("by"), 40), true, one.At, one.Base
		if d, err = chatBackend.Store.EditCanvas(r.Context(), a, e); err == nil {
			told = told || d.Text != d.Was
			continue
		}
		if no := new(chat.Refused); !errors.As(err, &no) {
			not = err // what is left is sent again
			break
		}
		if d.Text = d.Was; not == nil {
			not = err
		}
	}
	err = not
	var no *chat.Refused
	switch {
	case errors.Is(err, chat.ErrNoBase): // it is sent again with it
		answerJSON(w, http.StatusConflict, map[string]bool{"need": true})
		return
	case errors.As(err, &no): // the page shows again what there is
		d.Joined = true
		d.Stamp = chatBackend.Store.Shown(a.ID, d.Text)
	case err != nil:
		chatBackend.Log.ErrorContext(r.Context(), "canvas edit", "err", err)
		failJSON(w, http.StatusInternalServerError, "it couldn't be saved just now")
		return
	}
	out := map[string]any{"was": d.Was, "html": show(in, d), "text": d.Text, "n": d.N, "at": d.Stamp, "joined": d.Joined}
	if no != nil {
		out["error"] = strings.TrimPrefix(no.Error(), "chat: ")
	}
	if kind == "sheet" {
		out["noted"] = cellNotes(r.Context(), a.ID, owner)
		if shown {
			out["went"] = chat.WentFrom(on, d.Text)
		}
	}
	answerJSON(w, http.StatusOK, out)
}
