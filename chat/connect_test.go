package chat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Subscription-Token") != "key" || r.URL.Query().Get("freshness") != "pw" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"web":{"results":[{"url":"https://a.example/1","title":"Tides","description":"High at noon","page_age":"2026-12-01T00:00:00","extra_snippets":["Low at six"]}]}}`)
	}))
	defer srv.Close()
	braveAPI = srv.URL
	c := newChat(t)
	c.Web = NewWeb("key")
	c.Web.AllowPrivate = true
	set := &toolSet{c: c, nextRef: 4}
	call := set.do1(context.Background(), Call{Name: "web_search", Args: `{"query":"tides","freshness":"week"}`})
	if call.Status != "done" || len(call.Sources) != 1 || call.Sources[0].N != 4 || !strings.Contains(call.Result, "[4] Tides") || !strings.Contains(call.Result, "Low at six") {
		t.Errorf("%+v", call)
	}
	on := false
	for _, d := range set.defs() {
		on = on || d.Name == "web_search"
	}
	c.Web.BraveKey = ""
	for _, d := range set.defs() {
		if d.Name == "web_search" {
			t.Error("search is offered without a key")
		}
	}
	if !on {
		t.Error("search isn't offered with a key")
	}
}
