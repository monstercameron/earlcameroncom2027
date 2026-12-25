//go:build !js || !wasm

package chat

// Rendering: a reply's Markdown becomes HTML blocks on the server, so the
// client stays small. The model's text is untrusted: raw HTML is shown as
// text, unsafe link targets are dropped, and pictures load only from this
// site; a picture address elsewhere could carry private text out in its query.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/wyatt915/treeblood"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// FilePrefix is where chat pictures are served, to the signed-in owner only.
const FilePrefix = "/chat/file/"

// PicOpen starts the link around a picture in rendered Markdown.
const PicOpen = `<a data-md="pic"`

func inLink(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == ast.KindLink {
			return true
		}
	}
	return false
}

// Source is a page a [n] marker points at.
type Source struct {
	N       int    `json:"n"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Snippet string `json:"snippet,omitempty"`
	Quote   string `json:"quote,omitempty"` // the passage a reply relies on
	Date    string `json:"date,omitempty"`
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(
		parser.WithInlineParsers(util.Prioritized(mathInline{}, 90), util.Prioritized(citeInline{}, 95)),
		parser.WithBlockParsers(util.Prioritized(mathBlock{}, 90)),
	),
	goldmark.WithRendererOptions(html.WithXHTML(), html.WithHardWraps(), renderer.WithNodeRenderers(util.Prioritized(nodes{}, 100))),
)

var sourcesKey, filesKey = parser.NewContextKey(), parser.NewContextKey()

// Blocks renders Markdown to one HTML string per top-level block, so a
// growing reply can replace only the blocks that changed.
func Blocks(src string, sources []Source) []string { return blocksAt(src, sources, -1) }

// EditableBlocks also marks the pieces that can be changed in place, with
// data-at="from-to", counted from at, and their Markdown in data-src.
func EditableBlocks(src string, sources []Source, at int) []string {
	return blocksAt(src, sources, at)
}

func blocksAt(src string, sources []Source, at int) []string {
	b := []byte(src)
	ctx := parser.NewContext()
	by, files := map[int]Source{}, map[string]Source{}
	for _, s := range sources {
		if s.N == 0 && strings.HasPrefix(s.URL, FilePrefix) {
			files[fileKey(s.Title)] = s
			continue
		}
		by[s.N] = s
	}
	ctx.Set(sourcesKey, by)
	ctx.Set(filesKey, files)
	doc := md.Parser().Parse(text.NewReader(b), parser.WithContext(ctx))
	if at >= 0 {
		editable(doc, b, at)
	}
	out := make([]string, 0, doc.ChildCount())
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		var buf bytes.Buffer
		if err := md.Renderer().Render(&buf, b, n); err != nil {
			return []string{"<p>" + stdhtml.EscapeString(src) + "</p>"}
		}
		if s := strings.TrimSpace(buf.String()); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// HTML is every block joined, for shared pages and exports.
func HTML(src string, sources []Source) string { return strings.Join(Blocks(src, sources), "\n") }

// ---- Math -------------------------------------------------------------------

type mathNode struct {
	ast.BaseInline
	tex     string
	display bool
}

var kindMath = ast.NewNodeKind("Math")

func (*mathNode) Kind() ast.NodeKind       { return kindMath }
func (n *mathNode) Dump(src []byte, l int) { ast.DumpHelper(n, src, l, nil, nil) }

type mathInline struct{}

func (mathInline) Trigger() []byte { return []byte{'$', '\\'} }

// Parse reads $x$, $$x$$, \(x\) and \[x\] on one line. A dollar sign opens
// math only next to a non-space and closes it only when no digit follows,
// so "$5 to $10" stays money.
func (mathInline) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	open, closing, display := "", "", false
	switch {
	case bytes.HasPrefix(line, []byte("$$")):
		open, closing, display = "$$", "$$", true
	case bytes.HasPrefix(line, []byte("$")):
		open, closing = "$", "$"
	case bytes.HasPrefix(line, []byte(`\(`)):
		open, closing = `\(`, `\)`
	case bytes.HasPrefix(line, []byte(`\[`)):
		open, closing, display = `\[`, `\]`, true
	default:
		return nil
	}
	rest := string(line[len(open):])
	from := 0
	for {
		i := strings.Index(rest[from:], closing)
		if i <= 0 && from == 0 || i < 0 {
			return nil
		}
		i += from
		body := rest[:i]
		if open == "$" {
			after := byte(0)
			if i+1 < len(rest) {
				after = rest[i+1]
			}
			if body[0] == ' ' || body[0] == '\t' {
				return nil
			}
			if last := body[len(body)-1]; last == ' ' || last == '\\' || after >= '0' && after <= '9' {
				from = i + 1
				continue
			}
		}
		block.Advance(len(open) + i + len(closing))
		return &mathNode{tex: strings.TrimSpace(body), display: display}
	}
}

type mathBlockNode struct {
	ast.BaseBlock
	closing string
	done    bool
}

var kindMathBlock = ast.NewNodeKind("MathBlock")

func (*mathBlockNode) Kind() ast.NodeKind       { return kindMathBlock }
func (*mathBlockNode) IsRaw() bool              { return true }
func (n *mathBlockNode) Dump(src []byte, l int) { ast.DumpHelper(n, src, l, nil, nil) }

type mathBlock struct{}

func (mathBlock) Trigger() []byte { return []byte{'$', '\\'} }

func (mathBlock) Open(_ ast.Node, r text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	t := bytes.TrimSpace(line)
	closing := ""
	switch {
	case bytes.HasPrefix(t, []byte("$$")):
		closing = "$$"
	case bytes.HasPrefix(t, []byte(`\[`)):
		closing = `\]`
	default:
		return nil, parser.NoChildren
	}
	n := &mathBlockNode{closing: closing}
	start := bytes.Index(line, t[:2]) + 2
	rest := line[start:]
	if i := bytes.Index(rest, []byte(closing)); i >= 0 {
		if len(bytes.TrimSpace(rest[i+2:])) > 0 {
			return nil, parser.NoChildren // text follows: it is inline
		}
		n.Lines().Append(text.NewSegment(seg.Start+start, seg.Start+start+i))
		n.done = true
	} else if len(bytes.TrimSpace(rest)) > 0 {
		n.Lines().Append(text.NewSegment(seg.Start+start, seg.Stop))
	}
	r.Advance(seg.Len() - 1)
	return n, parser.NoChildren
}

func (mathBlock) Continue(node ast.Node, r text.Reader, _ parser.Context) parser.State {
	n := node.(*mathBlockNode)
	if n.done {
		return parser.Close
	}
	line, seg := r.PeekLine()
	if i := bytes.Index(line, []byte(n.closing)); i >= 0 {
		if i > 0 {
			n.Lines().Append(text.NewSegment(seg.Start, seg.Start+i))
		}
		r.Advance(seg.Len() - 1)
		n.done = true
		return parser.Close
	}
	n.Lines().Append(seg)
	r.Advance(seg.Len() - 1)
	return parser.Continue | parser.NoChildren
}

func (mathBlock) Close(ast.Node, text.Reader, parser.Context) {}
func (mathBlock) CanInterruptParagraph() bool                 { return true }
func (mathBlock) CanAcceptIndentedLine() bool                 { return false }

// mathML converts TeX. The converter writes attributes in any order, so its
// answers are kept: a block that didn't change must look the same, or the
// page draws it again.
func mathML(tex string, display bool) string {
	key := fmt.Sprint(display, tex)
	mathSeen.Lock()
	defer mathSeen.Unlock()
	if s, ok := mathSeen.m[key]; ok {
		return s
	}
	if mathSeen.m == nil || len(mathSeen.m) > 2000 {
		mathSeen.m = map[string]string{}
	}
	s := toMathML(tex, display)
	mathSeen.m[key] = s
	return s
}

var mathSeen struct {
	sync.Mutex
	m map[string]string
}

// toMathML shows anything the converter can't read as it is written.
func toMathML(tex string, display bool) (out string) {
	raw := `<code data-md="tex">` + stdhtml.EscapeString(tex) + `</code>`
	defer func() {
		if recover() != nil {
			out = raw
		}
	}()
	f := treeblood.InlineStyle
	if display {
		f = treeblood.DisplayStyle
	}
	s, err := f(tex, nil)
	if err != nil || !strings.Contains(s, "<math") || strings.Contains(s, "<merror") {
		return raw
	}
	return inlineStyle.ReplaceAllString(s, "") // the site's CSP refuses style attributes
}

var inlineStyle = regexp.MustCompile(` style="[^"]*"`)

// ---- Citations ----------------------------------------------------------------

type citeNode struct {
	ast.BaseInline
	src   Source
	files []fileCite // instead of src
	mark  string     // what names them
}

var kindCite = ast.NewNodeKind("Cite")

func (*citeNode) Kind() ast.NodeKind       { return kindCite }
func (n *citeNode) Dump(src []byte, l int) { ast.DumpHelper(n, src, l, nil, nil) }

type citeInline struct{}

func (citeInline) Trigger() []byte { return []byte{'['} }

// Parse turns [3] into a link to source 3 when there is one.
func (citeInline) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	by, _ := pc.Get(sourcesKey).(map[int]Source)
	files, _ := pc.Get(filesKey).(map[string]Source)
	if len(by) == 0 && len(files) == 0 {
		return nil
	}
	line, _ := block.PeekLine()
	end := bytes.IndexByte(line, ']')
	if end < 2 || end+1 < len(line) && (line[end+1] == '(' || line[end+1] == ':') {
		return nil
	}
	if end > 4 {
		mark := string(line[1:end])
		if l := citedFiles(mark, files); l != nil {
			block.Advance(end + 1)
			return &citeNode{files: l, mark: mark}
		}
		return nil
	}
	n, err := strconv.Atoi(string(line[1:end]))
	s, ok := by[n]
	if err != nil || !ok {
		return nil
	}
	block.Advance(end + 1)
	return &citeNode{src: s}
}

// Site says in a few words where a source is.
func (s Source) Site() string {
	switch h := Host(s.URL); {
	case h == "mail.google.com":
		return "your mail"
	case h == "":
		return s.Title // one of the owner's files
	default:
		return h
	}
}

// Host is a page address's site name, for labels.
func Host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// ---- Nodes drawn our way ---------------------------------------------------------

type nodes struct{}

func (nodes) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(ast.KindTextBlock, func(w util.BufWriter, _ []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		_, marked := n.AttributeString("data-at")
		if in && marked {
			_, _ = w.WriteString(`<span`)
			html.RenderAttributes(w, n, nil)
			_ = w.WriteByte('>')
		}
		if !in && marked {
			_, _ = w.WriteString(`</span>`)
		}
		if !in && n.NextSibling() != nil && n.FirstChild() != nil {
			_ = w.WriteByte('\n')
		}
		return ast.WalkContinue, nil
	})
	r.Register(kindMath, func(w util.BufWriter, _ []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if m := n.(*mathNode); in {
			if m.display {
				_, _ = w.WriteString(`<span data-md="math" data-tex="` + stdhtml.EscapeString(m.tex) + `">` + mathML(m.tex, true) + `</span>`)
			} else {
				_, _ = w.WriteString(`<span data-md="tex" data-tex="` + stdhtml.EscapeString(m.tex) + `">` + mathML(m.tex, false) + `</span>`)
			}
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(kindMathBlock, func(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			tex := strings.TrimSpace(string(n.Lines().Value(src)))
			_, _ = w.WriteString(`<div data-md="math" data-tex="` + stdhtml.EscapeString(tex) + `" tabindex="0" role="group">` + mathML(tex, true) + `</div>`)
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(kindCite, func(w util.BufWriter, _ []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if l := n.(*citeNode).files; in && l != nil {
			for i, s := range l {
				if i > 0 {
					_ = w.WriteByte(' ')
				}
				label, mark := s.label, ""
				if i == 0 { // the others are part of it
					mark = n.(*citeNode).mark
				}
				fmt.Fprintf(w, `<a data-md="cite" href="%s" target="_blank" data-at="%s" data-file="%s" data-mark="%s">%s</a>`, stdhtml.EscapeString(s.URL), stdhtml.EscapeString(s.URL), stdhtml.EscapeString(s.Title), stdhtml.EscapeString(mark), stdhtml.EscapeString(label))
			}
			return ast.WalkSkipChildren, nil
		}
		if s := n.(*citeNode).src; in {
			fmt.Fprintf(w, `<a data-md="cite" href="%s" target="_blank" rel="noopener noreferrer" data-n="%d" data-title="%s" data-text="%s" data-date="%s">%s</a>`,
				stdhtml.EscapeString(SafeURL(s.URL)), s.N, stdhtml.EscapeString(s.Title), stdhtml.EscapeString(cmp.Or(s.Quote, s.Snippet)), stdhtml.EscapeString(s.Date), stdhtml.EscapeString(s.Site()))
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(east.KindTaskCheckBox, func(w util.BufWriter, _ []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			on := ` aria-label="To do"`
			if n.(*east.TaskCheckBox).IsChecked {
				on = ` aria-label="Done" checked=""`
			}
			_, _ = w.WriteString(`<input type="checkbox" disabled=""` + on + ` /> `)
		}
		return ast.WalkContinue, nil
	})
	r.Register(ast.KindFencedCodeBlock, codeBlock)
	r.Register(ast.KindCodeBlock, codeBlock)
	r.Register(ast.KindHTMLBlock, func(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if b := n.(*ast.HTMLBlock); in {
			s := string(b.Lines().Value(src))
			if b.HasClosure() {
				s += string(b.ClosureLine.Value(src))
			}
			_, _ = w.WriteString("<p>" + stdhtml.EscapeString(strings.TrimSpace(s)) + "</p>")
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(ast.KindRawHTML, func(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			s := string(n.(*ast.RawHTML).Segments.Value(src))
			if strings.HasPrefix(strings.ToLower(s), "<br") {
				_, _ = w.WriteString("<br />")
			} else {
				_, _ = w.WriteString(stdhtml.EscapeString(s))
			}
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(ast.KindImage, func(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		v := n.(*ast.Image)
		dst, alt := string(v.Destination), string(v.Text(src)) //nolint:staticcheck // the plain text of an image is its alt
		if strings.HasPrefix(dst, FilePrefix) {
			// A link to the picture, which the chat page opens full screen
			// (ui/chat_pics.go). Links can't nest.
			src, alt := stdhtml.EscapeString(dst), stdhtml.EscapeString(alt)
			img := fmt.Sprintf(`<img src="%s" alt="%s" loading="lazy" decoding="async" />`, src, alt)
			if !inLink(n) {
				img = fmt.Sprintf(PicOpen+` data-src="%s" data-alt="%s" href="%s" target="_blank" rel="noopener noreferrer">%s</a>`, src, alt, src, img)
			}
			_, _ = w.WriteString(img)
		} else {
			if alt == "" {
				alt = "picture"
			}
			fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener noreferrer">%s</a>`, stdhtml.EscapeString(SafeURL(dst)), stdhtml.EscapeString(alt))
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(ast.KindLink, func(w util.BufWriter, _ []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			_, _ = w.WriteString("</a>")
			return ast.WalkContinue, nil
		}
		fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener noreferrer">`, stdhtml.EscapeString(SafeURL(string(n.(*ast.Link).Destination))))
		return ast.WalkContinue, nil
	})
	r.Register(ast.KindAutoLink, func(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
		if v := n.(*ast.AutoLink); in {
			u := string(v.URL(src))
			if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(u, "mailto:") {
				u = "mailto:" + u
			}
			fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener noreferrer">%s</a>`, stdhtml.EscapeString(SafeURL(u)), stdhtml.EscapeString(string(v.Label(src))))
		}
		return ast.WalkSkipChildren, nil
	})
	r.Register(east.KindTable, func(w util.BufWriter, _ []byte, _ ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			_, _ = w.WriteString(`<div data-md="grid"><div data-md="table" tabindex="0" role="group"><table>`)
		} else {
			_, _ = w.WriteString(`</tbody></table></div><p data-tools=""><button type="button" data-do="table-copy">Copy table</button><button type="button" data-do="table-csv">Download CSV</button><button type="button" data-do="table-wide">Full screen</button></p></div>`)
		}
		return ast.WalkContinue, nil
	})
}

// SafeURL keeps web, mail, phone and in-app addresses and drops the rest.
func SafeURL(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return "#"
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "#"
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "#"
		}
		return u.String()
	case "mailto", "tel":
		return u.String()
	case "":
		if strings.HasPrefix(trimmed, "#") || (strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "/\\")) {
			return trimmed
		}
	}
	return "#"
}

func codeBlock(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
	if !in {
		return ast.WalkContinue, nil
	}
	info := ""
	if f, ok := n.(*ast.FencedCodeBlock); ok && f.Info != nil {
		info = string(f.Info.Segment.Value(src))
	}
	code := string(n.Lines().Value(src))
	switch lang, _, _ := strings.Cut(strings.ToLower(info), " "); lang {
	case "mermaid", "vega-lite", "vega":
		if closed(src, n) { // half a diagram can't be drawn
			_, _ = w.WriteString(drawing(lang, code))
			return ast.WalkSkipChildren, nil
		}
	case "email", "draft":
		_, _ = w.WriteString(draft(lang, code))
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(CodeHTML(info, code))
	return ast.WalkSkipChildren, nil
}

// closed says whether a fence has its end: a reply still being written may
// stop in the middle of one.
func closed(src []byte, n ast.Node) bool {
	l := n.Lines()
	if l.Len() == 0 {
		return false
	}
	end := l.At(l.Len() - 1)
	rest := bytes.TrimLeft(src[end.Stop:], " \t\r\n>")
	return bytes.HasPrefix(rest, []byte("```")) || bytes.HasPrefix(rest, []byte("~~~"))
}

// SandboxAttr confines a frame that holds a page the model wrote.
const SandboxAttr = `sandbox="allow-scripts allow-modals allow-forms allow-pointer-lock allow-downloads" allow="fullscreen"`

// drawing is a frame that draws a diagram (ui/frame/draw.js). It gets the
// source as its name, and tells the page around it how tall it is.
func drawing(lang, code string) string {
	name, _ := json.Marshal(map[string]string{"source": code})
	what := "Diagram"
	if lang != "mermaid" {
		what, lang = "Chart", "vega-lite"
	}
	return `<figure data-md="drawing" data-lang="` + lang + `"><iframe data-draw="" src="/canvas/draw/` + lang + `" name="` + stdhtml.EscapeString(string(name)) + `" title="` + what + `" ` + SandboxAttr + `></iframe><p data-tools=""><button type="button" data-do="code-copy">Copy source</button><button type="button" data-do="code-open">Edit</button><button type="button" data-do="draw-fix">Ask Glimmer to fix it</button></p><pre hidden=""><code>` + stdhtml.EscapeString(code) + `</code></pre></figure>`
}

// draft is text for the reader to use elsewhere: an email, a post, a letter.
func draft(lang, text string) string {
	text = strings.TrimSpace(text)
	head, subject, body := "Draft", "", text
	if lang == "email" {
		head = "Email"
		if first, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(strings.ToLower(first), "subject:") {
			subject, body = strings.TrimSpace(first[len("subject:"):]), strings.TrimSpace(rest)
		}
	}
	esc := stdhtml.EscapeString
	out := `<figure data-md="draft" data-lang="` + lang + `"><figcaption><span>` + head + `</span><span data-tools=""><button type="button" data-do="code-copy">Copy</button><button type="button" data-do="draft-edit">Edit</button>`
	if lang == "email" {
		q := url.Values{"body": {body}}
		if subject != "" {
			q.Set("subject", subject)
		}
		out += `<a href="mailto:?` + esc(strings.ReplaceAll(q.Encode(), "+", "%20")) + `">Open in email</a>`
	}
	out += `</span></figcaption>`
	if subject != "" {
		out += `<p><strong>` + esc(subject) + `</strong></p>`
	}
	for _, p := range strings.Split(body, "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out += `<p>` + strings.ReplaceAll(esc(p), "\n", "<br />") + `</p>`
		}
	}
	return out + `<pre hidden=""><code>` + esc(text) + `</code></pre></figure>`
}

// CodeHTML is a highlighted block with its header. The Copy button is wired
// by the client, which copies the code element's text.
func CodeHTML(info, code string) string {
	c := blog.HighlightCode(info, code)
	label := c.Label
	if label == "" {
		label = c.Lang
	}
	if label == "" {
		label = "Text"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<figure data-md="code" data-lang="%s"><figcaption><span>%s</span><span data-tools=""><button type="button" data-do="code-open">Open</button><button type="button" data-do="code-copy">Copy</button></span></figcaption><pre tabindex="0" role="region" aria-label="%s code"><code>`,
		stdhtml.EscapeString(info), stdhtml.EscapeString(label), stdhtml.EscapeString(label))
	for i, line := range c.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, t := range line {
			if t.Class == "" {
				b.WriteString(stdhtml.EscapeString(t.Text))
			} else {
				b.WriteString(`<span data-t="` + t.Class + `">` + stdhtml.EscapeString(t.Text) + `</span>`)
			}
		}
	}
	b.WriteString("</code></pre></figure>")
	return b.String()
}
