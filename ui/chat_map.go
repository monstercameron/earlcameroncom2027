package ui

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The map a reply shows its places on: a drawing whose background is squares
// of OpenStreetMap, fetched through this server.

const (
	mapW, mapH = 640.0, 300.0 // of the drawing, in its own units
	mapMost    = 18
)

// atlas is what the reader has done with a map.
type atlas struct {
	zoom *rx.Signal[int]
	at   *rx.Signal[[2]float64] // the middle, as parts of the whole world
	pick *rx.Signal[int]        // the place that is picked, or -1
}

// spot is where a place is, as parts of the whole world.
func spot(lat, lon float64) [2]float64 {
	s := math.Sin(min(max(lat, -85), 85) * math.Pi / 180)
	return [2]float64{lon/360 + 0.5, 0.5 - math.Log((1+s)/(1-s))/(4*math.Pi)}
}

// fitMap is the closest look that has every place in it.
func fitMap(l []cards.Place) (zoom int, at [2]float64) {
	lo, hi := [2]float64{1, 1}, [2]float64{0, 0}
	for _, p := range l {
		for i, v := range spot(p.Lat, p.Lon) {
			lo[i], hi[i] = min(lo[i], v), max(hi[i], v)
		}
	}
	at = [2]float64{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2}
	for zoom = 16; zoom > 2; zoom-- {
		if world := 256 * math.Exp2(float64(zoom)); (hi[0]-lo[0])*world < mapW-160 && (hi[1]-lo[1])*world < mapH-90 {
			break
		}
	}
	return zoom, at
}

type mapTile struct{ Z, X, Y int }

const mapCols, mapRows = 4, 3 // the most squares the drawing can show

// tileAt is the square that one of the drawing's pictures shows. A square
// stays with its picture while the map moves.
func tileAt(zoom, col, row int, at [2]float64) (mapTile, bool) {
	n := 1 << zoom
	first := func(mid, size float64, i, of int) int {
		k := int(math.Floor((mid*256*float64(n) - size/2) / 256))
		return k + ((i-k)%of+of)%of
	}
	m := mapTile{zoom, first(at[0], mapW, col, mapCols), first(at[1], mapH, row, mapRows)}
	return m, m.X >= 0 && m.Y >= 0 && m.X < n && m.Y < n
}

// drawMap draws a map from one distance. Its parts stay and only their
// places change: Werks puts what is added to a drawing later among the
// HTML, where it can't be seen.
func drawMap(z int, s *atlas, places []cards.Place, pick func(int)) h.Node {
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
	world := 256 * math.Exp2(float64(z))
	mid := s.at.Peek() // drawings count in short numbers, so ones near the middle are used
	base := [2]float64{math.Floor(mid[0]*world/256) * 256, math.Floor(mid[1]*world/256) * 256}
	items := []h.Item{h.BindAttr("transform", func(t *rx.Track) string {
		at := s.at.Get(t)
		return "translate(" + num(mapW/2-(at[0]*world-base[0])) + " " + num(mapH/2-(at[1]*world-base[1])) + ")"
	})}
	for i := range mapCols * mapRows {
		tile := func(t *rx.Track) (mapTile, bool) { return tileAt(z, i%mapCols, i/mapCols, s.at.Get(t)) }
		items = append(items, h.Elem("image", h.Attr("width", "256.5"), h.Attr("height", "256.5"),
			h.BindAttr("x", func(t *rx.Track) string { m, _ := tile(t); return num(float64(m.X)*256 - base[0]) }),
			h.BindAttr("y", func(t *rx.Track) string { m, _ := tile(t); return num(float64(m.Y)*256 - base[1]) }),
			h.BindAttr("href", func(t *rx.Track) string {
				if m, ok := tile(t); ok {
					return fmt.Sprintf("/chat/tile/%d/%d/%d.png", m.Z, m.X, m.Y)
				}
				return ""
			})))
	}
	for i, p := range places {
		at := spot(p.Lat, p.Lon)
		items = append(items, h.G(chatPin.Sheet(), h.Attr("role", "button"), h.Attr("tabindex", "0"), h.Attr("data-ec", "pin"), h.Attr("aria-label", strconv.Itoa(i+1)+", "+p.Name), h.Attr("transform", "translate("+num(at[0]*world-base[0])+" "+num(at[1]*world-base[1])+")"),
			h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(s.pick.Get(t) == i) }),
			h.OnClick(func(h.Event) { pick(i) }), h.OnKeyDown(func(e h.Event) {
				if e.Key() == "Enter" || e.Key() == " " {
					e.PreventDefault()
					e.StopPropagation()
					pick(i)
				}
			}),
			h.Circle(h.Attr("r", "13")), h.Elem("text", h.Attr("text-anchor", "middle"), h.Attr("dy", "5"), h.T(strconv.Itoa(i+1)))))
	}
	return h.Svg(h.Attr("viewBox", fmt.Sprintf("0 0 %g %g", mapW, mapH)), h.Attr("preserveAspectRatio", "xMidYMid slice"), h.G(items...))
}

