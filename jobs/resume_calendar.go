//go:build !js || !wasm

package jobs

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// A year-only endpoint spans all its possible months. Present ends at the
// recorded review month, even when a reader opens the report much later.
func endpointMonths(text string, asOf int) (first, last int, ok bool) {
	key := employmentDatePart(text)
	if key == "present" {
		return asOf, asOf, true
	}
	t, precise, valid := parseMonth(key)
	if !valid {
		return 0, 0, false
	}
	first = t.Year()*12 + int(t.Month()) - 1
	if !precise {
		return first, first + 11, true
	}
	return first, first, true
}

// Only a standalone overall minimum can be decided from dates alone. Education
// alternatives and requirements for particular work stay with the hiring reader.
var overallYears = regexp.MustCompile(`(?i)^(?:(?:a |an )?(?:minimum(?: of)?|at least)\s+)?([1-9][0-9]?)\+?\s+years?\s+(?:of\s+)?(?:(?:overall|professional|work|relevant|industry|full[- ]time)\s+)*experience(?:\s+(?:required|preferred))?[.!]?$`)

type employmentRecency struct {
	year, month int
}

// Use only the date printed on the role. A standalone year locates the
// role within that year but supplies no month. Current roles sort first.
func printedRecency(dates string) employmentRecency {
	parts := resumeDateLine.FindStringSubmatch(strings.TrimSpace(dates))
	if parts == nil {
		return employmentRecency{}
	}
	end := parts[2]
	if end == "" {
		end = parts[1]
	}
	key := employmentDatePart(end)
	if key == "present" {
		return employmentRecency{year: 10000}
	}
	t, precise, ok := parseMonth(key)
	if !ok {
		// A season names its year but does not identify an end month.
		season, year, _ := strings.Cut(strings.ToLower(end), " ")
		switch season {
		case "spring", "summer", "autumn", "fall", "winter":
			if y, _, valid := parseMonth(strings.TrimSpace(year)); valid {
				return employmentRecency{year: y.Year()}
			}
		}
		return employmentRecency{}
	}
	rank := employmentRecency{year: t.Year()}
	if precise {
		rank.month = int(t.Month())
	}
	return rank
}

// workCalendar counts the distinct months a set of date ranges covers. Two jobs
// held at once count once.
type workCalendar struct {
	dated           int // ranges it could read
	possible, least int // the most and fewest months the printed dates allow
	unresolved      []string
}

func calendarFor(ranges []string, day time.Time) workCalendar {
	var c workCalendar
	asOf := day.Year()*12 + int(day.Month()) - 1
	possible, shortest := map[int]bool{}, map[int]bool{}
	type window struct{ first, last int }
	var flexible []window
	for _, dates := range ranges {
		start, lateStart, earlyEnd, end, ok := monthRange(dates, asOf)
		if !ok {
			c.unresolved = append(c.unresolved, dates)
			continue
		}
		c.dated++
		for month := start; month <= min(end, asOf); month++ {
			possible[month] = true
		}
		// The shortest reading takes the latest start and the earliest end. A job
		// that could begin after today adds nothing to it.
		lateStart, earlyEnd = min(lateStart, end), max(earlyEnd, start)
		if lateStart > asOf {
			continue
		}
		if earlyEnd < lateStart {
			flexible = append(flexible, window{earlyEnd, lateStart}) // "2022 – 2022" is any one month
			continue
		}
		for month := lateStart; month <= min(earlyEnd, asOf); month++ {
			shortest[month] = true
		}
	}
	// Reuse a covered month where possible, else the latest one, which later
	// windows can share.
	slices.SortFunc(flexible, func(a, b window) int { return a.last - b.last })
	for _, w := range flexible {
		month := w.first
		for month <= w.last && !shortest[month] {
			month++
		}
		if month > w.last {
			shortest[w.last] = true
		}
	}
	c.possible, c.least = len(possible), len(shortest)
	return c
}

// monthRange reads a printed range as month numbers. A year without a month
// gives a span for that end.
func monthRange(dates string, asOf int) (start, lateStart, earlyEnd, end int, ok bool) {
	parts := resumeDateLine.FindStringSubmatch(strings.TrimSpace(dates))
	if parts == nil || parts[2] == "" {
		return 0, 0, 0, 0, false
	}
	start, lateStart, okStart := endpointMonths(parts[1], asOf)
	earlyEnd, end, okEnd := endpointMonths(parts[2], asOf)
	return start, lateStart, earlyEnd, end, okStart && okEnd && start <= end
}
