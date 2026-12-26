//go:build !js || !wasm

package chat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the server stays CGO_ENABLED=0
)

// Store keeps conversations in dir/chat.db and attachments in dir/chat-files.
type Store struct {
	db     *sql.DB
	dir    string
	now    func() time.Time
	files  sync.Mutex // held while a file's bytes and row change together
	edits  editors
	book   sync.Mutex // held while an entry of the notebook changes
	bookAt int64      // when the newest entry was made
}

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("chat: not found")

// Open opens (and migrates) the chat database.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "chat-files"), 0o750); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "chat.db")+
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &Store{db: db, dir: dir, now: func() time.Time { return time.Now().UTC() }}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("chat: migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// newID is random and safe in addresses: 80 bits, lower case.
func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding).EncodeToString(b))
}

// migrations run in order, once each; append only. Messages form a tree
// through parent_id: editing or retrying adds a branch, and a conversation's
// leaf is the end of the branch on screen.
var migrations = []string{
	`CREATE TABLE conversations (
		id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', leaf TEXT NOT NULL DEFAULT '', effort TEXT NOT NULL DEFAULT '',
		pinned INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
	);
	CREATE INDEX conversations_recent ON conversations(updated_at DESC);
	CREATE TABLE messages (
		id TEXT PRIMARY KEY, conv_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
		parent_id TEXT NOT NULL DEFAULT '', role TEXT NOT NULL, status TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL
	);
	CREATE INDEX messages_conv ON messages(conv_id, created_at);
	CREATE VIRTUAL TABLE messages_fts USING fts5(text, msg_id UNINDEXED, conv_id UNINDEXED, tokenize = 'unicode61 remove_diacritics 2');
	CREATE TABLE files (
		id TEXT PRIMARY KEY, hash TEXT NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL,
		image INTEGER NOT NULL, text TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
	);`,
	`CREATE TABLE projects (id TEXT PRIMARY KEY, name TEXT NOT NULL, instructions TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
	CREATE TABLE skills (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', instructions TEXT NOT NULL DEFAULT '',
		starters TEXT NOT NULL DEFAULT '[]', off_tools TEXT NOT NULL DEFAULT '[]', effort TEXT NOT NULL DEFAULT '',
		hue INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
	);
	CREATE TABLE project_files (project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE, file_id TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE, PRIMARY KEY (project_id, file_id));
	CREATE TABLE skill_files (skill_id TEXT NOT NULL REFERENCES skills(id) ON DELETE CASCADE, file_id TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE, PRIMARY KEY (skill_id, file_id));
	ALTER TABLE files ADD COLUMN pages TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE conversations ADD COLUMN project_id TEXT REFERENCES projects(id) ON DELETE SET NULL;
	ALTER TABLE conversations ADD COLUMN skill_id TEXT REFERENCES skills(id) ON DELETE SET NULL;
	ALTER TABLE conversations ADD COLUMN style TEXT NOT NULL DEFAULT '';
	ALTER TABLE conversations ADD COLUMN off_tools TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE conversations ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE conversations ADD COLUMN temporary INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE conversations ADD COLUMN unread INTEGER NOT NULL DEFAULT 0;
	CREATE INDEX conversations_project ON conversations(project_id);
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE memories (id TEXT PRIMARY KEY, text TEXT NOT NULL, conv_id TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
	CREATE TABLE styles (id TEXT PRIMARY KEY, name TEXT NOT NULL, prompt TEXT NOT NULL, created_at INTEGER NOT NULL);
	CREATE TABLE prompts (id TEXT PRIMARY KEY, name TEXT NOT NULL, text TEXT NOT NULL, created_at INTEGER NOT NULL);
	CREATE TABLE artifacts (
		id TEXT PRIMARY KEY, conv_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
		slug TEXT NOT NULL, kind TEXT NOT NULL, title TEXT NOT NULL, lang TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE (conv_id, slug)
	);
	CREATE TABLE artifact_versions (
		artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE, n INTEGER NOT NULL,
		content TEXT NOT NULL, by TEXT NOT NULL DEFAULT 'model', created_at INTEGER NOT NULL, PRIMARY KEY (artifact_id, n)
	);
	CREATE TABLE shares (token TEXT PRIMARY KEY, kind TEXT NOT NULL, ref TEXT NOT NULL, title TEXT NOT NULL, snapshot TEXT NOT NULL, created_at INTEGER NOT NULL);
	CREATE TABLE schedules (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, prompt TEXT NOT NULL, every TEXT NOT NULL, minute_of_day INTEGER NOT NULL DEFAULT 0,
		weekday INTEGER NOT NULL DEFAULT 0, tz TEXT NOT NULL DEFAULT 'UTC', enabled INTEGER NOT NULL DEFAULT 1,
		conv_id TEXT NOT NULL DEFAULT '', next_at INTEGER NOT NULL, last_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
	);
	CREATE TABLE connectors (id TEXT PRIMARY KEY, name TEXT NOT NULL, url TEXT NOT NULL, auth TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
	CREATE TABLE push_subs (endpoint TEXT PRIMARY KEY, data TEXT NOT NULL, created_at INTEGER NOT NULL);
	CREATE TABLE usage (day TEXT PRIMARY KEY, runs INTEGER NOT NULL DEFAULT 0, prompt INTEGER NOT NULL DEFAULT 0, output INTEGER NOT NULL DEFAULT 0, ms INTEGER NOT NULL DEFAULT 0);`,
	// Artifacts become canvases: each gets a UUID for its address and says who
	// can open it, and one that is shared can outlive its chat.
	`CREATE TABLE canvases (
		id TEXT PRIMARY KEY, old_id TEXT UNIQUE, conv_id TEXT REFERENCES conversations(id) ON DELETE SET NULL,
		slug TEXT NOT NULL, kind TEXT NOT NULL, title TEXT NOT NULL, lang TEXT NOT NULL DEFAULT '',
		access TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE (conv_id, slug)
	);
	CREATE TABLE canvas_versions (
		canvas_id TEXT NOT NULL REFERENCES canvases(id) ON DELETE CASCADE, n INTEGER NOT NULL,
		content TEXT NOT NULL, by TEXT NOT NULL DEFAULT 'model', created_at INTEGER NOT NULL, PRIMARY KEY (canvas_id, n)
	);
	INSERT INTO canvases (id, old_id, conv_id, slug, kind, title, lang, created_at, updated_at)
		SELECT lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' ||
			substr('89ab', 1 + abs(random() % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))),
			id, conv_id, slug, kind, title, lang, created_at, updated_at FROM artifacts;
	INSERT INTO canvas_versions (canvas_id, n, content, by, created_at)
		SELECT c.id, v.n, v.content, v.by, v.created_at FROM artifact_versions v JOIN canvases c ON c.old_id = v.artifact_id;
	UPDATE shares SET ref = (SELECT id FROM canvases WHERE old_id = shares.ref) WHERE ref IN (SELECT old_id FROM canvases);
	DROP TABLE artifact_versions;
	DROP TABLE artifacts;
	ALTER TABLE conversations ADD COLUMN canvas TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE conversations ADD COLUMN named INTEGER NOT NULL DEFAULT 0;`, // the owner chose the title
	// Each version of a canvas knows the message that wrote it, and a canvas
	// keeps the pages it cites when the message that found them is deleted.
	`ALTER TABLE canvas_versions ADD COLUMN msg_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE canvases ADD COLUMN sources TEXT NOT NULL DEFAULT '';
	UPDATE canvas_versions SET msg_id = COALESCE((
		SELECT m.id FROM canvases c JOIN messages m ON m.conv_id = c.conv_id, json_each(m.body, '$.steps') st
		WHERE c.id = canvas_versions.canvas_id AND json_extract(st.value, '$.tool.doc') IN (c.id, c.old_id)
			AND json_extract(st.value, '$.tool.version') = canvas_versions.n AND json_extract(st.value, '$.tool.status') = 'done'
			AND (json_extract(st.value, '$.tool.name') = 'write_document' OR json_extract(st.value, '$.tool.label') LIKE 'Edited %')
		ORDER BY m.created_at LIMIT 1), '') WHERE by = 'model';
	CREATE INDEX canvas_versions_msg ON canvas_versions(msg_id);`,
	`CREATE TABLE queue (id TEXT PRIMARY KEY, conv_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, data TEXT NOT NULL, place INTEGER NOT NULL);
	CREATE INDEX queue_conv ON queue(conv_id, place);
	CREATE TABLE drafts (key TEXT PRIMARY KEY, data TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
	`ALTER TABLE conversations ADD COLUMN personal INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE conversations ADD COLUMN locked INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE canvases ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE projects ADD COLUMN about TEXT NOT NULL DEFAULT '';
	ALTER TABLE projects ADD COLUMN icon TEXT NOT NULL DEFAULT '';
	ALTER TABLE projects ADD COLUMN hue TEXT NOT NULL DEFAULT '';
	ALTER TABLE projects ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE projects ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE projects ADD COLUMN alone INTEGER NOT NULL DEFAULT 0;`, // alone: it keeps its own memories
	`CREATE TABLE canvas_comments (
		id TEXT PRIMARY KEY, canvas_id TEXT NOT NULL REFERENCES canvases(id) ON DELETE CASCADE, by TEXT NOT NULL,
		quote TEXT NOT NULL DEFAULT '', text TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
	);
	CREATE INDEX canvas_comments_of ON canvas_comments(canvas_id, created_at);`,
	// Several skills can be on in a chat (skill_id stays, unused: SQLite can't
	// drop a column that refers to a table). brief stands in for the start of a
	// long chat. The opts are JSON: what else a task or a connector is set to.
	`ALTER TABLE conversations ADD COLUMN skills TEXT NOT NULL DEFAULT '[]';
	UPDATE conversations SET skills = json_array(skill_id), skill_id = NULL WHERE skill_id IS NOT NULL;
	ALTER TABLE conversations ADD COLUMN brief TEXT NOT NULL DEFAULT '';
	ALTER TABLE skills ADD COLUMN off INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE memories ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
	CREATE TABLE memory_log (id INTEGER PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '', what TEXT NOT NULL, was TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', by TEXT NOT NULL, at INTEGER NOT NULL);
	ALTER TABLE schedules ADD COLUMN opts TEXT NOT NULL DEFAULT '{}';
	CREATE TABLE task_runs (id TEXT PRIMARY KEY, task_id TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE, conv_id TEXT NOT NULL DEFAULT '', msg_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL);
	CREATE INDEX task_runs_of ON task_runs(task_id, at);
	ALTER TABLE connectors ADD COLUMN opts TEXT NOT NULL DEFAULT '{}';`,
	// The owner's own order, from 1; 0 is wherever its age puts it, before
	// those. A chat has a place in its project and one among the pinned.
	`ALTER TABLE conversations ADD COLUMN place INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE conversations ADD COLUMN pin_place INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE projects ADD COLUMN place INTEGER NOT NULL DEFAULT 0;`,
	// Pages that connectors gave for what their tools did, and the tools that
	// the owner lets a canvas's page use.
	`CREATE TABLE view_pages (hash TEXT PRIMARY KEY, html TEXT NOT NULL);
	CREATE TABLE views (
		id TEXT PRIMARY KEY, conv_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, conn_id TEXT NOT NULL, tool TEXT NOT NULL, title TEXT NOT NULL, source TEXT NOT NULL,
		page TEXT NOT NULL, args TEXT NOT NULL, result TEXT NOT NULL, opts TEXT NOT NULL DEFAULT '{}', state TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
	);
	CREATE INDEX views_page ON views(page);
	CREATE INDEX views_conv ON views(conv_id);
	CREATE TRIGGER views_gone AFTER DELETE ON views WHEN NOT EXISTS (SELECT 1 FROM views WHERE page = old.page) BEGIN DELETE FROM view_pages WHERE hash = old.page; END;
	CREATE TABLE page_tools (canvas_id TEXT NOT NULL REFERENCES canvases(id) ON DELETE CASCADE, conn_id TEXT NOT NULL REFERENCES connectors(id) ON DELETE CASCADE, tool TEXT NOT NULL, PRIMARY KEY (canvas_id, conn_id, tool));`,
	// What the owner is learning.
	`CREATE TABLE studies (id TEXT PRIMARY KEY, title TEXT NOT NULL, conv_id TEXT NOT NULL DEFAULT '', cards TEXT NOT NULL, taken TEXT NOT NULL DEFAULT '[]', updated_at INTEGER NOT NULL);`,
	`ALTER TABLE files ADD COLUMN origin TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE skills ADD COLUMN conn_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE skills ADD COLUMN uri TEXT NOT NULL DEFAULT '';
	ALTER TABLE skills ADD COLUMN mark TEXT NOT NULL DEFAULT '';`,
	// Chats that a reply began, and the chat they report to.
	`CREATE TABLE side_chats (
		conv_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, parent_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, batch TEXT NOT NULL, title TEXT NOT NULL,
		status TEXT NOT NULL, msg_id TEXT NOT NULL DEFAULT '', later INTEGER NOT NULL DEFAULT 0, told INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (conv_id, batch)
	);
	CREATE INDEX side_chats_batch ON side_chats(batch);
	CREATE INDEX side_chats_parent ON side_chats(parent_id);`,
	// Other sites that can show a canvas, with spaces between.
	`ALTER TABLE canvases ADD COLUMN sites TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE canvas_edits (id TEXT PRIMARY KEY, canvas_id TEXT NOT NULL REFERENCES canvases(id) ON DELETE CASCADE, at INTEGER NOT NULL);`,
	// The owner's notebook. data is the entry; the rest is for finding it.
	`CREATE TABLE notebook (
		id TEXT PRIMARY KEY, kind TEXT NOT NULL, day TEXT NOT NULL DEFAULT '', done INTEGER NOT NULL DEFAULT 0, words TEXT NOT NULL DEFAULT '', data TEXT NOT NULL,
		rings_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, gone_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX notebook_kind ON notebook(kind, day);
	CREATE INDEX notebook_rings ON notebook(rings_at) WHERE rings_at > 0;`,
	// The pages in canvases that the owner lets use the notebook.
	`CREATE TABLE page_book (canvas_id TEXT PRIMARY KEY REFERENCES canvases(id) ON DELETE CASCADE);`,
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
		if err := s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO schema_version (v) VALUES (?)`, i+1)
			return err
		}); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type scanner interface{ Scan(...any) error }

