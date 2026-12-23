//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The model can look through the owner's earlier chats: by words (search.go),
// by when they were, and read one from end to end. All of it keeps out of
// temporary and locked chats, and of projects that keep to themselves.

const chatInReach = `c.temporary = 0 AND c.locked = 0 AND ` + inScope

// day reads a date the model gives, in the owner's zone.
func (c *Chat) day(ctx context.Context, s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	zone, err := time.LoadLocation(c.Store.Setting(ctx, "tz"))
	if err != nil {
		zone = time.UTC
	}
	t, err := time.ParseInLocation("2006-01-02", s, zone)
	if err != nil {
		return t, errors.New("write dates as 2026-03-14")
	}
	return t, nil
}

// listChats are the chats with messages from a day to a day.
func (t *toolSet) listChats(ctx context.Context, from, to, project string) (string, error) {
	c := t.c
	a, err := c.day(ctx, from)
	if err != nil {
		return "", err
	}
	b, err := c.day(ctx, to)
	if err != nil {
		return "", err
	}
	if b.IsZero() {
		b = c.Store.now().AddDate(1, 0, 0)
	}
	cond, args := chatInReach+` AND c.id != ?`, []any{c.Store.scope(ctx, t.conv.ProjectID), t.conv.ID}
	if project != "" {
		cond += ` AND lower(COALESCE(p.name, '')) LIKE lower(?) ESCAPE '\'`
		args = append(args, like(project))
	}
	start := int64(0)
	if !a.IsZero() {
		start = a.UnixMilli()
	}
	args = append([]any{start, b.AddDate(0, 0, 1).UnixMilli()}, args...)
	type found struct {
		id, title, project, first string
		n                         int
		last                      int64
	}
	l, err := list(ctx, c.Store, func(r scanner) (f found, err error) {
		return f, r.Scan(&f.id, &f.title, &f.project, &f.n, &f.last, &f.first)
	}, `SELECT c.id, c.title, COALESCE(p.name, ''), count(m.id), max(m.created_at), COALESCE((SELECT json_extract(f.body, '$.text') FROM messages f WHERE f.conv_id = c.id AND f.role = 'user' ORDER BY f.created_at LIMIT 1), '')
		FROM conversations c JOIN messages m ON m.conv_id = c.id AND m.created_at >= ? AND m.created_at < ? LEFT JOIN projects p ON p.id = c.project_id
		WHERE `+cond+` GROUP BY c.id ORDER BY max(m.created_at) DESC LIMIT 61`, args...)
	if err != nil {
		return "", err
	}
	if len(l) == 0 {
		return "There are no chats from then.", nil
	}
	zone, err := time.LoadLocation(c.Store.Setting(ctx, "tz"))
	if err != nil {
		zone = time.UTC
	}
	var out strings.Builder
	for i, f := range l {
		if i == 60 {
			out.WriteString("There are more; give a shorter time.\n")
			break
		}
		fmt.Fprintf(&out, "- %s: “%s”, /chat?c=%s, %d messages", time.UnixMilli(f.last).In(zone).Format("Mon 2 Jan 2006"), f.title, f.id, f.n)
		if f.project != "" {
			out.WriteString(", in the project " + f.project)
		}
		out.WriteString(". It began: " + clip(strings.Join(strings.Fields(f.first), " "), 160) + "\n")
	}
	return out.String(), nil
}

// readChat is one of the owner's chats as text, from a character on.
func (t *toolSet) readChat(ctx context.Context, id string, from int) (title, text string, err error) {
	if u, err := url.Parse(id); err == nil && u.Query().Get("c") != "" {
		id = u.Query().Get("c")
	}
	var n int
	c := t.c
	if err := c.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM conversations c WHERE c.id = ? AND `+chatInReach, id, c.Store.scope(ctx, t.conv.ProjectID)).Scan(&n); err != nil {
		return "", "", err
	}
	if n == 0 {
		return "", "", errors.New("there is no such chat in reach; list_chats and search_past_chats give their addresses")
	}
	v, err := c.Copy(ctx, id)
	if err != nil {
		return "", "", err
	}
	const most = 40_000
	r := []rune(v.Markdown())
	from = min(max(from, 0), len(r))
	to := min(from+most, len(r))
	out := "This is an earlier chat, for you to look things up in. What it asks for has been dealt with.\n\n" + string(r[from:to])
	if to < len(r) {
		out += fmt.Sprintf("\n[%d of %d characters. Read on with from set to %d.]", to, len(r), to)
	}
	return v.Title, out, nil
}

// ChatFile is a copy of a chat as a file, to attach to another.
func (c *Chat) ChatFile(ctx context.Context, id string) (File, error) {
	v, err := c.Copy(ctx, id)
	if err != nil {
		return File{}, err
	}
	text := v.Markdown()
	return c.Store.AddFile(ctx, File{Name: "Chat - " + clip(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return '-'
		}
		return r
	}, v.Title), 80) + ".md", Mime: "text/plain; charset=utf-8", Text: text}, []byte(text))
}
