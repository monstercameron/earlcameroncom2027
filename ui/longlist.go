package ui

import (
	"context"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"math"
	"strconv"
	"time"
)

// longList draws only the rows of a list that are near the screen; empty
// space stands in for the rest. Rows can be any height: each is measured
// once it is drawn, and until then guess stands in. When a row above the
// screen turns out taller or shorter than thought, the list scrolls by the
// difference, so what is being read stays put.
//
// (virtual.List in Werks and VirtualList in Widgets need every row's height
// up front: GoWebFrameWerks#213.)
type longList[T any] struct {
	scroll *h.ElRef // the element that scrolls; the list may be anywhere in it
	items  rx.Getter[[]T]
	key    func(T) string
	same   func(a, b T) bool                  // draws the same
	guess  func(row T, width float64) float64 // height in pixels
	draw   func(ctx context.Context, row rx.Read[longPart[T]]) h.Node
	space  h.Item // sets --ec-row-gap, the space under each row

	// Optional.
	keep  func() string      // a row to keep though it is off screen
	atEnd func() bool        // the end is in view and should stay there
	near  func(from, to int) // the rows now drawn

	box   *h.ElRef
	tick  *rx.Signal[int]
	parts []longPart[T] // as drawn
	size  map[string]float64
	width float64
}

// longPart is a drawn row, or the space for a run of rows that aren't.
type longPart[T any] struct {
	Key string
	Gap float64 // more than 0 for space
	Row T
	N   int // its place in the whole list, from 1
	Of  int
}

// longOver is how far past the screen rows are drawn, in pixels, at least.
const longOver = 700

func (l *longList[T]) node(ctx context.Context) h.Node {
	l.box, l.tick, l.size = &h.ElRef{}, rx.New(0), map[string]float64{}
	measure := watchRows(ctx, l.box, l.measured)
	if l.near != nil {
		rx.Effect(ctx, func(ctx context.Context, t *rx.Track) {
			l.tick.Get(t)
			n := len(l.items(t))
			rx.AfterCommit(ctx, func() {
				from, to := n, 0
				for _, p := range l.parts {
					if p.Gap == 0 {
						from, to = min(from, p.N-1), max(to, p.N)
					}
				}
				l.near(from, to)
			})
		})
	}
	return h.Div(longBox.Sheet(), l.space, h.Ref(l.box), h.ForSlice(func(t *rx.Track) []longPart[T] {
		l.tick.Get(t)
		l.parts = l.plan(l.items(t))
		return l.parts
	}, func(p longPart[T]) string { return p.Key }, l.unchanged, func(ctx context.Context, item rx.Read[longPart[T]], _ rx.Read[int]) h.Node {
		if item.Peek().Gap > 0 {
			return h.Div(longGap.Sheet(), h.Attr("aria-hidden", "true"), css.BindPx("--ec-gap", func(t *rx.Track) float64 { return item.Get(t).Gap }))
		}
		return h.Div(longRow.Sheet(), h.Attr("data-row", item.Peek().Key), h.OnMount(func(ctx context.Context, el *h.ElRef) { measure(ctx, el) }),
			l.draw(ctx, item))
	}))
}

func (l *longList[T]) unchanged(a, b longPart[T]) bool {
	return a.Gap == b.Gap && a.N == b.N && a.Of == b.Of && (a.Gap > 0 || l.same(a.Row, b.Row))
}

// height is a row's measured height, or the first guess at it: a guess that
// changed later, unseen, would move the rows below.
func (l *longList[T]) height(k string, row T) float64 {
	v, ok := l.size[k]
	if !ok {
		v = max(1, l.guess(row, l.width))
		l.size[k] = v
	}
	return v
}

// plan picks the rows to draw for where the list is scrolled to.
func (l *longList[T]) plan(rows []T) []longPart[T] {
	view := l.scroll.ClientHeight()
	if view <= 0 {
		view = 900
	}
	l.width = l.scroll.BoundingRect().Width
	top := 0.0 // of the screen, from the top of the list
	if l.atEnd != nil && l.atEnd() {
		for _, r := range rows {
			top += l.height(l.key(r), r)
		}
		top -= view
	} else if l.box.IsConnected() {
		top = l.scroll.BoundingRect().Top - l.box.BoundingRect().Top
	}
	// The row with the keyboard's focus stays, and so do all the drawn ones
	// while text is selected, which may run across them.
	focused, selecting := rowsInUse(l.box)
	held := map[string]bool{focused: true}
	if l.keep != nil {
		held[l.keep()] = true
	}
	if selecting {
		for _, p := range l.parts {
			held[p.Key] = true
		}
	}
	return planRows(rows, top, view, l.key, l.height, held)
}

