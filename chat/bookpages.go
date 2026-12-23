//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Pages in canvases, such as the apps that Glimmer puts in its replies, can
// read and change the notebook. Only the owner's browser can have them do so,
// and each page needs the owner's agreement first: what it does isn't on
// record, and it may have been written after reading something strange.

// bookPages tells the model how.
const bookPages = " A page or app can also read and change the owner's notebook, so that they work on it there: use it whenever an app is about their to-dos, lists, plans, trips, notes, journal or people, instead of keeping a copy in the page. " +
	`await glimmer.notebook.list({kind, list, tag, query, from, to, done, ids}) gives an array of entries, all of it optional, with kind one of "todo", "plan", "trip", "note", "journal" and "person", and done: true to have finished to-dos as well. ` +
	"An entry has id, kind, title (a person's name), text (Markdown), tags [\"a\"], day \"2027-01-05\", time \"09:30\", end, end_time, repeat (daily, weekdays, weekly, fortnightly, monthly, yearly), until, alert (minutes before, as text), where (a place or address), list, done (when, 0 if it isn't), pin, legs [{kind, title, day, time, end, end_time, where, ref, cost, note}], phones and emails [{label, value}], work and birthday. " +
	"await glimmer.notebook.save({kind: \"todo\", title, list}) adds one and gives it back with its id; save({id, title}) changes only what is given. tick(id, true or false) is for to-dos: one that comes back moves on to its next day. remove(id) deletes, and restore(id) undoes that. glimmer.notebook.onChange(draw) calls draw whenever something was changed elsewhere, by you too; draw again yourself after the page's own changes. " +
	"All of them throw an Error with a message to show. The owner is asked once whether the page may; glimmer.owner is false for anybody else, who can't use it. Give people a way to add, change and delete, not only to look, and put what is in entries on the page with textContent."

func (t *toolSet) appAbout() string {
	if t.bookOn() && !t.on("documents") { // else write_document says it
		return appAbout + bookPages
	}
	return appAbout
}

// shutBook takes a page's leave to use the notebook when it is written by a
// reply that can't use it itself, such as one to words from outside.
func (t *toolSet) shutBook(ctx context.Context, canvas string) {
	if !t.bookOn() {
		_ = t.c.Store.exec(ctx, `DELETE FROM page_book WHERE canvas_id = ?`, canvas)
	}
}

// BookFromCanvas does what a page in a canvas asks of the notebook. ok is the
// owner's answer to a PageAsk: once, always, or "" before they were asked.
func (c *Chat) BookFromCanvas(ctx context.Context, canvas, do string, args map[string]any, ok string) (any, error) {
	if ok == "always" {
		if err := c.Store.exec(ctx, `INSERT OR IGNORE INTO page_book (canvas_id) VALUES (?)`, canvas); err != nil {
			return nil, err
		}
	} else if ok != "once" {
		var n int
		if err := c.Store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_book WHERE canvas_id = ?`, canvas).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, &PageAsk{Title: "your notebook"}
		}
	}
	g := bookArgs(args)
	switch do {
	case "state":
		return c.Store.BookState(ctx), nil
	case "list":
		f, err := bookFilter(g)
		if err != nil {
			return nil, err
		}
		l, err := c.FindEntries(ctx, f)
		if l == nil {
			l = []cards.Entry{}
		}
		for i, size := 0, 0; i < len(l); i++ {
			if size += len(l[i].Text); size > 4<<20 {
				return nil, errors.New("that is too much at once; ask for less")
			}
		}
		return l, err
	case "save":
		return c.patchEntry(ctx, args)
	case "tick":
		return c.Tick(ctx, g.id("id"), !g.has("done") || g.yes("done"))
	case "remove", "restore":
		return true, c.DropEntry(ctx, g.id("id"), do == "restore")
	}
	return nil, errors.New("the notebook can't do that: " + do)
}

// patchEntry changes the fields that are given, or makes a new entry of them.
func (c *Chat) patchEntry(ctx context.Context, args map[string]any) (cards.Entry, error) {
	g := bookArgs(args)
	e, id := cards.Entry{Kind: g.str("kind")}, g.id("id")
	if id != "" {
		var err error
		if e, err = c.Store.Entry(ctx, id); err != nil {
			return e, err
		}
		if e.Gone != 0 {
			return e, errors.New("this was deleted")
		}
		// What the page saw before may be old by now. Only a long text is
		// worth a refusal.
		if seen, ok := args["changed"].(float64); ok && int64(seen) != e.Changed && g.has("text") && g.str("text") != e.Text {
			return e, errChanged
		}
	}
	was := e
	if !g.has("kind") {
		g["kind"] = e.Kind
	}
	if n, ok := g["alert"].(float64); ok {
		g["alert"] = itoa(int(n))
	}
	done, ticked := g["done"]
	for _, k := range []string{"id", "at", "changed", "gone", "cut", "done", "open"} {
		delete(g, k)
	}
	for k, to := range map[string]func(){"tags": func() { e.Tags = nil }, "legs": func() { e.Legs = nil }, "phones": func() { e.Phones = nil }, "emails": func() { e.Emails = nil }} {
		if _, ok := g[k]; ok { // else what is new would be laid over the old
			to()
		}
	}
	b, err := json.Marshal(g)
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return e, errors.New("a field of the entry isn't what it should be: " + err.Error())
	}
	e.ID, e.Changed = was.ID, was.Changed
	if e, err = c.SaveEntry(ctx, e); err != nil || !ticked || e.Kind != cards.KindTodo {
		return e, err
	}
	on := false
	switch v := done.(type) {
	case bool:
		on = v
	case float64:
		on = v != 0
	}
	if on != (e.Done != 0) {
		return c.Tick(ctx, e.ID, on)
	}
	return e, nil
}
