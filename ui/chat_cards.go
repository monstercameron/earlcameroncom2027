package ui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The interactive cards in a reply: questions to tap, a plan to agree to, a
// quiz, flashcards, a recipe, a translation, the weather, and a connector
// that waits for the owner's word.

// kept is what the reader has done with a card. It outlives the card, which
// is drawn again whenever it scrolls back into view.
func kept[T any](c *chatState, key string, fresh func() *T) *T {
	if v, ok := c.cards[key].(*T); ok {
		return v
	}
	v := fresh()
	c.cards[key] = v
	return v
}

// card draws what a tool call shows, or returns false if there's nothing.
// turn is the reply it is in, "" while that is being written.
func (c *chatState) card(ctx context.Context, t *ChatTool, turn string) (h.Node, bool) {
	if t.Data == "" {
		return nil, false
	}
	key := t.ID + t.Data
	switch t.Name {
	case "ask_reader":
		return drawn(t, func(v cards.Questions) h.Node { return c.questions(ctx, key, turn, v) })
	case "propose_plan":
		return drawn(t, func(v cards.Plan) h.Node { return c.plan(ctx, key, turn, v) })
	case "look_at_page":
		return drawn(t, func(v cards.Look) h.Node { return c.lookCard(t.ID, v) })
	case "make_quiz":
		return drawn(t, func(v cards.Quiz) h.Node { return c.quiz(ctx, key, v) })
	case "make_flashcards":
		return drawn(t, func(v cards.Deck) h.Node { return c.deck(ctx, key, v) })
	case "show_recipe":
		return drawn(t, func(v cards.Recipe) h.Node { return c.recipe(ctx, key, v) })
	case "show_events":
		return drawn(t, func(v cards.Events) h.Node { return c.events(ctx, v) })
	case "show_translation":
		return drawn(t, func(v cards.Translation) h.Node { return c.translation(ctx, v) })
	case "start_chats":
		return drawn(t, func(v cards.Sides) h.Node { return c.sides(ctx, v) })
	case "read_calendar":
		return drawn(t, func(v cards.Agenda) h.Node { return c.agendaCard(ctx, v) })
	case "save_todos", "save_plans", "save_trip", "save_note", "write_journal", "save_people":
		return drawn(t, func(v cards.Kept) h.Node {
			b := cards.BookView{Entries: v.Entries}
			for _, e := range v.Entries {
				b.IDs = append(b.IDs, e.ID)
			}
			return c.bookCard(ctx, key, b)
		})
	case "show_notebook":
		return drawn(t, func(v cards.BookView) h.Node { return c.bookCard(ctx, key, v) })
	case "weather":
		return drawn(t, func(v cards.Weather) h.Node { return c.weather(ctx, v) })
	case "find_places":
		return drawn(t, func(v cards.Places) h.Node { return c.atlas(ctx, key, v) })
	}
	if t.Status == "asking" {
		if v, ok := cards.Parse[cards.Form](t.Data); ok && (v.URL != "" || len(v.Fields) > 0 || v.Message != "") {
			return c.connForm(ctx, t.ID, v), true
		}
		return drawn(t, func(v cards.Approval) h.Node { return c.approval(ctx, t.ID, v) })
	}
	return nil, false
}

func drawn[T any](t *ChatTool, fn func(T) h.Node) (h.Node, bool) {
	v, ok := cards.Parse[T](t.Data)
	if !ok {
		return nil, false
	}
	return fn(v), true
}

// slip is the paper a card is on.
func slip(label string, items ...h.Item) h.Node {
	return h.Section(append([]h.Item{chatSlip.Sheet(), h.Attr("data-ec", "card"), h.Attr("aria-label", label)}, items...)...)
}

func slipTitle(s string) h.Node { return h.H2(chatSlipTitle.Sheet(), h.T(s)) }

// choice is an option to tap. on says whether it is picked.
func choice(label h.Item, on func(*rx.Track) bool, fn func(), more ...h.Item) h.Node {
	return h.Button(append([]h.Item{chatChoice.Sheet(), h.Attr("type", "button"), h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(on(t)) }),
		h.OnClick(func(h.Event) { fn() }), label}, more...)...)
}

// latest says whether a reply is the last thing said, so that a card in it
// can still be answered.
func (c *chatState) latest(turn string) func(*rx.Track) bool {
	return func(t *rx.Track) bool {
		l := c.turns.Get(t)
		return turn != "" && !c.live.Get(t) && len(l) > 0 && l[len(l)-1].ID == turn
	}
}

// respond sends the answer to a card, as research if the question was.
func (c *chatState) respond(turn, text string) {
	in, parent := ChatSendIn{Parent: turn, Text: text}, ""
	for _, t := range c.turns.Peek() {
		if t.ID == turn {
			parent = t.Parent
		}
	}
	for _, t := range c.turns.Peek() {
		if t.ID == parent {
			in.ChatWay = t.ChatWay
		}
	}
	c.send(in, nil)
}

