package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// What keeps an open page up to date with everything else: unsent messages
// kept on the server, messages that wait their turn, and what happens in
// other tabs, on other devices and in tasks.

// ---- Unsent messages ---------------------------------------------------------------------

// draftOf is where the message being written in a chat is kept. What is
// written in a temporary chat isn't.
func (c *chatState) draftOf(conv string) string {
	switch {
	case conv != "":
		return conv
	case c.rc.PeekQuery("temp") == "1":
		return ""
	case c.rc.PeekQuery("p") != "":
		return "new:" + c.rc.PeekQuery("p")
	}
	return "new"
}

func (c *chatState) unsent() ChatUnsent {
	return ChatUnsent{Key: c.draftKey, Text: c.draft.Peek(), Quote: c.quote.Peek(), Files: c.files.Peek(), ChatWay: c.way()}
}

func same(a, b ChatUnsent) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// keepDraft saves the message in the box if it has changed.
func (c *chatState) keepDraft() {
	now := c.unsent()
	if c.draftKey == "" || c.temp.Peek() || same(now, c.kept) {
		return
	}
	c.kept = now
	c.saveDraft(now)
}

// saveDraft saves one after another, so that an older one never wins.
func (c *chatState) saveDraft(d ChatUnsent) {
	before, done := c.savingDraft, make(chan struct{})
	c.savingDraft = done
	app.Go(c.ctx, func(ctx context.Context) {
		defer close(done)
		c.draftSaved(ctx, before)
		_, _ = ChatSaveDraft.Call(ctx, d)
	})
}

// draftSaved waits for a save that is on its way. A chat that is opened
// before it arrives would come back with what was in the box then.
func (c *chatState) draftSaved(ctx context.Context, save chan struct{}) {
	if save == nil {
		return
	}
	select {
	case <-save:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
	}
}

// useDraft puts a chat's unsent message in the box.
func (c *chatState) useDraft(key string, d ChatUnsent) {
	d.Key = key
	if d.Files == nil {
		d.Files = []ChatFile{}
	}
	c.kept, c.draftKey = d, key
	c.draft.Set(d.Text)
	c.quote.Set(d.Quote)
	c.files.Set(d.Files)
	c.setWay(d.ChatWay)
}

// keepUnder moves the message in the box to another key: the chat it is for
// now belongs to a project, say.
func (c *chatState) keepUnder(key string) {
	was := c.kept
	if was.Key != "" && was.Text+was.Quote != "" || len(was.Files) > 0 {
		c.saveDraft(ChatUnsent{Key: was.Key})
	}
	c.temp.Set(c.rc.PeekQuery("temp") == "1")
	c.draftKey, c.kept = key, ChatUnsent{Key: key}
	c.keepDraft()
}

// keepDrafts saves what is typed, a moment after the typing stops.
func (c *chatState) keepDrafts(ctx context.Context) {
	n := 0
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		_, _, _, _ = c.draft.Get(t), c.quote.Get(t), c.files.Get(t), c.research.Get(t)
		_, _ = c.work.Get(t), c.sites.Get(t)
		n++
		at := n
		rx.After(ctx, 800*time.Millisecond, func() {
			if at == n {
				c.keepDraft()
			}
		})
	})
}

// ---- Messages that wait --------------------------------------------------------------------

func (c *chatState) queue(ctx context.Context) h.Node {
	return h.Div(h.If(func(t *rx.Track) bool { return len(c.queued.Get(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(chatQueue.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Messages waiting"),
			h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
				n := len(c.queued.Get(t))
				switch {
				case c.live.Get(t) && n == 1:
					return "This goes when the reply is done:"
				case c.live.Get(t):
					return "These go one by one as the replies are done:"
				case n == 1:
					return "This is still waiting:"
				}
				return "These are still waiting:"
			})),
			h.Div(h.ForSlice(c.queued.Get, func(q ChatWaiting) string { return q.ID + q.Text }, nil, func(ctx context.Context, item rx.Read[ChatWaiting], _ rx.Read[int]) h.Node {
				return c.waiting(ctx, item.Peek())
			})))
	}))
}

