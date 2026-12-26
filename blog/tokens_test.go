//go:build !js || !wasm

package blog

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAPITokensLifecycle(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	if _, _, err := s.CreateToken(ctx, "   ", []string{ScopeJobsMCP}, 0); !errors.Is(err, ErrInvalidTokenName) {
		t.Fatalf("empty name: %v", err)
	}
	if _, _, err := s.CreateToken(ctx, "bad", nil, 0); !errors.Is(err, ErrInvalidTokenScope) {
		t.Fatalf("empty scopes: %v", err)
	}
	if _, _, err := s.CreateToken(ctx, "bad", []string{"root:all"}, 0); !errors.Is(err, ErrInvalidTokenScope) {
		t.Fatalf("unknown scope: %v", err)
	}
	if _, _, err := s.CreateToken(ctx, "bad", []string{ScopeJobsMCP}, -time.Second); !errors.Is(err, ErrInvalidTokenTTL) {
		t.Fatalf("negative ttl: %v", err)
	}

	raw, info, err := s.CreateToken(ctx, "  Claude MCP  ", []string{ScopeWatchUpload, ScopeJobsMCP, ScopeJobsMCP}, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, TokenPrefix) || len(raw) < len(TokenPrefix)+40 {
		t.Fatalf("unexpected raw token format: %q", raw)
	}
	if info.Name != "Claude MCP" || info.Prefix != raw[:len(TokenPrefix)+8] {
		t.Fatalf("unexpected info: %+v", info)
	}
	if !slices.Equal(info.Scopes, []string{ScopeJobsMCP, ScopeWatchUpload}) {
		t.Fatalf("scopes not normalized: %v", info.Scopes)
	}
	if !info.LastUsedAt.IsZero() || info.ExpiresAt.Sub(now) != 30*24*time.Hour {
		t.Fatalf("timestamps: %+v", info)
	}

	// Database stores only the hash, never the raw secret.
	var storedHash []byte
	if err := s.db.QueryRowContext(ctx, `SELECT token_hash FROM api_tokens WHERE id = ?`, info.ID).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if string(storedHash) == raw || len(storedHash) != 32 {
		t.Fatalf("token hash invalid len=%d", len(storedHash))
	}

	// Verify succeeds for either allowed scope and updates last_used_at.
	got, ok, err := s.VerifyToken(ctx, raw, ScopeJobsMCP)
	if err != nil || !ok || got.ID != info.ID || got.LastUsedAt.IsZero() {
		t.Fatalf("verify valid: got=%+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := s.VerifyToken(ctx, raw, "unknown:scope"); err != nil || ok {
		t.Fatalf("verify wrong scope: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.VerifyToken(ctx, "ec_tok_wrong", ScopeJobsMCP); err != nil || ok {
		t.Fatalf("verify wrong token: ok=%v err=%v", ok, err)
	}

	// Token with a single scope denies the other scope.
	raw2, info2, err := s.CreateToken(ctx, "Uploader", []string{ScopeWatchUpload}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.VerifyToken(ctx, raw2, ScopeJobsMCP); err != nil || ok {
		t.Fatalf("single-scope token crossed scope: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.VerifyToken(ctx, raw2, ScopeWatchUpload); err != nil || !ok {
		t.Fatalf("single-scope token rejected own scope: ok=%v err=%v", ok, err)
	}

	// List returns newest first.
	list, err := s.ListTokens(ctx)
	if err != nil || len(list) != 2 || list[0].ID != info2.ID || list[1].ID != info.ID {
		t.Fatalf("list: %+v err=%v", list, err)
	}

	// Expiry rejects the first token while the never-expiring second still works.
	now = now.Add(31 * 24 * time.Hour)
	if _, ok, err := s.VerifyToken(ctx, raw, ScopeJobsMCP); err != nil || ok {
		t.Fatalf("expired token accepted: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.VerifyToken(ctx, raw2, ScopeWatchUpload); err != nil || !ok {
		t.Fatalf("never-expiring token rejected: ok=%v err=%v", ok, err)
	}

	// Revoke removes the token.
	if err := s.RevokeToken(ctx, info2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeToken(ctx, info2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double revoke: %v", err)
	}
	if _, ok, err := s.VerifyToken(ctx, raw2, ScopeWatchUpload); err != nil || ok {
		t.Fatalf("revoked token accepted: ok=%v err=%v", ok, err)
	}
}

func TestRecentSignInsAndVerifyOwnerPassword(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	// No author yet.
	if ok, err := s.VerifyOwnerPassword(ctx, "correct horse battery staple"); err != nil || ok {
		t.Fatalf("no author verify: ok=%v err=%v", ok, err)
	}

	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAuthor(ctx, hash, secret); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.VerifyOwnerPassword(ctx, "wrong-password-123"); err != nil || ok {
		t.Fatalf("wrong password accepted: ok=%v err=%v", ok, err)
	}
	if ok, err := s.VerifyOwnerPassword(ctx, "correct horse battery staple"); err != nil || !ok {
		t.Fatalf("correct password rejected: ok=%v err=%v", ok, err)
	}

	s.noteSignIn(ctx, false, "Agent-1")
	now = now.Add(time.Minute)
	s.noteSignIn(ctx, true, "Agent-2")
	now = now.Add(time.Minute)
	s.noteSignIn(ctx, true, "Agent-3")

	recs, err := s.RecentSignIns(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].Agent != "Agent-3" || !recs[0].OK || recs[1].Agent != "Agent-2" {
		t.Fatalf("unexpected sign-ins: %+v", recs)
	}
}
