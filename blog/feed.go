//go:build !js || !wasm

package blog

import (
	"context"
	"encoding/xml"
	"strings"
	"time"
)

// feedData loads the latest published posts, image sizes, and newest
// modification timestamp for feed generation.
func (s *Store) feedData(ctx context.Context, limit int) ([]Post, map[string][2]int, time.Time, error) {
	posts, _, err := s.Posts(ctx, ListQuery{Limit: limit})
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	sizes, err := s.ImageSizes(ctx)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	var updated time.Time
	for _, p := range posts {
		u := p.Updated
		if p.Published.After(u) {
			u = p.Published
		}
		if u.After(updated) {
			updated = u
		}
	}
	if updated.IsZero() {
		updated = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	}
	return posts, sizes, updated, nil
}

// Atom builds the feed of the latest published posts (RFC 4287). Full
// post HTML goes in content, so feed readers can show the whole post.
func (s *Store) Atom(ctx context.Context, site, author string, limit int) ([]byte, time.Time, error) {
	posts, sizes, updated, err := s.feedData(ctx, limit)
	if err != nil {
		return nil, time.Time{}, err
	}
	type link struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr,omitempty"`
		Type string `xml:"type,attr,omitempty"`
	}
	type text struct {
		Type string `xml:"type,attr,omitempty"`
		Body string `xml:",chardata"`
	}
	type category struct {
		Term string `xml:"term,attr"`
	}
	type entry struct {
		Title      string     `xml:"title"`
		Link       link       `xml:"link"`
		ID         string     `xml:"id"`
		Published  string     `xml:"published"`
		Updated    string     `xml:"updated"`
		Summary    *text      `xml:"summary,omitempty"`
		Content    text       `xml:"content"`
		Categories []category `xml:"category"`
	}
	type feed struct {
		XMLName  xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Title    string   `xml:"title"`
		Subtitle string   `xml:"subtitle"`
		ID       string   `xml:"id"`
		Updated  string   `xml:"updated"`
		Links    []link   `xml:"link"`
		Author   struct {
			Name string `xml:"name"`
			URI  string `xml:"uri"`
		} `xml:"author"`
		Entries []entry `xml:"entry"`
	}
	f := feed{Title: author + ": blog", Subtitle: "Notes on building software by directing coding agents.", ID: site + "/blog"}
	f.Links = []link{{Href: site + "/blog/feed.xml", Rel: "self", Type: "application/atom+xml"}, {Href: site + "/blog", Rel: "alternate", Type: "text/html"}}
	f.Author.Name, f.Author.URI = author, site
	for _, p := range posts {
		u := p.Updated
		if p.Published.After(u) {
			u = p.Published
		}
		url := site + "/blog/" + p.Slug
		e := entry{
			Title: p.Title, Link: link{Href: url, Rel: "alternate", Type: "text/html"}, ID: url,
			Published: p.Published.Format(time.RFC3339), Updated: u.Format(time.RFC3339),
			Content: text{Type: "html", Body: absolutize(Markdown(p.Body, sizes).HTML, site)},
		}
		if p.Summary != "" {
			e.Summary = &text{Type: "text", Body: p.Summary}
		}
		for _, t := range p.Tags {
			e.Categories = append(e.Categories, category{Term: t})
		}
		f.Entries = append(f.Entries, e)
	}
	f.Updated = updated.Format(time.RFC3339)
	out, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, time.Time{}, err
	}
	return append([]byte(xml.Header), out...), updated, nil
}

// RSS builds the RSS 2.0 feed of the latest published posts. Full post HTML
// goes in content:encoded so feed readers can show the whole post.
func (s *Store) RSS(ctx context.Context, site, author string, limit int) ([]byte, time.Time, error) {
	posts, sizes, updated, err := s.feedData(ctx, limit)
	if err != nil {
		return nil, time.Time{}, err
	}
	type atomLink struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Type string `xml:"type,attr"`
	}
	type guid struct {
		IsPermaLink bool   `xml:"isPermaLink,attr"`
		Value       string `xml:",chardata"`
	}
	type cdata struct {
		Body string `xml:",cdata"`
	}
	type item struct {
		Title       string   `xml:"title"`
		Link        string   `xml:"link"`
		GUID        guid     `xml:"guid"`
		PubDate     string   `xml:"pubDate"`
		Description string   `xml:"description"`
		Categories  []string `xml:"category,omitempty"`
		Content     cdata    `xml:"content:encoded"`
	}
	type channel struct {
		Title         string   `xml:"title"`
		Link          string   `xml:"link"`
		Description   string   `xml:"description"`
		Language      string   `xml:"language"`
		LastBuildDate string   `xml:"lastBuildDate"`
		AtomLink      atomLink `xml:"atom:link"`
		Items         []item   `xml:"item"`
	}
	type rss struct {
		XMLName   xml.Name `xml:"rss"`
		Version   string   `xml:"version,attr"`
		AtomNS    string   `xml:"xmlns:atom,attr"`
		ContentNS string   `xml:"xmlns:content,attr"`
		Channel   channel  `xml:"channel"`
	}
	ch := channel{
		Title:         author + ": blog",
		Link:          site + "/blog",
		Description:   "Notes on building software by directing coding agents.",
		Language:      "en",
		LastBuildDate: updated.UTC().Format(time.RFC1123Z),
		AtomLink:      atomLink{Href: site + "/blog/rss.xml", Rel: "self", Type: "application/rss+xml"},
	}
	for _, p := range posts {
		url := site + "/blog/" + p.Slug
		desc := p.Summary
		if desc == "" {
			desc = Excerpt(p.Body, 220)
		}
		html := strings.ReplaceAll(absolutize(Markdown(p.Body, sizes).HTML, site), "]]>", "]]]]><![CDATA[>")
		ch.Items = append(ch.Items, item{
			Title:       p.Title,
			Link:        url,
			GUID:        guid{IsPermaLink: true, Value: url},
			PubDate:     p.Published.UTC().Format(time.RFC1123Z),
			Description: desc,
			Categories:  p.Tags,
			Content:     cdata{Body: html},
		})
	}
	f := rss{
		Version:   "2.0",
		AtomNS:    "http://www.w3.org/2005/Atom",
		ContentNS: "http://purl.org/rss/1.0/modules/content/",
		Channel:   ch,
	}
	out, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, time.Time{}, err
	}
	return append([]byte(xml.Header), out...), updated, nil
}

// absolutize makes the site's own image and link paths absolute, because
// feed readers resolve them against the feed, not the page.
func absolutize(html, site string) string {
	r := strings.NewReplacer(`src="/`, `src="`+site+`/`, `href="/`, `href="`+site+`/`)
	return r.Replace(html)
}
