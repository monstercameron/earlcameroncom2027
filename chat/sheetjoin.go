//go:build !js || !wasm

package chat

import (
	"slices"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// Where the rows and columns of a sheet are in a newer text of it, and two
// people's changes to one sheet put together, cell by cell.

// lineUp finds the rows and the columns of a sheet in a newer one by what they
// hold; -1 for those that are gone. Rows are compared by the columns that both
// have, and columns by the rows, so that both can have moved.
func lineUp(was, now Sheet) (rows, cols []int) {
	// What the cells hold, as numbers. Formulas name other cells once those
	// have moved, so the names don't count.
	ids := map[string]int{"": 0}
	grid := func(s Sheet) [][]int {
		wide := s.wide()
		out := make([][]int, len(s.Rows))
		for r := range out {
			out[r] = make([]int, wide)
			for c, v := range s.Rows[r] {
				v = refs(v, func(_ string, r ref) (ref, bool) { return ref{two: r.two}, true })
				id, ok := ids[v]
				if !ok {
					id = len(ids)
					ids[v] = id
				}
				out[r][c] = id
			}
		}
		return out
	}
	turn := func(l [][]int, n int) [][]int {
		out := make([][]int, n)
		for c := range out {
			out[c] = make([]int, len(l))
			for r := range l {
				out[c][r] = l[r][c]
			}
		}
		return out
	}
	a, b := grid(was), grid(now)
	ta, tb := turn(a, was.wide()), turn(b, now.wide())
	cols = byContent(ta, tb)
	for range 2 {
		rows = pairUp(inBoth(a, b, cols))
		cols = pairUp(inBoth(ta, tb, rows))
	}
	return rows, cols
}

func (s Sheet) wide() (n int) {
	for _, r := range s.Rows {
		n = max(n, len(r))
	}
	return n
}

// inBoth leaves in two sheets' lines only the cells that both have: way says
// where the older one's cells are in the newer.
func inBoth(a, b [][]int, way []int) (x, y [][]int) {
	var from, to []int
	for i, at := range way {
		if at >= 0 {
			from, to = append(from, i), append(to, at)
		}
	}
	if len(from) == 0 {
		return a, b
	}
	pick := func(l [][]int, at []int) [][]int {
		out := make([][]int, len(l))
		for i, v := range l {
			out[i] = make([]int, len(at))
			for j, k := range at {
				out[i][j] = v[k]
			}
		}
		return out
	}
	return pick(a, from), pick(b, to)
}

// byContent pairs columns that hold the same things, in whatever rows.
func byContent(a, b [][]int) []int {
	in := map[int][]int{} // the columns of a that hold something
	size := func(l [][]int, note bool) []int {
		out := make([]int, len(l))
		for i, col := range l {
			has := map[int]bool{0: true}
			for _, v := range col {
				if !has[v] {
					has[v] = true
					out[i]++
					if note {
						in[v] = append(in[v], i)
					}
				}
			}
		}
		return out
	}
	na, nb := size(a, true), size(b, false)
	both := make([][]float64, len(a))
	for i := range both {
		both[i] = make([]float64, len(b))
	}
	for j, col := range b {
		has := map[int]bool{0: true}
		for _, v := range col {
			if !has[v] {
				has[v] = true
				for _, i := range in[v] {
					both[i][j]++
				}
			}
		}
	}
	return fill(uncrossed(len(a), len(b), func(i, j int) float64 {
		s := 2 * both[i][j] / float64(max(na[i]+nb[j], 1))
		if len(a[i]) > 0 && len(b[j]) > 0 && a[i][0] != 0 && a[i][0] == b[j][0] { // the same heading
			s++
		}
		return s
	}), len(b))
}

// mostPairs is how many pairs of lines are compared one by one.
const mostPairs = 10_000

// pairUp pairs lines that are the same or alike, or whose neighbours are.
func pairUp(a, b [][]int) []int {
	// What few lines hold says more about a line.
	often := map[[2]int]int{}
	for _, l := range a {
		for k, v := range l {
			often[[2]int{k, v}]++
		}
	}
	weight := func(k, v int) float64 {
		if v == 0 {
			return 0
		}
		w := 1 / float64(max(often[[2]int{k, v}], 1))
		if k == 0 { // most often its name
			w *= 2
		}
		return w
	}
	alike := func(x, y []int) float64 {
		same, all, plain := 0.0, 0.0, true
		for k := range x {
			if x[k] == y[k] {
				w := weight(k, x[k])
				same, all = same+2*w, all+2*w
			} else {
				plain = false
				all += weight(k, x[k]) + weight(k, y[k])
			}
		}
		switch {
		case all == 0: // two empty ones
			return 0.05
		case plain:
			return 1
		}
		return 0.9 * same / all
	}
	out := make([]int, len(a))
	var part func(i0, i1, j0, j1 int, again bool)
	between := func(i0, j0 int, x, y []string, again bool) { // only what lies between lines that are the same
		i, j := i0, j0
		for _, l := range textdiff.Lines(strings.Join(x, "\n"), strings.Join(y, "\n")) {
			switch l.Op {
			case '-':
				i++
			case '+':
				j++
			default:
				part(i0, i, j0, j, again)
				out[i] = j
				i, j = i+1, j+1
				i0, j0 = i, j
			}
		}
		part(i0, i, j0, j, again)
	}
	part = func(i0, i1, j0, j1 int, again bool) {
		if (i1-i0)*(j1-j0) > mostPairs && again { // by the one cell that says most
			best, most := -1, 0
			for k := range a[i0] {
				has, both := map[int]int{}, 0
				for _, l := range a[i0:i1] {
					has[l[k]] = 1
				}
				for _, l := range b[j0:j1] {
					if l[k] != 0 {
						both += has[l[k]]
						has[l[k]] = 0
					}
				}
				if both > most {
					best, most = k, both
				}
			}
			if most*4 > i1-i0 {
				names := func(l [][]int) []string {
					out := make([]string, len(l))
					for i, v := range l {
						out[i] = itoa(v[best])
					}
					return out
				}
				between(i0, j0, names(a[i0:i1]), names(b[j0:j1]), false)
				return
			}
		}
		if (i1-i0)*(j1-j0) > 20*mostPairs {
			for i := i0; i < i1; i++ {
				if out[i] = -1; i-i0 < j1-j0 && i1-i0 == j1-j0 {
					out[i] = j0 + i - i0
				}
			}
			return
		}
		for i, j := range uncrossed(i1-i0, j1-j0, func(i, j int) float64 { return alike(a[i0+i], b[j0+j]) }) {
			if out[i0+i] = -1; j >= 0 {
				out[i0+i] = j0 + j
			}
		}
	}
	mark := func(l []int) string {
		var s strings.Builder
		for _, v := range l {
			s.WriteString(itoa(v))
			s.WriteByte(' ')
		}
		return strings.TrimRight(s.String(), "0 ")
	}
	marks := func(l [][]int) []string {
		out := make([]string, len(l))
		for i, v := range l {
			out[i] = mark(v)
		}
		return out
	}
	ma, mb := marks(a), marks(b)
	if len(a)*len(b) <= mostPairs {
		part(0, len(a), 0, len(b), false)
	} else {
		between(0, 0, ma, mb, true)
	}
	return fill(pastOthers(out, ma, mb), len(b))
}

// pastOthers pairs those that are the same, by what they are written as, and
// went past others.
func pastOthers(out []int, ma, mb []string) []int {
	where := func(l []string) map[string]int {
		at := map[string]int{}
		for i, s := range l {
			if _, twice := at[s]; twice || s == "" {
				at[s] = -1
			} else {
				at[s] = i
			}
		}
		return at
	}
	wa, wb := where(ma), where(mb)
	from := map[int]int{}
	for i, j := range out {
		if j >= 0 {
			from[j] = i
		}
	}
	for i, s := range ma {
		j, ok := wb[s]
		if !ok || j < 0 || wa[s] < 0 || out[i] == j {
			continue
		}
		if o, taken := from[j]; taken {
			out[o] = -1
		}
		if out[i] >= 0 {
			delete(from, out[i])
		}
		out[i], from[j] = j, i
	}
	return out
}

// uncrossed pairs n things with m others, none crossing, so that the pairs are
// as alike as can be together.
func uncrossed(n, m int, alike func(i, j int) float64) []int {
	const least = 0.2 // or they aren't the same thing
	best, how := make([][]float64, n+1), make([][]float64, n)
	for i := range best {
		best[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		how[i] = make([]float64, m)
		for j := m - 1; j >= 0; j-- {
			v := alike(i, j)
			if v < least && v != 0.05 {
				v = 0
			}
			if v > 0 && (i == j || n-i == m-j) { // rather where it was
				v += 1e-6
			}
			how[i][j] = v
			best[i][j] = max(best[i+1][j], best[i][j+1], best[i+1][j+1]+v)
		}
	}
	out := make([]int, n)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case how[i][j] > 0 && best[i][j] == best[i+1][j+1]+how[i][j]:
			out[i] = j
			i, j = i+1, j+1
		case best[i][j] == best[i+1][j]:
			out[i] = -1
			i++
		default:
			j++
		}
	}
	for ; i < n; i++ {
		out[i] = -1
	}
	return out
}

