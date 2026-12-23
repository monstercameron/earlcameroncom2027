//go:build !js || !wasm

package chat

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestEditSheet(t *testing.T) {
	const src = "Item,Cost,With tax\nTea,3,=B2*1.1\nCake,10,=B3*1.1\nApple,2,=B4*1.1\nTotal,=SUM(B2:B4),=SUM(C$2:C$4)\n"
	for _, tt := range []struct {
		name, src string
		e         SheetEdit
		want      string
	}{
		{"a row goes in", src, SheetEdit{Do: "rows+", Row: 2}, "Item,Cost,With tax\nTea,3,=B2*1.1\n\nCake,10,=B4*1.1\nApple,2,=B5*1.1\nTotal,=SUM(B2:B5),=SUM(C$2:C$5)\n"},
		{"rows go out", src, SheetEdit{Do: "rows-", Row: 1, Rows: 2}, "Item,Cost,With tax\nApple,2,=B2*1.1\nTotal,=SUM(B2:B2),=SUM(C$2:C$2)\n"},
		{"a cell that is used", src, SheetEdit{Do: "cols-", Col: 1}, "Item,With tax\nTea,=#REF!*1.1\nCake,=#REF!*1.1\nApple,=#REF!*1.1\nTotal,=SUM(B$2:B$4)\n"},
		{"a column goes in", "a,=A1,=SUM(A:B)\n", SheetEdit{Do: "cols+", Col: 0, Cols: 2}, ",,a,=C1,=SUM(C:D)\n"},
		{"sort by number", src, SheetEdit{Do: "sort", Col: 1}, "Item,Cost,With tax\nApple,2,=B2*1.1\nTea,3,=B3*1.1\nCake,10,=B4*1.1\nTotal,=SUM(B2:B4),=SUM(C$2:C$4)\n"},
		{"by name, backwards", src, SheetEdit{Do: "sort", Value: "desc"}, "Item,Cost,With tax\nTea,3,=B2*1.1\nCake,10,=B3*1.1\nApple,2,=B4*1.1\nTotal,=SUM(B2:B4),=SUM(C$2:C$4)\n"},
		{"only some rows", "3\n1\n2\n0\n", SheetEdit{Do: "sort", Rows: 3}, "1\n2\n3\n0\n"},
		{"paste", "a,b\n", SheetEdit{Do: "paste", Row: 1, Col: 1, Cells: [][]string{{"1", "2"}, {"3", "4"}}}, "a,b\n,1,2\n,3,4\n"},
		{"a copied formula moves", "1,=A1*$A$1\n5\n", SheetEdit{Do: "paste", Row: 1, Col: 1, Cells: [][]string{{"=A1*$A$1"}}, From: []int{0, 1}}, "1,=A1*$A$1\n5,=A2*$A$1\n"},
		{"and fills what is chosen", "1,=A1*2\n5\n6\n", SheetEdit{Do: "paste", Row: 1, Col: 1, Rows: 2, Cells: [][]string{{"=A1*2"}}, From: []int{0, 1}}, "1,=A1*2\n5,=A2*2\n6,=A3*2\n"},
		{"fill down", "1,=A1+B$9\n2\n3\n", SheetEdit{Do: "fill", Col: 1, Rows: 3}, "1,=A1+B$9\n2,=A2+B$9\n3,=A3+B$9\n"},
		{"clear", "1,2\n3,4\n", SheetEdit{Do: "clear", Col: 1, Rows: 9}, "1,\n3,\n"},
		{"a style", "1,2\n", SheetEdit{Do: "style", Cols: 2, Name: "bold"}, "@@ style A1:B1 bold\n1,2\n"},
		{"goes into the last line about it", "@@ style A1:B1 bold fill=red\n1,2\n", SheetEdit{Do: "style", Cols: 2, Name: "bold", Value: "no"}, "@@ style A1:B1 fill=red bold=no\n1,2\n"},
		{"looks move too", "@@ style A2:B3 bold\n@@ chart bar A1:B3 title=The cost\n@@ freeze A2\n1,2\n3,4\n5,6\n", SheetEdit{Do: "rows+", Row: 1}, "@@ style A3:B4 bold\n@@ chart bar A1:B4 title=The cost\n@@ freeze A2\n1,2\n\n3,4\n5,6\n"},
		{"a wide column moves", "@@ width B 30\n@@ width A 9\n1,2\n", SheetEdit{Do: "cols+", Col: 1}, "@@ width C 30\n@@ width A 9\n1,,2\n"},
		{"or goes", "@@ width B 30\n@@ width A 9\n1,2\n", SheetEdit{Do: "cols-", Col: 1}, "@@ width A 9\n1\n"},
		{"frozen rows grow", "@@ freeze B3\n1,2\n3,4\n", SheetEdit{Do: "rows+", Row: 1, Rows: 2}, "@@ freeze B5\n1,2\n\n\n3,4\n"},
		{"and shrink", "@@ freeze B3\n1,2\n3,4\n5,6\n", SheetEdit{Do: "rows-", Row: 1, Rows: 2}, "@@ freeze B2\n1,2\n"},
		{"clear past a filter", "1\n2\n3\n4\n", SheetEdit{Do: "clear", Rows: 4, Only: []int{0, 2, 3}}, "\n2\n\n\n"},
		{"delete past a filter", "1\n2\n3\n4\n", SheetEdit{Do: "rows-", Rows: 4, Only: []int{0, 2, 3}}, "2\n"},
		{"fill past a filter", "7,=A1\n1\n2\n3\n", SheetEdit{Do: "fill", Rows: 4, Only: []int{0, 1, 3}}, "7,=A1\n7\n2\n7\n"},
		{"style past a filter", "1\n2\n3\n", SheetEdit{Do: "style", Rows: 3, Only: []int{0, 2}, Name: "bold"}, "@@ style A1 bold\n@@ style A3 bold\n1\n2\n3\n"},
		{"sort by what a formula gives", "Item,N\nb,=3+1\na,=1\nc,=2\n", SheetEdit{Do: "sort", Col: 1}, "Item,N\na,=1\nc,=2\nb,=3+1\n"},
		{"sort by date", "Day\n3/1/2026\n12/25/2025\n2/14/2026\n", SheetEdit{Do: "sort"}, "Day\n12/25/2025\n2/14/2026\n3/1/2026\n"},
		{"looks move with the rows", "@@ style A2:B2 bold\nN,X\n3,a\n1,b\n", SheetEdit{Do: "sort"}, "@@ style A3:B3 bold\nN,X\n1,b\n3,a\n"},
		{"or go", "@@ style A2:B2 bold\n1,2\n3,4\n", SheetEdit{Do: "rows-", Row: 1}, "1,2\n"},
		{"a chart", "a,1\n", SheetEdit{Do: "chart", Name: "pie", Cols: 2, Value: "Parts"}, "@@ chart pie A1:B1 title=Parts\na,1\n"},
		{"goes", "@@ chart pie A1:B1 title=Parts\na,1\n", SheetEdit{Do: "chart-"}, "a,1\n"},
		{"another sheet", "1\n", SheetEdit{Do: "sheet+", Name: "Plan: B"}, "=== Sheet1 ===\n1\n\n=== Plan- B ===\n"},
		{"renamed where it is used", "=== A ===\n1\n=== B ===\n=A!A1+1,\"=\"\"A!A1\"\"\"\n", SheetEdit{Do: "sheet=", Name: "Year 1"}, "=== Year 1 ===\n1\n\n=== B ===\n='Year 1'!A1+1,\"=\"\"A!A1\"\"\"\n"},
		{"rows of another sheet", "=== A ===\n1\n2\n=== B ===\n=SUM(A!A1:A2)+A2\n", SheetEdit{Do: "rows+", Row: 1}, "=== A ===\n1\n\n2\n\n=== B ===\n=SUM(A!A1:A3)+A2\n"},
		{"functions aren't cells", "1,=LOG10(A1)+A10\n", SheetEdit{Do: "rows+"}, "\n1,=LOG10(A2)+A11\n"},
		{"back to what it was", "1\n", SheetEdit{Do: "restore", Text: "2\n"}, "2\n"},
	} {
		got, err := EditSheet(tt.src, tt.e)
		if err != nil || got != tt.want {
			t.Errorf("%s:\n%s\nwant\n%s\n%v", tt.name, got, tt.want, err)
		}
	}
	for _, e := range []SheetEdit{{Do: "sheet-"}, {Do: "paste", Sheet: 3}, {Do: "clear", Row: -1}, {Do: "style", Name: "url"}, {Do: "style", Name: "fill", Value: "a b"}, {Do: "dance"}, {Do: "chart-"}} {
		if _, err := EditSheet(src, e); err == nil {
			t.Errorf("%+v went through", e)
		}
	}
}

