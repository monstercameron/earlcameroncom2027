package ui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// The conversation and the message box.

func rawBlock(html string) h.Node {
	return h.Div(proseChunk.Sheet(), h.RawHTML(sanitize.TrustedHTML(html)))
}

func (c *chatState) thread(ctx context.Context) h.Node {
	return h.Div(chatThread.Sheet(), h.Attr("data-ec", "thread"),
		h.Div(proseChunk.Sheet(), h.If(func(t *rx.Track) bool { return c.bare.Get(t) && !c.live.Get(t) }, func(ctx context.Context) h.Node {
			return h.Div(chatEmpty.Sheet(), signature(ctx), h.P(chatHello.Sheet(), h.Text(func(t *rx.Track) string {
				if l := c.skillsOn(t); len(l) > 0 {
					return skillNames(l)
				}
				if c.style.Get(t) == "learn" {
					return "What shall we study?"
				}
				return "Ready when you are."
			})), h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
				if l := c.skillsOn(t); len(l) == 1 {
					return l[0].About
				} else if len(l) > 1 {
					return "These skills work together in this chat."
				}
				if c.style.Get(t) == "learn" {
					return "Glimmer will teach you step by step: it asks, you try, and it helps when you're stuck. Attach your notes or a problem if you have them."
				}
				if c.temp.Get(t) {
					return "This chat won't be listed, remembered or used for memory, and is erased a day after you last use it."
				}
				return "This is Glimmer, your own model on your own computer."
			})), h.Div(h.Key(func(t *rx.Track) string {
				var all []string
				for _, s := range c.skillsOn(t) {
					all = append(all, s.Starters...)
				}
				return strings.Join(all, "\x00")
			}, func(ctx context.Context, all string) h.Node {
				items := []h.Item{chatActs.Sheet()}
				for _, s := range strings.Split(all, "\x00") {
					if s != "" {
						items = append(items, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(s), Variant: kit.Secondary, OnClick: func() { c.send(ChatSendIn{Text: s}, nil) }}))
					}
				}
				return h.Div(items...)
			})), c.startIdeas(ctx), c.personalSwitch(ctx), c.lockedDown(ctx))
		})),
		c.begunBy(ctx),
		c.told.node(ctx),
		c.nextRow(ctx),
		h.Div(proseChunk.Sheet(), h.If(c.live.Get, func(ctx context.Context) h.Node {
			return h.Section(chatReply.Sheet(), h.Attr("aria-label", "Glimmer is replying"), h.Attr("data-ec", "live"), c.researching(ctx), c.planNow(ctx),
				h.Div(proseChunk.Sheet(), h.ForSlice(func(t *rx.Track) []int { return seq(len(c.steps.Get(t))) }, func(i int) int { return i }, nil,
					func(ctx context.Context, item rx.Read[int], _ rx.Read[int]) h.Node {
						return h.Div(c.liveStep(ctx, item.Peek()))
					})),
				h.Div(h.If(func(t *rx.Track) bool { // something is on its way that has no step yet
					l := c.steps.Get(t)
					return len(l) == 0 || l[len(l)-1].Kind == "note" || l[len(l)-1].Kind == "tool" && l[len(l)-1].Tool != nil && l[len(l)-1].Tool.Status != "running" && l[len(l)-1].Tool.Status != "asking"
				}, func(ctx context.Context) h.Node {
					return h.P(chatThink.Sheet(), h.Attr("data-ec", "wait"), signature(ctx), h.Text(func(*rx.Track) string { return "Thinking" }))
				})), c.answerNow(ctx),
			)
		})),
	)
}

// longTurns is the list of finished messages, drawn near the screen only.
func (c *chatState) longTurns() *longList[ChatTurn] {
	looks := func(t ChatTurn) string {
		return t.Status + " " + strconv.Itoa(t.drawn) + " " + strconv.Itoa(t.Of) + " " + strconv.FormatBool(t.Stub > 0) + " " + t.Parent + " " + t.Prev + " " + t.Next
	}
	return &longList[ChatTurn]{
		scroll: c.scroll, items: c.turns.Get, space: gapTurns.Sheet(), near: c.fetch,
		key:   func(t ChatTurn) string { return t.ID },
		same:  func(a, b ChatTurn) bool { return looks(a) == looks(b) },
		keep:  c.editing.Peek,
		atEnd: func() bool { return c.follow },
		guess: guessTurn,
		draw: func(ctx context.Context, row rx.Read[longPart[ChatTurn]]) h.Node {
			num := func(name string, of func(longPart[ChatTurn]) int) h.Item {
				return h.BindAttr(name, func(t *rx.Track) string { return strconv.Itoa(of(row.Get(t))) })
			}
			who := "Glimmer"
			if row.Peek().Row.Mine && row.Peek().Row.Note == "" {
				who = "You"
			}
			id := row.Peek().Row.ID
			return h.Article(h.Attr("aria-label", who), c.marks(id), num("aria-posinset", func(p longPart[ChatTurn]) int { return p.N }), num("aria-setsize", func(p longPart[ChatTurn]) int { return p.Of }),
				c.tick(ctx, id, who),
				h.Key(func(t *rx.Track) string { return looks(row.Get(t).Row) }, func(ctx context.Context, _ string) h.Node {
					switch t := row.Peek().Row; {
					case t.Stub > 0:
						return h.Div(chatStub.Sheet(), h.Attr("data-ec", "stub"), css.BindPx("--ec-gap", func(*rx.Track) float64 { return guessTurn(t, c.told.width) - 32 }), h.Span(ds.SrOnly, h.T("Loading this message")))
					case t.Mine:
						return c.mine(ctx, t)
					default:
						return c.reply(ctx, t)
					}
				}))
		},
	}
}

