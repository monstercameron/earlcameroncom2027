//go:build !js || !wasm

package chat

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func TestLookAtPage(t *testing.T) {
	c := following(t, func(q said) turn {
		if chatting(q) && len(q.Results) == 0 {
			time.Sleep(30 * time.Millisecond) // until somebody is watching
			return turn{Call: q.Last}
		}
		return turn{Text: "seen"}
	})
	defer func(d time.Duration) { eyesWait = d }(eyesWait)
	eyesWait = time.Millisecond
	ctx := t.Context()
	cv, _ := put(t, c, Conv{}, `write_document {"name":"pier","title":"Pier","kind":"html","content":"<h1>Pier</h1>"}`)
	look := func(conv Conv, watch bool, answer func(call string)) *Call {
		t.Helper()
		now, _ := c.Store.Conv(ctx, conv.ID)
		if _, err := c.Send(ctx, Ask{Conv: now, Parent: now.Leaf, Text: `look_at_page {"name":"pier","phone":true}`}); err != nil {
			t.Fatal(err)
		}
		r := c.Running(conv.ID)
		if watch {
			defer r.Watched()()
		}
		for {
			m, _, ch, done := r.State()
			for _, s := range m.Steps {
				if s.Tool == nil {
					continue
				}
				if v, ok := cards.Parse[cards.Look](s.Tool.Data); ok && s.Tool.Status == "running" && answer != nil {
					if !v.Phone || v.Title != "Pier" {
						t.Errorf("%+v", v)
					}
					answer(s.Tool.ID)
					answer = nil
				}
				if done {
					return s.Tool
				}
			}
			<-ch
		}
	}
	if got := look(cv, false, nil); got.Status != "failed" || !strings.Contains(got.Result, "nobody has the chat open") {
		t.Errorf("%+v", got)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30)))
	got := look(cv, true, func(call string) {
		f, err := c.Attach(ctx, "page.png", b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Answer(cv.ID, call, f.ID); err != nil {
			t.Error(err)
		}
	})
	if got.Status != "done" || len(got.Files) != 1 || got.Data != "" || got.Label != "Looked at “Pier” on a phone" {
		t.Errorf("%+v", got)
	}
	if got := look(cv, true, func(call string) { _ = c.Answer(cv.ID, call, "") }); got.Status != "failed" || !strings.Contains(got.Result, "couldn't be drawn") {
		t.Errorf("%+v", got)
	}
	defer func(d time.Duration) { drawWait = d }(drawWait)
	drawWait = 50 * time.Millisecond
	if got := look(cv, true, nil); got.Status != "failed" || !strings.Contains(got.Result, "in time") {
		t.Errorf("%+v", got)
	}
}

func TestLookAtSlides(t *testing.T) {
	pics := 0
	c := following(t, func(q said) turn {
		if chatting(q) && len(q.Results) == 0 && strings.HasPrefix(q.Last, "look_at_page") || strings.HasPrefix(q.Last, "write_document") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if chatting(q) {
			pics = strings.Count(q.All, "data:image/jpeg")
		}
		return turn{Text: "seen"}
	})
	cv, _ := put(t, c, Conv{}, `write_document {"name":"deck","title":"Deck","kind":"slides","content":"# One\n\n---\n\n# Two\n\n- a\n- b\n\n---\n\n# Three"}`)
	for ask, want := range map[string]string{
		`look_at_page {"name":"deck"}`:               "Looked at slides 1, 2, 3 of “Deck”",
		`look_at_page {"name":"deck","pages":[2,9]}`: "Looked at slide 2 of “Deck”",
	} {
		pics = 0
		_, m := put(t, c, cv, ask)
		if s := m.Steps[0].Tool; s == nil || s.Status != "done" || s.Label != want || pics != strings.Count(want, ",")+1 {
			t.Errorf("%s: %+v, %d pictures", ask, s, pics)
		}
	}
	if _, m := put(t, c, cv, `look_at_page {"name":"deck","pages":[7]}`); m.Steps[0].Tool.Status != "failed" {
		t.Errorf("%+v", m.Steps[0].Tool)
	}
}
