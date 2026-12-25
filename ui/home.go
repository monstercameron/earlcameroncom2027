package ui

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/content"
	"github.com/monstercameron/earlcameroncom2027/glyph"
)

type slot = func(context.Context) h.Node

const email = "cam@earlcameron.com"

// page wraps the shared navigation and footer around a page body. The root
// carries the colour mode.
func page(ctx context.Context, m pageMeta, body ...slot) h.Node {
	// The html element's lang follows the page after a client-side navigation
	// (WCAG 3.1.1); the server sets it from the URL.
	i18n.SyncDocumentLang(ctx)
	mode, theme := newMode(ctx)
	return h.Div(
		shellStyle.Sheet(),
		h.BindAttr("data-theme", theme),
		h.Group(m.items(ctx)...),
		// The display face and the body face paint the first screen; fetch
		// them with the document instead of after the stylesheet is parsed.
		head.Preload("/fonts/italiana-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		head.Preload("/fonts/eb-garamond-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		// bootBar shows while the Wasm client downloads; the server-rendered
		// page is readable meanwhile, and the bar leaves once it is live.
		h.Div(bootBar.Sheet(), h.Attr("data-ec", "boot"), h.Attr("aria-hidden", "true"), h.Div(bootFill.Sheet())),
		h.A(skipLink.Sheet(), h.Href("#main"), h.T(t(ctx, "skip"))),
		// The router writes each new page's title here after a client
		// navigation, so screen readers hear where they arrived.
		h.Div(ds.SrOnly, h.Attr("data-fw-a11y-live", "polite"), h.Attr("aria-live", "polite"), h.Attr("aria-atomic", "true")),
		siteNav(ctx, mode, m.Path),
		h.Main(h.ID("main"), h.TabIndex(-1), mainFocus.Sheet(), widgets.Container(ctx, widgets.ContainerOpts{Body: func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: body})
		}})),
		widgets.Container(ctx, widgets.ContainerOpts{Tag: "footer", Body: func(ctx context.Context) h.Node { return siteFooter(ctx, m.Path) }}),
	)
}

// services are the apps Earl runs for real use, on earlcameron.com subdomains.
// What is a message key.
var services = []struct{ Name, What, URL string }{
	{"CashFlux", "svc.CashFlux", "https://budget.earlcameron.com/"},
	{"ArticleFlux", "svc.ArticleFlux", "https://feed.earlcameron.com/"},
	{"Screening Room", "svc.Screening", "https://watch.earlcameron.com/"},
	{"AnimeFeedFlux", "svc.AnimeFeed", "https://anime.earlcameron.com/"},
}

// serviceLinks open the live services in a new tab, from the phone menu;
// wide, servicesMenu lists them.
func serviceLinks() []widgets.NavLink {
	out := make([]widgets.NavLink, len(services))
	for i, s := range services {
		out[i] = widgets.NavLink{ID: "nav-svc-" + strconv.Itoa(i), Label: kit.Lit(s.Name), Href: s.URL, External: true, Show: widgets.NavShowNarrow}
	}
	return out
}

// servicesMenu is the wide-screen Live apps panel: each service opens in a
// new tab, which the links mark with an arrow and say aloud.
func servicesMenu(ctx context.Context) h.Node {
	items := []h.Item{servicesList.Sheet()}
	for _, s := range services {
		items = append(items, h.Li(
			kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(s.Name), Href: s.URL, External: true}),
			h.Span(serviceWhat.Sheet(), h.T(t(ctx, s.What))),
		))
	}
	return h.Div(servicesPop.Sheet(), h.Attr("data-ec", "services"), widgets.Popover(ctx, widgets.PopoverOpts{
		Label:   msg(ctx, "nav.services"),
		Variant: kit.Ghost,
		Title:   msg(ctx, "nav.servicesBy"),
		Body:    func(context.Context) h.Node { return h.Ul(items...) },
	}))
}

