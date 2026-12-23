package ui

import (
	"context"
	"encoding/base64"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// What can be done with the pieces of a rendered reply: code can be changed
// and run, a table sorted or saved, a draft edited where it stands. The
// buttons are plain HTML from chat/render.go, named by data-do.

const blockSelector = "[data-do]"

func (c *chatState) blockDo(e h.Event) {
	b := e.MatchedEl()
	if b == nil {
		return
	}
	box := b.Closest(`figure, [data-md="grid"]`)
	if box == nil {
		return
	}
	turn := ""
	if row := b.Closest("[data-row]"); row != nil {
		turn = row.Data("row")
	}
	src := func() string { return strings.TrimRight(elText(box, "code"), "\n") }
	copyIt := func(s string) {
		ds.Copy(s, func(ok bool) {
			if ok {
				flash(b, "Copied")
			} else {
				flash(b, "Couldn't copy")
			}
		})
	}
	switch b.Data("do") {
	case "code-copy":
		copyIt(src())
	case "code-open":
		c.bench(benchIn{Lang: box.Data("lang"), Text: src(), Turn: turn})
	case "draft-edit":
		c.editDraft(src(), turn)
	case "draw-fix":
		c.ask("The diagram in your last message has a mistake: "+box.Data("failed")+". Fix it.", src())
	case "table-copy":
		copyIt(tsv(tableCells(box)))
	case "table-csv":
		saveText("table.csv", "text/csv", csvOf(tableCells(box)))
	case "table-wide":
		c.wideTable(tableCells(box))
	}
}

// ask sends a message about a passage, after everything said so far.
func (c *chatState) ask(text, quote string) {
	parent := ""
	if l := c.turns.Peek(); len(l) > 0 {
		parent = l[len(l)-1].ID
	}
	c.send(ChatSendIn{Parent: parent, Text: text, Quote: cutRunes(quote, 4000), Queue: c.live.Peek()}, nil)
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- Code --------------------------------------------------------------------------------

type benchIn struct {
	Title, Lang, Text string
	Turn              string // the reply it is in
	Doc               string // or the canvas
}

// runKind is how a program in lang can run here: "" when it can't.
func runKind(lang string) (kind, sub string) {
	switch strings.ToLower(lang) {
	case "html", "svg":
		return strings.ToLower(lang), ""
	case "jsx", "tsx", "react":
		return "react", lang
	case "js", "javascript", "mjs", "node":
		return "js", ""
	case "ts", "typescript":
		return "ts", ""
	case "mermaid", "vega-lite":
		return "diagram", strings.ToLower(lang)
	}
	return "", ""
}

// canvasFor is the kind of canvas that holds code in lang.
func canvasFor(lang string) (kind, sub string) {
	switch k, s := runKind(lang); {
	case k != "" && k != "js" && k != "ts":
		return k, s
	case lang == "md" || lang == "markdown":
		return "markdown", ""
	case lang == "csv":
		return "sheet", ""
	}
	return "code", strings.ToLower(lang)
}

// bench is a dialog to read, change, run and keep a piece of code.
func (c *chatState) bench(in benchIn) {
	kind, sub := runKind(in.Lang)
	title := in.Title
	if title == "" {
		title = "Code"
	}
	c.popWide.show(title, func(ctx context.Context) h.Node {
		text, page := rx.New(in.Text), rx.New("")
		c.benchErr.Set("")
		run := func() {
			c.benchErr.Set("")
			do(c, ChatPreview, ChatNewDocIn{Kind: kind, Lang: sub, Content: text.Peek()}, page.Set)
		}
		if kind != "" && kind != "js" && kind != "ts" {
			run()
		}
		changed := func(t *rx.Track) bool { return text.Get(t) == in.Text }
		save := func() {
			if in.Doc != "" {
				do(c, ChatSaveDoc, ChatSaveDocIn{ID: in.Doc, Content: text.Peek(), N: 1, Base: in.Text}, func(int) {
					c.popWide.open.Set(false)
					c.retitled("", "") // loads the canvas again
				})
				return
			}
			c.rewrite(in.Turn, in.Text, text.Peek(), func() { c.popWide.open.Set(false) })
		}
		small := kit.Common{Size: kit.SizeSm}
		return h.Div(chatForm.Sheet(),
			h.Div(chatBench.Sheet(), h.BindAttr("data-ran", func(t *rx.Track) string {
				if page.Get(t) != "" {
					return "yes"
				}
				return ""
			}),
				h.Div(chatBenchCode.Sheet(), h.Attr("data-ec", "bench-code"), codeEditor(ctx, "code", "Code", in.Lang, text, save)),
				h.Div(chatOut.Sheet(), h.Key(page.Get, func(ctx context.Context, at string) h.Node {
					if at == "" {
						return h.Div(chatOut.Sheet())
					}
					return h.Div(chatFrameBox.Sheet(), chatBenchPage.Sheet(), h.RawHTML(sanitize.TrustedHTML(`<iframe data-bench title="The program, running" src="`+at+`" `+sandboxAttr+`></iframe>`)))
				}))),
			h.P(chatWrong.Sheet(), h.Attr("role", "status"), h.Text(c.benchErr.Get)),
			h.Div(chatActs.Sheet(),
				h.WhenItem(kind != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Run"), OnClick: run, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}})),
				h.WhenItem(kind != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Stop"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return page.Get(t) == "" }}, OnClick: func() { page.Set("") }})),
				copyButton(ctx, text.Peek),
				c.small(ctx, "Download", func() { saveText("code"+langExt(in.Lang), "text/plain", text.Peek()) }),
				h.WhenItem(in.Doc == "", c.small(ctx, "Open on a canvas", func() {
					k, s := canvasFor(in.Lang)
					c.popWide.open.Set(false)
					c.newDoc(ChatNewDocIn{Title: firstWords(text.Peek(), k), Kind: k, Lang: s, Content: text.Peek()})
				})),
				h.WhenItem(in.Turn != "" || in.Doc != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(map[bool]string{true: "Save as a new version", false: "Save in the reply"}[in.Doc != ""]), Variant: kit.Secondary, OnClick: save,
					Common: kit.Common{Size: kit.SizeSm, Disabled: changed}})),
				h.WhenItem(kind == "" && in.Turn != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Ask about it"), Variant: kit.Ghost, Common: small, OnClick: func() {
					c.popWide.open.Set(false)
					c.addQuote(text.Peek())
					c.box.Focus()
				}}))),
		)
	})
}

