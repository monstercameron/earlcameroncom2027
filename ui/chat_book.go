package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The owner's notebook: a planner, notes, a journal, trips and people. What
// each kind of entry holds is in cards/entry.go, its forms in
// chat_bookforms.go. Glimmer writes in it too, so every list looks again
// when the notebook has changed.

var (
	chatBookTabs = sheet("margin: 0; padding: 0; list-style: none; display: flex; flex-wrap: wrap; gap: 0 var(--fw-space-md); border-block-end: var(--fw-border-width) solid var(--fw-border-strong)")
	chatBookDo   = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-sm); padding-block: 0.3rem; overflow-wrap: anywhere")
	chatBookAdd  = sheet("display: grid; grid-template-columns: minmax(0, 1fr) 11rem auto; align-items: end; gap: var(--fw-space-sm)", "grid-template-columns: minmax(0, 1fr) auto")
	chatBookWide = sheet("grid-column: auto", "grid-column: 1 / -1")
	chatBell     = sheet("position: fixed; z-index: 55; inset-block-start: var(--fw-space-md); inset-inline: 0; margin-inline: auto; inline-size: min(24rem, calc(100vw - 2rem)); display: grid; gap: var(--fw-space-xs); padding: var(--fw-space-md); background: var(--fw-surface); color: var(--fw-fg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); box-shadow: var(--fw-shadow-md); overflow-wrap: anywhere")
)

var chatBookTab = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: block; padding-block: 0.6rem; color: var(--fw-fg-soft); text-decoration: none; border-block-end: var(--fw-border-width-accent) solid transparent; margin-block-end: -1px"),
		css.AttrSel(`[aria-current="page"]`, css.Decls("color: var(--fw-fg); font-weight: 600; border-block-end-color: var(--part)")))
}}

// bookParts are the pages of the notebook, each by the kind it is about.
var bookParts = [][2]string{{cards.KindTodo, "Planner"}, {cards.KindNote, "Notes"}, {cards.KindJournal, "Journal"}, {cards.KindTrip, "Trips"}, {cards.KindPerson, "People"}}

// bookPart is the page that a kind of entry is on.
func bookPart(kind string) string {
	switch kind {
	case cards.KindNote, cards.KindJournal, cards.KindTrip, cards.KindPerson:
		return kind
	}
	return cards.KindTodo // plans too
}

// planDays is how far ahead the planner shows every day.
const planDays = 14

func entryName(e cards.Entry) string {
	if e.Kind != cards.KindJournal {
		return e.Title
	}
	d, err := time.Parse(dayISO, e.Day)
	if err != nil {
		return e.Day
	}
	return d.Format("Monday, 2 January 2006")
}

// entryAbout is a line about an entry, for lists of all kinds.
func entryAbout(e cards.Entry) string {
	l := []string{map[string]string{cards.KindTodo: "To-do", cards.KindPlan: "Plan", cards.KindTrip: "Trip", cards.KindNote: "Note", cards.KindJournal: "Journal", cards.KindPerson: "Person"}[e.Kind]}
	switch e.Kind {
	case cards.KindTodo, cards.KindPlan, cards.KindTrip:
		if e.Done != 0 {
			l = append(l, "done on "+shortDate(e.Done))
		} else if s := e.Says(); s != "" {
			l = append(l, s)
		}
		l = append(l, e.List, e.Where)
	case cards.KindPerson:
		for _, v := range slices.Concat(e.Phones, e.Emails) {
			l = append(l, v.Value)
		}
		l = append(l, e.Work)
	case cards.KindNote, cards.KindJournal:
		l = append(l, cutText(e.Text, 120))
	}
	return strings.Join(slices.DeleteFunc(l, func(s string) bool { return s == "" }), ", ")
}

func nowDay() string { return time.Now().Format(dayISO) }

func addDays(iso string, n int) string {
	d, err := time.Parse(dayISO, iso)
	if err != nil {
		return iso
	}
	return d.AddDate(0, 0, n).Format(dayISO)
}

func (c *chatState) notebook(ctx context.Context, _ ChatLibrary) h.Node {
	at := func(t *rx.Track) [2]string { return [2]string{bookPart(c.rc.Query(t, "k")), c.rc.Query(t, "e")} }
	tabs := []h.Item{chatBookTabs.Sheet()}
	for _, p := range bookParts {
		tabs = append(tabs, h.Li(h.A(chatBookTab.Sheet(), h.Attr("data-ec", "tab"), hue(bookHue[p[0]]), h.Href("/chat?view=notebook&k="+p[0]), h.BindAttr("aria-current", func(t *rx.Track) string {
			if at(t)[0] == p[0] {
				return "page"
			}
			return ""
		}), h.OnClick(func(e h.Event) {
			if plainClick(e) {
				e.PreventDefault()
				c.nav("k", p[0], "e", "")
			}
		}), h.T(p[1]))))
	}
	last := at(rx.Untracked())
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "notebook"),
		h.Nav(h.Attr("aria-label", "Parts of the notebook"), h.Ul(tabs...)),
		h.Div(h.Key(func(t *rx.Track) [2]string {
			if c.rc.Query(t, "view") == "notebook" { // else it is being left
				last = at(t)
			}
			return last
		}, func(ctx context.Context, v [2]string) h.Node {
			kind, id := v[0], v[1]
			page := c.planner
			switch {
			case kind == cards.KindJournal:
				page = func(ctx context.Context) h.Node { return c.journal(ctx, id) }
			case id != "":
				page = func(ctx context.Context) h.Node { return c.bookEntry(ctx, cmp.Or(c.rc.PeekQuery("k"), kind), id) }
			case kind == cards.KindNote:
				page = c.bookNotes
			case kind == cards.KindTrip:
				page = c.trips
			case kind == cards.KindPerson:
				page = c.people
			}
			return h.Div(hue(bookHue[kind]), page(ctx))
		})))
}

// entryLink goes to an entry's own page.
func (c *chatState) entryLink(e cards.Entry) h.Node {
	return c.link(h.Strong(h.T(entryName(e))), "view", "notebook", "k", e.Kind, "e", e.ID)
}

// onBook runs fn now, and again whenever the notebook has changed.
func (c *chatState) onBook(ctx context.Context, fn func()) {
	last := int64(-1)
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if v := c.shelf.Get(t).Book; v != last {
			last = v
			fn()
		}
	})
}