// ownerRef returns a reactive signal tracking whether the owner is signed in
// on this browser. Pages may be prerendered, so it starts from ownerSeen
// (always false on the server) and refreshes from OwnerCookie on mount.
func ownerRef() (*rx.Signal[bool], h.Item) {
	owner := rx.New(ownerSeen)
	return owner, h.OnMount(func(context.Context, *h.ElRef) {
		ownerSeen = ownerCookie()
		owner.Set(ownerSeen)
	})
}

// siteNav is the menu. Where the owner is signed in it also has links to
// the blog editor and private chat; everyone else's page has no trace of them.
// The pages are rendered ahead of time, so the links are added once the page
// is live.
func siteNav(ctx context.Context, mode *widgets.ModeToggle, path string) h.Node {
	owner, onOwner := ownerRef()
	return h.Div(proseChunk.Sheet(),
		h.BindAttr("data-owner", func(t *rx.Track) string {
			if owner.Get(t) {
				return "yes" // the extra links need the bar tighter (navOwner)
			}
			return ""
		}),
		onOwner,
		h.WithContext(ctx, h.Key(owner.Get, func(ctx context.Context, owner bool) h.Node { return navBar(ctx, mode, path, owner) })))
}

// ownerSeen is what the last menu found, so the next page starts with it.
// It only ever changes in the browser.
var ownerSeen bool

func navBar(ctx context.Context, mode *widgets.ModeToggle, path string, owner bool) h.Node {
	return widgets.NavBar(ctx, widgets.NavBarOpts{
		Brand:      kit.Lit("Earl Cameron"),
		BrandHref:  href(ctx, "/"),
		NoMark:     true,
		Sticky:     true,
		NarrowMode: widgets.NarrowDisclosure, // a menu button on phones
		Links: append(ownerLinks(ctx, owner, []widgets.NavLink{
			{ID: "nav-work", Label: msg(ctx, "nav.work"), Href: href(ctx, "/#repertoire"), Current: inSection("repertoire")},
			{ID: "nav-process", Label: msg(ctx, "nav.process"), Href: href(ctx, "/#rehearsal"), Current: inSection("rehearsal")},
			{ID: "nav-side", Label: msg(ctx, "nav.side"), Href: href(ctx, "/encores"), Current: onEncores(ctx)},
			// The home page is for recruiters, so this plain menu link is the
			// only mention of paid work on it.
			{ID: "nav-hire", Label: msg(ctx, "nav.hire"), Href: href(ctx, "/services"), Current: onServices(ctx)},
			{ID: "nav-blog", Label: msg(ctx, "nav.blog"), Href: href(ctx, "/blog"), Current: onBlog(ctx)},
			{ID: "nav-about", Label: msg(ctx, "nav.about"), Href: href(ctx, "/#biography"), Current: inSection("biography")},
			{ID: "nav-contact", Label: msg(ctx, "nav.contact"), Href: href(ctx, "/#engagements"), Current: inSection("engagements")},
		}), append(serviceLinks(), otherLangLink(ctx, path))...),
		Trailing: func(ctx context.Context) h.Node {
			return h.Div(trailing.Sheet(), h.Span(langInHeader.Sheet(), langSwitch(ctx, path)), servicesMenu(ctx), mode.Node(ctx))
		},
	})
}

func ownerLinks(ctx context.Context, owner bool, links []widgets.NavLink) []widgets.NavLink {
	if owner {
		links = append(links,
			widgets.NavLink{ID: "nav-editor", Label: msg(ctx, "nav.editor"), Href: "/admin/posts", Current: onAdmin(ctx)},
			widgets.NavLink{ID: "nav-chat", Label: msg(ctx, "nav.chat"), Href: "/chat"},
		)
	}
	return links
}

// signature is the site's mark: the score's four parts in order, each in
// its project's colour.
func signature(ctx context.Context) h.Node {
	notes := []h.Item{sigRow.Sheet(), h.Attr("aria-hidden", "true")}
	for _, name := range scoreOrder {
		notes = append(notes, h.Span(sigNote.Sheet(), partVar[parts[name].colour].Sheet()))
	}
	return h.Span(notes...)
}

// HomePage is read in layers: the hero for a recruiter, the movements for a
// hiring manager, the links out for engineers.
func HomePage(ctx context.Context, _ any) h.Node {
	return page(ctx, homeMeta(ctx), hero, repertoire, rehearsal, encoresTeaser, biography, engagements)
}

