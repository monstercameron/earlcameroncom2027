package ui

import (
	"context"
	"html"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Pictures in the chat. Two or more together are a Widgets ImageGallery;
// any other opens in the page's Lightbox: a single one, those in the
// message box and lists of files (which have buttons of their own), and
// those inside a reply's or a document's text.

func fileURL(f ChatFile) string { return "/chat/file/" + f.ID }

func (c *chatState) fileRow(ctx context.Context, files []ChatFile) h.Item {
	var pics []widgets.LightboxImage
	for _, f := range files {
		if f.Image {
			pics = append(pics, lightboxPic(fileURL(f), f.Name))
		}
	}
	many := len(pics) > 1
	items := []h.Item{chatFiles.Sheet()}
	for _, f := range files {
		if !f.Image || !many {
			items = append(items, h.Li(c.fileChip(f, func() []ChatFile { return files })))
		}
	}
	return h.Group(
		h.WhenItem(many, gallery(ctx, pics)),
		h.WhenItem(len(items) > 1, h.Ul(items...)))
}

// fileChip is one file. A picture opens among the others in all.
func (c *chatState) fileChip(f ChatFile, all func() []ChatFile) h.Node {
	src := fileURL(f)
	if !f.Image {
		return h.A(chatDoc.Sheet(), h.Href(src), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.OnClick(func(e h.Event) {
			if plainClick(e) {
				e.PreventDefault()
				c.peek(f)
			}
		}), h.T(f.Name))
	}
	return c.pics.link(src, func() (pics []widgets.LightboxImage, at int) {
		for _, o := range all() {
			if !o.Image {
				continue
			}
			if o.ID == f.ID {
				at = len(pics)
			}
			pics = append(pics, lightboxPic(fileURL(o), o.Name))
		}
		return pics, at
	}, h.Img(chatPic.Sheet(), h.Src(src), h.Alt(f.Name), h.Attr("loading", "lazy")))
}

func gallery(ctx context.Context, pics []widgets.LightboxImage) h.Node {
	if len(pics) == 0 {
		return h.Fragment()
	}
	imgs := make([]widgets.GalleryImage, len(pics))
	names := make([]string, len(pics))
	for i, p := range pics {
		imgs[i] = widgets.GalleryImage{Src: p.Src, Alt: p.Alt}
		names[i] = p.Alt.Resolve(ctx)
	}
	return h.Div(chatGallery.Sheet(), widgets.ImageGallery(ctx, widgets.ImageGalleryOpts{
		// Each gallery is a landmark, so its name has to tell it from others.
		Label: kit.Lit(strconv.Itoa(len(pics)) + " pictures: " + cutText(strings.Join(names, ", "), 120)), Images: imgs}))
}

// proseBlock is one block of rendered Markdown. A paragraph of nothing but
// pictures is a gallery.
func proseBlock(ctx context.Context, block string) h.Node {
	if pics := onlyPictures(block); len(pics) > 1 {
		return gallery(ctx, pics)
	}
	return rawBlock(block)
}

// onlyPictures reads the pictures from a paragraph that holds nothing else,
// as chat/render.go writes them.
func onlyPictures(block string) []widgets.LightboxImage {
	rest, ok := strings.CutPrefix(strings.TrimSpace(block), "<p>")
	if !ok {
		return nil
	}
	if rest, ok = strings.CutSuffix(rest, "</p>"); !ok {
		return nil
	}
	var pics []widgets.LightboxImage
	for {
		rest = strings.TrimSpace(strings.ReplaceAll(rest, "<br />", ""))
		if rest == "" {
			return pics
		}
		link, after, ok := strings.Cut(rest, "</a>")
		if !ok || !strings.HasPrefix(link, `<a data-md="pic"`) {
			return nil
		}
		pics = append(pics, lightboxPic(attrOf(link, "data-src"), attrOf(link, "data-alt")))
		rest = after
	}
}

func attrOf(tag, name string) string {
	_, v, _ := strings.Cut(tag, " "+name+`="`)
	v, _, _ = strings.Cut(v, `"`)
	return html.UnescapeString(v)
}

const picSelector = `a[data-md="pic"]`

// openProse opens a picture inside rendered Markdown, among the others in
// the same text.
func (c *chatState) openProse(e h.Event) {
	link := e.MatchedEl()
	if !plainClick(e) || link == nil {
		return
	}
	e.PreventDefault()
	src, at := link.Data("src"), 0
	var pics []widgets.LightboxImage
	for _, el := range link.Closest(`[data-ec="md"]`).FindAll(picSelector) {
		if el.Data("src") == src {
			at = len(pics)
		}
		pics = append(pics, lightboxPic(el.Data("src"), el.Data("alt")))
	}
	if len(pics) == 0 {
		pics = append(pics, lightboxPic(src, link.Data("alt")))
	}
	c.pics.show(pics, at, link)
}
