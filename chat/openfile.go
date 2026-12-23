//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Opened is a file as a canvas that can be worked on. Note says what didn't
// come along.
type Opened struct {
	Kind, Lang, Content, Note string
	Before                    string    // the text without the changes tracked in the file, if it has any
	Remarks                   []Comment // what is noted in its margin
}

var codeKinds = map[string]string{".go": "go", ".js": "javascript", ".mjs": "javascript", ".ts": "typescript", ".py": "python", ".rs": "rust", ".sh": "bash", ".sql": "sql", ".css": "css", ".json": "json", ".yaml": "yaml", ".yml": "yaml", ".toml": "toml", ".xml": "xml", ".c": "c", ".h": "c", ".cpp": "cpp", ".cs": "csharp",
	".java": "java", ".kt": "kotlin", ".swift": "swift", ".rb": "ruby", ".php": "php", ".lua": "lua", ".r": "r", ".tex": "latex", ".ini": "ini", ".env": "bash", ".log": "text"}

// Open makes a canvas of a stored file, with its pictures kept as files.
func (c *Chat) Open(ctx context.Context, f File) (Opened, error) {
	if f.Image {
		return Opened{}, ErrFileKind
	}
	data, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return Opened{}, err
	}
	if isPart(f.Name, data) {
		return Opened{Kind: "html", Content: partPage(strings.TrimSuffix(f.Name, path.Ext(f.Name)), FilePrefix+f.ID)}, nil
	}
	return OpenFile(f.Name, data, func(name string, data []byte) string {
		p, err := c.Attach(ctx, name, data)
		if err != nil {
			return ""
		}
		return p.ID
	})
}

