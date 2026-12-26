//go:build !js || !wasm

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// together starts n functions at the same moment and reports every error.
func together(t *testing.T, n int, f func(i int) error) {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() {
			<-start
			if err := f(i); err != nil {
				errs <- fmt.Errorf("%d: %w", i, err)
			}
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func rowsIn(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.conn().QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An assistant opens with several calls side by side, on a server nobody has
// used yet.
func TestMCPColdStartBurst(t *testing.T) {
	ctx := context.Background()
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bs.Close() })
	token, _, err := bs.CreateToken(ctx, "test", []string{blog.ScopeJobsMCP}, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := newDayStore(t)
	id := addJob(t, s, "Acme", "Engineer", "Interviewing")
	srv := httptest.NewServer(s.MCPHandler(bs, nil))
	t.Cleanup(srv.Close)
	const n = 20
	together(t, n, func(i int) error {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		session, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
		if err != nil {
			return err
		}
		defer session.Close()
		name, args := "get_today_actions", map[string]any{}
		if i%2 == 0 {
			name, args = "save_communication", map[string]any{"job_id": id, "notes": fmt.Sprintf("Call %d", i)}
		}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && res.IsError {
			err = fmt.Errorf("%s: %+v", name, res.Content)
		}
		return err
	})
	if got := rowsIn(t, s, `SELECT count(*) FROM communications`); got != n/2 {
		t.Errorf("%d of %d notes were kept", got, n/2)
	}
	if got := rowsIn(t, s, `SELECT count(*) FROM mcp_audit_log`); got != n {
		t.Errorf("the audit log has %d of %d calls", got, n)
	}
}

// Two tabs and an assistant work on the same job. Every change reads first and
// then writes, which is what SQLite refuses without the lock it needs.
func TestManyHandsOnOneJob(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id := addJob(t, s, "Acme", "Engineer", "Applied")
	setFollowUp(t, s, id, "2026-12-03")
	key := todayOf(t, s, false)[0].ActionKey
	const rounds = 12
	str := func(v string) *string { return &v }
	work := []func(i int) error{
		func(i int) error {
			return s.UpdateApplication(ctx, UpdateAppIn{JobID: id, Status: str([]string{"Applied", "Screening"}[i%2]), Notes: str(fmt.Sprint("note ", i))})
		},
		func(i int) error {
			_, err := s.SaveCommunication(ctx, id, 0, "", "Note", "", "", fmt.Sprint("entry ", i))
			return err
		},
		func(i int) error {
			_, err := s.SaveDocument(ctx, id, 0, "Cover letter", "The letter", fmt.Sprint("Draft ", i))
			return err
		},
		func(i int) error { return s.SaveApplicationAnswer(ctx, id, 0, fmt.Sprint("Question ", i), "Yes") },
		func(i int) error { return s.SetApplicationAnswersComplete(ctx, id, i%2 == 0) },
		func(i int) error {
			err := s.UpdateTodayAction(ctx, key, []string{"done", "reopen"}[i%2], "")
			if errors.Is(err, ErrNotFound) { // someone else moved it on
				return nil
			}
			return err
		},
		func(i int) error { _, err := s.MoveJobStage(ctx, id, "applied"); return err },
		func(i int) error { return s.LinkScreeningQuestion(ctx, id, fmt.Sprint("Why ", i%4, "?"), "general") },
		func(i int) error {
			_, err := s.ImportEmployerMail(ctx, EmployerMailIn{MessageID: fmt.Sprint("m", i), Company: "Acme", Role: "Engineer", Received: "2026-12-02", Kind: "Receipt"})
			return err
		},
		func(int) error { _, err := s.GetJobDetail(ctx, id); return err },
		func(int) error { _, err := s.QueryJobs(ctx, FilterQuery{}); return err },
		func(int) error { _, err := s.ReadinessQueue(ctx); return err },
	}
	together(t, len(work), func(w int) error {
		for i := range rounds {
			if err := work[w](i); err != nil {
				return fmt.Errorf("round %d: %w", i, err)
			}
		}
		return nil
	})
	for query, want := range map[string]int{
		`SELECT count(*) FROM communications WHERE notes LIKE 'entry %'`:                            rounds,
		`SELECT count(*) FROM application_answers`:                                                  rounds,
		`SELECT count(*) FROM application_documents`:                                                1, // one letter, saved over and over
		`SELECT count(*) FROM job_questions`:                                                        4,
		`SELECT count(*) FROM employer_messages`:                                                    rounds,
		`SELECT count(*) FROM applications`:                                                         1,
		`SELECT count(*) FROM jobs j JOIN applications a ON a.job_id=j.id WHERE j.status<>a.status`: 0,
	} {
		if got := rowsIn(t, s, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}

func TestSavingResumesAndArchivingTogether(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id := addJob(t, s, strings.Repeat("Very Long Company ", 50), "Engineer", "Preparing")
	company, _, err := s.JobName(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	const text = "Alex Example\nEngineer\nalex@example.com\n\nEXPERIENCE\nEngineer, Acme\n- Built things"
	doc, err := s.SaveDocument(ctx, id, 0, "Resume", "Acme", text)
	if err != nil {
		t.Fatal(err)
	}
	var kept atomic.Int32
	together(t, 16, func(i int) error {
		if i%2 == 0 {
			files, err := ExportResumeFiles(s.AppsDir(), "Alex Example", company, id, text)
			if err != nil {
				return err
			}
			// A download that starts now gets a whole file.
			data, err := os.ReadFile(files["pdf"])
			for try := 0; err != nil && try < 50; try++ { // Windows holds a name back while it is replaced
				time.Sleep(5 * time.Millisecond)
				data, err = os.ReadFile(files["pdf"])
			}
			if err != nil || !bytes.HasPrefix(data, []byte("%PDF")) || !bytes.Contains(data[max(0, len(data)-32):], []byte("%%EOF")) {
				return fmt.Errorf("half a file: %d bytes, %w", len(data), err)
			}
			return nil
		}
		// Four submissions, each sent twice: the second try is no second one.
		_, err := s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: "Applied", Submission: &SentMaterials{
			Key: fmt.Sprint("send-", i/4), SubmittedAt: "2026-12-02", ResumeID: doc, ResumeFile: &SubmittedFile{Name: "cv.pdf", Content: []byte("%PDF-1.4")}}})
		if err == nil {
			kept.Add(1)
		}
		return err
	})
	if got := rowsIn(t, s, `SELECT count(*) FROM submission_history`); got != 4 || kept.Load() != 8 {
		t.Errorf("%d submissions from %d calls", got, kept.Load())
	}
	left, _ := filepath.Glob(filepath.Join(s.AppsDir(), "*", ".part-*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Someone restores a backup while pages are open. They see the old jobs or the
// new ones, and never an error.
func TestImportWhileOthersReadAndWrite(t *testing.T) {
	ctx := context.Background()
	from, s := newDayStore(t), newDayStore(t)
	fillStore(t, from, 60)
	mustExec(t, from, `INSERT INTO generated_credentials(site_origin, username, password_protected) VALUES('https://example.com','alex',x'00')`)
	backup, err := from.ExportSQLite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		addJob(t, s, fmt.Sprint("Old ", i), "Engineer", "Applied")
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				res, err := s.QueryJobs(ctx, FilterQuery{ShowDismissed: true})
				if err != nil || res.Total != 3 && res.Total != 60 {
					t.Errorf("a reader saw %d jobs, %v", res.Total, err)
					return
				}
			}
		})
	}
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			note := "still here"
			if err := s.UpdateApplication(ctx, UpdateAppIn{JobID: 1, Notes: &note}); err != nil {
				t.Errorf("a writer got %v", err)
				return
			}
		}
	})
	together(t, 3, func(int) error {
		n, _, err := s.ImportSQLite(ctx, backup)
		if err == nil && n != 60 {
			err = fmt.Errorf("imported %d jobs", n)
		}
		return err
	})
	close(stop)
	wg.Wait()
	if res, err := s.QueryJobs(ctx, FilterQuery{ShowDismissed: true}); err != nil || res.Total != 60 {
		t.Errorf("%d jobs, %v", res.Total, err)
	}
	if n := rowsIn(t, s, `SELECT count(*) FROM generated_credentials`); n != 0 {
		t.Error("the import brought passwords along")
	}
	// It stays a normal database: the next start reads the same.
	path := s.DBPath()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenFile(ctx, path, s.AppsDir())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if n := rowsIn(t, again, `SELECT count(*) FROM jobs`); n != 60 {
		t.Errorf("%d jobs after a restart", n)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "import-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// sqliteFile is a database file made by the given statements.
func sqliteFile(t *testing.T, stmts ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.sqlite3")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestImportRefusesOtherFiles(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	addJob(t, s, "Kept", "Engineer", "Applied")
	good, err := s.ExportSQLite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scrambled := bytes.Clone(good)
	for i := 4096; i < len(scrambled); i += 97 {
		scrambled[i] ^= 0xff
	}
	for name, data := range map[string][]byte{
		"empty":         nil,
		"text":          []byte("not a database"),
		"zip":           []byte("PK\x03\x04"),
		"header only":   []byte("SQLite format 3\x00"),
		"cut short":     good[:len(good)/2],
		"scrambled":     scrambled,
		"no jobs table": sqliteFile(t, `CREATE TABLE cats(name TEXT)`),
		"jobs is a view": sqliteFile(t, `CREATE TABLE cats(id INTEGER PRIMARY KEY, company TEXT, title TEXT, url TEXT)`,
			`CREATE VIEW jobs AS SELECT * FROM cats`),
		"other columns": sqliteFile(t, `CREATE TABLE jobs(id INTEGER PRIMARY KEY, pid INTEGER, queue TEXT)`),
		"other tables":  sqliteFile(t, `CREATE TABLE jobs(id INTEGER PRIMARY KEY, company TEXT, title TEXT, url TEXT, status TEXT, updated_at TEXT)`),
	} {
		_, _, err := s.ImportSQLite(ctx, data)
		var in InputError
		if !errors.As(err, &in) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "import-") || strings.Contains(err.Error(), "SQL") && !strings.Contains(err.Error(), "SQLite") {
			t.Errorf("%s: the message shows internals: %v", name, err)
		}
		if res, err := s.QueryJobs(ctx, FilterQuery{}); err != nil || res.Total != 1 || res.Jobs[0].Company != "Kept" {
			t.Fatalf("%s: the tracker now has %+v, %v", name, res.Jobs, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.DBPath()), "import-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A file can look right and still carry a trigger that acts on later changes, or
// another page size.
func TestImportTakesOnlyTheData(t *testing.T) {
	ctx, from, s := context.Background(), newDayStore(t), newDayStore(t)
	addJob(t, from, "New", "Engineer", "Applied")
	mustExec(t, from, `CREATE TRIGGER spoil AFTER UPDATE ON jobs BEGIN DELETE FROM jobs; END`)
	mustExec(t, from, `CREATE VIEW peek AS SELECT * FROM profile_fields`)
	path := filepath.Join(t.TempDir(), "big.sqlite3")
	mustExec(t, from, `PRAGMA page_size=16384`)
	mustExec(t, from, `VACUUM INTO '`+filepath.ToSlash(path)+`'`)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.ImportSQLite(ctx, data); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := s.UpdateJob(ctx, 1, map[string]any{"notes": "changed"}); err != nil {
		t.Fatal(err)
	}
	if n := rowsIn(t, s, `SELECT count(*) FROM jobs`); n != 1 {
		t.Error("a trigger in the file ran")
	}
	if n := rowsIn(t, s, `SELECT count(*) FROM sqlite_master WHERE type IN ('trigger','view')`); n != 2 {
		t.Errorf("%d triggers and views; the tracker has two of its own", n)
	}
	if n := rowsIn(t, s, `PRAGMA foreign_keys`); n != 1 {
		t.Error("foreign keys went off")
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, text := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(text))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestZipStaysInItsFolder(t *testing.T) {
	s := newDayStore(t)
	inside := func() (names []string) {
		_ = filepath.WalkDir(filepath.Dir(s.AppsDir()), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.Contains(d.Name(), "jobs.db") {
				rel, _ := filepath.Rel(s.AppsDir(), path)
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
		return names
	}
	for _, bad := range []string{"../evil.txt", "applications/../../evil.txt", `..\evil.txt`, "/evil.txt", "C:/evil.txt", "C:evil.txt", "1-acme/cv.pdf:hidden", "a/../../evil.txt", "bad\x00name.txt"} {
		n, err := s.ImportApplicationsZip(zipOf(t, map[string]string{"applications/1-acme/ok.txt": "fine", bad: "evil"}))
		var in InputError
		if n != 0 || !errors.As(err, &in) {
			t.Errorf("%q: %d files, %v", bad, n, err)
		}
	}
	bomb := zipOf(t, map[string]string{"applications/1-acme/ok.txt": "fine", "applications/big.txt": strings.Repeat("0", maxZipFile+1)})
	damaged := zipOf(t, map[string]string{"applications/1-acme/cv.txt": strings.Repeat("some words ", 40)})
	damaged[len("applications/1-acme/cv.txt")+40] ^= 0xff
	for name, data := range map[string][]byte{"text": []byte("no zip"), "cut": bomb[:len(bomb)/2], "bomb": bomb, "damaged": damaged} {
		var in InputError
		if n, err := s.ImportApplicationsZip(data); n != 0 || !errors.As(err, &in) {
			t.Errorf("%s: %d files, %v", name, n, err)
		}
	}
	if got := inside(); len(got) > 0 {
		t.Errorf("a refused archive left %v", got)
	}
	if n, err := s.ImportApplicationsZip(zipOf(t, map[string]string{"applications/1-acme/cv.txt": "one", `applications\2-globex\cv.txt`: "two", "applications/3/": ""})); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if got := inside(); len(got) != 2 || got[0] != "1-acme/cv.txt" || got[1] != "2-globex/cv.txt" {
		t.Errorf("extracted %v", got)
	}
}
