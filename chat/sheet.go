//go:build !js || !wasm

package chat

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// Sheet is one tab of a spreadsheet. A cell that starts with = is a formula.
type Sheet struct {
	Name  string     `json:"name"`
	Rows  [][]string `json:"rows"`
	Dress []string   `json:"-"` // how it looks (see SheetLook)
}

func itoa(n int) string { return strconv.Itoa(n) }

var sheetName = regexp.MustCompile(`^=== ?(.+?) ?===$`)

// Sheets reads a spreadsheet kept as text: CSV, with a line "=== Name ==="
// before each sheet when there are more than one.
func Sheets(src string) []Sheet {
	var out []Sheet
	name, part := "Sheet1", []string{}
	var look []string
	end := func() {
		for len(part) > 0 && (strings.HasPrefix(part[0], lookMark) || strings.TrimSpace(part[0]) == "" && len(part) > 1 && strings.HasPrefix(part[1], lookMark)) {
			if l := strings.TrimSpace(strings.TrimPrefix(part[0], strings.TrimSpace(lookMark))); l != "" {
				look = append(look, l)
			}
			part = part[1:]
		}
		if len(out) == 0 && len(look) == 0 && strings.TrimSpace(strings.Join(part, "")) == "" {
			return
		}
		// The reader skips empty lines, which would move the rows that
		// formulas name.
		for i, open := 0, false; i < len(part); i++ {
			if part[i] == "" && !open {
				part[i] = `""`
			}
			open = open != (strings.Count(part[i], `"`)%2 == 1)
		}
		for len(part) > 0 && part[len(part)-1] == `""` {
			part = part[:len(part)-1]
		}
		r := csv.NewReader(strings.NewReader(strings.Join(part, "\n")))
		r.FieldsPerRecord, r.LazyQuotes = -1, true
		rows, _ := r.ReadAll()
		out = append(out, Sheet{name, rows, look})
		look = nil
	}
	for _, l := range strings.Split(strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n"), "\n") {
		if m := sheetName.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			end()
			name, part = safeSheet(m[1]), nil
			if len(out) == 0 {
				out = []Sheet{}
			}
			continue
		}
		part = append(part, l)
	}
	end()
	if len(out) == 0 {
		out = []Sheet{{Name: name}}
	}
	return out
}

func safeSheet(s string) string {
	s = strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) {
			return '-'
		}
		return r
	}, s), "' ")
	if r := []rune(s); len(r) > 31 {
		s = string(r[:31])
	}
	if s == "" {
		return "Sheet"
	}
	return s
}

// SheetText is the reverse of Sheets.
func SheetText(l []Sheet) string { return sheetText(l, true) }

// PlainSheet is a spreadsheet's text without the lines about its looks.
func PlainSheet(src string) string { return sheetText(Sheets(src), false) }

func sheetText(l []Sheet, looks bool) string {
	var b bytes.Buffer
	for i, s := range l {
		if len(l) > 1 || s.Name != "Sheet1" {
			if i > 0 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "=== %s ===\n", s.Name)
		}
		for _, l := range s.Dress {
			if looks {
				b.WriteString(lookMark + l + "\n")
			}
		}
		w := csv.NewWriter(&b)
		for _, r := range s.Rows {
			if len(r) == 0 || len(r) == 1 && r[0] == "" {
				w.Flush()
				b.WriteByte('\n')
				continue
			}
			r, quote := plainRow(r)
			if quote { // the writer doesn't see why
				w.Flush()
				b.WriteString(`"` + r[0] + `"`)
				if len(r) > 1 {
					b.WriteByte(',')
				}
				if r = r[1:]; len(r) == 0 {
					b.WriteByte('\n')
					continue
				}
			}
			_ = w.Write(r)
		}
		w.Flush()
	}
	return b.String()
}

// plainRow keeps words in cells from being read as the name of a sheet or as
// a line about its looks. quote says that the first cell needs quotes.
func plainRow(r []string) (row []string, quote bool) {
	for i, v := range r {
		if !strings.Contains(v, "\n") || !strings.Contains(v, "===") {
			continue
		}
		l := strings.Split(v, "\n")
		for k := range l {
			if sheetName.MatchString(strings.TrimSpace(l[k])) {
				l[k] = "\u200b" + l[k]
			}
		}
		if n := strings.Join(l, "\n"); n != v {
			r = slices.Clone(r)
			r[i] = n
		}
	}
	first := strings.TrimSpace(r[0])
	return r, (strings.HasPrefix(first, "===") || strings.HasPrefix(first, strings.TrimSpace(lookMark))) && !strings.ContainsAny(r[0], "\",\r\n")
}

var money = regexp.MustCompile(`^(-?)([$€£])\s?(\d[\d,]*(?:\.\d+)?)$`)

