package ui

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Searching everything, and tidying up many chats at once.

// marked shows a match: what is between \x02 and \x03 stands out.
func marked(s string) h.Item {
	var out []h.Item
	for s != "" {
		before, rest, ok := strings.Cut(s, "\x02")
		out = append(out, h.T(before))
		if !ok {
			break
		}
		hit, after, _ := strings.Cut(rest, "\x03")
		out = append(out, h.Mark(h.T(hit)))
		s = after
	}
	return h.Group(out...)
}

// link goes somewhere in the chat page without loading it again.
func (c *chatState) link(label h.Item, pairs ...string) h.Node {
	return c.linkAs(chatFoundLink.Sheet(), label, pairs...)
}

func (c *chatState) linkAs(look, label h.Item, pairs ...string) h.Node {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	return h.A(look, h.Href("/chat?"+q.Encode()), h.OnClick(func(e h.Event) {
		if plainClick(e) {
			e.PreventDefault()
			c.drawer.Set(false)
			c.nav(append([]string{"c", "", "m", "", "view", "", "a", "", "v", "", "s", "", "p", "", "temp", "", "k", "", "e", ""}, pairs...)...)
		}
	}), label)
}

func (c *chatState) search(ctx context.Context) h.Node {
	q := rx.New(c.rc.PeekQuery("s"))
	found, n := rx.NewEqual(ChatFound{}, never), 0
	asked, got := rx.New(""), 0
	box := &h.ElRef{}
	look := func() {
		n++
		mine, text := n, strings.TrimSpace(q.Peek())
		rx.After(ctx, 200*time.Millisecond, func() {
			if mine != n {
				return
			}
			app.Go(ctx, func(ctx context.Context) {
				f, err := ChatFind.Call(ctx, text)
				if mine != n {
					return
				}
				if err != nil {
					c.fail(err)
					return
				}
				got++
				found.Set(f)
				asked.Set(text + "\x00" + strconv.Itoa(got)) // the list is drawn again for this
			})
		})
	}
	if q.Peek() != "" {
		look()
	}
	if !touchOnly() {
		rx.After(ctx, 80*time.Millisecond, box.Focus)
	}
	return h.Div(chatStack.Sheet(),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Search everything"), Name: "s", Kind: kit.KindSearch, Value: q, Clearable: true, Common: kit.Common{Attrs: []h.Item{h.Ref(box)}, Description: kit.Lit("Chats, what was said in them, your notebook, canvases, projects and files.")},
			OnInput: func(string) { look() }, OnChange: func(s string) { c.tidy("s", s) }}),
		h.Div(h.Attr("aria-live", "polite"), h.Key(asked.Get, func(ctx context.Context, k string) h.Node {
			f := found.Peek()
			q, _, _ := strings.Cut(k, "\x00")
			if q == "" {
				return h.Div()
			}
			items := []h.Item{chatStack.Sheet()}
			add := func(title string, rows []h.Item) {
				if len(rows) > 0 {
					items = append(items, h.Section(h.H2(chatHead.Sheet(), h.T(title)), h.Ul(append([]h.Item{chatRows2.Sheet()}, rows...)...)))
				}
			}
			var rows []h.Item
			for _, v := range f.Chats {
				rows = append(rows, h.Li(chatFound.Sheet(), c.link(h.T(v.Title), "c", v.ID), h.Span(meta.Sheet(), h.T(shortDate(v.At)))))
			}
			add("Chats", rows)
			rows = nil
			for _, v := range f.Hits {
				who := "Glimmer"
				if v.Mine {
					who = "You"
				}
				rows = append(rows, h.Li(chatFound.Sheet(), c.link(h.T(v.Title), "c", v.Conv, "m", v.Msg), h.P(chatSay.Sheet(), h.T(who+": "), marked(v.Match)), h.Span(meta.Sheet(), h.T(shortDate(v.At)))))
			}
			add("Messages", rows)
			rows = nil
			for _, v := range f.Book {
				rows = append(rows, h.Li(chatFound.Sheet(), c.link(h.T(entryName(v)), "view", "notebook", "k", v.Kind, "e", v.ID), h.Span(meta.Sheet(), h.T(entryAbout(v)))))
			}
			add("Notebook", rows)
			rows = nil
			for _, v := range f.Docs {
				rows = append(rows, h.Li(chatFound.Sheet(), c.link(h.T(v.Title), "c", v.Conv, "a", v.ID), h.Span(meta.Sheet(), h.T(docKind(v.Kind)+", "+shortDate(v.At)))))
			}
			add("Canvases", rows)
			rows = nil
			for _, v := range f.Projects {
				rows = append(rows, h.Li(chatFound.Sheet(), c.link(h.T(strings.TrimSpace(v.Icon+" "+v.Name)), "view", "project", "p", v.ID), h.Span(meta.Sheet(), h.T(count(v.Chats, "chat")))))
			}
			add("Projects", rows)
			rows = nil
			for _, v := range f.Files {
				rows = append(rows, h.Li(chatFound.Sheet(), c.fileChip(v, func() []ChatFile { return f.Files })))
			}
			add("Files", rows)
			if len(items) == 1 {
				items = append(items, h.P(h.T("Nothing matches “"+q+"”. Try fewer or other words.")))
			}
			return h.Div(items...)
		})))
}

