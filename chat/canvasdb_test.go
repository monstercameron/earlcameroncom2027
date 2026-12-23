//go:build !js || !wasm

package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const formPage = `<!doctype html><html><head><script id='database' type="application/json">
{"schema":["CREATE TABLE IF NOT EXISTS answers(id INTEGER PRIMARY KEY, name TEXT NOT NULL, n REAL)"],
 "queries":{"add":{"sql":"INSERT INTO answers(name, n) VALUES(:name, :n)","who":"anyone"},
            "list":{"sql":"SELECT * FROM answers ORDER BY id"},
            "slow":{"sql":"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c"},
            "many":{"sql":"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 5000) SELECT x FROM c"}}}
</script></head><body></body></html>`

func TestCanvasData(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	s := c.Store
	cv, err := s.SaveConv(ctx, Conv{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.PutCanvas(ctx, Canvas{ConvID: cv.ID, Slug: "f", Kind: "html", Title: "F"}, formPage, "model")
	if err != nil {
		t.Fatal(err)
	}
	d, err := CanvasDataOf(formPage)
	if err != nil || d == nil {
		t.Fatal(d, err)
	}
	if err := d.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.Anyone(), ","); got != "add" {
		t.Errorf("visitors can run %q", got)
	}
	if s.HasCanvasData(a.ID) {
		t.Error("there is a database before anyone needed one")
	}
	var mine *CanvasDataError
	run := func(name string, v map[string]any, owner bool) (CanvasRows, error) {
		return s.RunCanvas(ctx, a.ID, d, name, v, owner)
	}
	if _, err := run("list", nil, false); !errors.As(err, &mine) || s.HasCanvasData(a.ID) {
		t.Errorf("a visitor read the answers: %v", err)
	}
	// Quotes in a value stay a value.
	out, err := run("add", map[string]any{"name": "Ana'); DROP TABLE answers;--", "n": json.Number("2.5")}, false)
	if err != nil || out.ID != 1 || out.Changes != 1 {
		t.Fatalf("%+v, %v", out, err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := run("add", map[string]any{"name": fmt.Sprint(i), "n": json.Number("7")}, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if out, err = run("list", nil, true); err != nil || len(out.Rows) != 21 || out.Rows[0]["n"] != 2.5 || out.Changes != 0 {
		t.Fatalf("%d rows, %v", len(out.Rows), err)
	}
	for name, v := range map[string]map[string]any{"add": {"nope": 1}, "nope": nil, "many": nil, "slow": nil} {
		if _, err := run(name, v, true); !errors.As(err, &mine) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := run("add", map[string]any{"n": json.Number("1")}, false); !errors.As(err, &mine) || !strings.Contains(err.Error(), "NOT NULL") {
		t.Errorf("a missing name: %v", err)
	}

	// A later version adds to the schema; what is there stays.
	d.Schema = append(d.Schema, "ALTER TABLE answers ADD COLUMN mail TEXT")
	for range 2 {
		if out, err = run("list", nil, true); err != nil || len(out.Rows) != 21 {
			t.Fatalf("after a new column: %d rows, %v", len(out.Rows), err)
		}
	}
	if _, ok := out.Rows[0]["mail"]; !ok {
		t.Error("the new column is missing")
	}

	// The model reads, and only reads.
	if out, err = s.ReadCanvas(ctx, a.ID, "SELECT count(*) AS n FROM answers"); err != nil || out.Rows[0]["n"] != int64(21) {
		t.Errorf("%+v, %v", out, err)
	}
	for _, q := range []string{"DELETE FROM answers", "SELECT 1; DELETE FROM answers", "WITH x AS (SELECT 1) DELETE FROM answers"} {
		if _, err := s.ReadCanvas(ctx, a.ID, q); err == nil {
			t.Errorf("ran %q", q)
		}
	}

	copied := filepath.Join(t.TempDir(), "copy.db")
	if err := s.CopyCanvasData(ctx, a.ID, copied); err != nil {
		t.Error(err)
	}
	if err := s.Delete(ctx, cv.ID, DropPrivate); err != nil || s.HasCanvasData(a.ID) {
		t.Errorf("the database outlived its private page: %v", err)
	}
}

// Nothing in a page's SQL reaches past its own file, even if the check by
// name is fooled.
func TestCanvasDataStaysInside(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	s := c.Store
	secret := filepath.Join(s.dir, "chat.db")
	for _, q := range []string{
		"ATTACH DATABASE '" + secret + "' AS x", "attach '" + secret + "' as x", "SELECT 1; /**/ATTACH '" + secret + "' AS x",
		"VACUUM INTO '" + filepath.Join(s.dir, "out.db") + "'", "PRAGMA max_page_count = 1000000", "SELECT * FROM pragma_database_list", "SELECT load_extension('x')",
		"SELECT ?", "SELECT @a", "SELECT 'open", "", "-- nothing",
	} {
		if _, err := scanSQL(q); err == nil {
			t.Errorf("allowed %q", q)
		}
	}
	for _, q := range []string{"SELECT 'ATTACH; it''s' AS \"PRAGMA\" -- VACUUM", "SELECT /* ; ATTACH */ 1;", "SELECT * FROM t WHERE a = :a AND b = :b_2"} {
		if v, err := scanSQL(q); err != nil || !v.single || !v.reads {
			t.Errorf("refused %q: %+v, %v", q, v, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.canvasDB("x")), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"ATTACH DATABASE '" + secret + "' AS x", "VACUUM INTO '" + filepath.Join(s.dir, "out.db") + "'"} {
		err := s.onCanvas(ctx, "x", func(ctx context.Context, c *sql.Conn) error { _, err := c.ExecContext(ctx, q); return err })
		if err == nil {
			t.Errorf("SQLite itself allowed %q", q)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, "out.db")); err == nil {
		t.Error("a file was written outside")
	}
	for page, want := range map[string]string{
		`<script id="database" type="application/json">{"schema":["CREATE TABLE t(a)"],"queries":{"x":{"sql":"SELECT b FROM t"}}}</script>`: "no such column",
		`<script id="database" type="application/json">{"schema":"CREATE TABL t(a)"}</script>`:                                              "syntax error",
		`<script id="database" type="application/json">{schema}</script>`:                                                                   "JSON",
		`<script id="database" type="application/json">{"queries":{"x":{"sql":"SELECT 1","who":"all"}}}</script>`:                           "who must be",
	} {
		if got := checkData(ctx, "html", page); !strings.Contains(got, want) {
			t.Errorf("want %q in %q", want, got)
		}
	}
	if got := checkData(ctx, "html", "<p>hi</p>"); got != "" {
		t.Error(got)
	}
}
