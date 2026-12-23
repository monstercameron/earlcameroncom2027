//go:build !js || !wasm

package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// Cut is what deleting some messages, or a whole chat, takes with it.
type Cut struct {
	Messages int      // the ones asked for
	Versions int      // other versions of them, which go too
	Canvases []Canvas // made there; the owner can keep them
	Links    int      // public copies of the chat, which don't change
}

// Fate is what becomes of a chat's canvases when it is deleted.
type Fate int

const (
	KeepCanvases Fate = iota // they stay, without a chat
	DropPrivate              // those that are shared stay
	DropCanvases             // they all go
)

// cutPlan is how a tree of messages closes up when some are taken out.
type cutPlan struct {
	gone  map[string]bool   // with their other versions
	moved map[string]string // the new parent of a message that followed one
	leaf  string            // the end of the branch to show
}

// planCut takes out messages with every version of them: one that stayed
// could no longer be reached. What followed them now follows what came
// before, so nothing else is lost; what followed different versions becomes
// versions of one turn.
func planCut(all []Message, leaf string, ids []string) cutPlan {
	by := make(map[string]*Message, len(all))
	for i := range all {
		by[all[i].ID] = &all[i]
	}
	p := cutPlan{gone: map[string]bool{}, moved: map[string]string{}, leaf: leaf}
	for _, id := range ids {
		if m := by[id]; m != nil && !p.gone[id] {
			for _, v := range Siblings(all, *m) {
				p.gone[v] = true
			}
		}
	}
	up := func(id string) string {
		for p.gone[id] {
			id = by[id].Parent
		}
		return id
	}
	var rest []Message
	for _, m := range all {
		if p.gone[m.ID] {
			continue
		}
		if to := up(m.Parent); to != m.Parent {
			m.Parent, p.moved[m.ID] = to, to
		}
		rest = append(rest, m)
	}
	if p.gone[leaf] {
		p.leaf = Deepest(rest, up(leaf))
	}
	return p
}

// madeIn are the conversation's canvases that came from these messages. One
// that a message which stays has made or changed isn't among them.
func (s *Store) madeIn(ctx context.Context, conv string, gone map[string]bool) ([]Canvas, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.canvas_id, v.msg_id FROM canvas_versions v JOIN canvases c ON c.id = v.canvas_id WHERE c.conv_id = ? AND v.msg_id != ''`, conv)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	from, stays := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var id, msg string
		if err := rows.Scan(&id, &msg); err != nil {
			return nil, err
		}
		if gone[msg] {
			from[id] = true
		} else {
			stays[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	all, err := s.Canvases(ctx, conv)
	return slices.DeleteFunc(all, func(a Canvas) bool { return !from[a.ID] || stays[a.ID] }), err
}

// Cutting tells what CutMessages would delete, or Delete when ids is empty.
func (s *Store) Cutting(ctx context.Context, conv string, ids []string) (Cut, error) {
	cv, err := s.Conv(ctx, conv)
	if err != nil {
		return Cut{}, err
	}
	all, err := s.Messages(ctx, conv)
	if err != nil {
		return Cut{}, err
	}
	var out Cut
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shares WHERE ref = ?`, conv).Scan(&out.Links); err != nil {
		return out, err
	}
	if len(ids) == 0 {
		out.Messages = len(all)
		out.Canvases, err = s.Canvases(ctx, conv)
		return out, err
	}
	p := planCut(all, cv.Leaf, ids)
	// Two versions of a turn count as one message asked for.
	turns := map[string]bool{}
	for i := range all {
		if slices.Contains(ids, all[i].ID) {
			turns[all[i].Role+all[i].Parent] = true
		}
	}
	if out.Messages = len(turns); out.Messages == 0 {
		return out, ErrNotFound
	}
	out.Versions = len(p.gone) - out.Messages
	out.Canvases, err = s.madeIn(ctx, conv, p.gone)
	return out, err
}

