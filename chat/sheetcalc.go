//go:build !js || !wasm

package chat

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Formulas over whole ranges. The Excel library works out one cell at a time:
// in (D2:D9="x")*C2:C9 it sees only the first row, and it has no FILTER or
// SORT. Formulas that need it are worked out here (own tells which), and what
// they give is put in the workbook for the others. Functions that aren't here
// are the library's, called with plain cells.

// cellVal is what a cell holds: nothing, a number, text, true or false, or an
// error. A part of a formula can also be a function.
type cellVal struct {
	kind byte // 0, 'n', 's', 'b', 'e' or 'f'
	n    float64
	s    string
	day  bool       // the number is a date
	fn   *lambdaVal // for kind 'f'
}

type grid [][]cellVal

func numCell(n float64) cellVal { return cellVal{kind: 'n', n: n} }
func wordly(s string) cellVal   { return cellVal{kind: 's', s: s} }
func truth(b bool) cellVal {
	return cellVal{kind: 'b', n: map[bool]float64{true: 1}[b]}
}
func badCell(s string) cellVal { return cellVal{kind: 'e', s: s} }
func just(v cellVal) grid      { return grid{{v}} }

func (v cellVal) text() string {
	switch v.kind {
	case 'n':
		if v.day {
			return dayText(v.n)
		}
		return strconv.FormatFloat(v.n, 'f', -1, 64)
	case 'b':
		return map[bool]string{true: "TRUE", false: "FALSE"}[v.n != 0]
	}
	return v.s
}

// short is a value as a cell shows it.
func (v cellVal) short() string {
	if v.kind == 'n' && !v.day {
		return rounded(v.n)
	}
	return v.text()
}

func dayFormat(n float64) string {
	if n != math.Floor(n) {
		return "yyyy-mm-dd hh:mm"
	}
	return "yyyy-mm-dd"
}

// plain is a value in words, as & joins them: a date is its number there.
func (v cellVal) plain() string { v.day = false; return v.text() }

func (v cellVal) num() (float64, bool) {
	if v.kind == 's' {
		w := typed(v.s)
		return w.n, w.kind == 'n'
	}
	return v.n, v.kind != 'e' && v.kind != 'f'
}

// fitting is a text, unless it is too long for a cell.
func (v cellVal) fitting() cellVal {
	if len(v.s) > mostText && utf8.RuneCountInString(v.s) > mostText {
		return badCell("#VALUE!")
	}
	return v
}

func (g grid) wide() int {
	if len(g) == 0 {
		return 0
	}
	return len(g[0])
}

// at is a cell of a grid that is stretched to fit another.
func (g grid) at(r, c int) cellVal {
	if len(g) == 1 {
		r = 0
	}
	if r < len(g) && len(g[r]) == 1 {
		c = 0
	}
	if r >= len(g) || c >= len(g[r]) {
		return badCell("#N/A")
	}
	return g[r][c]
}

func dayText(n float64) string {
	t, err := excelize.ExcelDateToTime(n, false)
	if err != nil {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	if n != math.Floor(n) {
		return t.Round(time.Minute).Format("2006-01-02 15:04")
	}
	return t.Format("2006-01-02")
}

var isoDay = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:[ T](\d{2}:\d{2})(?::\d{2})?)?$`)

// dayOf is a date's number in Excel.
func dayOf(s string) (float64, bool) {
	m := isoDay.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	t, err := time.Parse("2006-01-02 15:04", m[1]+" "+cmp.Or(m[2], "00:00"))
	if err != nil || t.Year() < 1901 {
		return 0, false
	}
	d := t.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC))
	return d.Hours() / 24, true
}

// typed reads what was typed in a cell, the way the Excel file gets it.
func typed(v string) cellVal {
	t := strings.TrimSpace(v)
	if v == "" {
		return cellVal{}
	}
	plain := strings.ReplaceAll(t, ",", "")
	if n, ok := dayOf(t); ok {
		return cellVal{kind: 'n', n: n, day: true}
	}
	if m := money.FindStringSubmatch(t); m != nil {
		n, _ := strconv.ParseFloat(m[1]+strings.ReplaceAll(m[3], ",", ""), 64)
		return numCell(n)
	}
	if p, ok := strings.CutSuffix(plain, "%"); ok && isNumber(p) {
		n, _ := strconv.ParseFloat(p, 64)
		return numCell(n / 100)
	}
	if isNumber(plain) && (len(plain) < 2 || plain[0] != '0' || plain[1] == '.') && len(plain) < 16 {
		n, _ := strconv.ParseFloat(plain, 64)
		return numCell(n)
	}
	switch {
	case strings.EqualFold(t, "true"):
		return truth(true)
	case strings.EqualFold(t, "false"):
		return truth(false)
	}
	return wordly(v)
}

// ---- Reading a formula -----------------------------------------------------------------------------

// fnode is part of a formula. Op is a sign, or: # a value, ref, name, call,
// neg, % or {} (rows of Args, each with its own).
type fnode struct {
	op    string
	val   cellVal
	name  string // of a function, a name or a sheet
	in    area   // of a ref; r1 or c1 is -1 for a whole column or row
	multi bool   // more than one cell
	src   string
	args  []*fnode
}

var (
	refForm  = regexp.MustCompile(`^\$?([A-Za-z]{1,3})\$?([1-9]\d{0,6})(?::\$?([A-Za-z]{1,3})\$?([1-9]\d{0,6}))?`)
	colForm  = regexp.MustCompile(`^\$?([A-Za-z]{1,3}):\$?([A-Za-z]{1,3})`)
	trimForm = regexp.MustCompile(`^(\$?[A-Za-z]{1,3}(?:\$?[1-9]\d{0,6})?)(\.:\.|\.:|:\.)(\$?[A-Za-z]{1,3}(?:\$?[1-9]\d{0,6})?)`)
	trimIn   = regexp.MustCompile(`((?:'(?:[^']|'')+'|\b[A-Za-z_][\w.]*)!)?(\$?\b[A-Za-z]{1,3}(?:\$?[1-9]\d{0,6})?)(\.:\.|\.:|:\.)(\$?[A-Za-z]{1,3}(?:\$?[1-9]\d{0,6})?)`)
	nameForm = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*`)
	numForm  = regexp.MustCompile(`^(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)
	tabForm  = regexp.MustCompile(`^(?:'((?:[^']|'')+)'|([\p{L}_][\p{L}\p{N}_.]*))!`)
	errForm  = regexp.MustCompile(`^#(N/A|VALUE!|REF!|DIV/0!|NUM!|NAME\?|NULL!)`)
)

type fparser struct {
	s    string
	at   int
	bad  bool
	deep int
}

var (
	dayCompare   = regexp.MustCompile(`([<>=]\s*)"(\d{4})-(\d{2})-(\d{2})"`)
	dayCriterion = regexp.MustCompile(`([,(]\s*)"(<=|>=|<>|<|>|=)?(\d{4}-\d{2}-\d{2})"`)
	countsIf     = regexp.MustCompile(`(?i)\b(COUNT|SUM|AVERAGE|MAX|MIN)IFS?\(`)
)

// dayCompares makes a date in quotes one that can be compared with a cell's.
func dayCompares(s string) string {
	return dayCompare.ReplaceAllStringFunc(s, func(v string) string {
		m := dayCompare.FindStringSubmatch(v)
		num := func(s string) string { return strings.TrimLeft(s, "0") }
		return m[1] + "DATE(" + m[2] + "," + num(m[3]) + "," + num(m[4]) + ")"
	})
}

// dayCriteria does so for what SUMIFS and the like look for, which Excel
// reads by itself.
func dayCriteria(s string) string {
	if !countsIf.MatchString(s) {
		return s
	}
	return dayCriterion.ReplaceAllStringFunc(s, func(v string) string {
		m := dayCriterion.FindStringSubmatch(v)
		n, ok := dayOf(m[3])
		if !ok {
			return v
		}
		return m[1] + `"` + m[2] + strconv.FormatFloat(n, 'f', -1, 64) + `"`
	})
}

func parseFormula(s string) *fnode {
	p := &fparser{s: dayCriteria(dayCompares(strings.TrimPrefix(strings.TrimSpace(s), "=")))}
	n := p.compare()
	p.space()
	if p.bad || p.at < len(p.s) {
		return nil
	}
	return n
}

func (p *fparser) space() {
	for p.at < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.at]) >= 0 {
		p.at++
	}
}

func (p *fparser) sign(l ...string) string {
	p.space()
	for _, s := range l {
		if strings.HasPrefix(p.s[p.at:], s) {
			p.at += len(s)
			return s
		}
	}
	return ""
}

func (p *fparser) chain(next func() *fnode, signs ...string) *fnode {
	if p.deep++; p.deep > 400 {
		p.bad = true
	}
	defer func() { p.deep-- }()
	if p.bad {
		return &fnode{op: "#"}
	}
	from := p.at
	a := next()
	for !p.bad {
		s := p.sign(signs...)
		if s == "" {
			break
		}
		b := next()
		a = &fnode{op: s, args: []*fnode{a, b}, src: p.s[from:p.at]}
	}
	return a
}