// fill pairs what is left between two pairs, if it is as much on both sides:
// lines that were written anew in their place.
func fill(l []int, m int) []int {
	taken := make([]bool, m)
	for _, j := range l {
		if j >= 0 {
			taken[j] = true
		}
	}
	for i := 0; i < len(l); i++ {
		if l[i] >= 0 {
			continue
		}
		end := i
		for end < len(l) && l[end] < 0 {
			end++
		}
		j0, j1 := 0, m
		if i > 0 {
			j0 = l[i-1] + 1
		}
		if end < len(l) {
			j1 = l[end]
		}
		free := 0
		for j := j0; j < j1; j++ {
			free += btoi(!taken[j])
		}
		switch {
		case free == end-i && free == j1-j0:
			for k := i; k < end; k++ {
				l[k] = j0 + k - i
				taken[l[k]] = true
			}
		case i == 0 && j0 == 0 && j1 > 0 && !taken[0]: // the headings
			l[0], taken[0] = 0, true
		}
		i = end
	}
	return l
}

// ---- Two people's changes ---------------------------------------------------------------------------

// slot is a row or column of a sheet that two people changed: where it is in
// what they began with, in mine and in theirs, or -1.
type slot struct{ b, m, t int }

// slots puts the rows, or the columns, of both together. mine and theirs say
// where the ones they began with went; those that one took out go, unless the
// other changed something in them. n is how many there are now, and same
// tells whether a new one of mine is the same as one of theirs.
func slots(mine, theirs []int, nm, nt int, changedM, changedT func(b int) bool, same func(m, t int) bool) []slot {
	back := func(l []int, n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = -1
		}
		for i, at := range l {
			if at >= 0 {
				out[at] = i
			}
		}
		return out
	}
	fromM, fromT := back(mine, nm), back(theirs, nt)
	stays := func(b int) bool {
		m, t := mine[b] >= 0, theirs[b] >= 0
		return m && t || m && changedM(b) || t && changedT(b)
	}
	list := func(from []int, isMine bool) (out []slot) {
		for i, b := range from {
			switch {
			case b >= 0 && stays(b):
				out = append(out, slot{b, mine[b], theirs[b]})
			case b < 0 && isMine:
				out = append(out, slot{-1, i, -1})
			case b < 0:
				out = append(out, slot{-1, -1, i})
			}
		}
		return
	}
	moved := func(l []int) bool {
		last := -1
		for _, at := range l {
			if at >= 0 && at < last {
				return true
			}
			last = max(last, at)
		}
		return false
	}
	// The order is mine, unless only they have moved something.
	out, more := list(fromM, true), list(fromT, false)
	if moved(theirs) && !moved(mine) {
		out, more = more, out
	}
	is := func(x, y slot) bool { return x.b >= 0 && x.b == y.b || x.b < 0 && y.b < 0 && x.m == y.m && x.t == y.t }
	at := 0
	for _, s := range more {
		if i := slices.IndexFunc(out, func(o slot) bool { return is(o, s) }); i >= 0 {
			at = i + 1
			continue
		}
		if at < len(out) && out[at].b < 0 && s.b < 0 { // both put it in
			m, t := max(out[at].m, s.m), max(out[at].t, s.t)
			if m >= 0 && t >= 0 && (out[at].m < 0 || out[at].t < 0) && same(m, t) {
				out[at] = slot{-1, m, t}
				at++
				continue
			}
		}
		out = slices.Insert(out, at, s)
		at++
	}
	return out
}

