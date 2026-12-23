package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// keepNote puts what is selected into the owner's document of notes.
func (c *chatState) keepNote() {
	do(c, ChatEdit, ChatEditIn{Do: "note", ID: c.conv, Value: c.picked.Peek()}, func(struct{}) {
		c.picked.Set("")
		c.reloadShelf()
		c.say("Kept in your document “Notes”, under Canvases.")
	})
}

// ---- Showing how something is done -----------------------------------------------------------------

// Glimmer can learn a way of working by watching: the owner does it on their
// screen and says what they are doing. Pictures of the screen, one whenever
// it has changed, and the words go to a chat that makes a skill of them.

const (
	showMost = 24 // pictures; when there are more, every other one goes
	showAsk  = "I have just shown you how I do something, so that you can do it too. The pictures are what was on my screen, in order, and each is named by the minute and second it was taken at.%s Work out what I was after, the steps, and why I do them that way. If a step isn't clear, ask me first. Then save it as a skill with save_skill: when to use it, what is needed, the steps in general terms and not only for this one case, and how to check the result. Leave out anything private that was on the screen and isn't part of the work."
	showSaid = " Said.txt is what I said meanwhile, with its times; a speech recogniser wrote it down, so put right what it misheard."
)

type shown struct {
	at  float64
	pic rpc.MultipartFile
}

type showing struct {
	on   *rx.Signal[bool]
	n    *rx.Signal[int] // pictures so far
	now  *rx.Signal[string]
	eye  *eye
	pics []shown
	last []byte
	said strings.Builder
	from time.Time
	gap  time.Duration
	turn int // which showing this is

	lost *rx.Signal[bool] // it is over, and couldn't be sent
	sent []string         // the files of it that are there

	hears bool   // somebody listens
	then  func() // once the last words are there
}

func newShowing() *showing {
	return &showing{on: rx.New(false), n: rx.New(0), now: rx.New(""), lost: rx.New(false)}
}

func (c *chatState) showHow() {
	s := c.shows
	if s.on.Peek() {
		return
	}
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		e, err := openEye(ctx, true, false, func() { // the browser's own button to stop
			if s.on.Peek() {
				c.endShow(true)
			}
		})
		if err != nil {
			c.fail(err)
			return
		}
		s.turn++
		s.eye, s.pics, s.sent, s.last, s.from, s.gap = e, nil, nil, nil, time.Now(), 2*time.Second
		s.lost.Set(false)
		s.said.Reset()
		s.n.Set(0)
		s.now.Set("")
		s.on.Set(true)
		c.newChat()
		s.hears, s.then = canListen(), nil
		if turn := s.turn; s.hears {
			listen(hearing{Who: "show", Lang: c.myLang(), Said: func(p string) {
				if s.turn == turn {
					fmt.Fprintf(&s.said, "[%s] %s\n", lapse(time.Since(s.from).Seconds()), p)
				}
			}, Heard: func(all string) {
				w := strings.Fields(all)
				s.now.Set(strings.Join(w[max(0, len(w)-16):], " "))
			}, Done: func(string) {
				if s.turn != turn {
					return
				}
				s.hears = false
				if then := s.then; then != nil {
					s.then = nil
					then()
				}
			}})
		}
		c.watchShow(ctx, s.turn)
	})
}

// watchShow takes a picture now and then, if anything has changed.
func (c *chatState) watchShow(ctx context.Context, turn int) {
	s := c.shows
	for s.on.Peek() && s.turn == turn {
		if now, changed := s.eye.glance(s.last); changed {
			s.last = now
			if pic, err := s.eye.snap(ctx); err == nil && s.on.Peek() && s.turn == turn {
				s.pics = append(s.pics, shown{time.Since(s.from).Seconds(), pic})
				if len(s.pics) > showMost {
					kept := s.pics[:0]
					for i, p := range s.pics {
						if i%2 == 0 || i == len(s.pics)-1 {
							kept = append(kept, p)
						}
					}
					s.pics, s.gap = kept, s.gap*2
				}
				s.n.Set(len(s.pics))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.gap):
		}
	}
}

