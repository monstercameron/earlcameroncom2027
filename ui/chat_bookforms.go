package ui

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The forms for what is in the notebook.

var bookRepeats = []kit.Option{{Value: "", Label: kit.Lit("Never")}, {Value: "daily", Label: kit.Lit("Every day")}, {Value: "weekdays", Label: kit.Lit("Monday to Friday")}, {Value: "weekly", Label: kit.Lit("Every week")},
	{Value: "fortnightly", Label: kit.Lit("Every other week")}, {Value: "monthly", Label: kit.Lit("Every month")}, {Value: "yearly", Label: kit.Lit("Every year")}}

// alertSays is a reminder in words. Without a time it counts from nine in
// the morning.
func alertSays(before string, timed bool, kind string) string {
	n, _ := strconv.Atoi(before)
	what := "before"
	if kind == cards.KindPerson {
		what = "before the birthday"
	}
	if !timed {
		switch {
		case n == 0 && kind == cards.KindPerson:
			return "On the birthday, at 9 in the morning"
		case n == 0:
			return "That day, at 9 in the morning"
		case n%1440 == 0:
			return count(n/1440, "day") + " " + what + ", at 9 in the morning"
		}
	}
	switch {
	case n == 0:
		return "At that time"
	case n%1440 == 0:
		return count(n/1440, "day") + " " + what
	case n%60 == 0:
		return count(n/60, "hour") + " " + what
	}
	return count(n, "minute") + " " + what
}

func alertOptions(is string, timed bool, kind string) []kit.Option {
	l := []string{"0", "1440", "2880", "10080"}
	if timed {
		l = []string{"0", "10", "30", "60", "120", "1440", "10080"}
	}
	if is != "" && !slices.Contains(l, is) {
		l = append(l, is)
	}
	out := []kit.Option{{Value: "", Label: kit.Lit("None")}}
	for _, s := range l {
		out = append(out, kit.Option{Value: s, Label: kit.Lit(alertSays(s, timed, kind))})
	}
	return out
}

// lineText is numbers or addresses as they are typed, one on each line.
func lineText(l []cards.Line) string {
	var out []string
	for _, v := range l {
		if v.Label != "" {
			out = append(out, v.Label+": "+v.Value)
		} else {
			out = append(out, v.Value)
		}
	}
	return strings.Join(out, "\n")
}

func linesOf(s string) (out []cards.Line) {
	for _, l := range strings.Split(s, "\n") {
		label, v, ok := strings.Cut(l, ":")
		if !ok || strings.ContainsAny(label, "@+0123456789") {
			label, v = "", l
		}
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, cards.Line{Label: strings.TrimSpace(label), Value: v})
		}
	}
	return
}

// legForm is one part of a trip while it is changed.
type legForm struct {
	id                                                           int
	kind, title, day, time, end, endTime, where, ref, cost, note *rx.Signal[string]
}

func newLeg(id int, l cards.Leg) *legForm {
	kind := l.Kind
	if kind == "" {
		kind = "other"
	}
	return &legForm{id, rx.New(kind), rx.New(l.Title), rx.New(l.Day), rx.New(l.Time), rx.New(l.End), rx.New(l.EndTime), rx.New(l.Where), rx.New(l.Ref), rx.New(l.Cost), rx.New(l.Note)}
}

func (l *legForm) leg() cards.Leg {
	return cards.Leg{Kind: l.kind.Peek(), Title: l.title.Peek(), Day: l.day.Peek(), Time: l.time.Peek(), End: l.end.Peek(), EndTime: l.endTime.Peek(), Where: l.where.Peek(), Ref: l.ref.Peek(), Cost: l.cost.Peek(), Note: l.note.Peek()}
}

// unsaved is text that was written in a form that closed before it was saved.
type unsaved struct {
	text string
	of   int64 // the version it was a change to
}

