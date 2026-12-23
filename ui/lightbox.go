package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// opener is one Widgets Lightbox for pictures that come and go: a Lightbox
// is made for a fixed list, so each opening makes one for the list it needs.
// Put node on the page once.
type opener struct {
	n    *rx.Signal[int]
	pics []widgets.LightboxImage
	at   int
	from *h.ElRef
}

func newOpener() *opener { return &opener{n: rx.New(0)} }

// show opens pics at index at. from gets the focus back.
func (o *opener) show(pics []widgets.LightboxImage, at int, from *h.ElRef) {
	if len(pics) == 0 {
		return
	}
	o.pics, o.at, o.from = pics, at, from
	o.n.Update(func(n int) int { return n + 1 })
}

func (o *opener) node(context.Context) h.Node {
	// Hidden, so it takes no place in a grid: the viewer is drawn elsewhere.
	// Nothing is drawn before the first opening.
	return h.Div(h.Attr("hidden", ""), h.ForSlice(func(t *rx.Track) []int {
		if n := o.n.Get(t); n > 0 {
			return []int{n}
		}
		return nil
	}, func(n int) int { return n }, nil, func(ctx context.Context, _ rx.Read[int], _ rx.Read[int]) h.Node {
		from := o.from
		l := widgets.NewLightbox(ctx, widgets.LightboxOpts{Images: o.pics, Loop: true, OnToggle: func(open bool) {
			if !open && from != nil && from.IsConnected() {
				from.Focus()
			}
		}})
		return h.Div(h.OnMount(func(context.Context, *h.ElRef) { l.Open(o.at) }), l.Node(ctx))
	}))
}

// link is a picture that opens in the viewer among pics. A click meant for
// a new tab or window is left to the browser.
func (o *opener) link(src string, pics func() ([]widgets.LightboxImage, int), items ...h.Item) h.Node {
	ref := &h.ElRef{}
	return h.A(append([]h.Item{h.Ref(ref), h.Href(src), h.Attr("target", "_blank"), h.Attr("aria-haspopup", "dialog"), openerLink.Sheet(),
		h.OnClick(func(e h.Event) {
			if !plainClick(e) {
				return
			}
			e.PreventDefault()
			l, at := pics()
			o.show(l, at, ref)
		})}, items...)...)
}

func lightboxPic(src, name string) widgets.LightboxImage {
	if name == "" {
		name = "Picture"
	}
	return widgets.LightboxImage{Src: src, Alt: kit.Lit(name)}
}
