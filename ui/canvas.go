package ui

import (
	"context"
	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"html"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// ---- The canvas beside the conversation ----------------------------------------------------------

// canvasURL is a canvas's own address, which never changes. n picks an older
// version, for the owner; 0 is the newest.
func canvasURL(id, what string, n int) string {
	u := "/canvas/" + url.PathEscape(id) + what
	if n > 0 {
		u += "?v=" + strconv.Itoa(n)
	}
	return u
}

// viewPrefix sets the pages that connectors give apart from canvases.
const viewPrefix = "view:"

// frameURL is the page of a canvas, or of a connector, in a tab of its own.
func frameURL(id string) string {
	if v, ok := strings.CutPrefix(id, viewPrefix); ok {
		return "/chat/view/" + url.PathEscape(v)
	}
	return canvasURL(id, "", 0)
}

// openCanvas shows a canvas beside the chat ("" closes it), and has the
// server remember it: the chat opens the same way next time. The address only
// names an older version: with the newest one's number in it, that one would
// come back after each change.
func (c *chatState) openCanvas(id string, n int) {
	v := ""
	if n > 0 && slices.ContainsFunc(c.docs.Peek(), func(d ChatDocRef) bool { return d.ID == id && d.N > n }) {
		v = strconv.Itoa(n)
	}
	c.nav("a", id, "v", v)
	c.keepCanvas(id)
}

func (c *chatState) keepCanvas(id string) {
	if c.conv != "" {
		do(c, ChatEdit, ChatEditIn{Do: "canvas", ID: c.conv, Value: id}, nil)
	}
}

// accessLabel says in a few words who can open a canvas.
func accessLabel(access string) string {
	switch access {
	case "link":
		return "anyone with the link"
	case "public":
		return "public"
	}
	return "only you"
}

func (c *chatState) canvas(ctx context.Context, id string) h.Node {
	v := &canvasView{c: c, id: id, doc: rx.NewEqual(ChatDocument{}, never), tab: rx.New(""), name: rx.New(""), text: rx.New(""), access: rx.New(""),
		behind: rx.New(false), note: rx.New(""), notes: rx.NewEqual([]ChatRemark{}, never), body: &h.ElRef{}}
	c.docOpen = v
	if c.editNext == id {
		v.tab.Set("edit")
	}
	c.editNext = ""
	c.docErr.Set(pageErr{})
	c.docPick.Set("")
	c.pointing.Set("")
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		// A new version written by the reply shows at once, unless an older
		// one was asked for. One that is closing stays as it was.
		c.docs.Get(t)
		if c.rc.Query(t, "a") != id {
			return
		}
		v.load(ctx, c.rc.Query(t, "v"))
	})
	return h.Section(chatDocBox.Sheet(), h.Attr("aria-label", "Canvas"), h.Key(func(t *rx.Track) string {
		d := v.doc.Get(t)
		return strings.Join([]string{d.ID, d.Title, strconv.Itoa(v.n), strconv.Itoa(v.of), v.tab.Get(t), strconv.Itoa(v.rev)}, "/")
	}, func(ctx context.Context, _ string) h.Node {
		d := v.doc.Peek()
		if d.ID == "" {
			return h.P(meta.Sheet(), h.T("Opening…"))
		}
		return h.Div(chatDocCol.Sheet(),
			h.Div(chatDocTop.Sheet(), h.H2(chatDocName.Sheet(), h.T(d.Title)), h.Div(chatWaitActs.Sheet(),
				h.Div(chatOnlyWide.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Fill the window"), Variant: kit.Ghost, Pressed: c.docFull.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { c.docFull.Set(!c.docFull.Peek()) }})),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Close the canvas"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, OnClick: func() {
					c.docFull.Set(false)
					c.openCanvas("", 0)
					c.focusBox(c.ctx)
				}}))),
			h.Div(h.Key(func(t *rx.Track) string { d := v.doc.Get(t); return strconv.Itoa(d.N) + "/" + strconv.Itoa(v.soft) }, func(ctx context.Context, _ string) h.Node { return v.bar(ctx, v.doc.Peek()) })),
			h.Div(chatDocBody.Sheet(), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", d.Title), h.Ref(v.body), v.problem(ctx, d), v.unsaved(ctx, d), v.show(ctx, d), v.remarks(ctx, d)),
			v.askAbout(ctx, d))
	}))
}

// canvasView is one canvas on screen.
type canvasView struct {
	c      *chatState
	id     string
	doc    *rx.Signal[ChatDocument]
	rev    int                // counts changes to its text
	n, of  int                // the version that is drawn, and how many there were
	soft   int                // counts changes made in its own frame, which shows them already
	tab    *rx.Signal[string] // "", source, edit, raw, changes, rename, clear or delete
	name   *rx.Signal[string]
	text   *rx.Signal[string]
	access *rx.Signal[string]
	behind *rx.Signal[bool] // it was changed elsewhere while it was edited here
	kept   string           // what was last saved from here, as it went
	from   *string          // what is edited as Markdown, if it isn't the version on screen
	frame  string           // the editor in its frame, if there is one
	note   *rx.Signal[string]
	notes  *rx.Signal[[]ChatRemark]
	body   *h.ElRef
}

func (v *canvasView) editing() bool { t := v.tab.Peek(); return t == "edit" || t == "raw" }

func (v *canvasView) say(ctx context.Context, s string) {
	v.note.Set(s)
	rx.After(ctx, 3*time.Second, func() {
		if v.note.Peek() == s {
			v.note.Set("")
		}
	})
}

