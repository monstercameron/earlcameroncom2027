package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Learning: flashcards in the chat and on a page of their own, where they
// come back when it is time to practise them; and events for the calendar.

// cardKey is where this browser keeps how far the reader is with a card.
func cardKey(id string) string {
	f := fnv.New64a()
	_, _ = f.Write([]byte(id))
	return fmt.Sprintf("card:%x", f.Sum64())
}

// flash is a card to turn over, with what follows from knowing it or not.
func (c *chatState) flash(ctx context.Context, f cards.Flash, back *rx.Signal[bool], turn func(knew bool), more ...h.Item) h.Node {
	ref := &h.ElRef{}
	if c.flashKeys { // the card before this one had the focus
		c.flashKeys = false
		app.Go(ctx, func(context.Context) { ref.Focus() })
	}
	return h.Div(chatForm.Sheet(),
		h.Button(chatFlash.Sheet(), h.Ref(ref), h.Attr("type", "button"), h.Attr("data-ec", "flash"), h.OnClick(func(h.Event) { back.Set(!back.Peek()) }), h.OnKeyDown(func(e h.Event) {
			switch e.Key() {
			case "ArrowLeft":
				e.PreventDefault()
				c.flashKeys = true
				turn(false)
			case "ArrowRight":
				e.PreventDefault()
				c.flashKeys = true
				turn(true)
			}
		}),
			h.Span(chatFlashText.Sheet(), h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string {
				if back.Get(t) {
					return f.Back
				}
				return f.Front
			})),
			h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string {
				if back.Get(t) {
					return "Turn it back"
				}
				return "Turn it over"
			}))),
		h.Div(append([]h.Item{chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Again"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { turn(false) }}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("I know it"), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() { turn(true) }})}, more...)...))
}

type deckState struct {
	left  *rx.Signal[[]int] // still to learn, the one in hand first
	back  *rx.Signal[bool]
	known int
}

// deckKept is a deckState in this browser.
type deckKept struct {
	Left  []int `json:"l"`
	Known int   `json:"k"`
}

func (c *chatState) deck(ctx context.Context, id string, v cards.Deck) h.Node {
	key := cardKey(c.rc.PeekQuery("c") + id)
	s := kept(c, id, func() *deckState {
		s := &deckState{left: rx.NewEqual(seq(len(v.Cards)), never), back: rx.New(false)}
		var was deckKept
		if json.Unmarshal([]byte(keptLocal(key)), &was) == nil && len(was.Left)+was.Known == len(v.Cards) && !slices.ContainsFunc(was.Left, func(i int) bool { return i < 0 || i >= len(v.Cards) }) {
			s.known = was.Known
			s.left.Set(was.Left)
		}
		return s
	})
	put := func(l []int) {
		s.back.Set(false)
		s.left.Set(l)
		if !c.temp.Peek() {
			b, _ := json.Marshal(deckKept{l, s.known})
			keepLocal(key, string(b))
		}
	}
	turn := func(knew bool) {
		l := slices.Clone(s.left.Peek())
		if len(l) == 0 {
			return
		}
		first := l[0]
		if knew {
			l = l[1:]
			s.known++
		} else {
			l = append(l[1:], first)
		}
		if !c.temp.Peek() { // a chat that leaves no trace leaves none here
			c.learnt(ChatMarkIn{Title: v.Title, Cards: v.Cards, Fronts: []string{v.Cards[first].Front}, Knew: knew}, nil)
		}
		put(l)
	}
	again := func(order []int) { s.known = 0; put(order) }
	rows := make([][]string, len(v.Cards))
	for i, f := range v.Cards {
		rows[i] = []string{f.Front, f.Back}
	}
	all := []h.Item{chatKeys.Sheet()}
	for _, f := range v.Cards {
		all = append(all, h.Dt(h.T(f.Front)), h.Dd(chatLeft.Sheet(), h.T(f.Back)))
	}
	toStudy := h.WhenItem(!c.temp.Peek(), c.small(ctx, "See what you're learning", func() { c.nav("view", "study", "a", "", "v", "") }))
	return slip("Flashcards", hue(emerald), slipTitle(v.Title),
		h.Div(h.Key(func(t *rx.Track) string { return fmt.Sprint(s.left.Get(t)) }, func(ctx context.Context, _ string) h.Node {
			l := s.left.Peek()
			if len(l) == 0 {
				return h.Div(chatForm.Sheet(), h.P(chatQuizAsk.Sheet(), h.Attr("role", "status"), h.T("You know all "+count(len(v.Cards), "card")+".")), h.WhenItem(!c.temp.Peek(), h.P(meta.Sheet(), h.T("They come back under Study when it's time to practise them again."))),
					h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Go through them again"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { again(seq(len(v.Cards))) }}), toStudy))
			}
			return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T(fmt.Sprintf("%d known, %d to go", s.known, len(l)))),
				c.flash(ctx, v.Cards[l[0]], s.back, turn, c.small(ctx, "Shuffle", func() {
					l := slices.Clone(s.left.Peek())
					rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
					put(l)
				})))
		})),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Save as CSV", func() { saveText(firstWords(v.Title, "csv")+".csv", "text/csv", csvOf(rows)) })),
		h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"), h.Summary(h.T("All "+count(len(v.Cards), "card"))), h.Dl(all...)))
}

// learnt tells the server what the reader knew.
func (c *chatState) learnt(in ChatMarkIn, then func(ChatStudy)) {
	in.Conv = c.rc.PeekQuery("c")
	do(c, ChatMarkCard, in, func(v ChatStudy) {
		if v.New {
			c.reloadShelf()
		}
		if then != nil {
			then(v)
		}
	})
}

// ---- The page of what the owner is learning ---------------------------------------------------

// practice is a card of a deck to go through now.
type practice struct {
	deck, title string
	card        cards.Flash
}

func (c *chatState) study(ctx context.Context, l ChatLibrary) h.Node {
	decks, ready := rx.NewEqual([]ChatStudy(nil), never), rx.New(0)
	now := rx.NewEqual([]practice(nil), never) // being gone through
	busy, done := rx.New(false), 0
	load := func() {
		app.Go(ctx, func(ctx context.Context) {
			v, err := ChatStudies.Call(ctx, struct{}{})
			if err != nil {
				c.fail(err)
				return
			}
			decks.Set(v)
			ready.Update(func(n int) int { return n + 1 })
		})
	}
	load()
	begin := func(in []ChatStudy, all bool) {
		at, list := time.Now().Unix(), []practice{}
		for _, d := range in {
			for _, k := range d.Cards {
				if all || k.Due > 0 && k.Due <= at {
					list = append(list, practice{d.ID, d.Title, k.Flash})
				}
			}
		}
		rand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		done = 0
		now.Set(list)
		busy.Set(len(list) > 0)
	}
	remind := rx.New(l.Prefs.Look["study"] == "daily")
	return h.Div(chatStack.Sheet(), h.Attr("data-ec", "study"),
		h.P(chatLead.Sheet(), h.T("Flashcards you've gone through in a chat, and quiz questions you missed. A card you know comes back after a day, then after longer and longer. One you don't know comes back in ten minutes.")),
		h.Div(h.IfElse(busy.Get, func(ctx context.Context) h.Node {
			back := rx.New(false)
			end := func() { busy.Set(false); load() }
			return h.Div(h.Key(func(t *rx.Track) string { return fmt.Sprint(done, len(now.Get(t))) }, func(ctx context.Context, _ string) h.Node {
				list := now.Peek()
				if len(list) == 0 {
					return h.Div(chatForm.Sheet(), h.P(chatQuizAsk.Sheet(), h.Attr("role", "status"), h.T("That's all for now.")), h.Div(c.small(ctx, "Back to your decks", end)))
				}
				p := list[0]
				return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T(fmt.Sprintf("%s. %d done, %d to go.", strings.TrimRight(p.title, "."), done, len(list)))),
					c.flash(ctx, p.card, back, func(knew bool) {
						c.learnt(ChatMarkIn{Title: p.title, Fronts: []string{p.card.Front}, Knew: knew}, nil)
						next := slices.Clone(now.Peek()[1:])
						if !knew {
							next = append(next, p)
						}
						done++
						back.Set(false)
						now.Set(next)
					}, c.small(ctx, "Stop here", end)))
			}))
		}, func(ctx context.Context) h.Node {
			return h.Div(chatStack.Sheet(), h.Div(h.Key(ready.Get, func(ctx context.Context, n int) h.Node {
				if n == 0 {
					return h.P(meta.Sheet(), h.T("Looking…"))
				}
				ds := decks.Peek()
				if len(ds) == 0 {
					return h.Div(chatForm.Sheet(), h.P(h.T("You aren't learning anything yet. Ask for flashcards or a quiz in a chat; what you go through there comes back here.")), h.Div(c.small(ctx, "Ask for some", func() { c.nav("view", "", "c", "") })))
				}
				due, items := 0, []h.Item{chatStack.Sheet()}
				for _, d := range ds {
					due += dueNow(d)
				}
				if due > 0 {
					items = append(items, h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Practise the " + count(due, "card") + " that " + flip(due == 1, "is", "are") + " due"), OnClick: func() { begin(ds, false) }, Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})))
				} else {
					items = append(items, h.P(h.T(nextDue(ds))))
				}
				for _, d := range ds {
					items = append(items, c.studyDeck(ctx, d, func() { begin([]ChatStudy{d}, dueNow(d) == 0) }, load))
				}
				return h.Div(items...)
			})),
				kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Remind me each morning when cards are due"), On: remind, OnChange: func(on bool) {
					c.prefs(func(p *ChatPrefs) {
						if p.Look["study"] = ""; on {
							p.Look["study"] = "daily"
						}
					}, flip(on, "You'll get a notification after nine, on the devices where notifications are on.", "No more reminders."))
				}}))
		})))
}

