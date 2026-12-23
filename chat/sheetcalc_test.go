package chat

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const catches = "Day,Name,Fish,Pier\n2026-01-05,Ada,5,North\n2026-02-10,Bo,7,South\n2026-03-15,Cy,9,North\n"

// filled works out one formula beside the catches, and gives what it filled.
func filled(t *testing.T, formula string) string {
	t.Helper()
	l := Sheets(catches)
	l[0].put(0, 5, formula)
	var rows []string
	for _, r := range Values(l)[0].Rows {
		if len(r) > 5 && strings.Join(r[5:], "") != "" {
			rows = append(rows, strings.Join(r[5:], ","))
		}
	}
	return strings.Join(rows, " / ")
}

func TestRangeFormulas(t *testing.T) {
	for _, tc := range [][2]string{
		{`=FILTER(A2:C4,D2:D4="North")`, "2026-01-05,Ada,5 / 2026-03-15,Cy,9"},
		{`=FILTER(B2:B4,(D2:D4="North")*(C2:C4>5))`, "Cy"},
		{`=FILTER(B2:B4,C2:C4>50,"None")`, "None"},
		{`=FILTER(B2:B4,C2:C4>50)`, "#CALC!"},
		{`=FILTER(B2:B4,A2:A4>="2026-02-01")`, "Bo / Cy"},
		{`=SORT(A2:C4,3,-1)`, "2026-03-15,Cy,9 / 2026-02-10,Bo,7 / 2026-01-05,Ada,5"},
		{`=SORT(FILTER(B2:C4,D2:D4="North"),2,FALSE)`, "Cy,9 / Ada,5"},
		{`=SORTBY(B2:B4,C2:C4,-1)`, "Cy / Bo / Ada"},
		{`=UNIQUE(D2:D4)`, "North / South"},
		{`=TRANSPOSE(B2:C3)`, "Ada,Bo / 5,7"},
		{`=SEQUENCE(2,3,10,5)`, "10,15,20 / 25,30,35"},
		{`=C2:C4*2`, "10 / 14 / 18"},
		{`=VSTACK(B2:B3,"Total")`, "Ada / Bo / Total"},
		{`=HSTACK(B2:B3,D2:D3)`, "Ada,North / Bo,South"},
		{`=TAKE(SORT(C2:C4,1,-1),2)`, "9 / 7"},
		{`=CHOOSECOLS(A2:D3,4,2)`, "North,Ada / South,Bo"},
		{`=TEXTSPLIT("a-b-c","-")`, "a,b,c"},
		{`=UPPER(B2:B4)`, "ADA / BO / CY"},
		{`=IF(C2:C4>6,"many","few")`, "few / many / many"},
		{`=XLOOKUP("Bo",B2:B4,A2:C4)`, "2026-02-10,Bo,7"},
		{`=XLOOKUP(1,(D2:D4="North")*(C2:C4>5),B2:B4)`, "Cy"},
		{`=INDEX(A2:C4,2,0)`, "2026-02-10,Bo,7"},
		{`=SUMPRODUCT((D2:D4="North")*C2:C4)`, "14"},
		{`=SUMPRODUCT(--(D2:D4="North"),C2:C4)`, "14"},
		{`=SUM(FILTER(C2:C4,D2:D4="North"))`, "14"},
		{`=SUM(LEN(B2:B4))`, "7"},
		{`=SUM((MONTH(A2:A4)=2)*C2:C4)`, "7"},
		{`=MAX(IF(D2:D4="North",C2:C4))`, "9"},
		{`=COUNTA(UNIQUE(D2:D4))`, "2"},
		{`=TEXTJOIN(", ",TRUE,FILTER(B2:B4,D2:D4="North"))`, "Ada, Cy"},
		{`=LET(all,C2:C4,mid,AVERAGE(all),SUM((all-mid)^2))`, "8"},
		{`=LET(x1,3,x1*2)`, "6"},
		{`=REGEXEXTRACT("Order 512","\d+")`, "512"},
		{`=IFERROR(XMATCH("Zed",B2:B4),"no")`, "no"},
		{`=SUM({1,2;3,4}*10)`, "100"},
		{`=ROUND(C2:C4/2,0)`, "3 / 4 / 5"},
		{`=FILTER(B2:B4,NOPE(C2:C4))`, "#NAME?"},
		// dates
		{`=A2+30`, "2026-02-04"}, {`=A3-A2`, "36"}, {`=EDATE(A2,1)`, "2026-02-05"}, {`=MAX(A2:A4)`, "2026-03-15"}, {`=TEXT(A2,"d mmm")`, "5 Jan"},
		{`=COUNTIF(A2:A4,"2026-01-05")`, "1"}, {`=SUMIFS(C2:C4,A2:A4,">=2026-02-01",A2:A4,"<=2026-02-28")`, "7"}, {`=IF(A2<"2026-02-01","early","late")`, "early"},
		{`=YEAR(A2)`, "2026"}, {`=IF(C2>1,A2,"")`, "2026-01-05"},
	} {
		got := filled(t, tc[0])
		if tc[0] == `=FILTER(B2:B4,NOPE(C2:C4))` {
			if !strings.HasPrefix(got, "#") {
				t.Errorf("%s: %s", tc[0], got)
			}
			continue
		}
		if got != tc[1] {
			t.Errorf("%s\n got %s\nwant %s", tc[0], got, tc[1])
		}
	}
}

