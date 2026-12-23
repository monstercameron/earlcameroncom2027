//go:build !js || !wasm

package chat

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMoreExcel(t *testing.T) {
	rows := [][]string{{"North", "4", "", "1"}, {"South", "6", "a", ""}, {"North", "2", "b", ""}}
	for f, want := range map[string]string{
		`TEXTJOIN(", ",,A1:A3)`:   "North, South, North",
		`TEXTJOIN("-",,C1:C3)`:    "-a-b",
		`SUM(B.:.B)`:              "12",
		`ROWS(C1.:.C9)`:           "2",
		`ROWS(C1:.C9)`:            "3",
		`ROWS(Sheet1!A1.:.A2000)`: "3",
		`INDEX(GROUPBY(A1:A3,B1:B3,HSTACK(SUM,AVERAGE)),2,3)`:             "3",
		`INDEX(GROUPBY(A1:A3,B1:B3,HSTACK(SUM,AVERAGE)),1,2)`:             "SUM",
		`COLUMNS(GROUPBY(A1:A3,B1:B3,HSTACK(SUM,MAX,LAMBDA(x,ROWS(x)))))`: "4",
	} {
		l := []Sheet{{Name: "Sheet1", Rows: rows}, {Name: "Other", Rows: [][]string{{""}}}}
		in := func(s string) string {
			return refs("="+s, func(_ string, r ref) (ref, bool) { r.sheet = "Sheet1"; return r, true })
		}
		l[1].Rows[0][0] = in(strings.ReplaceAll(f, "Sheet1!", ""))
		if got := Values(l)[1].at(0, 0); got != want {
			t.Errorf("%s gives %q, not %q", l[1].Rows[0][0], got, want)
		}
	}
	if got := translate("=SUM(A1.:.$C9)+COUNT(B.:.B)", 1, 1); got != "=SUM(B2.:.$C10)+COUNT(C.:.C)" {
		t.Error("moved:", got)
	}
	if got := newerNames(`SUM(A.:.C)&"A.:.C"&SUM('My tab'!A1:.B9)`, parseFormula("=1")); got != `SUM(_xlfn._TRO_ALL(A:C))&"A.:.C"&SUM(_xlfn._TRO_TRAILING('My tab'!A1:B9))` {
		t.Error("in a file:", got)
	}
}

// No formula takes the website down, however odd it is or large what it asks
// for.
func TestFormulasStayInTheirCell(t *testing.T) {
	for _, f := range []string{
		`IFS(B2>6,"high",B2>3)`, `LCM(IF(B2>9,2,""))`, `GROWTH(12,0)`, `DSUM(A9:A12,"",B2:B4)`, `DMAX(A1:B3,"",A1:B3)`, `ANCHORARRAY(2)`,
		`REDUCE("x",SEQUENCE(40),LAMBDA(a,b,a&a))`, `MUNIT(100000)`, `MUNIT(A2*1000000)`, `SUM(MUNIT(100000))+1`,
		`TEXTSPLIT("a b",C1:C20)`, `TEXTSPLIT("a b",C1:C1)`, `TEXTSPLIT(REPT("a,",16000)&REPT(";",16000),",",";")`,
		`WRAPROWS(A1:B2,1000000000)`, `ROW(A1:A1048576)*COLUMN(A1:XFD1)`, `SUM(OFFSET(A1,0,0,1000000,16000))`, `SUM((A2:XFD900)*1)`,
		`LET(a,SEQUENCE(5000,200),b,VSTACK(a,a),c,VSTACK(b,b),d,VSTACK(c,c),e,VSTACK(d,d),f,VSTACK(e,e),SUM(f))`,
		`CHOOSEROWS(SEQUENCE(5000,200),SEQUENCE(5000))`, `SUBSTITUTE(REPT("a",32000),"a",REPT("b",32000))`,
		`REGEXREPLACE(REPT("a",32000),"a",REPT("b",32000))`, `BESSELI(1000000000,1E300)`, `FACT(1E300)`, `COMBIN(1E300,1E299)`, `WORKDAY(1,1E12)`,
		`REPT("x",1000000000)`, `ROMAN(1E300)`, `VDB(1000000000,0,1000000000,1,1000000000)`, `DB(5000000,1000,1000000000,3)`,
	} {
		begun := time.Now()
		l := []Sheet{{Name: "Sheet1", Rows: [][]string{{"=" + f, "", ""}, {"5", "=A3+1", ""}, {"7", "d", ""}}}}
		got := Values(l)[0]
		if d := time.Since(begun); d > 8*time.Second {
			t.Errorf("%s took %v", f, d)
		}
		t.Logf("%-60s %.40s  %v", f, got.at(0, 0), time.Since(begun).Round(time.Millisecond))
		if w := got.at(1, 1); w != "8" {
			t.Errorf("beside %s the others give %q", f, w)
		}
		if _, err := XLSX(l); err != nil {
			t.Errorf("%s in a file: %v", f, err)
		}
	}
}

