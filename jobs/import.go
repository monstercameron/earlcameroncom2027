//go:build !js || !wasm

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

var sqliteMagic = []byte("SQLite format 3\x00")

// ImportSQLite replaces everything in the tracker with an uploaded .sqlite3
// file. The file is checked, migrated and read in a copy first. Then SQLite
// writes it over the live database in one transaction: a page that is reading
// keeps what it has, and an import that fails changes nothing.
func (s *Store) ImportSQLite(ctx context.Context, data []byte) (jobsCount, appsCount int, err error) {
	if !bytes.HasPrefix(data, sqliteMagic) {
		return 0, 0, InputError("Uploaded file is not a valid SQLite 3 database.")
	}
	s.importMu.Lock()
	defer s.importMu.Unlock()
	db := s.conn()
	if db == nil {
		return 0, 0, errors.New("jobs: store closed")
	}

	dir, err := os.MkdirTemp(filepath.Dir(s.dbPath), "import-*")
	if err != nil {
		return 0, 0, fmt.Errorf("jobs: import: %w", err)
	}
	defer os.RemoveAll(dir)
	tmpPath := filepath.Join(dir, "upload.sqlite3")
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return 0, 0, fmt.Errorf("jobs: import: %w", err)
	}
	// Both files need the same page size for the copy at the end.
	var pageSize int
	if err := db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return 0, 0, err
	}
	if jobsCount, appsCount, err = s.prepareImport(ctx, tmpPath, pageSize); err != nil {
		return 0, 0, err
	}
	if err := restoreInto(ctx, db, tmpPath); err != nil {
		return 0, 0, fmt.Errorf("jobs: import: %w", err)
	}
	return jobsCount, appsCount, nil
}

