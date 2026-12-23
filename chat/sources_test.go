//go:build !js || !wasm

package chat

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// swap points package addresses at a stand-in for a test.
func swap(t *testing.T, to string, vars ...*string) {
	for _, v := range vars {
		old := *v
		*v = to
		t.Cleanup(func() { *v = old })
	}
}

func TestSources(t *testing.T) {
	c := newChat(t)
	c.Web = NewWeb("")
	c.Web.AllowPrivate = true
	busy := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		say := func(s string) { _, _ = io.WriteString(w, s) }
		switch r.URL.Path {
		case "/news":
			if busy > 0 {
				busy--
				http.Error(w, "slow down", 429)
				return
			}
			if q.Get("query") != "harbour seals" {
				t.Error(q)
			}
			say(`{"articles":[{"url":"https://a.test/1","title":"Seals return","seendate":"20261127T063000Z","domain":"a.test","language":"English"},{"url":"https://b.test/1","title":"Seals return","seendate":"20261127T063000Z","domain":"b.test","language":"English"}]}`)
		case "/doi":
			say(`{"message":{"items":[{"title":["Seals &amp; <i>herring</i>"],"author":[{"given":"Ada","family":"Byron"},{"name":"The Seal Group"}],"abstract":"<jats:p>They eat fish.</jats:p>","URL":"https://doi.org/10.1/x","container-title":["Sea Notes"],"is-referenced-by-count":7,"issued":{"date-parts":[[2020,3]]}},{"title":[]},{"title":["No date"],"issued":{"date-parts":[[null]]}}]}}`)
		case "/arxiv":
			if q.Get("search_query") != "all:harbour AND all:seals" {
				t.Error(q)
			}
			say(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>http://arxiv.org/abs/1</id><published>2024-05-06T00:00:00Z</published><title>Counting
 seals</title><summary> From the air. </summary><author><name>A</name></author><author><name>B</name></author><author><name>C</name></author><author><name>D</name></author></entry></feed>`)
		case "/tech":
			say(`{"hits":[{"objectID":"9","title":"Show HN: Seal cam","points":12,"num_comments":3,"created_at":"2025-01-02T03:04:05Z"}]}`)
		case "/ask":
			if q.Get("q") == "how to sort a slice of structs" {
				say(`{"items":[]}`)
			} else if q.Get("q") == "sort slice structs" {
				say(`{"items":[{"title":"Sort &quot;structs&quot;","body":"<p>How?</p>","link":"https://stackoverflow.com/q/1","score":5,"answer_count":2,"accepted_answer_id":3,"creation_date":86400}]}`)
			} else {
				t.Error(q)
			}
		case "/books":
			say(`{"docs":[{"key":"/works/OL1W","title":"Seal Morning","author_name":["Rowena Farre"],"first_publish_year":1957,"edition_count":9,"subject":["Seals"]}]}`)
		case "/code":
			say(`{"items":[{"full_name":"a/seal","html_url":"https://github.com/a/seal","description":"Seals","language":"Go","stargazers_count":10,"pushed_at":"2026-01-02T00:00:00Z","license":{"spdx_id":"MIT"},"archived":true}]}`)
		default:
			http.Error(w, "no", 404)
		}
	}))
	defer srv.Close()
	for v, p := range map[*string]string{&newsAPI: "/news", &doiAPI: "/doi", &arxivAPI: "/arxiv", &techAPI: "/tech", &askAPI: "/ask", &booksAPI: "/books", &codeAPI: "/code"} {
		swap(t, srv.URL+p, v)
	}
	defer func(d time.Duration) { newsWait = d }(newsWait)
	newsWait = time.Millisecond

	ts := &toolSet{c: c}
	ts.fresh()
	for _, x := range [][]string{
		{"news", "harbour seals!", "[1] Seals return (a.test)\nhttps://a.test/1 2026-11-27"},
		{"papers", "harbour seals", "[2] Counting seals (arXiv)\nhttps://arxiv.org/abs/1 2024-05-06\nA and others. From the air.", "[3] Seals & herring", "2020-03\nAda Byron, The Seal Group. Sea Notes. Cited 7 times. They eat fish.", "[4] No date"},
		{"tech", "seal", "[5] Show HN: Seal cam\nhttps://news.ycombinator.com/item?id=9 2025-01-02"},
		{"questions", "how to sort a slice of structs", `Sort "structs" (Stack Overflow)`, "2 answers, one accepted, 5 votes. How?"},
		{"books", "seal morning", "Seal Morning (Open Library)", "By Rowena Farre. 9 editions. About Seals"},
		{"code", "seal", "a/seal (GitHub)", "Seals 10 stars. In Go. Licence: MIT. No longer worked on."},
	} {
		r := ts.do1(context.Background(), Call{Name: "search_sources", Args: `{"kind":"` + x[0] + `","query":"` + x[1] + `"}`})
		for _, want := range x[2:] {
			if r.Status != "done" || !strings.Contains(r.Result, want) {
				t.Errorf("%s: no %q in %+v", x[0], want, r)
			}
		}
	}
	ts.sites = []string{"b.test"}
	if r := ts.do1(context.Background(), Call{Name: "search_sources", Args: `{"kind":"news","query":"harbour seals"}`}); !strings.HasPrefix(r.Result, "Nothing was found") {
		t.Errorf("%+v", r) // a.test is not a site to look at
	}
	if r := ts.do1(context.Background(), Call{Name: "search_sources", Args: `{"kind":"gossip","query":"x"}`}); r.Status != "failed" {
		t.Errorf("%+v", r)
	}
}

func TestAround(t *testing.T) {
	c := newChat(t)
	c.Web = NewWeb("")
	c.Web.AllowPrivate = true
	hits := 0
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/pics":
			_, _ = io.WriteString(w, strings.ReplaceAll(`{"results":[{"title":"Gone","url":"B/none","thumbnail":"B/none","license":"by","license_version":"2.0","width":10,"height":10},
				{"title":"Red [field]","url":"B/red.jpg","thumbnail":"B/none","creator":"Ann","license":"by-sa","license_version":"4.0","foreign_landing_url":"https://pics.test/1","width":300,"height":200},
				{"title":"Big","url":"B/huge","thumbnail":"B/red.jpg","license":"pdm","license_version":"1.0","foreign_landing_url":"https://pics.test/2","width":9000,"height":200},
				{"title":"Rude","url":"B/red.jpg","mature":true}]}`, "B/", base+"/"))
		case r.URL.Path == "/red.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(redPic("red.jpg"))
		case r.URL.Path == "/places" && r.URL.Query().Get("q") == "museum near Lisbon":
			_, _ = io.WriteString(w, `[{"name":"Tile Museum","display_name":"Tile Museum, x","category":"tourism","type":"museum","lat":"38.72","lon":"-9.11","osm_type":"way","osm_id":5,"address":{"road":"Rua A","house_number":"4","city":"Lisbon","country":"Portugal"},"extratags":{"contact:website":"https://tiles.test","opening_hours":"Tu-Su 10:00-18:00"}},
				{"name":"Bad","lat":"x","lon":"1"},{"name":"Trick","type":"cafe","lat":"1","lon":"1","extratags":{"website":"javascript:alert(1)"}}]`)
		case r.URL.Path == "/places":
			_, _ = io.WriteString(w, `[]`)
		case r.URL.Path == "/tile/3/1/2":
			hits++
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "png")
		default:
			http.Error(w, "no", 404)
		}
	}))
	defer srv.Close()
	base = srv.URL
	swap(t, srv.URL+"/pics", &picsAPI)
	swap(t, srv.URL+"/places", &aroundAPI)
	swap(t, srv.URL+"/tile/%d/%d/%d", &tileAPI)
	ts := &toolSet{c: c, prefs: &Prefs{Place: "Lisbon"}}
	ts.fresh()
	run := func(name, args string) Call {
		return ts.do1(context.Background(), Call{Name: name, Args: args})
	}
	r := run("find_pictures", `{"query":"red field","count":2}`)
	if r.Status != "done" || len(r.Files) != 2 || len(r.Sources) != 2 || !strings.Contains(r.Result, "[1] Red [field], by Ann, CC BY-SA 4.0") || !strings.Contains(r.Result, "![Red field](/chat/file/") || !strings.Contains(r.Result, "public domain") || len(ts.pics) == 0 {
		t.Errorf("%+v", r)
	}
	if f, _ := c.Store.File(context.Background(), r.Files[0]); f.Name != "Red [field] - Ann (CC BY-SA 4.0).jpg" {
		t.Error(f.Name)
	}
	r = run("find_places", `{"what":"museum","near":"me"}`)
	if r.Status != "done" || !strings.Contains(r.Result, "1. Tile Museum; museum; Rua A 4, Lisbon, Portugal; open: Tu-Su 10:00-18:00; website: https://tiles.test") || !strings.Contains(r.Data, `"lat":38.72`) || strings.Contains(r.Data, "javascript") || strings.Contains(r.Data, "Bad") {
		t.Errorf("%+v", r)
	}
	if r = run("find_places", `{"what":"unicorn"}`); r.Status != "done" || r.Data != "" {
		t.Errorf("%+v", r)
	}
	for range 2 {
		if b, err := c.Web.Tile(context.Background(), 3, 1, 2); err != nil || string(b) != "png" {
			t.Error(b, err)
		}
	}
	if hits != 1 {
		t.Error("a tile was fetched", hits, "times")
	}
	if _, err := c.Web.Tile(context.Background(), 3, 9, 2); err == nil {
		t.Error("there is no such tile")
	}
}
