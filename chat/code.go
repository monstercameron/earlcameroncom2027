//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/xuri/excelize/v2"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// Code the model writes is JavaScript, run by goja: an engine written in Go,
// inside the server. A program has no network, no disk and no clock to wait
// on; it sees the chat's files and hands back text, files and charts.

// Program is what a run produced.
type Program struct {
	Out, Err string
	Files    []Blob
	Charts   []string // chart fences, as in blog posts
}

// Blob is a named file.
type Blob struct {
	Name string
	Data []byte
}

const (
	codeTime  = 20 * time.Second
	codeOut   = 40_000
	codeFiles = 10
	codeBytes = 20 << 20
)

// prelude gives the model what data work needs. Everything else is plain
// JavaScript.
const prelude = `
const console = { log: (...a) => __print(a.map(v => typeof v === "string" ? v : __show(v)).join(" ")), };
console.info = console.warn = console.error = console.table = console.debug = console.log;
const print = console.log;
function __show(v) { if (v === undefined) return "undefined"; if (typeof v === "function") return "[function]"; try { return JSON.stringify(v, (k, x) => typeof x === "bigint" ? x + "n" : x, 1) ?? String(v) } catch { return String(v) } }
const num = v => { if (typeof v === "number") return v; const s = String(v ?? "").replace(/[$€£,%\s]/g, ""); return s === "" ? NaN : Number(s) };
const sum = a => a.reduce((x, y) => x + num(y), 0), mean = a => sum(a) / a.length;
const median = a => { const s = a.map(num).sort((x, y) => x - y), m = s.length >> 1; return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2 };
const stdev = a => { const m = mean(a); return Math.sqrt(sum(a.map(x => (num(x) - m) ** 2)) / (a.length - 1)) };
const quantile = (a, q) => { const s = a.map(num).sort((x, y) => x - y), i = (s.length - 1) * q, l = Math.floor(i); return s[l] + ((s[l + 1] ?? s[l]) - s[l]) * (i - l) };
const groupBy = (rows, key) => { const o = {}; for (const r of rows) { const k = typeof key === "function" ? key(r) : r[key]; (o[k] ??= []).push(r) } return o };
const toRows = t => { const [h, ...b] = t; return b.map(r => Object.fromEntries(h.map((k, i) => [k, r[i] ?? ""]))) };
const parseCSV = (s, sep) => toRows(__csv(s, sep || ","));
const readCSV = (name, sep) => parseCSV(readText(name), sep);
const readXLSX = (name, sheet) => toRows(__xlsx(name, sheet || ""));
const toCSV = rows => { const h = Object.keys(rows[0] || {}); const q = v => /[",\n]/.test(v = String(v ?? "")) ? '"' + v.replace(/"/g, '""') + '"' : v; return [h, ...rows.map(r => h.map(k => r[k]))].map(r => r.map(q).join(",")).join("\n") + "\n" };
const writeCSV = (name, rows) => writeFile(name, toCSV(rows));
const writeXLSX = (name, data) => __make("xlsx", name, JSON.stringify(data, (k, v) => typeof v === "bigint" ? Number(v) : v));
const writeDOCX = (name, markdown) => __make("docx", name, String(markdown));
const writePDF = (name, markdown) => __make("pdf", name, String(markdown));
const writePPTX = (name, markdown) => __make("pptx", name, String(markdown));
const editXLSX = (name, changes, as) => __editXLSX(name, JSON.stringify(changes), as || name);
const styleXLSX = (name, sheets, as) => __styleXLSX(name, JSON.stringify(sheets), as || name);
const reviewDOCX = (name, { changes = {}, comments = {} } = {}, as) => __reviewDOCX(name, changes, comments, as || name);
const mergePDF = (names, as) => __pdf("merge", names, "", 0, as);
const photosPDF = (names, as) => __pdf("photos", names, "", 0, as || "photos.pdf");
const pagesPDF = (name, pages, as) => __pdf("pages", [name], String(pages), 0, as || name);
const rotatePDF = (name, degrees, pages, as) => __pdf("rotate", [name], String(pages || ""), degrees, as || name);
const formFields = name => JSON.parse(__form(name));
const fillPDF = (name, values, as) => __fill(name, JSON.stringify(values), as || name);
const __pic = id => { const run = (op, a = [], s = "", o = {}) => { __draw(id, op, a.map(num), String(s), o); return p };
  const p = { get width() { return __size(id)[0] }, get height() { return __size(id)[1] }, crop: (x, y, w, h) => run("crop", [x, y, w, h]), resize: (w, h) => run("resize", [w || 0, h || 0]), rotate: d => run("rotate", [d]), flip: way => run("flip", [], way || "h"),
    grey: () => run("grey"), adjust: (brightness = 1, contrast = 1) => run("adjust", [brightness, contrast]), hide: (x, y, w, h) => run("hide", [x, y, w, h]), rect: (x, y, w, h, o) => run("rect", [x, y, w, h], "", o), circle: (x, y, r, o) => run("circle", [x, y, r], "", o),
    line: (x1, y1, x2, y2, o) => run("line", [x1, y1, x2, y2], "", o), arrow: (x1, y1, x2, y2, o) => run("arrow", [x1, y1, x2, y2], "", o), text: (s, x, y, o) => run("text", [x, y], s, o), paste: (other, x = 0, y = 0) => { __paste(id, other.__id, num(x), num(y)); return p },
    copy: () => __pic(__copy(id)), save: name => { __save(id, String(name)); return p }, __id: id };
  return p };
const picture = name => __pic(__open(name));
const newPicture = (w, h, color) => __pic(__blank(num(w), num(h), color || "white"));
const replaceText = (name, changes, as) => __replaceText(name, changes, as || name);
const extract = (name, path) => __extract(name, path);
const writeZIP = (name, names) => __zip(name, names.map(String));
const chart = o => { const { type = "bar", title = "", labels = [], series = {}, ...rest } = o; const c = v => String(v ?? "").replace(/[,\n|]/g, " "); const names = Object.keys(series);
  const head = Object.entries({ type, title, ...rest }).filter(([, v]) => v !== "" && v !== false && v != null).map(([k, v]) => k + ": " + (v === true ? "yes" : c(v)));
  __chart([...head, "", ["Label", ...names].map(c).join(", "), ...labels.map((l, i) => [c(l), ...names.map(n => { const v = num(series[n][i]); return Number.isFinite(v) ? v : "" })].join(", "))].join("\n")) };
`