var pageTag = regexp.MustCompile(`(?is)<(style|script)\b.*?</(style|script)>|<[^>]*>`)

// firstWords makes a title from the first line of a text.
func firstWords(s, kind string) string {
	if kind == "html" || kind == "svg" {
		s = pageTag.ReplaceAllString(s, "\n")
	}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.Trim(l, "#/*<>!-=;{}() \t"); len(l) > 3 {
			return cutText(l, 48)
		}
	}
	return docKind(kind)
}

func langExt(lang string) string {
	if e := map[string]string{"go": "go", "javascript": "js", "js": "js", "typescript": "ts", "ts": "ts", "tsx": "tsx", "jsx": "jsx", "react": "tsx", "python": "py", "py": "py", "rust": "rs", "bash": "sh", "sh": "sh", "shell": "sh",
		"sql": "sql", "css": "css", "json": "json", "yaml": "yaml", "yml": "yaml", "html": "html", "svg": "svg", "mermaid": "mmd", "vega-lite": "json", "java": "java", "c": "c", "cpp": "cpp", "c++": "cpp",
		"csharp": "cs", "cs": "cs", "php": "php", "ruby": "rb", "rb": "rb", "swift": "swift", "kotlin": "kt", "markdown": "md", "md": "md", "csv": "csv", "toml": "toml", "xml": "xml"}[strings.ToLower(lang)]; e != "" {
		return "." + e
	}
	return ".txt"
}

// newDoc makes a canvas and opens it.
func (c *chatState) newDoc(in ChatNewDocIn) {
	in.Conv = c.conv
	do(c, ChatNewDoc, in, func(id string) {
		c.reloadShelf()
		c.openCanvas(id, 0)
	})
}

// openFile makes a canvas of a file, and opens it.
func (c *chatState) openFile(id string) {
	do(c, ChatNewDoc, ChatNewDocIn{Conv: c.conv, File: id}, func(id string) {
		c.reloadShelf()
		c.nav("view", "", "a", id, "v", "")
	})
}

