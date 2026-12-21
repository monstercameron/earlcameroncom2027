//go:build !js || !wasm

package blog

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Pictures in a post are written with plain Markdown image syntax, and the
// paragraph they sit in decides how they're shown:
//
//	![A harbour at dawn](/blog/img/….webp "The caption")
//
// alone in a paragraph is a figure: the picture with its caption under it.
//
//	![…](/blog/img/a.webp "First")
//	![…](/blog/img/b.webp "Second")
//
// several pictures in one paragraph (one per line, or side by side) are a
// gallery.
//
//	![…](/blog/img/wide.webp "The caption") {.banner}
//
// a picture followed by {.banner} is a banner, as wide as the article.
//
// A picture inside a sentence or a link stays an ordinary inline image.
// Every figure, banner and gallery picture opens in the full-screen viewer
// on the page; in the feed they are plain <figure> elements.

// MediaKind is how a group of pictures is laid out.
type MediaKind string

const (
	Figure  MediaKind = "figure"
	Banner  MediaKind = "banner"
	Gallery MediaKind = "gallery"
	VideoKd MediaKind = "video" // a video file or a YouTube or Vimeo embed (video.go)
)

// Media is a figure, banner, gallery or video in a post.
type Media struct {
	Kind     MediaKind
	Pictures []Picture
	Video    *Video
}

// Picture is one image in a Media block. Width and Height are known for
// uploaded pictures and zero for pictures from elsewhere.
type Picture struct {
	Src, Alt, Caption string
	Width, Height     int
}

// Block is a run of prose HTML, or one Media, Code or Chart block; a post
// body is a list of them, in order.
type Block struct {
	HTML  string
	Media *Media
	Code  *Code
	Chart *Chart
}

// DisplayWidth is the width of the smaller copy of an uploaded picture,
// used in the text column; the full size is kept for the viewer.
const DisplayWidth = 1200

// DisplayName is the smaller copy's name: abc….webp becomes abc…-1200.webp.
// Pictures uploaded before copies were made have none; the server serves
// the full size for that name instead.
func DisplayName(name string) string {
	return strings.TrimSuffix(name, ".webp") + "-" + strconv.Itoa(DisplayWidth) + ".webp"
}

// mediaNode replaces a paragraph of pictures, a video, or a fenced code or
// chart block in the tree.
type mediaNode struct {
	ast.BaseBlock
	index int
	block *Block
}

var kindMediaNode = ast.NewNodeKind("Media")

func (n *mediaNode) Kind() ast.NodeKind { return kindMediaNode }

func (n *mediaNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// mediaParagraph reports what a top-level paragraph holds if it is only
// pictures, with an optional {.banner} or {.gallery} after them.
func mediaParagraph(p *ast.Paragraph, src []byte, sizes map[string][2]int) *Media {
	var pics []Picture
	var tail strings.Builder // text after the last picture: blank, or a marker
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		switch v := c.(type) {
		case *ast.Image:
			if strings.TrimSpace(tail.String()) != "" {
				return nil // words between pictures: an ordinary paragraph
			}
			tail.Reset()
			pic := Picture{Src: string(v.Destination), Alt: strings.TrimSpace(altText(v, src)), Caption: strings.TrimSpace(string(v.Title))}
			if name, ok := strings.CutPrefix(pic.Src, ImagePrefix); ok {
				if wh, ok := sizes[name]; ok {
					pic.Width, pic.Height = wh[0], wh[1]
				}
			}
			pics = append(pics, pic)
		case *ast.Text:
			if len(pics) == 0 {
				return nil
			}
			tail.Write(v.Segment.Value(src))
		default:
			return nil
		}
	}
	if len(pics) == 0 {
		return nil
	}
	for _, p := range pics {
		if v, ok := ParseVideo(p.Src); ok {
			if len(pics) > 1 || strings.TrimSpace(tail.String()) != "" {
				return nil // videos stand alone
			}
			v.Alt, v.Caption = p.Alt, p.Caption
			return &Media{Kind: VideoKd, Video: &v}
		}
	}
	kind := Figure
	switch strings.TrimSpace(tail.String()) {
	case "":
	case "{.banner}":
		kind = Banner
	case "{.gallery}":
		kind = Gallery
	default:
		return nil
	}
	if len(pics) > 1 {
		kind = Gallery
	} else if kind == Gallery {
		kind = Figure
	}
	return &Media{Kind: kind, Pictures: pics}
}

// altText is an image's description with typographer entities decoded.
func altText(img *ast.Image, src []byte) string {
	var b strings.Builder
	for c := img.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(plainText(c, src))
	}
	return b.String()
}

