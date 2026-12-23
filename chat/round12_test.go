//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Several changes made before the first one is answered, to what was on
// screen all along.
func TestChangesInARow(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	deck := "# One\n\n- aaa\n\nNotes: Say hello\n\n---\n\n# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n"
	put := func(slide int, was, now string) SlideEdit {
		at := strings.Index(Slides(deck)[slide].Body, "aaa")
		return SlideEdit{Do: "put", Slide: slide, From: at, To: at + 3, Was: was, Value: now}
	}
	for name, v := range map[string]struct {
		do   []SlideEdit
		want string
	}{
		"a bullet twice": {[]SlideEdit{put(0, "aaa", "first"), put(0, "first", "second")}, strings.Replace(deck, "aaa", "second", 1)},
		"notes":          {[]SlideEdit{{Do: "notes", Value: "Say hi"}, {Do: "notes", Value: "Say goodbye"}}, strings.Replace(deck, "hello", "goodbye", 1)},
		"themes":         {[]SlideEdit{{Do: "theme", Value: "night"}, {Do: "theme", Value: "paper"}}, "@@ theme paper\n\n" + deck},
		"layouts":        {[]SlideEdit{{Do: "layout", Value: "big"}, {Do: "layout", Value: "quote"}}, "@@ layout quote\n" + deck},
		"back to none":   {[]SlideEdit{{Do: "layout", Value: "big"}, {Do: "layout"}}, deck},
		"moved":          {[]SlideEdit{{Do: "move", Slide: 0, To: 2}, put(0, "aaa", "AAA")}, "# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n\n---\n\n# One\n\n- AAA\n\nNotes: Say hello\n"},
		"one gone":       {[]SlideEdit{{Do: "delete", Slide: 0}, {Do: "layout", Slide: 2, Value: "big"}}, "# Two\n\n- bbb\n\n---\n\n@@ layout big\n# Three\n\n- ccc\n"},
	} {
		a := must(c.Store.OwnCanvas(ctx, "", "D", "slides", "", deck))
		at := c.Store.Shown(a.ID, deck)
		got := ""
		for _, e := range v.do {
			d, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, At: at, Deck: &e})
			if err != nil {
				t.Error(name, err)
			}
			got = d.Text
		}
		if got != v.want {
			t.Errorf("%s:\n%s", name, got)
		}
	}

	page := "<h1>One</h1><p>two</p><p>three</p>"
	a := must(c.Store.OwnCanvas(ctx, "", "P", "html", "", page))
	at := c.Store.Shown(a.ID, page)
	got := ""
	for _, e := range []TouchEdit{{Do: "text", At: 1, Tag: "p", Old: "two", Text: "2"}, {Do: "remove", At: 0, Tag: "h1"}, {Do: "text", At: 2, Tag: "p", Old: "three", Text: "3"}, {Do: "text", At: 1, Tag: "p", Old: "2", Text: "two"}} {
		d, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, At: at, Page: &e})
		if err != nil {
			t.Error(err)
		}
		got = d.Text
	}
	if got != "<p>two</p><p>3</p>" {
		t.Error(got)
	}

	n := func(i int) *int { return &i }
	note := func(text, color string) BoardItem {
		return BoardItem{ID: "a", Type: "note", Text: text, Color: color, X: n(0), Y: n(0)}
	}
	src := BoardText([]BoardItem{note("Hello", "yellow")})
	a = must(c.Store.OwnCanvas(ctx, "", "B", "board", "", src))
	at = c.Store.Shown(a.ID, src)
	for _, v := range []BoardItem{note("Hallo", "pink"), note("Hello", "yellow")} {
		d, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, At: at, Board: &BoardEdit{Items: []BoardItem{v}}})
		if err != nil {
			t.Error(err)
		}
		got = d.Text
	}
	if got != sized(src) {
		t.Error(got)
	}
}

// sized is a board with the sizes that things have if none is given.
func sized(s string) string { l, _ := Board(s); return BoardText(l) }