const openKinds = ".xlsx,.xlsm,.xls,.ods,.odp,.doc,.eml,.msg,.ipynb,.csv,.tsv,.docx,.pptx,.md,.txt,.html,.svg,.jsx,.tsx,.pdf,.odt,.rtf,.epub,.mmd,.go,.js,.ts,.py,.rs,.sh,.sql,.css,.json,.yaml,.yml,.toml,.xml,.c,.h,.cpp,.cs,.java,.kt,.swift,.rb,.php,.lua,.stl,.3mf,.obj"

// canOpen reports whether a file can become a canvas.
func canOpen(name string) bool {
	i := strings.LastIndexByte(name, '.')
	return i >= 0 && slices.Contains(strings.Split(openKinds, ","), strings.ToLower(name[i:]))
}

// newDocs are the empty canvases there are: a name, its kind, and what is in
// it at first.
var newDocs = [][3]string{{"Document", "markdown", ""}, {"Spreadsheet", "sheet", ""}, {"Slides", "slides", "@@ layout title\n# NAME\n\nSubtitle\n"}, {"Whiteboard", "board", ""}, {"Web page", "html", "<!doctype html>\n<meta charset=\"utf-8\">\n<title>NAME</title>\n<style>\n  body { font: 18px/1.6 system-ui, sans-serif; max-width: 44rem; margin: 3rem auto; padding: 0 1rem }\n</style>\n<h1>NAME</h1>\n<p>Write here.</p>\n"}}

// newDocMenu makes an empty canvas, or one of a file.
func (c *chatState) newDocMenu(ctx context.Context) h.Node {
	var items []widgets.MenuEntry
	for _, d := range newDocs {
		items = append(items, widgets.MenuEntry{Label: kit.Lit(d[0]), OnSelect: func() {
			c.askFor("New "+strings.ToLower(d[0]), "Title", "", "Make it", func(s string) {
				text := d[2]
				if text != "" {
					text = strings.ReplaceAll(text, "NAME", strings.NewReplacer("<", "&lt;", "\n", " ").Replace(s))
				}
				do(c, ChatNewDoc, ChatNewDocIn{Title: s, Kind: d[1], Content: text}, func(id string) {
					c.reloadShelf()
					if d[1] == "markdown" {
						c.editNext = id
					}
					c.nav("view", "", "a", id, "v", "")
				})
			})
		}})
	}
	return h.Span(chatActs.Sheet(), chatLeft.Sheet(), widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("New"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: items}),
		h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", openKinds), device.BindFiles(func(fs []device.File) {
			c.attach(fs, nil, func(f ChatFile) { c.openFile(f.ID) })
		})), h.T("Open a file")))
}

// rewrite changes a passage of a reply for good.
func (c *chatState) rewrite(turn, old, now string, then func()) {
	do(c, ChatRewrite, ChatRewriteIn{ID: turn, Old: old, New: now}, func(struct{}) {
		c.reloadTurn(turn)
		c.say("Saved in the reply.")
		if then != nil {
			then()
		}
	})
}

// reloadTurn draws a message again after it was changed.
func (c *chatState) reloadTurn(id string) {
	conv := c.conv
	app.Go(c.ctx, func(ctx context.Context) {
		got, err := ChatTurns.Call(ctx, ChatTurnsIn{Conv: conv, IDs: []string{id}})
		if err != nil || conv != c.conv {
			return
		}
		c.turns.Update(func(l []ChatTurn) []ChatTurn {
			l = slices.Clone(l)
			for i := range l {
				for _, g := range got {
					if g.ID == l[i].ID && g.Stub == 0 {
						g.Parent, g.N, g.Of, g.Prev, g.Next, g.drawn = l[i].Parent, l[i].N, l[i].Of, l[i].Prev, l[i].Next, l[i].drawn+1
						l[i] = g
					}
				}
			}
			return l
		})
	})
}

// ---- Drafts ------------------------------------------------------------------------------

func (c *chatState) editDraft(src, turn string) {
	c.pop.show("Edit the draft", func(ctx context.Context) h.Node {
		text := rx.New(src)
		return h.Div(chatForm.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Text"), Name: "draft", Multiline: true, Rows: 12, AutoGrow: true, Value: text, Common: kit.Common{Attrs: []h.Item{h.Ref(c.pop.first)}}}),
			h.Div(chatActs.Sheet(),
				h.WhenItem(turn != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save in the reply"), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}, Disabled: func(t *rx.Track) bool { return text.Get(t) == src }},
					OnClick: func() { c.rewrite(turn, src, text.Peek(), func() { c.pop.open.Set(false) }) }})),
				copyButton(ctx, text.Peek),
				c.small(ctx, "Open on a canvas", func() {
					c.pop.open.Set(false)
					c.newDoc(ChatNewDocIn{Title: firstWords(text.Peek(), "markdown"), Kind: "markdown", Content: text.Peek()})
				})))
	})
}

