package ui

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Drawing: on a blank sheet, or on a picture to show what is meant. The
// result is a picture like any other.

// mark is one thing that was drawn. The points are in the picture's pixels;
// a shape has two, a line drawn by hand has many.
type mark struct {
	Kind, Color, Text string
	Width             float64
	Points            [][2]float64
}

// board is a drawing while it is made.
type board struct {
	marks, undone []mark
	now           *mark
	kind          *rx.Signal[string]
	color, width  *rx.Signal[string]
	words         *rx.Signal[string]
	n             *rx.Signal[int] // goes up with every change
	size          [2]float64      // of the picture, once it is there
	at            [2]float64      // where the keyboard is
	keys          bool            // it is in use
}

func newBoard(color string) *board {
	return &board{kind: rx.New("pen"), color: rx.New(color), width: rx.New("2"), words: rx.New(""), n: rx.New(0)}
}

func (b *board) changed() { b.n.Update(func(n int) int { return n + 1 }) }

// line is how thick a mark is: the same on a small picture as on a big one.
func (b *board) line() float64 {
	n := map[string]float64{"1": 1, "2": 2, "3": 4}[b.width.Peek()]
	return max(1, n*max(b.size[0], b.size[1])/500)
}

func (b *board) down(x, y float64) {
	k := b.kind.Peek()
	m := mark{Kind: k, Color: b.color.Peek(), Width: b.line(), Points: [][2]float64{{x, y}}}
	if k == "text" {
		if m.Text = strings.TrimSpace(b.words.Peek()); m.Text != "" {
			b.add(m)
		}
		return
	}
	if k != "pen" {
		m.Points = append(m.Points, m.Points[0])
	}
	b.now = &m
	b.changed()
}

func (b *board) move(x, y float64) {
	m := b.now
	if m == nil {
		return
	}
	if m.Kind == "pen" {
		m.Points = append(m.Points, [2]float64{x, y})
	} else {
		m.Points[1] = [2]float64{x, y}
	}
	b.changed()
}

func (b *board) up() {
	m := b.now
	if b.now = nil; m == nil {
		return
	}
	if m.Kind != "pen" && m.Points[0] == m.Points[1] { // a press that went nowhere
		b.changed()
		return
	}
	b.add(*m)
}

func (b *board) add(m mark) {
	b.marks, b.undone = append(b.marks, m), nil
	b.changed()
}

func (b *board) undo() {
	if n := len(b.marks); n > 0 {
		b.marks, b.undone = b.marks[:n-1], append(b.undone, b.marks[n-1])
		b.changed()
	}
}

func (b *board) redo() {
	if n := len(b.undone); n > 0 {
		b.undone, b.marks = b.undone[:n-1], append(b.marks, b.undone[n-1])
		b.changed()
	}
}

// key draws without a pointer: the arrows move a cross, Enter begins a mark
// and ends it.
func (b *board) key(e h.Event) {
	step := max(b.size[0], b.size[1]) / 50
	if e.ShiftKey() {
		step *= 5
	}
	switch e.Key() {
	case "ArrowLeft":
		b.at[0] -= step
	case "ArrowRight":
		b.at[0] += step
	case "ArrowUp":
		b.at[1] -= step
	case "ArrowDown":
		b.at[1] += step
	case "Enter", " ":
		if b.now == nil {
			b.down(b.at[0], b.at[1])
		} else {
			b.up()
		}
	default:
		if (e.CtrlKey() || e.MetaKey()) && strings.EqualFold(e.Key(), "z") {
			e.PreventDefault()
			if e.ShiftKey() {
				b.redo()
			} else {
				b.undo()
			}
		}
		return
	}
	e.PreventDefault()
	b.keys = true
	b.at = [2]float64{min(max(b.at[0], 0), b.size[0]), min(max(b.at[1], 0), b.size[1])}
	b.move(b.at[0], b.at[1])
	b.changed()
}

var drawTools = [][2]string{{"pen", "Pen"}, {"line", "Line"}, {"arrow", "Arrow"}, {"box", "Box"}, {"oval", "Oval"}, {"text", "Text"}, {"cover", "Cover"}}

var drawColors = [][2]string{{"#D92D20", "Red"}, {"#2F5BEA", "Blue"}, {"#F2B807", "Yellow"}, {"#1F8A3B", "Green"}, {"#111111", "Black"}, {"#FFFFFF", "White"}}

