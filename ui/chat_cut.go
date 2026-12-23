package ui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Deleting messages, one or several, and finding one by its address.

// cutState is what is about to be deleted, and which messages are ticked.
type cutState struct {
	open   *rx.Signal[bool] // the question is on screen
	in     ChatCutIn        // no IDs is the whole chat
	info   ChatCutInfo
	fate   *rx.Signal[string] // keep or delete, for the canvases
	pick   *rx.Signal[bool]   // messages can be ticked
	picks  *rx.Signal[[]string]
	found  *rx.Signal[string] // the message an address pointed to
	unmark func()
}

func newCutState() cutState {
	return cutState{open: rx.New(false), fate: rx.New("keep"), pick: rx.New(false), picks: rx.NewEqual([]string{}, never), found: rx.New("")}
}

// messageMenu is what else can be done with a message.
func (c *chatState) messageMenu(ctx context.Context, t ChatTurn) h.Node {
	name := "More for your message"
	if !t.Mine {
		name = "More for this reply"
	}
	var more []widgets.MenuEntry
	if t.Used != nil {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("What this reply used"), OnSelect: func() { c.showUsed(t) }})
	}
	if t.Text != "" {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Save to a project"), OnSelect: func() { c.keepInProject(t) }})
	}
	if l := picturesOf(t); len(l) == 1 {
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Draw on the picture"), OnSelect: func() { c.drawOver(l[0]) }})
	} else if len(l) > 1 {
		var each []widgets.MenuEntry
		for _, f := range l[:min(len(l), 12)] {
			each = append(each, widgets.MenuEntry{Label: kit.Lit(f.Name), OnSelect: func() { c.drawOver(f) }})
		}
		more = append(more, widgets.MenuEntry{Label: kit.Lit("Draw on a picture"), Children: kids(each)})
	}
	return widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit(name), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: append(more, []widgets.MenuEntry{
		{Label: kit.Lit("Copy a link to it"), OnSelect: func() {
			ds.Copy(pageOrigin()+messageURL(c.conv, t.ID, ""), func(ok bool) {
				if ok {
					c.say("Link copied. It works when you're signed in.")
				} else {
					c.say("Couldn't copy.")
				}
			})
		}},
		{Label: kit.Lit("Open on a canvas"), OnSelect: func() {
			c.newDoc(ChatNewDocIn{Title: firstWords(t.Text, "markdown"), Kind: "markdown", Content: t.Text})
		}},
		{Label: kit.Lit("Select messages"), OnSelect: func() { c.startPicking(t.ID) }},
		{Separator: true},
		{Label: kit.Lit("Delete"), Tone: widgets.ToneDanger, OnSelect: func() { c.askCut(c.conv, []string{t.ID}) }},
		{Label: kit.Lit("Delete from here to the end"), Tone: widgets.ToneDanger, OnSelect: func() {
			ids, from := []string{}, false
			for _, o := range c.turns.Peek() {
				if from = from || o.ID == t.ID; from {
					ids = append(ids, o.ID)
				}
			}
			c.askCut(c.conv, ids)
		}},
	}...)})
}

// keepInProject saves a message's text among a project's files.
func (c *chatState) keepInProject(t ChatTurn) {
	put := func(p ChatProject) {
		do(c, ChatKeepSource, ChatSourceIn{Project: p.ID, Text: t.Text}, func(f ChatFile) {
			c.reloadShelf()
			c.say("Saved as “" + f.Name + "” in " + p.Name + ".")
		})
	}
	var l []ChatProject
	for _, p := range c.shelf.Peek().Projects {
		if p.ID == c.info.Peek().Project {
			put(p)
			return
		}
		if !p.Archived {
			l = append(l, p)
		}
	}
	c.pop.show("Save it to a project", func(ctx context.Context) h.Node {
		if len(l) == 0 {
			return h.P(h.T("There are no projects yet. "), c.small(ctx, "Make one", func() { c.pop.open.Set(false); c.nav("view", "projects", "a", "", "v", "") }))
		}
		items := []h.Item{chatForm.Sheet(), h.P(meta.Sheet(), h.T("Glimmer reads a project's files in every chat inside it."))}
		for _, p := range l {
			items = append(items, h.Div(c.small(ctx, projectName(p), func() { c.pop.open.Set(false); put(p) })))
		}
		return h.Div(items...)
	})
}

// ---- Ticking messages ----------------------------------------------------------------

func (c *chatState) startPicking(id string) {
	c.cut.picks.Set([]string{id})
	c.cut.pick.Set(true)
}

func (c *chatState) stopPicking() {
	c.cut.pick.Set(false)
	c.cut.picks.Set([]string{})
}

