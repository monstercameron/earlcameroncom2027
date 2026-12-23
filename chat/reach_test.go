//go:build !js || !wasm

package chat

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

func TestDocumentsOfOtherChats(t *testing.T) {
	c := newChat(t)
	ctx := context.Background()
	conv := func(cv Conv) Conv { return must(c.Store.SaveConv(ctx, cv)) }
	alone := must(c.Store.SaveProject(ctx, Project{Name: "Secret", Alone: true}))
	one, two := conv(Conv{Title: "Boats"}), conv(Conv{Title: "Later"})
	locked, temp, own := conv(Conv{Title: "Locked"}), conv(Conv{Title: "Temp", Temporary: true}), conv(Conv{Title: "Own", ProjectID: alone})
	if err := c.Store.exec(ctx, `UPDATE conversations SET locked = 1 WHERE id = ?`, locked.ID); err != nil {
		t.Fatal(err)
	}
	tools := func(cv Conv) *toolSet {
		ts := &toolSet{c: c, conv: cv, msg: "m-" + cv.ID, prefs: &Prefs{}}
		ts.fresh()
		return ts
	}
	run := func(cv Conv, name, args string) Call { return tools(cv).do1(ctx, Call{Name: name, Args: args}) }
	id := func(cv Conv, title string) string {
		r := run(cv, "write_document", `{"name":"plan","title":"`+title+`","kind":"markdown","content":"# Plan\n\nPaint the hull."}`)
		if r.Status != "done" {
			t.Fatal(r.Result)
		}
		return r.Doc
	}
	a := id(one, "Boat plan")
	hidden := []string{id(locked, "Locked plan"), id(temp, "Temp plan"), id(own, "Own plan")}

	r := run(two, "find_documents", `{"query":"hull"}`)
	if !strings.Contains(r.Result, "Boat plan (markdown") || !strings.Contains(r.Result, a) || !strings.Contains(r.Result, "“Boats”") || strings.Contains(r.Result, "Locked plan") || strings.Contains(r.Result, "Temp plan") || strings.Contains(r.Result, "Own plan") {
		t.Error(r.Result)
	}
	if r = run(two, "edit_document", `{"name":"/canvas/`+a+`"}`); !strings.Contains(r.Result, "Paint the hull.") || r.Label != "Looked at Boat plan" {
		t.Errorf("%+v", r)
	}
	if r = run(two, "edit_document", `{"name":"`+a+`","old_text":"Paint","new_text":"Scrape"}`); r.Status != "done" || r.Doc != a || r.Version != 2 {
		t.Errorf("%+v", r)
	}
	if r = run(two, "write_document", `{"name":"`+a+`","title":"Boat plan","kind":"markdown","content":"New."}`); r.Status != "done" || r.Doc != a || r.Version != 3 {
		t.Errorf("%+v", r)
	}
	if v, _ := c.Store.Canvas(ctx, a); v.ConvID != one.ID {
		t.Errorf("it moved to %q", v.ConvID)
	}
	for _, h := range hidden {
		if r = run(two, "edit_document", `{"name":"`+h+`"}`); r.Status != "failed" {
			t.Errorf("%+v", r)
		}
		if r = run(two, "write_document", `{"name":"`+h+`","title":"x","kind":"markdown","content":"x"}`); r.Status != "failed" {
			t.Errorf("%+v", r)
		}
	}
	// A project that keeps to itself sees only its own; a temporary chat and
	// a call from outside see none.
	if r = run(conv(Conv{Title: "Own 2", ProjectID: alone}), "find_documents", `{}`); !strings.Contains(r.Result, "Own plan") || strings.Contains(r.Result, "Boat plan") {
		t.Error(r.Result)
	}
	outside := two
	outside.skillOff = []string{"past_chats"}
	for _, cv := range []Conv{temp, outside} {
		if r = run(cv, "edit_document", `{"name":"`+a+`"}`); r.Status != "failed" {
			t.Errorf("%+v", r)
		}
		for _, d := range tools(cv).defs() {
			if d.Name == "find_documents" {
				t.Error("find_documents is offered")
			}
		}
	}
	if s := canvasID("https://x.test/canvas/" + a + "?v=2"); s != a || canvasID("budget-report") != "" || !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(a) {
		t.Error(s)
	}
}