func hero(ctx context.Context) h.Node {
	n, weeks := totals()
	total := len(content.Commits.WeekStarts)
	demo := heroProject(ctx).Href
	return h.Section(heroWrap.Sheet(), h.Attr("aria-label", t(ctx, "hero.label")),
		h.Div(heroTop.Sheet(),
			h.Div(heroCopy.Sheet(),
				h.P(heroRole.Sheet(), enterRole.Sheet(), signature(ctx), h.Span(h.T(t(ctx, "hero.role"))),
					h.Span(avail.Sheet(), h.Span(inkDot.Sheet(), h.Attr("aria-hidden", "true")), h.T(t(ctx, "hero.avail")))),
				h.H1(heroName.Sheet(), enterName.Sheet(), h.T("Earl Cameron")),
				h.P(heroClaim.Sheet(), enterClaim.Sheet(), h.T(t(ctx, "hero.claim"))),
				h.P(heroBody.Sheet(), heroLong.Sheet(), enterBody.Sheet(), h.T(t(ctx, "hero.body"))),
				h.P(heroShort.Sheet(), enterBody.Sheet(), h.T(t(ctx, "hero.short"))),
				h.Div(enterActs.Sheet(), row(ctx,
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "cta.try"), Href: demo, Trailing: cue("arrow-right"),
							Common: kit.Common{Size: kit.SizeLg, Attrs: []h.Item{cta.Sheet()}}})
					},
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "cta.email"), Href: "mailto:" + email, Leading: cue("mail"), Variant: kit.Secondary, Size: kit.SizeLg})
					},
				)),
			),
			h.Div(stats.Sheet(),
				h.Dl(statList.Sheet(), enterStats.Sheet(),
					statItem(ctx, "cobalt", []h.Item{h.T(num(ctx, n))}, t(ctx, "stat.commits")),
					statItem(ctx, "red", []h.Item{h.T(strconv.Itoa(weeks) + " "), h.Span(statOf.Sheet(), h.T(t(ctx, "of"))), h.T(" " + strconv.Itoa(total))}, t(ctx, "stat.weeks")),
				),
				h.A(nowShot.Sheet(), enterShot.Sheet(), partVar["emerald"].Sheet(), h.Attr("data-ec", "shot-ext"), h.Href(demo), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Aria("describedby", "shot-ext-hero"),
					h.Span(statLabel.Sheet(), h.T(t(ctx, "hero.shotLabel"))),
					h.Span(shotLink.Sheet(), shotExt.Sheet(),
						h.Img(shot.Sheet(), nowImg.Sheet(), h.Src("/img/work/CashFlux-hero.webp"), h.Alt(t(ctx, "hero.shotAlt")), h.Attr("width", "746"), h.Attr("height", "336"), h.Group(lazy()...)),
						h.Span(shotBadge.Sheet(), h.Attr("data-ec", "shot-badge"), h.Attr("aria-hidden", "true"), cue("external")(ctx)),
					),
					h.Span(ds.SrOnly, h.ID("shot-ext-hero"), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
				),
			),
		),
		score(ctx),
	)
}

// statItem is one hero figure. The word "of" in a figure is set in the body
// face (statOf), so Italiana's capital-like o doesn't read as "Of".
func statItem(_ context.Context, colour string, figure []h.Item, label string) h.Node {
	return h.Div(stat.Sheet(), partVar[colour].Sheet(),
		h.Dt(append([]h.Item{statNum.Sheet()}, figure...)...),
		h.Dd(statLabel.Sheet(), h.T(label)),
	)
}

func heroProject(ctx context.Context) content.Project {
	for _, p := range content.WorkIn(langOf(ctx)) {
		if p.Role == "hero" {
			return p
		}
	}
	return content.Project{}
}

// movement is one numbered section of the home page.
// sectionColour gives each section's hairline its splash, in the
// signature's order.
var sectionColour = map[string]string{"repertoire": "emerald", "rehearsal": "yellow", "encores": "cobalt", "biography": "red", "engagements": "emerald",
	"websites": "emerald", "software": "cobalt", "course": "yellow", "questions": "red", "brief": "emerald"}

