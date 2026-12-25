package chat

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// scripted is a model that answers as say decides, from the text of each
// request; hold keeps its replies back until it is closed.
type scripted struct {
	mu    sync.Mutex
	heard []string // every request
	hold  chan struct{}
	say   func(body string, n int) (text, tool, args, finish string)
}

func (f *scripted) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heard[len(f.heard)-1]
}

func newScripted(t *testing.T, f *scripted) *Chat {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		f.mu.Lock()
		if !strings.Contains(body, "You name conversations") {
			f.heard = append(f.heard, body)
		}
		n, hold := len(f.heard), f.hold
		f.mu.Unlock()
		if strings.Contains(body, "You name conversations") {
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"A Name"},"finish_reason":"stop"}]}`+"\n\n")
			return
		}
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		text, tool, args, finish := "ok", "", "", "stop"
		if f.say != nil {
			text, tool, args, finish = f.say(body, n)
		}
		d := map[string]any{"content": text}
		if tool != "" {
			d = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c1", "function": map[string]any{"name": tool, "arguments": args}}}}
		}
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": d, "finish_reason": finish}}})
		_, _ = w.Write([]byte("data: " + string(out) + "\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(srv.Close)
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := New(t.Context(), s, NewGlimmer(srv.URL, "k", "m"), NewWeb(""), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func texts(t *testing.T, c *Chat, conv string) string {
	t.Helper()
	cv, err := c.Store.Conv(t.Context(), conv)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := c.Store.Messages(t.Context(), conv)
	out := []string{}
	for _, m := range Path(all, cv.Leaf) {
		out = append(out, m.Plain())
	}
	return strings.Join(out, "|")
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never: " + what)
}

func TestQueue(t *testing.T) {
	hold := make(chan struct{})
	f := &scripted{hold: hold}
	c, ctx := newScripted(t, f), context.Background()
	events, stop := c.Listen()
	defer stop()
	cv, err := c.Send(ctx, Ask{Conv: Conv{Effort: "low"}, Text: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "edit", Parent: ""}); err != ErrBusy {
		t.Errorf("an edit during a reply: %v", err)
	}
	next := cv
	next.Effort = "high"
	for _, s := range []string{"two", "three", "four"} {
		if _, err := c.Send(ctx, Ask{Conv: next, Text: s, Quote: "q" + s, Queue: true}); err != nil {
			t.Fatal(err)
		}
	}
	qs, _ := c.Store.Queue(ctx, cv.ID)
	if len(qs) != 3 || qs[0].Text != "two" || qs[2].Quote != "qfour" {
		t.Fatalf("%+v", qs)
	}
	if err := c.EditQueued(ctx, qs[1].ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.EditQueued(ctx, qs[2].ID, "for\"ty"); err != nil {
		t.Fatal(err)
	}
	close(hold)
	eventually(t, "all sent", func() bool { return texts(t, c, cv.ID) == "one|ok|two|ok|for\"ty|ok" })
	if b := f.last(); !strings.Contains(b, "qfour") || !strings.Contains(b, `"high"`) {
		t.Error("the last message lost its quote or its settings")
	}
	if now, _ := c.Store.Conv(ctx, cv.ID); !now.Unread {
		t.Error("nobody watched, so the chat should be unread")
	}
	kinds := map[string]int{}
	eventually(t, "events", func() bool {
		select {
		case e := <-events:
			kinds[e.Kind]++
		default:
		}
		return kinds["start"] == 3 && kinds["end"] == 3 && kinds["chat"] > 3
	})
}

// A stopped reply leaves what waits alone, until it is sent by hand; sending
// it during a reply ends that one.
func TestQueueStops(t *testing.T) {
	f := &scripted{hold: make(chan struct{})}
	c, ctx := newScripted(t, f), context.Background()
	cv, _ := c.Send(ctx, Ask{Text: "one"})
	for _, s := range []string{"two", "three"} {
		_, _ = c.Send(ctx, Ask{Conv: cv, Text: s, Queue: true})
	}
	c.Stop(cv.ID)
	wait(t, c, cv.ID)
	time.Sleep(50 * time.Millisecond)
	qs, _ := c.Store.Queue(ctx, cv.ID)
	if len(qs) != 2 || c.Running(cv.ID) != nil {
		t.Fatalf("%d waiting after a stop", len(qs))
	}
	if err := c.SendNow(ctx, qs[1].ID); err != nil { // the later one first
		t.Fatal(err)
	}
	if got := texts(t, c, cv.ID); got != "one||three|" {
		t.Errorf("path %q", got)
	}
	if err := c.SendNow(ctx, qs[0].ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the last one", func() bool { return texts(t, c, cv.ID) == "one||three||two|" })
	c.Stop(cv.ID)
	wait(t, c, cv.ID)
}

func TestDrafts(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	f, err := c.Attach(ctx, "a.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Store
	if err := s.SaveDraft(ctx, "new", Draft{Text: "hi", Files: []string{f.ID}}); err != nil {
		t.Fatal(err)
	}
	if d := s.Draft(ctx, "new"); d.Text != "hi" || len(d.Files) != 1 {
		t.Errorf("%+v", d)
	}
	s.now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	if err := s.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.File(ctx, f.ID); err != nil {
		t.Error("tidying took a file that a draft still has")
	}
	_ = s.SaveDraft(ctx, "new", Draft{})
	if err := s.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.File(ctx, f.ID); err == nil {
		t.Error("the file of a deleted draft is still there")
	}
}

// A document that runs into the length limit is kept, and the model is asked
// to go on from there.
func TestCutOffDocument(t *testing.T) {
	f := &scripted{say: func(body string, n int) (string, string, string, string) {
		switch n {
		case 1:
			return "", "write_document", `{"name":"long","title":"Long","kind":"markdown","content":"first half `, "length"
		case 2:
			return "", "write_document", `{"name":"long","title":"x","kind":"code","append":true,"content":"second half"}`, "tool_calls"
		case 3:
			return "", "run_code", `{"code":"1+`, "length"
		}
		return "done", "", "", "stop"
	}}
	c, ctx := newScripted(t, f), context.Background()
	cv, err := c.Send(ctx, Ask{Text: "write"})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	a, err := c.Store.CanvasBySlug(ctx, cv.ID, "long")
	if err != nil {
		t.Fatal(err)
	}
	if text, n, _ := c.Store.CanvasContent(ctx, a.ID, 0); text != "first half second half" || n != 2 || a.Kind != "markdown" || a.Title != "Long" {
		t.Errorf("%q, version %d, %s, %s", text, n, a.Kind, a.Title)
	}
	if b := f.last(); !strings.Contains(b, "right after these words: first half") || !strings.Contains(b, "nothing was done") {
		t.Errorf("the model wasn't told: %s", b[len(b)-900:])
	}
	all, _ := c.Store.Messages(ctx, cv.ID)
	if m := all[1]; m.Cut || m.Status != "done" || len(m.Steps) != 4 || m.Steps[2].Tool.Status != "failed" {
		t.Errorf("%+v", m)
	}
}