// ---- Questions ---------------------------------------------------------------------------

type asked struct {
	picks []*rx.Signal[[]string]
	other []*rx.Signal[string]
}

// ownWords labels the box for typing under a question.
var ownWords = map[string]string{"one": "Add detail, or write another answer", "many": "Add detail, or write another answer", "rank": "Anything to add", "text": "Your answer"}

func (c *chatState) questions(ctx context.Context, id, turn string, v cards.Questions) h.Node {
	s := kept(c, id, func() *asked {
		s := &asked{}
		for _, q := range v.Questions {
			picks := []string{}
			if q.Kind == "rank" {
				picks = slices.Clone(q.Options)
			}
			s.picks, s.other = append(s.picks, rx.NewEqual(picks, never)), append(s.other, rx.New(""))
		}
		return s
	})
	open := c.latest(turn)
	alone := len(v.Questions) == 1 && v.Questions[0].Kind == "one"
	answer := func(i int) string {
		l := slices.Clone(s.picks[i].Peek())
		if v.Questions[i].Kind == "rank" {
			for n := range l {
				l[n] = strconv.Itoa(n+1) + ". " + l[n]
			}
		}
		if o := strings.TrimSpace(s.other[i].Peek()); o != "" {
			l = append(l, o)
		}
		return strings.Join(l, ", ")
	}
	send := func() {
		var out []string
		for i, q := range v.Questions {
			if a := answer(i); a != "" {
				out = append(out, q.Ask+" "+a)
			}
		}
		if len(v.Questions) == 1 && len(out) == 1 && (alone || v.Questions[0].Kind == "text") {
			out = []string{answer(0)}
		}
		if len(out) > 0 {
			c.respond(turn, strings.Join(out, "\n"))
		}
	}
	return h.Div(h.IfElse(open, func(ctx context.Context) h.Node {
		items := []h.Item{}
		for i, q := range v.Questions {
			items = append(items, h.Fieldset(chatAsk.Sheet(), h.Legend(chatSub.Sheet(), h.T(q.Ask)), h.WhenItem(q.Kind == "many", h.P(meta.Sheet(), h.T("Pick any that fit."))), h.WhenItem(q.Kind == "rank", h.P(meta.Sheet(), h.T("Put them in order, first at the top."))),
				h.WhenItem(q.Kind != "text", c.answers1(ctx, q, s.picks[i], func() {
					if alone && strings.TrimSpace(s.other[i].Peek()) == "" { // else they may still be adding to it
						send()
					}
				})),
				h.Div(h.Attr("data-ec", "own"), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(ownWords[q.Kind]), Name: "other-" + strconv.Itoa(i), Value: s.other[i], Multiline: true, Rows: 1, AutoGrow: true, Common: kit.Common{Attrs: []h.Item{h.OnKeyDown(func(e h.Event) {
					if e.Key() == "Enter" && !e.ShiftKey() && !e.IsComposing() && len(v.Questions) == 1 {
						e.PreventDefault()
						send()
					}
				})}}}))))
		}
		none := func(t *rx.Track) bool {
			for i := range v.Questions {
				if v.Questions[i].Kind == "rank" || len(s.picks[i].Get(t)) > 0 || strings.TrimSpace(s.other[i].Get(t)) != "" {
					return false
				}
			}
			return true
		}
		return slip("Questions for you", append(items, hue(amber), h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Send answers"), OnClick: send, Common: kit.Common{Size: kit.SizeSm, Disabled: none, Attrs: []h.Item{ctaInk.Sheet()}}}),
			c.small(ctx, "Skip", func() { c.respond(turn, "Skip the questions. Use your best judgement.") })))...)
	}, func(ctx context.Context) h.Node {
		items := []h.Item{chatRows2.Sheet()}
		for _, q := range v.Questions {
			items = append(items, h.Li(h.T(q.Ask), h.Span(meta.Sheet(), h.T(" ("+strings.Join(q.Options, ", ")+")"))))
		}
		return slip("Questions Glimmer asked", hue(amber), h.Ul(items...))
	}))
}

