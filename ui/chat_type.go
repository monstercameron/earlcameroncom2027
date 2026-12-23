package ui

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Finishing the message being typed: the rest of what is likely meant stands
// in grey after the words, and Tab takes it. The guess is asked for apart
// from the conversation, and leaves nothing in it.

type ghost struct {
	rest *rx.Signal[string] // what is shown after the draft
	all  string             // the whole message it was guessed to be
	conv string             // where that was
	shut string             // the draft it was dismissed at
	turn int
	busy bool // a guess is being made
}

func newGhost() *ghost { return &ghost{rest: rx.New(""), shut: "\x00"} }

// restIn is what a whole message adds to what has been typed.
func restIn(whole, typed string) string {
	w, t := []rune(whole), []rune(typed)
	if len(w) > len(t) && strings.EqualFold(string(w[:len(t)]), typed) {
		return string(w[len(t):])
	}
	return ""
}

// lastOf is the end of a long draft, from the start of a word.
func lastOf(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	_, s, _ = strings.Cut(string(r[len(r)-most:]), " ")
	return s
}

// guess runs again whenever the draft or the conversation changes.
func (c *chatState) guess(t *rx.Track) {
	g, d, ideas := c.ghost, c.draft.Get(t), c.nextIdeas(t)
	live, said := c.live.Get(t), len(c.turns.Get(t)) > 0
	off := c.shelf.Get(t).Prefs.Look["complete"] == "off"
	g.turn++
	turn := g.turn
	if g.conv != c.conv || live {
		g.all, g.conv = "", c.conv
	}
	show := func(all string) bool {
		rest := restIn(all, d)
		if rest != "" {
			g.all = all
		}
		g.rest.Set(rest)
		return rest != ""
	}
	mark, _, _ := asking(d)
	switch words := strings.TrimSpace(d); {
	case off || live || d == g.shut || mark != "" || d == "" && !said || strings.HasSuffix(d, "\n") || strings.Count(d, "\n") > 7 || len(d) > 3000:
		g.rest.Set("")
		return
	case d == "" && len(ideas) > 0:
		show(ideas[0])
		return
	case show(g.all):
		return
	case d != "" && len([]rune(words)) < 3 || words != "" && strings.ContainsAny(words[len(words)-1:], ".?!:;"):
		g.rest.Set("")
		return
	}
	for _, s := range ideas {
		if show(s) {
			return
		}
	}
	g.rest.Set("")
	pause := 350 * time.Millisecond
	if d == "" {
		pause = 1200 * time.Millisecond // a chat only looked at needs no guess
	}
	conv := c.conv
	rx.After(c.ctx, pause, func() {
		if turn != g.turn || conv != c.conv || g.busy || !boxAtEnd() {
			return
		}
		g.busy = true
		app.Go(c.ctx, func(ctx context.Context) {
			rest, _ := ChatComplete.Call(ctx, ChatTyped{Conv: conv, Text: lastOf(d, 300)}) // one that fails isn't worth a word
			g.busy = false
			if conv != c.conv {
				return
			}
			if rest != "" {
				g.all = d + rest
			}
			// They may have typed on: the guess may still fit, or else there's
			// another to make.
			if now := c.draft.Peek(); now != d || rest != "" {
				c.guess(rx.Untracked())
			}
		})
	})
}

// takeGhost puts the guess in the message: all of it, or its next word.
func (c *chatState) takeGhost(word bool) {
	rest := c.ghost.rest.Peek()
	if word {
		n := len(rest) - len(strings.TrimLeft(rest, " "))
		if i := strings.IndexByte(rest[n:], ' '); i >= 0 {
			rest = rest[:n+i]
		}
	}
	c.draft.Set(c.draft.Peek() + rest)
	c.box.Focus()
	rx.After(c.ctx, 0, boxToEnd)
}

// ghostKey is Tab, the right arrow and Escape while there is a guess.
func (c *chatState) ghostKey(e h.Event) bool {
	if c.ghost.rest.Peek() == "" || e.IsComposing() || e.ShiftKey() || e.CtrlKey() || e.AltKey() || e.MetaKey() {
		return false
	}
	switch k := e.Key(); {
	case k == "Escape":
		c.ghost.shut = c.draft.Peek()
		c.ghost.rest.Set("")
	case (k == "Tab" || k == "ArrowRight") && boxAtEnd():
		c.takeGhost(k == "ArrowRight")
	default:
		return false
	}
	e.PreventDefault()
	return true
}

const ghostID = "chat-guess"

// typing is the message box with the guess in it.
func (c *chatState) typing(field h.Node) h.Node {
	on := func(t *rx.Track) bool { return c.ghost.rest.Get(t) != "" }
	return h.Div(chatTyping.Sheet(), h.Attr("data-ec", "typing"), h.BindAttr("data-guess", func(t *rx.Track) string {
		if on(t) {
			return "on"
		}
		return ""
	}), field,
		h.Span(ds.SrOnly, h.ID(ghostID), h.Text(func(t *rx.Track) string {
			if rest := c.ghost.rest.Get(t); rest != "" {
				return "Suggestion: " + strings.TrimSpace(rest) + ". Tab takes it, Escape dismisses it."
			}
			return ""
		})),
		h.Div(chatOut.Sheet(), h.If(on, func(ctx context.Context) h.Node {
			return h.Div(chatGuess.Sheet(), h.Attr("aria-hidden", "true"), h.Span(chatGuessGap.Sheet(), h.Text(c.draft.Get)), h.Span(h.Attr("data-ec", "guess"), h.Text(c.ghost.rest.Get)),
				h.T(" "), h.Button(chatGuessKey.Sheet(), h.Attr("type", "button"), h.TabIndex(-1), h.OnClick(func(h.Event) { c.takeGhost(false) }), h.T(map[bool]string{true: "Use", false: "Tab"}[touchOnly()])))
		})))
}

func (c *chatState) guessSwitch(ctx context.Context) h.Node {
	return kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Finish my messages as I type; Tab takes the suggestion"), On: c.asSaved(ctx, func(p ChatPrefs) bool { return p.Look["complete"] != "off" }), OnChange: func(on bool) {
		c.prefs(func(p *ChatPrefs) { p.Look["complete"] = map[bool]string{true: "", false: "off"}[on] }, "")
	}})
}
