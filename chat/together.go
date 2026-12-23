//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// A canvas can be open in more than one place. Each editor says which text it
// showed when it made a change, so that the change is put together with what
// has come from elsewhere since, and nobody's work is lost.

// editors remembers who changed each canvas last, and the texts they were
// shown. After a restart nobody is known, which only costs a version.
type editors struct {
	mu   sync.Mutex // held through a change, from reading the text to writing it
	last map[string]string
	view map[string]view       // by canvas and editor
	seen map[string][]seenText // by canvas, the newest last
}

// seenText is a text that somebody was shown, and how it came to be: more
// than one way, if it became the same again.
type seenText struct {
	stamp, text string
	ways        []textWay
}

// textWay is a step from one text to another.
type textWay struct {
	from, by string     // the stamp of the one before, and the editor that changed it
	edit     *SheetEdit // what it did, if that is known exactly
	text     string     // what came of it
}

const (
	mostSeen     = 40
	mostSeenSize = 8 << 20 // of the texts of one canvas
	mostSeenDocs = 50
)

// Stamp stands for a text that an editor was shown.
func Stamp(text string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	return strconv.FormatUint(h.Sum64(), 36)
}

// Shown remembers a text that somebody can change now, and gives its stamp.
func (s *Store) Shown(id, text string) string {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	if t, ok := s.edits.find(id, Stamp(text)); ok {
		return s.edits.shown(id, t)
	}
	return s.edits.shown(id, seenText{text: text})
}

func (e *editors) shown(id string, t seenText) string {
	if e.seen == nil {
		e.seen, e.last, e.view = map[string][]seenText{}, map[string]string{}, map[string]view{}
	}
	if _, ok := e.seen[id]; !ok && len(e.seen) >= mostSeenDocs {
		for k := range e.seen { // any other one
			delete(e.seen, k)
			for v := range e.view {
				if strings.HasPrefix(v, k+" ") {
					delete(e.view, v)
				}
			}
			break
		}
	}
	t.stamp = Stamp(t.text)
	if was, ok := e.find(id, t.stamp); ok {
		for _, w := range was.ways {
			if len(t.ways) < 10 && !slices.ContainsFunc(t.ways, func(o textWay) bool { return o.from == w.from }) {
				t.ways = append(t.ways, w)
			}
		}
	}
	l := append(slices.DeleteFunc(e.seen[id], func(o seenText) bool { return o.stamp == t.stamp }), t)
	size := 0
	for i := len(l) - 1; i >= 0; i-- {
		if size += len(l[i].text); i < len(l)-1 && (size > mostSeenSize || len(l)-i > mostSeen) {
			l = slices.Clone(l[i+1:])
			break
		}
	}
	e.seen[id] = l
	return t.stamp
}

func (e *editors) find(id, stamp string) (seenText, bool) {
	i := slices.IndexFunc(e.seen[id], func(t seenText) bool { return t.stamp == stamp })
	if i < 0 {
		return seenText{}, false
	}
	return e.seen[id][i], true
}

// trail is how one text became another, step by step and the shortest way, if
// that is known.
func (e *editors) trail(id, from, to string) ([]textWay, bool) {
	type spot struct {
		at  string
		way []textWay
	}
	line, been := []spot{{at: to}}, map[string]bool{to: true}
	for len(line) > 0 {
		s := line[0]
		if line = line[1:]; s.at == from {
			slices.Reverse(s.way)
			return s.way, true
		}
		t, _ := e.find(id, s.at)
		for _, w := range t.ways {
			if !been[w.from] {
				been[w.from] = true
				w.text = t.text
				line = append(line, spot{w.from, append(slices.Clone(s.way), w)})
			}
		}
	}
	return nil, false
}

// LastEditor is the editor that changed a canvas last, if it was one.
func (s *Store) LastEditor(id string) string {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	return s.edits.last[id]
}