func (c *chatState) answers1(ctx context.Context, q cards.Question, picks *rx.Signal[[]string], done func()) h.Node {
	if q.Kind != "rank" {
		items := []h.Item{chatIdeas.Sheet()}
		for _, o := range q.Options {
			items = append(items, choice(h.T(o), func(t *rx.Track) bool { return slices.Contains(picks.Get(t), o) }, func() {
				switch l := picks.Peek(); {
				case slices.Contains(l, o):
					picks.Set(slices.DeleteFunc(slices.Clone(l), func(s string) bool { return s == o }))
				case q.Kind == "many":
					picks.Set(append(slices.Clone(l), o))
				default:
					picks.Set([]string{o})
					done()
				}
			}))
		}
		return h.Div(items...)
	}
	move := func(o string, by int) {
		l := slices.Clone(picks.Peek())
		i := slices.Index(l, o)
		if j := i + by; i >= 0 && j >= 0 && j < len(l) {
			l[i], l[j] = l[j], l[i]
			picks.Set(l)
		}
	}
	arrow := func(o, word, icon string, by, end int) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Move " + o + " " + word), IconOnly: true, Icon: icon, Variant: kit.Ghost, OnClick: func() { move(o, by) },
			Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { l := picks.Get(t); return l[(end+len(l))%len(l)] == o }}})
	}
	return h.Ol(chatRank.Sheet(), h.ForSlice(picks.Get, func(o string) string { return o }, nil, func(ctx context.Context, item rx.Read[string], at rx.Read[int]) h.Node {
		o := item.Peek()
		return h.Li(chatRankRow.Sheet(), h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(at.Get(t) + 1) })), h.Span(h.T(o)), arrow(o, "up", "↑", -1, 0), arrow(o, "down", "↓", 1, -1))
	}))
}

// ---- A plan ---------------------------------------------------------------------------------

func (c *chatState) plan(ctx context.Context, id, turn string, v cards.Plan) h.Node {
	text := kept(c, id, func() *struct{ v, edit *rx.Signal[string] } {
		return &struct{ v, edit *rx.Signal[string] }{rx.New(strings.Join(v.Steps, "\n")), rx.New("")}
	})
	open := c.latest(turn)
	list := func() h.Node {
		items := []h.Item{chatPlan.Sheet()}
		for _, s := range v.Steps {
			items = append(items, h.Li(h.T(s)))
		}
		return h.Ol(items...)
	}
	return slip("Research plan", hue(plum), slipTitle(v.Title), h.Div(h.IfElse(func(t *rx.Track) bool { return open(t) && text.edit.Get(t) != "" }, func(ctx context.Context) h.Node {
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Steps", "One on each line. Change, add or remove what you like.", text.v, 5}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Start with these", func() {
				var b strings.Builder
				n := 0
				for _, s := range strings.Split(text.v.Peek(), "\n") {
					if s = strings.TrimSpace(s); s != "" {
						n++
						fmt.Fprintf(&b, "\n%d. %s", n, s)
					}
				}
				if n > 0 {
					c.respond(turn, "Start, with these steps instead:"+b.String())
				}
			}), c.small(ctx, "Cancel", func() { text.edit.Set("") })))
	}, func(ctx context.Context) h.Node {
		return h.Div(list(), h.Div(h.If(open, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), chatSlipActs.Sheet(), c.save(ctx, "Start research", func() { c.respond(turn, "Start the research.") }), c.small(ctx, "Change the steps", func() { text.edit.Set("yes") }))
		})))
	})))
}

// ---- A quiz -----------------------------------------------------------------------------------

type quizState struct {
	order []int // of the questions being asked
	at    *rx.Signal[int]
	picks []string // by question
	pick  *rx.Signal[string]
	hint  *rx.Signal[bool]
	saved *rx.Signal[bool] // the ones missed are under Study
}

// quizKept is a quizState in this browser: the questions asked, which of
// them is next, and the option picked for each, by number, or -1.
type quizKept struct {
	Order []int `json:"o"`
	At    int   `json:"a"`
	Picks []int `json:"p"`
}

func (s *quizState) keep(v cards.Quiz) string {
	k := quizKept{Order: s.order, At: max(s.at.Peek(), 0)}
	for i, q := range v.Questions {
		k.Picks = append(k.Picks, slices.Index(q.Options, s.picks[i]))
	}
	b, _ := json.Marshal(k)
	return string(b)
}

func (s *quizState) take(v cards.Quiz, data string) {
	var k quizKept
	if json.Unmarshal([]byte(data), &k) != nil || len(k.Picks) != len(v.Questions) || k.At < 0 || k.At > len(k.Order) || slices.ContainsFunc(k.Order, func(i int) bool { return i < 0 || i >= len(v.Questions) }) {
		return
	}
	for i, p := range k.Picks {
		if p >= 0 && p < len(v.Questions[i].Options) {
			s.picks[i] = v.Questions[i].Options[p]
		}
	}
	s.order = k.Order
	s.at.Set(k.At)
	if k.At < len(k.Order) {
		s.pick.Set(s.picks[k.Order[k.At]])
	}
}

