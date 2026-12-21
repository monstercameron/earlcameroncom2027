//go:build !js || !wasm

package blog

import (
	"context"
	"encoding/xml"
	"strings"
	"time"
)

// Atom builds the feed of the latest published posts (RFC 4287). Full
// post HTML goes in content, so feed readers can show the whole post.
func (s *Store) Atom(ctx context.Context, site, author string, limit int) ([]byte, time.Time, error) {
	posts, _, err := s.Posts(ctx, ListQuery{Limit: limit})
	if err != nil {
		return nil, time.Time{}, err
	}
	sizes, err := s.ImageSizes(ctx)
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
	var updated time.Time
	for _, p := range posts {
		u := p.Updated
		if p.Published.After(u) {
			u = p.Published
		}
		if u.After(updated) {
			updated = u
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
	if updated.IsZero() {
		updated = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	}
	f.Updated = updated.Format(time.RFC3339)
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