// guessTurn is about how tall a message is, from its length.
func guessTurn(t ChatTurn, width float64) float64 {
	letters := t.Stub
	if letters == 0 {
		letters = len(t.Text)
	}
	column := min(max(width-32, 200), 704)
	if t.Mine {
		column = min(column, 576) - 32
	}
	lines := float64(letters/int(column/9)) + 1
	if t.Mine {
		return lines*29 + 100
	}
	return lines*34 + 90
}

// fetch asks for the stubs among and just around the messages on screen.
func (c *chatState) fetch(from, to int) {
	l := c.turns.Peek()
	var ids []string
	for i := max(0, from-6); i < min(len(l), to+6); i++ {
		if l[i].Stub > 0 && !c.asked[l[i].ID] {
			c.asked[l[i].ID] = true
			ids = append(ids, l[i].ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	conv := c.conv
	app.Go(c.ctx, func(ctx context.Context) {
		got, err := ChatTurns.Call(ctx, ChatTurnsIn{Conv: conv, IDs: ids})
		for _, id := range ids {
			delete(c.asked, id) // scrolling asks again for what didn't come
		}
		if conv != c.conv {
			return
		}
		if err != nil {
			c.fail(err)
			return
		}
		c.turns.Update(func(l []ChatTurn) []ChatTurn { return fillStubs(l, got) })
	})
}

// fillStubs puts whole messages in place of their stubs. A stub is the newer
// of the two: it knows where the message is now.
func fillStubs(l, whole []ChatTurn) []ChatTurn {
	by := make(map[string]ChatTurn, len(whole))
	for _, t := range whole {
		if t.Stub == 0 {
			by[t.ID] = t
		}
	}
	l = append([]ChatTurn{}, l...)
	for i := range l {
		if t, ok := by[l[i].ID]; ok && l[i].Stub > 0 {
			t.Parent, t.N, t.Of, t.Prev, t.Next = l[i].Parent, l[i].N, l[i].Of, l[i].Prev, l[i].Next
			l[i] = t
		}
	}
	return l
}

// unfold keeps a fold as the reader left it when its message is drawn again.
func (c *chatState) unfold(key string) (box, summary h.Item) {
	box = h.Group()
	if c.unfolded[key] {
		box = h.Attr("open", "")
	}
	return box, h.OnClick(func(h.Event) { c.unfolded[key] = !c.unfolded[key] })
}

func seq(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

type numbered struct {
	N    int
	HTML string
}

// liveStep draws step i of the running reply as it grows.
func (c *chatState) liveStep(ctx context.Context, i int) h.Node {
	at := func(t *rx.Track) ChatStep {
		if l := c.steps.Get(t); i < len(l) {
			return l[i]
		}
		return ChatStep{}
	}
	return h.Key(func(t *rx.Track) string { return at(t).Kind }, func(ctx context.Context, kind string) h.Node {
		switch kind {
		case "think":
			last := func(t *rx.Track) bool { return i == len(c.steps.Get(t))-1 }
			clock := seconds(ctx)
			return h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"),
				h.Summary(h.BindAttr("data-busy", func(t *rx.Track) string {
					if last(t) {
						return "yes"
					}
					return ""
				}), signature(ctx), h.Text(func(t *rx.Track) string {
					if last(t) {
						if n := clock.Get(t); n > 2 {
							return "Thinking for " + strconv.Itoa(n) + " s"
						}
						return "Thinking"
					}
					return thought(at(t).MS)
				})),
				h.P(chatThinkText.Sheet(), h.Text(func(t *rx.Track) string { return at(t).Text })))
		case "text":
			return h.Div(proseBox.Sheet(), h.Attr("data-ec", "md"),
				h.ForSlice(func(t *rx.Track) []numbered {
					bs := at(t).Blocks
					out := make([]numbered, len(bs))
					for n, s := range bs {
						out[n] = numbered{n, s}
					}
					return out
				}, func(b numbered) int { return b.N }, nil, func(ctx context.Context, item rx.Read[numbered], _ rx.Read[int]) h.Node {
					return h.Div(proseChunk.Sheet(), h.Key(func(t *rx.Track) string { return item.Get(t).HTML }, func(ctx context.Context, s string) h.Node { return proseBlock(ctx, s) }))
				}))
		case "tool":
			return h.Div(h.Key(func(t *rx.Track) string {
				if v := at(t).Tool; v != nil && v.Status != "writing" {
					return v.Status + v.Label
				}
				return ""
			}, func(ctx context.Context, k string) h.Node {
				if k == "" {
					return c.writingStep(func(t *rx.Track) *ChatTool { return at(t).Tool }, signature(ctx))
				}
				return c.tool(ctx, at(rx.Untracked()).Tool, "live "+strconv.Itoa(i), "")
			}))
		case "note":
			return h.P(chatStepNote.Sheet(), h.Text(func(t *rx.Track) string { return at(t).Text }))
		case "said":
			return h.Div(h.Key(func(t *rx.Track) string { return at(t).Text }, func(ctx context.Context, _ string) h.Node { return c.saidMeanwhile(ctx, at(rx.Untracked())) }))
		}
		return h.Div()
	})
}

func thought(ms int64) string {
	if s := (ms + 500) / 1000; s >= 60 {
		return "Thought for " + strconv.FormatInt(s/60, 10) + " min " + strconv.FormatInt(s%60, 10) + " s"
	} else if s > 1 {
		return "Thought for " + strconv.FormatInt(s, 10) + " seconds"
	}
	return "Thought for a second"
}

// tool is one tool call: what it did, folded; and what it gave the reader.
// turn is the reply it is in, once that is finished.
func (c *chatState) tool(ctx context.Context, t *ChatTool, key, turn string) h.Node {
	if t == nil {
		return h.Div()
	}
	if t.Name == "plan_work" && t.Status != "failed" {
		return h.Div()
	}
	if n, ok := c.card(ctx, t, turn); ok {
		return n
	}
	sum := []h.Item{h.T(t.Label)}
	switch t.Status {
	case "running", "asking":
		sum = []h.Item{h.Attr("data-busy", "yes"), signature(ctx), h.T(t.Label)}
	case "failed":
		sum = append(sum, h.T(" (didn't work)"))
	}
	items := []h.Item{chatTool.Sheet()}
	box, click := c.unfold(key)
	body := []h.Item{chatThink.Sheet(), h.Attr("data-ec", "think"), box, h.Summary(append(sum, click)...)}
	if t.In != "" {
		body = append(body, h.Pre(chatIO.Sheet(), h.TabIndex(0), h.T(t.In)))
	}
	if len(t.Sources) > 1 {
		l := []h.Item{chatSources.Sheet()}
		for _, s := range t.Sources {
			l = append(l, h.Li(h.A(h.Href(safeLinkURL(s.URL)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(s.Title)), h.T(" "), h.Span(meta.Sheet(), h.T(s.Site))))
		}
		body = append(body, h.Ul(l...))
	} else if t.Out != "" {
		body = append(body, h.Pre(chatIO.Sheet(), h.TabIndex(0), h.T(t.Out)))
	}
	items = append(items, h.Details(body...))
	for _, ch := range t.Charts {
		items = append(items, c.chart(ctx, ch))
	}
	if len(t.Files) > 0 {
		items = append(items, c.fileRow(ctx, t.Files))
	}
	if t.View != "" && t.Status == "done" {
		items = append(items, c.inlineView(ctx, t.View, t.Label))
	}
	if d := t.Doc; d != nil && d.Inline && framedKind(d.Kind) && t.Status == "done" {
		items = append(items, c.inlinePage(ctx, d))
	} else if d != nil && t.Name != "edit_document" || d != nil && t.Status == "done" && t.Label != "" && !strings.HasPrefix(t.Label, "Looked") {
		items = append(items, h.Button(chatDocCard.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { c.openCanvas(d.ID, d.N) }),
			h.Strong(h.T(d.Title)), h.Span(meta.Sheet(), h.T(docKind(d.Kind)+", version "+strconv.Itoa(d.N)))))
	}
	return h.Div(items...)
}

// versions steps between the versions of an edited or retried turn.
func (c *chatState) versions(ctx context.Context, t ChatTurn) h.Item {
	if t.Of < 2 {
		return h.Group()
	}
	step := func(label string, icon glyph.Name, id string) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), IconOnly: true, Leading: cue(icon), Variant: kit.Ghost,
			Common:  kit.Common{Size: kit.SizeSm, Disabled: func(tr *rx.Track) bool { return id == "" || c.live.Get(tr) }},
			OnClick: func() { do(c, ChatShow, id, c.show) }})
	}
	return h.Span(chatVersions.Sheet(), step("Previous version", "arrow-left", t.Prev),
		h.Span(h.T(strconv.Itoa(t.N)+" of "+strconv.Itoa(t.Of))), step("Next version", "arrow-right", t.Next))
}