func (c *chatState) quiz(ctx context.Context, id string, v cards.Quiz) h.Node {
	key := cardKey(c.rc.PeekQuery("c") + id)
	s := kept(c, id, func() *quizState {
		s := &quizState{order: seq(len(v.Questions)), at: rx.New(0), picks: make([]string, len(v.Questions)), pick: rx.New(""), hint: rx.New(false), saved: rx.New(false)}
		s.take(v, keptLocal(key))
		return s
	})
	note := func() {
		if !c.temp.Peek() {
			keepLocal(key, s.keep(v))
		}
	}
	begin := func(order []int) {
		for _, i := range order {
			s.picks[i] = ""
		}
		s.order = order
		s.pick.Set("")
		s.hint.Set(false)
		s.saved.Set(false)
		s.at.Set(-1) // so that it changes even from the first question
		s.at.Set(0)
		note()
	}
	ask := func(ctx context.Context, at int) h.Node {
		q := v.Questions[s.order[at]]
		opts := []h.Item{chatQuizOpts.Sheet()}
		for _, o := range q.Options {
			opts = append(opts, choice(h.T(o), func(t *rx.Track) bool { return s.pick.Get(t) == o }, func() {
				if s.pick.Peek() == "" {
					s.picks[s.order[at]] = o
					s.pick.Set(o)
					note()
				}
			}, h.BindAttr("data-mark", func(t *rx.Track) string {
				switch p := s.pick.Get(t); {
				case p == "":
					return ""
				case o == q.Answer:
					return "right"
				case o == p:
					return "wrong"
				}
				return "rest"
			}), h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string {
				switch p := s.pick.Get(t); {
				case p != "" && o == q.Answer:
					return " Right answer"
				case p != "" && o == p:
					return " Your answer"
				}
				return ""
			}))))
		}
		next := "Next"
		if at == len(s.order)-1 {
			next = "See how you did"
		}
		return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T(fmt.Sprintf("Question %d of %d", at+1, len(s.order)))), h.P(chatQuizAsk.Sheet(), h.T(q.Ask)), h.Div(opts...),
			h.Div(chatOut.Sheet(), h.Attr("role", "status"), h.IfElse(func(t *rx.Track) bool { return s.pick.Get(t) != "" }, func(ctx context.Context) h.Node {
				said := "Not quite. "
				if s.pick.Peek() == q.Answer {
					said = "Right. "
				}
				return h.Div(chatForm.Sheet(), h.P(chatLeadIn.Sheet(), h.Strong(h.T(said)), h.T(q.Why)), h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(next), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() {
					s.pick.Set("")
					s.hint.Set(false)
					s.at.Set(at + 1)
					note()
				}})))
			}, func(ctx context.Context) h.Node {
				if q.Hint == "" {
					return h.Div(chatOut.Sheet())
				}
				return h.Div(h.IfElse(s.hint.Get, func(context.Context) h.Node { return h.P(chatSay.Sheet(), h.T(q.Hint)) }, func(ctx context.Context) h.Node {
					return c.small(ctx, "Give me a hint", func() { s.hint.Set(true) })
				}))
			})))
	}
	return slip("Quiz", hue(emerald), slipTitle(v.Title), h.Div(h.Key(s.at.Get, func(ctx context.Context, at int) h.Node {
		if at < 0 {
			return h.Div()
		}
		if at < len(s.order) {
			return ask(ctx, at)
		}
		var missed []int
		for _, i := range s.order {
			if s.picks[i] != v.Questions[i].Answer {
				missed = append(missed, i)
			}
		}
		review := func() {
			var b strings.Builder
			b.WriteString("Go over what I got wrong in the quiz “" + v.Title + "”:")
			for _, i := range missed {
				b.WriteString("\n" + v.Questions[i].Ask + " I said: " + s.picks[i])
			}
			c.askNext(b.String())
		}
		learn := func() {
			in := ChatMarkIn{Title: v.Title}
			for _, i := range missed {
				q := v.Questions[i]
				in.Cards, in.Fronts = append(in.Cards, cards.Flash{Front: q.Ask, Back: strings.TrimSpace(q.Answer + "\n\n" + q.Why)}), append(in.Fronts, q.Ask)
			}
			c.learnt(in, func(ChatStudy) { s.saved.Set(true) })
		}
		return h.Div(chatForm.Sheet(), h.P(chatQuizAsk.Sheet(), h.Attr("role", "status"), h.T(fmt.Sprintf("You got %d of %d right.", len(s.order)-len(missed), len(s.order)))),
			h.WhenItem(len(missed) > 0 && !c.temp.Peek(), h.Div(h.IfElse(s.saved.Get, func(ctx context.Context) h.Node {
				return h.P(chatLeadIn.Sheet(), h.Attr("role", "status"), h.T("The ones you missed are flashcards now. "), c.small(ctx, "Practise them", func() { c.nav("view", "study", "a", "", "v", "") }))
			}, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Practise the ones I missed later"), Variant: kit.Secondary, OnClick: learn, Common: kit.Common{Size: kit.SizeSm}})
			}))),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(),
				h.WhenItem(len(missed) > 0, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Go over the ones I missed"), OnClick: review, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}})),
				h.WhenItem(len(missed) > 0 && len(missed) < len(s.order), c.small(ctx, "Try those again", func() { begin(missed) })),
				c.small(ctx, "Start again", func() { begin(seq(len(v.Questions))) }),
				c.small(ctx, "Ask me more", func() { c.askNext("Give me another quiz like “" + v.Title + "”, with new questions.") })))
	})))
}