func (v *canvasView) load(ctx context.Context, which string) { v.loadNow(ctx, which, false) }

func (v *canvasView) loadNow(ctx context.Context, which string, waited bool) {
	n, _ := strconv.Atoi(which)
	if v.editing() { // only the newest is edited, whatever was opened
		n = 0
	}
	app.Go(ctx, func(ctx context.Context) {
		d, err := ChatDoc.Call(ctx, ChatDocIn{ID: v.id, N: n})
		if err != nil {
			if v.c.rc.PeekQuery("a") != v.id { // another canvas took its place, which stops this
				return
			}
			v.c.fail(err)
			v.c.tidy("a", "", "v", "")
			return
		}
		was := v.doc.Peek()
		if v.editing() && was.ID != "" { // the reader's words stay
			v.behind.Set(d.Content != was.Content && d.Content != v.kept)
			return
		}
		if d.By != "" && d.By == v.frame && d.N == d.Of && d.Content != was.Content { // the frame shows it already
			v.c.docSaved(v.id, d.N, d.Content)
			v.notes.Set(d.Notes)
			return
		}
		v.behind.Set(false)
		if d.Content != was.Content && was.ID != "" && !waited && frameFocused(v.id) {
			// It may be what the owner is typing in the frame, which is about
			// to say so itself.
			rx.After(v.c.ctx, time.Second, func() {
				if v.c.docOpen == v && v.doc.Peek().Content != d.Content {
					v.loadNow(ctx, which, true)
				}
			})
			return
		}
		if d.Content != was.Content || d.N != was.N || d.Of != was.Of {
			v.rev++
			v.n, v.of = d.N, d.Of
			v.c.docErr.Set(pageErr{})
		}
		v.access.Set(d.Access)
		v.text.Set(d.Content)
		v.name.Set(d.Title)
		v.notes.Set(d.Notes)
		v.doc.Set(d)
	})
}

// docSaved takes in what the owner changed inside a sheet's or a deck's own
// frame. The frame shows it already and stays.
func (c *chatState) docSaved(id string, n int, text string) {
	v := c.docOpen
	if v == nil || v.id != id {
		return
	}
	d := v.doc.Peek()
	if d.ID != id {
		return
	}
	v.soft++
	d.N, d.Of, d.Content = n, n, text
	v.text.Set(text)
	v.doc.Set(d)
}

// old is the version's number, unless it is the newest.
func (d ChatDocument) old() int {
	if d.N == d.Of {
		return 0
	}
	return d.N
}

func (v *canvasView) done(ctx context.Context) {
	v.tab.Set("")
	v.c.tidy("v", "")
	v.load(v.c.ctx, "")
	v.c.reloadShelf()
}

// ---- Its text, or a form in its place --------------------------------------------

func (v *canvasView) show(ctx context.Context, d ChatDocument) h.Node {
	c := v.c
	source := func() h.Node {
		return h.Pre(chatIO.Sheet(), chatIOTall.Sheet(), h.TabIndex(0), h.RawHTML(sanitize.TrustedHTML(tint(docLang(d), d.Content))))
	}
	v.frame = "" // a new one says so
	switch tab := v.tab.Peek(); {
	case tab == "rename":
		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Title"), Name: "title", Value: v.name}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Rename", func() {
				t := strings.TrimSpace(v.name.Peek())
				do(c, ChatEdit, ChatEditIn{Do: "retitle", ID: d.ID, Value: t}, func(struct{}) {
					v.tab.Set("")
					c.retitled(d.ID, t)
				})
			}), c.small(ctx, "Cancel", func() { v.name.Set(d.Title); v.tab.Set("") })))
	case tab == "delete":
		return c.confirm(ctx, deleteCanvas(d.ChatDocRef), func() { v.tab.Set("") }, func() {
			do(c, ChatEdit, ChatEditIn{Do: "remove", ID: d.ID, Value: "canvas"}, func(struct{}) {
				c.nav("a", "", "v", "")
				c.docs.Update(func(l []ChatDocRef) []ChatDocRef {
					return slices.DeleteFunc(slices.Clone(l), func(r ChatDocRef) bool { return r.ID == d.ID })
				})
				c.reloadShelf()
			})
		})
	case tab == "clear":
		q := "Delete what this page saved for you?"
		if d.Data {
			q = "Delete everything in this page's database, whoever wrote it, and what it saved for you?"
		}
		return c.confirm(ctx, q, func() { v.tab.Set("") }, func() {
			do(c, ChatEdit, ChatEditIn{Do: "clear", ID: d.ID}, func(struct{}) {
				v.say(ctx, "Deleted.")
				v.rev++
				v.tab.Set("")
			})
		})
	case tab == "changes":
		return v.changes(ctx, d)
	case tab == "edit" && d.Kind == "markdown" && (len(d.Parts) > 0 || strings.TrimSpace(d.Content) == ""):
		return v.rich(ctx, d)
	case tab == "edit" || tab == "raw":
		base := d.Content
		if v.from != nil {
			base, v.from = *v.from, nil
		}
		save := func() {
			if v.text.Peek() == base {
				dropDraft(d.ID)
				v.done(ctx)
				return
			}
			do(c, ChatSaveDoc, ChatSaveDocIn{ID: d.ID, Content: v.text.Peek(), N: d.N, Base: base}, func(int) { dropDraft(d.ID); v.done(ctx) })
		}
		due := 0
		rx.Effect(ctx, func(ctx context.Context, t *rx.Track) {
			s := v.text.Get(t)
			if s == base && due == 0 {
				return
			}
			due++
			n := due
			rx.After(c.ctx, 400*time.Millisecond, func() {
				if n == due {
					keepDraft(d, base, s)
				}
			})
		})
		return h.Div(chatForm.Sheet(), codeEditor(ctx, "document", "Edit", docLang(d), v.text, save),
			v.newer(ctx),
			h.Div(chatActs.Sheet(), c.save(ctx, "Save as a new version", func() { due++; save() }),
				c.small(ctx, "Cancel", func() {
					due++
					dropDraft(d.ID)
					v.text.Set(base)
					due++
					v.tab.Set("")
					v.load(ctx, c.rc.PeekQuery("v"))
				})))
	case tab == "touch" && d.N == d.Of:
		return h.Div(chatFrameBox.Sheet(), h.RawHTML(sanitize.TrustedHTML(touchFrame(d.ID, d.Title))))
	case framedKind(d.Kind) && (tab == "" || tab == "touch"):
		return h.Div(chatFrameBox.Sheet(), h.RawHTML(sanitize.TrustedHTML(canvasFrame(d.ID, d.Title, d.old(), false))))
	case framedKind(d.Kind):
		return source()
	}
	items := []h.Item{proseBox.Sheet(), h.Attr("data-ec", "md")}
	for _, b := range d.Blocks {
		items = append(items, proseBlock(ctx, b))
	}
	return h.Div(items...)
}

