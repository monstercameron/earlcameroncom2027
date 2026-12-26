package ui

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The bar above the conversation, and the dialogs the page opens.

// popup is one dialog that shows different things.
type popup struct {
	open  *rx.Signal[bool]
	first *h.ElRef // what has the focus when it opens, if the body uses it
	title string
	body  func(context.Context) h.Node
	n     *rx.Signal[int] // goes up with every show
}

func newPopup() *popup { return &popup{open: rx.New(false), first: &h.ElRef{}, n: rx.New(0)} }

func (p *popup) show(title string, body func(context.Context) h.Node) {
	p.open.Set(false)
	p.title, p.body = title, body
	p.n.Update(func(n int) int { return n + 1 })
	p.open.Set(true)
}

func (p *popup) node(ctx context.Context, theme rx.Getter[string], width widgets.Width) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{Mode: theme}, Open: p.open, InitialFocus: p.first, Width: width, Dismissible: true, CloseOnOutside: width != widgets.WidthFull,
		Title: kit.Fn(func(t *rx.Track) string { p.open.Get(t); return p.title }),
		Body: func(ctx context.Context) h.Node {
			if p.body == nil {
				return h.Div()
			}
			// A dialog that is shown again while it is still closing keeps its
			// old body, so the body changes with the count.
			return h.Div(h.Key(p.n.Get, func(ctx context.Context, _ int) h.Node { return p.body(ctx) }))
		},
	}})
}

// askFor asks for one line of text.
func (c *chatState) askFor(title, label, value, button string, fn func(string)) {
	c.pop.show(title, func(ctx context.Context) h.Node {
		v := rx.New(value)
		done := func() {
			if s := strings.TrimSpace(v.Peek()); s != "" {
				c.pop.open.Set(false)
				fn(s)
			}
		}

		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Name: "answer", Value: v, Common: kit.Common{Attrs: []h.Item{h.Ref(c.pop.first), h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Enter" && !e.IsComposing() {
				e.PreventDefault()
				done()
			}
		})}}}), h.Div(c.save(ctx, button, done)))
	})
}

// lock locks a chat. What was kept of it in the notes can still be read, so
// the owner says what becomes of that.
func (c *chatState) lock(id string) {
	lock := func(after string) {
		c.pop.open.Set(false)
		c.edit(ChatEditIn{Do: "lock", ID: id, On: true})()
		c.say("Locked. It's off the list and opens with your password." + after)
	}
	do(c, ChatNoted, id, func(n int) {
		if n == 0 {
			lock("")
			return
		}
		c.pop.show("Lock this chat", func(ctx context.Context) h.Node {
			return h.Div(chatForm.Sheet(), h.P(h.T(count(n, "passage")+" of this chat "+oneOrMore(n, "is", "are")+" in your notes, which aren't locked.")),
				h.Div(chatActs.Sheet(), chatLeft.Sheet(),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Take " + oneOrMore(n, "it", "them") + " out and lock"), Common: kit.Common{Attrs: []h.Item{h.Ref(c.pop.first), ctaInk.Sheet()}}, OnClick: func() {
						do(c, ChatEdit, ChatEditIn{Do: "unnote", ID: id}, func(struct{}) { lock("") })
					}}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Leave " + oneOrMore(n, "it", "them") + " and lock"), Variant: kit.Secondary, OnClick: func() { lock("") }})))
		})
	})
}

// edit changes one thing about a chat, and reloads the list.
func (c *chatState) edit(in ChatEditIn) func() {
	return func() {
		do(c, ChatEdit, in, func(struct{}) {
			if in.ID == c.conv {
				c.info.Update(func(it ChatItem) ChatItem {
					switch in.Do {
					case "rename":
						it.Title = in.Value
						c.title.Set(in.Value)
					case "pin":
						it.Pinned = in.On
					case "archive":
						it.Archived = in.On
					case "move":
						it.Project = in.Value
					case "place":
						if p, ok := strings.CutPrefix(in.Value, "project:"); ok {
							it.Project = p
						} else {
							it.Pinned = true
						}
					case "lock":
						it.Locked = in.On
					case "keep":
						c.temp.Set(false)
					}
					return it
				})
			}
			c.refresh()
			c.reloadShelf()
		})
	}
}