// workbook makes an Excel file: numbers as numbers, money and percentages in
// their formats, formulas as formulas, and a bold first row.
func workbook(l []Sheet) (*excelize.File, error) {
	f := excelize.NewFile()
	styles := map[string]int{}
	style := func(key string, s *excelize.Style) int {
		if id, ok := styles[key]; ok {
			return id
		}
		id, _ := f.NewStyle(s)
		styles[key] = id
		return id
	}
	used := []string{}
	written := l
	l, dayFirst := isoDays(l)
	for i, s := range l {
		name := safeSheet(s.Name)
		for n := 2; slices.ContainsFunc(used, func(u string) bool { return strings.EqualFold(u, name) }); n++ {
			name = safeSheet(clipBytes(s.Name, 26) + " " + itoa(n))
		}
		used = append(used, name)
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, err
		}
		wide := map[int]int{}
		head := len(s.Rows) > 1 && !slices.ContainsFunc(s.Rows[0], func(c string) bool {
			_, err := strconv.ParseFloat(c, 64)
			return err == nil || strings.HasPrefix(c, "=")
		})
		for r, row := range s.Rows {
			for c, v := range row {
				if v == "" {
					continue
				}
				at, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					return nil, err
				}
				wide[c] = max(wide[c], min(len([]rune(v)), 60))
				t := strings.TrimSpace(v)
				plain := strings.ReplaceAll(t, ",", "")
				switch {
				case strings.HasPrefix(t, "=") && len(t) > 1:
					wide[c] = max(12, min(wide[c], 14))
					err = f.SetCellFormula(name, at, dayCriteria(dayCompares(t[1:])))
				case isoDay.MatchString(t) && typed(t).day:
					n := typed(t).n
					format := dayFormat(n)
					if was := written[i].Rows[r][c]; was != v {
						format = strokeFormat(was, dayFirst(i, c))
					}
					if err = f.SetCellFloat(name, at, n, -1, 64); err == nil {
						err = f.SetCellStyle(name, at, at, style(format, &excelize.Style{CustomNumFmt: &format}))
					}
				case money.MatchString(t):
					m := money.FindStringSubmatch(t)
					n, _ := strconv.ParseFloat(m[1]+strings.ReplaceAll(m[3], ",", ""), 64)
					format := `"` + m[2] + `"#,##0.00`
					if !strings.Contains(m[3], ".") {
						format = `"` + m[2] + `"#,##0`
					}
					if err = f.SetCellFloat(name, at, n, -1, 64); err == nil {
						err = f.SetCellStyle(name, at, at, style(format, &excelize.Style{CustomNumFmt: &format}))
					}
				case strings.HasSuffix(t, "%") && isNumber(strings.TrimSuffix(plain, "%")):
					n, _ := strconv.ParseFloat(strings.TrimSuffix(plain, "%"), 64)
					format := "0.##%"
					if err = f.SetCellFloat(name, at, n/100, -1, 64); err == nil {
						err = f.SetCellStyle(name, at, at, style(format, &excelize.Style{CustomNumFmt: &format}))
					}
				case isNumber(plain) && (len(plain) < 2 || plain[0] != '0' || plain[1] == '.') && len(plain) < 16:
					n, _ := strconv.ParseFloat(plain, 64)
					err = f.SetCellFloat(name, at, n, -1, 64)
				default:
					err = f.SetCellStr(name, at, v)
				}
				if err != nil {
					return nil, err
				}
				if head && r == 0 {
					_ = f.SetCellStyle(name, at, at, style("head", &excelize.Style{Font: &excelize.Font{Bold: true}, Border: []excelize.Border{{Type: "bottom", Color: "888888", Style: 1}}}))
				}
			}
		}
		for c, n := range wide {
			col, _ := excelize.ColumnNumberToName(c + 1)
			_ = f.SetColWidth(name, col, col, float64(max(n, 8))+2)
		}
		if head {
			_ = f.SetPanes(name, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
		}
	}
	return f, nil
}

func clipBytes(s string, n int) string { return s[:min(len(s), n)] }

