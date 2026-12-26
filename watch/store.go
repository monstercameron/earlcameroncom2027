//go:build !js || !wasm

package watch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	defaultQuotaGB     = 4.0
	defaultMaxUploadGB = 8.0
	defaultEmptyHours  = 24
	defaultIdleHours   = 72
	maxRoomMembers     = 50
	maxRoomMessages    = 150
	playLeadMS         = 550
)

// RoomError represents a user-facing HTTP error from the Screening Room domain.
type RoomError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
	// RetryAfter is how many seconds to wait before trying again, if that helps.
	RetryAfter int `json:"retryAfter,omitempty"`
}

func (e *RoomError) Error() string { return e.Message }

func newRoomError(status int, code, msg string) *RoomError {
	return &RoomError{Status: status, Code: code, Message: msg}
}

// EnrichFunc fetches rich movie/show details given a media title (wired to Glimmer in production).
type EnrichFunc func(ctx context.Context, title string) (MediaMeta, error)

// Option configures a watch.Store.
type Option func(*Store)

// WithMediaDir overrides the media storage directory.
func WithMediaDir(dir string) Option { return func(s *Store) { s.mediaDir = dir } }

// WithDBPath overrides the SQLite database file path.
func WithDBPath(p string) Option { return func(s *Store) { s.dbPath = p } }

// WithAccelPrefix sets the Nginx X-Accel-Redirect internal location prefix (e.g. "/_watch_media").
func WithAccelPrefix(prefix string) Option { return func(s *Store) { s.accelPrefix = prefix } }

// WithLogger attaches a structured logger.
func WithLogger(l *slog.Logger) Option { return func(s *Store) { s.log = l } }

// WithYouTubePoster sets what serves a YouTube video's still, so that the
// library's cards don't send anyone's browser to YouTube.
func WithYouTubePoster(fn func(youTubeID string, w http.ResponseWriter, r *http.Request)) Option {
	return func(s *Store) { s.youTubePoster = fn }
}

// WithEnricher attaches an optional AI movie-details enricher (e.g., Glimmer).
func WithEnricher(fn EnrichFunc) Option { return func(s *Store) { s.enricher = fn } }

// Store manages Screening Room SQLite state, media library, and live SSE Hub.
type Store struct {
	db          *sql.DB
	hub         *Hub
	dbPath      string
	mediaDir    string
	accelPrefix string
	log         *slog.Logger
	enricher    EnrichFunc

	// youTubePoster serves the still of a YouTube video; nil without one.
	youTubePoster func(youTubeID string, w http.ResponseWriter, r *http.Request)

	writeMu sync.Mutex // serializes SQLite write transactions cleanly under WAL

	scanMu         sync.Mutex
	extractMu      sync.Mutex
	extracted      map[string]bool
	captionCacheMu sync.RWMutex
	captionCache   map[string]string

	// What uploads hold of the library's space, and which files they write to.
	quotaMu       sync.Mutex
	inFlightBytes int64
	activeParts   map[string]bool
	quotaForTest  int64

	pins     *pinGuard
	addrSalt string
}

