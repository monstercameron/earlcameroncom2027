//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const officeSample = `# Quarterly report

Some *italic*, **bold**, ` + "`code`" + ` and a [link](https://example.com/a?b=1&c=2). It cites a page [1].
A second line with <angle> & "quotes", é, Ω and Ж.

## Numbers

| Month | Sales | Note |
|---|---:|---|
| Jan | 1,200 | fine |
| Feb | 900 | a longer note, which has to wrap inside of its cell when the page is not wide enough for it |

1. first
2. second
   - inner
   - inner two
3. third

Then again:

1. one
2. two

- [x] done
- [ ] to do

> A quote with **weight**.

` + "```go\nfunc main() {\n\tfmt.Println(\"<hi>\")\n}\n```" + `

$$
E = mc^2
$$

---

![A red square](/chat/file/red)

[1]: https://example.com/source
`

const deckSample = `# The plan for spring

A short deck

Notes: Say hello.

---

## Why now

- Costs fell by **a third**
- Two teams are free
  - design
  - build
- See [the memo](https://example.com)

Notes:
Pause here.
Ask for questions.

---

## Figures

| Month | Sales |
|---|---|
| Jan | 1,200 |
| Feb | 900 |

After the table.

---

## A picture

It is red.

![red](/chat/file/red)

---

` + "```\n---\nnot a break\n```\n"

func redPic(id string) []byte {
	if id != "red" && id != "red.jpg" {
		return nil
	}
	im := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for i := range im.Pix {
		if i%4 == 0 || i%4 == 3 {
			im.Pix[i] = 200
		}
	}
	im.Set(0, 0, color.White)
	var b bytes.Buffer
	_ = jpeg.Encode(&b, im, nil)
	return b.Bytes()
}

// parts opens an office file, checks that every XML part parses and that
// every part a relationship names is there, and returns them.
func parts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		if _, had := out[f.Name]; had {
			t.Errorf("%s is there twice", f.Name)
		}
		out[f.Name] = string(b)
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			for d := xml.NewDecoder(bytes.NewReader(b)); ; {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
	}
	for name, src := range out {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		dir := filepath.Dir(filepath.Dir(name))
		var rs struct {
			Relationship []struct{ Target, TargetMode string } `xml:"Relationship"`
		}
		_ = xml.Unmarshal([]byte(src), &struct {
			XMLName xml.Name
			R       *[]struct{ Target, TargetMode string } `xml:"Relationship"`
		}{R: &rs.Relationship})
		for _, s := range strings.Split(src, `Target="`)[1:] {
			target, rest, _ := strings.Cut(s, `"`)
			if strings.HasPrefix(rest, ` TargetMode="External"`) {
				continue
			}
			if p := filepath.Join(dir, target); out[p] == "" {
				t.Errorf("%s names %s, which isn't there", name, p)
			}
		}
	}
	return out
}

// keep writes a file for a person to look at, when OFFICE_OUT is set.
func keep(t *testing.T, name string, b []byte) {
	if dir := os.Getenv("OFFICE_OUT"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDocx(t *testing.T) {
	b := Docx("Quarterly report", officeSample, redPic)
	keep(t, "t.docx", b)
	p := parts(t, b)
	d := p["word/document.xml"]
	if strings.Count(d, "Quarterly report") != 1 {
		t.Error("the title should be there once")
	}
	for _, want := range []string{`w:val="Heading2"`, `r:embed="`, `w:tblHeader`, "☑ ", "E = mc^2", "&lt;angle&gt;", `<w:numId w:val="2"/>`, `<w:numId w:val="3"/>`, "[1]"} {
		if !strings.Contains(d, want) {
			t.Errorf("no %s", want)
		}
	}
	back, err := ReadDoc("t.docx", b)
	if err != nil || !strings.Contains(back.Text, "a longer note") {
		t.Errorf("can't be read back: %v %q", err, back.Text)
	}
	changed, n, err := replaceText(b, map[string]string{"bold, code": "x", "third": "last"})
	if err != nil || n != 2 {
		t.Fatalf("changed %d places: %v", n, err)
	}
	if back, _ := ReadDoc("t.docx", changed); !strings.Contains(back.Text, "italic, x and a") || !strings.Contains(back.Text, "last") {
		t.Errorf("not changed: %q", back.Text)
	}
	parts(t, changed)
}

func TestPDF(t *testing.T) {
	b, err := PDF("Quarterly report", officeSample+strings.Repeat("\n\nMore words to fill the page with, so that it has to go on to another one.", 60), redPic)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "t.pdf", b)
	d, err := ReadDoc("t.pdf", b)
	if err != nil || !strings.Contains(d.Text, "Page 3") {
		t.Fatalf("%v: %.200s", err, d.Text)
	}
	for _, want := range []string{"Quarterly report", "Ω and Ж", "second", "Println", "E = mc^2"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("no %q", want)
		}
	}
}

func TestPPTX(t *testing.T) {
	l := Slides(deckSample)
	if len(l) != 5 || l[1].Notes != "Pause here.\nAsk for questions." || !strings.Contains(l[4].Body, "not a break") {
		t.Fatalf("slides: %+v", l)
	}
	b := PPTX("Deck", deckSample, redPic)
	keep(t, "t.pptx", b)
	p := parts(t, b)
	if p["ppt/slides/slide5.xml"] == "" || p["ppt/media/image1.jpeg"] == "" || !strings.Contains(p["ppt/slides/slide3.xml"], "<a:tbl>") {
		t.Error("slides are missing something")
	}
	if d, err := ReadDoc("t.pptx", b); err != nil || !strings.Contains(d.Text, "Ask for questions") {
		t.Errorf("can't be read back: %v", err)
	}
	parts(t, PPTX("Empty", "", nil))
	b, err := DeckPDF("Deck", deckSample, redPic)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "deck.pdf", b)
	if d, err := ReadDoc("t.pdf", b); err != nil || !strings.Contains(d.Text, "Page 5") || strings.Contains(d.Text, "Page 6") {
		t.Errorf("five slides should be five pages: %v", err)
	}
}

func TestSheets(t *testing.T) {
	src := "=== Sales ===\nMonth,Total,Share\nJan,\"$1,200\",25%\nFeb,900,0.5\nAll,=SUM(B2:B3),=B4*2\n=== Other/Tab ===\n\"a, b\",=Sales!B4+1\n007,\n"
	l := Sheets(src)
	if len(l) != 2 || l[1].Name != "Other-Tab" || l[1].Rows[0][0] != "a, b" {
		t.Fatalf("%+v", l)
	}
	if again := Sheets(SheetText(l)); len(again) != 2 || again[0].Rows[3][1] != "=SUM(B2:B3)" {
		t.Fatalf("round trip: %+v", again)
	}
	v := Values(l)
	if v[0].Rows[3][1] != "2100" || v[0].Rows[3][2] != "4200" || v[1].Rows[0][1] != "2101" {
		t.Fatalf("values: %+v", v)
	}
	if v := Values(Sheets("=1/0,=NOPE(1),=A1+1")); !strings.HasPrefix(v[0].Rows[0][0], "#") {
		t.Errorf("errors: %+v", v)
	}
	b, err := XLSX(l)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "t.xlsx", b)
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := f.GetCellFormula("Sales", "B4"); s != "SUM(B2:B3)" {
		t.Errorf("formula %q", s)
	}
	if s, _ := f.GetCellValue("Sales", "B2"); s != "$1,200" {
		t.Errorf("money %q", s)
	}
	if s, _ := f.GetCellValue("Other-Tab", "A2"); s != "007" {
		t.Errorf("a code lost its zeros: %q", s)
	}
	src, err = SetCell(src, 0, 5, 1, "=B4/2")
	if err != nil || Values(Sheets(src))[0].Rows[5][1] != "1050" {
		t.Errorf("set cell: %v %q", err, src)
	}
}

