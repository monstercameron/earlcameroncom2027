//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/monstercameron/GoWebFrameWerks/web/push"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The notebook holds what the owner wants kept: notes, a journal, to-dos and
// lists, plans, trips and people. The owner writes in it on its page and
// Glimmer with its tools (notebooktools.go).

// An entry that is deleted can be put back for this long.
const goneFor = 30 * 24 * time.Hour

var (
	errChanged = errors.New("this was changed somewhere else in the meantime, so it wasn't saved. Copy what you wrote, open it again and put it in")
	errFull    = errors.New("the notebook is full")
)

// folded is text as it is searched: lower case and without accents.
func folded(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
}

func entryWords(e cards.Entry) string {
	l := []string{e.Title, e.Text, e.Where, e.List, e.Work, e.Day, e.Birthday}
	for _, t := range e.Tags {
		l = append(l, "#"+t)
	}
	for _, v := range slices.Concat(e.Phones, e.Emails) {
		// A number is found with and without what is between its digits.
		l = append(l, v.Label, v.Value, strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, v.Value))
	}
	for _, v := range e.Legs {
		l = append(l, v.Title, v.Where, v.Ref, v.Note, cards.LegName(v.Kind))
	}
	s := folded(strings.Join(l, "\n"))
	for _, w := range strings.Fields(s) { // wi-fi is found as wifi too
		if j := unhyphen.Replace(w); j != w {
			s += "\n" + j
		}
	}
	return s
}

var unhyphen = strings.NewReplacer("-", "", "\u2010", "", "\u2011", "", "'", "", "\u2019", "")

func scanEntry(r scanner) (cards.Entry, error) {
	var e cards.Entry
	var data string
	var at, changed, gone int64
	if err := r.Scan(&data, &at, &changed, &gone); err != nil {
		return e, err
	}
	err := json.Unmarshal([]byte(data), &e)
	e.At, e.Changed, e.Gone = at, changed, gone
	return e, err
}

const entryCols = `data, created_at, updated_at, gone_at`

// Entry is one entry, whether it is deleted or not.
func (s *Store) Entry(ctx context.Context, id string) (cards.Entry, error) {
	return one(scanEntry(s.db.QueryRowContext(ctx, `SELECT `+entryCols+` FROM notebook WHERE id = ?`, id)))
}

// EntryFilter picks entries. Zero values don't count.
type EntryFilter struct {
	Kinds  []string
	Query  string // words that all are in it
	Any    bool   // or one of them
	List   string // of to-dos
	Tag    string
	From   string // the first day it is on, or was written on if it is a note
	To     string
	Done   bool // to-dos that are done too
	Gone   bool // only those that were deleted
	IDs    []string
	Most   int
	Latest bool // by when they were changed
}

// FindEntries are those that fit, also by their days, which depend on the
// time zone and on what comes back.
func (c *Chat) FindEntries(ctx context.Context, f EntryFilter) ([]cards.Entry, error) {
	for _, d := range []string{f.From, f.To} {
		if _, err := time.Parse("2006-01-02", d); d != "" && err != nil {
			return nil, errors.New("write days as 2027-01-05")
		}
	}
	for _, k := range f.Kinds {
		if !slices.Contains(cards.Kinds, k) {
			return nil, errors.New("kind is todo, plan, trip, note, journal or person")
		}
	}
	if f.From == "" && f.To == "" {
		return c.Store.Entries(ctx, f)
	}
	most := cmp.Or(f.Most, 5000)
	f.Most = 50_000
	l, err := c.Store.Entries(ctx, f)
	now := c.Store.now().In(c.zone(ctx))
	a, z := cmp.Or(f.From, "0001-01-01"), cmp.Or(f.To, "9999-12-31")
	l = slices.DeleteFunc(l, func(e cards.Entry) bool {
		switch e.Kind {
		case cards.KindJournal:
			return e.Day < a || e.Day > z
		case cards.KindNote:
			at := ms(e.At).In(now.Location()).Format("2006-01-02")
			return at < a || at > z
		case cards.KindPlan, cards.KindTrip:
			if e.Repeat == "" {
				return e.Day == "" || e.Day > z || max(e.Day, e.End) < a
			}
		case cards.KindTodo:
			if e.Repeat == "" {
				return e.Day == "" || e.Day < a || e.Day > z
			}
		}
		return len(e.On(max(a, now.AddDate(-5, 0, 0).Format("2006-01-02")), min(z, now.AddDate(5, 0, 0).Format("2006-01-02")))) == 0
	})
	return l[:min(len(l), most)], err
}