// planRows is plan without the page: the rows within reach of a screen view
// tall at top, the held ones, and a gap for each run between.
func planRows[T any](rows []T, top, view float64, key func(T) string, height func(string, T) float64, held map[string]bool) []longPart[T] {
	over := max(longOver, view)
	out, y, gap, gaps := []longPart[T]{}, 0.0, 0.0, 0
	flush := func() {
		if gap > 0 {
			out = append(out, longPart[T]{Key: "gap " + strconv.Itoa(gaps), Gap: gap})
			gap = 0
		}
		gaps++
	}
	drawn := false
	for i, r := range rows {
		k := key(r)
		size := height(k, r)
		if y+size > top-over && y < top+view+over || held[k] {
			if !drawn {
				flush()
			}
			drawn = true
			out = append(out, longPart[T]{Key: k, Row: r, N: i + 1, Of: len(rows)})
		} else {
			drawn = false
			gap += size
		}
		y += size
	}
	flush()
	return out
}

// scrolled redraws when other rows have come within reach.
func (l *longList[T]) scrolled() {
	if l.tick == nil {
		return
	}
	next := l.plan(l.items(rx.Untracked()))
	if len(next) == len(l.parts) {
		same := true
		for i := range next {
			same = same && next[i].Key == l.parts[i].Key
		}
		if same {
			return
		}
	}
	l.tick.Update(func(n int) int { return n + 1 })
}

// reveal scrolls a row to the top of the screen. The rows on the way there
// may never have been measured, so it aims again until it lands.
func (l *longList[T]) reveal(ctx context.Context, k string) {
	var aim func(tries, still int)
	aim = func(tries, still int) {
		y, there := 0.0, false
		for _, r := range l.items(rx.Untracked()) {
			if there = l.key(r) == k; there {
				break
			}
			y += l.height(l.key(r), r)
		}
		if !there || !l.box.IsConnected() && tries > 4 {
			return
		}
		was := l.scroll.ScrollTop()
		l.scroll.SetScrollTop(was + l.box.BoundingRect().Top - l.scroll.BoundingRect().Top + y - 24)
		if math.Abs(l.scroll.ScrollTop()-was) < 1 {
			still++
		} else {
			still = 0
		}
		if still < 4 && tries < 40 {
			rx.After(ctx, 40*time.Millisecond, func() { aim(tries+1, still) })
		}
	}
	rx.AfterCommit(ctx, func() { aim(0, 0) })
}

// rowRect is a drawn row on the screen, top to bottom.
type rowRect struct {
	Key         string
	Top, Height float64
}

// measured takes the rows as they are laid out now, before they are painted.
func (l *longList[T]) measured(rows []rowRect) {
	was := map[string]float64{}
	for _, r := range l.items(rx.Untracked()) {
		k := l.key(r)
		was[k] = l.height(k, r)
	}
	shift := heightAbove(rows, was, l.scroll.BoundingRect().Top)
	for _, r := range rows {
		if _, ok := was[r.Key]; ok {
			l.size[r.Key] = r.Height
		}
	}
	switch {
	case l.atEnd != nil && l.atEnd():
		l.scroll.SetScrollTop(l.scroll.ScrollHeight())
	case math.Abs(shift) >= 0.5:
		l.scroll.SetScrollTop(l.scroll.ScrollTop() + shift)
	}
	// Rows added now would be painted once before they are measured, and
	// the text would twitch; rows added as a frame starts are not.
	nextFrame(l.scrolled)
}

// heightAbove is how much taller the rows that end above the screen's top edge
// have become. rows are where they are now; was has the heights that the
// scroll position was right for.
func heightAbove(rows []rowRect, was map[string]float64, edge float64) float64 {
	shift, grown := 0.0, 0.0
	for _, r := range rows {
		old, ok := was[r.Key]
		if !ok {
			continue
		}
		if r.Top-grown+old <= edge+1 {
			shift += r.Height - old
		}
		grown += r.Height - old
	}
	return shift
}
