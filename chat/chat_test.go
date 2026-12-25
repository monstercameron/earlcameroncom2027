package chat

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fake is a model that thinks, then answers; "slow" never finishes.
func fake(t *testing.T) *Glimmer {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, `{"error":{"message":"bad key"}}`, 401)
			return
		}
		say := func(f, s string) {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{%q:%q}}]}\n\n", f, s)
			w.(http.Flusher).Flush()
		}
		if strings.Contains(string(b), "You name conversations") {
			say("content", "\"Sailing Plans.\"")
		} else {
			if strings.Contains(string(b), "add these") && !strings.Contains(string(b), `"role":"tool"`) {
				fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"run_code","arguments":"{\"code\":"}}]}}]}`+"\n\n")
				fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"2+40\"}"}}]}}]}`+"\n\n")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
				return
			}
			say("reasoning_content", "hmm")
			if strings.Contains(string(b), "made up") && (strings.Contains(string(b), "made up, always") || !strings.Contains(string(b), "doesn't exist")) {
				fmt.Fprint(w, `data: {"error":{"message":"Model called undefined tool 'run_code.run'"}}`+"\n\n")
				return
			}
			say("content", "Hello **Earl**")
			if strings.Contains(string(b), "slow") {
				<-r.Context().Done()
				return
			}
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"completion_tokens\":7}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return NewGlimmer(srv.URL+"/v1", "k", "m")
}

func newChat(t *testing.T) *Chat {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := New(t.Context(), s, fake(t), NewWeb(""), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wait(t *testing.T, c *Chat, conv string) {
	t.Helper()
	for range 1500 {
		if c.Running(conv) == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still running")
}

func TestConversation(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "low"}, Text: "Where can I sail?"})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	for range 100 { // the title comes a moment after the reply
		if cv, _ = c.Store.Conv(ctx, cv.ID); cv.Title == "Sailing Plans" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cv.Title != "Sailing Plans" {
		t.Errorf("title %q", cv.Title)
	}
	all, _ := c.Store.Messages(ctx, cv.ID)
	if len(all) != 2 || all[1].Plain() != "Hello **Earl**" || all[1].Steps[0].Text != "hmm" || all[1].Status != "done" || all[1].Tokens != 7 {
		t.Fatalf("%+v", all)
	}
	// A retry is a second version of the reply, and an edit a second
	// version of the question; both keep the first.
	if _, err := c.Retry(ctx, all[1].ID, Conv{Effort: "high"}, "shorter"); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "Where can I row?"}); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	all, _ = c.Store.Messages(ctx, cv.ID)
	if n := len(Siblings(all, all[1])); n != 2 {
		t.Errorf("%d versions of the reply", n)
	}
	cv, _ = c.Store.Conv(ctx, cv.ID)
	if p := Path(all, cv.Leaf); len(p) != 2 || p[0].Text != "Where can I row?" {
		t.Errorf("path %+v", p)
	}
	for q, want := range map[string]int{"sail": 1, "row": 1, "earl": 1, "hmm": 0, "plans": 1, `") OR 1`: 0} {
		if got, _, err := c.Store.Convs(ctx, Filter{Query: q}, "", 100); err != nil || len(got) != want {
			t.Errorf("search %q: %d, %v", q, len(got), err)
		}
	}
}

func TestStopKeepsText(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "none"}, Text: "slow please"})
	if err != nil {
		t.Fatal(err)
	}
	r := c.Running(cv.ID)
	for m, _, ch, _ := r.State(); m.Plain() == ""; m, _, ch, _ = r.State() {
		<-ch
	}
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "again"}); err != ErrBusy {
		t.Errorf("second send: %v", err)
	}
	c.Stop(cv.ID)
	wait(t, c, cv.ID)
	all, _ := c.Store.Messages(ctx, cv.ID)
	if m := all[len(all)-1]; m.Status != "stopped" || m.Plain() != "Hello **Earl**" {
		t.Errorf("%+v", m)
	}
}

func TestOfflineAndBadKey(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	c.Model.Key = "wrong"
	cv, _ := c.Send(ctx, Ask{Conv: Conv{Effort: "none"}, Text: "hi"})
	wait(t, c, cv.ID)
	c.Model.Base = "http://127.0.0.1:1"
	cv2, _ := c.Send(ctx, Ask{Conv: Conv{Effort: "none"}, Text: "hi"})
	wait(t, c, cv2.ID)
	for id, want := range map[string]string{cv.ID: "refused the key", cv2.ID: "can't be reached"} {
		all, _ := c.Store.Messages(ctx, id)
		if m := all[len(all)-1]; m.Status != "failed" || !strings.Contains(m.Error, want) {
			t.Errorf("%q: %+v", want, m)
		}
	}
}

func TestToolLoop(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "low"}, Text: "add these"})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	all, _ := c.Store.Messages(ctx, cv.ID)
	m := all[1]
	if len(m.Steps) != 3 || m.Steps[0].Tool == nil || m.Steps[0].Tool.Result != "42" || m.Plain() != "Hello **Earl**" {
		t.Fatalf("%+v", m.Steps)
	}
	if h := history(m, false, nil, nil); len(h) != 3 || len(h[0].ToolCalls) != 1 || h[1].Role != "tool" || h[2].Content != "Hello **Earl**" {
		t.Errorf("%+v", h)
	}
}

