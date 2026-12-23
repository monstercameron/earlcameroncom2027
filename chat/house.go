//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/draw"
)

// The house style is how the owner wants what Glimmer makes to look: their
// colours, typefaces and logo, and rules in words. Word files, PDFs, slides
// with the theme "house" and small apps take it on by themselves, and the
// model is told of it for the rest.

// House is the house style. Colours are RRGGBB.
type House struct {
	Name   string `json:"name"`
	Accent string `json:"accent"`
	Paper  string `json:"paper"`
	Ink    string `json:"ink"`
	Head   string `json:"head"`
	Body   string `json:"body"`
	Rules  string `json:"rules"`
	Logo   string `json:"logo"` // a file's ID
	Mark   []byte `json:"mark"` // the logo as a small PNG
	Deck   string `json:"deck"` // the ID of the PowerPoint file that slides are made with

	mold *Mold
}

// house is the owner's, or nil. There is one owner.
var house atomic.Pointer[House]

// HouseFonts are the typefaces to choose from: ones that Word, PowerPoint
// and most computers have.
var HouseFonts = []string{"Georgia", "Garamond", "Cambria", "Times New Roman", "Calibri", "Arial", "Verdana", "Trebuchet MS", "Century Gothic", "Segoe UI"}

var hexColor = regexp.MustCompile(`^[0-9A-F]{6}$`)

// HouseStyle is the owner's house style, and whether there is one.
func HouseStyle() (House, bool) {
	if h := house.Load(); h != nil {
		return *h, true
	}
	return House{}, false
}

// loadHouse reads the house style into its place.
func (c *Chat) loadHouse(ctx context.Context) {
	var h House
	if json.Unmarshal([]byte(c.Store.Setting(ctx, "house")), &h) != nil || !hexColor.MatchString(h.Accent) {
		house.Store(nil)
		return
	}
	if h.Deck != "" {
		if old := house.Load(); old != nil && old.Deck == h.Deck {
			h.mold = old.mold
		} else if m, err := c.moldOf(ctx, h.Deck); err == nil {
			h.mold = m
		} else {
			c.Log.ErrorContext(ctx, "the slides' template", "err", err)
		}
	}
	house.Store(&h)
}

func (c *Chat) moldOf(ctx context.Context, file string) (*Mold, error) {
	f, err := c.Store.File(ctx, file)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return nil, err
	}
	return NewMold(b)
}

// SetHouse keeps a house style; an empty accent takes it off.
func (c *Chat) SetHouse(ctx context.Context, h House) error {
	old, had := HouseStyle()
	if h.Accent == "" {
		h = House{}
	} else {
		for _, p := range []*string{&h.Accent, &h.Paper, &h.Ink} {
			if *p = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(*p), "#")); !hexColor.MatchString(*p) {
				return errors.New("Write a colour as # and six digits, such as #1F4FBF.")
			}
		}
		if contrast(h.Ink, h.Paper) < 4.5 {
			return errors.New("The text can't be read well on that background. Make one of them darker or lighter.")
		}
		for _, p := range []*string{&h.Head, &h.Body} {
			if !slices.Contains(HouseFonts, *p) {
				*p = HouseFonts[0]
			}
		}
		h.Name, h.Rules, h.Mark = clip(strings.Join(strings.Fields(h.Name), " "), 80), clip(strings.TrimSpace(h.Rules), 4000), nil
		if had && h.Logo == old.Logo {
			h.Mark = old.Mark
		} else if h.Logo != "" {
			f, err := c.Store.File(ctx, h.Logo)
			if err != nil || !f.Image {
				return errors.New("The logo has to be a picture.")
			}
			if h.Mark, err = c.mark(ctx, f); err != nil {
				return errors.New("That picture can't be used as a logo.")
			}
		}
		if h.Deck != "" && h.Deck != old.Deck {
			if _, err := c.moldOf(ctx, h.Deck); err != nil {
				return errors.New("That isn't a PowerPoint file (.pptx or .potx) that slides can be made with.")
			}
		}
	}
	if err := c.Store.SetSetting(ctx, "house", toJSON(h)); err != nil {
		return err
	}
	c.loadHouse(ctx)
	var gone []string
	for _, v := range [][2]string{{old.Logo, h.Logo}, {old.Deck, h.Deck}} {
		if had && v[0] != v[1] && v[0] != "" {
			gone = append(gone, v[0])
		}
	}
	return c.Store.dropFiles(ctx, gone)
}

// mark is a picture as a PNG for the corner of a page.
func (c *Chat) mark(ctx context.Context, f File) ([]byte, error) {
	if len(f.Pages) > 0 {
		if p, err := c.Store.File(ctx, f.Pages[0]); err == nil {
			f = p
		}
	}
	b, err := os.ReadFile(c.Store.Blob(f))
	if err != nil {
		return nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r := im.Bounds()
	k := min(1, 600/float64(r.Dx()), 200/float64(r.Dy()))
	small := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(r.Dx())*k)), max(1, int(float64(r.Dy())*k))))
	draw.CatmullRom.Scale(small, small.Bounds(), im, r, draw.Src, nil)
	var out bytes.Buffer
	err = png.Encode(&out, small)
	return out.Bytes(), err
}

// MarkURL is the logo as an address that holds it, or "".
func (h House) MarkURL() string {
	if len(h.Mark) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(h.Mark)
}