func TestSheetLook(t *testing.T) {
	const src = "@@ style A1:B1 bold fill=yellow\n@@ style B2:B3 format=$#,##0.00 align=right\n@@ style B3 color=red\n@@ chart bar A1:B3 title=What it costs\n@@ width A 30\n@@ freeze A2\n@@ nonsense\nItem,Cost\nTea,1234.5\nTax,=B2*0.1\n"
	l := Sheets(src)
	if len(l) != 1 || len(l[0].Rows) != 3 || len(l[0].Dress) != 7 || SheetText(l) != src {
		t.Fatalf("%+v\n%s", l, SheetText(l))
	}
	look := l[0].Look()
	if s := look.Cells[[2]int{2, 1}]; s.Format != "$#,##0.00" || s.Color != "red" || s.Align != "right" || !look.Cells[[2]int{0, 0}].Bold || Hex(look.Cells[[2]int{0, 1}].Fill) != "#FACC15" {
		t.Errorf("%+v", look)
	}
	vals := Values(l)[0]
	if got := l[0].Shown(vals, look); got[1][1] != "$1,234.50" || got[2][1] != "$123.45" {
		t.Errorf("%v", got)
	}
	ch := look.Charts[0].Draw(vals)
	if ch.Error != "" || ch.Title != "What it costs" || len(ch.Series) != 1 || ch.Series[0].Name != "Cost" || ch.Series[0].Values[1] != 123.45 || ch.Labels[0] != "Tea" {
		t.Errorf("%+v", ch)
	}
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if v, _ := f.GetCellValue("Sheet1", "B2"); v != "$1,234.50" {
		t.Errorf("B2 is %q", v)
	}
	id, _ := f.GetCellStyle("Sheet1", "A1")
	if st, _ := f.GetStyle(id); st == nil || !st.Font.Bold || len(st.Fill.Color) != 1 || st.Fill.Color[0] != "FACC15" {
		t.Errorf("%+v", st)
	}
	if !strings.Contains(string(b), "xl/charts/chart1.xml") {
		t.Error("the chart isn't in the file")
	}
}

func TestFormatNumber(t *testing.T) {
	for _, tt := range [][3]string{{"#,##0", "1234567.8", "1,234,568"}, {"#,##0.00", "-1234.5", "-1,234.50"}, {"$#,##0.00", "-3", "-$3.00"}, {"0.0%", "0.256", "25.6%"}, {"0%", "25%", "25%"}, {"0.00", "tea", "tea"}, {"#,##0", "$1,200", "1,200"}, {"0", "-0.2", "0"}, {"0 kg", "3", "3 kg"}, {"auto", "3", "3"}} {
		if got := formatNumber(tt[0], tt[1]); got != tt[2] {
			t.Errorf("%s of %s is %s, not %s", tt[0], tt[1], got, tt[2])
		}
	}
}