func TestJoinDecksAndBoards(t *testing.T) {
	base := "# One\n\n- aaa\n\n---\n\n# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n"
	// One moves a slide that the other changes, and each adds one.
	mine := "# New\n\n---\n\n# One\n\n- AAA\n\n---\n\n# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n"
	theirs := "@@ theme night\n\n# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n\n---\n\n# Four\n\n---\n\n# One\n\n- aaa\n"
	got, lost := joinDecks(base, mine, theirs)
	if want := "@@ theme night\n\n# New\n\n---\n\n# Two\n\n- bbb\n\n---\n\n# Three\n\n- ccc\n\n---\n\n# Four\n\n---\n\n# One\n\n- AAA\n"; got != want || len(lost) > 0 {
		t.Errorf("%s %q", got, lost)
	}
	if _, lost = joinDecks(base, strings.Replace(base, "aaa", "x", 1), strings.Replace(base, "aaa", "y", 1)); len(lost) != 1 || lost[0] != "- y" {
		t.Errorf("%q", lost)
	}
	n := func(i int) *int { return &i }
	it := func(id, text string, x int) BoardItem {
		return BoardItem{ID: id, Type: "note", Text: text, X: n(x), Y: n(0)}
	}
	b := func(l ...BoardItem) string { return BoardText(l) }
	if got, _ := joinBoards(b(it("a", "A", 0), it("b", "B", 300), it("c", "C", 600)), b(it("a", "A!", 0), it("c", "C", 600), it("d", "D", 900)), b(it("a", "A", 50), it("b", "B", 300), it("e", "E", 1200))); got != sized(b(it("a", "A!", 50), it("d", "D", 900), it("e", "E", 1200))) {
		t.Error(got)
	}
}

func TestRenamedBesideNew(t *testing.T) {
	base := "=== Sheet1 ===\nFood,Price\nEggs,4\nMilk,2\n"
	got := MergeCanvas("sheet", base, "=== Food ===\nFood,Price\nEggs,4\nMilk,2\n", "=== Sheet1 ===\nFood,Price\nEggs,5\nMilk,2\nTea,3\n=== Summary ===\nAll,=SUM(Sheet1!B2:B4)\n")
	if got != "=== Food ===\nFood,Price\nEggs,5\nMilk,2\nTea,3\n\n=== Summary ===\nAll,=SUM(Food!B2:B4)\n" {
		t.Error(got)
	}
	f := follow(Sheets(base), Sheets("=== New ===\n1\n=== Food ===\nFood,Price\nEggs,4\nMilk,2\n"))
	if f.sheets[0] != 1 {
		t.Error(f.sheets)
	}
	// Both put in a sheet of one name.
	if got = MergeCanvas("sheet", base, base+"=== More ===\n1\n", base+"=== More ===\n1\n2\n"); strings.Count(got, "=== More") != 1 {
		t.Error(got)
	}
}

func TestCardByHand(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	shut, open := must(c.Store.SaveConv(ctx, Conv{Title: "A"})), must(c.Store.SaveConv(ctx, Conv{Title: "B"}))
	for _, v := range []struct{ conv, front string }{{shut.ID, "one"}, {open.ID, "two"}} {
		if _, _, err := c.Learn(ctx, "Words", v.conv, []cards.Flash{{Front: v.front, Back: "x"}}, []string{v.front}, true); err != nil {
			t.Fatal(err)
		}
	}
	_ = c.Store.exec(ctx, `UPDATE conversations SET locked = 1 WHERE id = ?`, shut.ID)
	if err := c.ChangeCard(ctx, studyID("words"), "", cards.Flash{Front: "mine", Back: "y"}); err != nil {
		t.Fatal(err)
	}
	fronts := func(d Study) string {
		b, _ := json.Marshal(d.Cards)
		return string(b)
	}
	d := must(c.Store.StudyDeck(ctx, studyID("words")))
	if o, _ := c.Store.OpenStudy(ctx, d); strings.Contains(fronts(o), "one") || !strings.Contains(fronts(o), "mine") {
		t.Error(fronts(o))
	}
	// A locked chat's back doesn't show on an open chat's card.
	if _, _, err := c.Learn(ctx, "Words", shut.ID, []cards.Flash{{Front: "two", Back: "secret"}}, []string{"two"}, true); err != nil {
		t.Fatal(err)
	}
	d = must(c.Store.StudyDeck(ctx, studyID("words")))
	if o, _ := c.Store.OpenStudy(ctx, d); strings.Contains(fronts(o), "secret") || len(o.Cards) != 0 {
		t.Error(fronts(o))
	}
	_, _, _ = c.Learn(ctx, "Words", open.ID, []cards.Flash{{Front: "two", Back: "z"}}, []string{"two"}, true)
	_ = c.Store.Delete(ctx, shut.ID, KeepCanvases)
	if d = must(c.Store.StudyDeck(ctx, studyID("words"))); len(d.Cards) != 2 || !strings.Contains(fronts(d), "mine") {
		t.Error(fronts(d))
	}
}

