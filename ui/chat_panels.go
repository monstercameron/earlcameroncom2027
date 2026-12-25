package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The panels that take the conversation's place: projects, canvases,
// skills, tasks and settings.

func panelTitle(v string) string {
	switch v {
	case "search":
		return "Search"
	case "chats":
		return "All chats"
	case "project":
		return "Project"
	case "projects":
		return "Projects"
	case "documents":
		return "Canvases"
	case "skills":
		return "Skills"
	case "tasks":
		return "Tasks"
	case "calendar":
		return "Calendar"
	case "notebook":
		return "Notebook"
	case "study":
		return "Study"
	case "memory":
		return "Memory"
	case "files":
		return "Files"
	case "settings":
		return "Settings"
	}
	return "Chat"
}

func (c *chatState) panel(ctx context.Context, view string) h.Node {
	c.panelList = nil
	var body func(context.Context, ChatLibrary) h.Node
	needs := func(l ChatLibrary) any { return l }
	projects := func(l ChatLibrary) (out []string) {
		for _, p := range l.Projects {
			out = append(out, p.ID, projectName(p), strconv.FormatBool(p.Alone))
		}
		return
	}
	switch view {
	case "search", "chats":
		show := c.search
		if view == "chats" {
			show = c.manage
		}
		return h.Div(problem(c.problem), h.P(chatSay.Sheet(), h.Attr("role", "status"), h.Text(c.notice.Get)), show(ctx))
	case "project":
		body, needs = c.project, func(l ChatLibrary) any { // not everything: what is typed there would go
			id := c.rc.PeekQuery("p")
			return []any{l.Projects, slices.DeleteFunc(slices.Clone(l.Docs), func(d ChatDocRef) bool { return d.Project != id }), slices.DeleteFunc(slices.Clone(l.Tasks), func(t ChatTask) bool { return t.Project != id })}
		}
	case "projects":
		body = c.projects
	case "documents":
		body = c.documents
	case "skills":
		body = c.skills
	case "tasks":
		body = c.tasks
	case "calendar":
		body, needs = c.calendar, func(l ChatLibrary) any { return []any{l.Google.Calendar, l.Google.Ended} }
	case "notebook":
		body, needs = c.notebook, func(ChatLibrary) any { return nil } // it looks for itself, so that forms stay
	case "study":
		body, needs = c.study, func(l ChatLibrary) any { return l.Prefs.Look["study"] }
	case "memory":
		body, needs = c.memory, func(l ChatLibrary) any { return []any{projects(l), l.Prefs.Memory, l.Prefs.NoNotes} }
	case "files":
		body, needs = c.stored, func(l ChatLibrary) any { return projects(l) }
	case "settings":
		return c.settings(ctx)
	default:
		return h.P(h.T("There's nothing here. "), c.small(ctx, "Back to chat", func() { c.nav("view", "") }))
	}
	return h.Div(problem(c.problem), h.P(chatSay.Sheet(), h.Attr("role", "status"), h.Text(c.notice.Get)), c.onShelf(needs, body))
}

// onShelf redraws a panel when what it needs of the library changes, and
// only then: a redraw empties the forms and finders in it.
func (c *chatState) onShelf(needs func(ChatLibrary) any, body func(context.Context, ChatLibrary) h.Node) h.Node {
	return h.Div(h.Key(func(t *rx.Track) string {
		b, _ := json.Marshal(needs(c.shelf.Get(t)))
		return string(b)
	}, func(ctx context.Context, _ string) h.Node { return body(ctx, c.shelf.Peek()) }))
}

// remove asks first, then deletes something from the shelf.
func (c *chatState) remove(ctx context.Context, kind, id, question string) h.Node {
	asking := rx.New(false)
	return h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
		return c.confirm(ctx, question, func() { asking.Set(false) }, func() { c.drop(kind, id) })
	}, func(ctx context.Context) h.Node { return c.small(ctx, "Delete", func() { asking.Set(true) }) }))
}

func (c *chatState) drop(kind, id string) {
	do(c, ChatEdit, ChatEditIn{Do: "remove", ID: id, Value: kind}, func(struct{}) { c.reloadShelf() })
}

