//go:build !js || !wasm

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// --- Employer Searches (Greenhouse & Ashby polling) ---

type EmployerSearch struct {
	ID          int64            `json:"id"`
	Name        string           `json:"name"`
	Company     string           `json:"company"`
	Provider    string           `json:"provider"` // Greenhouse or Ashby
	Slug        string           `json:"slug"`
	Keywords    string           `json:"keywords"`
	Location    string           `json:"location"`
	Levels      string           `json:"levels"`
	Remote      bool             `json:"remote"`
	Days        int              `json:"days"`
	LastChecked string           `json:"lastChecked"`
	LastError   string           `json:"lastError"`
	Matches     []WatchedListing `json:"matches,omitempty"`
}

type WatchedListing struct {
	ID        int64  `json:"id"`
	External  string `json:"externalId"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Location  string `json:"location"`
	Remote    bool   `json:"remote"`
	FirstSeen string `json:"firstSeen"`
	Published string `json:"published"`
	Repost    bool   `json:"repost"`
	JobID     int64  `json:"jobId,omitempty"`
}

func ParseSearchBoardURL(raw string) (provider, slug string, err error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e == nil && u.Scheme == "https" && u.User == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 && boardSlugRe.MatchString(parts[0]) {
			switch strings.ToLower(u.Host) {
			case "boards.greenhouse.io", "job-boards.greenhouse.io":
				return "Greenhouse", parts[0], nil
			case "jobs.ashbyhq.com":
				return "Ashby", parts[0], nil
			}
		}
	}
	return "", "", InputError("Enter a Greenhouse (boards.greenhouse.io/...) or Ashby (jobs.ashbyhq.com/...) board URL.")
}

func (s *Store) ListEmployerSearches(ctx context.Context) ([]EmployerSearch, error) {
	db := s.conn()
	rows, err := db.QueryContext(ctx, `SELECT id, name, company, provider, slug, keywords, location, levels, remote, days, last_checked, last_error FROM employer_searches ORDER BY name, company, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []EmployerSearch
	for rows.Next() {
		var es EmployerSearch
		var rem int
		if err := rows.Scan(&es.ID, &es.Name, &es.Company, &es.Provider, &es.Slug, &es.Keywords, &es.Location, &es.Levels, &rem, &es.Days, &es.LastChecked, &es.LastError); err != nil {
			return nil, err
		}
		es.Remote = rem != 0
		list = append(list, es)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Map known job URLs
	known := map[string]int64{}
	if jrows, err := db.QueryContext(ctx, `SELECT id, url FROM jobs`); err == nil {
		for jrows.Next() {
			var jid int64
			var u string
			if jrows.Scan(&jid, &u) == nil {
				if id := formIdentity(u); id != "" {
					known[id] = jid
				}
			}
		}
		_ = jrows.Err()
		jrows.Close()
	}
	for i := range list {
		list[i].Matches = s.watchMatchesFor(ctx, list[i], known)
	}
	return list, nil
}

func (s *Store) watchMatchesFor(ctx context.Context, es EmployerSearch, known map[string]int64) []WatchedListing {
	rows, err := s.conn().QueryContext(ctx, `SELECT id, external_id, title, url, location, remote, first_seen, published, republished
		FROM board_listings WHERE provider=? AND slug=? AND listed=1 ORDER BY COALESCE(NULLIF(published,''), first_seen) DESC, title LIMIT 100`, es.Provider, es.Slug)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []WatchedListing
	now := s.now()
	for rows.Next() {
		var wl WatchedListing
		var rem, rep int
		if rows.Scan(&wl.ID, &wl.External, &wl.Title, &wl.URL, &wl.Location, &rem, &wl.FirstSeen, &wl.Published, &rep) != nil {
			continue
		}
		wl.Remote = rem != 0
		wl.Repost = rep != 0
		wl.JobID = known[formIdentity(wl.URL)]
		if es.Remote && !wl.Remote {
			continue
		}
		if es.Keywords != "" {
			hit := false
			for _, w := range strings.Split(es.Keywords, ",") {
				if w = strings.TrimSpace(w); w != "" && strings.Contains(strings.ToLower(wl.Title), strings.ToLower(w)) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if es.Location != "" && !strings.Contains(strings.ToLower(wl.Location), strings.ToLower(es.Location)) {
			continue
		}
		if es.Days > 0 {
			dStr := firstNonEmpty(wl.Published, wl.FirstSeen)
			if len(dStr) >= 10 {
				if d, ok := DaysSince(dStr[:10], now); ok && d > es.Days {
					continue
				}
			}
		}
		out = append(out, wl)
	}
	_ = rows.Err()
	return out
}

func (s *Store) SaveEmployerSearch(ctx context.Context, id int64, name, company, boardURL, keywords, location string, remote bool, days int) (int64, error) {
	provider, slug, err := ParseSearchBoardURL(boardURL)
	if err != nil {
		return 0, err
	}
	name, company = strings.TrimSpace(name), strings.TrimSpace(company)
	if name == "" || company == "" {
		return 0, InputError("Enter a search name and company.")
	}
	if days < 0 || days > 365 {
		days = 14
	}
	rem := 0
	if remote {
		rem = 1
	}
	if id > 0 {
		err := checkedUpdate(s.conn().ExecContext(ctx, `UPDATE employer_searches SET name=?, company=?, provider=?, slug=?, keywords=?, location=?, remote=?, days=?, last_checked='', last_error='' WHERE id=?`,
			name, company, provider, slug, strings.TrimSpace(keywords), strings.TrimSpace(location), rem, days, id))
		return id, err
	}
	res, err := s.conn().ExecContext(ctx, `INSERT INTO employer_searches(name, company, provider, slug, keywords, location, levels, remote, days) VALUES(?,?,?,?,?,?,'',?,?)`,
		name, company, provider, slug, strings.TrimSpace(keywords), strings.TrimSpace(location), rem, days)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteEmployerSearch(ctx context.Context, id int64) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `DELETE FROM employer_searches WHERE id=?`, id))
}

var remoteWordRe = regexp.MustCompile(`(?i)\bremote\b`)
var remoteExclRe = regexp.MustCompile(`(?i)\b(?:not|no|non)[ -]+remote\b`)

// CheckEmployerSearch polls the live Greenhouse/Ashby public feed and updates board_listings.
func (s *Store) CheckEmployerSearch(ctx context.Context, id int64) (int, error) {
	var es EmployerSearch
	var rem int
	if err := s.conn().QueryRowContext(ctx, `SELECT id, name, company, provider, slug, keywords, location, levels, remote, days, last_checked, last_error FROM employer_searches WHERE id=?`, id).Scan(
		&es.ID, &es.Name, &es.Company, &es.Provider, &es.Slug, &es.Keywords, &es.Location, &es.Levels, &rem, &es.Days, &es.LastChecked, &es.LastError,
	); err != nil {
		return 0, ErrNotFound
	}
	endpoint := "https://boards-api.greenhouse.io/v1/boards/" + es.Slug + "/jobs"
	if es.Provider == "Ashby" {
		endpoint = "https://api.ashbyhq.com/posting-api/job-board/" + es.Slug
	}
	started := time.Now().UTC().Format(time.RFC3339)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := boardHTTPCli.Do(req)
	if err != nil {
		_, _ = s.conn().ExecContext(ctx, `UPDATE employer_searches SET last_error=? WHERE id=?`, err.Error(), id)
		return 0, InputError("Could not reach board API: " + err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg := fmt.Sprintf("Board returned HTTP %d", resp.StatusCode)
		_, _ = s.conn().ExecContext(ctx, `UPDATE employer_searches SET last_error=? WHERE id=?`, msg, id)
		return 0, InputError(msg)
	}
	var feed struct{ Jobs *[]json.RawMessage }
	data, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil || json.Unmarshal(data, &feed) != nil || feed.Jobs == nil {
		return 0, InputError("Board returned an unreadable job feed.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	_, _ = tx.ExecContext(ctx, `UPDATE employer_searches SET last_checked=?, last_error='' WHERE provider=? AND slug=?`, started, es.Provider, es.Slug)
	_, _ = tx.ExecContext(ctx, `UPDATE board_listings SET listed=0 WHERE provider=? AND slug=?`, es.Provider, es.Slug)
	count := 0
	for _, raw := range *feed.Jobs {
		var extID, title, link, loc, pub, upd string
		var isRem bool
		if es.Provider == "Greenhouse" {
			var g struct {
				ID        int64
				Title     string
				Location  struct{ Name string }
				URL       string `json:"absolute_url"`
				Updated   string `json:"updated_at"`
				Published string `json:"first_published"`
			}
			if json.Unmarshal(raw, &g) != nil || g.ID <= 0 || g.Title == "" {
				continue
			}
			extID, title, link, loc, pub, upd = strconv.FormatInt(g.ID, 10), g.Title, g.URL, g.Location.Name, g.Published, g.Updated
			isRem = remoteWordRe.MatchString(loc) && !remoteExclRe.MatchString(loc)
		} else {
			var a struct {
				JobURL, Title, Location, PublishedAt, WorkplaceType string
				IsRemote                                            bool
			}
			if json.Unmarshal(raw, &a) != nil || a.Title == "" {
				continue
			}
			extID, title, link, loc, pub = publicBoard(a.JobURL).ID, a.Title, a.JobURL, a.Location, a.PublishedAt
			isRem = a.IsRemote || strings.EqualFold(a.WorkplaceType, "Remote")
		}
		if extID == "" || !ValidWebURL(link) {
			continue
		}
		rInt := 0
		if isRem {
			rInt = 1
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO board_listings(provider, slug, external_id, title, url, location, remote, first_seen, published, updated, listed)
			VALUES(?,?,?,?,?,?,?,?,?,?,1)
			ON CONFLICT(provider, slug, external_id) DO UPDATE SET
				title=excluded.title, url=excluded.url, location=excluded.location, remote=excluded.remote,
				published=COALESCE(NULLIF(excluded.published,''), published), updated=COALESCE(NULLIF(excluded.updated,''), updated), listed=1`,
			es.Provider, es.Slug, extID, title, link, loc, rInt, started, pub, upd)
		if err != nil {
			return 0, err
		}
		count++
	}
	return count, tx.Commit()
}

// TrackWatchedListing imports a watched board listing into jobs.
func (s *Store) TrackWatchedListing(ctx context.Context, searchID, listingID int64) (int64, error) {
	var company, title, link, loc, pub string
	var rem int
	if err := s.conn().QueryRowContext(ctx, `SELECT e.company, l.title, l.url, l.location, l.published, l.remote
		FROM board_listings l JOIN employer_searches e ON e.provider=l.provider AND e.slug=l.slug
		WHERE e.id=? AND l.id=?`, searchID, listingID).Scan(&company, &title, &link, &loc, &pub, &rem); err != nil {
		return 0, ErrNotFound
	}
	arr := ""
	if rem != 0 {
		arr = "Remote"
	}
	postDate := ""
	if len(pub) >= 10 && validDate(pub[:10]) {
		postDate = pub[:10]
	}
	return s.CreateJob(ctx, CreateJobIn{
		Company: company, Title: title, URL: link, Location: loc, WorkArrangement: arr,
		PostingDate: postDate, Source: "Watched employer board", PostingStatus: "Open",
	})
}

// --- Research Queue ---

type ResearchTask struct {
	ID       int64  `json:"id"`
	Batch    string `json:"batch"`
	Target   string `json:"target"`
	Owner    string `json:"owner"`
	Expires  string `json:"expires"`
	Finished string `json:"finished"`
	Summary  string `json:"summary"`
	State    string `json:"state"` // Available, Claimed, Checked
	Leads    string `json:"leads"`
}

func (s *Store) ListResearchTasks(ctx context.Context, batch string) ([]ResearchTask, error) {
	rows, err := s.conn().QueryContext(ctx, `SELECT id, batch, target, owner, expires, finished, summary,
		CASE WHEN finished!='' THEN 'Checked' WHEN expires>CURRENT_TIMESTAMP THEN 'Claimed' ELSE 'Available' END state,
		COALESCE((SELECT group_concat(job_id, ', ') FROM research_results r WHERE r.task_id=t.id), '')
		FROM research_tasks t WHERE (?='' OR batch=?) ORDER BY id DESC LIMIT 300`, batch, batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ResearchTask
	for rows.Next() {
		var rt ResearchTask
		if err := rows.Scan(&rt.ID, &rt.Batch, &rt.Target, &rt.Owner, &rt.Expires, &rt.Finished, &rt.Summary, &rt.State, &rt.Leads); err != nil {
			return nil, err
		}
		out = append(out, rt)
	}
	return out, rows.Err()
}

func (s *Store) EnqueueResearchTargets(ctx context.Context, batch string, targets []string) (int, error) {
	batch = strings.TrimSpace(batch)
	if batch == "" || len(batch) > 120 || len(targets) == 0 || len(targets) > 500 {
		return 0, InputError("Enter a batch name and 1–500 HTTPS target URLs.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	added := 0
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return 0, InputError("Each target must be a valid HTTPS URL.")
		}
		u.Fragment = ""
		ident := formIdentity(u.String())
		res, err := tx.ExecContext(ctx, `INSERT INTO research_tasks(batch, target, identity) VALUES(?,?,?) ON CONFLICT(batch, identity) DO NOTHING`, batch, u.String(), ident)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, tx.Commit()
}

type LeasedTarget struct {
	ID      int64  `json:"id"`
	Target  string `json:"target"`
	Token   string `json:"token"`
	Expires string `json:"expires_utc"`
}

func (s *Store) ClaimResearchTarget(ctx context.Context, batch, owner string, taskID int64) (LeasedTarget, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return LeasedTarget{}, InputError("Enter a researcher or agent name.")
	}
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	var out LeasedTarget
	err := s.conn().QueryRowContext(ctx, `UPDATE research_tasks SET owner=?, token=?, expires=datetime('now','+30 minutes')
		WHERE id=(SELECT id FROM research_tasks WHERE batch=? AND finished='' AND (expires='' OR expires<=CURRENT_TIMESTAMP) AND (?=0 OR id=?) ORDER BY id LIMIT 1)
		RETURNING id, target, token, expires`, owner, hex.EncodeToString(tok), strings.TrimSpace(batch), taskID, taskID).Scan(&out.ID, &out.Target, &out.Token, &out.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return out, InputError("No available target in this batch.")
	}
	return out, err
}

func (s *Store) UpdateResearchClaim(ctx context.Context, taskID int64, token, action, summary string, jobIDs []int64) error {
	if taskID <= 0 || token == "" {
		return InputError("Task ID and active lease token are required.")
	}
	const owns = " WHERE id=? AND token=? AND expires>CURRENT_TIMESTAMP AND finished=''"
	switch action {
	case "release", "renew":
		set := "owner='', token='', expires=''"
		if action == "renew" {
			set = "expires=datetime('now','+30 minutes')"
		}
		return checkedUpdate(s.conn().ExecContext(ctx, "UPDATE research_tasks SET "+set+owns, taskID, token))
	case "complete":
		if strings.TrimSpace(summary) == "" {
			return InputError("Provide a coverage summary.")
		}
		tx, err := s.conn().BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := checkedUpdate(tx.ExecContext(ctx, "UPDATE research_tasks SET finished=CURRENT_TIMESTAMP, expires='', summary=?"+owns, strings.TrimSpace(summary), taskID, token)); err != nil {
			return err
		}
		for _, jid := range jobIDs {
			_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO research_results(task_id, job_id) VALUES(?,?)`, taskID, jid)
		}
		return tx.Commit()
	default:
		return InputError("Action must be renew, release, or complete.")
	}
}

// --- Data Management, MCP Audit, Export / Import & Sample Data ---

// RecordMCPCall appends an invocation entry to mcp_audit_log.
func (s *Store) RecordMCPCall(ctx context.Context, tokenPrefix, tool string, ok bool, dur time.Duration, summary string) {
	okInt := 0
	if ok {
		okInt = 1
	}
	if len(summary) > 400 {
		summary = summary[:400] + "…"
	}
	_, _ = s.conn().ExecContext(ctx, `INSERT INTO mcp_audit_log(token_prefix, tool, ok, duration_ms, summary) VALUES(?,?,?,?,?)`,
		tokenPrefix, tool, okInt, dur.Milliseconds(), summary)
}

// DataSummary returns DB table stats and recent MCP audit log entries.
func (s *Store) DataSummary(ctx context.Context) (DataSummary, error) {
	db := s.conn()
	var d DataSummary
	counts := []struct {
		q   string
		dst *int
	}{
		{"SELECT COUNT(*) FROM jobs", &d.Jobs},
		{"SELECT COUNT(*) FROM applications", &d.Applications},
		{"SELECT COUNT(*) FROM application_documents", &d.Documents},
		{"SELECT COUNT(*) FROM communications", &d.Communications},
		{"SELECT COUNT(*) FROM interviews", &d.Interviews},
		{"SELECT COUNT(*) FROM companies", &d.Companies},
		{"SELECT COUNT(*) FROM job_requirements", &d.Requirements},
		{"SELECT COUNT(*) FROM submission_history", &d.Submissions},
	}
	for _, c := range counts {
		_ = db.QueryRowContext(ctx, c.q).Scan(c.dst)
	}
	if fi, err := os.Stat(s.dbPath); err == nil {
		d.DBBytes = fi.Size()
	}
	d.MCPAudit = []MCPAuditEntry{}
	if rows, err := db.QueryContext(ctx, `SELECT id, at, token_prefix, tool, ok, duration_ms, summary FROM mcp_audit_log ORDER BY id DESC LIMIT 100`); err == nil {
		for rows.Next() {
			var e MCPAuditEntry
			var okInt int
			if rows.Scan(&e.ID, &e.At, &e.TokenPrefix, &e.Tool, &okInt, &e.DurationMs, &e.Summary) == nil {
				e.OK = okInt != 0
				d.MCPAudit = append(d.MCPAudit, e)
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	return d, nil
}

// ExportSQLite produces a clean, self-contained SQLite snapshot stripped of
// secrets (mcp_http_token, generated_credentials).
func (s *Store) ExportSQLite(ctx context.Context) ([]byte, error) {
	tmpFile, err := os.CreateTemp("", "jobs-export-*.sqlite3")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpPath)
	defer os.Remove(tmpPath)

	escaped := strings.ReplaceAll(filepath.ToSlash(tmpPath), "'", "''")
	if _, err := s.conn().ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return nil, fmt.Errorf("jobs: vacuum export: %w", err)
	}
	// Strip sensitive rows from exported copy
	copyDB, err := openSQLite(tmpPath)
	if err != nil {
		return nil, err
	}
	_, _ = copyDB.ExecContext(ctx, `PRAGMA secure_delete = 1`)
	_, _ = copyDB.ExecContext(ctx, `DELETE FROM tracker_settings WHERE key IN ('mcp_http_token')`)
	_, _ = copyDB.ExecContext(ctx, `DELETE FROM generated_credentials`)
	_, _ = copyDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	_ = copyDB.Close()
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")
	return os.ReadFile(tmpPath)
}

var sqliteMagic = []byte("SQLite format 3\x00")

// ImportSQLite validates an uploaded .sqlite3 file, migrates it, and atomically swaps it in.
func (s *Store) ImportSQLite(ctx context.Context, data []byte) (jobsCount, appsCount int, err error) {
	if !bytes.HasPrefix(data, sqliteMagic) {
		return 0, 0, InputError("Uploaded file is not a valid SQLite 3 database.")
	}
	tmpPath := s.dbPath + ".import.tmp"
	if err := os.WriteFile(tmpPath, data, 0o640); err != nil {
		return 0, 0, err
	}
	defer func() {
		_ = os.Remove(tmpPath)
		_ = os.Remove(tmpPath + "-wal")
		_ = os.Remove(tmpPath + "-shm")
	}()

	// Validate integrity & jobs table
	probe, err := openSQLite(tmpPath)
	if err != nil {
		return 0, 0, InputError("Could not open uploaded SQLite database.")
	}
	var check string
	if err := probe.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		_ = probe.Close()
		return 0, 0, InputError("Uploaded database failed integrity_check.")
	}
	var hasJobs int
	_ = probe.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='jobs'`).Scan(&hasJobs)
	if hasJobs == 0 {
		_ = probe.Close()
		return 0, 0, InputError("Uploaded database has no jobs table.")
	}
	if err := migrateAll(ctx, probe); err != nil {
		_ = probe.Close()
		return 0, 0, fmt.Errorf("jobs: migrate imported db: %w", err)
	}
	_, _ = probe.ExecContext(ctx, `DELETE FROM tracker_settings WHERE key IN ('mcp_http_token')`)
	_, _ = probe.ExecContext(ctx, `DELETE FROM generated_credentials`)
	_ = probe.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs`).Scan(&jobsCount)
	_ = probe.QueryRowContext(ctx, `SELECT COUNT(*) FROM applications`).Scan(&appsCount)
	_, _ = probe.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	_ = probe.Close()

	// Atomically swap under write lock
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		_, _ = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		_ = s.db.Close()
	}
	_ = os.Remove(s.dbPath + "-wal")
	_ = os.Remove(s.dbPath + "-shm")
	if err := os.Rename(tmpPath, s.dbPath); err != nil {
		// Reopen old db on failure
		s.db, _ = openSQLite(s.dbPath)
		return 0, 0, err
	}
	newDB, err := openSQLite(s.dbPath)
	if err != nil {
		return 0, 0, err
	}
	s.db = newDB
	return jobsCount, appsCount, nil
}

// ImportApplicationsZip extracts an uploaded applications.zip safely into appsDir.
func (s *Store) ImportApplicationsZip(data []byte) (int, error) {
	if s.appsDir == "" {
		return 0, InputError("Applications directory is not configured.")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, InputError("Uploaded file is not a valid ZIP archive.")
	}
	cleanBase := filepath.Clean(s.appsDir) + string(os.PathSeparator)
	extracted := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.Clean(strings.TrimPrefix(f.Name, "applications/"))
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		dst := filepath.Join(s.appsDir, name)
		if !strings.HasPrefix(filepath.Clean(dst), cleanBase) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return extracted, err
		}
		rc, err := f.Open()
		if err != nil {
			return extracted, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, 25<<20))
		_ = rc.Close()
		if err != nil {
			return extracted, err
		}
		if err := os.WriteFile(dst, b, 0o640); err != nil {
			return extracted, err
		}
		extracted++
	}
	return extracted, nil
}