// OpenFile makes a canvas of a file. put keeps a picture of it, and returns
// its file ID.
func OpenFile(name string, data []byte, put func(name string, data []byte) string) (o Opened, err error) {
	defer func() { // a broken file must not take the server down
		if r := recover(); r != nil {
			err = ErrFileKind
		}
	}()
	ext := strings.ToLower(path.Ext(name))
	text := func() string { return strings.TrimPrefix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\ufeff") }
	switch ext {
	case ".xlsx", ".xlsm", ".ods":
		return fromXLSX(asXLSX(data, true))
	case ".xls":
		if isStreams(data) {
			o, err := fromXLSX(asXLSX(data, true))
			o.Note = strings.TrimSpace(o.Note + " Old Excel files come with the results of their formulas, not the formulas.")
			return o, err
		}
	case ".odp":
		s, err := fromODP(data)
		return Opened{Kind: "slides", Content: s, Note: "Only the text came along, not the pictures or how it looked."}, err
	case ".ipynb", ".eml", ".msg", ".doc":
		d, err := ReadDoc(name, data)
		return Opened{Kind: "markdown", Content: d.Text, Note: d.Note}, err
	case ".docx":
		return fromDocx(data, put)
	case ".pptx":
		return fromPPTX(data, put)
	case ".pdf", ".odt", ".rtf", ".epub":
		d, err := ReadDoc(name, data)
		if err == nil && strings.TrimSpace(d.Text) == "" {
			err = ErrFileKind
		}
		return Opened{Kind: "markdown", Content: d.Text, Note: cmp.Or(d.Note, "Only the text came along, not how it looked.")}, err
	}
	data, ok := asText(data)
	if !ok {
		return o, ErrFileKind
	}
	switch ext {
	case ".csv", ".tsv":
		r := csv.NewReader(strings.NewReader(text()))
		r.FieldsPerRecord, r.LazyQuotes = -1, true
		line, _, _ := strings.Cut(text(), "\n")
		if ext == ".tsv" || strings.Count(line, "\t") > strings.Count(line, ",") {
			r.Comma = '\t'
		} else if strings.Count(line, ";") > strings.Count(line, ",") {
			r.Comma = ';'
		}
		rows, err := r.ReadAll()
		if err != nil {
			return o, ErrFileKind
		}
		if r.Comma != ',' {
			plainNumbers(rows)
		}
		return Opened{Kind: "sheet", Content: SheetText([]Sheet{{Name: "Sheet1", Rows: rows}})}, nil
	case ".md", ".markdown", ".txt":
		return Opened{Kind: "markdown", Content: text()}, nil
	case ".html", ".htm":
		return Opened{Kind: "html", Content: text()}, nil
	case ".svg":
		return Opened{Kind: "svg", Content: text()}, nil
	case ".jsx", ".tsx":
		return Opened{Kind: "react", Content: text()}, nil
	case ".mmd":
		return Opened{Kind: "diagram", Lang: "mermaid", Content: text()}, nil
	}
	return Opened{Kind: "code", Lang: cmp.Or(codeKinds[ext], "text"), Content: text()}, nil
}

// ---- Excel ----------------------------------------------------------------------------------------

func fromXLSX(data []byte) (Opened, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 300 << 20})
	if err != nil {
		return Opened{}, ErrFileKind
	}
	defer f.Close()
	o := Opened{Kind: "sheet"}
	var l []Sheet
	cells, words, dates := 0, map[int]string{}, map[int]bool{}
	for _, name := range f.GetSheetList() {
		if name == listSheet {
			continue
		}
		raw, err := f.GetRows(name, excelize.Options{RawCellValue: true})
		if err != nil {
			continue // a sheet that is only a chart
		}
		shown, _ := f.GetRows(name)
		s, look := Sheet{Name: name}, map[string][]area{}
		wide := 0
		for r, row := range raw {
			if cells > mostCells {
				o.Note = "The workbook is very large, so the end was left out."
				break
			}
			out := make([]string, len(row))
			for c, v := range row {
				cells++
				at, _ := excelize.CoordinatesToCellName(c+1, r+1)
				id, _ := f.GetCellStyle(name, at)
				if _, ok := words[id]; !ok {
					words[id], dates[id] = styleWords(f, id)
				}
				if fx, _ := f.GetCellFormula(name, at); fx != "" {
					v = "=" + excelMarks.Replace(strings.TrimPrefix(fx, "="))
				} else if n, err := strconv.ParseFloat(v, 64); err == nil && dates[id] {
					if t, err := excelize.ExcelDateToTime(n, false); err == nil && n >= 1 {
						if v = t.Format("2006-01-02"); n != math.Floor(n) {
							v = t.Format("2006-01-02 15:04")
						}
					} else if r < len(shown) && c < len(shown[r]) {
						v = shown[r][c]
					}
				} else if t, _ := f.GetCellType(name, at); t == excelize.CellTypeBool {
					v = map[string]string{"1": "TRUE", "0": "FALSE"}[v]
				}
				out[c] = v
				if w := words[id]; w != "" && v != "" {
					look[w] = grow(look[w], r, c)
				}
			}
			wide = max(wide, len(out))
			s.Rows = append(s.Rows, out)
		}
		for c := range min(wide, mostCols) {
			n, _ := excelize.ColumnNumberToName(c + 1)
			if w, err := f.GetColWidth(name, n); err == nil && math.Abs(w-9.140625) > 0.2 {
				s.Dress = append(s.Dress, fmt.Sprintf("width %s %s", n, strconv.FormatFloat(math.Round(w*10)/10, 'f', -1, 64)))
			}
		}
		if p, err := f.GetPanes(name); err == nil && p.Freeze && p.XSplit+p.YSplit > 0 {
			s.Dress = append(s.Dress, "freeze "+area{p.YSplit, p.XSplit, p.YSplit, p.XSplit}.String())
		}
		for _, w := range slices.Sorted(maps2(look)) {
			for _, a := range look[w][:min(len(look[w]), 100)] {
				s.Dress = append(s.Dress, "style "+a.String()+" "+w)
			}
		}
		s.Dress = append(s.Dress, rulesOf(f, name)...)
		l = append(l, s)
	}
	if len(l) == 0 {
		return o, ErrFileKind
	}
	if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil && slices.ContainsFunc(z.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, "xl/charts/chart") }) {
		o.Note = strings.TrimSpace(o.Note + " Its charts didn't come along.")
	}
	o.Content = SheetText(l)
	return o, nil
}

