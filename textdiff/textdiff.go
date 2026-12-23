// Package textdiff compares texts line by line, and joins two edits of one text.
package textdiff

import (
	"slices"
	"strings"
	"unicode"
)

// Line is a line of two texts compared: '+' only in the newer, '-' only
// in the older, ' ' in both.
type Line struct {
	Op   byte
	Text string
}

// Lines compares two texts.
func Lines(old, now string) []Line {
	a, b := strings.Split(old, "\n"), strings.Split(now, "\n")
	var head, tail []Line
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, Line{' ', a[0]})
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		tail = append(tail, Line{' ', a[len(a)-1]})
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	out := head
	if len(a)*len(b) > 4_000_000 { // too much to compare line by line
		for _, l := range a {
			out = append(out, Line{'-', l})
		}
		a = nil
	}
	// The longest run of lines they share, from the end.
	w := len(b) + 1
	n := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				n[i*w+j] = n[(i+1)*w+j+1] + 1
			} else {
				n[i*w+j] = max(n[(i+1)*w+j], n[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, Line{' ', a[i]})
			i++
			j++
		case i < len(a) && (j == len(b) || n[(i+1)*w+j] >= n[i*w+j+1]):
			out = append(out, Line{'-', a[i]})
			i++
		default:
			out = append(out, Line{'+', b[j]})
			j++
		}
	}
	for k := len(tail) - 1; k >= 0; k-- {
		out = append(out, tail[k])
	}
	return out
}

// hunk replaces the lines from At to End of a text.
type hunk struct {
	At, End int
	With    []string
}

func hunks(old, now string) (out []hunk) {
	at, open := 0, false
	for _, l := range Lines(old, now) {
		if l.Op == ' ' {
			at++
			open = false
			continue
		}
		if !open {
			out = append(out, hunk{At: at, End: at})
			open = true
		}
		h := &out[len(out)-1]
		if l.Op == '-' {
			at++
			h.End = at
		} else {
			h.With = append(h.With, l.Text)
		}
	}
	return out
}

// Merge makes the changes of two people to the same text. Where both changed
// the same lines, mine stay.
func Merge(base, mine, theirs string) string {
	text, _ := MergeTold(base, mine, theirs)
	return text
}

// MergeTold is Merge, and says what of theirs had to go: the lines they wrote,
// or those they took out with a "-" before each.
func MergeTold(base, mine, theirs string) (text string, lost []string) {
	a, b := single(hunks(base, mine)), single(hunks(base, theirs))
	lines := strings.Split(base, "\n")
	var out []string
	at := 0
	drop := func() {
		h := b[0]
		if b = b[1:]; slices.ContainsFunc(a, func(o hunk) bool { return o.At == h.At && o.End == h.End && slices.Equal(o.With, h.With) }) {
			return // both did the same
		}
		if len(h.With) > 0 {
			lost = append(lost, strings.Join(h.With, "\n"))
		} else {
			lost = append(lost, "-"+strings.Join(lines[h.At:h.End], "\n-"))
		}
	}
	put := func(l *[]hunk) {
		h := (*l)[0]
		out = append(append(out, lines[at:h.At]...), h.With...)
		at, *l = h.End, (*l)[1:]
	}
	for len(a) > 0 && len(b) > 0 {
		x, y := a[0], b[0]
		switch {
		case x.At == x.End && y.At == y.End && x.At == y.At: // both put something in here
			if !goesOn(y.With, x.With) {
				put(&b)
			} else {
				b = b[1:]
			}
			put(&a)
		case x.At < y.End && y.At < x.End:
			drop()
		case x.At < y.At || x.At == y.At && x.End <= y.End:
			put(&a)
		case y.At < at: // in what is replaced already
			drop()
		default:
			put(&b)
		}
	}
	for len(a) > 0 {
		put(&a)
	}
	for len(b) > 0 {
		if b[0].At < at {
			drop()
		} else {
			put(&b)
		}
	}
	return strings.Join(append(out, lines[at:]...), "\n"), lost
}

// goesOn tells whether some lines are others typed further: the same ones, but
// for more at the end, which may begin in the middle of a word.
func goesOn(from, to []string) bool {
	n := len(from)
	if n == 0 || n > len(to) || !slices.Equal(from[:n-1], to[:n-1]) || !strings.HasPrefix(to[n-1], from[n-1]) {
		return false
	}
	was := []rune(from[n-1])
	more := []rune(to[n-1])[len(was):]
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return len(more) == 0 || len(was) > 0 && word(was[len(was)-1]) && word(more[0])
}

// single parts the changes of several lines in place into one for each.
func single(l []hunk) (out []hunk) {
	for _, h := range l {
		if n := h.End - h.At; n > 1 && n == len(h.With) {
			for i := range n {
				out = append(out, hunk{h.At + i, h.At + i + 1, h.With[i : i+1]})
			}
		} else {
			out = append(out, h)
		}
	}
	return
}

