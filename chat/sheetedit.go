//go:build !js || !wasm

package chat

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// A spreadsheet's text can say how it looks, in lines that begin with @@ at
// the top of a sheet, and the owner can work on it like in any spreadsheet
// program: whole rows and columns, sorting, filling, styles and charts.

const lookMark = "@@ "

// SheetLook is what the lines of a sheet say.
type SheetLook struct {
	Cells  map[[2]int]cellStyle // by row and column, from 0
	Charts []SheetChart
	Widths map[string]float64
	Freeze string
	When   []SheetWhen
	scales []sheetScale
	lists  []sheetList
	checks []area
	merged []area
}

// SheetChart is a chart of a range of the sheet. Line is its place among the
// sheet's lines.
type SheetChart struct {
	Kind, Range, Title, At string
	Line                   int
}

const mostCells = 200_000

// Look reads the lines of a sheet. What it can't read it leaves out.
func (s Sheet) Look() SheetLook {
	out := SheetLook{Cells: map[[2]int]cellStyle{}, Widths: map[string]float64{}}
	wide := 0
	for _, r := range s.Rows {
		wide = max(wide, len(r))
	}
	for i, l := range s.Dress {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "style":
			a, ok := areaOf(f[1])
			if !ok {
				continue
			}
			for r := a.r0; r <= min(a.r1, len(s.Rows)+5); r++ {
				for c := a.c0; c <= min(a.c1, wide+5) && len(out.Cells) < mostCells; c++ {
					st := out.Cells[[2]int{r, c}]
					for _, w := range f[2:] {
						st.set(w)
					}
					out.Cells[[2]int{r, c}] = st
				}
			}
		case "width":
			if n, err := strconv.ParseFloat(f[len(f)-1], 64); err == nil && len(f) == 3 {
				out.Widths[strings.ToUpper(f[1])] = n
			}
		case "freeze":
			out.Freeze = strings.ToUpper(f[1])
		case "when", "scale", "list", "check", "merge":
			out.rule(l)
		case "chart":
			if len(f) < 3 {
				continue
			}
			ch := SheetChart{Kind: strings.ToLower(f[1]), Range: strings.ToUpper(f[2]), Line: i}
			if _, ok := areaOf(ch.Range); !ok || !slices.Contains(blog.ChartTypes, ch.Kind) {
				continue
			}
			if _, t, ok := strings.Cut(l, " title="); ok {
				ch.Title = strings.TrimSpace(t)
			}
			for _, w := range f[3:] {
				if v, ok := strings.CutPrefix(w, "at="); ok {
					ch.At = strings.ToUpper(v)
				}
			}
			out.Charts = append(out.Charts, ch)
		}
	}
	return out
}

func (s *cellStyle) set(w string) {
	k, v, given := strings.Cut(w, "=")
	on := !given || v == "yes"
	switch strings.ToLower(k) {
	case "bold":
		s.Bold = on
	case "italic":
		s.Italic = on
	case "wrap":
		s.Wrap = on
	case "border":
		s.Border = on
	case "fill":
		s.Fill = v
	case "color":
		s.Color = v
	case "align":
		s.Align = v
	case "format":
		s.Format = v
	}
}

// Hex is a colour of a style as #RRGGBB, or "" if it has none.
func Hex(s string) string {
	if s == "" || s == "none" {
		return ""
	}
	return "#" + hexOf(s)
}

// Sum tells one text from another, in an address.
func Sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

type area struct{ r0, c0, r1, c1 int }

func areaOf(s string) (a area, ok bool) {
	x, y, two := strings.Cut(strings.ReplaceAll(s, "$", ""), ":")
	if !two {
		y = x
	}
	c0, r0, err := excelize.CellNameToCoordinates(x)
	c1, r1, err2 := excelize.CellNameToCoordinates(y)
	if err != nil || err2 != nil {
		return a, false
	}
	return area{min(r0, r1) - 1, min(c0, c1) - 1, max(r0, r1) - 1, max(c0, c1) - 1}, true
}

func (a area) String() string {
	x, _ := excelize.CoordinatesToCellName(a.c0+1, a.r0+1)
	y, _ := excelize.CoordinatesToCellName(a.c1+1, a.r1+1)
	if x == y {
		return x
	}
	return x + ":" + y
}

func colName(c int) string { s, _ := excelize.ColumnNumberToName(c + 1); return s }

