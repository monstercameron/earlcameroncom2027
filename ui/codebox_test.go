package ui

import "testing"

func TestCodeKey(t *testing.T) {
	// "[" and "]" mark the selection; "|" the caret.
	for _, tt := range []struct{ lang, key, was, want string }{
		{"go", "Tab", "a|b", "a\t|b"},
		{"js", "Tab", "a|b", "a |b"},
		{"js", "Tab", "if (a) {\n    b\n    |\n}", "if (a) {\n    b\n        |\n}"},
		{"js", "Tab", "«a\n\nb»\nc", "«  a\n\n  b»\nc"},
		{"js", "Tab", "«a\n»b", "«  a»\nb"},
		{"js", "Shift+Tab", "x\n    a|", "x\na|"},
		{"js", "Shift+Tab", "  x\n    a|", "  x\n  a|"},
		{"js", "Shift+Tab", "«  a\n b\nc»", "«a\nb\nc»"},
		{"go", "Shift+Tab", "\ta|", "a|"},
		{"js", "Shift+Tab", "a|", "-"},
		{"js", "Enter", "  a|", "  a\n  |"},
		{"js", "Enter", "a|", "-"},
		{"go", "Enter", "func a() {|}", "func a() {\n\t|\n}"},
		{"python", "Enter", "if a:|", "if a:\n    |"},
		{"js", "Enter", "é: {|", "é: {\n  |"},
		{"js", "/", "  a|", "  // a|"},
		{"js", "/", "  // a|", "  a|"},
		{"js", "/", "«a\n\n// b»", "«// a\n\n// // b»"},
		{"html", "/", "<p>|", "<!-- <p> -->|"},
		{"html", "/", "<!-- <p> -->|", "<p>|"},
		{"css", "/", "a{}|", "/* a{} */|"},
		{"json", "/", "1|", "-"},
		{"python", "/", "«a\nb\n»c", "«# a\n# b»\nc"},
	} {
		src, from, to := unmark(tt.was)
		e, ok := codeKey(src, tt.lang, tt.key, from, to)
		got := "-"
		if ok {
			got = src[:e.a] + e.put + src[e.b:]
			if e.from == e.to {
				got = got[:e.from] + "|" + got[e.from:]
			} else {
				got = got[:e.from] + "«" + got[e.from:e.to] + "»" + got[e.to:]
			}
		}
		if got != tt.want {
			t.Errorf("%s %s on %q: %q, want %q", tt.lang, tt.key, tt.was, got, tt.want)
		}
	}
	if got := lineNumbers("a\nb\n"); got != "1\n2\n3\n" {
		t.Errorf("numbers: %q", got)
	}
}

func unmark(s string) (string, int, int) {
	out, from, to := "", 0, 0
	for _, r := range s {
		switch r {
		case '|':
			from, to = len(out), len(out)
		case '«':
			from = len(out)
		case '»':
			to = len(out)
		default:
			out += string(r)
		}
	}
	return out, from, to
}
