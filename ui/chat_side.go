package ui

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The parts of the chat list: projects with their chats under them, the
// pinned chats and the rest. Each part folds, and chats and projects can be
// dragged, or moved from their menu.

// ---- Folding ------------------------------------------------------------------------------

// folds holds a name for each part that isn't as it starts out: "-chats" for
// a part that is shut, "p:" and its ID for a project that is open.
func (c *chatState) folded(t *rx.Track, name string) bool {
	return slices.Contains(splitIDs(c.folds.Get(t)), name)
}

func (c *chatState) fold(name string, on bool) {
	l := slices.DeleteFunc(splitIDs(c.folds.Peek()), func(s string) bool { return s == name })
	if on {
		l = append(l, name)
	}
	v := strings.Join(l, ",")
	c.folds.Set(v)
	keepFolds(v)
	if id, ok := strings.CutPrefix(name, "p:"); ok && on {
		c.loadProject(id)
	}
}

func (c *chatState) shutTo(t *rx.Track) func(string) bool {
	return func(part string) bool { return c.folded(t, "-"+part) }
}

// plain says that the list shows everything: no search, no archive.
func (c *chatState) plain(t *rx.Track) bool {
	return c.query.Get(t) == "" && c.rc.Query(t, "show") == ""
}

func foldMark(open func(*rx.Track) bool) h.Item {
	return h.Span(chatFoldMark.Sheet(), h.Attr("aria-hidden", "true"), h.BindAttr("data-open", func(t *rx.Track) string { return strconv.FormatBool(open(t)) }), h.T("›"))
}

// foldHead is the heading of a part, which folds it.
func (c *chatState) foldHead(label, part string, more ...h.Item) h.Node {
	open := func(t *rx.Track) bool { return !c.folded(t, "-"+part) }
	return h.Div(append([]h.Item{chatRowBox.Sheet(), chatFoldHead.Sheet(), h.Attr("data-ec", "chat-row"), h.H2(chatFoldName.Sheet(), h.Button(chatFold.Sheet(), h.Attr("data-ec", "fold"), h.Attr("type", "button"),
		h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(open(t)) }), h.OnClick(func(h.Event) { c.fold("-"+part, open(rx.Untracked())) }), foldMark(open), h.T(label)))}, more...)...)
}

// ---- Projects -------------------------------------------------------------------------------

// sideProjects is how many projects the list shows before the rest is folded
// away, and sideChats how many of a project's chats.
const (
	sideProjects = 12
	sideChats    = 8
)

func (c *chatState) loadProject(id string) {
	app.Go(c.ctx, func(ctx context.Context) {
		l, err := ChatList.Call(ctx, ChatListIn{Project: id, Placed: true, Limit: listPage})
		if err != nil {
			return // the next change asks again
		}
		c.shelved.Update(func(m map[string]ChatListed) map[string]ChatListed {
			m = maps.Clone(m)
			m[id] = l
			return m
		})
	})
}

// loadProjects reloads the open ones.
func (c *chatState) loadProjects() {
	for _, name := range splitIDs(c.folds.Peek()) {
		if id, ok := strings.CutPrefix(name, "p:"); ok {
			c.loadProject(id)
		}
	}
}

// projectNames changes when what a menu of projects lists does.
func (c *chatState) projectNames(t *rx.Track) string {
	var b strings.Builder
	for _, p := range c.shelf.Get(t).Projects {
		if !p.Archived {
			b.WriteString(p.ID + p.Name + "\x00")
		}
	}
	return b.String()
}

// shelfProjects are the projects in the list, the pinned ones first.
func shelfProjects(l ChatLibrary) []ChatProject {
	var top, rest []ChatProject
	for _, p := range l.Projects {
		switch {
		case p.Archived:
		case p.Pinned:
			top = append(top, p)
		default:
			rest = append(rest, p)
		}
	}
	return append(top, rest...)
}