func (c *chatState) atlas(ctx context.Context, key string, v cards.Places) h.Node {
	s := kept(c, key, func() *atlas {
		z, at := fitMap(v.Places)
		return &atlas{rx.New(z), rx.New(at), rx.New(-1)}
	})
	move := func(dx, dy float64) {
		world := 256 * math.Exp2(float64(s.zoom.Peek()))
		at := s.at.Peek()
		s.at.Set([2]float64{min(max(at[0]+dx/world, 0), 1), min(max(at[1]+dy/world, 0), 1)})
	}
	look := func(by int) { s.zoom.Set(min(max(s.zoom.Peek()+by, 1), mapMost)) }
	pick := func(i int) {
		if s.pick.Peek() == i {
			s.pick.Set(-1)
			return
		}
		s.pick.Set(i)
		p := v.Places[i]
		s.at.Set(spot(p.Lat, p.Lon))
	}

	var box *h.ElRef
	held, from := -1, [2]float64{}
	drop := func(e h.Event) {
		if e.PointerID() == held {
			held = -1
		}
	}
	view := h.Div(chatMap.Sheet(), h.Attr("data-ec", "map"),
		h.Attr("role", "group"), h.Attr("tabindex", "0"), h.Attr("aria-label", "Map of "+count(len(v.Places), "place")+". Move it with the arrow keys, and press plus or minus to look closer or further away."),
		h.OnMount(func(_ context.Context, el *h.ElRef) { box = el }),
		h.OnPointerDown(func(e h.Event) {
			if e.Button() == 0 {
				held, from = e.PointerID(), [2]float64{e.ClientX(), e.ClientY()}
			}
		}),
		h.OnPointerMove(func(e h.Event) {
			if e.PointerID() != held || box == nil {
				return
			}
			to := [2]float64{e.ClientX(), e.ClientY()}
			if dx, dy := to[0]-from[0], to[1]-from[1]; dx != 0 || dy != 0 {
				if !box.HasPointerCapture(held) { // only once it moves, so that a press still reaches a pin
					if math.Hypot(dx, dy) < 4 {
						return
					}
					box.SetPointerCapture(held)
				}
				r := box.BoundingRect()
				scale := max(r.Width/mapW, r.Height/mapH, 0.1)
				from = to
				move(-dx/scale, -dy/scale)
			}
		}),
		h.OnPointerUp(drop), h.OnPointerCancel(drop), h.OnPointerLeave(func(e h.Event) {
			if box != nil && !box.HasPointerCapture(held) {
				drop(e)
			}
		}),
		h.OnKeyDown(func(e h.Event) {
			switch e.Key() {
			case "ArrowLeft":
				move(-80, 0)
			case "ArrowRight":
				move(80, 0)
			case "ArrowUp":
				move(0, -60)
			case "ArrowDown":
				move(0, 60)
			case "+", "=":
				look(1)
			case "-":
				look(-1)
			default:
				return
			}
			e.PreventDefault()
		}),
		h.Key(s.zoom.Get, func(ctx context.Context, z int) h.Node { return drawMap(z, s, v.Places, pick) }))

	small := func(label, icon string, fn func()) h.Node {
		return h.Button(chatMapKey.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", label), h.Attr("title", label), h.OnClick(func(h.Event) { fn() }), h.T(icon))
	}
	rows := []h.Item{chatWeather.Sheet(), h.Attr("data-ec", "places")}
	for i, p := range v.Places {
		var more []string
		for _, s := range []string{p.Kind, p.Cuisine, p.Where} {
			if s != "" {
				more = append(more, s)
			}
		}
		links := []h.Item{chatPlaceLinks.Sheet()}
		link := func(label, href string) {
			links = append(links, h.A(chatUnder.Sheet(), h.Href(safeLinkURL(href)), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T(label)))
		}
		if p.Web != "" {
			link("Website", p.Web)
		}
		link("Directions", "https://www.openstreetmap.org/directions?to="+url.QueryEscape(fmt.Sprintf("%.6f,%.6f", p.Lat, p.Lon)))
		link("Details", p.Link)
		about := []h.Item{chatPlaceText.Sheet(), h.Div(h.Strong(h.T(p.Name))), h.Div(meta.Sheet(), h.T(strings.Join(more, ", ")))}
		for _, s := range []string{p.Hours, p.Phone, p.About} {
			if s != "" {
				about = append(about, h.Div(meta.Sheet(), h.T(s)))
			}
		}
		rows = append(rows, h.Li(chatSpotRow.Sheet(), h.BindAttr("data-on", func(t *rx.Track) string { return strconv.FormatBool(s.pick.Get(t) == i) }),
			h.Button(chatPlaceNum.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", strconv.Itoa(i+1)+", show "+p.Name+" on the map"), h.OnClick(func(h.Event) { pick(i) }), h.T(strconv.Itoa(i+1))),
			h.Div(append(about, h.Div(links...))...)))
	}
	return slip("Places: "+v.Query, hue(emerald), h.Div(chatMapBox.Sheet(), view,
		h.Div(chatMapTools.Sheet(), small("Look closer", "+", func() { look(1) }), small("Look from further away", "−", func() { look(-1) }), small("Show all places", "All", func() {
			z, at := fitMap(v.Places)
			s.zoom.Set(z)
			s.at.Set(at)
			s.pick.Set(-1)
		})),
		h.A(chatMapBy.Sheet(), h.Href("https://www.openstreetmap.org/copyright"), h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"), h.T("© OpenStreetMap contributors"))),
		h.Ul(rows...))
}

var mapGlobals = []css.GlobalRule{
	css.Global(css.LayerBaseState, `[data-ec="map"] > svg`, css.Decls("display: block; inline-size: 100%; block-size: 100%")),
	css.Global(css.LayerBaseState, `[data-ec="map"]:active`, css.Decls("cursor: grabbing")),
	css.Global(css.LayerBaseState, `[data-ec="pin"] circle`, css.Decls("fill: #1D2327; stroke: #fff; stroke-width: 2.5")),
	css.Global(css.LayerBaseState, `[data-ec="pin"] text`, css.Decls("fill: #fff")),
	css.Global(css.LayerBaseState, `[data-ec="pin"]:is([aria-pressed="true"], :hover) circle`, css.Decls("fill: var(--ec-red); stroke-width: 3.5")),
	css.Global(css.LayerBaseState, `[data-ec="pin"]:focus-visible circle`, css.Decls("stroke: var(--ec-cobalt); stroke-width: 5")),
	css.Global(css.LayerBaseState, `[data-ec="places"] > li[data-on="true"]`, css.Decls("background: color-mix(in srgb, var(--ec-cobalt) 14%, transparent)")),
}