// entryForm changes an entry, or makes a new one if it has no id. done gets
// it as it was saved, or one without an id if the owner left it.
func (c *chatState) entryForm(ctx context.Context, e cards.Entry, done func(cards.Entry)) h.Node {
	title, text, tags := rx.New(e.Title), rx.New(e.Text), rx.New(strings.Join(e.Tags, ", "))
	day, at, end, endAt := rx.New(e.Day), rx.New(e.Time), rx.New(e.End), rx.New(e.EndTime)
	repeat, until, alert := rx.New(e.Repeat), rx.New(e.Until), rx.New(e.Alert)
	where, list, work, birthday := rx.New(e.Where), rx.New(e.List), rx.New(e.Work), rx.New(e.Birthday)
	phones, emails := rx.New(lineText(e.Phones)), rx.New(lineText(e.Emails))
	pin := rx.New(e.Pin)
	made := 0
	first := []*legForm{}
	for _, l := range e.Legs {
		made++
		first = append(first, newLeg(made, l))
	}
	legs := rx.NewEqual(first, never)
	fresh := made

	// A note or a page can be long, so what isn't saved outlives the form.
	key := "book-" + e.Kind + "-" + e.ID
	if e.Kind == cards.KindJournal {
		key = "book-" + e.Day
	}
	held, _ := c.cards[key].(*unsaved)
	back := ""
	if held != nil && held.text != e.Text {
		text.Set(held.text)
		back = "What you hadn't saved is back."
		if held.of != e.Changed {
			back = "What you hadn't saved is back. The page was changed after you began, and saving puts yours in its place."
		}
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if s := text.Get(t); s != e.Text {
			c.cards[key] = &unsaved{s, e.Changed}
		} else {
			delete(c.cards, key)
		}
	})

	put := func() {
		v := e // what has no field stays
		v.Title, v.Text, v.Day, v.Time, v.End, v.EndTime = title.Peek(), text.Peek(), day.Peek(), at.Peek(), end.Peek(), endAt.Peek()
		v.Repeat, v.Until, v.Alert, v.Where, v.List, v.Work, v.Birthday, v.Pin = repeat.Peek(), until.Peek(), alert.Peek(), where.Peek(), list.Peek(), work.Peek(), birthday.Peek(), pin.Peek()
		v.Phones, v.Emails = linesOf(phones.Peek()), linesOf(emails.Peek())
		v.Tags = strings.FieldsFunc(tags.Peek(), func(r rune) bool { return r == ',' || r == '#' })
		v.Legs = nil
		for _, l := range legs.Peek() {
			v.Legs = append(v.Legs, l.leg())
		}
		if e.Kind == cards.KindTodo && v.Time != "" && v.Day == "" {
			v.Day = nowDay()
		}
		do(c, ChatSaveEntry, v, func(v cards.Entry) {
			delete(c.cards, key)
			c.say("Saved.")
			done(v)
		})
	}
	date := func(label, name string, v *rx.Signal[string]) h.Node {
		return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Value: v, Clearable: true})
	}
	clock := func(label, name string, v *rx.Signal[string]) h.Node {
		return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Kind: kit.DateClock, Value: v, Clearable: true})
	}
	again := h.Group(kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Comes back"), Value: repeat, Options: bookRepeats}),
		h.Div(chatOut.Sheet(), h.If(func(t *rx.Track) bool { return repeat.Get(t) != "" }, func(ctx context.Context) h.Node { return date("The last time", "until", until) })))
	remind := h.Div(chatOut.Sheet(), h.Key(func(t *rx.Track) bool { return at.Get(t) != "" }, func(ctx context.Context, timed bool) h.Node {
		return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Remind me"), Value: alert, Options: alertOptions(alert.Peek(), timed, e.Kind)})
	}))
	tagged := field{"Tags", "With commas between them.", tags, 0}
	items := []h.Item{chatForm.Sheet(), h.Attr("data-ec", "entry-form"), h.WhenItem(back != "", h.P(h.Attr("role", "status"), h.T(back)))}
	add := func(l ...h.Item) { items = append(items, l...) }
	switch e.Kind {
	case cards.KindTodo:
		add(c.fields(ctx, field{"What to do", "", title, 0}), h.Div(chatGrid.Sheet(), date("Day", "day", day), clock("Time", "time", at)), h.Div(chatGrid.Sheet(), again, remind),
			c.fields(ctx, field{"List", "Such as Groceries. A trip's name puts it with that trip.", list, 0}, field{"Notes", "", text, 3}))
	case cards.KindPlan:
		add(c.fields(ctx, field{"What", "", title, 0}), h.Div(chatGrid.Sheet(), date("First day", "day", day), clock("From", "time", at)), h.Div(chatGrid.Sheet(), date("Last day, if it is another", "end", end), clock("Until", "end-time", endAt)),
			c.fields(ctx, field{"Where", "", where, 0}), h.Div(chatGrid.Sheet(), again, remind), c.fields(ctx, field{"Notes", "", text, 3}))
	case cards.KindTrip:
		add(c.fields(ctx, field{"Name", "Such as Lisbon in March.", title, 0}, field{"Where", "", where, 0}), h.Div(chatGrid.Sheet(), date("First day", "day", day), date("Last day", "end", end)), c.fields(ctx, field{"Notes", "", text, 3}),
			h.H2(chatSub.Sheet(), h.T("Itinerary")),
			h.Div(chatForm.Sheet(), h.ForSlice(legs.Get, func(l *legForm) int { return l.id }, nil, func(ctx context.Context, item rx.Read[*legForm], _ rx.Read[int]) h.Node {
				l := item.Peek()
				return c.legFields(ctx, l, l.id > fresh, func() {
					legs.Set(slices.DeleteFunc(slices.Clone(legs.Peek()), func(o *legForm) bool { return o == l }))
				})
			})),
			h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add a flight, a stay or anything else"), Variant: kit.Secondary, OnClick: func() {
				made++
				from := day.Peek()
				if l := legs.Peek(); len(l) > 0 && l[len(l)-1].day.Peek() != "" {
					from = l[len(l)-1].day.Peek()
				}
				legs.Set(append(slices.Clone(legs.Peek()), newLeg(made, cards.Leg{Kind: "flight", Day: from})))
			}})))
	case cards.KindPerson:
		add(c.fields(ctx, field{"Name", "", title, 0}, field{"Phone numbers", "One on each line, such as “mobile: +1 555 0100”.", phones, 2}, field{"Mail addresses", "One on each line.", emails, 2}, field{"Address", "", where, 2}),
			h.Div(chatGrid.Sheet(), c.fields(ctx, field{"Birthday", "1984-03-14, or 03-14 without the year.", birthday, 0}), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Remind me of it"), Value: alert, Options: alertOptions(e.Alert, false, e.Kind)})),
			c.fields(ctx, field{"Work", "", work, 0}, field{"Notes", "How you met, what they like, their children's names.", text, 3}, tagged))
	case cards.KindJournal:
		add(h.H2(chatHead.Sheet(), h.T(dayName(e.Day, nowDay()))), c.fields(ctx, field{"What happened", "", text, 12}, tagged))
	default:
		add(c.fields(ctx, field{"Title", "", title, 0}, field{"Note", "Markdown works: # headings, - lists, **bold**.", text, 12}, tagged), kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Keep it at the top"), Checked: pin}))
	}
	return h.Div(append(items, h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Save", put), c.small(ctx, "Cancel", func() {
		delete(c.cards, key)
		done(cards.Entry{Kind: e.Kind})
	})))...)
}

