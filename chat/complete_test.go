package chat

import "testing"

func TestRestOf(t *testing.T) {
	for _, v := range [][3]string{
		{"", "Yes, make it blue", "Yes, make it blue"},
		{"", "“Yes, make it blue”\nBecause…", "Yes, make it blue"},
		{"Can you ma", "Can you make it blue?", "ke it blue?"},
		{"can you ma", "Can you make it blue?", "ke it blue?"},
		{"Can you ", "Can you make it blue?", "make it blue?"},
		{"Can you", "Can you make it blue?", " make it blue?"},
		{"Can you make it blue?", "Can you make it blue?", ""},
		{"I like the first. Can you ma", "Can you make it blue?", "ke it blue?"},
		{"Can you ma", "Sure! I'd be happy to", ""},
		{"Hello", "", ""},
		{"¿Puedes ha", "¿Puedes hacerlo más corto?", "cerlo más corto?"},
	} {
		if got := restOf(v[0], v[1]); got != v[2] {
			t.Errorf("%q, %q: %q", v[0], v[1], got)
		}
	}
}
