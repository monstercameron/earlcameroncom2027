//go:build !js || !wasm

package chat

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPastChats(t *testing.T) {
	c := newChat(t)
	ctx := context.Background()
	alone, boats := must(c.Store.SaveProject(ctx, Project{Name: "Secret", Alone: true})), must(c.Store.SaveProject(ctx, Project{Name: "Boats"}))
	at := func(cv Conv, day, text string) Conv {
		cv = must(c.Store.SaveConv(ctx, cv))
		when, _ := time.Parse("2006-01-02 15:04", day)
		for i, role := range []string{"user", "assistant"} {
			id, up := cv.ID+role, ""
			steps := `[]`
			if i == 1 {
				up, steps = cv.ID+"user", `[{"kind":"text","text":"About `+text+`: done."}]`
			}
			if err := c.Store.exec(ctx, `INSERT INTO messages (id, conv_id, parent_id, role, status, body, created_at) VALUES (?,?,?,?,?,?,?)`, id, cv.ID, up, role, "done", `{"text":"`+map[bool]string{true: text}[i == 0]+`","steps":`+steps+`}`, when.UnixMilli()+int64(i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Store.exec(ctx, `UPDATE conversations SET leaf = ? WHERE id = ?`, cv.ID+"assistant", cv.ID); err != nil {
			t.Fatal(err)
		}
		return cv
	}
	hull := at(Conv{Title: "The hull", ProjectID: boats}, "2026-03-10 09:00", "Paint the hull")
	at(Conv{Title: "The mast"}, "2026-03-20 09:00", "Mend the mast")
	locked := at(Conv{Title: "Locked"}, "2026-03-12 09:00", "A secret")
	temp := at(Conv{Title: "Temp", Temporary: true}, "2026-03-12 09:00", "Passing")
	own := at(Conv{Title: "Own", ProjectID: alone}, "2026-03-12 09:00", "Mine")
	if err := c.Store.exec(ctx, `UPDATE conversations SET locked = 1 WHERE id = ?`, locked.ID); err != nil {
		t.Fatal(err)
	}
	here := must(c.Store.SaveConv(ctx, Conv{Title: "Now"}))
	run := func(cv Conv, name, args string) Call {
		ts := &toolSet{c: c, conv: cv, msg: "m", prefs: &Prefs{}}
		ts.fresh()
		return ts.do1(ctx, Call{Name: name, Args: args})
	}
	r := run(here, "list_chats", `{}`)
	if i, j := strings.Index(r.Result, "The mast"), strings.Index(r.Result, "The hull"); i < 0 || j < i || strings.Contains(r.Result, "Locked") || strings.Contains(r.Result, "Temp") || strings.Contains(r.Result, "“Own”") || !strings.Contains(r.Result, "It began: Paint the hull") || !strings.Contains(r.Result, "in the project Boats") {
		t.Error(r.Result)
	}
	if r = run(here, "list_chats", `{"from":"2026-03-09","to":"2026-03-10"}`); !strings.Contains(r.Result, "Tue 10 Mar 2026") || strings.Contains(r.Result, "The mast") {
		t.Error(r.Result)
	}
	if r = run(here, "list_chats", `{"project":"boat"}`); !strings.Contains(r.Result, "The hull") || strings.Contains(r.Result, "The mast") {
		t.Error(r.Result)
	}
	if r = run(here, "list_chats", `{"from":"10 March"}`); r.Status != "failed" || !strings.Contains(r.Result, "2026-03-14") {
		t.Errorf("%+v", r)
	}
	if r = run(here, "read_chat", `{"chat":"/chat?c=`+hull.ID+`"}`); r.Label != "Read the chat “The hull”" || !strings.Contains(r.Result, "About Paint the hull: done.") {
		t.Errorf("%+v", r)
	}
	for _, cv := range []Conv{locked, temp, own} {
		if r = run(here, "read_chat", `{"chat":"`+cv.ID+`"}`); r.Status != "failed" {
			t.Errorf("%+v", r)
		}
	}
	for _, name := range []string{"list_chats", "read_chat", "search_past_chats"} {
		if r = run(temp, name, `{"chat":"`+hull.ID+`","query":"hull"}`); r.Status != "failed" {
			t.Errorf("%+v", r)
		}
	}
	f, err := c.ChatFile(ctx, hull.ID)
	if err != nil || f.Name != "Chat - The hull.md" || !strings.Contains(f.Text, "## Earl\n\nPaint the hull") {
		t.Errorf("%v %+v", err, f)
	}
}
