//go:build !js || !wasm

package chat

import (
	"math"
	"regexp"
	"strings"
)

// Functions that pick cells by a criterion (COUNTIF and its kin), and those
// that take a LAMBDA.

var criteriaCalls = map[string]bool{"COUNTIF": true, "COUNTIFS": true, "SUMIF": true, "SUMIFS": true, "AVERAGEIF": true, "AVERAGEIFS": true, "MAXIFS": true, "MINIFS": true}

// criterion is what COUNTIF and the like look for: ">5", "Nor*" or a value.
func criterion(v cellVal) func(cellVal) bool {
	op, want := "=", v
	switch v.kind {
	case 0: // an empty cell stands for 0
		want = numCell(0)
	case 's':
		rest := v.s
		for _, s := range []string{"<=", ">=", "<>", "<", ">", "="} {
			if r, ok := strings.CutPrefix(rest, s); ok {
				if op, rest = s, r; rest == "" {
					switch s {
					case "=":
						return func(c cellVal) bool { return c.kind == 0 }
					case "<>":
						return func(c cellVal) bool { return c.kind != 0 }
					}
				}
				break
			}
		}
		if rest == "" {
			if v.s == "" {
				return func(c cellVal) bool { return c.kind == 0 || c.kind == 's' && c.s == "" }
			}
			return func(cellVal) bool { return false }
		}
		if want = typed(rest); want.kind == 's' {
			want.s = rest
		}
	}
	same := func(c cellVal) bool {
		if c.kind == 's' && want.kind == 'n' { // a number that is text counts too
			c = typed(c.s)
		}
		return c.kind == want.kind && c.n == want.n && strings.EqualFold(c.s, want.s)
	}
	if want.kind == 's' && strings.ContainsAny(want.s, "*?~") {
		form := wildcard(want.s)
		same = func(c cellVal) bool { return c.kind == 's' && form.MatchString(c.s) }
	}
	switch op {
	case "=":
		return same
	case "<>":
		return func(c cellVal) bool { return !same(c) }
	}
	return func(c cellVal) bool {
		if c.kind != want.kind || c.kind == 'e' {
			return false
		}
		d := compareCells(c, want)
		return d < 0 && op[0] == '<' || d > 0 && op[0] == '>' || d == 0 && len(op) == 2
	}
}