// Open initializes the Screening Room SQLite database, migrates schema, and recovers
// playing room positions preserved across server restarts.
func Open(dataDir string, opts ...Option) (*Store, error) {
	s := &Store{
		hub:          NewHub(),
		dbPath:       strings.TrimSpace(os.Getenv("WATCH_DB_PATH")),
		mediaDir:     strings.TrimSpace(os.Getenv("WATCH_MEDIA_DIR")),
		accelPrefix:  strings.TrimSpace(os.Getenv("WATCH_ACCEL_PREFIX")),
		log:          slog.Default(),
		extracted:    make(map[string]bool),
		captionCache: make(map[string]string),
		activeParts:  make(map[string]bool),
		pins:         newPinGuard(),
	}
	if s.accelPrefix == "" {
		s.accelPrefix = strings.TrimSpace(os.Getenv("MEDIA_ACCEL_PREFIX"))
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.dbPath == "" {
		s.dbPath = filepath.Join(dataDir, "watch", "watch.sqlite")
	}
	if s.mediaDir == "" {
		s.mediaDir = filepath.Join(dataDir, "watch", "media")
	}
	if err := os.MkdirAll(filepath.Dir(s.dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("watch db dir: %w", err)
	}
	if err := os.MkdirAll(s.mediaDir, 0o755); err != nil {
		return nil, fmt.Errorf("watch media dir: %w", err)
	}

	dsn := "file:" + filepath.ToSlash(s.dbPath) + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(2500)&_pragma=temp_store(MEMORY)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("watch open sqlite: %w", err)
	}
	// SQLite works best with a modest connection pool when serialized cleanly.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	s.db = db

	if err := s.initSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.loadAddrSalt(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("watch salt: %w", err)
	}
	if err := s.recoverPlayingRooms(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite database.
func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// Ping verifies database responsiveness for readiness probes.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Hub returns the live real-time SSE hub.
func (s *Store) Hub() *Hub { return s.hub }

// MediaDir returns the configured media root directory.
func (s *Store) MediaDir() string { return s.mediaDir }

// HasEnricher reports whether AI movie details lookup (Glimmer) is configured.
func (s *Store) HasEnricher() bool { return s.enricher != nil }

// SetEnricher dynamically attaches or updates the AI movie details enricher.
func (s *Store) SetEnricher(fn EnrichFunc) { s.enricher = fn }

func (s *Store) initSchema(ctx context.Context) error {
	stmts := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA synchronous = NORMAL`,
		`PRAGMA foreign_keys = ON`,
		`PRAGMA busy_timeout = 2500`,
		`CREATE TABLE IF NOT EXISTS rooms (
			id TEXT PRIMARY KEY,
			host_id TEXT NOT NULL,
			playing INTEGER NOT NULL DEFAULT 0,
			position REAL NOT NULL DEFAULT 0,
			anchor_at INTEGER NOT NULL,
			revision INTEGER NOT NULL DEFAULT 0,
			media_id TEXT,
			owner_session_hash TEXT,
			last_active_at INTEGER NOT NULL DEFAULT 0,
			pin_hash TEXT NOT NULL DEFAULT '',
			require_approval INTEGER NOT NULL DEFAULT 0,
			control_mode TEXT NOT NULL DEFAULT 'default'
		)`,
		`CREATE INDEX IF NOT EXISTS rooms_owner ON rooms(owner_session_hash)`,
		`CREATE TABLE IF NOT EXISTS members (
			id TEXT PRIMARY KEY,
			room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
			session_hash TEXT NOT NULL,
			name TEXT NOT NULL,
			approved INTEGER NOT NULL DEFAULT 1,
			joined_at INTEGER NOT NULL DEFAULT 0,
			addr_hash TEXT NOT NULL DEFAULT '',
			UNIQUE(room_id, session_hash)
		)`,
		`CREATE TABLE IF NOT EXISTS room_bans (
			id TEXT PRIMARY KEY,
			room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
			session_hash TEXT NOT NULL,
			name TEXT NOT NULL,
			name_key TEXT NOT NULL,
			addr_hash TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			until_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS room_bans_room ON room_bans(room_id)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
			author_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
			text TEXT NOT NULL,
			sent_at INTEGER NOT NULL,
			reply_to_id INTEGER NOT NULL DEFAULT 0,
			video_timestamp REAL,
			spoiler INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS messages_room ON messages(room_id, id)`,
		`CREATE TABLE IF NOT EXISTS media (
			id TEXT PRIMARY KEY,
			rel_path TEXT NOT NULL UNIQUE,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			duration REAL NOT NULL,
			width INTEGER NOT NULL,
			height INTEGER NOT NULL,
			container TEXT NOT NULL,
			vcodec TEXT NOT NULL,
			acodec TEXT NOT NULL,
			size INTEGER NOT NULL,
			bitrate INTEGER NOT NULL,
			compat TEXT NOT NULL,
			note TEXT NOT NULL,
			faststart INTEGER NOT NULL,
			sig TEXT NOT NULL,
			captions TEXT NOT NULL,
			poster TEXT,
			added_at INTEGER NOT NULL DEFAULT 0,
			last_watched_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS media_meta (
			media_id TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			fetched_at INTEGER NOT NULL,
			model TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS room_progress (
			room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
			media_id TEXT NOT NULL,
			position REAL NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (room_id, media_id)
		)`,
		`CREATE INDEX IF NOT EXISTS room_progress_media ON room_progress(media_id)`,
		`CREATE TABLE IF NOT EXISTS youtube_videos (
			id TEXT PRIMARY KEY,
			youtube_id TEXT NOT NULL UNIQUE,
			title TEXT NOT NULL,
			duration REAL NOT NULL DEFAULT 0,
			added_at INTEGER NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("watch schema: %w", err)
		}
	}
	// Additive column migrations for compatibility with imported v0.2.6 SQLite DBs.
	migrations := []struct {
		table, col, ddl string
	}{
		{"rooms", "media_id", `ALTER TABLE rooms ADD COLUMN media_id TEXT`},
		{"rooms", "owner_session_hash", `ALTER TABLE rooms ADD COLUMN owner_session_hash TEXT`},
		{"rooms", "last_active_at", `ALTER TABLE rooms ADD COLUMN last_active_at INTEGER NOT NULL DEFAULT 0`},
		{"rooms", "pin_hash", `ALTER TABLE rooms ADD COLUMN pin_hash TEXT NOT NULL DEFAULT ''`},
		{"rooms", "require_approval", `ALTER TABLE rooms ADD COLUMN require_approval INTEGER NOT NULL DEFAULT 0`},
		{"rooms", "control_mode", `ALTER TABLE rooms ADD COLUMN control_mode TEXT NOT NULL DEFAULT 'default'`},
		{"members", "approved", `ALTER TABLE members ADD COLUMN approved INTEGER NOT NULL DEFAULT 1`},
		{"members", "joined_at", `ALTER TABLE members ADD COLUMN joined_at INTEGER NOT NULL DEFAULT 0`},
		{"members", "addr_hash", `ALTER TABLE members ADD COLUMN addr_hash TEXT NOT NULL DEFAULT ''`},
		{"messages", "reply_to_id", `ALTER TABLE messages ADD COLUMN reply_to_id INTEGER NOT NULL DEFAULT 0`},
		{"messages", "video_timestamp", `ALTER TABLE messages ADD COLUMN video_timestamp REAL`},
		{"messages", "spoiler", `ALTER TABLE messages ADD COLUMN spoiler INTEGER NOT NULL DEFAULT 0`},
		{"media", "added_at", `ALTER TABLE media ADD COLUMN added_at INTEGER NOT NULL DEFAULT 0`},
		{"media", "last_watched_at", `ALTER TABLE media ADD COLUMN last_watched_at INTEGER NOT NULL DEFAULT 0`},
	}
	for _, m := range migrations {
		if !s.hasColumn(ctx, m.table, m.col) {
			if _, err := s.db.ExecContext(ctx, m.ddl); err != nil {
				return fmt.Errorf("watch migrate %s.%s: %w", m.table, m.col, err)
			}
		}
	}
	return nil
}

func (s *Store) hasColumn(ctx context.Context, table, col string) bool {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil && name == col {
			return true
		}
	}
	return rows.Err() == nil && false
}

// recoverPlayingRooms preserves where playing rooms reached before server restart,
// pausing them at their elapsed position and bookmarking room_progress.
func (s *Store) recoverPlayingRooms(ctx context.Context) error {
	now := NowMS()
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, COALESCE(r.media_id, ''), r.position, r.anchor_at, COALESCE(m.duration, y.duration, 0)
		FROM rooms r
		LEFT JOIN media m ON m.id = r.media_id
		LEFT JOIN youtube_videos y ON y.id = r.media_id
		WHERE r.playing = 1
	`)
	if err != nil {
		return err
	}
	type playingRow struct {
		id       string
		mediaID  string
		position float64
		anchorAt int64
		duration float64
	}
	var list []playingRow
	for rows.Next() {
		var r playingRow
		if err := rows.Scan(&r.id, &r.mediaID, &r.position, &r.anchorAt, &r.duration); err == nil {
			list = append(list, r)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(list) == 0 {
		return nil
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range list {
		elapsed := 0.0
		if now > r.anchorAt {
			elapsed = float64(now-r.anchorAt) / 1000.0
		}
		raw := r.position + elapsed
		pos := raw
		if r.duration > 0 {
			if raw > r.duration {
				pos = r.duration
			}
			if pos >= math.Max(0, r.duration-5) {
				pos = 0
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE rooms SET playing = 0, position = ?, anchor_at = ?, revision = revision + 1 WHERE id = ?
		`, pos, now, r.id); err != nil {
			return err
		}
		if r.mediaID != "" && pos >= 1 {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO room_progress (room_id, media_id, position, updated_at) VALUES (?, ?, ?, ?)
				ON CONFLICT(room_id, media_id) DO UPDATE SET position = excluded.position, updated_at = excluded.updated_at
			`, r.id, r.mediaID, pos, now)
		}
	}
	return tx.Commit()
}

// ---------- Settings (Site Lock, Quota, Retention) ----------

func (s *Store) getSetting(ctx context.Context, key string) (string, bool) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if err != nil {
		return "", false
	}
	return val, true
}

func (s *Store) setSetting(ctx context.Context, key, val string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, val)
	return err
}

// exec runs one statement as the only writer. Everything that writes goes through
// writeMu: a write from elsewhere would fail whoever is in the middle of a
// transaction.
func (s *Store) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.db.ExecContext(ctx, query, args...)
}

// inTx runs fn in a transaction, as the only writer, and keeps what it did
// unless it fails.
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SiteLocked reports whether guest access to /watch is currently locked.
func (s *Store) SiteLocked(ctx context.Context) bool {
	if v, ok := s.getSetting(ctx, "site_locked"); ok {
		return v == "1" || strings.EqualFold(v, "true")
	}
	env := strings.TrimSpace(os.Getenv("WATCH_SITE_LOCKED"))
	return env == "1" || strings.EqualFold(env, "true")
}

// SetSiteLocked toggles the site-wide lock and wakes Waiting Room SSE clients when unlocked.
func (s *Store) SetSiteLocked(ctx context.Context, locked bool) error {
	val := "0"
	if locked {
		val = "1"
	}
	if err := s.setSetting(ctx, "site_locked", val); err != nil {
		return err
	}
	if !locked {
		s.hub.BroadcastSiteOpen()
	}
	return nil
}

// QuotaGB returns the configured media storage quota in gigabytes (default 4 GB).
func (s *Store) QuotaGB() float64 {
	if v, ok := s.getSetting(context.Background(), "media_quota_gb"); ok {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0.5 && f <= 500 {
			return f
		}
	}
	if env := strings.TrimSpace(os.Getenv("MEDIA_QUOTA_GB")); env != "" {
		if f, err := strconv.ParseFloat(env, 64); err == nil && f >= 0.5 && f <= 500 {
			return f
		}
	}
	return defaultQuotaGB
}

// QuotaBytes returns the media library quota in bytes.
func (s *Store) QuotaBytes() int64 {
	if s.quotaForTest > 0 {
		return s.quotaForTest
	}
	return int64(s.QuotaGB() * float64(1<<30))
}

// SetQuotaGB updates the media storage quota in gigabytes (0.5..500 GB).
func (s *Store) SetQuotaGB(ctx context.Context, gb float64) error {
	if math.IsNaN(gb) || math.IsInf(gb, 0) || gb < 0.5 {
		gb = 0.5
	}
	if gb > 500 {
		gb = 500
	}
	return s.setSetting(ctx, "media_quota_gb", strconv.FormatFloat(gb, 'f', 1, 64))
}

// MaxUploadBytes returns the single-file upload size limit in bytes (default 8 GB).
func (s *Store) MaxUploadBytes() int64 {
	gb := defaultMaxUploadGB
	if env := strings.TrimSpace(os.Getenv("MAX_UPLOAD_GB")); env != "" {
		if f, err := strconv.ParseFloat(env, 64); err == nil && f >= 0.1 && f <= 100 {
			gb = f
		}
	}
	return int64(gb * float64(1<<30))
}

// RetentionConfig returns empty and idle room auto-prune hours.
func (s *Store) RetentionConfig(ctx context.Context) RetentionConfig {
	readInt := func(key, envName string, def, minV, maxV int) int {
		raw, ok := s.getSetting(ctx, key)
		if !ok {
			raw = strings.TrimSpace(os.Getenv(envName))
		}
		if raw == "" {
			return def
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return def
		}
		if n < minV {
			return minV
		}
		if n > maxV {
			return maxV
		}
		return n
	}
	return RetentionConfig{
		EmptyHours: readInt("room_empty_hours", "ROOM_EMPTY_HOURS", defaultEmptyHours, 0, 720),
		IdleHours:  readInt("room_idle_hours", "ROOM_IDLE_HOURS", defaultIdleHours, 0, 2160),
	}
}

// SetRetentionConfig persists empty & idle room auto-prune hours.
func (s *Store) SetRetentionConfig(ctx context.Context, cfg RetentionConfig) (RetentionConfig, error) {
	if cfg.EmptyHours < 0 {
		cfg.EmptyHours = 0
	}
	if cfg.EmptyHours > 720 {
		cfg.EmptyHours = 720
	}
	if cfg.IdleHours < 0 {
		cfg.IdleHours = 0
	}
	if cfg.IdleHours > 2160 {
		cfg.IdleHours = 2160
	}
	if err := s.setSetting(ctx, "room_empty_hours", strconv.Itoa(cfg.EmptyHours)); err != nil {
		return RetentionConfig{}, err
	}
	if err := s.setSetting(ctx, "room_idle_hours", strconv.Itoa(cfg.IdleHours)); err != nil {
		return RetentionConfig{}, err
	}
	return cfg, nil
}

// ---------- Crypto & Token Helpers ----------

func hashSecret(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newToken(bytesLen int) string {
	buf := make([]byte, bytesLen)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func validSessionToken(tok string) bool {
	if len(tok) < 32 || len(tok) > 64 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func pinHash(pin string) string {
	p := strings.TrimSpace(pin)
	if p == "" {
		return ""
	}
	return hashSecret("ec-watch-pin:" + p)
}

func verifyPin(storedHash, candidate string) bool {
	if storedHash == "" {
		return true
	}
	got := pinHash(candidate)
	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(got)) == 1
}

// ---------- Media Queries ----------

func (s *Store) GetMediaRecord(ctx context.Context, id string) (MediaRecord, bool) {
	if id == "" {
		return MediaRecord{}, false
	}
	if IsYouTubeMediaID(id) {
		var r MediaRecord
		err := s.db.QueryRowContext(ctx, `
			SELECT id, youtube_id, title, duration, added_at FROM youtube_videos WHERE id = ?
		`, id).Scan(&r.ID, &r.YouTubeID, &r.Title, &r.Duration, &r.AddedAt)
		if err != nil {
			return MediaRecord{}, false
		}
		r.Kind = "youtube"
		r.Compat = CompatUniversal
		r.Faststart = true
		r.LastWatchedAt = r.AddedAt
		return r, true
	}
	var (
		r                   MediaRecord
		compat, notes, caps string
		poster              sql.NullString
		faststart           int
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, rel_path, kind, title, duration, width, height, container, vcodec, acodec,
		       size, bitrate, compat, note, faststart, sig, captions, poster, added_at, last_watched_at
		FROM media WHERE id = ?
	`, id).Scan(&r.ID, &r.RelPath, &r.Kind, &r.Title, &r.Duration, &r.Width, &r.Height,
		&r.Container, &r.VCodec, &r.ACodec, &r.Size, &r.Bitrate, &compat, &notes, &faststart,
		&r.Sig, &caps, &poster, &r.AddedAt, &r.LastWatchedAt)
	if err != nil {
		return MediaRecord{}, false
	}
	r.Compat = MediaCompat(compat)
	r.Faststart = faststart != 0
	r.Poster = poster.String
	_ = json.Unmarshal([]byte(notes), &r.Notes)
	_ = json.Unmarshal([]byte(caps), &r.Captions)
	return r, true
}

func (s *Store) ListMediaRecords(ctx context.Context) []MediaRecord {
	var list []MediaRecord
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, rel_path, kind, title, duration, width, height, container, vcodec, acodec,
		       size, bitrate, compat, note, faststart, sig, captions, poster, added_at, last_watched_at
		FROM media ORDER BY title COLLATE NOCASE ASC
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var (
				r                   MediaRecord
				compat, notes, caps string
				poster              sql.NullString
				faststart           int
			)
			if err := rows.Scan(&r.ID, &r.RelPath, &r.Kind, &r.Title, &r.Duration, &r.Width, &r.Height,
				&r.Container, &r.VCodec, &r.ACodec, &r.Size, &r.Bitrate, &compat, &notes, &faststart,
				&r.Sig, &caps, &poster, &r.AddedAt, &r.LastWatchedAt); err == nil {
				r.Compat = MediaCompat(compat)
				r.Faststart = faststart != 0
				r.Poster = poster.String
				_ = json.Unmarshal([]byte(notes), &r.Notes)
				_ = json.Unmarshal([]byte(caps), &r.Captions)
				list = append(list, r)
			}
		}
		_ = rows.Err()
	}
	yrows, err := s.db.QueryContext(ctx, `SELECT id, youtube_id, title, duration, added_at FROM youtube_videos ORDER BY added_at DESC`)
	if err == nil {
		defer yrows.Close()
		for yrows.Next() {
			var r MediaRecord
			if err := yrows.Scan(&r.ID, &r.YouTubeID, &r.Title, &r.Duration, &r.AddedAt); err == nil {
				r.Kind = "youtube"
				r.Compat = CompatUniversal
				r.Faststart = true
				r.LastWatchedAt = r.AddedAt
				list = append(list, r)
			}
		}
		_ = yrows.Err()
	}
	return list
}

func (s *Store) defaultMediaID(ctx context.Context) string {
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM media ORDER BY title COLLATE NOCASE ASC LIMIT 1`).Scan(&id); err == nil && id != "" {
		return id
	}
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM youtube_videos ORDER BY added_at DESC LIMIT 1`).Scan(&id); err == nil && id != "" {
		return id
	}
	return ""
}

