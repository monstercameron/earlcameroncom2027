//go:build !js || !wasm

package chat

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func formulaGives(t *testing.T, src string, cases [][2]string) {
	t.Helper()
	for _, tc := range cases {
		l := Sheets(src)
		l[0].put(0, 6, tc[0])
		var rows []string
		for _, r := range Values(l)[0].Rows {
			if len(r) > 6 && strings.Join(r[6:], "") != "" {
				rows = append(rows, strings.Join(r[6:], ","))
			}
		}
		if got := strings.Join(rows, " / "); got != tc[1] {
			t.Errorf("%s\n got %s\nwant %s", tc[0], got, tc[1])
		}
	}
}

func TestGroupsAndFunctions(t *testing.T) {
	formulaGives(t, "Port,Kind,Fish\nOslo,cod,5\nBergen,cod,7\nOslo,eel,3\nOslo,cod,1\n", [][2]string{
		{`=MMULT({1,2;3,4},{1,0;0,1})`, "1,2 / 3,4"}, {`=MMULT({1,2},{1,2})`, "#VALUE!"}, {`=FREQUENCY(C2:C5,{2,5})`, "1 / 2 / 1"}, {`=FREQUENCY(C2:C5,{5;2})`, "2 / 1 / 1"},
		{`=TRIMRANGE(A4:C9)`, "Oslo,eel,3 / Oslo,cod,1"}, {`=PERCENTOF(C2:C3,C2:C5)`, "0.75"}, {`=PERCENTOF(C2,C2:C5)*2`, "0.625"},
		{`=LAMBDA(x,x*2)(5)`, "10"}, {`=LAMBDA(x,y,x+y)(C2,C3)+1`, "13"}, {`=LET(f,LAMBDA(x,x*2),f(3)+f(1))`, "8"}, {`=LET(fact,LAMBDA(me,n,IF(n<2,1,n*me(me,n-1))),fact(fact,6))`, "720"}, {`=LET(f,LAMBDA(me,me(me)),f(f))`, "#NUM!"},
		{`=LET(f,LAMBDA(x,x+1),MAP(C2:C5,f))`, "6 / 8 / 4 / 2"}, {`=LAMBDA(x,x)`, "#CALC!"}, {`=LAMBDA(x,x)(1,2)`, "#VALUE!"}, {`=REDUCE(0,C2:C5,SUM)`, "16"},
		{`=GROUPBY(A2:A5,C2:C5,SUM)`, "Bergen,7 / Oslo,9 / Total,16"}, {`=GROUPBY(A1:A5,C1:C5,SUM,3,0)`, "Port,Fish / Bergen,7 / Oslo,9"}, {`=GROUPBY(A1:A5,C1:C5,SUM,,0,-2)`, "Oslo,9 / Bergen,7"},
		{`=GROUPBY(A2:B5,C2:C5,SUM,0,2)`, "Bergen,cod,7 / Bergen,,7 / Oslo,cod,6 / Oslo,eel,3 / Oslo,,9 / Grand Total,,16"}, {`=GROUPBY(A2:A5,C2:C5,LAMBDA(v,MAX(v)),0,0,,B2:B5="cod")`, "Bergen,7 / Oslo,5"},
		{`=GROUPBY(A2:A5,C2:C5,PERCENTOF,0,-1)`, "Total,1 / Bergen,0.4375 / Oslo,0.5625"}, {`=GROUPBY(A2:A5,C2:C4,SUM)`, "#VALUE!"}, {`=GROUPBY(A2:A5,B2:B5,COUNTA,0,0)`, "Bergen,1 / Oslo,3"},
		{`=PIVOTBY(A2:A5,B2:B5,C2:C5,SUM)`, ",cod,eel,Total / Bergen,7,,7 / Oslo,6,3,9 / Total,13,3,16"}, {`=PIVOTBY(A2:A5,B2:B5,C2:C5,SUM,0,0,-2,0)`, ",cod,eel / Oslo,6,3 / Bergen,7,"}, {`=PIVOTBY(A2:A5,B2:B5,C2:C5,PERCENTOF,0,0,,0,,,1)`, ",cod,eel / Bergen,1, / Oslo,0.666667,0.333333"},
	})
	l := Sheets("a\n")
	l[0].put(0, 6, `=LET(f,LAMBDA(x,x*2),f(3))`)
	l[0].put(5, 6, `=GROUPBY(A1:A2,A1:A2,COUNTA)`)
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := OpenFile("x.xlsx", b, nil); err != nil || !strings.Contains(o.Content, "f(3)") || !strings.Contains(o.Content, "GROUPBY(") {
		t.Error(err, o.Content)
	}
}

