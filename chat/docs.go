//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/xuri/excelize/v2"
)

// Doc is a document's text. Scans are pictures of the pages that hold no
// text, for the model to look at.
type Doc struct {
	Text, Note string
	Scans      []Blob // JPEG, named "page 3.jpg" and the like
}

const (
	maxDoc   = 2_000_000 // characters
	maxScans = 12
	maxRows  = 2000
)

// ReadDoc reads a PDF, Word, Excel, PowerPoint, EPUB or Rich Text file, or
// any other text.
func ReadDoc(name string, data []byte) (Doc, error) { return readDoc(name, data, 0) }

// readDoc also knows how many letters and archives the file is inside of.
func readDoc(name string, data []byte, deep int) (d Doc, err error) {
	defer func() { // a broken file must not take the server down
		if r := recover(); r != nil {
			err = ErrFileKind
		}
	}()
	switch ext := strings.ToLower(path.Ext(name)); {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		d, err = readPDF(data)
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".ods" || ext == ".xls" && isStreams(data):
		d, err = readXLSX(asXLSX(data, false))
	case isStreams(data):
		d, err = readStreams(data, deep)
	case ext == ".odp":
		var s string
		if s, err = fromODP(data); err == nil {
			n := 0
			for i, v := range strings.Split(s, "\n\n---\n\n") {
				n = i + 1
				d.Text += fmt.Sprintf("--- Slide %d ---\n%s\n\n", n, v)
			}
			if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
				pics := officePics(z)
				d.Scans, d.Note = pics.l, pics.note("presentation")
			}
		}
	case isPart(name, data):
		d, err = partDoc(name, data)
	case isLetter(name, data):
		d, err = readEML(data, deep)
	case ext == ".ipynb":
		d, err = readNotebook(data)
	case ext == ".docx" || ext == ".pptx" || ext == ".epub" || ext == ".odt":
		d, err = readZip(ext, data)
	case isPacked(name, data):
		d, err = readPacked(name, data, deep)
	case bytes.HasPrefix(data, []byte(`{\rtf`)):
		d.Text = rtfText(string(data))
	default:
		text, ok := asText(data)
		if !ok {
			return d, ErrFileKind
		}
		d.Text = strings.TrimPrefix(string(text), "\ufeff")
	}
	if r := []rune(d.Text); len(r) > maxDoc {
		d.Text, d.Note = string(r[:maxDoc]), "The document is very long, so the end was left out."
	}
	return d, err
}

// pdfs is PDFium compiled to WebAssembly and run in-process, so a hostile
// PDF is confined to its own memory. It starts on first use.
var pdfs = sync.OnceValues(func() (pdfium.Pool, error) {
	return webassembly.Init(webassembly.Config{MinIdle: 0, MaxIdle: 1, MaxTotal: 2})
})

func readPDF(data []byte) (Doc, error) {
	pool, err := pdfs()
	if err != nil {
		return Doc{}, err
	}
	in, err := pool.GetInstance(time.Minute)
	if err != nil {
		return Doc{}, err
	}
	defer in.Close()
	doc, err := in.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return Doc{}, errors.New("chat: the PDF can't be opened; it may need a password")
	}
	defer in.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	n, err := in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return Doc{}, err
	}
	var d Doc
	var b strings.Builder
	thin := 0
	for i := range n.PageCount {
		page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: i}}
		text := ""
		if t, err := in.GetPageText(&requests.GetPageText{Page: page}); err == nil {
			text = strings.TrimSpace(strings.ReplaceAll(t.Text, "\r\n", "\n"))
		}
		if len(text) < 40 {
			thin++
			if len(d.Scans) < maxScans {
				if j := scan(in, page); j != nil {
					d.Scans = append(d.Scans, Blob{fmt.Sprintf("page %d.jpg", i+1), j})
				}
			}
		}
		fmt.Fprintf(&b, "--- Page %d ---\n%s\n\n", i+1, text)
		if b.Len() > maxDoc*2 {
			break
		}
	}
	d.Text = strings.TrimSpace(b.String())
	if thin > maxScans {
		d.Note = fmt.Sprintf("%d pages have no text; the first %d are attached as pictures.", thin, maxScans)
	}
	return d, nil
}

func scan(in pdfium.Pdfium, page requests.Page) []byte {
	r, err := in.RenderPageInDPI(&requests.RenderPageInDPI{DPI: 110, Page: page})
	if err != nil {
		return nil
	}
	defer r.Cleanup()
	var b bytes.Buffer
	if jpeg.Encode(&b, r.Result.Image, &jpeg.Options{Quality: 80}) != nil {
		return nil
	}
	return b.Bytes()
}

type pdfDoc struct {
	in  pdfium.Pdfium
	doc references.FPDF_DOCUMENT
}

func readXLSX(data []byte) (Doc, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 300 << 20})
	if err != nil {
		return Doc{}, ErrFileKind
	}
	defer f.Close()
	var d Doc
	var b strings.Builder
	for _, sheet := range f.GetSheetList() {
		rows, err := f.Rows(sheet)
		if err != nil {
			continue
		}
		var out [][]string
		total := 0
		for rows.Next() {
			total++
			if len(out) < maxRows {
				if c, err := rows.Columns(); err == nil && strings.TrimSpace(strings.Join(c, "")) != "" {
					out = append(out, c)
				}
			}
		}
		rows.Close()
		b.WriteString("## Sheet: " + sheet + "\n\n" + mdTable(out) + "\n\n")
		if total > maxRows {
			d.Note = fmt.Sprintf("%s has %d rows; the first %d are shown. The run_code tool can read them all.", sheet, total, maxRows)
		}
	}
	d.Text = strings.TrimSpace(b.String())
	if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
		pics := officePics(z)
		d.Scans, d.Note = pics.l, strings.TrimSpace(d.Note+" "+pics.note("workbook"))
	}
	return d, nil
}