func (p *fparser) compare() *fnode {
	return p.chain(p.join, "<=", ">=", "<>", "<", ">", "=")
}
func (p *fparser) join() *fnode  { return p.chain(p.sum, "&") }
func (p *fparser) sum() *fnode   { return p.chain(p.mul, "+", "-") }
func (p *fparser) mul() *fnode   { return p.chain(p.power, "*", "/") }
func (p *fparser) power() *fnode { return p.chain(p.unary, "^") }

func (p *fparser) unary() *fnode {
	p.space()
	from := p.at
	if s := p.sign("-", "+"); s != "" {
		n := p.unary()
		if s == "+" {
			return n
		}
		return &fnode{op: "neg", args: []*fnode{n}, src: p.s[from:p.at]}
	}
	n := p.primary()
	for !p.bad && (n.op == "call" || n.op == "apply") && p.at < len(p.s) && p.s[p.at] == '(' { // a function that is called at once
		p.at++
		c := &fnode{op: "apply", args: []*fnode{n}}
		p.arguments(c)
		c.src = p.s[from:p.at]
		n = c
	}
	for p.sign("%") != "" {
		n = &fnode{op: "%", args: []*fnode{n}, src: p.s[from:p.at]}
	}
	return n
}

func (p *fparser) primary() *fnode {
	p.space()
	from, rest := p.at, p.s[p.at:]
	done := func(n *fnode) *fnode { n.src = p.s[from:p.at]; return n }
	if rest == "" {
		p.bad = true
		return &fnode{op: "#"}
	}
	switch rest[0] {
	case '(':
		p.at++
		n := p.compare()
		if p.sign(")") == "" {
			p.bad = true
		}
		c := *n // with its brackets
		return done(&c)
	case '"':
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			if rest[i] == '"' {
				if i+1 < len(rest) && rest[i+1] == '"' {
					i++
				} else {
					p.at += i + 1
					return done(&fnode{op: "#", val: wordly(b.String())})
				}
			}
			b.WriteByte(rest[i])
		}
		p.bad = true
		return &fnode{op: "#"}
	case '{':
		p.at++
		out, row := &fnode{op: "{}"}, &fnode{op: "{}"}
		for !p.bad {
			row.args = append(row.args, p.unary())
			switch p.sign(",", ";", "}") {
			case ",":
			case ";":
				out.args, row = append(out.args, row), &fnode{op: "{}"}
			case "}":
				out.args = append(out.args, row)
				return done(out)
			default:
				p.bad = true
			}
		}
		return out
	case '#':
		if m := errForm.FindString(rest); m != "" {
			p.at += len(m)
			return done(&fnode{op: "#", val: badCell(m)})
		}
		p.bad = true
		return &fnode{op: "#"}
	}
	if m := numForm.FindString(rest); m != "" {
		p.at += len(m)
		n, _ := strconv.ParseFloat(m, 64)
		return done(&fnode{op: "#", val: numCell(n)})
	}
	tab := ""
	if m := tabForm.FindStringSubmatch(rest); m != nil {
		tab = cmp.Or(strings.ReplaceAll(m[1], "''", "'"), m[2])
		p.at += len(m[0])
		rest = p.s[p.at:]
	}
	after := func(m string) byte {
		if len(rest) > len(m) {
			return rest[len(m)]
		}
		return 0
	}
	wordy := func(b byte) bool {
		return b == '(' || b == '_' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	if m := trimForm.FindStringSubmatch(rest); m != nil && !wordy(after(m[0])) { // A.:.C is A:C without what is empty around it
		in := &fparser{s: m[1] + ":" + m[3]}
		if n := in.primary(); !in.bad && n.op == "ref" && in.at == len(in.s) {
			p.at += len(m[0])
			how := &fnode{op: "#", val: numCell(map[string]float64{".:": 1, ":.": 2, ".:.": 3}[m[2]])}
			n.name = tab
			return done(&fnode{op: "call", name: "TRIMRANGE", args: []*fnode{n, how, how}})
		}
	}
	if m := refForm.FindStringSubmatch(rest); m != nil && !wordy(after(m[0])) {
		if a, ok := areaOf(strings.ReplaceAll(m[0], "$", "")); ok {
			p.at += len(m[0])
			return done(&fnode{op: "ref", name: tab, in: a, multi: a.r0 != a.r1 || a.c0 != a.c1})
		}
	}
	if m := colForm.FindStringSubmatch(rest); m != nil && !wordy(after(m[0])) {
		a, _ := excelize.ColumnNameToNumber(m[1])
		b, _ := excelize.ColumnNameToNumber(m[2])
		if a > 0 && b >= a && b <= 16384 {
			p.at += len(m[0])
			return done(&fnode{op: "ref", name: tab, in: area{0, a - 1, -1, b - 1}, multi: true})
		}
	}
	m := nameForm.FindString(rest)
	if m == "" || tab != "" {
		p.bad = true
		return &fnode{op: "#"}
	}
	p.at += len(m)
	up := strings.ToUpper(m)
	up = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(up, "_XLFN."), "_XLWS."), "_XLPM.")
	if p.at < len(p.s) && p.s[p.at] == '(' {
		p.at++
		n := &fnode{op: "call", name: up}
		p.arguments(n)
		return done(n)
	}
	switch up {
	case "TRUE", "FALSE":
		return done(&fnode{op: "#", val: truth(up == "TRUE")})
	}
	return done(&fnode{op: "name", name: up})
}

// arguments reads what is in the brackets of a function.
func (p *fparser) arguments(n *fnode) {
	if p.sign(")") != "" {
		return
	}
	for !p.bad {
		if p.space(); p.at < len(p.s) && (p.s[p.at] == ',' || p.s[p.at] == ')') { // left out
			n.args = append(n.args, &fnode{op: "#"})
		} else {
			n.args = append(n.args, p.compare())
		}
		switch p.sign(",", ")") {
		case ",":
		case ")":
			return
		default:
			p.bad = true
		}
	}
}

// ---- Which formulas are ours -----------------------------------------------------------------------

// ownCalls give a range, or are ones that the library has wrong or lacks.
var ownCalls = map[string]func(*sheetCalc, []*fnode, map[string]grid) grid{}

// newerCalls need a mark in an Excel file, or Excel doesn't know them.
var newerCalls = regexp.MustCompile(`(?i)\b(_xlfn\.(?:_xlws\.)?)?(GROUPBY|PIVOTBY|TRIMRANGE|PERCENTOF|WRAPROWS|WRAPCOLS|EXPAND|LAMBDA|MAP|BYROW|BYCOL|REDUCE|SCAN|MAKEARRAY|FILTER|SORT|SORTBY|UNIQUE|SEQUENCE|XLOOKUP|XMATCH|TEXTJOIN|CONCAT|IFS|SWITCH|MAXIFS|MINIFS|LET|VSTACK|HSTACK|TAKE|DROP|CHOOSECOLS|CHOOSEROWS|TOCOL|TOROW|TEXTSPLIT|TEXTBEFORE|TEXTAFTER|REGEXTEST|REGEXEXTRACT|REGEXREPLACE|ISOWEEKNUM|DAYS|STDEV\.S|STDEV\.P|VAR\.S|VAR\.P|RANK\.EQ|RANK\.AVG|PERCENTILE\.INC|QUARTILE\.INC|RANDARRAY|REGEXMATCH|ARRAYFORMULA)\(`)

func init() {
	ownCalls = map[string]func(*sheetCalc, []*fnode, map[string]grid) grid{
		"FILTER": fnFilter, "SORT": fnSort, "SORTBY": fnSortBy, "UNIQUE": fnUnique, "SEQUENCE": fnSequence, "TRANSPOSE": fnTranspose,
		"VSTACK": fnStack, "HSTACK": fnBeside, "TAKE": fnTake, "DROP": fnDrop, "CHOOSECOLS": fnColumns, "CHOOSEROWS": fnRowsOf, "TOCOL": fnToCol, "TOROW": fnToRow,
		"LET": fnLet, "SUMPRODUCT": fnSumProduct, "XMATCH": fnXMatch, "TEXTSPLIT": fnTextSplit, "ARRAYFORMULA": fnSame, "SINGLE": fnSame,
		"WRAPROWS": fnWrap(false), "WRAPCOLS": fnWrap(true), "EXPAND": fnExpand, "MAP": fnMap, "BYROW": fnByRow, "BYCOL": fnByCol, "REDUCE": fnReduce(false), "SCAN": fnReduce(true), "MAKEARRAY": fnMakeArray,
		"MMULT": fnMMult, "FREQUENCY": fnFrequency, "TRIMRANGE": fnTrimRange, "PERCENTOF": fnPercentOf, "GROUPBY": fnGroupBy, "PIVOTBY": fnPivotBy,
		"REGEXMATCH": fnRegex("match"), "REGEXTEST": fnRegex("match"), "REGEXEXTRACT": fnRegex("extract"), "REGEXREPLACE": fnRegex("replace"),
	}
}

