//go:build !js || !wasm

package watch

import (
	"context"
	"database/sql"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Who may come in: how often a PIN can be guessed, who was sent away, and which
// names are free.

const (
	pinWindowMS = 5 * 60 * 1000
	// pinTries is how many wrong PINs one address may give one room in a window.
	// A few typos are far from it, and a guesser gets nowhere: about 1,700 tries a
	// day against four digits.
	pinTries = 6
	// pinTriesAnyRoom stops one address from trying its luck in room after room.
	pinTriesAnyRoom = 24
	// A room under attack from many addresses gives each of them fewer tries. It is
	// never closed to everyone: that would let a stranger lock the guests out.
	pinRoomAlarm    = 60
	pinTriesAlarmed = 3
	pinMaxKeys      = 20_000

	// deniedWaitMS is how long someone turned away at the door waits before they
	// can knock again. Someone removed from the room stays out until the host
	// allows them back.
	deniedWaitMS = 2 * 60 * 1000
	maxRoomBans  = 100
)

// pinGuard counts wrong PINs in a sliding window.
type pinGuard struct {
	mu    sync.Mutex
	wrong map[string][]int64 // when, oldest first
}

func newPinGuard() *pinGuard { return &pinGuard{wrong: make(map[string][]int64)} }

func pinKeys(roomID, addr string) (both, anyRoom, room string) {
	return "b|" + roomID + "|" + addr, "a|" + addr, "r|" + roomID
}

// recent drops what has left the window. The caller holds the lock.
func (g *pinGuard) recent(key string, now int64) []int64 {
	times := g.wrong[key]
	i := 0
	for i < len(times) && now-times[i] >= pinWindowMS {
		i++
	}
	if i == len(times) {
		delete(g.wrong, key)
		return nil
	}
	if i > 0 {
		times = append(times[:0], times[i:]...)
		g.wrong[key] = times
	}
	return times
}

// wait is how many milliseconds addr has to wait before it may try roomID's PIN
// again, or 0.
func (g *pinGuard) wait(roomID, addr string, now int64) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	both, anyRoom, room := pinKeys(roomID, addr)
	limit := pinTries
	if len(g.recent(room, now)) >= pinRoomAlarm {
		limit = pinTriesAlarmed
	}
	left := int64(0)
	for _, c := range []struct {
		key string
		max int
	}{{both, limit}, {anyRoom, pinTriesAnyRoom}} {
		if times := g.recent(c.key, now); len(times) >= c.max {
			left = max(left, times[len(times)-c.max]+pinWindowMS-now)
		}
	}
	return left
}

func (g *pinGuard) fail(roomID, addr string, now int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.wrong) >= pinMaxKeys {
		for key := range g.wrong {
			g.recent(key, now)
		}
	}
	both, anyRoom, room := pinKeys(roomID, addr)
	for _, key := range []string{both, anyRoom, room} {
		times := g.recent(key, now)
		if len(times) >= pinRoomAlarm { // more than any limit asks about
			times = append(times[:0], times[1:]...)
		}
		g.wrong[key] = append(times, now)
	}
}

// pass forgets the typos of someone who got it right.
func (g *pinGuard) pass(roomID, addr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	both, _, _ := pinKeys(roomID, addr)
	delete(g.wrong, both)
}

// forgetRoom starts over, for a room that has closed or has a new PIN.
func (g *pinGuard) forgetRoom(roomID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key := range g.wrong {
		if key == "r|"+roomID || strings.HasPrefix(key, "b|"+roomID+"|") {
			delete(g.wrong, key)
		}
	}
}

func (g *pinGuard) sweep(now int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key := range g.wrong {
		g.recent(key, now)
	}
}

// ClientAddr is the address a request came from. What a proxy says of it counts
// only when the proxy is ours, on this machine or its private network: anyone
// else could write whatever they like. An IPv6 address stands for its /64, all
// of which one household or phone may use.
func ClientAddr(r *http.Request) string {
	var addr netip.Addr
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		addr = ap.Addr().Unmap()
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		said := r.Header.Get("X-Real-IP")
		if said == "" {
			// The last entry is our proxy's; those before it are the caller's own words.
			all := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
			said = all[strings.LastIndexByte(all, ',')+1:]
		}
		if a, err := netip.ParseAddr(strings.TrimSpace(said)); err == nil {
			addr = a.Unmap()
		}
	}
	if !addr.IsValid() {
		return ""
	}
	addr = addr.WithZone("")
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