// tick is a message's checkbox, while messages are being picked.
func (c *chatState) tick(ctx context.Context, id, who string) h.Node {
	return h.Div(h.If(c.cut.pick.Get, func(ctx context.Context) h.Node {
		on := rx.New(slices.Contains(c.cut.picks.Peek(), id))
		rx.Effect(ctx, func(_ context.Context, t *rx.Track) { on.Set(slices.Contains(c.cut.picks.Get(t), id)) })
		return kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit(who), Checked: on, OnChange: func(v bool) {
			c.cut.picks.Update(func(l []string) []string {
				l = slices.DeleteFunc(slices.Clone(l), func(o string) bool { return o == id })
				if v {
					l = append(l, id)
				}
				return l
			})
		}})
	}))
}

// between is every message from the first ticked one to the last.
func between(turns []ChatTurn, picks []string) []string {
	first, last := -1, -1
	for i, t := range turns {
		if slices.Contains(picks, t.ID) {
			if last = i; first < 0 {
				first = i
			}
		}
	}
	out := []string{}
	if first >= 0 {
		for _, t := range turns[first : last+1] {
			out = append(out, t.ID)
		}
	}
	return out
}

// pickBar takes the message box's place while messages are being picked.
func (c *chatState) pickBar(ctx context.Context) h.Node {
	return h.Div(h.If(c.cut.pick.Get, func(ctx context.Context) h.Node {
		none := func(t *rx.Track) bool { return len(c.cut.picks.Get(t)) == 0 }
		return h.Div(chatBox.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Selected messages"),
			h.P(chatSay.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
				if n := len(c.cut.picks.Get(t)); n > 0 {
					return count(n, "message") + " selected"
				}
				return "Tick the messages you want to delete."
			})),
			h.Div(chatTools.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Variant: kit.Danger, Common: kit.Common{Disabled: none}, OnClick: func() { c.askCut(c.conv, c.cut.picks.Peek()) }}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Select all between"), Variant: kit.Secondary, Common: kit.Common{Disabled: func(t *rx.Track) bool {
					l := c.cut.picks.Get(t)
					return len(between(c.turns.Get(t), l)) == len(l)
				}}, OnClick: func() { c.cut.picks.Set(between(c.turns.Peek(), c.cut.picks.Peek())) }}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Cancel"), Variant: kit.Ghost, OnClick: func() { c.stopPicking(); c.focusBox(c.ctx) }})))
	}))
}

// ---- Asking and deleting -------------------------------------------------------------

// askCut finds out what goes with the messages, and asks.
func (c *chatState) askCut(conv string, ids []string) {
	in := ChatCutIn{Conv: conv, IDs: ids}
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		info, err := ChatCutting.Call(ctx, in)
		if err != nil {
			c.fail(err)
			return
		}
		c.cut.in, c.cut.info = in, info
		c.cut.fate.Set("keep")
		c.cut.open.Set(true)
	})
}

func (c *chatState) cutDialog(ctx context.Context, theme rx.Getter[string]) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{Mode: theme}, // it is drawn outside the page's frame
		Open:   c.cut.open, InitialFocusActionID: "cancel",
		Title: kit.Fn(func(t *rx.Track) string { c.cut.open.Get(t); return cutTitle(c.cut.in, c.cut.info) }),
		Text:  kit.Fn(func(t *rx.Track) string { c.cut.open.Get(t); return cutWarning(c.cut.in, c.cut.info) }),
		Body: func(ctx context.Context) h.Node {
			d := c.cut.info
			if len(d.Canvases) == 0 {
				return h.Div()
			}
			return h.Div(chatForm.Sheet(), h.P(chatLeadIn.Sheet(), h.T(cutMade(c.cut.in, d))),
				kit.RadioGroup(ctx, kit.RadioGroupOpts{Common: kit.Common{AriaLabel: kit.Lit("What to do with the canvases")}, Name: "canvases", Value: c.cut.fate, Layout: kit.RadioCards, Options: []kit.Option{
					{Value: "keep", Label: kit.Lit(oneOrMore(len(d.Canvases), "Keep the canvas", "Keep the canvases")), Description: kit.Lit(oneOrMore(len(d.Canvases), "It stays under Canvases, at the same address.", "They stay under Canvases, at the same addresses."))},
					{Value: "delete", Label: kit.Lit(oneOrMore(len(d.Canvases), "Delete the canvas too", "Delete the canvases too")), Description: kit.Lit(cutLoss(d.Canvases))},
				}}))
		},
		Actions: []widgets.Action{
			{ID: "cancel", Label: kit.Lit("Cancel"), Variant: kit.Secondary},
			{ID: "delete", Label: kit.Lit("Delete"), Variant: kit.Danger, OnClick: c.doCut},
		},
	}})
}

