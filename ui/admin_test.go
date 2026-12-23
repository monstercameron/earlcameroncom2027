package ui

import "testing"

// A block goes below the cursor's line, one empty line from its neighbours.
func TestBlockGap(t *testing.T) {
	for _, c := range []struct {
		body, want string
		at         int
	}{
		{"", "X\n", 0},
		{"one", "one\n\nX\n", 3},
		{"one\n", "one\n\nX\n", 4},
		{"one\n\ntwo", "one\n\nX\n\ntwo", 1},
		{"one\n\n\ntwo", "one\n\nX\n\ntwo", 5},
		{"sí\ntwo", "sí\n\nX\n\ntwo", 1},
		{"one", "one\n\nX\n", 99},
	} {
		at, lead, tail := blockGap(c.body, c.at)
		r := []rune(c.body)
		if got := string(r[:at]) + lead + "X" + tail + string(r[at:]); got != c.want {
			t.Errorf("%q at %d: %q, want %q", c.body, c.at, got, c.want)
		}
	}
}