// bookList is entries as they are now. n counts how often they came.
type bookList struct {
	l    []cards.Entry
	n    *rx.Signal[int]
	load func()
}

func (c *chatState) entries(ctx context.Context, in func() ChatBookIn) *bookList {
	b := &bookList{n: rx.New(0)}
	asked := 0
	b.load = func() {
		asked++
		mine, ask := asked, in()
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatBook.Call(ctx, ask)
			if mine != asked {
				return
			}
			if err != nil {
				c.fail(err)
				return
			}
			if b.n.Peek() > 0 && reflect.DeepEqual(l, b.l) {
				return // drawing it again would close an open menu
			}
			b.l = l
			b.n.Update(func(n int) int { return n + 1 })
		})
	}
	c.onBook(ctx, b.load)
	return b
}

func ofKinds(k ...string) func() ChatBookIn {
	return func() ChatBookIn { return ChatBookIn{Kinds: k} }
}

// bookDo does something to an entry. off runs if it didn't work.
func (c *chatState) bookDo(id, what, said string, fn, off func()) {
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		if _, err := ChatBookDo.Call(ctx, ChatBookDoIn{ID: id, Do: what}); err != nil {
			c.fail(err)
			if off != nil {
				off()
			}
			return
		}
		if said != "" {
			c.say(said)
		}
		if fn != nil {
			fn()
		}
	})
}

func looking() h.Node { return h.P(meta.Sheet(), h.Attr("role", "status"), h.T("Looking…")) }

// ask starts a message about something in the notebook, to be finished.
func (c *chatState) askAbout(text string) {
	if c.conv == "" {
		c.newChat()
		c.draft.Set(text)
		return
	}
	c.nextDraft = text
	c.newChat()
}

// saveBook downloads an entry, or all of a kind, for another program.
func (c *chatState) saveBook(at ChatBookAt) {
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		f, err := ChatBookFile.Call(ctx, at)
		if err != nil {
			c.fail(err)
			return
		}
		saveText(f.Name, f.Type, f.Text)
	})
}

// bookGone is what was deleted of some kinds, to put back.
func (c *chatState) bookGone(ctx context.Context, kinds ...string) h.Node {
	return fold(ctx, "Recently deleted", false, func(ctx context.Context) h.Node {
		b := c.entries(ctx, func() ChatBookIn { return ChatBookIn{Kinds: kinds, Gone: true} })
		return h.Div(h.Attr("data-ec", "gone"), h.Key(b.n.Get, func(ctx context.Context, n int) h.Node {
			if n == 0 {
				return looking()
			}
			if len(b.l) == 0 {
				return h.P(meta.Sheet(), h.T("Nothing. What you delete stays here for 30 days."))
			}
			rows := []h.Item{chatRows2.Sheet()}
			for _, e := range b.l {
				name := entryName(e)
				act := func(label, do, said string) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(label + ": " + name)}, OnClick: func() { c.bookDo(e.ID, do, said, b.load, nil) }})
				}
				rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.T(name), h.Br(), h.Span(meta.Sheet(), h.T(entryAbout(e)))), h.Span(act("Put back", "back", "It is back."), act("Delete for good", "erase", "It is gone for good."))))
			}
			return h.Ul(rows...)
		}))
	})
}

// ---- The planner ------------------------------------------------------------------------------------

const dayAsk = "Plan my day. Look at my calendar and my to-dos, and suggest what to do when, in an order that works."

// todoRow is a to-do with its box to tick.
func (c *chatState) todoRow(ctx context.Context, e cards.Entry, today string, after func(), end ...h.Item) h.Node {
	on := rx.New(e.Done != 0)
	var more []string
	late := ""
	due := e.Due()
	switch {
	case e.Done != 0:
		more = append(more, "Done on "+shortDate(e.Done))
	case due != "" && due < today:
		late = "Since " + dayName(due, today)
	}
	if e.Time != "" {
		more = append(more, e.Time)
	}
	if e.Repeat != "" {
		if _, s, ok := strings.Cut(cards.Entry{Day: "2027-01-01", Repeat: e.Repeat}.Says(), ", "); ok {
			more = append(more, strings.ToUpper(s[:1])+s[1:])
		}
	}
	if e.List != "" {
		more = append(more, e.List)
	}
	if e.Text != "" {
		more = append(more, cutText(e.Text, 100))
	}
	return h.Li(chatBookDo.Sheet(), h.Attr("data-ec", "todo"),
		kit.Checkbox(ctx, kit.CheckboxOpts{Checked: on, Common: kit.Common{AriaLabel: kit.Lit("Done: " + e.Title)}, OnChange: func(v bool) {
			said := "“" + cutText(e.Title, 50) + "” is done."
			if !v {
				said = "“" + cutText(e.Title, 50) + "” is open again."
			}
			c.bookDo(e.ID, map[bool]string{true: "tick", false: "untick"}[v], said, after, func() { on.Set(!v) })
		}}),
		h.Div(c.link(h.T(e.Title), "view", "notebook", "k", e.Kind, "e", e.ID), h.WhenItem(late != "" || len(more) > 0, h.Div(meta.Sheet(), h.WhenItem(late != "", h.Span(chatLate.Sheet(), h.T(late+map[bool]string{true: ". "}[len(more) > 0]))), h.T(strings.Join(more, ". "))))),
		h.Group(end...))
}

// quickTodo adds a to-do by its title.
func (c *chatState) quickTodo(ctx context.Context, label string, withDay bool, fresh func() cards.Entry, after func()) h.Node {
	title, day := rx.New(""), rx.New("")
	add := func() {
		s := strings.TrimSpace(title.Peek())
		if s == "" {
			return
		}
		e := fresh()
		e.Kind, e.Title, e.Day = cards.KindTodo, s, cmp.Or(day.Peek(), e.Day)
		do(c, ChatSaveEntry, e, func(cards.Entry) {
			if strings.TrimSpace(title.Peek()) == s {
				title.Set("")
			}
			c.say("“" + cutText(s, 50) + "” is on the list.")
			after()
		})
	}
	enter := h.OnKeyDown(func(e h.Event) {
		if e.Key() == "Enter" && !e.IsComposing() {
			e.PreventDefault()
			add()
		}
	})
	return h.Div(chatBookAdd.Sheet(),
		h.Div(chatBookWide.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Name: "todo", Value: title, Common: kit.Common{Attrs: []h.Item{enter}}})),
		h.WhenItem(withDay, kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit("Day, if it has one"), Name: "todo-day", Value: day})),
		h.Div(c.save(ctx, "Add", add)))
}

