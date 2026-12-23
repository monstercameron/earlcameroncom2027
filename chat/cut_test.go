//go:build !js || !wasm

package chat

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// tree saves messages written "id<parent", the role from the first letter:
// u is the owner's, a is a reply.
func tree(t *testing.T, s *Store, leaf string, nodes ...string) Conv {
	t.Helper()
	cv, err := s.SaveConv(t.Context(), Conv{Title: "t", Leaf: leaf})
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range nodes {
		id, parent, _ := strings.Cut(n, "<")
		role := map[byte]string{'u': "user", 'a': "assistant"}[id[0]]
		if err := s.Save(t.Context(), Message{ID: id, ConvID: cv.ID, Parent: parent, Role: role, Status: "done", Body: Body{Text: "word" + id}, Created: time.UnixMilli(int64(i + 1))}); err != nil {
			t.Fatal(err)
		}
	}
	return cv
}

func TestPlanCut(t *testing.T) {
	all := []Message{{ID: "u1", Role: "user"}, {ID: "a1", Parent: "u1", Role: "assistant"}, {ID: "u2", Parent: "a1", Role: "user"}, {ID: "a2", Parent: "u2", Role: "assistant"},
		{ID: "a1b", Parent: "u1", Role: "assistant"}, {ID: "u2b", Parent: "a1b", Role: "user"}, {ID: "a2b", Parent: "u2b", Role: "assistant"}}
	for _, c := range []struct{ name, cut, gone, path string }{
		{"the last reply", "a2", "a2", "u1 a1 u2"},
		{"a question", "u2", "u2", "u1 a1 a2"},
		{"a reply with another version", "a1", "a1 a1b", "u1 u2 a2"}, // u2 and u2b are now versions of one turn
		{"the first message", "u1", "u1", "a1 u2 a2"},
		{"the end", "u2 a2", "a2 u2", "u1 a1"},
		{"the start, off screen too", "u1 a1", "a1 a1b u1", "u2 a2"},
		{"all of it", "u1 a1 u2 a2", "a1 a1b a2 u1 u2", "u2b a2b"}, // the other branch comes up
		{"nothing that is there", "zz", "", "u1 a1 u2 a2"},
	} {
		p := planCut(all, "a2", strings.Fields(c.cut))
		var gone []string
		var rest []Message
		for _, m := range all {
			if to, ok := p.moved[m.ID]; ok {
				m.Parent = to
			}
			if p.gone[m.ID] {
				gone = append(gone, m.ID)
			} else {
				rest = append(rest, m)
			}
		}
		slices.Sort(gone)
		var path []string
		for _, m := range Path(rest, p.leaf) {
			path = append(path, m.ID)
		}
		if strings.Join(gone, " ") != c.gone || strings.Join(path, " ") != c.path {
			t.Errorf("%s: gone %v, on screen %v; want %s and %s", c.name, gone, path, c.gone, c.path)
		}
		for _, m := range rest {
			if m.Parent != "" && !slices.ContainsFunc(rest, func(o Message) bool { return o.ID == m.Parent }) {
				t.Errorf("%s: %s follows %s, which is gone", c.name, m.ID, m.Parent)
			}
		}
	}
}

