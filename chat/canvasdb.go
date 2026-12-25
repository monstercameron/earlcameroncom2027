//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"modernc.org/sqlite"
)

// A web page on a canvas can have a SQLite database of its own, for a form,
// notes or a prototype. The page declares it:
//
//	<script type="application/json" id="database">
//	{"schema": ["CREATE TABLE IF NOT EXISTS notes(id INTEGER PRIMARY KEY, text TEXT)"],
//	 "queries": {"add": {"sql": "INSERT INTO notes(text) VALUES(:text)", "who": "anyone"},
//	             "list": {"sql": "SELECT * FROM notes"}}}
//	</script>
//
// and calls db.run("add", {text: "…"}). A browser only ever sends a query's
// name and its values; the SQL comes from the saved page. A visitor can run
// the ones marked "anyone", so a form can take answers without showing
// everybody else's. The file is made the first time the page uses it.

// CanvasData is a page's declaration.
type CanvasData struct {
	Schema  statements             `json:"schema"`
	Queries map[string]CanvasQuery `json:"queries"`
}

type CanvasQuery struct {
	SQL string `json:"sql"`
	Who string `json:"who"` // "anyone", or the owner
}

// statements also reads a single string.
type statements []string

func (s *statements) UnmarshalJSON(b []byte) error {
	var l []string
	if err := json.Unmarshal(b, &l); err == nil {
		*s = l
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err != nil {
		return errors.New("schema must be a list of SQL statements")
	}
	*s = statements{one}
	return nil
}

// CanvasRows is a query's answer.
type CanvasRows struct {
	Rows    []map[string]any `json:"rows"`
	ID      int64            `json:"id"`      // the last row added
	Changes int64            `json:"changes"` // rows added, changed or deleted
}

const (
	maxCanvasDB   = 50 << 20 // bytes on disk
	maxCanvasRows = 2000
	maxCanvasRead = 4 << 20 // bytes in one answer
	canvasDBTime  = 5 * time.Second
)

// CanvasDataError is a mistake in a page's SQL or its use, safe to show.
type CanvasDataError struct{ msg string }

func (e *CanvasDataError) Error() string { return e.msg }

func dataErr(f string, a ...any) error { return &CanvasDataError{fmt.Sprintf(f, a...)} }

var (
	scriptTag = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	dataID    = regexp.MustCompile(`(?i)\bid\s*=\s*["']?database\b["']?`)
)

// CanvasDataOf reads the declaration in a page; nil if it has none.
func CanvasDataOf(page string) (*CanvasData, error) {
	for _, m := range scriptTag.FindAllStringSubmatch(page, -1) {
		if !dataID.MatchString(m[1]) {
			continue
		}
		var d CanvasData
		if err := json.Unmarshal([]byte(m[2]), &d); err != nil {
			return nil, dataErr("the database declaration isn't valid JSON: %v", err)
		}
		for _, q := range d.Schema {
			if _, err := scanSQL(q); err != nil {
				return nil, err
			}
		}
		for name, q := range d.Queries {
			s, err := scanSQL(q.SQL)
			if err != nil {
				return nil, dataErr("query %q: %v", name, err)
			}
			if !s.single {
				return nil, dataErr("query %q must be one statement", name)
			}
			if q.Who != "" && q.Who != "owner" && q.Who != "anyone" {
				return nil, dataErr(`query %q: who must be "owner" or "anyone"`, name)
			}
		}
		return &d, nil
	}
	return nil, nil
}

// Anyone lists the queries a visitor may run.
func (d *CanvasData) Anyone() []string {
	var out []string
	for _, n := range slices.Sorted(maps.Keys(d.Queries)) {
		if d.Queries[n].Who == "anyone" {
			out = append(out, n)
		}
	}
	return out
}

// Check runs the schema in memory and compiles every query, so the model
// hears about a mistake while it can still fix it.
func (d *CanvasData) Check(ctx context.Context) error {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return err
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := fence(ctx, c); err != nil {
		return err
	}
	for i, q := range d.Schema {
		if _, err := c.ExecContext(ctx, q); err != nil {
			return dataErr("schema statement %d: %v", i+1, err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(d.Queries)) {
		q := d.Queries[name].SQL
		s, _ := scanSQL(q)
		args, _ := s.bind(nil)
		rows, err := c.QueryContext(ctx, "EXPLAIN "+q, args...)
		if err != nil {
			return dataErr("query %q: %v", name, err)
		}
		rows.Close()
	}
	return nil
}

// fence keeps a page's SQL inside its own file: with no room for another
// database, ATTACH and VACUUM INTO can't open one. (scanSQL refuses them by
// name as well.)
func fence(ctx context.Context, c *sql.Conn) error {
	for id, v := range map[int]int{limitAttached: 0, limitLength: maxCanvasRead, limitSQL: 100_000} {
		if _, err := sqlite.Limit(c, id, v); err != nil {
			return err
		}
	}
	_, err := c.ExecContext(ctx, `PRAGMA trusted_schema = 0`)
	return err
}

// SQLite's SQLITE_LIMIT_ numbers.
const (
	limitLength   = 0
	limitSQL      = 1
	limitAttached = 7
)

// scanned is what matters about a piece of SQL.
type scanned struct {
	names  []string // its :values
	single bool
	reads  bool // it changes nothing
}

// scanSQL walks over SQL, past strings, quoted names and comments. It refuses
// what a page has no use for and what reaches outside its database.
func scanSQL(q string) (scanned, error) {
	s := scanned{single: true}
	first, ended, writes := "", false, false
	word := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
			continue
		case strings.HasPrefix(q[i:], "--"):
			if n := strings.IndexByte(q[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(q)
			}
			continue
		case strings.HasPrefix(q[i:], "/*"):
			if n := strings.Index(q[i+2:], "*/"); n >= 0 {
				i += n + 4
			} else {
				i = len(q)
			}
			continue
		case c == ';':
			ended = true
			i++
			continue
		}
		if ended {
			s.single = false
		}
		switch {
		case c == '\'' || c == '"' || c == '`' || c == '[':
			end := c
			if c == '[' {
				end = ']'
			}
			n := strings.IndexByte(q[i+1:], end)
			if n < 0 {
				return s, dataErr("a quote is never closed")
			}
			i += n + 2 // a doubled quote reads as two strings side by side
		case c == '?':
			return s, dataErr("write values as :name, not ?")
		case (c == ':' || c == '@' || c == '$') && i+1 < len(q) && word(q[i+1]):
			j := i + 1
			for j < len(q) && word(q[j]) {
				j++
			}
			if c != ':' {
				return s, dataErr("write values as :name, not %s", q[i:j])
			}
			if n := q[i+1 : j]; !slices.Contains(s.names, n) {
				s.names = append(s.names, n)
			}
			i = j
		case word(c):
			j := i
			for j < len(q) && word(q[j]) {
				j++
			}
			w := strings.ToUpper(q[i:j])
			if first == "" {
				first = w
			}
			switch {
			case w == "ATTACH", w == "DETACH", w == "VACUUM", w == "LOAD_EXTENSION", w == "PRAGMA", strings.HasPrefix(w, "PRAGMA_"):
				return s, dataErr("%s isn't available", w)
			case w == "INSERT", w == "UPDATE", w == "DELETE", w == "REPLACE", w == "CREATE", w == "DROP", w == "ALTER", w == "REINDEX":
				writes = true
			}
			i = j
		default:
			i++
		}
	}
	if first == "" {
		return s, dataErr("there is no SQL")
	}
	s.reads = first == "SELECT" || first == "VALUES" || first == "WITH" && !writes
	return s, nil
}

// bind matches a page's values to the :names; one it leaves out is NULL.
func (s scanned) bind(values map[string]any) ([]any, error) {
	for k := range values {
		if !slices.Contains(s.names, k) {
			return nil, dataErr("the query has no value called %q; it has %s", k, strings.Join(s.names, ", "))
		}
	}
	var out []any
	for _, n := range s.names {
		v := values[n]
		switch x := v.(type) {
		case json.Number:
			if i, err := x.Int64(); err == nil {
				v = i
			} else {
				v, _ = x.Float64()
			}
		case map[string]any, []any:
			v = toJSON(x)
		}
		out = append(out, sql.Named(n, v))
	}
	return out, nil
}

func (s *Store) canvasDB(id string) string { return filepath.Join(s.dir, "canvas-data", id+".db") }

// RunCanvas runs one of a page's queries. The first makes the database.
func (s *Store) RunCanvas(ctx context.Context, id string, d *CanvasData, name string, values map[string]any, owner bool) (CanvasRows, error) {
	q, ok := CanvasQuery{}, false
	if d != nil {
		q, ok = d.Queries[name]
	}
	if !ok {
		return CanvasRows{}, dataErr("the page has no query called %q", name)
	}
	if !owner && q.Who != "anyone" {
		return CanvasRows{}, dataErr("only the owner can run %q", name)
	}
	sc, err := scanSQL(q.SQL)
	if err != nil {
		return CanvasRows{}, err
	}
	args, err := sc.bind(values)
	if err != nil {
		return CanvasRows{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.canvasDB(id)), 0o750); err != nil {
		return CanvasRows{}, err
	}
	var out CanvasRows
	err = s.onCanvas(ctx, id, func(ctx context.Context, c *sql.Conn) error {
		if err := applySchema(ctx, c, d.Schema); err != nil {
			return err
		}
		out, err = readRows(ctx, c, q.SQL, args)
		return err
	})
	return out, err
}

// ReadCanvas runs a SELECT of the model's own on a page's database.
func (s *Store) ReadCanvas(ctx context.Context, id, q string) (CanvasRows, error) {
	sc, err := scanSQL(q)
	if err != nil {
		return CanvasRows{}, err
	}
	if !sc.reads || !sc.single || len(sc.names) > 0 {
		return CanvasRows{}, dataErr("only one SELECT, with no :values, can run here")
	}
	if !s.HasCanvasData(id) {
		return CanvasRows{}, dataErr("the page hasn't saved anything in its database yet")
	}
	var out CanvasRows
	err = s.onCanvas(ctx, id, func(ctx context.Context, c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, `PRAGMA query_only = 1`); err != nil {
			return err
		}
		out, err = readRows(ctx, c, q, nil)
		return err
	})
	return out, err
}

func (s *Store) onCanvas(ctx context.Context, id string, fn func(context.Context, *sql.Conn) error) error {
	ctx, cancel := context.WithTimeout(ctx, canvasDBTime)
	defer cancel()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: s.canvasDB(id)}).EscapedPath()+
		fmt.Sprintf("?_pragma=busy_timeout(3000)&_pragma=journal_mode(TRUNCATE)&_pragma=foreign_keys(1)&_pragma=max_page_count(%d)&_txlock=immediate", maxCanvasDB/4096))
	if err != nil {
		return err
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := fence(ctx, c); err != nil {
		return err
	}
	err = fn(ctx, c)
	if ctx.Err() != nil {
		return dataErr("that took too long")
	}
	return err
}

