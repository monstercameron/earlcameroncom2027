//go:build !js || !wasm

package chat

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// What cells of a sheet may hold, and colours that follow from what they do
// hold. Each rule is a line at the top of the sheet:
//
//	@@ when B2:B9 >100 fill=#FFC7CE color=#9C0006
//	@@ scale C2:C9 #F8696B #FFEB84 #63BE7B
//	@@ list D2:D9 Yes, No, Not yet
//	@@ check E2:E9

// SheetWhen colours the cells of a range that fit a condition: > >= < <= =
// or != and a value, ~ and a text that is in it, or dup for what is there
// more than once.
type SheetWhen struct {
	area area
	If   string
	how  []string
}

type sheetScale struct {
	area   area
	colors []string
}

type sheetList struct {
	area    area
	options []string
	from    string // the range that has them, such as Lists!A1:A5
}

const mostChoices = 500

// quotedFields parts a line at its spaces, but not at those in quotes.
func quotedFields(s string) (out []string) {
	var b strings.Builder
	in, some := false, false
	for _, r := range s {
		switch {
		case r == '"':
			in, some = !in, true
		case r == ' ' && !in:
			if b.Len() > 0 || some {
				out = append(out, b.String())
			}
			b.Reset()
			some = false
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 || some {
		out = append(out, b.String())
	}
	return out
}

var whenOps = []string{">=", "<=", "!=", ">", "<", "=", "~"}

// condition reads such as >=10 or ~late.
func condition(s string) (op, v string, ok bool) {
	if s == "dup" {
		return "dup", "", true
	}
	for _, o := range whenOps {
		if v, ok := strings.CutPrefix(s, o); ok && strings.TrimSpace(v) != "" {
			return o, strings.TrimSpace(v), true
		}
	}
	return "", "", false
}

// rule reads a line that isn't about looks alone.
func (o *SheetLook) rule(line string) {
	f := quotedFields(line)
	if len(f) < 2 {
		return
	}
	a, ok := areaOf(f[1])
	if !ok {
		return
	}
	switch f[0] {
	case "when":
		if len(f) > 3 {
			if _, _, ok := condition(f[2]); ok {
				o.When = append(o.When, SheetWhen{a, f[2], f[3:]})
			}
		}
	case "scale":
		if len(f) > 3 {
			o.scales = append(o.scales, sheetScale{a, f[2:min(len(f), 5)]})
		}
	case "merge":
		if (a.r0 != a.r1 || a.c0 != a.c1) && !slices.ContainsFunc(o.merged, a.meets) {
			o.merged = append(o.merged, a)
		}
	case "list":
		l := []string{}
		_, rest, _ := strings.Cut(strings.TrimPrefix(line, "list "), " ")
		if from, ok := strings.CutPrefix(strings.TrimSpace(rest), "="); ok {
			if n := parseFormula(from); n != nil && n.op == "ref" {
				o.lists = append(o.lists, sheetList{area: a, from: from})
			}
			return
		}
		for _, v := range strings.Split(rest, ",") {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(l, v) {
				l = append(l, v)
			}
		}
		if len(l) > 0 {
			o.lists = append(o.lists, sheetList{area: a, options: l[:min(len(l), mostChoices)]})
		}
	case "check":
		o.checks = append(o.checks, a)
	}
}

func (a area) has(r, c int) bool { return r >= a.r0 && r <= a.r1 && c >= a.c0 && c <= a.c1 }
func (a area) meets(b area) bool {
	return a.r0 <= b.r1 && a.r1 >= b.r0 && a.c0 <= b.c1 && a.c1 >= b.c0
}

// Merged tells how many rows and columns a cell reaches over, or that it is
// under one that does.
func (o SheetLook) Merged(r, c int) (rows, cols int, under bool) {
	for _, a := range o.merged {
		if a.has(r, c) {
			return a.r1 - a.r0 + 1, a.c1 - a.c0 + 1, r != a.r0 || c != a.c0
		}
	}
	return 1, 1, false
}

// Fill reads the choices that are kept in cells. here is the sheet's place
// among values.
func (o *SheetLook) Fill(values []Sheet, here int) {
	for i, l := range o.lists {
		if l.from == "" {
			continue
		}
		n := parseFormula(l.from)
		s := here
		if n.name != "" {
			s = slices.IndexFunc(values, func(v Sheet) bool {
				return strings.EqualFold(v.Name, n.name) || strings.EqualFold(safeSheet(v.Name), n.name)
			})
		}
		opts := []string{}
		if s >= 0 {
			end := n.in.r1
			if end < 0 || end >= len(values[s].Rows) {
				end = len(values[s].Rows) - 1
			}
			for r := n.in.r0; r <= end; r++ {
				for c := n.in.c0; c <= n.in.c1; c++ {
					if v := strings.TrimSpace(values[s].at(r, c)); v != "" && !slices.Contains(opts, v) && len(opts) < mostChoices {
						opts = append(opts, v)
					}
				}
			}
		}
		o.lists[i].options = opts
	}
}

// Options are what a cell can be set to: nothing, a list, or whether it is a
// box to tick.
func (o SheetLook) Options(r, c int) (list []string, check bool) {
	for _, l := range slices.Backward(o.lists) {
		if l.area.has(r, c) {
			return l.options, false
		}
	}
	return nil, slices.ContainsFunc(o.checks, func(a area) bool { return a.has(r, c) })
}

// ListAt is the place in Lists of the choices for a cell.
func (o SheetLook) ListAt(r, c int) int {
	for i, l := range slices.Backward(o.lists) {
		if l.area.has(r, c) {
			return i
		}
	}
	return -1
}

// Lists are the choices there are in the sheet.
func (o SheetLook) Lists() (out [][]string) {
	for _, l := range o.lists {
		out = append(out, l.options)
	}
	return out
}

// Frozen is how many rows and columns stay in view.
func (o SheetLook) Frozen() (rows, cols int) {
	a, ok := areaOf(o.Freeze)
	if !ok {
		return 0, 0
	}
	return a.r0, a.c0
}

// Apply gives the cells the colours that follow from their values.
func (o SheetLook) Apply(values Sheet) {
	each := func(a area, fn func(r, c int, v string)) {
		for r := a.r0; r <= min(a.r1, len(values.Rows)-1); r++ {
			for c := a.c0; c <= min(a.c1, len(values.Rows[r])-1); c++ {
				if v := strings.TrimSpace(values.Rows[r][c]); v != "" {
					fn(r, c, v)
				}
			}
		}
	}
	for _, s := range o.scales {
		lo, hi := math.Inf(1), math.Inf(-1)
		each(s.area, func(_, _ int, v string) {
			if n, ok := numberIn(v); ok {
				lo, hi = min(lo, n), max(hi, n)
			}
		})
		each(s.area, func(r, c int, v string) {
			if n, ok := numberIn(v); ok {
				k := 0.5
				if hi > lo {
					k = (n - lo) / (hi - lo)
				}
				st := o.Cells[[2]int{r, c}]
				st.Fill = between(s.colors, k)
				o.Cells[[2]int{r, c}] = st
			}
		})
	}
	for _, w := range o.When {
		op, want, _ := condition(w.If)
		times := map[string]int{}
		if op == "dup" {
			each(w.area, func(_, _ int, v string) { times[strings.ToLower(v)]++ })
		}
		each(w.area, func(r, c int, v string) {
			if !holds(op, v, want) && times[strings.ToLower(v)] < 2 {
				return
			}
			st := o.Cells[[2]int{r, c}]
			for _, s := range w.how {
				st.set(s)
			}
			o.Cells[[2]int{r, c}] = st
		})
	}
}

func holds(op, v, want string) bool {
	x, ok := numberIn(v)
	y, ok2 := numberIn(want)
	same := strings.EqualFold(v, want) || ok && ok2 && x == y
	switch op {
	case "=":
		return same
	case "!=":
		return !same
	case "~":
		return strings.Contains(strings.ToLower(v), strings.ToLower(want))
	}
	if !ok || !ok2 {
		return false
	}
	switch op {
	case ">":
		return x > y
	case ">=":
		return x >= y
	case "<":
		return x < y
	case "<=":
		return x <= y
	}
	return false
}

// between is the colour at k, from 0 to 1, of a scale.
func between(l []string, k float64) string {
	k *= float64(len(l) - 1)
	i := min(int(k), len(l)-2)
	a, b, k := hue(l[i]), hue(l[i+1]), k-float64(i)
	mix := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*k)) }
	return fmt.Sprintf("#%02X%02X%02X", mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B))
}

