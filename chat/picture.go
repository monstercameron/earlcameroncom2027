//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Pictures: how they are kept, looked at up close, and changed by code.

const (
	picSide  = 1568 // the longest side the model sees
	fullSide = 6000 // and the longest that is kept
)

// flat copies a picture onto white, no larger than side.
func flat(im image.Image, side int) *image.RGBA {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if m := max(w, h); m > side {
		w, h = max(1, w*side/m), max(1, h*side/m)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), im, b.Min, draw.Over)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), im, b, draw.Over, nil)
	}
	return dst
}

func asJPEG(im image.Image, quality int) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, im, &jpeg.Options{Quality: quality})
	return b.Bytes(), err
}

// attachPicture keeps a picture as the model sees it and, if it was larger,
// at its full size too, as its first page. Redrawing drops what a photo says
// about where it was taken.
func (c *Chat) attachPicture(ctx context.Context, name string, data []byte) (File, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return File{}, err
	}
	if cfg.Width*cfg.Height > 80_000_000 {
		return File{}, errors.New("chat: that picture has too many pixels")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return File{}, ErrFileKind
	}
	f, turn := File{Name: name, Mime: "image/jpeg", Image: true}, orientation(data)
	if v, ok := im.(interface{ Opaque() bool }); ok && !v.Opaque() { // a logo, say, to put on any colour
		clear := im
		if b := im.Bounds(); max(b.Dx(), b.Dy()) > fullSide/2 {
			k := float64(fullSide/2) / float64(max(b.Dx(), b.Dy()))
			small := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k))))
			draw.CatmullRom.Scale(small, small.Bounds(), im, b, draw.Src, nil)
			clear = small
		}
		var out bytes.Buffer
		if err := png.Encode(&out, clear); err != nil {
			return File{}, err
		}
		big, err := c.Store.AddFile(ctx, File{Name: "Full size of " + name, Mime: "image/png", Image: true}, out.Bytes())
		if err != nil {
			return File{}, err
		}
		f.Pages = []string{big.ID}
	} else if max(cfg.Width, cfg.Height) > picSide*5/4 {
		b, err := asJPEG(upright(flat(im, fullSide), turn), 92)
		if err != nil {
			return File{}, err
		}
		big, err := c.Store.AddFile(ctx, File{Name: "Full size of " + name, Mime: "image/jpeg", Image: true}, b)
		if err != nil {
			return File{}, err
		}
		f.Pages = []string{big.ID}
	}
	b, err := asJPEG(upright(flat(im, picSide), turn), 88)
	if err != nil {
		return File{}, err
	}
	return c.Store.AddFile(ctx, f, b)
}

// full is a picture as large as it was kept.
func (c *Chat) full(ctx context.Context, f File) (image.Image, error) {
	if len(f.Pages) > 0 {
		if big, err := c.Store.File(ctx, f.Pages[0]); err == nil {
			f = big
		}
	}
	b, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	return im, err
}

// lookCloser cuts out part of a picture, given in hundredths of its sides.
func (t *toolSet) lookCloser(ctx context.Context, name string, x, y, w, h float64) (File, string, error) {
	f, ok := t.byName(name)
	if !ok {
		return File{}, "", errors.New("there is no picture with that name; there are: " + t.fileNames())
	}
	if !f.Image {
		return File{}, "", errors.New(f.Name + " isn't a picture; see_pages shows the pages of a PDF")
	}
	im, err := t.c.full(ctx, f)
	if err != nil {
		return File{}, "", err
	}
	if w <= 0 || h <= 0 {
		return File{}, "", errors.New("width and height are more than 0, in hundredths of the picture")
	}
	b := im.Bounds()
	at := func(v float64, size int) int { return int(math.Round(min(max(v, 0), 100) / 100 * float64(size))) }
	cut := image.Rect(at(x, b.Dx()), at(y, b.Dy()), at(x+w, b.Dx()), at(y+h, b.Dy())).Add(b.Min)
	if cut.Dx() < 4 || cut.Dy() < 4 {
		return File{}, "", errors.New("that part is outside the picture, or too small")
	}
	part := image.NewRGBA(image.Rect(0, 0, cut.Dx(), cut.Dy()))
	draw.Draw(part, part.Bounds(), im, cut.Min, draw.Src)
	if m := max(cut.Dx(), cut.Dy()); m < 800 { // small things are easier to read when enlarged
		k := min(800/float64(m), 4)
		big := image.NewRGBA(image.Rect(0, 0, int(float64(cut.Dx())*k), int(float64(cut.Dy())*k)))
		draw.CatmullRom.Scale(big, big.Bounds(), part, part.Bounds(), draw.Src, nil)
		part = big
	}
	j, err := asJPEG(flat(part, picSide), 90)
	if err != nil {
		return File{}, "", err
	}
	v, err := t.c.Store.AddFile(ctx, File{Name: "Part of " + f.Name, Mime: "image/jpeg", Image: true}, j)
	return v, fmt.Sprintf("The picture is %d by %d pixels; this part is %d by %d.", b.Dx(), b.Dy(), cut.Dx(), cut.Dy()), err
}

