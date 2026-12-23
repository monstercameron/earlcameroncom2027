//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Searches of places that need no key: the news, papers, what programmers
// say and ask, books and code.

var (
	newsAPI  = "https://api.gdeltproject.org/api/v2/doc/doc"
	doiAPI   = "https://api.crossref.org/works"
	arxivAPI = "https://export.arxiv.org/api/query"
	techAPI  = "https://hn.algolia.com/api/v1/search"
	askAPI   = "https://api.stackexchange.com/2.3/search/advanced"
	booksAPI = "https://openlibrary.org/search.json"
	codeAPI  = "https://api.github.com/search/repositories"
	newsWait = 6 * time.Second // GDELT answers once in five seconds
)

// SourceKinds are where search_sources can look.
var SourceKinds = []string{"news", "papers", "tech", "questions", "books", "code"}

// Sources searches one kind of place.
func (w *Web) Sources(ctx context.Context, kind, q string) ([]Result, error) {
	if q = strings.Join(strings.Fields(q), " "); q == "" {
		return nil, errors.New("say what to look for")
	}
	switch kind {
	case "news":
		return w.news(ctx, q)
	case "papers":
		return w.papers(ctx, q)
	case "tech":
		return w.tech(ctx, q)
	case "questions":
		return w.questions(ctx, q)
	case "books":
		return w.books(ctx, q)
	case "code":
		return w.code(ctx, q)
	}
	return nil, errors.New("kind is one of " + strings.Join(SourceKinds, ", "))
}

// turn waits until the news may be asked again.
func (w *Web) turn(ctx context.Context) error {
	w.mu.Lock()
	at := time.Now()
	if next := w.asked.Add(newsWait); next.After(at) {
		at = next
	}
	w.asked = at
	w.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var newsOut = regexp.MustCompile(`[^\pL\pN" -]+`)

func (w *Web) news(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Articles []struct{ URL, Title, Seendate, Domain, Language string }
	}
	q = strings.TrimSpace(newsOut.ReplaceAllString(q, " "))
	v := url.Values{"query": {q}, "mode": {"artlist"}, "format": {"json"}, "maxrecords": {"12"}, "timespan": {"3months"}, "sort": {"hybridrel"}}
	var err error
	for range 3 {
		if err = w.turn(ctx); err != nil {
			return nil, err
		}
		if err = w.getJSON(ctx, "The news index", newsAPI, v, &out); err == nil || !strings.Contains(err.Error(), "429") {
			break
		}
	}
	if err != nil {
		return nil, errors.New("the news index didn't take the search; it wants three or more letters in each word, and can be busy: " + err.Error())
	}
	rs, seen := []Result{}, map[string]bool{}
	for _, a := range out.Articles {
		if t := strings.ToLower(a.Title); seen[t] {
			continue
		} else {
			seen[t] = true
		}
		day := a.Seendate
		if t, err := time.Parse("20060102T150405Z", day); err == nil {
			day = t.Format("2006-01-02")
		}
		rs = append(rs, Result{URL: a.URL, Title: a.Title + " (" + a.Domain + ")", Snippet: map[bool]string{true: "In " + a.Language + "."}[a.Language != "" && a.Language != "English"], Date: day})
	}
	return rs, nil
}

// papers asks Crossref, which knows what was published, and arXiv, which has
// it before that and to read in full.
func (w *Web) papers(ctx context.Context, q string) ([]Result, error) {
	var a, b []Result
	var errA, errB error
	var wg sync.WaitGroup
	wg.Go(func() { a, errA = w.crossref(ctx, q) })
	wg.Go(func() { b, errB = w.arxiv(ctx, q) })
	wg.Wait()
	if errA != nil && errB != nil {
		return nil, errA
	}
	return append(b, a...), nil
}

