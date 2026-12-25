package ui

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The blog: a list of posts (all, or one tag's), and each post. Posts are
// written in English; on the Spanish pages the chrome is Spanish and each
// post's own text is marked lang="en" (WCAG 3.1.2).

// blogRoutes registers the public pages in every language.
func blogRoutes(mux *router.Mux) {
	for _, l := range langs {
		// detachLoad works around GoWebFrameWerks#273 on js/wasm.
		list := router.Loaded(detachLoad(loadList), func(ctx context.Context, rc *router.Context, d rx.Read[BlogList]) h.Node {
			return BlogListPage(withLang(ctx, l), rc, d)
		})
		post := router.Loaded(detachLoad(loadPost), func(ctx context.Context, rc *router.Context, d rx.Read[BlogPost]) h.Node {
			return BlogPostPage(withLang(ctx, l), d)
		})
		// The list pages again on ?page=, without a remount.
		mux.Handle(localPath(l, "/blog"), list, router.RevalidateOnQuery("page"))
		mux.Handle(localPath(l, "/blog/tag/{tag}"), list, router.RevalidateOnQuery("page"))
		mux.Handle(localPath(l, "/blog/{slug}"), post)
	}
}

func loadList(ctx context.Context, rc *router.Context) (BlogList, error) {
	page, _ := strconv.Atoi(rc.PeekQuery("page"))
	return ListPosts.Call(ctx, BlogListIn{Tag: rc.PeekPathValue("tag"), Page: page})
}

// loadPost turns a missing post into the site's 404; other failures show
// the error page.
func loadPost(ctx context.Context, rc *router.Context) (BlogPost, error) {
	p, err := ReadPost.Call(ctx, rc.PeekPathValue("slug"))
	if statusOf(err) == 404 {
		return BlogPost{}, router.ErrRouteNotFound
	}
	return p, err
}

// proseHTML is what a post's HTML may contain. The server renders Markdown
// without raw HTML, so this is a second line of defence.
var proseHTML = sanitize.ProsePolicy()

// postDate parses an RFC 3339 time; the zero time if it isn't one.
func postDate(s string) time.Time {
	d, _ := time.Parse(time.RFC3339, s)
	return d
}

// fullDate is a date in words: "December 21, 2026", "21 de diciembre de 2026".
func fullDate(ctx context.Context, d time.Time) string {
	if langOf(ctx) == "es" {
		return strconv.Itoa(d.Day()) + " de " + monthsES[d.Month()-1] + " de " + strconv.Itoa(d.Year())
	}
	return d.Format("January 2, 2006")
}

// timeEl is a <time> with its machine-readable value.
func timeEl(ctx context.Context, iso string, items ...h.Item) h.Node {
	return h.Time(append([]h.Item{h.Attr("datetime", iso), h.T(fullDate(ctx, postDate(iso)))}, items...)...)
}

func readingTime(ctx context.Context, minutes int) string {
	if minutes <= 1 {
		return t(ctx, "blog.min.one")
	}
	return t(ctx, "blog.min", i18n.Str("n", strconv.Itoa(minutes)))
}

// postPath is a post's address in the page's language.
func postPath(ctx context.Context, slug string) string { return href(ctx, "/blog/"+slug) }

func tagPath(ctx context.Context, tag string) string { return href(ctx, "/blog/tag/"+tag) }

// BlogListPage is the list of posts, newest first, ten to a page.
func BlogListPage(ctx context.Context, rc *router.Context, data rx.Read[BlogList]) h.Node {
	d := data.Peek()
	return page(ctx, blogMeta(ctx, d), func(ctx context.Context) h.Node {
		// The list re-renders when ?page= loads another page in place.
		key := func(t *rx.Track) string { d := data.Get(t); return d.Tag + "/" + strconv.Itoa(d.Page) }
		return h.WithContext(ctx, h.Key(key, func(ctx context.Context, _ string) h.Node { return blogList(ctx, data.Peek()) }))
	})
}

func blogList(ctx context.Context, d BlogList) h.Node {
	title := t(ctx, "blog.title")
	claim := t(ctx, "blog.claim")
	if d.Tag != "" {
		title = t(ctx, "blog.tagged", i18n.Str("tag", d.Tag))
		claim = t(ctx, "blog.taggedN", i18n.Str("n", strconv.Itoa(d.Total)))
	}
	owner, onOwner := ownerRef()
	top := h.Header(heroWrap.Sheet(), onOwner,
		h.P(heroRole.Sheet(), enterRole.Sheet(), signature(ctx), h.Span(h.T(t(ctx, "blog.role")))),
		h.H1(heroName.Sheet(), enterName.Sheet(), h.T(title)),
		h.P(heroClaim.Sheet(), enterClaim.Sheet(), h.T(claim)),
		h.Div(blogMetaRow.Sheet(), enterBody.Sheet(),
			h.Span(feedLinks.Sheet(),
				h.Span(h.T(t(ctx, "blog.feed")+" ")),
				h.A(feedLink.Sheet(), h.Href("/blog/feed.xml"), h.Attr("type", "application/atom+xml"), h.T("Atom")),
				h.Span(h.Attr("aria-hidden", "true"), h.T("·")),
				h.A(feedLink.Sheet(), h.Href("/blog/rss.xml"), h.Attr("type", "application/rss+xml"), h.T("RSS")),
			),
			h.WithContext(ctx, h.If(owner.Get, func(ctx context.Context) h.Node {
				return h.Span(ownerBar.Sheet(), h.Attr("data-ec", "blog-edit"),
					kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "blog.newPost"), Href: "/admin/posts/new", Leading: cue("plus"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}}),
					router.Link("/admin/posts", tagLink.Sheet(), h.T(t(ctx, "blog.manage"))),
				)
			})),
		),
	)
	// With no tags yet there is no margin column.
	body := []h.Item{blogWrap.Sheet(), enterBody.Sheet()}
	if len(d.Tags) > 0 {
		body = []h.Item{blogBody.Sheet(), enterBody.Sheet(), tagIndex(ctx, d)}
	}
	if len(d.Posts) == 0 {
		body = append(body, h.Div(postsCol.Sheet(), h.P(featureText.Sheet(), h.T(t(ctx, "blog.empty"))),
			h.Div(row(ctx, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "enc.all"), Href: href(ctx, "/encores"), Trailing: cue("arrow-right"), Variant: kit.Secondary})
			}))))
	} else {
		posts := []h.Item{postsCol.Sheet()}
		for i, p := range d.Posts {
			posts = append(posts, postEntry(ctx, p, i))
		}
		col := []h.Item{postsCol.Sheet(), h.Div(posts...)}
		if d.Pages > 1 {
			col = append(col, pager(ctx, d))
		}
		body = append(body, h.Div(col...))
	}
	return h.Div(blogWrap.Sheet(), top, h.Div(body...))
}

