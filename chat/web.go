//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
	htmlmd "github.com/JohannesKaufmann/html-to-markdown/v2"
)

// Web reads pages, and searches with Brave Search when there is a key.
type Web struct {
	BraveKey string
	// AllowPrivate lets tests reach a local server.
	AllowPrivate bool
	client       *http.Client
	mu           sync.Mutex
	asked        time.Time // when the news index was last asked, or will be
	tiles        tiles
}

// NewWeb returns a Web whose page reader can't reach private addresses, so a
// page or a reply can't make it read this network. The check runs on the
// address actually dialled, after DNS and on every redirect.
func NewWeb(braveKey string) *Web {
	w := &Web{BraveKey: braveKey}
	d := &net.Dialer{Timeout: 8 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !w.AllowPrivate && !public(ap.Addr()) {
			return errPrivate
		}
		return nil
	}}
	w.client = &http.Client{
		Timeout:   25 * time.Second,
		Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 15 * time.Second, ForceAttemptHTTP2: true},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 6 {
				return errors.New("too many redirects")
			}
			return checkURL(r.URL)
		},
	}
	return w
}

var errPrivate = errors.New("that address is on a private network")

var reserved = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2001:db8::/32", "2002::/16"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

func public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http and https addresses can be read")
	}
	if u.Hostname() == "" {
		return errors.New("the address has no host")
	}
	return nil
}

// Result is one search hit.
type Result struct{ URL, Title, Snippet, Date string }

var braveAPI = "https://api.search.brave.com/res/v1/web/search"

// ErrNoSearch means search isn't set up.
var ErrNoSearch = errors.New("web search isn't set up on this server")

// Search returns up to n results. fresh is "", day, week, month or year.
func (w *Web) Search(ctx context.Context, q, fresh string, n int) ([]Result, error) {
	if w.BraveKey == "" {
		return nil, ErrNoSearch
	}
	v := url.Values{"q": {q}, "count": {strconv.Itoa(min(n, 20))}, "text_decorations": {"false"}, "extra_snippets": {"true"}}
	if f := map[string]string{"day": "pd", "week": "pw", "month": "pm", "year": "py"}[fresh]; f != "" {
		v.Set("freshness", f)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, braveAPI+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Subscription-Token", w.BraveKey)
	req.Header.Set("Accept", "application/json")
	res, err := w.do(req)
	if err == ErrLockdown {
		return nil, err
	}
	if err != nil {
		return nil, errors.New("the search service couldn't be reached")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the search service answered %s", res.Status)
	}
	var out struct {
		Web struct {
			Results []struct {
				URL, Title, Description string
				PageAge                 string   `json:"page_age"`
				Extra                   []string `json:"extra_snippets"`
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out); err != nil {
		return nil, errors.New("the search service sent something unreadable")
	}
	rs := []Result{}
	for _, r := range out.Web.Results {
		date, _, _ := strings.Cut(r.PageAge, "T")
		rs = append(rs, Result{URL: r.URL, Title: r.Title, Snippet: strings.Join(append([]string{r.Description}, r.Extra...), " … "), Date: date})
	}
	return rs, nil
}

// Page is a web page's readable text.
type Page struct{ URL, Title, Text, Date string }

// MaxPage caps how much of a page the model gets, in characters.
const MaxPage = 60_000

// Read fetches a page and returns its article as Markdown. PDFs and Office
// files are read like attachments.
func (w *Web) Read(ctx context.Context, raw string) (Page, error) { return w.ReadFrom(ctx, raw, 0) }

// ReadFrom is Read for a page too long to read at once: it leaves out the
// characters before from.
func (w *Web) ReadFrom(ctx context.Context, raw string, from int) (Page, error) {
	p, err := w.whole(ctx, raw)
	if r := []rune(p.Text); err == nil && len(r) > MaxPage {
		if from < 0 || from >= len(r) {
			return Page{}, fmt.Errorf("the page ends at character %d", len(r))
		}
		end := min(from+MaxPage, len(r))
		if p.Text = string(r[from:end]); end < len(r) {
			p.Text += fmt.Sprintf("\n\n[These are characters %d to %d of %d. Read on with from set to %d.]", from, end, len(r), end)
		}
	}
	return p, err
}

// whole reads a page, however long it is.
func (w *Web) whole(ctx context.Context, raw string) (Page, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Page{}, errors.New("that isn't a web address")
	}
	if u.Scheme == "" {
		if u, err = url.Parse("https://" + strings.TrimSpace(raw)); err != nil {
			return Page{}, errors.New("that isn't a web address")
		}
	}
	if err := checkURL(u); err != nil {
		return Page{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Page{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; GlimmerChat/1.0; personal reader)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/pdf,text/plain;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en,es;q=0.7")
	res, err := w.do(req)
	if err != nil {
		if err == ErrLockdown {
			return Page{}, err
		}
		if errors.Is(err, errPrivate) {
			return Page{}, errPrivate
		}
		if ctx.Err() != nil {
			return Page{}, ctx.Err()
		}
		return Page{}, fmt.Errorf("%s couldn't be reached", u.Hostname())
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return Page{}, fmt.Errorf("%s answered %s", u.Hostname(), res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 30<<20))
	if err != nil {
		return Page{}, fmt.Errorf("%s stopped sending the page", u.Hostname())
	}
	final := res.Request.URL
	p := Page{URL: final.String(), Title: final.Hostname()}
	ct := strings.ToLower(res.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "pdf") || strings.HasPrefix(string(body[:min(5, len(body))]), "%PDF-"):
		d, err := ReadDoc("page.pdf", body)
		if err != nil {
			return Page{}, err
		}
		p.Title, p.Text = final.Path[strings.LastIndexByte(final.Path, '/')+1:], d.Text
	case strings.Contains(ct, "html") || ct == "":
		art, err := readability.FromReader(strings.NewReader(string(body)), final)
		if err == nil {
			var b strings.Builder
			if t := strings.TrimSpace(art.Title()); t != "" {
				p.Title = t
			}
			if at, err := art.PublishedTime(); err == nil {
				p.Date = at.Format("2006-01-02")
			}
			if art.Node != nil && art.RenderHTML(&b) == nil {
				p.Text, _ = htmlmd.ConvertString(b.String())
			}
		}
		if len(p.Text) < 200 { // not an article: take the whole page
			if t, err := htmlmd.ConvertString(string(body)); err == nil && len(t) > len(p.Text) {
				p.Text = t
			}
		}
	case strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") || strings.Contains(ct, "javascript"):
		p.Text = string(body)
	default:
		return Page{}, fmt.Errorf("%s is a %s file, which can't be read as a page", final.String(), ct)
	}
	p.Text = strings.TrimSpace(strings.ToValidUTF8(p.Text, ""))
	if p.Text == "" {
		return Page{}, errors.New("the page has no readable text; it may need JavaScript or a sign-in")
	}
	return p, nil
}
