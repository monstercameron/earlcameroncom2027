package chat

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestOpenXLSX(t *testing.T) {
	f := excelize.NewFile()
	set := func(at string, v any) {
		if err := f.SetCellValue("Sheet1", at, v); err != nil {
			t.Fatal(err)
		}
	}
	set("A1", "Item")
	set("B1", "Price")
	set("C1", "Day")
	set("A2", "Pears, big")
	set("B2", 1234.5)
	set("C2", 46023)
	set("A3", "Figs")
	set("B3", 0.12)
	set("C3", true)
	_ = f.SetCellFormula("Sheet1", "B4", "SUM(B2:B3)")
	style := func(a, b string, s *excelize.Style) {
		id, err := f.NewStyle(s)
		if err != nil {
			t.Fatal(err)
		}
		_ = f.SetCellStyle("Sheet1", a, b, id)
	}
	acc := `_("$"* #,##0.00_);_("$"* \(#,##0.00\)`
	style("A1", "C1", &excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"D9E2F3"}}})
	style("B2", "B2", &excelize.Style{CustomNumFmt: &acc})
	style("B3", "B3", &excelize.Style{NumFmt: 9})
	style("C2", "C2", &excelize.Style{NumFmt: 14})
	_ = f.SetColWidth("Sheet1", "A", "A", 24)
	_ = f.SetPanes("Sheet1", &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	_, _ = f.NewSheet("More")
	_ = f.SetCellValue("More", "B2", "x")
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	o, err := OpenFile("a.xlsx", b.Bytes(), nil)
	if err != nil || o.Kind != "sheet" {
		t.Fatal(o, err)
	}
	want := "=== Sheet1 ===\n@@ width A 24\n@@ freeze A2\n@@ style A1:C1 bold fill=#D9E2F3\n@@ style B2 format=$#,##0.00\n@@ style B3 format=0%\nItem,Price,Day\n\"Pears, big\",1234.5,2026-01-01\nFigs,0.12,TRUE\n,=SUM(B2:B3)\n\n=== More ===\n\n,x\n"
	if o.Content != want {
		t.Errorf("%s\nwant\n%s", o.Content, want)
	}

	// What our own sheets hold survives the way out and back.
	const own = "=== A ===\n@@ width A 12\n@@ width B 12\n@@ freeze B2\n@@ style A1:B1 bold\n@@ style B2:B3 bold color=#9C0006 fill=#FFC7CE\n@@ list A2:A9 Yes,No,Not yet\n@@ check C2:C9\n@@ scale B2:B9 #F8696B #FFEB84 #63BE7B\n@@ when B2:B9 >100 color=#9C0006 fill=#FFC7CE\nK,V\nYes,5\nNo,=B2*30\n"
	x, err := XLSX(Sheets(own))
	if err != nil {
		t.Fatal(err)
	}
	back, err := OpenFile("b.xlsx", x, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(own), "\n") {
		if !strings.Contains(back.Content, l+"\n") {
			t.Errorf("%q was lost:\n%s", l, back.Content)
		}
	}
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, _ := z.Create(n)
		_, _ = w.Write([]byte(s))
	}
	_ = z.Close()
	return b.Bytes()
}