// postEntry is one post in the list: the date in the margin, the title in
// the display face, the summary, and how long it takes to read.
func postEntry(ctx context.Context, p BlogCard, i int) h.Node {
	tags := []h.Item{tagRow.Sheet()}
	tags = append(tags, h.Span(h.T(readingTime(ctx, p.Minutes))))
	for _, tag := range p.Tags {
		tags = append(tags, router.Link(tagPath(ctx, tag), tagLink.Sheet(), h.T("#"+tag)))
	}
	return h.Article(postItem.Sheet(), partVar[cycle[i%len(cycle)]].Sheet(),
		h.Attr("aria-labelledby", "post-"+p.Slug),
		timeEl(ctx, p.Date, postWhen.Sheet()),
		h.Div(postText.Sheet(),
			h.H2(postTitle.Sheet(), h.ID("post-"+p.Slug), router.Link(postPath(ctx, p.Slug), postLink.Sheet(), h.T(p.Title))),
			h.P(postSummary.Sheet(), h.Lang("en"), h.T(p.Summary)),
			h.P(tags...),
		),
	)
}

// tagIndex lists every tag with its count; the current one is marked.
func tagIndex(ctx context.Context, d BlogList) h.Node {
	items := []h.Item{tagList.Sheet()}
	all := []h.Item{tagLink.Sheet(), h.T(t(ctx, "blog.all"))}
	if d.Tag == "" {
		all = append(all, h.Attr("aria-current", "page"))
	}
	items = append(items, h.Li(router.Link(href(ctx, "/blog"), all...)))
	for _, tg := range d.Tags {
		link := []h.Item{tagLink.Sheet(), h.T("#" + tg.Tag), h.Span(tagCount.Sheet(), h.T(" "+strconv.Itoa(tg.Count)))}
		if tg.Tag == d.Tag {
			link = append(link, h.Attr("aria-current", "page"))
		}
		items = append(items, h.Li(router.Link(tagPath(ctx, tg.Tag), link...)))
	}
	return h.Nav(tagNav.Sheet(), h.Attr("aria-label", t(ctx, "blog.tags")), h.Ul(items...))
}