func (c *chatState) waiting(ctx context.Context, q ChatWaiting) h.Node {
	edit := rx.New(false)
	change := func(do_ string, value string) {
		do(c, ChatEdit, ChatEditIn{Do: do_, ID: q.ID, Value: value}, func(struct{}) { c.sync() })
	}
	return h.Div(h.IfElse(edit.Get, func(ctx context.Context) h.Node {
		text, ref := rx.New(q.Text), &h.ElRef{}
		save := func() { edit.Set(false); change("requeue", text.Peek()) }
		app.Go(ctx, func(context.Context) { ref.Focus() })
		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Edit the waiting message"), Name: "waiting", Multiline: true, Rows: 2, AutoGrow: true, Value: text,
			Common: kit.Common{Attrs: []h.Item{h.Ref(ref), h.OnKeyDown(func(e h.Event) {
				if e.Key() == "Escape" {
					edit.Set(false)
				} else if e.Key() == "Enter" && !e.ShiftKey() && !e.IsComposing() {
					e.PreventDefault()
					save()
				}
			})}}}), h.Div(chatActs.Sheet(), c.save(ctx, "Save", save), c.small(ctx, "Cancel", func() { edit.Set(false) })))
	}, func(ctx context.Context) h.Node {
		label := cmp.Or(q.Note, q.Text)
		if len(q.Files) > 0 {
			label = strings.TrimSpace(label + " (" + count(len(q.Files), "file") + ")")
		}
		if q.Quote != "" {
			label += " (about a passage)"
		}
		return h.Div(chatWaiting.Sheet(), h.Attr("data-ec", "waiting"), h.Span(chatChipText.Sheet(), h.T(label)),
			h.Span(chatWaitActs.Sheet(), h.WhenItem(q.Note == "", h.Span(h.If(c.live.Get, func(ctx context.Context) h.Node {
				return c.small(ctx, "Add to this reply", func() { change("steer", "") })
			}))), c.small(ctx, "Send now", func() { change("sendnow", "") }), h.WhenItem(q.Note == "", c.small(ctx, "Edit", func() { edit.Set(true) })), c.small(ctx, "Remove", func() { change("unqueue", "") })))
	}))
}

// ---- Changes from elsewhere ------------------------------------------------------------------

// soon runs fn once, a moment after the last call with the same name.
func (c *chatState) soon(name string, fn func()) {
	c.timers[name]++
	n := c.timers[name]
	rx.After(c.ctx, 250*time.Millisecond, func() {
		if n == c.timers[name] {
			fn()
		}
	})
}

// sync brings the conversation on screen up to date without disturbing what
// the reader is doing.
func (c *chatState) sync() {
	id, n := c.conv, c.opening
	if id == "" || id == "\x00" || c.loaded != id {
		return
	}
	app.Go(c.ctx, func(ctx context.Context) {
		th, err := ChatOpen.Call(ctx, id)
		if err != nil || id != c.conv || n != c.opening || c.sending {
			return
		}
		c.queued.Set(th.Queue)
		if c.live.Peek() || c.editing.Peek() != "" || c.cut.pick.Peek() {
			c.title.Set(th.Title)
			return
		}
		c.show(th)
		if c.live.Peek() {
			c.watch()
			if c.follow {
				c.toEnd()
			}
		}
	})
}

// catchUp reloads what may have changed while nobody was listening.
func (c *chatState) catchUp() {
	c.refresh()
	c.reloadShelf()
	c.sync()
}