func mdTable(rows [][]string) string {
	w := 0
	for _, r := range rows {
		w = max(w, len(r))
	}
	if w == 0 {
		return "(empty)"
	}
	var b strings.Builder
	for i, r := range rows {
		b.WriteByte('|')
		for j := range w {
			c := ""
			if j < len(r) {
				c = strings.NewReplacer("|", `\|`, "\n", " ").Replace(r[j])
			}
			b.WriteString(" " + c + " |")
		}
		b.WriteByte('\n')
		if i == 0 {
			b.WriteString("|" + strings.Repeat("---|", w) + "\n")
		}
	}
	return b.String()
}

// readZip pulls the text out of the XML inside Word, PowerPoint,
// OpenDocument and EPUB files.
func readZip(ext string, data []byte) (Doc, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Doc{}, ErrFileKind
	}
	want := func(n string) bool {
		switch ext {
		case ".docx":
			return n == "word/document.xml" || n == "word/footnotes.xml" || n == "word/comments.xml"
		case ".odt":
			return n == "content.xml"
		case ".pptx":
			return strings.HasPrefix(n, "ppt/slides/slide") || strings.HasPrefix(n, "ppt/notesSlides/notesSlide")
		}
		return strings.HasSuffix(n, "html") || strings.HasSuffix(n, "htm")
	}
	var parts []*zip.File
	for _, f := range z.File {
		if want(f.Name) {
			parts = append(parts, f)
		}
	}
	slices.SortStableFunc(parts, func(a, b *zip.File) int {
		if ext == ".docx" { // the text, then the notes on it
			at := func(f *zip.File) int {
				return slices.Index([]string{"word/document.xml", "word/footnotes.xml", "word/comments.xml"}, f.Name)
			}
			return at(a) - at(b)
		}
		return number(a.Name) - number(b.Name)
	})
	var b strings.Builder
	for _, f := range parts {
		r, err := f.Open()
		if err != nil {
			continue
		}
		if ext == ".pptx" {
			fmt.Fprintf(&b, "\n\n--- %s %d ---\n", map[bool]string{true: "Notes for slide", false: "Slide"}[strings.Contains(f.Name, "notes")], number(f.Name))
		}
		if f.Name == "word/comments.xml" {
			b.WriteString("\n\n--- Comments ---\n")
		}
		xmlText(&b, io.LimitReader(r, 100<<20))
		r.Close()
	}
	pics := officePics(z)
	d := Doc{Text: strings.TrimSpace(b.String()), Note: pics.note("document"), Scans: pics.l}
	if ext == ".docx" && (strings.Contains(d.Text, "[+") || strings.Contains(d.Text, "[-")) {
		d.Note = strings.TrimSpace(d.Note + " Changes that were tracked and not yet accepted are marked: [+added+] and [-taken out-].")
	}
	if d.Text == "" && len(d.Scans) == 0 {
		return Doc{}, ErrFileKind
	}
	return d, nil
}

// number is the last run of digits in a file name.
func number(s string) int {
	end := strings.LastIndexAny(s, "0123456789")
	if end < 0 {
		return 0
	}
	start := end
	for start > 0 && s[start-1] >= '0' && s[start-1] <= '9' {
		start--
	}
	n, _ := strconv.Atoi(s[start : end+1])
	return n
}

// xmlText writes the words of an XML part, a line per paragraph and a
// Markdown row per table row.
func xmlText(b *strings.Builder, r io.Reader) {
	d := xml.NewDecoder(r)
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	row, skip, prefix := false, 0, ""
	op, opened := "", false // of a tracked change
	word := func(n xml.Name) bool { return strings.Contains(n.Space, "wordprocessingml") }
	for {
		tok, err := d.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "script", "style", "head", "instrText":
				skip++
			case "ins", "moveTo", "del", "moveFrom":
				if word(t.Name) {
					op, opened = "+", false
					if t.Name.Local == "del" || t.Name.Local == "moveFrom" {
						op = "-"
					}
				}
			case "commentReference":
				b.WriteString("[comment " + attr(t, "id") + "]")
			case "comment":
				b.WriteString("\nComment " + attr(t, "id") + ", by " + cmp.Or(attr(t, "author"), "someone") + ": ")
			case "tr":
				row = true
				b.WriteString("\n|")
			case "tab":
				b.WriteByte('\t')
			case "br", "line-break":
				b.WriteByte('\n')
			case "pStyle":
				for _, a := range t.Attr {
					if n := number(a.Value); a.Name.Local == "val" && strings.HasPrefix(a.Value, "Heading") && n > 0 && n < 7 {
						prefix = strings.Repeat("#", n) + " "
					}
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				prefix = strings.Repeat("#", int(t.Name.Local[1]-'0')) + " "
			case "li":
				b.WriteString("\n- ")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "script", "style", "head", "instrText":
				skip--
			case "ins", "moveTo", "del", "moveFrom":
				if opened {
					b.WriteString(op + "]")
				}
				op, opened = "", false
			case "p", "h", "h1", "h2", "h3", "h4", "h5", "h6", "div":
				if row {
					b.WriteByte(' ')
				} else {
					b.WriteString("\n\n")
				}
				prefix = ""
			case "tc", "td", "th":
				b.WriteString(" |")
			case "tr":
				row = false
			}
		case xml.CharData:
			if s := string(t); skip == 0 && strings.TrimSpace(s) != "" {
				if op != "" && !opened {
					prefix += "[" + op
					opened = true
				}
				b.WriteString(prefix + s)
				prefix = ""
			}
		}
	}
}
