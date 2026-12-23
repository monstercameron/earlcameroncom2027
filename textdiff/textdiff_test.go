package textdiff

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func TestDiff(t *testing.T) {
	join := func(l []Line) (s string) {
		for _, d := range l {
			s += string(d.Op) + d.Text + "|"
		}
		return s
	}
	for _, c := range [][3]string{
		{"a\nb\nc", "a\nx\nc", " a|-b|+x| c|"},
		{"a", "a", " a|"},
		{"a\nb", "a\nb\nc", " a| b|+c|"},
		{"one\ntwo\nthree\nfour", "two\nfour\nfive", "-one| two|-three| four|+five|"},
	} {
		if got := join(Lines(c[0], c[1])); got != c[2] {
			t.Errorf("diff(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestMerge(t *testing.T) {
	for _, c := range [][4]string{
		{"a\nb\nc\nd", "A\nb\nc\nd", "a\nb\nc\nD", "A\nb\nc\nD"},
		{"a\nb\nc", "a\nb\nc", "a\nx\nc", "a\nx\nc"},
		{"a\nb\nc", "a\nx\nc", "a\nb\nc", "a\nx\nc"},
		{"a\nb\nc", "a\nmine\nc", "a\ntheirs\nc", "a\nmine\nc"},
		{"a\nb\nc\nd\ne", "a!\nb\nc\nd\ne", "a!\nb\nc\nd\nnew\ne", "a!\nb\nc\nd\nnew\ne"},
		{"a\nb\nc\nd", "b\nc\nd", "a\nb\nc\nd\ne", "b\nc\nd\ne"},
		{"a", "a\nmore", "", "\nmore"},
	} {
		if got := Merge(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("Merge(%q, %q, %q) = %q, want %q", c[0], c[1], c[2], got, c[3])
		}
	}
}

func TestWords(t *testing.T) {
	show := func(l []Line) (s string) {
		for _, v := range l {
			s += string(v.Op) + "[" + v.Text + "]"
		}
		return
	}
	for _, v := range [][3]string{
		{"The boat is red.", "The boat is blue.", " [The boat is ]-[red]+[blue] [.]"},
		{"one two three", "one 2 3 three", " [one ]-[two]+[2 3] [ three]"},
		{"a\nb", "a\nc", " [a\n]-[b]+[c]"},
		{"red fish", "blue bird", "-[red fish]+[blue bird]"},
		{"", "new", "+[new]"},
		{"same", "same", " [same]"},
	} {
		got := show(Words(v[0], v[1]))
		if got != v[2] {
			t.Errorf("%q to %q: %s, want %s", v[0], v[1], got, v[2])
		}
	}
	if p := Parts("a\n\nb\n\nc", "A\n\nc"); len(p) != 4 || p[0].Now[0] != "A" || len(p[2].Now) != 0 || p[2].Old[0] != "b" {
		t.Error(p)
	}
	r := rand.New(rand.NewSource(1))
	for range 3000 { // whatever is split, both texts are still there
		text := func() string {
			var l []string
			for range 1 + r.Intn(8) {
				l = append(l, []string{"", "", "a", "b", "c"}[r.Intn(5)])
			}
			return strings.Join(l, "\n")
		}
		a, b := text(), text()
		p := Parts(a, b)
		if got := Join(p, func(int) bool { return false }); got != b {
			t.Fatalf("%q to %q: now is %q", a, b, got)
		}
		if got := Join(p, func(int) bool { return true }); got != a {
			t.Fatalf("%q to %q: old is %q", a, b, got)
		}
		for i := 1; i < len(p); i++ {
			if p[i].Same == p[i-1].Same {
				t.Fatalf("%q to %q: %v", a, b, p)
			}
		}
	}
	p := Parts("a\nb\nc\nd\ne", "a\nB\nc\ne\nf")
	if len(p) != 6 || Join(p, func(int) bool { return false }) != "a\nB\nc\ne\nf" || Join(p, func(int) bool { return true }) != "a\nb\nc\nd\ne" || Join(p, func(i int) bool { return i == 1 }) != "a\nb\nc\ne\nf" {
		t.Error(p)
	}
}

func TestMergeBeside(t *testing.T) {
	for _, tc := range [][4]string{ // base, mine, theirs, both
		{"a\nb\nc", "a\nB\nc", "a\nb\nC", "a\nB\nC"},
		{"a\nb\nc", "a\nx\nb\nc", "a\nB\nc", "a\nx\nB\nc"},
		{"a\nb\nc", "a\nb\nx\nc", "a\nB\nc", "a\nB\nx\nc"},
		{"a\nb\nc", "a\nx\nb\nc", "a\ny\nb\nc", "a\ny\nx\nb\nc"},
		{"a\nb", "a\n- Milk chocolate\nb", "a\n- Milk\nb", "a\n- Milk\n- Milk chocolate\nb"},
		{"a\nb", "a\nhello\nb", "a\nhel\nb", "a\nhello\nb"},
		{"a\nb", "a\nx\nb", "a\nx\nb", "a\nx\nb"},
		{"a\nb\nc\nd", "a\nb\nC\nd", "A\nB\nc2\nD", "A\nB\nC\nD"},
		{"a\nb\nc", "a\nc", "a\nB\nc", "a\nc"},
		{"", "x", "", "x"}, {"", "x", "y", "x"},
	} {
		if got := Merge(tc[0], tc[1], tc[2]); got != tc[3] {
			t.Errorf("%q\n got %q\nwant %q", tc[:3], got, tc[3])
		}
	}
}

func TestFollow(t *testing.T) {
	for _, tc := range []struct {
		old, now string
		want     []int
	}{{"a\nb\nc", "x\na\nb\nc", []int{1, 2, 3}}, {"a\nb\nc", "a\nc", []int{0, -1, 1}}, {"a\nb\nc", "a\nB\nc", []int{0, 1, 2}}, {"a", "a", []int{0}}} {
		if got := Follow(tc.old, tc.now); !slices.Equal(got, tc.want) {
			t.Errorf("%q to %q: %v", tc.old, tc.now, got)
		}
	}
}
