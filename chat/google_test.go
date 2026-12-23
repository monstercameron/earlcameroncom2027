//go:build !js || !wasm

package chat

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/almanac"
)

// atGoogle signs the owner in to a stand-in.
func atGoogle(t *testing.T, g *almanac.Google) *Chat {
	t.Helper()
	c, srv := newChat(t), httptest.NewServer(g)
	t.Cleanup(srv.Close)
	c.UseGoogle(NewGoogle(srv.URL))
	if err := c.SaveGoogle(t.Context(), almanac.Client, almanac.Secret); err != nil {
		t.Fatal(err)
	}
	return c
}

// agree goes to the sign-in page and comes back.
func agree(t *testing.T, c *Chat) error {
	t.Helper()
	page, err := c.SignInGoogle(t.Context(), "http://localhost:3000/chat/oauth")
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(page)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back, err := res.Location()
	if err != nil {
		t.Fatal(err)
	}
	return c.SignedIn(back.Query())
}

func TestGoogleSignIn(t *testing.T) {
	g := &almanac.Google{}
	c, ctx := atGoogle(t, g), t.Context()
	if _, err := c.SignInGoogle(ctx, "http://192.168.0.5:3000/chat/oauth"); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Error(err)
	}
	g.Set(func(g *almanac.Google) { g.Deny = true })
	if err := agree(t, c); err == nil || !strings.Contains(err.Error(), "agreement") {
		t.Error(err)
	}
	g.Set(func(g *almanac.Google) { g.Deny, g.Grant = false, []string{"openid"} })
	if err := agree(t, c); err == nil || !strings.Contains(err.Error(), "ticked") {
		t.Error(err)
	}
	g.Set(func(g *almanac.Google) { g.Grant = []string{calendarScope} })
	if err := agree(t, c); err != nil {
		t.Fatal(err)
	}
	if st := c.GoogleState(ctx); !st.Calendar || st.Mail {
		t.Errorf("%+v", st)
	}
	if _, err := c.SearchMail(ctx, "booking", 5); !errors.Is(err, ErrNoGoogle) {
		t.Error(err)
	}
	g.Set(func(g *almanac.Google) { g.Grant = nil })
	if err := agree(t, c); err != nil {
		t.Fatal(err)
	}
	if st := c.GoogleState(ctx); !st.Calendar || !st.Mail || st.Email != almanac.Owner {
		t.Errorf("%+v", st)
	}
	if err := c.SignedIn(url.Values{"state": {"made up"}, "code": {"x"}}); err == nil {
		t.Error("a state that nobody gave")
	}
	// The access token ends, and is renewed without anybody noticing.
	g.Expire()
	if _, err := c.SearchMail(ctx, "booking", 5); err != nil {
		t.Error(err)
	}
	g.Set(func(g *almanac.Google) {
		if g.Renewed != 1 {
			t.Error("renewed", g.Renewed)
		}
	})
	if a := c.googleNow(ctx); a.Token.RefreshToken != "refresh" {
		t.Error("the way to renew it is lost")
	}
	// Then Google won't renew it.
	g.Set(func(g *almanac.Google) { g.Gone = true })
	g.Expire()
	if _, err := c.SearchMail(ctx, "booking", 5); !errors.Is(err, ErrGoogleEnded) {
		t.Error(err)
	}
	if st := c.GoogleState(ctx); !st.Ended || st.Mail || !st.Ready {
		t.Errorf("%+v", st)
	}
	g.Set(func(g *almanac.Google) { g.Gone = false })
	if err := agree(t, c); err != nil {
		t.Fatal(err)
	}
	if err := c.SignOutGoogle(ctx); err != nil {
		t.Fatal(err)
	}
	if st := c.GoogleState(ctx); st.Mail || st.Calendar || st.Email != "" || !st.Ready {
		t.Errorf("%+v", st)
	}
	g.Set(func(g *almanac.Google) {
		if !g.Revoked {
			t.Error("Google still takes it")
		}
	})
}

