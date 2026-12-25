package ui

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/content"
)

// ServicesPage offers custom software and websites. In the site's musical
// vocabulary a piece made to order is a commission. The home page
// doesn't promote it beyond the menu link.
// It makes no claim the rest of the site doesn't back up: no prices, no
// client names, no turnaround times.
func ServicesPage(ctx context.Context, _ any) h.Node {
	return page(ctx, servicesMeta(ctx), servicesHeader, servicesWebsites, servicesSoftware, servicesCourse, servicesQuestions, servicesBrief)
}

func servicesHeader(ctx context.Context) h.Node {
	return h.Header(heroWrap.Sheet(),
		h.P(heroRole.Sheet(), enterRole.Sheet(), h.T(t(ctx, "nav.hire"))),
		h.H1(heroName.Sheet(), enterName.Sheet(), h.T(t(ctx, "sv.title"))),
		h.P(heroClaim.Sheet(), enterClaim.Sheet(), h.T(t(ctx, "sv.claim"))),
		h.P(heroBody.Sheet(), enterBody.Sheet(), h.T(t(ctx, "sv.body"))),
		h.Div(enterActs.Sheet(), row(ctx,
			func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "sv.start"), Href: href(ctx, "/services#brief"), Leading: cue("edit"), Common: kit.Common{Size: kit.SizeLg, Attrs: []h.Item{ctaInk.Sheet()}}})
			},
			func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "cta.email"), Href: "mailto:" + email, Leading: cue("mail"), Variant: kit.Secondary, Size: kit.SizeLg})
			},
		)),
	)
}

// servicesWebsites uses the page itself as the sample.
func servicesWebsites(ctx context.Context) h.Node {
	var facts []widgets.Description
	for i := 1; i <= 4; i++ {
		k := "sv.web.f" + strconv.Itoa(i)
		facts = append(facts, widgets.Description{Term: msg(ctx, k), Value: msg(ctx, k+".v")})
	}
	return movement("websites", "I", t(ctx, "sv.web"), t(ctx, "sv.web.note"),
		h.Div(splitEven.Sheet(),
			h.Div(prose.Sheet(),
				h.P(featureText.Sheet(), h.T(t(ctx, "sv.web.p1"))),
				h.P(featureText.Sheet(), h.T(t(ctx, "sv.web.p2"))),
			),
			h.Section(sampleBox.Sheet(), h.Attr("aria-labelledby", "sample-title"),
				h.H3(workName.Sheet(), h.ID("sample-title"), h.T(t(ctx, "sv.web.sample"))),
				widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: facts, RowGap: &tight}),
				extTextLink(ctx, t(ctx, "sv.web.code"), repoURL, "link-ext-site-code"),
			),
		),
	)
}

// repoURL is this site's own source.
const repoURL = "https://github.com/monstercameron/earlcameroncom2027"

// proTool leads Custom software: a professional tool shaped around how its
// owner works, with MailCraft++ as the example. It is built on the
// open-source MailCraft, and the copy says so.
func proTool(ctx context.Context) h.Node {
	const repo = "mailcraft-plus-plus"
	var tool content.Favorite
	for _, f := range content.FavoritesIn(langOf(ctx)) {
		if f.Repo == repo {
			tool = f
		}
	}
	pic := func(show *ds.Lazy, file, width, height string) h.Node {
		return h.Img(shot.Sheet(), show.Sheet(), h.Src("/img/"+file+".webp"), h.Alt(imageAlt(tool)), h.Attr("width", width), h.Attr("height", height), h.Group(lazy()...))
	}
	v := newLightbox(ctx, []BlogPic{{Src: "/img/" + repo + ".webp", Alt: imageAlt(tool), W: 1200, H: 750}})
	return h.Article(proBox.Sheet(), partVar["cobalt"].Sheet(), v.Node(ctx),
		h.Div(splitEven.Sheet(),
			h.Div(prose.Sheet(),
				h.H3(featureName.Sheet(), proName.Sheet(), h.T(t(ctx, "sv.pro"))),
				h.P(featureText.Sheet(), h.T(t(ctx, "sv.pro.text"))),
			),
			h.Div(prose.Sheet(),
				h.P(featureText.Sheet(), h.T(t(ctx, "sv.pro.how"))),
				bullets([]string{t(ctx, "sv.pro.1"), t(ctx, "sv.pro.2"), t(ctx, "sv.pro.3"), t(ctx, "sv.pro.4")})(ctx),
				h.P(featureText.Sheet(), h.T(t(ctx, "sv.pro.you"))),
			),
		),
		h.Figure(proFigure.Sheet(),
			// Wide screens get the whole app: its ribbon and panes are the point.
			picLink(ctx, v, 0, t(ctx, "shot.alt", i18n.Str("name", tool.Title())), fullLink.Sheet(),
				pic(wideOnly, repo, "1200", "750"), pic(narrowOnly, repo+"-phone", "720", "450")),
			h.Figcaption(proCaption.Sheet(), h.Span(meta.Sheet(), h.T(t(ctx, "sv.pro.caption"))),
				widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapLG, Items: []slot{
					func(ctx context.Context) h.Node {
						return kit.Link(ctx, kit.LinkOpts{Label: msg(ctx, "enc.writeup"), Href: href(ctx, "/encores#"+repo)})
					},
					func(ctx context.Context) h.Node {
						return extTextLink(ctx, t(ctx, "onGitHub", i18n.Str("name", tool.Title())), tool.CodeURL(), "link-ext-"+repo)
					},
				}})),
		),
	)
}