// cycle is the signature's colours, for runs of items with no colour of their own.
var cycle = []string{"emerald", "yellow", "cobalt", "red"}

func movement(id, numeral, title, note string, body ...h.Item) h.Node {
	head := h.Div(movementHead.Sheet(),
		h.Span(movementNum.Sheet(), h.Attr("aria-hidden", "true"), h.T(numeral)),
		h.Div(h.H2(movementName.Sheet(), h.ID(id+"-title"), h.T(title)), h.P(movementNote.Sheet(), h.T(note))),
	)
	return h.Section(append([]h.Item{movementBox.Sheet(), partVar[sectionColour[id]].Sheet(), h.Attr("data-move", ""), h.ID(id), h.Attr("aria-labelledby", id+"-title"), head}, body...)...)
}

func repertoire(ctx context.Context) h.Node {
	hp := heroProject(ctx)
	support := []h.Item{trio.Sheet(), h.Attr("data-stagger", "")}
	for _, p := range content.WorkIn(langOf(ctx)) {
		if p.Role != "support" {
			continue
		}
		pt := parts[p.Repo]
		text := p.What
		if p.Note != "" {
			text += " " + p.Note
		}
		desc := "shot-ext-" + strings.ToLower(p.Repo)
		linkDesc := "link-ext-" + strings.ToLower(p.Repo)
		shotItems := append([]h.Item{shotLink.Sheet(), shotExt.Sheet(), h.Attr("data-ec", "shot-ext"), h.Href(p.Href), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Attr("aria-label", t(ctx, "open", i18n.Str("name", p.Name))), h.Aria("describedby", desc), skipTab}, shots(ctx, p.Repo, p.Name)...)
		shotItems = append(shotItems,
			h.Span(shotBadge.Sheet(), h.Attr("data-ec", "shot-badge"), h.Attr("aria-hidden", "true"), cue("external")(ctx)),
			h.Span(ds.SrOnly, h.ID(desc), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
		)
		support = append(support, h.Article(card.Sheet(), partVar[pt.colour].Sheet(),
			h.A(shotItems...),
			h.H3(workName.Sheet(), h.T(p.Name)),
			h.P(meta.Sheet(), h.T(status(p))),
			h.P(featureText.Sheet(), h.T(text)),
			extTextLink(ctx, linkLabel(ctx, p), p.Href, linkDesc),
		))
	}
	return movement("repertoire", "I", t(ctx, "rep.title"), t(ctx, "rep.note"),
		h.Div(split.Sheet(), featureRule.Sheet(), partVar["emerald"].Sheet(),
			h.Div(featureText2.Sheet(),
				h.H3(featureName.Sheet(), h.T(hp.Name)),
				h.P(meta.Sheet(), h.T(status(hp))),
				h.P(featureText.Sheet(), h.T(hp.What)),
				h.P(featureText.Sheet(), h.T(activity(ctx, hp.Repo))),
				row(ctx,
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "cta.try"), Href: hp.Href, Trailing: cue("arrow-right"), Common: kit.Common{Attrs: []h.Item{cta.Sheet()}}})
					},
					func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "code.read"), Href: hp.Code, Leading: cue("code"), Variant: kit.Secondary})
					},
				),
			),
			h.A(shotLink.Sheet(), orderFirst.Sheet(), shotExt.Sheet(), h.Attr("data-ec", "shot-ext"), h.Href(hp.Href), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Attr("aria-label", t(ctx, "rep.demo")), h.Aria("describedby", "shot-ext-rep"),
				h.Img(shot.Sheet(), narrowOnly.Sheet(), h.Src("/img/work/CashFlux-phone.webp"), h.Alt(t(ctx, "rep.altPhone")), h.Attr("width", "800"), h.Attr("height", "570"), h.Group(lazy()...)),
				h.Img(shot.Sheet(), wideOnly.Sheet(), h.Src("/img/work/CashFlux.webp"), h.Alt(t(ctx, "rep.altWide")), h.Attr("width", "990"), h.Attr("height", "374"), h.Group(lazy()...)),
				h.Span(shotBadge.Sheet(), h.Attr("data-ec", "shot-badge"), h.Attr("aria-hidden", "true"), cue("external")(ctx)),
				h.Span(ds.SrOnly, h.ID("shot-ext-rep"), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
			),
		),
		h.Div(support...),
	)
}