func dueNow(d ChatStudy) (n int) {
	for _, k := range d.Cards {
		if k.Due > 0 && k.Due <= time.Now().Unix() {
			n++
		}
	}
	return
}

// nextDue says when the next card is due.
func nextDue(ds []ChatStudy) string {
	next := int64(0)
	for _, d := range ds {
		for _, k := range d.Cards {
			if k.Due > 0 && (next == 0 || k.Due < next) {
				next = k.Due
			}
		}
	}
	if next == 0 {
		return "Nothing is due."
	}
	switch in := time.Until(time.Unix(next, 0)); {
	case in < time.Hour:
		return "Nothing is due just now. The next card comes back in " + count(max(int(in.Minutes())+1, 1), "minute") + "."
	case in < 24*time.Hour:
		return "Nothing is due just now. The next card comes back in " + count(int(in.Hours())+1, "hour") + "."
	}
	return "Nothing is due. The next card comes back on " + shortDate(next) + "."
}

func (c *chatState) studyDeck(ctx context.Context, d ChatStudy, practise, load func()) h.Node {
	firm, due := 0, dueNow(d)
	for _, k := range d.Cards {
		if k.Firm {
			firm++
		}
	}
	about := count(len(d.Cards), "card") + ", " + fmt.Sprint(firm) + " well known"
	if due > 0 {
		about += ", " + fmt.Sprint(due) + " due"
	}
	fix := func(in ChatStudyFixIn, said string) {
		do(c, ChatStudyFix, in, func(struct{}) { c.say(said); load(); c.reloadShelf() })
	}
	list := func(ctx context.Context) h.Node {
		rows := []h.Item{chatRows2.Sheet()}
		for _, k := range d.Cards {
			state := ""
			switch {
			case k.Due == 0:
				state = "Not seen yet"
			case k.Missed > 0:
				state = "Missed " + count(k.Missed, "time")
			}
			front, back, open := rx.New(k.Front), rx.New(k.Back), rx.New(false)
			rows = append(rows, h.Li(h.IfElse(open.Get, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Front", "", front, 1}, field{"Back", "", back, 2}),
					h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Save the card", func() {
						fix(ChatStudyFixIn{Deck: d.ID, Front: k.Front, To: &cards.Flash{Front: front.Peek(), Back: back.Peek()}}, "Saved.")
					}), c.small(ctx, "Cancel", func() { open.Set(false) })))
			}, func(ctx context.Context) h.Node {
				return h.Div(chatFact.Sheet(), h.Span(h.Strong(h.T(k.Front)), h.Br(), h.T(k.Back), h.WhenItem(state != "", h.Span(meta.Sheet(), h.Br(), h.T(state)))),
					h.Div(chatWaitActs.Sheet(), c.small(ctx, "Change", func() { open.Set(true) }), c.small(ctx, "Remove", func() { fix(ChatStudyFixIn{Deck: d.ID, Front: k.Front}, "The card is gone.") })))
			})))
		}
		front, back := rx.New(""), rx.New("")
		return h.Div(chatForm.Sheet(), h.Ul(rows...), h.Div(chatGrid.Sheet(), c.fields(ctx, field{"Front of a new card", "", front, 0}, field{"Back", "", back, 0})),
			h.Div(c.small(ctx, "Add the card", func() {
				fix(ChatStudyFixIn{Deck: d.ID, To: &cards.Flash{Front: front.Peek(), Back: back.Peek()}}, "Added.")
			})))
	}
	sure := rx.New(false)
	return h.Section(chatForm.Sheet(), h.Attr("data-ec", "deck"), h.Attr("aria-label", d.Title), h.H2(chatHead.Sheet(), h.T(d.Title)), h.P(meta.Sheet(), h.T(about)),
		h.Div(h.IfElse(sure.Get, func(ctx context.Context) h.Node {
			return c.confirm(ctx, "Delete this deck and how far you are with it?", func() { sure.Set(false) }, func() { fix(ChatStudyFixIn{Deck: d.ID}, "The deck is gone.") })
		}, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), chatLeft.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(flip(due > 0, "Practise", "Go through all")), Variant: kit.Secondary, OnClick: practise, Common: kit.Common{Size: kit.SizeSm}}),
				h.WhenItem(d.Conv != "", c.small(ctx, "Open the chat", func() { c.nav("view", "", "c", d.Conv) })), c.small(ctx, "Delete", func() { sure.Set(true) }))
		})),
		fold(ctx, "The cards", false, list))
}

