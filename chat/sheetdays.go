//go:build !js || !wasm

package chat

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Dates written with strokes, such as 1/5/2026, are dates to a formula too.
// Whether the day or the month comes first shows in the column, or else in the
// rest of the spreadsheet; when it shows nowhere, it is the month.

var (
	strokeDay     = regexp.MustCompile(`^(\d{1,2})(/|\.)(\d{1,2})(/|\.)(\d{4}|\d{2})$`)
	strokeInWords = regexp.MustCompile(`([<>=]\s*|[,(&]\s*)"(<=|>=|<>|<|>|=)?(\d{1,2}/\d{1,2}/(?:\d{4}|\d{2}))"`)
)

// strokes reads such a date. order is 1 when it can only have the month
// first, 2 when only the day.
func strokes(v string) (a, b, year, order int, ok bool) {
	m := strokeDay.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil || m[2] != m[4] || m[2] == "." && len(m[5]) < 4 {
		return
	}
	a, _ = strconv.Atoi(m[1])
	b, _ = strconv.Atoi(m[3])
	if year, _ = strconv.Atoi(m[5]); len(m[5]) == 2 {
		year += 2000
	}
	switch {
	case a < 1 || b < 1 || a > 31 || b > 31 || a > 12 && b > 12:
		return
	case m[2] == ".", a > 12:
		order = 2
	case b > 12:
		order = 1
	}
	return a, b, year, order, order != 2 || b <= 12
}

func strokeISO(v string, dayFirst bool) (string, bool) {
	a, b, y, order, ok := strokes(v)
	if !ok {
		return v, false
	}
	if order == 2 || order == 0 && dayFirst {
		a, b = b, a
	}
	t := time.Date(y, time.Month(a), b, 0, 0, 0, 0, time.UTC)
	if int(t.Month()) != a || t.Year() < 1901 {
		return v, false
	}
	return t.Format("2006-01-02"), true
}

// strokeFormat is how Excel shows a date the way it was written.
func strokeFormat(v string, dayFirst bool) string {
	_, _, _, order, _ := strokes(v)
	m := strokeDay.FindStringSubmatch(strings.TrimSpace(v))
	f := []string{"m", "d", strings.Repeat("y", len(m[5]))}
	if order == 2 || order == 0 && dayFirst {
		f[0], f[1] = "d", "m"
	}
	sep := m[2]
	if sep == "/" {
		sep = `\/` // else it is that of the computer's country
	}
	return strings.Join(f, sep)
}

// isoDays writes such dates as 2026-01-05, in cells and in formulas. It gives
// back the sheets as they are if there are none, and otherwise which columns
// have the day first.
func isoDays(l []Sheet) ([]Sheet, func(sheet, col int) bool) {
	shows := map[[2]int]int{}
	some, all := false, 0
	for i, s := range l {
		for _, row := range s.Rows {
			for c, v := range row {
				if len(v) > 0 && v[0] == '=' {
					some = some || strokeInWords.MatchString(v)
				} else if len(v) >= 6 && len(v) <= 12 {
					if _, _, _, order, ok := strokes(v); ok {
						some = true
						shows[[2]int{i, c}] |= order
						all |= order
					}
				}
			}
		}
	}
	dayFirst := func(sheet, col int) bool { return cmp.Or(shows[[2]int{sheet, col}], all) == 2 }
	if !some {
		return l, dayFirst
	}
	l = slices.Clone(l)
	for i := range l {
		l[i].Rows = slices.Clone(l[i].Rows)
		for r, row := range l[i].Rows {
			for c, v := range row {
				now := v
				if t := strings.TrimSpace(v); strings.HasPrefix(t, "=") {
					now = strokeWords(v, all == 2)
				} else if len(t) >= 6 && len(t) <= 12 {
					now, _ = strokeISO(v, dayFirst(i, c))
				}
				if now != v {
					if &row[0] == &l[i].Rows[r][0] {
						l[i].Rows[r] = slices.Clone(row)
					}
					l[i].Rows[r][c] = now
				}
			}
		}
	}
	return l, dayFirst
}

// strokeWords does so for what a formula compares with, or looks for.
func strokeWords(f string, dayFirst bool) string {
	return strokeInWords.ReplaceAllStringFunc(f, func(v string) string {
		m := strokeInWords.FindStringSubmatch(v)
		if strings.ContainsAny(m[1], ",(&") && !countsIf.MatchString(f) {
			return v
		}
		d, ok := strokeISO(m[3], dayFirst)
		if !ok {
			return v
		}
		return m[1] + `"` + m[2] + d + `"`
	})
}
