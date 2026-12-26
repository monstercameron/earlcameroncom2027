//go:build !js || !wasm

// Package jobs implements the Job Search OS backend: SQLite storage compatible
// with job_search.sqlite3 (via modernc.org/sqlite), 5-part scoring & filtering,
// ATS résumé audit & diffing, PDF/DOCX/TXT export, analytics & market insights,
// employer board polling, research queue, and Streamable HTTP MCP server.
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure Go, keeps CGO_ENABLED=0
)

// ErrNotFound is returned when a job, application, or record does not exist.
var ErrNotFound = errors.New("jobs: not found")

// InputError represents a user-correctable validation error.
type InputError string

func (e InputError) Error() string { return string(e) }

// Store manages the Job Search OS SQLite database and exported application files.
type Store struct {
	mu       sync.RWMutex
	importMu sync.Mutex // one import at a time
	db       *sql.DB
	dbPath   string
	appsDir  string
	now      func() time.Time
}

// Open opens (or initializes) dir/jobs/jobs.db and dir/jobs/applications/.
func Open(ctx context.Context, dir string) (*Store, error) {
	jobsDir := filepath.Join(dir, "jobs")
	appsDir := filepath.Join(jobsDir, "applications")
	return OpenFile(ctx, filepath.Join(jobsDir, "jobs.db"), appsDir)
}

// OpenFile opens (or initializes) a specific SQLite file and applications directory.
func OpenFile(ctx context.Context, dbPath, appsDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, fmt.Errorf("jobs: mkdir db: %w", err)
	}
	if appsDir != "" {
		if err := os.MkdirAll(appsDir, 0o750); err != nil {
			return nil, fmt.Errorf("jobs: mkdir apps: %w", err)
		}
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	if err := migrateAll(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("jobs: migrate: %w", err)
	}
	return &Store{
		db:      db,
		dbPath:  dbPath,
		appsDir: appsDir,
		now:     func() time.Time { return time.Now() },
	}, nil
}

