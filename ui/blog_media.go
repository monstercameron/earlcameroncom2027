package ui

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Pictures in a post: figures, banners and galleries (see blog/media.go
// for how they are written). The cover, figures and banners open one
// Widgets Lightbox per page. A gallery is a Widgets ImageGallery, which
// brings a viewer of its own for its pictures.

func newLightbox(ctx context.Context, pics []BlogPic) *widgets.Lightbox {
	imgs := make([]widgets.LightboxImage, len(pics))
	for i, p := range pics {
		imgs[i] = widgets.LightboxImage{Src: p.Src, Thumb: p.Small, Alt: picName(ctx, p.Alt, i), Caption: kit.Lit(p.Caption), Width: p.W, Height: p.H}
	}
	return widgets.NewLightbox(ctx, widgets.LightboxOpts{Images: imgs, Loop: true})
}

// picName is a picture's description, or its number where it has none.
func picName(ctx context.Context, alt string, i int) kit.Text {
	if alt == "" {
		alt = t(ctx, "pic.n", i18n.Str("n", strconv.Itoa(i+1)))
	}
	return kit.Lit(alt)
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

// picLink is a picture that opens the viewer at index i. It is a link to the
// full size, so it works before the client has loaded and in a new tab.
func picLink(ctx context.Context, v *widgets.Lightbox, i int, alt string, items ...h.Item) h.Node {
	label := t(ctx, "pic.openN", i18n.Str("n", strconv.Itoa(i+1)))
	if alt != "" {
		label = t(ctx, "pic.open", i18n.Str("name", alt))
	}
	link := append([]h.Item{picLinkStyle.Sheet(), h.Attr("aria-label", label)}, items...)
	return v.Trigger(i, append(link, h.Span(picHint.Sheet(), h.Attr("aria-hidden", "true"), cue("expand")(ctx)))...)
}

// postBlocks renders a post body. first is the viewer index of the first
// picture in the body (1 when the cover comes before it).
func postBlocks(ctx context.Context, blocks []BlogBlock, v *widgets.Lightbox, first int) h.Node {
	items := []h.Item{proseBox.Sheet()}
	n, galleries := first, 0
	for _, b := range blocks {
		if b.Kind == "" {
			// The wrapper carries the language and the prose styles; it is
			// display: contents.
			items = append(items, h.Div(proseChunk.Sheet(), h.Attr("data-ec", "prose"), h.Lang("en"), h.RawHTML(sanitize.HTML(b.HTML, proseHTML))))
			continue
		}
		if (b.Kind == "code" && b.Code == nil) || (b.Kind == "video" && b.Video == nil) || (b.Kind == "chart" && b.Chart == nil) ||
			(b.Kind != "code" && b.Kind != "video" && b.Kind != "chart" && len(b.Pics) == 0) {
			continue // a block this page can't draw
		}
		if b.Kind == "gallery" {
			galleries++
			items = append(items, galleryBlock(ctx, b, galleries))
			continue
		}
		items = append(items, mediaBlock(ctx, b, v, n))
		if inLightbox(b) {
			n++
		}
	}
	return h.Div(items...)
}

func mediaBlock(ctx context.Context, b BlogBlock, v *widgets.Lightbox, at int) h.Node {
	switch b.Kind {
	case "code":
		return codeBlock(ctx, b.Code)
	case "video":
		return videoBlock(ctx, b.Video)
	case "chart":
		return chartBlock(ctx, b.Chart)
	case "banner":
		p := b.Pics[0]
		return h.Figure(bannerBox.Sheet(), picLink(ctx, v, at, p.Alt, bannerLink.Sheet(), picImage(p, "(min-width: 64rem) 64rem, 100vw", bannerImg.Sheet())), caption(p))
	default:
		p := b.Pics[0]
		return h.Figure(figureBox.Sheet(), picLink(ctx, v, at, p.Alt, picImage(p, "(min-width: 64rem) 40rem, 100vw", figureImg.Sheet())), caption(p))
	}
}

// galleryBlock is the i-th gallery of a post, counted from 1.
func galleryBlock(ctx context.Context, b BlogBlock, i int) h.Node {
	imgs := make([]widgets.GalleryImage, len(b.Pics))
	for j, p := range b.Pics {
		imgs[j] = widgets.GalleryImage{Src: p.Src, Thumb: p.Small, Alt: picName(ctx, p.Alt, j), Caption: kit.Lit(p.Caption), Width: p.W, Height: p.H}
	}
	return h.Div(galleryBox.Sheet(), widgets.ImageGallery(ctx, widgets.ImageGalleryOpts{
		// Each gallery is a landmark, so its name has to tell it from others.
		Label: kit.Lit(t(ctx, "pic.gallery", i18n.Str("i", strconv.Itoa(i)), i18n.Str("n", strconv.Itoa(len(imgs))))), Images: imgs}))
}

func caption(p BlogPic) h.Item {
	if p.Caption == "" {
		return h.Group()
	}
	return h.Figcaption(picCaption.Sheet(), h.Lang("en"), h.T(p.Caption))
}

// inLightbox says whether a block is a figure or a banner: a gallery has
// its own viewer.
func inLightbox(b BlogBlock) bool {
	return len(b.Pics) > 0 && b.Kind != "gallery" && b.Kind != "code" && b.Kind != "video" && b.Kind != "chart"
}

// viewerPics lists a post's cover, figures and banners in page order.
func viewerPics(cover *BlogPic, blocks []BlogBlock) []BlogPic {
	var out []BlogPic
	if cover != nil {
		out = append(out, *cover)
	}
	for _, b := range blocks {
		if inLightbox(b) {
			out = append(out, b.Pics[0])
		}
	}
	return out
}
