package ui

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The owner's calendar: a page of its own, the card in a reply, and where
// Google is signed in to. And the library, the documents Glimmer can search.

const dayISO = "2006-01-02"

var (
	chatAgendaPage = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: start; gap: var(--fw-space-lg) var(--fw-space-xl)", "grid-template-columns: minmax(0, 1fr)")
	chatAgendaDay  = sheet("display: grid; gap: var(--fw-space-2xs); padding-block: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border)")
	chatAgendaRow  = sheet("display: grid; grid-template-columns: 7.5rem minmax(0, 1fr); gap: var(--fw-space-sm); padding-block: 0.2rem; overflow-wrap: anywhere", "grid-template-columns: 6.75rem minmax(0, 1fr)")
)

// chatDayMark is a line under a day, longer the more there is.
var chatDayMark = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: block; block-size: 2px; margin: 1px auto 0; background: currentColor; inline-size: 0"),
		css.AttrSel(`[data-on="1"]`, css.Decls("inline-size: 0.4rem")), css.AttrSel(`[data-on="2"]`, css.Decls("inline-size: 0.8rem")), css.AttrSel(`[data-on="3"]`, css.Decls("inline-size: 1.2rem")))
}}

var chatSteps = sheet("margin: 0; padding-inline-start: 1.4em; display: grid; gap: var(--fw-space-xs); overflow-wrap: anywhere; list-style: decimal")

func dayName(iso, today string) string {
	d, err := time.Parse(dayISO, iso)
	if err != nil {
		return iso
	}
	name := d.Format("Monday, 2 January")
	if t, err := time.Parse(dayISO, today); err == nil {
		switch {
		case iso == today:
			name = "Today, " + d.Format("2 January")
		case d.Equal(t.AddDate(0, 0, 1)):
			name = "Tomorrow, " + d.Format("2 January")
		case d.Year() != t.Year():
			name += " " + d.Format("2006")
		}
	}
	return name
}

// agendaDays lists what is on. With all, days without anything are listed
// too; otherwise they are named at the end.
func (c *chatState) agendaDays(a cards.Agenda, all bool) h.Node {
	title := h.H3
	if all { // it is on the page itself, under no other heading
		title = h.H2
	}
	out, free := []h.Item{chatRows2.Sheet()}, []string{}
	for _, d := range a.Days() {
		if len(d.Events) == 0 && !all {
			day, _ := time.Parse(dayISO, d.Date)
			free = append(free, day.Format("Monday"))
			continue
		}
		rows := []h.Item{chatRows2.Sheet()}
		for _, e := range d.Events {
			rows = append(rows, c.meetingRow(e, d.Date))
		}
		for _, p := range d.Clashes() {
			rows = append(rows, h.Li(h.Attr("data-ec", "clash"), h.T("At the same time: "+p[0].Title+" and "+p[1].Title+".")))
		}
		body := h.Node(h.Ul(rows...))
		if len(d.Events) == 0 {
			body = h.P(meta.Sheet(), h.T("Nothing on."))
		}
		out = append(out, h.Li(chatAgendaDay.Sheet(), h.Attr("data-day", d.Date), title(chatSub.Sheet(), h.T(dayName(d.Date, a.Today))), body))
	}
	if len(free) == len(a.Days()) {
		return h.P(h.T("Nothing on."))
	}
	return h.Div(h.Ul(out...), h.WhenItem(len(free) > 0, h.P(meta.Sheet(), h.T("Nothing on: "+strings.Join(free, ", ")+"."))),
		h.WhenItem(a.Cut, h.P(meta.Sheet(), h.T("There is more than fits here."))),
		h.WhenItem(len(a.Missed) > 0, h.P(meta.Sheet(), h.T("These calendars couldn't be read: "+strings.Join(a.Missed, ", ")+"."))))
}