// shots is a project's screenshot: the full page on wide screens and a
// readable crop of it on phones, each with a dark capture where there is one.
func shots(ctx context.Context, repo, name string) []h.Item {
	alt := t(ctx, "shot.alt", i18n.Str("name", name))
	img := func(file, mode string) h.Node {
		return h.Img(shot.Sheet(), frame.Sheet(), h.Src("/img/work/"+file+".webp"), h.Alt(alt), h.Group(lazy()...), h.Attr("width", "960"), h.Attr("height", "600"), h.Attr("data-ec", mode))
	}
	set := func(suffix string) []h.Item {
		if repo == "GoWebFrameWerks" {
			return []h.Item{img(repo+suffix, "light-only"), img(repo+"-dark"+suffix, "dark-only")}
		}
		return []h.Item{img(repo+suffix, "")}
	}
	return []h.Item{
		h.Span(append([]h.Item{wideOnly.Sheet()}, set("")...)...),
		h.Span(append([]h.Item{narrowOnly.Sheet()}, set("-phone")...)...),
	}
}

func linkLabel(ctx context.Context, p content.Project) string {
	if p.Status != nil && p.Status[0] == "live" {
		return t(ctx, "open", i18n.Str("name", p.Name))
	}
	return t(ctx, "onGitHub", i18n.Str("name", p.Name))
}

