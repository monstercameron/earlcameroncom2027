//go:build !js || !wasm

package chat

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// Functions that sum up a table by its groups (GROUPBY, PIVOTBY), and the
// matrix functions that the library gives only the first cell of.

func fnMMult(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	x, y := k.arg(a, 0, names), k.arg(a, 1, names)
	if len(a) != 3 || x == nil || y == nil || x.wide() != len(y) || len(y) == 0 {
		return just(badCell("#VALUE!"))
	}
	if len(x)*y.wide() > mostSpill*mostCols || len(x)*y.wide()*len(y) > 20_000_000 {
		return just(badCell("#CALC!"))
	}
	for _, v := range append(slices.Concat(x...), slices.Concat(y...)...) {
		if v.kind == 'e' {
			return just(v)
		}
		if v.kind != 'n' {
			return just(badCell("#VALUE!"))
		}
	}
	out := make(grid, len(x))
	for r := range out {
		for c := range y[0] {
			sum := 0.0
			for i := range y {
				sum += x[r][i].n * y[i][c].n
			}
			out[r] = append(out[r], numCell(sum))
		}
	}
	return out
}

func fnFrequency(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	data, bins := k.arg(a, 0, names), k.arg(a, 1, names)
	if len(a) != 3 || data == nil || bins == nil {
		return just(badCell("#VALUE!"))
	}
	nums := func(g grid) (l []float64, bad cellVal) {
		for _, v := range slices.Concat(g...) {
			switch v.kind {
			case 'e':
				return nil, v
			case 'n':
				l = append(l, v.n)
			}
		}
		return
	}
	d, bad := nums(data)
	b, bad2 := nums(bins)
	if bad.kind == 'e' || bad2.kind == 'e' {
		return just(map[bool]cellVal{true: bad, false: bad2}[bad.kind == 'e'])
	}
	up := slices.Clone(b)
	slices.Sort(up)
	up = slices.Compact(up)
	count := make([]int, len(up)+1)
	for _, x := range d {
		i, _ := slices.BinarySearch(up, x)
		count[i]++
	}
	var out grid
	seen := map[float64]bool{}
	for _, x := range b { // each beside its bin, however they are ordered
		i, _ := slices.BinarySearch(up, x)
		n := count[i]
		if seen[x] {
			n = 0
		}
		seen[x] = true
		out = append(out, []cellVal{numCell(float64(n))})
	}
	return append(out, []cellVal{numCell(float64(count[len(up)]))})
}

func fnTrimRange(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	trim := func(g grid, how int) grid {
		empty := func(r []cellVal) bool {
			return !slices.ContainsFunc(r, func(v cellVal) bool { return v.kind != 0 })
		}
		for how&1 != 0 && len(g) > 0 && empty(g[0]) {
			g = g[1:]
		}
		for how&2 != 0 && len(g) > 0 && empty(g[len(g)-1]) {
			g = g[:len(g)-1]
		}
		return g
	}
	if g = trim(g, k.argNum(a, 1, names, 3)); len(g) == 0 {
		return just(badCell("#REF!"))
	}
	if g = trim(g.turned(), k.argNum(a, 2, names, 3)); len(g) == 0 {
		return just(badCell("#REF!"))
	}
	return g.turned()
}

func total(g grid) cellVal {
	sum := 0.0
	for _, v := range slices.Concat(g...) {
		switch v.kind {
		case 'e':
			return v
		case 'n':
			sum += v.n
		}
	}
	return numCell(sum)
}

func percentOf(part, all grid) cellVal { return sums("/", total(part), total(all)) }

func fnPercentOf(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	if len(a) != 3 {
		return just(badCell("#VALUE!"))
	}
	return just(percentOf(k.arg(a, 0, names), k.arg(a, 1, names)))
}

// bucket is the rows of a table that have the same values in its fields.
type bucket struct {
	keys []cellVal
	rows []int
}

func sameKeys(a, b []cellVal) bool {
	return slices.EqualFunc(a, b, func(a, b cellVal) bool { return a.kind == b.kind && compareCells(a, b) == 0 })
}