// excelMarks are in the file, and not in what Excel shows.
var excelMarks = strings.NewReplacer("_xlfn._xlws.", "", "_xlfn.", "", "_xlpm.", "", "_xlws.", "")

func maps2(m map[string][]area) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// grow adds a cell, which comes row by row, to the ranges of a look.
func grow(l []area, r, c int) []area {
	for i := len(l) - 1; i >= 0 && i >= len(l)-60; i-- {
		a := &l[i]
		if a.r0 == r && a.r1 == r && a.c1 == c-1 { // goes on to the right
			a.c1 = c
			// and joins the one above if it is just as wide now
			for j := range l[:i] {
				if l[j].r1 == r-1 && l[j].c0 == a.c0 && l[j].c1 == a.c1 {
					l[j].r1 = r
					return slices.Delete(l, i, i+1)
				}
			}
			return l
		}
		if a.r1 == r && a.r0 < r && a.c1 == c-1 { // a joined one gets longer: part it again
			a.r1 = r - 1
			return append(l, area{r, a.c0, r, c})
		}
	}
	for i := len(l) - 1; i >= 0 && i >= len(l)-60; i-- {
		if a := &l[i]; a.r1 == r-1 && a.c0 == c && a.c1 == c {
			a.r1 = r
			return l
		}
	}
	return append(l, area{r, c, r, c})
}

var plainFormats = map[int]string{1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 5: "$#,##0", 6: "$#,##0", 7: "$#,##0.00", 8: "$#,##0.00", 9: "0%", 10: "0.00%", 37: "#,##0", 38: "#,##0", 39: "#,##0.00", 40: "#,##0.00", 41: "#,##0", 42: "$#,##0", 43: "#,##0.00", 44: "$#,##0.00"}

// styleWords is a style of an Excel file in the words of our own sheets, and
// whether it is for dates.
func styleWords(f *excelize.File, id int) (string, bool) {
	st, err := f.GetStyle(id)
	if err != nil || st == nil {
		return "", false
	}
	var w []string
	if st.Font != nil {
		if st.Font.Bold {
			w = append(w, "bold")
		}
		if st.Font.Italic {
			w = append(w, "italic")
		}
		if c := hexIn(st.Font.Color); c != "" && c != "#000000" {
			w = append(w, "color="+c)
		}
	}
	if st.Fill.Type == "pattern" && st.Fill.Pattern == 1 && len(st.Fill.Color) > 0 {
		if c := hexIn(st.Fill.Color[0]); c != "" && c != "#FFFFFF" {
			w = append(w, "fill="+c)
		}
	}
	if a := st.Alignment; a != nil {
		if slices.Contains([]string{"left", "center", "right"}, a.Horizontal) {
			w = append(w, "align="+a.Horizontal)
		}
		if a.WrapText {
			w = append(w, "wrap")
		}
	}
	if len(st.Border) >= 4 {
		w = append(w, "border")
	}
	format, date := plainFormats[st.NumFmt], st.NumFmt >= 14 && st.NumFmt <= 22 || st.NumFmt >= 45 && st.NumFmt <= 47
	if c := st.CustomNumFmt; c != nil {
		format, date = ownFormat(*c)
	}
	if format != "" {
		w = append(w, "format="+format)
	}
	return strings.Join(w, " "), date
}

func hexIn(s string) string {
	s = strings.TrimPrefix(s, "#")
	if len(s) == 8 {
		s = s[2:]
	}
	if _, err := strconv.ParseUint(s, 16, 32); err != nil || len(s) != 6 {
		return ""
	}
	return "#" + strings.ToUpper(s)
}

