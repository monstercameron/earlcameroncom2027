//go:build !js || !wasm

package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// A whiteboard is text too: one JSON object on each line, so that a change to
// a note is a change to a line. Who writes it can leave out where things are:
// Board puts them in their area, along their arrows, or in rows.

// BoardItem is one thing on a whiteboard.
type BoardItem struct {
	ID     string   `json:"id"`
	Type   string   `json:"type"` // one of BoardTypes
	Text   string   `json:"text,omitempty"`
	Color  string   `json:"color,omitempty"`
	In     string   `json:"in,omitempty"` // the area it belongs to
	From   string   `json:"from,omitempty"`
	To     string   `json:"to,omitempty"`
	Points [][2]int `json:"points,omitempty"` // of a drawn line
	X      *int     `json:"x,omitempty"`
	Y      *int     `json:"y,omitempty"`
	W      int      `json:"w,omitempty"`
	H      int      `json:"h,omitempty"`
}

var (
	BoardTypes  = []string{"note", "box", "ellipse", "diamond", "text", "area", "arrow", "pen"}
	BoardColors = []string{"yellow", "pink", "blue", "green", "orange", "purple", "grey", "white"}
	boardID     = regexp.MustCompile(`^[\w.:-]{1,60}$`)
)

const (
	boardFar  = 200_000 // how far from the middle something can be
	boardMost = 3000    // things on one board
	boardGap  = 20
	boardHead = 44 // an area's title
)

func boardSize(kind string) (w, h int) {
	switch kind {
	case "box", "ellipse", "diamond":
		return 170, 90
	case "text":
		return 220, 40
	case "area":
		return 400, 300
	}
	return 170, 120
}