// joint is a sheet that is put together: b, m and t are the places of the
// sheets it is made of, or -1.
type joint struct {
	name       string
	b, m, t    int
	rows, cols []slot
	seen       [3]follower // of the one sheet, for each of the three
}

func (j *joint) of(who int) int { return [3]int{j.b, j.m, j.t}[who] }

// joinSheets puts the sheets together that are in both, and takes over those
// that only one has.
func joinSheets(base, mine, theirs []Sheet, l []joint) []Sheet {
	all := [3][]Sheet{base, mine, theirs}
	blank := func(v string) string {
		return refs(v, func(_ string, r ref) (ref, bool) { return ref{two: r.two}, true })
	}
	for i := range l {
		j := &l[i]
		if j.m < 0 || j.t < 0 { // as it is
			s := all[1][max(j.m, 0)]
			if j.m < 0 {
				s = all[2][j.t]
			}
			for r := range s.Rows {
				j.rows = append(j.rows, slot{r, r, r})
			}
			for c := range s.wide() {
				j.cols = append(j.cols, slot{c, c, c})
			}
			continue
		}
		var b Sheet
		if j.b >= 0 {
			b = base[j.b]
		}
		m, t := mine[j.m], theirs[j.t]
		rm, cm := lineUp(b, m)
		rt, ct := lineUp(b, t)
		// changed tells whether somebody wrote in a row or column that was
		// there. Taking a row out and putting a column in aren't at odds.
		changed := func(s Sheet, rows, cols []int, down bool) func(int) bool {
			return func(i int) bool {
				if down {
					for c, at := range cols {
						if at >= 0 && blank(b.at(i, c)) != blank(s.at(rows[i], at)) {
							return true
						}
					}
					return false
				}
				for r, at := range rows {
					if at >= 0 && blank(b.at(r, i)) != blank(s.at(at, cols[i])) {
						return true
					}
				}
				return false
			}
		}
		j.rows = slots(rm, rt, len(m.Rows), len(t.Rows), changed(m, rm, cm, true), changed(t, rt, ct, true), func(x, y int) bool {
			some := false
			for c, at := range cm {
				if at >= 0 && ct[c] >= 0 {
					v := blank(m.at(x, at))
					if v != blank(t.at(y, ct[c])) {
						return false
					}
					some = some || v != ""
				}
			}
			return some
		})
		j.cols = slots(cm, ct, m.wide(), t.wide(), changed(m, rm, cm, false), changed(t, rt, ct, false), func(x, y int) bool {
			some := false
			for r, at := range rm {
				if at >= 0 && rt[r] >= 0 {
					v := blank(m.at(at, x))
					if v != blank(t.at(rt[r], y)) {
						return false
					}
					some = some || v != ""
				}
			}
			return some
		})
	}
	// Where the cells of the three went.
	for i := range l {
		j := &l[i]
		for who := range all {
			if j.of(who) < 0 {
				continue
			}
			s := all[who][j.of(who)]
			way := func(l []slot, n int) []int {
				out := make([]int, n)
				for i := range out {
					out[i] = -1
				}
				for i, v := range l {
					if at := [3]int{v.b, v.m, v.t}[who]; at >= 0 && at < n {
						out[at] = i
					}
				}
				return out
			}
			j.seen[who] = follower{[]int{0}, [][]int{way(j.rows, len(s.Rows))}, [][]int{way(j.cols, s.wide())}}
		}
	}
	// said is a formula of one of the three as it reads in the joined sheet.
	said := func(who, i int, f string) string {
		return refs(f, func(sheet string, r ref) (ref, bool) {
			k := i
			if sheet != "" {
				at := slices.IndexFunc(all[who], func(s Sheet) bool { return strings.EqualFold(s.Name, sheet) })
				if k = slices.IndexFunc(l, func(j joint) bool { return at >= 0 && j.of(who) == at }); k < 0 {
					return r, true
				}
				r.sheet = l[k].name
			}
			a := area{max(r.r0, 0), r.c0, max(r.r1, 0), r.c1}
			if r.r0 < 0 {
				a.r1 = MostRows - 1
			}
			v, ok := l[k].seen[who].to(cellSpot{0, a})
			if !ok {
				return r, false
			}
			r.c0, r.c1 = v.in.c0, v.in.c1
			if r.r0 >= 0 {
				r.r0, r.r1 = v.in.r0, v.in.r1
			}
			return r, true
		})
	}
	var out []Sheet
	for i, j := range l {
		s := Sheet{Name: j.name}
		cell := func(who int, r, c slot) (string, bool) {
			at, in := j.of(who), func(s slot) int { return [3]int{s.b, s.m, s.t}[who] }
			if at < 0 || in(r) < 0 || in(c) < 0 {
				return "", false
			}
			row := all[who][at].Rows
			if in(r) >= len(row) || in(c) >= len(row[in(r)]) {
				return "", false
			}
			return said(who, i, row[in(r)][in(c)]), true
		}
		for _, r := range j.rows {
			row := []string{}
			for c, k := range j.cols {
				b, _ := cell(0, r, k)
				m, inM := cell(1, r, k)
				t, inT := cell(2, r, k)
				if !inM && !inT {
					continue
				}
				v := m
				switch began := j.b >= 0 && r.b >= 0 && k.b >= 0; {
				case r.m < 0 || k.m < 0 || j.m < 0, began && m == b && r.t >= 0 && k.t >= 0 && j.t >= 0, !began && m == "":
					v = t
				}
				for len(row) < c {
					row = append(row, "")
				}
				row = append(row, v)
			}
			s.Rows = append(s.Rows, row)
		}
		look := func(who int) string {
			if j.of(who) < 0 {
				return ""
			}
			var out []string
			for _, d := range all[who][j.of(who)].Dress {
				if d, ok := movedLook(d, j.seen[who]); ok {
					if f := strings.SplitN(d, " ", 3); len(f) == 3 && f[0] == "list" && strings.HasPrefix(f[2], "=") {
						d = f[0] + " " + f[1] + " " + said(who, i, f[2])
					}
					out = append(out, d)
				}
			}
			return strings.Join(out, "\n")
		}
		d := look(1)
		if j.m < 0 {
			d = look(2)
		} else if j.t >= 0 {
			d = textdiff.Merge(look(0), d, look(2))
		}
		if d != "" {
			s.Dress = slices.DeleteFunc(strings.Split(d, "\n"), func(l string) bool { return l == "" })
		}
		out = append(out, s)
	}
	return out
}