// Entries are those that fit but for their days, the newest first.
func (s *Store) Entries(ctx context.Context, f EntryFilter) ([]cards.Entry, error) {
	cond, args := everyWord("words", unhyphen.Replace(folded(f.Query)))
	if f.Any && cond != "1" {
		cond = "(" + strings.ReplaceAll(strings.TrimPrefix(cond, "1 AND "), " AND ", " OR ") + ")"
	}
	if len(f.Kinds) > 0 {
		cond += ` AND kind IN (?` + strings.Repeat(",?", len(f.Kinds)-1) + `)`
		for _, k := range f.Kinds {
			args = append(args, k)
		}
	}
	if len(f.IDs) > 0 {
		cond += ` AND id IN (SELECT value FROM json_each(?))`
		args = append(args, toJSON(f.IDs))
	}
	if f.Tag != "" {
		cond += ` AND EXISTS (SELECT 1 FROM json_each(data, '$.tags') WHERE value = ?)`
		args = append(args, strings.ToLower(strings.TrimPrefix(f.Tag, "#")))
	}
	if f.List != "" {
		cond += ` AND lower(json_extract(data, '$.list')) = lower(?)`
		args = append(args, f.List)
	}
	if !f.Done {
		cond += ` AND done = 0`
	}
	if f.Gone {
		cond += ` AND gone_at > 0`
	} else {
		cond += ` AND gone_at = 0`
	}
	order := `updated_at DESC`
	if f.Gone {
		order = `gone_at DESC`
	} else if len(f.Kinds) == 1 && f.Kinds[0] == cards.KindJournal && !f.Latest {
		order = `day DESC`
	}
	return list(ctx, s, scanEntry, `SELECT `+entryCols+` FROM notebook WHERE `+cond+` ORDER BY `+order+`, id LIMIT ?`, append(args, cmp.Or(f.Most, 5000))...)
}

// JournalPage is what was written on a day.
func (s *Store) JournalPage(ctx context.Context, day string) (cards.Entry, error) {
	return one(scanEntry(s.db.QueryRowContext(ctx, `SELECT `+entryCols+` FROM notebook WHERE kind = 'journal' AND day = ? AND gone_at = 0 ORDER BY created_at LIMIT 1`, day)))
}

// SaveEntry keeps an entry, a new one if it has no id. Changed is when the
// writer last saw it: if it has been changed since, nothing is saved. 0 is
// for whoever has only just read it.
func (c *Chat) SaveEntry(ctx context.Context, e cards.Entry) (cards.Entry, error) {
	if err := e.Fit(); err != nil {
		return e, err
	}
	s := c.Store
	s.book.Lock()
	defer s.book.Unlock()
	now := s.now()
	if e.ID != "" {
		was, err := s.Entry(ctx, e.ID)
		if err != nil {
			return e, err
		}
		if e.Changed != 0 && e.Changed != was.Changed {
			return e, errChanged
		}
		if e.Kind != was.Kind && (e.Kind == cards.KindJournal || was.Kind == cards.KindJournal) {
			return e, ErrNotFound
		}
		if e.At, e.Gone = was.At, was.Gone; e.Day != was.Day || e.Repeat != was.Repeat {
			e.Open = ""
		}
	} else {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notebook`).Scan(&n); err != nil {
			return e, err
		} else if n >= 50_000 {
			return e, errFull
		}
		s.bookAt = max(now.UnixMilli(), s.bookAt+1) // several at once keep their order
		e.ID, e.At, e.Gone = newID(), s.bookAt, 0
	}
	if e.Kind == cards.KindJournal { // there is one page for a day
		if p, err := s.JournalPage(ctx, e.Day); err == nil && p.ID != e.ID {
			return e, errors.New("there is a page for " + e.Day + " already")
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return e, err
		}
	}
	e.Changed, e.Cut = now.UnixMilli(), false
	return e, s.putEntry(ctx, e, c.ringsNext(ctx, e))
}

func (c *Chat) ringsNext(ctx context.Context, e cards.Entry) int64 {
	if at := e.Rings(c.Store.now().In(c.zone(ctx))); !at.IsZero() {
		return at.UnixMilli()
	}
	return 0
}

func (s *Store) putEntry(ctx context.Context, e cards.Entry, rings int64) error {
	return s.exec(ctx, `INSERT INTO notebook (id, kind, day, done, words, data, rings_at, created_at, updated_at, gone_at) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, day = excluded.day, done = excluded.done, words = excluded.words, data = excluded.data, rings_at = excluded.rings_at, updated_at = excluded.updated_at, gone_at = excluded.gone_at`,
		e.ID, e.Kind, e.Day, e.Done, entryWords(e), toJSON(e), rings, e.At, e.Changed, e.Gone)
}

// ChangeEntry reads an entry, has fn change it, and keeps it.
func (c *Chat) ChangeEntry(ctx context.Context, id string, fn func(*cards.Entry) error) (cards.Entry, error) {
	e, err := c.Store.Entry(ctx, id)
	if err != nil {
		return e, err
	}
	if err := fn(&e); err != nil {
		return e, err
	}
	return c.SaveEntry(ctx, e)
}

// Tick marks a to-do as done, or as open again. One that comes back moves on
// to its next day instead.
func (c *Chat) Tick(ctx context.Context, id string, done bool) (cards.Entry, error) {
	return c.ChangeEntry(ctx, id, func(e *cards.Entry) error {
		if e.Kind != cards.KindTodo {
			return ErrNotFound
		}
		now := c.Store.now().In(c.zone(ctx))
		if !done {
			e.Done = 0
			return nil
		}
		if e.Repeat != "" {
			if next := e.Next(max(e.Due(), now.AddDate(0, 0, -1).Format("2006-01-02"))); next != "" {
				e.Open = next
				return nil
			}
		}
		e.Done = now.Unix()
		return nil
	})
}

// DropEntry deletes an entry, which can be put back for a while, or puts it
// back.
func (c *Chat) DropEntry(ctx context.Context, id string, back bool) error {
	s := c.Store
	s.book.Lock()
	defer s.book.Unlock()
	e, err := s.Entry(ctx, id)
	if err != nil {
		return err
	}
	if back && e.Kind == cards.KindJournal && e.Gone != 0 { // that day may have a new page
		if p, err := s.JournalPage(ctx, e.Day); err == nil {
			p.Text, p.Changed = e.Text+"\n\n"+p.Text, s.now().UnixMilli()
			if err := s.putEntry(ctx, p, 0); err != nil {
				return err
			}
			return s.exec(ctx, `DELETE FROM notebook WHERE id = ?`, id)
		}
	}
	if e.Gone = s.now().UnixMilli(); back {
		e.Gone = 0
	}
	return s.putEntry(ctx, e, c.ringsNext(ctx, e))
}

// BookState is another number whenever something in the notebook has changed.
func (s *Store) BookState(ctx context.Context) (n int64) {
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(MAX(updated_at, gone_at)), 0) + COUNT(*) + SUM(gone_at > 0) FROM notebook`).Scan(&n)
	return n
}