// GetMediaMeta fetches cached Glimmer metadata for mediaID.
func (s *Store) GetMediaMeta(ctx context.Context, mediaID string) (MediaMeta, bool) {
	var raw string
	var fetchedAt int64
	var model string
	err := s.db.QueryRowContext(ctx, `SELECT data, fetched_at, model FROM media_meta WHERE media_id = ?`, mediaID).Scan(&raw, &fetchedAt, &model)
	if err != nil {
		return MediaMeta{}, false
	}
	var m MediaMeta
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return MediaMeta{}, false
	}
	m.FetchedAt = fetchedAt
	if m.Model == "" {
		m.Model = model
	}
	return m, true
}

func (s *Store) toMediaInfo(ctx context.Context, r MediaRecord, roomID string) MediaInfo {
	info := MediaInfo{
		ID:        r.ID,
		Title:     r.Title,
		Duration:  r.Duration,
		Kind:      r.Kind,
		Width:     r.Width,
		Height:    r.Height,
		VCodec:    r.VCodec,
		ACodec:    r.ACodec,
		Container: r.Container,
		Size:      r.Size,
		Bitrate:   r.Bitrate,
		Compat:    r.Compat,
		Notes:     r.Notes,
		HasPoster: r.Poster != "" || (r.Kind == "youtube" && s.youTubePoster != nil),
		YouTubeID: r.YouTubeID,
		Faststart: r.Faststart,
	}
	switch r.Kind {
	case "file":
		info.Entry = "file"
	case "hls":
		info.Entry = "hls/" + filepath.Base(r.RelPath)
	}
	if len(r.Captions) > 0 {
		info.Captions = make([]CaptionRef, len(r.Captions))
		var capSig strings.Builder
		for i, c := range r.Captions {
			info.Captions[i] = CaptionRef{Lang: c.Lang, Label: c.Label}
			capSig.WriteString(c.Sig)
			capSig.WriteByte(',')
		}
		info.CaptionsVersion = hashSecret(capSig.String())[:10]
	}
	if r.Sig != "" {
		// Only the video's own part of the signature: adding subtitles or a poster
		// must not make every player in the room load the video again.
		if parts := strings.SplitN(r.Sig, "|", 3); len(parts) == 3 {
			info.Version = hashSecret(parts[1])[:10]
		} else {
			info.Version = hashSecret(r.Sig)[:10]
		}
	}
	if meta, ok := s.GetMediaMeta(ctx, r.ID); ok {
		info.Described = true
		info.MetaVersion = strconv.FormatInt(meta.FetchedAt, 36)
		if meta.Title != "" {
			info.Title = meta.Title
		}
	}
	if roomID != "" {
		info.Bookmark = s.savedProgress(ctx, roomID, r.ID, r.Duration)
	}
	return info
}

// clipTitle keeps a title to 140 bytes without cutting a letter in half.
func clipTitle(title string) string {
	if len(title) <= 140 {
		return title
	}
	return strings.TrimSpace(strings.ToValidUTF8(title[:140], ""))
}

// UpsertYouTubeVideo registers or updates a YouTube video in the library.
func (s *Store) UpsertYouTubeVideo(ctx context.Context, rawURL, customTitle string) (MediaRecord, error) {
	ytID := ExtractYouTubeID(rawURL)
	if ytID == "" {
		return MediaRecord{}, newRoomError(http.StatusBadRequest, "youtube_invalid", "Paste a valid YouTube link or 11-character video ID.")
	}
	id := YouTubeMediaID(ytID)
	title := strings.TrimSpace(customTitle)
	if title == "" {
		title = FetchYouTubeTitle(ctx, ytID)
	}
	title = clipTitle(title)
	now := NowMS()
	s.writeMu.Lock()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO youtube_videos (id, youtube_id, title, duration, added_at) VALUES (?, ?, ?, 0, ?)
		ON CONFLICT(youtube_id) DO UPDATE SET title = excluded.title
	`, id, ytID, title, now)
	s.writeMu.Unlock()
	if err != nil {
		return MediaRecord{}, err
	}
	rec, _ := s.GetMediaRecord(ctx, id)
	return rec, nil
}

func (s *Store) updateMediaDuration(ctx context.Context, mediaID string, duration float64) bool {
	if mediaID == "" || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return false
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	table := "media"
	if IsYouTubeMediaID(mediaID) {
		table = "youtube_videos"
	}
	res, err := s.db.ExecContext(ctx, `UPDATE `+table+` SET duration = ? WHERE id = ? AND ABS(duration - ?) >= 1`, duration, mediaID, duration)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// ---------- Room Operations ----------

type roomRow struct {
	id               string
	hostID           string
	playing          bool
	position         float64
	anchorAt         int64
	revision         int64
	mediaID          string
	ownerSessionHash string
	lastActiveAt     int64
	pinHash          string
	requireApproval  bool
	controlMode      ControlMode
}

func (s *Store) getRoomRow(ctx context.Context, id string) (roomRow, bool) {
	if !IsRoomID(id) {
		return roomRow{}, false
	}
	var (
		r                roomRow
		playing, reqApp  int
		mediaID, ownHash sql.NullString
		mode             string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, host_id, playing, position, anchor_at, revision, media_id,
		       owner_session_hash, last_active_at, pin_hash, require_approval, control_mode
		FROM rooms WHERE id = ?
	`, id).Scan(&r.id, &r.hostID, &playing, &r.position, &r.anchorAt, &r.revision,
		&mediaID, &ownHash, &r.lastActiveAt, &r.pinHash, &reqApp, &mode)
	if err != nil {
		return roomRow{}, false
	}
	r.playing = playing != 0
	r.requireApproval = reqApp != 0
	r.mediaID = mediaID.String
	r.ownerSessionHash = ownHash.String
	r.controlMode = ControlMode(mode)
	if !ValidControlMode(r.controlMode) {
		r.controlMode = ControlDefault
	}
	return r, true
}

func (s *Store) saveProgress(ctx context.Context, roomID, mediaID string, pos, duration float64, now int64) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.saveProgressLocked(ctx, roomID, mediaID, pos, duration, now)
}

// saveProgressLocked is saveProgress for a caller that holds writeMu.
func (s *Store) saveProgressLocked(ctx context.Context, roomID, mediaID string, pos, duration float64, now int64) {
	if mediaID == "" || math.IsNaN(pos) || math.IsInf(pos, 0) {
		return
	}
	if pos < 1 || (duration > 0 && pos >= math.Max(0, duration-10)) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM room_progress WHERE room_id = ? AND media_id = ?`, roomID, mediaID)
		return
	}
	clamped := math.Max(0, pos)
	if duration > 0 && clamped > math.Max(0, duration-1) {
		clamped = math.Max(0, duration-1)
	}
	_, _ = s.db.ExecContext(ctx, `
		INSERT INTO room_progress (room_id, media_id, position, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(room_id, media_id) DO UPDATE SET position = excluded.position, updated_at = excluded.updated_at
	`, roomID, mediaID, clamped, now)
}

func (s *Store) savedProgress(ctx context.Context, roomID, mediaID string, duration float64) float64 {
	var pos float64
	if err := s.db.QueryRowContext(ctx, `SELECT position FROM room_progress WHERE room_id = ? AND media_id = ?`, roomID, mediaID).Scan(&pos); err != nil {
		return 0
	}
	if math.IsNaN(pos) || math.IsInf(pos, 0) || pos < 1 {
		return 0
	}
	if duration > 0 && pos >= math.Max(0, duration-10) {
		return 0
	}
	if duration > 0 && pos > math.Max(0, duration-1) {
		return math.Max(0, duration-1)
	}
	return pos
}

func (s *Store) listMembers(ctx context.Context, roomID, mediaID string) (approved, pending []RoomMember) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, approved FROM members WHERE room_id = ? ORDER BY rowid ASC`, roomID)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	for rows.Next() {
		var m RoomMember
		var app int
		if err := rows.Scan(&m.ID, &m.Name, &app); err == nil {
			m.Approved = app != 0
			m.Online = s.hub.IsOnline(m.ID)
			if mediaID != "" {
				m.Health = s.hub.MemberHealth(m.ID, mediaID)
			}
			if m.Approved {
				approved = append(approved, m)
			} else {
				pending = append(pending, m)
			}
		}
	}
	_ = rows.Err()
	return approved, pending
}