// numberIn is what a cell's text comes to as a number: $1,200 and 12% are
// numbers too.
func numberIn(v string) (float64, bool) {
	t := strings.TrimSpace(v)
	pct := strings.HasSuffix(t, "%")
	t = strings.NewReplacer(",", "", "$", "", "€", "", "£", "", "%", "", " ", "", "−", "-").Replace(t)
	if !isNumber(t) {
		return 0, false
	}
	n, err := strconv.ParseFloat(t, 64)
	if pct {
		n /= 100
	}
	return n, err == nil && !math.IsInf(n, 0)
}

// formatNumber writes a value the way a format such as $#,##0.00 or 0.0% says.
func formatNumber(format, v string) string {
	i, j := strings.IndexAny(format, "#0"), strings.LastIndexAny(format, "#0")
	n, ok := numberIn(v)
	if i < 0 || !ok {
		return v
	}
	body, before, after := format[i:j+1], strings.ReplaceAll(format[:i], `"`, ""), strings.ReplaceAll(format[j+1:], `"`, "")
	if strings.Contains(format, "%") {
		n *= 100
	}
	places := 0
	if _, d, ok := strings.Cut(body, "."); ok {
		places = len(d)
	}
	s := strconv.FormatFloat(math.Abs(n), 'f', places, 64)
	if strings.Contains(body, ",") {
		whole, rest := s, ""
		if k := strings.IndexByte(s, '.'); k >= 0 {
			whole, rest = s[:k], s[k:]
		}
		for k := len(whole) - 3; k > 0; k -= 3 {
			whole = whole[:k] + "," + whole[k:]
		}
		s = whole + rest
	}
	if n < 0 && strings.Trim(s, "0.,") != "" {
		before = "-" + before
	}
	return before + s + after
}

// Shown is what a sheet's cells show: the values of its formulas, in the
// formats of their styles.
func (s Sheet) Shown(values Sheet, look SheetLook) [][]string {
	out := make([][]string, len(values.Rows))
	for r, row := range values.Rows {
		out[r] = slices.Clone(row)
		for c, v := range row {
			if f := look.Cells[[2]int{r, c}].Format; f != "" && v != "" {
				out[r][c] = formatNumber(f, v)
			}
		}
	}
	return out
}

// Draw makes a chart of a range: the first column has the labels and the
// first row the names, if they aren't numbers.
func (ch SheetChart) Draw(values Sheet) blog.Chart {
	a, _ := areaOf(ch.Range)
	at := func(r, c int) string {
		if r < len(values.Rows) && c < len(values.Rows[r]) {
			return strings.Join(strings.Fields(strings.ReplaceAll(values.Rows[r][c], "|", "/")), " ")
		}
		return ""
	}
	a.r1 = min(a.r1, a.r0+200, len(values.Rows)-1)
	num := func(r, c int) bool { _, ok := numberIn(at(r, c)); return ok }
	labels := a.c1 > a.c0 && !num(a.r1, a.c0)
	head := a.r1 > a.r0 && !num(a.r0, a.c1)
	from, first := a.c0, a.r0
	if labels {
		from++
	}
	if head {
		first++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "type: %s\n", ch.Kind)
	if ch.Title != "" {
		fmt.Fprintf(&b, "title: %s\n", ch.Title)
	}
	b.WriteString("\n-")
	for c := from; c <= min(a.c1, from+7); c++ {
		name := "Column " + colName(c)
		if head {
			name = cmp.Or(at(a.r0, c), name)
		}
		b.WriteString("\t" + name)
	}
	for r := first; r <= a.r1; r++ {
		b.WriteString("\n")
		if labels {
			b.WriteString(cmp.Or(at(r, a.c0), "·"))
		} else {
			b.WriteString(itoa(r - first + 1))
		}
		for c := from; c <= min(a.c1, from+7); c++ {
			b.WriteString("\t")
			if n, ok := numberIn(at(r, c)); ok {
				if strings.HasSuffix(at(r, c), "%") {
					n *= 100
				}
				b.WriteString(strconv.FormatFloat(n, 'f', -1, 64))
			}
		}
	}
	return blog.ParseChart(b.String())
}