type planItem struct {
	at   string // its time, "" for all day
	node h.Node
}

func (c *chatState) planner(ctx context.Context) h.Node {
	b := c.entries(ctx, ofKinds(cards.KindTodo, cards.KindPlan, cards.KindTrip, cards.KindPerson))
	list := rx.New("")
	// What is in Google Calendar comes later, if it is connected.
	var google []cards.Meeting
	come := rx.New(0)
	if c.shelf.Peek().Google.Calendar {
		app.Go(ctx, func(ctx context.Context) {
			today := nowDay()
			v, err := ChatAgenda.Call(ctx, ChatAgendaIn{From: today, To: addDays(today, planDays-1), TZ: localZone()})
			if err != nil {
				return // the calendar page tells why
			}
			for _, e := range v.Agenda.Events {
				if e.Kind == "" {
					google = append(google, e)
				}
			}
			come.Set(1)
		})
	}
	lists := func(t *rx.Track) []string {
		b.n.Get(t)
		have := map[string]string{}
		for _, e := range b.l {
			if e.Kind == cards.KindTodo && e.List != "" {
				have[strings.ToLower(e.List)] = e.List
			}
		}
		return slices.Sorted(maps.Values(have))
	}
	days := &h.ElRef{}
	body := h.Div(h.Ref(days), h.TabIndex(-1), h.Attr("role", "group"), h.Attr("aria-label", "What is on"), h.Key(func(t *rx.Track) string {
		return strconv.Itoa(b.n.Get(t)) + "\x00" + strconv.Itoa(come.Get(t)) + "\x00" + list.Get(t)
	}, func(ctx context.Context, _ string) h.Node {
		if b.n.Peek() == 0 {
			return looking()
		}
		return c.plannerDays(ctx, b.l, google, list.Peek(), func() { b.load(); days.Focus() })
	}))
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "planner"),
		c.quickTodo(ctx, "Something to do", true, func() cards.Entry { return cards.Entry{List: list.Peek()} }, func() { b.load() }),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New plan"), Variant: kit.Secondary, OnClick: func() { c.nav("k", cards.KindPlan, "e", "new") }}),
			c.small(ctx, "New to-do", func() { c.nav("k", cards.KindTodo, "e", "new") }),
			c.small(ctx, "Plan my day", func() { c.askNew(dayAsk) }),
			c.small(ctx, weekAsk, func() { c.askNew(weekAsk) })),
		h.Div(h.If(func(t *rx.Track) bool { return len(lists(t)) > 0 }, func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Show"), Value: list, OptionsFn: func(t *rx.Track) []kit.Option {
				o := []kit.Option{{Value: "", Label: kit.Lit("Everything")}}
				for _, s := range lists(t) {
					o = append(o, kit.Option{Value: s, Label: kit.Lit("The list " + s)})
				}
				return o
			}, ClearMissing: true})
		})),
		body,
		fold(ctx, "Done", false, func(ctx context.Context) h.Node {
			d := c.entries(ctx, func() ChatBookIn { return ChatBookIn{Kinds: []string{cards.KindTodo}, Done: true} })
			return h.Div(h.Attr("data-ec", "done"), h.Key(d.n.Get, func(ctx context.Context, n int) h.Node {
				if n == 0 {
					return looking()
				}
				l := slices.DeleteFunc(slices.Clone(d.l), func(e cards.Entry) bool { return e.Done == 0 })
				slices.SortStableFunc(l, func(a, b cards.Entry) int { return cmp.Compare(b.Done, a.Done) })
				if len(l) == 0 {
					return h.P(meta.Sheet(), h.T("Nothing yet."))
				}
				rows := []h.Item{chatRows2.Sheet()}
				for _, e := range l[:min(len(l), 100)] {
					rows = append(rows, c.todoRow(ctx, e, nowDay(), d.load))
				}
				return h.Ul(rows...)
			}))
		}),
		c.bookGone(ctx, cards.KindTodo, cards.KindPlan),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Open the calendar", func() { c.nav("view", "calendar") }), c.small(ctx, "Save the plans for another calendar", func() { c.saveBook(ChatBookAt{Kind: cards.KindPlan}) })))
}