func oneOrMore(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

func cutTitle(in ChatCutIn, d ChatCutInfo) string {
	switch {
	case len(in.IDs) == 0:
		return "Delete this chat?"
	case d.Messages == 1:
		return "Delete this message?"
	}
	return "Delete " + strconv.Itoa(d.Messages) + " messages?"
}

func cutWarning(in ChatCutIn, d ChatCutInfo) string {
	if len(in.IDs) == 0 {
		return "Its messages, files and public links are deleted for good."
	}
	s := oneOrMore(d.Messages, "It is deleted for good.", "They are deleted for good.")
	if d.Versions > 0 {
		s += " So " + oneOrMore(d.Versions, "is 1 other version", "are "+strconv.Itoa(d.Versions)+" other versions") + " of " + oneOrMore(d.Messages, "it.", "them.")
	}
	if d.Links > 0 {
		s += " The public link to this chat is a copy, so it doesn't change. You can turn it off in Settings."
	}
	return s
}

// cutMade names the canvases, up to three of them.
func cutMade(in ChatCutIn, d ChatCutInfo) string {
	who := oneOrMore(d.Messages, "This message", "These messages")
	if len(in.IDs) == 0 {
		who = "This chat"
	}
	var names []string
	for _, a := range d.Canvases {
		names = append(names, "“"+cutText(a.Title, 50)+"”")
	}
	if n := len(names); n > 3 {
		names = append(names[:2], strconv.Itoa(n-2)+" more")
	}
	list := names[len(names)-1]
	if n := len(names); n > 1 {
		list = strings.Join(names[:n-1], ", ") + " and " + list
	}
	return who + " made " + oneOrMore(len(d.Canvases), "a canvas: ", strconv.Itoa(len(d.Canvases))+" canvases: ") + list + "."
}

func cutLoss(l []ChatDocRef) string {
	s, shared := "Every version goes, with everything saved in "+oneOrMore(len(l), "it.", "them."), 0
	for _, a := range l {
		if a.Access != "" {
			shared++
		}
	}
	if shared > 0 {
		s += " " + oneOrMore(len(l), "It is", strconv.Itoa(shared)+oneOrMore(shared, " is", " are")) + " shared: the address stops working for everyone."
	}
	return s
}

func (c *chatState) doCut() {
	in, made := c.cut.in, c.cut.info.Canvases
	in.Canvases = c.cut.fate.Peek() == "delete"
	do(c, ChatCut, in, func(th ChatThread) {
		if slices.Contains(in.IDs, c.reading.Peek()) || len(in.IDs) == 0 && in.Conv == c.conv {
			c.stopReading()
		}
		if a := c.rc.PeekQuery("a"); in.Canvases && slices.ContainsFunc(made, func(d ChatDocRef) bool { return d.ID == a }) {
			c.tidy("a", "", "v", "") // before the list changes: it would load again
		}
		c.stopPicking()
		c.reloadShelf()
		if in.Conv == c.conv {
			if len(in.IDs) == 0 {
				c.tidy("c", "", "a", "", "v", "", "m", "")
			} else {
				c.afterCut(th, in.IDs)
			}
		}
		c.refresh()
	})
}

// afterCut shows what is left. What was read next to the gap stays in view.
func (c *chatState) afterCut(th ChatThread, ids []string) {
	near := ""
	for _, t := range c.turns.Peek() {
		if slices.Contains(ids, t.ID) {
			if near != "" {
				break
			}
			continue
		}
		near = t.ID
	}
	end := c.atEnd()
	if slices.Contains(ids, c.rc.PeekQuery("m")) {
		c.tidy("m", "")
	}
	c.show(th)
	c.say(oneOrMore(len(ids), "Message deleted.", strconv.Itoa(len(ids))+" messages deleted."))
	if !end && len(ids) > 1 && near != "" {
		c.told.reveal(c.ctx, near)
	}
	c.focusBox(c.ctx)
}

// ---- A message's address ----------------------------------------------------------------

// messageURL is where a message is: its chat, scrolled to it, with a canvas
// beside it if canvas isn't "".
func messageURL(conv, msg, canvas string) string {
	s := "/chat?"
	if canvas != "" {
		s += "a=" + canvas + "&"
	}
	return s + "c=" + conv + "&m=" + msg
}

// messageLink goes to a message from a canvas.
func (c *chatState) messageLink(d ChatDocRef, msg, label string) h.Node {
	return h.A(chatTabLink.Sheet(), chatUnder.Sheet(), h.Href(messageURL(d.Conv, msg, d.ID)), h.OnClick(func(e h.Event) {
		if plainClick(e) {
			e.PreventDefault()
			c.goToMessage(d, msg)
		}
	}), h.T(label))
}

func (c *chatState) goToMessage(d ChatDocRef, msg string) {
	a := d.ID
	if !wide() {
		a = "" // it would cover the chat
	}
	again := c.rc.PeekQuery("m") == msg
	c.nav("c", d.Conv, "view", "", "m", msg, "a", a, "v", "")
	if again { // the address says so already
		c.seek(msg)
	}
}

// madeBy links a canvas to the messages that made it and last changed it.
func (c *chatState) madeBy(d ChatDocRef) h.Item {
	switch {
	case d.Edited == "" || d.Conv == "":
		return h.Group()
	case d.Made == d.Edited:
		return c.messageLink(d, d.Made, "Where it was made")
	}
	last := d
	last.Conv = d.In
	if d.Made == "" {
		return c.messageLink(last, d.Edited, "Where it last changed")
	}
	return h.Group(c.messageLink(d, d.Made, "Where it was made"), c.messageLink(last, d.Edited, "Where it last changed"))
}

// seek brings a message into view, switching to the branch it is on, and
// marks it for a moment.
func (c *chatState) seek(id string) {
	if c.loaded == "" || c.loaded != c.rc.PeekQuery("c") || c.rc.PeekQuery("view") != "" {
		return // the chat is on its way, and looks for it when it is there
	}
	if !slices.ContainsFunc(c.turns.Peek(), func(t ChatTurn) bool { return t.ID == id }) {
		conv := c.conv
		app.Go(c.ctx, func(ctx context.Context) {
			th, err := ChatShow.Call(ctx, id)
			switch {
			case conv != c.conv:
			case statusOf(err) == 404 || err == nil && th.ID != conv:
				c.say("That message was deleted.")
			case err != nil:
				c.fail(err)
			default:
				c.show(th)
				c.mark(id)
			}
		})
		return
	}
	c.mark(id)
}

func (c *chatState) mark(id string) {
	c.follow = false
	c.told.reveal(c.ctx, id)
	c.cut.found.Set(id)
	if c.cut.unmark != nil {
		c.cut.unmark()
	}
	c.cut.unmark = rx.After(c.ctx, 2600*time.Millisecond, func() {
		if c.cut.found.Peek() == id {
			c.cut.found.Set("")
		}
	})
}

// marks are the attributes of a message that is ticked or was looked for.
func (c *chatState) marks(id string) h.Item {
	flag := func(name string, on func(*rx.Track) bool) h.Item {
		return h.BindAttr(name, func(t *rx.Track) string {
			if on(t) {
				return "yes"
			}
			return ""
		})
	}
	return h.Group(flag("data-found", func(t *rx.Track) bool { return c.cut.found.Get(t) == id }),
		flag("data-picked", func(t *rx.Track) bool { return c.cut.pick.Get(t) && slices.Contains(c.cut.picks.Get(t), id) }))
}

var cutGlobals = []css.GlobalRule{
	css.Global(css.LayerBaseState, `[data-picking="yes"] :is([data-ec="acts"], [data-ec="composer"])`, css.Decls("display: none")),
	css.Global(css.LayerBaseState, `[data-ec="todo-row"][data-state="done"]`, css.Decls("color: var(--fw-fg-soft)")),
	css.Global(css.LayerBaseState, `[data-ec="todo-row"][data-state="done"] > [aria-hidden]`, css.Decls("background: var(--fw-fg); border-color: var(--fw-fg); color: var(--fw-bg)")),
	css.Global(css.LayerBaseState, `[data-ec="todo-row"][data-state="now"]`, css.Decls("font-weight: 600")),
	css.Global(css.LayerBaseState, `[data-ec="todo-row"][data-state="now"] > [aria-hidden]`, css.Decls("border-width: var(--fw-border-width-accent); border-color: var(--fw-fg)")),
	css.Global(css.LayerBaseState, `[data-ec="thread"] article`, css.Decls("border-radius: var(--fw-radius-md)")),
	css.Global(css.LayerBaseState, `[data-ec="thread"] article:is([data-picked="yes"], [data-found="yes"])`, css.Decls("background: color-mix(in srgb, var(--ec-cobalt) 14%, transparent); box-shadow: 0 0 0 0.5rem color-mix(in srgb, var(--ec-cobalt) 14%, transparent)")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-ec="thread"] article`, css.Decls("transition: background-color var(--fw-duration-long) var(--fw-ease-in-out), box-shadow var(--fw-duration-long) var(--fw-ease-in-out)")),
}
