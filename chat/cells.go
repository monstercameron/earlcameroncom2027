//go:build !js || !wasm

package chat

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Notes on cells, and what a cell held before, go along with the cell when
// rows, columns or sheets move.

// cellSpot is some cells of a sheet, by its place among the sheets.
type cellSpot struct {
	sheet int
	in    area
}

// GoneSpot is what a note on cells says that it is about once they are gone.
const GoneSpot = "Cells that were deleted"

func (v cellSpot) name(l []Sheet) string {
	word := "Cell "
	if v.in.r0 != v.in.r1 || v.in.c0 != v.in.c1 {
		word = "Cells "
	}
	return word + v.in.String() + " of the sheet “" + l[v.sheet].Name + "”"
}

func spotOf(l []Sheet, name string) (cellSpot, bool) {
	if !CellSpot.MatchString(name) {
		return cellSpot{}, false
	}
	_, rest, _ := strings.Cut(name, " ")
	cells, tab, _ := strings.Cut(rest, " of the sheet “")
	tab = strings.TrimSuffix(tab, "”")
	a, ok := areaOf(cells)
	i := slices.IndexFunc(l, func(s Sheet) bool { return s.Name == tab })
	return cellSpot{i, a}, ok && i >= 0
}

// follower finds the cells of an older spreadsheet in a newer one, going by
// what they hold.
type follower struct {
	sheets     []int
	rows, cols [][]int
}

func follow(was, now []Sheet) follower {
	f := follower{sheets: make([]int, len(was)), rows: make([][]int, len(was)), cols: make([][]int, len(was))}
	f.sheets = pairSheets(was, now)
	for i, s := range was {
		to := f.sheets[i]
		if to < 0 {
			continue
		}
		f.rows[i], f.cols[i] = lineUp(s, now[to])
	}
	return f
}

func (f follower) to(v cellSpot) (cellSpot, bool) {
	if f.sheets[v.sheet] < 0 {
		return v, false
	}
	way := func(l []int, a, b int) (int, int, bool) {
		past := 0 // how far what lies behind the last line moved
		if n := len(l); n > 0 && l[n-1] >= 0 {
			past = l[n-1] - n + 1
		}
		lo, hi := -1, -1
		for i := a; i <= b; i++ {
			at := i + past
			if i < len(l) {
				at = l[i]
			} else if b-a > MostRows {
				break
			}
			if at >= 0 {
				if lo < 0 {
					lo = at
				}
				lo, hi = min(lo, at), max(hi, at)
			}
		}
		return lo, hi, lo >= 0
	}
	var ok, ok2 bool
	out := cellSpot{sheet: f.sheets[v.sheet]}
	out.in.r0, out.in.r1, ok = way(f.rows[v.sheet], v.in.r0, v.in.r1)
	out.in.c0, out.in.c1, ok2 = way(f.cols[v.sheet], v.in.c0, v.in.c1)
	return out, ok && ok2
}

// moves tells whether a change can put cells elsewhere in a way that is known
// exactly.
func (e SheetEdit) moves() bool {
	return slices.Contains([]string{"rows+", "rows-", "cols+", "cols-", "sort", "sheet=", "sheet-"}, e.Do)
}

// carry makes a change with the notes laid on their cells as looks, which go
// where the cells go.
func carry(src string, e SheetEdit, spots map[string]cellSpot) (map[string]cellSpot, []Sheet, bool) {
	l := Sheets(src)
	for i := range l {
		l[i].Dress = slices.Clone(l[i].Dress)
	}
	const mark = "note-"
	for id, v := range spots {
		l[v.sheet].Dress = append(l[v.sheet].Dress, "style "+v.in.String()+" "+mark+id)
	}
	text, err := EditSheet(SheetText(l), e)
	if err != nil {
		return nil, nil, false
	}
	l = Sheets(text)
	out := map[string]cellSpot{}
	for i, s := range l {
		for _, d := range s.Dress {
			f := strings.Fields(d)
			if len(f) != 3 || !strings.HasPrefix(f[2], mark) {
				continue
			}
			a, ok := areaOf(f[1])
			if !ok {
				continue
			}
			id := f[2][len(mark):]
			if was, twice := out[id]; twice { // sorting took them apart
				a = area{min(a.r0, was.in.r0), min(a.c0, was.in.c0), max(a.r1, was.in.r1), max(a.c1, was.in.c1)}
			}
			out[id] = cellSpot{i, a}
		}
	}
	return out, l, true
}