// ---- For programs ---------------------------------------------------------------------------------

// canvas is a picture a program works on.
type canvas struct{ im *image.RGBA }

var drawFont = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		panic(err)
	}
	return f
})

func hue(s string) color.RGBA {
	names := map[string]string{"": "e11d1d", "red": "e11d1d", "green": "15803d", "blue": "1d4ed8", "yellow": "facc15", "orange": "ea580c", "black": "000000", "white": "ffffff", "grey": "6b7280", "gray": "6b7280", "purple": "7e22ce", "pink": "db2777"}
	if v, ok := names[strings.ToLower(s)]; ok {
		s = v
	}
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 6 {
		return color.RGBA{225, 29, 29, 255}
	}
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
}

func num(o map[string]any, k string, def float64) float64 {
	switch v := o[k].(type) {
	case int64:
		return float64(v)
	case float64:
		return v
	}
	return def
}

func word(o map[string]any, k string) string { s, _ := o[k].(string); return s }

func (p *canvas) paint(path []vecPoint, c color.RGBA) {
	b := p.im.Bounds()
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	for i, v := range path {
		if i == 0 {
			r.MoveTo(float32(v.x), float32(v.y))
		} else {
			r.LineTo(float32(v.x), float32(v.y))
		}
	}
	r.ClosePath()
	r.Draw(p.im, b, image.NewUniform(c), image.Point{})
}

type vecPoint struct{ x, y float64 }

func (p *canvas) line(x1, y1, x2, y2, w float64, c color.RGBA) {
	d := math.Hypot(x2-x1, y2-y1)
	if d == 0 {
		return
	}
	dx, dy := (y1-y2)/d*w/2, (x2-x1)/d*w/2
	p.paint([]vecPoint{{x1 + dx, y1 + dy}, {x2 + dx, y2 + dy}, {x2 - dx, y2 - dy}, {x1 - dx, y1 - dy}}, c)
}

// thick is a line width that suits the picture's size.
func (p *canvas) thick(o map[string]any) float64 {
	return num(o, "width", max(3, float64(max(p.im.Bounds().Dx(), p.im.Bounds().Dy()))/250))
}

