//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// KeepNote adds a passage of a chat to the owner's own document of such
// passages, which it makes the first time.
func (s *Store) KeepNote(ctx context.Context, conv, text string) (Canvas, error) {
	text = strings.TrimSpace(clip(text, 20_000))
	if text == "" {
		return Canvas{}, errors.New("chat: there is nothing to keep")
	}
	from := ""
	if conv != "" {
		cv, err := s.Conv(ctx, conv)
		switch {
		case err != nil:
			return Canvas{}, err
		case cv.Locked:
			return Canvas{}, errors.New("chat: this chat is locked, and your notes aren't, so nothing of it is kept there")
		case !cv.Temporary:
			from = "[" + strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(cv.Title) + "](/chat?" + url.Values{"c": {cv.ID}}.Encode() + "), "
		}
	}
	a, err := s.Canvas(ctx, s.Setting(ctx, "notes"))
	if errors.Is(err, ErrNotFound) || err == nil && a.Kind != "markdown" {
		if a, err = s.OwnCanvas(ctx, "", "Notes", "markdown", "", "# Notes\n"); err == nil {
			err = s.SetSetting(ctx, "notes", a.ID)
		}
	}
	if err != nil {
		return a, err
	}
	day := inZone(s.now(), s.Setting(ctx, "tz")).Format("2 January 2006")
	a, _, _, err = s.WriteCanvas(ctx, a, "", func(is string) (string, error) {
		return strings.TrimRight(is, "\n") + "\n\n> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n\n" + from + day + "\n", nil
	})
	return a, err
}

// noteFrom is a passage with the line that says which chat it is from.
func (s *Store) noteFrom(ctx context.Context, conv string) *regexp.Regexp {
	from := []string{regexp.QuoteMeta(url.QueryEscape(conv))}
	l, _ := s.sidesBy(ctx, `parent_id = ?`, conv) // what it began is locked with it
	for _, v := range l {
		from = append(from, regexp.QuoteMeta(url.QueryEscape(v.Conv)))
	}
	return regexp.MustCompile(`(?m)\n*(?:^>.*\n)+\n*^\[[^\]\n]*\]\(/chat\?c=(?:` + strings.Join(from, "|") + `)\), .*(?:\n|\z)`)
}

// NotesFrom is how many passages of a chat are among the owner's notes.
func (s *Store) NotesFrom(ctx context.Context, conv string) int {
	text, _, err := s.CanvasContent(ctx, s.Setting(ctx, "notes"), 0)
	if err != nil {
		return 0
	}
	return len(s.noteFrom(ctx, conv).FindAllStringIndex(text, -1))
}

// DropNotes takes a chat's passages out of the owner's notes, and out of
// their earlier versions.
func (s *Store) DropNotes(ctx context.Context, conv string) error {
	id, re := s.Setting(ctx, "notes"), s.noteFrom(ctx, conv)
	rows, err := s.db.QueryContext(ctx, `SELECT n, content FROM canvas_versions WHERE canvas_id = ?`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	left := map[int]string{}
	for rows.Next() {
		var n int
		var text string
		if err := rows.Scan(&n, &text); err != nil {
			return err
		}
		if without := re.ReplaceAllString(text, "\n"); without != text {
			left[n] = without
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for n, text := range left {
		if err := s.exec(ctx, `UPDATE canvas_versions SET content = ? WHERE canvas_id = ? AND n = ?`, text, id, n); err != nil {
			return err
		}
	}
	return nil
}