// chatMenu is what can be done with a chat, from its row or its title.
func (c *chatState) chatMenu(it ChatItem, rename func(), naming func(bool)) []widgets.MenuEntry {
	label := func(on bool, yes, no string) kit.Text {
		if on {
			return kit.Lit(yes)
		}
		return kit.Lit(no)
	}
	move := []widgets.MenuEntry{{Label: kit.Lit("No project"), OnSelect: c.edit(ChatEditIn{Do: "move", ID: it.ID})}}
	for _, p := range c.shelf.Peek().Projects {
		if !p.Archived || p.ID == it.Project {
			move = append(move, widgets.MenuEntry{Label: kit.Lit(p.Name), Radio: true, Checked: rx.Const(p.ID == it.Project), OnSelect: c.edit(ChatEditIn{Do: "move", ID: it.ID, Value: p.ID})})
		}
	}
	move = append(move, widgets.MenuEntry{Separator: true}, widgets.MenuEntry{Label: kit.Lit("A new project…"), OnSelect: func() {
		c.askFor("New project", "Name", "", "Create and move the chat", func(name string) {
			do(c, ChatSaveProject, ChatProject{Name: name}, func(id string) { c.edit(ChatEditIn{Do: "move", ID: it.ID, Value: id})(); c.fold("p:"+id, true) })
		})
	}})
	items := []widgets.MenuEntry{
		{Label: kit.Lit("Rename"), OnSelect: rename},
		{Label: kit.Lit("Find a better name"), OnSelect: func() {
			naming(true)
			c.problem.Set("")
			app.Go(c.ctx, func(ctx context.Context) {
				title, err := ChatName.Call(ctx, it.ID)
				naming(false)
				if err != nil {
					c.fail(err)
					return
				}
				if it.ID == c.conv {
					c.title.Set(title)
				}
				c.refresh()
			})
		}},
		{Label: label(it.Pinned, "Unpin", "Pin"), OnSelect: c.edit(ChatEditIn{Do: "pin", ID: it.ID, On: !it.Pinned})},
		{Label: kit.Lit("Move to"), Children: kids(move)},
		{Label: label(it.Archived, "Unarchive", "Archive"), OnSelect: c.edit(ChatEditIn{Do: "archive", ID: it.ID, On: !it.Archived})},
	}
	if it.Unread {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Mark as read"), OnSelect: c.edit(ChatEditIn{Do: "read", ID: it.ID})})
	}
	if it.Locked {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Remove the lock"), OnSelect: c.edit(ChatEditIn{Do: "lock", ID: it.ID})})
	} else {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Lock"), OnSelect: func() { c.lock(it.ID) }})
	}
	return append(items, widgets.MenuEntry{Separator: true}, widgets.MenuEntry{Label: kit.Lit("Delete"), Tone: widgets.ToneDanger, OnSelect: func() { c.askCut(it.ID, nil) }})
}

func (c *chatState) talking(t *rx.Track) bool { return c.rc.Query(t, "view") == "" }