func list[T any](ctx context.Context, s *Store, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func one[T any](v T, err error) (T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) exec(ctx context.Context, q string, args ...any) error {
	_, err := s.db.ExecContext(ctx, q, args...)
	return err
}

// Setting reads one setting; a missing one is "".
func (s *Store) Setting(ctx context.Context, key string) string {
	var v string
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.exec(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
}

// Conv is one conversation.
type Conv struct {
	ID, Title, Leaf, Effort             string
	Pinned, Archived, Temporary, Unread bool
	ProjectID, Style                    string
	Skills                              []string // those that are on, by ID
	OffTools                            []string
	Updated                             time.Time
	Personal                            bool // a temporary chat that may use what is known about the owner
	Locked                              bool // opens only after the password

	skillOff []string // tools its skill turns off
	alone    bool     // a stranger's words are in it: nothing private, no connectors
}

const convCols = `id, title, leaf, effort, pinned, archived, temporary, unread, COALESCE(project_id, ''), skills, style, off_tools, updated_at, personal, locked`

func scanConv(r scanner) (Conv, error) {
	var c Conv
	var at int64
	var skills, off string
	err := r.Scan(&c.ID, &c.Title, &c.Leaf, &c.Effort, &c.Pinned, &c.Archived, &c.Temporary, &c.Unread, &c.ProjectID, &skills, &c.Style, &off, &at, &c.Personal, &c.Locked)
	_ = json.Unmarshal([]byte(skills), &c.Skills)
	_ = json.Unmarshal([]byte(off), &c.OffTools)
	c.Updated = time.UnixMilli(at).UTC()
	return c, err
}

// SaveConv inserts a conversation or updates everything about it.
func (s *Store) SaveConv(ctx context.Context, c Conv) (Conv, error) {
	if c.ID == "" {
		c.ID = newID()
	}
	if c.Updated.IsZero() {
		c.Updated = s.now()
	}
	if c.OffTools == nil {
		c.OffTools = []string{}
	}
	if c.Skills == nil {
		c.Skills = []string{}
	}
	return c, s.exec(ctx, `INSERT INTO conversations (id, title, leaf, effort, pinned, archived, temporary, unread, project_id, skills, style, off_tools, updated_at, created_at, personal, locked)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title, leaf=excluded.leaf, effort=excluded.effort, pinned=excluded.pinned,
		archived=excluded.archived, unread=excluded.unread, project_id=excluded.project_id, skills=excluded.skills, style=excluded.style, off_tools=excluded.off_tools, updated_at=excluded.updated_at`,
		c.ID, c.Title, c.Leaf, c.Effort, c.Pinned, c.Archived, c.Temporary, c.Unread, null(c.ProjectID), toJSON(c.Skills), c.Style, toJSON(c.OffTools), c.Updated.UnixMilli(), c.Updated.UnixMilli(), c.Personal, c.Locked)
}

func (s *Store) Conv(ctx context.Context, id string) (Conv, error) {
	return one(scanConv(s.db.QueryRowContext(ctx, `SELECT `+convCols+` FROM conversations WHERE id = ?`, id)))
}

// Filter says which conversations to list: a project's, the archived ones,
// those that match Query by title or by what was said, or everything that
// isn't archived.
type Filter struct {
	Query    string
	Project  string
	Archived bool
	Locked   bool // the locked ones, which are otherwise left out
	Loose    bool // only those outside a project, and the pinned ones
	Placed   bool // in the order the owner gave them in their project
}

// Convs is a page of up to limit conversations, pinned first and then newest
// first, starting after the conversation with the id after. more says there
// is another page.
func (s *Store) Convs(ctx context.Context, f Filter, after string, limit int) (cs []Conv, more bool, err error) {
	where, args := `temporary = 0 AND locked = ?`, []any{f.Locked}
	// Every word must match; the last one matches as a prefix.
	words := searchWords(f.Query)
	if len(words) > 0 {
		where += ` AND (title LIKE ? ESCAPE '\' OR id IN (SELECT conv_id FROM messages_fts WHERE messages_fts MATCH ?))`
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(f.Query))+"%", matchAll(words))
		if f.Archived { // a search in the archive stays there
			where += ` AND archived = 1`
		}
	} else if !f.Locked {
		where += ` AND archived = ?`
		args = append(args, f.Archived)
	}
	if f.Project != "" {
		where += ` AND project_id = ?`
		args = append(args, f.Project)
	}
	if f.Loose {
		where += ` AND (project_id IS NULL OR pinned = 1)`
	}
	order := `pinned, -pin_place * pinned, updated_at, id`
	if f.Placed {
		order = `-place, updated_at, id`
	}
	if after != "" {
		where += ` AND (` + order + `) < (SELECT ` + order + ` FROM conversations WHERE id = ?)`
		args = append(args, after)
	}
	cs, err = list(ctx, s, scanConv, `SELECT `+convCols+` FROM conversations WHERE `+where+` ORDER BY `+strings.ReplaceAll(order, ",", " DESC,")+` DESC LIMIT ?`, append(args, limit+1)...)
	if len(cs) > limit {
		cs, more = cs[:limit], true
	}
	return cs, more, err
}