// pager links to the newer and older pages of the list.
func pager(ctx context.Context, d BlogList) h.Node {
	base := href(ctx, "/blog")
	if d.Tag != "" {
		base = tagPath(ctx, d.Tag)
	}
	at := func(n int) string {
		if n <= 1 {
			return base
		}
		return base + "?page=" + strconv.Itoa(n)
	}
	items := []slot{}
	if d.Page > 1 {
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "blog.newer"), Href: at(d.Page - 1), Variant: kit.Secondary})
		})
	}
	if d.Page < d.Pages {
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: msg(ctx, "blog.older"), Href: at(d.Page + 1), Trailing: cue("arrow-right"), Variant: kit.Secondary})
		})
	}
	return h.Nav(pagerRow.Sheet(), h.Attr("aria-label", t(ctx, "blog.pages")),
		h.P(meta.Sheet(), h.T(t(ctx, "blog.pageOf", i18n.Str("n", strconv.Itoa(d.Page)), i18n.Str("of", strconv.Itoa(d.Pages))))),
		row(ctx, items...))
}

// BlogPostPage is one post.
func BlogPostPage(ctx context.Context, data rx.Read[BlogPost]) h.Node {
	p := data.Peek()
	return page(ctx, postMeta(ctx, p), func(ctx context.Context) h.Node { return postBody(ctx, p) })
}

func postBody(ctx context.Context, p BlogPost) h.Node {
	owner, onOwner := ownerRef()
	editHref := "/admin/posts"
	if p.ID != 0 {
		editHref = "/admin/posts/" + strconv.FormatInt(p.ID, 10)
	}
	byline := []h.Item{postByline.Sheet(), onOwner, timeEl(ctx, p.Date), h.Span(h.T(readingTime(ctx, p.Minutes)))}
	if up := postDate(p.Updated); up.Sub(postDate(p.Date)) > 24*time.Hour {
		byline = append(byline, h.Span(h.T(t(ctx, "blog.updated")+" "), timeEl(ctx, p.Updated)))
	}
	byline = append(byline, h.WithContext(ctx, h.If(owner.Get, func(ctx context.Context) h.Node {
		return router.Link(editHref, editPostLink.Sheet(), h.Attr("data-ec", "post-edit"), h.T(t(ctx, "blog.editPost")))
	})))
	top := []h.Item{postHead.Sheet(),
		h.P(heroRole.Sheet(), enterRole.Sheet(), signature(ctx), router.Link(href(ctx, "/blog"), backLink.Sheet(), h.T(t(ctx, "blog.role")))),
		h.H1(postH1.Sheet(), enterName.Sheet(), h.ID("post-title"), h.Lang("en"), h.T(p.Title)),
	}
	if p.Summary != "" {
		top = append(top, h.P(postDek.Sheet(), enterClaim.Sheet(), h.Lang("en"), h.T(p.Summary)))
	}
	top = append(top, h.P(byline...))
	article := []h.Item{postArticle.Sheet(), h.Attr("aria-labelledby", "post-title"), h.Header(top...)}
	var cover *BlogPic
	if p.Cover != "" {
		cover = &BlogPic{Src: p.Cover, Small: p.CoverSmall, W: p.CoverW, H: p.CoverH}
	}
	var inViewer *BlogPic
	if cover != nil {
		c := *cover
		c.Alt = p.Title
		inViewer = &c
	}
	v := newLightbox(ctx, viewerPics(inViewer, p.Blocks))
	first := 0
	if cover != nil {
		// The cover is the first thing on the page that isn't text, so it
		// loads first; it is decorative (the title says what the post is).
		article = append(article, picLink(ctx, v, 0, t(ctx, "pic.cover"),
			coverLink.Sheet(), picImage(*cover, "(min-width: 64rem) 64rem, 100vw", postCover.Sheet(), h.Attr("fetchpriority", "high"), h.Attr("loading", "eager"))))
		first = 1
	}
	main := []h.Item{postGrid.Sheet()}
	if len(p.Headings) >= 3 {
		main = append(main, contents(ctx, p.Headings))
	}
	main = append(main, h.Div(proseArea.Sheet(), postBlocks(ctx, p.Blocks, v, first)))
	article = append(article, h.Div(main...), postFooter(ctx, p), v.Node(ctx))
	return h.Article(article...)
}

// contents lists a long post's sections beside it on wide screens.
func contents(ctx context.Context, hs []BlogHeading) h.Node {
	items := []h.Item{tocList.Sheet()}
	for _, x := range hs {
		li := []h.Item{h.A(tocLink.Sheet(), h.Href("#"+x.ID), h.Lang("en"), h.T(x.Text))}
		if x.Level > 2 {
			li = append(li, tocSub.Sheet())
		}
		items = append(items, h.Li(li...))
	}
	return h.Nav(tocBox.Sheet(), h.Attr("aria-labelledby", "toc-title"),
		h.H2(tocTitle.Sheet(), h.ID("toc-title"), h.T(t(ctx, "blog.contents"))),
		h.Ol(items...))
}

