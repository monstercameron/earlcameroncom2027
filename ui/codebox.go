package ui

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// codeEditor is where code is typed: with colours, line numbers, and the keys
// an editor has. The text is a real text box, see-through, on top of the
// same text in colour. Prose (Markdown) breaks its lines and has no numbers.
func codeEditor(ctx context.Context, name, label, lang string, text *rx.Signal[string], save func()) h.Node {
	box := &h.ElRef{}
	prose := lang == "markdown"
	kind := "code"
	if prose {
		kind = "prose"
	}
	return h.Div(
		h.Div(chatCode.Sheet(), h.Attr("data-code", kind), h.Ref(box), h.OnMount(func(ctx context.Context, _ *h.ElRef) { codeKeys(ctx, box, lang, text, save) }),
			h.WhenItem(!prose, h.Pre(h.Attr("aria-hidden", "true"), h.Attr("data-nums", ""), h.Text(func(t *rx.Track) string { return lineNumbers(text.Get(t)) }))),
			h.Div(
				h.Pre(h.Attr("aria-hidden", "true"), h.Attr("data-ink", ""), h.T(text.Peek()+"\n")),
				h.Textarea(h.Attr("name", name), h.Attr("aria-label", label), h.Attr("aria-describedby", name+"-keys"), h.Attr("spellcheck", map[bool]string{true: "true", false: "false"}[prose]),
					h.Attr("autocapitalize", "off"), h.Attr("autocomplete", "off"), h.Attr("wrap", map[bool]string{true: "soft", false: "off"}[prose]), h.BindValue(text)))),
		h.P(meta.Sheet(), h.Attr("id", name+"-keys"), h.T(map[bool]string{
			true:  "Ctrl+S saves. Tab indents; Escape and then Tab moves on.",
			false: "Ctrl+S saves, Ctrl+/ makes a comment. Tab indents; Escape and then Tab moves on."}[prose || lineMark(lang) == [2]string{}])))
}

func lineNumbers(s string) string {
	var b strings.Builder
	for i := 1; i <= strings.Count(s, "\n")+1; i++ {
		b.WriteString(strconv.Itoa(i))
		b.WriteByte('\n')
	}
	return b.String()
}

// docLang is the language a canvas is written in.
func docLang(d ChatDocument) string {
	switch d.Kind {
	case "markdown", "slides":
		return "markdown"
	case "code", "diagram":
		return d.Lang
	case "sheet", "board":
		return "json"
	}
	return d.Kind
}

// lineMark is what goes before and after a line to make it a comment.
func lineMark(lang string) [2]string {
	switch g, mode := codeWaysOf(lang); {
	case mode == "html":
		return [2]string{"<!-- ", " -->"}
	case mode == "css":
		return [2]string{"/* ", " */"}
	case mode == "json" || g == nil:
		return [2]string{}
	default:
		return [2]string{g.line[0] + " "}
	}
}

// codeEdit is what a key does to code: put goes in place of the text from a
// to b, and what is selected then goes from from to to.
type codeEdit struct {
	a, b     int
	put      string
	from, to int
}

// oneIndent is how the code indents: with tabs, or with so many spaces.
func oneIndent(src, lang string) string {
	least := 0
	for l := range strings.SplitSeq(src, "\n") {
		if strings.HasPrefix(l, "\t") {
			return "\t"
		}
		if n := len(l) - len(strings.TrimLeft(l, " ")); n > 1 && n < len(l) && (least == 0 || n < least) {
			least = n
		}
	}
	switch strings.ToLower(lang) {
	case "go", "golang", "makefile":
		if least == 0 {
			return "\t"
		}
	case "python", "py", "rust", "rs", "java", "c", "cpp", "c++", "cs", "csharp", "php":
		if least == 0 {
			least = 4
		}
	}
	if least == 0 || least > 8 {
		least = 2
	}
	return strings.Repeat(" ", least)
}