type field struct {
	label, hint string
	value       *rx.Signal[string]
	rows        int // 0 is one line
}

func (c *chatState) fields(ctx context.Context, fs ...field) h.Item {
	items := []h.Item{}
	for _, f := range fs {
		items = append(items, kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(f.label), Name: strings.ToLower(strings.ReplaceAll(f.label, " ", "-")), Value: f.value,
			Multiline: f.rows > 0, Rows: f.rows, AutoGrow: f.rows > 0, Common: kit.Common{Description: kit.Lit(f.hint)}}))
	}
	return h.Group(items...)
}

func (c *chatState) save(ctx context.Context, label string, fn func()) h.Node {
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), OnClick: fn, Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})
}

// fold is a form under a heading, closed until wanted.
func fold(ctx context.Context, title string, open bool, body func(context.Context) h.Node) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Lit(title), Body: body, Open: open, Common: quiet})
}

// fromWeb asks for an address and has the server read it.
func (c *chatState) fromWeb(title, hint string, in ChatSourceIn, add func(ChatFile)) {
	c.pop.show(title, func(ctx context.Context) h.Node {
		addr, busy := rx.New(""), rx.New(false)
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Address", hint, addr, 0}), h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			if busy.Get(t) {
				return "Reading it…"
			}
			return "Add it"
		}), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() {
			in.URL = strings.TrimSpace(addr.Peek())
			if busy.Peek() || in.URL == "" {
				return
			}
			busy.Set(true)
			app.Go(c.ctx, func(ctx context.Context) {
				defer busy.Set(false)
				f, err := ChatKeepSource.Call(ctx, in)
				c.pop.open.Set(false)
				if err != nil {
					c.fail(err)
					return
				}
				add(f)
			})
		}})))
	})
}

// addRepo adds a public Git repository to a project, or to a message.
func (c *chatState) addRepo(project string, add func(ChatFile)) {
	c.fromWeb("Add a Git repository", "A public one on GitHub, GitLab, Codeberg or Bitbucket, or a folder in it, such as github.com/owner/name/tree/main/docs.", ChatSourceIn{Project: project, Repo: true}, add)
}

func (c *chatState) shelfFiles(ctx context.Context, kind, id string, files []ChatFile) h.Node {
	items := []h.Item{chatFiles.Sheet()}
	for _, f := range files {
		busy := rx.New(false)
		items = append(items, h.Li(chatChip.Sheet(), c.fileChip(f, func() []ChatFile { return files }), h.WhenItem(f.From != "" && kind == "project", kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			if busy.Get(t) {
				return "Updating…"
			}
			return "Update"
		}), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Update " + f.Name)}, OnClick: func() {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			app.Go(c.ctx, func(ctx context.Context) {
				defer busy.Set(false)
				if _, err := ChatKeepSource.Call(ctx, ChatSourceIn{Project: id, Again: f.ID}); err != nil {
					c.fail(err)
					return
				}
				c.reloadShelf()
				c.say(f.Name + " is up to date.")
			})
		}})), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Remove " + f.Name), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost,
			Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { c.drop(kind+"file:"+id, f.ID) }})))
	}
	source := func() {
		c.popWide.show("Add text", func(ctx context.Context) h.Node {
			name, text := rx.New(""), rx.New("")
			return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", name, 0}, field{"Text", "Paste or write what Glimmer should know.", text, 10}), h.Div(c.save(ctx, "Add it", func() {
				do(c, ChatKeepSource, ChatSourceIn{Project: id, Name: name.Peek(), Text: text.Peek()}, func(ChatFile) { c.popWide.open.Set(false); c.reloadShelf() })
			})))
		})
	}
	page := func() {
		c.fromWeb("Add a web page", "Its text is kept as it is now. “Update” reads it again.", ChatSourceIn{Project: id}, func(ChatFile) { c.reloadShelf() })
	}
	repo := func() { c.addRepo(id, func(ChatFile) { c.reloadShelf() }) }
	return h.Div(chatForm.Sheet(), h.H3(chatSub.Sheet(), h.T("Files")), h.Ul(items...), h.Div(chatActs.Sheet(), chatLeft.Sheet(),
		h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("multiple", ""), device.BindFiles(func(f []device.File) {
			c.attach(f, map[string]string{kind: id}, func(ChatFile) { c.reloadShelf() })
		})), cue("plus")(ctx), h.Span(h.Text(func(t *rx.Track) string {
			if c.upload.Get(t) > 0 {
				return "Adding…"
			}
			return "Add files"
		}))),
		h.WhenItem(canPickFolder(), c.small(ctx, "Add a folder", func() {
			pickFolder(c.ctx, func(d folder) { c.attachFolder(d, map[string]string{kind: id}, func(ChatFile) { c.reloadShelf() }) })
		})),
		c.small(ctx, "From your files", func() {
			c.pickFile("Your files", "Add", func(f ChatFile) {
				do(c, ChatEdit, ChatEditIn{Do: "put", ID: f.ID, Value: kind + ":" + id}, func(struct{}) { c.reloadShelf() })
			})
		}), h.WhenItem(kind == "project", c.small(ctx, "Add text", source)), h.WhenItem(kind == "project", c.small(ctx, "Add a web page", page)), h.WhenItem(kind == "project", c.small(ctx, "Add a Git repository", repo))))
}

