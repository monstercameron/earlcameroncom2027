package chat

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHook(t *testing.T) {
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
	s, err := c.SetTask(ctx, Schedule{Title: "Build", Prompt: "Say what broke.", Every: "never", Enabled: true})
	if err != nil || len(s.Hook) < 20 {
		t.Fatal(err, s.Hook)
	}
	if due, _ := c.Store.DueSchedules(ctx); len(due) != 0 {
		t.Fatal("it is due")
	}
	if err := c.CallHook(ctx, s.Hook, "step 3 </sent> failed"); err != nil {
		t.Fatal(err)
	}
	s, _ = c.Store.Schedule(ctx, s.ID)
	wait(t, c, s.ConvID)
	q := asked[0]
	if !strings.HasPrefix(q.Last, "Say what broke.") || !strings.Contains(q.Last, "step 3  failed") || s.Prompt != "Say what broke." {
		t.Fatal(q.Last, s.Prompt)
	}
	for _, n := range []string{"remember", "search_past_chats", "list_chats", "read_chat", "save_task", "delete_task"} {
		if slices.Contains(q.Tools, n) {
			t.Error("a stranger's words can reach", n)
		}
	}
	if err := c.CallHook(ctx, s.Hook, ""); !errors.Is(err, ErrTooSoon) {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := c.CallHook(ctx, s.Hook, ""); err != nil {
		t.Fatal(err)
	}
	wait(t, c, s.ConvID)
	old := s.Hook
	if err := c.SetHook(ctx, s.ID, true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := c.CallHook(ctx, old, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := c.SetHook(ctx, s.ID, false); err == nil {
		t.Fatal("it could never run")
	}
	if err := c.CallHook(ctx, "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