// wildcard reads * and ? as any letters and any one letter; ~ takes away what
// is special about the next.
func wildcard(s string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?is)^`)
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '~' && i+1 < len(r) && strings.ContainsRune("*?~", r[i+1]):
			i++
			b.WriteString(regexp.QuoteMeta(string(r[i])))
		case r[i] == '*':
			b.WriteString(`.*`)
		case r[i] == '?':
			b.WriteByte('.')
		default:
			b.WriteString(regexp.QuoteMeta(string(r[i])))
		}
	}
	return regexp.MustCompile(b.String() + `$`)
}

func (k *sheetCalc) byCriteria(n *fnode, here int, names map[string]grid) grid {
	eval := func(i int) grid { return k.eval(n.args[i], here, names) }
	many := strings.HasSuffix(n.name, "IFS")
	first, pairs := -1, [][2]int{} // the values, and each range with its criterion
	switch {
	case n.name == "COUNTIFS" && len(n.args) >= 2 && len(n.args)%2 == 0:
		for i := 0; i < len(n.args); i += 2 {
			pairs = append(pairs, [2]int{i, i + 1})
		}
	case many && n.name != "COUNTIFS" && len(n.args) >= 3 && len(n.args)%2 == 1:
		first = 0
		for i := 1; i < len(n.args); i += 2 {
			pairs = append(pairs, [2]int{i, i + 1})
		}
	case !many && len(n.args) == 2, !many && n.name != "COUNTIF" && len(n.args) == 3:
		pairs, first = [][2]int{{0, 1}}, len(n.args)-1
		if first == 1 {
			first = 0
		}
	default:
		return just(badCell("#VALUE!"))
	}
	ranges := make([]grid, len(pairs))
	what := make([]grid, len(pairs))
	for i, p := range pairs {
		ranges[i], what[i] = eval(p[0]), eval(p[1])
	}
	var values grid
	if n.name != "COUNTIF" && n.name != "COUNTIFS" {
		v := n.args[first]
		if a := n.args[pairs[0][0]]; !many && first > 0 && v.op == "ref" && a.op == "ref" { // as large as the range, whatever it says
			c := *v
			c.in.c1 = c.in.c0 + a.in.c1 - a.in.c0
			if c.in.r1 = -1; a.in.r1 >= 0 {
				c.in.r1 = c.in.r0 + a.in.r1 - a.in.r0
			}
			c.multi = c.in.r0 != c.in.r1 || c.in.c0 != c.in.c1
			values = k.read(&c, here)
		} else {
			values = eval(first)
		}
	}
	whole := func(i int) bool { return n.args[i].op == "ref" && n.args[i].in.r1 < 0 }
	like := func(a, b grid) bool { return len(a) == len(b) && a.wide() == b.wide() }
	for i, p := range pairs {
		if !whole(p[0]) && !whole(pairs[0][0]) && !like(ranges[i], ranges[0]) || many && values != nil && !whole(p[0]) && !whole(first) && !like(ranges[i], values) {
			return just(badCell("#VALUE!"))
		}
	}
	cell := func(g grid, r, c int) (v cellVal) {
		if r < len(g) && c < len(g[r]) {
			v = g[r][c]
		}
		return
	}
	return each(func(v ...cellVal) cellVal {
		tests := make([]func(cellVal) bool, len(v))
		for i := range v {
			tests[i] = criterion(v[i])
		}
		count, sum, low, high, day := 0, 0.0, math.Inf(1), math.Inf(-1), false
		for r := range ranges[0] {
		cells:
			for c := range ranges[0][r] {
				for i, ok := range tests {
					if !ok(cell(ranges[i], r, c)) {
						continue cells
					}
				}
				if values == nil {
					count++
					continue
				}
				x := cell(values, r, c)
				if x.kind == 'e' {
					return x
				}
				if x.kind == 'n' {
					count, sum, low, high, day = count+1, sum+x.n, min(low, x.n), max(high, x.n), day || x.day
				}
			}
		}
		out := numCell(0)
		switch {
		case values == nil:
			out.n = float64(count)
		case strings.HasPrefix(n.name, "SUM"):
			out.n = sum
		case strings.HasPrefix(n.name, "AVERAGE"):
			if count == 0 {
				return badCell("#DIV/0!")
			}
			out.n, out.day = sum/float64(count), day
		case count > 0:
			out.n, out.day = map[bool]float64{true: low, false: high}[n.name == "MINIFS"], day
		}
		return out
	}, what...)
}

// ---- Shapes -----------------------------------------------------------------------------------------

func fnWrap(down bool) func(*sheetCalc, []*fnode, map[string]grid) grid {
	return func(k *sheetCalc, a []*fnode, names map[string]grid) grid {
		g, n := k.arg(a, 0, names), k.argNum(a, 1, names, 0)
		if v, bad := g.bad(); bad {
			return just(v)
		}
		if len(g) > 1 && g.wide() > 1 || n < 1 {
			return just(badCell("#VALUE!"))
		}
		fill := badCell("#N/A")
		if f := k.arg(a, 2, names); f != nil {
			fill = f.at(0, 0)
		}
		l := []cellVal{}
		for _, r := range g {
			l = append(l, r...)
		}
		out := grid{}
		room((len(l)+n-1)/n, n)
		for i := 0; i < len(l); i += n {
			row := make([]cellVal, n)
			for j := range row {
				if row[j] = fill; i+j < len(l) {
					row[j] = l[i+j]
				}
			}
			out = append(out, row)
		}
		if down {
			return out.turned()
		}
		return out
	}
}

func fnExpand(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	g := k.arg(a, 0, names)
	if v, bad := g.bad(); bad {
		return just(v)
	}
	h, w := k.argNum(a, 1, names, len(g)), k.argNum(a, 2, names, g.wide())
	if h < len(g) || w < g.wide() || h > mostSpill || w > mostCols {
		return just(badCell("#VALUE!"))
	}
	fill := badCell("#N/A")
	if f := k.arg(a, 3, names); f != nil {
		fill = f.at(0, 0)
	}
	out := make(grid, h)
	for r := range out {
		out[r] = make([]cellVal, w)
		for c := range out[r] {
			if out[r][c] = fill; r < len(g) && c < g.wide() {
				out[r][c] = g[r][c]
			}
		}
	}
	return out
}

// ---- LAMBDA ----------------------------------------------------------------------------------------

// lambda is the last argument of a function as one that can be called, or the
// name of a function, as in BYROW(A1:C9,SUM).
func (k *sheetCalc) lambda(a []*fnode, takes int, names map[string]grid) func(...grid) cellVal {
	n, here := a[len(a)-1], int(a[0].val.n)
	if n.op == "name" && names[n.name] == nil {
		return func(l ...grid) cellVal { return k.library(&fnode{op: "call", name: n.name}, l, nil) }
	}
	f := k.eval(n, here, names).asFunction()
	if f == nil || len(f.params) != takes {
		return nil
	}
	return func(l ...grid) cellVal {
		g := k.apply(f, l, here)
		if len(g) == 0 || g.wide() == 0 {
			return badCell("#CALC!")
		}
		return g[0][0]
	}
}

func fnMap(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	if len(a) < 3 {
		return just(badCell("#VALUE!"))
	}
	fn := k.lambda(a, len(a)-2, names)
	if fn == nil {
		return just(badCell("#VALUE!"))
	}
	var l []grid
	for i := range a[1 : len(a)-1] {
		l = append(l, k.arg(a, i, names))
	}
	return each(func(v ...cellVal) cellVal {
		in := make([]grid, len(v))
		for i := range v {
			in[i] = just(v[i])
		}
		return fn(in...)
	}, l...)
}

func fnByRow(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	fn := k.lambda(a, 1, names)
	if len(a) != 3 || fn == nil {
		return just(badCell("#VALUE!"))
	}
	var out grid
	for _, r := range k.arg(a, 0, names) {
		out = append(out, []cellVal{fn(grid{r})})
	}
	return out
}

func fnByCol(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	fn := k.lambda(a, 1, names)
	if len(a) != 3 || fn == nil {
		return just(badCell("#VALUE!"))
	}
	g := k.arg(a, 0, names)
	out := make([]cellVal, g.wide())
	for i, c := range g.turned() {
		out[i] = fn(grid{c}.turned())
	}
	return grid{out}
}

func fnReduce(steps bool) func(*sheetCalc, []*fnode, map[string]grid) grid {
	return func(k *sheetCalc, a []*fnode, names map[string]grid) grid {
		if len(a) != 4 {
			return just(badCell("#VALUE!"))
		}
		fn := k.lambda(a, 2, names)
		if fn == nil {
			return just(badCell("#VALUE!"))
		}
		so := cellVal{}
		if g := k.arg(a, 0, names); g != nil {
			so = g.at(0, 0)
		}
		g := k.arg(a, 1, names)
		out := make(grid, len(g))
		for r := range g {
			for _, v := range g[r] {
				so = fn(just(so), just(v))
				out[r] = append(out[r], so)
			}
		}
		if steps {
			return out
		}
		return just(so)
	}
}

func fnMakeArray(k *sheetCalc, a []*fnode, names map[string]grid) grid {
	h, w := k.argNum(a, 0, names, 0), k.argNum(a, 1, names, 0)
	fn := k.lambda(a, 2, names)
	if len(a) != 4 || fn == nil || h < 1 || w < 1 || h > mostSpill || w > mostCols {
		return just(badCell("#VALUE!"))
	}
	out := make(grid, h)
	for r := range out {
		for c := range w {
			out[r] = append(out[r], fn(just(numCell(float64(r+1))), just(numCell(float64(c+1)))))
		}
	}
	return out
}