// do carries out one operation. a holds its numbers, and o the rest.
func (p *canvas) do(op string, a []float64, s string, o map[string]any) error {
	for len(a) < 4 {
		a = append(a, 0)
	}
	b := p.im.Bounds()
	w, h := b.Dx(), b.Dy()
	fresh := func(w, h int) (*image.RGBA, error) {
		if w < 1 || h < 1 || w*h > 40_000_000 {
			return nil, fmt.Errorf("a picture can't be %d by %d pixels", w, h)
		}
		return image.NewRGBA(image.Rect(0, 0, w, h)), nil
	}
	var err error
	switch op {
	case "crop":
		r := image.Rect(int(a[0]), int(a[1]), int(a[0]+a[2]), int(a[1]+a[3])).Intersect(b)
		var out *image.RGBA
		if out, err = fresh(r.Dx(), r.Dy()); err == nil {
			draw.Draw(out, out.Bounds(), p.im, r.Min, draw.Src)
			p.im = out
		}
	case "resize":
		nw, nh := a[0], a[1]
		if nw <= 0 {
			nw = nh * float64(w) / float64(h)
		}
		if nh <= 0 {
			nh = nw * float64(h) / float64(w)
		}
		var out *image.RGBA
		if out, err = fresh(int(math.Round(nw)), int(math.Round(nh))); err == nil {
			draw.CatmullRom.Scale(out, out.Bounds(), p.im, b, draw.Src, nil)
			p.im = out
		}
	case "rotate":
		n := int(math.Round(a[0]/90)) % 4
		if n < 0 {
			n += 4
		}
		if a[0] != math.Round(a[0]/90)*90 {
			return errors.New("rotate turns by 90, 180 or 270 degrees")
		}
		p.im = upright(p.im, []int{1, 6, 3, 8}[n])
	case "flip":
		p.im = upright(p.im, map[bool]int{true: 4, false: 2}[strings.HasPrefix(strings.ToLower(s), "v")])
	case "grey":
		for i := 0; i < len(p.im.Pix); i += 4 {
			v := uint8((299*int(p.im.Pix[i]) + 587*int(p.im.Pix[i+1]) + 114*int(p.im.Pix[i+2])) / 1000)
			p.im.Pix[i], p.im.Pix[i+1], p.im.Pix[i+2] = v, v, v
		}
	case "adjust": // brightness and contrast, 1 for as it is
		for i := range p.im.Pix {
			if i%4 != 3 {
				v := (float64(p.im.Pix[i])*a[0]-128)*a[1] + 128
				p.im.Pix[i] = uint8(min(max(v, 0), 255))
			}
		}
	case "hide": // blurs a part past reading
		r := image.Rect(int(a[0]), int(a[1]), int(a[0]+a[2]), int(a[1]+a[3])).Intersect(b)
		if !r.Empty() {
			tiny := image.NewRGBA(image.Rect(0, 0, max(1, min(6, r.Dx()/12)), max(1, min(6, r.Dy()/12))))
			draw.BiLinear.Scale(tiny, tiny.Bounds(), p.im, r, draw.Src, nil)
			draw.ApproxBiLinear.Scale(p.im, r, tiny, tiny.Bounds(), draw.Src, nil)
		}
	case "rect":
		x, y, x2, y2, c, t := a[0], a[1], a[0]+a[2], a[1]+a[3], hue(word(o, "color")), p.thick(o)
		if f := word(o, "fill"); f != "" {
			p.paint([]vecPoint{{x, y}, {x2, y}, {x2, y2}, {x, y2}}, hue(f))
			if word(o, "color") == "" {
				break
			}
		}
		p.line(x-t/2, y, x2+t/2, y, t, c)
		p.line(x-t/2, y2, x2+t/2, y2, t, c)
		p.line(x, y, x, y2, t, c)
		p.line(x2, y, x2, y2, t, c)
	case "circle":
		c, t := hue(word(o, "color")), p.thick(o)
		var last vecPoint
		ring := []vecPoint{}
		for i := range 73 {
			s, k := math.Sincos(float64(i) * math.Pi / 36)
			v := vecPoint{a[0] + a[2]*k, a[1] + a[2]*s}
			if ring = append(ring, v); i > 0 && word(o, "fill") == "" {
				p.line(last.x, last.y, v.x, v.y, t, c)
			}
			last = v
		}
		if f := word(o, "fill"); f != "" {
			p.paint(ring, hue(f))
		}
	case "line":
		p.line(a[0], a[1], a[2], a[3], p.thick(o), hue(word(o, "color")))
	case "arrow":
		c, t := hue(word(o, "color")), p.thick(o)
		d := math.Hypot(a[2]-a[0], a[3]-a[1])
		if d == 0 {
			break
		}
		ux, uy, head := (a[2]-a[0])/d, (a[3]-a[1])/d, min(t*5, d)
		bx, by := a[2]-ux*head, a[3]-uy*head
		p.line(a[0], a[1], bx, by, t, c)
		p.paint([]vecPoint{{a[2], a[3]}, {bx - uy*head/2, by + ux*head/2}, {bx + uy*head/2, by - ux*head/2}}, c)
	case "text":
		size := num(o, "size", max(14, float64(max(w, h))/40))
		face, e := opentype.NewFace(drawFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if e != nil {
			return e
		}
		defer face.Close()
		d := font.Drawer{Dst: p.im, Src: image.NewUniform(hue(word(o, "color"))), Face: face}
		for i, l := range strings.Split(s, "\n") {
			y := a[1] + size*1.25*float64(i)
			if bg := word(o, "fill"); bg != "" {
				wide := float64(d.MeasureString(l)) / 64
				p.paint([]vecPoint{{a[0] - size/4, y - size/8}, {a[0] + wide + size/4, y - size/8}, {a[0] + wide + size/4, y + size*1.15}, {a[0] - size/4, y + size*1.15}}, hue(bg))
			}
			d.Dot = fixed.P(int(a[0]), int(y+size*0.9))
			d.DrawString(l)
		}
	default:
		return errors.New("a picture can't " + op)
	}
	return err
}

// encode writes the picture as its name's ending says.
func (p *canvas) encode(name string) ([]byte, error) {
	if strings.HasSuffix(strings.ToLower(name), ".png") {
		var b bytes.Buffer
		err := png.Encode(&b, p.im)
		return b.Bytes(), err
	}
	return asJPEG(flat(p.im, fullSide), 90)
}

func isPicture(name string) bool {
	s := strings.ToLower(name)
	return strings.HasSuffix(s, ".png") || strings.HasSuffix(s, ".jpg") || strings.HasSuffix(s, ".jpeg")
}