// plannerDays is what is late, what each of the next days has, what comes
// after them, and what has no day.
func (c *chatState) plannerDays(ctx context.Context, l []cards.Entry, google []cards.Meeting, list string, after func()) h.Node {
	today := nowDay()
	last := addDays(today, planDays-1)
	on := map[string][]planItem{}
	var late, later, open []h.Item
	free := map[string][]h.Item{} // without a day, by list
	var meet []cards.Meeting
	soon := slices.Clone(l)
	slices.SortStableFunc(soon, func(a, b cards.Entry) int {
		return cmp.Or(strings.Compare(a.Due()+a.Time, b.Due()+b.Time), cmp.Compare(a.At, b.At))
	})
	for _, e := range soon {
		if list != "" && !strings.EqualFold(e.List, list) {
			continue
		}
		if e.Kind != cards.KindTodo {
			meet = append(meet, e.Meetings(today, last)...)
			if e.Kind != cards.KindPerson && e.Repeat == "" && e.Day > last {
				later = append(later, h.Li(chatFound.Sheet(), c.entryLink(e), h.Span(meta.Sheet(), h.T(entryAbout(e)))))
			}
			continue
		}
		row := c.todoRow(ctx, e, today, after)
		switch due := e.Due(); {
		case due == "" && e.List == "":
			open = append(open, row)
		case due == "":
			free[e.List] = append(free[e.List], row)
		case due < today:
			late = append(late, row)
		case due > last:
			later = append(later, h.Li(chatFound.Sheet(), c.entryLink(e), h.Span(meta.Sheet(), h.T(entryAbout(e)))))
		default:
			on[due] = append(on[due], planItem{e.Time, row})
		}
	}
	if list == "" {
		meet = append(meet, google...)
	}
	cards.SortMeetings(meet)
	clash := map[string][]h.Item{}
	for _, d := range (cards.Agenda{From: today, To: last, Today: today, Events: meet}).Days() {
		for _, e := range d.Events {
			at := ""
			if day, t, ok := strings.Cut(e.Start, "T"); ok && day == d.Date {
				at = t
			}
			on[d.Date] = append(on[d.Date], planItem{at, c.meetingRow(e, d.Date)})
		}
		for _, p := range d.Clashes() {
			clash[d.Date] = append(clash[d.Date], h.Li(h.Attr("data-ec", "clash"), h.T("At the same time: "+p[0].Title+" and "+p[1].Title+".")))
		}
	}
	out := []h.Item{chatStack.Sheet()}
	part := func(title, colour string, rows []h.Item) {
		if len(rows) > 0 {
			out = append(out, h.Section(hue(colour), h.H2(chatHead.Sheet(), h.T(title)), h.Ul(append([]h.Item{chatRows2.Sheet()}, rows...)...)))
		}
	}
	part("Late", red, late)
	for i := range planDays {
		day := addDays(today, i)
		items := on[day]
		if len(items) == 0 && (i > 0 || list != "") {
			continue
		}
		slices.SortStableFunc(items, func(a, b planItem) int { return strings.Compare(a.at, b.at) })
		var rows []h.Item
		for _, v := range items {
			rows = append(rows, v.node)
		}
		if rows = append(rows, clash[day]...); len(rows) == 0 {
			rows = append(rows, h.Li(meta.Sheet(), h.T("Nothing on.")))
		}
		part(dayName(day, today), map[bool]string{true: emerald, false: cobalt}[i == 0], rows)
	}
	part("To do", amber, open)
	for _, name := range slices.Sorted(maps.Keys(free)) {
		part(name, hueFor(name), free[name])
	}
	part("Later", plum, later)
	if len(out) == 1 {
		return h.P(h.T("Nothing is open on this list."))
	}
	return h.Div(out...)
}

func (c *chatState) meetingRow(e cards.Meeting, day string) h.Node {
	return h.Li(chatAgendaRow.Sheet(), h.Attr("data-ec", "meeting"), hue(bookHue[e.Kind]), h.Span(meta.Sheet(), h.T(e.Hours(day))), c.meeting(e))
}

// ---- Notes ----------------------------------------------------------------------------------------

func tagLine(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return "#" + strings.Join(l, " #")
}

func (c *chatState) bookNotes(ctx context.Context) h.Node {
	q, tag := rx.New(""), rx.New("")
	b := c.entries(ctx, func() ChatBookIn { return ChatBookIn{Kinds: []string{cards.KindNote}, Q: strings.TrimSpace(q.Peek())} })
	n := 0
	look := func() {
		n++
		mine := n
		rx.After(ctx, 200*time.Millisecond, func() {
			if mine == n {
				b.load()
			}
		})
	}
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "notes"),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New note"), Variant: kit.Secondary, OnClick: func() { c.nav("k", cards.KindNote, "e", "new") }}),
			c.small(ctx, "Save all as text", func() { c.saveBook(ChatBookAt{Kind: cards.KindNote}) })),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Search your notes"), Name: "notes", Kind: kit.KindSearch, Value: q, Clearable: true, OnInput: func(string) { look() }, OnChange: func(string) { look() }}),
		h.Div(h.Attr("aria-live", "polite"), h.Key(func(t *rx.Track) string { return strconv.Itoa(b.n.Get(t)) + "\x00" + tag.Get(t) }, func(ctx context.Context, _ string) h.Node {
			if b.n.Peek() == 0 {
				return looking()
			}
			tags, only := map[string]int{}, tag.Peek()
			for _, e := range b.l {
				for _, s := range e.Tags {
					tags[s]++
				}
			}
			if tags[only] == 0 {
				only = ""
			}
			var pinned, rest []h.Item
			for _, e := range b.l {
				if only != "" && !slices.Contains(e.Tags, only) {
					continue
				}
				_, text, _ := strings.Cut(e.Text, "\n")
				if !strings.HasPrefix(strings.TrimLeft(e.Text, "# "), e.Title) {
					text = e.Text
				}
				row := h.Li(chatFound.Sheet(), c.entryLink(e), h.WhenItem(strings.TrimSpace(text) != "", h.P(chatSay.Sheet(), h.T(cutText(plainMarks(text), 180)))),
					h.Span(meta.Sheet(), h.T(strings.TrimSpace(shortDate(e.Changed/1000)+" "+tagLine(e.Tags)))))
				if e.Pin {
					pinned = append(pinned, row)
				} else {
					rest = append(rest, row)
				}
			}
			picks := []h.Item{chatIdeas.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Only with a tag")}
			for _, s := range slices.Sorted(maps.Keys(tags)) {
				picks = append(picks, choice(h.T("#"+s), func(t *rx.Track) bool { return tag.Get(t) == s }, func() {
					if tag.Peek() == s {
						tag.Set("")
					} else {
						tag.Set(s)
					}
				}, hue(hueFor(s))))
			}
			items := []h.Item{chatStack.Sheet(), h.WhenItem(len(tags) > 0, h.Div(picks...))}
			if len(pinned) > 0 {
				items = append(items, h.Section(h.H2(chatHead.Sheet(), h.T("Pinned")), h.Ul(append([]h.Item{chatRows2.Sheet()}, pinned...)...)))
			}
			if len(rest) > 0 {
				items = append(items, h.WhenItem(len(pinned) > 0, h.H2(chatHead.Sheet(), h.T("Others"))), h.Ul(append([]h.Item{chatRows2.Sheet()}, rest...)...))
			}
			if len(b.l) == 0 {
				say := "There's nothing here yet. Write a note, or tell Glimmer to note something down."
				if strings.TrimSpace(q.Peek()) != "" {
					say = "No note has those words."
				}
				items = append(items, h.P(h.T(say)))
			}
			return h.Div(items...)
		})),
		c.bookGone(ctx, cards.KindNote))
}

// plainMarks is the start of a Markdown text without its marks.
func plainMarks(s string) string {
	return strings.NewReplacer("**", "", "__", "", "`", "", "# ", "", "#", "", "- [ ] ", "", "- [x] ", "", "\n- ", "\n", "> ", "").Replace(s)
}