func TestSlashDates(t *testing.T) {
	formulaGives(t, "Day,X,N\n1/5/2026,,5\n2/10/2026,,7\n3/15/2026,,9\n", [][2]string{
		{`=COUNTIF(A2:A4,">=2/1/2026")`, "2"}, {`=SUMIF(A2:A4,"1/5/2026",C2:C4)`, "5"}, {`=SUMIFS(C2:C4,A2:A4,">=2/1/2026",A2:A4,"<3/1/2026")`, "7"}, {`=COUNTIF(A2:A4,">="&A3)`, "2"}, {`=COUNTIF(A2:A4,">="&"2/1/2026")`, "2"}, {`=COUNTIF(A2:A4,">=2026-02-01")`, "2"},
		{`=A3-A2`, "36"}, {`=IF(A2<"2/1/2026","early","late")`, "early"}, {`=A2+1`, "2026-01-06"}, {`=TEXT(A3,"yyyy-mm")`, "2026-02"}, {`=MAX(A2:A4)`, "2026-03-15"},
	})
	formulaGives(t, "Day\n1/5/2026\n13/5/2026\n", [][2]string{{`=COUNTIF(A2:A3,">=1/5/2026")`, "2"}, {`=MONTH(A2)`, "5"}, {`=A3-A2`, "12"}})
	formulaGives(t, "Version\n1.2.10\n1/2\n", [][2]string{{`=A2&"x"`, "1.2.10x"}, {`=A3&""`, "1/2"}})
	b, err := XLSX(Sheets("Day\n1/5/2026\n"))
	if err != nil {
		t.Fatal(err)
	}
	if o, err := OpenFile("x.xlsx", b, nil); err != nil || !strings.Contains(o.Content, "2026") {
		t.Error(err, o.Content)
	}
	src := "Day\n1/5/2026\n"
	if l := Sheets(src); Values(l)[0].at(1, 0) != "1/5/2026" || SheetText(l) != src {
		t.Error("the owner's words changed")
	}
}

func say(text string) func(string) (string, error) {
	return func(string) (string, error) { return text, nil }
}