// askNext sends a message after everything said so far.
func (c *chatState) askNext(text string) { c.ask(text, "") }

// ---- A recipe --------------------------------------------------------------------------------------

type recipeState struct {
	serves *rx.Signal[int]
	have   map[int]*rx.Signal[bool]
	timers map[int]*timer
}

// timer counts down to a time, so that a sleeping tab can't make it late.
type timer struct {
	ends time.Time
	left *rx.Signal[int] // seconds; -1 is off
	run  int
}

func (c *chatState) startTimer(t *timer, d time.Duration, what string) {
	t.run++
	run := t.run
	t.ends = time.Now().Add(d)
	keepAwake(true)
	var tick func()
	tick = func() {
		if t.run != run {
			return
		}
		n := int(math.Ceil(time.Until(t.ends).Seconds()))
		if t.left.Set(max(n, 0)); n <= 0 {
			keepAwake(false)
			chime()
			notifyReply("Time's up", what)
			c.say("Time's up: " + cutText(what, 80))
			return
		}
		rx.After(c.ctx, time.Second, tick)
	}
	tick()
}

func (t *timer) stop() { t.run++; t.left.Set(-1); keepAwake(false) }

func clock(n int) string {
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func (c *chatState) recipe(ctx context.Context, id string, v cards.Recipe) h.Node {
	s := kept(c, id, func() *recipeState {
		s := &recipeState{serves: rx.New(v.Serves), have: map[int]*rx.Signal[bool]{}, timers: map[int]*timer{}}
		for i := range v.Ingredients {
			s.have[i] = rx.New(false)
		}
		for i := range v.Steps {
			s.timers[i] = &timer{left: rx.New(-1)}
		}
		return s
	})
	step := func(label, icon string, by int) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), IconOnly: true, Icon: icon, Variant: kit.Secondary, OnClick: func() { s.serves.Set(min(max(s.serves.Peek()+by, 1), 200)) },
			Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { n := s.serves.Get(t) + by; return n < 1 || n > 200 }}})
	}
	things := []h.Item{chatRows2.Sheet()}
	for i, g := range v.Ingredients {
		things = append(things, h.Li(kit.Checkbox(ctx, kit.CheckboxOpts{Checked: s.have[i], Label: kit.Fn(func(t *rx.Track) string {
			return strings.TrimSpace(portion(g.Amount*float64(s.serves.Get(t))/float64(v.Serves), g.Unit) + " " + g.Name)
		})})))
	}
	steps := []h.Item{chatPlan.Sheet()}
	for i, k := range v.Steps {
		t, d := s.timers[i], time.Duration(k.Minutes*float64(time.Minute))
		steps = append(steps, h.Li(h.T(k.Text), h.WhenItem(d >= time.Second, h.Div(h.IfElse(func(tr *rx.Track) bool { return t.left.Get(tr) < 0 }, func(ctx context.Context) h.Node {
			return c.small(ctx, "Time "+clock(int(d.Seconds())), func() { c.startTimer(t, d, k.Text) })
		}, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(chatClock.Sheet(), h.Attr("role", "timer"), h.Text(func(tr *rx.Track) string {
				if n := t.left.Get(tr); n > 0 {
					return clock(n)
				}
				return "Time's up"
			})), c.small(ctx, "Another minute", func() {
				c.startTimer(t, max(time.Until(t.ends), 0)+time.Minute, k.Text)
			}), c.small(ctx, "Stop", t.stop))
		})))))
	}
	return slip("Recipe", hue(red), slipTitle(v.Title), h.WhenItem(v.Time != "", h.P(meta.Sheet(), h.T(v.Time))),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), step("Fewer servings", "−", -1), h.Span(h.Attr("aria-live", "polite"), h.Text(func(t *rx.Track) string { return "Serves " + strconv.Itoa(s.serves.Get(t)) })), step("More servings", "+", 1)),
		h.H3(chatSub.Sheet(), h.T("Ingredients")), h.Ul(things...), h.H3(chatSub.Sheet(), h.T("Method")), h.Ol(steps...),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), copyButton(ctx, func() string {
			var b strings.Builder
			n := s.serves.Peek()
			fmt.Fprintf(&b, "%s\nServes %d\n\n", v.Title, n)
			for _, g := range v.Ingredients {
				b.WriteString("- " + strings.TrimSpace(portion(g.Amount*float64(n)/float64(v.Serves), g.Unit)+" "+g.Name) + "\n")
			}
			for i, k := range v.Steps {
				fmt.Fprintf(&b, "\n%d. %s", i+1, k.Text)
			}
			return b.String()
		})))
}