// eachCell are functions of single values, which go over a range cell by cell.
var eachCell = strings.Fields("ABS ROUND ROUNDUP ROUNDDOWN INT MOD SQRT EXP LN LOG LOG10 POWER SIGN CEILING FLOOR TRUNC LEN UPPER LOWER PROPER TRIM LEFT RIGHT MID TEXT VALUE SUBSTITUTE REPLACE FIND SEARCH EXACT REPT YEAR MONTH DAY HOUR MINUTE WEEKDAY WEEKNUM ISOWEEKNUM DATE EDATE EOMONTH DATEVALUE DAYS ISNUMBER ISTEXT ISBLANK ISERROR ISNA ISEVEN ISODD NOT N T IF IFERROR IFNA TEXTBEFORE TEXTAFTER CHAR CODE CLEAN")

// spread tells whether a part of a formula comes to more than one cell.
func (n *fnode) spread() bool {
	switch n.op {
	case "ref":
		return n.multi
	case "{}", "apply":
		return true
	case "call":
		if ownCalls[n.name] != nil && !slices.Contains([]string{"PERCENTOF", "SUMPRODUCT", "XMATCH", "REDUCE", "REGEXMATCH", "REGEXTEST", "REGEXEXTRACT", "REGEXREPLACE"}, n.name) {
			return true
		}
		if !slices.Contains(eachCell, n.name) {
			return false
		}
	case "#", "name":
		return false
	}
	return slices.ContainsFunc(n.args, (*fnode).spread)
}

// left tells whether an argument was left out.
func (n *fnode) left(i int) bool {
	return i < len(n.args) && n.args[i].op == "#" && n.args[i].val.kind == 0
}

// own tells whether a formula has to be worked out here.
func (n *fnode) own() bool { return n.ranged(true) || n.odd() }

// odd is for functions of plain values that the library has wrong or lacks.
func (n *fnode) odd() bool {
	if n.op == "call" && (criteriaCalls[n.name] || n.name == "OFFSET" || n.name == "XLOOKUP" && n.left(3) || swells(n.name)) {
		return true
	}
	return slices.ContainsFunc(n.args, (*fnode).odd)
}

// ranged tells whether a formula is one over whole ranges.
func (n *fnode) ranged(top bool) bool {
	if top && n.op == "ref" && n.multi {
		return true
	}
	switch n.op {
	case "#", "ref", "name", "{}":
		return false
	case "apply":
		return true
	case "call":
		if n.name == "LAMBDA" {
			return true
		}
		if f := ownCalls[n.name]; f != nil {
			if n.name != "SUMPRODUCT" || slices.ContainsFunc(n.args, func(a *fnode) bool { return a.op != "ref" }) {
				return true
			}
		}
		if slices.Contains(eachCell, n.name) && n.spread() {
			return true
		}
		if n.name == "XLOOKUP" && len(n.args) > 2 && n.args[1].op == "ref" && n.args[2].op == "ref" { // a whole row of what was found
			in, give := n.args[1].in, n.args[2].in
			if in.c0 == in.c1 && give.c0 != give.c1 || in.r0 == in.r1 && in.c0 != in.c1 && give.r0 != give.r1 {
				return true
			}
		}
		if n.name == "INDEX" && len(n.args) > 2 && slices.ContainsFunc(n.args[1:3], func(a *fnode) bool { return a.op == "#" && a.val.n == 0 }) {
			return true
		}
	default:
		if n.spread() {
			return true
		}
	}
	return slices.ContainsFunc(n.args, func(a *fnode) bool { return a.ranged(false) })
}

// ---- Working out -----------------------------------------------------------------------------------

type sheetCalc struct {
	l     []Sheet
	f     *excelize.File
	got   map[[3]int]cellVal // what the formulas here gave, and what spilled from them
	from  map[[3]int]area    // how far each reaches
	days  map[[3]int]int     // 1 for a cell that is a date, 2 for one that isn't, 3 while finding out
	trees map[[3]int]*fnode
	calls int
	deep  int // functions that call each other
	spare bool
	now   [3]int              // the formula that is being worked out
	moves map[[2]int]int      // how often a column of a sheet changed
	reads map[string]readGrid // ranges as they were read
	lib   map[string]cellVal  // what the library gave this round, by formula or cell
	flat  map[[3]int]cellVal  // cells that hold no formula
	until time.Time           // when it has taken long enough
	dead  bool                // the library is still at something
	big   int                 // the cells of the big grids of this formula
}

type readGrid struct {
	g     grid
	moves int
}

const spareSheet = "zz spare"

func newCalc(l []Sheet, f *excelize.File) *sheetCalc {
	l, _ = isoDays(l)
	k := &sheetCalc{l: l, f: f, got: map[[3]int]cellVal{}, from: map[[3]int]area{}, days: map[[3]int]int{}, trees: map[[3]int]*fnode{},
		moves: map[[2]int]int{}, flat: map[[3]int]cellVal{}}
	k.forget()
	for i, s := range l {
		for r, row := range s.Rows {
			for c, v := range row {
				if v = strings.TrimSpace(v); strings.HasPrefix(v, "=") && len(v) > 1 && len(v) < 8000 {
					n := parseFormula(v)
					if n == nil {
						continue
					}
					k.trees[[3]int{i, r, c}] = n
					if n.reworded() && !n.own() {
						var b strings.Builder
						n.write(&b, "")
						at, _ := excelize.CoordinatesToCellName(c+1, r+1)
						_ = f.SetCellFormula(f.GetSheetName(i), at, b.String())
					}
				}
			}
		}
	}
	return k
}

// run works out the formulas that are ours, in rounds, since one can rest on
// another.
func (k *sheetCalc) run() {
	mine := k.order()
	k.until = time.Now().Add(longestCalc)
	for round := 0; round < 5 && len(mine) > 0; round++ {
		moved := false
		k.forget()
		for _, at := range mine {
			k.now = at
			g := k.alone(func() grid { return k.eval(k.trees[at], at[0], nil) })
			if len(g) == 0 || g.wide() == 0 || slices.ContainsFunc(g, func(r []cellVal) bool { return slices.ContainsFunc(r, func(v cellVal) bool { return v.kind == 'f' }) }) {
				g = just(badCell("#CALC!"))
			}
			moved = k.spill(at, g) || moved
		}
		if !moved {
			break
		}
	}
	if k.spare && !k.dead {
		_ = k.f.DeleteSheet(spareSheet)
	}
}

const longestCalc = 20 * time.Second

func (k *sheetCalc) forget() { k.reads, k.lib = map[string]readGrid{}, map[string]cellVal{} }

// order is the formulas that are ours, those that others rest on first.
func (k *sheetCalc) order() (mine [][3]int) {
	all := slices.SortedFunc(maps.Keys(k.trees), func(a, b [3]int) int { return slices.Compare(a[:], b[:]) })
	rows := map[[2]int][]int{} // of the formulas, by sheet and column
	for _, at := range all {
		rows[[2]int{at[0], at[2]}] = append(rows[[2]int{at[0], at[2]}], at[1])
	}
	seen, been := map[[3]int]bool{}, map[[4]int]bool{}
	var visit func(at [3]int, deep int)
	var look func(n *fnode, here, deep int)
	look = func(n *fnode, here, deep int) {
		if n.op == "ref" {
			s := k.sheet(n.name, here)
			for c := n.in.c0; s >= 0 && c <= n.in.c1 && c < mostCols; c++ {
				l, key := rows[[2]int{s, c}], [4]int{s, c, n.in.r0, n.in.r1}
				if len(l) == 0 || n.multi && been[key] {
					continue
				}
				been[key] = n.multi
				for i, _ := slices.BinarySearch(l, n.in.r0); i < len(l) && (n.in.r1 < 0 || l[i] <= n.in.r1); i++ {
					visit([3]int{s, l[i], c}, deep+1)
				}
			}
		}
		for _, a := range n.args {
			look(a, here, deep)
		}
	}
	visit = func(at [3]int, deep int) {
		if seen[at] || deep > 5000 {
			return
		}
		seen[at] = true
		n := k.trees[at]
		look(n, at[0], deep)
		if n.own() {
			mine = append(mine, at)
		}
	}
	for _, at := range all {
		visit(at, 0)
	}
	return
}

func (k *sheetCalc) spill(at [3]int, g grid) (moved bool) {
	h, w := min(len(g), mostSpill), min(g.wide(), mostCols)
	taken := false
	for r := range h {
		for c := range w {
			if r+c > 0 {
				to := [3]int{at[0], at[1] + r, at[2] + c}
				_, theirs := k.got[to]
				if a, ok := k.from[at]; ok && a.has(to[1], to[2]) {
					theirs = false
				}
				if theirs || strings.TrimSpace(k.l[at[0]].at(to[1], to[2])) != "" {
					taken = true
				}
			}
		}
	}
	if taken {
		g, h, w = just(badCell("#SPILL!")), 1, 1
	}
	old, had := k.from[at]
	now := area{at[1], at[2], at[1] + h - 1, at[2] + w - 1}
	if had && old != now {
		moved = true
		for r := old.r0; r <= old.r1; r++ {
			for c := old.c0; c <= old.c1; c++ {
				if !now.has(r, c) {
					delete(k.got, [3]int{at[0], r, c})
					k.set(at[0], r, c, cellVal{})
				}
			}
		}
	}
	k.from[at] = now
	for r := range h {
		for c := range w {
			to, v := [3]int{at[0], at[1] + r, at[2] + c}, cellVal{}
			if c < len(g[r]) {
				v = g[r][c]
			}
			if v.kind == 0 && r+c == 0 && h*w == 1 {
				v = numCell(0)
			}
			if was, ok := k.got[to]; !ok || was != v {
				moved = true
				k.got[to] = v
				k.set(at[0], to[1], to[2], v)
			}
		}
	}
	return moved
}