// set updates one column of a conversation; col is never user input.
func (s *Store) set(ctx context.Context, id, col string, v any) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET `+col+` = ? WHERE id = ?`, v, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Rename(ctx context.Context, id, title string) error {
	return s.set(ctx, id, "title", title)
}

// NameByOwner is Rename with a title the owner typed, which Glimmer then
// leaves alone unless asked.
func (s *Store) NameByOwner(ctx context.Context, id, title string) error {
	return s.exec(ctx, `UPDATE conversations SET title = ?, named = 1 WHERE id = ?`, title, id)
}

func (s *Store) NamedByOwner(ctx context.Context, id string) bool {
	var on bool
	_ = s.db.QueryRowContext(ctx, `SELECT named FROM conversations WHERE id = ?`, id).Scan(&on)
	return on
}
func (s *Store) Pin(ctx context.Context, id string, on bool) error {
	if err := s.set(ctx, id, "pinned", on); err != nil {
		return err
	}
	return s.set(ctx, id, "pin_place", 0)
}
func (s *Store) Archive(ctx context.Context, id string, on bool) error {
	return s.set(ctx, id, "archived", on)
}
func (s *Store) MarkRead(ctx context.Context, id string) error {
	return s.set(ctx, id, "unread", false)
}
func (s *Store) Move(ctx context.Context, id, project string) error {
	if err := s.set(ctx, id, "project_id", null(project)); err != nil {
		return err
	}
	return s.set(ctx, id, "place", 0)
}

// Lock hides a conversation until the owner gives the password, or stops
// hiding it.
func (s *Store) Lock(ctx context.Context, id string, on bool) error {
	// What it began works on the same things.
	l, err := s.sidesBy(ctx, `parent_id = ?`, id)
	if err != nil {
		return err
	}
	for _, v := range append(l, Side{Conv: id}) {
		if on { // a copy anyone can read would defeat it
			if err := s.StopSharing(ctx, v.Conv); err != nil {
				return err
			}
		}
		if err := s.set(ctx, v.Conv, "locked", on); err != nil && (v.Conv == id || !errors.Is(err, ErrNotFound)) {
			return err
		}
	}
	return nil
}

func (s *Store) Locked(ctx context.Context, id string) bool {
	var on bool
	_ = s.db.QueryRowContext(ctx, `SELECT locked FROM conversations WHERE id = ?`, id).Scan(&on)
	return on
}

// LockedCount is how many conversations are locked.
func (s *Store) LockedCount(ctx context.Context) (n int) {
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE locked = 1`).Scan(&n)
	return n
}