// dressed puts the looks of the sheets into their Excel file.
func dressed(data []byte, l []Sheet) ([]byte, error) {
	names := []string{}
	if f, err := excelize.OpenReader(strings.NewReader(string(data))); err == nil {
		names = f.GetSheetList()
		_ = f.Close()
	}
	all := map[string]dress{}
	for i, s := range l {
		if len(s.Dress) == 0 || i >= len(names) {
			continue
		}
		look := s.Look()
		d := dress{Styles: map[string]cellStyle{}, Widths: look.Widths, Freeze: look.Freeze}
		d.addRules(look)
		for at, st := range look.Cells {
			if at[0] >= len(s.Rows) || at[1] >= len(s.Rows[at[0]]) {
				continue
			}
			if v := strings.TrimSpace(s.Rows[at[0]][at[1]]); st.Format == "" { // the one it would have without a style
				if m := money.FindStringSubmatch(v); m != nil {
					st.Format = `"` + m[2] + `"#,##0.00`
				} else if strings.HasSuffix(v, "%") {
					st.Format = "0.##%"
				}
			}
			d.Styles[area{at[0], at[1], at[0], at[1]}.String()] = st
		}
		wide := 0
		for _, r := range s.Rows {
			wide = max(wide, len(r))
		}
		for n, ch := range look.Charts {
			a, _ := areaOf(ch.Range)
			c := sheetChart{Type: ch.Kind, Title: ch.Title, At: ch.At, Series: map[string]string{}}
			if ch.Kind == "bar" {
				c.Type = "col"
			}
			if c.At == "" {
				c.At, _ = excelize.CoordinatesToCellName(wide+2, 2+n*17)
			}
			cell := func(r, c int) string {
				if r < len(s.Rows) && c < len(s.Rows[r]) {
					return s.Rows[r][c]
				}
				return ""
			}
			first, from := a.r0, a.c0
			if _, ok := numberIn(cell(a.r0, a.c1)); !ok && a.r1 > a.r0 && !strings.HasPrefix(cell(a.r0, a.c1), "=") {
				first++
			}
			if _, ok := numberIn(cell(a.r1, a.c0)); !ok && a.c1 > a.c0 && !strings.HasPrefix(cell(a.r1, a.c0), "=") {
				c.Labels = area{first, a.c0, a.r1, a.c0}.String()
				from++
			}
			for k := from; k <= a.c1; k++ {
				name := "Column " + colName(k)
				if first > a.r0 {
					name = cmp.Or(cell(a.r0, k), name)
				}
				c.Series[name] = area{first, k, a.r1, k}.String()
			}
			d.Charts = append(d.Charts, c)
		}
		all[names[i]] = d
	}
	if len(all) == 0 {
		return data, nil
	}
	return styleXLSX(data, all)
}

// ---- Changing it ---------------------------------------------------------------------------------

// SheetEdit is one change the owner makes. Rows and columns count from 0;
// Rows and Cols are how many the area has.
type SheetEdit struct {
	Do                string
	Sheet, Row, Col   int
	Rows, Cols        int
	Cells             [][]string
	From              []int       // where the pasted cells were copied, if in this sheet: row, column
	Only              []int       // the rows meant, when a filter hides others in between
	All               []SheetEdit // for Do = all: several changes, one after another
	Name, Value, Text string
	Now               string // for restore: what the change made of the spreadsheet that is taken back
	Pivot             SheetPivot
}

const (
	// MostRows is how long a sheet can grow by hand, and how much of one is shown.
	MostRows = 5000
	mostCols = 200
)

var errNoCell = errors.New("chat: there is no such cell")

