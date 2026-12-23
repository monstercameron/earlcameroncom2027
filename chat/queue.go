//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
)

// Messages written while a reply is running wait on the server and are sent
// when it ends, whether or not a page is open.

// Queued is a message that waits.
type Queued struct {
	ID string
	Ask
}

// waiting is a queued message as it is stored, with the chat's settings at
// the time it was written.
type waiting struct {
	Text  string   `json:"text"`
	Quote string   `json:"quote,omitempty"`
	Sent  string   `json:"sent,omitempty"`
	Note  string   `json:"note,omitempty"`
	Files []string `json:"files,omitempty"`
	Way
	Effort string   `json:"effort,omitempty"`
	Style  string   `json:"style,omitempty"`
	Skills []string `json:"skills,omitempty"`
	Off    []string `json:"off,omitempty"`
}

func (s *Store) enqueue(ctx context.Context, a Ask) error {
	w := waiting{a.Text, a.Quote, a.Sent, a.Note, a.Files, a.Way, a.Conv.Effort, a.Conv.Style, a.Conv.Skills, a.Conv.OffTools}
	return s.exec(ctx, `INSERT INTO queue (id, conv_id, data, place) VALUES (?1,?2,?3,(SELECT COALESCE(MAX(place), 0) + 1 FROM queue WHERE conv_id = ?2))`, newID(), a.Conv.ID, toJSON(w))
}

// Queue lists the messages waiting in a conversation, the next one first.
func (s *Store) Queue(ctx context.Context, conv string) ([]Queued, error) {
	return list(ctx, s, func(r scanner) (Queued, error) {
		var q Queued
		var data string
		err := r.Scan(&q.ID, &q.Conv.ID, &data)
		var w waiting
		_ = json.Unmarshal([]byte(data), &w)
		q.Text, q.Quote, q.Sent, q.Note, q.Files, q.Way = w.Text, w.Quote, w.Sent, w.Note, w.Files, w.Way
		q.Conv.Effort, q.Conv.Style, q.Conv.Skills, q.Conv.OffTools = w.Effort, w.Style, w.Skills, w.Off
		return q, err
	}, `SELECT id, conv_id, data FROM queue WHERE conv_id = ? ORDER BY place`, conv)
}

// takeQueued takes a message out of the queue. Only one caller gets it, so
// that it can't be sent and added to a reply as well. back puts it where it
// was.
func (s *Store) takeQueued(ctx context.Context, id string) (back func() error, err error) {
	var conv, data string
	var place int64
	_, err = one(0, s.db.QueryRowContext(ctx, `DELETE FROM queue WHERE id = ? RETURNING conv_id, data, place`, id).Scan(&conv, &data, &place))
	return func() error {
		return s.exec(ctx, `INSERT INTO queue (id, conv_id, data, place) VALUES (?,?,?,?)`, id, conv, data, place)
	}, err
}

// queued is one waiting message's conversation.
func (s *Store) queued(ctx context.Context, id string) (conv string, err error) {
	_, err = one(0, s.db.QueryRowContext(ctx, `SELECT conv_id FROM queue WHERE id = ?`, id).Scan(&conv))
	return conv, err
}

// EditQueued changes the words of a waiting message; "" takes it out.
func (c *Chat) EditQueued(ctx context.Context, id, text string) error {
	conv, err := c.Store.queued(ctx, id)
	if err != nil {
		return err
	}
	if text == "" {
		err = c.Store.exec(ctx, `DELETE FROM queue WHERE id = ?`, id)
	} else {
		err = c.Store.exec(ctx, `UPDATE queue SET data = json_set(data, '$.text', ?) WHERE id = ?`, text, id)
	}
	c.Tell(Event{Kind: "chat", Conv: conv})
	return err
}

// SendNow sends a waiting message before the others. A reply that is still
// being written ends there.
func (c *Chat) SendNow(ctx context.Context, id string) error {
	conv, err := c.Store.queued(ctx, id)
	if err != nil {
		return err
	}
	if err := c.Store.exec(ctx, `UPDATE queue SET place = (SELECT MIN(place) - 1 FROM queue WHERE conv_id = ?) WHERE id = ?`, conv, id); err != nil {
		return err
	}
	if r := c.Running(conv); r != nil {
		r.mu.Lock()
		r.goOn = true
		r.mu.Unlock()
		r.stop()
		return nil
	}
	return c.next(ctx, conv)
}

// next sends the first message waiting in a conversation, if there is one.
func (c *Chat) next(ctx context.Context, conv string) error {
	qs, err := c.Store.Queue(ctx, conv)
	if err != nil || len(qs) == 0 {
		return err
	}
	q := qs[0]
	cv, err := c.Store.Conv(ctx, conv)
	if err != nil {
		return err
	}
	cv.Effort, cv.Style, cv.Skills, cv.OffTools = q.Conv.Effort, q.Conv.Style, q.Conv.Skills, q.Conv.OffTools
	q.Conv, q.Parent = cv, cv.Leaf
	back, err := c.Store.takeQueued(ctx, q.ID)
	if errors.Is(err, ErrNotFound) {
		return c.next(ctx, conv) // the owner has just taken it out
	}
	if err != nil {
		return err
	}
	if _, err := c.Send(ctx, q.Ask); err != nil {
		if e := back(); e != nil {
			return errors.Join(err, e)
		}
		if errors.Is(err, ErrBusy) {
			return nil // it goes after that one
		}
		return err
	}
	return nil
}

// Draft is a message that hasn't been sent, kept for the next time its chat
// is opened, on any device.
type Draft struct {
	Text  string   `json:"text,omitempty"`
	Quote string   `json:"quote,omitempty"`
	Files []string `json:"files,omitempty"`
	Way
}

// Draft returns the unsent message under key: a conversation's ID, or "new"
// or "new:" and a project's ID for a chat that hasn't begun.
func (s *Store) Draft(ctx context.Context, key string) Draft {
	var d Draft
	var data string
	if s.db.QueryRowContext(ctx, `SELECT data FROM drafts WHERE key = ?`, key).Scan(&data) == nil {
		_ = json.Unmarshal([]byte(data), &d)
	}
	return d
}

func (s *Store) SaveDraft(ctx context.Context, key string, d Draft) error {
	if d.Text == "" && d.Quote == "" && len(d.Files) == 0 {
		return s.exec(ctx, `DELETE FROM drafts WHERE key = ?`, key)
	}
	return s.exec(ctx, `INSERT INTO drafts (key, data, updated_at) VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, key, toJSON(d), s.now().UnixMilli())
}
