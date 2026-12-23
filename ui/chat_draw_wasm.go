//go:build js && wasm

package ui

import (
	"context"
	"errors"
	"math"
	"strconv"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// boardOn makes a canvas element the board: it shows the picture under src,
// or white paper, with the marks over it, and draws where it is pressed.
func boardOn(ctx context.Context, ref *h.ElRef, b *board, src string, wrong func(string)) {
	cv, ok := ref.JS()
	if !ok {
		return
	}
	img := js.Null()
	ready := func(w, tall int) {
		cv.Set("width", w)
		cv.Set("height", tall)
		b.size = [2]float64{float64(w), float64(tall)}
		b.at = [2]float64{b.size[0] / 2, b.size[1] / 2}
		b.changed()
	}
	if src == "" {
		ready(1600, 1000)
	} else {
		i := js.Global().Get("Image").New()
		on(ctx, i, "load", func(js.Value) { img = i; ready(i.Get("naturalWidth").Int(), i.Get("naturalHeight").Int()) })
		on(ctx, i, "error", func(js.Value) { wrong("The picture can't be opened.") })
		i.Set("src", src)
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if b.n.Get(t) > 0 && b.size[0] > 0 {
			paint(cv, img, b, b.keys)
		}
	})
	spot := func(e js.Value) (float64, float64) {
		r := cv.Call("getBoundingClientRect")
		return (e.Get("clientX").Float() - r.Get("left").Float()) * b.size[0] / r.Get("width").Float(), (e.Get("clientY").Float() - r.Get("top").Float()) * b.size[1] / r.Get("height").Float()
	}
	on(ctx, cv, "pointerdown", func(e js.Value) {
		if b.size[0] == 0 || e.Get("button").Int() != 0 || !e.Get("isPrimary").Bool() {
			return
		}
		cv.Call("setPointerCapture", e.Get("pointerId"))
		b.keys = false
		b.down(spot(e))
	})
	on(ctx, cv, "pointermove", func(e js.Value) {
		if b.now != nil && !b.keys {
			b.move(spot(e))
		}
	})
	stop := func(js.Value) {
		if !b.keys {
			b.up()
		}
	}
	on(ctx, cv, "pointerup", stop)
	on(ctx, cv, "pointercancel", stop)
	on(ctx, cv, "blur", func(js.Value) {
		if b.keys {
			b.keys = false
			b.changed()
		}
	})
}

// paint draws the picture with its marks, and a cross where the keyboard is.
func paint(cv, img js.Value, b *board, cross bool) {
	g := cv.Call("getContext", "2d")
	w, tall := b.size[0], b.size[1]
	g.Set("fillStyle", "#fff")
	g.Call("fillRect", 0, 0, w, tall)
	if !img.IsNull() {
		g.Call("drawImage", img, 0, 0, w, tall)
	}
	g.Set("lineCap", "round")
	g.Set("lineJoin", "round")
	all := b.marks
	if b.now != nil {
		all = append(all[:len(all):len(all)], *b.now)
	}
	for _, m := range all {
		drawMark(g, m)
	}
	if cross {
		s := max(w, tall) / 40
		for _, v := range []struct {
			color string
			width float64
		}{{"#fff", s / 4}, {"#111", s / 10}} {
			g.Set("strokeStyle", v.color)
			g.Set("lineWidth", v.width)
			g.Call("beginPath")
			g.Call("moveTo", b.at[0]-s, b.at[1])
			g.Call("lineTo", b.at[0]+s, b.at[1])
			g.Call("moveTo", b.at[0], b.at[1]-s)
			g.Call("lineTo", b.at[0], b.at[1]+s)
			g.Call("stroke")
		}
	}
}

func drawMark(g js.Value, m mark) {
	g.Set("strokeStyle", m.Color)
	g.Set("fillStyle", m.Color)
	g.Set("lineWidth", m.Width)
	a, z := m.Points[0], m.Points[len(m.Points)-1]
	g.Call("beginPath")
	switch m.Kind {
	case "pen":
		g.Call("moveTo", a[0], a[1])
		if len(m.Points) == 1 { // a dot
			g.Call("lineTo", a[0]+0.1, a[1])
		}
		for i := 1; i < len(m.Points); i++ { // through the middles, so that it is smooth
			p, q := m.Points[i-1], m.Points[i]
			g.Call("quadraticCurveTo", p[0], p[1], (p[0]+q[0])/2, (p[1]+q[1])/2)
		}
		g.Call("lineTo", z[0], z[1])
		g.Call("stroke")
	case "line", "arrow":
		g.Call("moveTo", a[0], a[1])
		g.Call("lineTo", z[0], z[1])
		if m.Kind == "arrow" {
			turn, long := math.Atan2(z[1]-a[1], z[0]-a[0]), min(m.Width*5, math.Hypot(z[0]-a[0], z[1]-a[1]))
			for _, side := range []float64{-0.5, 0.5} {
				g.Call("moveTo", z[0], z[1])
				g.Call("lineTo", z[0]-long*math.Cos(turn+side), z[1]-long*math.Sin(turn+side))
			}
		}
		g.Call("stroke")
	case "box":
		g.Call("strokeRect", min(a[0], z[0]), min(a[1], z[1]), math.Abs(z[0]-a[0]), math.Abs(z[1]-a[1]))
	case "cover":
		g.Call("fillRect", min(a[0], z[0]), min(a[1], z[1]), math.Abs(z[0]-a[0]), math.Abs(z[1]-a[1]))
	case "oval":
		g.Call("ellipse", (a[0]+z[0])/2, (a[1]+z[1])/2, math.Abs(z[0]-a[0])/2, math.Abs(z[1]-a[1])/2, 0, 0, 2*math.Pi)
		g.Call("stroke")
	case "text":
		g.Set("font", "600 "+strconv.Itoa(int(m.Width*7+10))+"px Georgia, serif")
		g.Set("textBaseline", "middle")
		edge := "#fff"
		if m.Color == "#FFFFFF" || m.Color == "#F2B807" {
			edge = "#111"
		}
		g.Set("strokeStyle", edge) // it is read on any picture
		g.Set("lineWidth", m.Width)
		g.Call("strokeText", m.Text, a[0], a[1])
		g.Call("fillText", m.Text, a[0], a[1])
	}
}

// boardPicture is what is on the board, as a PNG.
func boardPicture(ctx context.Context, ref *h.ElRef, b *board) (rpc.MultipartFile, error) {
	cv, ok := ref.JS()
	if !ok {
		return rpc.MultipartFile{}, errors.New("The picture is gone.")
	}
	if b.keys {
		b.keys = false
		b.changed()
	}
	return blobOf(ctx, cv, "image/png")
}
