package ui

import (
	"context"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Talking with Glimmer: what is said becomes a message, and the reply is read
// out, sentence by sentence, as it is written.

type voice struct {
	on     bool
	state  *rx.Signal[string] // "" when closed, else listening, waiting, speaking or paused
	heard  *rx.Signal[string]
	push   *rx.Signal[bool] // the owner says when a message is done
	timer  int
	said   int  // how much of the running reply has been read out
	ended  bool // the reply is complete
	queued int  // stretches of speech still to finish

	reading string             // what has been read out of this reply
	conv    string             // the chat that is talked in
	seen    string             // the last reply that was read out, or needn't be
	cut     bool               // the owner spoke over the reply that is being written
	news    []ChatTurn         // came by themselves, such as reports, and wait for a pause
	skip    string             // what the microphone heard before the owner spoke
	kept    string             // was said, and couldn't be sent
	sees    *rx.Signal[string] // camera or screen, when a picture goes with each message
	eye     *eye
	pane    *h.ElRef
	late    *rx.Signal[bool] // the voice is a while in coming
}

func newVoice() *voice {
	return &voice{state: rx.New(""), heard: rx.New(""), push: rx.New(false), sees: rx.New(""), pane: &h.ElRef{}, late: rx.New(false)}
}

// How long a silence ends a spoken message.
const voicePause = 1700 * time.Millisecond

func (c *chatState) startVoice() {
	v := c.talk
	if c.hearing.Peek() {
		stopListening()
	}
	v.on = true
	v.said, v.ended, v.queued, v.cut, v.kept = 0, true, 0, false, ""
	v.conv, v.seen, v.news = c.conv, c.lastTurn(), nil
	c.voiceListen()
}

func (c *chatState) lastTurn() string {
	if l := c.turns.Peek(); len(l) > 0 {
		return l[len(l)-1].ID
	}
	return ""
}

// voiceTurn reads out the rest of a reply that has ended. One that nobody
// asked for just now, such as the report of work done meanwhile, waits until
// the owner pauses.
func (c *chatState) voiceTurn(t ChatTurn) {
	v := c.talk
	if !v.on || t.ID == v.seen {
		return
	}
	asked := !v.ended
	v.seen = t.ID
	switch {
	case v.cut:
		v.cut = false
	case asked:
		v.conv = c.conv
		c.voiceRead(t.Steps, true)
	case v.conv != c.conv: // the owner went to another chat
		v.conv = c.conv
	case t.Status == "done":
		v.news = append(v.news, t)
		if s := v.state.Peek(); s == "listening" && v.heard.Peek() == "" || s == "paused" {
			c.voiceNews()
		}
	}
}

// voiceNews reads out what came by itself, and says whether there was any.
func (c *chatState) voiceNews() bool {
	v := c.talk
	if len(v.news) == 0 {
		return false
	}
	t := v.news[0]
	v.news = v.news[1:]
	stopListening()
	v.said, v.ended, v.reading = 0, false, ""
	v.state.Set("waiting")
	c.voiceRead(t.Steps, true)
	return true
}

func (c *chatState) endVoice() {
	v := c.talk
	v.on = false
	c.voiceSee("")
	v.state.Set("")
	v.heard.Set("")
	stopListening()
	hush()
	c.box.Focus()
}

func (c *chatState) voiceListen() {
	v := c.talk
	if !v.on {
		return
	}
	v.heard.Set(v.kept)
	v.skip = ""
	v.state.Set("listening")
	c.voiceOpen(90 * time.Second)
}

// voiceOpen opens the microphone. While Glimmer speaks it listens for being
// interrupted.
func (c *chatState) voiceOpen(quiet time.Duration) {
	v := c.talk
	listen(hearing{Who: "voice", Lang: c.myLang(), Quiet: quiet, Heard: func(heard string) {
		if v.state.Peek() == "speaking" {
			words := overheard(heard, v.reading)
			if words == "" {
				return
			}
			v.skip = strings.TrimSuffix(heard, words)
			v.state.Set("listening") // first, or the end of the reading would start listening afresh
			c.voiceQuiet()
		}
		if v.state.Peek() != "listening" {
			return
		}
		v.heard.Set(strings.TrimSpace(v.kept + " " + strings.TrimSpace(strings.TrimPrefix(heard, v.skip))))
		v.timer++
		n := v.timer
		rx.After(c.ctx, voicePause, func() {
			if n == v.timer && !v.push.Peek() {
				c.voiceSend()
			}
		})
	}, Done: func(problem string) {
		if !v.on || v.state.Peek() != "listening" {
			return
		}
		if problem != "" {
			if s := v.heard.Peek(); s != "" { // what was said isn't lost
				c.draft.Set(strings.TrimSpace(strings.TrimSpace(c.draft.Peek()) + " " + s))
			}
			c.problem.Set(problem)
			c.endVoice()
			return
		}
		if v.heard.Peek() != v.kept && !v.push.Peek() { // the browser decided it was over
			c.voiceSend()
			return
		}
		v.kept = v.heard.Peek() // goes on from here
		v.state.Set("paused")
	}})
}

// voiceQuiet stops the reading, and the reply if it is still being written.
func (c *chatState) voiceQuiet() {
	v := c.talk
	hush()
	v.queued = 0
	if c.live.Peek() && !v.ended { // one that isn't read out, such as a report, goes on
		v.cut = true
		do(c, ChatStop, c.conv, nil)
	}
	v.ended = true
}

// voiceSee shows Glimmer the camera or the screen while talking, or
// nothing.
func (c *chatState) voiceSee(what string) {
	v := c.talk
	if v.eye != nil {
		v.eye.close()
		v.eye = nil
	}
	v.sees.Set(what)
	if what == "" {
		return
	}
	app.Go(c.ctx, func(ctx context.Context) {
		e, err := openEye(ctx, what == "screen", false, func() { c.voiceSee("") })
		if err != nil {
			c.problem.Set(err.Error())
			v.sees.Set("")
			return
		}
		if !v.on || v.sees.Peek() != what {
			e.close()
			return
		}
		v.eye = e
		e.show(v.pane)
	})
}

// voiceSend sends what has been heard.
func (c *chatState) voiceSend() {
	v := c.talk
	text := strings.TrimSpace(v.heard.Peek())
	if s := v.state.Peek(); !v.on || s != "listening" && s != "paused" || text == "" {
		return
	}
	if c.live.Peek() || c.sending { // the reply that was interrupted is still ending
		rx.After(c.ctx, 300*time.Millisecond, c.voiceSend)
		return
	}
	v.state.Set("waiting")
	stopListening()
	warmVoice()
	parent := c.lastTurn()
	v.said, v.ended, v.reading, v.cut, v.kept = 0, false, "", false, ""
	in := ChatSendIn{Parent: parent, Text: text, Hint: "voice"}
	lost := func() { // what was said stays, to be sent again
		if v.on && v.state.Peek() == "waiting" {
			v.ended, v.kept = true, text
			c.voiceListen()
		}
	}
	if v.eye == nil {
		c.send(in, nil, lost)
		return
	}
	name := map[string]string{"screen": "Screen.jpg", "camera": "Camera.jpg"}[v.sees.Peek()]
	c.look(v.eye, name, func(f ChatFile, ok bool) {
		if ok {
			in.Files = []string{f.ID}
		}
		c.send(in, nil, lost)
	})
}

// voiceHush stops the reading, and listens again.
func (c *chatState) voiceHush() {
	c.voiceQuiet()
	c.voiceListen()
}

var (
	tagRE  = regexp.MustCompile(`<[^>]*>`)
	codeRE = regexp.MustCompile(`(?s)<figure data-md="code".*?</figure>|<svg.*?</svg>`)
)

// spoken is what a reply says so far, for reading out.
func spoken(steps []ChatStep) string {
	var b strings.Builder
	for _, s := range steps {
		if s.Kind != "text" {
			continue
		}
		for _, k := range s.Blocks {
			k = codeRE.ReplaceAllString(k, " (There is code on the screen.) ")
			k = strings.ReplaceAll(k, "</li>", ". ")
			b.WriteString(strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(k, ""))) + "\n")
		}
	}
	return b.String()
}