func (w *Web) crossref(ctx context.Context, q string) ([]Result, error) {
	type name struct{ Given, Family, Name string }
	var out struct {
		Message struct {
			Items []struct {
				Title    []string
				Author   []name
				Abstract string
				URL      string
				Journal  []string `json:"container-title"`
				Cited    int      `json:"is-referenced-by-count"`
				Issued   struct {
					Parts [][]int `json:"date-parts"`
				}
			}
		}
	}
	if err := w.getJSON(ctx, "Crossref", doiAPI, url.Values{"query.bibliographic": {q}, "rows": {"6"}, "select": {"title,author,abstract,URL,container-title,is-referenced-by-count,issued"}}, &out); err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, p := range out.Message.Items {
		if len(p.Title) == 0 {
			continue
		}
		var by []string
		for _, n := range p.Author {
			by = append(by, cmp.Or(strings.TrimSpace(n.Given+" "+n.Family), n.Name))
		}
		date := ""
		if d := p.Issued.Parts; len(d) > 0 {
			for i, n := range d[0] {
				if n > 0 {
					date += map[bool]string{true: "-"}[i > 0] + fmt.Sprintf("%02d", n)
				}
			}
		}
		rs = append(rs, Result{URL: p.URL, Title: plain(p.Title[0]), Date: date,
			Snippet: strings.TrimSpace(authors(by) + ". " + strings.Join(p.Journal, ", ") + fmt.Sprintf(". Cited %d times. ", p.Cited) + plain(p.Abstract))})
	}
	return rs, nil
}

func (w *Web) arxiv(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Entry []struct {
			ID        string `xml:"id"`
			Title     string `xml:"title"`
			Summary   string `xml:"summary"`
			Published string `xml:"published"`
			Author    []struct {
				Name string `xml:"name"`
			} `xml:"author"`
		} `xml:"entry"`
	}
	words := searchWords(q)
	for i := range words {
		words[i] = "all:" + words[i]
	}
	if err := w.get(ctx, "arXiv", arxivAPI, url.Values{"search_query": {strings.Join(words, " AND ")}, "max_results": {"5"}, "sortBy": {"relevance"}}, xmlTo(&out)); err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, p := range out.Entry {
		var by []string
		for _, a := range p.Author {
			by = append(by, a.Name)
		}
		date, _, _ := strings.Cut(p.Published, "T")
		rs = append(rs, Result{URL: strings.Replace(p.ID, "http://", "https://", 1), Title: plain(p.Title) + " (arXiv)", Date: date, Snippet: authors(by) + ". " + plain(p.Summary)})
	}
	return rs, nil
}

func authors(l []string) string {
	if len(l) > 3 {
		return l[0] + " and others"
	}
	return strings.Join(l, ", ")
}

func (w *Web) tech(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Hits []struct {
			ObjectID, Title, URL string
			Points               int
			Comments             int    `json:"num_comments"`
			Created              string `json:"created_at"`
			Text                 string `json:"story_text"`
		}
	}
	if err := w.getJSON(ctx, "Hacker News", techAPI, url.Values{"query": {q}, "tags": {"story"}, "hitsPerPage": {"10"}}, &out); err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, s := range out.Hits {
		talk := "https://news.ycombinator.com/item?id=" + s.ObjectID
		date, _, _ := strings.Cut(s.Created, "T")
		rs = append(rs, Result{URL: cmp.Or(s.URL, talk), Title: s.Title, Date: date, Snippet: strings.TrimSpace(fmt.Sprintf("%d points, %d comments on Hacker News: %s %s", s.Points, s.Comments, talk, plain(s.Text)))})
	}
	return rs, nil
}

func (w *Web) questions(ctx context.Context, q string) ([]Result, error) {
	type item struct {
		Title, Body, Link string
		Score             int
		Answers           int   `json:"answer_count"`
		Accepted          int   `json:"accepted_answer_id"`
		Created           int64 `json:"creation_date"`
	}
	ask := func(q string) ([]item, error) {
		var out struct{ Items []item }
		err := w.getJSON(ctx, "Stack Overflow", askAPI, url.Values{"q": {q}, "site": {"stackoverflow"}, "order": {"desc"}, "sort": {"relevance"}, "pagesize": {"8"}, "filter": {"withbody"}}, &out)
		return out.Items, err
	}
	l, err := ask(q)
	if err == nil && len(l) == 0 {
		// It wants every word; the longest few say what it is about.
		if ws := searchWords(q); len(ws) > 3 {
			l, err = ask(strings.Join(longest(ws, 3), " "))
		}
	}
	if err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, s := range l {
		rs = append(rs, Result{URL: s.Link, Title: plain(s.Title) + " (Stack Overflow)", Date: time.Unix(s.Created, 0).UTC().Format("2006-01-02"),
			Snippet: fmt.Sprintf("%d answers%s, %d votes. %s", s.Answers, map[bool]string{true: ", one accepted"}[s.Accepted > 0], s.Score, plain(s.Body))})
	}
	return rs, nil
}