// small is a quiet button.
func (c *chatState) small(ctx context.Context, label string, fn func()) h.Node {
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, OnClick: fn, Common: kit.Common{Size: kit.SizeSm}})
}

func copyButton(ctx context.Context, text func() string) h.Node {
	said := rx.New("Copy")
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(said.Get), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
		ds.Copy(text(), func(ok bool) {
			if ok {
				said.Set("Copied")
			} else {
				said.Set("Couldn't copy")
			}
			rx.After(ctx, 2*time.Second, func() { said.Set("Copy") })
		})
	}})
}

func (c *chatState) mine(ctx context.Context, t ChatTurn) h.Node {
	return h.Div(chatMine.Sheet(), h.Attr("data-ec", "turn"),
		h.Div(h.If(func(tr *rx.Track) bool { return c.editing.Get(tr) != t.ID }, func(ctx context.Context) h.Node { return h.Div(c.fileRow(ctx, t.Files)) })),
		h.Div(h.IfElse(func(tr *rx.Track) bool { return c.editing.Get(tr) == t.ID }, func(ctx context.Context) h.Node {
			text, ref, files := rx.New(t.Text), &h.ElRef{}, rx.NewEqual(append([]ChatFile{}, t.Files...), never)
			save := func() {
				var ids []string
				for _, f := range files.Peek() {
					ids = append(ids, f.ID)
				}
				c.send(ChatSendIn{Parent: t.Parent, Text: text.Peek(), Quote: t.Quote, Files: ids, ChatWay: t.ChatWay}, func() { c.editing.Set("") })
			}
			app.Go(ctx, func(context.Context) { ref.Focus() })
			return h.Div(chatEditBox.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Edit your message"), Name: "edit", Multiline: true, Rows: 3, AutoGrow: true, Value: text,
					Common: kit.Common{Attrs: []h.Item{h.Ref(ref), h.OnKeyDown(func(e h.Event) {
						if e.Key() == "Escape" {
							c.editing.Set("")
						}
						if e.Key() == "Enter" && !e.ShiftKey() && !e.IsComposing() {
							e.PreventDefault()
							save()
						}
					})}}}),
				h.Div(chatFiles.Sheet(), h.ForSlice(files.Get, func(f ChatFile) string { return f.ID }, nil, func(ctx context.Context, item rx.Read[ChatFile], _ rx.Read[int]) h.Node {
					f := item.Peek()
					return h.Div(chatChip.Sheet(), c.fileChip(f, files.Peek), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Remove " + f.Name), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost,
						Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
							files.Update(func(l []ChatFile) []ChatFile {
								return slices.DeleteFunc(slices.Clone(l), func(o ChatFile) bool { return o.ID == f.ID })
							})
						}}))
				})),
				h.Div(chatActs.Sheet(),
					h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("multiple", ""), device.BindFiles(func(f []device.File) {
						c.attach(f, nil, func(v ChatFile) {
							files.Update(func(l []ChatFile) []ChatFile { return append(slices.Clone(l), v) })
						})
					})), cue("plus")(ctx), h.Span(h.T("Add files"))),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Send"), OnClick: save, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
					c.small(ctx, "Cancel", func() { c.editing.Set("") })))
		}, func(ctx context.Context) h.Node {
			return h.Div(
				quotesIn(t.Quote),
				h.WhenItem(t.Text != "" && t.Note == "", h.P(chatSaid.Sheet(), h.Attr("data-ec", "said"), h.T(t.Text))),
				h.WhenItem(t.Note != "", h.Div(chatNotMine.Sheet(), h.Attr("data-ec", "said"), fold(ctx, t.Note, false, func(context.Context) h.Node { return h.P(chatNotMineText.Sheet(), h.T(t.Text)) }))),
				h.Div(chatActs.Sheet(), chatActsMine.Sheet(), h.Attr("data-ec", "acts"),
					h.WhenItem(wayWords(t.ChatWay) != "", h.Span(meta.Sheet(), h.T(wayWords(t.ChatWay)))), c.versions(ctx, t),
					h.WhenItem(t.Note == "", c.small(ctx, "Edit", func() { c.editing.Set(t.ID) })), copyButton(ctx, func() string { return t.Text }), c.readButtons(ctx, t.ID, t.Text), c.messageMenu(ctx, t), sentAt(t.At)))
		})))
}