// A change is made to what the owner saw, whatever has moved since: by hand
// elsewhere, by Glimmer, or by changes of their own that were still on the way.
func TestChangesFindTheirPlace(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	src := "Food,Price,Sum\nBread,1,=B2*2\nMilk,2,=B3*2\nCheese,3,=B4*2\n"
	n := 0
	open := func() (Canvas, string) {
		n++
		a, err := s.OwnCanvas(ctx, "", "Food"+itoa(n), "sheet", "", src)
		if err != nil {
			t.Fatal(err)
		}
		return a, s.Shown(a.ID, src)
	}
	edit := func(a Canvas, by, at string, e SheetEdit) (CanvasSaved, error) {
		return s.EditCanvas(ctx, a, CanvasEdit{By: by, Amend: true, At: at, Sheet: &e})
	}
	put := func(r, c int, v string) SheetEdit {
		return SheetEdit{Do: "paste", Row: r, Col: c, Cells: [][]string{{v}}}
	}
	now := func(a Canvas) string { text, _, _ := s.CanvasContent(ctx, a.ID, 0); return text }

	// Four prices wait on a laptop while a phone puts two rows on top.
	a, at := open()
	for range 2 {
		if _, err := edit(a, "phone", at, SheetEdit{Do: "rows+", Row: 1}); err != nil {
			t.Fatal(err)
		}
	}
	for i, v := range []string{"10", "20", "30"} {
		if d, err := edit(a, "laptop", at, put(i+1, 1, v)); err != nil || !d.Joined {
			t.Fatal(err, d.Joined)
		}
	}
	_, _ = edit(a, "laptop", at, put(4, 1, "=SUM(B2:B4)"))
	if got := now(a); got != "Food,Price,Sum\n\n\nBread,10,=B4*2\nMilk,20,=B5*2\nCheese,30,=B6*2\n,=SUM(B4:B6)\n" {
		t.Errorf("%q", got)
	}

	// Changes of one's own that wait, too: a row goes in, and the next change
	// was made before that showed.
	a, at = open()
	_, _ = edit(a, "x", at, SheetEdit{Do: "rows+", Row: 1})
	if d, err := edit(a, "x", at, put(3, 1, "9")); err != nil || d.Joined || d.Text != "Food,Price,Sum\n\nBread,1,=B3*2\nMilk,2,=B4*2\nCheese,9,=B5*2\n" {
		t.Errorf("%v %+v", err, d)
	}
	_, _ = edit(a, "x", at, SheetEdit{Do: "sort", Col: 1, Value: "down"})
	if d, _ := edit(a, "x", at, put(1, 0, "Rye")); !strings.Contains(d.Text, "Rye,1") {
		t.Errorf("%q", d.Text)
	}

	// What it was meant for can be gone.
	a, at = open()
	_, _ = edit(a, "phone", at, SheetEdit{Do: "rows-", Row: 2})
	if d, err := edit(a, "x", at, put(2, 1, "9")); !errors.Is(err, errGone) || d.Was != "Food,Price,Sum\nBread,1,=B2*2\nCheese,3,=B3*2\n" {
		t.Errorf("%v %+v", err, d)
	}

	// Glimmer has written a new version.
	a, at = open()
	if _, _, err := s.PutCanvas(ctx, a, "Food,Price,Sum\nEggs,4,\nBread,1,=B3*2\nMilk,2,=B4*2\nCheese,3,=B5*2\n", "m"); err != nil {
		t.Fatal(err)
	}
	if d, err := edit(a, "x", at, put(3, 1, "7")); err != nil || !d.Joined || !strings.Contains(d.Text, "Cheese,7") {
		t.Errorf("%v %+v", err, d)
	}

	// The server was started again, and knows nothing of what is on screen.
	a, at = open()
	_, _ = edit(a, "phone", at, SheetEdit{Do: "rows+", Row: 1})
	s.edits = editors{}
	if d, err := edit(a, "x", at, put(3, 1, "9")); err != ErrNoBase || d.Text != "" {
		t.Errorf("%v %+v", err, d)
	}
	e := put(3, 1, "9")
	for range 2 { // and it is sent twice, since the answer was lost
		if d, err := s.EditCanvas(ctx, a, CanvasEdit{ID: "one", By: "x", Amend: true, At: at, Base: &src, Sheet: &e}); err != nil || !strings.Contains(d.Text, "Cheese,9") {
			t.Errorf("%v %+v", err, d)
		}
	}
	more := SheetEdit{Do: "rows+", Row: 0}
	was := strings.Count(now(a), "\n")
	for range 2 {
		_, _ = s.EditCanvas(ctx, a, CanvasEdit{ID: "two", By: "x", Amend: true, Sheet: &more})
	}
	if got := now(a); strings.Count(got, "\n") != was+1 {
		t.Errorf("made twice: %q", got)
	}

	// Styles, whole rows and other sheets.
	a, at = open()
	_, _ = edit(a, "phone", at, SheetEdit{Do: "rows+", Row: 2})
	_, _ = edit(a, "phone", at, SheetEdit{Do: "sheet=", Name: "Shop"})
	if d, err := edit(a, "x", at, SheetEdit{Do: "style", Row: 1, Rows: 3, Col: 1, Name: "bold"}); err != nil || !strings.Contains(d.Text, "@@ style B2:B5 bold") {
		t.Errorf("%v %+v", err, d)
	}
	if d, err := edit(a, "x", at, SheetEdit{Do: "rows-", Row: 3}); err != nil || strings.Contains(d.Text, "Cheese") || !strings.Contains(d.Text, "Milk") {
		t.Errorf("%v %+v", err, d)
	}
}

