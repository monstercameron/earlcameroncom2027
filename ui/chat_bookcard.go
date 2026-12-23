package ui

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// A part of the notebook in a reply. It shows the entries as they are now,
// and the owner ticks, adds, changes and deletes them there.

var bookNames = map[string][2]string{cards.KindTodo: {"To-dos", "Add to it"}, cards.KindPlan: {"Plans", "New plan"}, cards.KindTrip: {"Trips", "New trip"}, cards.KindNote: {"Notes", "New note"}, cards.KindJournal: {"Journal", ""}, cards.KindPerson: {"People", "New person"}}

func (c *chatState) bookCard(ctx context.Context, key string, v cards.BookView) h.Node {
	if len(v.IDs) == 1 {
		name := "an entry"
		if len(v.Entries) == 1 {
			name = entryName(v.Entries[0])
		}
		kind := ""
		if len(v.Entries) == 1 {
			kind = v.Entries[0].Kind
		}
		return slip("Your notebook: "+name, hue(bookHue[kind]), h.Attr("data-book", "one"), c.paper(ctx, ChatBookAt{ID: v.IDs[0]}, c.entryPage(true)))
	}
	title, label := v.Title, ""
	if len(v.IDs) > 0 && len(v.Entries) > 0 { // what was just written, by what it is
		var names []string
		same := true
		for _, e := range v.Entries {
			names = append(names, entryName(e))
			same = same && e.Kind == v.Entries[0].Kind
		}
		if same {
			v.Kind = v.Entries[0].Kind
		}
		label = cutText(strings.Join(names, ", "), 120)
	}
	if title == "" {
		title = cmp.Or(v.List, bookNames[v.Kind][0], "In your notebook")
	}
	in := ChatBookIn{IDs: v.IDs, Q: v.Query, List: v.List, Tag: v.Tag, From: v.From, To: v.To, Done: true}
	if v.Kind != "" {
		in.Kinds = []string{v.Kind}
	}
	b := c.entries(ctx, func() ChatBookIn { return in })
	if was := kept(c, "list-"+key, func() *[]cards.Entry { l := v.Entries; return &l }); len(*was) > 0 {
		b.l = *was // until it has looked
		b.n.Set(1)
	}
	editing := rx.New("") // the id of the entry whose form is open, or "new"
	fresh := cards.Entry{Kind: cmp.Or(v.Kind, cards.KindTodo), List: v.List}
	if v.Tag != "" {
		fresh.Tags = []string{v.Tag}
	}
	if fresh.Kind == cards.KindPlan {
		fresh.Day = cmp.Or(v.From, nowDay())
	} else if v.From == v.To {
		fresh.Day = v.From
	}
	list := &h.ElRef{}
	after := func() { b.load(); list.Focus() }
	then := map[string]bool{} // what was done before isn't news
	for _, e := range v.Entries {
		then[e.ID] = true
	}
	since := time.Now().Add(-12 * time.Hour).Unix()

	body := h.Div(h.Ref(list), h.TabIndex(-1), h.Attr("role", "group"), h.Attr("aria-label", title), h.Key(func(t *rx.Track) string {
		n, at := strconv.Itoa(b.n.Get(t)), editing.Get(t)
		if at != "" && at != "new" { // a form stays while the list changes
			n = ""
		}
		return n + "\x00" + at
	}, func(ctx context.Context, _ string) h.Node {
		if b.n.Peek() == 0 {
			return looking()
		}
		*kept(c, "list-"+key, func() *[]cards.Entry { return &[]cards.Entry{} }) = b.l
		l := slices.DeleteFunc(slices.Clone(b.l), func(e cards.Entry) bool { return e.Done != 0 && len(v.IDs) == 0 && (e.Done < since || !then[e.ID]) })
		slices.SortStableFunc(l, func(x, y cards.Entry) int { // what is done goes last
			d := func(e cards.Entry) int { return min(int(e.Done), 1) }
			if v.Kind == cards.KindNote || v.Kind == cards.KindJournal {
				return cmp.Compare(y.Changed, x.Changed)
			}
			return cmp.Or(cmp.Compare(d(x), d(y)), strings.Compare(cmp.Or(x.Due(), "9")+x.Time, cmp.Or(y.Due(), "9")+y.Time), cmp.Compare(x.At, y.At), strings.Compare(x.Title, y.Title))
		})
		rows := []h.Item{chatRows2.Sheet()}
		for _, e := range l[:min(len(l), 200)] {
			if editing.Peek() == e.ID {
				rows = append(rows, h.Li(c.paperForm(ctx, e.ID, func() { editing.Set(""); after() })))
				continue
			}
			menu := widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Options for " + entryName(e)), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Items: []widgets.MenuEntry{
				{Label: kit.Lit("Edit"), OnSelect: func() { editing.Set(e.ID) }},
				{Label: kit.Lit("Open in the notebook"), OnSelect: func() { c.nav("view", "notebook", "k", e.Kind, "e", e.ID, "a", "", "v", "") }},
				{Separator: true},
				{Label: kit.Lit("Delete"), Tone: widgets.ToneDanger, OnSelect: func() {
					c.bookDo(e.ID, "delete", "“"+cutText(entryName(e), 50)+"” is deleted. For 30 days you can put it back, under “Recently deleted” in the notebook.", after, nil)
				}},
			}})
			if e.Kind == cards.KindTodo {
				if e.Done == 0 && e.Due() >= nowDay() { // a list here has no headings with the days
					e.Text = strings.TrimSpace(dayName(e.Due(), nowDay()) + ". " + e.Text)
				}
				if v.List != "" {
					e.List = ""
				}
				rows = append(rows, c.todoRow(ctx, e, nowDay(), after, menu))
				continue
			}
			rows = append(rows, h.Li(chatFact.Sheet(), h.Attr("data-ec", "book-row"), h.Div(c.entryLink(e), h.Div(meta.Sheet(), h.T(entryAbout(e)))), menu))
		}
		if len(l) == 0 {
			return h.P(meta.Sheet(), h.T("There is nothing here."))
		}
		return h.Ul(rows...)
	}))
	add := h.Node(h.Div())
	switch {
	case len(v.IDs) > 0 || v.Query != "" || v.Kind == "" && v.List == "" || v.Kind == cards.KindJournal:
	case fresh.Kind == cards.KindTodo && v.Tag == "":
		add = c.quickTodo(ctx, bookNames[cards.KindTodo][1], v.List == "" && fresh.Day == "", func() cards.Entry { return fresh }, b.load)
	default:
		add = h.Div(h.IfElse(func(t *rx.Track) bool { return editing.Get(t) == "new" }, func(ctx context.Context) h.Node {
			return c.entryForm(ctx, fresh, func(cards.Entry) { editing.Set(""); after() })
		}, func(ctx context.Context) h.Node {
			return h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(bookNames[fresh.Kind][1]), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { editing.Set("new") }}))
		}))
	}
	part := cmp.Or(v.Kind, cards.KindTodo)
	return slip("Your notebook: "+cmp.Or(label, title), hue(bookHue[part]), h.Attr("data-book", "list"), slipTitle(title), body, add,
		h.Div(c.link(h.T("Open the notebook"), "view", "notebook", "k", bookPart(part))))
}

// paperForm is the form of an entry that is in a list, which has only the
// beginning of a long text.
func (c *chatState) paperForm(ctx context.Context, id string, done func()) h.Node {
	var p *ChatBookPaper
	why := rx.New("")
	ready := rx.New(false)
	c.read(ctx, ChatBookAt{ID: id}, func(v ChatBookPaper) { p = &v; ready.Set(true) }, why.Set)
	return h.Div(h.Key(func(t *rx.Track) string { return why.Get(t) + strconv.FormatBool(ready.Get(t)) }, func(ctx context.Context, _ string) h.Node {
		switch {
		case why.Peek() != "":
			return h.P(h.Attr("role", "alert"), h.T(why.Peek()))
		case p == nil:
			return looking()
		}
		return c.entryForm(ctx, p.Entry, func(cards.Entry) { done() })
	}))
}
