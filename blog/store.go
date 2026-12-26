//go:build !js || !wasm

// Package blog stores and serves the blog: posts in SQLite, the single
// author's password and authenticator secret, sessions and uploaded images.
// It is server-only; the Wasm client talks to it through RPC.
package blog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the server stays CGO_ENABLED=0
)

// Store is the blog database. One file, WAL mode, safe for concurrent use.
type Store struct {
	db  *sql.DB
	dir string // the data directory: blog.db and images/
	now func() time.Time
}

// ErrNotFound is returned when a post, image or session does not exist.
var ErrNotFound = errors.New("blog: not found")

// Open opens (and migrates) dir/blog.db, creating dir and dir/images.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o750); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(dir, "blog.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &Store{db: db, dir: dir, now: func() time.Time { return time.Now().UTC() }}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("blog: migrate: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping reports whether the database answers, for the readiness probe.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// migrations run in order, once each; append only.
var migrations = []string{
	`CREATE TABLE posts (
		id           INTEGER PRIMARY KEY,
		slug         TEXT NOT NULL UNIQUE,
		title        TEXT NOT NULL,
		summary      TEXT NOT NULL DEFAULT '',
		body         TEXT NOT NULL DEFAULT '',
		cover        TEXT NOT NULL DEFAULT '',
		published_at INTEGER,            -- unix seconds; NULL while a draft
		created_at   INTEGER NOT NULL,
		updated_at   INTEGER NOT NULL
	);
	CREATE INDEX posts_published ON posts(published_at DESC) WHERE published_at IS NOT NULL;
	CREATE TABLE post_tags (
		post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
		tag     TEXT NOT NULL,
		PRIMARY KEY (post_id, tag)
	);
	CREATE INDEX post_tags_tag ON post_tags(tag);
	CREATE TABLE images (
		name       TEXT PRIMARY KEY,     -- content hash + .webp
		width      INTEGER NOT NULL,
		height     INTEGER NOT NULL,
		bytes      INTEGER NOT NULL,
		alt        TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	CREATE TABLE author (
		id             INTEGER PRIMARY KEY CHECK (id = 1),
		password_hash  TEXT NOT NULL,
		totp_secret    BLOB NOT NULL,
		totp_last_step INTEGER NOT NULL DEFAULT 0,
		created_at     INTEGER NOT NULL,
		updated_at     INTEGER NOT NULL
	);
	CREATE TABLE sessions (
		id_hash    BLOB PRIMARY KEY,     -- SHA-256 of the cookie value
		created_at INTEGER NOT NULL,
		seen_at    INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		agent      TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);`,
	`CREATE TABLE videos (
		name       TEXT PRIMARY KEY, -- content hash plus .mp4 or .webm
		bytes      INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);`,
	`CREATE TABLE sign_ins (at INTEGER NOT NULL, ok INTEGER NOT NULL, agent TEXT NOT NULL);`,
	`CREATE TABLE api_tokens (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		name         TEXT NOT NULL,
		prefix       TEXT NOT NULL,
		token_hash   BLOB NOT NULL UNIQUE,
		scopes       TEXT NOT NULL,
		created_at   INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL DEFAULT 0,
		expires_at   INTEGER NOT NULL DEFAULT 0
	);`,
	`CREATE TABLE IF NOT EXISTS trusted_devices (
		id           INTEGER PRIMARY KEY AUTOINCREMENT, -- never used twice: sessions name it
		token_hash   BLOB NOT NULL UNIQUE,              -- SHA-256 of the cookie value
		agent        TEXT NOT NULL,
		created_at   INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL,
		expires_at   INTEGER NOT NULL
	);`,
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (v INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(v), 0) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (v) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if err := s.ensureImageColumns(ctx); err != nil {
		return err
	}
	// The defaults are what every session had before there were two kinds, so
	// those that are open when the server is updated stay open.
	return s.ensureColumns(ctx, "sessions", map[string]string{
		"idle_seconds": `INTEGER NOT NULL DEFAULT 604800`,
		"device_id":    `INTEGER NOT NULL DEFAULT 0`,
	})
}

// ensureImageColumns idempotently adds metadata columns to the images table
// for databases created before image labeling and tagging existed.
func (s *Store) ensureImageColumns(ctx context.Context) error {
	return s.ensureColumns(ctx, "images", map[string]string{
		"label": `TEXT NOT NULL DEFAULT ''`,
		"tags":  `TEXT NOT NULL DEFAULT ''`,
	})
}

