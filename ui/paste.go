package ui

import (
	"strconv"
	"strings"
)

// Text pasted with its formatting becomes Markdown, which is what the model
// reads and the page draws.

// markup is a piece of an HTML document: text, or an element.
type markup struct {
	Tag, Text, Href string
	Raw             string // Markdown to keep as it is
	Bold, Italic    bool   // set by a style, as word processors do
	Kids            []markup
}

// longPaste is when pasted text becomes a file instead of filling the box.
const longPaste = 10_000

// formatted says whether there is anything in m that Markdown can keep.
// Editors also copy HTML that only has colours.
func (m markup) formatted() bool {
	switch m.Tag {
	case "h1", "h2", "h3", "h4", "h5", "h6", "strong", "em", "ul", "ol", "table", "pre", "blockquote", "code":
		return true
	case "a":
		return m.Href != ""
	}
	if m.Bold || m.Italic {
		return true
	}
	for _, k := range m.Kids {
		if k.formatted() {
			return true
		}
	}
	return false
}

func (m markup) plain() string {
	if m.Raw != "" {
		return m.Raw
	}
	if m.Tag == "" {
		return m.Text
	}
	if m.Tag == "br" {
		return "\n"
	}
	var b strings.Builder
	for _, k := range m.Kids {
		b.WriteString(k.plain())
	}
	return b.String()
}

func (m markup) markdown() string {
	var b strings.Builder
	m.block(&b, "")
	out := strings.Split(b.String(), "\n")
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	s := strings.Join(out, "\n")
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return strings.Trim(s, "\n")
}

var blockTags = map[string]bool{"p": true, "div": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "ul": true, "ol": true, "li": true, "table": true, "pre": true,
	"blockquote": true, "section": true, "article": true, "hr": true, "header": true, "footer": true, "main": true, "figure": true, "dl": true, "dt": true, "dd": true}

func (m markup) hasBlocks() bool {
	for _, k := range m.Kids {
		if blockTags[k.Tag] || k.hasBlocks() {
			return true
		}
	}
	return false
}

// block writes m and what is in it, each line after the first starting with
// indent.
func (m markup) block(b *strings.Builder, indent string) {
	para := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			b.WriteString(strings.ReplaceAll(s, "\n", "\n"+indent) + "\n\n" + indent)
		}
	}
	if m.Raw != "" {
		para(m.Raw)
		return
	}
	switch m.Tag {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		n, _ := strconv.Atoi(m.Tag[1:])
		if s := m.line(true); s != "" {
			para(strings.Repeat("#", n) + " " + s)
		}
	case "ul", "ol":
		n := 0
		for _, k := range m.Kids {
			if k.Tag != "li" {
				if k.Tag == "ul" || k.Tag == "ol" { // some editors nest lists without an item
					k.block(b, indent+"  ")
				}
				continue
			}
			n++
			mark := "- "
			if m.Tag == "ol" {
				mark = strconv.Itoa(n) + ". "
			}
			var item strings.Builder
			k.children(&item, "")
			text := strings.TrimSpace(item.String())
			for strings.Contains(text, "\n\n") {
				text = strings.ReplaceAll(text, "\n\n", "\n")
			}
			b.WriteString(mark + strings.ReplaceAll(text, "\n", "\n"+indent+strings.Repeat(" ", len(mark))) + "\n" + indent)
		}
		b.WriteString("\n" + indent)
	case "pre":
		para("```\n" + strings.Trim(m.plain(), "\n") + "\n```")
	case "blockquote":
		var in strings.Builder
		m.children(&in, "")
		para("> " + strings.ReplaceAll(strings.TrimSpace(in.String()), "\n", "\n> "))
	case "hr":
		para("---")
	case "table":
		m.table(b, indent)
	default:
		m.children(b, indent)
	}
}

func (m markup) children(b *strings.Builder, indent string) {
	line := ""
	flush := func() {
		if s := strings.TrimSpace(line); s != "" {
			b.WriteString(strings.ReplaceAll(s, "\n", "\n"+indent) + "\n\n" + indent)
		}
		line = ""
	}
	for _, k := range m.Kids {
		if blockTags[k.Tag] || k.hasBlocks() {
			flush()
			k.block(b, indent)
			continue
		}
		line += k.inline()
	}
	flush()
}