func TestCodeMakesFiles(t *testing.T) {
	run := func(src string, in ...Blob) Program {
		p := RunCode(context.Background(), src, in, redPic)
		if p.Err != "" {
			t.Fatalf("%s\n%s", p.Err, src)
		}
		return p
	}
	p := run(`writeXLSX("a", {Data: [{name:"x", n:2},{name:"y", n:3}], Sum: [["total","=SUM(Data!B2:B3)"]]}); writeDOCX("b.docx", "# Hi\n\nthere ![](red.jpg)"); writePDF("c", "text"); writePPTX("d", "# One\n---\n# Two"); readXLSX("a.xlsx")[1].name`)
	if len(p.Files) != 4 || p.Files[0].Name != "a.xlsx" || !strings.Contains(p.Out, "y") {
		t.Fatalf("%+v", p.Out)
	}
	if parts(t, p.Files[1].Data)["word/media/image1.jpeg"] == "" {
		t.Error("the picture isn't in the document")
	}
	q := run(`editXLSX("a.xlsx", {Data: {B2: 10, C1: "new"}}, "e.xlsx"); replaceText("b.docx", {"there": "you"}, "f.docx") + " " + readXLSX("e.xlsx")[0].n`, p.Files...)
	if len(q.Files) != 2 || strings.TrimSpace(q.Out) != "1 10" {
		t.Fatalf("%q %d", q.Out, len(q.Files))
	}
}