// addRules puts a sheet's rules in the dress of its Excel file.
func (d *dress) addRules(o SheetLook) {
	d.when = o.When
	d.Scale, d.Choices = map[string][]string{}, map[string][]string{}
	for _, s := range o.scales {
		d.Scale[s.area.String()] = s.colors
	}
	for _, l := range o.lists {
		d.Choices[l.area.String()] = l.options
		if l.from != "" {
			d.Choices[l.area.String()] = []string{"=" + l.from}
		}
	}
	for _, a := range o.merged {
		d.Merge = append(d.Merge, a.String())
	}
	for _, a := range o.checks {
		d.Choices[a.String()] = []string{"TRUE", "FALSE"}
	}
}

// applyWhen writes the conditions of a sheet into its Excel file.
func applyWhen(f *excelize.File, name string, l []SheetWhen) error {
	for _, w := range l {
		var s cellStyle
		for _, h := range w.how {
			s.set(h)
		}
		st := &excelize.Style{Font: &excelize.Font{Bold: s.Bold, Italic: s.Italic}}
		if s.Color != "" {
			st.Font.Color = hexOf(s.Color)
		}
		if s.Fill != "" {
			st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{hexOf(s.Fill)}}
		}
		id, err := f.NewConditionalStyle(st)
		if err != nil {
			return err
		}
		op, v, _ := condition(w.If)
		o := excelize.ConditionalFormatOptions{Type: "cell", Criteria: map[string]string{"=": "==", "!=": "!="}[op], Value: v, Format: &id}
		o.Criteria = cmp.Or(o.Criteria, op)
		n, num := numberIn(v)
		switch {
		case op == "dup":
			o = excelize.ConditionalFormatOptions{Type: "duplicate", Criteria: "=", Format: &id}
		case op == "~":
			at, _, _ := strings.Cut(w.area.String(), ":")
			o = excelize.ConditionalFormatOptions{Type: "formula", Criteria: `ISNUMBER(SEARCH("` + strings.ReplaceAll(v, `"`, `""`) + `",` + at + `))`, Format: &id}
		case num:
			o.Value = strconv.FormatFloat(n, 'f', -1, 64)
		default:
			o.Value = `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
		}
		if err := f.SetConditionalFormat(name, w.area.String(), []excelize.ConditionalFormatOptions{o}); err != nil {
			return fmt.Errorf("a rule for %s: %w", w.area, err)
		}
	}
	return nil
}

// ---- Changes to them -------------------------------------------------------------------------------

// setRule makes a change that is about lines of a sheet. ok is false if the
// change is another kind of one.
func (s *Sheet) setRule(e SheetEdit, in area) (ok bool, err error) {
	line := func(v string) string { return strings.Join(strings.Fields(strings.ReplaceAll(v, `"`, "")), " ") }
	drop := func(fits func(f []string) bool) {
		s.Dress = slices.DeleteFunc(slices.Clone(s.Dress), func(d string) bool { f := strings.Fields(d); return len(f) > 1 && fits(f) })
	}
	color := func(c string) bool { return c != "" && !strings.ContainsAny(c, " =\"") && len(c) < 30 }
	switch e.Do {
	case "width":
		for c := in.c0; c <= in.c1; c++ {
			name := colName(c)
			drop(func(f []string) bool { return f[0] == "width" && strings.EqualFold(f[1], name) })
			if n, err := strconv.ParseFloat(e.Value, 64); err == nil && n >= 1 {
				s.Dress = append(s.Dress, "width "+name+" "+strconv.FormatFloat(math.Round(min(n, 200)*10)/10, 'f', -1, 64))
			}
		}
	case "freeze":
		drop(func(f []string) bool { return f[0] == "freeze" })
		if e.Value != "no" && (e.Row > 0 || e.Col > 0) {
			s.Dress = append(s.Dress, "freeze "+area{e.Row, e.Col, e.Row, e.Col}.String())
		}
	case "when":
		op, v, ok := condition(line(e.Name))
		if !ok {
			return true, errors.New("chat: say what to look for, such as 100")
		}
		how := strings.Fields(e.Value)
		if len(how) == 0 || slices.ContainsFunc(how, func(w string) bool {
			k, v, _ := strings.Cut(w, "=")
			return k != "fill" && k != "color" && k != "bold" || v != "" && !color(v)
		}) {
			return true, errors.New("chat: choose a colour for them")
		}
		if op += v; strings.Contains(op, " ") {
			op = `"` + op + `"`
		}
		s.Dress = append(s.Dress, "when "+in.String()+" "+op+" "+strings.Join(how, " "))
	case "scale":
		l := strings.Fields(e.Value)
		if len(l) < 2 || len(l) > 3 || slices.ContainsFunc(l, func(c string) bool { return !color(c) }) {
			return true, errors.New("chat: a scale needs two or three colours")
		}
		s.Dress = append(s.Dress, "scale "+in.String()+" "+strings.Join(l, " "))
	case "list", "check":
		drop(func(f []string) bool {
			return (f[0] == "list" || f[0] == "check") && strings.EqualFold(f[1], in.String())
		})
		if e.Do == "check" {
			s.Dress = append(s.Dress, "check "+in.String())
			for r := in.r0; r <= in.r1; r++ {
				for c := in.c0; c <= in.c1; c++ {
					if v := strings.TrimSpace(s.at(r, c)); v == "" {
						s.put(r, c, "FALSE")
					}
				}
			}
			break
		}
		if v := line(e.Value); strings.Trim(v, ", ") == "" || len(v) > 4000 {
			return true, errors.New("chat: write the choices, with commas between them")
		} else {
			s.Dress = append(s.Dress, "list "+in.String()+" "+v)
		}
	case "merge", "merge-":
		drop(func(f []string) bool { a, ok := areaOf(f[1]); return f[0] == "merge" && ok && a.meets(in) })
		if e.Do == "merge-" {
			break
		}
		if in.r0 == in.r1 && in.c0 == in.c1 {
			return true, errors.New("chat: choose more than one cell")
		}
		first := s.at(in.r0, in.c0)
		for r := in.r0; r <= min(in.r1, len(s.Rows)-1); r++ { // the first thing in it stays
			for c := in.c0; c <= min(in.c1, len(s.Rows[r])-1); c++ {
				if first == "" {
					first = s.Rows[r][c]
				}
				s.Rows[r][c] = ""
			}
		}
		if first != "" {
			s.put(in.r0, in.c0, first)
		}
		s.Dress = append(s.Dress, "merge "+in.String())
	case "rule-":
		drop(func(f []string) bool {
			a, ok := areaOf(f[1])
			return ok && slices.Contains([]string{"when", "scale", "list", "check"}, f[0]) && a.r0 <= in.r1 && a.r1 >= in.r0 && a.c0 <= in.c1 && a.c1 >= in.c0
		})
	default:
		return false, nil
	}
	return true, nil
}

// replace puts one text in the place of another, in formulas too, and says
// in how many cells.
func (s *Sheet) replace(find, with string, in area, shown func(int) bool) int {
	n, re := 0, regexp.MustCompile("(?i)"+regexp.QuoteMeta(find))
	for r := in.r0; r <= min(in.r1, len(s.Rows)-1); r++ {
		for c := in.c0; shown(r) && c <= min(in.c1, len(s.Rows[r])-1); c++ {
			if out := clipBytes(re.ReplaceAllLiteralString(s.Rows[r][c], with), 32_000); out != s.Rows[r][c] {
				s.Rows[r][c] = out
				n++
			}
		}
	}
	return n
}

// SheetPivot sums up a table: what is in one column down the side, in
// another, if any, along the top, and for each pair what a third comes to.
// The columns count from the table's first.
type SheetPivot struct {
	Rows, Value int
	Cols        int    // -1 for none
	How         string // sum, count, average, min or max
}

// pivot is a new sheet for a table, with formulas, so that it follows it.
func pivot(l []Sheet, from int, in area, p SheetPivot) (Sheet, error) {
	s := l[from]
	vals := Values(l)[from]
	in.r1, in.c1 = min(in.r1, len(s.Rows)-1), min(in.c1, mostCols-1)
	fn := map[string]string{"sum": "SUMIFS", "count": "COUNTIFS", "average": "AVERAGEIFS", "min": "MINIFS", "max": "MAXIFS"}[p.How]
	inside := func(c int) bool { return c >= 0 && in.c0+c <= in.c1 }
	if fn == "" || !inside(p.Rows) || !inside(p.Value) || p.Cols >= 0 && !inside(p.Cols) {
		return Sheet{}, errors.New("chat: choose the columns first")
	}
	if in.r1 <= in.r0 {
		return Sheet{}, errors.New("chat: a pivot table needs a heading row and rows under it")
	}
	for in.r1 > in.r0+1 && s.totals(in.r1) {
		in.r1--
	}
	unique := func(c int) []string {
		seen, out := map[string]bool{}, []string{}
		for r := in.r0 + 1; r <= in.r1; r++ {
			if v := strings.TrimSpace(vals.at(r, in.c0+c)); v != "" && !seen[strings.ToLower(v)] {
				seen[strings.ToLower(v)] = true
				out = append(out, v)
			}
		}
		slices.SortStableFunc(out, func(a, b string) int {
			x, xn := numberIn(a)
			y, yn := numberIn(b)
			if xn && yn {
				return cmp.Compare(x, y)
			}
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		})
		return out
	}
	side, top := unique(p.Rows), []string{""}
	if p.Cols >= 0 {
		top = unique(p.Cols)
	}
	if len(side) == 0 || len(top) == 0 {
		return Sheet{}, errors.New("chat: those columns are empty")
	}
	if len(side) > 2000 || len(top) > mostCols-3 {
		return Sheet{}, errors.New("chat: there are too many different values in those columns")
	}
	quoted := "'" + strings.ReplaceAll(s.Name, "'", "''") + "'!"
	col := func(c int) string {
		n := colName(in.c0 + c)
		return fmt.Sprintf("%s$%s$%d:$%s$%d", quoted, n, in.r0+2, n, in.r1+1)
	}
	name := func(c int) string {
		return cmp.Or(strings.TrimSpace(vals.at(in.r0, in.c0+c)), "Column "+colName(in.c0+c))
	}
	cell := func(conds ...string) string {
		args := conds
		if p.How != "count" {
			args = append([]string{col(p.Value)}, conds...)
		}
		f := fn + "(" + strings.Join(args, ",") + ")"
		if p.How == "average" {
			return `=IFERROR(` + f + `,"")`
		}
		if p.How == "min" || p.How == "max" { // which are 0 when there is nothing
			return `=IF(COUNTIFS(` + strings.Join(append(slices.Clone(conds), col(p.Value), `"<>"`), ",") + `)=0,"",` + f + `)`
		}
		return "=" + f
	}
	what := strings.ToUpper(p.How[:1]) + p.How[1:] + " of " + name(p.Value)
	head := []string{name(p.Rows)}
	if p.Cols < 0 {
		head = append(head, what)
	} else {
		head = append(append(head, top...), "All")
	}
	out := Sheet{Rows: [][]string{head}}
	wide := len(head)
	for i, v := range side {
		at := fmt.Sprintf("%s,$A%d", col(p.Rows), i+2)
		row := []string{v}
		if p.Cols >= 0 {
			for k := range top {
				row = append(row, cell(at, fmt.Sprintf("%s,%s$1", col(p.Cols), colName(k+1))))
			}
		}
		out.Rows = append(out.Rows, append(row, cell(at)))
	}
	last := []string{"All"}
	for k := 1; k < wide; k++ {
		c, n := colName(k), len(side)+1
		switch p.How {
		case "sum", "count":
			last = append(last, fmt.Sprintf("=SUM(%s2:%s%d)", c, c, n))
		case "min", "max":
			last = append(last, fmt.Sprintf("=%s(%s2:%s%d)", strings.ToUpper(p.How), c, c, n))
		default:
			if p.Cols >= 0 && k < wide-1 {
				last = append(last, cell(fmt.Sprintf("%s,%s$1", col(p.Cols), c)))
			} else {
				last = append(last, "=AVERAGE("+col(p.Value)+")")
			}
		}
	}
	out.Rows = append(out.Rows, last)
	out.Dress = []string{"style " + area{0, 0, 0, wide - 1}.String() + " bold", "style " + area{len(side) + 1, 0, len(side) + 1, wide - 1}.String() + " bold", "freeze B2"}
	if p.How == "average" {
		out.Dress = append(out.Dress, "style "+area{1, 1, len(side) + 1, wide - 1}.String()+" format=#,##0.##")
	}
	return out, nil
}