func TestOpenDocx(t *testing.T) {
	const ns = ` xmlns:w="w" xmlns:r="r" xmlns:a="a"`
	p := func(pr, text string) string {
		return `<w:p><w:pPr>` + pr + `</w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	list := func(id, lvl string) string {
		return `<w:numPr><w:ilvl w:val="` + lvl + `"/><w:numId w:val="` + id + `"/></w:numPr>`
	}
	data := zipBytes(t, map[string]string{
		"word/document.xml": `<w:document` + ns + `><w:body>` + p(`<w:pStyle w:val="Kop1"/>`, "Boats") +
			`<w:p><w:r><w:t xml:space="preserve">A </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>very</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve"> big </w:t></w:r><w:r><w:rPr><w:b w:val="0"/><w:i/></w:rPr><w:t>boat</w:t></w:r><w:del><w:r><w:delText>gone</w:delText></w:r></w:del><w:hyperlink r:id="rId2"><w:r><w:t> here</w:t></w:r></w:hyperlink></w:p>` +
			p(list("1", "0"), "one") + p(list("1", "1"), "inner") + p(list("2", "0"), "first") +
			`<w:tbl><w:tr><w:tc>` + p("", "a") + `</w:tc><w:tc>` + p("", "b") + `</w:tc></w:tr><w:tr><w:tc>` + p("", "1") + `</w:tc><w:tc>` + p("", "2") + p("", "3") + `</w:tc></w:tr></w:tbl>` +
			`<w:p><w:r><w:drawing><a:blip r:embed="rId3"/></w:drawing></w:r></w:p></w:body></w:document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="rId2" Target="https://example.com/x" TargetMode="External"/><Relationship Id="rId3" Target="media/pic.png"/></Relationships>`,
		"word/styles.xml":              `<w:styles` + ns + `><w:style w:styleId="Kop1"><w:name w:val="heading 1"/></w:style></w:styles>`,
		"word/numbering.xml":           `<w:numbering` + ns + `><w:abstractNum w:abstractNumId="7"><w:lvl><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum><w:abstractNum w:abstractNumId="8"><w:lvl><w:numFmt w:val="decimal"/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="7"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="8"/></w:num></w:numbering>`,
		"word/media/pic.png":           "PNG",
	})
	o, err := OpenFile("a.docx", data, func(name string, b []byte) string { return name + string(b) })
	if err != nil {
		t.Fatal(err)
	}
	want := "# Boats\n\nA **very big** *boat* [here](https://example.com/x)\n\n- one\n   - inner\n1. first\n\n| a | b |\n|---|---|\n| 1 | 2 3 |\n\n![Picture](/chat/file/pic.pngPNG)\n"
	if strings.ReplaceAll(o.Content, "[here]", "[ here]") != want && o.Content != want {
		t.Errorf("%s\nwant\n%s", o.Content, want)
	}
	// Our own Word files come back as they were.
	const own = "# Plan\n\nSome **bold** words.\n\n- a\n- b\n\n| x | y |\n| --- | --- |\n| 1 | 2 |\n"
	back, err := OpenFile("own.docx", Docx("Plan", own, nil), nil)
	if err != nil || !strings.Contains(back.Content, "Some **bold** words.\n\n- a\n- b") || !strings.Contains(back.Content, "| 1 | 2 |") {
		t.Errorf("%s %v", back.Content, err)
	}
}

func TestOpenPPTX(t *testing.T) {
	const own = "@@ layout title\n# Tides\n\nA talk\n\nNotes: Smile.\n\n---\n\n# Two\n\n- in\n- out\n\n---\n\n# Table\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"
	o, err := OpenFile("t.pptx", PPTX("Tides", own, nil), nil)
	if err != nil || o.Kind != "slides" {
		t.Fatal(o, err)
	}
	_, l := Deck(o.Content)
	if len(l) != 3 || l[0].Notes != "Smile." || !strings.Contains(o.Content, "Tides") || !strings.Contains(o.Content, "- in\n- out") || !strings.Contains(o.Content, "| 1 | 2 |") {
		t.Errorf("%d slides, notes %q\n%s", len(l), l[0].Notes, o.Content)
	}
}

func TestOpenOthers(t *testing.T) {
	for name, tt := range map[string][3]string{
		"a.csv":  {"a;b\n\"x;1\";2\n", "sheet", "a,b\nx;1,2\n"},
		"b.tsv":  {"a\tb\n1\t2,5\n", "sheet", "a,b\n1,2.5\n"},
		"c.GO":   {"package x\r\n", "code", "package x\n"},
		"d.html": {"<p>x", "html", "<p>x"},
		"e.tsx":  {"x", "react", "x"},
		"f.mmd":  {"graph TD", "diagram", "graph TD"},
		"g.conf": {"a=1", "code", "a=1"},
	} {
		o, err := OpenFile(name, []byte(tt[0]), nil)
		if err != nil || o.Kind != tt[1] || o.Content != tt[2] {
			t.Errorf("%s: %+v %v", name, o, err)
		}
	}
	for _, bad := range []string{"x.xlsx", "x.docx", "x.pptx", "x.pdf", "x.bin"} {
		if _, err := OpenFile(bad, []byte("\x00\x01"), nil); err == nil {
			t.Errorf("%s was opened", bad)
		}
	}
}
