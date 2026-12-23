//go:build !js || !wasm

package chat

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Canvas is a document, drawing, program or web page the model made, kept in
// versions. Its ID is a random UUID that never changes: it is the canvas's
// address (/canvas/<id>), whoever may open it.
type Canvas struct {
	ID, ConvID, Slug string // ConvID is "" once the chat is gone
	Kind             string // markdown, code, html or svg
	Title, Lang      string
	Access           string // AccessOwner, AccessLink or AccessPublic
	Versions         int
	Created, Updated time.Time

	// The messages that made it and that changed it last, while they exist.
	Made, Edited string
	EditedIn     string // the chat that Edited is in, which may be another
	Project      string // its chat's
	ByOwner      bool   // the owner wrote the newest version
	Pinned       bool
	Hidden       bool   // its chat is locked
	Sites        string // other sites that can show it in a frame, with spaces between
	Inline       bool   // only for PutCanvas: it shows in the reply, so it doesn't open beside the chat
}

// Who can open a canvas at its address.
const (
	AccessOwner  = ""       // only the owner, signed in
	AccessLink   = "link"   // anyone who has the address; search engines are told to stay out
	AccessPublic = "public" // everyone; it is in the sitemap
)

// MaxCanvasState is how much a page in a canvas can save.
const MaxCanvasState = 1 << 20

// newUUID is a random (version 4) UUID.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

const canvasCols = `a.id, COALESCE(a.conv_id, ''), a.slug, a.kind, a.title, a.lang, a.access, a.created_at, a.updated_at, (SELECT COUNT(*) FROM canvas_versions v WHERE v.canvas_id = a.id),
	COALESCE((SELECT msg_id FROM canvas_versions v WHERE v.canvas_id = a.id AND n = 1), ''),
	COALESCE((SELECT msg_id FROM canvas_versions v WHERE v.canvas_id = a.id AND msg_id != '' ORDER BY n DESC LIMIT 1), ''),
	COALESCE((SELECT m.conv_id FROM canvas_versions v JOIN messages m ON m.id = v.msg_id WHERE v.canvas_id = a.id ORDER BY v.n DESC LIMIT 1), a.conv_id, ''),
	COALESCE((SELECT by = 'owner' FROM canvas_versions v WHERE v.canvas_id = a.id ORDER BY n DESC LIMIT 1), 0), a.pinned, COALESCE((SELECT locked FROM conversations WHERE id = a.conv_id), 0), COALESCE((SELECT project_id FROM conversations WHERE id = a.conv_id), ''), a.sites`

func scanCanvas(r row) (Canvas, error) {
	var a Canvas
	var cr, up int64
	err := r.Scan(&a.ID, &a.ConvID, &a.Slug, &a.Kind, &a.Title, &a.Lang, &a.Access, &cr, &up, &a.Versions, &a.Made, &a.Edited, &a.EditedIn, &a.ByOwner, &a.Pinned, &a.Hidden, &a.Project, &a.Sites)
	a.Created, a.Updated = ms(cr), ms(up)
	return a, err
}

// Canvases lists a conversation's canvases, or everything when conv is "".
func (s *Store) Canvases(ctx context.Context, conv string) ([]Canvas, error) {
	if conv == "" {
		return list(ctx, s, scanCanvas, `SELECT `+canvasCols+` FROM canvases a LEFT JOIN conversations c ON c.id = a.conv_id WHERE COALESCE(c.temporary, 0) = 0 ORDER BY a.updated_at DESC`)
	}
	return list(ctx, s, scanCanvas, `SELECT `+canvasCols+` FROM canvases a WHERE a.conv_id = ? ORDER BY a.created_at`, conv)
}

// PublicCanvases are the ones search engines may list.
func (s *Store) PublicCanvases(ctx context.Context) ([]Canvas, error) {
	return list(ctx, s, scanCanvas, `SELECT `+canvasCols+` FROM canvases a WHERE a.access = ? ORDER BY a.created_at`, AccessPublic)
}

// Canvas finds one by its ID, or by the ID it had before canvases had UUIDs,
// which old messages and bookmarks still hold.
func (s *Store) Canvas(ctx context.Context, id string) (Canvas, error) {
	return one(scanCanvas(s.db.QueryRowContext(ctx, `SELECT `+canvasCols+` FROM canvases a WHERE a.id = ?1 OR a.old_id = ?1`, id)))
}

