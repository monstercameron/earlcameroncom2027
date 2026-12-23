package chat

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/harbour"
)

func TestLockdown(t *testing.T) {
	var q said
	c := following(t, func(v said) turn {
		if chatting(v) {
			q = v
		}
		return turn{Text: "ok"}
	})
	ctx, asked := t.Context(), 0
	at := serve(t, harbour.New(0), func(*http.Request) bool { asked++; return true })
	c.Web.AllowPrivate = true
	id, _ := c.Store.SaveConnector(ctx, Connector{Name: "Harbour", URL: at, Enabled: true})
	ts := &toolSet{c: c, prefs: &Prefs{}}
	var done func()
	ts.mcp, done = c.connectors(ctx, nil, ts.elicit)
	defer done()
	p := c.Prefs(ctx)
	p.Lockdown = true
	if err := c.SavePrefs(ctx, p); err != nil {
		t.Fatal(err)
	}
	before := asked
	if _, err := c.CheckConnector(ctx, id); err == nil || !strings.Contains(err.Error(), "lockdown") {
		t.Error(err)
	}
	if out := ts.do1(ctx, Call{Name: "mcp_harbour_pier_status", Args: `{"pier":"North"}`}); !strings.Contains(out.Result, "lockdown") { // its session was open already
		t.Error(out.Result)
	}
	if _, err := c.Web.Read(ctx, at); !errors.Is(err, ErrLockdown) {
		t.Error(err)
	}
	if _, err := c.Web.Weather(ctx, "Oslo"); !errors.Is(err, ErrLockdown) {
		t.Error(err)
	}
	if asked != before {
		t.Error("something went out")
	}
	put(t, c, Conv{}, "hello")
	for _, n := range []string{"read_page", "weather", "find_pictures", "get_repository", "mcp_harbour_pier_status"} {
		if slices.Contains(q.Tools, n) {
			t.Error("offers", n)
		}
	}
	if !strings.Contains(q.System, "# Lockdown") || !slices.Contains(q.Tools, "run_code") {
		t.Error(q.Tools)
	}
	p.Lockdown = false
	_ = c.SavePrefs(ctx, p)
	if _, err := c.CheckConnector(ctx, id); err != nil {
		t.Error(err)
	}
}

func TestTalkGoesOn(t *testing.T) {
	gate := make(chan struct{})
	c := following(t, func(q said) turn {
		switch {
		case !chatting(q):
			return turn{Text: "ok"}
		case strings.HasPrefix(q.Last, "part"):
			return turn{Text: "Found it", Wait: func() { <-gate }}
		case strings.HasPrefix(q.Last, "start_chats") && len(q.Results) == 0:
			return turn{Call: q.Last}
		case strings.Contains(q.Last, "Their reports"):
			return turn{Text: "It says: found."}
		}
		return turn{Text: "Under way."}
	})
	ctx := context.Background()
	cv, err := c.Send(ctx, Ask{Text: `start_chats {"chats":[{"title":"A","task":"part"}]}`, Hint: "voice"})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID) // though nothing asked for later
	now, _ := c.Store.Conv(ctx, cv.ID)
	if m, _ := c.Store.Message(ctx, now.Leaf); m.Plain() != "Under way." {
		t.Fatal(m.Plain())
	}
	close(gate)
	for range 200 {
		time.Sleep(20 * time.Millisecond)
		now, _ = c.Store.Conv(ctx, cv.ID)
		if m, _ := c.Store.Message(ctx, now.Leaf); m.Role == "assistant" && m.Status == "done" && m.Plain() == "It says: found." {
			if m.Hint != "voice" {
				t.Error("the report isn't spoken")
			}
			return
		}
	}
	t.Fatal("no report")
}