// manage is every chat, to delete, archive or move many at once.
func (c *chatState) manage(ctx context.Context) h.Node {
	all, ready := rx.NewEqual([]ChatItem{}, never), rx.New(false)
	picks := rx.NewEqual([]string{}, never)
	q, show, asking := rx.New(""), rx.New("open"), rx.New(false)
	load := func() {
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatList.Call(ctx, ChatListIn{Archived: show.Peek() == "archived", Limit: 5000})
			if err != nil {
				c.fail(err)
				return
			}
			all.Set(l.Items)
			picks.Set([]string{})
			ready.Set(true)
		})
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { show.Get(t); load() })
	seen := func(t *rx.Track) []ChatItem {
		var out []ChatItem
		w := strings.Fields(strings.ToLower(q.Get(t)))
		for _, it := range all.Get(t) {
			title, ok := strings.ToLower(it.Title), true
			for _, s := range w {
				ok = ok && strings.Contains(title, s)
			}
			if ok {
				out = append(out, it)
			}
		}
		return out
	}
	bulk := func(what, value, said string) func() {
		return func() {
			ids := picks.Peek()
			do(c, ChatBulk, ChatBulkIn{IDs: ids, Do: what, Value: value}, func(struct{}) {
				asking.Set(false)
				c.say(count(len(ids), "chat") + " " + said + ".")
				if what == "delete" && slices.Contains(ids, c.conv) {
					c.tidy("c", "", "m", "")
				}
				load()
				c.refresh()
				c.reloadShelf()
			})
		}
	}
	none := func(t *rx.Track) bool { return len(picks.Get(t)) == 0 }
	act := func(label string, v kit.Variant, fn func()) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: v, OnClick: fn, Common: kit.Common{Size: kit.SizeSm, Disabled: none}})
	}
	list := &longList[ChatItem]{
		scroll: c.panelTop, items: seen, space: gapChats.Sheet(),
		key:   func(i ChatItem) string { return i.ID },
		same:  func(a, b ChatItem) bool { return a == b },
		guess: func(ChatItem, float64) float64 { return 44 },
		draw: func(ctx context.Context, row rx.Read[longPart[ChatItem]]) h.Node {
			it := row.Peek().Row
			on := rx.New(slices.Contains(picks.Peek(), it.ID))
			rx.Effect(ctx, func(_ context.Context, t *rx.Track) { on.Set(slices.Contains(picks.Get(t), it.ID)) })
			return h.Div(chatFact.Sheet(), kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit(it.Title), Checked: on, OnChange: func(v bool) {
				picks.Update(func(l []string) []string {
					l = slices.DeleteFunc(slices.Clone(l), func(o string) bool { return o == it.ID })
					if v {
						l = append(l, it.ID)
					}
					return l
				})
			}}), h.Span(meta.Sheet(), h.T(shortDate(it.At))))
		},
	}
	c.panelList = list.scrolled
	return h.Div(chatStack.Sheet(),
		h.Div(chatActs.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Filter by name"), Name: "filter", Kind: kit.KindSearch, Value: q, Clearable: true}),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Show"), Value: show, Options: []kit.Option{{Value: "open", Label: kit.Lit("Chats")}, {Value: "archived", Label: kit.Lit("Archived chats")}}})),
		h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
			return c.confirm(ctx, "Delete "+count(len(picks.Peek()), "chat")+" for good? Their canvases are kept.", func() { asking.Set(false) }, bulk("delete", "", "deleted"))
		}, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
				if n := len(picks.Get(t)); n > 0 && n == len(seen(t)) {
					return "Clear"
				}
				return "Select all"
			}), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
				l := seen(rx.Untracked())
				if len(picks.Peek()) == len(l) {
					picks.Set([]string{})
					return
				}
				ids := []string{}
				for _, it := range l {
					ids = append(ids, it.ID)
				}
				picks.Set(ids)
			}}),
				h.Div(h.Key(show.Get, func(ctx context.Context, s string) h.Node {
					if s == "archived" {
						return act("Unarchive", kit.Secondary, bulk("unarchive", "", "unarchived"))
					}
					return act("Archive", kit.Secondary, bulk("archive", "", "archived"))
				})),
				act("Move to a project", kit.Secondary, func() {
					c.pop.show("Move to a project", func(ctx context.Context) h.Node {
						items := []h.Item{chatRows2.Sheet()}
						for _, p := range append([]ChatProject{{Name: "No project"}}, c.shelf.Peek().Projects...) {
							items = append(items, h.Li(h.Button(chatSlashRow.Sheet(), chatWholeRow.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) {
								c.pop.open.Set(false)
								bulk("move", p.ID, "moved")()
							}), h.T(p.Name))))
						}
						return h.Ul(items...)
					})
				}),
				act("Delete", kit.Danger, func() { asking.Set(true) }),
				h.Span(meta.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
					if n := len(picks.Get(t)); n > 0 {
						return strconv.Itoa(n) + " selected"
					}
					return count(len(seen(t)), "chat")
				})))
		})),
		list.node(ctx))
}