const mostSpill = 5000

func (k *sheetCalc) set(sheet, r, c int, v cellVal) {
	k.moves[[2]int{sheet, c}]++
	at, err := excelize.CoordinatesToCellName(c+1, r+1)
	if err != nil {
		return
	}
	k.put(k.f.GetSheetName(sheet), at, v)
}

func (k *sheetCalc) put(sheet, at string, v cellVal) {
	switch v.kind {
	case 0:
		_ = k.f.SetCellValue(sheet, at, nil)
	case 'n':
		_ = k.f.SetCellFloat(sheet, at, v.n, -1, 64)
	case 'b':
		_ = k.f.SetCellBool(sheet, at, v.n != 0)
	default:
		_ = k.f.SetCellStr(sheet, at, v.s)
	}
}

// result reads what the library worked out.
func result(got string, err error) cellVal {
	if strings.HasPrefix(got, "#") && errForm.MatchString(got) {
		return badCell(got)
	}
	if err != nil {
		return badCell("#ERROR")
	}
	switch got {
	case "TRUE", "FALSE":
		return truth(got == "TRUE")
	case "":
		return wordly("")
	}
	if n, err := strconv.ParseFloat(got, 64); err == nil && isNumber(got) {
		return numCell(n)
	}
	return wordly(got)
}

func (k *sheetCalc) sheet(name string, here int) int {
	if name == "" {
		return here
	}
	return slices.IndexFunc(k.l, func(s Sheet) bool {
		return strings.EqualFold(safeSheet(s.Name), name) || strings.EqualFold(s.Name, name)
	})
}

func (k *sheetCalc) cell(sheet, r, c int) cellVal {
	at := [3]int{sheet, r, c}
	if v, ok := k.got[at]; ok {
		return v
	}
	if v, ok := k.flat[at]; ok {
		return v
	}
	raw := k.l[sheet].at(r, c)
	if t := strings.TrimSpace(raw); strings.HasPrefix(t, "=") && len(t) > 1 {
		if n := k.trees[at]; n != nil && n.own() {
			return numCell(0) // its turn comes
		}
		name, _ := excelize.CoordinatesToCellName(c+1, r+1)
		tab := k.f.GetSheetName(sheet)
		if v, ok := k.lib[tab+"!"+name]; ok {
			return v
		}
		got, err := k.ask(tab, name, excelize.Options{RawCellValue: true})
		v := result(got, err)
		v.day = v.kind == 'n' && k.isDay(sheet, r, c)
		k.lib[tab+"!"+name] = v
		return v
	}
	v := typed(raw)
	k.flat[at] = v
	return v
}

func (k *sheetCalc) used(sheet int) (rows, cols int) {
	rows = len(k.l[sheet].Rows)
	for _, r := range k.l[sheet].Rows {
		cols = max(cols, len(r))
	}
	for at := range k.got {
		if at[0] == sheet {
			rows, cols = max(rows, at[1]+1), max(cols, at[2]+1)
		}
	}
	return
}

func (k *sheetCalc) read(n *fnode, here int) grid {
	s := k.sheet(n.name, here)
	if s < 0 {
		return just(badCell("#REF!"))
	}
	a := n.in
	rows, _ := k.used(s)
	if a.r1 < 0 || a.r1 >= rows && n.multi && a.r1-a.r0 > 1000 {
		a.r1 = max(rows-1, a.r0)
	}
	if _, cols := k.used(s); n.multi && a.c1 >= cols && a.c1-a.c0 > mostCols {
		a.c1 = max(cols-1, a.c0)
	}
	room(a.r1-a.r0+1, a.c1-a.c0+1)
	key, moves := fmt.Sprint(s, a), 0
	for c := a.c0; c <= a.c1; c++ {
		moves += k.moves[[2]int{s, c}]
	}
	if was, ok := k.reads[key]; ok && was.moves == moves {
		return was.g
	}
	out := make(grid, a.r1-a.r0+1)
	for r := range out {
		out[r] = make([]cellVal, a.c1-a.c0+1)
		for c := range out[r] {
			out[r][c] = k.cell(s, a.r0+r, a.c0+c)
		}
	}
	if n.multi {
		k.reads[key] = readGrid{out, moves}
	}
	return out
}

func (k *sheetCalc) eval(n *fnode, here int, names map[string]grid) grid {
	if k.late() {
		panic(calcStop("#CALC!"))
	}
	g := k.worth(n, here, names)
	if size := len(g) * g.wide(); size > bigGrid && n.op != "ref" && n.op != "name" {
		if k.big += size; k.big > mostWork {
			panic(calcStop("#CALC!"))
		}
	}
	return g
}

func (k *sheetCalc) worth(n *fnode, here int, names map[string]grid) grid {
	switch n.op {
	case "#":
		return just(n.val)
	case "ref":
		if g, ok := names[strings.ToUpper(n.src)]; ok { // LET can call something x1
			return g
		}
		return k.read(n, here)
	case "name":
		if g, ok := names[n.name]; ok {
			return g
		}
		return just(badCell("#NAME?"))
	case "{}":
		var out grid
		for _, r := range n.args {
			var row []cellVal
			for _, v := range r.args {
				row = append(row, k.eval(v, here, names).at(0, 0))
			}
			out = append(out, row)
		}
		return out
	case "neg":
		return each(func(v ...cellVal) cellVal { return sums("-", numCell(0), v[0]) }, k.eval(n.args[0], here, names))
	case "%":
		return each(func(v ...cellVal) cellVal { return sums("/", v[0], numCell(100)) }, k.eval(n.args[0], here, names))
	case "apply":
		g := k.eval(n.args[0], here, names)
		f := g.asFunction()
		if f == nil {
			if v, bad := g.bad(); bad {
				return just(v)
			}
			return just(badCell("#VALUE!"))
		}
		return k.apply(f, k.evalAll(n.args[1:], here, names), here)
	case "call":
		if n.name == "LAMBDA" {
			return lambdaOf(n, names)
		}
		if f := names[n.name].asFunction(); f != nil {
			return k.apply(f, k.evalAll(n.args, here, names), here)
		}
		return k.call(n, here, names)
	}
	return each(func(v ...cellVal) cellVal { return sums(n.op, v[0], v[1]) }, k.eval(n.args[0], here, names), k.eval(n.args[1], here, names))
}

func (k *sheetCalc) evalAll(l []*fnode, here int, names map[string]grid) []grid {
	out := make([]grid, len(l))
	for i, a := range l {
		out[i] = k.eval(a, here, names)
	}
	return out
}

// each does the same to every cell of ranges that lie on each other.
func each(fn func(v ...cellVal) cellVal, l ...grid) grid {
	h, w := 1, 1
	for _, g := range l {
		h, w = max(h, len(g)), max(w, g.wide())
	}
	room(h, w)
	out := make(grid, h)
	args := make([]cellVal, len(l))
	for r := range out {
		out[r] = make([]cellVal, w)
		for c := range out[r] {
			for i, g := range l {
				args[i] = g.at(r, c)
			}
			out[r][c] = fn(args...)
		}
	}
	return out
}

func sums(op string, a, b cellVal) cellVal {
	if a.kind == 'e' {
		return a
	}
	if b.kind == 'e' {
		return b
	}
	if op == "&" {
		return wordly(a.plain() + b.plain()).fitting()
	}
	if strings.ContainsAny(op, "<>=") {
		d := compareCells(a, b)
		switch op {
		case "=":
			return truth(d == 0)
		case "<>":
			return truth(d != 0)
		case "<":
			return truth(d < 0)
		case ">":
			return truth(d > 0)
		case "<=":
			return truth(d <= 0)
		}
		return truth(d >= 0)
	}
	x, ok := a.num()
	y, ok2 := b.num()
	if !ok || !ok2 {
		return badCell("#VALUE!")
	}
	v := numCell(0)
	switch op {
	case "+":
		v.n, v.day = x+y, a.day != b.day
	case "-":
		v.n, v.day = x-y, a.day && !b.day
	case "*":
		v.n = x * y
	case "/":
		if y == 0 {
			return badCell("#DIV/0!")
		}
		v.n = x / y
	case "^":
		v.n = math.Pow(x, y)
	}
	if math.IsNaN(v.n) || math.IsInf(v.n, 0) {
		return badCell("#NUM!")
	}
	return v
}

