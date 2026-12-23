package ui

import (
	"math"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func TestFitMap(t *testing.T) {
	lisbon := cards.Place{Lat: 38.7223, Lon: -9.1393}
	if z, at := fitMap([]cards.Place{lisbon}); z != 16 || at != spot(lisbon.Lat, lisbon.Lon) {
		t.Error(z, at)
	}
	if z, _ := fitMap([]cards.Place{lisbon, {Lat: 41.15, Lon: -8.61}}); z < 6 || z > 8 {
		t.Error("Lisbon and Porto at", z)
	}
	if z, _ := fitMap([]cards.Place{{Lat: -40, Lon: -170}, {Lat: 60, Lon: 170}}); z != 2 {
		t.Error("the world at", z)
	}
	if p := spot(0, 0); math.Abs(p[0]-0.5)+math.Abs(p[1]-0.5) > 1e-9 {
		t.Error(p)
	}
	// Lisbon is in the square 3888, 3140 of zoom 13, and every square that shows is there once.
	for _, at := range [][2]float64{spot(38.7223, -9.1393), {0.47, 0.38}, {0.0001, 0.9999}} {
		seen, l := map[mapTile]bool{}, 0
		for i := range mapCols * mapRows {
			if m, ok := tileAt(13, i%mapCols, i/mapCols, at); ok {
				seen[m] = true
				l++
			}
		}
		for _, d := range [][2]float64{{0, 0}, {-mapW / 2, -mapH / 2}, {mapW/2 - 1, mapH/2 - 1}} {
			world := 256 * math.Exp2(13)
			m := mapTile{13, int(math.Floor((at[0]*world + d[0]) / 256)), int(math.Floor((at[1]*world + d[1]) / 256))}
			if in := m.X >= 0 && m.Y >= 0 && m.X < 8192 && m.Y < 8192; seen[m] != in || len(seen) != l {
				t.Error(at, d, m, seen)
			}
		}
	}
	if m, ok := tileAt(13, 3888%mapCols, 3140%mapRows, spot(38.7223, -9.1393)); !ok || m != (mapTile{13, 3888, 3140}) {
		t.Error(m)
	}
}
