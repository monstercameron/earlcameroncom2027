package ui

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Every message can be read out, and with "Read replies aloud" on, a reply is
// read by itself while it is written. Only the page that asked for it does
// that: the same chat in another tab stays quiet.

type aloudReply struct {
	on      *rx.Signal[bool]
	conv    string // the chat that was asked in from this page
	turn    int    // which reading this is; what an older one still says is thrown away
	said    int    // how much of the reply has been read out
	queued  int    // stretches of speech still to finish
	ended   bool   // the reply is complete
	stopped bool   // the owner has heard enough of this one
}

func (l ChatLibrary) aloud() bool { return l.Prefs.Look["aloud"] == "on" }

func (c *chatState) setAloud(on bool) {
	if !on {
		c.stopReading()
	}
	c.prefs(func(p *ChatPrefs) { p.Look["aloud"] = map[bool]string{true: "on"}[on] }, "")
}

// readTurn reads one message out.
func (c *chatState) readTurn(id, text string) {
	c.stopReading()
	c.reading.Set(id)
	c.speak(plainSpeech(text), true, func() {
		if c.reading.Peek() == id {
			c.reading.Set("")
		}
	})
}

// stopReading ends whatever is being read out, and the rest of a reply that is
// still being written.
func (c *chatState) stopReading() {
	l := &c.loud
	if c.reading.Peek() != "" || l.on.Peek() {
		hush()
	}
	l.turn++
	l.queued, l.stopped = 0, true
	l.on.Set(false)
	c.reading.Set("")
	c.held.Set(false)
}

// readButtons read a message out, and stop or pause that.
func (c *chatState) readButtons(ctx context.Context, id, text string) h.Item {
	if !canSpeak() || strings.TrimSpace(text) == "" {
		return h.Group()
	}
	return h.Group(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
		return flip(c.reading.Get(t) == id, "Stop reading", "Read aloud")
	}), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
		if c.reading.Peek() == id {
			c.stopReading()
			return
		}
		c.readTurn(id, text)
	}}), h.Span(h.If(func(t *rx.Track) bool { return c.reading.Get(t) == id }, c.pauseButton)))
}

func (c *chatState) pauseButton(ctx context.Context) h.Node {
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string { return flip(c.held.Get(t), "Go on reading", "Pause reading") }), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
		c.held.Set(!c.held.Peek())
		holdSpeech(c.held.Peek())
	}})
}

// readingBar is over the message box while a reply is read by itself, which
// has no buttons of its own until it is complete, and while a voice that was
// asked for is still being made ready.
func (c *chatState) readingBar(ctx context.Context) h.Node {
	shown := func(t *rx.Track) bool {
		return c.loud.on.Get(t) || c.reading.Get(t) != "" && c.talk.late.Get(t)
	}
	return h.Div(h.If(shown, func(ctx context.Context) h.Node {
		return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Attr("data-ec", "reading"), h.Span(meta.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
			switch {
			case c.held.Get(t):
				return "Reading is paused"
			case c.talk.late.Get(t):
				return "Getting the voice ready"
			}
			return "Reading aloud"
		})), h.Span(h.If(c.loud.on.Get, c.pauseButton)), c.small(ctx, "Stop reading", c.stopReading))
	}))
}

// ---- Replies that read themselves -----------------------------------------------------------------

// askedHere says that this page has asked for a reply, which comes next, or
// after the one that is being written.
func (c *chatState) askedHere(conv string, waits bool) {
	c.loud.conv = conv
	if waits {
		return
	}
	c.stopReading()
	c.loud.said, c.loud.ended, c.loud.stopped = 0, false, false
	if c.shelf.Peek().aloud() && !c.talk.on {
		warmVoice()
	}
}

// loudOpen is told which chat opens. A reply in another isn't read on.
func (c *chatState) loudOpen(conv string) {
	if c.loud.conv != conv {
		c.loud.conv = ""
		if c.loud.on.Peek() {
			c.stopReading()
		}
	}
}

// loudRead reads out what is new in the reply. done says nothing more comes.
func (c *chatState) loudRead(steps []ChatStep, done bool) {
	l := &c.loud
	if c.talk.on { // Talk reads it, and what is left of it when Talk ends isn't missed
		l.stopped = true
	}
	if l.ended || l.stopped || l.conv == "" || l.conv != c.conv || !canSpeak() || !c.shelf.Peek().aloud() {
		return
	}
	if microphoneOn() { // the owner is saying something: the reply can be read
		c.stopReading()
		return
	}
	text, end := unread(spoken(steps), l.said, done)
	l.said, l.ended = end, done
	turn := l.turn
	over := func() {
		if turn == l.turn && l.ended && l.queued == 0 {
			l.on.Set(false)
			c.reading.Set("")
		}
	}
	if text == "" {
		over()
		return
	}
	l.queued++
	l.on.Set(true)
	c.speak(text, false, func() {
		if turn == l.turn {
			l.queued--
			over()
		}
	})
}

// loudTurn is told of the reply that has ended.
func (c *chatState) loudTurn(t ChatTurn) {
	l := &c.loud
	if t.Status == "stopped" && l.on.Peek() && !l.ended {
		c.stopReading()
	}
	c.loudRead(t.Steps, true)
	if l.on.Peek() {
		c.reading.Set(t.ID)
	}
	l.ended = true
	if len(c.queued.Peek()) > 0 { // the next is on its way, and is read after this one
		l.said, l.ended, l.stopped = 0, false, false
	}
}

// unread is what of a text comes after the first said bytes, up to its last
// whole sentence unless it is done, and where that ends. A text can be shorter
// than what was read of it: after a lost connection it comes again from the
// top.
func unread(all string, said int, done bool) (string, int) {
	if said >= len(all) {
		return "", said
	}
	for said > 0 && !utf8.RuneStart(all[said]) {
		said--
	}
	end := len(all)
	if !done {
		end = said + sentenceEnd(all[said:])
	}
	return strings.TrimSpace(all[said:end]), end
}
