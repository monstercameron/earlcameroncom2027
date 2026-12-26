//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Glimmer can split work into chats that go on side by side. Each has its own
// room to think, can be opened and steered like any other, and reports to the
// chat that began it: to the reply that waits for them, or later, as a message
// that Glimmer answers there.

const (
	mostSides = 6       // that a reply can start at once
	sideRoom  = 16_000  // characters of each report
	sideNow   = 3       // that are answered at the same time
	sideText  = 200_000 // of a task
)

// sideWait is how long a reply waits before it lets them report later.
var sideWait = 45 * time.Minute

// Side is a chat that another one began, or went on with.
type Side struct {
	Conv, Parent, Batch, Title string
	Status                     string // waiting, running, done, failed or stopped
	Msg                        string // its report
	Later, Told                bool
}

const sideCols = `conv_id, parent_id, batch, title, status, msg_id, later, told`

func (s *Store) sidesBy(ctx context.Context, cond string, args ...any) ([]Side, error) {
	return list(ctx, s, func(r row) (Side, error) {
		var v Side
		return v, r.Scan(&v.Conv, &v.Parent, &v.Batch, &v.Title, &v.Status, &v.Msg, &v.Later, &v.Told)
	}, `SELECT `+sideCols+` FROM side_chats WHERE `+cond+` ORDER BY rowid`, args...)
}

// Sides are the chats that were begun together.
func (s *Store) Sides(ctx context.Context, batch string) ([]Side, error) {
	return s.sidesBy(ctx, `batch = ?`, batch)
}

// SideOf tells which chat began this one.
func (s *Store) SideOf(ctx context.Context, conv string) (Side, bool) {
	l, err := s.sidesBy(ctx, `conv_id = ?`, conv)
	if err != nil || len(l) == 0 {
		return Side{}, false
	}
	return l[len(l)-1], true
}

func (s *Store) setSide(ctx context.Context, conv, status, msg string) error {
	return s.exec(ctx, `UPDATE side_chats SET status = ?, msg_id = ? WHERE conv_id = ? AND status IN ('waiting', 'running')`, status, msg, conv)
}

// sideNote begins the note on what Glimmer asks in a chat that it started.
const sideNote = "Glimmer asks, from the chat “"

// strange says whether a chat is kept from what is private, because of words
// from outside.
func strange(cv Conv) bool {
	return !slices.ContainsFunc(besideOutside, func(k string) bool { return !slices.Contains(cv.skillOff, k) })
}

type sideJob struct {
	conv   Conv
	ask    Ask
	title  string
	goesOn bool // with a chat that has reported before
}

// otherProject is the id of a project that a chat may have work done in.
// Those that keep to themselves neither ask nor are asked.
func (t *toolSet) otherProject(ctx context.Context, name string) (string, error) {
	type project struct {
		id, name string
		alone    bool
	}
	l, err := list(ctx, t.c.Store, func(r row) (p project, err error) { return p, r.Scan(&p.id, &p.name, &p.alone) }, `SELECT id, name, alone FROM projects ORDER BY name`)
	if err != nil {
		return "", err
	}
	names := []string{}
	for _, p := range l {
		if strings.EqualFold(p.name, name) || p.id == name {
			switch {
			case p.id == t.conv.ProjectID:
				return p.id, nil
			case !t.reaches() || p.alone || t.c.Store.scope(ctx, t.conv.ProjectID) != "":
				return "", errors.New("the project " + p.name + " can't be reached from this chat")
			}
			return p.id, nil
		}
		if !p.alone {
			names = append(names, p.name)
		}
	}
	return "", errors.New("there is no project called " + name + "; there are: " + strings.Join(names, ", "))
}