func (c *chatState) endShow(use bool) {
	s := c.shows
	if !s.on.Peek() {
		return
	}
	s.on.Set(false)
	s.eye.close()
	s.eye = nil
	if !use {
		s.pics = nil
		s.turn++
		stopListening()
		return
	}
	if len(s.pics) == 0 {
		c.say("Nothing was on the screen yet.")
		s.turn++
		stopListening()
		return
	}
	if s.hears { // the last words are still on their way
		s.then = c.sendShow
		stopListening()
		return
	}
	c.sendShow()
}

// sendShow sends what was shown. If that fails it is kept, and goes on from
// where it stopped when it is tried again.
func (c *chatState) sendShow() {
	s := c.shows
	pics, said, turn := s.pics, strings.TrimSpace(s.said.String()), s.turn
	s.lost.Set(false)
	c.problem.Set("")
	lost := func() {
		if s.turn == turn && !s.on.Peek() {
			s.lost.Set(true)
		}
	}
	c.upload.Update(func(n int) int { return n + 1 })
	app.Go(c.ctx, func(ctx context.Context) {
		sent := s.sent
		put := func(n int, f func() rpc.MultipartFile) bool {
			if n < len(sent) {
				return true
			}
			for try := 0; ; try++ {
				v, err := ChatAttach.Call(ctx, f(), nil, nil)
				if err == nil {
					sent = append(sent, v.ID)
					return true
				}
				if try == 2 || ctx.Err() != nil {
					c.fail(err)
					return false
				}
				time.Sleep(time.Second)
			}
		}
		ok := true
		for i, p := range pics {
			p.pic.Filename = "Screen " + strings.ReplaceAll(lapse(p.at), ":", ".") + ".jpg"
			ok = ok && put(i, func() rpc.MultipartFile { return p.pic })
		}
		more := ""
		if said != "" {
			more = showSaid
			ok = ok && put(len(pics), func() rpc.MultipartFile {
				return rpc.MultipartFile{Field: "file", Filename: "Said.txt", ContentType: "text/plain", Size: int64(len(said)), Body: strings.NewReader(said)}
			})
		}
		c.upload.Update(func(n int) int { return n - 1 })
		if s.turn == turn {
			s.sent = sent
		}
		if !ok {
			lost()
			return
		}
		if c.conv != "" { // the owner has looked at another chat meanwhile
			c.newChat()
			for i := 0; i < 40 && c.conv != ""; i++ {
				time.Sleep(50 * time.Millisecond)
			}
		}
		if c.conv != "" {
			lost()
			return
		}
		c.send(ChatSendIn{Text: fmt.Sprintf(showAsk, more), Files: sent}, func() {
			if s.turn == turn {
				s.pics, s.sent = nil, nil
			}
		}, lost)
	})
}

// unsentShow offers to send what was shown again.
func (c *chatState) unsentShow(ctx context.Context) h.Node {
	s := c.shows
	return h.Div(h.If(s.lost.Get, func(ctx context.Context) h.Node {
		return h.Section(chatVoice.Sheet(), h.Attr("aria-label", "What you showed"), h.Attr("data-ec", "unsent"),
			h.P(h.Attr("role", "status"), h.T("What you showed Glimmer hasn't been sent: "+count(len(s.pics), "picture")+". It is kept until this page is closed.")),
			h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Send it again"), OnClick: c.sendShow, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
				c.small(ctx, "Throw it away", func() {
					s.pics, s.sent = nil, nil
					s.lost.Set(false)
				})))
	}))
}

func (c *chatState) showPanel(ctx context.Context) h.Node {
	s := c.shows
	return h.Div(h.If(s.on.Get, func(ctx context.Context) h.Node {
		tick := seconds(ctx)
		return h.Section(chatVoice.Sheet(), h.Attr("aria-label", "Showing Glimmer how"), h.Attr("data-ec", "show"),
			h.P(chatNaming.Sheet(), h.Attr("data-busy", "yes"), signature(ctx), h.Span(h.Attr("role", "status"), h.T("Watching your screen")),
				h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string {
					tick.Get(t)
					return lapse(time.Since(s.from).Seconds()) + ", " + count(s.n.Get(t), "picture")
				}))),
			h.P(chatVoiceText.Sheet(), h.Text(s.now.Get)),
			h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Make a skill of it"), OnClick: func() { c.endShow(true) }, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
				c.small(ctx, "Throw it away", func() { c.endShow(false) })),
			h.P(meta.Sheet(), h.T("Do it as you always do, and say what you are doing and why. Pictures of the screen are taken when it changes; close what Glimmer shouldn't see.")))
	}))
}