// RunCode runs a program against files. pics are the pictures it can put in
// documents, by name.
func RunCode(ctx context.Context, src string, files []Blob, pics Pics) (p Program) {
	return runCode(ctx, src, files, pics, nil)
}

// runCode also takes a way to open the chat's pictures at full size.
func runCode(ctx context.Context, src string, files []Blob, pics Pics, open func(string) (image.Image, error)) (p Program) {
	vm := goja.New()
	vm.SetMaxCallStackSize(4000)
	var out strings.Builder
	size := 0
	find := func(name string) []byte {
		for i := len(p.Files) - 1; i >= 0; i-- {
			if p.Files[i].Name == name {
				return p.Files[i].Data
			}
		}
		for _, f := range files {
			if f.Name == name {
				return f.Data
			}
		}
		have := []string{}
		for _, f := range files {
			have = append(have, f.Name)
		}
		panic(vm.NewGoError(fmt.Errorf("no file named %q; the files are: %s", name, strings.Join(have, ", "))))
	}
	set := func(name string, v any) { _ = vm.Set(name, v) }
	set("__print", func(s string) {
		if out.Len() < codeOut {
			out.WriteString(s + "\n")
		}
	})
	set("files", func() []string {
		l := []string{}
		for _, f := range files {
			l = append(l, f.Name)
		}
		return l
	})
	set("readText", func(name string) string {
		b := find(name)
		if d, err := ReadDoc(name, b); err == nil && !strings.HasSuffix(strings.ToLower(name), ".csv") {
			return d.Text
		}
		return strings.TrimPrefix(string(b), "\ufeff")
	})
	write := func(name string, data []byte) {
		size += len(data)
		if len(p.Files) >= codeFiles || size > codeBytes {
			panic(vm.NewGoError(errors.New("too many files, or too big")))
		}
		p.Files = append(p.Files, Blob{Name: clip(strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`/\`, r) {
				return '-'
			}
			return r
		}, name), 80), Data: data})
	}
	try := func(b []byte, err error) []byte {
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return b
	}
	set("writeFile", func(name, text string) { write(name, []byte(text)) })
	set("__make", func(kind, name, src string) {
		if !strings.HasSuffix(strings.ToLower(name), "."+kind) {
			name += "." + kind
		}
		title := strings.TrimSuffix(name, name[len(name)-len(kind)-1:])
		if p := flow(src); len(p) > 0 && p[0].Kind == "h" && p[0].Level == 1 {
			title = p[0].text()
		}
		switch kind {
		case "xlsx":
			l, err := sheetsOf(src)
			try(nil, err)
			write(name, try(XLSX(l)))
		case "docx":
			write(name, Docx(title, src, pics))
		case "pdf":
			write(name, try(PDF(title, src, pics)))
		case "pptx":
			write(name, PPTX(title, src, pics))
		}
	})
	set("__editXLSX", func(name, changes, as string) {
		var m map[string]map[string]any
		if json.Unmarshal([]byte(changes), &m) != nil {
			try(nil, errors.New(`editXLSX needs changes such as {"Sheet1": {"B2": 5, "B3": "=SUM(B1:B2)"}}`))
		}
		write(as, try(editXLSX(asXLSX(find(name), true), m)))
	})
	set("__replaceText", func(name string, changes map[string]string, as string) int {
		b, n, err := replaceText(find(name), changes)
		write(as, try(b, err))
		return n
	})
	set("__reviewDOCX", func(name string, changes, comments map[string]string, as string) int {
		b, n, err := reviewDocx(find(name), changes, comments, "Glimmer", time.Now())
		write(as, try(b, err))
		return n
	})
	set("__styleXLSX", func(name, sheets, as string) {
		var m map[string]dress
		if err := json.Unmarshal([]byte(sheets), &m); err != nil {
			try(nil, errors.New("styleXLSX: "+err.Error()))
		}
		write(as, try(styleXLSX(asXLSX(find(name), true), m)))
	})
	set("__pdf", func(op string, names []string, pages string, by int, as string) {
		in := [][]byte{}
		for _, n := range names {
			in = append(in, find(n))
		}
		if as == "" {
			as = "merged.pdf"
		}
		switch op {
		case "photos":
			write(as, try(PhotosPDF(in)))
		case "merge":
			for i, b := range in {
				if !bytes.HasPrefix(b, []byte("%PDF-")) && isPicture(names[i]) {
					in[i] = try(PhotosPDF([][]byte{b}))
				}
			}
			write(as, try(mergePDF(ctx, in)))
		case "pages":
			write(as, try(pagesPDF(ctx, in[0], pages)))
		case "rotate":
			write(as, try(rotatePDF(ctx, in[0], by, pages)))
		}
	})
	set("unzip", func(name string) []string {
		l, err := unpack(name, find(name))
		try(nil, err)
		out := []string{}
		for _, f := range l {
			out = append(out, f.Path)
		}
		return out
	})
	took := 0
	set("__extract", func(name, inside string) string {
		l, err := unpack(name, find(name))
		try(nil, err)
		for _, f := range l {
			if f.Path != inside {
				continue
			}
			b := try(f.open())
			if took += len(b); took > packAll {
				try(nil, errors.New("that is too much to take out at once"))
			}
			files = append(slices.Clip(files), Blob{name + "/" + inside, b})
			return name + "/" + inside
		}
		try(nil, fmt.Errorf("there is no %q in %s; unzip(%q) lists what is", inside, name, name))
		return ""
	})
	set("__zip", func(name string, names []string) {
		if !strings.HasSuffix(strings.ToLower(name), ".zip") {
			name += ".zip"
		}
		in := []Blob{}
		for _, n := range names {
			if isPicture(n) && pics != nil && !slices.ContainsFunc(p.Files, func(f Blob) bool { return f.Name == n }) {
				if b := pics(n); b != nil {
					in = append(in, Blob{n, b})
					continue
				}
			}
			in = append(in, Blob{path.Base(n), find(n)})
		}
		write(name, try(writeZip(in)))
	})
	set("__form", func(name string) string {
		l, err := pdfFields(ctx, find(name))
		try(nil, err)
		return toJSON(l)
	})
	set("__fill", func(name, values, as string) {
		var m map[string]any
		try(nil, json.Unmarshal([]byte(values), &m))
		write(as, try(fillPDF(ctx, find(name), m)))
	})
	var works []*canvas
	add := func(im *image.RGBA) int {
		if works = append(works, &canvas{im}); len(works) > 40 {
			try(nil, errors.New("too many pictures at once"))
		}
		return len(works) - 1
	}
	set("__open", func(name string) int {
		for i := len(p.Files) - 1; i >= 0; i-- {
			if p.Files[i].Name == name {
				im, _, err := image.Decode(bytes.NewReader(p.Files[i].Data))
				try(nil, err)
				return add(flat(im, fullSide))
			}
		}
		if open == nil {
			try(nil, errors.New("there are no pictures here"))
		}
		im, err := open(name)
		try(nil, err)
		return add(flat(im, fullSide))
	})
	set("__blank", func(w, h float64, color string) int {
		if w < 1 || h < 1 || w*h > 40_000_000 {
			try(nil, errors.New("a picture needs a width and height that make sense"))
		}
		im := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		draw.Draw(im, im.Bounds(), image.NewUniform(hue(color)), image.Point{}, draw.Src)
		return add(im)
	})
	set("__copy", func(i int) int { return add(flat(works[i].im, fullSide)) })
	set("__size", func(i int) []int { b := works[i].im.Bounds(); return []int{b.Dx(), b.Dy()} })
	set("__draw", func(i int, op string, a []float64, s string, o map[string]any) { try(nil, works[i].do(op, a, s, o)) })
	set("__paste", func(i, from int, x, y float64) {
		b := works[from].im
		draw.Draw(works[i].im, b.Bounds().Add(image.Pt(int(x), int(y))), b, image.Point{}, draw.Over)
	})
	set("__save", func(i int, name string) {
		if !isPicture(name) {
			name += ".png"
		}
		write(name, try(works[i].encode(name)))
	})
	set("__csv", func(s, sep string) [][]string {
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(s, "\ufeff")))
		r.Comma, r.FieldsPerRecord, r.LazyQuotes = []rune(sep + ",")[0], -1, true
		rows, err := r.ReadAll()
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return rows
	})
	set("__xlsx", func(name, sheet string) [][]string {
		f, err := excelize.OpenReader(bytes.NewReader(asXLSX(find(name), false)), excelize.Options{UnzipSizeLimit: 300 << 20, RawCellValue: true})
		if err != nil {
			panic(vm.NewGoError(err))
		}
		defer f.Close()
		if sheet == "" {
			sheet = f.GetSheetName(0)
		}
		rows, err := f.GetRows(sheet)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return rows
	})
	set("__chart", func(src string) {
		if c := blog.ParseChart(src); c.Error != "" {
			panic(vm.NewGoError(errors.New("chart: " + c.Error)))
		}
		if len(p.Charts) < 8 {
			p.Charts = append(p.Charts, src)
		}
	})
	ctx, cancel := context.WithTimeout(ctx, codeTime)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("stopped after 20 seconds") })
	defer stop()
	defer func() {
		if r := recover(); r != nil {
			p.Err = fmt.Sprint(r)
		}
		p.Out = out.String()
	}()
	if _, err := vm.RunString(prelude); err != nil {
		p.Err = err.Error()
		return p
	}
	v, err := vm.RunScript("program.js", src)
	if err != nil {
		p.Err = strings.ReplaceAll(err.Error(), "GoError: ", "")
		return p
	}
	// Like a notebook, a program's last value is shown.
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if s := show(vm, v); s != "" && s != "[function]" {
			out.WriteString(s + "\n")
		}
	}
	return p
}

func show(vm *goja.Runtime, v goja.Value) string {
	if f, ok := v.Export().(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
		return fmt.Sprint(f)
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	fn, ok := goja.AssertFunction(vm.Get("__show"))
	if !ok {
		return v.String()
	}
	r, err := fn(nil, v)
	if err != nil {
		return v.String()
	}
	return r.String()
}