// Board reads a whiteboard and gives everything on it a place. The error says
// which line is wrong; the rest is there all the same.
func Board(text string) ([]BoardItem, error) {
	var out []BoardItem
	var wrong error
	say := func(n int, format string, a ...any) {
		if wrong == nil {
			wrong = fmt.Errorf("line %d: %s", n+1, fmt.Sprintf(format, a...))
		}
	}
	at := map[string]int{}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(strings.TrimSpace(line), ",")
		if line == "" || line == "[" || line == "]" {
			continue
		}
		var raw struct {
			BoardItem
			Points [][2]float64 `json:"points"`
			X      *float64     `json:"x"`
			Y      *float64     `json:"y"`
			W      float64      `json:"w"`
			H      float64      `json:"h"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			say(n, "it isn't one JSON object: %v", err)
			continue
		}
		it := raw.BoardItem
		for _, p := range raw.Points {
			it.Points = append(it.Points, [2]int{whole(p[0]), whole(p[1])})
		}
		if raw.X != nil && raw.Y != nil {
			x, y := whole(*raw.X), whole(*raw.Y)
			it.X, it.Y = &x, &y
		}
		if it.W, it.H = whole(raw.W), whole(raw.H); it.W < 0 || it.H < 0 {
			it.W, it.H = 0, 0
		}
		if msg := it.wrong(); msg != "" {
			say(n, "%s", msg)
			continue
		}
		if i, ok := at[it.ID]; ok {
			say(n, "the id %q is used twice", it.ID)
			out[i] = it
			continue
		}
		at[it.ID] = len(out)
		out = append(out, it)
	}
	if len(out) > boardMost {
		say(boardMost, "a board holds up to %d things", boardMost)
		out = out[:boardMost]
	}
	out = slices.DeleteFunc(out, func(it BoardItem) bool {
		if it.Type != "arrow" {
			return false
		}
		_, a := at[it.From]
		_, b := at[it.To]
		if !a || !b {
			if wrong == nil {
				wrong = fmt.Errorf("the arrow %q goes from or to something that isn't there", it.ID)
			}
			return true
		}
		return false
	})
	arrange(out)
	return out, wrong
}

func whole(f float64) int { return int(math.Round(max(-boardFar, min(boardFar, f)))) }

func (it *BoardItem) wrong() string {
	switch {
	case !boardID.MatchString(it.ID):
		return "it needs an id of letters and digits"
	case !slices.Contains(BoardTypes, it.Type):
		return fmt.Sprintf("the type %q isn't one of %s", it.Type, strings.Join(BoardTypes, ", "))
	case len(it.Text) > 8000:
		return "its text is too long"
	case it.Type == "pen" && (len(it.Points) < 2 || len(it.Points) > 5000):
		return "a drawn line needs between 2 and 5,000 points"
	case it.Type == "arrow" && (it.From == "" || it.To == "" || it.From == it.To):
		return "an arrow needs from and to, two ids"
	}
	if !slices.Contains(BoardColors, it.Color) {
		it.Color = ""
	}
	if it.In == it.ID {
		it.In = ""
	}
	return ""
}

func (it BoardItem) placed() bool { return it.X != nil && it.Y != nil }
func (it BoardItem) solid() bool  { return it.Type != "arrow" && it.Type != "pen" }

// arrange gives a spot to what has none.
func arrange(l []BoardItem) {
	put := func(i, x, y int) { l[i].X, l[i].Y = &x, &y }
	at := map[string]int{}
	inside := map[string][]int{}
	for i := range l {
		if at[l[i].ID] = i; !l[i].solid() {
			l[i].X, l[i].Y, l[i].W, l[i].H, l[i].In = nil, nil, 0, 0, ""
		}
	}
	free := 0
	for i := range l {
		it := &l[i]
		if !it.solid() {
			continue
		}
		if j, ok := at[it.In]; it.In != "" && (!ok || l[j].Type != "area" || it.Type == "area") {
			it.In = ""
		}
		w, h := boardSize(it.Type)
		if it.W == 0 && it.Type != "area" {
			it.W = w
		}
		if it.H == 0 && it.Type != "area" {
			it.H = h
		}
		if it.In != "" {
			inside[it.In] = append(inside[it.In], i)
		}
		if !it.placed() {
			free++
		}
	}
	// What an area holds goes in rows under its title, and it grows to fit.
	fill := func(i int) {
		a, kids := &l[i], inside[l[i].ID]
		w, h := boardSize("area")
		if a.W == 0 {
			cols := min(3, max(2, len(kids)/4+1))
			if a.W = w; len(kids) > 0 {
				a.W = boardGap
				for k := range min(cols, len(kids)) {
					a.W += l[kids[k]].W + boardGap
				}
				a.W = max(a.W, 240)
			}
		}
		if a.H == 0 {
			if a.H = h; len(kids) > 0 {
				a.H = boardHead + boardGap
			}
		}
		if !a.placed() {
			return
		}
		x, y, row := *a.X+boardGap, *a.Y+boardHead, 0
		var taken []BoardItem
		for _, k := range kids {
			if l[k].placed() {
				taken = append(taken, l[k])
			}
		}
		for _, k := range kids {
			it := &l[k]
			if it.placed() {
				continue
			}
			for {
				if x+it.W > *a.X+a.W && x > *a.X+boardGap {
					x, y, row = *a.X+boardGap, y+row+boardGap, 0
				}
				hit := slices.IndexFunc(taken, func(o BoardItem) bool {
					return x < *o.X+o.W && *o.X < x+it.W && y < *o.Y+o.H && *o.Y < y+it.H
				})
				if hit < 0 {
					break
				}
				o := taken[hit]
				row = max(row, *o.Y+o.H-y)
				x = *o.X + o.W + boardGap
			}
			put(k, x, y)
			x, row = x+it.W+boardGap, max(row, it.H)
			taken = append(taken, *it)
		}
		for _, k := range kids {
			a.W = max(a.W, *l[k].X+l[k].W+boardGap-*a.X)
			a.H = max(a.H, *l[k].Y+l[k].H+boardGap-*a.Y)
		}
	}
	for i := range l {
		if l[i].Type == "area" && l[i].placed() {
			fill(i)
		}
	}
	if free == 0 {
		return
	}
	// New things go below what is there.
	top, left := 0, 0
	for _, it := range l {
		if it.solid() && it.placed() {
			top = max(top, *it.Y+it.H+3*boardGap)
			left = min(left, *it.X)
		}
	}
	x, y, row, n := left, top, 0, 0
	for i := range l {
		if l[i].Type != "area" || l[i].placed() {
			continue
		}
		if n == 3 {
			x, y, row, n = left, y+row+2*boardGap, 0, 0
		}
		put(i, x, y)
		fill(i)
		x, row, n = x+l[i].W+2*boardGap, max(row, l[i].H), n+1
	}
	if n > 0 {
		x, y = left, y+row+3*boardGap
	}
	// Along their arrows, one column for each step; the others in rows.
	step, linked := map[string]int{}, map[string]bool{}
	for range len(l) {
		moved := false
		for _, it := range l {
			if it.Type == "arrow" {
				linked[it.From], linked[it.To] = true, true
				if s := step[it.From] + 1; s > step[it.To] && s < 12 {
					step[it.To], moved = s, true
				}
			}
		}
		if !moved {
			break
		}
	}
	down, low := map[int]int{}, y
	for i := range l {
		it := &l[i]
		if it.placed() || !it.solid() || !linked[it.ID] {
			continue
		}
		s := step[it.ID]
		put(i, left+s*(170+90), y+down[s])
		down[s] += it.H + 2*boardGap
		low = max(low, y+down[s])
	}
	x, y, row, n = left, low, 0, 0
	for i := range l {
		it := &l[i]
		if it.placed() || !it.solid() {
			continue
		}
		if n == 5 {
			x, y, row, n = left, y+row+boardGap, 0, 0
		}
		put(i, x, y)
		x, row, n = x+it.W+boardGap, max(row, it.H), n+1
	}
}

// BoardText is a whiteboard as it is kept.
func BoardText(l []BoardItem) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	for _, it := range l {
		_ = e.Encode(it)
	}
	return b.String()
}

// BoardEdit is a change that the owner makes on the board.
type BoardEdit struct {
	Do    string      // "", restore or all
	Items []BoardItem // to add, or to put in the place of those with their ids
	Gone  []string    // ids to take away
	Text  string      // the board as it was, to restore it
	Now   string      // what the change made of it that is taken back
	All   []BoardEdit
}

// EditBoard makes a change to a board.
func EditBoard(text string, e BoardEdit) (string, error) {
	switch e.Do {
	case "restore":
		return takeBack("board", e.Now, e.Text, text), nil
	case "all":
		for _, v := range e.All {
			if v.Do == "all" {
				continue
			}
			if t, err := EditBoard(text, v); err == nil { // one that can't be made doesn't take the rest along
				text = t
			}
		}
		return text, nil
	case "":
	default:
		return text, errors.New("a board has no such change")
	}
	l, err := Board(text)
	if err != nil {
		return text, fmt.Errorf("the board's text has a mistake, so it can only be changed there: %w", err)
	}
	for _, it := range e.Items {
		if msg := it.wrong(); msg != "" {
			return text, errors.New(msg)
		}
		if i := slices.IndexFunc(l, func(o BoardItem) bool { return o.ID == it.ID }); i >= 0 {
			l[i] = it
		} else {
			l = append(l, it)
		}
	}
	l = slices.DeleteFunc(l, func(it BoardItem) bool { return slices.Contains(e.Gone, it.ID) })
	have := map[string]bool{}
	for _, it := range l {
		have[it.ID] = true
	}
	l = slices.DeleteFunc(l, func(it BoardItem) bool { return it.Type == "arrow" && (!have[it.From] || !have[it.To]) })
	if len(l) > boardMost {
		return text, fmt.Errorf("a board holds up to %d things", boardMost)
	}
	arrange(l)
	return BoardText(l), nil
}