func buckets(g grid, rows []int) (out []bucket) {
	at := map[string]int{}
	for _, r := range rows {
		id := ""
		for _, v := range g[r] {
			id += string(rune('0'+v.kind)) + strings.ToLower(v.text()) + "\x00"
		}
		i, ok := at[id]
		if !ok {
			i = len(out)
			at[id] = i
			out = append(out, bucket{keys: g[r]})
		}
		out[i].rows = append(out[i].rows, r)
	}
	slices.SortStableFunc(out, func(a, b bucket) int { return slices.CompareFunc(a.keys, b.keys, compareCells) })
	return
}

// inOrder sorts groups by the columns that by names from 1, a negative one
// from high to low. Those past the keys are the values in worth.
func inOrder(l []bucket, by grid, worth func(bucket) []cellVal) bool {
	if by == nil || len(l) == 0 {
		return true
	}
	var cols []int
	for _, v := range slices.Concat(by...) {
		n, ok := v.num()
		if i := int(math.Abs(n)); !ok || i < 1 || i > len(l[0].keys)+len(worth(l[0])) {
			return false
		}
		cols = append(cols, int(n))
	}
	vals := map[*cellVal][]cellVal{}
	for _, b := range l {
		vals[&b.keys[0]] = append(slices.Clone(b.keys), worth(b)...)
	}
	slices.SortStableFunc(l, func(a, b bucket) int {
		for _, c := range cols {
			i, way := c-1, 1
			if c < 0 {
				i, way = -c-1, -1
			}
			if d := compareCells(vals[&a.keys[0]][i], vals[&b.keys[0]][i]); d != 0 {
				return d * way
			}
		}
		return 0
	})
	return true
}

// summed is a table to be summed up: its fields, its values, and how.
type summed struct {
	k      *sheetCalc
	fields []grid // for the rows, and for the columns
	heads  [][]cellVal
	vals   grid
	head   []cellVal
	rows   []int
	show   bool // the headings
	named  bool // the headings are the functions' names, if nothing else
	fns    []func(part, all grid) cellVal
}

// wide is how many cells each group comes to.
func (s *summed) wide() int { return s.vals.wide() * len(s.fns) }

// summing reads what GROUPBY and PIVOTBY have in common.
func (k *sheetCalc) summing(a []*fnode, fields, headers, keep int, names map[string]grid) (*summed, cellVal) {
	s := &summed{k: k, vals: k.arg(a, fields, names)}
	bad := badCell("#VALUE!")
	if len(a) < fields+3 || s.vals == nil {
		return nil, bad
	}
	for i := range fields {
		g := k.arg(a, i, names)
		if v, wrong := g.bad(); wrong {
			return nil, v
		}
		if len(g) != len(s.vals) {
			return nil, bad
		}
		s.fields = append(s.fields, g)
	}
	l := []*fnode{a[fields+2]}
	if l[0].op == "call" && l[0].name == "HSTACK" { // several beside each other
		l = l[0].args
	}
	var called []string
	for _, n := range l {
		called = append(called, "Custom")
		if n.op == "name" {
			called[len(called)-1] = n.name
		}
		if n.op == "name" && n.name == "PERCENTOF" && names[n.name] == nil {
			s.fns = append(s.fns, percentOf)
			continue
		}
		one := k.lambda(append(slices.Clone(a[:1]), n), 1, names)
		two := k.lambda(append(slices.Clone(a[:1]), n), 2, names)
		switch {
		case one != nil:
			s.fns = append(s.fns, func(part, _ grid) cellVal { return one(part) })
		case two != nil:
			s.fns = append(s.fns, func(part, all grid) cellVal { return two(part, all) })
		default:
			return nil, bad
		}
	}
	if len(s.fns) == 0 {
		return nil, bad
	}
	first := s.vals[0][0]
	how := k.argNum(a, headers, names, -1)
	has := how == 1 || how == 3 || how < 0 && first.kind == 's' && len(s.vals) > 1 && s.vals[1][0].kind == 'n'
	s.show = how == 2 || how == 3 || how < 0 && has && fields == 1 && s.fields[0].wide() > 1
	from := 0
	if has {
		from, s.head = 1, s.vals[0]
		for _, g := range s.fields {
			s.heads = append(s.heads, g[0])
		}
	} else {
		word := func(name string, n int) (l []cellVal) {
			for i := range n {
				l = append(l, wordly(name+" "+itoa(i+1)))
			}
			return
		}
		for i, g := range s.fields {
			s.heads = append(s.heads, word([]string{"Row Field", "Column Field"}[i], g.wide()))
		}
		s.head = word("Value", s.vals.wide())
	}
	if s.named = len(s.fns) > 1; s.named {
		var l []cellVal
		for _, v := range s.head {
			for _, n := range called {
				if s.vals.wide() > 1 {
					n = v.plain() + " " + n
				}
				l = append(l, wordly(n))
			}
		}
		s.head = l
	}
	mask := k.arg(a, keep, names)
	if mask != nil && len(mask) != len(s.vals) && len(mask) != len(s.vals)-from {
		return nil, bad
	}
	for r := from; r < len(s.vals); r++ {
		if mask != nil {
			at := r - (len(s.vals) - len(mask))
			if at < 0 {
				continue
			}
			if x, _ := mask[at][0].num(); x == 0 {
				continue
			}
		}
		s.rows = append(s.rows, r)
	}
	if len(s.rows) == 0 {
		return nil, badCell("#CALC!")
	}
	return s, cellVal{}
}