// trail is the chat's part of the Workspace header that says where one is: the
// conversation, or a panel with the way back to it.
func (c *chatState) trail(ctx context.Context) h.Node {
	talk := c.talking
	return h.Div(chatTitleBox.Sheet(), h.Attr("data-ec", "title-box"),
		h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" {
				c.drawer.Set(false)
			}
		}),
		h.Span(chatOnlyNarrow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Show chats"), IconOnly: true, Leading: cue("panel"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { c.drawer.Set(true) }})),
		h.Span(chatOnlyWide.Sheet(), h.Attr("data-ec", "show-list"), h.BindAttr("data-list", func(t *rx.Track) string { return c.rc.Query(t, "list") }), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Show chats"), IconOnly: true, Leading: cue("panel"), Variant: kit.Ghost,
			OnClick: func() { c.hideList(false) }, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Ref(c.showBtn), h.Attr("title", "Show chats")}}})),
		h.Div(h.If(func(t *rx.Track) bool { v := c.rc.Query(t, "view"); return v != "" && v != "notebook" }, func(ctx context.Context) h.Node {
			return h.Div(wsCrumbs.Sheet(),
				h.Button(wsBack.Sheet(), h.Attr("type", "button"), h.Data("ec", "ws-back"), h.Data("ws-accent", "chat"), h.OnClick(func(h.Event) { c.nav("view", "", "s", "") }),
					cue("arrow-left")(ctx), h.Span(h.Span(ds.SrOnly, h.T("Back to ")), h.T("Chat"))),
				h.Span(wsSlash.Sheet(), h.Attr("aria-hidden", "true"), h.T("/")))
		})),
		h.H1(wsHere.Sheet(), h.Text(func(t *rx.Track) string {
				if v := c.rc.Query(t, "view"); v != "" {
					return panelTitle(v)
				}
				if c.temp.Get(t) {
					return "Temporary chat"
				}
				if s := c.title.Get(t); s != "" {
					return s
				}
				if p := c.projectName(t); p != "" {
					return "New chat in " + p
				}
				return "New chat"
			})),
			h.Div(chatOptionsWrap.Sheet(), h.Attr("data-ec", "chat-options"), h.Key(func(t *rx.Track) string {
				it := c.info.Get(t)
				if it.ID == "" || !talk(t) || c.temp.Get(t) || c.shelf.Get(t).Model == "" { // the menu lists the projects
					return ""
				}
				return strings.Join([]string{it.ID, it.Title, it.Project, strconv.FormatBool(it.Pinned), strconv.FormatBool(it.Archived), strconv.FormatBool(it.Locked), c.projectNames(t)}, "\x00")
			}, func(ctx context.Context, k string) h.Node {
				if k == "" {
					return h.Div()
				}
				it := c.info.Peek()
				items := append([]widgets.MenuEntry{{Label: kit.Lit("Contents"), OnSelect: c.contents}, {Label: kit.Lit("Find in this chat"), OnSelect: c.findHere}}, c.chatMenu(it, func() {
					c.askFor("Rename this chat", "Name", c.title.Peek(), "Rename", func(s string) { c.edit(ChatEditIn{Do: "rename", ID: it.ID, Value: s})() })
				}, func(on bool) {
					if on {
						c.say("Finding a better name…")
					}
				})...)
				return widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Chat options"), Leading: cue("chevron"), IconOnly: true, NoCaret: true, Variant: kit.Ghost, Items: items, Common: kit.Common{Size: kit.SizeSm}})
			})),
	)
}

// acts are the conversation's own controls, in the Workspace header.
func (c *chatState) acts(ctx context.Context) h.Node {
	talk := c.talking
	return h.Div(chatBarActs.Sheet(), h.Attr("data-ec", "chat-bar-acts"),
			h.Div(h.If(func(t *rx.Track) bool { return c.rc.Query(t, "c") != "" && talk(t) && c.temp.Get(t) }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Keep this chat"), Leading: cue("check-circle"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Attr("data-ec", "act-keep")}}, OnClick: func() {
					c.edit(ChatEditIn{Do: "keep", ID: c.conv})()
					c.say("It's an ordinary chat now, and listed with the others.")
				}})
			})),
			h.Div(h.If(func(t *rx.Track) bool { return c.rc.Query(t, "c") != "" && talk(t) }, c.shareMenu)),
			h.Div(h.If(func(t *rx.Track) bool { return c.rc.Query(t, "c") == "" && talk(t) }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Temporary"), Leading: cue("clock"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Attr("data-ec", "act-temp")}}, Pressed: func(t *rx.Track) bool { return c.rc.Query(t, "temp") == "1" }, OnClick: func() {
					if c.rc.PeekQuery("temp") == "1" {
						c.tidy("temp", "")
					} else {
						c.tidy("temp", "1")
					}
				}})
			})),
	)
}