// CreateOrJoinOptions specifies parameters for creating or joining a room.
type CreateOrJoinOptions struct {
	Name            string
	RoomID          string // non-empty when joining an existing room
	CustomCode      string // optional custom code when creating a new room
	Pin             string // optional PIN when creating OR verifying PIN when joining
	RequireApproval bool   // when creating: guests must be approved by host
	ControlMode     ControlMode
	SessionToken    string // existing guest cookie token (optional)
	Addr            string // where the request comes from (ClientAddr), to slow down guessed PINs
	IsOwner         bool   // true when request carries verified ec_admin owner cookie
}

// JoinResult returns the room ID, session token cookie value, and member record.
type JoinResult struct {
	RoomID   string
	Token    string
	Member   RoomMember
	Snapshot RoomSnapshot
}

const ownerSessionKey = "ec-owner-identity"

func sessionKeyFor(token string, isOwner bool) (tok, hash string) {
	if isOwner {
		// Owner gets a stable deterministic session hash so they seamlessly rejoin any room across devices.
		return "", hashSecret(ownerSessionKey)
	}
	if validSessionToken(token) {
		return token, hashSecret(token)
	}
	fresh := newToken(32)
	return fresh, hashSecret(fresh)
}

// CreateOrJoinRoom creates a new room (when RoomID == "") or joins an existing room.
// Only the owner creates one: whoever opens a room is its host, and a host may
// rescan the library, add to it and have videos looked up.
func (s *Store) CreateOrJoinRoom(ctx context.Context, opts CreateOrJoinOptions) (JoinResult, error) {
	name := cleanDisplayName(opts.Name)
	if name == "" {
		if !opts.IsOwner {
			return JoinResult{}, newRoomError(http.StatusBadRequest, "name_required", "Enter your display name.")
		}
		name = "Host"
	}

	// Lock check for guests (already-joined members can still rejoin their room).
	tok, hash := sessionKeyFor(opts.SessionToken, opts.IsOwner)
	if !opts.IsOwner && s.SiteLocked(ctx) {
		alreadyIn := false
		if opts.RoomID != "" {
			var exists int
			err := s.db.QueryRowContext(ctx, `SELECT 1 FROM members WHERE room_id = ? AND session_hash = ?`, NormalizeRoomID(opts.RoomID), hash).Scan(&exists)
			alreadyIn = err == nil && exists == 1
		}
		if !alreadyIn {
			return JoinResult{}, newRoomError(http.StatusLocked, "site_locked", "Screening Room is locked right now.")
		}
	}

	if opts.RoomID == "" && !opts.IsOwner {
		return JoinResult{}, newRoomError(http.StatusForbidden, "owner_required", "Only the owner can open rooms.")
	}

	in := entry{CreateOrJoinOptions: opts, name: name, hash: hash, addrHash: s.addrHash(opts.Addr), now: NowMS()}
	var firstMedia string
	if opts.RoomID == "" {
		firstMedia = s.defaultMediaID(ctx)
	}
	var roomID, memberID string
	var approved bool
	err := s.inTx(ctx, func(tx *sql.Tx) (err error) {
		if opts.RoomID == "" {
			approved = true
			roomID, memberID, err = openRoom(ctx, tx, in, firstMedia)
			return err
		}
		if roomID = NormalizeRoomID(opts.RoomID); !IsRoomID(roomID) {
			return newRoomError(http.StatusNotFound, "room_not_found", "Room not found. Check the code and try again.")
		}
		memberID, approved, err = s.enterRoom(ctx, tx, roomID, in)
		return err
	})
	if err != nil {
		return JoinResult{}, err
	}

	s.hub.BroadcastState(roomID)
	snap, err := s.RoomSnapshot(ctx, roomID, memberID, opts.IsOwner, 0)
	if err != nil {
		return JoinResult{}, err
	}
	return JoinResult{
		RoomID:   roomID,
		Token:    tok,
		Member:   RoomMember{ID: memberID, Name: name, Approved: approved},
		Snapshot: snap,
	}, nil
}

// AsksPin says whether whoever holds token has to give a PIN to enter a room, so
// that the door can show the field at once. A room that isn't there reads like one
// without a PIN, and trying to join says as much to anyone.
func (s *Store) AsksPin(ctx context.Context, code, token string) bool {
	roomID := NormalizeRoomID(code)
	if !IsRoomID(roomID) {
		return false
	}
	_, hash := sessionKeyFor(token, false)
	var one int
	return s.db.QueryRowContext(ctx, `
		SELECT 1 FROM rooms r WHERE r.id = ? AND r.pin_hash <> ''
		  AND NOT EXISTS (SELECT 1 FROM members m WHERE m.room_id = r.id AND m.session_hash = ?)
	`, roomID, hash).Scan(&one) == nil
}

// entry is someone at a room's door, with their name tidied.
type entry struct {
	CreateOrJoinOptions
	name, hash, addrHash string
	now                  int64
}

// openRoom makes a new room, with the owner in it as its host.
func openRoom(ctx context.Context, tx *sql.Tx, in entry, mediaID string) (roomID, memberID string, err error) {
	if in.CustomCode != "" {
		roomID = CleanCodeInput(in.CustomCode)
		if !IsCustomCode(roomID) {
			return "", "", newRoomError(http.StatusBadRequest, "invalid_code", "Use 4 to 20 letters, numbers, dashes, or underscores.")
		}
		var exists int
		if tx.QueryRowContext(ctx, `SELECT 1 FROM rooms WHERE id = ?`, roomID).Scan(&exists) == nil {
			return "", "", newRoomError(http.StatusConflict, "code_taken", "That room code is already in use.")
		}
	} else {
		roomID = newToken(16) // 22 base64url chars
	}
	mode := in.ControlMode
	if !ValidControlMode(mode) {
		mode = ControlDefault
	}
	memberID = newUUID()
	var media any
	if mediaID != "" {
		media = mediaID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO rooms (id, host_id, playing, position, anchor_at, revision, media_id, owner_session_hash, last_active_at, pin_hash, require_approval, control_mode)
		VALUES (?, ?, 0, 0, ?, 0, ?, ?, ?, ?, ?, ?)
	`, roomID, memberID, in.now, media, in.hash, in.now, pinHash(in.Pin), in.RequireApproval, string(mode)); err != nil {
		return "", "", err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO members (id, room_id, session_hash, name, approved, joined_at, addr_hash) VALUES (?, ?, ?, ?, 1, ?, ?)
	`, memberID, roomID, in.hash, in.name, in.now, in.addrHash)
	return roomID, memberID, err
}

// enterRoom lets someone into a room there is, or back into it.
func (s *Store) enterRoom(ctx context.Context, tx *sql.Tx, roomID string, in entry) (memberID string, approved bool, err error) {
	var hostID, storedPin string
	var needsApproval bool
	if err := tx.QueryRowContext(ctx, `SELECT host_id, pin_hash, require_approval FROM rooms WHERE id = ?`, roomID).Scan(&hostID, &storedPin, &needsApproval); err != nil {
		return "", false, newRoomError(http.StatusNotFound, "room_not_found", "Room not found. Check the code and try again.")
	}
	var oldName string
	err = tx.QueryRowContext(ctx, `SELECT id, name, approved FROM members WHERE room_id = ? AND session_hash = ?`, roomID, in.hash).Scan(&memberID, &oldName, &approved)
	known := err == nil
	if err != nil && err != sql.ErrNoRows {
		return "", false, err
	}

	if !known && !in.IsOwner {
		if err := banned(ctx, tx, roomID, in.hash, in.name, in.addrHash, in.now); err != nil {
			return "", false, err
		}
		if err := s.checkPin(roomID, storedPin, in); err != nil {
			return "", false, err
		}
	}
	// After the PIN, so that guessing at names tells a stranger nothing.
	if !known || nameKey(oldName) != nameKey(in.name) {
		taken, err := nameTaken(ctx, tx, roomID, memberID, in.name)
		if err != nil {
			return "", false, err
		}
		if taken {
			return "", false, newRoomError(http.StatusConflict, "name_taken", "Someone in the room already uses that name.")
		}
	}

	if known {
		approved = approved || in.IsOwner
		if _, err := tx.ExecContext(ctx, `UPDATE members SET name = ?, approved = ?, addr_hash = ? WHERE id = ?`, in.name, approved, in.addrHash, memberID); err != nil {
			return "", false, err
		}
	} else {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE room_id = ?`, roomID).Scan(&count); err != nil {
			return "", false, err
		}
		if count >= maxRoomMembers && !in.IsOwner {
			return "", false, newRoomError(http.StatusConflict, "room_full", "This room is full.")
		}
		memberID = newUUID()
		// Also while nobody is in: an empty room must not let the next stranger past
		// the door and make them its host. The owner can let them in from Watch Admin.
		approved = in.IsOwner || !needsApproval
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO members (id, room_id, session_hash, name, approved, joined_at, addr_hash) VALUES (?, ?, ?, ?, ?, ?, ?)
		`, memberID, roomID, in.hash, in.name, approved, in.now, in.addrHash); err != nil {
			return "", false, err
		}
	}

	// A room nobody runs goes to whoever comes in. The owner also takes over from a
	// host who isn't there, but never from one who is.
	host := hostID
	if approved && (hostID == "" || (in.IsOwner && !s.hub.IsOnline(hostID))) {
		host = memberID
	}
	_, err = tx.ExecContext(ctx, `UPDATE rooms SET host_id = ?, last_active_at = ? WHERE id = ?`, host, in.now, roomID)
	return memberID, approved, err
}

