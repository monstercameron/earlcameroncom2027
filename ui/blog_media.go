package ui

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Pictures in a post: figures, banners and galleries (see blog/media.go
// for how they are written), and the full-screen viewer every one of them
// opens. The pictures are links to the full-size file, so they still open
// before the client has loaded or without it; once it has, a click opens
// the viewer instead.

// viewer is the full-screen picture viewer for one page: a native modal
// dialog, which traps focus, closes on Escape, hides the page from
// assistive tech while open, and hands focus back to the picture that
// opened it. (Widgets' ImageGallery lightbox crops and can't be opened from
// outside its grid, GoWebFrameWidgets#173; the open state is kept in step
// by hand, GoWebFrameWerks#205.)
type viewer struct {
	pics   *rx.Signal[[]BlogPic]
	at     *rx.Signal[int]
	open   *rx.Signal[bool]
	ref    *h.ElRef
	downX  float64
	downY  float64
	swiped bool
}

func newViewer(pics []BlogPic) *viewer {
	return &viewer{
		pics: rx.NewEqual(pics, func(a, b []BlogPic) bool { return false }),
		at:   rx.New(0), open: rx.New(false), ref: &h.ElRef{},
	}
}

func (v *viewer) show(i int) {
	v.at.Set(i)
	v.open.Set(true)
	v.ref.ShowModal()
}

// step moves through the pictures, wrapping at the ends.
func (v *viewer) step(d int) {
	n := len(v.pics.Peek())
	if n < 2 {
		return
	}
	v.at.Set(((v.at.Peek()+d)%n + n) % n)
}

func (v *viewer) key(e h.Event) {
	switch e.Key() {
	case "ArrowRight":
		v.step(1)
	case "ArrowLeft":
		v.step(-1)
	case "Home":
		v.at.Set(0)
	case "End":
		v.at.Set(max(0, len(v.pics.Peek())-1))
	default:
		return
	}
	e.PreventDefault()
}

// A horizontal swipe on the stage moves to the next or previous picture;
// a plain tap on the space around the picture closes the viewer.
func (v *viewer) down(e h.Event) { v.downX, v.downY, v.swiped = e.ClientX(), e.ClientY(), false }

func (v *viewer) up(e h.Event) {
	dx, dy := e.ClientX()-v.downX, e.ClientY()-v.downY
	if abs(dx) > 48 && abs(dx) > 1.5*abs(dy) {
		v.swiped = true
		if dx < 0 {
			v.step(1)
		} else {
			v.step(-1)
		}
	}
}

func (v *viewer) stageClick(h.Event) {
	if v.swiped {
		v.swiped = false
		return
	}
	v.ref.Close()
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// render is the dialog. Its contents exist only while it is open, so the
// full-size pictures load when asked for and not with the page.
func (v *viewer) render(ctx context.Context) h.Node {
	l := langOf(ctx)
	return h.Dialog(viewerBox.Sheet(), h.Ref(v.ref), h.Attr("data-theme", "dark"), h.Attr("aria-label", t(ctx, "pic.viewer")),
		h.On("close", func(h.Event) { v.open.Set(false) }), h.OnKeyDown(v.key),
		h.If(v.open.Get, func(ctx context.Context) h.Node {
			ctx = withLang(ctx, l)
			return h.Div(viewerFrame.Sheet(),
				h.Div(viewerStage.Sheet(),
					h.On("pointerdown", v.down), h.On("pointerup", v.up), h.On("click", v.stageClick),
					h.Key(v.at.Get, func(ctx context.Context, i int) h.Node { return v.slide(withLang(ctx, l), i) })),
				h.Div(viewerBar.Sheet(),
					h.P(viewerCount.Sheet(), h.Attr("aria-live", "polite"), h.Text(func(tr *rx.Track) string {
						return t(ctx, "pic.of", i18n.Str("n", strconv.Itoa(v.at.Get(tr)+1)), i18n.Str("total", strconv.Itoa(len(v.pics.Get(tr)))))
					})),
					h.Div(viewerActs.Sheet(),
						h.If(func(tr *rx.Track) bool { return len(v.pics.Get(tr)) > 1 }, func(ctx context.Context) h.Node {
							ctx = withLang(ctx, l)
							return h.Fragment(
								kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "pic.prev"), IconOnly: true, Leading: cue("arrow-left"), Variant: kit.Ghost, Shortcut: "ArrowLeft", OnClick: func() { v.step(-1) }}),
								kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "pic.next"), IconOnly: true, Leading: cue("arrow-right"), Variant: kit.Ghost, Shortcut: "ArrowRight", OnClick: func() { v.step(1) }}),
							)
						}),
						kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "pic.close"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, Shortcut: "Escape", OnClick: func() { v.ref.Close() }}),
					),
				),
			)
		}),
	)
}

// slide is one picture at full size with its caption, and its neighbours
// fetched quietly so the next step is instant.
func (v *viewer) slide(ctx context.Context, i int) h.Node {
	pics := v.pics.Peek()
	if i < 0 || i >= len(pics) {
		return h.Fragment()
	}
	p := pics[i]
	fig := []h.Item{viewerFigure.Sheet(), h.Image(p.Src, p.Alt, h.ImageSize(p.W, p.H), h.ImagePriority(), h.ImageItems(viewerImg.Sheet()))}
	if p.Caption != "" {
		fig = append(fig, h.Figcaption(viewerCaption.Sheet(), h.Lang("en"), h.T(p.Caption)))
	}
	// A tap on the picture or its caption keeps the viewer open; a tap on
	// the space around them closes it.
	fig = append(fig, h.On("click", func(e h.Event) { e.StopPropagation() }))
	items := []h.Item{h.Figure(fig...)}
	if n := len(pics); n > 1 {
		for _, j := range []int{(i + 1) % n, (i - 1 + n) % n} {
			if j != i {
				items = append(items, h.Img(h.Src(pics[j].Src), h.Alt(""), h.Attr("hidden", ""), h.Attr("aria-hidden", "true"), h.Attr("decoding", "async")))
			}
		}
	}
	return h.Fragment(items...)
}