// ---- The journal ------------------------------------------------------------------------------------

const journalAsk = "Help me write today's page in my journal. Ask me about my day, one question at a time, three or four in all. Then write the page from what I said, in my own words."

func (c *chatState) journal(ctx context.Context, id string) h.Node {
	now := time.Now()
	today := a11y.CalendarDate{Year: now.Year(), Month: now.Month(), Day: now.Day()}
	picked, month := rx.New(now.Format(dayISO)), rx.New(now.Format("2006-01")+"-01")
	b := c.entries(ctx, ofKinds(cards.KindJournal))
	show := func(day string) {
		picked.Set(day)
		if len(day) == 10 {
			month.Set(day[:7] + "-01")
		}
	}
	if id != "" { // a page by its own address
		app.Go(ctx, func(ctx context.Context) {
			if p, err := ChatBookPage.Call(ctx, ChatBookAt{ID: id}); err == nil && p.Entry.Gone == 0 {
				show(p.Entry.Day)
			} else {
				c.problem.Set("That page isn't in the journal any more.")
			}
		})
	}
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "journal"),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Ask me about my day"), Variant: kit.Secondary, OnClick: func() { c.askNew(journalAsk) }}),
			c.small(ctx, "Today", func() { show(nowDay()) }),
			c.small(ctx, "Save all as text", func() { c.saveBook(ChatBookAt{Kind: cards.KindJournal}) })),
		h.Div(chatAgendaPage.Sheet(),
			h.Div(h.Key(b.n.Get, func(ctx context.Context, _ int) h.Node {
				has := map[string]bool{}
				for _, e := range b.l {
					has[e.Day] = true
				}
				return widgets.Calendar(ctx, widgets.CalendarOpts{Common: kit.Common{AriaLabel: kit.Lit("Choose a day")}, Value: picked, Month: month, Today: &today, Max: now.Format(dayISO),
					FormatDate: func(_ context.Context, d a11y.CalendarDate) kit.Text {
						return kit.Lit(time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC).Format("Monday, 2 January 2006"))
					},
					DayMeta: func(d a11y.CalendarDate) widgets.CalendarDayMeta {
						if has[d.ISO()] {
							return widgets.CalendarDayMeta{Label: kit.Lit("written")}
						}
						return widgets.CalendarDayMeta{}
					},
					DayContent: func(_ context.Context, d a11y.CalendarDate) h.Node {
						return h.Span(chatDayMark.Sheet(), h.Attr("aria-hidden", "true"), h.Attr("data-on", map[bool]string{true: "2", false: "0"}[has[d.ISO()]]))
					}})
			})),
			h.Div(h.Key(picked.Get, func(ctx context.Context, day string) h.Node {
				if day == "" {
					return h.P(meta.Sheet(), h.T("Choose a day."))
				}
				return c.paper(ctx, ChatBookAt{Day: day}, func(ctx context.Context, p ChatBookPaper, edit func()) h.Node {
					return c.journalDay(ctx, p, edit, show)
				})
			}))),
		h.Div(h.Key(b.n.Get, func(ctx context.Context, _ int) h.Node {
			rows := []h.Item{chatRows2.Sheet()}
			for _, e := range b.l[:min(len(b.l), 30)] {
				rows = append(rows, h.Li(chatFound.Sheet(), h.Div(c.small(ctx, entryName(e), func() { show(e.Day); c.panelTop.SetScrollTop(0) })), h.P(chatSay.Sheet(), h.T(cutText(plainMarks(e.Text), 160)))))
			}
			if len(rows) == 1 {
				return h.Div()
			}
			return h.Section(h.H2(chatHead.Sheet(), h.T("Pages")), h.Ul(rows...), h.WhenItem(len(b.l) > 30, h.P(meta.Sheet(), h.T("Earlier ones are in the calendar, and Search finds words in all of them."))))
		})),
		c.bookGone(ctx, cards.KindJournal))
}