// What is on screen, and what the owner changed, reaches the model.
func TestCanvasNote(t *testing.T) {
	f := &scripted{say: func(body string, n int) (string, string, string, string) {
		if n == 1 {
			return "", "write_document", `{"name":"plan","title":"The plan","kind":"markdown","content":"a"}`, "tool_calls"
		}
		return "ok", "", "", "stop"
	}}
	c, ctx := newScripted(t, f), context.Background()
	cv, _ := c.Send(ctx, Ask{Text: "write"})
	wait(t, c, cv.ID)
	a, _ := c.Store.CanvasBySlug(ctx, cv.ID, "plan")
	if _, _, err := c.Store.PutCanvas(ctx, a, "b", ""); err != nil {
		t.Fatal(err)
	}
	cv, _ = c.Store.Conv(ctx, cv.ID)
	if _, err := c.Send(ctx, Ask{Conv: cv, Parent: cv.Leaf, Text: "go on"}); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	if b := f.last(); !strings.Contains(b, "is open beside the chat") || !strings.Contains(b, "has edited") {
		t.Error("the model doesn't know about the canvas")
	}

	// A branch has its own copy, with the versions its messages wrote.
	cv, _ = c.Store.Conv(ctx, cv.ID)
	all, _ := c.Store.Messages(ctx, cv.ID)
	path := Path(all, cv.Leaf)
	br, err := c.Branch(ctx, path[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := c.Store.CanvasBySlug(ctx, br.ID, "plan")
	if err != nil {
		t.Fatal(err)
	}
	all, _ = c.Store.Messages(ctx, br.ID)
	if text, _, _ := c.Store.CanvasContent(ctx, copied.ID, 0); copied.ID == a.ID || text != "b" || all[1].Steps[0].Tool.Doc != copied.ID || copied.Made != all[1].ID {
		t.Errorf("copy %+v, %q", copied, text)
	}
	if br, _ = c.Store.Conv(ctx, br.ID); br.Leaf != all[1].ID {
		t.Error("the branch doesn't end at its last message")
	}
	if empty, err := c.Branch(ctx, path[0].ID); err != nil {
		t.Fatal(err)
	} else if as, _ := c.Store.Canvases(ctx, empty.ID); len(as) != 0 {
		t.Error("a branch from before the canvas has it")
	}
}

func TestSearchMessages(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	for _, m := range [][2]string{{"Boats", "We compared the Laser and the Sunfish for lake sailing in Maine"}, {"Bread", "A sourdough starter needs flour and water"}} {
		cv, _ := c.Store.SaveConv(ctx, Conv{Title: m[0]})
		id := newID()
		if err := c.Store.Save(ctx, Message{ID: id, ConvID: cv.ID, Role: "user", Status: "done", Body: Body{Text: m[1]}}); err != nil {
			t.Fatal(err)
		}
		_ = c.Store.SetLeaf(ctx, cv.ID, id)
	}
	hits, err := c.Store.Search(ctx, "what did we say about sailing boats on the lake?", true, 10)
	if err != nil || len(hits) == 0 || hits[0].Title != "Boats" || !strings.Contains(hits[0].Text, "\x02") {
		t.Errorf("%+v, %v", hits, err)
	}
	if hits, _ := c.Store.Search(ctx, "sailing sourdough", false, 10); len(hits) != 0 {
		t.Error("a strict search needs every word")
	}
	text, err := c.pastChats(ctx, "sourdough recipe", "", "")
	if err != nil || !strings.Contains(text, "flour") || !strings.Contains(text, "/chat?c=") {
		t.Errorf("%s, %v", text, err)
	}
	for _, q := range []string{"", "the", `"(`, "и"} {
		if _, err := c.Store.Search(ctx, q, true, 10); err != nil {
			t.Errorf("%q: %v", q, err)
		}
	}
}

// The owner's switch turns off reading memories, not only writing them.
func TestMemoryOff(t *testing.T) {
	f := &scripted{}
	c, ctx := newScripted(t, f), context.Background()
	_, _ = c.Store.SaveMemory(ctx, Memory{Text: "Likes herons"}, "owner")
	for off, want := range map[string]bool{"": true, "memory": false} {
		cv, _ := c.Send(ctx, Ask{Conv: Conv{OffTools: []string{off}}, Text: "hi"})
		wait(t, c, cv.ID)
		if strings.Contains(f.last(), "herons") != want {
			t.Errorf("off %q: memories sent: %v", off, !want)
		}
	}
}