// moveNotes takes the notes on cells along after a change. e is that change,
// if it was one of the owner's own and nothing came between.
func (s *Store) moveNotes(ctx context.Context, id, was, now string, e *SheetEdit) error {
	notes, err := s.Comments(ctx, id)
	if err != nil {
		return err
	}
	from := Sheets(was)
	spots := map[string]cellSpot{}
	for _, n := range notes {
		at, _, _ := strings.Cut(n.Quote, "\n")
		if v, ok := spotOf(from, at); ok {
			spots[n.ID] = v
		}
	}
	if len(spots) == 0 {
		return nil
	}
	to := Sheets(now)
	var went map[string]cellSpot
	if e != nil && e.moves() {
		if m, l, ok := carry(was, *e, spots); ok {
			went, to = m, l
		}
	} else if e != nil && !slices.Contains([]string{"restore", "all"}, e.Do) {
		return nil // it moves nothing
	}
	if went == nil {
		went = map[string]cellSpot{}
		f := follow(from, to)
		for id, v := range spots {
			if v, ok := f.to(v); ok {
				went[id] = v
			}
		}
	}
	for _, n := range notes {
		if _, ok := spots[n.ID]; !ok {
			continue
		}
		at, rest, more := strings.Cut(n.Quote, "\n")
		q := GoneSpot
		if v, ok := went[n.ID]; ok {
			q = v.name(to)
		}
		if q == at {
			continue
		}
		if more {
			q += "\n" + rest
		}
		if err := s.exec(ctx, `UPDATE canvas_comments SET quote = ? WHERE id = ?`, q, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// CellWas is what a cell held from one version on.
type CellWas struct {
	N     int
	Owner bool
	At    time.Time
	Text  string
	Where string // its name then, if it was another
}

// CellHistory is what a cell of a sheet has held, the newest first. It is
// followed to where it was before rows or columns were moved.
func (s *Store) CellHistory(ctx context.Context, id string, sheet, r, c int) ([]CellWas, error) {
	type version struct {
		n    int
		by   string
		at   int64
		text string
	}
	l, err := list(ctx, s, func(r row) (v version, err error) { return v, r.Scan(&v.n, &v.by, &v.at, &v.text) },
		`SELECT n, by, created_at, content FROM canvas_versions WHERE canvas_id = ? ORDER BY n DESC LIMIT 200`, id)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	now := Sheets(l[0].text)
	if sheet < 0 || sheet >= len(now) || r < 0 || c < 0 {
		return nil, ErrNotFound
	}
	first := area{r, c, r, c}.String()
	at := cellSpot{sheet, area{r, c, r, c}}
	var out []CellWas
	for i, v := range l {
		was := now
		if i > 0 {
			var ok bool
			if was = Sheets(v.text); v.text != l[i-1].text {
				if at, ok = follow(now, was).to(at); !ok {
					break // it wasn't there yet
				}
			}
			now = was
		}
		text, where := was[at.sheet].at(at.in.r0, at.in.c0), at.in.String()
		if n := len(out); n > 0 && out[n-1].Text == text { // it was so already
			out = out[:n-1]
		}
		if where == first {
			where = ""
		}
		out = append(out, CellWas{v.n, v.by == "owner", ms(v.at), text, where})
	}
	if n := len(out); n > 0 && out[n-1].Text == "" {
		out = out[:n-1]
	}
	return out, nil
}