// movedLook is a line about the look of a sheet once its cells have moved.
func movedLook(d string, way follower) (string, bool) {
	f := strings.Fields(d)
	if len(f) < 2 {
		return d, true
	}
	to := func(a area) (area, bool) { v, ok := way.to(cellSpot{0, a}); return v.in, ok }
	k := map[string]int{"width": 1, "freeze": 1, "style": 1, "chart": 2, "when": 1, "scale": 1, "list": 1, "check": 1, "merge": 1, "sourced": 1}[f[0]]
	if k == 0 || k >= len(f) {
		return d, true
	}
	name := strings.ToUpper(f[k])
	if f[0] == "width" {
		name += "1"
	}
	a, ok := areaOf(name)
	if !ok {
		return d, true
	}
	switch f[0] {
	case "width":
		a.r1 = MostRows - 1
		if a, ok = to(a); !ok {
			return "", false
		}
		f[k] = colName(a.c0)
	case "freeze": // up to the last line before it that is still there
		last := func(l []int, n int) int {
			for i := min(n, len(l)) - 1; i >= 0; i-- {
				if l[i] >= 0 {
					return l[i] + 1
				}
			}
			return min(n, 0)
		}
		r, c := last(way.rows[0], a.r0), last(way.cols[0], a.c0)
		if r == 0 && c == 0 {
			return "", false
		}
		f[k] = area{r, c, r, c}.String()
	default:
		if a, ok = to(a); !ok {
			return "", false
		}
		f[k] = a.String()
	}
	// What follows can hold more than one space.
	out, rest := d, d
	for i := range f[:k+1] {
		rest = strings.TrimLeft(rest, " \t")
		_, rest, _ = strings.Cut(rest, " ")
		out = strings.Join(f[:i+1], " ")
	}
	if rest != "" {
		out += " " + rest
	}
	return out, true
}