func TestSpill(t *testing.T) {
	l := Sheets("a,b\n3,\n1,\n2,\n")
	l[0].put(1, 2, "=SORT(A2:A4)")
	l[0].put(1, 3, "=SUM(C2:C4)")     // rests on what was filled
	l[0].put(1, 4, "=C2:C4*10")       // and so does a range
	l[0].put(1, 5, "=COUNTIF(C:C,2)") // a whole column
	l[0].put(2, 6, "=SEQUENCE(3)")    // which has no room
	l[0].put(4, 6, "taken")
	v := Values(l)[0]
	if got := fmt.Sprint(v.at(1, 2), v.at(2, 2), v.at(3, 2), " ", v.at(1, 3), " ", v.at(1, 4), v.at(3, 4), " ", v.at(1, 5), " ", v.at(2, 6)); got != "1 2 3   6   10 30   1   #SPILL!" && got != "123 6 1030 1 #SPILL!" {
		t.Error(got)
	}
	// Another sheet, and a circle that must end.
	l = Sheets("=== One ===\nx\n4\n8\n=== Two ===\n\"=SORT(One!A2:A3,1,-1)\"\n=== Three ===\n\"=C1:C2+1\",,\"=A1:A2+1\"\n")
	v2 := Values(l)
	if v2[1].at(0, 0) != "8" || v2[1].at(1, 0) != "4" {
		t.Error(v2[1])
	}
}

func TestRangeFormulasInExcel(t *testing.T) {
	l := Sheets(catches)
	l[0].put(0, 5, `=FILTER(B2:C4,D2:D4="North")`)
	l[0].put(5, 0, `=XLOOKUP("Bo",B2:B4,C2:C4)`)
	l[0].put(6, 0, `=LET(top,MAX(C2:C4),top&" top")`)
	l[0].put(7, 0, "=A2+1")
	l[0].Dress = []string{"style A1:D8 bold"}
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string]string{"F1": `_xlfn._xlws.FILTER(B2:C4,D2:D4="North")`, "A6": `_xlfn.XLOOKUP("Bo",B2:B4,C2:C4)`, "A7": `_xlfn.LET(_xlpm.top,MAX(C2:C4),_xlpm.top&" top")`} {
		if got, _ := f.GetCellFormula("Sheet1", at); got != want {
			t.Errorf("%s: %s", at, got)
		}
	}
	for at, want := range map[string]string{"A2": "2026-01-05", "C2": "5"} {
		if got, _ := f.GetCellValue("Sheet1", at); got != want {
			t.Errorf("%s: %s", at, got)
		}
	}
	id, _ := f.GetCellStyle("Sheet1", "A8")
	if st, _ := f.GetStyle(id); st == nil || st.CustomNumFmt == nil || *st.CustomNumFmt != "yyyy-mm-dd" || !st.Font.Bold {
		t.Errorf("a date that is worked out: %+v", st)
	}
	o, err := OpenFile("x.xlsx", b, nil)
	if err != nil || !strings.Contains(o.Content, `=FILTER(B2:C4,D2:D4=""North"")`) || !strings.Contains(o.Content, "=LET(top,") || !strings.Contains(o.Content, "2026-02-10") {
		t.Errorf("%v %s", err, o.Content)
	}
}