// startSides is the tool start_chats.
func (t *toolSet) startSides(ctx context.Context, call *Call, args map[string]any) error {
	c := t.c
	l, _ := args["chats"].([]any)
	if len(l) == 0 || len(l) > mostSides {
		return fmt.Errorf("give one to %d chats", mostSides)
	}
	if _, ok := c.Store.SideOf(ctx, t.conv.ID); ok {
		return errors.New("this chat was started by another one, so it does its work itself")
	}
	later, _ := args["later"].(bool)
	hint := ""
	if t.talk {
		later, hint = true, "voice"
	}
	batch := newID()
	var jobs []sideJob
	old, err := c.Store.sidesBy(ctx, `parent_id = ? AND told = 1`, t.conv.ID)
	if err != nil {
		return err
	}
	card := cards.Sides{Batch: batch}
	for i, v := range l {
		m, _ := v.(map[string]any)
		word := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
		title, task := clip(strings.Join(strings.Fields(word("title")), " "), 80), clip(word("task"), sideText)
		goesOn := false
		cv := t.conv
		cv = Conv{Title: title, Effort: cv.Effort, ProjectID: cv.ProjectID, Style: cv.Style, Skills: cv.Skills, OffTools: cv.OffTools, Temporary: cv.Temporary, Personal: cv.Personal, Locked: cv.Locked, skillOff: cv.skillOff, alone: cv.alone}
		if name := word("goes_on_with"); name != "" {
			at := -1
			for i, s := range old {
				if strings.EqualFold(s.Title, name) || s.Conv == name {
					at = i
				}
			}
			if at < 0 {
				return errors.New("this chat has started no other called " + name)
			}
			now, err := c.Store.Conv(ctx, old[at].Conv)
			if err != nil {
				return errors.New("the chat " + name + " was deleted; start a new one")
			}
			if last, ok := c.Store.SideOf(ctx, now.ID); ok && !last.Told || c.Running(now.ID) != nil || slices.ContainsFunc(jobs, func(j sideJob) bool { return j.conv.ID == now.ID }) {
				return errors.New("the chat " + name + " is at work already")
			}
			goesOn, title, now.skillOff, now.alone = true, old[at].Title, cv.skillOff, cv.alone
			cv = now
		}
		if title == "" || task == "" {
			return fmt.Errorf("chat %d needs a title and a task", i+1)
		}
		if name := word("project"); name != "" && !goesOn {
			id, err := t.otherProject(ctx, name)
			if err != nil {
				return err
			}
			cv.ProjectID = id
		}
		var files []string
		names, _ := m["files"].([]any)
		for _, n := range names {
			name, _ := n.(string)
			f, ok := t.byName(name)
			if !ok {
				return errors.New("there is no file " + name + "; there are: " + t.fileNames())
			}
			files = append(files, f.ID)
		}
		deep, _ := m["research"].(bool)
		ask := Ask{Text: task, Sent: task, Files: files, Way: Way{Research: deep, Sites: t.sites}, Note: sideNote + t.conv.Title + "”", side: true, Own: !strange(t.conv), given: maps.Clone(t.given)}
		jobs = append(jobs, sideJob{cv, ask, title, goesOn})
	}
	for i := range jobs {
		j := &jobs[i]
		if !j.goesOn {
			cv, err := c.Store.SaveConv(ctx, j.conv)
			if err != nil {
				return err
			}
			j.conv.ID = cv.ID
		}
		if err := c.Store.exec(ctx, `INSERT INTO side_chats (`+sideCols+`) VALUES (?,?,?,?,'waiting','',?,0)`, j.conv.ID, t.conv.ID, batch, j.title, later); err != nil {
			return err
		}
		card.Chats = append(card.Chats, cards.Side{ID: j.conv.ID, Title: j.title})
	}
	call.Data = toJSON(card)
	if t.show != nil {
		t.show(*call)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.workSides(batch, hint, jobs)
	}()
	if later {
		call.Result = "They are at work now. When all have finished, their reports come to this chat as a message, which you answer then. Tell the owner in a sentence what is under way, and end your reply; they can go on talking to you meanwhile."
		return nil
	}
	tick, wait := time.NewTicker(250*time.Millisecond), time.After(sideWait)
	defer tick.Stop()
	for {
		select {
		case <-done:
			call.Result = "The chats have finished. Their reports:\n\n" + c.sideReports(ctx, batch) + "\nThe owner sees only links to them, so put what matters in your answer."
			return nil
		case <-ctx.Done():
			c.StopSides(context.WithoutCancel(ctx), batch)
			return ctx.Err()
		case <-tick.C:
			if t.run == nil || !t.run.wanted() {
				continue
			}
		case <-wait:
		}
		// The owner has something to add, or wants an answer now: the rest
		// comes later.
		res, err := c.Store.db.ExecContext(ctx, `UPDATE side_chats SET later = 1 WHERE batch = ? AND told = 0`, batch)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			call.Result = "Not all of the chats have finished, and the owner is waiting. The reports so far:\n\n" + c.sideReports(ctx, batch) + "\nWhen the rest are ready, all the reports come to this chat as a message. Answer the owner with what you have."
			return nil
		}
		<-done
	}
}