// portion writes an amount as a cook would: ½ rather than 0.5, and whole
// grams.
func portion(n float64, unit string) string {
	if n <= 0 {
		return unit
	}
	s := ""
	switch u := strings.ToLower(unit); {
	case n >= 10 || slices.Contains([]string{"g", "ml", "gram", "grams"}, u):
		s = strconv.Itoa(int(math.Round(n)))
		if n < 1 {
			s = strconv.FormatFloat(n, 'f', 1, 64)
		}
	case slices.Contains([]string{"kg", "l", "litre", "litres", "liter", "liters"}, u):
		s = strconv.FormatFloat(math.Round(n*100)/100, 'f', -1, 64)
	default:
		whole, part := math.Modf(n)
		best, near := "", 0.09
		for _, f := range []struct {
			v float64
			s string
		}{{0, ""}, {0.125, "⅛"}, {0.25, "¼"}, {1. / 3, "⅓"}, {0.5, "½"}, {2. / 3, "⅔"}, {0.75, "¾"}, {1, "+"}} {
			if d := math.Abs(part - f.v); d < near {
				best, near = f.s, d
			}
		}
		if best == "+" {
			whole, best = whole+1, ""
		}
		if whole > 0 {
			s = strconv.Itoa(int(whole))
		}
		if s += best; s == "" {
			s = "a little"
		}
	}
	return strings.TrimSpace(s + " " + unit)
}

// ---- A translation -----------------------------------------------------------------------------------

func (c *chatState) translation(ctx context.Context, v cards.Translation) h.Node {
	lang := h.Attr("lang", v.Lang)
	return slip("Translation", hue(plum), h.P(meta.Sheet(), h.T(v.From+" to "+v.To)), h.P(chatSay.Sheet(), h.T(v.Text)), h.P(chatFlashText.Sheet(), lang, h.T(v.Result)),
		h.WhenItem(v.Say != "", h.P(meta.Sheet(), h.T("Say it: "+v.Say))),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.WhenItem(canSpeak(), c.small(ctx, "Hear it", func() { speakIn(v.Result, v.Lang, 1) })), h.WhenItem(canSpeak(), c.small(ctx, "Slowly", func() { speakIn(v.Result, v.Lang, 0.6) })), copyButton(ctx, func() string { return v.Result })),
		h.WhenItem(v.Note != "", h.P(chatSay.Sheet(), h.T(v.Note))),
		h.WhenItem(len(v.Others) > 0, h.P(chatSay.Sheet(), h.T("Also: "), h.Span(lang, h.T(strings.Join(v.Others, "; "))))))
}

// ---- The weather -------------------------------------------------------------------------------------------

func (c *chatState) weather(ctx context.Context, v cards.Weather) h.Node {
	f := func(t *rx.Track) bool { return c.shelf.Get(t).Prefs.Look["degrees"] == "F" }
	deg := func(n float64) h.Item {
		return h.Text(func(t *rx.Track) string {
			n := n
			if f(t) {
				n = n*9/5 + 32
			}
			return strconv.Itoa(int(math.Round(n))) + "°"
		})
	}
	sky := func(code int) h.Node {
		words, pic := cards.Sky(code)
		return h.Span(h.Span(h.Attr("aria-hidden", "true"), h.T(pic+" ")), h.T(words))
	}
	rows := []h.Item{chatWeather.Sheet()}
	for i, d := range v.Days {
		name := "Today"
		if day, err := time.Parse("2006-01-02", d.Date); err == nil && i > 0 {
			name = day.Format("Monday")
		}
		rain := ""
		if d.Rain > 0 {
			rain = strconv.Itoa(d.Rain) + "% rain"
		}
		rows = append(rows, h.Li(chatWeatherRow.Sheet(), h.Span(h.T(name)), sky(d.Code), h.Span(meta.Sheet(), chatRain.Sheet(), h.T(rain)), h.Span(chatClock.Sheet(), deg(d.Max), h.T(" "), h.Span(meta.Sheet(), deg(d.Min)))))
	}
	return slip("Weather in "+v.Place, hue(cobalt), h.H2(chatSub.Sheet(), h.T(v.Place)),
		h.Div(chatNow.Sheet(), h.Span(chatNowTemp.Sheet(), deg(v.Temp)), h.Div(h.Div(sky(v.Code)), h.Div(meta.Sheet(), h.T("Feels like "), deg(v.Feels), h.Text(func(t *rx.Track) string {
			if f(t) {
				return fmt.Sprintf(", wind %.0f mph, humidity %d%%", v.Wind*0.621371, v.Damp)
			}
			return fmt.Sprintf(", wind %.0f km/h, humidity %d%%", v.Wind, v.Damp)
		})))),
		h.Ul(rows...),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Label: kit.Fn(func(t *rx.Track) string {
			if f(t) {
				return "Show °C"
			}
			return "Show °F"
		}), OnClick: func() {
			c.prefs(func(p *ChatPrefs) {
				if p.Look["degrees"] == "F" {
					p.Look["degrees"] = ""
				} else {
					p.Look["degrees"] = "F"
				}
			}, "")
		}}), h.A(chatUnder.Sheet(), h.Href("https://open-meteo.com/"), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T("Open-Meteo"))))
}