// listen follows the server's events while the page is in view, and for a
// while after.
func (c *chatState) listen(ctx context.Context) {
	var stop context.CancelFunc
	var start func()
	backoff := [...]time.Duration{time.Second, 3 * time.Second, 6 * time.Second, 15 * time.Second}
	attempt, retryGen := 0, 0
	lost := false
	resetBackoff := func() {
		attempt = 0
		retryGen++
	}
	nextDelay := func() time.Duration {
		d := backoff[attempt]
		attempt = min(attempt+1, len(backoff)-1)
		return d
	}
	start = func() {
		if stop != nil {
			return
		}
		retryGen++
		sub, cancel := context.WithCancel(ctx)
		stop = cancel

		// Werks v1.27.1 (#287) auto-reconnects streams by default; sendEvents
		// is live pub/sub without LastEventID replay, so SingleAttempt keeps
		// lost=true and catchUp() reliable after a drop.
		ChatEvents.SubscribeWith(sub, struct{}{}, func(e ChatEvent) {
			attempt = 0
			if lost {
				lost = false
				c.catchUp()
			}
			c.heard(e)
		}, nil, rpc.SingleAttempt(), rpc.OnDone(func(rpc.StreamResult) {
			if sub.Err() != nil || ctx.Err() != nil {
				return // it was asked to
			}
			stop = nil
			lost = true
			gen := retryGen
			rx.After(ctx, nextDelay(), func() {
				if gen == retryGen {
					start()
				}
			})
		}))
	}
	c.hear = func(on bool) {
		if on {
			start()
		} else {
			retryGen++
			if stop != nil {
				end := stop
				stop = nil
				end()
			}
		}
	}
	start()
	hidden := 0
	onVisible(ctx, func(on bool) {
		hidden++
		if on {
			resetBackoff()
			if stop == nil && !c.live.Peek() {
				lost = true
				start()
			}
			c.sync() // marks it read
			return
		}
		n := hidden
		c.keepDraft()
		rx.After(ctx, 20*time.Second, func() { // leave the connection to the tabs in view
			if n == hidden {
				c.hear(false)
			}
		})
	})
	onOnline(ctx, func() {
		resetBackoff()
		select {
		case c.watchWake <- struct{}{}:
		default:
		}
		if stop == nil && !c.live.Peek() {
			lost = true
			start()
		}
	})
}

func (c *chatState) heard(e ChatEvent) {
	here := e.Conv == c.conv
	switch e.Kind {
	case "list":
		c.soon("list", c.refresh)
	case "shelf":
		c.soon("shelf", func() { c.reloadShelf(); c.docs.Update(func(l []ChatDocRef) []ChatDocRef { return l }) })
	case "doc": // a canvas was changed in a page of its own
		c.soon("doc", func() { c.docs.Update(func(l []ChatDocRef) []ChatDocRef { return l }) })
	case "chat":
		if here {
			c.soon("chat", c.sync)
		}
	case "bell":
		c.rang(e)
	case "side":
		c.sideTick.Update(func(n int) int { return n + 1 })
	case "start":
		c.soon("list", c.refresh)
		if here && !c.live.Peek() && !c.sending {
			c.soon("chat", c.sync)
		}
	case "end":
		c.soon("list", c.refresh)
		if here && !c.live.Peek() {
			c.soon("chat", c.sync)
		} else if !here && e.Status != "stopped" && !e.Quiet {
			if e.Title == "" { // it is locked
				if !notifyReply("Glimmer", "There's a reply in a locked chat.") {
					c.say("There's a reply in a locked chat.")
				}
			} else if !notifyReply(e.Title, e.Text) {
				c.say("There's a reply in “" + cutText(e.Title, 50) + "”.")
			}
		}
	}
}

// ---- Being told ---------------------------------------------------------------------------------

// notices turns notifications on and off for this device.
func (c *chatState) notices(ctx context.Context) h.Node {
	on := rx.New(false)
	busy := rx.New(false)
	app.Go(ctx, func(ctx context.Context) { on.Set(pushOn(ctx)) })
	flip := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		c.problem.Set("")
		askNotify(func(ok bool) {
			if !ok {
				busy.Set(false)
				c.problem.Set("The browser is blocking notifications from this site. Allow them in its site settings.")
				return
			}
			app.Go(c.ctx, func(ctx context.Context) {
				defer busy.Set(false)
				if on.Peek() {
					if err := pushOff(ctx); err != nil {
						c.fail(err)
						return
					}
					on.Set(false)
					c.say("Notifications are off on this device.")
					return
				}
				if err := pushStart(ctx); err != nil {
					c.problem.Set("This browser couldn't turn on notifications that arrive with the page closed: " + err.Error() + ". You'll still get them while the page is open.")
					return
				}
				on.Set(true)
				c.say("Notifications are on for this device, even with the page closed.")
			})
		})
	}
	return h.Div(chatStack.Sheet(), h.P(meta.Sheet(), h.T("Get a notification when a reply or a task finishes and you aren't looking at it. On an iPhone, add the page to the Home Screen first.")),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			if on.Get(t) {
				return "Turn off notifications on this device"
			}
			return "Turn on notifications on this device"
		}), Variant: kit.Secondary, OnClick: flip, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}})))
}