// ---- Sharing and exporting -------------------------------------------------------------

func (c *chatState) shareMenu(ctx context.Context) h.Node {
	return widgets.Popover(ctx, widgets.PopoverOpts{
		Label:      kit.Lit("Share"),
		Leading:    cue("share"),
		Variant:    kit.Secondary,
		Title:      kit.Lit("Share or save this chat"),
		PanelWidth: widgets.PopoverWidthLg,
		Common:     kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Attr("data-ec", "act-share")}},
		Body: func(ctx context.Context) h.Node {
			conv, now, ready := c.conv, rx.New(ChatShared{}), rx.New(false)
			said := rx.New("Copy the link")
			app.Go(ctx, func(ctx context.Context) {
				if s, err := ChatShareOf.Call(ctx, conv); err != nil {
					c.fail(err)
				} else {
					now.Set(s)
					ready.Set(true)
				}
			})
			link := func(s ChatShared) string { return pageOrigin() + "/share/" + s.Token }
			copyIt := func() {
				ds.Copy(link(now.Peek()), func(ok bool) {
					if ok {
						said.Set("Copied")
					} else {
						said.Set("Couldn't copy")
					}
					rx.After(ctx, 2*time.Second, func() { said.Set("Copy the link") })
				})
			}
			make := func() {
				do(c, ChatShare, conv, func(s ChatShared) { now.Set(s); copyIt(); c.reloadShelf() })
			}
			save := func(label string, fn func()) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Secondary, OnClick: fn, Common: kit.Common{Size: kit.SizeSm}})
			}
			as := func(kind string) func() {
				return func() { download("/chat/export." + kind + "?c=" + url.QueryEscape(conv)) }
			}
			return h.Div(chatForm.Sheet(), chatShareBox.Sheet(),
				h.Div(h.Key(func(t *rx.Track) string {
					s := now.Get(t)
					return strconv.FormatBool(ready.Get(t)) + s.Token + strconv.FormatInt(s.At, 10) + strconv.FormatBool(s.Old)
				}, func(ctx context.Context, _ string) h.Node {
					s := now.Peek()
					switch {
					case !ready.Peek():
						return h.P(meta.Sheet(), h.T("Looking…"))
					case s.Token == "":
						return h.Div(chatForm.Sheet(), chatShareBox.Sheet(), h.P(meta.Sheet(), h.T("A public link opens a copy of this chat as it is now, with its pictures and canvases. Your thinking steps and what the tools read stay private.")),
							h.Div(c.save(ctx, "Make a public link", make)))
					}
					note := "Shared as it was on " + time.Unix(s.At, 0).Format("2 January at 15:04") + "."
					if s.Old {
						note += " The chat has gone on since."
					}
					return h.Div(chatForm.Sheet(), chatShareBox.Sheet(), h.P(meta.Sheet(), h.T(note)), h.P(chatAddress.Sheet(), h.TabIndex(0), h.T(link(s))),
						h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(said.Get), OnClick: copyIt, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
							h.WhenItem(s.Old, c.small(ctx, "Update the copy", make)), c.small(ctx, "Open it", func() { openTab("/share/" + s.Token) }),
							c.small(ctx, "Stop sharing", func() {
								do(c, ChatUnshare, conv, func(struct{}) { now.Set(ChatShared{}); c.reloadShelf() })
							})))
				})),
				h.P(chatSub.Sheet(), h.T("Save a copy")),
				h.Div(chatActs.Sheet(), save("Markdown", as("md")), save("Word", as("docx")), save("PDF", as("pdf")), save("Web page", as("html")), save("Print", c.print)))
		}})
}