// extTextLink renders a text link that opens in a new tab with the site's
// box-with-arrow external glyph instead of kit.Link's bare diagonal arrow.
func extTextLink(ctx context.Context, label, href, descID string) h.Node {
	return h.A(extLink.Sheet(), h.Attr("data-ec", "ext-text"), h.Href(href), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Aria("describedby", descID),
		h.Span(extLinkText.Sheet(), h.Attr("data-ec", "ext-label"), h.T(label)),
		cue("external")(ctx),
		h.Span(ds.SrOnly, h.ID(descID), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
	)
}

func status(p content.Project) string {
	if len(p.Status) < 3 {
		return ""
	}
	return p.Status[1] + ", " + p.Status[2]
}

// activity counts the weeks a project had commits.
func activity(ctx context.Context, repo string) string {
	for _, r := range scoreRows() {
		if r.Name == repo {
			n, total := activeWeeks(r.Weeks)
			return t(ctx, "activity", i18n.Str("n", strconv.Itoa(n)), i18n.Str("total", strconv.Itoa(total)))
		}
	}
	return ""
}

func rehearsal(ctx context.Context) h.Node {
	items := []h.Item{steps.Sheet(), h.Attr("data-stagger", "")}
	for i := 1; i <= 5; i++ {
		k := "step" + strconv.Itoa(i)
		items = append(items, h.Li(stepEntry.Sheet(),
			h.Span(stepNum.Sheet(), h.T(strconv.Itoa(i))),
			h.H3(stepName.Sheet(), h.T(t(ctx, k))),
			h.P(featureText.Sheet(), h.T(t(ctx, k+".text"))),
		))
	}
	return movement("rehearsal", "II", t(ctx, "reh.title"), t(ctx, "reh.note"), h.Ol(items...),
		h.Figure(excerpt.Sheet(),
			h.Figcaption(featureText.Sheet(), h.T(t(ctx, "reh.caption"))),
			// The quotation stays in English; lang tells screen readers so (WCAG 3.1.2).
			h.Blockquote(append([]h.Item{excerptBody.Sheet(), h.Lang("en"), h.Cite(agentsURL),
				h.P(excerptFile.Sheet(),
					h.A(excerptFileLink.Sheet(), h.Attr("data-ec", "ext-text"), h.Href(agentsURL), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Aria("describedby", "link-ext-agents"),
						h.Span(extLinkText.Sheet(), h.Attr("data-ec", "ext-label"), h.T("GoWebFrameWerks/AGENTS.md")),
						cue("external")(ctx),
						h.Span(ds.SrOnly, h.ID("link-ext-agents"), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
					),
				)}, excerptLines()...)...),
		))
}

func excerptLines() []h.Item {
	var out []h.Item
	for _, l := range strings.Split(agentsExcerpt, "\n\n") {
		out = append(out, h.P(excerptLine.Sheet(), h.T(l)))
	}
	return out
}

// agentsURL points to AGENTS.md in the GoWebFrameWerks repository.
const agentsURL = "https://github.com/monstercameron/GoWebFrameWerks/blob/main/AGENTS.md"

// agentsExcerpt is quoted from AGENTS.md in the GoWebFrameWerks repository.
const agentsExcerpt = `Every human and AI agent contributing to GoWebFrameWerks MUST follow this guide together with spec.md and the Google Go Style Guide.

Clarity > Simplicity > Concision > Maintainability > Consistency. Write obvious, linear, least-surprise Go.

Root go.mod uses Go standard library ONLY.

Zero eval, zero new Function, zero inline <script>/<style> without nonces.`

// featured are the side projects shown on the home page; the rest are on
// the Encores page.
var featured = []string{"EnglishScript", "AnimeFluxStudio", "DungeonFlux"}

// skipTab takes a picture link out of the tab order when a text link beside
// it goes to the same place: keyboard users get one stop per destination,
// pointers can still click the picture, and screen readers still read it.
var skipTab = h.TabIndex(-1)

func encoresTeaser(ctx context.Context) h.Node {
	byRepo := map[string]content.Favorite{}
	for _, f := range content.FavoritesIn(langOf(ctx)) {
		byRepo[f.Repo] = f
	}
	cards := []h.Item{trio.Sheet(), h.Attr("data-stagger", "")}
	for i, r := range featured {
		f := byRepo[r]
		cards = append(cards, h.Article(card.Sheet(), partVar[cycle[i%len(cycle)]].Sheet(),
			router.Link(href(ctx, "/encores#"+f.Repo), shotLink.Sheet(), h.Attr("aria-label", t(ctx, "enc.readAbout", i18n.Str("name", f.Title()))), skipTab,
				h.Span(wideOnly.Sheet(), h.Img(shot.Sheet(), frame.Sheet(), h.Src("/img/"+f.Repo+".webp"), h.Alt(imageAlt(f)), h.Attr("width", "1200"), h.Attr("height", "750"), h.Group(lazy()...))),
				h.Span(narrowOnly.Sheet(), h.Img(shot.Sheet(), frame.Sheet(), h.Src("/img/"+f.Repo+"-phone.webp"), h.Alt(imageAlt(f)), h.Attr("width", "720"), h.Attr("height", "450"), h.Group(lazy()...)))),
			h.H3(workName.Sheet(), h.T(f.Title())),
			h.P(meta.Sheet(), h.T(f.Lang)),
			h.P(featureText.Sheet(), h.T(f.Tagline)),
			kit.Link(ctx, kit.LinkOpts{Label: msg(ctx, "enc.writeup"), Href: href(ctx, "/encores#"+f.Repo)}),
		))
	}
	return movement("encores", "III", t(ctx, "enc.title"), t(ctx, "enc.note"),
		h.Div(cards...),
		row(ctx, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "enc.all"), Href: href(ctx, "/encores"), Trailing: cue("arrow-right"), Variant: kit.Secondary})
		}),
	)
}

func imageAlt(f content.Favorite) string {
	if f.Image != nil {
		return f.Image.Alt
	}
	return f.Title()
}