// draw opens a sheet to draw on: f, or a blank one if it has no ID. The
// picture goes to fn once it is kept.
func (c *chatState) draw(f ChatFile, fn func(ChatFile)) {
	title, first := "Draw", "#111111"
	if f.ID != "" {
		title, first = "Draw on "+f.Name, "#D92D20"
	}
	b := newBoard(first)
	c.popWide.show(title, func(ctx context.Context) h.Node {
		ref, busy, wrong := &h.ElRef{}, rx.New(false), rx.New("")
		tools := []h.Item{chatActs.Sheet(), chatLeft.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "What to draw")}
		for _, t := range drawTools {
			tools = append(tools, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(t[1]), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, Pressed: func(tr *rx.Track) bool { return b.kind.Get(tr) == t[0] }, OnClick: func() { b.kind.Set(t[0]) }}))
		}
		colors := []kit.Option{}
		for _, v := range drawColors {
			colors = append(colors, kit.Option{Value: v[0], Label: kit.Lit(v[1])})
		}
		none := func(l *[]mark) rx.Getter[bool] {
			return func(t *rx.Track) bool { b.n.Get(t); return len(*l) == 0 }
		}
		back := func(label string, l *[]mark, do func()) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Disabled: none(l)}, OnClick: do})
		}
		return h.Div(chatForm.Sheet(), h.Attr("data-ec", "draw"),
			h.Div(tools...),
			h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Colour"), Value: b.color, Options: colors}),
				kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Thickness"), Value: b.width, Options: []kit.Option{{Value: "1", Label: kit.Lit("Thin")}, {Value: "2", Label: kit.Lit("Medium")}, {Value: "3", Label: kit.Lit("Thick")}}})),
			h.Div(h.If(func(t *rx.Track) bool { return b.kind.Get(t) == "text" }, func(ctx context.Context) h.Node {
				return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Words"), Value: b.words, Common: kit.Common{Description: kit.Lit("Then press the place on the picture where they go.")}})
			})),
			h.Elem("canvas", chatBoard.Sheet(), h.Ref(ref), h.TabIndex(0), h.Attr("role", "application"), h.Attr("aria-label", "The picture. The arrow keys move a cross, Enter begins a mark and ends it."),
				h.OnKeyDown(b.key), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
					src := ""
					if f.ID != "" {
						src = fileURL(f)
					}
					boardOn(ctx, ref, b, src, wrong.Set)
				})),
			h.P(chatWrong.Sheet(), h.Attr("role", "alert"), h.Text(wrong.Get)),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add to the message"), Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}, Disabled: func(t *rx.Track) bool { return busy.Get(t) || none(&b.marks)(t) }}, OnClick: func() {
					busy.Set(true)
					app.Go(c.ctx, func(ctx context.Context) {
						defer busy.Set(false)
						mf, err := boardPicture(ctx, ref, b)
						if err != nil {
							wrong.Set(err.Error())
							return
						}
						if mf.Filename = "Drawing.png"; f.ID != "" {
							mf.Filename = strings.TrimSuffix(f.Name, ext(f.Name)) + " marked.png"
						}
						v, err := ChatAttach.Call(ctx, mf, nil, nil)
						if err != nil {
							wrong.Set(messageOf(err))
							return
						}
						c.popWide.open.Set(false)
						fn(v)
						c.box.Focus()
					})
				}}),
				back("Undo", &b.marks, b.undo), back("Redo", &b.undone, b.redo)))
	})
}

func ext(name string) string {
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		return name[i:]
	}
	return ""
}

// drawOver marks up a picture in the message box, in its place.
func (c *chatState) drawOver(f ChatFile) {
	c.draw(f, func(v ChatFile) {
		c.files.Update(func(l []ChatFile) []ChatFile {
			out, in := []ChatFile{}, false
			for _, o := range l {
				if o.ID == f.ID {
					o, in = v, true
				}
				out = append(out, o)
			}
			if !in {
				out = append(out, v)
			}
			return out
		})
	})
}

// drawBlank is a sheet of paper.
func (c *chatState) drawBlank() { c.draw(ChatFile{}, c.addFile) }

// picturesOf are the pictures in a message, those it came with and those
// that were made for it.
func picturesOf(t ChatTurn) (out []ChatFile) {
	add := func(l []ChatFile) {
		for _, f := range l {
			if f.Image {
				out = append(out, f)
			}
		}
	}
	add(t.Files)
	for _, s := range t.Steps {
		if s.Tool != nil {
			add(s.Tool.Files)
		}
	}
	return out
}

var chatBoard = sheet("display: block; max-inline-size: 100%; max-block-size: 58dvh; margin-inline: auto; touch-action: none; cursor: crosshair; background: white; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm)")