// ownFormat makes an Excel number format one of the simple ones that our
// sheets know.
func ownFormat(s string) (format string, date bool) {
	s, _, _ = strings.Cut(s, ";")
	var bare strings.Builder
	for i, in := 0, false; i < len(s); i++ {
		switch {
		case s[i] == '"':
			in = !in
			if in && i+1 < len(s) && strings.ContainsRune("$", rune(s[i+1])) || in && (strings.HasPrefix(s[i+1:], "€") || strings.HasPrefix(s[i+1:], "£")) {
				bare.WriteString(s[i+1 : i+1+strings.IndexByte(s[i+1:]+`"`, '"')])
			}
		case in:
		case s[i] == '\\' || s[i] == '_' || s[i] == '*':
			i++
		case s[i] == '[':
			if j := strings.IndexByte(s[i:], ']'); j > 0 {
				if cur, ok := strings.CutPrefix(s[i:i+j], "[$"); ok {
					cur, _, _ = strings.Cut(cur, "-")
					bare.WriteString(cur)
				}
				i += j
			}
		default:
			bare.WriteByte(s[i])
		}
	}
	t := strings.TrimSpace(strings.NewReplacer("(", "", ")", "", " ", "").Replace(bare.String()))
	if strings.ContainsAny(strings.ToLower(t), "ymdhs") && !strings.ContainsAny(t, "#0") {
		return "", true
	}
	if !strings.ContainsAny(t, "#0") || strings.ContainsAny(t, "Ee?/@") {
		return "", false
	}
	return t, false
}

// rulesOf are the choices and conditions of a sheet of an Excel file.
// searchRule is the condition for a text in a cell, as we and others write it.
var searchRule = regexp.MustCompile(`(?i)^=?\s*(?:ISNUMBER|NOT\(ISERROR)\(SEARCH\("([^"]+)",\s*\$?[A-Z]+\$?\d+\)\)+$`)

func rulesOf(f *excelize.File, name string) (out []string) {
	merged, _ := f.GetMergeCells(name)
	for _, m := range merged[:min(len(merged), 2000)] {
		if a, ok := areaOf(m[0]); ok {
			out = append(out, "merge "+a.String())
		}
	}
	each := func(ref string, fn func(a area)) {
		for _, r := range strings.Fields(ref) {
			if a, ok := areaOf(r); ok {
				a.r1 = min(a.r1, MostRows-1)
				fn(a)
			}
		}
	}
	vals, _ := f.GetDataValidations(name)
	for _, v := range vals {
		opts := strings.Trim(v.Formula1, `"`)
		if v.Type == "list" && opts == v.Formula1 && opts != "" { // a range has them
			n := parseFormula(opts)
			if n == nil || n.op != "ref" {
				continue
			}
			if opts = "=" + strings.ReplaceAll(opts, "$", ""); n.name == listSheet {
				cols, _ := f.GetCols(listSheet)
				if n.in.c0 >= len(cols) {
					continue
				}
				opts = strings.Join(cols[n.in.c0], ",")
			}
		}
		if v.Type != "list" || opts == "" {
			continue
		}
		each(v.Sqref, func(a area) {
			if strings.EqualFold(strings.ReplaceAll(opts, " ", ""), "true,false") {
				out = append(out, "check "+a.String())
			} else {
				out = append(out, "list "+a.String()+" "+strings.Join(strings.Fields(opts), " "))
			}
		})
	}
	conds, _ := f.GetConditionalFormats(name)
	keys := []string{}
	for k := range conds {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, c := range conds[k] {
			line := ""
			if c.Type == "2_color_scale" || c.Type == "3_color_scale" {
				line = "scale %s " + strings.Join(slices.DeleteFunc([]string{hexIn(c.MinColor), hexIn(c.MidColor), hexIn(c.MaxColor)}, func(s string) bool { return s == "" }), " ")
			} else if c.Format != nil {
				how := ""
				if st, err := f.GetConditionalStyle(*c.Format); err == nil {
					if st.Font != nil && st.Font.Bold {
						how += " bold"
					}
					if st.Font != nil && hexIn(st.Font.Color) != "" {
						how += " color=" + hexIn(st.Font.Color)
					}
					if len(st.Fill.Color) > 0 && hexIn(st.Fill.Color[0]) != "" {
						how += " fill=" + hexIn(st.Fill.Color[0])
					}
				}
				op := map[string]string{"==": "=", "equal to": "=", "!=": "!=", "not equal to": "!=", ">": ">", "greater than": ">", "<": "<", "less than": "<", ">=": ">=", "greater than or equal to": ">=", "<=": "<=", "less than or equal to": "<="}[c.Criteria]
				v := strings.ReplaceAll(c.Value, `"`, "")
				switch {
				case how == "":
				case c.Type == "duplicate":
					line = "when %s dup" + how
				case c.Type == "text" && c.Criteria == "containing" && v != "", c.Type == "formula" && searchRule.MatchString(c.Criteria):
					if m := searchRule.FindStringSubmatch(c.Criteria); m != nil {
						v = m[1]
					}
					if v = "~" + v; strings.Contains(v, " ") {
						v = `"` + v + `"`
					}
					line = "when %s " + strings.ReplaceAll(v, "%", "%%") + how
				case c.Type == "cell" && op != "" && v != "" && !strings.Contains(v, "$"):
					if op += v; strings.Contains(op, " ") {
						op = `"` + op + `"`
					}
					line = "when %s " + strings.ReplaceAll(op, "%", "%%") + how
				}
			}
			if line != "" {
				each(k, func(a area) { out = append(out, fmt.Sprintf(line, a.String())) })
			}
		}
	}
	return out
}