// addrHash is what the database keeps of an address: enough to know it again,
// salted so that it can't be read back.
func (s *Store) addrHash(addr string) string {
	if addr == "" {
		return ""
	}
	return hashSecret("ec-watch-addr:" + s.addrSalt + ":" + addr)[:32]
}

// loadAddrSalt reads this installation's salt, making one the first time.
func (s *Store) loadAddrSalt(ctx context.Context) error {
	if v, ok := s.getSetting(ctx, "addr_salt"); ok && v != "" {
		s.addrSalt = v
		return nil
	}
	s.addrSalt = newToken(24)
	return s.setSetting(ctx, "addr_salt", s.addrSalt)
}

// cleanDisplayName tidies a name: no line breaks, and none of the marks that
// can't be seen but turn the text around them.
func cleanDisplayName(raw string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '\u200d': // joins emoji
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, strings.ToValidUTF8(raw, ""))
	name = strings.Join(strings.Fields(name), " ")
	if nameKey(name) == "" {
		return ""
	}
	if r := []rune(name); len(r) > 32 {
		name = strings.TrimSpace(string(r[:32]))
	}
	return name
}

// nameKey is the same for names people would take for one another: letter case,
// spacing, wide letters and what can't be seen make no difference.
func nameKey(name string) string {
	folded := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || (r >= 0xFE00 && r <= 0xFE0F) || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, norm.NFKC.String(name))
	return strings.Join(strings.Fields(strings.ToLower(folded)), " ")
}

// nameTaken says whether someone else in the room goes by name.
func nameTaken(ctx context.Context, tx *sql.Tx, roomID, memberID, name string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM members WHERE room_id = ?`, roomID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	want, taken := nameKey(name), false
	for rows.Next() {
		var id, other string
		if err := rows.Scan(&id, &other); err != nil {
			return false, err
		}
		taken = taken || (id != memberID && nameKey(other) == want)
	}
	return taken, rows.Err()
}

// ban keeps someone out of a room: them by their session, and whoever comes from
// the same address under the same name, which is what a cleared cookie looks
// like. Others who share the address can still come in.
func ban(ctx context.Context, tx *sql.Tx, roomID, session, name, addrHash string, now, until int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM room_bans WHERE room_id = ? AND (session_hash = ? OR (until_at > 0 AND until_at <= ?))`, roomID, session, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO room_bans (id, room_id, session_hash, name, name_key, addr_hash, created_at, until_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, newUUID(), roomID, session, name, nameKey(name), addrHash, now, until); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM room_bans WHERE room_id = ? AND rowid NOT IN (SELECT rowid FROM room_bans WHERE room_id = ? ORDER BY rowid DESC LIMIT ?)
	`, roomID, roomID, maxRoomBans)
	return err
}

// banned is why someone can't come in, or nil.
func banned(ctx context.Context, tx *sql.Tx, roomID, session, name, addrHash string, now int64) error {
	var until int64
	err := tx.QueryRowContext(ctx, `
		SELECT until_at FROM room_bans
		WHERE room_id = ? AND (until_at = 0 OR until_at > ?)
		  AND (session_hash = ? OR (addr_hash <> '' AND addr_hash = ? AND name_key = ?))
		ORDER BY until_at = 0 DESC, until_at DESC LIMIT 1
	`, roomID, now, session, addrHash, nameKey(name)).Scan(&until)
	switch {
	case err == sql.ErrNoRows:
		return nil
	case err != nil:
		return err
	case until == 0:
		return newRoomError(http.StatusForbidden, "kicked", "The host removed you from this room.")
	}
	e := newRoomError(http.StatusForbidden, "denied_wait", "The host didn't let you in. Wait a moment before asking again.")
	e.RetryAfter = secondsUp(until - now)
	return e
}

// listBans are the people the host can allow back, newest first. Whoever was
// only turned away at the door needs no help: they can ask again by themselves.
func (s *Store) listBans(ctx context.Context, roomID string) []RoomMember {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM room_bans WHERE room_id = ? AND until_at = 0 ORDER BY rowid DESC`, roomID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []RoomMember
	for rows.Next() {
		var m RoomMember
		if rows.Scan(&m.ID, &m.Name) == nil {
			out = append(out, m)
		}
	}
	_ = rows.Err()
	return out
}

func secondsUp(ms int64) int { return int((max(ms, 1) + 999) / 1000) }