// checkPin compares the PIN someone gave, unless they have guessed too often.
// Asking what the PIN is, by giving none, isn't a guess. enterRoom runs one at a
// time, so guesses sent all at once are counted like any others.
func (s *Store) checkPin(roomID, stored string, in entry) error {
	if stored == "" {
		return nil
	}
	if strings.TrimSpace(in.Pin) == "" {
		return newRoomError(http.StatusForbidden, "pin_required", "Enter the room PIN to join.")
	}
	if wait := s.pins.wait(roomID, in.Addr, in.now); wait > 0 {
		e := newRoomError(http.StatusTooManyRequests, "pin_throttled", "Too many wrong PINs. Wait a few minutes and try again.")
		e.RetryAfter = secondsUp(wait)
		return e
	}
	if !verifyPin(stored, in.Pin) {
		s.pins.fail(roomID, in.Addr, in.now)
		return newRoomError(http.StatusForbidden, "pin_wrong", "That PIN isn't right.")
	}
	s.pins.pass(roomID, in.Addr)
	return nil
}

// Membership identifies a verified participant inside a room.
type Membership struct {
	Room    roomRow
	Member  RoomMember
	IsOwner bool
}

// RequireMembership verifies that the caller belongs to roomID.
// Returns 401 without revealing whether roomID exists when unauthorized.
func (s *Store) RequireMembership(ctx context.Context, roomID, token string, isOwner bool) (Membership, error) {
	room, ok := s.getRoomRow(ctx, roomID)
	if !ok {
		return Membership{}, newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue.")
	}
	_, hash := sessionKeyFor(token, isOwner)
	if !isOwner && !validSessionToken(token) {
		return Membership{}, newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue.")
	}
	var m RoomMember
	var app int
	err := s.db.QueryRowContext(ctx, `SELECT id, name, approved FROM members WHERE room_id = ? AND session_hash = ?`, roomID, hash).Scan(&m.ID, &m.Name, &app)
	if err != nil {
		return Membership{}, newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue.")
	}
	m.Approved = app != 0 || isOwner
	return Membership{Room: room, Member: m, IsOwner: isOwner}, nil
}

// RoomSnapshot builds the viewer-specific snapshot of roomID.
func (s *Store) RoomSnapshot(ctx context.Context, roomID, memberID string, isOwner bool, sinceMsgID int64) (RoomSnapshot, error) {
	room, ok := s.getRoomRow(ctx, roomID)
	if !ok {
		return RoomSnapshot{}, newRoomError(http.StatusNotFound, "room_not_found", "Room not found.")
	}
	approved, pending := s.listMembers(ctx, roomID, room.mediaID)
	is := func(m RoomMember) bool { return m.ID == memberID }
	youApproved := isOwner || slices.ContainsFunc(approved, is)
	if !youApproved && !slices.ContainsFunc(pending, is) {
		// Removed since the caller last looked.
		return RoomSnapshot{}, newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue.")
	}

	snap := RoomSnapshot{
		ID:              room.id,
		YouID:           memberID,
		YouApproved:     youApproved,
		IsOwner:         isOwner,
		HostID:          room.hostID,
		ControlMode:     room.controlMode,
		HasPin:          room.pinHash != "",
		RequireApproval: room.requireApproval,
		Members:         approved,
		Playback: Playback{
			Playing:  room.playing,
			Position: room.position,
			AnchorAt: room.anchorAt,
			Revision: room.revision,
		},
		ServerTime: NowMS(),
	}

	// Whoever waits to be let in learns nothing about the room: not who is in it,
	// what they watch or how far along they are.
	if !youApproved {
		snap.Members = nil
		snap.Playback = Playback{}
		return snap, nil
	}

	if memberID == room.hostID || isOwner {
		snap.Pending = pending
		snap.Removed = s.listBans(ctx, roomID)
	} else {
		snap.HostAway = !s.hostHere(ctx, room)
	}
	if rec, ok := s.GetMediaRecord(ctx, room.mediaID); ok {
		info := s.toMediaInfo(ctx, rec, room.id)
		snap.Media = &info
	}
	snap.PausedBy = s.hub.PausedByName(room.id, room.playing, room.revision, approved)
	snap.Buffering = s.hub.BufferingMembers(approved, room.mediaID)
	snap.WantPlay = s.hub.WantPlayFor(room.id, memberID, room.playing, room.revision, approved)

	if sinceMsgID >= 0 {
		snap.Messages = s.listMessages(ctx, roomID, sinceMsgID)
	}
	return snap, nil
}

