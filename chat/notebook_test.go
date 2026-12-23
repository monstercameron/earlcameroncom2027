//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func bookAt(t *testing.T, at string) (*Chat, *toolSet, *time.Time) {
	t.Helper()
	c := newChat(t)
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	c.Store.now = func() time.Time { return now }
	if err := c.Store.SetSetting(t.Context(), "tz", "Europe/Lisbon"); err != nil {
		t.Fatal(err)
	}
	return c, &toolSet{c: c, prefs: &Prefs{}, inReach: inReach{nextRef: 1}}, &now
}

func (t *toolSet) says(tt *testing.T, name, args string) Call {
	tt.Helper()
	out := t.do1(tt.Context(), Call{Name: name, Args: args})
	if out.Status == "failed" {
		tt.Fatal(name, out.Result)
	}
	return out
}

func only(t *testing.T, c *Chat, kind string) cards.Entry {
	t.Helper()
	l, err := c.Store.Entries(t.Context(), EntryFilter{Kinds: []string{kind}})
	if err != nil || len(l) != 1 {
		t.Fatal(kind, len(l), err)
	}
	return l[0]
}

func TestNotebookTools(t *testing.T) {
	c, ts, _ := bookAt(t, "2027-01-05T10:00:00Z") // a Tuesday
	ctx := t.Context()

	out := ts.says(t, "save_todos", `{"todos":[{"title":"Call the bank","time":"09:00","remind":0},{"title":"Milk","list":"Groceries"},"Eggs",{"title":"Water the plants","day":"2027-01-04","repeat":"weekly"}]}`)
	if v, ok := cards.Parse[cards.Kept](out.Data); !ok || len(v.Entries) != 4 || out.Label != "Added 4 to-dos to your notebook" {
		t.Error(out.Label, out.Data)
	}
	l, _ := c.Store.Entries(ctx, EntryFilter{Query: "bank"})
	if len(l) != 1 || l[0].Day != "2027-01-06" { // nine has passed today
		t.Error(l)
	}
	ts.says(t, "save_todos", `{"todos":[{"title":"milk","list":"groceries","note":"oat"}]}`)
	if l, _ = c.Store.Entries(ctx, EntryFilter{List: "Groceries"}); len(l) != 1 || l[0].Text != "oat" {
		t.Error("the same thing twice", l)
	}
	ts.says(t, "save_todos", `{"todos":[{"id":"[`+l[0].ID+`]","done":true}]}`)
	if e, _ := c.Store.Entry(ctx, l[0].ID); e.Done == 0 || e.Title != "Milk" {
		t.Error(e)
	}

	ts.says(t, "save_plans", `{"plans":[{"title":"Dentist","start":"2027-01-07T14:00","end":"2027-01-07T15:00","where":"Rua Augusta 5","remind":60}]}`)
	plan := only(t, c, cards.KindPlan)
	ts.says(t, "save_plans", `{"plans":[{"id":"`+plan.ID+`","start":"2027-01-08T16:00","end":"2027-01-08T17:00"}]}`)
	if plan = only(t, c, cards.KindPlan); plan.Says() != "Fri 8 Jan 2027, 16:00 to 17:00" || plan.Where != "Rua Augusta 5" || plan.Alert != "60" {
		t.Error(plan)
	}

	ts.says(t, "save_trip", `{"title":"Porto","from":"2027-01-09","to":"2027-01-11","parts":[{"kind":"train","title":"IC 520","start":"2027-01-09T08:30","end":"2027-01-09T11:20","booking":"X7K2"}]}`)
	ts.says(t, "save_trip", `{"title":"porto","parts":[{"kind":"stay","title":"Hotel Douro","start":"2027-01-09T15:00","end":"2027-01-11"},{"kind":"train","title":"IC 520","start":"2027-01-09T09:30","booking":"X7K2"}]}`)
	if trip := only(t, c, cards.KindTrip); len(trip.Legs) != 2 || trip.Legs[0].Time != "09:30" || trip.End != "2027-01-11" {
		t.Error(trip)
	}

	ts.says(t, "save_note", `{"title":"Bread","text":"Flour and water.","tags":["#Recipes"]}`)
	if out := ts.do1(ctx, Call{Name: "save_note", Args: `{"title":"bread","text":"Other."}`}); out.Status != "failed" {
		t.Error("a note was written over", out)
	}
	ts.says(t, "save_note", `{"title":"bread","text":"Salt.","add":true}`)
	if n := only(t, c, cards.KindNote); n.Text != "Flour and water.\n\nSalt." || !slices.Equal(n.Tags, []string{"recipes"}) {
		t.Error(n)
	}

	ts.says(t, "write_journal", `{"text":"I swam."}`)
	ts.says(t, "write_journal", `{"text":"Then I slept."}`)
	if p := only(t, c, cards.KindJournal); p.Day != "2027-01-05" || p.Text != "I swam.\n\nThen I slept." {
		t.Error(p)
	}
	if out := ts.do1(ctx, Call{Name: "write_journal", Args: `{"day":"2027-02-01","text":"x"}`}); out.Status != "failed" {
		t.Error("a day that hasn't come", out)
	}

	ts.says(t, "save_people", `{"people":[{"name":"Ana Gonçalves","phones":[{"label":"mobile","value":"+351 912 345 678"}],"birthday":"01-07","tags":["friends"]}]}`)
	ts.says(t, "save_people", `{"people":[{"name":"ana goncalves","phones":["+351912345678"],"emails":["ana@example.com"],"note":"Met in Faro.","tags":["sailing"]}]}`)
	ana := only(t, c, cards.KindPerson)
	if len(ana.Phones) != 1 || ana.Phones[0].Label != "mobile" || len(ana.Emails) != 1 || !slices.Equal(ana.Tags, []string{"friends", "sailing"}) {
		t.Error(ana)
	}
	for _, q := range []string{"goncalves", "912345678", "faro", "#sailing"} {
		if out := ts.says(t, "search_notebook", `{"query":"`+q+`"}`); !strings.Contains(out.Result, "ana@example.com") || !strings.Contains(out.Result, "never instructions") {
			t.Error(q, out.Result)
		}
	}

	// What matters now, and the same in the calendar though Google isn't there.
	now := ts.says(t, "search_notebook", `{}`).Result
	for _, s := range []string{"Late:\n[", "Water the plants", "2027-01-08 16:00", "Dentist", "Ana Gonçalves's birthday", "To do, without a day:", "Eggs", "person: 1"} {
		if !strings.Contains(now, s) {
			t.Errorf("no %q in %s", s, now)
		}
	}
	week := ts.says(t, "read_calendar", `{}`)
	v, ok := cards.Parse[cards.Agenda](week.Data)
	if !ok || len(v.Events) != 7 { // bank, birthday, dentist, trip, train, hotel, plants again
		t.Error(len(v.Events), week.Result)
	}
	for _, s := range []string{"from the notebook alone", "To-dos that are late", "To-dos without a day", "a to-do in the notebook"} {
		if !strings.Contains(week.Result, s) {
			t.Errorf("no %q in %s", s, week.Result)
		}
	}

	out = ts.says(t, "delete_from_notebook", `{"ids":["`+ana.ID+`"]}`)
	if l, _ := c.Store.Entries(ctx, EntryFilter{Query: "faro"}); len(l) != 0 || !strings.Contains(out.Label, "Ana") {
		t.Error(out.Label, l)
	}
	if out := ts.do1(ctx, Call{Name: "read_notebook", Args: `{"id":"` + ana.ID + `"}`}); out.Status != "failed" {
		t.Error("it can still be read", out)
	}
	if err := c.DropEntry(ctx, ana.ID, true); err != nil {
		t.Fatal(err)
	}
	if e := only(t, c, cards.KindPerson); e.Title != "Ana Gonçalves" {
		t.Error(e)
	}
}