func (c *chatState) sideProjects(ctx context.Context) h.Node {
	all := rx.New(false)
	list := func(t *rx.Track) []ChatProject {
		l := shelfProjects(c.shelf.Get(t))
		if len(l) > sideProjects+1 && !all.Get(t) {
			l = l[:sideProjects]
		}
		return l
	}
	same := func(a, b ChatProject) bool {
		return a.Name == b.Name && a.Icon == b.Icon && a.Hue == b.Hue && a.Pinned == b.Pinned
	}
	add := kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New project"), IconOnly: true, Icon: "+", Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
		c.askFor("New project", "Name", "", "Create", func(name string) {
			do(c, ChatSaveProject, ChatProject{Name: name}, func(id string) { c.fold("-projects", false); c.fold("p:"+id, true); c.reloadShelf() })
		})
	}})
	return h.Div(h.If(func(t *rx.Track) bool { return c.plain(t) && c.shelf.Get(t).Projects != nil }, func(ctx context.Context) h.Node {
		return h.Section(h.Attr("aria-label", "Projects"), h.Attr("data-ec", "side-projects"), c.foldHead("Projects", "projects", add),
			h.Div(h.If(func(t *rx.Track) bool { return !c.folded(t, "-projects") }, func(ctx context.Context) h.Node {
				return h.Div(h.Ul(chatShelfList.Sheet(), h.ForSlice(list, func(p ChatProject) string { return p.ID }, same, func(ctx context.Context, item rx.Read[ChatProject], _ rx.Read[int]) h.Node {
					id := item.Peek().ID
					return h.Li(h.Div(h.Key(func(t *rx.Track) string {
						p := item.Get(t)
						return projectName(p) + "\x00" + p.Hue + strconv.FormatBool(p.Pinned)
					}, func(ctx context.Context, _ string) h.Node { return c.sideProject(ctx, item.Peek()) })), h.Div(h.If(func(t *rx.Track) bool { return c.folded(t, "p:"+id) }, func(ctx context.Context) h.Node { return c.sideChats(ctx, id) })))
				})),
					h.Div(h.If(func(t *rx.Track) bool { return len(shelfProjects(c.shelf.Get(t))) > len(list(t)) }, func(ctx context.Context) h.Node {
						return c.small(ctx, "All "+strconv.Itoa(len(shelfProjects(c.shelf.Peek())))+" projects", func() { all.Set(true) })
					})),
					h.Div(h.If(func(t *rx.Track) bool { return len(shelfProjects(c.shelf.Get(t))) == 0 }, func(context.Context) h.Node {
						return h.P(chatHint.Sheet(), h.T("Keep chats about one thing together."))
					})))
			})))
	}))
}

// sideProject is a project's own row.
func (c *chatState) sideProject(ctx context.Context, p ChatProject) h.Node {
	open := func(t *rx.Track) bool { return c.folded(t, "p:"+p.ID) }
	name := projectName(p)
	return h.Div(chatRowBox.Sheet(), chatShelfRow.Sheet(), h.Attr("data-ec", "chat-row"), h.Attr("data-project", p.ID), c.movable(moving{ID: p.ID, Group: "projects"}), c.dropHere("projects", p.ID),
		h.Button(chatFold.Sheet(), h.Attr("data-ec", "fold"), h.Attr("type", "button"), h.Attr("aria-label", "Chats in "+name), h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(open(t)) }),
			h.OnClick(func(h.Event) { c.fold("p:"+p.ID, !open(rx.Untracked())) }), foldMark(open)),
		h.A(chatLink.Sheet(), hueOf(p.Hue), h.Href("/chat?view=project&p="+p.ID), h.BindAttr("aria-current", func(t *rx.Track) string {
			if c.rc.Query(t, "p") == p.ID && (c.rc.Query(t, "view") == "project" || c.rc.Query(t, "view")+c.rc.Query(t, "c") == "") {
				return "page"
			}
			return ""
		}), h.OnClick(func(e h.Event) {
			if plainClick(e) {
				e.PreventDefault()
				c.drawer.Set(false)
				c.fold("p:"+p.ID, true)
				c.nav("c", "", "m", "", "view", "project", "a", "", "v", "", "s", "", "p", p.ID, "temp", "")
			}
		}), h.T(name)),
		widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Options for the project " + p.Name), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: c.projectMenu(p)}))
}

