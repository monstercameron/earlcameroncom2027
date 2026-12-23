package ui

import (
	"fmt"
	"strings"
	"testing"
)

func plan(n int, top, view float64, held ...string) []longPart[int] {
	rows, keep := make([]int, n), map[string]bool{}
	for i := range rows {
		rows[i] = i
	}
	for _, k := range held {
		keep[k] = true
	}
	return planRows(rows, top, view, func(i int) string { return fmt.Sprint(i) }, func(string, int) float64 { return 100 }, keep)
}

func TestPlanRows(t *testing.T) {
	for _, c := range []struct {
		name string
		got  []longPart[int]
		want string
	}{
		{"top", plan(1000, 0, 800), "0-15 gap98400"},
		{"middle", plan(1000, 50000, 800), "gap49200 492-515 gap48400"},
		{"end", plan(1000, 99200, 800), "gap98400 984-999"},
		{"above the list", plan(1000, -5000, 800), "gap100000"},
		{"held", plan(1000, 50000, 800, "3"), "gap300 3-3 gap48800 492-515 gap48400"},
		{"short", plan(3, 0, 800), "0-2"},
		{"empty", plan(0, 0, 800), ""},
	} {
		var out []string
		total, first, last := 0.0, -1, -1
		flush := func() {
			if first >= 0 {
				out = append(out, fmt.Sprintf("%d-%d", first, last))
				first = -1
			}
		}
		for _, p := range c.got {
			if p.Gap > 0 {
				flush()
				out = append(out, fmt.Sprintf("gap%.0f", p.Gap))
				total += p.Gap
				continue
			}
			if first < 0 {
				first = p.Row
			}
			last = p.Row
			total += 100
			if p.N != p.Row+1 {
				t.Errorf("%s: row %d is number %d", c.name, p.Row, p.N)
			}
		}
		flush()
		if s := strings.Join(out, " "); s != c.want {
			t.Errorf("%s: %q, want %q", c.name, s, c.want)
		}
	}
}

func TestHeightAbove(t *testing.T) {
	was := map[string]float64{"a": 100, "b": 100, "c": 100}
	// a and b were above the edge at 200 and grew by 50 and 30; c is on
	// screen and grew by 500, which moves nothing above it.
	if got := heightAbove([]rowRect{{"a", 0, 150}, {"b", 150, 130}, {"c", 280, 600}}, was, 200); got != 80 {
		t.Errorf("shift %v, want 80", got)
	}
	if got := heightAbove([]rowRect{{"a", 0, 40}, {"new", 40, 10}}, was, 200); got != -60 {
		t.Errorf("shift %v, want -60", got)
	}
}

func TestFillStubs(t *testing.T) {
	l := fillStubs([]ChatTurn{{ID: "a", Stub: 9}, {ID: "b", Text: "new"}, {ID: "c", Stub: 4}}, []ChatTurn{{ID: "a", Text: "whole"}, {ID: "b", Text: "old"}, {ID: "c", Stub: 4}})
	if l[0].Text != "whole" || l[1].Text != "new" || l[2].Stub != 4 {
		t.Errorf("%+v", l)
	}
}