// line is m on one line, with its links and code; without the bold that
// headings have anyway, if light.
func (m markup) line(light bool) string {
	s := ""
	for _, k := range m.Kids {
		if light && k.Tag == "strong" {
			k.Tag = "span"
		}
		if k.Bold = k.Bold && !light; blockTags[k.Tag] {
			s += " " + k.line(light)
			continue
		}
		s += k.inline()
	}
	return strings.Join(strings.Fields(s), " ")
}

func (m markup) inline() string {
	if m.Raw != "" {
		return m.Raw
	}
	switch m.Tag {
	case "":
		// Line ends in HTML are only spaces.
		s := strings.Join(strings.Fields(m.Text), " ")
		if s == "" {
			if m.Text != "" {
				return " "
			}
			return ""
		}
		if strings.TrimLeft(m.Text, " \n\t\r") != m.Text {
			s = " " + s
		}
		if strings.TrimRight(m.Text, " \n\t\r") != m.Text {
			s += " "
		}
		return s
	case "br":
		return "\n"
	case "style", "script", "meta", "title", "img":
		return ""
	}
	in := ""
	for _, k := range m.Kids {
		in += k.inline()
	}
	core := strings.TrimSpace(in)
	if core == "" {
		return in
	}
	i := strings.Index(in, core)
	wrap := func(open, end string) { in = in[:i] + open + core + end + in[i+len(core):] }
	switch {
	case m.Tag == "code" || m.Tag == "kbd" || m.Tag == "samp":
		wrap("`", "`")
	case m.Tag == "a" && m.Href != "" && !strings.HasPrefix(m.Href, "#"):
		if core == m.Href {
			return in
		}
		wrap("[", "]("+m.Href+")")
	case m.Tag == "strong" || m.Bold:
		wrap("**", "**")
	case m.Tag == "em" || m.Italic:
		wrap("*", "*")
	case m.Tag == "del" || m.Tag == "s":
		wrap("~~", "~~")
	}
	return in
}

func (m markup) rows() (out []markup) {
	for _, k := range m.Kids {
		if k.Tag == "tr" {
			out = append(out, k)
		} else {
			out = append(out, k.rows()...)
		}
	}
	return out
}

func (m markup) table(b *strings.Builder, indent string) {
	var rows [][]string
	wide := 0
	for _, r := range m.rows() {
		var cells []string
		for _, k := range r.Kids {
			if k.Tag == "td" || k.Tag == "th" {
				cells = append(cells, strings.ReplaceAll(k.line(k.Tag == "th"), "|", `\|`))
			}
		}
		if strings.Join(cells, "") != "" {
			rows = append(rows, cells)
			wide = max(wide, len(cells))
		}
	}
	if wide == 1 { // a table only for its layout
		for _, r := range rows {
			b.WriteString(r[0] + "\n" + indent)
		}
		return
	}
	for i, r := range rows {
		for len(r) < wide {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |\n" + indent)
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", wide) + "\n" + indent)
		}
	}
	b.WriteString("\n" + indent)
}

// styled reads what an element's style says about its text.
func (m *markup) styled(style string) {
	style = strings.ReplaceAll(strings.ToLower(style), " ", "")
	switch m.Tag {
	case "b":
		m.Tag = "strong"
	case "i":
		m.Tag = "em"
	}
	if strings.Contains(style, "font-weight:normal") || strings.Contains(style, "font-weight:400") { // Google Docs wraps everything in one of these
		if m.Tag == "strong" {
			m.Tag = "span"
		}
	}
	for _, w := range []string{"bold", "600", "700", "800", "900"} {
		if strings.Contains(style, "font-weight:"+w) && m.Tag == "span" {
			m.Bold = true
		}
	}
	m.Italic = m.Tag == "span" && strings.Contains(style, "font-style:italic")
}
