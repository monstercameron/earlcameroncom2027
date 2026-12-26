package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Finding words in the open chat. The browser's own find sees only the
// messages that are drawn, so the server looks through all of them, and the
// page goes to one match after another.

type finder struct {
	open *rx.Signal[bool]
	word *rx.Signal[string]
	hits *rx.Signal[[]ChatWordHit]
	done *rx.Signal[bool] // an answer has come for the word
	at   *rx.Signal[int]
	n    int // counts questions, so a slow answer can't replace a newer one
	goes int // likewise for going to a match
	box  *h.ElRef
}

func newFinder() *finder {
	return &finder{open: rx.New(false), word: rx.New(""), hits: rx.NewEqual([]ChatWordHit{}, never), done: rx.New(false), at: rx.New(0), box: &h.ElRef{}}
}

func (f *finder) total(t *rx.Track) (n int) {
	for _, v := range f.hits.Get(t) {
		n += v.N
	}
	return n
}

// find is the match with that number: its message, and which one in it.
func (f *finder) find(at int) (id string, k int) {
	for _, v := range f.hits.Peek() {
		if at < v.N {
			return v.ID, at
		}
		at -= v.N
	}
	return "", 0
}

func (c *chatState) findHere() {
	if c.conv == "" {
		return
	}
	c.nav("view", "")
	c.seeks.open.Set(true)
	rx.After(c.ctx, 80*time.Millisecond, func() { c.seeks.box.Focus() })
}

func (c *chatState) endFind() {
	f := c.seeks
	f.n++
	f.goes++
	f.open.Set(false)
	f.word.Set("")
	f.hits.Set([]ChatWordHit{})
	lightUp("", "", 0, false)
	c.box.Focus()
}

// lookFor asks for the matches once the typing pauses.
func (c *chatState) lookFor() {
	f := c.seeks
	f.n++
	mine, conv := f.n, c.conv
	f.done.Set(false)
	rx.After(c.ctx, 180*time.Millisecond, func() {
		if mine != f.n {
			return
		}
		word := strings.TrimSpace(f.word.Peek())
		if word == "" {
			f.hits.Set([]ChatWordHit{})
			lightUp("", "", 0, false)
			return
		}
		app.Go(c.ctx, func(ctx context.Context) {
			l, err := ChatWords.Call(ctx, ChatWordIn{Conv: conv, Text: word})
			if mine != f.n {
				return
			}
			if err != nil {
				c.fail(err)
				return
			}
			f.hits.Set(l)
			f.at.Set(0)
			f.done.Set(true)
			c.toMatch()
		})
	})
}

func (c *chatState) nextMatch(by int) {
	f := c.seeks
	if n := f.total(rx.Untracked()); n > 0 {
		f.at.Set((f.at.Peek() + by + n) % n)
		c.toMatch()
	}
}

// toMatch goes to the match in turn. Its message may have to be fetched and
// drawn first.
func (c *chatState) toMatch() {
	f := c.seeks
	f.goes++
	mine, word := f.goes, strings.TrimSpace(f.word.Peek())
	id, k := f.find(f.at.Peek())
	if id == "" {
		lightUp(word, "", 0, false)
		return
	}
	c.follow = false
	if lightUp(word, id, k, true) {
		return
	}
	c.told.reveal(c.ctx, id)
	var try func(int)
	try = func(left int) {
		rx.After(c.ctx, 60*time.Millisecond, func() {
			if mine == f.goes && !lightUp(word, id, k, true) && left > 0 {
				try(left - 1)
			}
		})
	}
	try(50)
}

// relight marks the matches in messages that have been drawn since.
func (c *chatState) relight() {
	f := c.seeks
	if !f.open.Peek() || len(f.hits.Peek()) == 0 {
		return
	}
	mine := f.goes
	rx.After(c.ctx, 200*time.Millisecond, func() {
		if mine == f.goes && f.open.Peek() {
			id, k := f.find(f.at.Peek())
			lightUp(strings.TrimSpace(f.word.Peek()), id, k, false)
		}
	})
}

func (c *chatState) findBar(ctx context.Context) h.Node {
	f := c.seeks
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { // it belongs to one chat
		if c.rc.Query(t, "c") != c.conv || c.rc.Query(t, "view") != "" {
			if f.open.Peek() {
				f.open.Set(false)
				lightUp("", "", 0, false)
			}
		}
	})
	return h.Div(h.If(f.open.Get, func(ctx context.Context) h.Node {
		none := func(t *rx.Track) bool { return f.total(t) == 0 }
		step := func(label string, by int) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, OnClick: func() { c.nextMatch(by) }, Common: kit.Common{Size: kit.SizeSm, Disabled: none}})
		}
		return h.Search(chatSeek.Sheet(), h.Attr("data-ec", "seek"), h.Attr("aria-label", "Find in this chat"),
			h.Div(chatSeekBox.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Find in this chat"), HideLabel: true, Name: "find", Kind: kit.KindSearch, Value: f.word, Placeholder: kit.Lit("Find in this chat"), OnInput: func(string) { c.lookFor() },
				Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Ref(f.box), h.OnKeyDown(func(e h.Event) {
					switch {
					case e.Key() == "Enter" && !e.IsComposing():
						e.PreventDefault()
						if e.ShiftKey() {
							c.nextMatch(-1)
						} else {
							c.nextMatch(1)
						}
					case e.Key() == "Escape":
						e.PreventDefault()
						c.endFind()
					}
				})}}})),
			h.Span(meta.Sheet(), h.Attr("role", "status"), h.Attr("data-ec", "seek-count"), h.Text(func(t *rx.Track) string {
				n := f.total(t)
				switch {
				case strings.TrimSpace(f.word.Get(t)) == "" || !f.done.Get(t) && n == 0:
					return ""
				case n == 0:
					return "Not found"
				}
				return strconv.Itoa(f.at.Get(t)+1) + " of " + strconv.Itoa(n)
			})),
			step("Previous", -1), step("Next", 1), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Close"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, OnClick: c.endFind, Common: kit.Common{Size: kit.SizeSm}}))
	}))
}

var (
	chatSeek = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs); inline-size: min(100% - 2rem, 44rem); margin-inline: auto; padding-block: var(--fw-space-xs)",
		"inline-size: calc(100% - 1rem)")
	chatSeekBox = sheet("flex: 1 1 8rem; min-inline-size: 0")

	// The marks are drawn over the text, so the messages stay as they are.
	seekGlobals = []css.GlobalRule{
		css.Global(css.LayerBaseState, "::highlight(ec-find)", css.Decls("background-color: "+yellow+"; color: #14181A")),
		css.Global(css.LayerBaseState, "::highlight(ec-find-now)", css.Decls("background-color: #2B50C8; color: #FFFFFF")),
	}
)
