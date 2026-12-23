//go:build !js || !wasm

package chat

import (
	"errors"
	"os"
	"testing"
	"time"
)

// Deleting a chat takes its uploads, links and search text with it, and
// leaves what another chat or a project still uses.
func TestDeleteLeavesNothing(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	s := c.Store
	add := func(name, data string) File {
		f, err := s.AddFile(ctx, File{Name: name, Mime: "text/plain"}, []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	chat := func(temp bool, files ...string) Conv {
		cv, err := s.SaveConv(ctx, Conv{Title: "x", Temporary: temp})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Save(ctx, Message{ID: newID(), ConvID: cv.ID, Role: "user", Status: "done", Body: Body{Text: "marigold", Files: files}}); err != nil {
			t.Fatal(err)
		}
		return cv
	}
	gone := func(f File) bool {
		_, err := s.File(ctx, f.ID)
		_, blob := os.Stat(s.Blob(f))
		if errors.Is(err, ErrNotFound) != os.IsNotExist(blob) {
			t.Errorf("%s: row %v, bytes %v", f.Name, err, blob)
		}
		return err != nil
	}
	count := func(q string) (n int) {
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	own, both, shelf := add("own", "1"), add("both", "2"), add("shelf", "3")
	p, err := s.SaveProject(ctx, Project{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ProjectFile(ctx, p, shelf.ID, true); err != nil {
		t.Fatal(err)
	}
	a := chat(false, own.ID, both.ID, shelf.ID)
	chat(false, both.ID)
	art, _, err := s.PutCanvas(ctx, Canvas{ConvID: a.ID, Slug: "d", Kind: "doc", Title: "d"}, "text", "model")
	if err != nil {
		t.Fatal(err)
	}
	open, _, err := s.PutCanvas(ctx, Canvas{ConvID: a.ID, Slug: "shared", Kind: "markdown", Title: "shared"}, "kept", "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCanvasAccess(ctx, open.ID, AccessLink); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{a.ID, art.ID, "elsewhere"} {
		if _, err := s.AddShare(ctx, Share{Kind: "chat", Ref: ref}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Delete(ctx, a.ID, DropPrivate); err != nil {
		t.Fatal(err)
	}
	if !gone(own) || gone(both) || gone(shelf) {
		t.Error("only the chat's own file should go")
	}
	if _, err := s.Canvas(ctx, art.ID); !errors.Is(err, ErrNotFound) {
		t.Error("the chat's private canvas is still there", err)
	}
	if text, _, err := s.CanvasContent(ctx, open.ID, 0); err != nil || text != "kept" {
		t.Error("the shared canvas should outlive its chat", err)
	}
	if err := s.DeleteCanvas(ctx, open.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM canvas_versions`); n != 0 {
		t.Errorf("%d canvas versions left, want 0", n)
	}
	if n := count(`SELECT COUNT(*) FROM shares`); n != 1 {
		t.Errorf("%d links left, want 1", n)
	}
	if n := count(`SELECT COUNT(*) FROM messages_fts`); n != 1 {
		t.Errorf("%d search rows left, want 1", n)
	}

	// Temporary chats and unsent files go by themselves, later.
	tmp, unsent := add("tmp", "4"), add("unsent", "5")
	chat(true, tmp.ID)
	if err := s.Tidy(ctx); err != nil || gone(tmp) || gone(unsent) {
		t.Fatal("tidied too soon", err)
	}
	s.now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	if err := s.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if !gone(tmp) || !gone(unsent) || gone(both) || gone(shelf) {
		t.Error("tidy removed the wrong files")
	}
	if n := count(`SELECT COUNT(*) FROM messages_fts`); n != 1 {
		t.Errorf("%d search rows left after tidy, want 1", n)
	}
}

// Pages cover every chat once, pinned first, however many there are.
func TestPages(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	at := time.Now()
	for i := range 730 {
		// Several share a time, as imported ones can.
		if _, err := c.Store.SaveConv(ctx, Conv{Title: "chat", Pinned: i%200 == 0, Updated: at.Add(time.Duration(i/3) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []Filter{{}, {Query: "chat"}} {
		seen, after, last := map[string]bool{}, "", Conv{Pinned: true, Updated: at.Add(time.Hour)}
		for pages := 1; ; pages++ {
			l, more, err := c.Store.Convs(ctx, f, after, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range l {
				if seen[v.ID] || v.Pinned && !last.Pinned || v.Pinned == last.Pinned && v.Updated.After(last.Updated) {
					t.Fatal("repeated or out of order")
				}
				seen[v.ID], last = true, v
			}
			if !more {
				if pages != 8 || len(seen) != 730 {
					t.Errorf("%d chats in %d pages", len(seen), pages)
				}
				break
			}
			after = l[len(l)-1].ID
		}
	}
}