// CutMessages deletes messages of a conversation for good, and the files
// only they used. The canvases they made go too, or stay without a message.
func (s *Store) CutMessages(ctx context.Context, conv string, ids []string, canvases bool) error {
	cv, err := s.Conv(ctx, conv)
	if err != nil {
		return err
	}
	all, err := s.Messages(ctx, conv)
	if err != nil {
		return err
	}
	p := planCut(all, cv.Leaf, ids)
	if len(p.gone) == 0 {
		return ErrNotFound
	}
	made, err := s.madeIn(ctx, conv, p.gone)
	if err != nil {
		return err
	}
	var lost []Message
	for _, m := range all {
		if p.gone[m.ID] {
			lost = append(lost, m)
		}
	}
	gone := make([]string, 0, len(p.gone))
	for id := range p.gone {
		gone = append(gone, id)
	}
	in := toJSON(gone)
	col := func(r scanner) (v string, err error) { return v, r.Scan(&v) }
	files, err := list(ctx, s, col, `SELECT id FROM files WHERE EXISTS (SELECT 1 FROM messages WHERE id IN (SELECT value FROM json_each(?)) AND instr(body, files.id) > 0)`, in)
	if err != nil {
		return err
	}
	if err := s.keepSources(ctx, conv, lost); err != nil {
		return err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`UPDATE canvas_versions SET msg_id = '' WHERE msg_id IN (SELECT value FROM json_each(?))`,
			`DELETE FROM messages_fts WHERE msg_id IN (SELECT value FROM json_each(?))`,
			`DELETE FROM messages WHERE id IN (SELECT value FROM json_each(?))`,
		} {
			if _, err := tx.ExecContext(ctx, q, in); err != nil {
				return err
			}
		}
		for id, to := range p.moved {
			if _, err := tx.ExecContext(ctx, `UPDATE messages SET parent_id = ? WHERE id = ?`, to, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE conversations SET leaf = ? WHERE id = ?`, p.leaf, conv)
		return err
	})
	if err != nil {
		return err
	}
	if canvases {
		for _, a := range made {
			err = errors.Join(err, s.DeleteCanvas(ctx, a.ID))
		}
	}
	return errors.Join(err, s.dropFiles(ctx, files))
}

// keepSources copies the pages that messages about to go had found onto the
// conversation's documents, whose text may cite them as [n].
func (s *Store) keepSources(ctx context.Context, conv string, lost []Message) error {
	var found []Source
	for _, m := range lost {
		for _, st := range m.Steps {
			if st.Tool != nil {
				found = append(found, st.Tool.Sources...)
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	as, err := s.Canvases(ctx, conv)
	if err != nil {
		return err
	}
	for _, a := range as {
		if a.Kind != "markdown" {
			continue
		}
		have, err := s.CanvasSources(ctx, a.ID)
		if err != nil {
			return err
		}
		for _, f := range found {
			if !slices.ContainsFunc(have, func(h Source) bool { return h.N == f.N }) {
				f.Snippet = ""
				have = append(have, f)
			}
		}
		if err := s.canvasSet(ctx, a.ID, "sources", toJSON(have)); err != nil {
			return err
		}
	}
	return nil
}

// CanvasSources are the pages a canvas cites that no message holds any more.
func (s *Store) CanvasSources(ctx context.Context, id string) ([]Source, error) {
	var v string
	if _, err := one(0, s.db.QueryRowContext(ctx, `SELECT sources FROM canvases WHERE id = ?`, id).Scan(&v)); err != nil || v == "" {
		return nil, err
	}
	var out []Source
	return out, json.Unmarshal([]byte(v), &out)
}

// CutMessages is Store.CutMessages while no reply is being written: the
// reply would be left without the message it answers.
func (c *Chat) CutMessages(ctx context.Context, conv string, ids []string, canvases bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs[conv] != nil {
		return ErrBusy
	}
	return c.Store.CutMessages(ctx, conv, ids, canvases)
}
