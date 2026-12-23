package chat

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestSheetRules(t *testing.T) {
	const src = "@@ style A1:D1 bold\n@@ when B2:B9 >100 fill=#FFC7CE bold\n@@ when A2:A9 ~\"big sail\" color=red\n@@ when A2:A9 dup fill=grey\n@@ scale C2:C4 #FF0000 #FFFF00 #00FF00\n@@ list D2:D9 Yes, No, Not yet\n@@ check E2:E4\nItem,Cost,Score,Bought,Paid\nThe Big sail,=60*2,1,Yes,TRUE\nRope,$90,2,No,FALSE\nrope,x,3,,\n"
	l := Sheets(src)
	look := l[0].Look()
	look.Apply(Values(l)[0])
	at := func(r, c int) cellStyle { return look.Cells[[2]int{r, c}] }
	if s := at(1, 1); s.Fill != "#FFC7CE" || !s.Bold {
		t.Errorf("a formula over 100: %+v", s)
	}
	if at(2, 1).Fill != "" || at(3, 1).Fill != "" {
		t.Error("90 and x aren't over 100")
	}
	if at(1, 0).Color != "red" || at(2, 0).Fill != "grey" || at(3, 0).Fill != "grey" || at(1, 0).Fill != "" {
		t.Errorf("%+v %+v", at(1, 0), at(2, 0))
	}
	if at(1, 2).Fill != "#FF0000" || at(2, 2).Fill != "#FFFF00" || at(3, 2).Fill != "#00FF00" {
		t.Errorf("%+v %+v %+v", at(1, 2), at(2, 2), at(3, 2))
	}
	if o, _ := look.Options(2, 3); strings.Join(o, "|") != "Yes|No|Not yet" {
		t.Error(o)
	}
	if _, box := look.Options(1, 4); !box {
		t.Error("no box")
	}
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.GetDataValidations("Sheet1"); len(v) != 2 {
		t.Errorf("%d choices", len(v))
	}
	if c, _ := f.GetConditionalFormats("Sheet1"); len(c) < 3 {
		t.Errorf("%+v", c)
	}
}

func TestSheetRuleEdits(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		e         SheetEdit
		want      string
	}{
		{"a width", "@@ width B 9\n1,2,3\n", SheetEdit{Do: "width", Col: 1, Cols: 2, Value: "20.04"}, "@@ width B 20\n@@ width C 20\n1,2,3\n"},
		{"as wide as it needs", "@@ width B 9\n1,2\n", SheetEdit{Do: "width", Col: 1}, "1,2\n"},
		{"freeze", "@@ freeze A2\n1,2\n", SheetEdit{Do: "freeze", Row: 1, Col: 1}, "@@ freeze B2\n1,2\n"},
		{"and not", "@@ freeze A2\n1,2\n", SheetEdit{Do: "freeze", Row: 1, Col: 1, Value: "no"}, "1,2\n"},
		{"a condition", "1\n2\n", SheetEdit{Do: "when", Rows: 2, Name: "~not \"yet", Value: "fill=#FFC7CE"}, "@@ when A1:A2 \"~not yet\" fill=#FFC7CE\n1\n2\n"},
		{"a scale", "1\n2\n", SheetEdit{Do: "scale", Rows: 2, Value: "white green"}, "@@ scale A1:A2 white green\n1\n2\n"},
		{"choices", "@@ check A1:A2\n1\n2\n", SheetEdit{Do: "list", Rows: 2, Value: " Yes,  Not yet "}, "@@ list A1:A2 Yes, Not yet\n1\n2\n"},
		{"boxes", "a\n\n", SheetEdit{Do: "check", Row: 1, Rows: 2}, "@@ check A2:A3\na\nFALSE\nFALSE\n"},
		{"rules off", "@@ when A1:A2 >1 bold\n@@ scale B1 red blue\n1,2\n", SheetEdit{Do: "rule-", Row: 1}, "@@ scale B1 red blue\n1,2\n"},
		{"rules move", "@@ when A2:A3 >1 bold\n@@ list B2 a, b c\n@@ check C1:C3\n1,2,\n3,4,\n5,6,\n", SheetEdit{Do: "rows+", Row: 1}, "@@ when A3:A4 >1 bold\n@@ list B3 a, b c\n@@ check C1:C4\n1,2,\n\n3,4,\n5,6,\n"},
		{"replace", "Tea,tea cup,=TEA!A1\nx,y\n", SheetEdit{Do: "replace", Name: "tea", Value: "Mate"}, "Mate,Mate cup,=Mate!A1\nx,y\n"},
		{"replace in some", "a,a\na,a\n", SheetEdit{Do: "replace", Name: "a", Value: "b", Rows: 2}, "b,a\nb,a\n"},
	} {
		got, err := EditSheet(tt.src, tt.e)
		if err != nil || got != tt.want {
			t.Errorf("%s:\n%s\nwant\n%s\n%v", tt.name, got, tt.want, err)
		}
	}
	for _, e := range []SheetEdit{{Do: "when", Name: "100", Value: "bold"}, {Do: "when", Name: ">1", Value: "url=x"}, {Do: "scale", Value: "red"}, {Do: "list", Value: " , "}, {Do: "replace", Name: "zzz"}, {Do: "replace"}, {Do: "pivot"}} {
		if _, err := EditSheet("1\n", e); err == nil {
			t.Errorf("%+v went through", e)
		}
	}
}

func TestPivot(t *testing.T) {
	const src = "=== My sales ===\nPier,Month,Fish\nNorth,Jan,3\nSouth,Jan,5\nnorth,Feb,7\nSouth,Feb,=2*5\nTotal,,=SUM(C2:C5)\n"
	table := func(p SheetPivot) [][]string {
		t.Helper()
		out, err := EditSheet(src, SheetEdit{Do: "pivot", Rows: 6, Cols: 3, Pivot: p})
		if err != nil {
			t.Fatal(err)
		}
		return Values(Sheets(out))[1].Rows
	}
	say := func(rows [][]string) string {
		s := []string{}
		for _, r := range rows {
			s = append(s, strings.Join(r, ","))
		}
		return strings.Join(s, "\n")
	}
	if got := say(table(SheetPivot{Rows: 0, Cols: 1, Value: 2, How: "sum"})); got != "Pier,Feb,Jan,All\nNorth,7,3,10\nSouth,10,5,15\nAll,17,8,25" {
		t.Error(got)
	}
	if got := say(table(SheetPivot{Rows: 0, Cols: -1, Value: 2, How: "average"})); got != "Pier,Average of Fish\nNorth,5\nSouth,7.5\nAll,6.25" {
		t.Error(got)
	}
	if got := say(table(SheetPivot{Rows: 1, Cols: -1, Value: 0, How: "count"})); got != "Month,Count of Pier\nFeb,2\nJan,2\nAll,4" {
		t.Error(got)
	}
	if got := say(table(SheetPivot{Rows: 1, Cols: -1, Value: 2, How: "max"})); got != "Month,Max of Fish\nFeb,10\nJan,5\nAll,10" {
		t.Error(got)
	}
}
