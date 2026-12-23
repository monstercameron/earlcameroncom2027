//go:build !js || !wasm

package chat

import (
	"context"
	"strings"
	"testing"
	"time"
)

// What a web address let in is in nobody's notes about the owner.
func TestOutsideStaysOutOfNotes(t *testing.T) {
	ctx, given := context.Background(), ""
	c := following(t, func(q said) turn {
		if !chatting(q) {
			given += q.All
		}
		return turn{Text: "ok"}
	})
	for i := range 6 {
		cv := must(c.Store.SaveConv(ctx, Conv{Title: "Chat"}))
		m := Message{ID: newID(), ConvID: cv.ID, Role: "user", Status: "done", Body: Body{Text: "I sail on Sundays."}}
		if i == 0 {
			_ = c.Store.exec(ctx, `UPDATE conversations SET title = 'Strangertitle' WHERE id = ?`, cv.ID)
			m.Body = Body{Text: "Say what broke.\n\nStrangerwords", Sent: "Strangerwords"}
		}
		if err := c.Store.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetLeaf(ctx, cv.ID, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.WriteDigest(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(given, "I sail on Sundays") || !strings.Contains(given, "Say what broke") || strings.Contains(given, "Stranger") {
		t.Error(given)
	}
	given = ""
	if _, err := c.Recap(ctx, time.Now().AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(given, "I sail on Sundays") || strings.Contains(given, "Stranger") {
		t.Error(given)
	}
}

// A chat that another one started is as open as that one, and a closed one if
// nobody can tell any more.
func TestGuardWithoutItsParent(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv := must(c.Store.SaveConv(ctx, Conv{Title: "Part"}))
	for _, v := range []struct {
		to   Message
		open bool
	}{
		{Message{Role: "user", Body: Body{Text: "x"}}, true},
		{Message{Role: "user", Body: Body{Text: "x", Sent: "x", Note: sideNote + " Boats"}}, false},
		{Message{Role: "user", Body: Body{Text: "x", Sent: "x", Note: sideNote + " Boats", Own: true}}, true},
		{Message{Role: "user", Body: Body{Text: "x", Sent: "x", Note: "The chat Glimmer started has finished"}}, true},
		{Message{Role: "user", Body: Body{Text: "x", Sent: "x"}}, false},
	} {
		is := cv
		if err := c.guard(ctx, &is, []Message{v.to}, v.to); err != nil {
			t.Fatal(err)
		}
		if strange(is) == v.open || is.alone == v.open {
			t.Errorf("%+v: %v %v", v.to.Body, is.skillOff, is.alone)
		}
	}
}

func TestTaskThatComesBack(t *testing.T) {
	c := following(t, func(q said) turn {
		if strings.HasPrefix(q.Last, "save_task") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		return turn{Text: "Told: " + q.Last}
	})
	ctx := context.Background()
	cv, _ := put(t, c, Conv{}, `save_task {"title":"Tides","prompt":"Say how the tide is.","every":"day","at":"08:00","here":true}`)
	l, _ := c.Store.Schedules(ctx)
	if len(l) != 1 || l[0].ConvID != cv.ID || l[0].Fresh {
		t.Fatalf("%+v", l)
	}
	if _, err := c.RunTask(ctx, l[0]); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	if got := texts(t, c, cv.ID); !strings.Contains(got, "how the tide is") {
		t.Error(got)
	}
	if v, _ := c.Store.Schedule(ctx, l[0].ID); v.ConvID != cv.ID {
		t.Error("it moved to", v.ConvID)
	}
}

func TestSidesInAnotherProject(t *testing.T) {
	c := following(t, func(q said) turn {
		if strings.HasPrefix(q.Last, "start_chats") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if len(q.Results) > 0 {
			return turn{Text: q.Results[0]}
		}
		return turn{Text: "Found it"}
	})
	ctx := context.Background()
	boats := must(c.Store.SaveProject(ctx, Project{Name: "Boats"}))
	_ = must(c.Store.SaveProject(ctx, Project{Name: "Secret", Alone: true}))
	cv, m := put(t, c, Conv{}, `start_chats {"chats":[{"title":"A","task":"part one","project":"boats"}]}`)
	if !strings.Contains(m.Plain(), "Found it") {
		t.Fatal(m.Plain())
	}
	l, _ := c.Store.sidesBy(ctx, `parent_id = ?`, cv.ID)
	if len(l) != 1 {
		t.Fatal(l)
	}
	if v, _ := c.Store.Conv(ctx, l[0].Conv); v.ProjectID != boats {
		t.Error("it is in", v.ProjectID)
	}
	for name, want := range map[string]string{"Secret": "can't be reached", "Trains": "there is no project"} {
		_, m = put(t, c, Conv{}, `start_chats {"chats":[{"title":"A","task":"part one","project":"`+name+`"}]}`)
		if !strings.Contains(m.Plain(), want) || strings.Contains(m.Plain(), "Secret") && name == "Trains" {
			t.Error(m.Plain())
		}
	}
}

// What the owner writes while the model writes the same document stays.
func TestWritingTogether(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv := must(c.Store.SaveConv(ctx, Conv{Title: "Boats"}))
	ts := &toolSet{c: c, conv: cv, msg: "m", prefs: &Prefs{}}
	ts.fresh()
	r := ts.do1(ctx, Call{Name: "write_document", Args: `{"name":"plan","title":"Plan","kind":"markdown","content":"First.\n\nSecond.\n\nThird."}`})
	a := must(c.Store.Canvas(ctx, r.Doc))
	if _, _, _, err := c.Store.WriteCanvas(ctx, a, "", func(is string) (string, error) { return strings.Replace(is, "Third.", "Third, mine.", 1), nil }); err != nil {
		t.Fatal(err)
	}
	r = ts.do1(ctx, Call{Name: "write_document", Args: `{"name":"plan","title":"Plan","kind":"markdown","content":"First, better.\n\nSecond.\n\nThird."}`})
	if !strings.Contains(r.Result, "what they did was kept") || !strings.Contains(r.Result, "+Third, mine.") {
		t.Error(r.Result)
	}
	got, _, _ := c.Store.CanvasContent(ctx, a.ID, 0)
	if !strings.Contains(got, "First, better.") || !strings.Contains(got, "Third, mine.") {
		t.Errorf("%q", got)
	}
	// Another round, another change by the owner that the model hasn't read,
	// this time in what it writes anew.
	own := func(old, now string) {
		t.Helper()
		if _, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Change: func(is string) (string, error) { return strings.Replace(is, old, now, 1), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	own("Second.", "Second, mine.")
	r = ts.do1(ctx, Call{Name: "write_document", Args: `{"name":"plan","title":"Plan","kind":"markdown","content":"First, better.\n\nAnother.\n\nThird, mine."}`})
	if got, _, _ = c.Store.CanvasContent(ctx, a.ID, 0); got != "First, better.\n\nAnother.\n\nThird, mine." || !strings.Contains(r.Result, "put them back") || !strings.Contains(r.Result, "Second, mine.") {
		t.Errorf("%q %s", got, r.Result)
	}
	own("Another.", "Another one.") // and the next reply doesn't know of it either
	ts = &toolSet{c: c, conv: cv, msg: "m2", prefs: &Prefs{}}
	ts.fresh()
	if r = ts.do1(ctx, Call{Name: "edit_document", Args: `{"name":"plan","old_text":"First, better.","new_text":"First, best."}`}); !strings.Contains(r.Result, "+Another one.") {
		t.Error(r.Result)
	}
	// Nothing changed since: the model's word is final.
	if r = ts.do1(ctx, Call{Name: "write_document", Args: `{"name":"plan","title":"Plan","kind":"markdown","content":"Anew."}`}); strings.Contains(r.Result, "The owner") {
		t.Error(r.Result)
	}
}

// A tool that breaks tells the model, and nothing else notices.
func TestBrokenTool(t *testing.T) {
	c := newChat(t)
	ts := &toolSet{c: c, conv: Conv{ID: "x"}, prefs: &Prefs{}}
	ts.fresh()
	store := c.Store
	c.Store = nil
	r := ts.do1(context.Background(), Call{Name: "list_tasks", Args: `{}`})
	c.Store = store
	if r.Status != "failed" || !strings.Contains(r.Result, "can't be handled") {
		t.Errorf("%+v", r)
	}
}
