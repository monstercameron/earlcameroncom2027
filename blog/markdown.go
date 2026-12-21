//go:build !js || !wasm

package blog

import (
	"bytes"
	stdhtml "html"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ImagePrefix is where uploaded pictures are served.
const ImagePrefix = "/blog/img/"

// Rendered is a post body turned into HTML, plus what the page needs
// around it.
type Rendered struct {
	HTML     string    // the whole body, figures included, for the feed
	Blocks   []Block   // the body as prose and picture blocks, for pages
	Headings []Heading // h2 and h3, for a table of contents
	Words    int
}

// Heading is one section heading and its anchor.
type Heading struct {
	Level int
	ID    string
	Text  string
}

// Markdown renders the GitHub dialect (tables, strikethrough, task lists,
// autolinks) without raw HTML: tags in a post are shown as text, and
// javascript:, data: and other unsafe link targets are dropped by goldmark.
// sizes gives uploaded images their width and height, so the page doesn't
// jump while they load.
func Markdown(src string, sizes map[string][2]int) Rendered {
	tf := &postTransform{sizes: sizes}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Typographer),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithASTTransformers(util.Prioritized(tf, 100)),
		),
		goldmark.WithRendererOptions(html.WithXHTML(), renderer.WithNodeRenderers(util.Prioritized(mediaRenderer{}, 100))),
	)
	ctx := parser.NewContext(parser.WithIDs(&headingIDs{seen: map[string]int{}}))
	doc := md.Parser().Parse(text.NewReader([]byte(src)), parser.WithContext(ctx))
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, []byte(src), doc); err != nil {
		return Rendered{HTML: "<p>" + htmlEscape(src) + "</p>"}
	}
	r := Rendered{HTML: buf.String(), Words: len(strings.Fields(src))}
	r.Blocks = split(r.HTML, tf.blocks)
	// The feed gets the plain HTML, without the markers split works from.
	r.HTML = markerTag.ReplaceAllString(r.HTML, "")
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && (h.Level == 2 || h.Level == 3) {
			id, _ := h.AttributeString("id")
			ids, _ := id.([]byte)
			r.Headings = append(r.Headings, Heading{Level: h.Level, ID: string(ids), Text: plainText(h, []byte(src))})
		}
		return ast.WalkContinue, nil
	})
	return r
}

// postTransform adjusts the tree: post headings start at h2 (the page owns
// h1), images load lazily with their real size, and links that leave the
// site say so to screen readers through rel only (they open in this tab).
// Paragraphs that hold only pictures become figures, banners and
// galleries (see media.go).
type postTransform struct {
	sizes  map[string][2]int
	blocks []*Block
}

func (t *postTransform) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	src := reader.Source()
	for c := doc.FirstChild(); c != nil; {
		next := c.NextSibling()
		var b *Block
		switch v := c.(type) {
		case *ast.Paragraph:
			if m := mediaParagraph(v, src, t.sizes); m != nil {
				b = &Block{Media: m}
			}
		case *ast.FencedCodeBlock:
			info := ""
			if v.Info != nil {
				info = string(v.Info.Segment.Value(src))
			}
			var body strings.Builder
			for i := 0; i < v.Lines().Len(); i++ {
				seg := v.Lines().At(i)
				body.Write(seg.Value(src))
			}
			if f := strings.Fields(info); len(f) > 0 && strings.EqualFold(f[0], "chart") {
				ch := ParseChart(body.String())
				b = &Block{Chart: &ch}
			} else {
				code := HighlightCode(info, body.String())
				b = &Block{Code: &code}
			}
		}
		if b != nil {
			doc.ReplaceChild(doc, c, &mediaNode{index: len(t.blocks), block: b})
			t.blocks = append(t.blocks, b)
		}
		c = next
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Heading:
			// The post's title is the page's h1. Sections are written with
			// ##, so only a stray # moves down a level; nothing else shifts,
			// and the outline never skips a level.
			if v.Level == 1 {
				v.Level = 2
			}
		case *ast.Image:
			v.SetAttributeString("loading", []byte("lazy"))
			v.SetAttributeString("decoding", []byte("async"))
			if name, ok := strings.CutPrefix(string(v.Destination), ImagePrefix); ok {
				if wh, ok := t.sizes[name]; ok {
					v.SetAttributeString("width", []byte(strconv.Itoa(wh[0])))
					v.SetAttributeString("height", []byte(strconv.Itoa(wh[1])))
				}
			}
		case *ast.Link:
			if d := string(v.Destination); strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") {
				v.SetAttributeString("rel", []byte("noopener"))
			}
		case *ast.AutoLink:
			v.SetAttributeString("rel", []byte("noopener"))
		}
		return ast.WalkContinue, nil
	})
}

// headingIDs makes ASCII anchors from heading text ("Diseño" -> "diseno"),
// numbering repeats.
type headingIDs struct {
	mu   sync.Mutex
	seen map[string]int
}

func (h *headingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	id := Slugify(string(value))
	if id == "" {
		id = "section"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := h.seen[id]; n > 0 {
		h.seen[id] = n + 1
		id += "-" + strconv.Itoa(n+1)
	} else {
		h.seen[id] = 1
	}
	return []byte(id)
}

func (h *headingIDs) Put(value []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen[string(value)]++
}

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if _, ok := c.(*ast.Image); ok && c != n {
				return ast.WalkSkipChildren, nil // a picture's description isn't text
			}
			if t, ok := c.(*ast.Text); ok {
				b.Write(t.Segment.Value(src))
			} else if s, ok := c.(*ast.String); ok {
				// The typographer's quotes and dashes arrive as entities.
				b.WriteString(stdhtml.UnescapeString(string(s.Value)))
			}
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// Excerpt is the first paragraph of plain text, up to n characters, for
// summaries and feeds when the author left the summary empty.
func Excerpt(src string, n int) string {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	doc := md.Parser().Parse(text.NewReader([]byte(src)))
	var out string
	_ = ast.Walk(doc, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if p, ok := c.(*ast.Paragraph); ok && entering {
			out = strings.Join(strings.Fields(plainText(p, []byte(src))), " ")
			if out != "" {
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	if utf8.RuneCountInString(out) <= n {
		return out
	}
	r := []rune(out)[:n]
	if i := strings.LastIndexByte(string(r), ' '); i > n/2 {
		return string(r)[:i] + "…"
	}
	return string(r) + "…"
}

func htmlEscape(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
