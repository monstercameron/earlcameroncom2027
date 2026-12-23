//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A backup is a zip with everything: conversations.json, which other
// programs and Import read, the rest of the tables in tables.json, and the
// bytes of files and of canvases' databases.

// kept are the tables in tables.json, each after those it refers to.
var kept = []string{"projects", "skills", "files", "project_files", "skill_files", "notebook", "memories", "styles", "prompts", "schedules", "task_runs", "canvases", "canvas_versions", "canvas_comments", "studies", "side_chats", "settings"}

type tableRow = map[string]any

func (s *Store) dump(ctx context.Context, table string) ([]tableRow, error) {
	where := ""
	switch table {
	case "settings": // not the keys that sign notifications
		where = ` WHERE key IN ('prefs', 'house') OR key LIKE 'digest:%'`
	case "side_chats": // those that have reported
		where = ` WHERE told = 1 AND conv_id IN (SELECT id FROM conversations WHERE temporary = 0)`
	case "canvases":
		where = ` WHERE conv_id IS NULL OR conv_id IN (SELECT id FROM conversations WHERE temporary = 0)`
	case "canvas_versions", "canvas_comments":
		where = ` WHERE canvas_id IN (SELECT id FROM canvases WHERE conv_id IS NULL OR conv_id IN (SELECT id FROM conversations WHERE temporary = 0))`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM `+table+where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []tableRow{}
	for rows.Next() {
		vals, to := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			to[i] = &vals[i]
		}
		if err := rows.Scan(to...); err != nil {
			return nil, err
		}
		r := tableRow{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// load adds rows that aren't there yet. Columns this version doesn't know
// are left out, and the others get their defaults.
func (s *Store) load(ctx context.Context, table string, rows []tableRow) (n int, err error) {
	have, err := list(ctx, s, func(r scanner) (v string, err error) { return v, r.Scan(&v) }, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		var cols []string
		var vals []any
		for _, c := range have {
			v, ok := r[c]
			if !ok {
				continue
			}
			if f, ok := v.(json.Number); ok {
				i, err := f.Int64()
				if err != nil {
					return n, ErrNotExport
				}
				v = i
			}
			cols, vals = append(cols, c), append(vals, v)
		}
		if len(cols) == 0 {
			continue
		}
		res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO `+table+` (`+strings.Join(cols, ", ")+`) VALUES (?`+strings.Repeat(",?", len(cols)-1)+`)`, vals...)
		if err != nil {
			if strings.Contains(err.Error(), "FOREIGN KEY") {
				continue // it belonged to something that isn't in the backup
			}
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, nil
}

// Backup writes everything but passwords, temporary chats and public links.
func (c *Chat) Backup(ctx context.Context, w io.Writer) error {
	z := zip.NewWriter(w)
	put := func(name string, fn func(io.Writer) error) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: c.Store.now()})
		if err != nil {
			return err
		}
		return fn(f)
	}
	if err := put("conversations.json", func(w io.Writer) error { return c.ExportAll(ctx, w) }); err != nil {
		return err
	}
	tables := map[string][]tableRow{}
	for _, t := range kept {
		rows, err := c.Store.dump(ctx, t)
		if err != nil {
			return err
		}
		tables[t] = rows
	}
	conns, err := c.Store.Connectors(ctx)
	if err != nil {
		return err
	}
	for _, v := range conns { // where they are, but not how to get in
		tables["connectors"] = append(tables["connectors"], tableRow{"id": v.ID, "name": v.Name, "url": v.URL, "enabled": 0, "created_at": c.Store.now().UnixMilli()})
	}
	if err := put("tables.json", func(w io.Writer) error { return json.NewEncoder(w).Encode(tables) }); err != nil {
		return err
	}
	done := map[string]bool{}
	for _, r := range tables["files"] {
		hash, _ := r["hash"].(string)
		if hash == "" || done[hash] {
			continue
		}
		done[hash] = true
		f, err := os.Open(c.Store.Blob(File{Hash: hash}))
		if err != nil {
			continue // it is listed, but its bytes are gone
		}
		err = put("files/"+hash, func(w io.Writer) error { _, err := io.Copy(w, f); return err })
		f.Close()
		if err != nil {
			return err
		}
	}
	for _, r := range tables["canvases"] {
		id, _ := r["id"].(string)
		if !c.Store.HasCanvasData(id) {
			continue
		}
		tmp := filepath.Join(c.Store.dir, "backup-"+newID()+".db")
		err := c.Store.CopyCanvasData(ctx, id, tmp)
		if err == nil {
			var b []byte
			if b, err = os.ReadFile(tmp); err == nil {
				err = put("canvas-data/"+id+".db", func(w io.Writer) error { _, err := w.Write(b); return err })
			}
		}
		_ = os.Remove(tmp)
		if err != nil {
			return err
		}
	}
	return z.Close()
}