func (c *chatState) journalDay(ctx context.Context, p ChatBookPaper, edit func(), show func(string)) h.Node {
	e := p.Entry
	items := []h.Item{chatStack.Sheet(), h.Attr("data-ec", "page"), h.H2(chatHead.Sheet(), h.T(dayName(e.Day, nowDay())))}
	if e.ID == "" {
		items = append(items, h.P(meta.Sheet(), h.T("Nothing is written for this day.")), h.Div(c.save(ctx, "Write", edit)))
	} else {
		items = append(items, blocksOf(p.Blocks), h.WhenItem(len(e.Tags) > 0, h.P(meta.Sheet(), h.T(tagLine(e.Tags)))), h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Write more", edit), c.bookDelete(ctx, e, "This page", nil)))
	}
	if len(p.Beside) > 0 {
		rows := []h.Item{chatRows2.Sheet()}
		for _, o := range p.Beside {
			rows = append(rows, h.Li(chatFound.Sheet(), h.Div(c.small(ctx, "In "+o.Day[:4], func() { show(o.Day) })), h.P(chatSay.Sheet(), h.T(cutText(plainMarks(o.Text), 160)))))
		}
		items = append(items, h.Section(h.H3(chatSub.Sheet(), h.T("On this day")), h.Ul(rows...)))
	}
	return h.Div(items...)
}

func blocksOf(l []string) h.Node {
	out := []h.Item{h.Attr("data-ec", "prose")}
	for _, s := range l {
		out = append(out, rawBlock(s))
	}
	return h.Div(out...)
}

// ---- One entry --------------------------------------------------------------------------------------

// paper shows an entry, and its form in the same place. While that is open
// nothing is drawn again.
func (c *chatState) paper(ctx context.Context, at ChatBookAt, view func(context.Context, ChatBookPaper, func()) h.Node) h.Node {
	seen := kept(c, "paper-"+at.ID+at.Day, func() *ChatBookPaper { return &ChatBookPaper{} }) // it is there at once when it was read before
	p := *seen
	n, editing, lost := rx.New(0), rx.New(false), rx.New("")
	if p.Entry.Kind != "" {
		n.Set(1)
	}
	asked := 0
	load := func() {
		asked++
		mine := asked
		app.Go(ctx, func(ctx context.Context) {
			v, err := ChatBookPage.Call(ctx, at)
			if mine != asked || editing.Peek() {
				return
			}
			if err != nil {
				lost.Set(messageOf(err))
				return
			}
			p, *seen = v, v
			lost.Set("")
			n.Update(func(n int) int { return n + 1 })
		})
	}
	c.onBook(ctx, func() {
		if !editing.Peek() {
			load()
		}
	})
	return h.Div(h.Key(func(t *rx.Track) string {
		return strconv.Itoa(n.Get(t)) + strconv.FormatBool(editing.Get(t)) + lost.Get(t)
	}, func(ctx context.Context, _ string) h.Node {
		switch {
		case editing.Peek():
			return c.entryForm(ctx, p.Entry, func(cards.Entry) { editing.Set(false); load() })
		case lost.Peek() != "":
			return h.P(h.Attr("role", "alert"), h.T(lost.Peek()))
		case n.Peek() == 0:
			return looking()
		}
		return view(ctx, p, func() { editing.Set(true) })
	}))
}

// read gets an entry whole.
func (c *chatState) read(ctx context.Context, at ChatBookAt, fn func(ChatBookPaper), bad func(string)) {
	app.Go(ctx, func(ctx context.Context) {
		v, err := ChatBookPage.Call(ctx, at)
		if err != nil {
			bad(messageOf(err))
			return
		}
		fn(v)
	})
}

// bookDelete deletes an entry at once: it can be put back.
func (c *chatState) bookDelete(ctx context.Context, e cards.Entry, what string, fn func()) h.Node {
	return c.small(ctx, "Delete", func() {
		c.bookDo(e.ID, "delete", what+" is deleted. For 30 days you can put it back, under “Recently deleted” in the notebook.", fn, nil)
	})
}

func (c *chatState) bookEntry(ctx context.Context, kind, id string) h.Node {
	part := bookPart(kind)
	name := ""
	for _, p := range bookParts {
		if p[0] == part {
			name = p[1]
		}
	}
	back := h.P(c.link(h.T("← "+name), "view", "notebook", "k", part))
	if id == "new" {
		e := cards.Entry{Kind: kind}
		if kind == cards.KindPlan {
			e.Day = nowDay()
		}
		return h.Div(chatStack.Sheet(), back, c.entryForm(ctx, e, func(e cards.Entry) {
			next := e.ID // "" if it was left
			if kind == cards.KindTodo {
				next = ""
			}
			c.rc.Navigate(c.address("k", kind, "e", next), router.WithReplace(), router.WithScroll(false))
		}))
	}
	return h.Div(chatStack.Sheet(), back, c.paper(ctx, ChatBookAt{ID: id}, c.entryPage(false)))
}

// entryPage is an entry as it is read, on its page or in a reply.
func (c *chatState) entryPage(inReply bool) func(context.Context, ChatBookPaper, func()) h.Node {
	return func(ctx context.Context, p ChatBookPaper, edit func()) h.Node {
		return c.entryRead(ctx, p, edit, inReply)
	}
}

func (c *chatState) entryRead(ctx context.Context, p ChatBookPaper, edit func(), inReply bool) h.Node {
	e := p.Entry
	items := []h.Item{chatStack.Sheet(), h.Attr("data-ec", "entry"), h.H2(chatSlipTitle.Sheet(), h.T(entryName(e)))}
	if e.Gone != 0 {
		return h.Div(append(items, h.P(h.T("This was deleted.")), h.Div(c.save(ctx, "Put it back", func() { c.bookDo(e.ID, "back", "It is back.", nil, nil) })))...)
	}
	home := func() { c.nav("k", bookPart(e.Kind), "e", "") }
	if inReply {
		home = nil
	}
	acts := []h.Item{chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Variant: kit.Secondary, OnClick: edit, Common: kit.Common{Size: kit.SizeSm}})}
	fact := func(what string, body ...h.Item) {
		items = append(items, h.Div(chatAgendaRow.Sheet(), h.Attr("data-ec", "fact"), h.Span(meta.Sheet(), h.T(what)), h.Div(body...)))
	}
	say := func(what, s string) {
		if s != "" {
			fact(what, h.T(s))
		}
	}
	switch e.Kind {
	case cards.KindTodo:
		if e.Done != 0 {
			say("Done", shortDate(e.Done))
		} else if e.Repeat != "" {
			say("Next", dayName(e.Due(), nowDay()))
		}
		say("When", e.Says())
		say("List", e.List)
		what, label, said := "tick", "It's done", "Done."
		if e.Done != 0 {
			what, label, said = "untick", "It isn't done", "It is open again."
		}
		acts = append(acts, c.small(ctx, label, func() { c.bookDo(e.ID, what, said, nil, nil) }))
	case cards.KindPlan, cards.KindTrip:
		say("When", e.Says())
		say("Where", e.Where)
	case cards.KindPerson:
		link := func(what string, l []cards.Line, scheme string, fix func(string) string) {
			for _, v := range l {
				label := what
				if v.Label != "" {
					label += ", " + v.Label
				}
				fact(label, h.A(h.Href(scheme+fix(v.Value)), h.T(v.Value)))
			}
		}
		link("Phone", e.Phones, "tel:", func(s string) string {
			return strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' || strings.ContainsRune("+*#,;", r) {
					return r
				}
				return -1
			}, s)
		})
		link("Mail", e.Emails, "mailto:", url.PathEscape)
		say("Address", e.Where)
		say("Birthday", birthdaySays(e))
		say("Work", e.Work)
	}
	if e.Alert != "" {
		say("Reminder", alertSays(e.Alert, e.Time != "", e.Kind))
	}
	say("Tags", tagLine(e.Tags))
	if e.Text != "" {
		items = append(items, blocksOf(p.Blocks))
	}
	if e.Kind == cards.KindTrip {
		items = append(items, itinerary(e), c.packing(ctx, e, p.Beside))
	}
	switch e.Kind {
	case cards.KindNote:
		pin := map[bool]string{true: "Unpin", false: "Pin"}[e.Pin]
		acts = append(acts, c.small(ctx, pin, func() {
			c.bookDo(e.ID, strings.ToLower(pin), map[bool]string{true: "It isn't pinned any more.", false: "It stays at the top."}[e.Pin], nil, nil)
		}),
			copyButton(ctx, func() string { return e.Text }))
	case cards.KindPlan, cards.KindTrip:
		acts = append(acts, c.small(ctx, "Save for another calendar", func() { c.saveBook(ChatBookAt{ID: e.ID}) }))
	case cards.KindPerson:
		acts = append(acts, c.small(ctx, "Save as a contact", func() { c.saveBook(ChatBookAt{ID: e.ID}) }))
	}
	if inReply {
		acts = append(acts, c.small(ctx, "Open in the notebook", func() { c.nav("view", "notebook", "k", e.Kind, "e", e.ID, "a", "", "v", "") }))
	} else {
		acts = append(acts, c.small(ctx, "Ask Glimmer about it", func() { c.askAbout("About “" + e.Title + "” in my notebook: ") }))
	}
	acts = append(acts, c.bookDelete(ctx, e, "“"+cutText(e.Title, 50)+"”", home))
	return h.Div(append(items, h.Div(acts...))...)
}