func TestRunnable(t *testing.T) {
	r := Runnable("react", `import React, {useState} from "react"; import {BarChart} from "recharts"; import {Camera} from "lucide-react";
export default function App(): JSX.Element { const [n, set] = useState<number>(0); return <button className="p-2" onClick={() => set(n+1)}>{n}<BarChart/><Camera/></button> }`)
	for _, want := range []string{"react.js", "react-dom.js", "recharts.js", "prop-types.js", "lucide-react.js", "tailwind.js", "window.Recharts", "createRoot"} {
		if !strings.Contains(r, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Index(r, "react.js") > strings.Index(r, "react-dom.js") || strings.Contains(r, "couldn't start") {
		t.Error("wrong order, or it failed:", r[:600])
	}
	h := Runnable("html", `<script src="https://cdnjs.cloudflare.com/ajax/libs/Chart.js/4.4.1/chart.umd.min.js" integrity="x"></script><script src="https://cdn.jsdelivr.net/npm/d3@7"></script>
<script type="importmap">{"imports":{"three":"https://unpkg.com/three/build/three.module.js"}}</script>
<script type="module">import * as THREE from "three"; import {OrbitControls} from "three/addons/controls/OrbitControls.js"; new OrbitControls(THREE)</script><script>plain()</script><script type="application/json" id="database">{}</script>`)
	for _, want := range []string{`<script crossorigin src="/canvas/lib/2/chart.js"></script>`, `/canvas/lib/2/d3.js`, `/canvas/lib/2/three.js`, "window.THREE", "<script>plain()</script>", `id="database"`} {
		if !strings.Contains(h, want) {
			t.Errorf("no %s in %s", want, h)
		}
	}
	if strings.Contains(h, "https://") {
		t.Error("something still loads from outside:", h)
	}
	for _, bad := range []string{`<script src="https://evil.example/x.js"></script>`, `<script type="module">import x from "nope"; x()</script>`, `<script type="module">let let = 1</script>`} {
		if h := Runnable("html", bad); !strings.Contains(h, "reportError") {
			t.Errorf("%s isn't reported: %s", bad, h)
		}
	}
	if d := Drawing("mermaid", "graph TD; A-->B</script>"); strings.Count(d, "</script>") != 2 {
		t.Error("the source can end the script:", d)
	}
}