// compareCells orders as Excel does: numbers, words, then true and false.
func compareCells(a, b cellVal) int {
	empty := func(v, o cellVal) cellVal {
		if v.kind == 0 {
			if o.kind == 's' {
				return wordly("")
			}
			return cellVal{kind: cmp.Or(o.kind, 'n')}
		}
		return v
	}
	a, b = empty(a, b), empty(b, a)
	if a.kind == 's' && b.kind == 'n' { // a date in quotes
		if n, ok := dayOf(a.s); ok && b.day {
			a = numCell(n)
		}
	} else if b.kind == 's' && a.kind == 'n' {
		if n, ok := dayOf(b.s); ok && a.day {
			b = numCell(n)
		}
	}
	rank := map[byte]int{'n': 1, 's': 2, 'b': 3, 'e': 4}
	if d := cmp.Compare(rank[a.kind], rank[b.kind]); d != 0 {
		return d
	}
	if a.kind == 's' || a.kind == 'e' {
		return strings.Compare(strings.ToLower(a.s), strings.ToLower(b.s))
	}
	return cmp.Compare(a.n, b.n)
}

const mostCalls = 200_000

func (k *sheetCalc) call(n *fnode, here int, names map[string]grid) grid {
	if criteriaCalls[n.name] {
		return k.byCriteria(n, here, names)
	}
	if f := ownCalls[n.name]; f != nil {
		return f(k, append([]*fnode{{op: "#", val: numCell(float64(here))}}, n.args...), names)
	}
	args := make([]grid, len(n.args))
	eval := func(i int) grid {
		if args[i] == nil {
			args[i] = k.eval(n.args[i], here, names)
		}
		return args[i]
	}
	switch n.name {
	case "ROW", "COLUMN":
		a := area{k.now[1], k.now[2], k.now[1], k.now[2]}
		if len(n.args) > 0 {
			if n.args[0].op != "ref" || n.args[0].in.r1 < 0 {
				break
			}
			a = n.args[0].in
		}
		room(a.r1-a.r0+1, a.c1-a.c0+1)
		if n.name == "ROW" {
			out := make(grid, a.r1-a.r0+1)
			for r := range out {
				out[r] = []cellVal{numCell(float64(a.r0 + r + 1))}
			}
			return out
		}
		out := make([]cellVal, a.c1-a.c0+1)
		for c := range out {
			out[c] = numCell(float64(a.c0 + c + 1))
		}
		return grid{out}
	case "INDIRECT":
		if len(n.args) != 1 {
			break
		}
		v := eval(0).at(0, 0)
		if to := parseFormula(v.text()); v.kind == 's' && to != nil && to.op == "ref" {
			return k.read(to, here)
		}
		return just(badCell("#REF!"))
	case "OFFSET":
		if len(n.args) < 3 || n.args[0].op != "ref" || n.args[0].in.r1 < 0 {
			return just(badCell("#VALUE!"))
		}
		at := func(i, def int) int { return arg(k, n, i, here, names, float64(def)) }
		a := n.args[0].in
		h, w := at(3, a.r1-a.r0+1), at(4, a.c1-a.c0+1)
		a.r0, a.c0 = a.r0+at(1, 0), a.c0+at(2, 0)
		if h < 0 {
			a.r0, h = a.r0+h+1, -h
		}
		if w < 0 {
			a.c0, w = a.c0+w+1, -w
		}
		if a.r0 < 0 || a.c0 < 0 || h == 0 || w == 0 || a.r0+h > 1<<20 || a.c0+w > 16384 {
			return just(badCell("#REF!"))
		}
		a.r1, a.c1 = a.r0+h-1, a.c0+w-1
		return k.read(&fnode{op: "ref", name: n.args[0].name, in: a, multi: h*w > 1}, here)
	case "AND", "OR":
		found := 0
		for i := range n.args {
			for _, v := range slices.Concat(eval(i)...) {
				if v.kind == 'e' {
					return just(v)
				}
				if v.kind == 'n' || v.kind == 'b' {
					found |= 1
					if (v.n != 0) == (n.name == "OR") {
						found |= 2
					}
				}
			}
		}
		if found == 0 {
			return just(badCell("#VALUE!"))
		}
		return just(truth((found&2 != 0) == (n.name == "OR")))
	case "IFS", "SWITCH", "CHOOSE":
		if n.spread() || slices.ContainsFunc(n.args, (*fnode).spread) {
			break
		}
		first := func(i int) cellVal { return eval(i).at(0, 0) }
		switch {
		case n.name == "IFS":
			for i := 0; i+1 < len(n.args); i += 2 {
				v := first(i)
				if v.kind == 'e' {
					return just(v)
				}
				if x, ok := v.num(); !ok {
					return just(badCell("#VALUE!"))
				} else if x != 0 {
					return eval(i + 1)
				}
			}
			return just(badCell("#N/A"))
		case len(n.args) < 2 || first(0).kind == 'e':
			return eval(0)
		case n.name == "CHOOSE":
			if x, ok := first(0).num(); ok && x >= 1 && int(x) < len(n.args) {
				return eval(int(x))
			}
			return just(badCell("#VALUE!"))
		}
		i := 1
		for ; i+1 < len(n.args); i += 2 {
			if compareCells(first(0), first(i)) == 0 {
				return eval(i + 1)
			}
		}
		if i < len(n.args) {
			return eval(i)
		}
		return just(badCell("#N/A"))
	case "IF":
		if len(n.args) < 2 {
			break
		}
		g := eval(0)
		pick := func(i int, or cellVal) grid {
			if n.left(i) {
				return just(numCell(0))
			}
			if i < len(n.args) {
				return eval(i)
			}
			return just(or)
		}
		if len(g) == 1 && g.wide() == 1 {
			if v := g[0][0]; v.kind == 'e' {
				return g
			} else if x, ok := v.num(); !ok {
				return just(badCell("#VALUE!"))
			} else if x != 0 {
				return pick(1, truth(true))
			}
			return pick(2, truth(false))
		}
		return each(func(v ...cellVal) cellVal {
			if v[0].kind == 'e' {
				return v[0]
			}
			if x, _ := v[0].num(); x != 0 {
				return v[1]
			}
			return v[2]
		}, g, pick(1, truth(true)), pick(2, truth(false)))
	case "IFERROR", "IFNA":
		if len(n.args) != 2 {
			break
		}
		return each(func(v ...cellVal) cellVal {
			if v[0].kind == 'e' && (n.name == "IFERROR" || v[0].s == "#N/A") {
				return v[1]
			}
			return v[0]
		}, eval(0), eval(1))
	case "ISNUMBER", "ISERROR", "ISBLANK", "ISTEXT":
		if len(n.args) != 1 {
			break
		}
		return each(func(v ...cellVal) cellVal {
			return truth(v[0].kind == map[string]byte{"ISNUMBER": 'n', "ISERROR": 'e', "ISBLANK": 0, "ISTEXT": 's'}[n.name])
		}, eval(0))
	case "ROWS", "COLUMNS":
		if len(n.args) != 1 {
			break
		}
		if n.name == "ROWS" {
			return just(numCell(float64(len(eval(0)))))
		}
		return just(numCell(float64(eval(0).wide())))
	case "INDEX": // of a row or a column, which is a range again
		if len(n.args) < 2 {
			break
		}
		g, r, c := eval(0), 0, 0
		if v, ok := eval(1).at(0, 0).num(); ok {
			r = int(v)
		}
		if len(n.args) > 2 {
			v, _ := eval(2).at(0, 0).num()
			c = int(v)
		} else if len(g) == 1 {
			r, c = 1, r
		}
		if v := eval(1).at(0, 0); v.kind == 'e' {
			return just(v)
		}
		if r < 0 || c < 0 || r > len(g) || c > g.wide() {
			return just(badCell("#REF!"))
		}
		if r > 0 {
			g = grid{g[r-1]}
		}
		if c > 0 {
			out := make(grid, len(g))
			for i := range g {
				out[i] = []cellVal{g[i][c-1]}
			}
			g = out
		}
		return g
	case "XLOOKUP":
		if len(n.args) < 3 {
			break
		}
		in, give := eval(1), eval(2)
		return eachRow(eval(0), func(v cellVal) []cellVal {
			i := k.find(v, in, arg(k, n, 4, here, names, 0), arg(k, n, 5, here, names, 1))
			if i < 0 {
				if len(n.args) > 3 && n.args[3].src != "" {
					return []cellVal{eval(3).at(0, 0)}
				}
				return []cellVal{badCell("#N/A")}
			}
			if len(in) == 1 && in.wide() > 1 {
				out := []cellVal{}
				for r := range give {
					out = append(out, give.at(r, i))
				}
				return out
			}
			if i >= len(give) {
				return []cellVal{badCell("#VALUE!")}
			}
			return give[i]
		})
	}
	if v, ok := k.whole(n, here, names); ok {
		return just(v)
	}
	wide := false
	for i := range n.args {
		g := eval(i)
		wide = wide || len(g) > 1 || g.wide() > 1
		if len(g) == 0 {
			return just(badCell("#CALC!"))
		}
	}
	if wide && slices.Contains(eachCell, n.name) {
		return each(func(v ...cellVal) cellVal {
			l := make([]grid, len(v))
			for i := range v {
				l[i] = just(v[i])
			}
			return k.library(n, l, nil)
		}, args...)
	}
	return just(k.library(n, args, n.args))
}

func eachRow(g grid, fn func(cellVal) []cellVal) grid {
	var out grid
	for _, r := range g {
		if len(g) == 1 && len(r) > 1 { // values side by side give columns
			row := []cellVal{}
			for _, v := range r {
				row = append(row, fn(v)[0])
			}
			return grid{row}
		}
		out = append(out, fn(r[0]))
	}
	return out
}