func (c *chatState) legFields(ctx context.Context, l *legForm, open bool, drop func()) h.Node {
	name := l.title.Peek()
	if name == "" {
		name = "Something new"
	}
	kinds := []kit.Option{}
	for _, k := range cards.LegKinds {
		kinds = append(kinds, kit.Option{Value: k[0], Label: kit.Lit(k[1])})
	}
	return h.Div(h.Attr("data-ec", "leg"), fold(ctx, name, open, func(ctx context.Context) h.Node {
		date := func(label, name string, v *rx.Signal[string]) h.Node {
			return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Value: v, Clearable: true})
		}
		clock := func(label, name string, v *rx.Signal[string]) h.Node {
			return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Kind: kit.DateClock, Value: v, Clearable: true})
		}
		return h.Div(chatForm.Sheet(),
			h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Kind"), Value: l.kind, Options: kinds}), c.fields(ctx, field{"What it is", "Such as TP204 Newark to Lisbon.", l.title, 0})),
			h.Div(chatGrid.Sheet(), date("Day", "leg-day", l.day), clock("From", "leg-time", l.time)),
			h.Div(chatGrid.Sheet(), date("Until the day", "leg-end", l.end), clock("Until", "leg-end-time", l.endTime)),
			h.Div(chatGrid.Sheet(), c.fields(ctx, field{"Place", "", l.where, 0}, field{"Booking number", "", l.ref, 0}, field{"Cost", "", l.cost, 0})),
			c.fields(ctx, field{"More about it", "", l.note, 2}),
			h.Div(c.small(ctx, "Take it out", drop)))
	}))
}
