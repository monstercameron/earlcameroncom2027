package chat

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func TestSides(t *testing.T) {
	var now, most atomic.Int32
	gate, open := make(chan struct{}), sync.Once{}
	free := func() { open.Do(func() { close(gate) }) }
	c := following(t, func(q said) turn {
		if !chatting(q) {
			return turn{Text: "ok"}
		}
		if strings.HasPrefix(q.Last, "part") {
			at := func() {
				n := now.Add(1)
				for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
				}
				if strings.Contains(q.Last, "slow") {
					<-gate
				}
				time.Sleep(60 * time.Millisecond)
				now.Add(-1)
			}
			if slices.Contains(q.Tools, "start_chats") || slices.Contains(q.Tools, "ask_reader") || !strings.Contains(q.All, "a report to yourself") {
				return turn{Text: "BAD"}
			}
			if strings.Contains(q.Last, "fail") {
				return turn{Fail: "no", Wait: at}
			}
			return turn{Text: "Found " + strings.TrimPrefix(q.Last, "part "), Wait: at}
		}
		if strings.HasPrefix(q.Last, "start_chats") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if len(q.Results) > 0 {
			return turn{Text: "Got: " + q.Results[0]}
		}
		return turn{Text: "Told: " + q.Last}
	})
	t.Cleanup(free)
	ctx := context.Background()

	// The reply waits for them.
	cv, m := put(t, c, Conv{}, `start_chats {"chats":[{"title":"A","task":"part one"},{"title":"B","task":"part two"},{"title":"C","task":"part three"},{"title":"D","task":"part fail"}]}`)
	out := m.Plain()
	if !strings.Contains(out, "## A\nFound one") || !strings.Contains(out, "## C\nFound three") || !strings.Contains(out, "## D\n(It failed.)") {
		t.Fatal(out)
	}
	if n := most.Load(); n < 2 || n > sideNow {
		t.Error("at the same time:", n)
	}
	v, ok := cards.Parse[cards.Sides](m.Steps[0].Tool.Data)
	if !ok || len(v.Chats) != 4 {
		t.Fatalf("%+v", m.Steps[0].Tool)
	}
	l, _ := c.Store.Sides(ctx, v.Batch)
	if len(l) != 4 || l[0].Status != "done" || l[3].Status != "failed" || !l[0].Told || l[0].Parent != cv.ID {
		t.Errorf("%+v", l)
	}
	a, _ := c.Store.Conv(ctx, l[0].Conv)
	if a.Title != "A" || !a.Archived || a.Unread {
		t.Errorf("%+v", a)
	}

	// They report later, as a message that is answered.
	cv, m = put(t, c, Conv{}, `start_chats {"later":true,"chats":[{"title":"E","task":"part slow four"}]}`)
	if !strings.Contains(m.Plain(), "at work now") {
		t.Fatal(m.Plain())
	}
	cv, m = put(t, c, cv, "meanwhile")
	if m.Plain() != "Told: meanwhile" {
		t.Error(m.Plain())
	}
	free()
	for range 200 {
		time.Sleep(20 * time.Millisecond)
		if cv, _ = c.Store.Conv(ctx, cv.ID); c.Running(cv.ID) == nil {
			if m, _ = c.Store.Message(ctx, cv.Leaf); strings.Contains(m.Plain(), "Found slow four") {
				break
			}
		}
	}
	q, _ := c.Store.Message(ctx, m.Parent)
	if !strings.Contains(m.Plain(), "Found slow four") || q.Note != "The chat Glimmer started has finished" || q.Sent != q.Text {
		t.Fatalf("%q %+v", m.Plain(), q)
	}
}

func TestSidesCutShort(t *testing.T) {
	gate, open := make(chan struct{}), sync.Once{}
	free := func() { open.Do(func() { close(gate) }) }
	c := following(t, func(q said) turn {
		if strings.HasPrefix(q.Last, "part") {
			return turn{Text: "Found it", Wait: func() {
				if strings.Contains(q.Last, "slow") {
					<-gate
				}
			}}
		}
		if strings.HasPrefix(q.Last, "start_chats") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if len(q.Results) > 0 {
			return turn{Text: "Got: " + q.Results[0]}
		}
		return turn{Text: "ok"}
	})
	t.Cleanup(free)
	ctx := context.Background()
	until := func(ok func() bool) {
		t.Helper()
		for range 300 {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("it never came to it")
	}
	begin := func() (Conv, func() []Side) {
		cv, err := c.Send(ctx, Ask{Text: `start_chats {"chats":[{"title":"A","task":"part quick"},{"title":"B","task":"part slow"}]}`})
		if err != nil {
			t.Fatal(err)
		}
		sides := func() []Side {
			l, _ := c.Store.sidesBy(ctx, `parent_id = ?`, cv.ID)
			return l
		}
		until(func() bool { l := sides(); return len(l) == 2 && l[0].Status == "done" && l[1].Status == "running" })
		return cv, sides
	}

	// Stopping the reply stops them.
	cv, sides := begin()
	c.Stop(cv.ID)
	until(func() bool { l := sides(); return l[1].Status == "stopped" && l[1].Told })
	wait(t, c, cv.ID)
	time.Sleep(100 * time.Millisecond)
	if ms, _ := c.Store.Messages(ctx, cv.ID); len(ms) != 2 {
		t.Error("nothing should be reported", len(ms))
	}

	// "Answer now" gives what there is, and the rest comes later.
	cv, sides = begin()
	c.Hurry(cv.ID)
	wait(t, c, cv.ID)
	now, _ := c.Store.Conv(ctx, cv.ID)
	m, _ := c.Store.Message(ctx, now.Leaf)
	if !strings.Contains(m.Plain(), "Found it") || !strings.Contains(m.Plain(), "Still at work") {
		t.Fatal(m.Plain())
	}
	free()
	until(func() bool { ms, _ := c.Store.Messages(ctx, cv.ID); return len(ms) == 4 && c.Running(cv.ID) == nil })
	if !sides()[1].Later {
		t.Error("it should have come later")
	}

	// A restart: what was going on failed, and the chat is told.
	for _, s := range []string{"x", "y"} {
		id, _ := c.Store.SaveConv(ctx, Conv{Title: s})
		if err := c.Store.exec(ctx, `INSERT INTO side_chats (`+sideCols+`) VALUES (?,?,'b',?,'running','',1,0)`, id.ID, cv.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.failSides(ctx); err != nil {
		t.Fatal(err)
	}
	until(func() bool { ms, _ := c.Store.Messages(ctx, cv.ID); return len(ms) == 6 && c.Running(cv.ID) == nil })
	ms, _ := c.Store.Messages(ctx, cv.ID)
	if strings.Count(ms[4].Text, "(It failed.)") != 2 {
		t.Error(ms[4].Text)
	}
}