// LoadSampleData seeds an empty database with realistic sample leads & applications.
func (s *Store) LoadSampleData(ctx context.Context) (int, error) {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, InputError(fmt.Sprintf("Sample data only loads into an empty tracker (currently %d jobs).", n))
	}
	day := func(ago int) string { return s.now().AddDate(0, 0, -ago).Format(time.DateOnly) }
	today := day(0)
	samples := []struct {
		company, title, loc, arr, ind, skills, fit, gaps, prio, status string
		sMin, sMax, posted, role, quals, place, pay, open, appliedAgo  int
	}{
		{"Brightwater Analytics", "Senior Backend Engineer (Go)", "Remote, United States", "Remote", "Data and analytics", "Go; PostgreSQL; Kubernetes; gRPC", "Go services and Postgres match recent work.", "Ask about migration ratio.", "High", "Research", 165000, 195000, 3, 27, 22, 20, 13, 10, 0},
		{"Pinecrest Health", "Full Stack Engineer, Patient Tools", "Denver, CO", "Hybrid", "Health care", "TypeScript; React; Go; accessibility", "Accessible front ends and Go APIs.", "3 days/wk onsite.", "Medium", "Applied", 140000, 170000, 9, 23, 20, 12, 11, 9, 6},
		{"Juniper Freight", "Platform Engineer", "Remote, US time zones", "Remote", "Logistics", "Terraform; AWS; Go; observability", "Infrastructure as code and tooling.", "AWS cert listed as plus.", "Medium", "Preparing", 150000, 175000, 14, 22, 18, 20, 12, 7, 0},
		{"Civic Lantern", "Software Engineer, Public Data", "Remote", "Remote", "Government technology", "Python; Go; SQL; open data", "Mission-driven SQL-heavy backend work.", "Lower pay band.", "High", "Interviewing", 125000, 145000, 5, 25, 21, 20, 8, 10, 15},
		{"Copperleaf Energy", "Staff Engineer, Grid Software", "Austin, TX", "Onsite", "Energy", "Rust; Go; distributed systems", "Distributed systems depth.", "Confirm staff scope.", "Low", "Research", 190000, 230000, 21, 20, 15, 6, 15, 6, 0},
		{"Tidewater Learning", "Backend Engineer, Courses", "Remote, North America", "Remote", "Education", "Go; MySQL; REST APIs; caching", "API and caching background fits well.", "6-mo contract-to-hire.", "Medium", "Screening", 65, 80, 2, 21, 22, 20, 9, 10, 4},
	}
	for i, sp := range samples {
		period := "year"
		if sp.sMin < 1000 {
			period = "hour"
		}
		tot := sp.role + sp.quals + sp.place + sp.pay + sp.open
		res, err := tx.ExecContext(ctx, `INSERT INTO jobs(company, title, url, location, work_arrangement, employment_type, industry, skills_required, fit_notes, gaps_questions, priority, salary_min, salary_max, currency, salary_period, posting_date, date_found, last_checked, posting_status, status, source, score_total, score_role, score_qualifications, score_location, score_pay, score_availability, score_confidence, score_explanation, score_as_of)
			VALUES(?,?,?,?,?,'Full-time',?,?,?,?,?,?,?,'USD',?,?,?,?,'Open - sample',?,'Sample data',?,?,?,?,?,?,?,'Sample rubric breakdown.',?)`,
			sp.company, sp.title, fmt.Sprintf("https://example.com/jobs/sample-%d", i+1), sp.loc, sp.arr, sp.ind, sp.skills, sp.fit, sp.gaps,
			sp.prio, sp.sMin, sp.sMax, period, day(sp.posted), day(sp.posted/2), today, sp.status,
			tot, sp.role, sp.quals, sp.place, sp.pay, sp.open, "High", today)
		if err != nil {
			return 0, err
		}
		jid, _ := res.LastInsertId()
		if sp.appliedAgo > 0 {
			ares, err := tx.ExecContext(ctx, `INSERT INTO applications(job_id, status, applied_date, follow_up_date, notes) VALUES(?,?,?,?,?)`,
				jid, sp.status, day(sp.appliedAgo), day(sp.appliedAgo-7), "Sample application.")
			if err != nil {
				return 0, err
			}
			aid, _ := ares.LastInsertId()
			_, _ = tx.ExecContext(ctx, `INSERT INTO communications(application_id, occurred_at, channel, direction, contact, notes) VALUES(?,?,'Email','Received','Recruiter','Thanks for applying; moving forward.')`,
				aid, day(sp.appliedAgo-1)+"T10:00")
		}
	}
	return len(samples), tx.Commit()
}