// hostHere reports whether anyone who may run the room is connected: its host, or
// the site's owner.
func (s *Store) hostHere(ctx context.Context, room roomRow) bool {
	if room.hostID != "" && s.hub.IsOnline(room.hostID) {
		return true
	}
	var owner string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM members WHERE room_id = ? AND session_hash = ?`, room.id, hashSecret(ownerSessionKey)).Scan(&owner)
	return err == nil && s.hub.IsOnline(owner)
}

func (s *Store) listMessages(ctx context.Context, roomID string, sinceID int64) []RoomMessage {
	rows, err := s.db.QueryContext(ctx, `
		SELECT msg.id, msg.author_id, COALESCE(mem.name, 'Guest'), msg.text, msg.sent_at,
		       msg.reply_to_id, msg.video_timestamp, msg.spoiler
		FROM messages msg
		LEFT JOIN members mem ON mem.id = msg.author_id
		WHERE msg.room_id = ? AND msg.id > ?
		ORDER BY msg.id DESC LIMIT ?
	`, roomID, sinceID, maxRoomMessages)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var list []RoomMessage
	for rows.Next() {
		var m RoomMessage
		var vts sql.NullFloat64
		var spoiler int
		if err := rows.Scan(&m.ID, &m.AuthorID, &m.AuthorName, &m.Text, &m.SentAt, &m.ReplyToID, &vts, &spoiler); err == nil {
			if vts.Valid {
				v := vts.Float64
				m.VideoTimestamp = &v
			}
			m.Spoiler = spoiler != 0
			list = append(list, m)
		}
	}
	_ = rows.Err()
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list
}

func (s *Store) isHostOrOwner(ms Membership) bool {
	return ms.IsOwner || (ms.Member.ID != "" && ms.Member.ID == ms.Room.hostID)
}

// inRoom runs fn as the only writer, with the room and the member as they are
// now. What the caller read before may be old: someone else pressed pause, or
// the member was removed.
func (s *Store) inRoom(ctx context.Context, ms Membership, fn func(Membership) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	gone := newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue.")
	room, ok := s.getRoomRow(ctx, ms.Room.id)
	if !ok {
		return gone
	}
	ms.Room = room
	if err := s.db.QueryRowContext(ctx, `SELECT name, approved FROM members WHERE room_id = ? AND id = ?`, room.id, ms.Member.ID).Scan(&ms.Member.Name, &ms.Member.Approved); err != nil {
		if err == sql.ErrNoRows {
			return gone
		}
		return err
	}
	if ms.Member.Approved = ms.Member.Approved || ms.IsOwner; !ms.Member.Approved {
		return newRoomError(http.StatusForbidden, "pending_approval", "Waiting for the host to approve your entry.")
	}
	return fn(ms)
}

// setRule changes one of the room's rules. It leaves the revision alone: that
// belongs to the video, and a new one ends everybody's "Pause me".
func (s *Store) setRule(ctx context.Context, ms Membership, column string, value any, refusal string) error {
	err := s.inRoom(ctx, ms, func(ms Membership) error {
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", refusal)
		}
		_, err := s.db.ExecContext(ctx, `UPDATE rooms SET `+column+` = ?, last_active_at = ? WHERE id = ?`, value, NowMS(), ms.Room.id)
		return err
	})
	if err == nil {
		s.hub.BroadcastState(ms.Room.id)
	}
	return err
}

// isOwnersPlace reports whether memberID is the site's owner. A guest who hosts
// can't put them out of their own room.
func (s *Store) isOwnersPlace(ctx context.Context, roomID, memberID string) bool {
	var session string
	err := s.db.QueryRowContext(ctx, `SELECT session_hash FROM members WHERE room_id = ? AND id = ?`, roomID, memberID).Scan(&session)
	return err == nil && session == hashSecret(ownerSessionKey)
}

// ApplyCommand validates and executes a real-time room command.
func (s *Store) ApplyCommand(ctx context.Context, ms Membership, cmd RoomCommand) error {
	if cmd.Type == "leave" {
		return s.KickMember(ctx, ms.Room.id, ms.Member.ID, true)
	}
	if !ms.Member.Approved {
		return newRoomError(http.StatusForbidden, "pending_approval", "Waiting for the host to approve your entry.")
	}

	now := NowMS()
	switch cmd.Type {
	case "chat":
		text := strings.TrimSpace(cmd.Text)
		if text == "" {
			return newRoomError(http.StatusBadRequest, "empty_message", "Write a message first.")
		}
		if len([]rune(text)) > MaxMessageRunes {
			text = string([]rune(text)[:MaxMessageRunes])
		}
		if wait := s.hub.AllowChat(ms.Member.ID, now); wait > 0 {
			e := newRoomError(http.StatusTooManyRequests, "chat_slow_down", "You're sending messages very fast. Wait a few seconds, then send it again.")
			e.RetryAfter = secondsUp(wait)
			return e
		}
		spoilerInt := 0
		if cmd.Spoiler {
			spoilerInt = 1
		}
		var vtsArg any
		if cmd.VideoTimestamp != nil && !math.IsNaN(*cmd.VideoTimestamp) && !math.IsInf(*cmd.VideoTimestamp, 0) && *cmd.VideoTimestamp >= 0 {
			vtsArg = *cmd.VideoTimestamp
		}
		var id int64
		err := s.inRoom(ctx, ms, func(cur Membership) error {
			ms = cur
			res, err := s.db.ExecContext(ctx, `
				INSERT INTO messages (room_id, author_id, text, sent_at, reply_to_id, video_timestamp, spoiler)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, ms.Room.id, ms.Member.ID, text, now, cmd.ReplyToID, vtsArg, spoilerInt)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
			_, _ = s.db.ExecContext(ctx, `
				DELETE FROM messages WHERE room_id = ? AND id < (
					SELECT id FROM messages WHERE room_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?
				)
			`, ms.Room.id, ms.Room.id, maxRoomMessages-1)
			_, _ = s.db.ExecContext(ctx, `UPDATE rooms SET last_active_at = ? WHERE id = ?`, now, ms.Room.id)
			return nil
		})
		if err != nil {
			return err
		}
		msg := RoomMessage{
			ID:             id,
			AuthorID:       ms.Member.ID,
			AuthorName:     ms.Member.Name,
			Text:           text,
			SentAt:         now,
			ReplyToID:      cmd.ReplyToID,
			VideoTimestamp: cmd.VideoTimestamp,
			Spoiler:        cmd.Spoiler,
		}
		s.hub.PublishJSON(ms.Room.id, "chat", map[string]any{"message": msg}, "")
		return nil

	case "react":
		emoji := strings.TrimSpace(cmd.Emoji)
		if !IsReaction(emoji) {
			return newRoomError(http.StatusBadRequest, "bad_reaction", "Invalid reaction.")
		}
		rxn, ok := s.hub.RecordReaction(ms.Member.ID, emoji, now)
		if !ok {
			return newRoomError(http.StatusTooManyRequests, "slow_down", "Slow down on reactions for a moment.")
		}
		s.hub.PublishJSON(ms.Room.id, "reaction", map[string]any{"reaction": rxn}, "")
		return nil

	case "typing":
		if !s.hub.AllowTyping(ms.Member.ID, cmd.On, now) {
			return nil
		}
		s.hub.PublishJSON(ms.Room.id, "typing", map[string]any{
			"memberId": ms.Member.ID,
			"on":       cmd.On,
			"at":       now,
		}, "")
		return nil

	case "nudge":
		if s.isHostOrOwner(ms) || ms.Room.mediaID == "" {
			return nil
		}
		if ms.Room.playing && !cmd.Restart {
			// A room plays on until someone pauses it, also past the video's end,
			// where asking for another round makes sense again.
			media, ok := s.GetMediaRecord(ctx, ms.Room.mediaID)
			at := PlaybackPosition(Playback{Playing: true, Position: ms.Room.position, AnchorAt: ms.Room.anchorAt}, now, 0)
			if !ok || media.Duration <= 0 || at < media.Duration-0.5 {
				return nil
			}
		}
		if s.hub.RecordNudge(ms.Room.id, ms.Member.ID, ms.Room.revision, now) {
			s.hub.BroadcastState(ms.Room.id)
		}
		return nil

	case "buffering":
		if ms.Room.mediaID == "" {
			return nil
		}
		if s.hub.SetBuffering(ms.Member.ID, ms.Room.mediaID, cmd.On) {
			s.hub.BroadcastState(ms.Room.id)
		}
		return nil

	case "health":
		if ms.Room.mediaID == "" {
			return nil
		}
		lvl := "ok"
		if cmd.Level == "struggling" {
			lvl = "struggling"
		}
		if s.hub.SetHealth(ms.Member.ID, ms.Room.mediaID, lvl) {
			s.hub.BroadcastState(ms.Room.id)
		}
		return nil

	case "load":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can choose the video.")
		}
		nextRec, ok := s.GetMediaRecord(ctx, cmd.MediaID)
		if !ok {
			return newRoomError(http.StatusNotFound, "media_not_found", "That video is not in the library.")
		}
		return s.switchRoomMedia(ctx, ms, nextRec, now)

	case "loadYouTube":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can load a YouTube video.")
		}
		rec, err := s.UpsertYouTubeVideo(ctx, cmd.URL, cmd.Title)
		if err != nil {
			return err
		}
		return s.switchRoomMedia(ctx, ms, rec, now)

	case "syncDuration":
		if !s.isHostOrOwner(ms) || ms.Room.mediaID != cmd.MediaID {
			return nil
		}
		if s.updateMediaDuration(ctx, cmd.MediaID, cmd.Duration) {
			s.hub.BroadcastState(ms.Room.id)
		}
		return nil

	case "play", "pause", "seek":
		return s.movePlayback(ctx, ms, cmd)

	case "setControlMode":
		if !ValidControlMode(cmd.ControlMode) {
			return newRoomError(http.StatusBadRequest, "bad_control_mode", "Choose default, strict_host, or shared.")
		}
		return s.setRule(ctx, ms, "control_mode", string(cmd.ControlMode), "Only the host can change control permissions.")

	case "setPin":
		if err := s.setRule(ctx, ms, "pin_hash", pinHash(cmd.Pin), "Only the host can change the room PIN."); err != nil {
			return err
		}
		s.pins.forgetRoom(ms.Room.id)
		return nil

	case "setRequireApproval":
		on := cmd.On
		if cmd.RequireApproval != nil {
			on = *cmd.RequireApproval
		}
		return s.setRule(ctx, ms, "require_approval", on, "Only the host can change guest approval settings.")

	case "allowBack":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can allow someone back.")
		}
		return s.AllowBack(ctx, ms.Room.id, cmd.MemberID)

	case "approveMember":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can approve or deny guests.")
		}
		if cmd.MemberID == "" {
			return newRoomError(http.StatusBadRequest, "bad_member", "Missing member ID.")
		}
		if !cmd.Approve && !ms.IsOwner && s.isOwnersPlace(ctx, ms.Room.id, cmd.MemberID) {
			return newRoomError(http.StatusForbidden, "bad_member", "The owner can't be removed from their own room.")
		}
		if !cmd.Approve {
			return s.KickMember(ctx, ms.Room.id, cmd.MemberID, false)
		}
		return s.ApproveMember(ctx, ms.Room.id, cmd.MemberID)

	case "kickMember":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can remove members.")
		}
		if cmd.MemberID == "" || cmd.MemberID == ms.Member.ID {
			return newRoomError(http.StatusBadRequest, "bad_member", "Select another member to remove.")
		}
		if !ms.IsOwner && s.isOwnersPlace(ctx, ms.Room.id, cmd.MemberID) {
			return newRoomError(http.StatusForbidden, "bad_member", "The owner can't be removed from their own room.")
		}
		return s.KickMember(ctx, ms.Room.id, cmd.MemberID, false)

	case "transferHost":
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can transfer host control.")
		}
		return s.TransferHost(ctx, ms.Room.id, cmd.MemberID)

	default:
		return newRoomError(http.StatusBadRequest, "unknown_command", "Unknown room command.")
	}
}

// movePlayback plays, pauses or seeks. Presses that arrive together are taken one
// after the other, each from where the last one left the video, so no two share
// a revision and none is lost.
func (s *Store) movePlayback(ctx context.Context, ms Membership, cmd RoomCommand) error {
	pausedBy, moved := int64(0), false
	err := s.inRoom(ctx, ms, func(ms Membership) error {
		isHost := s.isHostOrOwner(ms)
		switch ms.Room.controlMode {
		case ControlStrictHost:
			if !isHost {
				return newRoomError(http.StatusForbidden, "host_only", "This room is in strict host-only control mode.")
			}
		case ControlDefault:
			if !isHost && cmd.Type != "pause" {
				return newRoomError(http.StatusForbidden, "host_play_seek", "Only the host can play or seek. Anyone can pause.")
			}
		case ControlShared:
			// Any approved member may play, pause, and seek.
		}
		media, ok := s.GetMediaRecord(ctx, ms.Room.mediaID)
		if !ok {
			return newRoomError(http.StatusConflict, "no_media", "Choose a video from the library first.")
		}
		dur := media.Duration
		if dur <= 0 {
			dur = 1e9
		}
		now := NowMS()
		prior := Playback{Playing: ms.Room.playing, Position: ms.Room.position, AnchorAt: ms.Room.anchorAt, Revision: ms.Room.revision}
		curPos := PlaybackPosition(prior, now, dur)
		if cmd.Type == "play" && prior.Playing && !cmd.Restart && curPos < dur-0.5 {
			return nil
		}
		if cmd.Type == "pause" && !prior.Playing {
			return nil
		}
		nextPos := curPos
		if cmd.Type == "seek" {
			nextPos = math.Max(0, math.Min(cmd.Position, dur))
		} else if cmd.Type == "play" && (cmd.Restart || curPos >= dur-0.5) {
			nextPos = 0
		}
		playing := cmd.Type == "play" || (cmd.Type == "seek" && prior.Playing && nextPos < dur)
		anchorAt := now
		if cmd.Type == "play" {
			anchorAt = now + playLeadMS
		} else if playing && prior.AnchorAt > now {
			anchorAt = prior.AnchorAt
		}
		if _, err := s.db.ExecContext(ctx, `
			UPDATE rooms SET playing = ?, position = ?, anchor_at = ?, last_active_at = ?, revision = ? WHERE id = ?
		`, playing, nextPos, anchorAt, now, prior.Revision+1, ms.Room.id); err != nil {
			return err
		}
		moved = true
		if media.Kind != "youtube" {
			_, _ = s.db.ExecContext(ctx, `UPDATE media SET last_watched_at = ? WHERE id = ?`, now, media.ID)
		}
		s.saveProgressLocked(ctx, ms.Room.id, media.ID, nextPos, media.Duration, now)
		if cmd.Type == "pause" && !isHost {
			pausedBy = prior.Revision + 1
		}
		return nil
	})
	if err != nil || !moved {
		return err
	}
	if pausedBy != 0 {
		s.hub.SetPausedBy(ms.Room.id, ms.Member.ID, pausedBy)
	}
	s.hub.BroadcastState(ms.Room.id)
	return nil
}