// EraseEntry deletes for good what was deleted before.
func (s *Store) EraseEntry(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM notebook WHERE id = ? AND gone_at > 0`, id)
}

// ringBell says what is due, and works out when each says so again.
func (c *Chat) ringBell(ctx context.Context) {
	now := c.Store.now()
	l, err := list(ctx, c.Store, scanEntry, `SELECT `+entryCols+` FROM notebook WHERE rings_at > 0 AND rings_at <= ? ORDER BY rings_at LIMIT 50`, now.UnixMilli())
	if err != nil {
		c.Log.Error("chat notebook", "err", err)
		return
	}
	for _, e := range l {
		var was int64
		_ = c.Store.db.QueryRowContext(ctx, `SELECT rings_at FROM notebook WHERE id = ?`, e.ID).Scan(&was)
		if err := c.Store.exec(ctx, `UPDATE notebook SET rings_at = ? WHERE id = ? AND updated_at = ?`, c.ringsNext(ctx, e), e.ID, e.Changed); err != nil {
			c.Log.Error("chat notebook", "err", err)
			continue
		}
		if was == 0 || was > now.UnixMilli() || now.Sub(ms(was)) > 12*time.Hour { // it was changed just now, or the server was off too long
			continue
		}
		m := push.PushMessage{Title: e.Title, Body: ringSays(e, ms(was).In(c.zone(ctx))), Tag: "notebook-" + e.ID, URL: entryURL(e)}
		c.Tell(Event{Kind: "bell", Title: m.Title, Text: m.Body, Entry: e.ID, Book: e.Kind})
		// The owner asked for this one, so quiet hours don't hold it back.
		if _, err := c.Notify(ctx, m); err != nil {
			c.Log.Warn("chat notebook", "err", err)
		}
	}
}

func ringSays(e cards.Entry, at time.Time) string {
	if e.Kind == cards.KindPerson {
		for _, d := range e.On(at.Format("2006-01-02"), at.AddDate(0, 2, 0).Format("2006-01-02")) {
			t, _ := time.Parse("2006-01-02", d)
			if n := e.Age(d); n > 0 {
				return "Birthday on " + t.Format("2 January") + ", turning " + itoa(n) + "."
			}
			return "Birthday on " + t.Format("2 January") + "."
		}
	}
	for _, d := range e.On(at.Format("2006-01-02"), at.AddDate(0, 2, 0).Format("2006-01-02")) {
		t, _ := time.Parse("2006-01-02", d)
		say := map[bool]string{true: "Today", false: t.Format("Monday, 2 January")}[d == at.Format("2006-01-02")]
		if e.Time != "" {
			say += " at " + e.Time
		}
		if e.Where != "" {
			say += ", " + clip(e.Where, 80)
		}
		return say + "."
	}
	return "It's time."
}

func entryURL(e cards.Entry) string {
	return "/chat?view=notebook&k=" + e.Kind + "&e=" + e.ID
}

// onDays are the entries of the notebook that fall between two days.
func (c *Chat) onDays(ctx context.Context, from, to string) ([]cards.Meeting, error) {
	l, err := c.Store.Entries(ctx, EntryFilter{Kinds: []string{cards.KindTodo, cards.KindPlan, cards.KindTrip, cards.KindPerson}})
	if err != nil {
		return nil, err
	}
	var out []cards.Meeting
	for _, e := range l {
		e.Text = clip(e.Text, 500)
		out = append(out, e.Meetings(from, to)...)
	}
	return out, nil
}
