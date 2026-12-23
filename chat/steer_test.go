package chat

import (
	"context"
	"strings"
	"testing"
	"time"
)

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("never happened: " + what)
}

func (f *scripted) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.heard)
}

func (f *scripted) held(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hold = nil; on {
		f.hold = make(chan struct{})
	}
}

func TestSteer(t *testing.T) {
	ctx := context.Background()
	f := &scripted{}
	c := newScripted(t, f)
	f.held(true)
	cv, err := c.Send(ctx, Ask{Text: "write a poem"})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the first request", func() bool { return f.count() == 1 })
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "about herons", Quote: "a bird", Queue: true}); err != nil {
		t.Fatal(err)
	}
	qs, _ := c.Store.Queue(ctx, cv.ID)
	f.held(false)
	if err := c.Steer(ctx, qs[0].ID); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	all, _ := c.Store.Messages(ctx, cv.ID)
	if len(all) != 2 || all[1].Status != "done" || len(all[1].Steps) != 2 || all[1].Steps[0].Kind != "said" || all[1].Plain() != "ok" {
		t.Fatalf("%+v", all)
	}
	if b := f.last(); !strings.Contains(b, "Earl adds this") || !strings.Contains(b, "about herons") || !strings.Contains(b, "a bird") {
		t.Fatal(b)
	}
	if qs, _ := c.Store.Queue(ctx, cv.ID); len(qs) != 0 {
		t.Fatal(qs)
	}
	// Later replies read it where it was said.
	_, _ = put(t, c, cv, "thanks")
	b := f.last()
	if i, j, k := strings.Index(b, "write a poem"), strings.Index(b, "about herons"), strings.Index(b, "thanks"); i < 0 || j < i || k < j {
		t.Fatal(i, j, k)
	}
	if !strings.Contains(b, "(Sent ") {
		t.Fatal("no times")
	}
	// What comes too late is the next message.
	r := &Run{}
	if r.heard(true) != nil || r.steer(Step{Kind: "said"}) {
		t.Fatal("a finished reply took something in")
	}
}

// A report that waits isn't the owner's to add, and a locked chat keeps to
// itself what it says.
func TestReportsAndLocks(t *testing.T) {
	ctx := context.Background()
	f := &scripted{}
	c := newScripted(t, f)
	f.held(true)
	cv, err := c.Send(ctx, Ask{Text: "write a poem"})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the first request", func() bool { return f.count() == 1 })
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "reports", Sent: "reports", Note: "The chat has finished", Queue: true}); err != nil {
		t.Fatal(err)
	}
	qs, _ := c.Store.Queue(ctx, cv.ID)
	if err := c.Steer(ctx, qs[0].ID); err == nil {
		t.Error("a report became the owner's words")
	}
	if err := c.Store.Lock(ctx, cv.ID, true); err != nil {
		t.Fatal(err)
	}
	ears, stop := c.Listen()
	defer stop()
	f.mu.Lock()
	hold := f.hold
	f.mu.Unlock()
	f.held(false)
	close(hold)
	for e := range ears {
		if e.Kind == "end" {
			if e.Title != "" || e.Text != "" {
				t.Errorf("%+v", e)
			}
			break
		}
	}
	until(t, "the end", func() bool { return c.Running(cv.ID) == nil })
}

func TestSteerWhileToolsRun(t *testing.T) {
	ctx := context.Background()
	f := &scripted{say: func(body string, n int) (string, string, string, string) {
		if n == 1 {
			return "", "run_code", `{"code":"let s=0; for (let i=0;i<3e6;i++) s+=i; s"}`, "tool_calls"
		}
		return "ok", "", "", "stop"
	}}
	c := newScripted(t, f)
	cv, err := c.Send(ctx, Ask{Text: "count"})
	if err != nil {
		t.Fatal(err)
	}
	r := c.Running(cv.ID)
	until(t, "a call", func() bool { m, _, _, _ := r.State(); return len(m.Steps) > 0 && m.Steps[0].Kind == "tool" })
	if !r.steer(Step{Kind: "said", Text: "in French"}) {
		t.Skip("the code was quicker")
	}
	wait(t, c, cv.ID)
	all, _ := c.Store.Messages(ctx, cv.ID)
	if s := all[1].Steps; len(s) != 3 || s[0].Tool.Status != "done" || s[1].Text != "in French" || s[2].Text != "ok" {
		t.Fatalf("%+v", s)
	}
}