// prepareImport makes the file at path a database this version can read, or says
// what is wrong with it.
func (s *Store) prepareImport(ctx context.Context, path string, pageSize int) (jobsCount, appsCount int, err error) {
	// The schema in the file is someone else's: nothing in it may call a function
	// with side effects.
	probe, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=trusted_schema(0)&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, 0, InputError("Could not open uploaded SQLite database.")
	}
	defer probe.Close()
	probe.SetMaxOpenConns(1)

	var check string
	if err := probe.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&check); err != nil || check != "ok" {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		return 0, 0, InputError("Uploaded database is damaged. Export it again and try once more.")
	}
	hasJobs, virtual := false, false
	var drop []string
	if err := eachRow(ctx, probe, `SELECT type, name, COALESCE(sql,'') FROM sqlite_master`, func(rows *sql.Rows) error {
		var kind, name, def string
		if err := rows.Scan(&kind, &name, &def); err != nil {
			return err
		}
		switch {
		case kind == "table" && strings.EqualFold(name, "jobs"):
			hasJobs = true
		case kind == "trigger" || kind == "view":
			// migrateAll puts the tracker's own back. Any other would run on
			// every later change.
			drop = append(drop, "DROP "+kind+` IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`"`)
		}
		if kind == "table" && strings.HasPrefix(strings.ToUpper(strings.Join(strings.Fields(def), " ")), "CREATE VIRTUAL") {
			virtual = true
		}
		return nil
	}); err != nil {
		return 0, 0, InputError("Could not read the uploaded database.")
	}
	switch {
	case !hasJobs:
		return 0, 0, InputError("Uploaded database has no jobs table.")
	case virtual:
		return 0, 0, InputError("Uploaded database is not a job tracker export.")
	}
	const unlike = InputError("Uploaded database has a jobs table that this tracker cannot read. Upload a file exported from here.")
	for _, stmt := range drop {
		if _, err := probe.ExecContext(ctx, stmt); err != nil {
			return 0, 0, unlike
		}
	}
	if err := migrateAll(ctx, probe); err != nil {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		return 0, 0, unlike
	}
	// A table can have the right name and still not hold what the pages ask for.
	// Better to find out here than after it has replaced everything.
	copied := &Store{db: probe, dbPath: path, now: s.now}
	if _, err := copied.QueryJobs(ctx, FilterQuery{PageSize: 1}); err != nil {
		return 0, 0, unlike
	}
	if _, err := copied.ListTodayActions(ctx, true); err != nil {
		return 0, 0, unlike
	}
	if _, err := copied.ReadProfile(ctx); err != nil {
		return 0, 0, unlike
	}
	if _, err := copied.ListApplicationLogs(ctx, "", ""); err != nil {
		return 0, 0, unlike
	}
	for _, stmt := range []string{
		`DELETE FROM tracker_settings WHERE key IN ('mcp_http_token')`,
		`DELETE FROM generated_credentials`,
		`PRAGMA journal_mode=DELETE`, // everything in the one file
		`PRAGMA page_size=` + strconv.Itoa(pageSize),
		`VACUUM`,
	} {
		if _, err := probe.ExecContext(ctx, stmt); err != nil {
			return 0, 0, fmt.Errorf("jobs: prepare import: %w", err)
		}
	}
	if err := probe.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM jobs), (SELECT COUNT(*) FROM applications)`).Scan(&jobsCount, &appsCount); err != nil {
		return 0, 0, err
	}
	return jobsCount, appsCount, nil
}

// restoreInto writes the database file at path over db with SQLite's backup API.
// It is one write transaction: it waits for its turn, and rolls back when it
// cannot finish.
func restoreInto(ctx context.Context, db *sql.DB, path string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(raw any) error {
		c, ok := raw.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the database driver cannot restore")
		}
		b, err := c.NewRestore("file:" + filepath.ToSlash(path))
		if err != nil {
			return err
		}
		deadline := time.Now().Add(30 * time.Second)
		for {
			// All pages in one step: the lock is not given up halfway.
			more, stepErr := b.Step(-1)
			if stepErr == nil && !more {
				return b.Finish()
			}
			if stepErr != nil && (!isBusy(stepErr) || time.Now().After(deadline) || ctx.Err() != nil) {
				_ = b.Finish()
				return stepErr
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
}

// isBusy reports that another connection holds the lock.
func isBusy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && (e.Code()&0xff == 5 || e.Code()&0xff == 6) // SQLITE_BUSY, SQLITE_LOCKED
}

// What an uploaded archive of application files may hold. The tracker writes
// three small files for a job, so these are generous.
const (
	maxZipFiles = 20_000
	maxZipFile  = 25 << 20
	maxZipTotal = 512 << 20
)

// ImportApplicationsZip extracts an uploaded applications.zip into appsDir. It
// reads the whole archive before it writes anything, so an archive with a file
// that is damaged, too big or outside the folder leaves the folder as it was.
func (s *Store) ImportApplicationsZip(data []byte) (int, error) {
	if s.appsDir == "" {
		return 0, InputError("Applications directory is not configured.")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, InputError("Uploaded file is not a valid ZIP archive.")
	}
	if len(zr.File) > maxZipFiles {
		return 0, InputError("The archive has more than 20,000 files.")
	}
	type entry struct {
		name string
		file *zip.File
	}
	var entries []entry
	var total int64
	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "applications/")
		if name == "" || strings.HasSuffix(name, "/") || f.FileInfo().IsDir() {
			continue
		}
		// A colon names a drive or a hidden stream on Windows.
		if !f.Mode().IsRegular() || cleanText(name) != name || strings.ContainsAny(name, ":\n\r\t") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return 0, InputError(fmt.Sprintf("The archive has a file outside the applications folder: %q.", cutText(f.Name, 120)))
		}
		if f.UncompressedSize64 > maxZipFile {
			return 0, InputError(fmt.Sprintf("%q is larger than 25 MB.", cutText(name, 120)))
		}
		if total += int64(f.UncompressedSize64); total > maxZipTotal {
			return 0, InputError("The archive holds more than 512 MB.")
		}
		entries = append(entries, entry{filepath.FromSlash(name), f})
	}
	// What a file says about its size is not proof. Reading it is, and it checks
	// the checksum too.
	for _, e := range entries {
		if err := readZipFile(e.file, io.Discard); err != nil {
			return 0, InputError(fmt.Sprintf("%q in the archive is damaged.", cutText(filepath.ToSlash(e.name), 120)))
		}
	}
	// A Root also refuses links that lead out of the folder.
	root, err := os.OpenRoot(s.appsDir)
	if err != nil {
		return 0, fmt.Errorf("jobs: applications folder: %w", err)
	}
	defer root.Close()
	appFilesMu.Lock()
	defer appFilesMu.Unlock()
	for i, e := range entries {
		var buf bytes.Buffer
		if err := readZipFile(e.file, &buf); err != nil {
			return i, err
		}
		if err := root.MkdirAll(filepath.Dir(e.name), 0o750); err != nil {
			return i, fmt.Errorf("jobs: extract: %w", err)
		}
		if err := root.WriteFile(e.name, buf.Bytes(), 0o640); err != nil {
			return i, fmt.Errorf("jobs: extract: %w", err)
		}
	}
	return len(entries), nil
}

func readZipFile(f *zip.File, to io.Writer) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	n, err := io.Copy(to, io.LimitReader(rc, maxZipFile+1))
	if err == nil && n > maxZipFile {
		err = errors.New("larger than it says")
	}
	return err
}

// appFilesMu keeps two saves of one résumé from writing the same files together.
var appFilesMu sync.Mutex

// writeWhole writes a file under another name and then puts it in place, so that
// nobody reads half of one.
func writeWhole(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return err
	}
	// Windows does not replace a file while someone reads it.
	for wait := 5 * time.Millisecond; ; wait *= 2 {
		if err = os.Rename(tmp.Name(), path); err == nil || wait > time.Second {
			return err
		}
		time.Sleep(wait)
	}
}