func biography(ctx context.Context) h.Node {
	var cv []widgets.Description
	for i := 1; i <= 4; i++ {
		k := "cv." + strconv.Itoa(i)
		cv = append(cv, widgets.Description{Term: msg(ctx, k+".when"), Value: msg(ctx, k+".what")})
	}
	return movement("biography", "IV", t(ctx, "bio.title"), t(ctx, "bio.note"),
		h.Div(splitEven.Sheet(),
			h.Div(prose.Sheet(),
				h.P(featureText.Sheet(), h.T(t(ctx, "bio.p1"))),
				h.P(featureText.Sheet(), h.T(t(ctx, "bio.p2"))),
			),
			h.Div(h.Attr("data-ec", "cv"), widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: cv, RowGap: &tight})),
		),
	)
}

func engagements(ctx context.Context) h.Node {
	return movement("engagements", "V", t(ctx, "eng.title"), t(ctx, "eng.note"),
		h.P(availRow.Sheet(), avail.Sheet(), h.Span(inkDot.Sheet(), h.Attr("aria-hidden", "true")), h.T(t(ctx, "eng.avail"))),
		h.P(h.A(mailLink.Sheet(), h.Href("mailto:"+email), h.T(email))),
		h.Div(engageRow.Sheet(), h.Attr("data-ec", "engage"),
			kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "cta.email"), Href: "mailto:" + email, Leading: cue("send"), Common: kit.Common{Size: kit.SizeLg, Attrs: []h.Item{ctaInk.Sheet()}}}),
			button("GitHub", "https://github.com/monstercameron", "github", "eng-ext")(ctx),
			button("LinkedIn", "https://www.linkedin.com/in/earl-cameron/", "linkedin", "eng-ext")(ctx),
		),
		h.Span(ds.SrOnly, h.ID("eng-ext"), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
	)
}

func siteFooter(ctx context.Context, path string) h.Node {
	owner, onOwner := ownerRef()
	adminLink := h.WithContext(ctx, h.IfElse(owner.Get, func(ctx context.Context) h.Node {
		return router.Link("/admin/posts", footerLink.Sheet(), h.T(t(ctx, "foot.editor")))
	}, func(ctx context.Context) h.Node {
		return router.Link("/admin/login", footerLink.Sheet(), h.T(t(ctx, "foot.login")))
	}))
	return h.Div(footer.Sheet(), onOwner,
		h.Span(h.T(t(ctx, "foot.built")), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("GoWebFrameWerks"), Href: "https://github.com/monstercameron/GoWebFrameWerks", External: true, Inherit: true}),
			h.T(t(ctx, "foot.and")), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("Widgets"), Href: "https://github.com/monstercameron/GoWebFrameWidgets", External: true, Inherit: true}), h.T(".")),
		h.Span(h.T("© 2026 Earl Cameron")),
		h.Div(footerMeta.Sheet(), langSwitch(ctx, path), adminLink),
	)
}

func row(ctx context.Context, items ...slot) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: items})
}

// tight is the row gap of the role list.
var tight = widgets.GapSM

func button(label, href string, icon glyph.Name, descID string) slot {
	return func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Label:    kit.Lit(label),
			Href:     href,
			Target:   "_blank",
			Leading:  cue(icon),
			Trailing: cue("external"),
			Variant:  kit.Secondary,
			Common:   kit.Common{Size: kit.SizeLg, Attrs: []h.Item{h.Aria("describedby", descID)}},
		})
	}
}

// otherLangLink is the language switch inside the phone menu, always the
// menu's last link (on wide screens langSwitch sits beside the toggle).
func otherLangLink(ctx context.Context, path string) widgets.NavLink {
	other := otherLang(ctx)
	return widgets.NavLink{ID: "nav-lang", Label: kit.Lit(messages[other]["lang.name"]), Href: localPath(other, path), Show: widgets.NavShowNarrow,
		Attrs: []h.Item{h.Lang(other), h.Attr("hreflang", other)}}
}

func otherLang(ctx context.Context) string {
	if langOf(ctx) == "es" {
		return "en"
	}
	return "es"
}

// langSwitch links to the same page in the other language. Its text is that
// language's own name, marked with its lang (WCAG 3.1.2).
func langSwitch(ctx context.Context, path string) h.Node {
	other := otherLang(ctx)
	return router.Link(localPath(other, path), langLink.Sheet(), h.Lang(other), h.Attr("hreflang", other), h.T(messages[other]["lang.name"]))
}
