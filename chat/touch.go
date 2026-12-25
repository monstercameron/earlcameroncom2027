package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
)

// The owner can change the words and the look of a web page or a drawing by
// pressing on them. Marked gives every element in the source a number, which
// the page sends back with the change (ui/frame/touch.js). What a script
// makes has no number; its words are looked for in the source instead.

// TouchEdit is one change to a page's source. Do is text, style, link,
// picture (Text is its file), copy, remove, restore (Text is the whole
// source) or all.
type TouchEdit struct {
	Do    string
	At    int    // the element's number, or -1
	Tag   string // and what it is, to be sure that it is that one
	Nth   int    // which of its own texts, from 0
	Old   string
	Text  string
	Now   string // for restore: what the change made of the source that is taken back
	Style map[string]string
	All   []json.RawMessage
}

// Touched is where a page says which of its elements was pressed.
const touchMark = ` data-touch-at="`

type pageTag struct {
	from, to int // of its start tag
	name     string
	own      bool // it closes itself
}

var voidTags = []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}

// eachToken walks through a page's source.
func eachToken(src string, fn func(kind xhtml.TokenType, name string, from, to int) bool) {
	z := xhtml.NewTokenizer(strings.NewReader(src))
	at := 0
	for {
		k := z.Next()
		if k == xhtml.ErrorToken {
			return
		}
		from := at
		at += len(z.Raw())
		name := ""
		if k == xhtml.StartTagToken || k == xhtml.SelfClosingTagToken || k == xhtml.EndTagToken {
			b, _ := z.TagName()
			name = string(b)
		}
		if !fn(k, name, from, at) {
			return
		}
	}
}

func pageTags(src string) (out []pageTag) {
	eachToken(src, func(k xhtml.TokenType, name string, from, to int) bool {
		if k == xhtml.StartTagToken || k == xhtml.SelfClosingTagToken {
			out = append(out, pageTag{from, to, name, k == xhtml.SelfClosingTagToken || slices.Contains(voidTags, name)})
		}
		return true
	})
	return
}

// Marked is a page whose elements carry their numbers.
func Marked(src string) string {
	var b strings.Builder
	last := 0
	for i, t := range pageTags(src) {
		if t.name == "script" || t.name == "style" || t.name == "html" || t.name == "head" {
			continue
		}
		at := t.from + 1 + len(t.name)
		b.WriteString(src[last:at] + touchMark + strconv.Itoa(i) + `"`)
		last = at
	}
	return b.String() + src[last:]
}

// inside goes through an element's own content: fn gets every token with how
// deep it is, 0 for what is right inside. It returns where the content ends
// and where the element does.
func inside(src string, t pageTag, fn func(k xhtml.TokenType, deep, from, to int)) (end, after int) {
	if t.own {
		return t.to, t.to
	}
	open := []string{t.name}
	end, after = len(src), len(src)
	// The tokenizer has to begin at the tag, so that it reads a title's or a
	// textarea's text as text.
	eachToken(src[t.from:], func(k xhtml.TokenType, name string, from, to int) bool {
		from, to = from+t.from, to+t.from
		if from == t.from {
			return true
		}
		switch k {
		case xhtml.StartTagToken:
			if slices.Contains(voidTags, name) {
				break
			}
			if top := open[len(open)-1]; closes(name, top) {
				if len(open) == 1 {
					end, after = from, from
					return false
				}
				open = open[:len(open)-1]
			}
			fn(k, len(open)-1, from, to)
			open = append(open, name)
			return true
		case xhtml.EndTagToken:
			i := len(open) - 1
			for i >= 0 && open[i] != name {
				i--
			}
			if i < 0 { // its parent ends, and it was never closed
				if slices.Contains(looseTags, open[0]) {
					end, after = from, from
					return false
				}
				return true
			}
			if i == 0 {
				end, after = from, to
				return false
			}
			open = open[:i]
		}
		fn(k, len(open)-1, from, to)
		return true
	})
	return
}

// looseTags can go without an end tag.
var looseTags = []string{"li", "p", "dt", "dd", "tr", "td", "th", "option", "thead", "tbody", "tfoot", "body"}

