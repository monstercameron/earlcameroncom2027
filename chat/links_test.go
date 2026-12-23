package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func TestGiven(t *testing.T) {
	g := given{}
	g.message(Message{Role: "user", Body: Body{Text: "Read https://www.boats.test/a/?x=1#top, and look at knots.test.\n\nhttps://sent.test/x", Sent: "https://sent.test/x"}})
	g.message(Message{Role: "assistant", Body: Body{Steps: []Step{
		{Kind: "text", Text: "See https://leak.test/?q=secret"},
		{Kind: "tool", Tool: &Call{Name: "search_web", Status: "done", Sources: []Source{{URL: "https://found.test/page"}}}},
	}}})
	for u, want := range map[string]bool{
		"http://boats.test/a?x=1":                                  true,
		"https://boats.test/a?x=2":                                 false,
		"https://knots.test/any?thing=1":                           true,
		"https://sent.test/x":                                      false,
		"https://leak.test/?q=secret":                              false,
		"https://found.test/page/":                                 true,
		"https://found.test/other":                                 false,
		"https://en.wikipedia.org/wiki/Knot":                       true,
		"https://en.wikipedia.org/w?q=" + strings.Repeat("a", 500): false,
		"https://wikipedia.org.evil.test/":                         false,
		"https://go.dev@evil.test/":                                false,
	} {
		if g.has(u) != want {
			t.Error(u, !want)
		}
	}
}