// EditSheet makes the change and returns the spreadsheet's new text.
func EditSheet(src string, e SheetEdit) (string, error) {
	l := Sheets(src)
	if e.Do == "restore" {
		if max(len(e.Text), len(e.Now)) > 4<<20 {
			return "", errNoCell
		}
		return takeBack("sheet", e.Now, SheetText(Sheets(e.Text)), src), nil
	}
	if e.Do == "all" {
		for _, one := range e.All[:min(len(e.All), 500)] {
			if out, err := EditSheet(src, one); err == nil && one.Do != "all" {
				src = out
			}
		}
		return src, nil
	}
	if e.Sheet < 0 || e.Sheet >= len(l) || e.Row < 0 || e.Col < 0 || e.Row >= MostRows || e.Col >= mostCols {
		return "", errNoCell
	}
	e.Rows, e.Cols = min(max(e.Rows, 1), MostRows-e.Row), min(max(e.Cols, 1), mostCols-e.Col)
	s := &l[e.Sheet]
	in := area{e.Row, e.Col, e.Row + e.Rows - 1, e.Col + e.Cols - 1}
	shown := func(r int) bool { return len(e.Only) == 0 || slices.Contains(e.Only, r) }
	if ok, err := s.setRule(e, in); ok {
		if err != nil {
			return "", err
		}
		return SheetText(l), nil
	}
	switch e.Do {
	case "replace":
		if e.Name == "" {
			return "", errors.New("chat: write what to look for")
		}
		if e.Rows*e.Cols == 1 && len(e.Only) == 0 { // all of the sheet
			in = area{0, 0, MostRows, mostCols}
		}
		if s.replace(e.Name, e.Value, in, shown) == 0 {
			return "", errors.New("chat: that isn't in the cells")
		}
	case "pivot":
		if len(l) >= 50 {
			return "", errors.New("chat: that is too many sheets")
		}
		p, err := pivot(l, e.Sheet, in, e.Pivot)
		if err != nil {
			return "", err
		}
		p.Name = freeName(l, "Pivot", -1)
		l = append(l, p)
	case "refill":
		s.refill(l, e.Cells[:min(len(e.Cells), MostRows)])
	case "paste":
		if e.Row+len(e.Cells) > MostRows {
			return "", errors.New("chat: that is too long for a sheet")
		}
		dr, dc := 0, 0
		if len(e.From) == 2 {
			dr, dc = e.Row-e.From[0], e.Col-e.From[1]
		}
		tall, wide := len(e.Cells), 0
		for _, r := range e.Cells {
			wide = max(wide, len(r))
		}
		if tall == 0 || wide == 0 {
			return src, nil
		}
		// A few cells fill a bigger area over and over.
		down, over := 1, 1
		if e.Rows%tall == 0 && e.Cols%wide == 0 {
			down, over = e.Rows/tall, e.Cols/wide
		}
		for r := range tall * down {
			for c, v := range e.Cells[r%tall] {
				for k := range over {
					if at := c + k*wide; e.Col+at < mostCols {
						s.put(e.Row+r, e.Col+at, translate(clipBytes(v, 32_000), dr+r-r%tall, dc+k*wide))
					}
				}
			}
		}
	case "clear":
		for r := in.r0; r <= min(in.r1, len(s.Rows)-1); r++ {
			if !shown(r) {
				continue
			}
			for c := in.c0; c <= min(in.c1, len(s.Rows[r])-1); c++ {
				s.Rows[r][c] = ""
			}
		}
	case "fill": // the first row goes down
		for r := in.r0 + 1; r <= in.r1; r++ {
			if !shown(r) {
				continue
			}
			for c := in.c0; c <= in.c1; c++ {
				s.put(r, c, translate(s.at(in.r0, c), r-in.r0, 0))
			}
		}
	case "rows+", "rows-", "cols+", "cols-":
		if e.Do == "rows+" && len(s.Rows)+e.Rows > MostRows {
			return "", errors.New("chat: that is too long for a sheet")
		}
		if e.Do != "rows-" {
			s.shift(l, e)
			break
		}
		for _, a := range slices.Backward(groups(e.Only, in.r0, in.r1)) {
			e.Row, e.Rows = a[0], a[1]-a[0]+1
			s.shift(l, e)
		}
	case "sort":
		s.sort(e, in, Values(l)[e.Sheet])
	case "style":
		if !regexp.MustCompile(`^(bold|italic|wrap|border|fill|color|align|format)$`).MatchString(e.Name) || strings.ContainsAny(e.Value, " \n\t") || len(e.Value) > 40 {
			return "", errors.New("chat: there is no such style")
		}
		word := e.Name
		if e.Value != "" {
			word += "=" + e.Value
		}
		for _, a := range groups(e.Only, in.r0, in.r1) {
			s.dress(area{a[0], in.c0, a[1], in.c1}.String(), e.Name, word)
		}
	case "chart":
		if !slices.Contains(blog.ChartTypes, e.Name) {
			return "", errors.New("chat: there is no such chart")
		}
		line := "chart " + e.Name + " " + in.String()
		if t := strings.Join(strings.Fields(e.Value), " "); t != "" {
			line += " title=" + t
		}
		s.Dress = append(s.Dress, line)
	case "chart-":
		if e.Row >= len(s.Dress) || !strings.HasPrefix(s.Dress[e.Row], "chart ") {
			return "", errNoCell
		}
		s.Dress = slices.Delete(slices.Clone(s.Dress), e.Row, e.Row+1)
	case "sheet+":
		if len(l) >= 50 {
			return "", errors.New("chat: that is too many sheets")
		}
		l = append(l, Sheet{Name: freeName(l, cmp.Or(e.Name, "Sheet"+itoa(len(l)+1)), -1)})
	case "sheet-":
		if len(l) == 1 {
			return "", errors.New("chat: a spreadsheet needs one sheet")
		}
		l = slices.Delete(l, e.Sheet, e.Sheet+1)
	case "sheet=":
		was := s.Name
		if s.Name = freeName(l, e.Name, e.Sheet); s.Name != was {
			for i := range l {
				l[i].formulas(func(f string) string {
					return refs(f, func(sheet string, r ref) (ref, bool) {
						if strings.EqualFold(sheet, was) {
							r.sheet = s.Name
						}
						return r, true
					})
				})
			}
		}
	default:
		return "", errors.New("chat: a sheet can't do that")
	}
	return SheetText(l), nil
}