func (c *chatState) reply(ctx context.Context, t ChatTurn) h.Node {
	items := []h.Item{chatReply.Sheet(), h.Attr("data-ec", "turn"), c.planDone(t)}
	cited := []h.Item{}
	seen := map[int]bool{}
	for i, s := range t.Steps {
		key := t.ID + " " + strconv.Itoa(i)
		switch s.Kind {
		case "think":
			box, click := c.unfold(key)
			items = append(items, h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"), box, h.Summary(click, h.T(thought(s.MS))), h.P(chatThinkText.Sheet(), h.T(s.Text))))
		case "text":
			body := []h.Item{proseBox.Sheet(), h.Attr("data-ec", "md")}
			for _, b := range s.Blocks {
				body = append(body, proseBlock(ctx, b))
			}
			items = append(items, h.Div(body...))
		case "note":
			items = append(items, h.P(chatStepNote.Sheet(), h.T(s.Text)))
		case "said":
			items = append(items, c.saidMeanwhile(ctx, s))
			if s.Text != "" && canSpeak() {
				items = append(items, h.Div(chatActs.Sheet(), chatActsMine.Sheet(), c.readButtons(ctx, key, s.Text)))
			}
		case "tool":
			if s.Tool.Name == "plan_work" { // the list at the top says it
				continue
			}
			items = append(items, c.tool(ctx, s.Tool, key, t.ID))
			for _, src := range s.Tool.Sources {
				if !seen[src.N] && strings.Contains(t.Text, "["+strconv.Itoa(src.N)+"]") {
					seen[src.N] = true
					cited = append(cited, h.Li(h.A(h.Href(safeLinkURL(src.URL)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(src.Title)), h.T(" "), h.Span(meta.Sheet(), h.T(src.Site))))
				}
			}
		}
	}
	if len(cited) > 0 {
		box, click := c.unfold(t.ID + " sources")
		items = append(items, h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"), box, h.Summary(click, h.T(count(len(cited), "source"))), h.Ul(append([]h.Item{chatSources.Sheet()}, cited...)...)))
	}
	switch {
	case t.Error != "":
		items = append(items, widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit(t.Error)}))
	case t.Status == "stopped":
		items = append(items, h.P(meta.Sheet(), h.T("You stopped this reply.")))
	case t.Spent:
		items = append(items, h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.T("It used all the steps one reply can have.")), c.small(ctx, "Carry on", func() {
			c.send(ChatSendIn{Parent: t.ID, Text: "Carry on where you left off.", ChatWay: ChatWay{Work: true}}, nil)
		})))
	case t.Cut:
		items = append(items, h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.T("This reply reached the length limit.")), c.small(ctx, "Continue", func() { c.send(ChatSendIn{Parent: t.ID, Text: "Continue exactly where you stopped."}, nil) })))
	}
	acts := []h.Item{chatActs.Sheet(), h.Attr("data-ec", "acts"), c.versions(ctx, t)}
	if t.Text != "" {
		rating := rx.New(t.Rating)
		rate := func(label, v string, n int) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Pressed: func(tr *rx.Track) bool { return rating.Get(tr) == n }, OnClick: func() {
				if rating.Peek() == n {
					rating.Set(0)
					v = ""
				} else {
					rating.Set(n)
				}
				for i, l := 0, c.turns.Peek(); i < len(l); i++ { // for when it is drawn again
					if l[i].ID == t.ID {
						l[i].Rating = rating.Peek()
					}
				}
				do(c, ChatEdit, ChatEditIn{Do: "rate", ID: t.ID, Value: v}, nil)
			}})
		}
		acts = append(acts, copyButton(ctx, func() string { return t.Text }))
		acts = append(acts, c.readButtons(ctx, t.ID, t.Text), rate("Good", "good", 1), rate("Bad", "bad", -1))
	}
	if c.answers(t) {
		acts = append(acts, c.retryMenu(ctx, t.ID))
	}
	if c.researched(t) {
		acts = append(acts, c.small(ctx, "Open as a report", func() {
			c.newDoc(ChatNewDocIn{Title: firstWords(t.Text, "markdown"), Kind: "markdown", Content: t.Text})
		}))
	}
	acts = append(acts, c.small(ctx, "Branch", func() {
		do(c, ChatBranch, t.ID, func(id string) {
			c.openChat(id)
			c.refresh()
			c.say("This is a new chat with everything up to that reply.")
		})
	}), c.messageMenu(ctx, t), sentAt(t.At))
	if t.Tokens > 0 && t.MS > 0 {
		acts = append(acts, h.Span(meta.Sheet(), h.T(strconv.Itoa(int(int64(t.Tokens)*1000/t.MS))+" tokens a second")))
	}
	return h.Div(append(items, h.Div(acts...))...)
}