// Words compares two texts word by word. Neighbours with the same Op are one
// Line, whose Text can have line ends in it.
func Words(old, now string) []Line {
	hide := strings.NewReplacer("\n", "\x00")
	tokens := func(s string) string {
		var out []string
		from, was := 0, 0 // 1 is a word, 2 space, 3 anything else
		for i, r := range s {
			kind := 3
			switch {
			case r == ' ' || r == '\n' || r == '\t' || r == '\u00a0':
				kind = 2
			case unicode.IsLetter(r) || unicode.IsDigit(r):
				kind = 1
			}
			if i > 0 && (kind != was || kind == 3) {
				out, from = append(out, hide.Replace(s[from:i])), i
			}
			was = kind
		}
		return strings.Join(append(out, hide.Replace(s[from:])), "\n")
	}
	var out []Line
	for _, l := range Lines(tokens(old), tokens(now)) {
		l.Text = strings.ReplaceAll(l.Text, "\x00", "\n")
		if n := len(out); n > 0 && out[n-1].Op == l.Op {
			out[n-1].Text += l.Text
		} else if l.Text != "" {
			out = append(out, l)
		}
	}
	// A space alone between two changes reads better as part of them.
	for i := 1; i+1 < len(out); i++ {
		if out[i].Op == ' ' && strings.TrimSpace(out[i].Text) == "" && out[i-1].Op != ' ' && out[i+1].Op != ' ' {
			out = append(out[:i], append([]Line{{'-', out[i].Text}, {'+', out[i].Text}}, out[i+1:]...)...)
			i++
		}
	}
	return Gather(out)
}

// Gather puts what was taken out between two unchanged parts before what
// came in there, each as one Line.
func Gather(l []Line) (out []Line) {
	gone, came := "", ""
	flush := func() {
		if gone != "" {
			out = append(out, Line{'-', gone})
		}
		if came != "" {
			out = append(out, Line{'+', came})
		}
		gone, came = "", ""
	}
	for _, v := range l {
		switch v.Op {
		case '-':
			gone += v.Text
		case '+':
			came += v.Text
		default:
			flush()
			out = append(out, v)
		}
	}
	flush()
	return
}

// Part is a stretch of two texts compared: the same lines in both, or lines
// that Old had and Now has in their place.
type Part struct {
	Same     bool
	Old, Now []string
}

// Parts compares two texts, as stretches.
func Parts(old, now string) []Part {
	l := stretches(old, now)
	// A line that is changed and a line below it that goes are two changes,
	// when the line between them could as well be the one that stays:
	// "a, blank, b" to "A" before a blank is a change to a, then b goes.
	for i := 0; i+1 < len(l); i++ {
		p, same := &l[i], &l[i+1]
		if p.Same || len(same.Now) == 0 {
			continue
		}
		k := min(len(p.Old), len(p.Now))
		if k == 0 {
			continue
		}
		more, gone := p.Now[k:], false
		if len(p.Old) > k {
			more, gone = p.Old[k:], true
		}
		if len(more) == 0 || more[0] != same.Now[0] {
			continue
		}
		rest := append(slices.Clone(more[1:]), more[0])
		second := Part{Now: rest}
		if gone {
			second = Part{Old: rest}
		}
		stay := Part{Same: true, Old: more[:1], Now: more[:1]}
		first := Part{Old: p.Old[:k], Now: p.Now[:k]}
		after := Part{Same: true, Old: same.Old[1:], Now: same.Now[1:]}
		next := []Part{first, stay, second}
		if len(after.Now) > 0 {
			next = append(next, after)
		}
		tail := slices.Clone(l[i+2:])
		if len(after.Now) == 0 && len(tail) > 0 { // two changes met
			next[2].Old, next[2].Now = append(next[2].Old, tail[0].Old...), append(next[2].Now, tail[0].Now...)
			tail = tail[1:]
		}
		l = append(append(l[:i:i], next...), tail...)
		i++
	}
	return l
}

func stretches(old, now string) (out []Part) {
	for _, l := range Lines(old, now) {
		same := l.Op == ' '
		if n := len(out); n == 0 || out[n-1].Same != same {
			out = append(out, Part{Same: same})
		}
		p := &out[len(out)-1]
		if l.Op != '+' {
			p.Old = append(p.Old, l.Text)
		}
		if l.Op != '-' {
			p.Now = append(p.Now, l.Text)
		}
	}
	return
}

// Join is the newer text with some of its changes put back.
func Join(l []Part, back func(i int) bool) string {
	var out []string
	for i, p := range l {
		if p.Same || !back(i) {
			out = append(out, p.Now...)
		} else {
			out = append(out, p.Old...)
		}
	}
	return strings.Join(out, "\n")
}

// Follow says which line of the newer text each line of the older one is, or
// -1 if it is gone. Lines that were changed in place are followed too.
func Follow(old, now string) []int {
	out := make([]int, strings.Count(old, "\n")+1)
	at, to := 0, 0
	for _, h := range hunks(old, now) {
		for ; at < h.At; at, to = at+1, to+1 {
			out[at] = to
		}
		for i := range h.End - h.At {
			if out[at] = -1; i < len(h.With) {
				out[at] = to + i
			}
			at++
		}
		to += len(h.With)
	}
	for ; at < len(out); at, to = at+1, to+1 {
		out[at] = to
	}
	return out
}