// codeKey is what key does with from to to selected, if it does anything.
func codeKey(src, lang, key string, from, to int) (e codeEdit, ok bool) {
	unit := oneIndent(src, lang)
	begin := strings.LastIndexByte(src[:from], '\n') + 1
	many := strings.Contains(src[from:to], "\n")
	// lines changes every line that is touched, and keeps them selected.
	lines := func(fn func(string) string) (codeEdit, bool) {
		end := to
		if many && src[to-1] == '\n' { // the last one is only touched at its start
			end = to - 1
		}
		if j := strings.IndexByte(src[end:], '\n'); j >= 0 {
			end += j
		} else {
			end = len(src)
		}
		old := strings.Split(src[begin:end], "\n")
		ls := make([]string, len(old))
		for i, l := range old {
			ls[i] = fn(l)
		}
		put := strings.Join(ls, "\n")
		if put == src[begin:end] {
			return codeEdit{}, false
		}
		e := codeEdit{a: begin, b: end, put: put, from: begin, to: begin + len(put)}
		if !many {
			d := len(put) - (end - begin)
			e.from, e.to = max(begin, from+d), max(begin, to+d)
			if e.from > begin+len(put) {
				e.from, e.to = begin+len(put), begin+len(put)
			}
		}
		return e, true
	}
	switch key {
	case "Tab":
		if many {
			return lines(func(l string) string {
				if l == "" {
					return l
				}
				return unit + l
			})
		}
		put := unit
		if unit != "\t" { // to the next stop
			put = strings.Repeat(" ", len(unit)-len([]rune(src[begin:from]))%len(unit))
		}
		return codeEdit{from, to, put, from + len(put), from + len(put)}, true
	case "Shift+Tab":
		return lines(func(l string) string {
			if s, ok := strings.CutPrefix(l, "\t"); ok {
				return s
			}
			n := 0
			for n < len(l) && n < max(len(unit), 2) && l[n] == ' ' {
				n++
			}
			return l[n:]
		})
	case "Enter":
		line := src[begin:from]
		in := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		put, after := "\n"+in, ""
		if s := strings.TrimRight(line, " \t"); s != "" {
			last := s[len(s)-1]
			if strings.IndexByte("{([", last) >= 0 || last == ':' && lineMark(lang)[0] == "# " {
				put += unit
				if to < len(src) && strings.IndexByte("})]", src[to]) >= 0 && last != ':' {
					after = "\n" + in
				}
			}
		}
		if put == "\n" {
			return codeEdit{}, false // as the browser does it
		}
		return codeEdit{from, to, put + after, from + len(put), from + len(put)}, true
	case "/":
		m := lineMark(lang)
		if m[0] == "" {
			return codeEdit{}, false
		}
		bare := [2]string{strings.TrimSpace(m[0]), strings.TrimSpace(m[1])}
		all := true
		end := to
		if j := strings.IndexByte(src[to:], '\n'); j >= 0 && !(many && src[to-1] == '\n') {
			end += j
		} else if j < 0 {
			end = len(src)
		}
		for l := range strings.SplitSeq(src[begin:end], "\n") {
			all = all && (strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), bare[0]))
		}
		return lines(func(l string) string {
			s := strings.TrimLeft(l, " \t")
			if s == "" {
				return l
			}
			in := l[:len(l)-len(s)]
			if !all {
				return in + m[0] + s + m[1]
			}
			s = strings.TrimPrefix(strings.TrimPrefix(s, bare[0]), " ")
			if m[1] != "" {
				s = strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(s, " "), bare[1]), " ")
			}
			return in + s
		})
	}
	return codeEdit{}, false
}

// ---- What was typed and not saved yet -------------------------------------------

// canvasDraft is a canvas's text as it was typed, kept in the browser until
// the server has it.
type canvasDraft struct {
	N    int    `json:"n"`
	Base string `json:"base"` // what it was changed from
	Text string `json:"text"`
}

const draftKey = "canvas-draft:"

func keepDraft(d ChatDocument, base, text string) {
	if text == base {
		dropDraft(d.ID)
		return
	}
	b, _ := json.Marshal(canvasDraft{max(d.N, 1), base, text})
	keepLocal(draftKey+d.ID, string(b))
}

func dropDraft(id string) { keepLocal(draftKey+id, "") }

func keptDraft(id string) (canvasDraft, bool) {
	var d canvasDraft
	return d, json.Unmarshal([]byte(keptLocal(draftKey+id)), &d) == nil
}

// unsaved offers what a closed tab, or a lost connection, left behind.
func (v *canvasView) unsaved(ctx context.Context, d ChatDocument) h.Node {
	l, ok := keptDraft(d.ID)
	if !ok || v.tab.Peek() != "" {
		return h.Div()
	}
	if l.Text == d.Content {
		dropDraft(d.ID)
		return h.Div()
	}
	c, there := v.c, rx.New(true)
	return h.Div(h.If(there.Get, func(ctx context.Context) h.Node {
		return h.Div(chatDocErr.Sheet(), h.Attr("role", "status"), h.Span(h.T("You changed this and it wasn't saved.")),
			c.small(ctx, "Save it now", func() {
				do(c, ChatSaveDoc, ChatSaveDocIn{ID: d.ID, Content: l.Text, N: l.N, Base: l.Base}, func(int) { dropDraft(d.ID); v.done(ctx) })
			}),
			h.WhenItem(l.Base == d.Content, c.small(ctx, "Go on with it", func() {
				v.text.Set(l.Text)
				v.tab.Set("raw")
			})),
			c.small(ctx, "Throw it away", func() { dropDraft(d.ID); there.Set(false) }))
	}))
}
