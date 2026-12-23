package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	"github.com/monstercameron/earlcameroncom2027/cards"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func serve(t *testing.T, srv *mcp.Server, ok func(*http.Request) bool) string {
	web := httptest.NewServer(harbour.Handler(srv, ok))
	t.Cleanup(web.Close)
	return web.URL
}

func TestConnector(t *testing.T) {
	url := serve(t, harbour.New(0), func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer s3cret" && r.Header.Get("X-Berth") == "9"
	})
	c := following(t, func(q said) turn {
		if chatting(q) && len(q.Results) == 0 && strings.HasPrefix(q.Last, "mcp_") {
			return turn{Call: q.Last}
		}
		if len(q.Results) > 0 {
			return turn{Text: q.Results[0]}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	cn := Connector{Name: "Harbour", URL: url, Auth: "Bearer wrong", Enabled: true, ConnOpts: ConnOpts{Headers: map[string]string{"X-Berth": "9"}}}
	cn.ID, _ = c.Store.SaveConnector(ctx, cn)
	if _, err := c.CheckConnector(ctx, cn.ID); err == nil {
		t.Error("connected without the token")
	}
	cn.Auth = "Bearer s3cret"
	_, _ = c.Store.SaveConnector(ctx, cn)
	got, err := c.CheckConnector(ctx, cn.ID)
	if err != nil || len(got.Tools) != 4 || !got.Data || len(got.Prompts) != 1 || got.Prompts[0].Args[0].Label != "day" {
		t.Fatalf("%+v %v", got, err)
	}
	// A tool that only reads runs; one that changes things waits for a word.
	cv, m := put(t, c, Conv{}, `mcp_harbour_pier_status {"pier":"North"}`)
	if strings.TrimSpace(m.Plain()) != "North is open" {
		t.Errorf("%+v", m.Steps)
	}
	asking := func(ask string) (string, cards.Approval) {
		t.Helper()
		now, _ := c.Store.Conv(ctx, cv.ID)
		if _, err := c.Send(ctx, Ask{Conv: now, Parent: now.Leaf, Text: ask}); err != nil {
			t.Fatal(err)
		}
		r := c.Running(cv.ID)
		for {
			m, _, ch, done := r.State()
			if done {
				return "", cards.Approval{}
			}
			if n := len(m.Steps); n > 0 && m.Steps[n-1].Tool != nil && m.Steps[n-1].Tool.Status == "asking" {
				a, _ := cards.Parse[cards.Approval](m.Steps[n-1].Tool.Data)
				return m.Steps[n-1].Tool.ID, a
			}
			<-ch
		}
	}
	ends := func() string {
		wait(t, c, cv.ID)
		now, _ := c.Store.Conv(ctx, cv.ID)
		m, _ := c.Store.Message(ctx, now.Leaf)
		return m.Plain()
	}
	const shut = `mcp_harbour_close_pier {"pier":"South"}`
	id, a := asking(shut)
	if a.Title != "Close a pier" || string(a.Args) != `{"pier":"South"}` {
		t.Errorf("%+v", a)
	}
	if err := c.Answer(cv.ID, id, "no"); err != nil {
		t.Fatal(err)
	}
	if s := ends(); !strings.Contains(s, "the owner said no") {
		t.Error(s)
	}
	id, _ = asking(shut)
	_ = c.Answer(cv.ID, id, "once")
	if s := ends(); !strings.Contains(s, "South is now closed") {
		t.Error(s)
	}
	if err := c.Answer(cv.ID, id, "once"); err == nil {
		t.Error("nothing was waiting")
	}
	id, _ = asking(shut)
	_ = c.Answer(cv.ID, id, "always")
	ends()
	if got, _ := c.Store.Connector(ctx, cn.ID); got.Rules["close_pier"] != "allow" {
		t.Errorf("%v", got.Rules)
	}
	if id, _ := asking(shut); id != "" {
		t.Error("asked again")
	}
	if s := ends(); !strings.Contains(s, "South is now closed") {
		t.Error(s)
	}
	// A question from the connector itself.
	id, _ = asking(`mcp_harbour_book {"pier":"East"}`)
	run := c.Running(cv.ID)
	st, _, _, _ := run.State()
	f, _ := cards.Parse[cards.Form](st.Steps[0].Tool.Data)
	if f.Connector != "Harbour" || f.Message != "For how long?" || len(f.Fields) != 3 || f.Fields[0].Kind != "choice" || f.Fields[2].Label != "Nights" || f.Fields[2].Value != "2" || f.Fields[1].Kind != "boolean" {
		t.Errorf("%+v", f)
	}
	_ = c.Answer(cv.ID, id, `{"action":"accept","content":{"nights":3,"side":"port"}}`)
	if s := ends(); !strings.Contains(s, "accept 3") {
		t.Error(s)
	}
	// Never means that it isn't offered.
	_ = c.Store.SetRule(ctx, cn.ID, "pier_status", "never")
	ts := &toolSet{c: c}
	var done func()
	ts.mcp, done = c.connectors(ctx, nil, ts.elicit)
	defer done()
	if _, ok := ts.mcp["mcp_harbour_pier_status"]; ok || len(ts.mcp) != 3 {
		t.Errorf("%v", ts.mcp)
	}
	ts.conv.OffTools = []string{"mcp:Harbour"}
	for _, d := range ts.defs() {
		if strings.HasPrefix(d.Name, "mcp_") {
			t.Error("a connector that is off still offers tools")
		}
	}
	// Prompts and things to attach.
	if s, err := c.ConnectorPrompt(ctx, cn.ID, "log_entry", map[string]string{"day": "Monday"}); err != nil || s != "Write the log for Monday" {
		t.Error(s, err)
	}
	items, err := c.ConnectorItems(ctx, cn.ID)
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	if f, err := c.ConnectorFile(ctx, cn.ID, items[1].URI, items[1].Name); err != nil || f.Name != "rules.md" || f.Text != "No wake." {
		t.Error(f, err)
	}
}

func TestConnectorFiles(t *testing.T) {
	url := serve(t, harbour.New(0), func(*http.Request) bool { return true })
	c, ctx := newChat(t), t.Context()
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: url, Enabled: true})
	if _, err := c.CheckConnector(ctx, id); err != nil {
		t.Fatal(err)
	}
	f, err := c.Attach(ctx, "cargo.txt", []byte("ten crates"))
	if err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{c: c, prefs: &Prefs{}}
	ts.fresh()
	ts.files = []File{f}
	var done func()
	ts.mcp, done = c.connectors(ctx, nil, ts.elicit)
	defer done()
	run := func(name, args string) Call { return ts.do1(ctx, Call{Name: name, Args: args}) }
	r := run("mcp_harbour_stow", `{"data":"chatfile:cargo.txt","note":"chatfile-text:cargo.txt"}`)
	if !strings.Contains(r.Result, "Stowed 10 bytes. ten crates") || !strings.Contains(r.Result, "label.csv") || !strings.Contains(r.Result, "bytes,berth\n10,9") || len(r.Files) != 1 || strings.Contains(r.Args, "dGVu") {
		t.Errorf("%+v", r)
	}
	if _, ok := ts.byName("label.csv"); !ok {
		t.Error("the file isn't in reach")
	}
	if r = run("mcp_harbour_stow", `{"data":"chatfile:none.txt"}`); r.Status != "failed" || !strings.Contains(r.Result, "cargo.txt") {
		t.Errorf("%+v", r)
	}
	if r = run("read_connector", `{"connector":"harbour"}`); !strings.Contains(r.Result, "rules.md: harbour://rules.md") || !strings.Contains(r.Result, "harbour://tides/{month}") {
		t.Errorf("%+v", r)
	}
	if r = run("read_connector", `{"connector":"Harbour","query":"nothing"}`); strings.Contains(r.Result, "rules.md") {
		t.Errorf("%+v", r)
	}
	if r = run("read_connector", `{"connector":"Harbour","uri":"harbour://tides/may"}`); !strings.Contains(r.Result, "High at noon.") || r.Label != "Read may from Harbour" {
		t.Errorf("%+v", r)
	}
	if r = run("read_connector", `{"connector":"Moon"}`); r.Status != "failed" {
		t.Errorf("%+v", r)
	}
	ts.conv.OffTools = []string{"mcp:Harbour"}
	if r = run("read_connector", `{"connector":"Harbour"}`); r.Status != "failed" {
		t.Errorf("%+v", r)
	}
}