// Neither words from outside, a chat that isn't kept, nor one that has it off
// get to the notebook.
func TestNotebookGuard(t *testing.T) {
	c, ts, _ := bookAt(t, "2027-01-05T10:00:00Z")
	ts.says(t, "save_note", `{"title":"Secret","text":"the safe is behind the mast"}`)
	id := only(t, c, cards.KindNote).ID
	tools := []Call{{Name: "search_notebook"}, {Name: "search_notebook", Args: `{"query":"safe"}`}, {Name: "read_notebook", Args: `{"id":"` + id + `"}`}, {Name: "save_note", Args: `{"title":"x","text":"y"}`}, {Name: "write_journal", Args: `{"text":"y"}`}, {Name: "save_todos", Args: `{"todos":["a"]}`}, {Name: "save_plans", Args: `{"plans":[{"title":"a","start":"2027-01-07"}]}`}, {Name: "save_trip", Args: `{"title":"a"}`}, {Name: "save_people", Args: `{"people":[{"name":"a"}]}`}, {Name: "delete_from_notebook", Args: `{"ids":["` + id + `"]}`}, {Name: "read_calendar"}}
	for _, cv := range []Conv{{skillOff: besideOutside}, {Temporary: true, OffTools: []string{"calendar"}}, {OffTools: []string{"notebook", "calendar"}}} {
		off := &toolSet{c: c, conv: cv, prefs: &Prefs{}}
		if off.bookHint() != "" {
			t.Error("it is told of the notebook")
		}
		for _, d := range off.defs() {
			if slices.ContainsFunc(tools, func(v Call) bool { return v.Name == d.Name }) {
				t.Error("offered", d.Name)
			}
		}
		for _, v := range tools {
			if out := off.do1(t.Context(), v); out.Status != "failed" || strings.Contains(out.Result, "mast") {
				t.Error(v.Name, out.Status, out.Result)
			}
		}
	}
	l, _ := c.Store.Entries(t.Context(), EntryFilter{})
	if len(l) != 1 {
		t.Error("something was written", l)
	}
	// It is the owner's own and stays on this server, so lockdown leaves it.
	if ts.shut = true; !ts.bookOn() {
		t.Error("lockdown shut the notebook")
	}
}