func openSQLite(dbPath string) (*sql.DB, error) {
	// _txlock=immediate takes the write lock when a transaction starts. Nearly
	// every one here reads first and then writes, and SQLite refuses to turn a
	// read into a write once someone else has written: it answers SQLITE_BUSY at
	// once, whatever the busy timeout says.
	//
	// The lists read whole postings. SQLite's own cache of 2 MB holds a few
	// hundred, and beyond that every page view goes back to the disk for each one.
	dsn := "file:" + filepath.ToSlash(dbPath) +
		"?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-16000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	return db, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifies the database is responsive.
func (s *Store) Ping(ctx context.Context) error {
	db := s.conn()
	if db == nil {
		return errors.New("jobs: store closed")
	}
	return db.PingContext(ctx)
}

// DBPath returns the path to the SQLite database file.
func (s *Store) DBPath() string { return s.dbPath }

// AppsDir returns the directory for generated/archived application artifacts.
func (s *Store) AppsDir() string { return s.appsDir }

func (s *Store) conn() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

func (s *Store) todayISO() string {
	return s.now().Format(time.DateOnly)
}

// migrateAll ensures every table and column from job_search.sqlite3 (plus
// mcp_audit_log) exists, while remaining 100% non-destructive on existing DBs.
func migrateAll(ctx context.Context, db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS jobs (
			id INTEGER PRIMARY KEY,
			company TEXT NOT NULL,
			title TEXT NOT NULL,
			category TEXT,
			location TEXT,
			salary_min INTEGER,
			salary_max INTEGER,
			currency TEXT,
			url TEXT NOT NULL UNIQUE,
			notes TEXT,
			status TEXT NOT NULL DEFAULT 'Research',
			date_found TEXT NOT NULL,
			last_checked TEXT,
			applied_date TEXT,
			follow_up_date TEXT,
			work_arrangement TEXT,
			employment_type TEXT,
			seniority TEXT,
			city TEXT,
			region TEXT,
			country TEXT,
			location_eligibility TEXT,
			salary_period TEXT,
			compensation_notes TEXT,
			experience_required TEXT,
			education_requirement TEXT,
			skills_required TEXT,
			skills_preferred TEXT,
			responsibilities TEXT,
			benefits TEXT,
			fit_notes TEXT,
			gaps_questions TEXT,
			priority TEXT,
			posting_status TEXT,
			posting_date TEXT,
			application_deadline TEXT,
			source TEXT,
			contact TEXT,
			next_action TEXT,
			resume_version TEXT,
			updated_at TEXT,
			score_total INTEGER,
			score_role INTEGER,
			score_qualifications INTEGER,
			score_location INTEGER,
			score_pay INTEGER,
			score_availability INTEGER,
			score_confidence TEXT,
			score_explanation TEXT,
			score_as_of TEXT,
			score_version TEXT,
			industry TEXT
		)`,
		// The job picker looks through every name while someone types. This index
		// holds all it reads, so the long postings stay on disk.
		`CREATE INDEX IF NOT EXISTS idx_jobs_names ON jobs(company, title, status, updated_at)`,
		`CREATE TABLE IF NOT EXISTS applications (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL UNIQUE REFERENCES jobs(id),
			status TEXT NOT NULL DEFAULT 'Research',
			applied_date TEXT,
			follow_up_date TEXT,
			contact TEXT,
			notes TEXT,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS interviews (
			id INTEGER PRIMARY KEY,
			application_id INTEGER NOT NULL REFERENCES applications(id),
			scheduled_at TEXT,
			kind TEXT,
			interviewer TEXT,
			outcome TEXT,
			notes TEXT,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS communications (
			id INTEGER PRIMARY KEY,
			application_id INTEGER NOT NULL REFERENCES applications(id),
			occurred_at TEXT,
			channel TEXT,
			direction TEXT,
			contact TEXT,
			notes TEXT,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS application_documents (
			id INTEGER PRIMARY KEY,
			application_id INTEGER NOT NULL REFERENCES applications(id),
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			content TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS tracker_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS application_events (
			id INTEGER PRIMARY KEY,
			application_id INTEGER NOT NULL REFERENCES applications(id),
			occurred_at TEXT NOT NULL,
			kind TEXT NOT NULL,
			detail TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_interviews_application ON interviews(application_id)`,
		`CREATE INDEX IF NOT EXISTS idx_communications_application ON communications(application_id)`,
		`CREATE INDEX IF NOT EXISTS idx_documents_application ON application_documents(application_id)`,
		`CREATE INDEX IF NOT EXISTS idx_events_application ON application_events(application_id)`,
		`CREATE TABLE IF NOT EXISTS profile_fields (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS profile_entries (
			id INTEGER PRIMARY KEY,
			section TEXT NOT NULL,
			position INTEGER NOT NULL DEFAULT 0,
			title TEXT NOT NULL DEFAULT '',
			org TEXT NOT NULL DEFAULT '',
			place TEXT NOT NULL DEFAULT '',
			start_date TEXT NOT NULL DEFAULT '',
			end_date TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			bullets TEXT NOT NULL DEFAULT '',
			on_resume INTEGER NOT NULL DEFAULT 1,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_profile_entries_section ON profile_entries(section, position)`,
		`CREATE TABLE IF NOT EXISTS job_dismissals (
			job_id INTEGER PRIMARY KEY REFERENCES jobs(id),
			dismissed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS companies (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			hq_city TEXT NOT NULL DEFAULT '',
			hq_region TEXT NOT NULL DEFAULT '',
			hq_country TEXT NOT NULL DEFAULT '',
			size_band TEXT NOT NULL DEFAULT '',
			ownership TEXT NOT NULL DEFAULT '',
			founded_year INTEGER,
			website TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS job_locations (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			kind TEXT NOT NULL CHECK (kind IN ('remote', 'office')),
			country TEXT NOT NULL,
			region TEXT NOT NULL DEFAULT '',
			city TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS job_locations_job ON job_locations(job_id)`,
		`CREATE TABLE IF NOT EXISTS job_requirements (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			name TEXT NOT NULL,
			required INTEGER NOT NULL DEFAULT 1,
			years INTEGER,
			owner_has TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS job_requirements_job ON job_requirements(job_id)`,
		`CREATE TABLE IF NOT EXISTS screening_questions (
			id INTEGER PRIMARY KEY,
			prompt TEXT NOT NULL,
			normalized TEXT NOT NULL,
			scope TEXT NOT NULL,
			answer TEXT NOT NULL DEFAULT '',
			UNIQUE(normalized, scope)
		)`,
		`CREATE TABLE IF NOT EXISTS job_questions (
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			question_id INTEGER NOT NULL REFERENCES screening_questions(id),
			PRIMARY KEY(job_id, question_id)
		)`,
		`CREATE INDEX IF NOT EXISTS ix_job_questions_question ON job_questions(question_id)`,
		`CREATE TABLE IF NOT EXISTS application_answers (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			question TEXT NOT NULL,
			answer TEXT NOT NULL,
			UNIQUE(job_id, question, answer)
		)`,
		`CREATE TABLE IF NOT EXISTS application_answer_status (
			job_id INTEGER PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
			complete INTEGER NOT NULL DEFAULT 0 CHECK(complete IN (0, 1))
		)`,
		`CREATE TABLE IF NOT EXISTS form_progress (
			job_id INTEGER PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
			action TEXT NOT NULL,
			form_url TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS posting_checks (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			posting_url TEXT NOT NULL,
			checked_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			result TEXT NOT NULL,
			evidence TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS ix_posting_job ON posting_checks(job_id, id)`,
		`CREATE TABLE IF NOT EXISTS employer_messages (
			message_key TEXT PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			received TEXT NOT NULL,
			kind TEXT NOT NULL,
			follow_up TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS ix_employer_message_job ON employer_messages(job_id, received)`,
		`CREATE TABLE IF NOT EXISTS submission_history (
			id INTEGER PRIMARY KEY,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			submission_key TEXT NOT NULL,
			submitted_at TEXT NOT NULL,
			recorded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			confirmation TEXT NOT NULL,
			resume_name TEXT NOT NULL,
			resume_text TEXT NOT NULL,
			letter_name TEXT NOT NULL,
			letter_text TEXT NOT NULL,
			answers TEXT NOT NULL,
			input_hash TEXT NOT NULL,
			UNIQUE(job_id, submission_key)
		)`,
		`CREATE TABLE IF NOT EXISTS submitted_files (
			submission_id INTEGER NOT NULL REFERENCES submission_history(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			filename TEXT NOT NULL,
			content BLOB NOT NULL,
			PRIMARY KEY(submission_id, kind)
		)`,
		`CREATE TRIGGER IF NOT EXISTS freeze_submitted_file BEFORE UPDATE ON submitted_files BEGIN SELECT RAISE(ABORT, 'Submitted files are read-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS freeze_submission BEFORE UPDATE ON submission_history BEGIN SELECT RAISE(ABORT, 'Submission history is read-only'); END`,
		`CREATE TABLE IF NOT EXISTS generated_credentials (
			id INTEGER PRIMARY KEY,
			site_origin TEXT NOT NULL,
			username TEXT NOT NULL,
			site_name TEXT NOT NULL DEFAULT '',
			job_id INTEGER REFERENCES jobs(id),
			password_protected BLOB NOT NULL,
			notes TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(site_origin, username)
		)`,
		`CREATE TABLE IF NOT EXISTS today_actions (
			task_key TEXT PRIMARY KEY,
			snoozed_until TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS employer_searches (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			company TEXT NOT NULL,
			provider TEXT NOT NULL,
			slug TEXT NOT NULL,
			keywords TEXT NOT NULL,
			location TEXT NOT NULL,
			levels TEXT NOT NULL,
			remote INTEGER NOT NULL,
			days INTEGER NOT NULL,
			last_checked TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS board_refresh (
			provider TEXT NOT NULL,
			slug TEXT NOT NULL,
			started TEXT NOT NULL,
			PRIMARY KEY(provider, slug)
		)`,
		`CREATE TABLE IF NOT EXISTS board_listings (
			id INTEGER PRIMARY KEY,
			provider TEXT NOT NULL,
			slug TEXT NOT NULL,
			external_id TEXT NOT NULL,
			title TEXT NOT NULL,
			url TEXT NOT NULL,
			location TEXT NOT NULL,
			remote INTEGER NOT NULL,
			first_seen TEXT NOT NULL,
			published TEXT NOT NULL,
			updated TEXT NOT NULL,
			republished INTEGER NOT NULL DEFAULT 0,
			listed INTEGER NOT NULL DEFAULT 1,
			UNIQUE(provider, slug, external_id)
		)`,
		`CREATE TABLE IF NOT EXISTS research_tasks (
			id INTEGER PRIMARY KEY,
			batch TEXT NOT NULL,
			target TEXT NOT NULL,
			identity TEXT NOT NULL,
			owner TEXT NOT NULL DEFAULT '',
			token TEXT NOT NULL DEFAULT '',
			expires TEXT NOT NULL DEFAULT '',
			finished TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			UNIQUE(batch, identity)
		)`,
		`CREATE TABLE IF NOT EXISTS research_results (
			task_id INTEGER NOT NULL REFERENCES research_tasks(id) ON DELETE CASCADE,
			job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			PRIMARY KEY(task_id, job_id)
		)`,
		`CREATE INDEX IF NOT EXISTS research_available ON research_tasks(batch, finished, expires, id)`,
		`CREATE TABLE IF NOT EXISTS application_logs (
			job_id INTEGER PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
			company_summary TEXT NOT NULL DEFAULT '',
			job_summary TEXT NOT NULL DEFAULT '',
			fit_notes TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			sources TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS mcp_audit_log (
			id INTEGER PRIMARY KEY,
			at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			token_prefix TEXT NOT NULL DEFAULT '',
			tool TEXT NOT NULL,
			ok INTEGER NOT NULL DEFAULT 1,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			summary TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_audit_at ON mcp_audit_log(id DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}

	// Additive columns on existing tables (compatible with older SQLite files).
	addCols := []struct{ table, col, def string }{
		{"jobs", "industry", "TEXT"},
		{"jobs", "years_min", "INTEGER"},
		{"jobs", "degree_level", "TEXT"},
		{"jobs", "seniority_level", "TEXT"},
		{"jobs", "profiled_at", "TEXT"},
		{"applications", "feeling", "TEXT"},
		{"applications", "feeling_notes", "TEXT"},
		{"applications", "resume_variant", "TEXT"},
	}
	for _, c := range addCols {
		ok, err := hasColumn(ctx, db, c.table, c.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := db.ExecContext(ctx, "ALTER TABLE "+c.table+" ADD COLUMN "+c.col+" "+c.def); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasColumn(ctx context.Context, db *sql.DB, table, column string) (bool, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, nn, pk int
		var name, typ string
		var def any
		if err := rows.Scan(&cid, &name, &typ, &nn, &def, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

// IsDate says whether s is empty or a day of the calendar, as YYYY-MM-DD, in a
// year that makes sense.
func IsDate(s string) bool { return validDate(s) }

func validDate(s string) bool {
	if strings.TrimSpace(s) == "" {
		return true
	}
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	return err == nil && plausibleYear(t)
}

func validLocalTime(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02T15:04", time.DateOnly, time.RFC3339} {
		if t, err := time.Parse(layout, value); err == nil && plausibleYear(t) {
			return nil
		}
	}
	return InputError("Date-time must use YYYY-MM-DDTHH:MM or YYYY-MM-DD.")
}

func checkedUpdate(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