// ---- Projects, skills, documents -----------------------------------------------------------

// snippets lists and edits named texts: prompts and writing styles.
func (c *chatState) snippets(ctx context.Context, kind, word string, l []ChatSnippet) h.Node {
	form := func(ctx context.Context, s ChatSnippet) h.Node {
		name, text := rx.New(s.Name), rx.New(s.Text)
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", name, 0}, field{"Text", "", text, 3}), h.Div(chatActs.Sheet(), c.save(ctx, "Save "+word, func() {
			do(c, ChatSaveSnippet, ChatSnippet{Kind: kind, ID: s.ID, Name: name.Peek(), Text: text.Peek()}, func(string) { c.reloadShelf(); c.say("Saved.") })
		})))
	}
	items := []h.Item{fold(ctx, "New "+word, false, func(ctx context.Context) h.Node { return form(ctx, ChatSnippet{}) })}
	for _, s := range l {
		items = append(items, fold(ctx, s.Name, false, func(ctx context.Context) h.Node {
			return h.Div(chatForm.Sheet(), form(ctx, s), c.remove(ctx, kind, s.ID, "Delete this "+word+"?"))
		}))
	}
	return h.Div(items...)
}

func (c *chatState) documents(ctx context.Context, l ChatLibrary) h.Node {
	if len(l.Docs) == 0 {
		return h.P(chatLead.Sheet(), h.T("Documents, web pages, drawings and programs that Glimmer writes are kept here, each at its own address. Ask for one in a chat: “write a one-page plan for…”, or “make a web page that…”."))
	}
	q, kind, sort := rx.New(""), rx.New(""), rx.New("new")
	picking, picks, asking := rx.New(false), rx.NewEqual([]string{}, never), rx.New(false)
	seen := func(t *rx.Track) []ChatDocRef {
		w, k, by := strings.Fields(strings.ToLower(q.Get(t))), kind.Get(t), sort.Get(t)
		var out []ChatDocRef
		for _, d := range l.Docs {
			name, ok := strings.ToLower(d.Title), k == "" || k == "shared" && d.Access != "" || k == docKind(d.Kind)
			for _, s := range w {
				ok = ok && strings.Contains(name, s)
			}
			if ok {
				out = append(out, d)
			}
		}
		slices.SortStableFunc(out, func(a, b ChatDocRef) int {
			switch by {
			case "old":
				return cmp.Compare(a.At, b.At)
			case "name":
				return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
			}
			return cmp.Compare(b.At, a.At)
		})
		return out
	}
	kinds := []kit.Option{{Value: "", Label: kit.Lit("Everything")}}
	for _, d := range l.Docs {
		k := docKind(d.Kind)
		if !slices.ContainsFunc(kinds, func(o kit.Option) bool { return o.Value == k }) {
			kinds = append(kinds, kit.Option{Value: k, Label: kit.Lit(k)})
		}
	}
	kinds = append(kinds, kit.Option{Value: "shared", Label: kit.Lit("Shared")})
	list := &longList[ChatDocRef]{
		scroll: c.panelTop, items: seen, space: gapDocs.Sheet(),
		key:   func(d ChatDocRef) string { return d.ID },
		same:  func(a, b ChatDocRef) bool { return a == b },
		guess: func(ChatDocRef, float64) float64 { return 128 },
		draw: func(ctx context.Context, row rx.Read[longPart[ChatDocRef]]) h.Node {
			d := row.Peek().Row
			return h.Div(h.IfElse(picking.Get, func(ctx context.Context) h.Node {
				on := rx.New(slices.Contains(picks.Peek(), d.ID))
				return kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit(d.Title + " (" + strings.ToLower(docKind(d.Kind)) + ")"), Checked: on, OnChange: func(v bool) {
					picks.Update(func(l []string) []string {
						l = slices.DeleteFunc(slices.Clone(l), func(o string) bool { return o == d.ID })
						if v {
							l = append(l, d.ID)
						}
						return l
					})
				}})
			}, func(ctx context.Context) h.Node { return c.docRow(ctx, d) }))
		},
	}
	c.panelList = list.scrolled
	none := func(t *rx.Track) bool { return len(picks.Get(t)) == 0 }
	drop := func() {
		ids := picks.Peek()
		app.Go(c.ctx, func(ctx context.Context) {
			for _, id := range ids {
				if _, err := ChatEdit.Call(ctx, ChatEditIn{Do: "remove", ID: id, Value: "canvas"}); err != nil {
					c.fail(err)
					break
				}
			}
			c.reloadShelf()
			c.say(count(len(ids), "canvas") + " deleted.")
		})
	}
	return h.Div(chatStack.Sheet(),
		h.Div(chatActs.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Filter by name"), Name: "filter", Kind: kit.KindSearch, Value: q, Clearable: true}),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Show"), Value: kind, Options: kinds}),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Sort"), Value: sort, Options: []kit.Option{{Value: "new", Label: kit.Lit("Newest first")}, {Value: "old", Label: kit.Lit("Oldest first")}, {Value: "name", Label: kit.Lit("By name")}}})),
		h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
			return c.confirm(ctx, "Delete "+count(len(picks.Peek()), "canvas")+" for good, with everything they saved?", func() { asking.Set(false) }, drop)
		}, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Select"), Variant: kit.Ghost, Pressed: picking.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { picks.Set([]string{}); picking.Set(!picking.Peek()) }}),
				h.Div(chatOut.Sheet(), h.If(picking.Get, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete the selected"), Variant: kit.Danger, OnClick: func() { asking.Set(true) }, Common: kit.Common{Size: kit.SizeSm, Disabled: none}})
				})),
				c.newDocMenu(ctx),
				h.Span(meta.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
					if n := len(picks.Get(t)); n > 0 {
						return strconv.Itoa(n) + " selected"
					}
					return count(len(seen(t)), "canvas")
				})))
		})),
		list.node(ctx))
}