func (c *chatState) projectMenu(p ChatProject) []widgets.MenuEntry {
	edit := func(in ChatEditIn) func() {
		in.ID = p.ID
		return func() { do(c, ChatEdit, in, func(struct{}) { c.reloadShelf(); c.loadProject(p.ID) }) }
	}
	step := func(by int) func() {
		return func() {
			l := shelfProjects(c.shelf.Peek())
			i := slices.IndexFunc(l, func(o ChatProject) bool { return o.ID == p.ID })
			if j := i + by; i >= 0 && j >= 0 && j < len(l) {
				edit(ChatEditIn{Do: "place", Value: "projects", By: map[int]string{-1: "before:", 1: "after:"}[by] + l[j].ID})()
			}
		}
	}
	pin := "Pin to the top"
	if p.Pinned {
		pin = "Unpin"
	}
	return []widgets.MenuEntry{{Label: kit.Lit("New chat here"), OnSelect: func() { c.newChat("p", p.ID) }},
		{Label: kit.Lit("Rename"), OnSelect: func() {
			c.askFor("Rename the project", "Name", p.Name, "Rename", func(name string) {
				p.Name = name
				do(c, ChatSaveProject, p, func(string) { c.reloadShelf() })
			})
		}},
		{Label: kit.Lit(pin), OnSelect: edit(ChatEditIn{Do: "pinproject", On: !p.Pinned})},
		{Label: kit.Lit("Move up"), OnSelect: step(-1)}, {Label: kit.Lit("Move down"), OnSelect: step(1)},
		{Label: kit.Lit("Put the latest chats first"), OnSelect: edit(ChatEditIn{Do: "unplace"})},
		{Separator: true}, {Label: kit.Lit("Archive"), OnSelect: edit(ChatEditIn{Do: "archiveproject", On: true})}}
}

// sideChats are the chats under a project.
func (c *chatState) sideChats(ctx context.Context, project string) h.Node {
	group, whole := "project:"+project, rx.New(c.whole[project])
	rows := func(t *rx.Track) []chatRow {
		var out []chatRow
		for _, it := range c.shelved.Get(t)[project].Items {
			out = append(out, chatRow{Item: it, Group: group})
		}
		spots(out)
		if len(out) > sideChats+1 && !whole.Get(t) {
			out = out[:sideChats]
		}
		return out
	}
	left := func(t *rx.Track) int { return len(c.shelved.Get(t)[project].Items) - len(rows(t)) }
	return h.Div(chatShelfChats.Sheet(), h.Attr("role", "group"), h.Attr("data-ec", "side-chats"), h.Attr("aria-label", "Chats in this project"),
		h.Div(h.ForSlice(rows, chatRow.KeyString, func(a, b chatRow) bool { return true }, func(ctx context.Context, item rx.Read[chatRow], _ rx.Read[int]) h.Node {
			return c.row(ctx, item.Peek())
		})),
		h.Div(h.If(func(t *rx.Track) bool { l, ok := c.shelved.Get(t)[project]; return ok && len(l.Items) == 0 }, func(ctx context.Context) h.Node {
			return h.Div(c.dropHere(group, ""), h.P(chatHint.Sheet(), h.T("No chats yet. Drag one here, or use “Move to” in its menu.")))
		})),
		h.Div(h.If(func(t *rx.Track) bool { return left(t) > 0 }, func(ctx context.Context) h.Node {
			return c.small(ctx, "Show "+strconv.Itoa(left(rx.Untracked()))+" more", func() { c.whole[project] = true; whole.Set(true) })
		})),
		h.Div(h.If(func(t *rx.Track) bool { return whole.Get(t) && c.shelved.Get(t)[project].More }, func(ctx context.Context) h.Node {
			return c.small(ctx, "Search the older ones", func() { c.drawer.Set(false); c.nav("view", "chats", "a", "", "v", "") })
		})))
}

// ---- Moving -----------------------------------------------------------------------------------

// moving is a chat or a project on its way: what it is, and the part of the
// list it comes from.
type moving struct{ ID, Group string }

// movable lets a row be dragged. Its link is what the browser drags, so this
// works in every browser without saying what the drag carries.
func (c *chatState) movable(m moving) h.Item {
	if m.Group == "" || m.ID == "" {
		return h.Group()
	}
	return h.Group(h.OnDragStart(func(h.Event) { c.drag.Set(m) }), h.On("dragend", func(h.Event) { c.drag.Set(moving{}); c.over.Set("") }))
}