func arg(k *sheetCalc, n *fnode, i, here int, names map[string]grid, def float64) int {
	if i < len(n.args) && (n.args[i].op != "#" || n.args[i].val.kind != 0) {
		if v, ok := k.eval(n.args[i], here, names).at(0, 0).num(); ok {
			return int(v)
		}
	}
	return int(def)
}

// may tells whether the library can be asked once more, and makes room for it.
func (k *sheetCalc) may() bool {
	if k.calls++; k.calls > mostCalls || k.late() {
		return false
	}
	if !k.spare {
		if _, err := k.f.NewSheet(spareSheet); err != nil {
			return false
		}
		k.spare = true
	}
	return true
}

// whole has the library work out a part of a formula that is all its own, and
// remembers what came of it.
func (k *sheetCalc) whole(n *fnode, here int, names map[string]grid) (v cellVal, ok bool) {
	if len(names) > 0 || n.spread() || n.ranged(false) || n.odd() || !n.fixed() || slices.ContainsFunc(n.args, (*fnode).spread) && slices.Contains(eachCell, n.name) {
		return
	}
	var b strings.Builder
	n.write(&b, k.f.GetSheetName(here))
	if v, ok = k.lib[b.String()]; ok {
		return
	}
	if !k.may() {
		return badCell("#CALC!"), true
	}
	if err := k.f.SetCellFormula(spareSheet, "A1", b.String()); err != nil {
		return badCell("#ERROR"), true
	}
	v = result(k.ask(spareSheet, "A1", excelize.Options{RawCellValue: true}))
	v.day = v.kind == 'n' && k.dayIn(n, here)
	k.lib[b.String()] = v
	return v, true
}

// fixed tells whether a formula gives the same in any cell, and has no names.
func (n *fnode) fixed() bool {
	if n.op == "name" || n.op == "call" && slices.Contains([]string{"ROW", "COLUMN", "CELL", "FORMULATEXT", "ISFORMULA", "SHEET", "INDIRECT", "RAND", "RANDBETWEEN"}, n.name) {
		return false
	}
	return !slices.ContainsFunc(n.args, func(a *fnode) bool { return !a.fixed() })
}

// write is a formula again, for the library: tab is the sheet of what names
// none. The library takes an empty cell to differ from "", and reads an
// argument that was left out of IF as one that isn't there, so both are put in
// other words.
func (n *fnode) write(b *strings.Builder, tab string) {
	list := func(l []*fnode, by string) {
		for i, a := range l {
			if i > 0 {
				b.WriteString(by)
			}
			a.write(b, tab)
		}
	}
	switch n.op {
	case "#":
		switch n.val.kind {
		case 's':
			b.WriteString(`"` + strings.ReplaceAll(n.val.s, `"`, `""`) + `"`)
		default:
			b.WriteString(n.val.plain())
		}
	case "ref":
		if n.name == "" && tab != "" {
			b.WriteString("'" + strings.ReplaceAll(tab, "'", "''") + "'!")
		}
		b.WriteString(strings.Trim(n.src, " ()"))
	case "name":
		b.WriteString(n.name)
	case "{}":
		b.WriteByte('{')
		for i, r := range n.args {
			if i > 0 {
				b.WriteByte(';')
			}
			list(r.args, ",")
		}
		b.WriteByte('}')
	case "neg":
		b.WriteString("(-")
		list(n.args, "")
		b.WriteByte(')')
	case "%":
		b.WriteByte('(')
		list(n.args, "")
		b.WriteString("%)")
	case "call":
		b.WriteString(n.name + "(")
		for i, a := range n.args {
			if i > 0 {
				b.WriteByte(',')
			}
			if n.left(i) && i > 0 && slices.Contains([]string{"IF", "IFERROR", "IFNA"}, n.name) {
				b.WriteByte('0')
				continue
			}
			if n.left(i) && i == 1 && n.name == "TEXTJOIN" {
				b.WriteString("FALSE")
				continue
			}
			a.write(b, tab)
		}
		b.WriteByte(')')
	default:
		x, y := n.args[0], n.args[1]
		if n.op == "=" || n.op == "<>" {
			if x.nothing() {
				x, y = y, x
			}
			if y.nothing() && !x.spread() {
				b.WriteString("(LEN(")
				x.write(b, tab)
				b.WriteString(")" + map[string]string{"=": "=0)", "<>": ">0)"}[n.op])
				return
			}
		}
		b.WriteByte('(')
		x.write(b, tab)
		b.WriteString(n.op)
		y.write(b, tab)
		b.WriteByte(')')
	}
}

// nothing is "".
func (n *fnode) nothing() bool { return n.op == "#" && n.val.kind == 's' && n.val.s == "" }

// reworded tells whether write puts part of a formula in other words.
func (n *fnode) reworded() bool {
	switch n.op {
	case "=", "<>":
		if n.args[0].nothing() || n.args[1].nothing() {
			return true
		}
	case "call":
		if slices.Contains([]string{"IF", "IFERROR", "IFNA", "TEXTJOIN"}, n.name) && (n.left(1) || n.left(2)) {
			return true
		}
	}
	return slices.ContainsFunc(n.args, (*fnode).reworded)
}

// passErrors are functions that give an error if one of their cells holds one.
var passErrors = strings.Fields("SUM AVERAGE MIN MAX MEDIAN PRODUCT SUMSQ GEOMEAN HARMEAN STDEV STDEV.S STDEV.P STDEVP VAR VAR.S VAR.P VARP LARGE SMALL PERCENTILE PERCENTILE.INC PERCENTILE.EXC QUARTILE QUARTILE.INC QUARTILE.EXC MODE MODE.SNGL TEXTJOIN CONCAT CONCATENATE")

// library has the Excel library work a function out. What isn't a plain range
// is laid out in a spare sheet for it.
func (k *sheetCalc) library(n *fnode, args []grid, src []*fnode) cellVal {
	if tooMuch(n.name, args) {
		return badCell("#NUM!")
	}
	if !k.may() {
		return badCell("#CALC!")
	}
	day := false
	var parts []string
	col := 2
	for i, g := range args {
		if src != nil && src[i].op == "ref" && src[i].name != "" {
			parts = append(parts, src[i].src)
			day = day || g[0][0].day
			continue
		}
		if len(g) == 1 && g.wide() == 1 {
			switch v := g[0][0]; {
			case v.kind == 0 && n.name == "TEXTJOIN" && i == 1:
				parts = append(parts, "FALSE")
			case v.kind == 0:
				parts = append(parts, "")
			case v.kind == 'e':
				if n.name != "ERROR.TYPE" && n.name != "ISNA" {
					return v
				}
				parts = append(parts, v.s)
			case v.kind == 's':
				parts = append(parts, `"`+strings.ReplaceAll(v.s, `"`, `""`)+`"`)
			default:
				day = day || v.day
				parts = append(parts, v.plain())
			}
			continue
		}
		a, _ := excelize.CoordinatesToCellName(col, 1)
		for r := range g {
			for c, v := range g[r] {
				if v.kind == 'e' && slices.Contains(passErrors, n.name) {
					return v
				}
				at, _ := excelize.CoordinatesToCellName(col+c, r+1)
				k.put(spareSheet, at, v)
				day = day || v.day
			}
		}
		col += g.wide()
		b, _ := excelize.CoordinatesToCellName(col-1, len(g))
		parts = append(parts, a+":"+b)
	}
	if err := k.f.SetCellFormula(spareSheet, "A1", n.name+"("+strings.Join(parts, ",")+")"); err != nil {
		return badCell("#ERROR")
	}
	got, err := k.ask(spareSheet, "A1", excelize.Options{RawCellValue: true})
	v := result(got, err)
	v.day = v.kind == 'n' && (slices.Contains(dayCalls, n.name) || day && slices.Contains([]string{"MIN", "MAX", "LARGE", "SMALL", "MEDIAN"}, n.name))
	return v
}

// ---- In an Excel file ------------------------------------------------------------------------------