// pairSheets says where the sheets of a spreadsheet are in a newer one, by
// their names, and by what they hold for those that got another.
func pairSheets(was, now []Sheet) []int {
	out, taken := make([]int, len(was)), make([]bool, len(now))
	holds := func(s Sheet) map[string]bool {
		has := map[string]bool{}
		for _, r := range s.Rows {
			for _, v := range r {
				if v != "" {
					has[v] = true
				}
			}
		}
		return has
	}
	alike := func(a, b map[string]bool) float64 {
		same := 0
		for v := range a {
			same += btoi(b[v])
		}
		return float64(same) / float64(max(len(a), len(b), 1))
	}
	byName := make([]int, len(was))
	for i, s := range was {
		k := slices.IndexFunc(now, func(n Sheet) bool { return n.Name == s.Name })
		out[i], byName[i] = k, k
		if k < 0 || len(was) < 2 {
			continue
		}
		// Not if another sheet has this name now, and this one's cells are under
		// another name: two sheets can swap names.
		if a := holds(s); len(a) > 2 && alike(a, holds(now[k])) < 0.3 {
			if slices.ContainsFunc(now, func(n Sheet) bool { return n.Name != s.Name && alike(a, holds(n)) > 0.8 }) {
				out[i] = -1
			}
		}
	}
	for _, k := range out {
		if k >= 0 {
			taken[k] = true
		}
	}
	for i, s := range was {
		if out[i] >= 0 {
			continue
		}
		a, best := holds(s), 0.5
		for j, n := range now {
			if taken[j] {
				continue
			}
			b, same := holds(n), 0
			for v := range a {
				same += btoi(b[v])
			}
			like := float64(same) / float64(max(min(len(a), len(b)), 1))
			if i == j && len(was) == len(now) && byName[i] < 0 { // nothing was put in or taken out
				if like += 0.1; len(a) == 0 || len(b) == 0 {
					like = 1
				}
			}
			if like >= best && (out[i] < 0 || like > best) {
				out[i], best = j, like
			}
		}
		if out[i] < 0 && byName[i] >= 0 && !taken[byName[i]] {
			out[i] = byName[i]
		}
		if out[i] >= 0 {
			taken[out[i]] = true
		}
	}
	return out
}