func TestKeepNote(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	cv, _ := c.Store.SaveConv(ctx, Conv{Title: "Boats [old]"})
	a, err := c.Store.KeepNote(ctx, cv.ID, "Oars first.\nThen the sail.")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Store.KeepNote(ctx, cv.ID, "Tar the hull.")
	if err != nil || b.ID != a.ID {
		t.Fatal(err, a.ID, b.ID)
	}
	text, _, _ := c.Store.CanvasContent(ctx, a.ID, 0)
	if !strings.HasPrefix(text, "# Notes\n\n> Oars first.\n> Then the sail.\n\n[Boats (old)](/chat?c="+cv.ID+"), ") || !strings.Contains(text, "\n\n> Tar the hull.\n") {
		t.Error(text)
	}
	if n := c.Store.NotesFrom(ctx, cv.ID); n != 2 {
		t.Error("passages of the chat in the notes:", n)
	}
	if err := errors.Join(c.Store.DropNotes(ctx, cv.ID), c.Store.Lock(ctx, cv.ID, true)); err != nil {
		t.Fatal(err)
	}
	text, _, _ = c.Store.CanvasContent(ctx, a.ID, 0)
	if c.Store.NotesFrom(ctx, cv.ID) != 0 || strings.Contains(text, cv.ID) || !strings.Contains(text, "# Notes") {
		t.Error(text)
	}
	if _, err := c.Store.KeepNote(ctx, cv.ID, "secret"); err == nil {
		t.Error("a locked chat's words are kept in the open")
	}
	_ = c.Store.DeleteCanvas(ctx, a.ID)
	if b, err = c.Store.KeepNote(ctx, "", "Again."); err != nil || b.ID == a.ID {
		t.Error(err)
	}
}

func TestSheetSource(t *testing.T) {
	l := Sheets("=== Orders ===\n@@ source mcp_shop_orders {\"month\": \"May\"}\n@@ width A 20\nCrate,Weight\nFigs,12\n")
	if v, ok := l[0].Source(); !ok || v.Tool != "mcp_shop_orders" || v.Args["month"] != "May" || len(l[0].Rows) != 2 {
		t.Errorf("%+v %v %q", v, ok, l[0].Rows)
	}
	if !strings.Contains(SheetText(l), "@@ source mcp_shop_orders {\"month\": \"May\"}\n") {
		t.Error(SheetText(l))
	}
	for _, s := range []string{"@@ source run_code {}\nA\n", "@@ source mcp_x {no\nA\n", "A\n"} {
		if _, ok := Sheets(s)[0].Source(); ok {
			t.Error(s)
		}
	}
}

// A change taken back before the first answer puts things where they were.
func TestQuickUndo(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	deck := "# A\n\n---\n\n# B\n\n---\n\n# C\n\n---\n\n# D\n"
	a := must(c.Store.OwnCanvas(ctx, "", "D", "slides", "", deck))
	at := c.Store.Shown(a.ID, deck)
	edit := func(e SlideEdit) CanvasSaved {
		t.Helper()
		return must(c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, At: at, Deck: &e}))
	}
	d := edit(SlideEdit{Do: "delete", Slide: 0})
	if s, ok := c.Store.SeenSlide(a.ID, "x", at, d.Text, 2); !ok || s != "# C" {
		t.Error("the slide on screen is another one", s)
	}
	if _, ok := c.Store.SeenSlide(a.ID, "x", at, d.Text, 0); ok {
		t.Error("a deleted slide is still there")
	}
	d = edit(SlideEdit{Do: "restore", Text: d.Was, Now: d.Text})
	if at = d.Stamp; d.Text != deck {
		t.Fatal(d.Text)
	}
	if d = edit(SlideEdit{Do: "delete", Slide: 2}); d.Text != "# A\n\n---\n\n# B\n\n---\n\n# D\n" {
		t.Error(d.Text)
	}
	// Two gone and one of them back.
	at = c.Store.Shown(a.ID, d.Text)
	edit(SlideEdit{Do: "delete", Slide: 0})
	d = edit(SlideEdit{Do: "delete", Slide: 1})
	edit(SlideEdit{Do: "restore", Text: d.Was, Now: d.Text})
	if d = edit(SlideEdit{Do: "layout", Slide: 1, Value: "big"}); d.Text != "@@ layout big\n# B\n\n---\n\n# D\n" {
		t.Error(d.Text)
	}

	page := "<h1>One</h1><p>two</p><p>three</p>"
	a = must(c.Store.OwnCanvas(ctx, "", "P", "html", "", page))
	at = c.Store.Shown(a.ID, page)
	touch := func(e TouchEdit) CanvasSaved {
		t.Helper()
		return must(c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, At: at, Page: &e}))
	}
	d = touch(TouchEdit{Do: "remove", At: 0, Tag: "h1"})
	touch(TouchEdit{Do: "restore", Text: d.Was, Now: d.Text})
	if d = touch(TouchEdit{Do: "remove", At: 1, Tag: "p"}); d.Text != "<h1>One</h1><p>three</p>" {
		t.Error(d.Text)
	}

	a = must(c.Store.OwnCanvas(ctx, "", "B", "board", "", ""))
	if _, err := c.Store.EditCanvas(ctx, a, CanvasEdit{By: "x", At: "unknown", Board: &BoardEdit{}}); err != ErrNoBase {
		t.Error(err)
	}
}

