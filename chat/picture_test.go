package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/xuri/excelize/v2"
)

func bigPic(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 4000, 2000))
	for i := range im.Pix {
		im.Pix[i] = 255
	}
	for y := 1000; y < 1010; y++ { // a thin red line in the right half
		for x := 3000; x < 3100; x++ {
			im.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func red(im image.Image) (n int) {
	for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
		for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
			if r, g, b, _ := im.At(x, y).RGBA(); r > 0xC000 && g < 0x5000 && b < 0x5000 {
				n++
			}
		}
	}
	return n
}

func TestFullSizePictures(t *testing.T) {
	ctx := context.Background()
	c := following(t, func(said) turn { return turn{Text: "ok"} })
	f, err := c.Attach(ctx, "plan.png", bigPic(t))
	if err != nil || len(f.Pages) != 1 {
		t.Fatal(err, f)
	}
	small, _ := os.ReadFile(c.Store.Blob(f))
	if cfg, _, _ := image.DecodeConfig(bytes.NewReader(small)); cfg.Width != 1568 {
		t.Fatal(cfg)
	}
	big, err := c.full(ctx, f)
	if err != nil || big.Bounds().Dx() != 4000 {
		t.Fatal(err, big.Bounds())
	}
	ts := &toolSet{c: c}
	ts.fresh()
	ts.files = []File{f}
	got := ts.do1(ctx, Call{Name: "look_closer", Args: `{"picture":"plan.png","x":75,"y":49,"width":3,"height":3}`})
	if got.Status != "done" || len(ts.pics) != 1 || len(got.Files) != 1 {
		t.Fatalf("%+v", got)
	}
	part, _ := os.ReadFile(c.Store.Blob(c.Store.Files(ctx, got.Files)[0]))
	im, _, _ := image.Decode(bytes.NewReader(part))
	if im.Bounds().Dx() < 480 || red(im) < 500 {
		t.Fatal(im.Bounds(), red(im))
	}
	for _, bad := range []string{`{"picture":"x.png","x":0,"y":0,"width":9,"height":9}`, `{"picture":"plan.png","x":100,"y":0,"width":9,"height":9}`, `{"picture":"plan.png","x":0,"y":0}`} {
		if got := ts.do1(ctx, Call{Name: "look_closer", Args: bad}); got.Status != "failed" {
			t.Error(bad, got.Result)
		}
	}
	// A picture made by code is shown to both.
	ts.pics = nil
	got = ts.do1(ctx, Call{Name: "run_code", Args: toJSON(map[string]string{"code": `const p = picture("plan.png"); print(p.width, p.height); p.crop(2900, 900, 400, 300).arrow(10, 10, 100, 100).text("Here", 110, 90, {size: 40, fill: "white"}).save("marked.png"); picture("marked.png").rotate(90).save("turned.jpg"); print(picture("turned.jpg").width)`})})
	if got.Status != "done" || !strings.Contains(got.Result, "4000 2000\n300") || len(got.Files) != 2 || len(ts.pics) != 2 {
		t.Fatalf("%+v", got)
	}
	// Small ones aren't kept twice.
	if f, _ := c.Attach(ctx, "p.png", redPic("red.jpg")); len(f.Pages) != 0 {
		t.Error("a small picture was kept twice")
	}
}

func TestPictureOps(t *testing.T) {
	run := func(src string) Program {
		p := runCode(context.Background(), src, nil, nil, nil)
		if p.Err != "" {
			t.Fatalf("%s\n%s", p.Err, src)
		}
		return p
	}
	p := run(`const p = newPicture(200, 100, "white"); p.rect(20, 20, 40, 40, {fill: "red"}); p.circle(150, 50, 20, {color: "red"}); p.line(0, 90, 200, 90, {color: "red", width: 4}); const q = p.copy().flip("h").resize(100).adjust(1, 1).grey(); print(q.width, q.height); p.paste(q, 0, 0); p.hide(0, 0, 10, 10); p.save("a")`)
	im, _, err := image.Decode(bytes.NewReader(p.Files[0].Data))
	if err != nil || p.Files[0].Name != "a.png" || red(im) < 700 || !strings.Contains(p.Out, "100 50") {
		t.Fatal(err, p.Files[0].Name, red(im), p.Out)
	}
	for _, bad := range []string{`newPicture(1e6, 1e6)`, `newPicture(9,9).rotate(45)`, `picture("x.png")`, `newPicture(9,9).crop(20,20,5,5)`} {
		if p := runCode(context.Background(), bad, nil, nil, nil); p.Err == "" {
			t.Error("this should fail:", bad)
		}
	}
	if out := os.Getenv("OFFICE_OUT"); out != "" {
		_ = os.WriteFile(filepath.Join(out, "ops.png"), p.Files[0].Data, 0o644)
	}
}