func TestManyTools(t *testing.T) {
	url := serve(t, harbour.New(60), func(*http.Request) bool { return true })
	c := newChat(t)
	_, _ = c.Store.SaveConnector(t.Context(), Connector{Name: "Harbour", URL: url, Enabled: true})
	ts := &toolSet{c: c, found: map[string]bool{}}
	var done func()
	ts.mcp, done = c.connectors(t.Context(), nil, ts.elicit)
	defer done()
	names := func() (n int, find bool) {
		for _, d := range ts.defs() {
			if strings.HasPrefix(d.Name, "mcp_") {
				n++
			}
			find = find || d.Name == "find_connector_tools"
		}
		return
	}
	if n, find := names(); n != 0 || !find {
		t.Error(n, find)
	}
	r := ts.do1(t.Context(), Call{Name: "find_connector_tools", Args: `{"query":"close pier"}`})
	if n, _ := names(); n != 2 || !strings.Contains(r.Result, "mcp_harbour_close_pier") {
		t.Error(n, r.Result)
	}
}

func TestSignIn(t *testing.T) {
	var base string
	signIn, n := harbour.SignIn(func() string { return base }, 1) // second: about to run out
	web := httptest.NewServer(signIn)
	defer web.Close()
	base = web.URL
	c, ctx := newChat(t), context.Background()
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: base + "/mcp", Enabled: true})
	if _, err := c.CheckConnector(ctx, id); err != ErrSignIn {
		t.Fatalf("it should ask for a sign-in: %v", err)
	}
	events, stop := c.Listen()
	defer stop()
	page, err := c.SignInConnector(ctx, id, "https://site.example/chat/oauth")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(page)
	q := u.Query()
	if q.Get("client_id") != "glimmer-1" || q.Get("redirect_uri") != "https://site.example/chat/oauth" || q.Get("code_challenge") == "" {
		t.Fatal(page)
	}
	if err := c.SignedIn(url.Values{"state": {"made up"}, "code": {"c0de"}}); err == nil {
		t.Error("took a state nobody asked for")
	}
	if err := c.SignedIn(url.Values{"state": {q.Get("state")}, "code": {"c0de"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(10 * time.Second):
		t.Fatal("the sign-in didn't end")
	}
	cn, _ := c.Store.Connector(ctx, id)
	if cn.SignIn == nil || cn.SignIn.Token == nil || cn.SignIn.ClientID != "glimmer-1" || len(cn.Tools) != 4 {
		t.Fatalf("%+v", cn)
	}
	// The first token has run out; the next session renews it, and keeps it.
	was := *n
	if _, err := c.CheckConnector(ctx, id); err != nil {
		t.Fatal(err)
	}
	if cn, _ = c.Store.Connector(ctx, id); *n == 1 && was == 1 || cn.SignIn.Token.AccessToken != fmt.Sprint("t", *n) {
		t.Errorf("%d renewals, kept %s", *n-was, cn.SignIn.Token.AccessToken)
	}
	if b, _ := json.Marshal(cn.ConnOpts.Tools); !slices.ContainsFunc(cn.Tools, func(v ConnTool) bool { return v.Reads }) {
		t.Error(string(b))
	}
}

// Sessions with one connector share its token: a refresh token works once.
func TestTokenShared(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	var mu sync.Mutex
	next, used := 1, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = r.ParseForm()
		if r.Form.Get("refresh_token") != fmt.Sprint("r", next) {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		next++
		used++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":"t%d","token_type":"Bearer","expires_in":3600,"refresh_token":"r%d"}`, next, next)
	}))
	defer srv.Close()
	old := &oauth2.Token{AccessToken: "t1", RefreshToken: "r1", Expiry: time.Now().Add(-time.Minute)}
	id, err := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: srv.URL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.changeOpts(ctx, id, func(o *ConnOpts) { o.SignIn = &SignIn{ClientID: "x", TokenURL: srv.URL, Token: old} }); err != nil {
		t.Fatal(err)
	}
	oc := &oauth2.Config{ClientID: "x", Endpoint: oauth2.Endpoint{TokenURL: srv.URL, AuthStyle: oauth2.AuthStyleInParams}}
	var all sync.WaitGroup
	for range 6 {
		k := &keptTokens{c: c, id: id, now: old, renew: func(t *oauth2.Token) oauth2.TokenSource { return oc.TokenSource(ctx, t) }}
		all.Go(func() {
			if tk, err := k.Token(); err != nil || tk.AccessToken != "t2" {
				t.Errorf("%+v, %v", tk, err)
			}
		})
	}
	all.Wait()
	if cn, _ := c.Store.Connector(ctx, id); used != 1 || cn.SignIn.Token.RefreshToken != "r2" {
		t.Errorf("renewed %d times, kept %+v", used, cn.SignIn.Token)
	}
}