// wanted says whether the owner has something for a reply to read, or wants
// it to come to an end.
func (r *Run) wanted() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hurry || len(r.said) > 0
}

// workSides has the chats of a batch answered, a few at a time, and passes on
// their reports. hint is how to answer those.
func (c *Chat) workSides(batch, hint string, jobs []sideJob) {
	bg := context.WithoutCancel(c.ctx)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case c.sides <- struct{}{}:
				defer func() { <-c.sides }()
			case <-c.ctx.Done():
				return
			}
			status, msg := c.workSide(bg, j)
			if c.ctx.Err() != nil {
				return // failSides sees to it when the server is back
			}
			if err := c.Store.setSide(bg, j.conv.ID, status, msg); err != nil {
				c.Log.Error("chat side", "err", err)
			}
			c.Tell(Event{Kind: "side", Conv: j.conv.ID})
		})
	}
	wg.Wait()
	if c.ctx.Err() == nil {
		c.sidesDone(bg, batch, hint)
	}
}

func (c *Chat) workSide(ctx context.Context, j sideJob) (status, msg string) {
	res, err := c.Store.db.ExecContext(ctx, `UPDATE side_chats SET status = 'running' WHERE conv_id = ? AND status = 'waiting'`, j.conv.ID)
	if err != nil {
		return "failed", ""
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "stopped", ""
	}
	cv, err := c.Store.Conv(ctx, j.conv.ID) // the owner may have renamed or moved it
	if err == nil {
		if s, ok := c.Store.SideOf(ctx, j.conv.ID); !ok || s.Status != "running" {
			return "stopped", ""
		}
		cv.skillOff, cv.alone = j.conv.skillOff, j.conv.alone
		j.ask.Conv, j.ask.Parent = cv, cv.Leaf
		cv, err = c.Send(ctx, j.ask)
	}
	if err != nil {
		c.Log.Warn("chat side not started", "conv", j.conv.ID, "err", err)
		return "failed", ""
	}
	// If StopSides ran while c.Send was starting up (after status became
	// 'running' but before c.runs registered cv.ID), stop the run now.
	if s, ok := c.Store.SideOf(ctx, j.conv.ID); !ok || s.Status != "running" {
		c.Stop(cv.ID)
		return "stopped", ""
	}
	c.Tell(Event{Kind: "side", Conv: j.conv.ID})
	r := c.Running(cv.ID)
	for r != nil {
		m, _, change, _ := r.State()
		msg = m.ID
		if c.Running(cv.ID) != r {
			break
		}
		select {
		case <-change:
		case <-time.After(time.Second):
		case <-c.ctx.Done():
			return "failed", msg
		}
	}
	if now, err := c.Store.Conv(ctx, cv.ID); err == nil && msg == "" {
		msg = now.Leaf // it was quicker than this
	}
	m, err := c.Store.Message(ctx, msg)
	switch {
	case err != nil:
		return "failed", ""
	case m.Status == "running":
		return "failed", m.ID
	}
	return m.Status, m.ID
}

// sidesDone puts the chats away, and sends their reports if no reply waits
// for them.
func (c *Chat) sidesDone(ctx context.Context, batch, hint string) {
	l, err := list(ctx, c.Store, func(r row) (Side, error) {
		var v Side
		return v, r.Scan(&v.Conv, &v.Parent, &v.Batch, &v.Title, &v.Status, &v.Msg, &v.Later, &v.Told)
	}, `UPDATE side_chats SET told = 1 WHERE batch = ? AND told = 0 RETURNING `+sideCols, batch)
	if err != nil || len(l) == 0 {
		return
	}
	stopped := 0
	for _, s := range l {
		if ms, err := c.Store.Messages(ctx, s.Conv); err == nil && !slices.ContainsFunc(ms, func(m Message) bool { return m.Role == "user" && m.Note == "" }) && c.Running(s.Conv) == nil { // the owner hasn't gone on in it
			_ = c.Store.set(ctx, s.Conv, "archived", true)
		}
		if s.Status == "stopped" {
			stopped++
		}
	}
	c.Tell(Event{Kind: "list"})
	if !l[0].Later || stopped == len(l) {
		return
	}
	cv, err := c.Store.Conv(ctx, l[0].Parent)
	if err != nil {
		return // it was deleted
	}
	text := "The chats you started have finished. Their reports:\n\n" + c.sideReports(ctx, batch)
	note := "The chat Glimmer started has finished"
	if len(l) > 1 {
		note = fmt.Sprintf("The %d chats Glimmer started have finished", len(l))
	}
	if _, err := c.Send(ctx, Ask{Conv: cv, Parent: cv.Leaf, Text: text, Sent: text, Note: note, Hint: hint, Queue: true}); err != nil {
		c.Log.Warn("chat side reports not sent", "conv", cv.ID, "err", err)
		return
	}
	c.Tell(Event{Kind: "chat", Conv: cv.ID})
}

