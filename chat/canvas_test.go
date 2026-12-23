//go:build !js || !wasm

package chat

import (
	"path/filepath"
	"regexp"
	"testing"
)

// Documents made before canvases had UUIDs keep their text, versions and
// links, and still answer to the ID old messages hold.
func TestCanvasMigration(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	all := migrations
	migrations = all[:2]
	s, err := Open(dir)
	migrations = all
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('c', 't', 1, 1)`,
		`INSERT INTO artifacts (id, conv_id, slug, kind, title, created_at, updated_at) VALUES ('old1', 'c', 'one', 'html', 'One', 1, 1), ('old2', 'c', 'two', 'markdown', 'Two', 1, 1)`,
		`INSERT INTO artifact_versions (artifact_id, n, content, created_at) VALUES ('old1', 1, 'a', 1), ('old1', 2, 'b', 2), ('old2', 1, 'z', 1)`,
		`INSERT INTO shares (token, kind, ref, title, snapshot, created_at) VALUES ('tok', 'html', 'old1', 'One', 'a', 1), ('chat', 'chat', 'c', 't', 'x', 1)`,
	} {
		if err := s.exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(dir); err != nil {
		t.Fatal(filepath.Base(dir), err)
	}
	defer s.Close()
	a, err := s.Canvas(ctx, "old1")
	if err != nil || a.Versions != 2 || a.ConvID != "c" || a.Access != AccessOwner {
		t.Fatalf("%+v, %v", a, err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(a.ID) {
		t.Errorf("not a UUID: %q", a.ID)
	}
	if text, n, err := s.CanvasContent(ctx, a.ID, 0); text != "b" || n != 2 || err != nil {
		t.Errorf("content %q, version %d, %v", text, n, err)
	}
	if v, err := s.Share(ctx, "tok"); err != nil || v.Ref != a.ID {
		t.Errorf("the old link points to %q, %v", v.Ref, err)
	}
	if v, _ := s.Share(ctx, "chat"); v.Ref != "c" {
		t.Errorf("the chat's link points to %q", v.Ref)
	}
	if l, err := s.Canvases(ctx, ""); err != nil || len(l) != 2 {
		t.Errorf("%d canvases, %v", len(l), err)
	}
}
