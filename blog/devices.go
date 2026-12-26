//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"
)

// A trusted device is a browser where a sign-in with a code asked not to be
// asked for the next one, for TrustTTL. It holds a random cookie value; the
// database holds its hash. The cookie opens nothing by itself: it stands in
// for the code, never for the password.

// TrustedDeviceInfo is a trusted device as the owner sees it.
type TrustedDeviceInfo struct {
	ID         int64
	Agent      string // what the browser calls itself
	CreatedAt  time.Time
	LastUsedAt time.Time // the last sign-in
	ExpiresAt  time.Time // fixed when it was trusted
	Current    bool      // the one that asks
}

const deviceCols = `id, token_hash, agent, created_at, last_used_at, expires_at`

func scanDevice(row interface{ Scan(...any) error }, current []byte) (TrustedDeviceInfo, error) {
	var d TrustedDeviceInfo
	var hash []byte
	var made, used, until int64
	if err := row.Scan(&d.ID, &hash, &d.Agent, &made, &used, &until); err != nil {
		return TrustedDeviceInfo{}, err
	}
	d.CreatedAt, d.LastUsedAt, d.ExpiresAt = time.Unix(made, 0).UTC(), time.Unix(used, 0).UTC(), time.Unix(until, 0).UTC()
	d.Current = bytes.Equal(hash, current)
	return d, nil
}

// TrustedDevice reports whether a cookie value is a device that is still
// trusted. It drops those that no longer are.
func (s *Store) TrustedDevice(ctx context.Context, token string) (TrustedDeviceInfo, bool, error) {
	if token == "" || len(token) > 64 {
		return TrustedDeviceInfo{}, false, nil
	}
	now := s.now().Unix()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM trusted_devices WHERE expires_at <= ?`, now)
	hash := tokenHash(token)
	d, err := scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM trusted_devices WHERE token_hash = ? AND expires_at > ?`, hash, now), hash)
	if errors.Is(err, sql.ErrNoRows) {
		return TrustedDeviceInfo{}, false, nil
	}
	return d, err == nil, err
}

// ListTrustedDevices are the devices that are still trusted, the one with
// this cookie value and then the last used first.
func (s *Store) ListTrustedDevices(ctx context.Context, currentDeviceToken string) ([]TrustedDeviceInfo, error) {
	current := tokenHash(currentDeviceToken)
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM trusted_devices WHERE expires_at > ? ORDER BY token_hash = ? DESC, last_used_at DESC, id DESC`, s.now().Unix(), current)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrustedDeviceInfo
	for rows.Next() {
		d, err := scanDevice(rows, current)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeTrustedDevice forgets a device and ends the sessions that began on
// it, so that nothing it holds opens anything.
func (s *Store) RevokeTrustedDevice(ctx context.Context, id int64) error {
	return s.revoke(ctx, `id = ?`, id)
}

// RevokeAllTrustedDevices forgets every device and ends their sessions.
func (s *Store) RevokeAllTrustedDevices(ctx context.Context) error {
	return s.revoke(ctx, `1 = 1`)
}

// ForgetTrustedDevice revokes the device with this cookie value, for the
// browser that holds it, signed in or not.
func (s *Store) ForgetTrustedDevice(ctx context.Context, token string) error {
	if token == "" || len(token) > 64 {
		return nil
	}
	return s.revoke(ctx, `token_hash = ?`, tokenHash(token))
}

func (s *Store) revoke(ctx context.Context, where string, args ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := revokeDevices(ctx, tx, where, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// revokeDevices forgets the devices that where picks, and ends their
// sessions. where is ours, never a visitor's.
func revokeDevices(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE device_id IN (SELECT id FROM trusted_devices WHERE `+where+`)`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM trusted_devices WHERE `+where, args...)
	return err
}

// DetachSession makes a session that began on a trusted device an ordinary
// one, counted from now, so that its owner can revoke the device that they
// are using and still be there. With an id of 0 it is whichever device.
// It reports whether the session was one of those.
func (s *Store) DetachSession(ctx context.Context, token string, id int64) (bool, error) {
	now := s.now()
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET device_id = 0, idle_seconds = ?, seen_at = ?, expires_at = MIN(expires_at, ?)
		WHERE id_hash = ? AND device_id != 0 AND (? = 0 OR device_id = ?)`,
		int64(sessionIdle/time.Second), now.Unix(), now.Add(sessionTTL).Unix(), tokenHash(token), id, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