func (c *chatState) meeting(e cards.Meeting) h.Node {
	title := h.Node(h.Strong(h.T(e.Title)))
	out := func(to string, body h.Item) h.Node {
		return h.A(h.Href(safeLinkURL(to)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), body)
	}
	if e.Link != "" {
		title = out(e.Link, title)
	}
	if e.Kind != "" { // its id is the kind, the entry and the day
		if l := strings.Split(e.ID, "-"); len(l) > 1 {
			title = c.link(title, "view", "notebook", "k", e.Kind, "e", l[1])
		}
	}
	var more []string
	for _, s := range []string{e.Where, strings.Join(e.With, ", "), e.Calendar, map[string]string{"asked": "You haven't answered this invitation", "maybe": "You said maybe"}[e.State]} {
		if s != "" {
			more = append(more, s)
		}
	}
	if e.Task {
		more = append(more, "A task for Glimmer")
	}
	if s := map[string]string{cards.KindTodo: "To-do", cards.KindPlan: "In your notebook", cards.KindTrip: "Trip", cards.KindPerson: "Birthday"}[e.Kind]; s != "" {
		more = append(more, s)
	}
	return h.Div(title, h.WhenItem(e.Call != "", h.Group(h.T(" "), out(e.Call, h.Group(h.T("Join"), h.Span(ds.SrOnly, h.T(" "+e.Title)))))),
		h.WhenItem(len(more) > 0, h.Div(meta.Sheet(), h.T(strings.Join(more, ". ")))), h.WhenItem(e.About != "", h.Div(meta.Sheet(), h.T(cutText(e.About, 200)))))
}

// agendaCard is the calendar in a reply.
func (c *chatState) agendaCard(ctx context.Context, v cards.Agenda) h.Node {
	from, _ := time.Parse(dayISO, v.From)
	to, _ := time.Parse(dayISO, v.To)
	when := from.Format("Monday, 2 January")
	if to.After(from) {
		when = from.Format("2 January") + " to " + to.Format("2 January")
	}
	return slip("Your calendar", hue(cobalt), slipTitle(when), c.agendaDays(v, false), h.Div(c.small(ctx, "Open the calendar", func() { c.nav("view", "calendar", "a", "", "v", "") })))
}

// weekAsk is what the button on the calendar page asks.
const weekAsk = "How does my week look coming up?"

// askNew sends a message as the first of a new chat.
func (c *chatState) askNew(text string) {
	c.sendNext = text
	if was := c.conv; was == "" {
		c.newChat()
		c.sendIt()
		return
	}
	c.newChat()
}

// sendIt sends what waits for a new chat to be open.
func (c *chatState) sendIt() {
	if text := c.sendNext; text != "" {
		c.sendNext = ""
		app.Go(c.ctx, func(context.Context) { c.send(ChatSendIn{Text: text}, nil) })
	}
}

func (c *chatState) calendar(ctx context.Context, _ ChatLibrary) h.Node {
	now := time.Now()
	today := a11y.CalendarDate{Year: now.Year(), Month: now.Month(), Day: now.Day()}
	picked, month := rx.New(now.Format(dayISO)), rx.New(now.Format("2006-01")+"-01")
	// Some months are loaded at once, so that looking around needs no wait.
	got, tick, busy := cards.Agenda{}, rx.New(0), rx.New(true)
	why := rx.New("")
	load := func(day time.Time) {
		first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
		in := ChatAgendaIn{From: first.AddDate(0, -1, -7).Format(dayISO), To: first.AddDate(0, 4, 7).Format(dayISO), TZ: localZone()}
		busy.Set(true)
		app.Go(ctx, func(ctx context.Context) {
			v, err := ChatAgenda.Call(ctx, in)
			busy.Set(false)
			if err != nil {
				c.fail(err)
				return
			}
			got = v.Agenda
			why.Set(v.Problem)
			tick.Update(func(n int) int { return n + 1 })
		})
	}
	c.onBook(ctx, func() {
		if d, err := time.Parse(dayISO, picked.Peek()); err == nil {
			load(d)
		}
	})
	near := func(iso string, days int) { // loads what is on around a day that is out of reach
		if d, err := time.Parse(dayISO, iso); err == nil && !busy.Peek() && got.From != "" && (iso < got.From || d.AddDate(0, 0, days).Format(dayISO) > got.To) {
			load(d)
		}
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { near(month.Get(t), 41) })
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { near(picked.Get(t), 6) })
	week := func() cards.Agenda {
		v := got
		d, err := time.Parse(dayISO, picked.Peek())
		if err != nil {
			d = now
		}
		v.From, v.To = d.Format(dayISO), d.AddDate(0, 0, 6).Format(dayISO)
		return v
	}
	state := h.Div(h.Key(why.Get, func(ctx context.Context, s string) h.Node {
		if s == "" {
			return h.Div()
		}
		return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.P(h.T(s)), c.small(ctx, "Open Settings", func() { c.nav("view", "settings") }))
	}))
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "calendar"), state,
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(weekAsk), Variant: kit.Secondary, OnClick: func() { c.askNew(weekAsk) }}),
			c.small(ctx, "Today", func() { picked.Set(now.Format(dayISO)); month.Set(now.Format("2006-01") + "-01") }),
			c.small(ctx, "Look again", func() {
				if d, err := time.Parse(dayISO, picked.Peek()); err == nil {
					load(d)
				}
			})),
		h.Div(chatAgendaPage.Sheet(),
			h.Div(h.Key(tick.Get, func(ctx context.Context, _ int) h.Node {
				counts := map[string]int{}
				for _, d := range got.Days() {
					counts[d.Date] = len(d.Events)
				}
				return widgets.Calendar(ctx, widgets.CalendarOpts{Common: kit.Common{AriaLabel: kit.Lit("Choose a day")}, Value: picked, Month: month, Today: &today,
					FormatDate: func(_ context.Context, d a11y.CalendarDate) kit.Text {
						return kit.Lit(time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC).Format("Monday, 2 January 2006"))
					},
					DayMeta: func(d a11y.CalendarDate) widgets.CalendarDayMeta {
						if n := counts[d.ISO()]; n > 0 { // its own count would be read as part of the date
							return widgets.CalendarDayMeta{Label: kit.Lit(count(n, "event"))}
						}
						return widgets.CalendarDayMeta{}
					},
					DayContent: func(_ context.Context, d a11y.CalendarDate) h.Node {
						return h.Span(chatDayMark.Sheet(), h.Attr("aria-hidden", "true"), h.Attr("data-on", strconv.Itoa(min(counts[d.ISO()], 3))))
					}})
			})),
			h.Div(h.Attr("aria-live", "polite"), h.Key(func(t *rx.Track) [3]any { return [3]any{tick.Get(t), picked.Get(t), busy.Get(t) && got.From == ""} }, func(_ context.Context, _ [3]any) h.Node {
				if got.From == "" {
					return h.P(meta.Sheet(), h.T(flip(busy.Peek(), "Looking at your calendar…", "The calendar couldn't be read.")))
				}
				return c.agendaDays(week(), true)
			}))))
}

