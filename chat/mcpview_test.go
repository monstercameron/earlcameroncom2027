//go:build !js || !wasm

package chat

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func TestViews(t *testing.T) {
	url := serve(t, harbour.Apps(), func(*http.Request) bool { return true })
	c := following(t, func(q said) turn {
		if chatting(q) && len(q.Results) == 0 && strings.HasPrefix(q.Last, "mcp_") {
			return turn{Call: q.Last}
		}
		return turn{Text: strings.Join(q.Results, "\n")}
	})
	ctx := t.Context()
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: url, Enabled: true})
	if got, err := c.CheckConnector(ctx, id); err != nil || len(got.Tools) != 8 {
		t.Fatalf("%+v %v", got, err)
	}
	ts := &toolSet{c: c, prefs: &Prefs{}}
	m, done := c.connectors(ctx, nil, ts.elicit)
	if _, ok := m["mcp_harbour_move_boat"]; ok || len(m) != 7 {
		t.Errorf("a tool for pages is given to the model: %d", len(m))
	}
	done()
	if l, _ := c.ConnectorItems(ctx, id); len(l) != 2 {
		t.Errorf("pages are among the files: %+v", l)
	}

	cv, msg := put(t, c, Conv{}, `mcp_harbour_berths {"pier":"North"}`)
	call := msg.Steps[0].Tool
	if call.View == "" || !strings.HasPrefix(call.Result, "2 boats are in.") || !strings.Contains(call.Result, "Harbour's own app") {
		t.Fatalf("%+v", call)
	}
	v, err := c.Store.View(ctx, call.View, true)
	if err != nil || !strings.Contains(v.Page, "Berths") || !strings.Contains(v.Args, "North") || !strings.Contains(v.Result, `"A1"`) || !strings.Contains(v.Result, `"stamp":"seen"`) || v.Old || !v.Copy ||
		len(v.CSP.Connect) != 1 || len(v.CSP.Resource) != 1 || !strings.Contains(string(v.About), "inputSchema") {
		t.Errorf("%+v %v", v, err)
	}
	// It may use its connector's tools, once the owner agrees.
	move := map[string]any{"boat": "Heron", "to": "C3"}
	var ask *PageAsk
	if _, err := c.CallFromView(ctx, v.ID, "move_boat", move, ""); !errors.As(err, &ask) || ask.Title != "Move a boat" || !strings.Contains(string(ask.Args), "C3") {
		t.Errorf("%v", err)
	}
	if r, err := c.CallFromView(ctx, v.ID, "move_boat", move, "once"); err != nil || !strings.Contains(toJSON(r), "Heron lies at C3") {
		t.Errorf("%v %v", r, err)
	}
	if _, err := c.CallFromView(ctx, v.ID, "move_boat", move, ""); !errors.As(err, &ask) {
		t.Errorf("once was for good: %v", err)
	}
	if _, err := c.CallFromView(ctx, v.ID, "move_boat", move, "always"); err != nil {
		t.Error(err)
	}
	if _, err := c.CallFromView(ctx, v.ID, "move_boat", move, ""); err != nil {
		t.Errorf("always wasn't: %v", err)
	}
	if _, err := c.CallFromView(ctx, v.ID, "none", nil, "once"); err == nil || errors.As(err, &ask) {
		t.Errorf("%v", err)
	}
	_ = c.Store.SetRule(ctx, id, "move_boat", "never")
	if _, err := c.CallFromView(ctx, v.ID, "move_boat", move, "always"); err == nil {
		t.Error("a forbidden tool ran")
	}
	if r, err := c.ReadFromView(ctx, v.ID, "harbour://rules.md"); err != nil || r.Contents[0].Text != "No wake." {
		t.Errorf("%v", err)
	}
	// What it says goes to the model with the next message.
	if err := c.Store.SetViewNote(ctx, v.ID, "Berth C3 is picked."); err != nil {
		t.Fatal(err)
	}
	if h := history(msg, false, nil, func(view, r string) string { return c.Store.viewed(ctx, view, r) }); !strings.Contains(h[1].Content.(string), "Berth C3 is picked.") {
		t.Errorf("%+v", h)
	}
	// An older one; and pages go with their chats, but not while another uses them.
	_, msg = put(t, c, Conv{}, `mcp_harbour_tide {}`)
	if o, err := c.Store.View(ctx, msg.Steps[0].Tool.View, true); err != nil || !o.Old {
		t.Errorf("%+v %v", o, err)
	}
	pages := func() (n int) {
		_ = c.Store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM view_pages`).Scan(&n)
		return n
	}
	other, _ := put(t, c, Conv{}, `mcp_harbour_berths {"pier":"South"}`)
	if n := pages(); n != 2 {
		t.Errorf("%d pages", n)
	}
	_ = c.Store.exec(ctx, `DELETE FROM conversations WHERE id = ?`, cv.ID)
	if n := pages(); n != 2 {
		t.Errorf("%d pages after one chat went", n)
	}
	_ = c.Store.exec(ctx, `DELETE FROM conversations WHERE id = ?`, other.ID)
	if n := pages(); n != 1 {
		t.Errorf("%d pages after both went", n)
	}
}

func TestCanvasTools(t *testing.T) {
	url := serve(t, harbour.Apps(), func(*http.Request) bool { return true })
	c, ctx := newChat(t), t.Context()
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Old Harbour", URL: url, Enabled: true})
	a, err := c.Store.OwnCanvas(ctx, "", "P", "html", "", "<p>hi</p>")
	if err != nil {
		t.Fatal(err)
	}
	pier := map[string]any{"pier": "North"}
	var ask *PageAsk
	if _, err := c.CallFromCanvas(ctx, a.ID, "mcp_old_harbour_pier_status", pier, ""); !errors.As(err, &ask) || ask.Connector != "Old Harbour" {
		t.Fatalf("%v", err)
	}
	if r, err := c.CallFromCanvas(ctx, a.ID, "mcp_old_harbour_pier_status", pier, "always"); err != nil || r.Text != "North is open" || r.Data != nil {
		t.Errorf("%+v %v", r, err)
	}
	if r, err := c.CallFromCanvas(ctx, a.ID, "mcp_old_harbour_pier_status", pier, ""); err != nil || r.Text == "" {
		t.Errorf("%+v %v", r, err)
	}
	if r, err := c.CallFromCanvas(ctx, a.ID, "mcp_old_harbour_berths", pier, "once"); err != nil || !strings.Contains(toJSON(r.Data), "Osprey") {
		t.Errorf("%+v %v", r, err)
	}
	for _, bad := range []string{"mcp_old_harbour_move_boat", "mcp_moon_x", "web_search"} {
		if _, err := c.CallFromCanvas(ctx, a.ID, bad, nil, "once"); err == nil || errors.As(err, &ask) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	cn, _ := c.Store.Connector(ctx, id)
	cn.Enabled = false
	_, _ = c.Store.SaveConnector(ctx, cn)
	if _, err := c.CallFromCanvas(ctx, a.ID, "mcp_old_harbour_pier_status", pier, ""); err == nil {
		t.Error("a connector that is off was used")
	}
}
