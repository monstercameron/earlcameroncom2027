//go:build (!js || !wasm) && fwdev && !production

package blog

import "context"

// DevSession creates a real session in the sessions table and records it in
// sign_ins without verifying a password or TOTP code. It works even before an
// author row exists in blog.db.
//
// This file is compiled only with -tags=fwdev and without -tags=production.
func (s *Store) DevSession(ctx context.Context, label string) (string, error) {
	if label == "" {
		label = "dev-bypass"
	}
	s.noteSignIn(ctx, true, label)
	return s.StartSession(ctx, label)
}
