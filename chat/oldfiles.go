//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html/charset"
)

// Files from other programs: OpenDocument sheets and slides, Excel and Word
// files from before 2007, e-mails, and notebooks.

// asXLSX is an old Excel file or an OpenDocument sheet as an .xlsx, so that
// everything that reads those reads it too. Its cells have their formulas, or
// else what those gave. Other data is returned as it is.
func asXLSX(data []byte, formulas bool) []byte {
	defer func() { _ = recover() }()
	var b []byte
	switch {
	case bytes.HasPrefix(data, []byte("\xD0\xCF\x11\xE0")):
		b, _ = fromXLS(data)
	case bytes.HasPrefix(data, []byte("PK")) && bytes.Contains(data[:min(len(data), 200)], []byte("opendocument.spreadsheet")):
		b, _ = fromODS(data, formulas)
	}
	if b == nil {
		return data
	}
	return b
}

// ---- OpenDocument --------------------------------------------------------------------------------

func zipPart(data []byte, name string) (io.ReadCloser, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrFileKind
	}
	r, err := z.Open(name)
	if err != nil {
		return nil, ErrFileKind
	}
	return r, nil
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

var odfRef = regexp.MustCompile(`\[(\$?(?:'[^']*'|[^\].:$']*))\.([^\]:]*)(?::(?:\$?(?:'[^']*'|[^\].:]*))?\.([^\]]*))?\]`)

// odfFormula turns of:=SUM([.B2:.B9];1) into SUM(B2:B9,1).
func odfFormula(s string) string {
	_, s, _ = strings.Cut(s, "=")
	s = odfRef.ReplaceAllStringFunc(s, func(r string) string {
		m := odfRef.FindStringSubmatch(r)
		out := strings.TrimPrefix(m[1], "$")
		if out != "" {
			out += "!"
		}
		if out += m[2]; m[3] != "" {
			out += ":" + m[3]
		}
		return out
	})
	var b strings.Builder
	quoted := false
	for _, r := range s {
		if r == '"' {
			quoted = !quoted
		}
		if r == ';' && !quoted {
			r = ','
		}
		b.WriteRune(r)
	}
	return b.String()
}

const (
	mostOldCells = 400_000    // with something in them
	mostOldText  = 20_000_000 // bytes of it
	mostLetters  = 3          // inside each other
	mostOldRows  = 200_000
	mostOldCols  = 1000
)

func fromODS(data []byte, formulas bool) ([]byte, error) {
	r, err := zipPart(data, "content.xml")
	if err != nil {
		return nil, err
	}
	defer r.Close()
	w := newBook()
	d := xml.NewDecoder(io.LimitReader(r, 200<<20))
	row, col, repeatRow, repeatCol := 0, 0, 1, 1
	var kind, value, formula string
	var text strings.Builder
	in, paras := false, 0
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "table":
				w.sheet(attr(t, "name"))
				row = 0
			case "table-row":
				repeatRow, _ = strconv.Atoi(cmp.Or(attr(t, "number-rows-repeated"), "1"))
				col = 0
			case "table-cell", "covered-table-cell":
				repeatCol, _ = strconv.Atoi(cmp.Or(attr(t, "number-columns-repeated"), "1"))
				kind, formula = attr(t, "value-type"), attr(t, "formula")
				value = cmp.Or(attr(t, "value"), attr(t, "date-value"), attr(t, "boolean-value"), attr(t, "string-value"))
				text.Reset()
				in, paras = true, 0
			case "p":
				if in {
					if paras++; paras > 1 {
						text.WriteByte('\n')
					}
				}
			case "s":
				n, _ := strconv.Atoi(cmp.Or(attr(t, "c"), "1"))
				text.WriteString(strings.Repeat(" ", min(n, 100)))
			case "annotation":
				_ = d.Skip()
			}
		case xml.CharData:
			if in {
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "table-cell", "covered-table-cell":
				in = false
				if kind != "" || formula != "" || text.Len() > 0 {
					var v any = text.String()
					switch kind {
					case "float", "percentage", "currency":
						if n, err := strconv.ParseFloat(value, 64); err == nil {
							v = n
						}
					case "boolean":
						v = value == "true"
					case "date":
						for _, f := range []string{"2006-01-02", "2006-01-02T15:04:05"} {
							if at, err := time.Parse(f, value); err == nil {
								v = at
							}
						}
					}
					for i := range min(repeatRow, 1000) {
						for j := range min(repeatCol, mostOldCols-col) {
							f := ""
							if formula != "" && formulas {
								f = odfFormula(formula)
							}
							w.put(row+i, col+j, v, f, kind == "percentage")
						}
					}
				}
				col += repeatCol
			case "table-row":
				row += repeatRow
			}
		}
	}
	return w.done()
}