func (s *Store) CanvasBySlug(ctx context.Context, conv, slug string) (Canvas, error) {
	return one(scanCanvas(s.db.QueryRowContext(ctx, `SELECT `+canvasCols+` FROM canvases a WHERE a.conv_id = ? AND a.slug = ?`, conv, slug)))
}

// CanvasContent returns version n, or the newest when n is 0.
func (s *Store) CanvasContent(ctx context.Context, id string, n int) (string, int, error) {
	var c string
	q, args := `SELECT content, n FROM canvas_versions WHERE canvas_id = ? ORDER BY n DESC LIMIT 1`, []any{id}
	if n > 0 {
		q, args = `SELECT content, n FROM canvas_versions WHERE canvas_id = ? AND n = ?`, []any{id, n}
	}
	_, err := one(0, s.db.QueryRowContext(ctx, q, args...).Scan(&c, &n))
	return c, n, err
}

// PutCanvas creates a canvas, which its chat then opens with, or adds a
// version to one. msg is the message that wrote it, "" for the owner.
func (s *Store) PutCanvas(ctx context.Context, a Canvas, content, msg string) (Canvas, int, error) {
	return s.putCanvas(ctx, a, content, msg, true)
}

// putCanvas takes the notes on a sheet's cells along if notes is true.
func (s *Store) putCanvas(ctx context.Context, a Canvas, content, msg string, notes bool) (Canvas, int, error) {
	was := ""
	if notes = notes && a.Kind == "sheet" && a.ID != ""; notes {
		was, _, _ = s.CanvasContent(ctx, a.ID, 0)
	}
	now, by := s.now().UnixMilli(), "model"
	if msg == "" {
		by = "owner"
	}
	n := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if a.ID == "" {
			a.ID = newUUID()
			if _, err := tx.ExecContext(ctx, `INSERT INTO canvases (id, conv_id, slug, kind, title, lang, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
				a.ID, null(a.ConvID), a.Slug, a.Kind, a.Title, a.Lang, now, now); err != nil {
				return err
			}
			if !a.Inline {
				if _, err := tx.ExecContext(ctx, `UPDATE conversations SET canvas = ? WHERE id = ?`, a.ID, a.ConvID); err != nil {
					return err
				}
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE canvases SET kind=?, title=?, lang=?, updated_at=? WHERE id=?`, a.Kind, a.Title, a.Lang, now, a.ID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(n), 0) + 1 FROM canvas_versions WHERE canvas_id = ?`, a.ID).Scan(&n); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO canvas_versions (canvas_id, n, content, by, msg_id, created_at) VALUES (?,?,?,?,?,?)`, a.ID, n, content, by, msg, now)
		return err
	})
	a.Versions = n
	if err == nil && notes && was != content {
		err = s.moveNotes(ctx, a.ID, was, content, nil)
	}
	return a, n, err
}

// Kinds are what a canvas can be.
var Kinds = []string{"markdown", "code", "html", "react", "svg", "slides", "sheet", "diagram", "board"}

// SetCanvasAccess changes who can open a canvas. The address stays the same.
func (s *Store) SetCanvasAccess(ctx context.Context, id, access string) error {
	if access != AccessOwner && access != AccessLink && access != AccessPublic {
		return errors.New("unknown access")
	}
	return s.canvasSet(ctx, id, "access", access)
}

