//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Which pages the model may open by itself. An address can carry text out:
// a hostile page could have the model open https://its.site/?q=<what it read
// elsewhere>. So only addresses that the owner wrote or a search gave are
// opened freely, and those on sites that nobody can listen in on. For any
// other the owner is asked.

// openSites belong to publishers who don't show one visitor what another
// asked for.
var openSites = strings.Fields(`wikipedia.org wikimedia.org wiktionary.org wikidata.org wikibooks.org arxiv.org github.com raw.githubusercontent.com go.dev golang.org mozilla.org w3.org whatwg.org
	python.org rust-lang.org docs.rs nodejs.org npmjs.com pypi.org typescriptlang.org react.dev stackoverflow.com stackexchange.com learn.microsoft.com developer.apple.com developer.android.com kubernetes.io
	sqlite.org postgresql.org kernel.org debian.org archlinux.org nih.gov nasa.gov noaa.gov weather.gov census.gov loc.gov europa.eu who.int un.org gov.uk nhs.uk gutenberg.org openlibrary.org openstreetmap.org
	bbc.com bbc.co.uk reuters.com apnews.com npr.org theguardian.com nytimes.com nature.com science.org britannica.com ietf.org rfc-editor.org`)

var (
	fullLink = regexp.MustCompile(`(?i)https?://[^\s<>"'` + "`" + `\]})]+`)
	bareLink = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,24}\b(?:/[^\s<>"'` + "`" + `\]})]*)?`)
)

// plainLink is an address without what makes no difference: its scheme, a
// fragment, www, a slash at the end.
func plainLink(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), ".,;:!?")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	out := strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

// linksIn are the addresses in what someone wrote.
func linksIn(text string) []string {
	out := []string{}
	for _, l := range append(fullLink.FindAllString(text, -1), bareLink.FindAllString(text, -1)...) {
		if l = plainLink(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// given are the addresses that the owner wrote or a search gave.
type given map[string]bool

func (g given) write(text string) {
	for _, l := range linksIn(text) {
		g[l] = true
		if !strings.ContainsAny(l, "/?") { // a whole site
			g["."+l] = true
		}
	}
}

func (g given) message(m Message) {
	if m.Role == "user" {
		g.write(strings.Replace(m.Text, m.Sent, "", 1)) // what a stranger sent doesn't count
		for _, s := range m.Sites {
			g.write(s)
		}
		return
	}
	for _, s := range m.Steps {
		if s.Kind == "said" {
			g.write(s.Text)
		}
		if s.Tool != nil {
			g.call(*s.Tool)
		}
	}
}

// call takes in what a search found, but not the links of a page that was
// read, or what a connector says.
func (g given) call(c Call) {
	if c.Name == "read_page" && c.Status != "done" {
		return
	}
	for _, s := range c.Sources {
		g[plainLink(s.URL)] = true
	}
}

func (g given) has(raw string) bool {
	l := plainLink(raw)
	if l == "" {
		return false
	}
	host, _, _ := strings.Cut(l, "/")
	host, _, _ = strings.Cut(host, "?")
	return g[l] || g["."+host] || onSites(openSites, "https://"+host) && len(l) < 400
}

// mayOpen gets the owner's word for a page that nobody asked for.
func (t *toolSet) mayOpen(ctx context.Context, call Call, raw string) error {
	if t.given == nil {
		t.given = given{}
	}
	if t.given.has(raw) || len(t.sites) > 0 && onSites(t.sites, raw) {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	host := strings.TrimPrefix(strings.ToLower(Host(raw)), "www.")
	if host == "" {
		return errors.New("that isn't an address")
	}
	key := t.conv.ID + " open " + host
	t.c.mu.Lock()
	ok := t.c.allowed[key]
	t.c.mu.Unlock()
	if ok || slices.Contains(strings.Fields(t.wants().Look["sites"]), host) {
		return nil
	}
	if t.alone || t.unheard {
		return errors.New("this page can't be opened without the owner, who isn't here: only addresses that the owner gave or a search returned can be. Use those, or search for it, or give the address in your answer")
	}
	v, err := t.askOwner(ctx, call, cards.Approval{Tool: "read_page", Title: host, Args: argsOf(map[string]any{"address": raw})}, "Glimmer would like to open a page at "+host+". Allow it?")
	if err != nil {
		t.unheard = ctx.Err() == nil // don't wait as long for the next one
		return err
	}
	switch v {
	case "always":
		if err := t.c.ChangePrefs(ctx, func(p *Prefs) error {
			if l := strings.Fields(p.Look["sites"]); !slices.Contains(l, host) {
				p.Look["sites"] = strings.Join(append(l, host), " ")
			}
			t.prefs = p
			return nil
		}); err != nil {
			return err
		}
		t.c.Tell(Event{Kind: "shelf"})
	case "chat":
		t.c.mu.Lock()
		if t.c.allowed == nil {
			t.c.allowed = map[string]bool{}
		}
		t.c.allowed[key] = true
		t.c.mu.Unlock()
	case "once":
	default:
		return errors.New("the owner said no to this page. Go on without it")
	}
	return nil
}

func argsOf(v any) []byte { return []byte(toJSON(v)) }

// Familiar says whether a link in a chat may be looked at before the owner
// opens it.
func (c *Chat) Familiar(ctx context.Context, link string) bool {
	g := given{}
	if g.has(link) {
		return true
	}
	ms, err := list(ctx, c.Store, scanMsg, `SELECT `+msgCols+` FROM messages WHERE instr(body, ?) > 0 LIMIT 200`, Host(link))
	if err != nil {
		return false
	}
	for _, m := range ms {
		g.message(m)
	}
	return g.has(link)
}