// restore reads the parts of a backup that aren't conversations. early is
// true before those are read, for what they refer to.
func (c *Chat) restore(ctx context.Context, z *zip.Reader, early bool) error {
	f, err := z.Open("tables.json")
	if err != nil {
		return nil // an export from somewhere else
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<30))
	d.UseNumber()
	var tables map[string][]tableRow
	if d.Decode(&tables) != nil {
		return ErrNotExport
	}
	first := slices.Index(kept, "canvases")
	names := kept[:first]
	if !early {
		names = append(slices.Clone(kept[first:]), "connectors")
	} else {
		var ok []tableRow
		for _, r := range tables["files"] { // the bytes go first, under their own hash
			hash, _ := r["hash"].(string)
			if len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
				continue
			}
			if _, err := os.Stat(c.Store.Blob(File{Hash: hash})); err != nil {
				i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == "files/"+hash })
				if i < 0 {
					continue
				}
				b, err := unzip(z.File[i], 1<<30)
				if err != nil {
					return err
				}
				if err := os.WriteFile(c.Store.Blob(File{Hash: hash}), b, 0o600); err != nil {
					return err
				}
			}
			ok = append(ok, r)
		}
		tables["files"] = ok
	}
	for _, t := range names {
		if _, err := c.Store.load(ctx, t, tables[t]); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	if early {
		return nil
	}
	for _, f := range z.File {
		id, ok := strings.CutPrefix(f.Name, "canvas-data/")
		id, isDB := strings.CutSuffix(id, ".db")
		if !ok || !isDB || c.Store.HasCanvasData(id) {
			continue
		}
		if _, err := c.Store.Canvas(ctx, id); err != nil { // which also makes sure that the name is a plain ID
			continue
		}
		b, err := unzip(f, 1<<28)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(b, []byte("SQLite format 3\x00")) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(c.Store.canvasDB(id)), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(c.Store.canvasDB(id), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// ---- The file library ---------------------------------------------------------------

// FileInfo is a file and what it is used for.
type FileInfo struct {
	File
	Created time.Time
	Uses    []FileUse
}

// FileUse is a chat, project or skill with a file in it.
type FileUse struct{ Kind, ID, Name string }

// Library lists files, newest first, 50 at a time after the one with the id
// after; q finds them by name or by what they say.
func (s *Store) Library(ctx context.Context, q, after string) (out []FileInfo, more bool, err error) {
	cond, args := everyWord(`(name || ' ' || substr(text, 1, 200000))`, q)
	if after != "" {
		cond += ` AND (created_at, id) < (SELECT created_at, id FROM files WHERE id = ?)`
		args = append(args, after)
	}
	const page = 50
	out, err = list(ctx, s, func(r scanner) (FileInfo, error) {
		var f FileInfo
		var pages string
		var at int64
		err := r.Scan(&f.ID, &f.Hash, &f.Name, &f.Mime, &f.Size, &f.Image, &pages, &at)
		f.Created = ms(at)
		return f, err
	}, `SELECT id, hash, name, mime, size, image, pages, created_at FROM files WHERE `+cond+` AND `+filesInReach+`
		ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, page+1)...)
	if err != nil {
		return nil, false, err
	}
	if len(out) > page {
		out, more = out[:page], true
	}
	for i := range out {
		if out[i].Uses, err = s.fileUses(ctx, out[i].ID); err != nil {
			return nil, false, err
		}
	}
	return out, more, nil
}

func (s *Store) fileUses(ctx context.Context, id string) ([]FileUse, error) {
	return list(ctx, s, func(r scanner) (FileUse, error) {
		var u FileUse
		return u, r.Scan(&u.Kind, &u.ID, &u.Name)
	}, `SELECT 'project', p.id, p.name FROM projects p JOIN project_files f ON f.project_id = p.id WHERE f.file_id = ?1
		UNION ALL SELECT 'skill', k.id, k.name FROM skills k JOIN skill_files f ON f.skill_id = k.id WHERE f.file_id = ?1
		UNION ALL SELECT 'chat', id, title FROM (SELECT DISTINCT c.id, c.title FROM conversations c JOIN messages m ON m.conv_id = c.id WHERE c.locked = 0 AND instr(m.body, ?1) > 0 LIMIT 5)`, id)
}

// Storage is how many files there are, and the bytes they and the database
// take.
func (s *Store) Storage(ctx context.Context) (files int, bytes, db int64) {
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size), 0) FROM (SELECT size FROM files GROUP BY hash)`).Scan(&files, &bytes)
	_ = s.db.QueryRowContext(ctx, `SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()`).Scan(&db)
	return files, bytes, db
}

// DeleteFile removes a file for good, wherever it is used. The messages that
// had it stay without it.
func (s *Store) DeleteFile(ctx context.Context, id string) error {
	f, err := s.File(ctx, id)
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range append([]File{f}, s.Files(ctx, f.Pages)...) {
		if err := s.exec(ctx, `DELETE FROM files WHERE id = ?`, f.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		s.files.Lock()
		var n int
		err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE hash = ?`, f.Hash).Scan(&n)
		if err == nil && n == 0 {
			if err = os.Remove(s.Blob(f)); errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		s.files.Unlock()
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// SaveAsSource puts the text of a reply among a project's files.
func (c *Chat) SaveAsSource(ctx context.Context, project, name, text string) (File, error) {
	return c.saveSource(ctx, project, name, text, "")
}

func (c *Chat) saveSource(ctx context.Context, project, name, text, origin string) (File, error) {
	if _, err := c.Store.Project(ctx, project); err != nil {
		return File{}, err
	}
	if text = strings.TrimSpace(text); text == "" {
		return File{}, errors.New("chat: there is nothing to save")
	}
	if name = clip(strings.TrimSpace(name), 80); name == "" {
		name = strings.Trim(firstWords(strings.TrimLeft(text, "#*> ")), ".*:… ")
	}
	if e := filepath.Ext(name); len(e) < 2 || len(e) > 5 || strings.Contains(e, " ") {
		name += ".md"
	}
	f, err := c.attach(ctx, strings.ReplaceAll(name, "/", "-"), []byte(text), origin, "")
	if err != nil {
		return f, err
	}
	return f, c.Store.ProjectFile(ctx, project, f.ID, true)
}

// SaveLink reads a web page into a project's files, as it is now.
func (c *Chat) SaveLink(ctx context.Context, project, addr string) (File, error) {
	p, err := c.Web.whole(ctx, addr)
	if err != nil {
		return File{}, fmt.Errorf("chat: %w", err)
	}
	name := clip(strings.TrimSpace(p.Title), 60) + " (" + Host(p.URL) + ").md"
	return c.saveSource(ctx, project, name, clip("From "+p.URL+", read on "+c.Store.now().Format("2 January 2006")+".\n\n"+p.Text, maxDoc), p.URL)
}

func (s *Store) fileBytes(f File) []byte {
	b, _ := os.ReadFile(s.Blob(f))
	return b
}
