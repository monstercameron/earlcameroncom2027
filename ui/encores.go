package ui

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/content"
)

// EncoresPage is the long-form page about ten favourite side projects.
func EncoresPage(ctx context.Context, _ any) h.Node {
	// Every write-up's picture opens in one viewer, in page order.
	var pics []BlogPic
	for _, f := range content.FavoritesIn(langOf(ctx)) {
		if f.Image != nil {
			pics = append(pics, BlogPic{Src: "/img/" + f.Repo + ".webp", Alt: f.Image.Alt, Caption: f.Image.Caption, W: 1200, H: 750})
		}
	}
	v, at := newLightbox(ctx, pics), 0
	items := []slot{encoresHeader}
	rest := []h.Item{pair.Sheet(), h.Attr("data-stagger", "")}
	for i, f := range content.FavoritesIn(langOf(ctx)) {
		if i < 3 {
			items = append(items, piece(f, i, true, v, at))
		} else {
			rest = append(rest, piece(f, i, false, v, at)(ctx))
		}
		if f.Image != nil {
			at++
		}
	}
	items = append(items, func(ctx context.Context) h.Node {
		return h.Section(movementBox.Sheet(), h.Attr("data-move", ""), h.Attr("aria-labelledby", "more-title"),
			h.Div(h.H2(movementName.Sheet(), h.ID("more-title"), h.T(t(ctx, "encp.more"))), h.P(movementNote.Sheet(), h.T(t(ctx, "encp.moreN")))),
			h.Div(rest...), v.Node(ctx),
			h.Span(ds.SrOnly, h.ID("enc-ext"), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))))
	})
	return page(ctx, encoresMeta(ctx), items...)
}

func encoresHeader(ctx context.Context) h.Node {
	toc := []h.Item{thumbs.Sheet(), h.Attr("data-stagger", "load")}
	for i, f := range content.FavoritesIn(langOf(ctx)) {
		toc = append(toc, h.A(thumb.Sheet(), partVar[cycle[i%len(cycle)]].Sheet(), h.Href("#"+f.Repo),
			h.Img(append([]h.Item{thumbImg.Sheet(), h.Alt(""), h.Attr("width", "1200"), h.Attr("height", "750")}, append(sized(f.Repo, thumbSizes), firstRow(i)...)...)...),
			h.Span(h.T(f.Title())),
		))
	}
	return h.Header(heroWrap.Sheet(),
		h.P(heroRole.Sheet(), enterRole.Sheet(), h.T(t(ctx, "encp.role"))),
		h.H1(heroName.Sheet(), enterName.Sheet(), h.T(t(ctx, "enc.title"))),
		h.P(heroClaim.Sheet(), enterClaim.Sheet(), h.T(t(ctx, "encp.claim"))),
		h.P(heroBody.Sheet(), enterBody.Sheet(), h.T(t(ctx, "encp.body"))),
		h.Nav(h.Attr("aria-label", t(ctx, "encp.toc")), h.Div(toc...)),
	)
}