// retryMenu asks for another version of a reply, in one of several ways.
func (c *chatState) retryMenu(ctx context.Context, id string) h.Node {
	way := func(label, hint string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(label), OnSelect: func() { c.retry(id, hint) }}
	}
	items := []widgets.MenuEntry{way("Try again", ""), way("With more detail", "longer"), way("Shorter", "shorter"), way("In simpler words", "simpler"), way("Think longer", "think")}
	if c.shelf.Peek().Search {
		items = append(items, way("Search the web", "search"))
	}
	items = append(items, way("Without tools", "tools"))
	return widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Retry"), Variant: kit.Ghost, NoCaret: true, Items: items, Common: kit.Common{Size: kit.SizeSm}})
}

// researched says whether a reply is a research report.
func (c *chatState) researched(t ChatTurn) bool {
	for _, o := range c.turns.Peek() {
		if o.ID == t.Parent {
			return o.Research && len(t.Text) > 1500
		}
	}
	return false
}

// answers says whether a reply still has the message it answers.
func (c *chatState) answers(t ChatTurn) bool {
	for _, o := range c.turns.Peek() {
		if o.ID == t.Parent {
			return o.Mine
		}
	}
	return false
}

// plainSpeech drops what shouldn't be read out: code, marks and addresses.
func plainSpeech(s string) string {
	var b strings.Builder
	for i, part := range strings.Split(s, "```") {
		if i%2 == 1 {
			b.WriteString(" (code) ")
			continue
		}
		b.WriteString(part)
	}
	return strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "|", " ", "*", "", "$", "").Replace(b.String())
}