// ---- Word and PowerPoint ------------------------------------------------------------------------

// leafNode is an element of an XML part.
type leafNode struct {
	name string
	attr map[string]string
	text string
	kids []*leafNode
}

func (n *leafNode) find(name string) *leafNode {
	if n == nil {
		return nil
	}
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
		if f := k.find(name); f != nil {
			return f
		}
	}
	return nil
}

func (n *leafNode) kid(name string) *leafNode {
	if n != nil {
		for _, k := range n.kids {
			if k.name == name {
				return k
			}
		}
	}
	return nil
}

func (n *leafNode) val(name string) string {
	if n == nil {
		return ""
	}
	return n.attr[name]
}

func (n *leafNode) walk(fn func(*leafNode) bool) {
	if n != nil && fn(n) {
		for _, k := range n.kids {
			k.walk(fn)
		}
	}
}

type officeZip struct {
	z    *zip.Reader
	put  func(string, []byte) string
	pics int
	kept map[string]string
}

func openOffice(data []byte, put func(string, []byte) string) (*officeZip, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrFileKind
	}
	return &officeZip{z: z, put: put, kept: map[string]string{}}, nil
}

func (o *officeZip) read(name string) []byte {
	f, err := o.z.Open(strings.TrimPrefix(name, "/"))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 60<<20))
	return b
}

func (o *officeZip) part(name string) *leafNode {
	root := &leafNode{}
	at := []*leafNode{root}
	d := xml.NewDecoder(bytes.NewReader(o.read(name)))
	for {
		tok, err := d.Token()
		if err != nil {
			return root
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &leafNode{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				if _, had := n.attr[a.Name.Local]; !had || a.Name.Space != "" { // r:id rather than id
					n.attr[a.Name.Local] = a.Value
				}
			}
			top := at[len(at)-1]
			top.kids = append(top.kids, n)
			at = append(at, n)
		case xml.EndElement:
			at = at[:max(1, len(at)-1)]
		case xml.CharData:
			at[len(at)-1].text += string(t)
		}
	}
}

// rels are what the ids in a part stand for.
func (o *officeZip) rels(part string) map[string]string {
	out := map[string]string{}
	o.part(path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")).walk(func(n *leafNode) bool {
		if n.name == "Relationship" {
			to := n.val("Target")
			if n.val("TargetMode") != "External" && !strings.HasPrefix(to, "/") {
				to = path.Join(path.Dir(part), to)
			}
			out[n.val("Id")] = to
		}
		return true
	})
	return out
}

// pic keeps a picture of the file and returns the Markdown for it.
func (o *officeZip) pic(name, alt string) string {
	id, ok := o.kept[name]
	if !ok {
		if o.pics++; o.pics > 60 || o.put == nil || !slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp"}, strings.ToLower(path.Ext(name))) {
			return ""
		}
		id = o.put(path.Base(name), o.read(name))
		o.kept[name] = id
	}
	if id == "" {
		return ""
	}
	return "![" + strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(cmp.Or(alt, "Picture")) + "](" + FilePrefix + id + ")"
}