func TestFormulaParts(t *testing.T) {
	for _, bad := range []string{"=1+", "=(1", "=SUM(1", `="a`, "=A1:", "=)", "=" + strings.Repeat("(", 2000)} {
		if n := parseFormula(bad); n != nil {
			t.Errorf("%q was read: %+v", bad, n)
		}
	}
	for s, own := range map[string]bool{"=SUM(A1:A9)": false, "=A1+B1": false, "=SUMIFS(C:C,A:A,\"x\")": true, "=VLOOKUP(A1,B1:D9,3,FALSE)": false, "=SUMPRODUCT(A1:A3,B1:B3)": false, "=SUMPRODUCT((A1:A3>1)*1)": true, "=MATCH(1,(A1:A3=2)*(B1:B3=3),0)": true, "='My sheet'!A1*2": false, "=-A1%": false, "=IF(SUM(A1:A3)>2,A1,B1)": false} {
		if n := parseFormula(s); n == nil || n.own() != own {
			t.Errorf("%s: %v", s, n)
		}
	}
}

func TestExcelRulesBothWays(t *testing.T) {
	long := []string{}
	for i := range 60 {
		long = append(long, fmt.Sprintf("Harbour number %d", i))
	}
	src := "=== Main ===\n@@ merge A1:C1\n@@ list B3:B9 =Lists!A1:A3\n@@ list C3:C9 " + strings.Join(long, ", ") + "\n@@ when A3:A9 ~late fill=#FFC7CE\n@@ when A3:A9 \"~very late\" bold\nTitle,,\nWhat,Where,Pier\nlate,North,\n=== Lists ===\nNorth\nSouth\nEast\n"
	l := Sheets(src)
	look := l[0].Look()
	look.Fill(Values(l), 0)
	if got, _ := look.Options(2, 1); strings.Join(got, ",") != "North,South,East" {
		t.Error(got)
	}
	if r, c, under := look.Merged(0, 0); r != 1 || c != 3 || under {
		t.Error(r, c, under)
	}
	if _, _, under := look.Merged(0, 2); !under {
		t.Error("the cells beside it aren't covered")
	}
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	o, err := OpenFile("x.xlsx", b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"@@ merge A1:C1", "@@ list B3:B9 =Lists!A1:A3", "Harbour number 0,Harbour number 1,", "Harbour number 59\n", "@@ when A3:A9 ~late fill=#FFC7CE", `@@ when A3:A9 "~very late" bold`} {
		if !strings.Contains(o.Content, want) {
			t.Errorf("no %s in\n%s", want, o.Content)
		}
	}
	if strings.Contains(o.Content, listSheet) {
		t.Error("the hidden sheet came along")
	}
	// Rows that move take the rules along, and the names of sheets change in them.
	now, err := EditSheet(src, SheetEdit{Do: "rows+", Sheet: 1, Row: 0, Rows: 2})
	if err == nil {
		now, err = EditSheet(now, SheetEdit{Do: "sheet=", Sheet: 1, Name: "Places"})
	}
	if err != nil || !strings.Contains(now, "list B3:B9 =Places!A3:A5") {
		t.Errorf("%v\n%s", err, now)
	}
	now, err = EditSheet("a,b\n1,2\n", SheetEdit{Do: "merge", Row: 0, Col: 0, Rows: 2, Cols: 2})
	if err != nil || now != "@@ merge A1:B2\na,\n,\n" {
		t.Errorf("%v %q", err, now)
	}
	if now, err = EditSheet(now, SheetEdit{Do: "merge-", Row: 1, Col: 1}); err != nil || strings.Contains(now, "@@") {
		t.Errorf("%v %q", err, now)
	}
}

func TestPivotLowest(t *testing.T) {
	src := "Pier,Month,Fish\nNorth,Jan,5\nNorth,Feb,7\nSouth,Jan,3\n"
	out, err := EditSheet(src, SheetEdit{Do: "pivot", Rows: 4, Cols: 3, Pivot: SheetPivot{Rows: 0, Cols: 1, Value: 2, How: "min"}})
	if err != nil {
		t.Fatal(err)
	}
	v := Values(Sheets(out))[1]
	if got := fmt.Sprintf("%q", v.Rows[1:]); got != `[["North" "7" "5" "5"] ["South" "" "3" "3"] ["All" "7" "3" "3"]]` {
		t.Error(got)
	}
}