// forExcel marks a workbook's formulas for Excel: those that fill more cells
// than their own, the functions that are newer than its file format, and
// dates.
func forExcel(f *excelize.File, l []Sheet) error {
	g, err := workbook(l)
	if err != nil {
		return err
	}
	defer g.Close()
	l, _ = isoDays(l)
	k := newCalc(l, g)
	k.run()
	day := map[string]int{}
	for at, n := range k.trees {
		name, cell := f.GetSheetName(at[0]), area{at[1], at[2], at[1], at[2]}.String()
		src := dayCompares(strings.TrimPrefix(strings.TrimSpace(l[at[0]].at(at[1], at[2])), "="))
		var opts []excelize.FormulaOpts
		if a, ok := k.from[at]; ok && !(n.op == "call" && n.name == "SUMPRODUCT") && (n.ranged(true) || a.r0 != a.r1 || a.c0 != a.c1) {
			r := a.String()
			if !strings.Contains(r, ":") {
				r += ":" + r
			}
			opts = []excelize.FormulaOpts{{Type: new(excelize.STCellFormulaTypeArray), Ref: &r}}
		}
		if err := f.SetCellFormula(name, cell, newerNames(src, n), opts...); err != nil {
			return err
		}
		if k.isDay(at[0], at[1], at[2]) {
			format := "yyyy-mm-dd"
			if n.name == "NOW" {
				format = "yyyy-mm-dd hh:mm"
			}
			id, ok := day[format]
			if !ok {
				if id, err = f.NewStyle(&excelize.Style{CustomNumFmt: &format}); err != nil {
					return err
				}
				day[format] = id
			}
			end := cell
			if a, ok := k.from[at]; ok {
				_, end, _ = strings.Cut(area{a.r0, a.c0, a.r1, a.c1}.String(), ":")
				end = cmp.Or(end, cell)
			}
			if err := f.SetCellStyle(name, cell, end, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func newerNames(src string, n *fnode) string {
	var vars []string
	var look func(*fnode)
	look = func(n *fnode) {
		if n.op == "call" && n.name == "LET" {
			for i := 0; i+1 < len(n.args); i += 2 {
				vars = append(vars, regexp.QuoteMeta(n.args[i].src))
			}
		}
		if n.op == "call" && n.name == "LAMBDA" {
			for _, a := range n.args[:max(len(n.args)-1, 0)] {
				vars = append(vars, regexp.QuoteMeta(a.src))
			}
		}
		for _, a := range n.args {
			look(a)
		}
	}
	look(n)
	parts := strings.Split(src, `"`)
	for i := 0; i < len(parts); i += 2 { // the others are in quotes
		p := trimIn.ReplaceAllStringFunc(parts[i], func(s string) string {
			m := trimIn.FindStringSubmatch(s)
			return "_xlfn._TRO_" + map[string]string{".:": "LEADING", ":.": "TRAILING", ".:.": "ALL"}[m[3]] + "(" + m[1] + m[2] + ":" + m[4] + ")"
		})
		p = newerCalls.ReplaceAllStringFunc(p, func(s string) string {
			m := newerCalls.FindStringSubmatch(s)
			name := strings.ToUpper(m[2])
			switch name {
			case "FILTER", "SORT":
				return "_xlfn._xlws." + name + "("
			case "REGEXMATCH":
				name = "REGEXTEST"
			case "ARRAYFORMULA":
				return "("
			}
			return "_xlfn." + name + "("
		})
		if len(vars) > 0 {
			p = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_.])(`+strings.Join(vars, "|")+`)($|[^A-Za-z0-9_.(])`).ReplaceAllString(p, "${1}_xlpm.$2$3")
			p = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_.])(`+strings.Join(vars, "|")+`)($|[^A-Za-z0-9_.(])`).ReplaceAllString(p, "${1}_xlpm.$2$3") // two that share a sign between them
		}
		parts[i] = p
	}
	return strings.Join(parts, `"`)
}

// ---- Dates ----------------------------------------------------------------------------------------

var dayCalls = []string{"DATE", "TODAY", "NOW", "EDATE", "EOMONTH", "WORKDAY", "WORKDAY.INTL", "DATEVALUE"}

// isDay tells whether a cell is a date, which decides how it is shown.
func (k *sheetCalc) isDay(sheet, r, c int) bool {
	at := [3]int{sheet, r, c}
	if v, ok := k.got[at]; ok {
		return v.day
	}
	if k.days[at] == 0 {
		k.days[at] = 3
		yes := false
		if n := k.trees[at]; n != nil {
			yes = k.dayIn(n, sheet)
		} else {
			yes = typed(k.l[sheet].at(r, c)).day
		}
		k.days[at] = map[bool]int{true: 1, false: 2}[yes]
	}
	return k.days[at] == 1
}

func (k *sheetCalc) dayIn(n *fnode, here int) bool {
	in := func(i int) bool { return i < len(n.args) && k.dayIn(n.args[i], here) }
	switch n.op {
	case "ref":
		s := k.sheet(n.name, here)
		if s < 0 {
			return false
		}
		for r := n.in.r0; r <= n.in.r1 || n.in.r1 < 0; r++ { // go by the first that holds something
			if r >= len(k.l[s].Rows) {
				return false
			}
			if v := typed(k.l[s].at(r, n.in.c0)); v.kind != 0 && !(v.kind == 's' && r == 0 && n.multi) {
				return k.isDay(s, r, n.in.c0)
			}
		}
	case "+":
		return in(0) != in(1)
	case "-":
		return in(0) && !in(1)
	case "call":
		switch n.name {
		case "MIN", "MAX", "IFERROR", "INDEX", "LARGE", "SMALL", "MEDIAN", "MINIFS", "MAXIFS", "IFNA":
			return in(0)
		case "IF":
			return in(1) || in(2)
		case "XLOOKUP":
			return in(2)
		}
		return slices.Contains(dayCalls, n.name)
	}
	return false
}

// ---- The functions --------------------------------------------------------------------------------

// The first of a function's arguments is the sheet that the formula is in.
func (k *sheetCalc) arg(a []*fnode, i int, names map[string]grid) grid {
	if i+1 >= len(a) || a[i+1].op == "#" && a[i+1].val.kind == 0 {
		return nil
	}
	return k.eval(a[i+1], int(a[0].val.n), names)
}

func (k *sheetCalc) argNum(a []*fnode, i int, names map[string]grid, def int) int {
	if g := k.arg(a, i, names); g != nil {
		if v, ok := g.at(0, 0).num(); ok {
			return int(v)
		}
	}
	return def
}

func (g grid) bad() (cellVal, bool) {
	if len(g) == 0 || g.wide() == 0 {
		return badCell("#VALUE!"), true
	}
	return g[0][0], len(g) == 1 && len(g[0]) == 1 && g[0][0].kind == 'e'
}

func (g grid) turned() grid {
	out := make(grid, g.wide())
	for c := range out {
		out[c] = make([]cellVal, len(g))
		for r := range g {
			out[c][r] = g.at(r, c)
		}
	}
	return out
}

func fnFilter(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g, keep := k.arg(a, 0, names), k.arg(a, 1, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	if v, bad := keep.bad(); bad {
		return just(v)
	}
	across := len(keep) == 1 && len(g) != 1
	if across {
		g, keep = g.turned(), keep.turned()
	}
	if len(keep) != len(g) {
		return just(badCell("#VALUE!"))
	}
	var out grid
	for r, row := range g {
		if keep[r][0].kind == 'e' {
			return just(keep[r][0])
		}
		if n, _ := keep[r][0].num(); n != 0 {
			out = append(out, row)
		}
	}
	if len(out) == 0 {
		if or := k.arg(a, 2, names); or != nil {
			return or
		}
		return just(badCell("#CALC!"))
	}
	if across {
		return out.turned()
	}
	return out
}

func sortRows(g, by grid, dirs func(c int) int) grid {
	order := make([]int, len(g))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int {
		for c := range by[x] {
			p, q := by[x][c], by[y][c]
			if p.kind == 0 || q.kind == 0 { // the empty ones come last
				if p.kind != q.kind {
					return map[bool]int{true: 1, false: -1}[p.kind == 0]
				}
				continue
			}
			if d := compareCells(p, q); d != 0 {
				return d * dirs(c)
			}
		}
		return 0
	})
	out := make(grid, len(g))
	for i, at := range order {
		out[i] = g[at]
	}
	return out
}

func fnSort(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	across := k.argNum(a, 3, names, 0) != 0
	if across {
		g = g.turned()
	}
	cols, dirs := k.arg(a, 1, names), k.arg(a, 2, names)
	if cols == nil {
		cols = just(numCell(1))
	}
	if dirs == nil {
		dirs = just(numCell(1))
	}
	by := make(grid, len(g))
	list := slices.Concat(cols...)
	for r := range g {
		for _, c := range list {
			n, _ := c.num()
			if n < 1 || int(n) > g.wide() {
				return just(badCell("#VALUE!"))
			}
			by[r] = append(by[r], g[r][int(n)-1])
		}
	}
	way := slices.Concat(dirs...)
	out := sortRows(g, by, func(c int) int { return wayOf(way[min(c, len(way)-1)]) })
	if across {
		return out.turned()
	}
	return out
}

// wayOf reads 1 or -1, and TRUE or FALSE as Google has it.
func wayOf(v cellVal) int {
	if n, _ := v.num(); n < 0 || v.kind == 'b' && n == 0 {
		return -1
	}
	return 1
}

func fnSortBy(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	by, way := make(grid, len(g)), []int{}
	for i := 1; i < len(a)-1; i += 2 {
		b := k.arg(a, i, names)
		if len(b) != len(g) {
			return just(badCell("#VALUE!"))
		}
		for r := range b {
			by[r] = append(by[r], b[r][0])
		}
		d := 1
		if v := k.arg(a, i+1, names); v != nil {
			d = wayOf(v.at(0, 0))
		}
		way = append(way, d)
	}
	return sortRows(g, by, func(c int) int { return way[c] })
}

func fnUnique(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	across, once := k.argNum(a, 1, names, 0) != 0, k.argNum(a, 2, names, 0) != 0
	if across {
		g = g.turned()
	}
	key := func(r []cellVal) string {
		s := ""
		for _, v := range r {
			s += string(rune(v.kind+1)) + strings.ToLower(v.text()) + "\x00"
		}
		return s
	}
	times := map[string]int{}
	for _, r := range g {
		times[key(r)]++
	}
	var out grid
	for _, r := range g {
		n := times[key(r)]
		if n > 0 && (!once || n == 1) && slices.ContainsFunc(r, func(v cellVal) bool { return v.kind != 0 }) {
			out = append(out, r)
		}
		times[key(r)] = 0
	}
	if across {
		return out.turned()
	}
	return out
}

func fnSequence(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	h, w := k.argNum(a, 0, names, 1), k.argNum(a, 1, names, 1)
	from, by := numCell(1), numCell(1)
	if g := k.arg(a, 2, names); g != nil {
		from = g.at(0, 0)
	}
	if g := k.arg(a, 3, names); g != nil {
		by = g.at(0, 0)
	}
	if h < 1 || w < 1 || h > mostSpill || w > mostCols {
		return just(badCell("#VALUE!"))
	}
	out := make(grid, h)
	for r := range out {
		for c := range w {
			out[r] = append(out[r], sums("+", from, sums("*", by, numCell(float64(r*w+c)))))
		}
	}
	return out
}

func fnTranspose(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return k.arg(a, 0, names).turned()
}
func fnSame(k *sheetCalc, a []*fnode, names map[string]grid) grid { return k.arg(a, 0, names) }

func fnStack(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	var out grid
	w := 0
	for i := range a[1:] {
		g := k.arg(a, i, names)
		out, w = append(out, g...), max(w, g.wide())
	}
	room(len(out), w)
	for r := range out {
		out[r] = slices.Clone(out[r])
		for len(out[r]) < w {
			out[r] = append(out[r], badCell("#N/A"))
		}
	}
	return out
}

func fnBeside(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	var all grid
	w := 0
	for i := range a[1:] {
		g := k.arg(a, i, names).turned()
		all, w = append(all, g...), max(w, g.wide())
	}
	room(len(all), w)
	for r := range all {
		for len(all[r]) < w {
			all[r] = append(all[r], badCell("#N/A"))
		}
	}
	return all.turned()
}

// part takes n rows from the start, or from the end if n is less than 0.
func (g grid) part(n int, drop bool) grid {
	size := len(g)
	if drop {
		if n >= 0 {
			return g[min(n, size):]
		}
		return g[:max(0, size+n)]
	}
	if n >= 0 {
		return g[:min(n, size)]
	}
	return g[max(0, size+n):]
}

func takeOrDrop(k *sheetCalc, a []*fnode, names map[string]grid, drop bool) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	if k.arg(a, 1, names) != nil {
		g = g.part(k.argNum(a, 1, names, 0), drop)
	}
	if k.arg(a, 2, names) != nil && len(g) > 0 {
		g = g.turned().part(k.argNum(a, 2, names, 0), drop).turned()
	}
	return g
}

func fnTake(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return takeOrDrop(k, a, names, false)
}
func fnDrop(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return takeOrDrop(k, a, names, true)
}

func fnRowsOf(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return pickRows(k, a, names, k.arg(a, 0, names))
}
func fnColumns(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return pickRows(k, a, names, k.arg(a, 0, names).turned()).turned()
}

func pickRows(k *sheetCalc, a []*fnode, names map[string]grid, g grid) grid {
	var out grid
	for i := 1; i < len(a)-1; i++ {
		l := slices.Concat(k.arg(a, i, names)...)
		room(len(out)+len(l), g.wide())
		for _, v := range l {
			n, _ := v.num()
			at := int(n) - 1
			if n < 0 {
				at = len(g) + int(n)
			}
			if at < 0 || at >= len(g) {
				return just(badCell("#VALUE!"))
			}
			out = append(out, g[at])
		}
	}
	return out
}

func fnToCol(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	var out grid
	skip := k.argNum(a, 1, names, 0)
	for _, v := range slices.Concat(k.arg(a, 0, names)...) {
		if skip&1 != 0 && v.kind == 0 || skip&2 != 0 && v.kind == 'e' {
			continue
		}
		out = append(out, []cellVal{v})
	}
	return out
}
func fnToRow(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	return fnToCol(k, a, names).turned()
}

func fnLet(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	in := map[string]grid{}
	for n, g := range names {
		in[n] = g
	}
	for i := 1; i+1 < len(a); i += 2 {
		name := a[i].name
		if a[i].op == "ref" { // x1 looks like a cell
			name = strings.ToUpper(a[i].src)
		}
		if name == "" {
			return just(badCell("#NAME?"))
		}
		in[name] = k.arg(a, i, in)
	}
	return k.arg(a, len(a)-2, in)
}

func fnSumProduct(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	var l []grid
	for i := range a[1:] {
		l = append(l, k.arg(a, i, names))
	}
	total := 0.0
	for _, v := range slices.Concat(each(func(v ...cellVal) cellVal {
		p := 1.0
		for _, x := range v {
			switch {
			case x.kind == 'e':
				return x
			case x.kind != 'n' && !(len(v) == 1 && x.kind == 'b' && false):
				return numCell(0) // words count for nothing here
			}
			p *= x.n
		}
		return numCell(p)
	}, l...)...) {
		if v.kind == 'e' {
			return just(v)
		}
		total += v.n
	}
	return just(numCell(total))
}

// find is the place of a value: exact, or with way -1 or 1 the next smaller
// or larger one, or 2 with signs that stand for others.
func (k *sheetCalc) find(want cellVal, in grid, way, from int) int {
	l := slices.Concat(in...)
	best := -1
	for i := range l {
		at := i
		if from < 0 {
			at = len(l) - 1 - i
		}
		v := l[at]
		if v.kind == 0 && want.kind != 0 {
			continue
		}
		if way == 2 && want.kind == 's' && v.kind == 's' {
			if wild(want.s).MatchString(v.s) {
				return at
			}
			continue
		}
		d := compareCells(v, want)
		if d == 0 {
			return at
		}
		if (way == -1 && d < 0 && (best < 0 || compareCells(v, l[best]) > 0) || way == 1 && d > 0 && (best < 0 || compareCells(v, l[best]) < 0)) && v.kind == want.kind {
			best = at
		}
	}
	return best
}

func wild(s string) *regexp.Regexp {
	q := regexp.QuoteMeta(s)
	return regexp.MustCompile(`(?is)^` + strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(q) + `$`)
}

func fnXMatch(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	in, way, from := k.arg(a, 1, names), k.argNum(a, 2, names, 0), k.argNum(a, 3, names, 1)
	return each(func(v ...cellVal) cellVal {
		if i := k.find(v[0], in, way, from); i >= 0 {
			return numCell(float64(i + 1))
		}
		return badCell("#N/A")
	}, k.arg(a, 0, names))
}

func fnTextSplit(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	parts := func(s string, by grid) []string {
		if by == nil {
			return []string{s}
		}
		var l []string
		for _, d := range slices.Concat(by...) {
			if v := d.plain(); v != "" {
				l = append(l, v)
			}
		}
		if len(l) == 0 {
			panic(calcStop("#VALUE!")) // as Excel has it
		}
		var out []string
		from := 0
		for i := 0; i < len(s); {
			at := slices.IndexFunc(l, func(d string) bool { return strings.HasPrefix(s[i:], d) })
			if at < 0 {
				i++
				continue
			}
			out = append(out, s[from:i])
			i += len(l[at])
			from = i
		}
		return append(out, s[from:])
	}
	var out grid
	w := 0
	for _, r := range parts(g.at(0, 0).plain(), k.arg(a, 2, names)) {
		row := []cellVal{}
		for _, v := range parts(r, k.arg(a, 1, names)) {
			row = append(row, wordly(v))
		}
		out, w = append(out, row), max(w, len(row))
	}
	room(len(out), w)
	for r := range out {
		for len(out[r]) < w {
			out[r] = append(out[r], badCell("#N/A"))
		}
	}
	return out
}

func fnRegex(do string) func(*sheetCalc, []*fnode, map[string]grid) grid {
	return func(k *sheetCalc, a []*fnode, names map[string]grid) grid {
		want := k.arg(a, 1, names)
		if v, bad := want.bad(); bad {
			return just(v)
		}
		re, err := regexp.Compile(want.at(0, 0).plain())
		if err != nil {
			return just(badCell("#VALUE!"))
		}
		with := ""
		if g := k.arg(a, 2, names); g != nil {
			with = regexp.MustCompile(`\$(\d)`).ReplaceAllString(g.at(0, 0).plain(), "$${$1}")
		}
		return each(func(v ...cellVal) cellVal {
			if v[0].kind == 'e' {
				return v[0]
			}
			s := v[0].plain()
			switch do {
			case "match":
				return truth(re.MatchString(s))
			case "replace":
				if len(s)*max(1, len(with)) > 1<<24 {
					return badCell("#VALUE!")
				}
				return wordly(re.ReplaceAllString(s, with)).fitting()
			}
			m := re.FindStringSubmatch(s)
			if m == nil {
				return badCell("#N/A")
			}
			return wordly(m[min(1, len(m)-1)])
		}, k.arg(a, 0, names))
	}
}