// closes tells whether a start tag ends the element that is open.
func closes(name, open string) bool {
	switch open {
	case "li", "option", "tr":
		return name == open
	case "dt", "dd":
		return name == "dt" || name == "dd"
	case "td", "th":
		return name == "td" || name == "th" || name == "tr"
	case "p":
		return slices.Contains([]string{"p", "div", "ul", "ol", "table", "section", "h1", "h2", "h3", "h4", "h5", "h6", "article", "blockquote", "pre", "figure", "form", "header", "footer", "nav", "hr"}, name)
	}
	return false
}

var errMoved = errors.New("that part of the page has changed meanwhile, so it was opened again")

// EditPage makes a change to a page of kind html, svg or react.
func EditPage(kind, src string, in TouchEdit) (string, error) {
	switch in.Do {
	case "restore":
		return takeBack(kind, in.Now, in.Text, src), nil
	case "all":
		for _, raw := range in.All {
			var one TouchEdit
			if json.Unmarshal(raw, &one) != nil || one.Do == "all" {
				return "", errors.New("that can't be read")
			}
			if now, err := EditPage(kind, src, one); err == nil { // one that can't be made doesn't take the rest along
				src = now
			}
		}
		return src, nil
	}
	if in.At < 0 || kind == "react" {
		if in.Do != "text" {
			return "", errors.New("a program in this page makes that part, so ask Glimmer to change it")
		}
		return replaceMade(kind, src, in.Old, in.Text)
	}
	tags := pageTags(src)
	if in.At >= len(tags) {
		return "", errMoved
	}
	t := tags[in.At]
	if in.Tag != "" && !strings.EqualFold(in.Tag, t.name) {
		return "", errMoved
	}
	switch in.Do {
	case "text":
		n, from, to := -1, 0, 0
		inside(src, t, func(k xhtml.TokenType, deep, a, b int) {
			if k == xhtml.TextToken && deep == 0 && strings.TrimSpace(html.UnescapeString(src[a:b])) != "" {
				if n++; n == in.Nth {
					from, to = a, b
				}
			}
		})
		if to == 0 || !sameWords(html.UnescapeString(src[from:to]), in.Old) {
			return replaceMade(kind, src, in.Old, in.Text) // a program put it there
		}
		was := src[from:to]
		lead, tail := was[:len(was)-len(strings.TrimLeft(was, " \t\r\n"))], was[len(strings.TrimRight(was, " \t\r\n")):]
		return src[:from] + lead + textIn(in.Text) + tail + src[to:], nil
	case "style":
		tag, err := restyle(src[t.from:t.to], in.Style)
		return src[:t.from] + tag + src[t.to:], err
	case "link":
		u := SafeURL(in.Text)
		if t.name != "a" || u == "#" && strings.TrimSpace(in.Text) != "#" {
			return "", errors.New("that isn't an address a link can have")
		}
		return src[:t.from] + setAttr(src[t.from:t.to], "href", u) + src[t.to:], nil
	case "picture":
		if !ownFile.MatchString(FilePrefix + in.Text) {
			return "", errors.New("that isn't a picture")
		}
		tag := src[t.from:t.to]
		switch t.name {
		case "img":
			tag = setAttr(setAttr(setAttr(tag, "srcset", ""), "sizes", ""), "src", FilePrefix+in.Text)
		case "image":
			tag = setAttr(setAttr(tag, "xlink:href", ""), "href", FilePrefix+in.Text)
		default:
			return "", errors.New("that isn't a picture")
		}
		return src[:t.from] + tag + src[t.to:], nil
	case "remove", "copy":
		if t.name == "html" || t.name == "head" || t.name == "body" || kind == "svg" && in.At == 0 {
			return "", errors.New("that is the whole page")
		}
		_, after := inside(src, t, func(xhtml.TokenType, int, int, int) {})
		if in.Do == "remove" {
			return src[:t.from] + src[after:], nil
		}
		twin := regexp.MustCompile(`(?i)(<[a-z][^>]*?)\s+id\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`).ReplaceAllString(src[t.from:after], "$1") // an id is for one
		return src[:after] + "\n" + twin + src[after:], nil
	}
	return "", errors.New("nothing can do that")
}

func sameWords(a, b string) bool {
	return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
}

func textIn(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&nbsp;").Replace(strings.TrimSpace(s))
}