// ensureColumns adds the columns that a table made by an older version lacks.
// The names and types are ours, never a visitor's.
func (s *Store) ensureColumns(ctx context.Context, table string, want map[string]string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for name, decl := range want {
		if have[name] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN `+name+` `+decl); err != nil {
			return err
		}
	}
	return nil
}

// Post is one post as stored. Published is the zero time for a draft.
type Post struct {
	ID        int64
	Slug      string
	Title     string
	Summary   string
	Body      string // Markdown
	Cover     string // an image name from the images table, or ""
	Tags      []string
	Published time.Time
	Created   time.Time
	Updated   time.Time
}

// Draft reports whether the post is unpublished.
func (p Post) Draft() bool { return p.Published.IsZero() }

const postCols = `id, slug, title, summary, body, cover, published_at, created_at, updated_at`

func scanPost(row interface{ Scan(...any) error }) (Post, error) {
	var p Post
	var pub sql.NullInt64
	var created, updated int64
	if err := row.Scan(&p.ID, &p.Slug, &p.Title, &p.Summary, &p.Body, &p.Cover, &pub, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Post{}, ErrNotFound
		}
		return Post{}, err
	}
	if pub.Valid {
		p.Published = time.Unix(pub.Int64, 0).UTC()
	}
	p.Created = time.Unix(created, 0).UTC()
	p.Updated = time.Unix(updated, 0).UTC()
	return p, nil
}

func (s *Store) loadTags(ctx context.Context, posts []Post) error {
	if len(posts) == 0 {
		return nil
	}
	idx := make(map[int64]int, len(posts))
	args := make([]any, len(posts))
	for i, p := range posts {
		idx[p.ID] = i
		args[i] = p.ID
	}
	rows, err := s.db.QueryContext(ctx, `SELECT post_id, tag FROM post_tags WHERE post_id IN (?`+strings.Repeat(",?", len(posts)-1)+`) ORDER BY tag`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var tag string
		if err := rows.Scan(&id, &tag); err != nil {
			return err
		}
		posts[idx[id]].Tags = append(posts[idx[id]].Tags, tag)
	}
	return rows.Err()
}

// PostBySlug returns one post. Drafts are returned only when withDrafts.
func (s *Store) PostBySlug(ctx context.Context, slug string, withDrafts bool) (Post, error) {
	q := `SELECT ` + postCols + ` FROM posts WHERE slug = ?`
	if !withDrafts {
		q += ` AND published_at IS NOT NULL AND published_at <= ?`
	}
	args := []any{slug}
	if !withDrafts {
		args = append(args, s.now().Unix())
	}
	p, err := scanPost(s.db.QueryRowContext(ctx, q, args...))
	if err != nil {
		return Post{}, err
	}
	ps := []Post{p}
	err = s.loadTags(ctx, ps)
	return ps[0], err
}

// PostByID returns one post, draft or not (for the editor).
func (s *Store) PostByID(ctx context.Context, id int64) (Post, error) {
	p, err := scanPost(s.db.QueryRowContext(ctx, `SELECT `+postCols+` FROM posts WHERE id = ?`, id))
	if err != nil {
		return Post{}, err
	}
	ps := []Post{p}
	err = s.loadTags(ctx, ps)
	return ps[0], err
}

// ListQuery selects posts for a list page.
type ListQuery struct {
	Tag        string // only posts with this tag
	WithDrafts bool   // the editor's list: drafts first, then everything else
	Limit      int    // 0 means 50
	Offset     int
}

// Posts lists posts, newest first, and the total that match.
func (s *Store) Posts(ctx context.Context, q ListQuery) ([]Post, int, error) {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	where := []string{"1=1"}
	var args []any
	if !q.WithDrafts {
		where = append(where, "published_at IS NOT NULL AND published_at <= ?")
		args = append(args, s.now().Unix())
	}
	if q.Tag != "" {
		where = append(where, "id IN (SELECT post_id FROM post_tags WHERE tag = ?)")
		args = append(args, q.Tag)
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := `published_at DESC, id DESC`
	if q.WithDrafts {
		order = `published_at IS NOT NULL, COALESCE(published_at, updated_at) DESC, id DESC`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+postCols+` FROM posts WHERE `+w+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, s.loadTags(ctx, out)
}

// TagCount is a tag and how many published posts carry it.
type TagCount struct {
	Tag   string
	Count int
}

// Tags lists the tags on published posts, most used first.
func (s *Store) Tags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.tag, COUNT(*) FROM post_tags t JOIN posts p ON p.id = t.post_id
		WHERE p.published_at IS NOT NULL AND p.published_at <= ? GROUP BY t.tag ORDER BY COUNT(*) DESC, t.tag`, s.now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagCount
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SavePost inserts (ID 0) or updates a post and replaces its tags. It
// returns the saved post. Slugs and tags must already be normalized
// (see Slugify and NormalizeTags).
func (s *Store) SavePost(ctx context.Context, p Post) (Post, error) {
	if err := ValidatePost(p); err != nil {
		return Post{}, err
	}
	now := s.now().Unix()
	var pub any
	if !p.Published.IsZero() {
		pub = p.Published.Unix()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	if p.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO posts (slug, title, summary, body, cover, published_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, p.Slug, p.Title, p.Summary, p.Body, p.Cover, pub, now, now)
		if err != nil {
			return Post{}, slugTaken(err)
		}
		if p.ID, err = res.LastInsertId(); err != nil {
			return Post{}, err
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE posts SET slug = ?, title = ?, summary = ?, body = ?, cover = ?, published_at = ?, updated_at = ?
			WHERE id = ?`, p.Slug, p.Title, p.Summary, p.Body, p.Cover, pub, now, p.ID)
		if err != nil {
			return Post{}, slugTaken(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Post{}, ErrNotFound
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM post_tags WHERE post_id = ?`, p.ID); err != nil {
		return Post{}, err
	}
	for _, t := range p.Tags {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO post_tags (post_id, tag) VALUES (?, ?)`, p.ID, t); err != nil {
			return Post{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Post{}, err
	}
	return s.PostByID(ctx, p.ID)
}

// ErrSlugTaken is returned when another post already has the slug.
var ErrSlugTaken = errors.New("blog: another post already uses that address")

func slugTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: posts.slug") {
		return ErrSlugTaken
	}
	return err
}

// DeletePost removes a post and its tags.
func (s *Store) DeletePost(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// HasYouTubeID reports whether any post (published or draft, so editor
// previews work) references id in a YouTube URL.
func (s *Store) HasYouTubeID(ctx context.Context, id string) (bool, error) {
	if !ValidYouTubeID(id) {
		return false, nil
	}
	// instr is exact and case-sensitive (unlike LIKE, where '_' is a wildcard).
	rows, err := s.db.QueryContext(ctx, `SELECT body FROM posts WHERE instr(body, ?) > 0`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return false, err
		}
		if bodyHasYouTubeID(body, id) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// LastChange is the newest update among published posts, for feed and
// sitemap Last-Modified headers.
func (s *Store) LastChange(ctx context.Context) (time.Time, error) {
	var v sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(MAX(updated_at), MAX(published_at)) FROM posts
		WHERE published_at IS NOT NULL AND published_at <= ?`, s.now().Unix()).Scan(&v)
	if err != nil || !v.Valid {
		return time.Time{}, err
	}
	return time.Unix(v.Int64, 0).UTC(), nil
}

// Neighbours returns the published posts just newer and just older than p,
// or nil at either end.
func (s *Store) Neighbours(ctx context.Context, p Post) (newer, older *Post, err error) {
	if p.Draft() {
		return nil, nil, nil
	}
	now := s.now().Unix()
	one := func(q string, args ...any) (*Post, error) {
		n, err := scanPost(s.db.QueryRowContext(ctx, `SELECT `+postCols+` FROM posts WHERE published_at IS NOT NULL AND published_at <= ? AND `+q, append([]any{now}, args...)...))
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return &n, err
	}
	pub := p.Published.Unix()
	if newer, err = one(`(published_at > ? OR (published_at = ? AND id > ?)) ORDER BY published_at, id LIMIT 1`, pub, pub, p.ID); err != nil {
		return nil, nil, err
	}
	older, err = one(`(published_at < ? OR (published_at = ? AND id < ?)) ORDER BY published_at DESC, id DESC LIMIT 1`, pub, pub, p.ID)
	return newer, older, err
}
