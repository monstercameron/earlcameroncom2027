package ui

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// How a message is to be answered, and what can be done about a reply while
// it is being written.

// safeLinkURL keeps http, https, mailto, tel and same-origin relative URLs,
// rejecting dangerous schemes (javascript:, data:, vbscript:) and
// protocol-relative or backslash-normalized redirects (//, /\).
func safeLinkURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "#"
	}
	u, err := url.Parse(s)
	if err != nil {
		return "#"
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "#"
		}
		return u.String()
	case "mailto", "tel":
		return u.String()
	case "":
		if strings.HasPrefix(s, "#") || (strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "/\\")) {
			return s
		}
	}
	return "#"
}

// way is what is set for the next message.
func (c *chatState) way() ChatWay {
	return ChatWay{Research: c.research.Peek(), Work: c.work.Peek(), Sites: splitIDs(c.sites.Peek())}
}

func (c *chatState) setWay(w ChatWay) {
	c.research.Set(w.Research)
	c.work.Set(w.Work)
	c.sites.Set(strings.Join(w.Sites, ","))
}

// pickSites asks which sites the web tools may look at.
func (c *chatState) pickSites() {
	c.pop.show("Only look at some sites", func(ctx context.Context) h.Node {
		v := rx.New(strings.ReplaceAll(c.sites.Peek(), ",", "\n"))
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Sites", "One on each line, such as nature.com. This counts for the next message.", v, 4}),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Use these", func() {
				c.sites.Set(strings.Join(strings.Fields(strings.ReplaceAll(v.Peek(), ",", " ")), ","))
				c.pop.open.Set(false)
			}), c.small(ctx, "Look anywhere", func() { c.sites.Set(""); c.pop.open.Set(false) })))
	})
}

// wayButtons show what is set beside the message box; pressing one takes it
// off.
func (c *chatState) wayButtons(ctx context.Context) h.Item {
	one := func(on func(*rx.Track) bool, label func(*rx.Track) string, off func()) h.Node {
		return h.Div(h.If(on, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(label), Variant: kit.Secondary, Pressed: func(*rx.Track) bool { return true }, OnClick: off, Common: kit.Common{Size: kit.SizeSm}})
		}))
	}
	word := func(s string) func(*rx.Track) string { return func(*rx.Track) string { return s } }
	return h.Group(
		one(c.research.Get, word("Deep research"), func() { c.research.Set(false) }),
		one(c.work.Get, word("Long job"), func() { c.work.Set(false) }),
		one(func(t *rx.Track) bool { return c.sites.Get(t) != "" }, func(t *rx.Track) string { return onlySites(splitIDs(c.sites.Get(t))) }, func() { c.sites.Set("") }),
		one(func(t *rx.Track) bool { return c.style.Get(t) == "learn" }, word("Study mode"), func() { c.style.Set("") }))
}

func onlySites(l []string) string {
	if len(l) == 1 {
		return "Only " + l[0]
	}
	return "Only " + count(len(l), "site")
}

// wayWords say how a message was to be answered.
func wayWords(w ChatWay) string {
	var l []string
	if w.Research {
		l = append(l, "Deep research")
	}
	if w.Work {
		l = append(l, "Long job")
	}
	if len(w.Sites) > 0 {
		l = append(l, onlySites(w.Sites))
	}
	return strings.Join(l, ", ")
}

// ---- The plan of a long job --------------------------------------------------------------------

// planIn is the latest list of steps in a reply.
func planIn(steps []ChatStep) (cards.Work, bool) {
	for i := len(steps) - 1; i >= 0; i-- {
		if t := steps[i].Tool; t != nil && t.Name == "plan_work" && t.Data != "" {
			if w, ok := cards.Parse[cards.Work](t.Data); ok {
				return w, true
			}
		}
	}
	return cards.Work{}, false
}

func ticked(w cards.Work) (n int) {
	for _, s := range w.Steps {
		if s.Done {
			n++
		}
	}
	return n
}

// todoList shows the steps; at is the one being done, or -1.
func todoList(w cards.Work, live bool) h.Node {
	items := []h.Item{chatTodo.Sheet()}
	now := live
	for _, s := range w.Steps {
		mark, words, state := "", "To do: ", ""
		switch {
		case s.Done:
			mark, words, state = "✓", "Done: ", "done"
		case now:
			mark, words, state, now = "", "Now: ", "now", false
		}
		items = append(items, h.Li(chatTodoRow.Sheet(), h.Attr("data-ec", "todo-row"), h.Attr("data-state", state), h.Span(chatTodoMark.Sheet(), h.Attr("aria-hidden", "true"), h.T(mark)), h.Span(ds.SrOnly, h.T(words)), h.Span(h.T(s.Text))))
	}
	return h.Ul(items...)
}