// softwareKinds pairs each kind of software with a project that shows it.
var softwareKinds = []struct{ Key, Repo, Colour string }{
	{"sv.app", "CashFlux", "emerald"},
	{"sv.host", "ArticleFlux", "red"},
}

func servicesSoftware(ctx context.Context) h.Node {
	byRepo := map[string]content.Project{}
	for _, p := range content.WorkIn(langOf(ctx)) {
		byRepo[p.Repo] = p
	}
	cards := []h.Item{servicePair.Sheet(), h.Attr("data-stagger", "")}
	for _, k := range softwareKinds {
		p := byRepo[k.Repo]
		pic := shots(ctx, p.Repo, p.Name)
		if k.Repo == "CashFlux" {
			// Its home-page picture is a wide strip; this one is cut for cards.
			pic = []h.Item{h.Img(append([]h.Item{shot.Sheet(), frame.Sheet(), h.Alt(t(ctx, "shot.alt", i18n.Str("name", p.Name))), h.Attr("width", "1200"), h.Attr("height", "750"), h.Group(lazy()...)}, sized(p.Repo, cardSizes)...)...)}
		}
		desc := "shot-ext-" + strings.ToLower(p.Repo)
		linkDesc := "link-ext-" + strings.ToLower(p.Repo)
		shotItems := append([]h.Item{shotLink.Sheet(), shotExt.Sheet(), h.Attr("data-ec", "shot-ext"), h.Href(p.Href), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Attr("aria-label", t(ctx, "open", i18n.Str("name", p.Name))), h.Aria("describedby", desc), skipTab}, pic...)
		shotItems = append(shotItems,
			h.Span(shotBadge.Sheet(), h.Attr("data-ec", "shot-badge"), h.Attr("aria-hidden", "true"), cue("external")(ctx)),
			h.Span(ds.SrOnly, h.ID(desc), h.Attr("aria-hidden", "true"), h.T(t(ctx, "hero.shotExt"))),
		)
		cards = append(cards, h.Article(serviceCard.Sheet(), partVar[k.Colour].Sheet(),
			h.H3(workName.Sheet(), h.T(t(ctx, k.Key))),
			h.P(featureText.Sheet(), h.T(t(ctx, k.Key+".text"))),
			h.A(shotItems...),
			h.P(meta.Sheet(), h.T(t(ctx, k.Key+".proof"))),
			extTextLink(ctx, linkLabel(ctx, p), p.Href, linkDesc),
		))
	}
	return movement("software", "II", t(ctx, "sv.soft"), t(ctx, "sv.soft.note"), proTool(ctx), h.Div(cards...))
}

func servicesCourse(ctx context.Context) h.Node {
	items := []h.Item{steps.Sheet(), h.Attr("data-stagger", "")}
	for i := 1; i <= 4; i++ {
		k := "sv.step" + strconv.Itoa(i)
		items = append(items, h.Li(stepEntry.Sheet(),
			h.Span(stepNum.Sheet(), h.T(strconv.Itoa(i))),
			h.H3(stepName.Sheet(), h.T(t(ctx, k))),
			h.P(featureText.Sheet(), h.T(t(ctx, k+".text"))),
		))
	}
	return movement("course", "III", t(ctx, "sv.course"), t(ctx, "sv.course.note"), h.Ol(items...))
}

func servicesQuestions(ctx context.Context) h.Node {
	items := []h.Item{answers.Sheet()}
	for i := 1; i <= 4; i++ {
		k := "sv.q" + strconv.Itoa(i)
		items = append(items, kit.Disclosure(ctx, kit.DisclosureOpts{Summary: msg(ctx, k), Open: i == 1, Common: quiet,
			Body: func(ctx context.Context) h.Node { return h.P(featureText.Sheet(), h.T(t(ctx, k+".a"))) }}))
	}
	return movement("questions", "IV", t(ctx, "sv.questions"), t(ctx, "sv.questions.note"), h.Div(items...))
}

// ---- The brief --------------------------------------------------------------

// briefFields are the questions, in the order the email asks them. Each has
// a heading in the letter (.h) and a hint under the field (.hint).
var briefFields = []string{"sv.b.what", "sv.b.who", "sv.b.done", "sv.b.when"}