// ---- A page that Glimmer looks at ----

// lookCard draws a page for the model, small, as the reader sees it.
func (c *chatState) lookCard(call string, v cards.Look) h.Node {
	size := "wide"
	if v.Phone {
		size = "phone"
	}
	return h.Div(chatTool.Sheet(), h.P(meta.Sheet(), h.Attr("role", "status"), h.T("Looking at “"+v.Title+"”")),
		h.Div(chatLook.Sheet(), h.Attr("data-size", size), h.Attr("aria-hidden", "true"), h.Attr("inert", ""), h.RawHTML(sanitize.TrustedHTML(lookFrame(v.Doc, call)))),
		h.OnMount(func(ctx context.Context, _ *h.ElRef) { // one that never says it is there
			rx.After(ctx, 9*time.Second, func() { frameDo(`iframe[data-look="`+call+`"]:not([data-seen])`, "snap", true) })
		}))
}

// looked passes on the picture that a page made of itself.
func (c *chatState) looked(call, data string) {
	conv := c.conv
	app.Go(c.ctx, func(ctx context.Context) {
		id := ""
		if b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, "data:image/png;base64,")); err == nil && strings.HasPrefix(data, "data:") {
			if f, err := ChatAttach.Call(ctx, rpc.MultipartFile{Field: "file", Filename: "page.png", ContentType: "image/png", Size: int64(len(b)), Body: bytes.NewReader(b)}, nil, nil); err == nil {
				id = f.ID
			}
		}
		_, _ = ChatAnswer.Call(ctx, ChatAnswerIn{Conv: conv, Call: call, Value: id}) // another tab may have been first
	})
}

// ---- A connector that waits --------------------------------------------------------------------------------------

func (c *chatState) answerCall(call, value string) {
	do(c, ChatAnswer, ChatAnswerIn{Conv: c.conv, Call: call, Value: value}, nil)
}

func (c *chatState) approval(ctx context.Context, call string, v cards.Approval) h.Node {
	var args map[string]any
	_ = json.Unmarshal(v.Args, &args)
	names := make([]string, 0, len(args))
	for k := range args {
		names = append(names, k)
	}
	slices.Sort(names)
	rows := []h.Item{chatKeys.Sheet()}
	for _, k := range names {
		s, ok := args[k].(string)
		if !ok {
			b, _ := json.Marshal(args[k])
			s = string(b)
		}
		rows = append(rows, h.Dt(meta.Sheet(), h.T(strings.ReplaceAll(k, "_", " "))), h.Dd(chatArg.Sheet(), h.T(cutRunes(s, 2000))))
	}
	if v.Connector == "" { // a page
		return slip("Glimmer needs your word", hue(amber), slipTitle("Let Glimmer open a page at "+v.Title+"?"), h.P(chatSay.Sheet(), h.T("You didn't mention this address and no search gave it, so check that nothing private is in it.")),
			h.P(chatAddress.Sheet(), h.T(fmt.Sprint(args["address"]))),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Open it", func() { c.answerCall(call, "once") }),
				c.small(ctx, "Any page there, in this chat", func() { c.answerCall(call, "chat") }), c.small(ctx, "Always allow this site", func() { c.answerCall(call, "always") }), c.small(ctx, "Don't open it", func() { c.answerCall(call, "no") })))
	}
	return slip("A connector needs your word", hue(amber), slipTitle("Let Glimmer use “"+v.Title+"”?"), h.P(chatSay.Sheet(), h.T("From "+v.Connector+", a connector you added. It would be sent:")),
		h.WhenItem(len(names) > 0, h.Dl(rows...)), h.WhenItem(len(names) == 0, h.P(meta.Sheet(), h.T("Nothing besides the request."))),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Allow once", func() { c.answerCall(call, "once") }),
			c.small(ctx, "Allow in this chat", func() { c.answerCall(call, "chat") }), c.small(ctx, "Always allow", func() { c.answerCall(call, "always") }), c.small(ctx, "Don't allow", func() { c.answerCall(call, "no") })))
}