func TestMergeTabs(t *testing.T) {
	base := "=== A ===\n1\n=== B ===\n2\n=== C ===\n3\n"
	if got := MergeCanvas("sheet", base, "=== A ===\n1\n=== B ===\n2\n=== C ===\n33\n", "=== A ===\n1\n=== C ===\n3\n=== D ===\n4\n"); got != "=== A ===\n1\n\n=== C ===\n33\n\n=== D ===\n4\n" {
		t.Errorf("%q", got)
	}
	if got := MergeCanvas("sheet", base, "=== A ===\n1\n=== Bees ===\n2\n=== C ===\n3\n", "=== A ===\n1\n=== B ===\n2,5\n=== C ===\n3\n"); got != "=== A ===\n1\n\n=== Bees ===\n2,5\n\n=== C ===\n3\n" {
		t.Errorf("%q", got)
	}
}

// Two people change the same thing on a board, one its words and one its place.
func TestBoardJoins(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n := func(i int) *int { return &i }
	src := BoardText([]BoardItem{{ID: "a", Type: "note", Text: "One", X: n(0), Y: n(0)}, {ID: "b", Type: "note", Text: "Two", X: n(300), Y: n(0)}})
	a, _ := s.OwnCanvas(ctx, "", "Plan", "board", "", src)
	at := s.Shown(a.ID, src)
	edit := func(by string, e BoardEdit) string {
		t.Helper()
		d, err := s.EditCanvas(ctx, a, CanvasEdit{By: by, Amend: true, At: at, Board: &e})
		if err != nil {
			t.Fatal(err)
		}
		return d.Text
	}
	edit("phone", BoardEdit{Items: []BoardItem{{ID: "a", Type: "note", Text: "One!", X: n(0), Y: n(0)}}})
	edit("x", BoardEdit{Items: []BoardItem{{ID: "c", Type: "box", Text: "New", X: n(0), Y: n(400)}}})
	edit("x", BoardEdit{Items: []BoardItem{{ID: "d", Type: "arrow", From: "a", To: "c"}}})
	l, _ := Board(edit("x", BoardEdit{Items: []BoardItem{{ID: "a", Type: "note", Text: "One", Color: "pink", X: n(50), Y: n(60)}}}))
	if len(l) != 4 || l[0].Text != "One!" || l[0].Color != "pink" || *l[0].X != 50 {
		t.Errorf("%+v", l)
	}
}