// groups are the stretches of rows from r0 to r1, without those that only
// leaves out.
func groups(only []int, r0, r1 int) [][2]int {
	if len(only) == 0 {
		return [][2]int{{r0, r1}}
	}
	out := [][2]int{}
	for r := r0; r <= r1; r++ {
		if !slices.Contains(only, r) {
			continue
		}
		if n := len(out); n > 0 && out[n-1][1] == r-1 {
			out[n-1][1] = r
		} else {
			out = append(out, [2]int{r, r})
		}
	}
	return out
}

func freeName(l []Sheet, name string, but int) string {
	name = safeSheet(name)
	for n := 2; slices.IndexFunc(l, func(s Sheet) bool { return strings.EqualFold(s.Name, name) }) >= 0 && slices.IndexFunc(l, func(s Sheet) bool { return strings.EqualFold(s.Name, name) }) != but; n++ {
		name = safeSheet(clipBytes(strings.TrimRight(name, " 0123456789"), 26) + " " + itoa(n))
	}
	return name
}

func (s *Sheet) at(r, c int) string {
	if r < len(s.Rows) && c < len(s.Rows[r]) {
		return s.Rows[r][c]
	}
	return ""
}

func (s *Sheet) put(r, c int, v string) {
	for len(s.Rows) <= r {
		s.Rows = append(s.Rows, []string{""})
	}
	for len(s.Rows[r]) <= c {
		s.Rows[r] = append(s.Rows[r], "")
	}
	s.Rows[r][c] = v
}

func (s *Sheet) formulas(fn func(string) string) {
	for _, row := range s.Rows {
		for c, v := range row {
			if strings.HasPrefix(v, "=") {
				row[c] = fn(v)
			}
		}
	}
	for i, d := range s.Dress { // choices that are kept in cells
		if f := strings.SplitN(d, " ", 3); len(f) == 3 && f[0] == "list" && strings.HasPrefix(f[2], "=") {
			s.Dress = slices.Clone(s.Dress)
			s.Dress[i] = f[0] + " " + f[1] + " " + fn(f[2])
		}
	}
}

// dress adds a style to an area. A line about just that area takes it in.
func (s *Sheet) dress(at, name, word string) {
	s.Dress = slices.Clone(s.Dress)
	for i, l := range s.Dress {
		f := strings.Fields(l)
		if len(f) < 2 || f[0] != "style" || f[1] != at || slices.ContainsFunc(s.Dress[i+1:], func(o string) bool { return strings.HasPrefix(o, "style ") }) {
			continue
		}
		f = slices.DeleteFunc(f, func(w string) bool { k, _, _ := strings.Cut(w, "="); return k == name })
		s.Dress[i] = strings.Join(append(f, word), " ")
		return
	}
	s.Dress = append(s.Dress, "style "+at+" "+word)
}