type wordRun struct {
	text         string
	bold, italic bool
	link         string
}

// joinRuns writes pieces of a paragraph as Markdown.
func joinRuns(l []wordRun) string {
	var b strings.Builder
	for i := 0; i < len(l); i++ {
		r := l[i]
		for i+1 < len(l) && l[i+1].bold == r.bold && l[i+1].italic == r.italic && l[i+1].link == r.link {
			i++
			r.text += l[i].text
		}
		t := strings.TrimSpace(r.text)
		if t == "" || !r.bold && !r.italic && r.link == "" {
			b.WriteString(r.text)
			continue
		}
		mark := map[[2]bool]string{{true, false}: "**", {false, true}: "*", {true, true}: "***"}[[2]bool{r.bold, r.italic}]
		w := mark + t + mark
		if r.link != "" {
			w = "[" + w + "](" + r.link + ")"
		}
		i0 := strings.Index(r.text, t)
		b.WriteString(r.text[:i0] + w + r.text[i0+len(t):])
	}
	return strings.TrimSpace(b.String())
}

func on(n *leafNode) bool { return n != nil && n.val("val") != "0" && n.val("val") != "false" }

func fromDocx(data []byte, put func(string, []byte) string) (Opened, error) {
	o, err := openOffice(data, put)
	if err != nil {
		return Opened{}, err
	}
	out, err := o.docx(false)
	if err != nil {
		return out, err
	}
	change := false
	o.part("word/document.xml").walk(func(n *leafNode) bool {
		change = change || (n.name == "ins" || n.name == "del" || n.name == "moveFrom" || n.name == "moveTo") && len(n.kids) > 0
		return !change
	})
	if change {
		if was, err := o.docx(true); err == nil && was.Content != out.Content {
			out.Before = was.Content
			out.Note = strings.TrimSpace(out.Note + " The changes tracked in it are the last version of the canvas: Changes shows them, and puts back those you don't want.")
		}
	}
	out.Remarks = o.remarks()
	return out, nil
}