func TestTwoEditors(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	versions := func(id string) (n int) {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM canvas_versions WHERE canvas_id = ?`, id).Scan(&n)
		return
	}
	a, _ := s.OwnCanvas(ctx, "", "Plan", "markdown", "", "one\ntwo\nthree\nfour")
	base := "one\ntwo\nthree\nfour"
	save := func(by, base, text string) CanvasSaved {
		t.Helper()
		d, err := s.EditCanvas(ctx, a, CanvasEdit{By: by, Amend: true, Base: &base, Change: say(text)})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	save("phone", base, "one!\ntwo\nthree\nfour")
	if d := save("laptop", base, "one\ntwo\nthree\nfour!"); d.Text != "one!\ntwo\nthree\nfour!" || !d.Joined {
		t.Errorf("%+v", d)
	}
	// Each goes on from what it saved last, and doesn't undo the other.
	if d := save("phone", "one!\ntwo\nthree\nfour", "one!!\ntwo\nthree\nfour"); d.Text != "one!!\ntwo\nthree\nfour!" {
		t.Errorf("%+v", d)
	}
	was := versions(a.ID)
	if d := save("phone", "one!!\ntwo\nthree\nfour", "one!!\ntwo\nthree\nfour"); d.Text != "one!!\ntwo\nthree\nfour!" || versions(a.ID) != was {
		t.Errorf("nothing changed, yet %+v", d)
	}
	// The same line: the last one stays, and the other is a version.
	save("laptop", "one\ntwo\nthree\nfour!", "one\nTWO\nthree\nfour!")
	save("phone", "one!!\ntwo\nthree\nfour", "one!!\n2\nthree\nfour")
	found := false
	for n := range versions(a.ID) {
		text, _, _ := s.CanvasContent(ctx, a.ID, n+1)
		found = found || strings.Contains(text, "TWO")
	}
	if now, _, _ := s.CanvasContent(ctx, a.ID, 0); !found || !strings.Contains(now, "\n2\n") {
		t.Error("a version is lost", now)
	}

	// A sheet: an undo on one device leaves what the other wrote, even in the
	// same row.
	b, _ := s.OwnCanvas(ctx, "", "Fish", "sheet", "", "a,b\n1,2\n3,4\n")
	at := map[string]string{"x": s.Shown(b.ID, "a,b\n1,2\n3,4\n"), "y": s.Shown(b.ID, "a,b\n1,2\n3,4\n")}
	edit := func(by string, e SheetEdit) CanvasSaved {
		t.Helper()
		d, err := s.EditCanvas(ctx, b, CanvasEdit{By: by, Amend: true, At: at[by], Sheet: &e})
		if err != nil {
			t.Fatal(err)
		}
		at[by] = d.Stamp
		return d
	}
	one := edit("x", SheetEdit{Do: "paste", Row: 1, Col: 0, Cells: [][]string{{"10"}}})
	edit("y", SheetEdit{Do: "paste", Row: 1, Col: 1, Cells: [][]string{{"20"}}})
	if d := edit("x", SheetEdit{Do: "restore", Text: one.Was, Now: one.Text}); d.Text != "a,b\n1,20\n3,4\n" {
		t.Errorf("%q", d.Text)
	}
	// One adds a row at the top while the other, who hasn't seen it, writes
	// in the last one.
	edit("y", SheetEdit{Do: "rows+", Row: 1})
	if d := edit("x", SheetEdit{Do: "paste", Row: 2, Col: 0, Cells: [][]string{{"30"}}}); d.Text != "a,b\n\n1,20\n30,4\n" {
		t.Errorf("%q", d.Text)
	}
	if got := MergeCanvas("sheet", "=== A ===\n1\n=== B ===\n2\n", "=== A ===\n1\n=== C ===\n2\n", "=== A ===\n5\n=== B ===\n2\n"); got != "=== A ===\n5\n\n=== C ===\n2\n" {
		t.Errorf("%q", got)
	}
}

func TestNotesFollowCells(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	src := "Name,Fish\nCy,3\nAda,5\nBo,4\n"
	a, _ := s.OwnCanvas(ctx, "", "Fish", "sheet", "", src)
	id, _ := s.AddComment(ctx, a.ID, Comment{By: "owner", Quote: "Cell B3 of the sheet “Sheet1”\n5", Text: "sure?"})
	where := func() string {
		l, _ := s.Comments(ctx, a.ID)
		for _, c := range l {
			if c.ID == id {
				at, _, _ := strings.Cut(c.Quote, "\n")
				return at
			}
		}
		return ""
	}
	var last CanvasSaved
	edit := func(e SheetEdit, want string) {
		t.Helper()
		var err error
		if last, err = s.EditCanvas(ctx, a, CanvasEdit{By: "x", Amend: true, Sheet: &e}); err != nil {
			t.Fatal(err)
		}
		if got := where(); got != want {
			t.Errorf("after %s: %q, want %q", e.Do, got, want)
		}
	}
	edit(SheetEdit{Do: "rows+", Row: 1}, "Cell B4 of the sheet “Sheet1”")
	edit(SheetEdit{Do: "restore", Text: last.Was, Now: last.Text}, "Cell B3 of the sheet “Sheet1”")
	edit(SheetEdit{Do: "cols+", Col: 0}, "Cell C3 of the sheet “Sheet1”")
	edit(SheetEdit{Do: "sort", Col: 1}, "Cell C2 of the sheet “Sheet1”")
	edit(SheetEdit{Do: "restore", Text: last.Was, Now: last.Text}, "Cell C3 of the sheet “Sheet1”")
	edit(SheetEdit{Do: "sheet=", Name: "Catch"}, "Cell C3 of the sheet “Catch”")
	edit(SheetEdit{Do: "paste", Row: 2, Col: 2, Cells: [][]string{{"6"}}}, "Cell C3 of the sheet “Catch”")
	h, err := s.CellHistory(ctx, a.ID, 0, 2, 2)
	if err != nil || len(h) != 2 || h[0].Text != "6" || h[1].Text != "5" || h[1].Where != "B3" {
		t.Errorf("%+v %v", h, err)
	}
	// Glimmer writes the sheet anew with a row on top.
	now, _, _ := s.CanvasContent(ctx, a.ID, 0)
	if _, _, err := s.PutCanvas(ctx, a, strings.Replace(now, ",Name", "Catch of the day\n,Name", 1), "m"); err != nil || where() != "Cell C4 of the sheet “Catch”" {
		t.Error(where(), err)
	}
	edit(SheetEdit{Do: "rows-", Row: 3}, GoneSpot)
}

func TestLockFamily(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, _ := s.SaveConv(ctx, Conv{Title: "parent"})
	k, _ := s.SaveConv(ctx, Conv{Title: "side"})
	if err := s.exec(ctx, `INSERT INTO side_chats (`+sideCols+`) VALUES (?,?,'b','side','done','',0,1)`, k.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	f, _ := s.AddFile(ctx, File{Name: "secret plan.txt", Mime: "text/plain", Text: "x"}, []byte("x"))
	if err := s.Save(ctx, Message{ID: "m1", ConvID: k.ID, Role: "user", Status: "done", Body: Body{Files: []string{f.ID}}, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	find := func() int { l, _ := s.FindFiles(ctx, "secret", 9); return len(l) }
	if find() != 1 {
		t.Error("the file isn't found")
	}
	if err := s.Lock(ctx, p.ID, true); err != nil || !s.Locked(ctx, k.ID) || s.LockedCount(ctx) != 2 || find() != 0 {
		t.Error("the chat it began stays open", err, find())
	}
	if err := s.Lock(ctx, p.ID, false); err != nil || s.LockedCount(ctx) != 0 {
		t.Error(err)
	}
}

func TestSitesAndMemories(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _ := s.OwnCanvas(ctx, "", "x", "html", "", "<p>x")
	for in, want := range map[string]string{"Example.com/page, https://*.b.org example.com": "https://example.com https://*.b.org", "localhost:8000": "http://localhost:8000", "": ""} {
		if err := s.SetCanvasSites(ctx, a.ID, in); err != nil {
			t.Error(in, err)
		}
		if a, _ := s.Canvas(ctx, a.ID); a.Sites != want {
			t.Errorf("%q gives %q", in, a.Sites)
		}
	}
	for _, bad := range []string{"*", "a.com' *", "'self'", "https:", "a.com;script-src x"} {
		if s.SetCanvasSites(ctx, a.ID, bad) == nil {
			t.Error("took", bad)
		}
	}
	id, _ := s.SaveMemory(ctx, Memory{Text: "likes tea"}, "owner")
	_, _ = s.SaveMemory(ctx, Memory{ID: id, Text: "likes coffee"}, "model")
	_, _ = s.SaveMemory(ctx, Memory{ID: id, Text: "likes cocoa"}, "model")
	back := func(was string) error {
		l, _ := s.MemoryLog(ctx)
		for _, m := range l {
			if m.Was == was {
				return s.PutBackMemory(ctx, m.ID)
			}
		}
		return ErrNotFound
	}
	if err := back("likes tea"); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Memories(ctx); len(l) != 1 || l[0].Text != "likes tea" {
		t.Errorf("%+v", l)
	}
	_ = s.DeleteMemory(ctx, id, "model")
	if err := back("likes tea"); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Memories(ctx); len(l) != 1 || l[0].Text != "likes tea" || back("likes tea") == nil {
		t.Errorf("%+v", l)
	}
}

func TestOwnBackStays(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := &Chat{Store: s}
	d, _, err := c.Learn(ctx, "Knots", "", []cards.Flash{{Front: "bowline", Back: "a loop"}, {Front: "hitch", Back: "a tie"}}, []string{"bowline"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ChangeCard(ctx, d.ID, "bowline", cards.Flash{Front: "bowline", Back: "my own words"}); err != nil {
		t.Fatal(err)
	}
	if d, _, err = c.Learn(ctx, "Knots", "", []cards.Flash{{Front: "bowline", Back: "a loop that holds"}, {Front: "hitch", Back: "a tie to a post"}}, []string{"hitch"}, true); err != nil || d.Cards[0].Back != "my own words" || d.Cards[1].Back != "a tie to a post" {
		t.Errorf("%+v %v", d.Cards, err)
	}
}