// of sums up some of the rows, a cell for each column of values.
func (s *summed) of(rows, all []int) []cellVal {
	col := func(rows []int, c int) grid {
		g := make(grid, len(rows))
		for i, r := range rows {
			g[i] = []cellVal{s.vals[r][c]}
		}
		return g
	}
	out := make([]cellVal, s.wide())
	for i := range out {
		if out[i] = wordly(""); len(rows) > 0 {
			c := i / len(s.fns)
			out[i] = s.fns[i%len(s.fns)](col(rows, c), col(all, c))
		}
	}
	return out
}

// lines are the groups of the rows with the totals among them. Each has its
// keys, and the rows of the table that it sums up.
func (s *summed) lines(l []bucket, depth int) (out []bucket) {
	fields := s.fields[0].wide()
	named := func(keys ...cellVal) []cellVal {
		for len(keys) < fields {
			keys = append(keys, wordly(""))
		}
		return keys
	}
	deep, top := max(depth, -depth), depth < 0
	for i := 0; i < len(l); {
		to := i + 1
		if deep < 2 || fields < 2 {
			out = append(out, l[i])
			i = to
			continue
		}
		sum := bucket{keys: named(l[i].keys[0])}
		for to < len(l) && sameKeys(l[to].keys[:1], l[i].keys[:1]) {
			to++
		}
		for _, b := range l[i:to] {
			sum.rows = append(sum.rows, b.rows...)
		}
		if top {
			out = append(append(out, sum), l[i:to]...)
		} else {
			out = append(append(out, l[i:to]...), sum)
		}
		i = to
	}
	if deep > 0 {
		word := "Total"
		if deep > 1 && fields > 1 {
			word = "Grand Total"
		}
		all := bucket{named(wordly(word)), s.rows}
		if top {
			return append([]bucket{all}, out...)
		}
		return append(out, all)
	}
	return out
}

// first is the headings of the fields, if they are to be shown.
func (s *summed) first() []cellVal {
	l := slices.Clone(s.heads[0])
	for i := range l {
		if !s.show && s.named {
			l[i] = wordly("")
		}
	}
	return l
}

func fnGroupBy(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	s, bad := k.summing(a, 1, 3, 6, names)
	if s == nil {
		return just(bad)
	}
	l := buckets(s.fields[0], s.rows)
	if !inOrder(l, k.arg(a, 5, names), func(b bucket) []cellVal { return s.of(b.rows, s.rows) }) {
		return just(badCell("#VALUE!"))
	}
	var out grid
	if s.show || s.named {
		out = grid{append(s.first(), s.head...)}
	}
	for _, b := range s.lines(l, k.argNum(a, 4, names, 1)) {
		out = append(out, append(slices.Clone(b.keys), s.of(b.rows, s.rows)...))
	}
	return out
}

