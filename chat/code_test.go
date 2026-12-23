package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestRunCode(t *testing.T) {
	csv := Blob{"sales.csv", []byte("month,total\nJan,\"1,200\"\nFeb,$900\n")}
	for src, want := range map[string]string{
		`1 + 2`: "3", `console.log("a", {b: 1}); [1,2,3].map(x => x*x)`: "9",
		`sum(readCSV("sales.csv").map(r => r.total))`:                   "2100",
		`const g = groupBy([{k:"a",v:1},{k:"a",v:2}], "k"); g.a.length`: "2",
		`files()`: "sales.csv", `median([3,1,2])`: "2",
	} {
		if p := RunCode(context.Background(), src, []Blob{csv}, nil); p.Err != "" || !strings.Contains(p.Out, want) {
			t.Errorf("%s: %q %q", src, p.Out, p.Err)
		}
	}
	p := RunCode(context.Background(), `chart({type:"bar",title:"T",labels:["a","b"],series:{x:[1,2]}}); writeCSV("o.csv",[{a:1,b:"x,y"}])`, nil, nil)
	if p.Err != "" || len(p.Charts) != 1 || len(p.Files) != 1 || string(p.Files[0].Data) != "a,b\n1,\"x,y\"\n" {
		t.Errorf("%+v", p)
	}
	for _, src := range []string{`require("fs")`, `fetch("https://x.y")`, `readText("/etc/passwd")`, `nope(`, `(function f(){f()})()`} {
		if p := RunCode(context.Background(), src, nil, nil); p.Err == "" {
			t.Errorf("%s ran: %q", src, p.Out)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p := RunCode(ctx, `while(true){}`, nil, nil); p.Err == "" {
		t.Error("an endless loop ended without an error")
	}
}

func TestReadDocs(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetSheetRow("Sheet1", "A1", &[]any{"name", "qty"})
	_ = f.SetSheetRow("Sheet1", "A2", &[]any{"rope", 4})
	var x bytes.Buffer
	_ = f.Write(&x)
	var w bytes.Buffer
	z := zip.NewWriter(&w)
	d, _ := z.Create("word/document.xml")
	_, _ = d.Write([]byte(`<w:document xmlns:w="w"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Plan</w:t></w:r></w:p><w:p><w:r><w:t>Buy rope &amp; tar</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>k</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>v</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`))
	z.Close()
	for _, c := range []struct {
		name, want string
		data       []byte
	}{{"a.xlsx", "| rope | 4 |", x.Bytes()}, {"a.docx", "# Plan\n\nBuy rope & tar", w.Bytes()}, {"a.csv", "x,y", []byte("x,y")}, {"a.pdf", "Hello PDF", pdf}} {
		d, err := ReadDoc(c.name, c.data)
		if err != nil || !strings.Contains(d.Text, c.want) {
			t.Errorf("%s: %q %v", c.name, d.Text, err)
		}
	}
	if _, err := ReadDoc("x.bin", []byte{0, 1, 2, 255}); err != ErrFileKind {
		t.Error(err)
	}
	if _, err := ReadDoc("x.docx", []byte("not a zip")); err == nil {
		t.Error("a broken document was read")
	}
}

// pdf is a one-page document that says Hello PDF.
var pdf = []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 200]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n4 0 obj<</Length 44>>stream\nBT /F1 24 Tf 40 100 Td (Hello PDF) Tj ET    \nendstream endobj\n5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R/Size 6>>\n")
