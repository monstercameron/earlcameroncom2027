//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

// Documents of other chats are in reach by their ids, wherever past chats
// are.

func (t *toolSet) reaches() bool { return t.on("past_chats") && !t.conv.Temporary }

const canvasInReach = `COALESCE(c.temporary, 0) = 0 AND COALESCE(c.locked, 0) = 0 AND ` + inScope

// canvas finds a document by its name in this chat, or by its id or address
// in another.
func (t *toolSet) canvas(ctx context.Context, name string) (Canvas, error) {
	if a, err := t.c.Store.CanvasBySlug(ctx, t.conv.ID, slugify(name)); err == nil {
		return a, nil
	}
	if id := canvasID(name); id != "" && t.reaches() {
		return one(scanCanvas(t.c.Store.db.QueryRowContext(ctx, `SELECT `+canvasCols+` FROM canvases a LEFT JOIN conversations c ON c.id = a.conv_id WHERE a.id = ? AND `+canvasInReach, id, t.c.Store.scope(ctx, t.conv.ProjectID))))
	}
	return Canvas{}, ErrNotFound
}

// canvasID is the id in a name that is one, or that is a canvas's address.
func canvasID(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "?")
	if s = path.Base(s); len(s) != 36 || strings.Count(s, "-") != 4 || strings.Trim(s, "0123456789abcdef-") != "" {
		return ""
	}
	return s
}

func (t *toolSet) findDocuments(ctx context.Context, q string) (string, error) {
	cond, args := everyWord(`(a.title || ' ' || (SELECT content FROM canvas_versions v WHERE v.canvas_id = a.id ORDER BY n DESC LIMIT 1))`, q)
	args = append([]any{t.c.Store.scope(ctx, t.conv.ProjectID), t.conv.ID}, args...)
	l, err := list(ctx, t.c.Store, scanCanvas, `SELECT `+canvasCols+` FROM canvases a LEFT JOIN conversations c ON c.id = a.conv_id WHERE `+canvasInReach+` AND COALESCE(a.conv_id, '') != ? AND `+cond+` ORDER BY a.updated_at DESC LIMIT 20`, args...)
	if err != nil {
		return "", err
	}
	if len(l) == 0 {
		return "No document in another chat has all those words. Try fewer of them, or none to see the latest.", nil
	}
	var b strings.Builder
	for _, a := range l {
		text, _, _ := t.c.Store.CanvasContent(ctx, a.ID, 0)
		title := ""
		if cv, err := t.c.Store.Conv(ctx, a.ConvID); err == nil {
			title = ", from the chat “" + cv.Title + "”"
		}
		fmt.Fprintf(&b, "- %s (%s, changed %s%s)\n  id: %s, address: /canvas/%s\n  begins: %s\n", a.Title, a.Kind, a.Updated.Format("2 January 2006"), title, a.ID, a.ID, clip(strings.Join(strings.Fields(text), " "), 160))
	}
	return b.String() + "Give an id as the name to edit_document (without old_text it returns the whole document), comment_document, query_document or write_document.", nil
}

var errNoDocument = errors.New("there is no document with that name; find_documents looks in other chats, whose documents are named by their ids")

// target is the document that write_document or show_app writes: one there
// is, or a new one.
func (t *toolSet) target(ctx context.Context, name, title string) (Canvas, error) {
	if a, err := t.canvas(ctx, name); err == nil {
		return a, nil
	}
	if canvasID(name) != "" {
		return Canvas{}, errNoDocument
	}
	slug := slugify(cmp.Or(name, title))
	if slug == "" {
		return Canvas{}, errors.New("it needs a name")
	}
	return Canvas{ConvID: t.conv.ID, Slug: slug}, nil
}