// shift puts rows or columns in, or takes them out. Formulas in every sheet,
// and the lines about looks, go on meaning the same cells.
func (s *Sheet) shift(l []Sheet, e SheetEdit) {
	rows, in := strings.HasPrefix(e.Do, "rows"), strings.HasSuffix(e.Do, "+")
	at, n := e.Row, e.Rows
	if !rows {
		at, n = e.Col, e.Cols
	}
	if rows && in {
		if at < len(s.Rows) {
			s.Rows = slices.Insert(s.Rows, at, make([][]string, n)...)
		}
	} else if rows {
		if at < len(s.Rows) {
			s.Rows = slices.Delete(s.Rows, at, min(at+n, len(s.Rows)))
		}
	} else {
		for i, r := range s.Rows {
			if at >= len(r) {
				continue
			}
			if in {
				s.Rows[i] = slices.Insert(r, at, make([]string, n)...)
			} else {
				s.Rows[i] = slices.Delete(r, at, min(at+n, len(r)))
			}
		}
	}
	// move is where a row or column goes, and whether it is still there.
	move := func(i int, first, single bool) (int, bool) {
		switch {
		case in && i >= at:
			return i + n, true
		case in || i < at:
			return i, true
		case i >= at+n:
			return i - n, true
		case single:
			return i, false
		case first:
			return at, true
		}
		return at - 1, true
	}
	moved := func(r ref) (ref, bool) {
		a, b := &r.r0, &r.r1
		if !rows {
			a, b = &r.c0, &r.c1
		}
		if *a < 0 { // a whole column when rows move, or the reverse
			return r, true
		}
		single := !r.two || *a >= at && *b < at+n && !in
		var ok, ok2 bool
		*a, ok = move(*a, true, single)
		*b, ok2 = move(*b, false, single)
		return r, ok && ok2
	}
	for i := range l {
		mine := &l[i] == s
		l[i].formulas(func(f string) string {
			return refs(f, func(sheet string, r ref) (ref, bool) {
				if sheet == "" && mine || strings.EqualFold(sheet, s.Name) {
					return moved(r)
				}
				return r, true
			})
		})
	}
	var kept []string
	for _, d := range s.Dress {
		f := strings.Fields(d)
		if len(f) > 1 && f[0] == "width" && !rows {
			if a, ok := areaOf(strings.ToUpper(f[1]) + "1"); ok {
				c, ok := move(a.c0, true, true)
				if !ok {
					continue
				}
				f[1] = strings.TrimRight(area{0, c, 0, c}.String(), "0123456789")
			}
			kept = append(kept, strings.Join(f, " "))
			continue
		}
		if len(f) > 1 && f[0] == "freeze" {
			if a, ok := areaOf(strings.ToUpper(f[1])); ok {
				line := &a.r0
				if !rows {
					line = &a.c0
				}
				if *line > at { // what goes in right at the line stays free
					if *line += n; !in {
						*line = max(at, *line-2*n)
					}
				}
				f[1] = area{a.r0, a.c0, a.r0, a.c0}.String()
			}
			kept = append(kept, strings.Join(f, " "))
			continue
		}
		k := map[string]int{"style": 1, "chart": 2, "when": 1, "scale": 1, "list": 1, "check": 1, "merge": 1, "sourced": 1}[strings.Join(f[:min(1, len(f))], "")]
		if k == 0 || k >= len(f) {
			kept = append(kept, d)
			continue
		}
		if a, ok := areaOf(f[k]); ok {
			r, ok := moved(ref{two: true, r0: a.r0, c0: a.c0, r1: a.r1, c1: a.c1})
			if !ok {
				continue
			}
			f[k] = area{r.r0, r.c0, r.r1, r.c1}.String()
		}
		kept = append(kept, strings.Join(f, " "))
	}
	s.Dress = kept
}