// CanvasEdit is a change the owner makes to a canvas.
type CanvasEdit struct {
	ID     string  // it is made once, however often it is sent
	By     string  // the editor it was made in
	Amend  bool    // it is one of many small ones, which share a version
	At     string  // the Stamp of the text it was made to
	Base   *string // or that text itself
	Change func(was string) (string, error)
	Sheet  *SheetEdit // in the place of Change, for a sheet
	Board  *BoardEdit // and for a board
	Deck   *SlideEdit // a deck
	Page   *TouchEdit // or a page
}

// ErrNoBase is returned for a change to a text that isn't known any more. It
// has to be sent again with that text.
var ErrNoBase = errors.New("chat: what this was changed from isn't known any more")

var errGone = errors.New("chat: what this was meant for was deleted elsewhere meanwhile")

// Refused is why a change can't be made, for the owner to read.
type Refused struct{ error }

func (e *Refused) Unwrap() error { return e.error }

// Seen is the text that an editor shows, if it is still known.
func (s *Store) Seen(id, stamp string) (string, bool) {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	t, ok := s.edits.find(id, stamp)
	return t.text, ok
}

// SeenSlide is the text of a slide that an editor shows, with what the editor
// has done to it since. It isn't ok if the slide is gone.
func (s *Store) SeenSlide(id, by, stamp, now string, n int) (string, bool) {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	if v, ok := s.edits.view[id+" "+by]; ok && by != "" && v.at == stamp {
		now, n = v.text, v.seen(n)
	} else if t, ok := s.edits.find(id, stamp); ok {
		now = t.text
	}
	if n < 0 || n >= len(Slides(now)) {
		return "", false
	}
	return SlideText(now, n), true
}

// SheetWent says where the sheets of a spreadsheet, their rows and their
// columns went, by number; -1 for what is gone. It is nil if all are where
// they were.
type SheetWent struct {
	Tabs []int   `json:"tabs"`
	Rows [][]int `json:"rows"`
	Cols [][]int `json:"cols"`
}

// WentFrom finds that out for two texts.
func WentFrom(was, now string) *SheetWent {
	f := follow(Sheets(was), Sheets(now))
	stay := func(l []int) bool {
		for i, at := range l {
			if i != at {
				return false
			}
		}
		return true
	}
	still := stay(f.sheets)
	for i := range f.sheets {
		still = still && stay(f.rows[i]) && stay(f.cols[i])
	}
	if still {
		return nil
	}
	return &SheetWent{f.sheets, f.rows, f.cols}
}

// CanvasSaved is what came of it. Joined says that something had changed
// elsewhere meanwhile.
type CanvasSaved struct {
	Was, Text, Stamp string
	N                int
	Joined           bool
}