func (c *chatState) docRow(ctx context.Context, d ChatDocRef) h.Node {
	asking := rx.New(false)
	open := func() { c.nav("c", d.Conv, "view", "", "a", d.ID, "v", "") }
	return h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
		return c.confirm(ctx, deleteCanvas(d), func() { asking.Set(false) }, func() { c.drop("canvas", d.ID) })
	}, func(ctx context.Context) h.Node {
		return h.Div(h.Div(chatDocRow.Sheet(),
			h.Button(chatDocCard.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { open() }),
				h.Strong(h.T(d.Title)), h.Span(meta.Sheet(), h.T(docKind(d.Kind)+", "+count(d.N, "version")+", "+shortDate(d.At)+", "+accessLabel(d.Access)))),
			widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Options for " + d.Title), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: []widgets.MenuEntry{
				{Label: kit.Lit("Edit"), OnSelect: func() { c.editNext = d.ID; open() }},
				{Label: kit.Lit(map[bool]string{true: "Unpin", false: "Pin to the list"}[d.Pinned]), OnSelect: func() {
					do(c, ChatEdit, ChatEditIn{Do: "pincanvas", ID: d.ID, On: !d.Pinned}, func(struct{}) { c.reloadShelf() })
				}},
				{Label: kit.Lit("Use in a new chat"), OnSelect: func() {
					do(c, ChatUseCanvas, d.ID, func(f ChatFile) { c.newChat(); rx.After(c.ctx, 300*time.Millisecond, func() { c.addFile(f) }) })
				}},
				{Label: kit.Lit("Open in a tab"), OnSelect: func() { openTab(canvasURL(d.ID, "", 0)) }},
				{Label: kit.Lit("Copy the link"), OnSelect: func() {
					ds.Copy(pageOrigin()+canvasURL(d.ID, "", 0), func(ok bool) {
						if ok {
							c.say("Link copied.")
						}
					})
				}},
				{Separator: true},
				{Label: kit.Lit("Delete"), Tone: widgets.ToneDanger, OnSelect: func() { asking.Set(true) }},
			}})), h.Div(chatActs.Sheet(), chatDocFrom.Sheet(), c.madeBy(d)))
	}))
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if strings.HasSuffix(word, "s") {
		word += "e"
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func shortDate(at int64) string { return time.Unix(at, 0).Format("2 January 2006") }

// ---- Settings ---------------------------------------------------------------------------------

func (c *chatState) settings(ctx context.Context) h.Node {
	return h.Div(problem(c.problem), h.P(chatSay.Sheet(), h.Attr("role", "status"), h.Text(c.notice.Get)), c.onShelf(func(l ChatLibrary) any { return l }, func(ctx context.Context, l ChatLibrary) h.Node {
		head := func(s string) h.Node { return h.H2(chatHead.Sheet(), h.T(s)) }
		shared := []h.Item{chatRows2.Sheet()}
		for _, s := range l.Shares {
			shared = append(shared, h.Li(chatFact.Sheet(), h.A(h.Href("/share/"+s.Token), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(s.Title)), c.small(ctx, "Turn off", func() { c.drop("share", s.Token) })))
		}
		for _, d := range l.Docs {
			if d.Access != "" {
				shared = append(shared, h.Li(chatFact.Sheet(), h.A(h.Href(canvasURL(d.ID, "", 0)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(d.Title+" ("+accessLabel(d.Access)+")")), c.small(ctx, "Turn off", func() {
					do(c, ChatEdit, ChatEditIn{Do: "access", ID: d.ID}, func(struct{}) { c.reloadShelf() })
				})))
			}
		}
		items := []h.Item{chatStack.Sheet(),
			head("How Glimmer answers"), c.personality(ctx, l.Prefs),
			head("How this page looks"), c.looks(ctx, l.Prefs),
			head("Voice"), c.voiceSettings(ctx, l.Prefs),
			head("Memory"), h.P(meta.Sheet(), h.T("What Glimmer remembers about you has a page of its own, where you can correct it, add to it or turn it off.")), h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Open Memory", func() { c.nav("view", "memory") })),
			head("Writing styles"), h.P(meta.Sheet(), h.T("Pick one from Options beside the message box. Concise, Explanatory, Formal and Friendly are built in.")), c.snippets(ctx, "style", "style", l.Styles), c.styleMaker(ctx),
			head("House style"), c.houseStyle(ctx, l.House),
			head("Calendar and mail"), c.google(ctx, l.Google),
			head("Connectors"), h.P(meta.Sheet(), h.T("Connect other apps and data through their MCP server. Glimmer can then use their tools, so add only ones you trust.")), c.connectors(ctx, l.Connectors), c.openSites(ctx, l.Prefs),
			head("Safety"), c.lockdown(ctx),
			head("Your data"),
			h.P(meta.Sheet(), h.T("A backup is everything on this page: chats, files, canvases and what they saved, projects, skills, memories, tasks and settings. Choose it under Import to put it all back, here or on another server. Sign-ins to connectors and to Google are left out.")),
			h.Div(chatActs.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save a backup"), Variant: kit.Secondary, OnClick: func() { c.takeAll("/chat/backup.zip") }}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Export the chats alone"), Variant: kit.Ghost, OnClick: func() { c.takeAll("/chat/export.json") }}),
				h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", ".zip,.json"), device.BindFiles(func(fs []device.File) {
					for _, f := range fs {
						c.say("Importing " + f.Name + "…")
						app.Go(c.ctx, func(ctx context.Context) {
							n, err := ChatImport.Call(ctx, multipart(f), nil, nil)
							if err != nil {
								c.notice.Set("")
								c.fail(err)
								return
							}
							c.say(count(n, "chat") + " imported.")
							c.refresh()
							c.reloadShelf()
						})
					}
				})), cue("plus")(ctx), h.Span(h.T("Import"))),
				c.small(ctx, "Archived chats", func() { c.nav("show", "archived", "p", "", "view", "") })),
			h.P(meta.Sheet(), h.T("To bring your chats from ChatGPT or Claude, ask for a data export in their settings, then import the zip they send you.")),
			h.WhenItem(len(shared) > 1, h.H3(chatSub.Sheet(), h.T("Shared"))), h.WhenItem(len(shared) > 1, h.Ul(shared...)),
			head("Notifications"),
			c.notices(ctx), c.quietHours(ctx, l.Prefs),
			head("Where you are signed in"), c.logins(ctx), fold(ctx, "Sign-ins and failed tries", false, c.tries),
			head("Looking back"), c.lookBack(ctx, l.Prefs),
			head("Use"), c.usage(ctx, l),
			head("Keyboard"), shortcutList(),
		}
		return h.Div(items...)
	}))
}