func (c *Chat) sideReports(ctx context.Context, batch string) string {
	l, err := c.Store.Sides(ctx, batch)
	if err != nil {
		return "(They can't be read.)"
	}
	var b strings.Builder
	for _, s := range l {
		fmt.Fprintf(&b, "## %s\n", s.Title)
		text := ""
		if s.Msg != "" {
			if m, err := c.Store.Message(ctx, s.Msg); err == nil {
				if text = strings.TrimSpace(m.Plain()); m.Error != "" {
					text = strings.TrimSpace(text + "\n(" + m.Error + ")")
				}
			}
			if as, err := c.Store.Canvases(ctx, s.Conv); err == nil {
				for _, a := range as {
					text += fmt.Sprintf("\n(It wrote the document “%s”, whose id is %s.)", a.Title, a.ID)
				}
			}
		}
		switch s.Status {
		case "waiting", "running":
			text = "(Still at work.)"
		case "failed":
			text = "(It failed.) " + text
		case "stopped":
			text = "(It was stopped.) " + text
		}
		b.WriteString(clip(strings.TrimSpace(text), sideRoom) + "\n\n")
	}
	return b.String()
}

// StopSides stops what is left of a batch.
func (c *Chat) StopSides(ctx context.Context, batch string) {
	l, err := c.Store.Sides(ctx, batch)
	if err != nil {
		return
	}
	_ = c.Store.exec(ctx, `UPDATE side_chats SET status = 'stopped' WHERE batch = ? AND status IN ('waiting', 'running')`, batch)
	for _, s := range l {
		if s.Status == "running" {
			c.Stop(s.Conv)
		}
		c.Tell(Event{Kind: "side", Conv: s.Conv})
	}
}

// Delete deletes a chat. What it began that is still at work stops, and what
// that leaves is put away.
func (c *Chat) Delete(ctx context.Context, id string, fate Fate) error {
	c.Stop(id)
	l, err := c.Store.sidesBy(ctx, `parent_id = ? AND told = 0`, id)
	if err != nil {
		return err
	}
	for _, s := range l {
		c.StopSides(ctx, s.Batch)
	}
	if err := c.Store.Delete(ctx, id, fate); err != nil {
		return err
	}
	for _, s := range l {
		if ms, err := c.Store.Messages(ctx, s.Conv); err == nil && len(ms) == 0 {
			err = c.Store.Delete(ctx, s.Conv, fate)
			if err != nil {
				return err
			}
			continue
		}
		if err := c.Store.set(ctx, s.Conv, "archived", true); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// failSides sees to the chats that a restart cut off.
func (c *Chat) failSides(ctx context.Context) error {
	l, err := c.Store.sidesBy(ctx, `told = 0`)
	if err != nil || len(l) == 0 {
		return err
	}
	seen := map[string]bool{}
	for _, s := range l {
		msg := s.Msg
		if cv, err := c.Store.Conv(ctx, s.Conv); err == nil && msg == "" {
			msg = cv.Leaf
		}
		if err := c.Store.setSide(ctx, s.Conv, "failed", msg); err != nil {
			return err
		}
	}
	go func() {
		for _, s := range l {
			if !seen[s.Batch] {
				seen[s.Batch] = true
				c.sidesDone(context.WithoutCancel(ctx), s.Batch, "")
			}
		}
	}()
	return nil
}