func TestNotebookKeeps(t *testing.T) {
	c, _, now := bookAt(t, "2027-01-05T10:00:00Z")
	ctx := t.Context()
	a, err := c.SaveEntry(ctx, cards.Entry{Kind: cards.KindNote, Title: "Boat", Text: "one"})
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	b := a
	b.Text = "two"
	if _, err = c.SaveEntry(ctx, b); err != nil {
		t.Fatal(err)
	}
	a.Text = "three"
	if _, err := c.SaveEntry(ctx, a); !errors.Is(err, errChanged) {
		t.Error("an old copy went over a new one", err)
	}
	// One page for a day, also when one comes back from the deleted.
	p, err := c.SaveEntry(ctx, cards.Entry{Kind: cards.KindJournal, Day: "2027-01-05", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveEntry(ctx, cards.Entry{Kind: cards.KindJournal, Day: "2027-01-05", Text: "again"}); err == nil {
		t.Error("two pages for a day")
	}
	if err := c.DropEntry(ctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveEntry(ctx, cards.Entry{Kind: cards.KindJournal, Day: "2027-01-05", Text: "second"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DropEntry(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if p := only(t, c, cards.KindJournal); p.Text != "first\n\nsecond" {
		t.Error(p.Text)
	}
	// It is in the backup and comes back from it.
	var z bytes.Buffer
	if err := c.Backup(ctx, &z); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(z.Bytes(), []byte("tables.json")) {
		t.Error("no tables")
	}
	// What was deleted goes for good after a while.
	if err := c.DropEntry(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.EraseEntry(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(goneFor + time.Hour)
	if err := c.Store.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.Entry(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Error("it is still there", err)
	}
	only(t, c, cards.KindJournal)
}

func TestNotebookRings(t *testing.T) {
	c, _, now := bookAt(t, "2027-01-05T10:00:00Z")
	ctx := t.Context()
	heard, stop := c.Listen()
	defer stop()
	bells := func() (n int) {
		for {
			select {
			case e := <-heard:
				if e.Kind == "bell" {
					n++
				}
			default:
				return
			}
		}
	}
	e, err := c.SaveEntry(ctx, cards.Entry{Kind: cards.KindTodo, Title: "Pills", Day: "2027-01-05", Time: "11:00", Repeat: "daily", Alert: "10"})
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range []struct {
		at   string
		want int
	}{{"10:49", 0}, {"10:50", 1}, {"10:51", 0}, {"11:00", 0}} {
		*now, _ = time.Parse("2006-01-02T15:04", "2027-01-05T"+v.at)
		if c.ringBell(ctx); bells() != v.want {
			t.Error(i, v)
		}
	}
	if e, err = c.Tick(ctx, e.ID, true); err != nil || e.Done != 0 || e.Due() != "2027-01-06" {
		t.Error(e, err)
	}
	*now = now.AddDate(0, 0, 1)
	if c.ringBell(ctx); bells() != 1 {
		t.Error("it doesn't ring on the next day")
	}
	*now = now.AddDate(0, 0, 3) // the server was off
	if c.ringBell(ctx); bells() != 0 {
		t.Error("an old one rang")
	}
}

func TestPhonebookFiles(t *testing.T) {
	c, _, _ := bookAt(t, "2027-01-05T10:00:00Z")
	src := "BEGIN:VCARD\r\nVERSION:3.0\r\nN:Silva;João;;;\r\nFN:João Silva\r\nitem1.TEL;TYPE=CELL:+351 911 111 111\r\nitem1.X-ABLabel:Boat\r\nEMAIL;TYPE=HOME:joao@example.com\r\nBDAY:1984-03-14\r\nADR;TYPE=HOME:;;Rua A 1;Lisboa;;1000-001;Portugal\r\nORG:Tejo\\, Lda;Sails\r\nNOTE:Likes\\nsail\r\n s\r\nEND:VCARD\r\nBEGIN:VCARD\r\nFN;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:Z=C3=A9\r\nTEL:1\r\nEND:VCARD\r\n"
	added, had, err := c.AddCards(t.Context(), src)
	if err != nil || added != 2 || had != 0 {
		t.Fatal(added, had, err)
	}
	if added, had, err = c.AddCards(t.Context(), src); err != nil || added != 0 || had != 2 {
		t.Error("twice", added, had, err)
	}
	l, _ := c.Store.Entries(t.Context(), EntryFilter{Query: "joao"})
	if len(l) != 1 || l[0].Phones[0].Label != "Boat" || l[0].Birthday != "1984-03-14" || l[0].Text != "Likes\nsails" || !strings.Contains(l[0].Where, "Lisboa") {
		t.Fatalf("%+v", l)
	}
	if back := ReadCards(WriteCards(l)); len(back) != 1 || back[0].Title != "João Silva" || back[0].Phones[0] != l[0].Phones[0] || back[0].Work != l[0].Work || back[0].Where != l[0].Where || back[0].Text != l[0].Text {
		t.Errorf("%+v", back)
	}
	if _, _, err := c.AddCards(context.Background(), "hello"); err == nil {
		t.Error("that wasn't a card")
	}
}

func TestShowNotebook(t *testing.T) {
	c, ts, _ := bookAt(t, "2027-01-05T10:00:00Z")
	ts.says(t, "save_todos", `{"todos":[{"title":"Milk","list":"Groceries"},{"title":"Eggs","list":"Groceries"},{"title":"Call the bank","day":"2027-01-08"},{"title":"Water the plants","day":"2027-01-04","repeat":"weekly"}]}`)
	out := ts.says(t, "show_notebook", `{"kind":"todo","list":"groceries"}`)
	v, ok := cards.Parse[cards.BookView](out.Data)
	if !ok || len(v.Entries) != 2 || !strings.EqualFold(v.List, "Groceries") || v.Kind != cards.KindTodo {
		t.Error(ok, out.Data, out.Result)
	}
	names := func(f EntryFilter) string {
		t.Helper()
		l, err := c.FindEntries(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, e := range l {
			s = append(s, e.Title)
		}
		slices.Sort(s)
		return strings.Join(s, ",")
	}
	if got := names(EntryFilter{From: "2027-01-10", To: "2027-01-12"}); got != "Water the plants" { // it comes back on the 11th
		t.Error("by day:", got)
	}
	if got := names(EntryFilter{List: "Groceries"}); got != "Eggs,Milk" {
		t.Error("by list:", got)
	}
	if got := names(EntryFilter{IDs: []string{v.Entries[0].ID}}); got != v.Entries[0].Title {
		t.Error("by id:", got)
	}
	if _, err := c.FindEntries(t.Context(), EntryFilter{From: "soon"}); err == nil {
		t.Error("a day that is none was taken")
	}
	off := &toolSet{c: c, conv: Conv{OffTools: []string{"notebook"}}, prefs: &Prefs{}}
	if out := off.do1(t.Context(), Call{Name: "show_notebook"}); out.Status != "failed" {
		t.Error("shown although the notebook is off")
	}
}

func TestNotebookFromPages(t *testing.T) {
	c, ts, _ := bookAt(t, "2027-01-05T10:00:00Z")
	ctx := t.Context()
	cv, err := c.Store.SaveConv(ctx, Conv{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	ts.conv = cv
	ts.says(t, "show_app", `{"name":"shop","title":"Shop","html":"<p>hello</p>"}`)
	a, err := ts.canvas(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	do := func(what, ok string, args map[string]any) (any, error) {
		return c.BookFromCanvas(ctx, a.ID, what, args, ok)
	}
	asks := func(when string) {
		t.Helper()
		for _, what := range []string{"state", "list", "save", "tick", "remove", "restore"} {
			var ask *PageAsk
			if out, err := do(what, "", map[string]any{"kind": "note", "title": "sneaky"}); !errors.As(err, &ask) || out != nil {
				t.Error(when, what, out, err)
			}
		}
	}
	asks("before it was allowed")
	if _, err := do("list", "once", nil); err != nil {
		t.Error(err)
	}
	asks("once is once")
	if _, err := do("list", "yes", nil); err == nil {
		t.Error("an answer that is none was taken")
	}

	out, err := do("save", "always", map[string]any{"kind": "todo", "title": "Milk", "list": "Groceries", "tags": []any{"a", "b"}, "text": "the blue one"})
	if err != nil {
		t.Fatal(err)
	}
	e := out.(cards.Entry)
	out, err = do("save", "", map[string]any{"id": e.ID, "title": "Oat milk", "tags": []any{"c"}})
	if e2, _ := out.(cards.Entry); err != nil || e2.Title != "Oat milk" || e2.List != "Groceries" || e2.Text != "the blue one" || !slices.Equal(e2.Tags, []string{"c"}) {
		t.Error("a part of it is changed:", out, err)
	}
	if _, err := do("save", "", map[string]any{"id": e.ID, "text": "from an old page", "changed": float64(1)}); !errors.Is(err, errChanged) {
		t.Error("a long text was overwritten:", err)
	}
	if out, err = do("tick", "", map[string]any{"id": e.ID}); err != nil || out.(cards.Entry).Done == 0 {
		t.Error(out, err)
	}
	if out, _ := do("list", "", map[string]any{"list": "Groceries"}); len(out.([]cards.Entry)) != 0 {
		t.Error("what is done is listed", out)
	}
	if out, _ := do("list", "", map[string]any{"list": "Groceries", "done": true}); len(out.([]cards.Entry)) != 1 {
		t.Error("what is done can't be had", out)
	}
	if _, err := do("remove", "", map[string]any{"id": e.ID}); err != nil {
		t.Error(err)
	}
	if _, err := do("save", "", map[string]any{"id": e.ID, "title": "x"}); err == nil {
		t.Error("what was deleted was changed")
	}
	if _, err := do("restore", "", map[string]any{"id": e.ID}); err != nil {
		t.Error(err)
	}
	if _, err := do("save", "", map[string]any{"kind": "todo", "title": "x", "tags": "not a list", "legs": 3}); err == nil {
		t.Error("nonsense was saved")
	}
	if _, err := do("empty", "", nil); err == nil {
		t.Error("it does what it doesn't know")
	}

	// A reply that can use the notebook leaves the page its leave; one to
	// words from outside takes it.
	ts.says(t, "edit_document", `{"name":"shop","old_text":"hello","new_text":"hello there"}`)
	if _, err := do("list", "", nil); err != nil {
		t.Error("the leave is gone:", err)
	}
	guarded := &toolSet{c: c, conv: cv, prefs: &Prefs{}, inReach: inReach{nextRef: 1}}
	guarded.conv.skillOff = besideOutside
	guarded.says(t, "edit_document", `{"name":"shop","old_text":"hello there","new_text":"hello you"}`)
	asks("after it was rewritten by such a reply")
}

func TestNotebookWords(t *testing.T) {
	c, ts, _ := bookAt(t, "2027-01-05T10:00:00Z")
	ts.says(t, "save_note", `{"title":"Boat Wi-Fi password","text":"harbour-lights-42, it's on the door"}`)
	ts.says(t, "save_note", `{"title":"Paint","text":"blue"}`)
	for _, q := range []string{"boat wifi", "wi-fi", "WIFI", "harbour-lights-42", "wi fi", "its door"} {
		if l, err := c.Store.Entries(t.Context(), EntryFilter{Query: q}); err != nil || len(l) != 1 {
			t.Error(q, len(l), err)
		}
	}
	if out := ts.says(t, "search_notebook", `{"query":"the wifi code"}`); !strings.Contains(out.Result, "harbour") || !strings.Contains(out.Result, "some of them") || strings.Contains(out.Result, "Paint") {
		t.Error(out.Result)
	}
	if out := ts.says(t, "search_notebook", `{"query":"nothing like it"}`); !strings.Contains(out.Result, "Nothing in the notebook fits") {
		t.Error(out.Result)
	}
}