func (c *chatState) lockdown(ctx context.Context) h.Node {
	on := c.asSaved(ctx, func(p ChatPrefs) bool { return p.Shut })
	return h.Div(chatForm.Sheet(), kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Lockdown"), On: on, OnChange: func(on bool) {
		c.prefs(func(p *ChatPrefs) { p.Shut = on }, map[bool]string{true: "Lockdown is on.", false: "Lockdown is off."}[on])
	}}), h.P(meta.Sheet(), h.T("While it is on, Glimmer can't reach the web, your connectors, your calendar or your mail in any chat or task, and links aren't looked at. So nothing that a file or a page tells it to do can send your words anywhere. Speech is written down and read out on this device, or not at all: many browsers send it to their maker. Notifications still come.")))
}

// lockedDown says so in a new chat, where it explains what Glimmer can't do.
func (c *chatState) lockedDown(ctx context.Context) h.Node {
	return h.Div(h.If(func(t *rx.Track) bool { return c.shelf.Get(t).Prefs.Shut }, func(ctx context.Context) h.Node {
		return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.P(meta.Sheet(), h.T("Lockdown is on: no web, no connectors, no calendar, no mail.")), c.small(ctx, "Change it", func() { c.nav("view", "settings") }))
	}))
}

// openSites are those the owner always lets Glimmer open.
func (c *chatState) openSites(ctx context.Context, p ChatPrefs) h.Node {
	rows := []h.Item{chatRows2.Sheet()}
	for _, s := range strings.Fields(p.Look["sites"]) {
		rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.T(s)), c.small(ctx, "Ask again", func() {
			c.prefs(func(p *ChatPrefs) {
				p.Look["sites"] = strings.Join(slices.DeleteFunc(strings.Fields(p.Look["sites"]), func(v string) bool { return v == s }), " ")
			}, "Glimmer asks before it opens a page there.")
		})))
	}
	if len(rows) == 1 {
		return h.Fragment()
	}
	return h.Div(h.H3(chatSub.Sheet(), h.T("Sites Glimmer opens without asking")), h.Ul(rows...))
}