// postFooter has the tags and the neighbouring posts.
func postFooter(ctx context.Context, p BlogPost) h.Node {
	items := []h.Item{postFoot.Sheet()}
	if len(p.Tags) > 0 {
		tags := []h.Item{tagRow.Sheet(), h.Span(h.T(t(ctx, "blog.filed")))}
		for _, tag := range p.Tags {
			tags = append(tags, router.Link(tagPath(ctx, tag), tagLink.Sheet(), h.T("#"+tag)))
		}
		items = append(items, h.P(tags...))
	}
	nb := []h.Item{neighbours.Sheet(), h.Attr("aria-label", t(ctx, "blog.more"))}
	if p.Newer != nil {
		nb = append(nb, router.Link(postPath(ctx, p.Newer.Slug), neighbour.Sheet(), partVar["cobalt"].Sheet(),
			h.Span(meta.Sheet(), h.T(t(ctx, "blog.newerPost"))), h.Span(neighbourName.Sheet(), h.Lang("en"), h.T(p.Newer.Title))))
	}
	if p.Older != nil {
		nb = append(nb, router.Link(postPath(ctx, p.Older.Slug), neighbour.Sheet(), neighbourOlder.Sheet(), partVar["red"].Sheet(),
			h.Span(meta.Sheet(), h.T(t(ctx, "blog.olderPost"))), h.Span(neighbourName.Sheet(), h.Lang("en"), h.T(p.Older.Title))))
	}
	if len(nb) > 2 {
		items = append(items, h.Nav(nb...))
	}
	items = append(items, h.P(router.Link(href(ctx, "/blog"), backLink.Sheet(), h.T(t(ctx, "blog.back")))))
	return h.Footer(items...)
}

// blogMeta describes the list for search results and link previews. Pages
// after the first and tag lists are left out of the index; they repeat the
// posts.
func blogMeta(ctx context.Context, d BlogList) pageMeta {
	path := "/blog"
	title := t(ctx, "seo.blog.title")
	if d.Tag != "" {
		path = "/blog/tag/" + d.Tag
		title = t(ctx, "blog.tagged", i18n.Str("tag", d.Tag)) + ", Earl Cameron"
	}
	m := pageMeta{
		Path:     path,
		Title:    title,
		Desc:     t(ctx, "seo.blog.desc"),
		Kind:     "website",
		Image:    ogImage(ctx, "home"),
		ImageAlt: t(ctx, "seo.home.alt"),
		LD: obj{
			"@context": "https://schema.org",
			"@type":    "Blog",
			"url":      siteURL + href(ctx, "/blog"),
			"name":     t(ctx, "seo.blog.title"),
			"author":   obj{"@id": siteURL + "/#earl"},
		},
	}
	m.Extra = append(m.Extra, feedMeta(ctx)...)
	if d.Tag != "" || d.Page > 1 {
		m.Extra = append(m.Extra, head.Robots("noindex, follow"))
	}
	return m
}

// feedMeta lets a feed reader find the feeds from any blog page.
func feedMeta(ctx context.Context) []h.Item {
	title := t(ctx, "seo.blog.title")
	return []h.Item{
		head.Link("alternate", "/blog/feed.xml", head.WithLinkType("application/atom+xml"), head.WithLinkTitle(title+" (Atom)")),
		head.Link("alternate", "/blog/rss.xml", head.WithLinkType("application/rss+xml"), head.WithLinkTitle(title+" (RSS)")),
	}
}

func postMeta(ctx context.Context, p BlogPost) pageMeta {
	desc := p.Summary
	ld := obj{
		"@context":         "https://schema.org",
		"@type":            "BlogPosting",
		"headline":         p.Title,
		"description":      desc,
		"datePublished":    p.Date,
		"dateModified":     p.Updated,
		"url":              siteURL + "/blog/" + p.Slug,
		"mainEntityOfPage": siteURL + "/blog/" + p.Slug,
		"author":           obj{"@type": "Person", "@id": siteURL + "/#earl", "name": "Earl Cameron", "url": siteURL + "/"},
		"keywords":         p.Tags,
		"inLanguage":       "en",
	}
	m := pageMeta{
		Path:     "/blog/" + p.Slug,
		Title:    p.Title + ", Earl Cameron",
		Desc:     desc,
		Kind:     "article",
		Image:    ogImage(ctx, "home"),
		ImageAlt: t(ctx, "seo.home.alt"),
		LD:       ld,
	}
	if p.Cover != "" {
		ld["image"] = siteURL + p.Cover
	}
	m.Extra = append(m.Extra, feedMeta(ctx)...)
	m.Extra = append(m.Extra,
		head.Property("article:published_time", p.Date),
		head.Property("article:modified_time", p.Updated))
	for _, tag := range p.Tags {
		m.Extra = append(m.Extra, head.Property("article:tag", tag))
	}
	return m
}
