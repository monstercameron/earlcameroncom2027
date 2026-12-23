//go:build !js || !wasm

package chat

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// SheetSource is the connector's tool that a sheet gets its rows from. It is
// a line at the top of the sheet, which the page has a button for:
//
//	@@ source mcp_harbour_log {"pier": "North"}
type SheetSource struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

// Source is where a sheet's rows come from, if that is a connector.
func (s Sheet) Source() (SheetSource, bool) {
	for _, d := range s.Dress {
		if d, ok := strings.CutPrefix(d, "source "); ok {
			tool, args, _ := strings.Cut(strings.TrimSpace(d), " ")
			v := SheetSource{Tool: tool, Args: map[string]any{}}
			if strings.TrimSpace(args) != "" && json.Unmarshal([]byte(args), &v.Args) != nil {
				return v, false
			}
			return v, strings.HasPrefix(tool, "mcp_")
		}
	}
	return SheetSource{}, false
}

var saidText = regexp.MustCompile(`^="([^"]|"")*"$`)

func isFormula(v string) bool { return strings.HasPrefix(v, "=") && !saidText.MatchString(v) }

// refill puts a connector's rows in the place of those it gave before, which
// begin at A1. What the owner or Glimmer wrote below and beside them stays:
// more rows push it down, and formulas on each row go on to the new ones.
func (s *Sheet) refill(l []Sheet, rows [][]string) {
	wide := 0
	for _, r := range rows {
		wide = max(wide, min(len(r), mostCols))
	}
	if wide == 0 {
		return
	}
	was := area{0, 0, 0, wide - 1}
	i := slices.IndexFunc(s.Dress, func(d string) bool { return strings.HasPrefix(d, "sourced ") })
	known := false
	if i >= 0 {
		if a, ok := areaOf(strings.TrimSpace(strings.TrimPrefix(s.Dress[i], "sourced "))); ok && a.r0 == 0 && a.c0 == 0 {
			was, known = a, true
		}
	}
	filled := func(r0, r1, c0, c1 int, fits func(string) bool) bool {
		for r := r0; r <= min(r1, len(s.Rows)-1); r++ {
			for c := c0; c <= min(c1, len(s.Rows[r])-1); c++ {
				if v := s.Rows[r][c]; v != "" && fits(v) {
					return true
				}
			}
		}
		return false
	}
	any := func(string) bool { return true }
	for r := 1; !known && r < len(s.Rows); r++ { // up to an empty row, or one that adds up
		if !filled(r, r, 0, wide-1, any) || filled(r, r, 0, wide-1, isFormula) {
			break
		}
		was.r1 = r
	}
	if n := wide - 1 - was.c1; n > 0 && filled(0, MostRows, was.c1+1, wide-1, any) {
		s.shift(l, SheetEdit{Do: "cols+", Col: was.c1 + 1, Cols: n})
	}
	if n := len(rows) - 1 - was.r1; n > 0 {
		last := was.r1
		each, end := []int{}, last // the columns with a formula on every row
		for c := max(wide, was.c1+1); last > 0 && c < len(s.row(last)); c++ {
			if f := s.at(last, c); isFormula(f) && (last == 1 || f == translate(s.at(last-1, c), 1, 0)) {
				each = append(each, c)
			}
		}
		// Before the last row, so that sums over all of them take in the new.
		below := filled(last+1, MostRows, 0, max(wide-1, was.c1), any)
		beside := filled(last, MostRows, max(wide, was.c1+1), mostCols, func(v string) bool { return !isFormula(v) })
		if room := MostRows - len(s.Rows); (below || !beside) && room > 0 {
			n = min(n, room)
			s.shift(l, SheetEdit{Do: "rows+", Row: max(last, 1), Rows: n})
			if last > 0 {
				end += n
			}
		}
		for _, c := range each {
			f := s.at(end, c)
			for r := last; r < len(rows); r++ {
				s.put(r, c, translate(f, r-end, 0))
			}
		}
	}
	was = area{0, 0, max(was.r1, len(rows)-1), max(was.c1, wide-1)}
	for r := 0; r <= was.r1; r++ {
		for c := 0; c <= was.c1; c++ {
			v := ""
			if r < len(rows) && c < len(rows[r]) {
				v = clipBytes(rows[r][c], 32_000)
			}
			if v != "" || r < len(s.Rows) && c < len(s.Rows[r]) {
				s.put(r, c, v)
			}
		}
	}
	s.Dress = slices.DeleteFunc(s.Dress, func(d string) bool { return strings.HasPrefix(d, "sourced ") })
	if i = slices.IndexFunc(s.Dress, func(d string) bool { return strings.HasPrefix(d, "source ") }); i >= 0 {
		s.Dress = slices.Insert(s.Dress, i+1, "sourced "+was.String())
	}
}

func (s *Sheet) row(r int) []string {
	if r < len(s.Rows) {
		return s.Rows[r]
	}
	return nil
}