// book writes a workbook of values.
type book struct {
	f          *excelize.File
	name       string
	n          int
	cells      int
	bytes      int
	day, share int // styles
	clock      int
}

func newBook() *book {
	b := &book{f: excelize.NewFile()}
	form := func(s string) int { id, _ := b.f.NewStyle(&excelize.Style{CustomNumFmt: &s}); return id }
	b.day, b.clock, b.share = form("yyyy-mm-dd"), form("yyyy-mm-dd hh:mm"), form("0.##%")
	return b
}

func (b *book) sheet(name string) {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) {
			return '-'
		}
		return r
	}, name)
	if name = clipTo(name, 31); name == "" {
		name = fmt.Sprintf("Sheet%d", b.n+1)
	}
	if b.n++; b.n == 1 {
		_ = b.f.SetSheetName("Sheet1", name)
	} else {
		_, _ = b.f.NewSheet(name)
	}
	b.name = name
}

func clipTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (b *book) put(row, col int, v any, formula string, share bool) {
	if row >= mostOldRows || col >= mostOldCols || b.name == "" || b.cells >= mostOldCells || b.bytes > mostOldText {
		return
	}
	b.cells++
	b.bytes += len(formula)
	if s, ok := v.(string); ok {
		b.bytes += len(s)
	}
	at, err := excelize.CoordinatesToCellName(col+1, row+1)
	if err != nil {
		return
	}
	_ = b.f.SetCellValue(b.name, at, v)
	if t, ok := v.(time.Time); ok {
		st := b.day
		if t.Hour() != 0 || t.Minute() != 0 {
			st = b.clock
		}
		_ = b.f.SetCellStyle(b.name, at, at, st)
	} else if share {
		_ = b.f.SetCellStyle(b.name, at, at, b.share)
	}
	if formula != "" {
		_ = b.f.SetCellFormula(b.name, at, formula)
	}
}

func (b *book) done() ([]byte, error) {
	defer b.f.Close()
	if b.n == 0 {
		return nil, ErrFileKind
	}
	out, err := b.f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// fromODP is the slides of an OpenDocument presentation, as a deck's text.
func fromODP(data []byte) (string, error) {
	r, err := zipPart(data, "content.xml")
	if err != nil {
		return "", err
	}
	defer r.Close()
	d := xml.NewDecoder(io.LimitReader(r, 200<<20))
	var slides []string
	var head, line strings.Builder
	var body, notes []string
	depth, inNotes, title, inText := 0, false, false, false
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "page":
				head.Reset()
				body, notes = nil, nil
			case "notes":
				inNotes = true
			case "frame":
				title = !inNotes && strings.Contains(attr(t, "class"), "title") && !strings.Contains(attr(t, "class"), "subtitle") && head.Len() == 0
			case "list":
				depth++
			case "p", "h":
				line.Reset()
				inText = true
			case "tab", "line-break":
				line.WriteByte(' ')
			case "s":
				line.WriteByte(' ')
			}
		case xml.CharData:
			if inText {
				line.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				inText = false
				s := strings.TrimSpace(line.String())
				switch {
				case s == "":
				case inNotes:
					notes = append(notes, s)
				case title:
					if head.Len() > 0 {
						head.WriteByte(' ')
					}
					head.WriteString(s)
				case depth > 0:
					body = append(body, strings.Repeat("  ", depth-1)+"- "+s)
				default:
					body = append(body, "", s, "")
				}
			case "list":
				depth--
			case "frame":
				title = false
			case "notes":
				inNotes = false
			case "page":
				s := ""
				if head.Len() > 0 {
					s = "# " + head.String() + "\n\n"
				}
				s += strings.TrimSpace(regexp.MustCompile(`\n{3,}`).ReplaceAllString(strings.Join(body, "\n"), "\n\n"))
				if len(notes) > 0 {
					s += "\n\nNotes: " + strings.Join(notes, "\n")
				}
				slides = append(slides, strings.TrimSpace(s))
			}
		}
	}
	if len(slides) == 0 {
		return "", ErrFileKind
	}
	return strings.Join(slides, "\n\n---\n\n"), nil
}