// ActiveConvCount returns the number of non-temporary, unlocked, unarchived conversations.
func (s *Store) ActiveConvCount(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE temporary = 0 AND locked = 0 AND archived = 0`).Scan(&n)
	return n, err
}

// Keep makes a temporary chat an ordinary one.
func (s *Store) Keep(ctx context.Context, id string) error { return s.set(ctx, id, "temporary", false) }

func (s *Store) SetLeaf(ctx context.Context, id, leaf string) error {
	return s.set(ctx, id, "leaf", leaf)
}

// Tidy removes temporary chats a day after they were last used, and files
// nothing has used for two days (an attachment waits in the message box
// before it is sent). The server runs it every hour.
func (s *Store) Tidy(ctx context.Context) error {
	id := func(r scanner) (v string, err error) { return v, r.Scan(&v) }
	old, err := list(ctx, s, id, `SELECT id FROM conversations WHERE temporary = 1 AND updated_at < ?`, s.now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return err
	}
	for _, c := range old {
		if err := s.Delete(ctx, c, DropPrivate); err != nil {
			return err
		}
	}
	if err := s.exec(ctx, `DELETE FROM canvas_edits WHERE at < ?`, s.now().AddDate(0, -6, 0).UnixMilli()); err != nil {
		return err
	}
	if err := s.exec(ctx, `DELETE FROM notebook WHERE gone_at > 0 AND gone_at < ?`, s.now().Add(-goneFor).UnixMilli()); err != nil {
		return err
	}
	files, err := list(ctx, s, id, `SELECT id FROM files WHERE created_at < ? AND `+unused, s.now().Add(-48*time.Hour).UnixMilli())
	if err != nil {
		return err
	}
	return s.dropFiles(ctx, files)
}

// unused is true for a file no message, document, project or skill mentions.
const unused = `NOT EXISTS (SELECT 1 FROM project_files WHERE file_id = files.id)
	AND NOT EXISTS (SELECT 1 FROM skill_files WHERE file_id = files.id)
	AND NOT EXISTS (SELECT 1 FROM messages WHERE instr(body, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM canvas_versions WHERE instr(content, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM drafts WHERE instr(data, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM queue WHERE instr(data, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM shares WHERE instr(snapshot, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM settings WHERE key IN ('house', 'library') AND instr(value, files.id) > 0)
	AND NOT EXISTS (SELECT 1 FROM files p WHERE instr(p.pages, files.id) > 0 AND p.id != files.id)`

// dropFiles deletes those of the files that are unused, and their bytes when
// no other file has the same ones.
func (s *Store) dropFiles(ctx context.Context, ids []string) error {
	s.files.Lock() // AddFile writes the bytes before the row
	defer s.files.Unlock()
	for _, id := range ids {
		f, err := s.File(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		if err := s.exec(ctx, `DELETE FROM files WHERE id = ? AND `+unused, id); err != nil {
			return err
		}
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE hash = ?`, f.Hash).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if err := os.Remove(s.Blob(f)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// Delete removes a conversation with everything that came from it: messages,
// public links, and files nothing else uses. Its canvases, with their
// databases, go or stay as fate says; those that stay keep their address.
func (s *Store) Delete(ctx context.Context, id string, fate Fate) error {
	if s.Locked(ctx, id) { // what it alone held goes with it
		if err := s.forgetCards(ctx, id); err != nil {
			return err
		}
	}
	drop := map[Fate]string{KeepCanvases: "0", DropPrivate: "access = ''", DropCanvases: "1"}[fate]
	msgs, err := s.Messages(ctx, id)
	if err != nil {
		return err
	}
	if err := s.keepSources(ctx, id, msgs); err != nil {
		return err
	}
	col := func(r scanner) (v string, err error) { return v, r.Scan(&v) }
	files, err := list(ctx, s, col, `SELECT id FROM files WHERE EXISTS (SELECT 1 FROM messages WHERE conv_id = ? AND instr(body, files.id) > 0)`, id)
	if err != nil {
		return err
	}
	pages, err := list(ctx, s, col, `SELECT id FROM canvases WHERE conv_id = ? AND `+drop, id)
	if err != nil {
		return err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM messages_fts WHERE conv_id = ?1`,
			`DELETE FROM drafts WHERE key = ?1`,
			`DELETE FROM shares WHERE ref = ?1 OR ref IN (SELECT id FROM canvases WHERE conv_id = ?1 AND ` + drop + `)`,
			`DELETE FROM canvases WHERE conv_id = ?1 AND ` + drop,
			`UPDATE canvas_versions SET msg_id = '' WHERE canvas_id IN (SELECT id FROM canvases WHERE conv_id = ?1)`,
			`DELETE FROM conversations WHERE id = ?1`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return errors.Join(s.dropCanvasData(pages...), s.dropFiles(ctx, files))
}

// Message is one node of a conversation's tree.
type Message struct {
	ID, ConvID, Parent string
	Role               string // user or assistant
	Status             string // done, running, stopped or failed
	Body
	Created time.Time
}

// Body is what a message says. The owner's message has Text; a reply has
// Steps, in the order they happened.
type Body struct {
	Text  string   `json:"text,omitempty"`
	Quote string   `json:"quote,omitempty"`
	Sent  string   `json:"sent,omitempty"` // the part of Text that the owner didn't write
	Note  string   `json:"note,omitempty"` // whose words these are, if not the owner's
	Own   bool     `json:"own,omitempty"`  // but nothing from outside led to them
	Files []string `json:"files,omitempty"`
	Way
	Steps  []Step   `json:"steps,omitempty"`
	Error  string   `json:"error,omitempty"`
	Cut    bool     `json:"cut,omitempty"`   // stopped at the length limit
	Spent  bool     `json:"spent,omitempty"` // ran out of steps before it was finished
	Effort string   `json:"effort,omitempty"`
	Hint   string   `json:"hint,omitempty"`   // one of Hints: how this version was asked for
	Rating int      `json:"rating,omitempty"` // 1 good, -1 bad
	Next   []string `json:"next,omitempty"`   // what the owner might say next
	Prompt int      `json:"prompt,omitempty"` // tokens read
	Tokens int      `json:"tokens,omitempty"` // tokens written
	MS     int64    `json:"ms,omitempty"`
	Used   *Used    `json:"used,omitempty"` // what the reply had to go on

	// Replies saved before tools existed.
	Think   string `json:"think,omitempty"`
	ThinkMS int64  `json:"thinkMs,omitempty"`
}

// Used says what a reply was given besides the conversation.
type Used struct {
	About    bool       `json:"about,omitempty"`    // what the owner wrote about themselves
	Memories int        `json:"memories,omitempty"` // how many
	Facts    []UsedFact `json:"facts,omitempty"`    // those that seem to have mattered
	Digest   bool       `json:"digest,omitempty"`
	Brief    bool       `json:"brief,omitempty"` // a summary of the chat's beginning
	Full     int        `json:"full,omitempty"`  // of what can be read at once, in percent
	Style    string     `json:"style,omitempty"`
	Project  string     `json:"project,omitempty"`
	Skills   []string   `json:"skills,omitempty"`
	Files    []string   `json:"files,omitempty"` // the project's and skills'
}

// UsedFact is a memory as it was at the time.
type UsedFact struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Step is a stretch of thinking, a stretch of text, a tool call, a note from
// the page itself, or something the owner added meanwhile.
type Step struct {
	Kind  string   `json:"kind"` // think, text, tool, note or said
	Text  string   `json:"text,omitempty"`
	MS    int64    `json:"ms,omitempty"`
	Tool  *Call    `json:"tool,omitempty"`
	Files []string `json:"files,omitempty"` // that came with what was said
}

// Call is a tool call and what came back.
type Call struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Args    string   `json:"args"`
	Status  string   `json:"status"`            // running, asking, done or failed
	Data    string   `json:"data,omitempty"`    // a card, as JSON (see the cards package)
	Result  string   `json:"result,omitempty"`  // what the model read
	Label   string   `json:"label,omitempty"`   // what the page says it did
	Sources []Source `json:"sources,omitempty"` // pages a reply can cite as [n]
	Files   []string `json:"files,omitempty"`
	Charts  []string `json:"charts,omitempty"` // chart fences, drawn by the page
	Doc     string   `json:"doc,omitempty"`    // the document it wrote
	Version int      `json:"version,omitempty"`
	Inline  bool     `json:"inline,omitempty"` // it shows in the reply
	View    string   `json:"view,omitempty"`   // the connector's page about it
}

// Plain is a message's text, for search, export, titles and copying.
func (b Body) Plain() string {
	var out []string
	for _, st := range b.Steps {
		if st.Kind == "text" && strings.TrimSpace(st.Text) != "" {
			out = append(out, strings.TrimSpace(st.Text))
		}
	}
	if len(out) == 0 {
		return b.Text
	}
	return strings.Join(out, "\n\n")
}

// AllSteps includes a reply saved before steps existed.
func (b Body) AllSteps() []Step {
	if len(b.Steps) > 0 {
		return b.Steps
	}
	var out []Step
	if b.Think != "" {
		out = append(out, Step{Kind: "think", Text: b.Think, MS: b.ThinkMS})
	}
	if b.Text != "" {
		out = append(out, Step{Kind: "text", Text: b.Text})
	}
	return out
}

const msgCols = `id, conv_id, parent_id, role, status, body, created_at`

func scanMsg(r scanner) (Message, error) {
	var m Message
	var body string
	var at int64
	err := r.Scan(&m.ID, &m.ConvID, &m.Parent, &m.Role, &m.Status, &body, &at)
	_ = json.Unmarshal([]byte(body), &m.Body)
	m.Created = time.UnixMilli(at).UTC()
	return m, err
}

// Save inserts or updates a message; a finished one is indexed for search.
func (s *Store) Save(ctx context.Context, m Message) error {
	if m.Created.IsZero() {
		m.Created = s.now()
	}
	body, err := json.Marshal(m.Body)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (`+msgCols+`) VALUES (?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET status = excluded.status, body = excluded.body`,
			m.ID, m.ConvID, m.Parent, m.Role, m.Status, string(body), m.Created.UnixMilli()); err != nil {
			return err
		}
		if m.Status == "running" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE msg_id = ?`, m.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO messages_fts (text, msg_id, conv_id) VALUES (?,?,?)`, m.Plain(), m.ID, m.ConvID)
		return err
	})
}

func (s *Store) Message(ctx context.Context, id string) (Message, error) {
	return one(scanMsg(s.db.QueryRowContext(ctx, `SELECT `+msgCols+` FROM messages WHERE id = ?`, id)))
}

// Messages is a conversation's whole tree, oldest first.
func (s *Store) Messages(ctx context.Context, conv string) ([]Message, error) {
	return list(ctx, s, scanMsg, `SELECT `+msgCols+` FROM messages WHERE conv_id = ? ORDER BY created_at, rowid`, conv)
}

// failRunning marks replies that a restart cut off.
func (s *Store) failRunning(ctx context.Context) error {
	ms, err := list(ctx, s, scanMsg, `SELECT `+msgCols+` FROM messages WHERE status = 'running'`)
	for _, m := range ms {
		m.Status, m.Error = "failed", "The server restarted while this reply was being written."
		m.Steps = settle(m.Steps)
		if err := s.Save(ctx, m); err != nil {
			return err
		}
	}
	return errors.Join(err, s.exec(ctx, `UPDATE task_runs SET status = 'failed', note = 'The server restarted.' WHERE status = 'running'`))
}

// settle marks the calls that were cut off in the middle as failed.
func settle(steps []Step) []Step {
	steps = slices.Clone(steps)
	for i, s := range steps {
		if s.Tool != nil && slices.Contains([]string{"writing", "running", "asking"}, s.Tool.Status) {
			t := *s.Tool
			if t.Status == "asking" {
				t.Data = ""
			}
			t.Status, t.Label = "failed", label(t.Name, partialAny(t.Args))
			steps[i].Tool = &t
		}
	}
	return steps
}

// Path walks from a leaf to the root and returns it root first.
func Path(all []Message, leaf string) []Message {
	by := make(map[string]Message, len(all))
	for _, m := range all {
		by[m.ID] = m
	}
	var out []Message
	for id := leaf; id != "" && len(out) <= len(all); {
		m, ok := by[id]
		if !ok {
			break
		}
		out = append(out, m)
		id = m.Parent
	}
	slices.Reverse(out)
	return out
}

// Deepest follows the newest child from a message down to a leaf.
func Deepest(all []Message, from string) string {
	for {
		next := ""
		for _, m := range all {
			if m.Parent == from {
				next = m.ID
			}
		}
		if next == "" {
			return from
		}
		from = next
	}
}

// Siblings are the versions of one turn, oldest first.
func Siblings(all []Message, m Message) []string {
	var out []string
	for i := range all {
		if o := &all[i]; o.Parent == m.Parent && o.Role == m.Role {
			out = append(out, o.ID)
		}
	}
	return out
}

// File is an attachment, or something a tool made: a picture the model
// sees, or a document whose Text it reads. Pages are pictures of the pages
// of a scanned document.
type File struct {
	ID, Hash, Name, Mime, Text string
	Size                       int64
	Image                      bool
	Pages                      []string
	Origin                     string // the address it was read from, if any
}

const fileCols = `id, hash, name, mime, size, image, text, pages, origin`

func scanFile(r scanner) (File, error) {
	var f File
	var pages string
	err := r.Scan(&f.ID, &f.Hash, &f.Name, &f.Mime, &f.Size, &f.Image, &f.Text, &pages, &f.Origin)
	_ = json.Unmarshal([]byte(pages), &f.Pages)
	return f, err
}

// AddFile stores a file's bytes under their hash, and its row.
func (s *Store) AddFile(ctx context.Context, f File, data []byte) (File, error) {
	sum := sha256.Sum256(data)
	f.ID, f.Hash, f.Size = newID(), hex.EncodeToString(sum[:]), int64(len(data))
	if f.Pages == nil {
		f.Pages = []string{}
	}
	s.files.Lock()
	defer s.files.Unlock()
	if err := os.WriteFile(s.Blob(f), data, 0o600); err != nil {
		return f, err
	}
	return f, s.exec(ctx, `INSERT INTO files (`+fileCols+`, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.Hash, f.Name, f.Mime, f.Size, f.Image, f.Text, toJSON(f.Pages), f.Origin, s.now().UnixMilli())
}

func (s *Store) File(ctx context.Context, id string) (File, error) {
	return one(scanFile(s.db.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE id = ?`, id)))
}

// Files returns the files with these ids, in order, skipping missing ones.
func (s *Store) Files(ctx context.Context, ids []string) []File {
	out := make([]File, 0, len(ids))
	for _, id := range ids {
		if f, err := s.File(ctx, id); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// Blob is where a file's bytes are.
func (s *Store) Blob(f File) string { return filepath.Join(s.dir, "chat-files", f.Hash) }

// AddUsage counts a reply into today's totals.
func (s *Store) AddUsage(ctx context.Context, prompt, output int, ms int64) error {
	return s.exec(ctx, `INSERT INTO usage (day, runs, prompt, output, ms) VALUES (?, 1, ?, ?, ?) ON CONFLICT(day) DO UPDATE SET
		runs = runs + 1, prompt = prompt + excluded.prompt, output = output + excluded.output, ms = ms + excluded.ms`, s.now().Format("2006-01-02"), prompt, output, ms)
}

// Day is one day's use.
type Day struct {
	Day                  string
	Runs, Prompt, Output int
	MS                   int64
}

// Days returns the last 30 days that had any use, oldest first.
func (s *Store) Days(ctx context.Context) ([]Day, error) {
	return list(ctx, s, func(r scanner) (Day, error) {
		var d Day
		return d, r.Scan(&d.Day, &d.Runs, &d.Prompt, &d.Output, &d.MS)
	}, `SELECT day, runs, prompt, output, ms FROM usage WHERE day >= ? ORDER BY day`, s.now().AddDate(0, 0, -29).Format("2006-01-02"))
}