func TestHurry(t *testing.T) {
	ctx := context.Background()
	f := &scripted{}
	c := newScripted(t, f)
	f.held(true)
	cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "xhigh"}, Text: "think hard"})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the first request", func() bool { return f.count() == 1 })
	f.held(false)
	c.Hurry(cv.ID)
	c.Hurry(cv.ID)
	wait(t, c, cv.ID)
	if b := f.last(); f.count() < 2 || !strings.Contains(b, "wants the answer now") || strings.Contains(b, `"tools":[`) || !strings.Contains(b, `"low"`) {
		t.Fatal(b)
	}
	all, _ := c.Store.Messages(ctx, cv.ID)
	if all[1].Status != "done" || all[1].Spent || all[1].Plain() != "ok" {
		t.Fatalf("%+v", all[1])
	}
}

func TestSpent(t *testing.T) {
	f := &scripted{say: func(body string, n int) (string, string, string, string) {
		if strings.Contains(body, "You have used all the steps") {
			return "That is as far as I got.", "", "", "stop"
		}
		return "", "time_in", `{"place":"Europe/Madrid"}`, "tool_calls"
	}}
	c := newScripted(t, f)
	_, m := put(t, c, Conv{}, "go")
	if !m.Spent || len(m.Steps) != 15 || m.Status != "done" {
		t.Fatalf("%d %+v", len(m.Steps), m)
	}
	if (Way{Work: true}).steps() <= (Way{Research: true}).steps() {
		t.Fatal("a long job gets more")
	}
}

func TestSites(t *testing.T) {
	l := CleanSites([]string{"https://www.BBC.co.uk/news, go.dev", "go.dev", "nonsense"})
	if strings.Join(l, " ") != "bbc.co.uk go.dev" {
		t.Fatal(l)
	}
	for u, want := range map[string]bool{"https://news.bbc.co.uk/1": true, "https://go.dev/x": true, "https://notgo.dev": false, "https://example.com/?q=go.dev": false} {
		if onSites(l, u) != want {
			t.Error(u, !want)
		}
	}
	c := newScripted(t, &scripted{})
	ts := &toolSet{c: c, sites: l}
	ts.fresh()
	for _, call := range []Call{{Name: "read_page", Args: `{"url":"https://example.com"}`}, {Name: "search_wikipedia", Args: `{"query":"x"}`}} {
		if got := ts.do1(context.Background(), call); !strings.Contains(got.Result, "only at bbc.co.uk, go.dev") {
			t.Error(got.Result)
		}
	}
}

func TestLikelyMemories(t *testing.T) {
	ms := []Memory{{ID: "a", Text: "Earl has a cat named Biscuit"}, {ID: "b", Text: "Earl lives near the harbour"}, {ID: "c", Text: "Biscuit the cat eats tuna"}}
	got := likely(ms, "What should Biscuit eat? Tuna, as cats named Biscuit do.")
	if len(got) != 2 || got[0].ID != "a" && got[0].ID != "c" {
		t.Fatal(got)
	}
}

func TestWorkPlan(t *testing.T) {
	c := newScripted(t, &scripted{})
	ts := &toolSet{c: c}
	ts.fresh()
	got := ts.do1(context.Background(), Call{Name: "plan_work", Args: `{"steps":[{"text":"a","done":true},{"text":"b"},{"text":" "}]}`})
	if got.Status != "done" || got.Label != "Ticked off the plan" || strings.Contains(got.Data, `" "`) {
		t.Fatalf("%+v", got)
	}
}