// ---- Google ---------------------------------------------------------------------------------------

func (c *chatState) google(ctx context.Context, g ChatGoogle) h.Node {
	back := pageOrigin() + "/chat/oauth"
	client, secret := rx.New(g.Client), rx.New("")
	out := func(to, words string) h.Node {
		return h.A(h.Href(to), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(words))
	}
	setup := func(ctx context.Context) h.Node {
		hint := "It is kept on the server."
		if g.Ready {
			hint = "One is saved. Write another to replace it."
		}
		return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T("Google only lets a program in that has a client of its own. You make it once, for free:")),
			h.Ol(chatSteps.Sheet(),
				h.Li(h.T("In the "), out("https://console.cloud.google.com/projectcreate", "Google Cloud console"), h.T(", make a project with any name.")),
				h.Li(h.T("Turn on the "), out("https://console.cloud.google.com/apis/library/calendar-json.googleapis.com", "Calendar API"), h.T(" and the "), out("https://console.cloud.google.com/apis/library/gmail.googleapis.com", "Gmail API"), h.T(" for it.")),
				h.Li(h.T("Under "), out("https://console.cloud.google.com/auth/overview", "Google Auth Platform"), h.T(", choose Get started, fill in a name and your address, and choose External. Then, under Audience, choose Publish app. Without that, the sign-in ends after a week.")),
				h.Li(h.T("Under "), out("https://console.cloud.google.com/auth/clients", "Clients"), h.T(", create one for a web application, with this as an authorised redirect address: "), h.Code(h.T(back))),
				h.Li(h.T("Put its ID and secret here, or paste the whole file it offers for download as the ID."))),
			c.fields(ctx, field{"Google client ID", "It ends in .apps.googleusercontent.com", client, 0}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Google client secret"), Name: "google-secret", Kind: kit.KindPassword, Autocomplete: "off", Value: secret, Common: kit.Common{Description: kit.Lit(hint)}}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Save", func() {
				do(c, ChatSaveGoogle, ChatGoogleIn{Client: client.Peek(), Secret: secret.Peek()}, func(struct{}) {
					secret.Set("")
					c.reloadShelf()
					c.say("Saved. Now sign in to Google.")
				})
			})))
	}
	items := []h.Item{chatForm.Sheet(), h.Attr("data-ec", "google"), h.P(meta.Sheet(), h.T("Glimmer can read your Google calendars and search your Gmail, so that you can ask how your week looks. It can't change, send or delete anything. What it reads goes to your own model, and stays in the chat where you asked."))}
	signIn := func() { c.googleIn() }
	switch {
	case g.Mail || g.Calendar:
		what := map[[2]bool]string{{true, true}: "Your calendar and your mail are", {true, false}: "Your calendar is", {false, true}: "Your mail is"}[[2]bool{g.Calendar, g.Mail}]
		who := ""
		if g.Email != "" {
			who = " as " + g.Email
		}
		items = append(items, h.P(h.T(what+" connected"+who+".")), h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Open the calendar", func() { c.nav("view", "calendar") }), c.small(ctx, "Sign in again", signIn),
			c.small(ctx, "Sign out of Google", func() {
				do(c, ChatGoogleOut, struct{}{}, func(struct{}) { c.reloadShelf(); c.say("Signed out of Google.") })
			})))
	case g.Ready:
		say := "One step is left: sign in and tick both boxes. Google warns that it hasn't checked this app; it is your own, so choose Advanced and go on."
		if g.Ended {
			say = "The sign-in to Google has ended. Sign in again to go on."
		}
		items = append(items, h.P(h.T(say)), h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign in to Google"), OnClick: signIn, Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})))
	}
	return h.Div(append(items, fold(ctx, flip(g.Ready, "The Google client", "Set it up"), !g.Ready, setup))...)
}