// ---- The message box ------------------------------------------------------------------

var chatEfforts = []kit.Option{
	{Value: "none", Label: kit.Lit("Instant")}, {Value: "low", Label: kit.Lit("Quick")}, {Value: "medium", Label: kit.Lit("Balanced")},
	{Value: "high", Label: kit.Lit("Deep")}, {Value: "xhigh", Label: kit.Lit("Deepest")},
}

var chatStyles = []struct{ ID, Name string }{{"", "Normal"}, {"concise", "Concise"}, {"explain", "Explanatory"}, {"formal", "Formal"}, {"friendly", "Friendly"}, {"learn", "Study mode"}}

// options is the menu beside the message box: research, tools, style and
// skill.
func (c *chatState) options(ctx context.Context) h.Node {
	l := c.shelf.Peek()
	study := func(t *rx.Track) bool { return c.style.Get(t) == "learn" }
	items := []widgets.MenuEntry{{Label: kit.Lit("Deep research"), Checked: c.research.Get, OnSelect: func() { c.research.Set(!c.research.Peek()) }},
		{Label: kit.Lit("Long job"), Checked: c.work.Get, OnSelect: func() { c.work.Set(!c.work.Peek()) }},
		{Label: kit.Lit("Only some sites…"), Checked: func(t *rx.Track) bool { return c.sites.Get(t) != "" }, OnSelect: c.pickSites},
		{Label: kit.Lit("Study mode"), Checked: study, OnSelect: func() {
			if c.style.Peek() == "learn" {
				c.style.Set("")
			} else {
				c.style.Set("learn")
			}
		}}, {Label: kit.Lit("Add a stored file"), OnSelect: c.pickStored}}
	if canSpeak() {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Read replies aloud"), Checked: func(t *rx.Track) bool { return c.shelf.Get(t).aloud() }, OnSelect: func() { c.setAloud(!c.shelf.Peek().aloud()) }})
	}
	if canPickFolder() {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Add a folder…"), OnSelect: func() { pickFolder(c.ctx, func(d folder) { c.attachFolder(d, nil, c.addFile) }) }})
	}
	items = append(items, widgets.MenuEntry{Label: kit.Lit("Add a Git repository…"), OnSelect: func() { c.addRepo("", c.addFile) }})
	items = append(items, widgets.MenuEntry{Label: kit.Lit("Draw…"), OnSelect: c.drawBlank})
	if canSee(false) {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Take a photo…"), OnSelect: c.takePicture})
	}
	if canSee(true) {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Picture of my screen…"), OnSelect: c.takeScreen})
	}
	if canListen() {
		items = append(items, widgets.MenuEntry{Label: kit.Lit("Take notes from talk"), OnSelect: c.takeNotes})
		if canSpeak() {
			items = append(items, widgets.MenuEntry{Label: kit.Lit("Interpret…"), OnSelect: c.interpret})
		}
	}
	items = append(items, widgets.MenuEntry{Separator: true})
	tools := []widgets.MenuEntry{}
	for _, t := range l.Tools {
		has := func(l []string) bool {
			for _, o := range l {
				if o == t.Name {
					return true
				}
			}
			return false
		}
		tools = append(tools, widgets.MenuEntry{Label: kit.Lit(t.Label), Checked: func(tr *rx.Track) bool { return !has(c.off.Get(tr)) }, OnSelect: func() {
			var out []string
			for _, o := range c.off.Peek() {
				if o != t.Name {
					out = append(out, o)
				}
			}
			if !has(c.off.Peek()) {
				out = append(out, t.Name)
			}
			c.off.Set(out)
		}})
	}
	pick := func(sig *rx.Signal[string], id, name string) widgets.MenuEntry {
		return widgets.MenuEntry{Label: kit.Lit(name), Radio: true, Checked: func(tr *rx.Track) bool { return sig.Get(tr) == id }, OnSelect: func() { sig.Set(id) }}
	}
	styles := []widgets.MenuEntry{}
	for _, s := range chatStyles[:len(chatStyles)-1] { // study mode has its own place
		styles = append(styles, pick(c.style, s.ID, s.Name))
	}
	for _, s := range l.Styles {
		styles = append(styles, pick(c.style, s.ID, s.Name))
	}
	skills := []widgets.MenuEntry{}
	for _, s := range l.Skills {
		on := func(t *rx.Track) bool { return slices.Contains(splitIDs(c.skill.Get(t)), s.ID) }
		skills = append(skills, widgets.MenuEntry{Label: kit.Lit(s.Name), Checked: on, OnSelect: func() { c.useSkill(s.ID, !on(rx.Untracked())) }})
	}
	skills = append(skills, widgets.MenuEntry{Label: kit.Lit("All skills…"), OnSelect: func() { c.nav("view", "skills", "a", "", "v", "") }})
	items = append(items, widgets.MenuEntry{Label: kit.Lit("Tools"), Children: kids(tools)}, widgets.MenuEntry{Label: kit.Lit("Style"), Children: kids(styles)}, widgets.MenuEntry{Label: kit.Lit("Skills"), Children: kids(skills)})
	return widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Options"), Variant: kit.Ghost, NoCaret: true, Items: items, Common: kit.Common{Size: kit.SizeSm}})
}

