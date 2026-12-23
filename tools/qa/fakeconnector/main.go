// Command fakeconnector serves the stand-in connector for the chat page's
// browser tests: /open is open, /keyed wants a header, and /mcp a sign-in.
// /google and /rag stand in for Google and for the document library.
package main

import (
	"cmp"
	"log"
	"net/http"
	"os"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/almanac"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func main() {
	addr := cmp.Or(os.Getenv("ADDR"), "127.0.0.1:8798")
	signIn, _ := harbour.SignIn(func() string { return "http://" + addr }, 3600)
	mux := http.NewServeMux()
	mux.Handle("/", signIn) // its well-known pages are at the root
	mux.HandleFunc("/skill-rule", func(_ http.ResponseWriter, r *http.Request) { harbour.SkillRule.Store(new(r.URL.Query().Get("is"))) })
	open := harbour.New(0)
	mux.Handle("/open", harbour.Handler(open, func(*http.Request) bool { return true }))
	mux.HandleFunc("/log", func(_ http.ResponseWriter, r *http.Request) { harbour.Write(open, r.URL.Query().Get("line")) })
	mux.Handle("/apps", harbour.Handler(harbour.Apps(), func(*http.Request) bool { return true }))
	mux.Handle("/keyed", harbour.Handler(harbour.New(0), func(r *http.Request) bool { return r.Header.Get("X-Berth") == "9" }))
	google := &almanac.Google{}
	mux.Handle("/google/", http.StripPrefix("/google", google))
	mux.HandleFunc("/google-end", func(http.ResponseWriter, *http.Request) {
		google.Set(func(g *almanac.Google) { g.Gone = true })
		google.Expire()
	})
	mux.HandleFunc("/google-back", func(http.ResponseWriter, *http.Request) { google.Set(func(g *almanac.Google) { g.Gone = false }) })
	mux.Handle("/rag/", http.StripPrefix("/rag", &almanac.Library{Key: "k"}))
	log.Fatal(http.ListenAndServe(addr, mux))
}
