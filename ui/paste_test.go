package ui

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func parse(n *html.Node) markup {
	m := markup{Tag: n.Data}
	if n.Type == html.TextNode {
		return markup{Text: n.Data}
	}
	style := ""
	for _, a := range n.Attr {
		if a.Key == "href" {
			m.Href = a.Val
		}
		if a.Key == "style" {
			style = a.Val
		}
	}
	m.styled(style)
	for k := range n.ChildNodes() {
		m.Kids = append(m.Kids, parse(k))
	}
	return m
}

func TestPasteMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		`<h2>Plan <b>B</b></h2><p>One <b>bold </b>and <i>soft</i>,<br>a <a href="https://x.org/">link</a>.</p>`: "## Plan B\n\nOne **bold** and *soft*,\na [link](https://x.org/).",
		`<ul><li>one<ul><li>deep</li></ul></li><li><p>two</p></li></ul><ol><li>a</li><li>b</li></ol>`:           "- one\n  - deep\n- two\n\n1. a\n2. b",
		`<table><tr><th>City</th><th>Sales</th></tr><tr><td>Lima</td><td>1|2</td></tr></table>`:                 "| City | Sales |\n| --- | --- |\n| Lima | 1\\|2 |",
		`<b style="font-weight:normal"><p><span style="font-weight:700">Docs</span> text</p></b>`:               "**Docs** text",
		"<pre><code>if x {\n  y\n}</code></pre><blockquote><p>q</p></blockquote>":                               "```\nif x {\n  y\n}\n```\n\n> q",
	} {
		doc, _ := html.Parse(strings.NewReader(in))
		m := parse(doc)
		if got := m.markdown(); got != want || !m.formatted() {
			t.Errorf("%s\n got %q\nwant %q", in, got, want)
		}
	}
	doc, _ := html.Parse(strings.NewReader(`<div style="color: #fff"><div><span style="color: #f00">func</span> <span>main</span></div></div>`))
	if parse(doc).formatted() {
		t.Error("code copied from an editor isn't formatted text")
	}
}

func TestPastedName(t *testing.T) {
	for in, want := range map[string]string{
		"\n\nDear council members,\nthe harbour wall is falling": "Pasted text (Dear council members the harbour wall).txt",
		"{\"a\": 1}": "Pasted text (a 1).txt",
		"////":       "Pasted text (text).txt",
	} {
		if got := pastedName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