// applySchema runs the statements this database hasn't had yet, in order, so
// a page can grow by adding to the end of its list.
func applySchema(ctx context.Context, c *sql.Conn, schema []string) error {
	if _, err := c.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _schema (hash TEXT PRIMARY KEY)`); err != nil {
		return dataErr("%v", err)
	}
	for i, q := range schema {
		sum := sha256.Sum256([]byte(strings.Join(strings.Fields(q), " ")))
		hash := hex.EncodeToString(sum[:])
		var done int
		if err := c.QueryRowContext(ctx, `SELECT COUNT(*) FROM _schema WHERE hash = ?`, hash).Scan(&done); err != nil {
			return dataErr("%v", err)
		}
		if done > 0 {
			continue
		}
		tx, err := c.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		// Another request may have just done it.
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO _schema (hash) VALUES (?)`, hash)
		if err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				_, err = tx.ExecContext(ctx, q)
			}
		}
		if err != nil {
			_ = tx.Rollback()
			return dataErr("schema statement %d: %v", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func readRows(ctx context.Context, c *sql.Conn, q string, args []any) (CanvasRows, error) {
	out := CanvasRows{Rows: []map[string]any{}}
	var before int64
	if err := c.QueryRowContext(ctx, `SELECT total_changes()`).Scan(&before); err != nil {
		return out, err
	}
	rows, err := c.QueryContext(ctx, q, args...)
	if err != nil {
		return out, dataErr("%v", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return out, err
	}
	size := 0
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return out, dataErr("%v", err)
		}
		m := map[string]any{}
		for i, v := range vals {
			switch x := v.(type) {
			case []byte:
				if utf8.Valid(x) {
					v = string(bytes.Clone(x))
				}
				size += len(x)
			case string:
				size += len(x)
			case time.Time:
				v = x.UTC().Format(time.RFC3339)
			}
			size += len(cols[i]) + 8
			m[cols[i]] = v
		}
		out.Rows = append(out.Rows, m)
		if len(out.Rows) > maxCanvasRows || size > maxCanvasRead {
			return CanvasRows{}, dataErr("the answer is too long: add a LIMIT (at most %d rows)", maxCanvasRows)
		}
	}
	if err := rows.Err(); err != nil {
		return out, dataErr("%v", err)
	}
	rows.Close()
	var after int64
	if err := c.QueryRowContext(ctx, `SELECT total_changes(), last_insert_rowid()`).Scan(&after, &out.ID); err != nil {
		return out, err
	}
	if out.Changes = after - before; out.Changes == 0 {
		out.ID = 0
	}
	return out, nil
}

// HasCanvasData reports whether a page has used its database.
func (s *Store) HasCanvasData(id string) bool {
	_, err := os.Stat(s.canvasDB(id))
	return err == nil
}

// CopyCanvasData writes a page's whole database to a new file.
func (s *Store) CopyCanvasData(ctx context.Context, id, to string) error {
	if !s.HasCanvasData(id) {
		return ErrNotFound
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: s.canvasDB(id)}).EscapedPath()+"?_pragma=busy_timeout(3000)")
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, to)
	return err
}

// ClearCanvas forgets everything a page saved, for everyone.
func (s *Store) ClearCanvas(ctx context.Context, id string) error {
	if err := s.canvasSet(ctx, id, "state", ""); err != nil {
		return err
	}
	return s.dropCanvasData(id)
}

func (s *Store) dropCanvasData(ids ...string) error {
	var errs []error
	for _, id := range ids {
		for _, f := range []string{s.canvasDB(id), s.canvasDB(id) + "-journal"} {
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// checkData tells the model what is wrong with a page's database, if
// anything, as part of saying that the page is saved.
func checkData(ctx context.Context, kind, page string) string {
	if kind != "html" {
		return ""
	}
	d, err := CanvasDataOf(page)
	if err == nil && d != nil {
		err = d.Check(ctx)
	}
	if err != nil {
		return " But its database won't work: " + err.Error() + ". Fix it with edit_document."
	}
	return ""
}