// connForm asks the owner what a connector wants to know.
func (c *chatState) connForm(ctx context.Context, call string, v cards.Form) h.Node {
	send := func(action string, content map[string]any) {
		b, _ := json.Marshal(map[string]any{"action": action, "content": content})
		c.answerCall(call, string(b))
	}
	no := c.small(ctx, "Don't answer", func() { send("decline", nil) })
	if v.URL != "" {
		return slip(v.Connector+" asks you to open a page", hue(amber), h.P(chatLeadIn.Sheet(), h.Strong(h.T(v.Connector+": ")), h.T(v.Message)), h.P(chatAddress.Sheet(), h.T(v.URL)),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Open the page", func() { openTab(v.URL); send("accept", nil) }), no))
	}
	f, wrong := c.cardFields(ctx, v.Fields), rx.New("")
	return slip(v.Connector+" has a question", hue(amber), h.P(chatLeadIn.Sheet(), h.Strong(h.T(v.Connector+": ")), h.T(v.Message)), f.node, problem(wrong),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Send", func() {
			got, why := f.read()
			if wrong.Set(why); why == "" {
				send("accept", got)
			}
		}), no))
}

// cardForm is fields drawn from their descriptions. read returns their
// values, or what is wrong with them.
type cardForm struct {
	node h.Node
	read func() (map[string]any, string)
}

func (c *chatState) cardFields(ctx context.Context, l []cards.Field) cardForm {
	texts, ticks := map[string]*rx.Signal[string]{}, map[string]*rx.Signal[bool]{}
	picks := map[string]map[string]*rx.Signal[bool]{}
	items := []h.Item{chatForm.Sheet()}
	label := func(f cards.Field, i int) string {
		if i < len(f.Labels) && f.Labels[i] != "" {
			return f.Labels[i]
		}
		return f.Options[i]
	}
	for _, f := range l {
		name := f.Label
		if !f.Required && f.Kind != "boolean" {
			name += " (optional)"
		}
		hint := kit.Common{}
		if f.About != "" {
			hint.Description = kit.Lit(f.About)
		}
		switch f.Kind {
		case "boolean":
			ticks[f.Name] = rx.New(f.Value == "true")
			items = append(items, kit.Checkbox(ctx, kit.CheckboxOpts{Common: hint, Label: kit.Lit(name), Checked: ticks[f.Name]}))
		case "choice":
			texts[f.Name] = rx.New(f.Value)
			opts := []kit.Option{{Value: "", Label: kit.Lit("Choose one")}}
			for i, o := range f.Options {
				opts = append(opts, kit.Option{Value: o, Label: kit.Lit(label(f, i))})
			}
			items = append(items, kit.Select(ctx, kit.SelectOpts{Common: hint, Label: kit.Lit(name), Value: texts[f.Name], Options: opts}))
		case "many":
			picks[f.Name] = map[string]*rx.Signal[bool]{}
			boxes := []h.Item{chatAsk.Sheet(), h.Legend(chatSub.Sheet(), h.T(name))}
			for i, o := range f.Options {
				picks[f.Name][o] = rx.New(false)
				boxes = append(boxes, kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit(label(f, i)), Checked: picks[f.Name][o]}))
			}
			items = append(items, h.Fieldset(boxes...))
		default:
			texts[f.Name] = rx.New(f.Value)
			o := kit.TextFieldOpts{Common: hint, Label: kit.Lit(name), Name: f.Name, Value: texts[f.Name]}
			if f.Kind == "number" || f.Kind == "integer" {
				o.InputMode = "decimal"
			}
			items = append(items, kit.TextField(ctx, o))
		}
	}
	return cardForm{node: h.Div(items...), read: func() (map[string]any, string) {
		out := map[string]any{}
		for _, f := range l {
			switch f.Kind {
			case "boolean":
				out[f.Name] = ticks[f.Name].Peek()
			case "many":
				on := []string{}
				for _, o := range f.Options {
					if picks[f.Name][o].Peek() {
						on = append(on, o)
					}
				}
				if len(on) == 0 && f.Required {
					return nil, "Pick at least one for “" + f.Label + "”."
				}
				out[f.Name] = on
			default:
				s := strings.TrimSpace(texts[f.Name].Peek())
				if s == "" {
					if f.Required {
						return nil, "“" + f.Label + "” needs an answer."
					}
					continue
				}
				out[f.Name] = s
				if f.Kind == "number" || f.Kind == "integer" {
					n, err := strconv.ParseFloat(s, 64)
					if err != nil || f.Kind == "integer" && n != math.Trunc(n) {
						return nil, "“" + f.Label + "” needs a number."
					}
					out[f.Name] = n
				}
			}
		}
		return out, ""
	}}
}