// docx is a Word file's text as Markdown, with the changes tracked in it
// made, or as it was before them.
func (o *officeZip) docx(before bool) (Opened, error) {
	const doc = "word/document.xml"
	rels, heads, ordered := o.rels(doc), map[string]int{}, map[string]bool{}
	o.part("word/styles.xml").walk(func(n *leafNode) bool {
		if n.name != "style" {
			return true
		}
		name := strings.ToLower(n.kid("name").val("val"))
		if name == "title" {
			heads[n.val("styleId")] = 1
		} else if k, err := strconv.Atoi(strings.TrimPrefix(name, "heading ")); err == nil && k > 0 && k < 7 {
			heads[n.val("styleId")] = k
		}
		return false
	})
	kinds := map[string]bool{}
	o.part("word/numbering.xml").walk(func(n *leafNode) bool {
		switch n.name {
		case "abstractNum":
			kinds[n.val("abstractNumId")] = n.kid("lvl").kid("numFmt").val("val") != "bullet"
			return false
		case "num":
			ordered[n.val("numId")] = kinds[n.kid("abstractNumId").val("val")]
			return false
		}
		return true
	})
	para := func(p *leafNode, inTable bool) (text string, list bool) {
		var runs []wordRun
		var pics []string
		link := ""
		var visit func(n *leafNode)
		visit = func(n *leafNode) {
			switch n.name {
			case "Fallback", "txbxContent":
				return
			case "del", "moveFrom":
				if !before {
					return
				}
			case "ins", "moveTo":
				if before {
					return
				}
			case "hyperlink":
				if link = rels[n.val("id")]; !webAddress(link) {
					link = ""
				}
				for _, k := range n.kids {
					visit(k)
				}
				link = ""
				return
			case "r":
				pr := n.kid("rPr")
				r := wordRun{bold: on(pr.kid("b")), italic: on(pr.kid("i")), link: link}
				for _, k := range n.kids {
					switch k.name {
					case "t", "delText":
						r.text += k.text
					case "tab":
						r.text += " "
					case "br", "cr":
						if k.val("type") == "" {
							r.text += "\n"
						}
					case "noBreakHyphen":
						r.text += "-"
					}
				}
				if r.text != "" {
					runs = append(runs, r)
				}
			case "blip":
				if s := o.pic(rels[n.val("embed")], ""); s != "" {
					pics = append(pics, s)
				}
			}
			for _, k := range n.kids {
				visit(k)
			}
		}
		visit(p)
		pr := p.kid("pPr")
		head := heads[pr.kid("pStyle").val("val")]
		if head > 0 {
			for i := range runs {
				runs[i].bold = false
			}
		}
		text = joinRuns(runs)
		if inTable {
			return strings.TrimSpace(strings.ReplaceAll(text, "\n", " ") + " " + strings.Join(pics, " ")), false
		}
		num := pr.kid("numPr")
		switch {
		case text == "":
		case head > 0:
			text = strings.Repeat("#", head) + " " + strings.ReplaceAll(text, "\n", " ")
		case num != nil && num.kid("numId").val("val") != "0":
			lvl, _ := strconv.Atoi(num.kid("ilvl").val("val"))
			mark := "- "
			if ordered[num.kid("numId").val("val")] {
				mark = "1. "
			}
			text, list = strings.Repeat("   ", min(lvl, 6))+mark+strings.ReplaceAll(text, "\n", " "), true
		}
		return strings.TrimRight(text+"\n\n"+strings.Join(pics, "\n\n"), "\n"), list
	}
	var b strings.Builder
	wasList := false
	add := func(s string, list bool) {
		if strings.TrimSpace(s) == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteString(map[bool]string{true: "\n", false: "\n\n"}[list && wasList])
		}
		b.WriteString(strings.TrimPrefix(s, "\n\n"))
		wasList = list
	}
	var body func(n *leafNode)
	body = func(n *leafNode) {
		for _, k := range n.kids {
			switch k.name {
			case "p":
				add(para(k, false))
			case "tbl":
				var rows [][]string
				for _, tr := range k.kids {
					if tr.name != "tr" {
						continue
					}
					var row []string
					for _, tc := range tr.kids {
						if tc.name != "tc" {
							continue
						}
						var cell []string
						tc.walk(func(p *leafNode) bool {
							if p.name == "p" {
								if t, _ := para(p, true); t != "" {
									cell = append(cell, t)
								}
								return false
							}
							return true
						})
						row = append(row, strings.Join(cell, " "))
						if span, _ := strconv.Atoi(tc.kid("tcPr").kid("gridSpan").val("val")); span > 1 {
							row = append(row, make([]string, min(span, 50)-1)...)
						}
					}
					rows = append(rows, row)
				}
				add(strings.TrimSpace(mdTable(rows)), false)
			case "sdt", "sdtContent", "body", "document":
				body(k)
			}
		}
	}
	body(o.part(doc))
	if b.Len() == 0 {
		return Opened{}, ErrFileKind
	}
	return Opened{Kind: "markdown", Content: b.String() + "\n", Note: "Fonts, colours and page layout didn't come along."}, nil
}

func webAddress(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "mailto:")
}