// ---- Events -----------------------------------------------------------------------------------------

func (c *chatState) events(ctx context.Context, v cards.Events) h.Node {
	l := cards.Soonest(v.Events)
	rows := []h.Item{chatRows2.Sheet()}
	save := func(l []cards.Happening) {
		saveText(cutText(strings.Trim(firstWords(l[0].Title, "ics"), ". "), 40)+".ics", "text/calendar", cards.ICS(l, time.Now()))
	}
	for _, e := range l {
		rows = append(rows, h.Li(chatFact.Sheet(), h.Attr("data-ec", "event"), h.Span(h.Strong(h.T(e.Title)), h.Br(), h.T(e.Said()),
			h.WhenItem(e.Where != "", h.Group(h.Br(), h.T(e.Where))), h.WhenItem(e.About != "", h.Span(meta.Sheet(), h.Br(), h.T(e.About)))),
			h.Div(chatWaitActs.Sheet(), h.WhenItem(len(l) > 1, c.small(ctx, "Add this one", func() { save([]cards.Happening{e}) })),
				h.A(chatPick.Sheet(), h.Href(e.Google()), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T("Google Calendar")))))
	}
	return slip(flip(len(l) == 1, "An event", "Events"), hue(cobalt), h.Ul(rows...),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(flip(len(l) == 1, "Add to calendar", "Add all to calendar")), OnClick: func() { save(l) }, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}})),
		h.P(meta.Sheet(), h.T("This saves a file that your calendar app opens.")))
}

func flip[T any](yes bool, a, b T) T {
	if yes {
		return a
	}
	return b
}
