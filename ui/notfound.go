package ui

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// NotFoundPage is the site's 404, in the language of the URL's prefix, inside
// the same shell as every other page so the menu still works.
func NotFoundPage(ctx context.Context, _ string) h.Node {
	m := pageMeta{Path: "/", Title: t(ctx, "nf.title"), Desc: t(ctx, "nf.desc")}
	return page(ctx, m, func(ctx context.Context) h.Node {
		return h.Section(heroWrap.Sheet(), h.Attr("aria-labelledby", "nf-title"),
			head.Robots("noindex"),
			h.P(heroRole.Sheet(), enterRole.Sheet(), signature(ctx), h.Span(h.T("404"))),
			h.H1(heroName.Sheet(), enterName.Sheet(), h.ID("nf-title"), h.T(t(ctx, "nf.head"))),
			h.P(heroClaim.Sheet(), enterClaim.Sheet(), h.T(t(ctx, "nf.claim"))),
			h.P(heroBody.Sheet(), enterBody.Sheet(), h.T(t(ctx, "nf.body"))),
			h.Div(enterActs.Sheet(), row(ctx,
				func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "nf.home"), Href: href(ctx, "/"), Leading: cue("home"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})
				},
				func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "enc.all"), Href: href(ctx, "/encores"), Trailing: cue("arrow-right"), Variant: kit.Secondary})
				},
			)),
		)
	})
}

// ErrorPage is shown when a page's data can't be loaded: the blog's store
// is down, or the editor's session ended.
func ErrorPage(ctx context.Context, rc *router.Context, err error) h.Node {
	p := "/"
	if rc != nil {
		p = rc.Path(rx.Untracked())
	}
	l, rest := splitLang(p)
	ctx = withLang(ctx, l)
	signedOut := statusOf(err) == 401 && strings.HasPrefix(rest, "/admin")
	m := pageMeta{Path: "/", Title: t(ctx, "err.title"), Desc: t(ctx, "err.body")}
	role := t(ctx, "err.role")
	if signedOut {
		role = "Editor"
		m.Title = "Signed out, Earl Cameron"
		m.Desc = messageOf(err)
	}
	return page(ctx, m, func(ctx context.Context) h.Node {
		body := []h.Item{heroWrap.Sheet(), h.Attr("aria-labelledby", "err-title"), head.Robots("noindex"),
			h.P(heroRole.Sheet(), enterRole.Sheet(), signature(ctx), h.Span(h.T(role))),
		}
		if signedOut {
			return h.Section(append(body,
				h.H1(heroName.Sheet(), enterName.Sheet(), h.ID("err-title"), h.T("Signed out")),
				h.P(heroBody.Sheet(), enterBody.Sheet(), h.T(messageOf(err))),
				h.Div(enterActs.Sheet(), row(ctx, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign in"), Href: "/admin/login?next=" + url.QueryEscape(rest), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})
				})))...)
		}
		return h.Section(append(body,
			h.H1(heroName.Sheet(), enterName.Sheet(), h.ID("err-title"), h.T(t(ctx, "err.head"))),
			h.P(heroBody.Sheet(), enterBody.Sheet(), h.T(t(ctx, "err.body"))),
			h.Div(enterActs.Sheet(), row(ctx,
				func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "nf.home"), Href: href(ctx, "/"), Leading: cue("home"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})
				},
				func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "enc.all"), Href: href(ctx, "/encores"), Trailing: cue("arrow-right"), Variant: kit.Secondary})
				},
			)))...)
	})
}