// replaceMade changes words that a program in the page puts there, when they
// are in the source once.
func replaceMade(kind, src, old, now string) (string, error) {
	old, now = strings.TrimSpace(old), strings.TrimSpace(now)
	if len([]rune(old)) < 2 {
		return "", errors.New("that is too short to find in the source; ask Glimmer to change it")
	}
	made := errors.New("a program in this page makes those words, so ask Glimmer to change them")
	if strings.Count(src, old) != 1 {
		return "", made
	}
	at := strings.Index(src, old)
	if strings.ContainsAny(now, "\"'`\\<>{}$\r\n") && !strings.ContainsAny(old, "\"`\\<>{}$\r\n") {
		// Between tags an apostrophe is only that. In a string it ends it.
		before := strings.TrimRight(src[:at], " \t\r\n")
		if strings.ContainsAny(now, "\"`\\<>{}$\r\n") || !strings.HasSuffix(before, ">") {
			return "", errors.New("signs such as quotes and brackets mean something in this page's program; ask Glimmer to change it")
		}
	}
	out := src[:at] + now + src[at+len(old):]
	if kind == "react" {
		if _, _, err := compile(out, "Page"); err != nil {
			return "", made
		}
	}
	return out, nil
}

// touchProps are the parts of its look that can be changed by hand.
var (
	touchProps = []string{"color", "background-color", "font-size", "font-weight", "font-style", "text-align", "fill", "padding", "margin", "width", "max-width", "border-radius"}
	touchValue = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-z-]{2,20}|\d{1,4}(\.\d{1,3})?(px|rem|em|%)?)$`)
)

func restyle(tag string, set map[string]string) (string, error) {
	was, _ := attrIn(tag, "style")
	decls := declarations(html.UnescapeString(was))
	for _, k := range touchProps { // in this order
		v, ok := set[k]
		if !ok {
			continue
		}
		decls = slices.DeleteFunc(decls, func(d string) bool {
			name, _, _ := strings.Cut(d, ":")
			name = strings.ToLower(strings.TrimSpace(name))
			return name == k || k == "background-color" && name == "background" || (k == "padding" || k == "margin") && strings.HasPrefix(name, k+"-")
		})
		if v == "" {
			continue
		}
		if !touchValue.MatchString(v) {
			return "", fmt.Errorf("%q isn't something %s can be", v, k)
		}
		decls = append(decls, k+": "+v)
	}
	return setAttr(tag, "style", strings.Join(decls, "; ")), nil
}

// declarations splits a style, minding what is in quotes and brackets.
func declarations(s string) (out []string) {
	from, deep := 0, 0
	quote := byte(0)
	add := func(to int) {
		if d := strings.TrimSpace(s[from:to]); d != "" {
			out = append(out, d)
		}
		from = to + 1
	}
	for i := range len(s) {
		switch ch := s[i]; {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '(':
			deep++
		case ch == ')':
			deep--
		case ch == ';' && deep <= 0:
			add(i)
		}
	}
	add(len(s))
	return
}

var tagAttr = regexp.MustCompile(`\s+([^\s=>/"']+)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s>"']+))?`)

// attrIn finds an attribute in a start tag: its value, and where it is.
func attrIn(tag, name string) (string, []int) {
	for _, m := range tagAttr.FindAllStringSubmatchIndex(tag, -1) {
		if strings.EqualFold(tag[m[2]:m[3]], name) {
			v := ""
			if m[4] >= 0 {
				v = tag[m[4]:m[5]]
				if v[0] == '"' || v[0] == '\'' {
					v = v[1 : len(v)-1]
				}
			}
			return v, m[:2]
		}
	}
	return "", nil
}

func setAttr(tag, name, value string) string {
	put := ""
	if value != "" {
		put = " " + name + `="` + html.EscapeString(value) + `"`
	}
	if _, at := attrIn(tag, name); at != nil {
		return tag[:at[0]] + put + tag[at[1]:]
	}
	end := bytes.LastIndexByte([]byte(tag), '>')
	if end < 0 {
		return tag
	}
	for end > 0 && (tag[end-1] == '/' || tag[end-1] == ' ') {
		end--
	}
	return tag[:end] + put + tag[end:]
}