func birthdaySays(e cards.Entry) string {
	if e.Birthday == "" {
		return ""
	}
	today := nowDay()
	d, form := e.Birthday, "2 January 2006"
	if len(d) == 5 {
		d, form = "2024-"+d, "2 January"
	}
	t, err := time.Parse(dayISO, d)
	if err != nil {
		return e.Birthday
	}
	s := t.Format(form)
	if next := e.On(today, addDays(today, 366)); len(next) > 0 {
		if n := e.Age(next[0]); n > 0 {
			s += ", turning " + strconv.Itoa(n)
			if next[0] == today {
				s += " today"
			}
		}
	}
	return s
}

// ---- Trips ----------------------------------------------------------------------------------------

func (c *chatState) trips(ctx context.Context) h.Node {
	b := c.entries(ctx, ofKinds(cards.KindTrip))
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "trips"),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New trip"), Variant: kit.Secondary, OnClick: func() { c.nav("k", cards.KindTrip, "e", "new") }}),
			c.small(ctx, "Plan one with Glimmer", func() { c.askAbout("Help me plan a trip and keep it in my notebook. I want to go to ") })),
		h.Div(h.Key(b.n.Get, func(ctx context.Context, n int) h.Node {
			if n == 0 {
				return looking()
			}
			if len(b.l) == 0 {
				return h.P(h.T("There are no trips yet. Make one here, or paste a booking in a chat and ask Glimmer to keep it."))
			}
			today := nowDay()
			l := slices.Clone(b.l)
			slices.SortStableFunc(l, func(a, b cards.Entry) int { return strings.Compare(cmp.Or(a.Day, "9"), cmp.Or(b.Day, "9")) })
			var ahead, past []h.Item
			for _, e := range l {
				about := entryAbout(e)
				if len(e.Legs) > 0 {
					about += ", " + count(len(e.Legs), "part")
				}
				row := h.Li(chatFound.Sheet(), c.entryLink(e), h.Span(meta.Sheet(), h.T(strings.TrimPrefix(about, "Trip, "))))
				if e.Day != "" && max(e.Day, e.End) < today {
					past = append([]h.Item{row}, past...)
				} else {
					ahead = append(ahead, row)
				}
			}
			items := []h.Item{chatStack.Sheet()}
			if len(ahead) > 0 {
				items = append(items, h.Ul(append([]h.Item{chatRows2.Sheet()}, ahead...)...))
			}
			if len(past) > 0 {
				items = append(items, h.H2(chatHead.Sheet(), h.T("Past trips")), h.Ul(append([]h.Item{chatRows2.Sheet()}, past...)...))
			}
			return h.Div(items...)
		})),
		c.bookGone(ctx, cards.KindTrip))
}

// itinerary is what a trip has, day by day.
func itinerary(e cards.Entry) h.Node {
	if len(e.Legs) == 0 {
		return h.P(meta.Sheet(), h.T("Nothing is planned for it yet."))
	}
	out := []h.Item{chatRows2.Sheet(), h.Attr("data-ec", "itinerary")}
	var rows []h.Item
	day := e.Legs[0].Day
	flush := func() {
		name := "Without a day"
		if d, err := time.Parse(dayISO, day); err == nil {
			name = d.Format("Monday, 2 January")
			if first, err := time.Parse(dayISO, e.Day); err == nil && !d.Before(first) {
				name = "Day " + strconv.Itoa(int(d.Sub(first).Hours()/24)+1) + ". " + name
			}
		}
		out = append(out, h.Li(chatAgendaDay.Sheet(), h.H3(chatSub.Sheet(), h.T(name)), h.Ul(append([]h.Item{chatRows2.Sheet()}, rows...)...)))
		rows = nil
	}
	for _, l := range e.Legs {
		if l.Day != day {
			flush()
			day = l.Day
		}
		when := l.Time
		if l.EndTime != "" && (l.End == "" || l.End == l.Day) {
			when = strings.TrimPrefix(when+" to "+l.EndTime, " to ")
		}
		more := []string{cards.LegName(l.Kind)}
		if l.End != "" && l.End != l.Day {
			d, _ := time.Parse(dayISO, l.End)
			s := "until " + d.Format("Monday, 2 January")
			if l.EndTime != "" {
				s += ", " + l.EndTime
			}
			more = append(more, s)
		}
		more = append(more, l.Where)
		if l.Ref != "" {
			more = append(more, "booking "+l.Ref)
		}
		more = slices.DeleteFunc(append(more, l.Cost), func(s string) bool { return s == "" })
		rows = append(rows, h.Li(chatAgendaRow.Sheet(), h.Attr("data-ec", "leg"), hue(cmp.Or(legHue[l.Kind], plum)), h.Span(meta.Sheet(), h.T(when)), h.Div(h.Strong(h.T(l.Title)), h.Div(meta.Sheet(), h.T(strings.Join(more, ", "))), h.WhenItem(l.Note != "", h.Div(h.T(l.Note))))))
	}
	flush()
	return h.Ul(out...)
}

// packing is the list of to-dos that has a trip's name.
func (c *chatState) packing(ctx context.Context, e cards.Entry, l []cards.Entry) h.Node {
	rows := []h.Item{chatRows2.Sheet()}
	for _, v := range l {
		v.List = ""
		rows = append(rows, c.todoRow(ctx, v, nowDay(), nil))
	}
	return h.Section(chatForm.Sheet(), h.Attr("data-ec", "packing"), h.H3(chatSub.Sheet(), h.T("To pack and to do")), h.WhenItem(len(l) > 0, h.Ul(rows...)),
		c.quickTodo(ctx, "Add to it", false, func() cards.Entry { return cards.Entry{List: e.Title} }, func() {}))
}