// ---- What a reply is writing -----------------------------------------------------------------------

// drafting is a canvas while it is being written. It is shown in the panel
// at a=draft, and gives way to the real one when it is saved.
type drafting struct{ Title, Kind, Text string }

const draftCanvas = "draft"

// write brings a tool call that is still being written up to date.
func (c *chatState) write(was *ChatTool, p ChatPatch) *ChatTool {
	t := ChatTool{Status: "writing"}
	if was != nil && was.Status == "writing" {
		t = *was
	}
	if p.Draft != nil {
		t.Name, t.Label, t.In, t.Inline = p.Draft.Kind, p.Draft.Title, "", p.Draft.Inline
	}
	t.In += p.Add
	if t.Name != "" && t.Name != "run" && !t.Inline {
		first := c.drafting.Peek().Text == ""
		c.drafting.Set(drafting{Title: t.Label, Kind: t.Name, Text: t.In})
		if first && wide() && c.rc.PeekQuery("view") == "" && c.rc.PeekQuery("a") != draftCanvas {
			c.tidy("a", draftCanvas, "v", "")
		}
	}
	return &t
}

// endDraft closes the panel of a canvas that was being written, if saving it
// hasn't already put the real one there.
func (c *chatState) endDraft() {
	c.drafting.Set(drafting{})
	if c.rc.PeekQuery("a") == draftCanvas {
		c.tidy("a", "", "v", "")
	}
}

func words(s string) string { return count(len(strings.Fields(s)), "word") }

// writingStep is a tool call in the reply while the model writes it.
func (c *chatState) writingStep(at func(*rx.Track) *ChatTool, wave h.Node) h.Node {
	return h.Details(chatThink.Sheet(), h.Attr("data-ec", "think"),
		h.Summary(h.Attr("data-busy", "yes"), wave, h.Text(func(t *rx.Track) string {
			v := at(t)
			switch {
			case v == nil || v.Name == "":
				return "Getting ready"
			case v.Name == "run":
				return "Writing code"
			}
			return "Writing “" + v.Label + "”, " + words(v.In)
		})),
		h.Pre(chatIO.Sheet(), h.TabIndex(0), h.Text(func(t *rx.Track) string {
			if v := at(t); v != nil {
				return v.In
			}
			return ""
		})))
}

// draftPanel is the canvas panel while its canvas is being written.
func (c *chatState) draftPanel(ctx context.Context) h.Node {
	box, end := &h.ElRef{}, true
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		c.drafting.Get(t)
		if end {
			rx.AfterCommit(ctx, func() { box.SetScrollTop(box.ScrollHeight()) })
		}
	})
	return h.Section(chatDocBox.Sheet(), h.Attr("aria-label", "Canvas"), h.Div(chatDocCol.Sheet(),
		h.Div(chatDocTop.Sheet(), h.H2(chatDocName.Sheet(), h.Text(func(t *rx.Track) string { return c.drafting.Get(t).Title })),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Close the canvas"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, OnClick: func() { c.tidy("a", "", "v", "") }})),
		h.P(chatNaming.Sheet(), h.Attr("role", "status"), h.Attr("data-busy", "yes"), signature(ctx), h.Span(h.T("Writing this now"))),
		h.Div(chatDocBody.Sheet(), h.Attr("data-ec", "drafting"), h.Ref(box), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", "What is written so far"),
			h.On("scroll", func(h.Event) { end = box.ScrollHeight()-box.ScrollTop()-box.ClientHeight() < 90 }),
			h.Div(h.Key(func(t *rx.Track) string { return c.drafting.Get(t).Kind }, func(ctx context.Context, kind string) h.Node {
				text := h.Text(func(t *rx.Track) string { return c.drafting.Get(t).Text })
				if kind == "markdown" {
					return h.P(chatDraftText.Sheet(), text)
				}
				return h.Pre(chatIO.Sheet(), chatIOTall.Sheet(), text)
			})))))
}