func isNumber(s string) bool {
	if s == "" || strings.ContainsAny(s, "xXnNiI_") {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// XLSX is a spreadsheet as an Excel file.
func XLSX(l []Sheet) ([]byte, error) {
	f, err := workbook(l)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := forExcel(f, l); err != nil {
		return nil, err
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return dressed(b.Bytes(), l)
}

// Values works the formulas out: what each cell shows.
func Values(l []Sheet) []Sheet {
	out := make([]Sheet, len(l))
	f, err := workbook(l)
	k := newCalc(l, f)
	if err == nil {
		k.run()
		k.until = time.Now().Add(longestCalc)
	}
	for i, s := range l {
		out[i] = Sheet{Name: s.Name, Rows: make([][]string, len(s.Rows))}
		for r, row := range s.Rows {
			out[i].Rows[r] = slices.Clone(row)
			for c, v := range row {
				if err != nil || !strings.HasPrefix(strings.TrimSpace(v), "=") {
					continue
				}
				if v, ok := k.got[[3]int{i, r, c}]; ok {
					out[i].Rows[r][c] = v.short()
					continue
				}
				at, _ := excelize.CoordinatesToCellName(c+1, r+1)
				got, err := k.ask(f.GetSheetName(i), at)
				if err != nil {
					if got == "" {
						got = "#ERROR"
					}
				} else if n, err := strconv.ParseFloat(got, 64); err == nil && n > 366 && n < 2_958_466 && k.isDay(i, r, c) {
					got = dayText(n)
				} else if err == nil && strings.Contains(got, ".") {
					got = rounded(n)
				}
				out[i].Rows[r][c] = got
			}
		}
	}
	for at, v := range k.got { // what goes on into empty cells
		if at[0] < len(out) && l[at[0]].at(at[1], at[2]) == "" {
			out[at[0]].put(at[1], at[2], v.short())
		}
	}
	if f != nil && !k.dead {
		_ = f.Close()
	}
	return out
}

func rounded(n float64) string {
	if math.Abs(n) > 1e12 {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return strconv.FormatFloat(float64(int64(n*1e6+sign(n)*0.5))/1e6, 'f', -1, 64)
}

func sign(n float64) float64 {
	if n < 0 {
		return -1
	}
	return 1
}

// SetCell changes one cell and returns the spreadsheet's new text. row and
// col count from 0.
func SetCell(src string, sheet, row, col int, v string) (string, error) {
	l := Sheets(src)
	if sheet < 0 || sheet >= len(l) || row < 0 || col < 0 || row >= 5000 || col >= 200 || len(v) > 32_000 {
		return "", errors.New("chat: there is no such cell")
	}
	rows := l[sheet].Rows
	for len(rows) <= row {
		rows = append(rows, []string{""})
	}
	for len(rows[row]) <= col {
		rows[row] = append(rows[row], "")
	}
	rows[row][col] = v
	l[sheet].Rows = rows
	return SheetText(l), nil
}

// sheetsOf reads what a program hands to writeXLSX: rows, or a set of sheets
// by name. Rows are arrays, or objects whose keys become the first row.
func sheetsOf(raw string) ([]Sheet, error) {
	row := func(v any) []string {
		cells := []string{}
		if l, ok := v.([]any); ok {
			for _, c := range l {
				cells = append(cells, cellText(c))
			}
		}
		return cells
	}
	table := func(raw json.RawMessage) ([][]string, error) {
		var objs []orderedRow
		if json.Unmarshal(raw, &objs) == nil && len(objs) > 0 {
			keys := []string{}
			for _, o := range objs {
				for _, k := range o.keys {
					if !slices.Contains(keys, k) {
						keys = append(keys, k)
					}
				}
			}
			out := [][]string{keys}
			for _, o := range objs {
				r := make([]string, len(keys))
				for i, k := range keys {
					r[i] = cellText(o.vals[k])
				}
				out = append(out, r)
			}
			return out, nil
		}
		var l []any
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, errors.New("a sheet must be an array of rows")
		}
		out := [][]string{}
		for _, r := range l {
			out = append(out, row(r))
		}
		return out, nil
	}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "[") {
		rows, err := table(json.RawMessage(raw))
		return []Sheet{{Name: "Sheet1", Rows: rows}}, err
	}
	var o orderedRow
	if err := json.Unmarshal([]byte(raw), &o); err != nil || len(o.keys) == 0 {
		return nil, errors.New("writeXLSX needs rows, or an object of sheets by name")
	}
	var out []Sheet
	for _, k := range o.keys {
		rows, err := table(o.raw[k])
		if err != nil {
			return nil, err
		}
		out = append(out, Sheet{Name: k, Rows: rows})
	}
	return out, nil
}

func cellText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return toJSON(v)
}

// orderedRow is a JSON object that remembers the order of its keys.
type orderedRow struct {
	keys []string
	vals map[string]any
	raw  map[string]json.RawMessage
}

func (o *orderedRow) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.New("not an object")
	}
	o.vals, o.raw = map[string]any{}, map[string]json.RawMessage{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return err
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return err
		}
		var x any
		_ = json.Unmarshal(v, &x)
		key, _ := k.(string)
		if _, had := o.raw[key]; !had {
			o.keys = append(o.keys, key)
		}
		o.vals[key], o.raw[key] = x, v
	}
	return nil
}

// editXLSX changes cells of an Excel file and leaves the rest of it alone.
// changes holds, for each sheet, new values by cell name.
func editXLSX(data []byte, changes map[string]map[string]any) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 300 << 20})
	if err != nil {
		return nil, ErrFileKind
	}
	defer f.Close()
	for sheet, cells := range changes {
		if i, _ := f.GetSheetIndex(sheet); i < 0 {
			if _, err := f.NewSheet(sheet); err != nil {
				return nil, err
			}
		}
		for at, v := range cells {
			if s, ok := v.(string); ok && strings.HasPrefix(s, "=") && len(s) > 1 {
				err = f.SetCellFormula(sheet, at, s[1:])
			} else {
				err = f.SetCellValue(sheet, at, v)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	_ = f.UpdateLinkedValue() // Excel works the formulas out again when it opens the file
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
