//go:build !js || !wasm

package chat

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// A flow is Markdown as a run of paragraphs, for the files an office
// program opens: Word, PDF and PowerPoint.

type para struct {
	Kind  string // h, p, li, quote, code, rule, table or pic
	Level int    // of a heading, from 1; of a list item, from 0
	List  int    // which ordered list an item is in, or 0 for bullets
	N     int    // its number there
	Done  *bool  // a task's box
	Runs  []span
	Rows  [][][]span // of a table, the first being its head
	Pic   string     // a file's ID
	Op    byte       // '+' or '-' for a whole paragraph that came or went, in a comparison
}

type span struct {
	Text, Link                 string
	Bold, Italic, Code, Strike bool
	Op                         byte // as a para's
}

func (p para) text() string { return spanText(p.Runs) }

func spanText(l []span) string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return b.String()
}

func flow(src string) []para {
	b := []byte(src)
	doc := md.Parser().Parse(text.NewReader(b))
	f := &flower{src: b}
	f.blocks(doc, para{Kind: "p"}, 0)
	return f.out
}

type flower struct {
	src   []byte
	out   []para
	lists int
}

func (f *flower) blocks(parent ast.Node, as para, depth int) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch v := n.(type) {
		case *ast.Heading:
			f.out = append(f.out, para{Kind: "h", Level: v.Level, Runs: f.spans(n, span{})})
		case *ast.Blockquote:
			q := as
			q.Kind = "quote"
			f.blocks(n, q, depth)
		case *ast.List:
			list, at := 0, v.Start
			if v.IsOrdered() {
				f.lists++
				list = f.lists
			}
			for li := n.FirstChild(); li != nil; li = li.NextSibling() {
				from := len(f.out)
				f.blocks(li, para{Kind: "p", Level: depth}, depth+1)
				if from == len(f.out) || f.out[from].Kind != "p" {
					f.out = append(f.out[:from:from], append([]para{{Kind: "p"}}, f.out[from:]...)...)
				}
				p := &f.out[from]
				p.Kind, p.Level, p.List, p.N = "li", depth, list, at
				if li.FirstChild() != nil {
					if box, ok := li.FirstChild().FirstChild().(*east.TaskCheckBox); ok {
						p.Done = &box.IsChecked
					}
				}
				at++
			}
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			var b strings.Builder
			for i := range n.Lines().Len() {
				l := n.Lines().At(i)
				b.Write(l.Value(f.src))
			}
			f.out = append(f.out, para{Kind: "code", Runs: []span{{Text: strings.TrimRight(b.String(), "\n")}}})
		case *ast.ThematicBreak:
			f.out = append(f.out, para{Kind: "rule"})
		case *east.Table:
			t := para{Kind: "table"}
			for r := n.FirstChild(); r != nil; r = r.NextSibling() {
				var row [][]span
				for c := r.FirstChild(); c != nil; c = c.NextSibling() {
					row = append(row, f.spans(c, span{Bold: len(t.Rows) == 0}))
				}
				t.Rows = append(t.Rows, row)
			}
			f.out = append(f.out, t)
		case *mathBlockNode:
			f.out = append(f.out, para{Kind: "p", Runs: []span{{Text: strings.TrimSpace(string(n.Lines().Value(f.src))), Italic: true}}})
		default:
			p := as
			p.Runs = f.spans(n, span{})
			if len(p.Runs) > 0 {
				f.out = append(f.out, p)
			}
		}
	}
}

func (f *flower) spans(n ast.Node, with span) []span {
	var out []span
	add := func(s span, t string) {
		if t != "" {
			s.Text = t
			out = append(out, s)
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		s := with
		switch v := c.(type) {
		case *ast.Text:
			t := string(util.UnescapePunctuations(v.Segment.Value(f.src)))
			if v.SoftLineBreak() || v.HardLineBreak() {
				t += "\n"
			}
			add(s, t)
		case *ast.String:
			add(s, string(v.Value))
		case *ast.CodeSpan:
			s.Code = true
			var b bytes.Buffer
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if x, ok := t.(*ast.Text); ok {
					b.Write(x.Segment.Value(f.src))
				}
			}
			add(s, b.String())
		case *ast.Emphasis:
			if v.Level > 1 {
				s.Bold = true
			} else {
				s.Italic = true
			}
			out = append(out, f.spans(c, s)...)
		case *east.Strikethrough:
			s.Strike = true
			out = append(out, f.spans(c, s)...)
		case *ast.Link:
			s.Link = string(v.Destination)
			l := f.spans(c, s)
			if len(l) == 1 {
				if _, err := strconv.Atoi(l[0].Text); err == nil { // a citation
					l[0].Text = "[" + l[0].Text + "]"
				}
			}
			out = append(out, l...)
		case *ast.AutoLink:
			s.Link = string(v.URL(f.src))
			add(s, string(v.Label(f.src)))
		case *ast.Image:
			if to := string(v.Destination); strings.HasPrefix(to, FilePrefix) || to != "" && !strings.Contains(to, ":") {
				f.out = append(f.out, para{Kind: "pic", Pic: strings.TrimPrefix(to, FilePrefix), Runs: f.spans(c, span{})})
			} else {
				out = append(out, f.spans(c, s)...)
			}
		case *mathNode:
			s.Italic = true
			add(s, v.tex)
		case *ast.RawHTML:
			for i := range v.Segments.Len() {
				seg := v.Segments.At(i)
				add(s, string(seg.Value(f.src)))
			}
		default:
			out = append(out, f.spans(c, s)...)
		}
	}
	return out
}
