//go:build !js || !wasm

package chat

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
)

// A deck's text can say how it looks, in lines that begin with @@: its theme
// at the top, a slide's layout at the start of the slide, and "@@ next" where
// a slide's next column begins.

// DeckTheme is a set of colours, as RRGGBB, and the typeface of headings.
type DeckTheme struct {
	Name, Label, Paper, Ink, Soft, Accent, OnAccent, Head string
	Fill, Body                                            string // behind a section's title, and the typeface of text, when not as usual
}

func (t DeckTheme) fill() string { return cmp.Or(t.Fill, t.Accent) }

// Themes are the looks to choose from now: DeckThemes, and the house style if
// there is one.
func Themes() []DeckTheme {
	if h, ok := HouseStyle(); ok {
		return append(slices.Clone(DeckThemes), h.theme())
	}
	return DeckThemes
}

// DeckThemes are the looks a deck can have. The first goes with the reader's
// light or dark mode on the page.
var DeckThemes = []DeckTheme{
	{"plain", "Plain", "FFFFFF", "1D2327", "4A555B", "2A55C8", "FFFFFF", "Georgia", "", ""},
	{"night", "Night", "14181B", "F2F1EC", "B3BCC0", "8FB4FF", "14181B", "Georgia", "", ""},
	{"paper", "Paper", "F7F1E3", "2A2420", "665A4D", "A8351B", "FFFFFF", "Georgia", "", ""},
	{"ocean", "Ocean", "0E3A53", "F3FAFD", "B9D6E2", "FFC857", "0E3A53", "Calibri", "", ""},
	{"forest", "Forest", "F1F6EF", "16311F", "48604F", "1B6F3E", "FFFFFF", "Georgia", "", ""},
	{"bold", "Bold", "FFD84D", "17150F", "4F4514", "A11A10", "FFFFFF", "Calibri", "", ""},
}

func themeNames() string {
	l := []string{}
	for _, t := range Themes() {
		l = append(l, t.Name)
	}
	return strings.Join(l, ", ")
}

func themeOf(name string) DeckTheme {
	l := Themes()
	if i := slices.IndexFunc(l, func(t DeckTheme) bool { return t.Name == name }); i >= 0 {
		return l[i]
	}
	return DeckThemes[0]
}

// SlideLayouts are the ways a slide can be laid out, with their names. A
// slide without one has its heading on top and the rest under it.
var SlideLayouts = [][2]string{{"", "Heading and text"}, {"title", "Title"}, {"section", "Section"}, {"columns", "Two columns"}, {"picture", "Picture on the right"}, {"picture-left", "Picture on the left"}, {"quote", "Quote"}, {"big", "One big thing"}}

func isLayout(s string) bool {
	return slices.ContainsFunc(SlideLayouts, func(l [2]string) bool { return l[0] == s })
}

var nextCol = regexp.MustCompile(`(?m)^[ \t]*@@ next[ \t]*$\n?`)

// SlideCol is a part of a slide's text, and where in it the part begins.
type SlideCol struct {
	Text string
	At   int
}

// Cols are the columns of a slide: one, unless its text says otherwise.
func (s Slide) Cols() []SlideCol {
	out, from := []SlideCol{}, 0
	for _, m := range nextCol.FindAllStringIndex(s.Body, -1) {
		out = append(out, SlideCol{s.Body[from:m[0]], from})
		from = m[1]
	}
	return append(out, SlideCol{s.Body[from:], from})
}

// text is a slide as it is written down.
func (s Slide) text() string {
	out := s.Body
	if s.Layout != "" {
		out = "@@ layout " + s.Layout + "\n" + out
	}
	if s.Notes != "" {
		out = strings.TrimSpace(out) + "\n\nNotes: " + dashes.ReplaceAllString(s.Notes, "—")
	}
	return strings.TrimSpace(out)
}

var dashes = regexp.MustCompile(`(?m)^\s*---\s*$`)

// SlideText is one slide of a deck as it is written down, without its notes.
func SlideText(src string, n int) string {
	l := Slides(src)
	if n < 0 || n >= len(l) {
		return ""
	}
	l[n].Notes = ""
	return l[n].text()
}

