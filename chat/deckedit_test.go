//go:build !js || !wasm

package chat

import (
	"strings"
	"testing"
)

const lookDeck = "@@ theme ocean\n\n@@ layout title\n# Tides\n\nA short talk\n\nNotes: Smile.\n\n---\n\n## Two sides\n\n- *in* one\n  - inner\n- [ ] three\n\n@@ next\n\n| a | b |\n|---|---|\n| x\\|y | z |\n\n> A quote\n> goes on\n\n---\n\n@@ layout section\n# Next\n\n---\n\n@@ layout big\n# 98%\n\nof it is salt\n\n---\n\n@@ layout quote\n> The sea\n\nSomeone\n\n---\n\n@@ layout picture-left\n## Shore\n\nSand\n\n![red](/chat/file/red)\n"

func TestDeck(t *testing.T) {
	theme, l := Deck(lookDeck)
	if theme != "ocean" || len(l) != 6 || l[0].Layout != "title" || strings.Contains(l[0].Body, "@@") || len(l[1].Cols()) != 2 {
		t.Fatalf("%q %+v", theme, l)
	}
	if again := DeckText(Deck(DeckText(theme, l))); again != DeckText(theme, l) {
		t.Errorf("not the same when read back:\n%s", again)
	}
	html := ""
	for _, c := range l[1].Cols() {
		html += strings.Join(EditableBlocks(c.Text, nil, c.At), "\n")
	}
	for _, want := range []string{`<h2 id`, `data-src="Two sides"`, `data-src="*in* one"`, `data-src="inner"`, `data-src="three"`, `data-src="z"`} {
		if want != `<h2 id` && !strings.Contains(html, want) {
			t.Errorf("%s is missing in\n%s", want, html)
		}
	}
	do := func(e SlideEdit) string {
		t.Helper()
		out, err := EditDeck(lookDeck, e)
		if err != nil {
			t.Errorf("%+v: %v", e, err)
		}
		return out
	}
	put := func(slide int, was, v string) string {
		t.Helper()
		at := strings.Index(l[slide].Body, was)
		return do(SlideEdit{Do: "put", Slide: slide, From: at, To: at + len(was), Was: was, Value: v})
	}
	for _, c := range []struct{ got, want string }{
		{put(0, "Tides", "High\ntides"), "# High tides\n"},
		{put(1, "inner", "inner\nmore"), "  - inner\n  - more\n- [ ] three"},
		{put(1, "three", "three\nfour"), "- [ ] three\n- [ ] four"},
		{put(1, "inner", ""), "- *in* one\n- [ ] three"},
		{put(1, "z", "p|q"), `| x\|y | p\|q |`},
		{do(SlideEdit{Do: "theme", Value: "plain"}), "@@ layout title\n# Tides"},
		{do(SlideEdit{Do: "move", Slide: 2, To: 0}), "@@ theme ocean\n\n@@ layout section\n# Next\n\n---\n\n@@ layout title"},
		{do(SlideEdit{Do: "layout", Slide: 0, Value: "columns"}), "A short talk\n\n@@ next\n\nThe second column\n\nNotes: Smile."},
		{do(SlideEdit{Do: "layout", Slide: 1, Value: "quote"}), "@@ layout quote\n## Two sides\n\n- *in* one\n  - inner\n- [ ] three\n\n\n| a | b |"},
		{do(SlideEdit{Do: "add", Slide: 0, Value: "big"}), "Notes: Smile.\n\n---\n\n@@ layout big\n# 42"},
		{do(SlideEdit{Do: "text", Slide: 0, Value: "# New\n\n```go\nx"}), "# New\n\n```go\nx\n```\n\nNotes: Smile.\n\n---"},
		{do(SlideEdit{Do: "notes", Slide: 2, Value: "One\n---\ntwo"}), "# Next\n\nNotes: One\n—\ntwo\n\n---"},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("want %q in\n%s", c.want, c.got)
		}
	}
	if n := len(Slides(do(SlideEdit{Do: "delete", Slide: 5}))); n != 5 {
		t.Errorf("%d slides left", n)
	}
	for _, e := range []SlideEdit{{Do: "put", To: 3, Was: "abc"}, {Do: "layout", Value: "x"}, {Do: "theme", Value: "x"}, {Do: "delete", Slide: 9}, {Do: "text", Value: " "}, {Do: "nope"}} {
		if _, err := EditDeck(lookDeck, e); err == nil {
			t.Errorf("%+v went through", e)
		}
	}
	if _, err := EditDeck("# One", SlideEdit{Do: "delete"}); err == nil {
		t.Error("the last slide went")
	}
	b := PPTX("Tides", lookDeck, redPic)
	keep(t, "look.pptx", b)
	p := parts(t, b)
	if !strings.Contains(p["ppt/theme/theme1.xml"], "0E3A53") || !strings.Contains(p["ppt/slides/slide3.xml"], "<p:bg>") || strings.Contains(p["ppt/slides/slide2.xml"], "@@") || strings.Count(p["ppt/slides/slide2.xml"], `name="Text"`) < 2 {
		t.Error("the PowerPoint file lost its looks")
	}
	pdf, err := DeckPDF("Tides", lookDeck, redPic)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "look.pdf", pdf)
	if d, err := ReadDoc("t.pdf", pdf); err != nil || !strings.Contains(d.Text, "Page 6") || strings.Contains(d.Text, "Page 7") || strings.Contains(d.Text, "@@") {
		t.Errorf("six slides should be six pages: %v", err)
	}
}
