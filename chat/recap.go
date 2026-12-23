//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/push"
)

// At the start of each month Glimmer writes a look back at the one before,
// as a chat of its own.

func (c *Chat) dueRecap(ctx context.Context) {
	p := c.Prefs(ctx)
	if p.NoRecap {
		return
	}
	now := inZone(c.Store.now(), c.Store.Setting(ctx, "tz"))
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	key := month.Format("2006-01")
	last := c.Store.Setting(ctx, "recap")
	if last == key || now.Hour() < 8 {
		return
	}
	if last != "" { // begin with the first whole month
		c.mu.Lock()
		soon := c.Store.now().Sub(c.recapTried) < time.Hour
		if !soon {
			c.recapTried = c.Store.now()
		}
		c.mu.Unlock()
		if soon {
			return
		}
		if _, err := c.Recap(ctx, month.AddDate(0, -1, 0)); err != nil && !errors.Is(err, ErrFewChats) {
			c.Log.Info("chat recap; it will be tried again", "err", err)
			return
		}
	}
	_ = c.Store.SetSetting(ctx, "recap", key)
}

// Recap writes the look back at the month that starts at from.
func (c *Chat) Recap(ctx context.Context, from time.Time) (Conv, error) {
	to := from.AddDate(0, 1, 0)
	cs, err := list(ctx, c.Store, scanConv, `SELECT `+convCols+` FROM conversations c WHERE temporary = 0 AND locked = 0 AND `+inScope+`
		AND EXISTS (SELECT 1 FROM messages m WHERE m.conv_id = c.id AND m.role = 'user' AND m.created_at >= ? AND m.created_at < ?) ORDER BY updated_at DESC LIMIT 80`, "", from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return Conv{}, err
	}
	if len(cs) < 5 {
		return Conv{}, ErrFewChats
	}
	var chats, asked, made, files int
	count := func(n *int, q string) {
		_ = c.Store.db.QueryRowContext(ctx, q, from.UnixMilli(), to.UnixMilli()).Scan(n)
	}
	count(&chats, `SELECT COUNT(DISTINCT conv_id) FROM messages WHERE role = 'user' AND created_at >= ? AND created_at < ?`)
	count(&asked, `SELECT COUNT(*) FROM messages WHERE role = 'user' AND created_at >= ? AND created_at < ?`)
	count(&made, `SELECT COUNT(*) FROM canvases WHERE created_at >= ? AND created_at < ?`)
	count(&files, `SELECT COUNT(*) FROM files WHERE created_at >= ? AND created_at < ?`)
	name := from.Format("January 2006")
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d chats, %d messages, %d canvases.\n", name, chats, asked, made)
	for _, cv := range cs {
		all, _ := c.Store.Messages(ctx, cv.ID)
		if outside(all) { // not the owner's words
			continue
		}
		for _, m := range all {
			if m.Role == "user" && m.own() != "" {
				fmt.Fprintf(&b, "- %s: %s\n", cv.Title, clip(m.own(), 160))
				break
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	t, err := c.Model.Ask(ctx, "low", "You write a short, warm look back at a month of conversations for the person who had them, in the second person and in the language they mostly write in. Two or three themes under ### headings, each with what they worked out or made, then one line that begins **Still open:** with something worth picking up again. No flattery, no invented facts, at most 220 words. Don't repeat the counts.", b.String(), 1200)
	if err != nil {
		return Conv{}, err
	}
	text := fmt.Sprintf("| Chats | Messages | Canvases | Files |\n|---|---|---|---|\n| %d | %d | %d | %d |\n\n%s", chats, asked, made, files, t)
	cv, err := c.Store.SaveConv(ctx, Conv{Title: "Your " + name, Effort: "medium", Unread: true})
	if err != nil {
		return cv, err
	}
	u := Message{ID: newID(), ConvID: cv.ID, Role: "user", Status: "done", Body: Body{Text: "Look back at " + name + " with me."}}
	m := Message{ID: newID(), ConvID: cv.ID, Parent: u.ID, Role: "assistant", Status: "done", Body: Body{Steps: []Step{{Kind: "text", Text: text}}}, Created: c.Store.now().Add(time.Millisecond)}
	for _, v := range []Message{u, m} {
		if err := c.Store.Save(ctx, v); err != nil {
			return cv, err
		}
	}
	if err := c.Store.SetLeaf(ctx, cv.ID, m.ID); err != nil {
		return cv, err
	}
	c.Tell(Event{Kind: "list"})
	c.nudge(ctx, push.PushMessage{Title: "Your " + name, Body: "A look back at the month is ready.", Tag: cv.ID, URL: "/chat?c=" + cv.ID})
	return cv, nil
}