// DeckText writes a deck down again.
func DeckText(theme string, l []Slide) string {
	parts := []string{}
	for _, s := range l {
		parts = append(parts, s.text())
	}
	out := strings.Join(parts, "\n\n---\n\n") + "\n"
	if theme != "" && theme != DeckThemes[0].Name {
		out = "@@ theme " + theme + "\n\n" + out
	}
	return out
}

// SlideEdit is a change to a deck by its owner. Do says which: put (Value
// instead of the text From up to To of the slide, which was Was), text,
// notes, layout, theme, move (to the place To), add (after Slide, with the
// layout Value), copy, delete, or restore (Text is the whole deck).
type SlideEdit struct {
	Do               string
	Slide, From, To  int
	Was, Value, Text string
	Now              string      // for restore: what the change made of the deck that is taken back
	All              []SlideEdit // for Do = all: several changes, one after another
}

// EditDeck makes the change and returns the deck's new text.
func EditDeck(src string, e SlideEdit) (string, error) {
	if len(e.Value)+max(len(e.Text), len(e.Now)) > 4<<20 {
		return "", errors.New("chat: that is too long for a deck")
	}
	if e.Do == "restore" {
		return takeBack("slides", e.Now, DeckText(Deck(e.Text)), src), nil
	}
	if e.Do == "all" {
		for _, one := range e.All[:min(len(e.All), 500)] {
			if out, err := EditDeck(src, one); err == nil && one.Do != "all" {
				src = out
			}
		}
		return src, nil
	}
	theme, l := Deck(src)
	if e.Do == "theme" {
		if themeOf(e.Value).Name != e.Value {
			return "", errors.New("chat: there is no such theme")
		}
		return DeckText(e.Value, l), nil
	}
	if e.Do == "add" && len(l) == 0 {
		return DeckText(theme, []Slide{newSlide(e.Value)}), nil
	}
	if e.Slide < 0 || e.Slide >= len(l) {
		return "", errors.New("chat: there is no such slide")
	}
	s := &l[e.Slide]
	switch e.Do {
	case "put":
		if e.From < 0 || e.To > len(s.Body) || e.From > e.To || s.Body[e.From:e.To] != e.Was {
			// Another change moved it: take the nearest place that has it.
			at := -1
			for i := 0; e.Was != "" && i < len(s.Body); i++ {
				if strings.HasPrefix(s.Body[i:], e.Was) && (at < 0 || max(i-e.From, e.From-i) < max(at-e.From, e.From-at)) {
					at = i
				}
			}
			if at < 0 {
				return "", errors.New("chat: the slide has changed since, so this went nowhere")
			}
			e.From, e.To = at, at+len(e.Was)
		}
		s.Body = putText(s.Body, e.From, e.To, e.Value)
	case "text":
		if fences := regexp.MustCompile("(?m)^\\s*(```|~~~)").FindAllString(e.Value, -1); len(fences)%2 == 1 {
			e.Value += "\n" + strings.TrimSpace(fences[0])
		}
		notes := s.Notes
		_, in := Deck(e.Value)
		if len(in) == 0 {
			return "", errors.New("chat: a slide needs some text; Delete takes it away")
		}
		if in[len(in)-1].Notes == "" {
			in[len(in)-1].Notes = notes
		}
		l = slices.Replace(l, e.Slide, e.Slide+1, in...)
	case "notes":
		s.Notes = strings.TrimSpace(e.Value)
	case "layout":
		if !isLayout(e.Value) {
			return "", errors.New("chat: there is no such layout")
		}
		s.Layout = e.Value
		if cols := s.Cols(); e.Value == "columns" && len(cols) == 1 {
			s.Body = strings.TrimSpace(s.Body) + "\n\n@@ next\n\nThe second column"
		} else if e.Value != "columns" && len(cols) > 1 {
			s.Body = nextCol.ReplaceAllString(s.Body, "")
		}
	case "move":
		if e.To < 0 || e.To >= len(l) {
			return src, nil
		}
		it := l[e.Slide]
		l = slices.Insert(slices.Delete(l, e.Slide, e.Slide+1), e.To, it)
	case "add":
		if !isLayout(e.Value) {
			return "", errors.New("chat: there is no such layout")
		}
		if len(l) >= 500 {
			return "", errors.New("chat: that is too many slides")
		}
		l = slices.Insert(l, e.Slide+1, newSlide(e.Value))
	case "copy":
		l = slices.Insert(l, e.Slide+1, *s)
	case "delete":
		if len(l) == 1 {
			return "", errors.New("chat: a deck needs one slide")
		}
		l = slices.Delete(l, e.Slide, e.Slide+1)
	default:
		return "", errors.New("chat: a deck can't do that")
	}
	return DeckText(theme, l), nil
}