// piece is one write-up. The first three get the full page width; the
// rest sit two to a row. at is its picture's place in the viewer.
func piece(f content.Favorite, i int, full bool, v *widgets.Lightbox, at int) slot {
	return func(ctx context.Context) h.Node {
		buttons := []slot{}
		if f.DemoURL != "" {
			buttons = append(buttons, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{
					Label:    msg(ctx, "encp.live"),
					Href:     f.DemoURL,
					Target:   "_blank",
					Trailing: cue("external"),
					Common:   kit.Common{Attrs: []h.Item{ctaInk.Sheet(), h.Aria("describedby", "enc-ext")}},
				})
			})
		}
		buttons = append(buttons, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Label:    msg(ctx, "encp.code"),
				Href:     f.CodeURL(),
				Target:   "_blank",
				Leading:  cue("code"),
				Trailing: cue("external"),
				Variant:  kit.Secondary,
				Common:   kit.Common{Attrs: []h.Item{h.Aria("describedby", "enc-ext")}},
			})
		})
		title := h.H2(movementName.Sheet(), h.T(f.Title()))
		if !full {
			title = h.H3(workName.Sheet(), h.T(f.Title()))
		}
		// Each write-up keeps the colour of its contents entry above.
		items := []h.Item{partVar[cycle[i%len(cycle)]].Sheet(), h.ID(f.Repo)}
		note := h.P(meta.Sheet(), h.T(f.Lang))
		if full {
			items = append(items, pieceBox.Sheet(), h.Attr("data-move", ""))
			note = h.P(movementNote.Sheet(), h.T(f.Lang))
		} else {
			// The pairs share rows, so each part lines up with its neighbour.
			items = append(items, compactBox.Sheet())
		}
		items = append(items, h.Div(title, note))
		if f.Image != nil {
			img := append([]h.Item{shot.Sheet(), h.Alt(f.Image.Alt), h.Attr("width", "1200"), h.Attr("height", "750"), h.Group(lazy()...)}, sized(f.Repo, pieceSizes)...)
			fig := []h.Item{figure.Sheet(), picLink(ctx, v, at, t(ctx, "shot.alt", i18n.Str("name", f.Title())), wholeLink.Sheet(), h.Img(img...))}
			if full {
				fig = append(fig, h.Figcaption(meta.Sheet(), h.T(f.Image.Caption)))
			}
			items = append(items, h.Figure(fig...))
		} else {
			items = append(items, h.Div())
		}
		tagline := h.P(featureText.Sheet(), h.T(f.Tagline))
		quote := h.Blockquote(pieceQuote.Sheet(), h.T(f.Note))
		actions := row(ctx, buttons...)
		if !full {
			// In the pairs the links are text, so the names stay the loudest thing.
			base := "link-ext-" + strings.ToLower(f.Repo)
			links := []slot{}
			if f.DemoURL != "" {
				demoURL, descID := f.DemoURL, base+"-live"
				links = append(links, func(ctx context.Context) h.Node {
					return extTextLink(ctx, t(ctx, "encp.live"), demoURL, descID)
				})
			}
			codeURL, descID := f.CodeURL(), base+"-code"
			links = append(links, func(ctx context.Context) h.Node {
				return extTextLink(ctx, t(ctx, "encp.code"), codeURL, descID)
			})
			actions = widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapLG, Items: links})
		}
		factRows := widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: factList(ctx, f), RowGap: &factGap})
		// The interesting part leads and is open on the features; how it
		// works is there for anyone who wants it.
		how := kit.Disclosure(ctx, kit.DisclosureOpts{Summary: msg(ctx, "encp.why"), Body: bullets(f.Interesting), Open: full, Common: quiet})
		why := kit.Disclosure(ctx, kit.DisclosureOpts{Summary: msg(ctx, "encp.how"), Body: bullets(f.HowItWorks), Common: quiet})
		if full {
			// The story on the left, the facts beside it.
			items = append(items, h.Div(fullBody.Sheet(),
				tagline,
				h.Aside(factsBox.Sheet(), h.Attr("aria-label", t(ctx, "encp.facts", i18n.Str("name", f.Title()))), factRows),
				actions, quote, how, why,
			))
		} else {
			items = append(items, tagline, actions, factRows, how, why) // no pull quote in the short write-ups
		}
		return h.Article(items...)
	}
}

var factGap = widgets.GapSM

// factList is a write-up's facts as label and value, all at one size.
func factList(ctx context.Context, f content.Favorite) []widgets.Description {
	out := []widgets.Description{{Term: msg(ctx, "encp.built"), Value: kit.Lit(join(ctx, f.Stack))}}
	if d, err := time.Parse("2006-01-02", f.Created); err == nil {
		out = append(out, widgets.Description{Term: msg(ctx, "encp.start"), Value: kit.Lit(monthYear(ctx, d))})
	}
	if f.Status != "" {
		out = append(out, widgets.Description{Term: msg(ctx, "encp.status"), Value: kit.Lit(f.Status)})
	}
	return out
}

// quiet marks a disclosure to be drawn as text under a hairline.
var quiet = kit.Common{Attrs: []h.Item{h.Attr("data-ec", "more")}}

func bullets(lines []string) slot {
	return func(ctx context.Context) h.Node {
		lis := []h.Item{ds.Prose}
		for _, l := range lines {
			lis = append(lis, h.Li(h.T(l)))
		}
		return h.Ul(lis...)
	}
}

// join lists a stack: "Go, SQLite and gRPC", "Go, SQLite y gRPC".
func join(ctx context.Context, s []string) string {
	out := ""
	for i, v := range s {
		switch {
		case i == 0:
		case i == len(s)-1:
			out += t(ctx, "foot.and")
		default:
			out += ", "
		}
		out += v
	}
	return out
}