// brief is what the visitor has written so far. It stays in the page: it
// leaves only as an email they send themselves, or on their clipboard.
type brief struct {
	kind    *rx.Signal[string] // a message key, sv.k.*
	answers map[string]*rx.Signal[string]
}

func newBrief() *brief {
	b := &brief{kind: rx.New(""), answers: map[string]*rx.Signal[string]{}}
	for _, f := range briefFields {
		b.answers[f] = rx.New("")
	}
	return b
}

// text is the brief as the body of an email. Unanswered questions keep
// their headings, so the visitor can finish in the email.
func (b *brief) text(ctx context.Context, tr *rx.Track) string {
	var out strings.Builder
	line := func(head, body string) {
		out.WriteString(head + "\n" + body + "\n\n")
	}
	kind := ""
	if k := b.kind.Get(tr); k != "" {
		kind = t(ctx, k)
	}
	line(t(ctx, "sv.b.kind"), kind)
	for _, f := range briefFields {
		line(t(ctx, f+".h"), strings.TrimSpace(b.answers[f].Get(tr)))
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// mailto addresses the brief to Earl. A mailto query is percent-encoded with
// CRLF line breaks (RFC 6068); a plus sign would be read as a plus sign.
func mailto(subject, body string) string {
	esc := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	return "mailto:" + email + "?subject=" + esc(subject) + "&body=" + esc(strings.ReplaceAll(body, "\n", "\r\n"))
}

// longMailto is where some mail programs start cutting a mailto address.
const longMailto = 1900

func servicesBrief(ctx context.Context) h.Node {
	b := newBrief()
	link := func(tr *rx.Track) string { return mailto(t(ctx, "sv.b.subject"), b.text(ctx, tr)) }
	copied := rx.New("") // the message key shown after Copy

	kinds := make([]kit.Option, 0, 3)
	for _, k := range []string{"sv.k.site", "sv.k.soft", "sv.k.unsure"} {
		kinds = append(kinds, kit.Option{Value: k, Label: msg(ctx, k)})
	}
	form := []h.Item{briefForm.Sheet(), kit.RadioGroup(ctx, kit.RadioGroupOpts{Legend: msg(ctx, "sv.b.kind"), Name: "kind", Value: b.kind, Options: kinds, Layout: kit.RadioInline})}
	for _, f := range briefFields {
		o := kit.TextFieldOpts{Label: msg(ctx, f), Name: strings.TrimPrefix(f, "sv.b."), Value: b.answers[f], Common: kit.Common{Description: msg(ctx, f+".hint")}}
		if f != "sv.b.when" {
			o.Multiline, o.Rows, o.AutoGrow = true, 2, true
		}
		form = append(form, kit.TextField(ctx, o))
	}

	letter := []h.Item{letterBox.Sheet(), h.Attr("aria-labelledby", "letter-title"),
		h.H3(letterTitle.Sheet(), h.ID("letter-title"), h.Text(func(tr *rx.Track) string {
			if k := b.kind.Get(tr); k == "sv.k.site" || k == "sv.k.soft" {
				return t(ctx, k)
			}
			return t(ctx, "sv.b.untitled")
		})),
	}
	rows := []h.Item{letterRows.Sheet()}
	for _, f := range briefFields {
		v := b.answers[f]
		rows = append(rows, h.Div(
			h.Dt(letterHead.Sheet(), h.T(t(ctx, f+".h"))),
			h.Dd(letterText.Sheet(), h.Text(func(tr *rx.Track) string {
				if s := strings.TrimSpace(v.Get(tr)); s != "" {
					return s
				}
				return "…"
			})),
		))
	}
	letter = append(letter, h.Dl(rows...),
		h.Div(engageRow.Sheet(), h.Attr("data-ec", "engage"),
			// The address changes with the answers.
			kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "sv.b.send"), HrefFn: link, Leading: cue("send"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}}),
			kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "sv.b.copy"), Leading: cue("copy"), Variant: kit.Secondary, OnClick: func() {
				ds.Copy(b.text(ctx, rx.Untracked()), func(ok bool) {
					key, hold := "code.copied", 2*time.Second
					if !ok {
						key, hold = "sv.b.copyFailed", 6*time.Second
					}
					copied.Set(key)
					app.Go(ctx, func(context.Context) {
						time.Sleep(hold)
						copied.Set("")
					})
				})
			}}),
		),
		h.P(meta.Sheet(), h.Attr("role", "status"), h.Text(func(tr *rx.Track) string {
			if k := copied.Get(tr); k != "" {
				return t(ctx, k)
			}
			if len(link(tr)) > longMailto {
				return t(ctx, "sv.b.long")
			}
			return ""
		})),
		h.P(meta.Sheet(), h.T(t(ctx, "sv.b.private")+" "), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(email), Href: "mailto:" + email, Inherit: true})),
	)
	return movement("brief", "V", t(ctx, "sv.brief"), t(ctx, "sv.brief.note"),
		h.Div(briefSplit.Sheet(), h.Div(form...), h.Section(letter...)))
}