// planNow is the list in a reply that is being written.
func (c *chatState) planNow(ctx context.Context) h.Node {
	return h.Div(h.Key(func(t *rx.Track) string {
		for l, i := c.steps.Get(t), len(c.steps.Get(t))-1; i >= 0; i-- {
			if v := l[i].Tool; v != nil && v.Name == "plan_work" && v.Data != "" {
				return v.Data
			}
		}
		return ""
	}, func(_ context.Context, data string) h.Node {
		w, ok := cards.Parse[cards.Work](data)
		if data == "" || !ok {
			return h.Div()
		}
		return h.Section(chatTodoBox.Sheet(), h.Attr("data-ec", "todo"), h.Attr("aria-label", "The steps of this job"), h.P(meta.Sheet(), h.Attr("role", "status"), h.T(count(ticked(w), "step")+" of "+strconv.Itoa(len(w.Steps))+" done")), todoList(w, true))
	}))
}

// planDone is the list in a finished reply, folded.
func (c *chatState) planDone(t ChatTurn) h.Item {
	w, ok := planIn(t.Steps)
	if !ok {
		return h.Group()
	}
	box, click := c.unfold(t.ID + " plan")
	return h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"), box, h.Summary(click, h.T(strconv.Itoa(ticked(w))+" of "+count(len(w.Steps), "step")+" done")), todoList(w, false))
}

// ---- Steering -------------------------------------------------------------------------------------

// answerNow offers to end the thinking and looking, once there has been some.
func (c *chatState) answerNow(ctx context.Context) h.Node {
	clock, asked := seconds(ctx), rx.New(false)
	return h.Div(h.If(func(t *rx.Track) bool {
		l := c.steps.Get(t)
		return clock.Get(t) >= 3 && !asked.Get(t) && (len(l) == 0 || l[len(l)-1].Kind != "text")
	}, func(ctx context.Context) h.Node {
		return h.Div(chatActs.Sheet(), c.small(ctx, "Answer now", func() {
			asked.Set(true)
			do(c, ChatEdit, ChatEditIn{Do: "hurry", ID: c.conv}, nil)
		}))
	}))
}

// saidMeanwhile is something the owner added to a reply.
func (c *chatState) saidMeanwhile(ctx context.Context, s ChatStep) h.Node {
	return h.Div(chatMine.Sheet(), h.Attr("data-ec", "added"), h.WhenItem(len(s.Files) > 0, c.fileRow(ctx, s.Files)), h.WhenItem(s.Text != "", h.P(chatSaid.Sheet(), h.Span(ds.SrOnly, h.T("You added: ")), h.T(s.Text))))
}

// ---- What a reply remembered --------------------------------------------------------------------

// usedFacts lists the memories a reply seems to rest on, to put right there.
func (c *chatState) usedFacts(ctx context.Context, u ChatUsed) h.Item {
	if len(u.Facts) == 0 {
		return h.Group()
	}
	rows := []h.Item{chatRows2.Sheet(), h.Attr("data-ec", "used-facts")}
	for _, f := range u.Facts {
		now, gone := rx.New(f.Text), rx.New(false)
		rows = append(rows, h.Li(chatFact.Sheet(), h.Span(h.Text(func(t *rx.Track) string {
			if gone.Get(t) {
				return "Forgotten."
			}
			return now.Get(t)
		})), h.Div(h.If(func(t *rx.Track) bool { return !gone.Get(t) }, func(ctx context.Context) h.Node {
			return h.Div(chatWaitActs.Sheet(), c.small(ctx, "Correct", func() {
				c.askFor("Put this right", "Fact", now.Peek(), "Save", func(v string) {
					do(c, ChatSaveSnippet, ChatSnippet{Kind: "memory", ID: f.ID, Text: v}, func(string) { c.reloadShelf(); c.say("Saved. It counts from the next message.") })
				})
			}), c.small(ctx, "Forget", func() {
				do(c, ChatEdit, ChatEditIn{Do: "remove", ID: f.ID, Value: "memory"}, func(struct{}) { gone.Set(true); c.reloadShelf() })
			}))
		}))))
	}
	return h.Div(chatForm.Sheet(), h.H3(chatSub.Sheet(), h.T("What it remembered that fits")), h.Ul(rows...))
}

// ---- Where the owner is ----------------------------------------------------------------------------

// placeField is for the weather and for what is nearby.
func (c *chatState) placeField(ctx context.Context, place *rx.Signal[string]) h.Node {
	busy := rx.New(false)
	return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Where you are", "A town, for the weather and anything nearby. Leave it empty to keep it to yourself.", place, 0}),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			if busy.Get(t) {
				return "Finding out…"
			}
			return "Use where this device is"
		}), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}, OnClick: func() {
			busy.Set(true)
			c.problem.Set("")
			whereAmI(func(lat, lon float64, problem string) {
				if problem != "" {
					busy.Set(false)
					c.problem.Set(problem)
					return
				}
				app.Go(c.ctx, func(ctx context.Context) {
					defer busy.Set(false)
					name, err := ChatPlace.Call(ctx, ChatSpot{Lat: lat, Lon: lon})
					if err != nil {
						c.fail(err)
						return
					}
					place.Set(name)
					c.say("That is " + name + ". Save the instructions to keep it.")
				})
			})
		}})), h.P(meta.Sheet(), h.T("Finding the town's name asks OpenStreetMap once, with your position to about a kilometre.")))
}