// longest are the n longest words, in the order they were in.
func longest(ws []string, n int) []string {
	for len(ws) > n {
		k := 0
		for i := range ws {
			if len(ws[i]) < len(ws[k]) {
				k = i
			}
		}
		ws = append(ws[:k:k], ws[k+1:]...)
	}
	return ws
}

func (w *Web) books(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Docs []struct {
			Key, Title string
			Author     []string `json:"author_name"`
			Year       int      `json:"first_publish_year"`
			Editions   int      `json:"edition_count"`
			Pages      int      `json:"number_of_pages_median"`
			Rating     float64  `json:"ratings_average"`
			Subject    []string
			First      []string `json:"first_sentence"`
		}
	}
	if err := w.getJSON(ctx, "Open Library", booksAPI, url.Values{"q": {q}, "limit": {"8"}, "fields": {"key,title,author_name,first_publish_year,edition_count,number_of_pages_median,ratings_average,subject,first_sentence"}}, &out); err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, b := range out.Docs {
		s := "By " + cmp.Or(authors(b.Author), "someone unnamed") + fmt.Sprintf(". %d editions", b.Editions)
		if b.Pages > 0 {
			s += fmt.Sprintf(", about %d pages", b.Pages)
		}
		if b.Rating > 0 {
			s += fmt.Sprintf(", readers give it %.1f of 5", b.Rating)
		}
		if len(b.Subject) > 0 {
			s += ". About " + strings.Join(b.Subject[:min(6, len(b.Subject))], ", ")
		}
		if len(b.First) > 0 {
			s += ". It begins: " + b.First[0]
		}
		r := Result{URL: "https://openlibrary.org" + b.Key, Title: b.Title + " (Open Library)", Snippet: s}
		if b.Year > 0 {
			r.Date = fmt.Sprint(b.Year)
		}
		rs = append(rs, r)
	}
	return rs, nil
}

func (w *Web) code(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Items []struct {
			Name     string `json:"full_name"`
			URL      string `json:"html_url"`
			About    string `json:"description"`
			Language string
			Stars    int    `json:"stargazers_count"`
			Pushed   string `json:"pushed_at"`
			Archived bool
			License  struct {
				ID string `json:"spdx_id"`
			}
		}
	}
	if err := w.getJSON(ctx, "GitHub", codeAPI, url.Values{"q": {q}, "per_page": {"8"}}, &out); err != nil {
		return nil, err
	}
	rs := []Result{}
	for _, r := range out.Items {
		date, _, _ := strings.Cut(r.Pushed, "T")
		s := strings.TrimSpace(r.About) + fmt.Sprintf(" %d stars.", r.Stars)
		if r.Language != "" {
			s += " In " + r.Language + "."
		}
		if r.License.ID != "" && r.License.ID != "NOASSERTION" {
			s += " Licence: " + r.License.ID + "."
		}
		if r.Archived {
			s += " No longer worked on."
		}
		rs = append(rs, Result{URL: r.URL, Title: r.Name + " (GitHub)", Snippet: strings.TrimSpace(s), Date: date})
	}
	return rs, nil
}

var tags = regexp.MustCompile(`<[^>]*>`)

// plain is a line of text from a bit of HTML.
func plain(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, " "))), " ")
}

func xmlTo(v any) func([]byte) error { return func(b []byte) error { return xml.Unmarshal(b, v) } }

// cite writes down what a search found, numbered to be cited.
func (t *toolSet) cite(call *Call, rs []Result) {
	var b strings.Builder
	for _, r := range rs {
		if !onSites(t.sites, r.URL) {
			continue
		}
		s := t.source(r.URL, r.Title, r.Snippet, r.Date)
		call.Sources = append(call.Sources, s)
		if t.given == nil {
			t.given = given{}
		}
		t.given[plainLink(r.URL)] = true
		fmt.Fprintf(&b, "[%d] %s\n%s %s\n%s\n\n", s.N, r.Title, r.URL, r.Date, clip(r.Snippet, 900))
	}
	if len(call.Sources) == 0 {
		b.WriteString("Nothing was found. Try other words.")
	} else {
		b.WriteString("Cite a source by writing its number in square brackets after the claim, such as [" + fmt.Sprint(call.Sources[0].N) + "].")
	}
	call.Result = b.String()
}