// ---- Tables ------------------------------------------------------------------------------

func tsv(rows [][]string) string {
	var b strings.Builder
	for _, r := range rows {
		for i, v := range r {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(strings.NewReplacer("\t", " ", "\n", " ").Replace(v))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func csvOf(rows [][]string) string {
	var b strings.Builder
	for _, r := range rows {
		for i, v := range r {
			if i > 0 {
				b.WriteByte(',')
			}
			if strings.ContainsAny(v, ",\"\n") {
				v = `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
			}
			b.WriteString(v)
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

// amount reads a number the way people write it in a table.
func amount(s string) (float64, bool) {
	s = strings.NewReplacer(",", "", " ", "", "\u00a0", "", "−", "-").Replace(strings.TrimSpace(s))
	v, err := strconv.ParseFloat(strings.Trim(s, "$€£¥%+~"), 64)
	return v, err == nil
}

type tableRow struct {
	N     int
	Cells []string
}

func (r tableRow) cell(i int) string {
	if i < len(r.Cells) {
		return r.Cells[i]
	}
	return ""
}

// wideTable shows a table over the whole window, to sort and search.
func (c *chatState) wideTable(cells [][]string) {
	if len(cells) < 2 {
		return
	}
	c.popWide.show("Table", func(ctx context.Context) h.Node {
		rows := []tableRow{}
		for i, r := range cells[1:] {
			rows = append(rows, tableRow{i, r})
		}
		var cols []widgets.Column[tableRow]
		for i, name := range cells[0] {
			if name == "" {
				name = "Column " + strconv.Itoa(i+1)
			}
			col := widgets.Column[tableRow]{ID: "c" + strconv.Itoa(i), Title: kit.Lit(name), Value: func(r tableRow) string { return r.cell(i) }, Sortable: true, RowHeader: i == 0}
			nums, words := 0, 0
			for _, r := range rows {
				if _, ok := amount(r.cell(i)); ok {
					nums++
				} else if r.cell(i) != "" {
					words++
				}
			}
			if nums > words {
				col.Numeric = i > 0
				col.Less = func(a, b tableRow) int {
					x, ok1 := amount(a.cell(i))
					y, ok2 := amount(b.cell(i))
					switch {
					case ok1 != ok2: // what isn't a number goes last
						if ok1 {
							return -1
						}
						return 1
					case x < y:
						return -1
					case x > y:
						return 1
					}
					return 0
				}
			}
			cols = append(cols, col)
		}
		return h.Div(chatForm.Sheet(),
			widgets.DataTable(ctx, widgets.DataTableOpts[tableRow]{Title: kit.Lit("The table from the reply"), Columns: cols, Rows: rx.NewEqual(rows, never), Key: func(r tableRow) string { return strconv.Itoa(r.N) }, Searchable: true, Sticky: true, NoStack: true}),
			h.Div(chatActs.Sheet(), copyButton(ctx, func() string { return tsv(cells) }), c.small(ctx, "Download CSV", func() { saveText("table.csv", "text/csv", csvOf(cells)) }),
				c.small(ctx, "Open on a canvas", func() {
					c.popWide.open.Set(false)
					c.newDoc(ChatNewDocIn{Title: "Table: " + cutText(strings.Join(cells[0], ", "), 40), Kind: "sheet", Content: csvOf(cells)})
				})))
	})
}

// ---- Charts and pages in a reply -------------------------------------------------------------

func (c *chatState) chart(ctx context.Context, ch *BlogChart) h.Node {
	if ch.Error != "" || ch.Source == "" {
		return chartBlock(ctx, ch)
	}
	return h.Div(chatTool.Sheet(), chartBlock(ctx, ch), h.Div(chatActs.Sheet(), c.small(ctx, "Save as a picture", func() {
		savePicture("/chat/chart.svg?s="+base64.RawURLEncoding.EncodeToString([]byte(ch.Source)), "chart.png", func(ok bool) {
			if !ok {
				c.say("Couldn't make the picture.")
			}
		})
	})))
}

// inlinePage is a page a reply made to be seen in the reply itself.
func (c *chatState) inlinePage(ctx context.Context, d *ChatDocRef) h.Node {
	return h.Figure(chatInline.Sheet(), h.Attr("data-ec", "inline"),
		h.RawHTML(sanitize.TrustedHTML(canvasFrame(d.ID, d.Title, d.N, true))),
		c.pageProblem(d.ID, d.Title, func() bool {
			return !slices.ContainsFunc(c.docs.Peek(), func(o ChatDocRef) bool { return o.ID == d.ID && o.N > d.N })
		}),
		h.Figcaption(chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.T(d.Title)), c.small(ctx, "Open beside the chat", func() { c.openCanvas(d.ID, d.N) }), c.small(ctx, "Full screen", func() { fullScreen(d.ID) })))
}

// inlineView is a connector's own page about what its tool did.
func (c *chatState) inlineView(ctx context.Context, id, title string) h.Node {
	return h.Figure(chatInline.Sheet(), h.Attr("data-ec", "inline"),
		h.RawHTML(sanitize.TrustedHTML(viewFrame(id, title))),
		h.Figcaption(chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.T(title)), c.small(ctx, "Full screen", func() { fullScreen(viewPrefix + id) })))
}

// ---- Citations --------------------------------------------------------------------------

// citeCard is what a citation rests on, beside its link; or for other links,
// what they lead to, which is looked up.
type citeCard struct {
	Title, Text, Date, Site string
	Link, File              string
	X, Y                    float64
	Above                   bool
}

func (c *chatState) citation() h.Node {
	return h.Div(chatOut.Sheet(), h.Key(c.cite.Get, func(_ context.Context, v citeCard) h.Node {
		if v.Title == "" {
			return h.Div(chatOut.Sheet())
		}
		from := v.Site
		if v.Date != "" {
			from += ", " + v.Date
		}
		if v.Link == "" && v.Text != "" {
			v.Text = "“" + v.Text + "”"
		}
		return h.Aside(chatOut.Sheet(), h.Attr("aria-label", "Source"), h.Div(chatCite.Sheet(), h.ID("cite-card"), h.Attr("role", "tooltip"), h.Attr("data-above", strconv.FormatBool(v.Above)),
			css.BindPx("--ec-x", func(*rx.Track) float64 { return v.X }), css.BindPx("--ec-y", func(*rx.Track) float64 { return v.Y }),
			h.Strong(h.T(v.Title)), h.Span(meta.Sheet(), h.T(from)), h.WhenItem(v.Text != "", h.P(chatCiteText.Sheet(), h.T(v.Text)))))
	}))
}

// lookUp fills in the card of a link once the page behind it is known.
func (c *chatState) lookUp(link string) {
	app.Go(c.ctx, func(ctx context.Context) {
		v, err := ChatLink.Call(ctx, link)
		if now := c.cite.Peek(); err == nil && now.Link == link {
			now.Title, now.Text = v.Title, v.Text
			if now.Title == "" {
				now.Title = v.Site
			}
			c.cite.Set(now)
		}
	})
}

// lookIn fills in the card of a file's citation with what it rests on.
func (c *chatState) lookIn(id string, page int, said string) {
	app.Go(c.ctx, func(ctx context.Context) {
		v, err := ChatCited.Call(ctx, ChatPlaceIn{File: id, Page: page, Said: said})
		if now := c.cite.Peek(); err == nil && now.File == id && now.Text == "" && v.Text != "" {
			now.Text = v.Text
			if page == 0 && v.Page > 0 {
				now.Site = "Page " + strconv.Itoa(v.Page)
			}
			c.cite.Set(now)
		}
	})
}

// chatFileAt reads the address of a file, and the page it names.
func chatFileAt(address string) (id string, page int) {
	id, ok := strings.CutPrefix(address, "/chat/file/")
	if !ok {
		return "", 0
	}
	id, at, _ := strings.Cut(id, "#page=")
	page, _ = strconv.Atoi(at)
	return id, page
}

// openPlace opens a cited file at the place that a reply rests on.
func (c *chatState) openPlace(e h.Event) {
	link := e.MatchedEl()
	if !plainClick(e) || link == nil {
		return
	}
	href := link.Data("at")
	id, page := chatFileAt(href)
	if id == "" {
		return
	}
	e.PreventDefault()
	c.cite.Set(citeCard{})
	f, said := ChatFile{ID: id, Name: link.Data("file")}, saidAt(link)
	app.Go(c.ctx, func(ctx context.Context) {
		v, _ := ChatCited.Call(ctx, ChatPlaceIn{File: id, Page: page, Said: said})
		c.peekAt(f, max(page, v.Page), v.Text)
	})
}

// ---- Looking into a file --------------------------------------------------------------------

func (c *chatState) peek(f ChatFile) { c.peekAt(f, 0, "") }

// peekAt opens a file at a page, or where it says text.
func (c *chatState) peekAt(f ChatFile, page int, text string) {
	c.popWide.show(f.Name, func(ctx context.Context) h.Node {
		got, why := rx.NewEqual(ChatPeeked{Pages: -1}, never), ""
		app.Go(ctx, func(ctx context.Context) {
			v, err := ChatPeek.Call(ctx, f.ID)
			if err != nil {
				why = messageOf(err)
			}
			got.Set(v)
		})
		return h.Div(chatForm.Sheet(),
			h.Div(chatActs.Sheet(), c.small(ctx, "Download", func() { download(fileURL(f)) }), c.small(ctx, "Use in a message", func() {
				c.popWide.open.Set(false)
				if !slices.ContainsFunc(c.files.Peek(), func(o ChatFile) bool { return o.ID == f.ID }) {
					c.addFile(f)
				}
				c.box.Focus()
			}), h.WhenItem(canOpen(f.Name), c.small(ctx, "Open as a canvas", func() {
				c.popWide.open.Set(false)
				c.openFile(f.ID)
			}))),
			h.WhenItem(text != "", h.Blockquote(chatCited.Sheet(), h.T(text))),
			h.Div(h.Key(func(t *rx.Track) int { return got.Get(t).Pages }, func(ctx context.Context, _ int) h.Node {
				switch v := got.Peek(); {
				case v.Pages < 0:
					return h.P(meta.Sheet(), h.T("Opening…"))
				case v.Pages > 0:
					box := &h.ElRef{}
					items := []h.Item{chatPages.Sheet(), h.Ref(box), h.OnMount(func(ctx context.Context, _ *h.ElRef) { showPlace(ctx, box, page, "") })}
					for i := range min(v.Pages, 200) {
						n := strconv.Itoa(i + 1)
						items = append(items, h.Li(h.Attr("data-page", n), h.Img(chatLeaf.Sheet(), h.Src("/chat/page/"+f.ID+"/"+n), h.Alt("Page "+n), h.Attr("loading", "lazy"), h.Attr("width", "935"), h.Attr("height", "1210"))))
					}
					return h.Ol(items...)
				case len(v.Blocks) == 0:
					if why == "" {
						why = "There is no text in this file. You can still download it."
					}
					return h.P(meta.Sheet(), h.T(why))
				}
				box := &h.ElRef{}
				items := []h.Item{proseBox.Sheet(), h.Attr("data-ec", "md"), h.Ref(box), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
					if text != "" {
						showPlace(ctx, box, 0, text)
					}
				})}
				for _, b := range got.Peek().Blocks {
					items = append(items, proseBlock(ctx, b))
				}
				return h.Div(items...)
			})))
	})
}

// ---- Frames ---------------------------------------------------------------------------------

// frameSaid takes what the page in a frame of ours has to say. id is the
// canvas it is of, if any.
func (c *chatState) frameSaid(id, what, text string) {
	switch {
	case what == "pointed":
		c.pointing.Set("")
		if text != "" {
			c.docPick.Set(cutRunes(text, 4000))
		}
	case what == "bench":
		c.benchErr.Set(text)
	case what == "error":
		if text != "" && c.docErr.Peek().ID != id {
			c.docErr.Set(pageErr{id, text})
		}
	case what == "submit" && strings.TrimSpace(text) != "": // the owner pressed a button in an app
		c.askNext(cutRunes(text, 20_000))
	case what == "send" && strings.TrimSpace(text) != "":
		c.draft.Set(cutRunes(text, 20_000))
		c.say("The page wrote this message. Send it if you agree.")
		rx.After(c.ctx, 50*time.Millisecond, c.box.Focus)
	}
}

// pageErr is the first thing that went wrong in a canvas's page.
type pageErr struct{ ID, Text string }