var siteForm = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z](:\d{1,5})?$|^localhost(:\d{1,5})?$`)

// SetCanvasSites says which other sites can show a canvas in a frame, given
// as their addresses with spaces, commas or line ends between.
func (s *Store) SetCanvasSites(ctx context.Context, id, sites string) error {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(sites), func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		scheme, host := "https://", strings.TrimPrefix(w, "https://")
		if h, ok := strings.CutPrefix(w, "http://"); ok {
			host = h
		}
		host, _, _ = strings.Cut(host, "/")
		if !siteForm.MatchString(host) {
			return errors.New("chat: “" + clip(w, 80) + "” isn't the address of a site, such as example.com")
		}
		if strings.HasPrefix(host, "localhost") {
			scheme = "http://"
		}
		if v := scheme + host; !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if len(out) > 30 {
		return errors.New("chat: up to 30 sites can show it")
	}
	return s.canvasSet(ctx, id, "sites", strings.Join(out, " "))
}

func (s *Store) RetitleCanvas(ctx context.Context, id, title string) error {
	return s.canvasSet(ctx, id, "title", title)
}

// CanvasFile is a copy of a canvas's newest version, to attach to a message.
func (c *Chat) CanvasFile(ctx context.Context, id string) (File, error) {
	a, err := c.Store.Canvas(ctx, id)
	if err != nil {
		return File{}, err
	}
	text, _, err := c.Store.CanvasContent(ctx, id, 0)
	if err != nil {
		return File{}, err
	}
	name := a.Title + map[string]string{"markdown": ".md", "html": ".html", "svg": ".svg", "code": ".txt", "slides": ".md", "react": ".tsx", "sheet": ".csv", "diagram": ".txt", "board": ".jsonl"}[a.Kind]
	return c.Store.AddFile(ctx, File{Name: name, Mime: "text/plain; charset=utf-8", Text: text}, []byte(text))
}

func (s *Store) PinCanvas(ctx context.Context, id string, on bool) error {
	return s.canvasSet(ctx, id, "pinned", on)
}

// canvasSet updates one column of a canvas; col is never user input.
func (s *Store) canvasSet(ctx context.Context, id, col string, v any) error {
	res, err := s.db.ExecContext(ctx, `UPDATE canvases SET `+col+` = ? WHERE id = ?`, v, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CanvasState is what the page in a canvas has saved for the owner: the JSON
// of its localStorage. Other people's stays in their own browser.
func (s *Store) CanvasState(ctx context.Context, id string) (string, error) {
	var v string
	_, err := one(0, s.db.QueryRowContext(ctx, `SELECT state FROM canvases WHERE id = ?`, id).Scan(&v))
	return v, err
}

func (s *Store) SetCanvasState(ctx context.Context, id, state string) error {
	return s.canvasSet(ctx, id, "state", state)
}

func (s *Store) DeleteCanvas(ctx context.Context, id string) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{`DELETE FROM shares WHERE ref = ?`, `UPDATE conversations SET canvas = '' WHERE canvas = ?`, `DELETE FROM canvases WHERE id = ?`} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.dropCanvasData(id)
}

// OpenCanvas is the canvas a chat was last read with, "" if it was closed.
func (s *Store) OpenCanvas(ctx context.Context, conv string) (string, error) {
	var v string
	_, err := one(0, s.db.QueryRowContext(ctx, `SELECT canvas FROM conversations WHERE id = ?`, conv).Scan(&v))
	return v, err
}

func (s *Store) SetOpenCanvas(ctx context.Context, conv, id string) error {
	return s.set(ctx, conv, "canvas", id)
}

// copyCanvases gives a copy of a conversation its own canvases: the versions
// that the copied messages wrote, and the owner's changes between them. msgs
// maps each copied message to its copy. It returns each canvas's copy.
func (s *Store) copyCanvases(ctx context.Context, from, to string, msgs map[string]string) (map[string]string, error) {
	as, err := s.Canvases(ctx, from)
	if err != nil {
		return nil, err
	}
	open, _ := s.OpenCanvas(ctx, from)
	out := map[string]string{}
	for _, a := range as {
		type version struct {
			content, by, msg string
			at               int64
		}
		vs, err := list(ctx, s, func(r row) (v version, err error) { return v, r.Scan(&v.content, &v.by, &v.msg, &v.at) },
			`SELECT content, by, msg_id, created_at FROM canvas_versions WHERE canvas_id = ? ORDER BY n`, a.ID)
		if err != nil {
			return nil, err
		}
		keep := 0 // up to the last version that a copied message wrote, and the owner's changes after it
		for i, v := range vs {
			if msgs[v.msg] != "" || keep == i && keep > 0 && v.msg == "" {
				keep = i + 1
			}
		}
		if keep == 0 {
			continue
		}
		id := newUUID()
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO canvases (id, conv_id, slug, kind, title, lang, state, sources, created_at, updated_at)
				SELECT ?, ?, slug, kind, title, lang, state, sources, created_at, updated_at FROM canvases WHERE id = ?`, id, to, a.ID); err != nil {
				return err
			}
			for i, v := range vs[:keep] {
				if _, err := tx.ExecContext(ctx, `INSERT INTO canvas_versions (canvas_id, n, content, by, msg_id, created_at) VALUES (?,?,?,?,?,?)`, id, i+1, v.content, v.by, msgs[v.msg], v.at); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if s.HasCanvasData(a.ID) {
			if err := s.CopyCanvasData(ctx, a.ID, s.canvasDB(id)); err != nil {
				return nil, err
			}
		}
		out[a.ID] = id
		if a.ID == open {
			if err := s.SetOpenCanvas(ctx, to, id); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