// EditCanvas makes the change, together with what has changed since. The
// newest version takes it in if the same editor wrote that a while ago at
// most; otherwise there is a new one. If Change fails, Was is still filled in.
func (s *Store) EditCanvas(ctx context.Context, a Canvas, e CanvasEdit) (out CanvasSaved, err error) {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	var by string
	var at int64
	if err := s.db.QueryRowContext(ctx, `SELECT content, n, by, created_at FROM canvas_versions WHERE canvas_id = ? ORDER BY n DESC LIMIT 1`, a.ID).Scan(&out.Was, &out.N, &by, &at); err != nil {
		return out, err
	}
	done := false
	if e.ID != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT 1 FROM canvas_edits WHERE id = ?`, a.ID+" "+e.ID).Scan(&done)
	}
	if done { // the answer was lost on its way
		out.Text, out.Joined = out.Was, true
		out.Stamp = s.edits.keep(a.ID, out.Was)
		return out, nil
	}
	base, known := out.Was, true
	if e.Base != nil {
		base = *e.Base
	} else if e.At != "" && e.At != Stamp(out.Was) {
		var t seenText
		if t, known = s.edits.find(a.ID, e.At); known {
			base = t.text
		}
	}
	way, sure := s.edits.trail(a.ID, Stamp(base), Stamp(out.Was))
	out.Joined = !sure || slices.ContainsFunc(way, func(t textWay) bool { return t.by != e.By })
	// What this editor did since it was shown that text is on its screen.
	mine := view{at: Stamp(base), was: base, text: base}
	if v, ok := s.edits.view[a.ID+" "+e.By]; ok && e.By != "" && v.at == mine.at && e.At != "" {
		mine = v
	}
	base = mine.text
	switch {
	case !known:
		err = ErrNoBase
	case e.Board != nil:
		in := *e.Board
		if mine.text, err = EditBoard(base, in); err == nil {
			in.Items = joinItems(base, in.Items, out.Was)
		}
		out.Text, err = EditBoard(out.Was, in)
	case e.Deck != nil || e.Page != nil:
		if e.Deck != nil {
			err = mine.deck(*e.Deck)
		} else {
			err = mine.page(a.Kind, *e.Page)
		}
		if out.Text = mine.text; err == nil && base != out.Was {
			out.Text = MergeCanvas(a.Kind, base, out.Text, out.Was)
		}
	case e.Sheet != nil:
		in, ok := e.Sheet.moved(base, out.Was, way, sure)
		if !ok {
			err = errGone
			break
		}
		e.Sheet = &in
		out.Text, err = EditSheet(out.Was, in)
	default:
		if out.Text, err = e.Change(base); err == nil && base != out.Was {
			out.Text = MergeCanvas(a.Kind, base, out.Text, out.Was)
		}
	}
	if err != nil && err != ErrNoBase {
		err = &Refused{err}
	}
	if err != nil {
		return out, err
	}
	switch {
	case e.Amend && out.Text == out.Was:
	case e.Amend && by == "owner" && e.By != "" && s.edits.last[a.ID] == e.By && s.now().Sub(ms(at)) <= 30*time.Minute:
		if err = s.exec(ctx, `UPDATE canvas_versions SET content = ? WHERE canvas_id = ? AND n = ?`, out.Text, a.ID, out.N); err == nil {
			err = s.canvasSet(ctx, a.ID, "updated_at", s.now().UnixMilli())
		}
	default:
		_, out.N, err = s.putCanvas(ctx, a, out.Text, "", e.Sheet == nil)
	}
	if err != nil {
		return out, err
	}
	if out.Text == out.Was {
		out.Stamp = s.edits.keep(a.ID, out.Text)
	} else {
		out.Stamp = s.edits.shown(a.ID, seenText{text: out.Text, ways: []textWay{{from: Stamp(out.Was), by: e.By, edit: e.Sheet}}})
		s.edits.last[a.ID] = e.By
	}
	if mine.text == mine.was { // it is on screen as it is, so the next change means what it says
		delete(s.edits.view, a.ID+" "+e.By)
	} else if e.By != "" && e.At != "" && e.Sheet == nil {
		if len(s.edits.view) > 100 {
			clear(s.edits.view) // which only parts changes that wait right now
		}
		s.edits.view[a.ID+" "+e.By] = mine
	}
	if e.ID != "" {
		if err := s.exec(ctx, `INSERT OR IGNORE INTO canvas_edits (id, canvas_id, at) VALUES (?, ?, ?)`, a.ID+" "+e.ID, a.ID, s.now().UnixMilli()); err != nil {
			return out, err
		}
	}
	if a.Kind == "sheet" && e.Sheet != nil && out.Text != out.Was {
		err = s.moveNotes(ctx, a.ID, out.Was, out.Text, e.Sheet)
	}
	return out, err
}

// keep has a text among those that were shown, and gives its stamp.
func (e *editors) keep(id, text string) string {
	if t, ok := e.find(id, Stamp(text)); ok {
		return e.shown(id, t)
	}
	return e.shown(id, seenText{text: text})
}

// ---- Changes that were made to an older text ------------------------------------------------------

// moved is a change to a sheet as it has to be made to a newer text: rows,
// columns and sheets can have moved since. way is how the text got there, if
// sure. It isn't ok if what it is about is gone.
func (e SheetEdit) moved(base, now string, way []textWay, sure bool) (SheetEdit, bool) {
	if base == now || slices.Contains([]string{"restore", "all", "sheet+"}, e.Do) {
		return e, true
	}
	was := Sheets(base)
	if e.Sheet < 0 || e.Sheet >= len(was) {
		return e, false
	}
	const down, across = MostRows - 1, mostCols - 1
	tall, wide := max(e.Rows, 1), max(e.Cols, 1)
	spots := map[string]cellSpot{}
	put := func(name string, sheet, r0, c0, r1, c1 int) {
		spots[name] = cellSpot{sheet, area{r0, c0, min(r1, down), min(c1, across)}}
	}
	put("tab", e.Sheet, 0, 0, down, across)
	put("rows", e.Sheet, e.Row, 0, e.Row+tall-1, across)
	put("cols", e.Sheet, 0, e.Col, down, e.Col+wide-1)
	put("over", e.Sheet, e.Row-1, 0, e.Row-1, across) // what lies before it
	put("left", e.Sheet, 0, e.Col-1, down, e.Col-1)
	if e.Do == "paste" {
		put("rows", e.Sheet, e.Row, 0, e.Row, across)
		put("cols", e.Sheet, 0, e.Col, down, e.Col)
	}
	for _, r := range e.Only {
		put("only"+itoa(r), e.Sheet, r, 0, r, across)
	}
	// Formulas go on meaning the same cells.
	var cells [][]string
	named := func(r ref) string {
		return fmt.Sprintf("ref%s/%d/%d/%d/%d", strings.Map(func(c rune) rune {
			if c == ' ' {
				return '_'
			}
			return c
		}, r.sheet), r.r0, r.c0, r.r1, r.c1)
	}
	tabOf := func(name string) int {
		if name == "" {
			return e.Sheet
		}
		return slices.IndexFunc(was, func(s Sheet) bool { return strings.EqualFold(s.Name, name) })
	}
	look := func(f string) {
		refs(f, func(_ string, r ref) (ref, bool) {
			if t := tabOf(r.sheet); t >= 0 {
				a := area{r.r0, r.c0, r.r1, r.c1}
				if r.r0 < 0 {
					a.r0, a.r1 = 0, down
				}
				spots[named(r)] = cellSpot{t, a}
			}
			return r, true
		})
	}
	for i, row := range e.Cells {
		cells = append(cells, slices.Clone(row))
		for j, v := range row {
			if len(e.From) == 2 {
				v = translate(v, e.Row-e.From[0], e.Col-e.From[1])
				cells[i][j] = v
			}
			look(v)
		}
	}
	look(e.Value)
	for name, v := range spots {
		if v.in.r0 < 0 || v.in.c0 < 0 {
			delete(spots, name)
		}
	}

	at := was
	if !sure {
		way = []textWay{{text: now}}
	}
	for i, step := range way {
		to := Sheets(step.text)
		if step.edit != nil && !step.edit.moves() && !slices.Contains([]string{"restore", "all"}, step.edit.Do) {
			at = to
			continue
		}
		from := base
		if i > 0 {
			from = way[i-1].text
		}
		if step.edit != nil && step.edit.moves() {
			if m, _, ok := carry(from, *step.edit, spots); ok {
				spots, at = m, to
				continue
			}
		}
		f := follow(at, to)
		next := map[string]cellSpot{}
		for name, v := range spots {
			if v, ok := f.to(v); ok {
				next[name] = v
			}
		}
		spots, at = next, to
	}

	tab, ok := spots["tab"]
	if !ok {
		return e, false
	}
	whole := slices.Contains([]string{"sheet=", "sheet-", "freeze", "refill"}, e.Do) || e.Do == "replace" && len(e.Only) == 0
	if e.Do == "chart-" {
		if e.Row = sameChart(was[e.Sheet].Dress, at[tab.sheet].Dress, e.Row); e.Row < 0 {
			return e, false
		}
		whole = true
	}
	e.Sheet = tab.sheet
	if whole {
		return e, true
	}
	rows, okR := spots["rows"]
	cols, okC := spots["cols"]
	if over, ok := spots["over"]; !okR && ok && e.Do == "rows+" { // the row it was to go before is gone
		rows.in.r0, okR = over.in.r0+1, true
	}
	if left, ok := spots["left"]; !okC && ok && e.Do == "cols+" {
		cols.in.c0, okC = left.in.c0+1, true
	}
	byRow, byCol := e.Do != "width" && !strings.HasPrefix(e.Do, "cols"), !strings.HasPrefix(e.Do, "rows")
	if byRow && !okR || byCol && !okC {
		return e, false
	}
	if byRow {
		e.Row = rows.in.r0
		if e.Rows > 1 && e.Do != "paste" && e.Do != "rows+" {
			e.Rows = rows.in.r1 - rows.in.r0 + 1
		}
	}
	if byCol {
		e.Col = cols.in.c0
		if e.Cols > 1 && e.Do != "paste" && e.Do != "cols+" {
			e.Cols = cols.in.c1 - cols.in.c0 + 1
		}
	}
	if len(e.Only) > 0 {
		var only []int
		for _, r := range e.Only {
			if v, ok := spots["only"+itoa(r)]; ok {
				only = append(only, v.in.r0)
			}
		}
		if len(only) == 0 {
			return e, false
		}
		if e.Only = only; e.Do != "paste" {
			e.Row, e.Rows = slices.Min(only), slices.Max(only)-slices.Min(only)+1
		}
	}
	again := func(f string) string {
		return refs(f, func(_ string, r ref) (ref, bool) {
			v, ok := spots[named(r)]
			if tabOf(r.sheet) < 0 {
				return r, true
			}
			if !ok {
				return r, false
			}
			if r.sheet != "" {
				r.sheet = at[v.sheet].Name
			}
			r.c0, r.c1 = v.in.c0, v.in.c1
			if r.r0 >= 0 {
				r.r0, r.r1 = v.in.r0, v.in.r1
			}
			return r, true
		})
	}
	for _, row := range cells {
		for j := range row {
			row[j] = again(row[j])
		}
	}
	e.Cells, e.From, e.Value = cells, nil, again(e.Value)
	return e, true
}

// sameChart finds a chart's line among those of a newer text, or -1.
func sameChart(was, now []string, i int) int {
	charts := func(l []string) (at []int) {
		for i, d := range l {
			if strings.HasPrefix(d, "chart ") {
				at = append(at, i)
			}
		}
		return
	}
	if i < 0 || i >= len(was) {
		return -1
	}
	if at := slices.Index(now, was[i]); at >= 0 {
		return at
	}
	a, b := charts(was), charts(now)
	if n := slices.Index(a, i); n >= 0 && len(a) == len(b) {
		return b[n]
	}
	return -1
}

// joinItems puts what changed elsewhere in things on a board into the ones
// that the owner has changed, which are whole things.
func joinItems(base string, mine []BoardItem, now string) []BoardItem {
	if base == now {
		return mine
	}
	was, err := Board(base)
	theirs, err2 := Board(now)
	if err != nil || err2 != nil {
		return mine
	}
	parts := func(l []BoardItem, id string) map[string]json.RawMessage {
		for _, it := range l {
			if it.ID == id {
				b, _ := json.Marshal(it)
				m := map[string]json.RawMessage{}
				_ = json.Unmarshal(b, &m)
				return m
			}
		}
		return nil
	}
	out := slices.Clone(mine)
	for i, it := range mine {
		b, t, m := parts(was, it.ID), parts(theirs, it.ID), parts(mine[i:i+1], it.ID)
		if b == nil || t == nil {
			continue
		}
		for k := range b { // one that is gone here was emptied
			if _, ok := m[k]; !ok {
				m[k] = nil
			}
		}
		for k, v := range t {
			if bytes.Equal(m[k], b[k]) {
				m[k] = v
			}
		}
		for k := range m {
			if _, ok := t[k]; !ok && bytes.Equal(m[k], b[k]) || m[k] == nil {
				delete(m, k)
			}
		}
		all, _ := json.Marshal(m)
		var v BoardItem
		if json.Unmarshal(all, &v) == nil {
			out[i] = v
		}
	}
	return out
}

// WriteCanvas adds a version that the model wrote in the message msg. change
// makes it of what there is then, "" for a new one.
func (s *Store) WriteCanvas(ctx context.Context, a Canvas, msg string, change func(is string) (string, error)) (_ Canvas, n int, text string, err error) {
	s.edits.mu.Lock()
	defer s.edits.mu.Unlock()
	is := ""
	if a.ID != "" {
		if is, _, err = s.CanvasContent(ctx, a.ID, 0); err != nil {
			return a, 0, "", err
		}
	}
	if text, err = change(is); err != nil {
		return a, 0, "", err
	}
	a, n, err = s.PutCanvas(ctx, a, text, msg)
	return a, n, text, err
}

// MergeCanvas makes the changes of two people to the same canvas. Where both
// changed the same thing, mine stay.
func MergeCanvas(kind, base, mine, theirs string) string {
	switch {
	case mine == base || mine == theirs:
		return theirs
	case theirs == base:
		return mine
	case kind == "sheet":
		return SheetText(mergeSheets(Sheets(base), Sheets(mine), Sheets(theirs)))
	case kind == "slides":
		text, _ := joinDecks(base, mine, theirs)
		return text
	case kind == "board":
		if text, ok := joinBoards(base, mine, theirs); ok {
			return text
		}
	}
	return textdiff.Merge(base, mine, theirs)
}

// takeBack puts a canvas back to what it was before a change that made it
// from, and keeps what has changed since.
func takeBack(kind, from, was, now string) string {
	if from == "" || from == now {
		return was
	}
	return MergeCanvas(kind, from, was, now)
}

func mergeSheets(base, mine, theirs []Sheet) []Sheet {
	toM, toT := pairSheets(base, mine), pairSheets(base, theirs)
	changed := func(l []Sheet, to []int) func(int) bool {
		return func(i int) bool {
			return SheetText([]Sheet{{Rows: base[i].Rows}}) != SheetText([]Sheet{{Rows: l[to[i]].Rows}})
		}
	}
	twins := func(x, y int) bool { return mine[x].Name == theirs[y].Name }
	var l []joint
	for _, s := range slots(toM, toT, len(mine), len(theirs), changed(mine, toM), changed(theirs, toT), twins) {
		j := joint{b: s.b, m: s.m, t: s.t}
		if s.m >= 0 && (s.t < 0 || s.b < 0 || mine[s.m].Name != base[s.b].Name) {
			j.name = mine[s.m].Name
		} else {
			j.name = theirs[s.t].Name
		}
		if i := slices.IndexFunc(l, func(o joint) bool { return o.name == j.name }); i >= 0 {
			if o := &l[i]; j.b < 0 && o.b < 0 && min(o.m, j.m) < 0 && min(o.t, j.t) < 0 && max(o.m, o.t) >= 0 && (o.m < 0) != (j.m < 0) { // both put it in
				o.m, o.t = max(o.m, j.m), max(o.t, j.t)
				continue
			}
			for n := 2; slices.ContainsFunc(l, func(o joint) bool { return o.name == j.name }); n++ {
				j.name = safeSheet(clipBytes(strings.TrimRight(j.name, " 0123456789"), 26) + " " + itoa(n))
			}
		}
		l = append(l, j)
	}
	return joinSheets(base, mine, theirs, l)
}
