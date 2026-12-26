//go:build !js || !wasm

package blog

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// TokenPrefix starts every minted API token so scanners and middleware can
	// recognize it immediately.
	TokenPrefix = "ec_tok_"

	// Allowed scoped owner API token permissions.
	ScopeJobsMCP     = "jobs:mcp"
	ScopeWatchUpload = "watch:upload"

	maxTokenNameLen = 120
	maxRawTokenLen  = 256
	// lastUsedThrottle avoids a WAL write on every back-to-back request.
	lastUsedThrottle = 30
)

var (
	// ErrInvalidTokenName is returned when a token name is blank or too long.
	ErrInvalidTokenName = errors.New("blog: token name is required")
	// ErrInvalidTokenScope is returned when no scopes or an unknown scope is given.
	ErrInvalidTokenScope = errors.New("blog: invalid token scope")
	// ErrInvalidTokenTTL is returned when a negative TTL is requested.
	ErrInvalidTokenTTL = errors.New("blog: token expiration cannot be negative")

	allowedTokenScopes = map[string]bool{
		ScopeJobsMCP:     true,
		ScopeWatchUpload: true,
	}
)

// AllowedTokenScopes returns the supported API token scopes in sorted order.
func AllowedTokenScopes() []string {
	return []string{ScopeJobsMCP, ScopeWatchUpload}
}

// TokenInfo describes a scoped API token without ever exposing its secret or hash.
type TokenInfo struct {
	ID         int64
	Name       string
	Prefix     string
	Scopes     []string
	CreatedAt  time.Time
	LastUsedAt time.Time // zero if never used
	ExpiresAt  time.Time // zero if it never expires
}

// SignInRecord is one recorded owner sign-in attempt.
type SignInRecord struct {
	At    time.Time
	OK    bool
	Agent string
}

func normalizeTokenScopes(scopes []string) ([]string, error) {
	seen := make(map[string]bool, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !allowedTokenScopes[s] {
			return nil, fmt.Errorf("%w: %q", ErrInvalidTokenScope, s)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalidTokenScope
	}
	slices.Sort(out)
	return out, nil
}

func splitTokenScopes(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func scanTokenInfo(row interface{ Scan(...any) error }) (TokenInfo, error) {
	var info TokenInfo
	var scopes string
	var created, lastUsed, expires int64
	if err := row.Scan(&info.ID, &info.Name, &info.Prefix, &scopes, &created, &lastUsed, &expires); err != nil {
		return TokenInfo{}, err
	}
	info.Scopes = splitTokenScopes(scopes)
	info.CreatedAt = time.Unix(created, 0).UTC()
	if lastUsed > 0 {
		info.LastUsedAt = time.Unix(lastUsed, 0).UTC()
	}
	if expires > 0 {
		info.ExpiresAt = time.Unix(expires, 0).UTC()
	}
	return info, nil
}

// CreateToken mints a new scoped API token, stores only its SHA-256 hash, and
// returns the raw token once alongside its metadata. A zero ttl never expires.
func (s *Store) CreateToken(ctx context.Context, name string, scopes []string, ttl time.Duration) (string, TokenInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxTokenNameLen {
		return "", TokenInfo{}, ErrInvalidTokenName
	}
	normScopes, err := normalizeTokenScopes(scopes)
	if err != nil {
		return "", TokenInfo{}, err
	}
	if ttl < 0 {
		return "", TokenInfo{}, ErrInvalidTokenTTL
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", TokenInfo{}, err
	}
	raw := TokenPrefix + base64.RawURLEncoding.EncodeToString(secret)
	prefix := raw[:len(TokenPrefix)+8]
	now := s.now().UTC()
	var expires int64
	if ttl > 0 {
		expires = now.Add(ttl).Unix()
	}
	joined := strings.Join(normScopes, ",")
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_tokens (name, prefix, token_hash, scopes, created_at, last_used_at, expires_at)
		VALUES (?, ?, ?, ?, ?, 0, ?)`, name, prefix, tokenHash(raw), joined, now.Unix(), expires)
	if err != nil {
		return "", TokenInfo{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", TokenInfo{}, err
	}
	info := TokenInfo{
		ID:        id,
		Name:      name,
		Prefix:    prefix,
		Scopes:    normScopes,
		CreatedAt: time.Unix(now.Unix(), 0).UTC(),
	}
	if expires > 0 {
		info.ExpiresAt = time.Unix(expires, 0).UTC()
	}
	return raw, info, nil
}

// ListTokens returns metadata for all API tokens, newest first, without hashes.
func (s *Store) ListTokens(ctx context.Context) ([]TokenInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, prefix, scopes, created_at, last_used_at, expires_at
		FROM api_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TokenInfo
	for rows.Next() {
		info, err := scanTokenInfo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

// RevokeToken deletes the API token with the given id.
func (s *Store) RevokeToken(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// VerifyToken checks raw against stored SHA-256 hashes, enforces expiry and
// requiredScope (if non-empty), and updates last_used_at (throttled).
func (s *Store) VerifyToken(ctx context.Context, raw string, requiredScope string) (TokenInfo, bool, error) {
	if !strings.HasPrefix(raw, TokenPrefix) || len(raw) > maxRawTokenLen {
		return TokenInfo{}, false, nil
	}
	sum := tokenHash(raw)
	var info TokenInfo
	var storedHash []byte
	var scopes string
	var created, lastUsed, expires int64
	err := s.db.QueryRowContext(ctx, `SELECT id, name, prefix, token_hash, scopes, created_at, last_used_at, expires_at
		FROM api_tokens WHERE token_hash = ?`, sum).Scan(
		&info.ID, &info.Name, &info.Prefix, &storedHash, &scopes, &created, &lastUsed, &expires,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return TokenInfo{}, false, nil
	}
	if err != nil {
		return TokenInfo{}, false, err
	}
	if subtle.ConstantTimeCompare(storedHash, sum) != 1 {
		return TokenInfo{}, false, nil
	}
	now := s.now().UTC().Unix()
	if expires > 0 && expires <= now {
		return TokenInfo{}, false, nil
	}
	info.Scopes = splitTokenScopes(scopes)
	if requiredScope != "" && !slices.Contains(info.Scopes, requiredScope) {
		return TokenInfo{}, false, nil
	}
	info.CreatedAt = time.Unix(created, 0).UTC()
	if expires > 0 {
		info.ExpiresAt = time.Unix(expires, 0).UTC()
	}
	if now-lastUsed >= lastUsedThrottle {
		if _, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, now, info.ID); err != nil {
			return TokenInfo{}, false, err
		}
		lastUsed = now
	}
	if lastUsed > 0 {
		info.LastUsedAt = time.Unix(lastUsed, 0).UTC()
	}
	return info, true, nil
}

// RecentSignIns returns up to limit recent sign-in attempts, latest first.
func (s *Store) RecentSignIns(ctx context.Context, limit int) ([]SignInRecord, error) {
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT at, ok, agent FROM sign_ins ORDER BY rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SignInRecord
	for rows.Next() {
		var r SignInRecord
		var at int64
		if err := rows.Scan(&at, &r.OK, &r.Agent); err != nil {
			return nil, err
		}
		r.At = time.Unix(at, 0).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// VerifyOwnerPassword checks pw against the stored owner Argon2id hash using
// the shared hashGate concurrency limiter.
func (s *Store) VerifyOwnerPassword(ctx context.Context, pw string) (bool, error) {
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM author WHERE id = 1`).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = checkPasswordCtx(ctx, dummyHash(), pw)
		return false, err
	}
	if err != nil {
		return false, err
	}
	return checkPasswordCtx(ctx, hash, pw)
}