func (v *canvasView) newer(ctx context.Context) h.Node {
	return h.Div(h.If(v.behind.Get, func(context.Context) h.Node {
		return h.P(meta.Sheet(), h.Attr("role", "status"), h.T("This was changed elsewhere meanwhile. Your changes are put together with those; where both changed the same lines, yours stay, and the others are in an earlier version."))
	}))
}

// rich edits a document as it looks, and saves it as one types.
func (v *canvasView) rich(ctx context.Context, d ChatDocument) h.Node {
	c, box := v.c, &h.ElRef{}
	said := rx.New("")
	read := func() string { return d.Content }
	id := func() string { return strconv.FormatUint(rand.Uint64(), 36) }
	last, due, base, me := d.Content, 0, d.Content, id()
	var line sync.Mutex // saves go one after the other, each from what the last one left
	saves := 0
	// A save that got no answer may have been made all the same: it goes again,
	// as the same one, before what was written after it.
	var open *ChatSaveDocIn
	send := func(ctx context.Context, now string) error {
		for open != nil || now != base {
			if open == nil {
				open = &ChatSaveDocIn{ID: d.ID, Content: now, Amend: true, N: d.N, Base: base, Edit: me, Once: id()}
			}
			if _, err := ChatSaveDoc.Call(ctx, *open); err != nil {
				return err
			}
			base, open = open.Content, nil
		}
		return nil
	}
	save := func(ctx context.Context) {
		now := read()
		if now == last {
			return
		}
		saves++
		turn := saves
		last, v.kept = now, now
		said.Set("Saving…")
		app.Go(ctx, func(ctx context.Context) {
			line.Lock()
			defer line.Unlock()
			if turn != saves {
				return // a later one has it all
			}
			keepDraft(d, base, now) // until it is there: this may be closed before
			if err := send(ctx, now); err != nil {
				last = ""
				said.Set("Not saved: " + messageOf(err))
				return
			}
			if turn == saves {
				dropDraft(d.ID)
			}
			said.Set("Saved")
		})
	}
	typed := func() {
		said.Set("")
		due++
		n := due
		rx.After(ctx, 1200*time.Millisecond, func() {
			if n == due {
				save(ctx)
			}
		})
	}
	// finish saves what there is, and goes on when it is there.
	finish := func(then func()) {
		now := read()
		last, v.kept = now, now
		saves++ // the ones that wait leave it to this
		keepDraft(d, base, now)
		app.Go(c.ctx, func(ctx context.Context) {
			line.Lock()
			defer line.Unlock()
			if err := send(ctx, now); err != nil {
				last = ""
				c.fail(err)
				return
			}
			dropDraft(d.ID)
			then()
		})
	}
	rx.OnCleanup(ctx, func() { save(c.ctx) })
	onLeave(ctx, func() {
		if now := read(); now != last {
			keepDraft(d, base, now)
		}
	})
	act := func(label, cmd, arg string) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, OnClick: func() { richDo(box, cmd, arg) },
			Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.On("mousedown", func(e h.Event) { e.PreventDefault() })}}}) // the selection stays
	}
	back := func() {}
	tableDo := func(label, how string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), OnSelect: func() {
			back := back
			rx.After(ctx, 60*time.Millisecond, func() { // once the menu is gone
				back()
				if !richTable(box, how) {
					said.Set("Put the cursor in a table first")
				}
			})
		}}
	}
	return h.Div(
		h.Div(chatRichBar.Sheet(), h.Attr("role", "toolbar"), h.Attr("aria-label", "Formatting"),
			act("Heading", "formatBlock", "h2"), act("Small heading", "formatBlock", "h3"), act("Text", "formatBlock", "p"), act("Bold", "bold", ""), act("Italic", "italic", ""), act("Strike", "strikeThrough", ""),
			act("Bullets", "insertUnorderedList", ""), act("Numbers", "insertOrderedList", ""), act("Checklist", "checklist", ""), act("Quote", "formatBlock", "blockquote"),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Link"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.On("mousedown", func(e h.Event) { e.PreventDefault() })}}, OnClick: func() {
				back := keepSelection()
				c.askFor("Link", "Address", "https://", "Add the link", func(u string) {
					rx.After(ctx, 100*time.Millisecond, func() { back(); richDo(box, "createLink", u) })
				})
			}}),
			h.Label(chatPick.Sheet(), chatPickSm.Sheet(), h.On("mousedown", func(h.Event) { back = keepSelection() }), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", "image/*"), h.On("focus", func(h.Event) { back = keepSelection() }), device.BindFiles(func(fs []device.File) {
				back := back
				c.attach(fs, nil, func(f ChatFile) { back(); richDo(box, "picture", f.ID+" "+f.Name) })
			})), h.T("Picture")),
			widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Table"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.On("mousedown", func(e h.Event) { back = keepSelection(); e.PreventDefault() })}}, Items: []widgets.MenuEntry{
				tableDo("Put in a table", "new"), tableDo("Add a row below", "row+"), tableDo("Add a column after", "col+"), tableDo("Delete the row", "row-"), tableDo("Delete the column", "col-"), tableDo("Delete the table", "all-")}}),
			act("Undo", "undo", ""), act("Redo", "redo", ""),
			c.small(ctx, "As Markdown", func() { finish(func() { now := base; v.from = &now; v.text.Set(now); v.tab.Set("raw") }) }),
			c.save(ctx, "Done", func() { finish(func() { v.done(c.ctx) }) }),
			h.Span(meta.Sheet(), h.Attr("role", "status"), h.Text(said.Get))),
		v.newer(ctx),
		h.Div(proseBox.Sheet(), chatRich.Sheet(), h.Attr("data-ec", "md"), h.Attr("data-rich", ""), h.Attr("role", "textbox"), h.Attr("aria-multiline", "true"), h.Attr("aria-label", d.Title), h.Attr("contenteditable", "true"), h.Ref(box),
			h.OnMount(func(ctx context.Context, _ *h.ElRef) {
				read = richText(ctx, box, d.Blocks, d.Parts, typed)
				richFiles(ctx, box, func(f []device.File) {
					c.attach(f, nil, func(f ChatFile) {
						if f.Image {
							richDo(box, "picture", f.ID+" "+f.Name)
						} else {
							c.addFile(f)
							c.say("Added to the message you're writing.")
						}
					})
				})
				last = read() // what the browser makes of it
				box.Focus()
			})))
}

// ---- What can be done with it --------------------------------------------------------

func (v *canvasView) bar(ctx context.Context, d ChatDocument) h.Node {
	c, tab := v.c, v.tab
	framed, plain := framedKind(d.Kind), d.Kind == "markdown" || d.Kind == "code"
	flip := func(label, to string) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Pressed: func(t *rx.Track) bool { return tab.Get(t) == to }, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			if tab.Peek() == to {
				tab.Set("")
			} else {
				tab.Set(to)
			}
		}})
	}
	step := func(label string, n int) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Disabled: rx.Const(n < 1 || n > d.Of)}, OnClick: func() {
			if v.editing() {
				tab.Set("")
			}
			c.tidy("v", strconv.Itoa(n))
		}})
	}
	kind, _ := runKind(d.Lang)
	return h.Div(chatActs.Sheet(),
		h.WhenItem(d.Of > 1, h.Span(chatVersions.Sheet(), step("Older", d.N-1), h.Span(h.T(strconv.Itoa(d.N)+" of "+strconv.Itoa(d.Of))), step("Newer", d.N+1))),
		h.WhenItem(d.N < d.Of, c.small(ctx, "Restore this version", func() {
			do(c, ChatSaveDoc, ChatSaveDocIn{ID: d.ID, Content: d.Content}, func(int) { v.done(ctx) })
		})),
		h.WhenItem(d.N > 1, flip("Changes", "changes")),
		h.WhenItem(framed, flip("Source", "source")),
		h.WhenItem(boxedKind(d.Kind) && d.N == d.Of, h.Div(h.If(func(t *rx.Track) bool { return tab.Get(t) == "" }, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Point"), Variant: kit.Ghost, Pressed: func(t *rx.Track) bool { return c.pointing.Get(t) == d.ID }, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Attr("title", "Point at a part of the page to ask for a change to it")}}, OnClick: func() {
				on := c.pointing.Peek() != d.ID
				c.pointing.Set(map[bool]string{true: d.ID, false: ""}[on])
				c.docPick.Set("")
				frameDo(`[data-ec="doc"] iframe[data-canvas="`+d.ID+`"]`, "point", on)
				if on {
					v.say(c.ctx, "Press a part of the page. Escape stops.")
				}
			}})
		}))),
		h.WhenItem(plain && d.N == d.Of, flip("Edit", "edit")),
		h.WhenItem(d.N == d.Of && (d.Kind == "html" || d.Kind == "react" || d.Kind == "svg"), flip("Edit in place", "touch")),
		h.WhenItem(d.Kind == "code" && kind != "", c.small(ctx, "Run", func() { c.bench(benchIn{Title: d.Title, Lang: d.Lang, Text: d.Content, Doc: d.ID}) })),
		h.A(chatTabLink.Sheet(), h.Href(canvasURL(d.ID, "", d.old())), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T("Open in a tab"), h.Span(ds.SrOnly, h.T(" (new tab)"))),
		c.shareCanvas(ctx, d, v.access),
		widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("More for this canvas"), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: v.more(ctx, d)}),
		c.madeBy(d.ChatDocRef),
		h.Span(meta.Sheet(), h.Attr("role", "status"), h.Text(v.note.Get)))
}

func (v *canvasView) more(ctx context.Context, d ChatDocument) []widgets.MenuEntry {
	c := v.c
	save := func(label, as string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), OnSelect: func() {
			u := canvasURL(d.ID, "/download", d.old())
			if as != "" {
				if strings.Contains(u, "?") {
					u += "&as=" + as
				} else {
					u += "?as=" + as
				}
			}
			download(u)
		}}
	}
	take := func(label, as string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), OnSelect: func() {
			if !frameSave(d.ID, as) {
				c.say("Show the page first.")
			}
		}}
	}
	var files []widgets.MenuEntry
	switch d.Kind {
	case "markdown":
		files = []widgets.MenuEntry{save("Word", "docx"), save("PDF", "pdf"), save("Web page", "html"), save("Markdown", "")}
		if d.N > 1 {
			files = append(files, save("Word, with the changes since version "+strconv.Itoa(d.N-1)+" tracked", "changes"))
		}
	case "slides":
		files = []widgets.MenuEntry{save("PowerPoint", "pptx"), save("PDF", "pdf"), save("Markdown", "")}
	case "sheet":
		files = []widgets.MenuEntry{save("Excel", "xlsx"), save("CSV", ""), take("Picture (PNG)", "png")}
	case "board":
		files = []widgets.MenuEntry{save("Source", ""), take("Picture (PNG)", "png")}
	case "html", "react", "svg", "diagram":
		files = []widgets.MenuEntry{save("Web page that works on its own", "html"), save("Source", ""), take("Picture (PNG)", "png")}
		if d.Kind != "diagram" {
			files = append(files, widgets.MenuEntry{Label: kit.Lit("Video…"), OnSelect: func() { c.askVideo(d.ID) }})
		}
	default:
		files = []widgets.MenuEntry{save("Source", "")}
	}
	if d.Data {
		files = append(files, widgets.MenuEntry{Label: kit.Lit("Its database"), OnSelect: func() { download(canvasURL(d.ID, "/data.db", 0)) }})
	}
	more := []widgets.MenuEntry{{Label: kit.Lit("Ask Glimmer to"), Children: kids(v.improve(d))}, {Separator: true}}
	if framedKind(d.Kind) {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Edit"), OnSelect: func() { v.tab.Set("edit") }})
	}
	if l := outline(d.Content); d.Kind == "markdown" && len(l) > 2 {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Contents"), OnSelect: func() { v.contents(l) }})
	}
	more = append(more,
		widgets.MenuEntry{Label: kit.Lit("Add a note"), OnSelect: func() { v.addNote("") }},
		widgets.MenuEntry{Label: kit.Lit("Rename"), OnSelect: func() { v.tab.Set("rename") }},
		widgets.MenuEntry{Label: kit.Lit("Duplicate"), OnSelect: func() { c.newDoc(ChatNewDocIn{From: d.ID}) }},
		widgets.MenuEntry{Label: kit.Lit("Copy the text"), OnSelect: func() {
			ds.Copy(d.Content, func(ok bool) {
				if ok {
					v.say(c.ctx, "Copied.")
				} else {
					v.say(c.ctx, "Couldn't copy.")
				}
			})
		}},
		widgets.MenuEntry{Label: kit.Lit("Download"), Children: kids(files)},
		widgets.MenuEntry{Separator: true})
	if d.Kind == "html" || d.Kind == "react" {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Delete what this page saved"), Tone: widgets.ToneDanger, OnSelect: func() { v.tab.Set("clear") }})
	}
	return append(more, widgets.MenuEntry{Label: kit.Lit("Delete this canvas"), Tone: widgets.ToneDanger, OnSelect: func() { v.tab.Set("delete") }})
}

// improve is what people most often ask to have done to a canvas.
func (v *canvasView) improve(d ChatDocument) []widgets.MenuEntry {
	ask := func(label, what string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), OnSelect: func() { v.c.ask(what+" Work on the canvas “"+d.Title+"”.", "") }}
	}
	set := func(label string, l ...widgets.MenuEntry) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), Children: kids(l)}
	}
	level := func(label, who string) widgets.MenuEntry {
		return ask(label, "Rewrite the document so that "+who+" can read it easily. Keep the facts.")
	}
	to := func(label string) widgets.MenuEntry {
		return ask(label, "Port the program to "+label+", in the way that language is usually written.")
	}
	switch d.Kind {
	case "markdown", "slides":
		return []widgets.MenuEntry{
			ask("Suggest edits", "Read this critically and leave notes on the passages that could be better, without changing the text."),
			ask("Make it shorter", "Make this about half as long. Keep what matters most."), ask("Make it longer", "Make this about half as long again, with more detail and examples."),
			set("Change the reading level", level("Young child", "a five-year-old"), level("Middle school", "someone in middle school"), level("High school", "someone in high school"), level("College", "a college student"), level("Expert", "an expert in the field, in its own terms,")),
			ask("Give it a final polish", "Fix the grammar, the spelling and the flow, and make the headings consistent."), ask("Add emoji", "Add a few fitting emoji."), ask("Check the facts", "Check the claims in this. Leave a note on each one that is wrong or needs a source."),
		}
	case "sheet":
		return []widgets.MenuEntry{ask("Check the formulas", "Check every formula in this sheet and fix what is wrong."), ask("Add totals", "Add the totals and averages that make sense, as formulas."), ask("Explain it", "Explain what this sheet shows, in a few sentences, without changing it.")}
	case "board":
		return []widgets.MenuEntry{ask("Group it by theme", "Group the notes on the board by theme: an area for each, with a short title, and every note in the area it fits best."), ask("Add ideas", "Add about eight more ideas to the board, in the areas where they belong."),
			ask("Turn it into a document", "Write what is on the board as a clear document, in a new canvas."), ask("Turn it into slides", "Make a short deck of what is on the board, in a new canvas."), ask("Sum it up", "Sum up what is on the board and what should happen next, in a few sentences, without changing it.")}
	case "html", "react", "svg", "diagram":
		return []widgets.MenuEntry{ask("Find and fix bugs", "Look for bugs and fix them."), ask("Make it look better", "Improve the design: layout, type, colour and spacing."), ask("Make it work on phones", "Make this work well on a small touch screen."), ask("Make it accessible", "Fix the accessibility: names, keyboard use, contrast and focus.")}
	}
	return []widgets.MenuEntry{
		ask("Review the code", "Review this code and leave notes on the lines that could be better, without changing them."), ask("Find and fix bugs", "Look for bugs and fix them."),
		ask("Add comments", "Add comments where the code isn't clear on its own."), ask("Add logging", "Add log lines that would help find a fault."), ask("Write tests", "Write tests for this in a new canvas."),
		set("Port to another language", to("Go"), to("JavaScript"), to("TypeScript"), to("Python"), to("Java"), to("C++"), to("Rust"), to("PHP"), to("C#"), to("Swift")),
	}
}

type heading struct {
	Level int
	Text  string
}

// outline is a document's headings, in order.
func outline(src string) (out []heading) {
	code := false
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			code = !code
		}
		n := len(l) - len(strings.TrimLeft(l, "#"))
		if !code && n > 0 && n < 7 && strings.HasPrefix(l[n:], " ") {
			out = append(out, heading{n, strings.NewReplacer("**", "", "`", "", "*", "").Replace(strings.Trim(l[n:], " #"))})
		}
	}
	return out
}

func (v *canvasView) contents(l []heading) {
	c := v.c
	c.pop.show("Contents", func(ctx context.Context) h.Node {
		items := []h.Item{chatRows2.Sheet()}
		for i, p := range l {
			items = append(items, h.Li(h.Button(chatSlashRow.Sheet(), chatWholeRow.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) {
				c.pop.open.Set(false)
				rx.After(c.ctx, 120*time.Millisecond, func() {
					if all := v.body.FindAll("h1, h2, h3, h4, h5, h6"); i < len(all) {
						all[i].ScrollIntoView(h.ScrollOpts{})
					}
				})
			}), h.Span(h.T(strings.Repeat("\u2003", p.Level-1)+p.Text)))))
		}
		return h.Ol(items...)
	})
}

// ---- Notes, passages and mistakes ------------------------------------------------------

func (v *canvasView) reload() { v.load(v.c.ctx, v.c.rc.PeekQuery("v")) }

func (v *canvasView) noteDo(in ChatNoteIn) {
	in.Canvas = v.id
	do(v.c, ChatNote, in, func(struct{}) { v.reload() })
}

func (v *canvasView) addNote(quote string) {
	v.c.docPick.Set("")
	v.c.askFor("Add a note", "Note", "", "Add the note", func(s string) { v.noteDo(ChatNoteIn{Do: "add", Quote: quote, Text: s}) })
}

func (v *canvasView) remarks(ctx context.Context, d ChatDocument) h.Node {
	c := v.c
	return h.Div(h.Key(func(t *rx.Track) string {
		k := ""
		for _, n := range v.notes.Get(t) {
			k += n.ID + strconv.FormatBool(n.Done) + n.Quote
		}
		return k
	}, func(ctx context.Context, _ string) h.Node {
		l := v.notes.Peek()
		if d.Kind == "sheet" {
			frameNotes(v.id, l)
		}
		if len(l) == 0 || v.editing() {
			return h.Div()
		}
		quotes, open := []string{}, 0
		items := []h.Item{chatNoteList.Sheet(), h.Attr("aria-label", "Notes"), h.OnMount(func(ctx context.Context, _ *h.ElRef) { markNotes(ctx, v.body, quotes) })}
		for _, n := range l {
			who := "Glimmer"
			if n.Mine {
				who = "You"
			}
			flip, to := "Mark as done", "done"
			if n.Done {
				flip, to = "Open again", "open"
			} else {
				open++
				if n.Quote != "" {
					quotes = append(quotes, n.Quote)
				}
			}
			items = append(items, h.Li(chatRemark.Sheet(),
				h.WhenItem(n.Quote != "", h.Blockquote(chatQuote.Sheet(), chatLeft.Sheet(), h.T(noteAbout(n.Quote)))),
				h.P(chatSay.Sheet(), h.T(n.Text)),
				h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.T(who+map[bool]string{true: ", done", false: ""}[n.Done])),
					h.WhenItem(!n.Done, c.small(ctx, "Apply it", func() {
						c.ask("Make the change that this note on the canvas “"+d.Title+"” asks for, and mark the note as done: "+n.Text, n.Quote)
					})),
					c.small(ctx, flip, func() { v.noteDo(ChatNoteIn{Do: to, ID: n.ID}) }),
					c.small(ctx, "Delete the note", func() { v.noteDo(ChatNoteIn{Do: "delete", ID: n.ID}) }))))
		}
		return h.Div(h.Ul(items...), h.WhenItem(open > 1, c.small(ctx, "Apply all notes", func() {
			c.ask("Make the changes that the open notes on the canvas “"+d.Title+"” ask for, and mark each note as done.", "")
		})))
	}))
}

// askAbout is what can be done with a passage selected in the canvas.
func (v *canvasView) askAbout(ctx context.Context, d ChatDocument) h.Node {
	c := v.c
	return h.Div(h.If(func(t *rx.Track) bool {
		return c.docPick.Get(t) != "" && v.tab.Get(t) != "edit" && v.tab.Get(t) != "raw"
	}, func(ctx context.Context) h.Node {
		what := rx.New("")
		ask := func(s string) {
			if strings.TrimSpace(s) == "" {
				return
			}
			c.ask(s+" This is about the quoted passage of the canvas “"+d.Title+"”; leave the rest as it is.", c.docPick.Peek())
			c.docPick.Set("")
		}
		quick := func(label, s string) h.Node { return c.small(ctx, label, func() { ask(s) }) }
		return h.Div(chatDocAsk.Sheet(), h.Attr("data-ec", "doc-ask"), h.Attr("role", "group"), h.Attr("aria-label", "The selected passage"),
			h.P(meta.Sheet(), h.Text(func(t *rx.Track) string { return pickLabel(c.docPick.Get(t)) })),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Ask for a change to it"), Name: "change", Value: what, Common: kit.Common{Attrs: []h.Item{h.OnKeyDown(func(e h.Event) {
				if e.Key() == "Enter" && !e.IsComposing() {
					e.PreventDefault()
					ask(what.Peek())
				}
				if e.Key() == "Escape" {
					c.docPick.Set("")
				}
			})}}}),
			h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Ask"), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() { ask(what.Peek()) }}),
				quick("Shorter", "Make this shorter."), quick("Clearer", "Make this clearer."), quick("Explain", "Explain this in the chat without changing the canvas."),
				c.small(ctx, "Add a note", func() { v.addNote(c.docPick.Peek()) }), c.small(ctx, "Never mind", func() { c.docPick.Set("") })))
	}))
}

// pickLabel names what was selected: a passage, or an element that was
// pointed at, which comes as the way to it and its HTML.
func pickLabel(s string) string {
	path, src, ok := strings.Cut(s, "\n")
	if ok && ownPick.MatchString(path) {
		return path
	}
	if !ok || !strings.HasPrefix(src, "<") {
		return "“" + cutText(s, 90) + "”"
	}
	name := path[strings.LastIndex(path, " > ")+1:]
	name = strings.TrimSpace(strings.TrimPrefix(name, "> "))
	if text := strings.Join(strings.Fields(tagLike.ReplaceAllString(src, " ")), " "); text != "" {
		return name + ": “" + cutText(text, 70) + "”"
	}
	return name
}

// noteAbout is what a note is on: a passage, or the name of a part.
func noteAbout(quote string) string {
	if at, _, ok := strings.Cut(quote, "\n"); ok && ownPick.MatchString(at) {
		return at
	}
	return quote
}

// ownPick is what our own pages say that a passage is.
var ownPick = regexp.MustCompile(`^(Cells [A-Z]+\d+:[A-Z]+\d+ of the sheet “.*”|Slide \d+ of \d+|.{1,30} on the board)$`)

var tagLike = regexp.MustCompile(`<[^>]*>?`)

// problem says what went wrong in the page, and offers to have it fixed.
func (v *canvasView) problem(ctx context.Context, d ChatDocument) h.Node {
	return v.c.pageProblem(d.ID, d.Title, func() bool { return d.N == d.Of })
}

// pageProblem is that for the page of a canvas, while it is the newest.
func (c *chatState) pageProblem(id, title string, newest func() bool) h.Node {
	return h.Div(h.Key(c.docErr.Get, func(ctx context.Context, e pageErr) h.Node {
		if e.ID != id || e.Text == "" || !newest() {
			return h.Div()
		}
		return h.Div(chatDocErr.Sheet(), h.Attr("role", "status"), h.Span(h.T("The page has a problem: "+cutText(e.Text, 240))),
			c.small(ctx, "Ask Glimmer to fix it", func() {
				c.ask("The canvas “"+title+"” has a mistake. Find the cause and fix it. The browser says: "+e.Text, "")
				c.docErr.Set(pageErr{})
			}), c.small(ctx, "Hide", func() { c.docErr.Set(pageErr{}) }))
	}))
}

// retitled shows a canvas's new title wherever it is on screen.
func (c *chatState) retitled(id, title string) {
	c.docs.Update(func(l []ChatDocRef) []ChatDocRef { // reloads the canvas too
		l = slices.Clone(l)
		for i := range l {
			if l[i].ID == id {
				l[i].Title = title
			}
		}
		return l
	})
	c.reloadShelf()
}

func deleteCanvas(d ChatDocRef) string {
	q := "Delete “" + d.Title + "” for good, with every version of it and everything it saved?"
	if d.Access != "" {
		q += " Its address stops working for everyone."
	}
	return q
}

// shareCanvas picks who can open a canvas and gives its address, which is
// the same whatever the choice.
func (c *chatState) shareCanvas(ctx context.Context, d ChatDocument, access *rx.Signal[string]) h.Node {
	link := pageOrigin() + canvasURL(d.ID, "", 0)
	return widgets.Popover(ctx, widgets.PopoverOpts{
		Label: kit.Lit("Share"), Variant: kit.Ghost, Title: kit.Lit("Who can open this canvas"),
		Common: kit.Common{Size: kit.SizeSm}, PanelWidth: widgets.PopoverWidthLg,
		Body: func(ctx context.Context) h.Node {
			pick := rx.New(shareValue(access.Peek()))
			said := rx.New("Copy the link")
			return h.Div(chatForm.Sheet(), chatShareBox.Sheet(),
				kit.RadioGroup(ctx, kit.RadioGroupOpts{Common: kit.Common{AriaLabel: kit.Lit("Who can open this canvas")}, Name: "access", Value: pick, Layout: kit.RadioCards, Options: []kit.Option{
					{Value: "owner", Label: kit.Lit("Only me"), Description: kit.Lit("You have to be signed in.")},
					{Value: "link", Label: kit.Lit("Anyone with the link"), Description: kit.Lit("No sign-in. Search engines are told to leave it out.")},
					{Value: "public", Label: kit.Lit("Everyone on the internet"), Description: kit.Lit("It goes in the sitemap, so search engines can list it.")},
				}, OnChange: func(v string) {
					to := map[string]string{"link": "link", "public": "public"}[v]
					was := access.Peek()
					access.Set(to)
					app.Go(c.ctx, func(ctx context.Context) {
						if _, err := ChatEdit.Call(ctx, ChatEditIn{Do: "access", ID: d.ID, Value: to}); err != nil {
							access.Set(was) // say what is true
							pick.Set(shareValue(was))
							c.fail(err)
							return
						}
						c.reloadShelf()
					})
				}}),
				h.WhenItem(d.Data, h.P(meta.Sheet(), h.T(dataNote(d.Anyone)))),
				h.WhenItem(len(d.Carries) > 0, h.P(meta.Sheet(), h.Attr("data-ec", "carries"), h.T("Files of yours are inside it, whole: "+strings.Join(d.Carries, ", ")+". Whoever opens it can take them out."))),
				h.P(chatAddress.Sheet(), h.TabIndex(0), h.T(link)),
				h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(said.Get), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() {
					ds.Copy(link, func(ok bool) {
						if ok {
							said.Set("Copied")
						} else {
							said.Set("Couldn't copy")
						}
						rx.After(ctx, 2*time.Second, func() { said.Set("Copy the link") })
					})
				}})),
				h.Div(h.If(func(t *rx.Track) bool { return access.Get(t) != "" }, func(ctx context.Context) h.Node { return c.embedCanvas(ctx, d) })),
				h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
					if access.Get(t) == "" {
						return "This address never changes. Right now it only works for you."
					}
					return "This address never changes. People always see the newest version."
				})))
		}})
}

// embedCanvas is for showing a canvas in the pages of other sites.
func (c *chatState) embedCanvas(ctx context.Context, d ChatDocument) h.Node {
	sites, saved := rx.New(strings.ReplaceAll(strings.ReplaceAll(d.Sites, "https://", ""), "http://", "")), rx.New(d.Sites)
	code := `<iframe src="` + pageOrigin() + canvasURL(d.ID, "/embed", 0) + `" title="` + html.EscapeString(d.Title) + `" width="100%" height="600" style="border:0" loading="lazy"></iframe>`
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Lit("Show it on another site"), Body: func(ctx context.Context) h.Node {
		save := func() {
			do(c, ChatEdit, ChatEditIn{Do: "sites", ID: d.ID, Value: sites.Peek()}, func(struct{}) { saved.Set(strings.TrimSpace(sites.Peek())); c.say("Saved.") })
		}
		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Sites that can show it"), Name: "sites", Value: sites, Placeholder: kit.Lit("example.com, *.example.org"),
			Common: kit.Common{Description: kit.Lit("Their addresses, with commas between. No other site can.")}}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Save the sites", save)),
			h.Div(h.If(func(t *rx.Track) bool { return saved.Get(t) != "" }, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), h.P(chatAddress.Sheet(), h.TabIndex(0), h.Attr("data-ec", "embed"), h.T(code)), h.Div(c.small(ctx, "Copy the code", func() {
					ds.Copy(code, func(ok bool) {
						if ok {
							c.say("Copied.")
						} else {
							c.say("Couldn't copy it.")
						}
					})
				})))
			})))
	}})
}

// dataNote says what sharing a page opens in its database.
func dataNote(anyone []string) string {
	if len(anyone) == 0 {
		return "This page has a database. Only you can read or change it, even when the page is shared."
	}
	return "This page has a database. People who can open the page can use these parts of it: " + strings.Join(anyone, ", ") + "."
}

func shareValue(access string) string {
	if access == "" {
		return "owner"
	}
	return access
}

var videoLengths = []kit.Option{{Value: "5", Label: kit.Lit("5 seconds")}, {Value: "10", Label: kit.Lit("10 seconds")}, {Value: "20", Label: kit.Lit("20 seconds")}, {Value: "30", Label: kit.Lit("30 seconds")},
	{Value: "60", Label: kit.Lit("A minute")}, {Value: "120", Label: kit.Lit("2 minutes")}, {Value: "300", Label: kit.Lit("5 minutes")}}

// askVideo asks how much of a page to record.
func (c *chatState) askVideo(id string) {
	c.pop.show("Save as a video", func(ctx context.Context) h.Node {
		secs, first := rx.New("10"), rx.New(true)
		return h.Div(chatForm.Sheet(),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Length"), Value: secs, Options: videoLengths, Common: kit.Common{Attrs: []h.Item{h.Ref(c.pop.first)}}}),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Begin at the start"), On: first}),
			h.P(meta.Sheet(), h.T("It is loaded again first, so that an animation is recorded from its beginning. Turn this off to record it as it is now.")),
			h.Div(c.save(ctx, "Record", func() {
				c.pop.open.Set(false)
				as := "video:" + secs.Peek()
				if first.Peek() {
					as += ":again"
				}
				if !frameSave(id, as) {
					c.say("Show the page first.")
				}
			})))
	})
}