func TestCutMessages(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	s := c.Store
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cv := tree(t, s, "a3", "u1", "a1<u1", "u2<a1", "a2<u2", "u3<a2", "a3<u3")
	f, err := s.AddFile(ctx, File{Name: "f", Mime: "text/plain"}, []byte("f"))
	ok(err)
	ok(s.Save(ctx, Message{ID: "u2", ConvID: cv.ID, Parent: "a1", Role: "user", Status: "done", Body: Body{Text: "wordu2", Files: []string{f.ID}}}))
	ok(s.Save(ctx, Message{ID: "a2", ConvID: cv.ID, Parent: "u2", Role: "assistant", Status: "done", Body: Body{Steps: []Step{{Kind: "tool", Tool: &Call{Sources: []Source{{N: 3, URL: "https://example.com/", Title: "E"}}}}}}}))
	put := func(slug string, msgs ...string) Canvas {
		a := Canvas{ConvID: cv.ID, Slug: slug, Kind: "markdown", Title: slug}
		for _, m := range msgs {
			a, _, err = s.PutCanvas(ctx, a, "text [3]", m)
			ok(err)
		}
		a, err = s.Canvas(ctx, a.ID)
		ok(err)
		return a
	}
	only, both, owner := put("only", "a2", ""), put("both", "a1", "a2"), put("later", "a2", "a3")
	if only.Made != "a2" || only.Edited != "a2" || both.Made != "a1" || both.Edited != "a2" || owner.Edited != "a3" {
		t.Fatalf("%+v %+v %+v", only, both, owner)
	}
	_, err = s.AddShare(ctx, Share{Kind: "chat", Ref: cv.ID})
	ok(err)

	cut, err := s.Cutting(ctx, cv.ID, []string{"u2", "a2"})
	if err != nil || cut.Messages != 2 || cut.Versions != 0 || cut.Links != 1 || len(cut.Canvases) != 1 || cut.Canvases[0].ID != only.ID {
		t.Fatalf("%+v, %v", cut, err)
	}
	if _, err := s.Cutting(ctx, cv.ID, []string{"zz"}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	// Keeping: the canvas stays with its sources, and without the message.
	ok(c.CutMessages(ctx, cv.ID, []string{"u2", "a2"}, false))
	all, err := s.Messages(ctx, cv.ID)
	ok(err)
	if len(all) != 4 || len(Path(all, "a3")) != 4 {
		t.Errorf("the chat didn't close up: %+v", all)
	}
	if a, err := s.Canvas(ctx, only.ID); err != nil || a.Made != "" || a.Edited != "" {
		t.Errorf("%+v, %v", a, err)
	}
	if a, _ := s.Canvas(ctx, both.ID); a.Made != "a1" || a.Edited != "a1" {
		t.Errorf("%+v", a)
	}
	if src, err := s.CanvasSources(ctx, only.ID); err != nil || len(src) != 1 || src[0].URL != "https://example.com/" {
		t.Errorf("sources %+v, %v", src, err)
	}
	if _, err := s.File(ctx, f.ID); !errors.Is(err, ErrNotFound) {
		t.Error("the file only it used is still there")
	}
	if l, _, _ := s.Convs(ctx, Filter{Query: "wordu2"}, "", 9); len(l) != 0 {
		t.Error("search still finds it")
	}
	// Deleting: what the messages made goes, unless one that stays changed it.
	ok(c.CutMessages(ctx, cv.ID, []string{"a1"}, true))
	if _, err := s.Canvas(ctx, both.ID); !errors.Is(err, ErrNotFound) {
		t.Error("its canvas is still there", err)
	}
	if _, err := s.Canvas(ctx, owner.ID); err != nil {
		t.Error("a canvas of another message went", err)
	}
	// A reply that has lost its question can't be asked for again, and
	// nothing can follow a message that is gone.
	ok(c.CutMessages(ctx, cv.ID, []string{"u1", "u3"}, false))
	if _, err := c.Retry(ctx, "a3", Conv{Effort: "low"}, ""); err == nil {
		t.Error("retried a reply to nothing")
	}
	if _, err := c.Send(ctx, Ask{Conv: cv, Parent: "a1", Text: "hi"}); !errors.Is(err, ErrNotFound) {
		t.Error("answered a message that is gone", err)
	}
	ok(c.CutMessages(ctx, cv.ID, []string{"a3"}, false))
	if v, err := s.Conv(ctx, cv.ID); err != nil || v.Leaf != "" {
		t.Errorf("an empty chat should stay, %+v, %v", v, err)
	}
	if _, err := c.Send(ctx, Ask{Conv: cv, Text: "hi"}); err != nil {
		t.Error(err)
	}
	if err := c.CutMessages(ctx, cv.ID, []string{"a3"}, false); !errors.Is(err, ErrBusy) {
		t.Error("cut under a running reply", err)
	}
	wait(t, c, cv.ID)

	// A whole chat can leave its canvases behind.
	ok(s.Delete(ctx, cv.ID, KeepCanvases))
	if a, err := s.Canvas(ctx, only.ID); err != nil || a.ConvID != "" {
		t.Errorf("%+v, %v", a, err)
	}
	if l, err := s.Canvases(ctx, ""); err != nil || len(l) != 2 {
		t.Errorf("%d canvases, %v", len(l), err)
	}
}

// Canvases from before versions knew their message find it in the chat.
func TestCanvasMessageMigration(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	all := migrations
	migrations = all[:4]
	s, err := Open(dir)
	migrations = all
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('c', 'C', 1, 1)`,
		`INSERT INTO canvases (id, old_id, conv_id, slug, kind, title, created_at, updated_at) VALUES ('new', 'old', 'c', 's', 'html', 'S', 1, 1)`,
		`INSERT INTO canvas_versions (canvas_id, n, content, by, created_at) VALUES ('new', 1, 'a', 'model', 1), ('new', 2, 'b', 'owner', 2), ('new', 3, 'c', 'model', 3)`,
		`INSERT INTO messages (id, conv_id, role, status, body, created_at) VALUES
			('m1', 'c', 'assistant', 'done', '{"steps":[{"kind":"text","text":"x"},{"kind":"tool","tool":{"name":"write_document","status":"done","doc":"old","version":1}}]}', 1),
			('m2', 'c', 'assistant', 'done', '{"steps":[{"kind":"tool","tool":{"name":"edit_document","status":"done","label":"Looked at s","doc":"new","version":3}}]}', 2),
			('m3', 'c', 'assistant', 'done', '{"steps":[{"kind":"tool","tool":{"name":"edit_document","status":"done","label":"Edited S","doc":"new","version":3}}]}', 3),
			('m4', 'c', 'assistant', 'done', '{"text":"no steps"}', 4)`,
	} {
		if err := s.exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if a, err := s.Canvas(ctx, "new"); err != nil || a.Made != "m1" || a.Edited != "m3" {
		t.Errorf("%+v, %v", a, err)
	}
}