// ---- People ---------------------------------------------------------------------------------------

func (c *chatState) people(ctx context.Context) h.Node {
	q := rx.New("")
	b := c.entries(ctx, func() ChatBookIn {
		return ChatBookIn{Kinds: []string{cards.KindPerson}, Q: strings.TrimSpace(q.Peek())}
	})
	n := 0
	look := func() {
		n++
		mine := n
		rx.After(ctx, 200*time.Millisecond, func() {
			if mine == n {
				b.load()
			}
		})
	}
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "people"),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New person"), Variant: kit.Secondary, OnClick: func() { c.nav("k", cards.KindPerson, "e", "new") }}),
			h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", ".vcf,text/vcard"), device.BindFiles(func(fs []device.File) {
				for _, f := range fs {
					app.Go(c.ctx, func(ctx context.Context) {
						src, err := f.Bytes(ctx)
						if err != nil {
							c.fail(err)
							return
						}
						c.problem.Set("")
						v, err := ChatAddPeople.Call(ctx, string(src))
						if err != nil {
							c.fail(err)
							return
						}
						said := strconv.Itoa(v.New) + map[bool]string{true: " person is", false: " people are"}[v.New == 1] + " new in the phonebook."
						if v.Had > 0 {
							said += " " + strconv.Itoa(v.Had) + map[bool]string{true: " was", false: " were"}[v.Had == 1] + " there already."
						}
						c.say(said)
						b.load()
					})
				}
			})), cue("plus")(ctx), h.Span(h.T("Bring in contacts"))),
			c.small(ctx, "Save all as contacts", func() { c.saveBook(ChatBookAt{Kind: cards.KindPerson}) })),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Search the phonebook"), Name: "people", Kind: kit.KindSearch, Value: q, Clearable: true, Common: kit.Common{Description: kit.Lit("A name, a number, or anything you wrote about them.")}, OnInput: func(string) { look() }, OnChange: func(string) { look() }}),
		h.Div(h.Attr("aria-live", "polite"), h.Key(b.n.Get, func(ctx context.Context, n int) h.Node {
			if n == 0 {
				return looking()
			}
			items := []h.Item{chatStack.Sheet()}
			today := nowDay()
			if strings.TrimSpace(q.Peek()) == "" {
				var meet []cards.Meeting
				for _, e := range b.l {
					meet = append(meet, e.Meetings(today, addDays(today, 30))...)
				}
				if cards.SortMeetings(meet); len(meet) > 0 {
					rows := []h.Item{chatRows2.Sheet()}
					for _, m := range meet[:min(len(meet), 10)] {
						rows = append(rows, h.Li(chatFact.Sheet(), h.Span(c.meeting(m)), h.Span(meta.Sheet(), h.T(dayName(m.Start, today)))))
					}
					items = append(items, h.Section(h.H2(chatHead.Sheet(), h.T("Birthdays soon")), h.Ul(rows...)))
				}
			}
			l := slices.Clone(b.l)
			slices.SortFunc(l, func(a, b cards.Entry) int { return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
			letter := ""
			var rows []h.Item
			flush := func() {
				if len(rows) > 0 {
					items = append(items, h.Section(h.H2(chatHead.Sheet(), h.T(letter)), h.Ul(append([]h.Item{chatRows2.Sheet()}, rows...)...)))
				}
				rows = nil
			}
			for i, e := range l {
				if i == 500 {
					rows = append(rows, h.Li(meta.Sheet(), h.T("There are "+strconv.Itoa(len(l)-i)+" more. Search to find them.")))
					break
				}
				if s := strings.ToUpper(string([]rune(e.Title)[:1])); s != letter {
					flush()
					letter = s
				}
				rows = append(rows, h.Li(chatFaced.Sheet(), face(e.Title), h.Div(c.entryLink(e), h.Div(meta.Sheet(), h.T(strings.TrimPrefix(strings.TrimPrefix(entryAbout(e), "Person"), ", "))))))
			}
			flush()
			if len(l) == 0 {
				say := "There's nobody here yet. Add someone, or bring in the contacts from your phone: it can save them as a .vcf file."
				if strings.TrimSpace(q.Peek()) != "" {
					say = "Nobody fits that."
				}
				items = append(items, h.P(h.T(say)))
			}
			return h.Div(items...)
		})),
		c.bookGone(ctx, cards.KindPerson))
}

// ---- In a reply, and reminders ------------------------------------------------------------------------

// bells are reminders that came while the page was open. They stay until the
// owner has seen them.
func (c *chatState) bells() h.Node {
	return h.Div(chatOut.Sheet(), h.Key(func(t *rx.Track) string { b, _ := json.Marshal(c.bell.Get(t)); return string(b) }, func(ctx context.Context, _ string) h.Node {
		l := c.bell.Peek()
		if len(l) == 0 {
			return h.Div(chatOut.Sheet())
		}
		e := l[0]
		next := func() { c.bell.Set(slices.Clone(l[1:])) }
		acts := []h.Item{chatActs.Sheet(), chatLeft.Sheet()}
		if e.Book == cards.KindTodo {
			acts = append(acts, c.small(ctx, "It's done", func() { c.bookDo(e.Entry, "tick", "Done.", next, nil) }))
		}
		acts = append(acts, c.small(ctx, "Open it", func() {
			next()
			c.nav("view", "notebook", "k", e.Book, "e", e.Entry, "a", "", "v", "")
		}), c.small(ctx, "Close", next))
		return h.Div(chatBell.Sheet(), h.Attr("data-ec", "bell"), hue(bookHue[e.Book]), h.Attr("role", "alert"), h.Strong(h.T(e.Title)), h.Span(h.T(e.Text)), h.Div(acts...))
	}))
}

func (c *chatState) rang(e ChatEvent) {
	c.bell.Update(func(l []ChatEvent) []ChatEvent { return append(slices.Clone(l), e) })
	app.Go(c.ctx, func(ctx context.Context) {
		if !pushOn(ctx) { // else it comes that way
			notifyReply(e.Title, e.Text)
		}
	})
}