// picImage is a picture in the page: the 1200-pixel copy where there is
// one, the full size on screens that want more.
func picImage(p BlogPic, sizes string, items ...h.Item) h.Node {
	opts := []h.ImageOption{h.ImageSize(p.W, p.H), h.ImageItems(items...)}
	if p.Small != "" {
		opts = append(opts, h.ImageWidths(1200, p.W), h.ImageSizes(sizes), h.ImageURLFormatter(func(_ string, w int, _ string) string {
			if w == 1200 {
				return p.Small
			}
			return p.Src
		}))
	}
	src := p.Src
	if p.Small != "" {
		src = p.Small
	}
	return h.Image(src, p.Alt, opts...)
}

// picLink wraps a picture in a link to its full size that opens the
// viewer at index i.
func picLink(ctx context.Context, v *viewer, i int, p BlogPic, items ...h.Item) h.Node {
	label := t(ctx, "pic.openN", i18n.Str("n", strconv.Itoa(i+1)))
	if p.Alt != "" {
		label = t(ctx, "pic.open", i18n.Str("name", p.Alt))
	}
	link := []h.Item{picLinkStyle.Sheet(), h.Href(p.Src), h.Attr("aria-haspopup", "dialog"), h.Attr("aria-label", label),
		h.On("click", func(e h.Event) {
			if e.CtrlKey() || e.MetaKey() || e.ShiftKey() || e.Button() != 0 {
				return // a new tab or window: let the link do it
			}
			e.PreventDefault()
			v.show(i)
		})}
	link = append(link, items...)
	link = append(link, h.Span(picHint.Sheet(), h.Attr("aria-hidden", "true"), cue("expand")(ctx)))
	return h.A(link...)
}

// postBlocks renders a post body. first is the viewer index of the first
// picture in the body (1 when the cover comes before it).
func postBlocks(ctx context.Context, blocks []BlogBlock, v *viewer, first int) h.Node {
	items := []h.Item{proseBox.Sheet()}
	n := first
	for _, b := range blocks {
		if b.Kind == "" {
			// RawHTML needs an element; the wrapper is display: contents
			// (GoWebFrameWerks#206).
			items = append(items, h.Div(proseChunk.Sheet(), h.Attr("data-ec", "prose"), h.Lang("en"), h.RawHTML(sanitize.HTML(b.HTML, proseHTML))))
			continue
		}
		if (b.Kind == "code" && b.Code == nil) || (b.Kind == "video" && b.Video == nil) || (b.Kind == "chart" && b.Chart == nil) ||
			(b.Kind != "code" && b.Kind != "video" && b.Kind != "chart" && len(b.Pics) == 0) {
			continue // a block this page can't draw
		}
		items = append(items, mediaBlock(ctx, b, v, n))
		n += len(b.Pics)
	}
	return h.Div(items...)
}

func mediaBlock(ctx context.Context, b BlogBlock, v *viewer, first int) h.Node {
	switch b.Kind {
	case "code":
		return codeBlock(ctx, b.Code)
	case "video":
		return videoBlock(ctx, b.Video)
	case "chart":
		return chartBlock(ctx, b.Chart)
	case "gallery":
		cells := []h.Item{galleryGrid.Sheet(), h.Attr("data-count", strconv.Itoa(min(len(b.Pics), 5)))}
		for i, p := range b.Pics {
			cells = append(cells, h.Li(galleryCell.Sheet(), picLink(ctx, v, first+i, p, galleryLink.Sheet(), picImage(p, "(min-width: 64rem) 20rem, 50vw", galleryImg.Sheet()))))
		}
		return h.Figure(galleryBox.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", t(ctx, "pic.gallery", i18n.Str("n", strconv.Itoa(len(b.Pics))))),
			h.Ul(cells...))
	case "banner":
		p := b.Pics[0]
		return h.Figure(bannerBox.Sheet(), picLink(ctx, v, first, p, bannerLink.Sheet(), picImage(p, "(min-width: 64rem) 64rem, 100vw", bannerImg.Sheet())), caption(p))
	default:
		p := b.Pics[0]
		return h.Figure(figureBox.Sheet(), picLink(ctx, v, first, p, picImage(p, "(min-width: 64rem) 40rem, 100vw", figureImg.Sheet())), caption(p))
	}
}

func caption(p BlogPic) h.Item {
	if p.Caption == "" {
		return h.Group()
	}
	return h.Figcaption(picCaption.Sheet(), h.Lang("en"), h.T(p.Caption))
}

// viewerPics lists a post's pictures in viewer order: the cover, then the
// body's.
func viewerPics(cover *BlogPic, blocks []BlogBlock) []BlogPic {
	var out []BlogPic
	if cover != nil {
		out = append(out, *cover)
	}
	for _, b := range blocks {
		out = append(out, b.Pics...)
	}
	return out
}