// sentenceEnd is where the last whole sentence of s ends, or 0.
func sentenceEnd(s string) int {
	end := 0
	for i := 0; i+1 < len(s); i++ {
		if strings.IndexByte(".!?:\n", s[i]) >= 0 && (s[i+1] == ' ' || s[i+1] == '\n') || s[i] == '\n' {
			end = i + 1
		}
	}
	return end
}

// voiceRead reads out what is new in a reply. done says nothing more comes.
func (c *chatState) voiceRead(steps []ChatStep, done bool) {
	v := c.talk
	if !v.on || v.ended {
		return
	}
	text, end := unread(spoken(steps), v.said, done)
	v.said = end
	next := func() {
		if v.on && v.ended && v.queued == 0 && v.state.Peek() != "listening" && !c.voiceNews() {
			c.voiceListen()
		}
	}
	v.ended = done
	if text != "" {
		v.queued++
		v.reading += " " + text
		if v.state.Peek() != "speaking" {
			v.state.Set("speaking")
			if c.shelf.Peek().Prefs.Look["barge"] != "off" {
				c.voiceOpen(0)
			}
		}
		c.speak(text, false, func() {
			v.queued = max(0, v.queued-1)
			next()
		})
	}
	if done {
		next()
	}
}

// speak reads text out in the voice the owner chose for its language.
func (c *chatState) speak(text string, fresh bool, done func()) {
	look := c.shelf.Peek().Prefs.Look
	rate, err := strconv.ParseFloat(look["speed"], 64)
	if err != nil {
		rate = 1
	}
	lang := tongue(text)
	if lang == "" && c.talk.reading != "" {
		lang = tongue(c.talk.reading)
	}
	voice := look["voice"]
	if v := look["voice:"+lang]; lang != "" && v != "" {
		voice = v
	}
	speak(respell(text, look["say"]), voice, lang, rate, fresh, done)
}