// switchRoomMedia puts another video on screen, where the room last left it.
func (s *Store) switchRoomMedia(ctx context.Context, ms Membership, next MediaRecord, now int64) error {
	changed := false
	err := s.inRoom(ctx, ms, func(ms Membership) error {
		room := ms.Room
		if !s.isHostOrOwner(ms) {
			return newRoomError(http.StatusForbidden, "host_only", "Only the host can choose the video.")
		}
		if room.mediaID == next.ID {
			return nil
		}
		// Deleted while it was being picked.
		if _, ok := s.GetMediaRecord(ctx, next.ID); !ok {
			return newRoomError(http.StatusNotFound, "media_not_found", "That video is not in the library.")
		}
		if prev, ok := s.GetMediaRecord(ctx, room.mediaID); ok {
			prevDur := prev.Duration
			if prevDur <= 0 {
				prevDur = 1e9
			}
			pos := PlaybackPosition(Playback{Playing: room.playing, Position: room.position, AnchorAt: room.anchorAt}, now, prevDur)
			s.saveProgressLocked(ctx, room.id, prev.ID, pos, prev.Duration, now)
		}
		resumePos := s.savedProgress(ctx, room.id, next.ID, next.Duration)
		if _, err := s.db.ExecContext(ctx, `
			UPDATE rooms SET media_id = ?, playing = 0, position = ?, anchor_at = ?, last_active_at = ?, revision = revision + 1 WHERE id = ?
		`, next.ID, resumePos, now, now, room.id); err != nil {
			return err
		}
		changed = true
		if next.Kind != "youtube" {
			_, _ = s.db.ExecContext(ctx, `UPDATE media SET last_watched_at = ? WHERE id = ?`, now, next.ID)
		}
		return nil
	})
	if err == nil && changed {
		s.hub.BroadcastState(ms.Room.id)
	}
	return err
}

func (s *Store) notifyMediaChanged(ctx context.Context, mediaID string) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM rooms WHERE media_id = ?`, mediaID)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Err()
	rows.Close()
	for _, id := range ids {
		s.hub.BroadcastState(id)
	}
}

func (s *Store) reassignMissingMedia(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM rooms
		WHERE media_id IS NULL
		   OR (media_id NOT IN (SELECT id FROM media) AND media_id NOT IN (SELECT id FROM youtube_videos))
	`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Err()
	rows.Close()
	if len(ids) == 0 {
		return
	}
	fallback := s.defaultMediaID(ctx)
	var fbArg any
	if fallback != "" {
		fbArg = fallback
	}
	now := NowMS()
	s.writeMu.Lock()
	for _, id := range ids {
		_, _ = s.db.ExecContext(ctx, `
			UPDATE rooms SET media_id = ?, playing = 0, position = 0, anchor_at = ?, last_active_at = ?, revision = revision + 1 WHERE id = ?
		`, fbArg, now, now, id)
	}
	s.writeMu.Unlock()
	for _, id := range ids {
		s.hub.BroadcastState(id)
	}
}

// ---------- Admin & Lobby Operations ----------

// ListOwnedRooms returns rooms the caller created or belongs to (or all rooms for the owner).
func (s *Store) ListOwnedRooms(ctx context.Context, token string, isOwner bool) []OwnedRoom {
	var rows *sql.Rows
	var err error
	hash := ""
	if isOwner || validSessionToken(token) {
		_, hash = sessionKeyFor(token, isOwner) // the key members are stored under
	}
	if isOwner {
		rows, err = s.db.QueryContext(ctx, `
			SELECT r.id, r.playing, r.pin_hash, r.require_approval, r.control_mode, COALESCE(r.media_id, ''), COALESCE(r.owner_session_hash, ''),
			       (SELECT COUNT(*) FROM members m WHERE m.room_id = r.id AND m.approved = 1),
			       EXISTS (SELECT 1 FROM members m WHERE m.room_id = r.id AND m.session_hash = ?)
			FROM rooms r ORDER BY r.last_active_at DESC LIMIT 50
		`, hash)
	} else if hash != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT r.id, r.playing, r.pin_hash, r.require_approval, r.control_mode, COALESCE(r.media_id, ''), COALESCE(r.owner_session_hash, ''),
			       (SELECT COUNT(*) FROM members m WHERE m.room_id = r.id AND m.approved = 1),
			       EXISTS (SELECT 1 FROM members m WHERE m.room_id = r.id AND m.session_hash = ?)
			FROM rooms r
			WHERE r.owner_session_hash = ?
			   OR EXISTS (SELECT 1 FROM members m WHERE m.room_id = r.id AND m.session_hash = ?)
			ORDER BY r.last_active_at DESC LIMIT 20
		`, hash, hash, hash)
	} else {
		return nil
	}
	if err != nil {
		return nil
	}

	var out []OwnedRoom
	var media []string
	for rows.Next() {
		var (
			id, pinH, mode, mediaID, creator string
			playing, reqApp, people, member  int
		)
		if err := rows.Scan(&id, &playing, &pinH, &reqApp, &mode, &mediaID, &creator, &people, &member); err != nil {
			continue
		}
		media = append(media, mediaID)
		cm := ControlMode(mode)
		if !ValidControlMode(cm) {
			cm = ControlDefault
		}
		out = append(out, OwnedRoom{
			ID:     id,
			People: people,
			Online: s.hub.ConnectedCount(id),
			// Only who may close the room: a guest is listed here for joining one too.
			Owned:           isOwner || (hash != "" && creator == hash),
			Member:          member != 0,
			Playing:         playing != 0,
			HasPin:          pinH != "",
			RequireApproval: reqApp != 0,
			ControlMode:     cm,
		})
	}
	_ = rows.Err()
	rows.Close()
	// Only now: asking while the rows are open takes a second connection, and a few
	// lobbies at once would each hold one and wait for another, for ever.
	for i := range out {
		if rec, ok := s.GetMediaRecord(ctx, media[i]); ok {
			out[i].VideoTitle = rec.Title
		}
	}
	return out
}

// ApproveMember lets a waiting guest in. In a room nobody runs, as when its
// host has left, the guest becomes the host: otherwise nobody could press play.
func (s *Store) ApproveMember(ctx context.Context, roomID, memberID string) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE members SET approved = 1 WHERE room_id = ? AND id = ?`, roomID, memberID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return newRoomError(http.StatusNotFound, "no_member", "Guest not found.")
		}
		_, err = tx.ExecContext(ctx, `UPDATE rooms SET host_id = ? WHERE id = ? AND host_id = ''`, memberID, roomID)
		return err
	})
	if err != nil {
		return err
	}
	s.hub.PublishJSON(roomID, "approved", map[string]any{"memberId": memberID}, memberID)
	s.hub.BroadcastState(roomID)
	return nil
}

// AllowBack lets someone the host removed come in again, or with no banID everyone.
func (s *Store) AllowBack(ctx context.Context, roomID, banID string) error {
	if _, err := s.exec(ctx, `DELETE FROM room_bans WHERE room_id = ? AND (id = ? OR ? = '')`, roomID, banID, banID); err != nil {
		return err
	}
	s.hub.BroadcastState(roomID)
	return nil
}

// TransferHost makes memberID the host of roomID. They have to be in the room at
// that very moment, or it would be left to someone who isn't there.
func (s *Store) TransferHost(ctx context.Context, roomID, memberID string) error {
	res, err := s.exec(ctx, `
		UPDATE rooms SET host_id = ?1, last_active_at = ?2
		WHERE id = ?3 AND EXISTS (SELECT 1 FROM members WHERE room_id = ?3 AND id = ?1 AND approved = 1)
	`, memberID, NowMS(), roomID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, ok := s.getRoomRow(ctx, roomID); !ok {
			return newRoomError(http.StatusNotFound, "room_not_found", "Room not found.")
		}
		return newRoomError(http.StatusNotFound, "no_member", "Member not found in room.")
	}
	s.hub.BroadcastState(roomID)
	return nil
}

// nextHost picks who runs a room after its host: the site's owner if they are in
// it, else whoever has been in it longest of those connected, else of them all.
func (s *Store) nextHost(ctx context.Context, tx *sql.Tx, roomID string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, session_hash FROM members WHERE room_id = ? AND approved = 1 ORDER BY rowid ASC`, roomID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	best, rank := "", 0
	for rows.Next() {
		var id, session string
		if err := rows.Scan(&id, &session); err != nil {
			return "", err
		}
		r := 1
		if session == hashSecret(ownerSessionKey) {
			r = 3
		} else if s.hub.IsOnline(id) {
			r = 2
		}
		if r > rank {
			best, rank = id, r
		}
	}
	return best, rows.Err()
}

// KickMember removes memberID from roomID (or handles voluntary leave when byChoice is true).
// Someone removed can't come back until the host allows it; someone turned away
// at the door can knock again after a while.
func (s *Store) KickMember(ctx context.Context, roomID, memberID string, byChoice bool) error {
	now := NowMS()
	var empty, wasIn, creatorKnown bool
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var hostID, creator string
		if err := tx.QueryRowContext(ctx, `SELECT host_id, COALESCE(owner_session_hash, '') FROM rooms WHERE id = ?`, roomID).Scan(&hostID, &creator); err != nil {
			return newRoomError(http.StatusNotFound, "room_not_found", "Room not found.")
		}
		creatorKnown = creator != ""
		var session, name, addrHash string
		if err := tx.QueryRowContext(ctx, `SELECT approved, session_hash, name, addr_hash FROM members WHERE room_id = ? AND id = ?`, roomID, memberID).Scan(&wasIn, &session, &name, &addrHash); err != nil {
			return newRoomError(http.StatusNotFound, "no_member", "Member not found.")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM members WHERE room_id = ? AND id = ?`, roomID, memberID); err != nil {
			return err
		}
		if !byChoice && session != hashSecret(ownerSessionKey) {
			until := int64(0)
			if !wasIn {
				until = now + deniedWaitMS
			}
			if err := ban(ctx, tx, roomID, session, name, addrHash, now, until); err != nil {
				return err
			}
		}
		next, err := s.nextHost(ctx, tx, roomID)
		if err != nil {
			return err
		}
		empty = next == ""
		switch {
		case !empty && hostID == memberID:
			_, err = tx.ExecContext(ctx, `UPDATE rooms SET host_id = ?, last_active_at = ? WHERE id = ?`, next, now, roomID)
		case empty && byChoice && creatorKnown:
			// The last one out stops the film where it is.
			var pos float64
			if pos, err = positionNow(ctx, tx, roomID, now); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE rooms SET host_id = '', playing = 0, position = ?, anchor_at = ?, last_active_at = ?, revision = revision + 1 WHERE id = ?`, pos, now, now, roomID)
		}
		return err
	})
	if err != nil {
		return err
	}

	// Turning away a guest at the door changes nothing for the room, even while
	// everybody else is out.
	closed := wasIn && empty && (!byChoice || !creatorKnown)
	s.hub.PublishJSON(roomID, "kick", map[string]any{
		"memberId": memberID,
		"left":     byChoice,
		"denied":   !byChoice && !wasIn,
		"last":     closed,
	}, memberID)
	s.hub.ForgetMember(roomID, memberID)
	if closed {
		_ = s.CloseRoom(ctx, roomID)
	} else {
		s.hub.BroadcastState(roomID)
	}
	return nil
}

// positionNow is how far a room's video has got.
func positionNow(ctx context.Context, tx *sql.Tx, roomID string, now int64) (float64, error) {
	var p Playback
	var dur float64
	err := tx.QueryRowContext(ctx, `
		SELECT r.playing, r.position, r.anchor_at, COALESCE(m.duration, y.duration, 0)
		FROM rooms r LEFT JOIN media m ON m.id = r.media_id LEFT JOIN youtube_videos y ON y.id = r.media_id
		WHERE r.id = ?
	`, roomID).Scan(&p.Playing, &p.Position, &p.AnchorAt, &dur)
	return PlaybackPosition(p, now, dur), err
}

// CloseRoom terminates a room, notifies all connected viewers, and deletes its rows.
func (s *Store) CloseRoom(ctx context.Context, roomID string) error {
	s.writeMu.Lock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM rooms WHERE id = ?`, roomID)
	s.writeMu.Unlock()
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return newRoomError(http.StatusNotFound, "room_not_found", "Room not found.")
	}
	s.hub.PublishJSON(roomID, "closed", map[string]any{"roomId": roomID}, "")
	s.hub.ForgetRoom(roomID)
	s.pins.forgetRoom(roomID)
	return nil
}

