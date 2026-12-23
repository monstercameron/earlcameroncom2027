package ui

import (
	"context"
	"encoding/json"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"

	"github.com/monstercameron/earlcameroncom2027/content"
)

// siteURL is the canonical origin; the bare domain redirects here.
const siteURL = "https://www.earlcameron.com"

// ogLocale is each language's Open Graph locale.
var ogLocale = map[string]string{"en": "en_US", "es": "es_LA"}

// pageMeta is what search results and link previews (Slack, Discord, iMessage,
// LinkedIn, X) show for a page.
type pageMeta struct {
	Path            string // the English path; each language has its own
	Title, Desc     string
	Kind            string   // og:type
	Image, ImageAlt string   // 1200x630 PNG under public/og, one per language
	LD              obj      // schema.org JSON-LD
	Extra           []h.Item // more head tags, such as article:published_time
}

func (m pageMeta) items(ctx context.Context) []h.Item {
	l := langOf(ctx)
	if m.Kind == "" {
		// A page with no kind (the 404) gets a title and description only: no
		// canonical, language versions or preview to point anywhere.
		return append([]h.Item{head.Title(m.Title), head.Meta("description", m.Desc), head.Meta("theme-color", "#2148A0")}, m.Extra...)
	}
	url := siteURL + localPath(l, m.Path)
	img := siteURL + m.Image
	items := []h.Item{
		head.Title(m.Title),
		head.Meta("description", m.Desc),
		head.Canonical(url),
		head.Meta("author", "Earl Cameron"),
		// theme-color tints the browser chrome and the accent bar on Discord embeds.
		head.Meta("theme-color", "#2148A0"),
		head.Property("og:site_name", "Earl Cameron"),
		head.Property("og:locale", ogLocale[l]),
		head.Property("og:type", m.Kind),
		head.Property("og:url", url),
		head.Property("og:title", m.Title),
		head.Property("og:description", m.Desc),
		head.Property("og:image", img),
		head.Property("og:image:type", "image/png"),
		head.Property("og:image:width", "1200"),
		head.Property("og:image:height", "630"),
		head.Property("og:image:alt", m.ImageAlt),
		head.Meta("twitter:card", "summary_large_image"),
		head.Meta("twitter:title", m.Title),
		head.Meta("twitter:description", m.Desc),
		head.Meta("twitter:image", img),
		head.Meta("twitter:image:alt", m.ImageAlt),
	}
	// Each language version names the others, and English is the default
	// for readers in any other language.
	for _, other := range langs {
		items = append(items, head.Alternate(other, siteURL+localPath(other, m.Path)))
		if other != l {
			items = append(items, head.Property("og:locale:alternate", ogLocale[other]))
		}
	}
	items = append(items, head.Alternate("x-default", siteURL+m.Path))
	items = append(items, m.Extra...)
	if m.LD != nil {
		m.LD["inLanguage"] = l
		if b, err := json.Marshal(m.LD); err == nil {
			items = append(items, head.JSONLD(string(b)))
		}
	}
	return items
}

type obj = map[string]any

func person(ctx context.Context) obj {
	return obj{
		"@type":    "Person",
		"@id":      siteURL + "/#earl",
		"name":     "Earl Cameron",
		"url":      siteURL + "/",
		"jobTitle": t(ctx, "seo.job"),
		"worksFor": obj{"@type": "Organization", "name": "UKG"},
		"email":    "mailto:" + email,
		"sameAs": []string{
			"https://github.com/monstercameron",
			"https://www.linkedin.com/in/earl-cameron/",
		},
		"knowsAbout": []string{"Go", "WebAssembly", "TypeScript", "Rust", t(ctx, "seo.knows.agents"), t(ctx, "seo.knows.web")},
	}
}

// ogImage is a page's preview image in the page's language.
func ogImage(ctx context.Context, name string) string {
	if l := langOf(ctx); l != "en" {
		return "/og/" + name + "-" + l + ".png"
	}
	return "/og/" + name + ".png"
}

func homeMeta(ctx context.Context) pageMeta {
	return pageMeta{
		Path:     "/",
		Title:    t(ctx, "seo.home.title"),
		Desc:     t(ctx, "seo.home.desc"),
		Kind:     "profile",
		Image:    ogImage(ctx, "home"),
		ImageAlt: t(ctx, "seo.home.alt"),
		LD: obj{
			"@context":   "https://schema.org",
			"@type":      "ProfilePage",
			"url":        siteURL + href(ctx, "/"),
			"name":       t(ctx, "seo.home.title"),
			"mainEntity": person(ctx),
		},
	}
}

func servicesMeta(ctx context.Context) pageMeta {
	offer := func(key string) obj {
		return obj{"@type": "Offer", "itemOffered": obj{"@type": "Service", "name": t(ctx, key)}}
	}
	return pageMeta{
		Path:     "/services",
		Title:    t(ctx, "seo.sv.title"),
		Desc:     t(ctx, "seo.sv.desc"),
		Kind:     "website",
		Image:    ogImage(ctx, "services"),
		ImageAlt: t(ctx, "seo.sv.alt"),
		LD: obj{
			"@context": "https://schema.org",
			"@type":    "WebPage",
			"url":      siteURL + href(ctx, "/services"),
			"name":     t(ctx, "seo.sv.title"),
			"mainEntity": obj{
				"@type":       "Service",
				"name":        t(ctx, "sv.title"),
				"description": t(ctx, "sv.claim"),
				"provider":    person(ctx),
				"hasOfferCatalog": obj{
					"@type": "OfferCatalog", "name": t(ctx, "sv.claim"),
					"itemListElement": []obj{offer("sv.web"), offer("sv.pro"), offer("sv.app"), offer("sv.host")},
				},
			},
		},
	}
}

func encoresMeta(ctx context.Context) pageMeta {
	favs := content.FavoritesIn(langOf(ctx))
	list := make([]obj, len(favs))
	for i, f := range favs {
		item := obj{
			"@type":          "SoftwareSourceCode",
			"name":           f.Title(),
			"description":    f.Tagline,
			"codeRepository": f.CodeURL(),
			"author":         obj{"@id": siteURL + "/#earl"},
		}
		if f.Lang != "" {
			item["programmingLanguage"] = f.Lang
		}
		if f.DemoURL != "" {
			item["url"] = f.DemoURL
		}
		list[i] = obj{"@type": "ListItem", "position": i + 1, "item": item}
	}
	return pageMeta{
		Path:     "/encores",
		Title:    t(ctx, "seo.enc.title"),
		Desc:     t(ctx, "seo.enc.desc"),
		Kind:     "website",
		Image:    ogImage(ctx, "encores"),
		ImageAlt: t(ctx, "seo.enc.alt"),
		LD: obj{
			"@context": "https://schema.org",
			"@type":    "CollectionPage",
			"url":      siteURL + href(ctx, "/encores"),
			"name":     t(ctx, "seo.enc.title"),
			"author":   person(ctx),
			"mainEntity": obj{
				"@type":           "ItemList",
				"numberOfItems":   len(list),
				"itemListElement": list,
			},
		},
	}
}