func (c *chatState) googleIn() {
	c.pop.show("Sign in to Google", func(ctx context.Context) h.Node {
		page, why := rx.New(""), rx.New("")
		app.Go(ctx, func(ctx context.Context) {
			if p, err := ChatGoogleTo.Call(ctx, pageOrigin()); err != nil {
				why.Set(messageOf(err))
			} else {
				page.Set(p)
			}
		})
		return h.Div(chatForm.Sheet(), h.Div(h.Key(func(t *rx.Track) string { return page.Get(t) + why.Get(t) }, func(ctx context.Context, _ string) h.Node {
			switch {
			case why.Peek() != "":
				return h.P(h.Attr("role", "alert"), h.T(why.Peek()))
			case page.Peek() == "":
				return h.P(meta.Sheet(), h.Attr("role", "status"), h.T("One moment…"))
			}
			return h.Div(chatForm.Sheet(), h.P(h.T("Google's page opens in a new tab. When you've agreed there, come back here.")),
				h.Div(c.save(ctx, "Open Google's page", func() { openTab(page.Peek()); c.pop.open.Set(false) })))
		})))
	})
}

// ---- The library ------------------------------------------------------------------------------------

// papers are the documents Glimmer can search by what they mean.
func (c *chatState) papers(ctx context.Context) h.Node {
	got, why, asks := rx.NewEqual([]ChatPaper(nil), never), rx.New(""), 0
	var load func()
	load = func() {
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatPapers.Call(ctx, struct{}{})
			if err != nil {
				why.Set(messageOf(err))
				return
			}
			why.Set("")
			got.Set(l)
			if asks++; asks < 200 && slices.ContainsFunc(l, func(p ChatPaper) bool { return p.State == "in_progress" }) {
				rx.After(ctx, 3*time.Second, load)
			}
		})
	}
	load()
	fix := func(in ChatPaperFix, said string) {
		do(c, ChatFixPaper, in, func(struct{}) { asks = 0; load(); c.say(said) })
	}
	return h.Section(chatForm.Sheet(), h.Attr("data-ec", "library"), h.H2(chatHead.Sheet(), h.T("Library")),
		h.P(meta.Sheet(), h.T("Documents that Glimmer can search in every chat, by what they mean and not only by their words. They are kept on your own computer.")),
		h.Div(h.Key(func(t *rx.Track) string { b, _ := json.Marshal(got.Get(t)); return why.Get(t) + string(b) }, func(ctx context.Context, _ string) h.Node {
			if s := why.Peek(); s != "" {
				return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.P(h.Attr("role", "status"), h.T(s)), c.small(ctx, "Try again", load))
			}
			rows := []h.Item{chatRows2.Sheet()}
			for _, p := range got.Peek() {
				state := map[string]string{"in_progress": "Being read", "failed": "It couldn't be read. " + p.Why}[p.State]
				rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.A(h.Href(safeLinkURL(p.URL)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(p.Name)), h.WhenItem(state != "", h.Span(meta.Sheet(), h.Br(), h.T(state)))),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Take out"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Take out " + p.Name)}, OnClick: func() { fix(ChatPaperFix{Drop: p.ID}, p.Name+" is out of the library. The file is still here.") }})))
			}
			if len(rows) == 1 {
				return h.P(meta.Sheet(), h.T("There's nothing in it yet."))
			}
			return h.Ul(rows...)
		})),
		h.Div(c.small(ctx, "Put a file in the library", func() {
			c.pickFile("Your files", "Put in", func(f ChatFile) { fix(ChatPaperFix{Add: f.ID}, f.Name+" is in the library.") })
		})))
}