func newSlide(layout string) Slide {
	return Slide{Layout: layout, Body: cmp.Or(map[string]string{
		"title": "# A new title\n\nWhat it is about", "section": "# The next part", "columns": "## A new slide\n\n- First\n\n@@ next\n\n- Second",
		"quote": "> Words worth quoting\n\nWho said them", "big": "# 42\n\nWhat the number means",
	}[layout], "## A new slide\n\n- The first point")}
}

var (
	itemMark = regexp.MustCompile(`^(?:\s|>)*(?:[-*+]|\d+[.)])[ \t]+(?:\[[ xX]\][ \t]+)?$`)
	headMark = regexp.MustCompile(`^\s*#{1,6}[ \t]+$`)
	blanks   = regexp.MustCompile(`\n\s*\n+`)
	loosePip = regexp.MustCompile(`(^|[^\\])\|`)
)

// putText changes one piece of a slide: a heading, a paragraph, a list item or a
// cell. A new line in a list item starts another item, and an empty piece
// goes away with its mark.
func putText(body string, from, to int, v string) string {
	start := strings.LastIndexByte(body[:from], '\n') + 1
	mark := body[start:from]
	v = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\u00a0", " "))
	line := strings.Join(strings.Fields(v), " ")
	switch {
	case strings.Contains(mark, "|") || strings.HasPrefix(strings.TrimLeft(body[to:], " \t"), "|"):
		return body[:from] + cmp.Or(loosePip.ReplaceAllString(line, `$1\|`), " ") + body[to:]
	case itemMark.MatchString(mark):
		items := []string{}
		for _, l := range strings.Split(v, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				items = append(items, l)
			}
		}
		v = strings.Join(items, "\n"+strings.NewReplacer("[x]", "[ ]", "[X]", "[ ]").Replace(mark))
	case headMark.MatchString(mark):
		v = line
	default:
		v = blanks.ReplaceAllString(v, "\n")
	}
	if v == "" {
		if to < len(body) && body[to] == '\n' {
			to++
		}
		return strings.TrimSpace(body[:start] + body[to:])
	}
	return body[:from] + v + body[to:]
}

// editable marks the pieces of a document that can be changed in place: from
// and up to where they are in the text, counted from at.
func editable(doc ast.Node, src []byte, at int) {
	_ = ast.Walk(doc, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		switch n.Kind() {
		case ast.KindHeading, ast.KindParagraph, ast.KindTextBlock, east.KindTableCell:
		default:
			return ast.WalkContinue, nil
		}
		l := n.Lines()
		if l.Len() == 0 || onlyPicture(n) {
			return ast.WalkSkipChildren, nil
		}
		from, to := l.At(0).Start, l.At(l.Len()-1).Stop
		if box := n.FirstChild(); box != nil && box.Kind() == east.KindTaskCheckBox {
			from += 4
		}
		for i := 1; i < l.Len(); i++ {
			if l.At(i).Start != l.At(i-1).Stop { // indented or quoted: not one piece
				return ast.WalkSkipChildren, nil
			}
		}
		for to > from && (src[to-1] == '\n' || src[to-1] == ' ') {
			to--
		}
		if from < to {
			n.SetAttributeString("data-at", []byte(strconv.Itoa(at+from)+"-"+strconv.Itoa(at+to)))
			n.SetAttributeString("data-src", src[from:to])
		}
		return ast.WalkSkipChildren, nil
	})
}

func onlyPicture(n ast.Node) bool {
	return n.ChildCount() == 1 && n.FirstChild().Kind() == ast.KindImage
}