func fromPPTX(data []byte, put func(string, []byte) string) (Opened, error) {
	o, err := openOffice(data, put)
	if err != nil {
		return Opened{}, err
	}
	const deck = "ppt/presentation.xml"
	rels, order := o.rels(deck), []string{}
	o.part(deck).walk(func(n *leafNode) bool {
		if n.name == "sldId" {
			for k, v := range n.attr { // both id and r:id are there, under one name
				if k == "id" && rels[v] != "" {
					order = append(order, rels[v])
				}
			}
		}
		return true
	})
	if len(order) == 0 {
		for _, f := range o.z.File {
			if strings.HasPrefix(f.Name, "ppt/slides/slide") {
				order = append(order, f.Name)
			}
		}
		slices.SortStableFunc(order, func(a, b string) int { return number(a) - number(b) })
	}
	paras := func(sp *leafNode, link map[string]string, list bool) string {
		var out []string
		was := false
		for _, p := range sp.kid("txBody").kidsNamed("p") {
			var runs []wordRun
			for _, r := range p.kids {
				if r.name == "br" {
					runs = append(runs, wordRun{text: " "})
				}
				if r.name != "r" && r.name != "fld" {
					continue
				}
				pr, t := r.kid("rPr"), r.kid("t")
				if t == nil {
					continue
				}
				w := wordRun{text: t.text, bold: pr.val("b") == "1", italic: pr.val("i") == "1"}
				if to := link[pr.kid("hlinkClick").val("id")]; webAddress(to) {
					w.link = to
				}
				runs = append(runs, w)
			}
			t := joinRuns(runs)
			if t == "" {
				continue
			}
			pr, item := p.kid("pPr"), false
			if item = pr.kid("buChar") != nil || pr.kid("buAutoNum") != nil || list && pr.kid("buNone") == nil; item {
				lvl, _ := strconv.Atoi(pr.val("lvl"))
				t = strings.Repeat("  ", min(lvl, 6)) + "- " + t
			}
			if len(out) > 0 && item && was {
				out[len(out)-1] += "\n" + t
			} else {
				out = append(out, t)
			}
			was = item
		}
		return strings.Join(out, "\n\n")
	}
	var slides []string
	for _, name := range order[:min(len(order), 300)] {
		link := o.rels(name)
		title, layout, body := "", "", []string{}
		o.part(name).walk(func(n *leafNode) bool {
			switch n.name {
			case "sp":
				ph := n.kid("nvSpPr").find("ph")
				kind := ph.val("type")
				switch {
				case ph != nil && (kind == "title" || kind == "ctrTitle"):
					title = strings.Trim(strings.Join(strings.Fields(paras(n, link, false)), " "), "*")
					if kind == "ctrTitle" {
						layout = "@@ layout title\n"
					}
				case slices.Contains([]string{"sldNum", "dt", "ftr", "hdr"}, kind):
				default:
					if t := paras(n, link, ph != nil && kind != "subTitle"); t != "" {
						body = append(body, t)
					}
				}
				return false
			case "pic":
				if s := o.pic(link[n.find("blip").val("embed")], n.find("cNvPr").val("descr")); s != "" {
					body = append(body, s)
				}
				return false
			case "tbl":
				var rows [][]string
				for _, tr := range n.kidsNamed("tr") {
					var row []string
					for _, tc := range tr.kidsNamed("tc") {
						cell := strings.ReplaceAll(paras(tc, link, false), "\n\n", " ")
						if len(rows) == 0 {
							cell = strings.Trim(cell, "*")
						}
						row = append(row, cell)
					}
					rows = append(rows, row)
				}
				body = append(body, strings.TrimSpace(mdTable(rows)))
				return false
			}
			return true
		})
		s := layout
		if title != "" {
			s += "# " + title + "\n\n"
		}
		s += strings.Join(body, "\n\n")
		for _, to := range link {
			if strings.Contains(to, "notesSlide") {
				o.part(to).walk(func(n *leafNode) bool {
					if n.name == "sp" && n.kid("nvSpPr").find("ph").val("type") == "body" {
						if t := paras(n, nil, false); t != "" {
							s = strings.TrimSpace(s) + "\n\nNotes: " + dashes.ReplaceAllString(t, "—")
						}
					}
					return n.name != "sp"
				})
			}
		}
		if s = strings.TrimSpace(s); s == "" {
			s = "# "
		}
		slides = append(slides, s)
	}
	if len(slides) == 0 {
		return Opened{}, ErrFileKind
	}
	return Opened{Kind: "slides", Content: strings.Join(slides, "\n\n---\n\n") + "\n", Note: "Its own colours and where things stood didn't come along."}, nil
}

func (n *leafNode) kidsNamed(name string) (out []*leafNode) {
	if n != nil {
		for _, k := range n.kids {
			if k.name == name {
				out = append(out, k)
			}
		}
	}
	return out
}