func fnPivotBy(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	s, bad := k.summing(a, 2, 4, 9, names)
	if s == nil {
		return just(bad)
	}
	worth := func(b bucket) []cellVal { return s.of(b.rows, s.rows) }
	down, over := buckets(s.fields[0], s.rows), buckets(s.fields[1], s.rows)
	if !inOrder(down, k.arg(a, 6, names), worth) || !inOrder(over, k.arg(a, 8, names), worth) {
		return just(badCell("#VALUE!"))
	}
	depth := k.argNum(a, 7, names, 1)
	if depth != 0 {
		all := bucket{keys: make([]cellVal, s.fields[1].wide()), rows: s.rows}
		for i := range all.keys {
			all.keys[i] = wordly("")
		}
		all.keys[0] = wordly("Total")
		if depth < 0 {
			over = append([]bucket{all}, over...)
		} else {
			over = append(over, all)
		}
	}
	if len(over)*s.wide() > mostCols {
		return just(badCell("#CALC!"))
	}
	fields, wide := s.fields[0].wide(), s.wide()
	var out grid
	for i := range s.fields[1].wide() {
		row := make([]cellVal, fields)
		for c := range row {
			row[c] = wordly("")
		}
		for _, b := range over {
			for range wide {
				row = append(row, b.keys[i])
			}
		}
		out = append(out, row)
	}
	if s.show || wide > 1 {
		row := s.first()
		for range over {
			row = append(row, s.head...)
		}
		out = append(out, row)
	}
	within := func(rows, in []int) (l []int) {
		for _, r := range rows {
			if _, ok := slices.BinarySearch(in, r); ok {
				l = append(l, r)
			}
		}
		return
	}
	of := k.argNum(a, 10, names, 0)
	for i := range over {
		over[i].rows = slices.Sorted(slices.Values(over[i].rows))
	}
	for _, b := range s.lines(down, k.argNum(a, 5, names, 1)) {
		row := slices.Clone(b.keys)
		for _, c := range over {
			all := c.rows // a share of its column
			switch of {
			case 1:
				all = b.rows
			case 2:
				all = s.rows
			}
			row = append(row, s.of(within(b.rows, c.rows), all)...)
		}
		out = append(out, row)
	}
	return out
}

// ---- Functions as values ------------------------------------------------------------------------------

// lambdaVal is what LAMBDA gives: a function that can have a name in LET, or
// be called at once.
type lambdaVal struct {
	params []string
	body   *fnode
	names  map[string]grid
}

const deepestCalls = 400

// apply calls a function that is a value.
func (k *sheetCalc) apply(f *lambdaVal, l []grid, here int) grid {
	if len(l) != len(f.params) {
		return just(badCell("#VALUE!"))
	}
	if k.calls++; k.calls > mostCalls {
		panic(calcStop("#CALC!"))
	}
	if k.deep++; k.deep > deepestCalls {
		k.deep--
		return just(badCell("#NUM!"))
	}
	defer func() { k.deep-- }()
	in := map[string]grid{}
	for n, g := range f.names {
		in[n] = g
	}
	for i, p := range f.params {
		if in[p] = l[i]; l[i] == nil {
			in[p] = just(cellVal{})
		}
	}
	return k.eval(f.body, here, in)
}

func lambdaOf(n *fnode, names map[string]grid) grid {
	if len(n.args) == 0 {
		return just(badCell("#VALUE!"))
	}
	f := &lambdaVal{body: n.args[len(n.args)-1], names: names}
	for _, p := range n.args[:len(n.args)-1] {
		if p.op != "name" && p.op != "ref" {
			return just(badCell("#VALUE!"))
		}
		f.params = append(f.params, cmp.Or(map[string]string{"name": p.name}[p.op], strings.ToUpper(p.src)))
	}
	return just(cellVal{kind: 'f', fn: f})
}

// asFunction is the function that a value is, if it is one.
func (g grid) asFunction() *lambdaVal {
	if len(g) == 1 && len(g[0]) == 1 && g[0][0].kind == 'f' {
		return g[0][0].fn
	}
	return nil
}