func TestMadeUpTool(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	for ask, want := range map[string]string{"made up": "done", "made up, always": "failed"} {
		cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "low"}, Text: ask})
		if err != nil {
			t.Fatal(err)
		}
		wait(t, c, cv.ID)
		all, _ := c.Store.Messages(ctx, cv.ID)
		m := all[1]
		if m.Status != want || (want == "done" && (len(m.Steps) != 2 || m.Plain() != "Hello **Earl**")) {
			t.Errorf("%s: %s %+v", ask, m.Status, m.Steps)
		}
	}
}

func TestPortAndBranch(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	gpt := `[{"conversation_id":"1","title":"Knots","create_time":1700000000,"update_time":1700000100,"current_node":"c","mapping":{
		"r":{"id":"r","parent":null,"message":null},"s":{"id":"s","parent":"r","message":{"author":{"role":"system"},"content":{"content_type":"text","parts":[""]}}},
		"a":{"id":"a","parent":"s","message":{"author":{"role":"user"},"create_time":1700000000,"content":{"content_type":"text","parts":["What is a bowline?"]}}},
		"c":{"id":"c","parent":"a","message":{"author":{"role":"assistant"},"create_time":1700000001,"content":{"content_type":"text","parts":["A loop knot."]}}}}}]`
	claude := `[{"uuid":"u1","name":"Tides","updated_at":"2026-01-02T03:04:05Z","chat_messages":[{"uuid":"m1","sender":"human","text":"Why tides?","created_at":"2026-01-02T03:04:05Z"},{"uuid":"m2","sender":"assistant","text":"","content":[{"type":"text","text":"The moon."}],"created_at":"2026-01-02T03:04:06Z"}]}]`
	for _, d := range []string{gpt, claude, gpt} {
		if _, err := c.Import(ctx, []byte(d)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Import(ctx, []byte(`[{"a":1}]`)); err != ErrNotExport {
		t.Error(err)
	}
	if l, _, _ := c.Store.Convs(ctx, Filter{Query: "bowline"}, "", 100); len(l) != 1 || l[0].Title != "Knots" {
		t.Fatalf("%+v", l)
	}
	cp, err := c.Copy(ctx, "gpt-1")
	md := cp.Markdown()
	if err != nil || !strings.Contains(md, "## Earl\n\nWhat is a bowline?") || !strings.Contains(md, "A loop knot.") {
		t.Errorf("%s %v", md, err)
	}
	b, err := c.Branch(ctx, "gpt-1/a")
	if err != nil {
		t.Fatal(err)
	}
	if all, _ := c.Store.Messages(ctx, b.ID); len(all) != 1 {
		t.Errorf("branch has %d messages", len(all))
	}
	var out strings.Builder
	if err := c.ExportAll(ctx, &out); err != nil {
		t.Fatal(err)
	}
	c2 := newChat(t)
	if n, err := c2.Import(ctx, []byte(out.String())); err != nil || n != 3 {
		t.Errorf("our own export: %d %v", n, err)
	}
}

func TestTask(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	id, err := c.Store.SaveSchedule(ctx, Schedule{Title: "Morning", Prompt: "hi", Every: "day", TZ: "UTC", Enabled: true, Next: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	c.dueTasks(ctx)
	c.dueTasks(ctx) // not due again
	l, _ := c.Store.Schedules(ctx)
	if len(l) != 1 || l[0].ID != id || l[0].ConvID == "" || !l[0].Next.After(time.Now()) {
		t.Fatalf("%+v", l)
	}
	wait(t, c, l[0].ConvID)
	cv, _ := c.Store.Conv(ctx, l[0].ConvID)
	if all, _ := c.Store.Messages(ctx, cv.ID); len(all) != 2 || !cv.Unread {
		t.Errorf("%d messages, unread %v", len(all), cv.Unread)
	}
}

func TestNames(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, err := c.Send(ctx, Ask{Text: "Where can I sail?"})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	title := func() string { v, _ := c.Store.Conv(ctx, cv.ID); return v.Title }
	tool := func(args string) Call {
		ts := &toolSet{c: c, conv: Conv{ID: cv.ID}}
		return ts.do1(ctx, Call{Name: "rename_chat", Args: args})
	}
	if r := tool(`{"title":"\"Boats of  Lisbon.\""}`); r.Status != "done" || title() != "Boats of Lisbon" {
		t.Errorf("%+v, title %q", r, title())
	}
	if err := c.Store.NameByOwner(ctx, cv.ID, "Mine"); err != nil {
		t.Fatal(err)
	}
	if r := tool(`{"title":"Other"}`); r.Status == "done" || title() != "Mine" {
		t.Errorf("replaced the owner's own title: %+v, %q", r, title())
	}
	if tool(`{"title":"Other","asked":true}`); title() != "Other" {
		t.Errorf("wouldn't rename when asked: %q", title())
	}
	if got, err := c.NewName(ctx, cv.ID); err != nil || got != "Sailing Plans" || title() != got {
		t.Errorf("%q, %v, title %q", got, err, title())
	}
	empty, err := c.Store.SaveConv(ctx, Conv{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.NewName(ctx, empty.ID); !errors.Is(err, ErrNothingToName) {
		t.Error(err)
	}
}

// zipOf writes files into a zip.
func zipOf(t *testing.T, w io.Writer, files map[string]string) {
	t.Helper()
	z := zip.NewWriter(w)
	for name, text := range files {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
}