// quoteGap is between the passages that one message is about; the server
// knows it as chat.QuoteGap.
const quoteGap = "\n\n…\n\n"

// addQuote puts one more passage above the message being written.
func (c *chatState) addQuote(s string) {
	s = strings.TrimSpace(cutRunes(s, 4000))
	was := c.quote.Peek()
	l := strings.Split(was, quoteGap)
	switch {
	case s == "" || slices.Contains(l, s):
	case was == "":
		c.quote.Set(s)
	case len(l) >= 8:
		c.say("Eight passages are the most for one message.")
	default:
		c.quote.Set(was + quoteGap + s)
	}
}

func quotesIn(s string) h.Item {
	if s == "" {
		return h.Group()
	}
	var out []h.Item
	for _, q := range strings.Split(s, quoteGap) {
		out = append(out, h.Blockquote(chatQuote.Sheet(), h.T(q)))
	}
	return h.Group(out...)
}

func (c *chatState) composer(ctx context.Context) h.Node {
	paste := func(e h.Event) {
		if f := device.FilesFromDrop(e); len(f) > 0 && !pastesText(e) {
			e.PreventDefault()
			c.attach(f, nil, c.addFile)
		}
	}
	chip := func(show rx.Getter[string], label string, clear func()) h.Node {
		return h.Div(h.If(func(t *rx.Track) bool { return show(t) != "" }, func(ctx context.Context) h.Node {
			return h.Div(chatChip.Sheet(), h.Span(chatChipText.Sheet(), h.Text(func(t *rx.Track) string { return label + show(t) })),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Remove"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: clear}))
		}))
	}
	return h.Div(chatDock.Sheet(), h.Attr("data-ec", "dock"),
		problem(c.problem),
		c.jump(ctx),
		c.restNote(ctx),
		c.fullNote(ctx),
		h.P(chatSay.Sheet(), h.Attr("role", "status"), h.Text(c.notice.Get)),
		h.Div(h.If(func(t *rx.Track) bool { return c.picked.Get(t) != "" }, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string { return "Ask about “" + cutText(c.picked.Get(t), 40) + "”" }), Variant: kit.Secondary,
				Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
					c.addQuote(c.picked.Peek())
					c.picked.Set("")
					c.box.Focus()
				}}), h.WhenItem(canSpeak(), c.small(ctx, "Read it aloud", func() { c.speak(plainSpeech(c.picked.Peek()), true, func() {}) })),
				c.small(ctx, "Keep in my notes", c.keepNote))
		})),
		c.slashList(ctx),
		c.pickBar(ctx),
		c.voicePanel(ctx),
		c.readingBar(ctx),
		c.notesPanel(ctx),
		c.showPanel(ctx), c.unsentShow(ctx),
		h.Div(chatBox.Sheet(), h.Attr("data-ec", "composer"), h.On("paste", paste),
			h.Div(h.If(func(t *rx.Track) bool { return c.quote.Get(t) != "" }, func(ctx context.Context) h.Node {
				return h.Div(chatFiles.Sheet(), h.Attr("data-ec", "quotes"), h.Key(c.quote.Get, func(ctx context.Context, s string) h.Node {
					l := strings.Split(s, quoteGap)
					items := []h.Item{chatQuotes.Sheet()}
					for i, q := range l {
						label := "Remove"
						if len(l) > 1 {
							label = "Remove passage " + strconv.Itoa(i+1)
						}
						items = append(items, h.Div(chatChip.Sheet(), h.Span(chatChipText.Sheet(), h.T("About: "+q)),
							kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm},
								OnClick: func() { c.quote.Set(strings.Join(slices.Delete(slices.Clone(l), i, i+1), quoteGap)); c.box.Focus() }})))
					}
					return h.Div(items...)
				}))
			})),
			c.queue(ctx),
			chip(func(t *rx.Track) string { return skillNames(c.skillsOn(t)) }, "Skills: ", func() { c.skill.Set("") }),
			h.Div(h.If(func(t *rx.Track) bool { return len(c.files.Get(t)) > 0 || c.upload.Get(t) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(chatFiles.Sheet(), h.Attr("data-ec", "attached"),
					h.Div(proseChunk.Sheet(), h.ForSlice(c.files.Get, func(f ChatFile) string { return f.ID }, nil, func(ctx context.Context, item rx.Read[ChatFile], _ rx.Read[int]) h.Node {
						f := item.Peek()
						return h.Div(chatChip.Sheet(), c.fileChip(f, c.files.Peek),
							h.WhenItem(c.long[f.ID] != "", c.small(ctx, "Show in the box", func() { c.unfile(f) })),
							h.WhenItem(f.Image, c.small(ctx, "Draw on it", func() { c.drawOver(f) })),
							kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Remove " + f.Name), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost,
								Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { c.dropFile(f.ID) }}))
					})),
					h.Div(h.If(func(t *rx.Track) bool { return len(photosIn(c.files.Get(t))) > 1 && c.upload.Get(t) == 0 }, func(ctx context.Context) h.Node {
						return c.small(ctx, "Make one PDF of the pictures", c.joinPhotos)
					})),
					h.Div(h.If(func(t *rx.Track) bool { return c.upload.Get(t) > 0 }, func(context.Context) h.Node { return h.Span(meta.Sheet(), h.T("Adding…")) })))
			})),
			c.typing(kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Message Glimmer"), HideLabel: true, Plain: true, Name: "message", Multiline: true, Rows: 1, AutoGrow: true, Value: c.draft,
				Placeholder: kit.Lit("Message Glimmer"),
				Common: kit.Common{Attrs: []h.Item{h.Ref(c.box), h.OnKeyDown(c.boxKey), h.Attr("aria-autocomplete", "both"), h.Attr("aria-describedby", ghostID),
					h.BindAttr("aria-controls", func(t *rx.Track) string {
						if len(c.slash(t)) > 0 {
							return "chat-slash"
						}
						return ""
					}),
					h.BindAttr("aria-activedescendant", func(t *rx.Track) string {
						if n := len(c.slash(t)); n > 0 {
							return slashID(min(c.slashAt.Get(t), n-1))
						}
						return ""
					})}}})),
			h.Div(chatTools.Sheet(),
				h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("multiple", ""), device.BindFiles(func(f []device.File) { c.attach(f, nil, c.addFile) })), cue("plus")(ctx), h.Span(h.T("Add files"))),
				h.Div(h.Key(func(t *rx.Track) string { // the menu is rebuilt when the shelf changes
					l := c.shelf.Get(t)
					k := strconv.FormatBool(l.Search) + strconv.FormatBool(l.Speech.On)
					for _, v := range l.Tools {
						k += "\x00" + v.Name
					}
					for _, v := range append(append([]ChatSnippet{}, l.Styles...), l.Prompts...) {
						k += "\x00" + v.ID + v.Name
					}
					for _, v := range l.Skills {
						k += "\x00" + v.ID + v.Name
					}
					return k
				}, func(ctx context.Context, _ string) h.Node { return c.options(ctx) })),
				c.wayButtons(ctx),
				h.Span(chatSpace.Sheet()),
				c.whenHeard(ctx, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
						if c.hearing.Get(t) {
							return "Stop dictating"
						}
						return "Dictate"
					}), Variant: kit.Ghost, Pressed: c.hearing.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: c.dictate})
				}),
				c.whenHeard(ctx, func(ctx context.Context) h.Node {
					if !canSpeak() {
						return h.Div()
					}
					return c.small(ctx, "Talk", c.startVoice)
				}),
				kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Thinking"), HideLabel: true, Value: c.effort, Options: chatEfforts, Common: kit.Common{Size: kit.SizeSm}}),
				h.Div(h.If(func(t *rx.Track) bool { return c.live.Get(t) }, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Stop"), Variant: kit.Secondary, OnClick: func() { do(c, ChatStop, c.conv, nil) }})
				})),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if c.live.Get(t) {
						return "Send next"
					}
					return "Send"
				}), Leading: cue("send"), OnClick: c.sendDraft, Common: kit.Common{
					Attrs: []h.Item{ctaInk.Sheet()},
					Disabled: func(t *rx.Track) bool {
						return c.upload.Get(t) > 0 || strings.TrimSpace(c.draft.Get(t)) == "" && len(c.files.Get(t)) == 0
					}}}),
			),
		),
		h.P(chatNote.Sheet(), h.T("Glimmer can be wrong. Check anything that matters.")),
	)
}