func (c *chatState) usage(ctx context.Context, l ChatLibrary) h.Node {
	if len(l.Days) == 0 {
		return h.P(meta.Sheet(), h.T("Nothing yet."))
	}
	runs, read, wrote, ms := 0, 0, 0, int64(0)
	ch := &BlogChart{Type: "bar", Title: "Tokens written each day", Series: []BlogChartSeries{{Name: "Tokens"}}}
	for _, d := range l.Days {
		runs, read, wrote, ms = runs+d.Runs, read+d.Read, wrote+d.Wrote, ms+d.Millis
		v := float64(d.Wrote)
		day, _ := time.Parse("2006-01-02", d.Day)
		ch.Labels, ch.Series[0].Values = append(ch.Labels, day.Format("2 Jan")), append(ch.Series[0].Values, &v)
	}
	speed := 0
	if ms > 0 {
		speed = int(int64(wrote) * 1000 / ms)
	}
	return h.Div(h.P(h.T(fmt.Sprintf("In the last 30 days Glimmer (%s) answered %s, read %s tokens and wrote %s, at about %d a second.", l.Model, count(runs, "message"), num(ctx, read), num(ctx, wrote), speed))), chartBlock(ctx, ch))
}

// tries are the times that someone signed in, or gave a wrong password.
func (c *chatState) tries(ctx context.Context) h.Node {
	l := rx.NewEqual([]ChatTry(nil), never)
	app.Go(ctx, func(ctx context.Context) {
		if v, err := ChatTries.Call(ctx, struct{}{}); err == nil {
			l.Set(v)
		}
	})
	return h.Div(h.Attr("data-ec", "tries"), h.Key(func(t *rx.Track) int {
		if l.Get(t) == nil {
			return -1
		}
		return len(l.Get(t))
	}, func(ctx context.Context, n int) h.Node {
		switch n {
		case -1:
			return h.P(meta.Sheet(), h.T("Looking…"))
		case 0:
			return h.P(meta.Sheet(), h.T("There have been none since this list began."))
		}
		wrong := 0
		rows := []h.Item{chatRows2.Sheet()}
		for i, v := range l.Peek() {
			what := "Signed in"
			if !v.OK {
				what = "A wrong password or code"
				wrong++
			}
			if i < 40 {
				rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.Strong(h.T(what)), h.Br(), h.Span(meta.Sheet(), h.T(v.Name+", "+time.Unix(v.At, 0).Format("2 January 2006, 15:04"))))))
			}
		}
		return h.Div(h.P(meta.Sheet(), h.T("If one wasn't you, change your password and sign out everywhere else. Failed tries here: "+strconv.Itoa(wrong)+".")), h.Ul(rows...))
	}))
}

