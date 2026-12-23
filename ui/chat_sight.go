package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The camera and the screen: one picture for a message, or one with each
// thing said while talking.

// takePicture shows what the camera sees, until a picture is taken.
func (c *chatState) takePicture() {
	c.pop.show("Take a photo", func(ctx context.Context) h.Node {
		front, wrong, on, busy := rx.New(false), rx.New(""), rx.New(false), rx.New(false)
		ref := &h.ElRef{}
		var e *eye
		n := 0
		shut := func() {
			if n++; e != nil {
				e.close()
				e = nil
			}
			on.Set(false)
		}
		start := func() {
			shut()
			mine := n
			wrong.Set("")
			app.Go(c.ctx, func(ctx context.Context) {
				v, err := openEye(ctx, false, front.Peek(), shut)
				if mine != n { // closed, or turned round, meanwhile
					if err == nil {
						v.close()
					}
					return
				}
				if err != nil {
					wrong.Set(err.Error())
					return
				}
				e = v
				e.show(ref)
				on.Set(true)
			})
		}
		rx.OnCleanup(ctx, shut)
		return h.Div(chatForm.Sheet(), h.Attr("data-ec", "camera"), h.OnMount(func(context.Context, *h.ElRef) { start() }),
			h.P(chatWrong.Sheet(), h.Attr("role", "alert"), h.Text(wrong.Get)),
			h.Video(chatEye.Sheet(), h.Ref(ref), h.Attr("aria-label", "What the camera sees")),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Take the photo"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}, Disabled: func(t *rx.Track) bool { return !on.Get(t) || busy.Get(t) }}, OnClick: func() {
				busy.Set(true)
				c.look(e, "Photo.jpg", func(f ChatFile, ok bool) {
					if busy.Set(false); ok {
						c.addFile(f)
						c.pop.open.Set(false)
					}
				})
			}}), c.small(ctx, "Turn the camera round", func() { front.Set(!front.Peek()); start() })))
	})
}

// takeScreen asks what to show, and attaches a picture of it.
func (c *chatState) takeScreen() {
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		e, err := openEye(ctx, true, false, nil)
		if err != nil {
			c.say(err.Error())
			return
		}
		c.look(e, "Screen.jpg", func(f ChatFile, ok bool) {
			if e.close(); ok {
				c.addFile(f)
				c.box.Focus()
			}
		})
	})
}

// look attaches a picture of what e sees now.
func (c *chatState) look(e *eye, name string, fn func(ChatFile, bool)) {
	if e == nil {
		fn(ChatFile{}, false)
		return
	}
	app.Go(c.ctx, func(ctx context.Context) {
		mf, err := e.snap(ctx)
		if err != nil {
			c.problem.Set(err.Error())
			fn(ChatFile{}, false)
			return
		}
		mf.Filename = name
		v, err := ChatAttach.Call(ctx, mf, nil, nil)
		if err != nil {
			c.fail(err)
		}
		fn(v, err == nil)
	})
}

var chatEye = sheet("display: block; inline-size: 100%; max-block-size: 60dvh; aspect-ratio: 4 / 3; object-fit: contain; background: black; border-radius: var(--fw-radius-md)")