// sort puts rows in the order of a column: those of the area if it has more
// than one, else all under the heading. Totals at the end stay there.
func (s *Sheet) sort(e SheetEdit, in area, vals Sheet) {
	from, to := in.r0, min(in.r1, len(s.Rows)-1)
	if e.Rows == 1 {
		from, to = 0, len(s.Rows)-1
		if _, num := numberIn(s.at(0, e.Col)); !num && len(s.Rows) > 1 {
			from = 1
		}
		for to > from && s.totals(to) {
			to--
		}
	}
	if from >= to {
		return
	}
	keys := []string{}
	for r := from; r <= to; r++ {
		keys = append(keys, vals.at(r, e.Col))
	}
	day := datesIn(keys)
	type line struct {
		row []string
		was int
		key string
	}
	lines := []line{}
	for r := from; r <= to; r++ {
		lines = append(lines, line{s.Rows[r], r, strings.TrimSpace(vals.at(r, e.Col))})
	}
	slices.SortStableFunc(lines, func(a, b line) int {
		if a.key == "" || b.key == "" { // empty ones go last either way
			return cmp.Compare(btoi(a.key == ""), btoi(b.key == ""))
		}
		x, xn := numberIn(a.key)
		if t, ok := day(a.key); ok {
			x, xn = t, true
		}
		y, yn := numberIn(b.key)
		if t, ok := day(b.key); ok {
			y, yn = t, true
		}
		o := 0
		switch {
		case xn && yn:
			o = cmp.Compare(x, y)
		case xn != yn:
			o = cmp.Compare(btoi(yn), btoi(xn))
		default:
			o = strings.Compare(strings.ToLower(a.key), strings.ToLower(b.key))
		}
		if e.Value == "desc" {
			return -o
		}
		return o
	})
	now := map[int]int{} // where each row went
	for i, l := range lines {
		now[l.was] = from + i
		row := slices.Clone(l.row)
		for c, v := range row {
			row[c] = moveWithin(v, l.was, from+i)
		}
		s.Rows[from+i] = row
	}
	// Looks go with their rows, unless they are those of all of them.
	var kept []string
	for _, d := range s.Dress {
		f := strings.Fields(d)
		var a area
		ok := len(f) > 1 && slices.Contains([]string{"style", "when", "list", "check"}, f[0])
		if ok {
			a, ok = areaOf(f[1])
		}
		if !ok || a.r0 <= from && a.r1 >= to || a.r1 < from || a.r0 > to {
			kept = append(kept, d)
			continue
		}
		rows := []int{}
		for r := a.r0; r <= a.r1; r++ {
			if n, ok := now[r]; ok {
				rows = append(rows, n)
			} else {
				rows = append(rows, r)
			}
		}
		slices.Sort(rows)
		for _, g := range groups(rows, rows[0], rows[len(rows)-1]) {
			f[1] = area{g[0], a.c0, g[1], a.c1}.String()
			kept = append(kept, strings.Join(f, " "))
		}
	}
	s.Dress = kept
}

var totalWord = regexp.MustCompile(`(?i)^(grand |sub-?)?(total|sum|average|avg|mean|count|all)s?\b:?`)

// totals says whether a row sums up the others: by its name, or because its
// formulas are about other rows and not about its own.
func (s *Sheet) totals(r int) bool {
	for _, v := range s.Rows[r] {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if totalWord.MatchString(v) {
			return true
		}
		break
	}
	for _, v := range s.Rows[r] {
		if !strings.HasPrefix(v, "=") {
			continue
		}
		own, other := false, false
		refs(v, func(sheet string, x ref) (ref, bool) {
			if sheet == "" && x.r0 >= 0 {
				if x.r0 == r {
					own = true
				} else {
					other = true
				}
			}
			return x, true
		})
		if other && !own {
			return true
		}
	}
	return false
}