func TestDressedWorkbook(t *testing.T) {
	p := RunCode(context.Background(), `writeXLSX("s", {"My sales": [{Month: "Jan", Sales: 5, OK: "yes"}, {Month: "Feb", Sales: 9, OK: "no"}]});
styleXLSX("s.xlsx", {"My sales": {styles: {"A1:C1": {bold: true, fill: "#223344", color: "white"}, "B2:B3": {format: "#,##0.00"}}, widths: {A: 24, "B:C": 12}, freeze: "A2", filter: "A1:C3", choices: {"C2:C3": ["yes", "no"]}, scale: {"B2:B3": ["white", "green"]}, bars: {"B2:B3": "blue"}, merge: ["A5:B5"], charts: [{type: "line", at: "E2", title: "Sales", labels: "A2:A3", series: {Sales: "B2:B3"}}]}}, "t.xlsx")`, nil, nil)
	if p.Err != "" || len(p.Files) != 2 {
		t.Fatal(p.Err, len(p.Files))
	}
	f, err := excelize.OpenReader(bytes.NewReader(p.Files[1].Data))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.GetCellValue("My sales", "B2"); v != "5.00" {
		t.Error("format", v)
	}
	if w, _ := f.GetColWidth("My sales", "A"); w != 24 {
		t.Error("width", w)
	}
	z, _ := zip.NewReader(bytes.NewReader(p.Files[1].Data), int64(len(p.Files[1].Data)))
	r, err := z.Open("xl/charts/chart1.xml")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	for _, want := range []string{"<f>&#39;My sales&#39;!$B$2:$B$3</f>", "<f>&#39;My sales&#39;!$B$1</f>"} {
		if !strings.Contains(string(b), want) {
			t.Error("chart", string(b))
		}
	}
	for _, bad := range []string{`{"Nope": {}}`, `{"My sales": {charts: [{type: "blob", series: {a: "A1"}}]}}`, `{"My sales": {charts: [{type: "line"}]}}`} {
		if p := RunCode(context.Background(), `styleXLSX("t.xlsx", `+bad+`)`, p.Files, nil); p.Err == "" {
			t.Error("this should fail:", bad)
		}
	}
	if out := os.Getenv("OFFICE_OUT"); out != "" {
		_ = os.WriteFile(filepath.Join(out, "dressed.xlsx"), p.Files[1].Data, 0o644)
	}
}

const formSrc = `{"paper":"A4P","origin":"UpperLeft","fonts":{"input":{"name":"Helvetica","size":12},"label":{"name":"Helvetica","size":12}},
"pages":{"1":{"content":{"textfield":[{"id":"n1","name":"Full name","pos":[50,50],"width":200}],"checkbox":[{"id":"c1","name":"Agree","pos":[50,100],"width":15}],
"combobox":[{"id":"k1","name":"Colour","pos":[50,150],"width":100,"options":["red","blue"]}]}}}}`

func TestPDFWork(t *testing.T) {
	pdfSetup()
	var form bytes.Buffer
	if err := api.Create(t.Context(), nil, strings.NewReader(formSrc), io.Writer(&form), model.NewDefaultConfiguration()); err != nil {
		t.Fatal(err)
	}
	run := func(src string, in ...Blob) Program {
		p := RunCode(context.Background(), src, in, nil)
		if p.Err != "" {
			t.Fatalf("%s\n%s", p.Err, src)
		}
		return p
	}
	p := run(`print(formFields("f.pdf")); fillPDF("f.pdf", {n1: "Ada Lovelace", c1: "yes", k1: "blue"}, "g.pdf"); formFields("g.pdf")`, Blob{"f.pdf", form.Bytes()})
	last := p.Out[strings.LastIndex(p.Out, "\n[\n")+1:]
	var l []FormField
	if err := json.Unmarshal([]byte(last), &l); err != nil || len(l) != 3 || l[0].Value != true || l[1].Value != "blue" || l[2].Value != "Ada Lovelace" {
		t.Fatal(err, l, p.Out)
	}
	if p := RunCode(context.Background(), `fillPDF("f.pdf", {nope: 1})`, []Blob{{"f.pdf", form.Bytes()}}, nil); !strings.Contains(p.Err, "no field named nope") {
		t.Fatal(p.Err)
	}
	p = run(`writePDF("a", "First words"); writePDF("b", "Second words"); mergePDF(["a.pdf", "b.pdf"], "m.pdf"); pagesPDF("m.pdf", "2", "two.pdf"); rotatePDF("m.pdf", 90, "1", "r.pdf"); print(readText("two.pdf")); readText("m.pdf")`)
	if !strings.Contains(p.Out, "First words") || strings.Count(p.Out, "Second words") != 2 || len(p.Files) != 5 {
		t.Fatal(p.Out)
	}
	if p := RunCode(context.Background(), `mergePDF(["x.pdf", "x.pdf"])`, []Blob{{"x.pdf", []byte("%PDF-1.4 broken")}}, nil); p.Err == "" {
		t.Fatal("a broken file was merged")
	}
}