// CloseRoomIfAllowed closes a room if requester is owner or room creator.
func (s *Store) CloseRoomIfAllowed(ctx context.Context, roomID, token string, isOwner bool) error {
	if isOwner {
		return s.CloseRoom(ctx, roomID)
	}
	room, ok := s.getRoomRow(ctx, roomID)
	if !ok {
		return newRoomError(http.StatusNotFound, "room_not_found", "Room not found.")
	}
	if !validSessionToken(token) || room.ownerSessionHash != hashSecret(token) {
		return newRoomError(http.StatusForbidden, "not_owner", "Only the room creator can close this room.")
	}
	return s.CloseRoom(ctx, roomID)
}

// CloseAllRooms closes every active room.
func (s *Store) CloseAllRooms(ctx context.Context) int {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM rooms`)
	if err != nil {
		return 0
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Err()
	rows.Close()
	closed := 0
	for _, id := range ids {
		if s.CloseRoom(ctx, id) == nil {
			closed++
		}
	}
	return closed
}

// PruneStaleRooms closes empty or idle rooms with zero live SSE connections.
func (s *Store) PruneStaleRooms(ctx context.Context, nowMS int64) int {
	cfg := s.RetentionConfig(ctx)
	if cfg.EmptyHours <= 0 && cfg.IdleHours <= 0 {
		return 0
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.last_active_at, r.anchor_at,
		       (SELECT COUNT(*) FROM members m WHERE m.room_id = r.id)
		FROM rooms r
	`)
	if err != nil {
		return 0
	}
	type cand struct {
		id         string
		lastActive int64
		people     int
	}
	var list []cand
	for rows.Next() {
		var id string
		var la, aa int64
		var people int
		if rows.Scan(&id, &la, &aa, &people) == nil {
			if aa > la {
				la = aa
			}
			list = append(list, cand{id: id, lastActive: la, people: people})
		}
	}
	_ = rows.Err()
	rows.Close()

	closed := 0
	for _, c := range list {
		if s.hub.HasListeners(c.id) {
			continue
		}
		idleMS := max(int64(0), nowMS-c.lastActive)
		emptyStale := cfg.EmptyHours > 0 && c.people == 0 && idleMS >= int64(cfg.EmptyHours)*3_600_000
		idleStale := cfg.IdleHours > 0 && idleMS >= int64(cfg.IdleHours)*3_600_000
		if emptyStale || idleStale {
			if s.CloseRoom(ctx, c.id) == nil {
				closed++
			}
		}
	}
	return closed
}

// ListAdminRooms returns detailed room rows for /watch/admin.
func (s *Store) ListAdminRooms(ctx context.Context) []AdminRoom {
	now := NowMS()
	cfg := s.RetentionConfig(ctx)
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM rooms ORDER BY last_active_at DESC LIMIT 200`)
	if err != nil {
		return nil
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Err()
	rows.Close()

	out := make([]AdminRoom, 0, len(ids))
	for _, id := range ids {
		room, ok := s.getRoomRow(ctx, id)
		if !ok {
			continue
		}
		approved, pending := s.listMembers(ctx, id, room.mediaID)
		allMembers := make([]AdminMember, 0, len(approved)+len(pending))
		for _, m := range approved {
			allMembers = append(allMembers, AdminMember{
				ID: m.ID, Name: m.Name, Host: m.ID == room.hostID, Online: m.Online, Approved: true,
			})
		}
		for _, m := range pending {
			allMembers = append(allMembers, AdminMember{
				ID: m.ID, Name: m.Name, Host: false, Online: m.Online, Approved: false,
			})
		}
		var videoTitle string
		var dur, pos float64
		if rec, ok := s.GetMediaRecord(ctx, room.mediaID); ok {
			videoTitle = rec.Title
			dur = rec.Duration
			pos = PlaybackPosition(Playback{
				Playing: room.playing, Position: room.position, AnchorAt: room.anchorAt, Revision: room.revision,
			}, now, dur)
		}
		lastAct := max(room.lastActiveAt, room.anchorAt)
		idleMS := max(int64(0), now-lastAct)
		live := s.hub.HasListeners(id)
		stale := !live && ((cfg.EmptyHours > 0 && len(allMembers) == 0 && idleMS >= int64(cfg.EmptyHours)*3_600_000) ||
			(cfg.IdleHours > 0 && idleMS >= int64(cfg.IdleHours)*3_600_000))
		out = append(out, AdminRoom{
			ID:              id,
			Custom:          !IsRandomRoomID(id),
			HostID:          room.hostID,
			ControlMode:     room.controlMode,
			HasPin:          room.pinHash != "",
			RequireApproval: room.requireApproval,
			Video:           videoTitle,
			Playing:         room.playing,
			Position:        pos,
			Duration:        dur,
			LastActiveAt:    lastAct,
			Empty:           len(allMembers) == 0,
			Stale:           stale,
			Members:         allMembers,
			Removed:         s.listBans(ctx, id),
		})
	}
	return out
}

// LibraryPayload builds the library view for a room (including per-room bookmarks).
func (s *Store) LibraryPayload(ctx context.Context, roomID string) LibraryPayload {
	recs := s.ListMediaRecords(ctx)
	items := make([]MediaInfo, 0, len(recs))
	for _, r := range recs {
		items = append(items, s.toMediaInfo(ctx, r, roomID))
	}
	return LibraryPayload{
		Items:      items,
		UsedBytes:  s.MediaUsedBytes(),
		QuotaBytes: s.QuotaBytes(),
		MaxUpload:  s.MaxUploadBytes(),
		HasGlimmer: s.HasEnricher(),
	}
}

// AdminState returns the full snapshot for /watch/admin.
func (s *Store) AdminState(ctx context.Context) AdminState {
	recs := s.ListMediaRecords(ctx)
	media := make([]MediaInfo, 0, len(recs))
	for _, r := range recs {
		media = append(media, s.toMediaInfo(ctx, r, ""))
	}
	return AdminState{
		SiteLocked: s.SiteLocked(ctx),
		Rooms:      s.ListAdminRooms(ctx),
		Media:      media,
		UsedBytes:  s.MediaUsedBytes(),
		QuotaBytes: s.QuotaBytes(),
		QuotaGB:    s.QuotaGB(),
		Retention:  s.RetentionConfig(ctx),
		HasGlimmer: s.HasEnricher(),
		ServerTime: NowMS(),
	}
}

func (s *Store) mediaCount(ctx context.Context) (n int) {
	_ = s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM media) + (SELECT COUNT(*) FROM youtube_videos)`).Scan(&n)
	return n
}

// Summary returns compact live metrics for the /hub Workspace dashboard.
func (s *Store) Summary(ctx context.Context) Summary {
	var roomsCount int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rooms`).Scan(&roomsCount)
	return Summary{
		SiteLocked:    s.SiteLocked(ctx),
		ActiveRooms:   roomsCount,
		ActiveViewers: s.hub.TotalOnlineViewers(),
		MediaCount:    s.mediaCount(ctx),
		UsedBytes:     s.MediaUsedBytes(),
		QuotaBytes:    s.QuotaBytes(),
	}
}

// StartSweeper periodically checkpoints playing rooms, sweeps hub telemetry, and prunes stale rooms.
func (s *Store) StartSweeper(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	lastPrune := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := NowMS()
			s.hub.Sweep(now)
			s.pins.sweep(now)
			for _, roomID := range s.hub.ActiveRoomIDs() {
				if room, ok := s.getRoomRow(ctx, roomID); ok && room.playing && room.mediaID != "" {
					if rec, ok := s.GetMediaRecord(ctx, room.mediaID); ok {
						pos := PlaybackPosition(Playback{
							Playing: true, Position: room.position, AnchorAt: room.anchorAt, Revision: room.revision,
						}, now, rec.Duration)
						s.saveProgress(ctx, roomID, rec.ID, pos, rec.Duration, now)
					}
				}
			}
			if time.Since(lastPrune) >= 10*time.Minute {
				lastPrune = time.Now()
				s.cleanStaleIncoming()
				s.PruneStaleRooms(ctx, now)
			}
		}
	}
}