// datesIn reads the dates of a column. Whether the month or the day comes
// first shows in the column itself, where one is over twelve.
func datesIn(col []string) func(string) (float64, bool) {
	slashed := regexp.MustCompile(`^(\d{1,2})[/.](\d{1,2})[/.](\d{2}|\d{4})$`)
	dayFirst := false
	for _, v := range col {
		if m := slashed.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > 12 || strings.Contains(v, ".") {
				dayFirst = true
			}
		}
	}
	forms := []string{"2006-1-2", "2006/1/2", "Jan 2, 2006", "January 2, 2006", "2 Jan 2006", "2 January 2006", "Jan 2006", "January 2006", "2006-1-2 15:04", "2006-1-2T15:04:05", "2006-1-2 15:04:05"}
	return func(v string) (float64, bool) {
		v = strings.TrimSpace(v)
		if m := slashed.FindStringSubmatch(v); m != nil {
			mo, d, y := m[1], m[2], m[3]
			if dayFirst {
				mo, d = d, mo
			}
			if len(y) == 2 {
				y = "20" + y
			}
			v = y + "-" + mo + "-" + d
		}
		for _, f := range forms {
			if t, err := time.Parse(f, v); err == nil {
				return float64(t.Unix()), true
			}
		}
		return 0, false
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// moveWithin keeps what a formula says about its own row right when the row
// moves. References to other rows stay.
func moveWithin(f string, was, now int) string {
	return refs(f, func(sheet string, r ref) (ref, bool) {
		if sheet == "" && r.r0 == was && r.r1 == was {
			r.r0, r.r1 = now, now
		}
		return r, true
	})
}

// translate is a formula copied some rows down and columns to the right.
func translate(f string, dr, dc int) string {
	if dr == 0 && dc == 0 {
		return f
	}
	return refs(f, func(_ string, r ref) (ref, bool) {
		by := func(i *int, fixed bool, d int) bool {
			if *i >= 0 && !fixed {
				*i += d
				return *i >= 0
			}
			return true
		}
		ok := by(&r.r0, r.fr0, dr)
		ok = by(&r.r1, r.fr1, dr) && ok
		ok = by(&r.c0, r.fc0, dc) && ok
		return r, by(&r.c1, r.fc1, dc) && ok
	})
}

// ref is a cell or a range in a formula. A row or column of -1 isn't said:
// B:B has no rows.
type ref struct {
	sheet              string
	two                bool
	r0, c0, r1, c1     int
	fr0, fc0, fr1, fc1 bool   // with a $
	by                 string // what stands between, if it isn't a plain colon: A.:.C leaves out what is empty
}

var colonIn = regexp.MustCompile(`\.?:\.?`)

var refIn = regexp.MustCompile(`(?:('(?:[^']|'')+'|[A-Za-z_][\w.]*)!)?(?:(\$?)([A-Za-z]{1,3})(\$?)([1-9]\d{0,6})(?:\.?:\.?(\$?)([A-Za-z]{1,3})(\$?)([1-9]\d{0,6}))?|(\$?)([A-Za-z]{1,3})\.?:\.?(\$?)([A-Za-z]{1,3}))`)

var bareName = regexp.MustCompile(`^[A-Za-z_][A-Za-z_.]*$`)

// refs rewrites the references in a formula; those that fn has no place for
// become #REF!. Text in quotes and names of functions are left alone.
func refs(f string, fn func(sheet string, r ref) (ref, bool)) string {
	if !strings.HasPrefix(f, "=") {
		return f
	}
	var b strings.Builder
	word := func(c byte) bool {
		return c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	part := func(s string) {
		last := 0
		for _, m := range refIn.FindAllStringSubmatchIndex(s, -1) {
			if m[0] > 0 && (word(s[m[0]-1]) || s[m[0]-1] == '$') || m[1] < len(s) && (word(s[m[1]]) || s[m[1]] == '(' || s[m[1]] == '!') {
				continue
			}
			g := func(i int) string {
				if m[2*i] < 0 {
					return ""
				}
				return s[m[2*i]:m[2*i+1]]
			}
			col := func(i int) int { n, _ := excelize.ColumnNameToNumber(strings.ToUpper(g(i))); return n - 1 }
			row := func(i int) int { n, _ := strconv.Atoi(g(i)); return n - 1 }
			name := strings.ReplaceAll(strings.Trim(g(1), "'"), "''", "'")
			r := ref{sheet: name}
			if g(3) != "" {
				r.fc0, r.c0, r.fr0, r.r0 = g(2) != "", col(3), g(4) != "", row(5)
				r.fc1, r.c1, r.fr1, r.r1 = r.fc0, r.c0, r.fr0, r.r0
				if r.two = g(7) != ""; r.two {
					r.fc1, r.c1, r.fr1, r.r1 = g(6) != "", col(7), g(8) != "", row(9)
				}
			} else {
				r.two, r.r0, r.r1 = true, -1, -1
				r.fc0, r.c0, r.fc1, r.c1 = g(10) != "", col(11), g(12) != "", col(13)
			}
			if r.two {
				r.by = colonIn.FindString(s[m[0]:m[1]])
			}
			b.WriteString(s[last:m[0]])
			last = m[1]
			if r, ok := fn(name, r); ok {
				b.WriteString(r.String())
			} else {
				b.WriteString("#REF!")
			}
		}
		b.WriteString(s[last:])
	}
	for i, s := range strings.Split(f, `"`) {
		if i > 0 {
			b.WriteByte('"')
		}
		if i%2 == 0 {
			part(s)
		} else {
			b.WriteString(s)
		}
	}
	return b.String()
}

func (r ref) String() string {
	at := func(fc bool, c int, fr bool, row int) string {
		s := ""
		if fc {
			s = "$"
		}
		s += colName(c)
		if row >= 0 {
			if fr {
				s += "$"
			}
			s += itoa(row + 1)
		}
		return s
	}
	s := at(r.fc0, r.c0, r.fr0, r.r0)
	if r.two {
		s += cmp.Or(r.by, ":") + at(r.fc1, r.c1, r.fr1, r.r1)
	}
	switch {
	case r.sheet == "":
		return s
	case bareName.MatchString(r.sheet):
		return r.sheet + "!" + s
	}
	return "'" + strings.ReplaceAll(r.sheet, "'", "''") + "'!" + s
}