// ---- Files made of streams: Excel, Word and Outlook ------------------------------------------------

// streams reads the parts of such a file, by their path.
func streams(data []byte) (map[string][]byte, []string, error) {
	r, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return nil, nil, ErrFileKind
	}
	out, names := map[string][]byte{}, []string{}
	for e, err := r.Next(); err == nil; e, err = r.Next() {
		if e.FileInfo().IsDir() || e.Size > 200<<20 {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(e, 200<<20))
		if err != nil {
			continue
		}
		name := strings.Join(append(slices.Clone(e.Path), e.Name), "/")
		if _, had := out[name]; !had {
			names = append(names, name)
		}
		out[name] = b
	}
	return out, names, nil
}

var (
	le     = binary.LittleEndian
	xlsDay = regexp.MustCompile(`(?i)[ymdhs]`)
)

func utf16le(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = le.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// latin is text of one byte a letter, as Windows writes it.
func latin(b []byte) string {
	r, err := charset.NewReaderLabel("windows-1252", bytes.NewReader(b))
	if err != nil {
		return string(b)
	}
	s, _ := io.ReadAll(r)
	return string(s)
}

// fromXLS reads the values of an Excel 97 to 2003 file (BIFF8). Formulas
// come as what they gave.
func fromXLS(data []byte) ([]byte, error) {
	parts, _, err := streams(data)
	if err != nil {
		return nil, err
	}
	src := parts["Workbook"]
	if src == nil {
		return nil, ErrFileKind
	}
	type record struct {
		id, at int
		data   []byte
		joins  []int // where in data a CONTINUE begins
	}
	var recs []record
	for i := 0; i+4 <= len(src); {
		id, n := int(le.Uint16(src[i:])), int(le.Uint16(src[i+2:]))
		if i+4+n > len(src) {
			break
		}
		b := src[i+4 : i+4+n]
		if l := len(recs); id == 0x3C && l > 0 {
			recs[l-1].joins = append(recs[l-1].joins, len(recs[l-1].data))
			recs[l-1].data = append(slices.Clip(recs[l-1].data), b...)
		} else {
			recs = append(recs, record{id: id, at: i, data: b})
		}
		i += 4 + n
	}
	var words []string
	names, formats, styles := map[int]string{}, map[int]string{}, []int{}
	since1904 := false
	for _, r := range recs {
		switch r.id {
		case 0x2F: // it has a password
			return nil, ErrFileKind
		case 0x22:
			since1904 = len(r.data) >= 2 && le.Uint16(r.data) == 1
		case 0x85: // a sheet, and where it begins
			if len(r.data) > 8 && r.data[5] == 0 {
				names[int(le.Uint32(r.data))] = xlsText(r.data[6:], 1)
			}
		case 0x41E:
			if len(r.data) > 5 {
				formats[int(le.Uint16(r.data))] = xlsText(r.data[2:], 2)
			}
		case 0xE0:
			if len(r.data) >= 4 {
				styles = append(styles, int(le.Uint16(r.data[2:])))
			}
		case 0xFC:
			words = sharedWords(r.data, r.joins)
		}
	}
	isDay := func(style int) bool {
		if style >= len(styles) {
			return false
		}
		f := styles[style]
		if s, ok := formats[f]; ok {
			s = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`).ReplaceAllString(s, "")
			return xlsDay.MatchString(s) && !strings.ContainsAny(s, "#")
		}
		return f >= 14 && f <= 22 || f >= 45 && f <= 47
	}
	w := newBook()
	open, waiting := false, [2]int{-1, -1}
	number := func(row, col, style int, v float64) {
		if isDay(style) && v >= 1 && v < 3_000_000 {
			if t, err := excelize.ExcelDateToTime(v, since1904); err == nil {
				w.put(row, col, t.Round(time.Second), "", false)
				return
			}
		}
		w.put(row, col, v, "", false)
	}
	for _, r := range recs {
		d := r.data
		if r.id == 0x809 {
			name, ok := names[r.at]
			if open = ok; ok {
				w.sheet(name)
			}
			continue
		}
		if !open || len(d) < 6 && r.id != 0x207 {
			continue
		}
		if r.id == 0x207 { // the text that the formula before it gave
			if waiting[0] >= 0 && len(d) > 3 {
				w.put(waiting[0], waiting[1], xlsText(d, 2), "", false)
			}
			waiting[0] = -1
			continue
		}
		row, col := int(le.Uint16(d)), int(le.Uint16(d[2:]))
		style := int(le.Uint16(d[4:]))
		switch {
		case r.id == 0xFD && len(d) >= 10:
			if i := int(le.Uint32(d[6:])); i < len(words) {
				w.put(row, col, words[i], "", false)
			}
		case r.id == 0x204 && len(d) > 8:
			w.put(row, col, xlsText(d[6:], 2), "", false)
		case r.id == 0x203 && len(d) >= 14:
			number(row, col, style, math.Float64frombits(le.Uint64(d[6:])))
		case r.id == 0x27E && len(d) >= 10:
			number(row, col, style, rk(le.Uint32(d[6:])))
		case r.id == 0xBD: // several in a row
			for i := 4; i+6 <= len(d)-2; i, col = i+6, col+1 {
				number(row, col, int(le.Uint16(d[i:])), rk(le.Uint32(d[i+2:])))
			}
		case r.id == 0x205 && len(d) >= 8 && d[7] == 0:
			w.put(row, col, d[6] == 1, "", false)
		case r.id == 0x06 && len(d) >= 14:
			if d[12] == 0xFF && d[13] == 0xFF {
				switch d[6] {
				case 0:
					waiting = [2]int{row, col}
				case 1:
					w.put(row, col, d[8] == 1, "", false)
				}
			} else {
				number(row, col, style, math.Float64frombits(le.Uint64(d[6:])))
			}
		}
	}
	return w.done()
}

// rk is a number in four bytes.
func rk(v uint32) float64 {
	f := 0.0
	if v&2 != 0 {
		f = float64(int32(v) >> 2)
	} else {
		f = math.Float64frombits(uint64(v&^3) << 32)
	}
	if v&1 != 0 {
		f /= 100
	}
	return f
}

// xlsText is a text whose length takes that many bytes.
func xlsText(b []byte, size int) string {
	n := int(b[0])
	if size == 2 {
		n = int(le.Uint16(b))
	}
	b = b[size:]
	flags := b[0]
	b = b[1:]
	if flags&8 != 0 {
		b = b[2:]
	}
	if flags&4 != 0 {
		b = b[4:]
	}
	if flags&1 != 0 {
		return utf16le(b[:min(2*n, len(b)&^1)])
	}
	return wide(b[:min(n, len(b))])
}

// wide is text whose letters are the first 256 of Unicode.
func wide(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// sharedWords are the texts that cells refer to. One may go on in the next
// record, which says anew whether its letters take one byte or two.
func sharedWords(b []byte, joins []int) (out []string) {
	if len(b) < 8 {
		return
	}
	defer func() { _ = recover() }() // cut short: what was read is good
	n, p := int(le.Uint32(b[4:])), 8
	next := func(p int) int { // the next join after p
		for _, j := range joins {
			if j > p {
				return j
			}
		}
		return len(b)
	}
	for range n {
		left := int(le.Uint16(b[p:]))
		flags := b[p+2]
		p += 3
		runs, more := 0, 0
		if flags&8 != 0 {
			runs = int(le.Uint16(b[p:]))
			p += 2
		}
		if flags&4 != 0 {
			more = int(le.Uint32(b[p:]))
			p += 4
		}
		var s strings.Builder
		for left > 0 {
			if slices.Contains(joins, p) {
				flags = b[p]
				p++
			}
			end, size := next(p), 1
			if flags&1 != 0 {
				size = 2
			}
			take := min(left, (end-p)/size)
			if take == 0 {
				return
			}
			if size == 2 {
				s.WriteString(utf16le(b[p : p+2*take]))
			} else {
				s.WriteString(wide(b[p : p+take]))
			}
			p += take * size
			left -= take
		}
		p += 4*runs + more
		out = append(out, s.String())
	}
	return
}

// docWords is the text of a Word 97 to 2003 file.
func docWords(parts map[string][]byte) (string, error) {
	doc := parts["WordDocument"]
	if len(doc) < 0x1AA || le.Uint16(doc) != 0xA5EC {
		return "", ErrFileKind
	}
	if doc[0x0B]&1 != 0 {
		return "", errors.New("chat: the document has a password")
	}
	tab := parts["0Table"]
	if doc[0x0B]&2 != 0 {
		tab = parts["1Table"]
	}
	most := int(le.Uint32(doc[0x4C:])) // letters of the text itself, without notes and headers
	at, size := int(le.Uint32(doc[0x1A2:])), int(le.Uint32(doc[0x1A6:]))
	if at < 0 || size < 5 || at+size > len(tab) {
		return "", ErrFileKind
	}
	clx := tab[at : at+size]
	for len(clx) > 3 && clx[0] == 1 {
		clx = clx[3+int(le.Uint16(clx[1:])):]
	}
	if len(clx) < 5 || clx[0] != 2 {
		return "", ErrFileKind
	}
	clx = clx[5:]
	n := (len(clx) - 4) / 12
	var b strings.Builder
	for i := range n {
		if b.Len() > mostOldText {
			break
		}
		from, to := int(le.Uint32(clx[4*i:])), int(le.Uint32(clx[4*i+4:]))
		if to = min(to, most); to <= from {
			continue
		}
		where := le.Uint32(clx[4*(n+1)+8*i+2:])
		start, size := int(where), 2
		if where&0x40000000 != 0 {
			start, size = int(where&^0x40000000)/2, 1
		}
		end := start + (to-from)*size
		if start < 0 || end > len(doc) {
			break
		}
		if size == 2 {
			b.WriteString(utf16le(doc[start:end]))
		} else {
			b.WriteString(latin(doc[start:end]))
		}
	}
	// Marks: 13 ends a paragraph, 7 a cell, 19 to 20 is a field's code.
	var out strings.Builder
	code := 0
	for _, r := range b.String() {
		switch {
		case r == 0x13:
			code++
		case r == 0x14 || r == 0x15:
			if r == 0x14 || code > 0 {
				code = max(code-1, 0)
			}
		case code > 0:
		case r == '\r' || r == 0x0C:
			out.WriteString("\n\n")
		case r == 0x07:
			out.WriteString(" | ")
		case r == 0x0B:
			out.WriteByte('\n')
		case r == 0x1E:
			out.WriteByte('-')
		case r >= 32 || r == '\t':
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String()), nil
}

// ---- E-mail ----------------------------------------------------------------------------------------

// letter is an e-mail.
type letter struct {
	head  []string
	text  string
	files []Blob
}

// readLetter is an e-mail as a document, with what is attached to it.
func readLetter(l letter, deep int) Doc {
	var b strings.Builder
	b.WriteString(strings.Join(l.head, "\n") + "\n\n" + strings.TrimSpace(l.text) + "\n")
	var pics album
	for i, f := range l.files {
		if i >= 40 {
			fmt.Fprintf(&b, "\n(%d more attachments were left out.)\n", len(l.files)-i)
			break
		}
		if pics.add(f.Name, f.Data) {
			fmt.Fprintf(&b, "\n--- Attached: %s (a picture) ---\n", f.Name)
			continue
		}
		d, err := readDoc(f.Name, f.Data, deep+1)
		if err != nil {
			fmt.Fprintf(&b, "\n--- Attached: %s (it can't be read) ---\n", f.Name)
			continue
		}
		if b.Len() > 2*maxDoc {
			fmt.Fprintf(&b, "\n(%d more attachments were left out.)\n", len(l.files)-i)
			break
		}
		fmt.Fprintf(&b, "\n--- Attached: %s ---\n%s\n", f.Name, strings.TrimSpace(d.Text))
		for _, s := range d.Scans {
			pics.put(f.Name+", "+s.Name, s.Data)
		}
	}
	return Doc{Text: strings.TrimSpace(b.String()), Scans: pics.l, Note: pics.note("e-mail")}
}

func isLetter(name string, data []byte) bool {
	return strings.EqualFold(path.Ext(name), ".eml") && bytes.ContainsRune(data, ':')
}

func readEML(data []byte, deep int) (Doc, error) {
	if deep > mostLetters {
		return Doc{}, ErrFileKind
	}
	m, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return Doc{}, ErrFileKind
	}
	words := &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}
	var l letter
	for _, k := range []string{"From", "To", "Cc", "Date", "Subject"} {
		if v := m.Header.Get(k); v != "" {
			if s, err := words.DecodeHeader(v); err == nil {
				v = s
			}
			l.head = append(l.head, k+": "+v)
		}
	}
	var plain, page string
	var part func(kind, code, name string, r io.Reader, depth int)
	part = func(kind, code, name string, r io.Reader, depth int) {
		typ, args, err := mime.ParseMediaType(cmp.Or(kind, "text/plain"))
		if err != nil {
			typ = "text/plain"
		}
		if strings.HasPrefix(typ, "multipart/") && depth < 10 {
			mr := multipart.NewReader(r, args["boundary"])
			for {
				p, err := mr.NextRawPart()
				if err != nil {
					return
				}
				how, more, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
				n := more["filename"]
				if _, a, err := mime.ParseMediaType(p.Header.Get("Content-Type")); n == "" && err == nil {
					n = a["name"]
				}
				if s, err := words.DecodeHeader(n); err == nil {
					n = s
				}
				if n == "" && how == "attachment" {
					n = "attachment"
				}
				part(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), n, p, depth+1)
			}
		}
		switch strings.ToLower(strings.TrimSpace(code)) {
		case "base64":
			r = base64.NewDecoder(base64.StdEncoding, noBreaks{r})
		case "quoted-printable":
			r = quotedprintable.NewReader(r)
		}
		b, _ := io.ReadAll(io.LimitReader(r, 60<<20))
		if typ == "message/rfc822" {
			name = strings.TrimSuffix(cmp.Or(name, "message"), ".eml") + ".eml"
		}
		if name != "" {
			l.files = append(l.files, Blob{name, b})
			return
		}
		if !strings.HasPrefix(typ, "text/") {
			return
		}
		if set := args["charset"]; set != "" {
			if cr, err := charset.NewReaderLabel(set, bytes.NewReader(b)); err == nil {
				b, _ = io.ReadAll(cr)
			}
		} else if t, ok := asText(b); ok {
			b = t
		}
		if typ == "text/html" {
			page += htmlWords(b)
		} else {
			plain += string(b)
		}
	}
	part(m.Header.Get("Content-Type"), m.Header.Get("Content-Transfer-Encoding"), "", m.Body, 0)
	l.text = strings.ReplaceAll(plain, "\r\n", "\n")
	if strings.TrimSpace(plain) == "" {
		l.text = page
	}
	if len(l.head) == 0 {
		return Doc{}, ErrFileKind
	}
	return readLetter(l, deep), nil
}

func htmlWords(b []byte) string {
	var s strings.Builder
	xmlText(&s, bytes.NewReader(b))
	return regexp.MustCompile(`\n{3,}`).ReplaceAllString(strings.TrimSpace(s.String()), "\n\n")
}

// noBreaks leaves out the line ends that base64 in an e-mail has.
type noBreaks struct{ r io.Reader }

func (n noBreaks) Read(p []byte) (int, error) {
	for {
		k, err := n.r.Read(p)
		j := 0
		for _, c := range p[:k] {
			if c > ' ' {
				p[j] = c
				j++
			}
		}
		if j > 0 || err != nil {
			return j, err
		}
	}
}

// outlook is a message that Outlook saved.
func outlook(parts map[string][]byte, names []string) letter {
	get := func(dir, id string) string {
		if b, ok := parts[dir+"__substg1.0_"+id+"001F"]; ok {
			return strings.TrimRight(utf16le(b), "\x00")
		}
		return strings.TrimRight(latin(parts[dir+"__substg1.0_"+id+"001E"]), "\x00")
	}
	var l letter
	from := get("", "0C1A")
	if a := cmp.Or(get("", "5D01"), get("", "0C1F")); strings.Contains(a, "@") {
		from = strings.TrimSpace(from + " <" + a + ">")
	}
	for _, v := range [][2]string{{"From", from}, {"To", get("", "0E04")}, {"Cc", get("", "0E03")}, {"Subject", get("", "0037")}} {
		if v[1] != "" {
			l.head = append(l.head, v[0]+": "+v[1])
		}
	}
	for _, s := range strings.Split(get("", "007D"), "\n") { // as it was sent
		if v, ok := strings.CutPrefix(s, "Date:"); ok {
			l.head = append(l.head, "Date: "+strings.TrimSpace(v))
			break
		}
	}
	if l.text = strings.ReplaceAll(get("", "1000"), "\r\n", "\n"); strings.TrimSpace(l.text) == "" {
		l.text = htmlWords(parts["__substg1.0_10130102"])
	}
	for _, n := range names {
		dir, ok := strings.CutSuffix(n, "__substg1.0_37010102")
		if ok && strings.Count(dir, "/") == 1 {
			l.files = append(l.files, Blob{cmp.Or(get(dir, "3707"), get(dir, "3704"), "attachment"), parts[n]})
		}
	}
	return l
}

// readStreams reads an old Word file or an Outlook message.
func readStreams(data []byte, deep int) (Doc, error) {
	if deep > mostLetters {
		return Doc{}, ErrFileKind
	}
	parts, names, err := streams(data)
	if err != nil {
		return Doc{}, err
	}
	if parts["WordDocument"] != nil {
		s, err := docWords(parts)
		return Doc{Text: s}, err
	}
	if l := outlook(parts, names); len(l.head) > 0 {
		return readLetter(l, deep), nil
	}
	return Doc{}, ErrFileKind
}

// ---- Notebooks ---------------------------------------------------------------------------------------

// lines is a text that a notebook may write as a list of lines.
type lines string

func (l *lines) UnmarshalJSON(b []byte) error {
	var many []string
	if json.Unmarshal(b, &many) == nil {
		*l = lines(strings.Join(many, ""))
		return nil
	}
	var s string
	_ = json.Unmarshal(b, &s)
	*l = lines(s)
	return nil
}

var paint = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// readNotebook is a Jupyter notebook as Markdown, with its pictures.
func readNotebook(data []byte) (Doc, error) {
	var nb struct {
		Cells []struct {
			Kind    string `json:"cell_type"`
			Source  lines  `json:"source"`
			Outputs []struct {
				Text      lines                      `json:"text"`
				Data      map[string]json.RawMessage `json:"data"`
				Name      string                     `json:"ename"`
				Value     string                     `json:"evalue"`
				Traceback []string                   `json:"traceback"`
			} `json:"outputs"`
		} `json:"cells"`
		Meta struct {
			Lang struct {
				Name string `json:"name"`
			} `json:"language_info"`
			Kernel struct {
				Lang string `json:"language"`
			} `json:"kernelspec"`
		} `json:"metadata"`
	}
	if json.Unmarshal(data, &nb) != nil || nb.Cells == nil {
		return Doc{}, ErrFileKind
	}
	lang := cmp.Or(nb.Meta.Lang.Name, nb.Meta.Kernel.Lang, "python")
	var b strings.Builder
	var pics album
	fence := func(lang, s string) {
		if s = strings.Trim(s, "\n"); s != "" {
			mark := "```"
			for strings.Contains(s, mark) {
				mark += "`"
			}
			b.WriteString(mark + lang + "\n" + s + "\n" + mark + "\n\n")
		}
	}
	for i, c := range nb.Cells {
		if c.Kind != "code" {
			b.WriteString(strings.TrimSpace(string(c.Source)) + "\n\n")
			continue
		}
		fence(lang, string(c.Source))
		for _, o := range c.Outputs {
			said := string(o.Text)
			var v lines
			for _, kind := range []string{"image/png", "image/jpeg"} {
				if raw := o.Data[kind]; raw != nil && json.Unmarshal(raw, &v) == nil {
					if pic, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(v)), "")); err == nil && pics.add(fmt.Sprintf("picture of cell %d.jpg", i+1), pic) {
						fmt.Fprintf(&b, "(A picture that cell %d drew.)\n\n", i+1)
					}
					said = ""
					break
				}
			}
			if raw := o.Data["text/plain"]; raw != nil && o.Data["image/png"] == nil && o.Data["image/jpeg"] == nil && json.Unmarshal(raw, &v) == nil {
				said += string(v)
			}
			if o.Name != "" {
				said += o.Name + ": " + o.Value
			}
			fence("text", clip(paint.ReplaceAllString(said, ""), 20_000))
		}
	}
	return Doc{Text: strings.TrimSpace(b.String()), Scans: pics.l, Note: pics.note("notebook")}, nil
}

func isStreams(data []byte) bool { return bytes.HasPrefix(data, []byte("\xD0\xCF\x11\xE0")) }