var chatPeep = sheet("display: block; inline-size: 9rem; aspect-ratio: 4 / 3; object-fit: contain; background: black; border-radius: var(--fw-radius-sm)")

func (c *chatState) voiceEye(ctx context.Context, label, what string) h.Node {
	on := func(t *rx.Track) bool { return c.talk.sees.Get(t) == what }
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Pressed: on, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
		if on(rx.Untracked()) {
			c.voiceSee("")
		} else {
			c.voiceSee(what)
		}
	}})
}

func (c *chatState) voicePanel(ctx context.Context) h.Node {
	v := c.talk
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if steps := c.steps.Get(t); c.live.Get(t) {
			c.voiceRead(steps, false)
			c.loudRead(steps, false)
		}
	})
	return h.Div(h.If(func(t *rx.Track) bool { return v.state.Get(t) != "" }, func(ctx context.Context) h.Node {
		return h.Section(chatVoice.Sheet(), h.Attr("aria-label", "Talking with Glimmer"), h.Attr("data-ec", "voice"),
			h.P(chatNaming.Sheet(), h.Attr("role", "status"), h.BindAttr("data-busy", func(t *rx.Track) string {
				if v.state.Get(t) != "paused" {
					return "yes"
				}
				return ""
			}), signature(ctx), h.Span(h.Text(func(t *rx.Track) string {
				switch v.state.Get(t) {
				case "listening":
					return "Listening"
				case "waiting":
					return "Thinking"
				case "speaking":
					if v.late.Get(t) {
						return "Getting my voice ready"
					}
					return "Speaking"
				}
				return "Paused"
			}))),
			h.P(chatVoiceText.Sheet(), h.Text(v.heard.Get)),
			h.Div(h.If(func(t *rx.Track) bool { return v.sees.Get(t) != "" }, func(ctx context.Context) h.Node {
				return h.Video(chatPeep.Sheet(), h.Ref(v.pane), h.Attr("aria-label", "What Glimmer is shown with each message"))
			})),
			h.Div(chatActs.Sheet(),
				h.Div(h.Key(v.state.Get, func(ctx context.Context, s string) h.Node {
					switch s {
					case "listening":
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Send what I said"), OnClick: c.voiceSend, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}, Disabled: func(t *rx.Track) bool { return v.heard.Get(t) == "" }}})
					case "paused":
						return h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Listen"), OnClick: c.voiceListen, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
							h.WhenItem(v.kept != "", c.small(ctx, "Send what I said", c.voiceSend)))
					}
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Interrupt"), Variant: kit.Secondary, OnClick: c.voiceHush, Common: kit.Common{Size: kit.SizeSm}})
				})),
				kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Wait until I press Send"), On: v.push}),
				h.WhenItem(canSee(false), c.voiceEye(ctx, "Camera", "camera")), h.WhenItem(canSee(true), c.voiceEye(ctx, "Screen", "screen")),
				c.small(ctx, "End", c.endVoice)))
	}))
}