// print prints the whole conversation, not just what is drawn.
func (c *chatState) print() { printFrom("/chat/print?c=" + url.QueryEscape(c.conv)) }

// ---- Finding one's way in a long chat --------------------------------------------------

func (c *chatState) contents() {
	conv := c.conv
	c.pop.show("Contents", func(ctx context.Context) h.Node {
		parts, ready := rx.NewEqual([]ChatPart{}, never), rx.New(false)
		app.Go(ctx, func(ctx context.Context) {
			if l, err := ChatParts.Call(ctx, conv); err != nil {
				c.fail(err)
			} else {
				parts.Set(l)
			}
			ready.Set(true)
		})
		return h.Div(h.Key(ready.Get, func(ctx context.Context, on bool) h.Node {
			if !on {
				return h.P(meta.Sheet(), h.T("Looking…"))
			}
			items := []h.Item{chatRows2.Sheet()}
			for i, p := range parts.Peek() {
				text := p.Text
				if text == "" {
					text = "(files only)"
				}
				items = append(items, h.Li(h.Button(chatSlashRow.Sheet(), chatWholeRow.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) {
					c.pop.open.Set(false)
					again := c.rc.PeekQuery("m") == p.ID
					c.nav("m", p.ID, "view", "")
					if again {
						c.seek(p.ID)
					}
				}), h.Span(meta.Sheet(), h.T(strconv.Itoa(i+1))), h.Span(h.T(text)))))
			}
			return h.Div(h.P(meta.Sheet(), h.T("Your messages. Pick one to go to it.")), h.Ol(items...))
		}))
	})
}

// ---- Shortcuts ------------------------------------------------------------------------------

var chatShortcuts = [][2]string{
	{"Tab", "Take the suggestion in grey"}, {"→", "Take one word of it"}, {"Ctrl K", "Search chats"}, {"Ctrl Shift F", "Find in this chat"}, {"Ctrl Shift O", "New chat"}, {"Ctrl Shift S", "Hide or show the list"}, {"Shift Esc", "Go to the message box"},
	{"Esc", "Stop the reply (from the message box)"}, {"↑", "Edit your last message (with the box empty)"}, {"Ctrl Shift C", "Copy the last reply"}, {"Ctrl Shift ;", "Copy the last code block"},
	{"/", "Prompts, skills, styles and actions"}, {"@", "Bring in a canvas"}, {"Shift Enter", "New line"}, {"Ctrl P", "Print the whole chat"}, {"Ctrl /", "Show this list"},
}

func shortcutList() h.Node {
	items := []h.Item{chatKeys.Sheet()}
	for _, s := range chatShortcuts {
		items = append(items, h.Dt(h.T(s[0])), h.Dd(h.T(s[1])))
	}
	return h.Dl(items...)
}

func (c *chatState) shortcuts() {
	c.pop.show("Shortcuts", func(context.Context) h.Node { return shortcutList() })
}

// lastReply is the newest finished reply's text, or its last code block.
func (c *chatState) lastReply(code bool) string {
	l := c.turns.Peek()
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].Mine || l[i].Text == "" {
			continue
		}
		if !code {
			return l[i].Text
		}
		if parts := strings.Split(l[i].Text, "```"); len(parts) > 2 {
			last := parts[(len(parts)-1)/2*2-1]
			if _, body, ok := strings.Cut(last, "\n"); ok {
				return body
			}
		}
	}
	return ""
}

func (c *chatState) copyLast(code bool) {
	s := c.lastReply(code)
	if s == "" {
		c.say("There's nothing to copy yet.")
		return
	}
	ds.Copy(s, func(ok bool) {
		if ok {
			c.say("Copied.")
		} else {
			c.say("Couldn't copy.")
		}
	})
}

// editLast opens the owner's last message in its editor.
func (c *chatState) editLast() bool {
	l := c.turns.Peek()
	i := len(l) - 1
	for i >= 0 && !l[i].Mine {
		i--
	}
	if i < 0 || c.live.Peek() {
		return false
	}
	c.told.reveal(c.ctx, l[i].ID)
	c.editing.Set(l[i].ID)
	return true
}