// theme is the house style for slides.
func (h House) theme() DeckTheme {
	t := DeckTheme{Name: "house", Label: "House style", Paper: h.Paper, Ink: h.Ink, Soft: blend(h.Ink, h.Paper, .25), Accent: readable(h.Accent, h.Paper), Fill: h.Accent, OnAccent: "FFFFFF", Head: h.Head, Body: h.Body}
	if contrast(t.Soft, h.Paper) < 4.5 {
		t.Soft = h.Ink
	}
	if contrast("FFFFFF", h.Accent) < contrast("111111", h.Accent) {
		t.OnAccent = "111111"
	}
	return t
}

// kitCSS puts the accent into the kit of the small apps, in a shade that can
// be read on its light and its dark background.
func (h House) kitCSS() string {
	day, night := readable(h.Accent, "FFFFFF"), readable(h.Accent, "262C30")
	on := func(c, back string) string {
		if contrast("FFFFFF", c) >= 4.5 {
			return "#FFFFFF"
		}
		return "#" + back
	}
	return `<style>:root{--accent:light-dark(#` + day + `,#` + night + `);--on-accent:light-dark(` + on(day, "111111") + `,` + on(night, "111111") + `)}</style>`
}

// kitNow is the kit as a page gets it.
func kitNow() string {
	if h, ok := HouseStyle(); ok {
		return appKit + h.kitCSS()
	}
	return appKit
}

// told is what the model is told of the house style.
func (h House) told() string {
	s := "The owner has a house style. Keep to it in every page, document, deck, workbook and drawing you make, unless they ask for another look."
	if h.Name != "" {
		s += "\nIt is that of: " + h.Name + "."
	}
	s += fmt.Sprintf("\nColours: accent #%s, background #%s, text #%s. Typefaces: %s for headings, %s for text.", h.Accent, h.Paper, h.Ink, h.Head, h.Body)
	if h.mold != nil {
		s += "\nWith it, slides are saved in the owner's own PowerPoint template."
	}
	s += "\nBegin slides with the line @@ theme house. Word files, PDFs and show_app take on the colours and the logo by themselves. In a page of your own, set them in its CSS; in a workbook, use the accent for the header row."
	if h.Logo != "" {
		s += "\nThe logo is chatfile:logo, for a page or drawing you make; don't draw one, and don't add it to a Markdown document or a deck, which have it."
	}
	if h.Rules != "" {
		s += "\nTheir rules:\n" + h.Rules
	}
	return s
}

func light(hex string) float64 {
	r, g, b := rgbOf(hex)
	f := func(n int) float64 {
		v := float64(n) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	return .2126*f(r) + .7152*f(g) + .0722*f(b)
}

// contrast is how well one colour stands out on another, from 1 to 21.
func contrast(a, b string) float64 {
	x, y := light(a), light(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// blend is a with some of b in it.
func blend(a, b string, some float64) string {
	r1, g1, b1 := rgbOf(a)
	r2, g2, b2 := rgbOf(b)
	m := func(x, y int) int { return int(math.Round(float64(x)*(1-some) + float64(y)*some)) }
	return fmt.Sprintf("%02X%02X%02X", m(r1, r2), m(g1, g2), m(b1, b2))
}

// readable is the colour, made darker or lighter until it can be read on
// the background.
func readable(c, back string) string {
	to := "000000"
	if light(back) < .18 {
		to = "FFFFFF"
	}
	for i := range 21 {
		if v := blend(c, to, float64(i)/20); contrast(v, back) >= 4.5 {
			return v
		}
	}
	return to
}

// pdfMark puts the logo at the top right of a page, h points high at most,
// and reports whether it did.
func pdfMark(f *fpdf.Fpdf, m []byte, right, top, wide, high float64) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(m))
	if err != nil {
		return false
	}
	opts := fpdf.ImageOptions{ImageType: "PNG"}
	f.RegisterImageOptionsReader("house", opts, bytes.NewReader(m))
	k := min(wide/float64(cfg.Width), high/float64(cfg.Height))
	w, h := float64(cfg.Width)*k, float64(cfg.Height)*k
	f.ImageOptions("house", right-w, top, w, h, false, opts, 0, "")
	return true
}

// docxHead is the header of a Word file with the logo in it.
func docxHead(m []byte) string {
	cfg, err := png.DecodeConfig(bytes.NewReader(m))
	if err != nil {
		return ""
	}
	k := min(1440000/float64(cfg.Width), 432000/float64(cfg.Height)) // 4 by 1.2 cm
	cx, cy := strconv.Itoa(int(float64(cfg.Width)*k)), strconv.Itoa(int(float64(cfg.Height)*k))
	return xmlHead + `<w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:p><w:pPr><w:jc w:val="right"/></w:pPr><w:r><w:drawing><wp:inline><wp:extent cx="` + cx + `" cy="` + cy + `"/><wp:docPr id="9001" name="Logo" descr="Logo"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="9001" name="Logo"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rId1"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="` + cx + `" cy="` + cy + `"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p></w:hdr>`
}

// pptMark is the logo at the foot of a slide.
func pptMark(m []byte, r *rels) string {
	cfg, err := png.DecodeConfig(bytes.NewReader(m))
	if err != nil {
		return ""
	}
	k := min(1500000/float64(cfg.Width), 380000/float64(cfg.Height))
	w, h := int(float64(cfg.Width)*k), int(float64(cfg.Height)*k)
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="9001" name="Logo" descr="Logo"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		r.add("image", "../media/logo.png", false), slideW-280000-w, slideH-200000-h, w, h)
}

// Dark reports whether a colour, as RRGGBB, is a dark one.
func Dark(hex string) bool { return light(hex) < .18 }