// lands says whether what is being dragged can be put on a row of a group:
// next to it, or in it.
func lands(m moving, group, id string) (next, in bool) {
	kind, project, _ := strings.Cut(m.Group, ":")
	switch {
	case m.ID == "" || m.ID == id && m.Group == group:
		return
	case m.Group == "projects":
		return group == "projects" && id != "", false
	case group == "projects": // into the project
		return false, id != "" && (kind != "project" || project != id)
	case group == "chats":
		return false, m.Group != "chats"
	}
	return id != "", id == ""
}

// dropHere lets a row take what is dropped on it.
func (c *chatState) dropHere(group, id string) h.Item {
	if group == "" {
		return h.Group()
	}
	ref, key := &h.ElRef{}, group+"\x00"+id
	where := func(e h.Event) string {
		next, in := lands(c.drag.Peek(), group, id)
		switch r := ref.BoundingRect(); {
		case next && e.ClientY() > r.Top+r.Height/2:
			return "after"
		case next:
			return "before"
		case in:
			return "in"
		}
		return ""
	}
	return h.Group(h.Ref(ref), h.BindAttr("data-drop", func(t *rx.Track) string {
		if k, side, ok := strings.Cut(c.over.Get(t), "\x01"); ok && k == key {
			return side
		}
		return ""
	}), h.OnDragOver(func(e h.Event) {
		side := where(e)
		if side == "" {
			return
		}
		e.PreventDefault()
		e.StopPropagation()
		now := key + "\x01" + side
		if c.over.Peek() == now {
			return
		}
		c.over.Set(now)
		if name := "p:" + id; group == "projects" && side == "in" && !c.folded(rx.Untracked(), name) { // held over a shut project, it opens
			rx.After(c.ctx, 700*time.Millisecond, func() {
				if c.over.Peek() == now {
					c.fold(name, true)
				}
			})
		}
	}), h.On("drop", func(e h.Event) {
		side, m := where(e), c.drag.Peek()
		if side == "" {
			return
		}
		e.PreventDefault()
		e.StopPropagation()
		c.drag.Set(moving{})
		c.over.Set("")
		c.put(m, group, id, side)
	}))
}

// put carries out a move.
func (c *chatState) put(m moving, group, id, side string) {
	in := ChatEditIn{Do: "place", ID: m.ID, Value: group}
	if side != "in" {
		in.By = side + ":" + id
	}
	switch {
	case group == "projects" && m.Group != "projects":
		in = ChatEditIn{Do: "move", ID: m.ID, Value: id}
	case group == "chats" && m.Group == "pinned":
		in = ChatEditIn{Do: "pin", ID: m.ID}
	case group == "chats":
		in = ChatEditIn{Do: "move", ID: m.ID}
	}
	c.edit(in)()
}

// placeMenu adds the ways to move a chat about in its part of the list.
func (c *chatState) placeMenu(r chatRow, items []widgets.MenuEntry) []widgets.MenuEntry {
	if r.Group == "" || r.Group == "chats" || r.Spot == "only" {
		return items
	}
	step := func(by int) func() {
		return func() {
			var ids []string
			if project, ok := strings.CutPrefix(r.Group, "project:"); ok {
				for _, it := range c.shelved.Peek()[project].Items {
					ids = append(ids, it.ID)
				}
			} else {
				for _, it := range c.items.Peek() {
					if it.Pinned {
						ids = append(ids, it.ID)
					}
				}
			}
			if i := slices.Index(ids, r.Item.ID); i >= 0 && i+by >= 0 && i+by < len(ids) {
				c.edit(ChatEditIn{Do: "place", ID: r.Item.ID, Value: r.Group, By: map[int]string{-1: "before:", 1: "after:"}[by] + ids[i+by]})()
			}
		}
	}
	var ways []widgets.MenuEntry
	if r.Spot != "first" {
		ways = append(ways, widgets.MenuEntry{Label: kit.Lit("Move up"), OnSelect: step(-1)})
	}
	if r.Spot != "last" {
		ways = append(ways, widgets.MenuEntry{Label: kit.Lit("Move down"), OnSelect: step(1)})
	}
	at := slices.IndexFunc(items, func(e widgets.MenuEntry) bool { return e.Children != nil })
	return slices.Insert(slices.Clone(items), at+1, ways...)
}
