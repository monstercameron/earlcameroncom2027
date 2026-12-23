//go:build !js || !wasm

package chat

import (
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	for _, src := range []string{
		officeSample,
		"# A\n\ntext\nmore\n\n- one\n- two\n\n  inner\n\n```go\nx := 1\n```\n\n> quote\n> more\n\n***\n\n1. a\n2. b\n\n| a |\n|---|\n| 1 |\n\nTitle\n=====\n\n$$\nx^2\n$$\n\n    indented\n\nlast",
		"```\nonly code\n```",
		"- [ ] a\n- [x] b\n\n* * *\n\n![p](/chat/file/x)\n\n<div>html</div>\n\nend",
		"```js\n```\n\nafter an empty fence",
		"",
	} {
		blocks, parts := Blocks(src, nil), Parts(src)
		if len(blocks) != len(parts) {
			t.Errorf("%d blocks and %d parts of %q", len(blocks), len(parts), src)
			continue
		}
		if again := Blocks(strings.Join(parts, "\n\n"), nil); strings.Join(again, "") != strings.Join(blocks, "") {
			t.Errorf("joined parts draw something else:\n%q", parts)
		}
	}
}

func TestQuote(t *testing.T) {
	page := "[3] T\nhttps://e.com \nCite it.\n\nThe zoo opened long ago and has many animals.\nIn 2019 the harbour crane lifted 400 tonnes of steel.\nTickets are sold at the gate every day."
	m := Message{Body: Body{Steps: []Step{
		{Kind: "tool", Tool: &Call{Name: "read_page", Result: page, Sources: []Source{{N: 3}}}},
		{Kind: "text", Text: "It is a big place. The crane lifted 400 tonnes in 2019 [3]. Good."},
	}}}
	quote(&m, nil)
	if q := m.Steps[0].Tool.Sources[0].Quote; !strings.HasPrefix(q, "In 2019 the harbour") {
		t.Errorf("quote %q", q)
	}
}

func TestOwnCanvasAndRewrite(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cv, _ := s.SaveConv(ctx, Conv{Title: "x"})
	a, err := s.OwnCanvas(ctx, cv.ID, "My plan!", "markdown", "", "one")
	b, err2 := s.OwnCanvas(ctx, cv.ID, "My plan!", "nope", "", "two")
	if err != nil || err2 != nil || a.Slug != "my-plan" || b.Slug == a.Slug || b.Kind != "markdown" {
		t.Fatalf("%v %v %+v %+v", err, err2, a, b)
	}
	put := func(by, text string) (int, error) {
		d, err := s.EditCanvas(ctx, a, CanvasEdit{By: by, Amend: true, Change: func(string) (string, error) { return text, nil }})
		return d.N, err
	}
	if n, err := put("tab", "one more"); err != nil || n != 2 {
		t.Errorf("a sitting should begin a version: %d %v", n, err)
	}
	if n, err := put("tab", "and one more"); err != nil || n != 2 {
		t.Errorf("and go on in it: %d %v", n, err)
	}
	if _, _, err := s.PutCanvas(ctx, a, "by the model", "m"); err != nil {
		t.Fatal(err)
	}
	if n, err := put("tab", "again"); err != nil || n != 4 {
		t.Errorf("the model's version should be kept: %d %v", n, err)
	}
	id, err := s.AddComment(ctx, a.ID, Comment{By: "owner", Quote: "again", Text: "why?"})
	if err != nil || s.SettleComment(ctx, id, true) != nil {
		t.Fatal(err)
	}
	if l, _ := s.Comments(ctx, a.ID); len(l) != 1 || !l[0].Done || l[0].Text != "why?" {
		t.Errorf("%+v", l)
	}
	c := &Chat{Store: s}
	m := Message{ID: "m1", ConvID: cv.ID, Role: "assistant", Status: "done", Body: Body{Steps: []Step{{Kind: "text", Text: "Here:\n```email\nHi Ann\n```\nBye"}}}}
	if err := s.Save(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := c.Rewrite(ctx, "m1", "Hi Ann\n", "Hi Bob"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Message(ctx, "m1"); !strings.Contains(got.Plain(), "Hi Bob\n```") {
		t.Errorf("%q", got.Plain())
	}
	if c.Rewrite(ctx, "m1", "Hi Ann", "x") == nil {
		t.Error("what isn't there can't be changed")
	}
}

func TestPeek(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := &Chat{Store: s}
	pdf, _ := PDF("T", officeSample, redPic)
	xlsx, _ := XLSX(Sheets("a,b\n1,2"))
	for name, data := range map[string][]byte{"a.pdf": pdf, "b.docx": Docx("T", officeSample, nil), "c.xlsx": xlsx, "d.csv": []byte("x,y\n1,2\n"), "e.go": []byte("package main")} {
		f, err := c.Attach(ctx, name, data)
		if err != nil {
			t.Fatal(name, err)
		}
		p, err := c.Peek(ctx, f)
		if err != nil || len(p.Blocks) == 0 && p.Pages == 0 {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
	j, err := PDFPage(pdf, 0, 60)
	if err != nil || len(j) < 1000 {
		t.Errorf("page: %d %v", len(j), err)
	}
	if _, err := PDFPage(pdf, 99, 60); err == nil {
		t.Error("there is no page 100")
	}
}