// logins are the devices that are signed in.
func (c *chatState) logins(ctx context.Context) h.Node {
	l := rx.NewEqual([]ChatLogin(nil), never)
	load := func() {
		app.Go(ctx, func(ctx context.Context) {
			if v, err := ChatLogins.Call(ctx, struct{}{}); err == nil {
				l.Set(v)
			}
		})
	}
	load()
	return h.Div(h.Attr("data-ec", "logins"), h.Key(func(t *rx.Track) string {
		s := "?"
		for _, v := range l.Get(t) {
			s += v.ID
		}
		return s
	}, func(ctx context.Context, _ string) h.Node {
		rows := []h.Item{chatRows2.Sheet()}
		for _, v := range l.Peek() {
			about := "Signed in on " + shortDate(v.Since) + ", last used on " + shortDate(v.Seen)
			if v.Mine {
				about = "This device. Signed in on " + shortDate(v.Since)
			}
			rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.Strong(h.T(v.Name)), h.Br(), h.Span(meta.Sheet(), h.T(about))), h.WhenItem(!v.Mine, c.small(ctx, "Sign out", func() {
				do(c, ChatLogout, v.ID, func(struct{}) { c.say(v.Name + " is signed out."); load() })
			}))))
		}
		if len(rows) == 1 {
			return h.P(meta.Sheet(), h.T("Looking…"))
		}
		return h.Div(h.Ul(rows...), h.WhenItem(len(rows) > 2, h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Sign out everywhere else", func() {
			do(c, ChatLogout, "", func(struct{}) { c.say("Only this device is signed in now."); load() })
		}))))
	}))
}