// ---- Suggestions -------------------------------------------------------------------------------

// ideaRow offers messages to send as they are.
func (c *chatState) ideaRow(ctx context.Context, label string, l []string) h.Node {
	items := []h.Item{chatIdeas.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", label), h.Attr("data-ec", "ideas")}
	for _, s := range l {
		items = append(items, h.Button(chatIdea.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) {
			parent := ""
			if t := c.turns.Peek(); len(t) > 0 {
				parent = t[len(t)-1].ID
			}
			c.send(ChatSendIn{Parent: parent, Text: s}, nil)
		}), h.T(s)))
	}
	return h.Div(items...)
}

func (c *chatState) nextIdeas(t *rx.Track) []string {
	l := c.turns.Get(t)
	if c.live.Get(t) || len(l) == 0 || c.shelf.Get(t).Prefs.NoIdeas {
		return nil
	}
	return l[len(l)-1].Ideas
}

// offered are the ideas there are buttons for.
func offered(l []string) []string { return l[:min(len(l), 3)] }

// loadIdeas fetches the ones for a new chat, once.
func (c *chatState) loadIdeas() {
	if len(c.ideas.Peek()) > 0 || c.askedIdeas {
		return
	}
	c.askedIdeas = true
	app.Go(c.ctx, func(ctx context.Context) {
		if l, err := ChatIdeas.Call(ctx, struct{}{}); err == nil {
			c.ideas.Set(l)
		}
	})
}

// ---- The lock -----------------------------------------------------------------------------------

// takeAll downloads something that holds every chat, the locked ones too.
func (c *chatState) takeAll(at string) {
	if c.shelf.Peek().Locked == 0 {
		download(at)
		return
	}
	app.Go(c.ctx, func(ctx context.Context) {
		if _, err := ChatList.Call(ctx, ChatListIn{Locked: true}); err != nil {
			c.unlock(func() { download(at) })
			return
		}
		download(at)
	})
}

func (c *chatState) unlock(then func()) {
	c.pop.show("Open locked chats", func(ctx context.Context) h.Node {
		pw, wrong := rx.New(""), rx.New("")
		try := func() {
			if pw.Peek() == "" {
				return
			}
			wrong.Set("")
			app.Go(c.ctx, func(ctx context.Context) {
				if _, err := ChatUnlock.Call(ctx, pw.Peek()); err != nil {
					wrong.Set(messageOf(err))
					return
				}
				c.pop.open.Set(false)
				c.reloadShelf()
				then()
			})
		}
		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Your password"), Name: "password", Kind: kit.KindPassword, Value: pw,
			Common: kit.Common{Description: kit.Lit("The one you sign in to the site with. They stay open for ten minutes."), Attrs: []h.Item{h.Ref(c.pop.first), h.Attr("autocomplete", "current-password"), h.OnKeyDown(func(e h.Event) {
				if e.Key() == "Enter" {
					e.PreventDefault()
					try()
				}
			})}}}), problem(wrong), h.Div(c.save(ctx, "Unlock", try)))
	})
}

// shutPane says the chat on screen is locked.
func (c *chatState) shutPane(ctx context.Context) h.Node {
	return h.Div(chatEmpty.Sheet(), h.P(chatHello.Sheet(), h.T("This chat is locked.")),
		h.Div(c.save(ctx, "Unlock it", func() { c.unlock(func() { c.shut.Set(false); c.open(c.conv) }) })))
}

// kids are the entries of a nested menu. Choosing one closes the menus around
// it, which GoWebFrameWidgets leaves open. Those that are ticked stay.
func kids(l []widgets.MenuEntry) []widgets.MenuEntry {
	for i, e := range l {
		if e.OnSelect != nil && e.Checked == nil {
			l[i].OnSelect = func() { shutMenus(); e.OnSelect() }
		}
	}
	return l
}