// mediaRenderer writes each block between markers that the splitter finds
// again, with plain <figure> HTML inside for the feed. Post text can't
// produce the markers: raw HTML in Markdown is escaped or dropped.
type mediaRenderer struct{}

func (mediaRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMediaNode, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		m := n.(*mediaNode)
		_, _ = w.WriteString("<!--ec-media:" + strconv.Itoa(m.index) + "-->")
		writeFallback(w, m.block)
		_, _ = w.WriteString("<!--/ec-media-->\n")
		return ast.WalkSkipChildren, nil
	})
}

var mediaMarker = regexp.MustCompile(`(?s)<!--ec-media:(\d+)-->.*?<!--/ec-media-->\n?`)

// markerTag is one of a block's two markers.
var markerTag = regexp.MustCompile(`<!--/?ec-media(?::\d+)?-->`)

// writeFallback is a block as plain HTML, for the feed: pictures as
// figures, a video as a link to it, code as <pre>, a chart as its title
// and data table.
func writeFallback(w util.BufWriter, b *Block) {
	switch {
	case b.Code != nil:
		cls := ""
		if b.Code.Lang != "" {
			cls = ` class="language-` + htmlEscape(b.Code.Lang) + `"`
		}
		_, _ = w.WriteString("<pre><code" + cls + ">" + htmlEscape(b.Code.Text) + "</code></pre>\n")
	case b.Chart != nil:
		writeChartTable(w, b.Chart)
	case b.Media != nil && b.Media.Video != nil:
		v := b.Media.Video
		label := v.Alt
		if label == "" {
			label = "Watch the video"
		}
		if v.Provider == "" {
			_, _ = w.WriteString(`<figure><video controls preload="metadata" src="` + htmlEscape(v.Src) + `"></video>`)
		} else {
			_, _ = w.WriteString(`<figure><p><a href="` + htmlEscape(v.Src) + `">` + htmlEscape(label) + `</a></p>`)
		}
		if v.Caption != "" {
			_, _ = w.WriteString("<figcaption>" + htmlEscape(v.Caption) + "</figcaption>")
		}
		_, _ = w.WriteString("</figure>\n")
	case b.Media != nil:
		for _, p := range b.Media.Pictures {
			_, _ = w.WriteString(`<figure><img src="` + htmlEscape(p.Src) + `" alt="` + htmlEscape(p.Alt) + `"`)
			if p.Width > 0 {
				_, _ = w.WriteString(` width="` + strconv.Itoa(p.Width) + `" height="` + strconv.Itoa(p.Height) + `"`)
			}
			_, _ = w.WriteString(` loading="lazy" decoding="async" />`)
			if p.Caption != "" {
				_, _ = w.WriteString("<figcaption>" + htmlEscape(p.Caption) + "</figcaption>")
			}
			_, _ = w.WriteString("</figure>\n")
		}
	}
}

func writeChartTable(w util.BufWriter, c *Chart) {
	if c.Error != "" {
		_, _ = w.WriteString("<pre><code>" + htmlEscape(c.Source) + "</code></pre>\n")
		return
	}
	_, _ = w.WriteString("<table>")
	if c.Title != "" {
		_, _ = w.WriteString("<caption>" + htmlEscape(c.Title) + "</caption>")
	}
	_, _ = w.WriteString("<thead><tr><th></th>")
	for _, s := range c.Series {
		_, _ = w.WriteString("<th>" + htmlEscape(s.Name) + "</th>")
	}
	_, _ = w.WriteString("</tr></thead><tbody>")
	for i, l := range c.Labels {
		_, _ = w.WriteString("<tr><th>" + htmlEscape(l) + "</th>")
		for _, s := range c.Series {
			v := ""
			if !math.IsNaN(s.Values[i]) {
				v = strconv.FormatFloat(s.Values[i], 'f', -1, 64) + c.Unit
			}
			_, _ = w.WriteString("<td>" + htmlEscape(v) + "</td>")
		}
		_, _ = w.WriteString("</tr>")
	}
	_, _ = w.WriteString("</tbody></table>\n")
}

// split cuts rendered HTML into prose and the blocks between it.
func split(html string, blocks []*Block) []Block {
	var out []Block
	prose := func(s string) {
		if strings.TrimSpace(s) != "" {
			out = append(out, Block{HTML: s})
		}
	}
	at := 0
	for _, m := range mediaMarker.FindAllStringSubmatchIndex(html, -1) {
		prose(html[at:m[0]])
		if i, err := strconv.Atoi(html[m[2]:m[3]]); err == nil && i < len(blocks) {
			out = append(out, *blocks[i])
		}
		at = m[1]
	}
	prose(html[at:])
	return out
}