func cutText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// whenHeard is a control that needs somebody to listen. Glimmer may come
// later than the page, and only browsers without a recogniser wait for it.
func (c *chatState) whenHeard(ctx context.Context, fn func(context.Context) h.Node) h.Item {
	if canListen() || !hasMicrophone() {
		return h.WhenItem(canListen(), fn(ctx))
	}
	return h.Div(h.If(func(t *rx.Track) bool {
		s := ownOf(c.shelf.Get(t))
		return s.Can.On && s.Hear
	}, fn))
}

// dictate turns speech into the message.
func (c *chatState) dictate() {
	if c.hearing.Peek() {
		stopListening()
		return
	}
	before := strings.TrimSpace(c.draft.Peek())
	if before != "" {
		before += " "
	}
	c.stopReading()
	c.hearing.Set(true)
	c.dictated++
	turn := c.dictated // the one before may still wait for its last words
	listen(hearing{Lang: c.myLang(), Quiet: 5 * time.Minute, Heard: func(heard string) {
		if c.hearing.Peek() && turn == c.dictated { // not what comes after it was sent
			c.draft.Set(before + heard)
		}
	}, Done: func(problem string) {
		if turn != c.dictated {
			return
		}
		c.hearing.Set(false)
		if problem != "" {
			c.problem.Set(problem)
		}
		c.box.Focus()
	}})
}
