//go:build !js || !wasm

package chat

import (
	"slices"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// Two people's changes to one deck or one board, put together slide by slide
// and thing by thing; and several changes in a row that were made before the
// first one showed.

// view is what an editor has made of a text that it was shown and hasn't seen
// anew since: what waits in line was made to that, and not to the text as it
// was shown.
type view struct {
	at, was string // the text as it was shown, and its stamp
	text    string
	went    []int // where the slides, or the tags of a page, are that were on screen; nil for where they were
}

// seen is where one of them is now, or -1.
func (v view) seen(i int) int {
	if v.went == nil || i < 0 {
		return i
	}
	if i >= len(v.went) {
		return -1
	}
	return v.went[i]
}

// shift notes that much was put in at a place, or taken out if it is less
// than none, of n that there were.
func (v *view) shift(at, much, n int) {
	if v.went == nil {
		v.went = make([]int, n)
		for i := range v.went {
			v.went[i] = i
		}
	}
	for i, to := range v.went {
		switch {
		case to < at:
		case to < at-much:
			v.went[i] = -1
		default:
			v.went[i] = to + much
		}
	}
}

// again finds things anew after a change to the whole text, such as one taken
// back. What is as it was shown needs no finding.
func (v *view) again(find func(was, now string) []int) {
	if v.went = nil; v.text != v.was {
		v.went = find(v.was, v.text)
	}
}

func slidesWent(was, now string) []int { return lineUpSlides(Slides(was), Slides(now)) }

func tagsWent(was, now string) []int {
	list := func(s string) string {
		var out []string
		for _, t := range pageTags(s) {
			out = append(out, strings.Join(strings.Fields(s[t.from:t.to]), " "))
		}
		return strings.Join(out, "\n")
	}
	return textdiff.Follow(list(was), list(now))
}

// deck makes a change to a deck as the editor sees it.
func (v *view) deck(e SlideEdit) error {
	if v.went != nil && !slices.Contains([]string{"theme", "restore", "all"}, e.Do) {
		if e.Slide = v.seen(e.Slide); e.Slide < 0 {
			return errGone
		}
		if e.Do == "move" {
			if to := v.seen(e.To); to >= 0 {
				e.To = to
			}
		}
	}
	was := len(Slides(v.text))
	text, err := EditDeck(v.text, e)
	if err != nil {
		return err
	}
	v.text = text
	more := len(Slides(text)) - was
	switch e.Do {
	case "restore", "all":
		v.again(slidesWent)
	case "add", "copy", "text":
		if more != 0 {
			v.shift(e.Slide+1, more, was)
		}
	case "delete":
		v.shift(e.Slide, more, was)
	case "move":
		if e.To < 0 || e.To >= was {
			return nil
		}
		v.shift(0, 0, was)
		for i, at := range v.went {
			switch {
			case at == e.Slide:
				v.went[i] = e.To
			case at > e.Slide && at <= e.To:
				v.went[i]--
			case at < e.Slide && at >= e.To:
				v.went[i]++
			}
		}
	}
	return nil
}

// page makes a change to a page as the editor sees it.
func (v *view) page(kind string, e TouchEdit) error {
	if e.Do != "restore" && e.Do != "all" && e.At >= 0 {
		if e.At = v.seen(e.At); e.At < 0 {
			return errGone
		}
	}
	was := len(pageTags(v.text))
	text, err := EditPage(kind, v.text, e)
	if err != nil {
		return err
	}
	v.text = text
	switch more := len(pageTags(text)) - was; e.Do {
	case "restore", "all":
		v.again(tagsWent)
	case "remove":
		v.shift(e.At, more, was)
	case "copy":
		v.shift(e.At+more, more, was)
	}
	return nil
}

// ---- Decks -------------------------------------------------------------------------------------

// lineUpSlides says where the slides of a deck are in a newer one, or -1.
func lineUpSlides(was, now []Slide) []int {
	lines := func(s Slide) (map[string]bool, string) {
		out, head := map[string]bool{}, ""
		for _, l := range strings.Split(s.Body+"\n"+s.Notes, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				if out[l] = true; head == "" {
					head = l
				}
			}
		}
		return out, head
	}
	type side struct {
		has  map[string]bool
		head string
	}
	read := func(l []Slide) (out []side, whole []string) {
		for _, s := range l {
			has, head := lines(s)
			out, whole = append(out, side{has, head}), append(whole, s.text())
		}
		return
	}
	a, ta := read(was)
	b, tb := read(now)
	out := uncrossed(len(a), len(b), func(i, j int) float64 {
		if ta[i] == tb[j] {
			return 2
		}
		same := 0
		for l := range a[i].has {
			same += btoi(b[j].has[l])
		}
		v := 2 * float64(same) / float64(max(len(a[i].has)+len(b[j].has), 1))
		if a[i].head == b[j].head && a[i].head != "" {
			v += 0.5
		}
		return v
	})
	return fill(pastOthers(out, ta, tb), len(b))
}

// joinDecks makes the changes of two people to one deck. Where both changed
// the same lines mine stay, and lost says what of theirs had to go.
func joinDecks(base, mine, theirs string) (text string, lost []string) {
	tb, b := Deck(base)
	tm, m := Deck(mine)
	tt, t := Deck(theirs)
	pick := func(b, m, t string) string {
		if m == b {
			return t
		}
		return m
	}
	merge := func(b, m, t string) string {
		if m == b || t == b || m == t {
			return pick(b, m, t)
		}
		out, gone := textdiff.MergeTold(b, m, t)
		lost = append(lost, gone...)
		return out
	}
	rm, rt := lineUpSlides(b, m), lineUpSlides(b, t)
	var out []Slide
	for _, s := range slots(rm, rt, len(m), len(t),
		func(i int) bool { return m[rm[i]] != b[i] },
		func(i int) bool { return t[rt[i]] != b[i] },
		func(x, y int) bool { return m[x] == t[y] }) {
		switch {
		case s.t < 0:
			out = append(out, m[s.m])
		case s.m < 0:
			out = append(out, t[s.t])
		case s.b < 0:
			out = append(out, m[s.m])
		default:
			b, m, t := b[s.b], m[s.m], t[s.t]
			out = append(out, Slide{Layout: pick(b.Layout, m.Layout, t.Layout), Body: merge(b.Body, m.Body, t.Body), Notes: merge(b.Notes, m.Notes, t.Notes)})
		}
	}
	return DeckText(pick(tb, tm, tt), out), lost
}

// ---- Boards -------------------------------------------------------------------------------------

// joinBoards makes the changes of two people to one board: things that both
// changed get what each did to them, and where that is the same, mine.
func joinBoards(base, mine, theirs string) (string, bool) {
	b, err := Board(base)
	m, err2 := Board(mine)
	t, err3 := Board(theirs)
	if err != nil || err2 != nil || err3 != nil {
		return "", false
	}
	find := func(l []BoardItem, id string) int {
		return slices.IndexFunc(l, func(it BoardItem) bool { return it.ID == id })
	}
	joined := joinItems(base, m, theirs)
	var out []BoardItem
	for i, it := range m {
		if find(t, it.ID) >= 0 || find(b, it.ID) < 0 || !sameItem(b[find(b, it.ID)], it) { // or they took it away
			out = append(out, joined[i])
		}
	}
	for _, it := range t {
		if k := find(b, it.ID); find(m, it.ID) < 0 && (k < 0 || !sameItem(b[k], it)) {
			out = append(out, it)
		}
	}
	return BoardText(out), true
}

func sameItem(a, b BoardItem) bool {
	return BoardText([]BoardItem{a}) == BoardText([]BoardItem{b})
}