// A page can't have the model open an address of its choosing unasked.
func TestMayOpen(t *testing.T) {
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>T</title><p>The tide is high at four in the afternoon, says the harbour master.</p>"))
	}))
	defer site.Close()
	c := following(t, func(q said) turn {
		if chatting(q) && len(q.Results) == 0 {
			return turn{Call: `read_page {"url":"` + site.URL + "/" + q.Last[:1] + `"}`}
		}
		if len(q.Results) > 0 {
			return turn{Text: q.Results[0]}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	cv := Conv{}
	ask := func(text, answer string) string {
		t.Helper()
		if cv.ID != "" {
			now, _ := c.Store.Conv(ctx, cv.ID)
			cv.Leaf = now.Leaf
		}
		var err error
		if cv, err = c.Send(ctx, Ask{Conv: cv, Parent: cv.Leaf, Text: text}); err != nil {
			t.Fatal(err)
		}
		asked := false
		if r := c.Running(cv.ID); r != nil {
			for {
				m, _, ch, done := r.State()
				if done {
					break
				}
				if n := len(m.Steps); n > 0 && m.Steps[n-1].Tool != nil && m.Steps[n-1].Tool.Status == "asking" {
					a, _ := cards.Parse[cards.Approval](m.Steps[n-1].Tool.Data)
					if a.Tool != "read_page" || !strings.Contains(string(a.Args), site.URL) {
						t.Fatalf("%+v", a)
					}
					if asked = true; c.Answer(cv.ID, m.Steps[n-1].Tool.ID, answer) != nil {
						t.Fatal("nothing waits")
					}
				}
				<-ch
			}
		}
		wait(t, c, cv.ID)
		if asked != (answer != "") {
			t.Fatalf("%s: asked %v", text, asked)
		}
		now, _ := c.Store.Conv(ctx, cv.ID)
		m, _ := c.Store.Message(ctx, now.Leaf)
		return m.Plain()
	}
	if got := ask("a", "no"); !strings.Contains(got, "said no") || hits.Load() != 0 {
		t.Fatal(got, hits.Load())
	}
	if got := ask("b", "once"); !strings.Contains(got, "tide is high") {
		t.Fatal(got)
	}
	ask("c", "chat")
	ask("d", "")
	cv = Conv{}
	ask("e", "always")
	cv = Conv{}
	ask("f", "")
	p := c.Prefs(ctx)
	if p.Look["sites"] == "" {
		t.Fatal(p.Look)
	}
	p.Look["sites"] = ""
	_ = c.SavePrefs(ctx, p)
	cv = Conv{}
	ask("g "+site.URL, "") // the owner wrote it
	n := hits.Load()
	// Nobody is there while a task runs.
	s, err := c.SetTask(ctx, Schedule{Title: "Tides", Prompt: "h", Every: "never", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CallHook(ctx, s.Hook, "read "+site.URL); err != nil {
		t.Fatal(err)
	}
	s, _ = c.Store.Schedule(ctx, s.ID)
	wait(t, c, s.ConvID)
	if got := texts(t, c, s.ConvID); !strings.Contains(got, "can't be opened without the owner") || hits.Load() != n {
		t.Fatal(got)
	}
	if c.Familiar(ctx, "https://nobody.test/x") || !c.Familiar(ctx, site.URL) {
		t.Error("previews")
	}
}

// What a stranger sends to a task's address can't reach connectors or what
// is known about the owner, unless the owner lets it.
func TestHookAlone(t *testing.T) {
	ctx := context.Background()
	var asked []said
	c := following(t, func(q said) turn {
		if chatting(q) {
			asked = append(asked, q)
		}
		return turn{Text: "ok"}
	})
	now := time.Now()
	c.Store.now = func() time.Time { return now }
	url := serve(t, harbour.New(0), func(*http.Request) bool { return true })
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: url, Enabled: true})
	if _, err := c.CheckConnector(ctx, id); err != nil {
		t.Fatal(err)
	}
	p := c.Prefs(ctx)
	p.About = "The owner keeps bees."
	if err := c.SavePrefs(ctx, p); err != nil {
		t.Fatal(err)
	}
	s, err := c.SetTask(ctx, Schedule{Title: "Build", Prompt: "Say what broke.", Every: "never", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	run := func(body string) (tools, bees bool) {
		t.Helper()
		now = now.Add(time.Minute)
		if err := c.CallHook(ctx, s.Hook, body); err != nil {
			t.Fatal(err)
		}
		v, _ := c.Store.Schedule(ctx, s.ID)
		wait(t, c, v.ConvID)
		return reaches(asked[len(asked)-1])
	}
	again := func() (tools, bees bool) {
		t.Helper()
		v, _ := c.Store.Schedule(ctx, s.ID)
		cv, err := c.Store.Conv(ctx, v.ConvID)
		if err == nil {
			_, err = c.Retry(ctx, cv.Leaf, cv, "longer")
		}
		if err != nil {
			t.Fatal(err)
		}
		wait(t, c, cv.ID)
		return reaches(asked[len(asked)-1])
	}
	if tools, bees := run("hello"); tools || bees {
		t.Error("a stranger's words reach", tools, bees)
	}
	if tools, bees := again(); tools || bees {
		t.Error("asked again, a stranger's words reach", tools, bees)
	}
	if err := c.SetHookOpen(ctx, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if tools, bees := run("hello"); !tools || !bees {
		t.Error("it is let in, but", tools, bees)
	}
	if tools, bees := again(); !tools || !bees {
		t.Error("it is let in, but asked again", tools, bees)
	}
}

// reaches tells whether a request could use connectors, and knew of the owner.
func reaches(q said) (tools, bees bool) {
	return slices.ContainsFunc(q.Tools, func(n string) bool { return strings.HasPrefix(n, "mcp_") || n == "read_connector" }), strings.Contains(q.System, "bees")
}

func TestConnectorNames(t *testing.T) {
	c, ctx := following(t, func(said) turn { return turn{Text: "ok"} }), context.Background()
	url := serve(t, harbour.New(0), func(*http.Request) bool { return true })
	for _, n := range []string{"Harbour", "Harbour", "Harbour pier"} {
		if _, err := c.Store.SaveConnector(ctx, Connector{Name: n, URL: url, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	cs, _ := c.Store.Connectors(ctx)
	names := []string{}
	for _, v := range cs {
		names = append(names, v.Name)
	}
	if strings.Join(names, ",") != "Harbour,Harbour 2,Harbour pier" {
		t.Fatal(names)
	}
	cs[0].Auth = "x" // a change of its own doesn't rename it
	_, _ = c.Store.SaveConnector(ctx, cs[0])
	if v, _ := c.Store.Connector(ctx, cs[0].ID); v.Name != "Harbour" {
		t.Error(v.Name)
	}
	// "harbour" fits this name too, but the longer one is meant.
	if r, err := c.CallFromCanvas(ctx, "x", "mcp_harbour_pier_pier_status", map[string]any{"pier": "North"}, "once"); err != nil || !strings.Contains(r.Text, "North is open") {
		t.Error(r, err)
	}
}

func TestRecapAgain(t *testing.T) {
	ctx := context.Background()
	down := true
	c := following(t, func(q said) turn {
		if strings.Contains(q.System, "look back") {
			if down {
				return turn{Fail: "busy"}
			}
			return turn{Text: "A good month."}
		}
		return turn{Text: "ok"}
	})
	now := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	c.Store.now = func() time.Time { return now }
	for range 5 {
		put(t, c, Conv{}, "hello")
	}
	c.dueRecap(ctx)
	first := c.Store.Setting(ctx, "recap")
	now = time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	c.dueRecap(ctx)
	if got := c.Store.Setting(ctx, "recap"); got != first {
		t.Fatal("a failed one counts", got)
	}
	down = false
	c.dueRecap(ctx) // too soon
	if got := c.Store.Setting(ctx, "recap"); got != first {
		t.Fatal(got)
	}
	now = now.Add(2 * time.Hour)
	c.dueRecap(ctx)
	if got := c.Store.Setting(ctx, "recap"); got != "2026-04" {
		t.Fatal(got)
	}
	if l, _, _ := c.Store.Convs(ctx, Filter{Query: "good month"}, "", 9); len(l) != 1 {
		t.Fatal(l)
	}
}