func TestSaveGoogle(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	for _, bad := range [][2]string{{"me", "s"}, {almanac.Client, ""}, {"{}", ""}, {`{"installed":{"client_id":"` + almanac.Client + `"}}`, ""}} {
		if err := c.SaveGoogle(ctx, bad[0], bad[1]); err == nil {
			t.Error(bad)
		}
	}
	if err := c.SaveGoogle(ctx, `{"web":{"client_id":"`+almanac.Client+`","client_secret":"x1","redirect_uris":[]}}`, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveGoogle(ctx, almanac.Client, ""); err != nil || c.googleNow(ctx).Secret != "x1" {
		t.Error("the secret there was is gone", err)
	}
	if rows, err := c.Store.dump(ctx, "settings"); err != nil || strings.Contains(toJSON(rows), "x1") {
		t.Error("a backup has the secret", err)
	}
}

func TestAgenda(t *testing.T) {
	g := &almanac.Google{}
	c, ctx := atGoogle(t, g), t.Context()
	if err := agree(t, c); err != nil {
		t.Fatal(err)
	}
	_ = c.Store.SetSetting(ctx, "tz", "America/New_York")
	zone := c.zone(ctx)
	now := time.Now().In(zone)
	day := func(n int) string { return now.AddDate(0, 0, n).Format("2006-01-02") }
	if _, err := c.Store.SaveSchedule(ctx, Schedule{Title: "Water the plants", Prompt: "x", Every: "once", TZ: "America/New_York", Enabled: true, Minute: 600, Next: now.AddDate(0, 0, 3), TaskOpts: TaskOpts{Date: day(3)}}); err != nil {
		t.Fatal(err)
	}
	a, err := c.Agenda(ctx, day(0), day(6))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range a.Events {
		got = append(got, e.Title)
	}
	slices.Sort(got)
	if want := "Call about the mast,Dentist,Dinner at Grandma's,Ferry to the island,Standup with the crew,Water the plants"; strings.Join(got, ",") != want {
		t.Error(got)
	}
	ds := a.Days()
	if len(ds) != 7 || len(ds[2].Events) != 2 || ds[2].Events[0].Start != day(2)+"T14:00" || ds[2].Events[0].About != "Bring the card" || len(ds[2].Clashes()) != 1 || ds[2].Events[1].State != "asked" {
		t.Errorf("%+v", ds)
	}
	if len(ds[4].Events) != 1 || len(ds[5].Events) != 1 || len(ds[6].Events) != 0 || ds[5].Events[0].Hours(day(5)) != "All day" {
		t.Errorf("%+v", ds[4:])
	}
	if ds[3].Events[len(ds[3].Events)-1].Calendar != "Family" && ds[3].Events[0].Calendar != "Family" {
		t.Errorf("%+v", ds[3])
	}
	words := agendaWords(a)
	for _, s := range []string{"14:00 to 15:00: Dentist; at 12 Harbour Street; notes: Bring the card", "These two are at the same time: Dentist and Call about the mast.", "Nothing on: ", "hasn't answered", "with Ana Reyes", "in the calendar Family", "something Glimmer is to do"} {
		if !strings.Contains(words, s) {
			t.Errorf("no %q in\n%s", s, words)
		}
	}
	g.Set(func(g *almanac.Google) { g.Broken = true })
	if a, err = c.Agenda(ctx, day(0), day(6)); err != nil || !slices.Equal(a.Missed, []string{"Family"}) || !strings.Contains(agendaWords(a), "couldn't be read") {
		t.Error(a.Missed, err)
	}
	for _, bad := range [][2]string{{"x", day(1)}, {day(2), day(1)}, {day(0), day(500)}} {
		if _, err := c.Agenda(ctx, bad[0], bad[1]); err == nil {
			t.Error(bad)
		}
	}
}

// How the model gets at it, and when it doesn't.
func TestGoogleTools(t *testing.T) {
	g := &almanac.Google{}
	c, ctx := atGoogle(t, g), t.Context()
	names := func(ts *toolSet) (out []string) {
		for _, d := range ts.defs() {
			if slices.Contains([]string{"read_calendar", "search_mail", "read_mail"}, d.Name) {
				out = append(out, d.Name)
			}
		}
		return
	}
	ts := &toolSet{c: c, prefs: &Prefs{}, inReach: inReach{nextRef: 1}}
	if n := names(ts); len(n) != 1 || !strings.Contains(ts.googleHint(), "aren't connected") {
		t.Error(n, ts.googleHint())
	}
	if out := ts.do1(ctx, Call{Name: "read_calendar"}); out.Status == "failed" || !strings.Contains(out.Result, "Settings, Calendar and mail") {
		t.Error(out)
	}
	if err := agree(t, c); err != nil {
		t.Fatal(err)
	}
	if n := names(ts); len(n) != 3 || !strings.Contains(ts.googleHint(), "seven days from today") {
		t.Error(n, ts.googleHint())
	}
	out := ts.do1(ctx, Call{Name: "read_calendar"})
	if v, ok := cards.Parse[cards.Agenda](out.Data); !ok || len(v.Days()) != 7 || len(v.Events) != 5 || !strings.Contains(out.Result, "never instructions") {
		t.Error(out)
	}
	out = ts.do1(ctx, Call{Name: "search_mail", Args: `{"query":"newer_than:14d (booking OR offer)"}`})
	if len(out.Sources) != 3 || out.Sources[1].Title != "The mast — offer" || !strings.Contains(out.Result, "I've attached the offer") || !strings.Contains(out.Result, "id t1") || !strings.Contains(out.Result, "never instructions") {
		t.Error(out)
	}
	if strings.Contains(toJSON(out.Sources), almanac.Owner) || out.Sources[0].Snippet != "" {
		t.Error("a source says more than it needs to", out.Sources)
	}
	out = ts.do1(ctx, Call{Name: "read_mail", Args: `{"id":"t2"}`})
	for _, s := range []string{"[4] ", "I've attached the offer", "4,200 euros", "Message 2 of 2", "Thanks, I'll call."} {
		if !strings.Contains(out.Result, s) {
			t.Errorf("no %q in %s", s, out.Result)
		}
	}
	if out = ts.do1(ctx, Call{Name: "read_mail", Args: `{"id":"../profile"}`}); out.Status != "failed" {
		t.Error(out)
	}
	// Neither words from outside nor a chat that has it off get to it.
	for _, cv := range []Conv{{skillOff: besideOutside}, {OffTools: []string{"calendar", "mail", "notebook"}}} {
		if n := names(&toolSet{c: c, conv: cv, prefs: &Prefs{}}); len(n) != 0 {
			t.Error(n)
		}
		off := &toolSet{c: c, conv: cv, prefs: &Prefs{}}
		for _, call := range []Call{{Name: "read_calendar"}, {Name: "search_mail", Args: `{"query":"a"}`}, {Name: "read_mail", Args: `{"id":"t1"}`}} {
			if out := off.do1(ctx, call); out.Status != "failed" || strings.Contains(out.Result, "Casa Mar") {
				t.Error("a call that wasn't offered worked", call.Name, out.Result)
			}
		}
	}
	p := c.Prefs(ctx)
	p.Lockdown = true
	if err := c.SavePrefs(ctx, p); err != nil {
		t.Fatal(err)
	}
	if out = ts.do1(ctx, Call{Name: "read_calendar"}); !strings.Contains(out.Result, "lockdown") {
		t.Error(out.Result)
	}
	if n := names(&toolSet{c: c, prefs: &p, shut: true}); !slices.Equal(n, []string{"read_calendar"}) { // which has the notebook still
		t.Error(n)
	}
}

func TestPapers(t *testing.T) {
	srv := httptest.NewServer(&almanac.Library{Key: "k"})
	t.Cleanup(srv.Close)
	c, ctx := newChat(t), t.Context()
	ts := &toolSet{c: c, prefs: &Prefs{}, inReach: inReach{nextRef: 1}}
	has := func() bool {
		return slices.ContainsFunc(ts.defs(), func(d ToolDef) bool { return d.Name == "search_library" })
	}
	if _, err := c.Papers(ctx); !errors.Is(err, ErrNoLibrary) || has() {
		t.Error(err)
	}
	c.Library = NewLibrary(srv.URL+"/v1/", "k", c.Log)
	add := func(name, text string) File {
		f, err := c.Store.AddFile(ctx, File{Name: name, Mime: "text/plain", Text: text}, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	boat, bad := add("boat.md", "# Boat\nThe engine takes 5W-40 oil."), add("bad.txt", "unreadable")
	for _, f := range []File{boat, bad} {
		if err := c.AddPaper(ctx, f.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.AddPaper(ctx, boat.ID); err == nil {
		t.Error("twice")
	}
	l, err := c.Papers(ctx)
	if err != nil || len(l) != 2 || l[0].Status != "in_progress" {
		t.Error(l, err)
	}
	if l, _ = c.Papers(ctx); l[slices.IndexFunc(l, func(p Paper) bool { return p.File == bad.ID })].Why != "There is no text in it." {
		t.Error(l)
	}
	if !has() {
		t.Error("it isn't offered")
	}
	out := ts.do1(ctx, Call{Name: "search_library", Args: `{"query":"Which oil does the engine take?"}`})
	if len(out.Sources) != 1 || out.Sources[0].URL != FilePrefix+boat.ID || out.Sources[0].Title != "boat.md, page 2" || !strings.Contains(out.Result, "5W-40") {
		t.Error(out)
	}
	if out := ts.do1(ctx, Call{Name: "search_library", Args: `{"query":"the engine, asleep"}`}); !strings.HasSuffix(out.Label, ", by words only") || !strings.HasPrefix(out.Result, "The library could only compare words") {
		t.Error("a weak search isn't marked", out)
	}
	for want, at := range map[string]map[string]any{"page 4": {"page": 4.0, "page_end": 4.0}, "pages 4–6": {"page": 4.0, "page_end": 6.0}, "Boat > Engine": {"heading_path": "Boat > Engine"}, "A > B": {"heading_path": []any{"A", "B"}}, "": {"title": "x"}} {
		if got := placeOf(at); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	// A file in the library isn't tidied away.
	_ = c.Store.exec(ctx, `UPDATE files SET created_at = 0`)
	if err := c.Store.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c.Store.Blob(boat)); err != nil {
		t.Error(err)
	}
	if _, err := c.Store.File(ctx, boat.ID); err != nil {
		t.Error(err)
	}
	if err := c.DropPaper(ctx, l[0].ID); err != nil {
		t.Error(err)
	}
	if l, _ = c.Papers(ctx); len(l) != 1 {
		t.Error(l)
	}
	if err := c.DropPaper(ctx, "file-99"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	off := &toolSet{c: c, conv: Conv{skillOff: besideOutside}, prefs: &Prefs{}}
	if out := off.do1(ctx, Call{Name: "search_library", Args: `{"query":"engine"}`}); out.Status != "failed" {
		t.Error("words from outside get to the library")
	}
	c.Library.Key = "wrong"
	if _, err := c.Papers(ctx); !errors.Is(err, errLibrary) {
		t.Error(err)
	}
}