func TestRefill(t *testing.T) {
	fill := func(src string, rows ...[]string) string {
		t.Helper()
		out, err := EditSheet(src, SheetEdit{Do: "refill", Cells: rows})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const top = "@@ source mcp_x\n"
	src := top + "Crate,Kg,Twice\nFigs,1,=B2*2\nOats,2,=B3*2\nTotal,=SUM(B2:B3),=C2/B$4\n"
	d := fill(src, []string{"Crate", "Kg"}, []string{"Figs", "1"}, []string{"Rye", "5"}, []string{"Oats", "2"})
	want := top + "@@ sourced A1:B4\nCrate,Kg,Twice\nFigs,1,=B2*2\nRye,5,=B3*2\nOats,2,=B4*2\nTotal,=SUM(B2:B4),=C2/B$5\n"
	if d != want {
		t.Errorf("more rows:\n%s", d)
	}
	// Fewer: the total stays where it is.
	d = fill(d, []string{"Crate", "Kg"}, []string{"Figs", "7"})
	if want = top + "@@ sourced A1:B4\nCrate,Kg,Twice\nFigs,7,=B2*2\n,,=B3*2\n,,=B4*2\nTotal,=SUM(B2:B4),=C2/B$5\n"; d != want {
		t.Errorf("fewer rows:\n%s", d)
	}
	// A new column goes between them and the owner's.
	d = fill(d, []string{"Crate", "Kg", "Pier"}, []string{"Figs", "7", "North"})
	if !strings.Contains(d, "Crate,Kg,Pier,Twice\nFigs,7,North,=B2*2\n") || !strings.Contains(d, "sourced A1:C4") {
		t.Errorf("a new column:\n%s", d)
	}
	if d = fill("A\n", []string{"A"}, []string{`="=x"`}); Sheets(d)[0].Rows[1][0] != `="=x"` {
		t.Error(d)
	}
}

// Words in cells aren't read as the names of sheets or lines about looks.
func TestSheetWords(t *testing.T) {
	l := []Sheet{{Name: "One", Rows: [][]string{{"@@ width A 20", "x"}, {"=== Two ==="}, {"=== a", "b ==="}, {"up\n=== Two ===\ndown", "y"}}}, {Name: "Two", Rows: [][]string{{"=== Two ===", "z\"z"}}}}
	got := Sheets(SheetText(l))
	if len(got) != 2 || len(got[0].Rows) != 4 || len(got[0].Dress) > 0 || got[0].Rows[0][0] != "@@ width A 20" || got[0].Rows[1][0] != "=== Two ===" || got[0].Rows[2][1] != "b ===" || got[0].Rows[3][1] != "y" || got[1].Rows[0][1] != "z\"z" {
		t.Errorf("%q\n%s", got, SheetText(l))
	}
	if a := SheetText(got); a != SheetText(Sheets(a)) {
		t.Error("it changes each time")
	}
}

func TestSwappedNames(t *testing.T) {
	a, b := Sheet{Name: "A", Rows: [][]string{{"one", "two", "three"}, {"four"}}}, Sheet{Name: "B", Rows: [][]string{{"red", "blue", "green"}, {"pink"}}}
	x, y := a, b
	x.Name, y.Name = "B", "A"
	if v := pairSheets([]Sheet{a, b}, []Sheet{x, y}); v[0] != 0 || v[1] != 1 {
		t.Error(v)
	}
	if v := pairSheets([]Sheet{a, b}, []Sheet{b, a}); v[0] != 1 || v[1] != 0 {
		t.Error(v)
	}
	x.Name = "C"
	if v := pairSheets([]Sheet{a, b}, []Sheet{x, y}); v[0] != 0 || v[1] != 1 {
		t.Error(v)
	}
}
