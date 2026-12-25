package ui

import (
	"github.com/monstercameron/earlcameroncom2027/glyph"
	"strings"

	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/content"
)

// part is one project's line in the score: its colour and where it links.
type part struct{ colour, href string }

var parts = map[string]part{
	"CashFlux":        {"emerald", "https://github.com/monstercameron/CashFlux"},
	"GoWebFrameWerks": {"yellow", "https://github.com/monstercameron/GoWebFrameWerks"},
	"ArticleFlux":     {"cobalt", "https://github.com/monstercameron/ArticleFlux"},
	"CodeFlux":        {"red", "https://github.com/monstercameron/CodeFlux"},
}

// geom is one drawing of a staff. The wide one fills a desktop column; the
// narrow one fits a phone without scrolling. Both scale without distortion.
type geom struct{ w, gap, top, r float64 }

var (
	wideGeom   = geom{w: 1000, gap: 8, top: 22, r: 4.4}
	narrowGeom = geom{w: 520, gap: 6, top: 26, r: 2.9}
)

func (g geom) h() float64 { return g.gap*4 + g.top*2 }

type staffData struct {
	Name  string `json:"name"`
	Weeks []int  `json:"weeks"`
}

// scoreOrder is the score's staves, in the same order as the Repertoire.
var scoreOrder = []string{"CashFlux", "GoWebFrameWerks", "ArticleFlux", "CodeFlux"}

// scoreRows are the projects drawn in the score: the four in the Repertoire.
// GoWebComponents was GoWebFrameWerks' first version, so its weeks count
// toward the framework's staff.
func scoreRows() []staffData {
	by := map[string][]int{}
	for _, r := range content.Commits.Rows {
		name := r.Name
		if name == "GoWebComponents" {
			name = "GoWebFrameWerks"
		}
		w := by[name]
		if w == nil {
			w = make([]int, len(r.Weeks))
		}
		for i, v := range r.Weeks {
			w[i] += v
		}
		by[name] = w
	}
	out := make([]staffData, 0, len(scoreOrder))
	for _, n := range scoreOrder {
		if w, ok := by[n]; ok {
			out = append(out, staffData{n, w})
		}
	}
	return out
}

// totals sums the commits and the weeks with any commits.
func totals() (commitsN, weeksN int) {
	s := content.Commits
	active := make([]bool, len(s.WeekStarts))
	for _, r := range scoreRows() {
		for i, v := range r.Weeks {
			commitsN += v
			if v > 0 {
				active[i] = true
			}
		}
	}
	for _, a := range active {
		if a {
			weeksN++
		}
	}
	return
}

// score draws the year as music: each project is a staff and each week with
// commits is a note, higher and larger the busier the week was.
func score(ctx context.Context) h.Node {
	s := content.Commits
	rows := []h.Item{scoreInner.Sheet()}
	for _, r := range scoreRows() {
		rows = append(rows, staff(ctx, r.Name, r.Weeks, s.WeekStarts))
	}
	rows = append(rows, months(ctx, s.WeekStarts))
	return h.Figure(scoreWrap.Sheet(), h.Attr("aria-label", t(ctx, "score.label")),
		h.Div(scoreTitle.Sheet(),
			h.Span(scoreHead.Sheet(), h.T(t(ctx, "score.head"))),
			h.Span(scoreSub.Sheet(), h.T(t(ctx, "score.sub"))),
		),
		h.Div(rows...),
		kit.Disclosure(ctx, kit.DisclosureOpts{Summary: msg(ctx, "score.table"), Body: heatmap, Common: quiet}),
	)
}

// staff is one project's row: name, staff and total.
func staff(ctx context.Context, name string, weeks []int, starts []string) h.Node {
	p := parts[name]
	total := 0
	for _, v := range weeks {
		total += v
	}
	// The link's name is exactly the words on screen ("GoWebFrameWerks
	// 1,527 commits"), so speech and voice control match it (WCAG 2.5.3); the
	// activity and new-tab destination, which only screen readers hear, are its
	// description. The hover hint stays aria-hidden so it never alters the name
	// or announces the decorative icon.
	act := "score-act-" + strings.ToLower(name)
	return h.A(scoreRow.Sheet(), partVar[p.colour].Sheet(), h.Attr("data-ec", "score-row"), h.Href(p.href), h.Target("_blank"), h.Rel("noopener noreferrer"), h.Aria("describedby", act),
		nameLabel(ctx, name),
		h.Span(scoreStaff.Sheet(),
			drawStaff(ctx, wideGeom, wideOnly, weeks, starts),
			drawStaff(ctx, narrowGeom, narrowOnly, weeks, starts),
			h.Span(scoreHint.Sheet(), h.Attr("data-ec", "score-hint"), h.Attr("aria-hidden", "true"),
				h.T(t(ctx, "score.repo")),
				cue("external")(ctx),
			),
		),
		h.Span(scoreCount.Sheet(), h.Attr("data-ec", "score-count"), h.T(commitsText(ctx, total))),
		h.Span(ds.SrOnly, h.ID(act), h.Attr("aria-hidden", "true"), h.T(staffActivity(ctx, weeks)+", "+t(ctx, "score.newTab"))),
	)
}

// nameLabel is a staff's name; CashFlux, the melody, is marked live.
func nameLabel(ctx context.Context, name string) h.Node {
	if name == "CashFlux" {
		return h.Span(scoreName.Sheet(), h.T(name+" "), h.Span(melody.Sheet(), glyph.Glyph(ctx, glyph.Opts{Name: "live", Decorative: true, Inline: true, Anim: glyph.AnimSpecial, Trigger: glyph.Loop, Speed: glyph.Slow}), h.T(t(ctx, "score.live"))))
	}
	return h.Span(scoreName.Sheet(), h.T(name))
}

// staffActivity is the part of a staff's name that only screen readers hear.
func staffActivity(ctx context.Context, weeks []int) string {
	n, all := activeWeeks(weeks)
	return t(ctx, "score.active", i18n.Str("n", strconv.Itoa(n)), i18n.Str("total", strconv.Itoa(all)))
}

// drawStaff draws five lines, a bar line at each month and the notes.
func drawStaff(ctx context.Context, g geom, show *ds.Lazy, weeks []int, starts []string) h.Node {
	col := g.w / float64(len(weeks))
	bottom := g.top + 4*g.gap
	svg := []h.Item{
		scoreSvg.Sheet(), show.Sheet(),
		h.Attr("viewBox", "0 0 "+f(g.w)+" "+f(g.h())),
		h.Attr("aria-hidden", "true"),
	}
	for l := 0; l < 5; l++ {
		y := g.top + float64(l)*g.gap
		svg = append(svg, h.Line(staffLine.Sheet(), xy("x1", 0), xy("x2", g.w), xy("y1", y), xy("y2", y), h.Attr("vector-effect", "non-scaling-stroke")))
	}
	bars := append(monthStarts(starts), len(weeks))
	for _, i := range bars {
		x := float64(i) * col
		svg = append(svg, h.Line(barLine.Sheet(), xy("x1", x), xy("x2", x), xy("y1", g.top), xy("y2", bottom), h.Attr("vector-effect", "non-scaling-stroke")))
	}
	for i, v := range weeks {
		if v == 0 {
			continue
		}
		// Pitch climbs half a staff space for each doubling of commits.
		step := 0
		for c := v; c > 1 && step < 9; c /= 2 {
			step++
		}
		x := (float64(i) + 0.5) * col
		y := bottom - float64(step)*g.gap/2
		r := g.r + float64(step)*g.r*0.09
		d, _ := time.Parse("2006-01-02", starts[i])
		note := []h.Item{playAt(i).Sheet(), h.Elem("title", h.T(t(ctx, "score.week", i18n.Str("date", dayMonth(ctx, d)), i18n.Str("commits", commitsText(ctx, v)))))}
		// Busy weeks get a stem, so the loudest passages read at a glance.
		if step >= 5 {
			sx := x + r*1.15
			note = append(note, h.Line(noteStem.Sheet(), xy("x1", sx), xy("x2", sx), xy("y1", y), xy("y2", y-3.3*g.gap), h.Attr("vector-effect", "non-scaling-stroke")))
		}
		note = append(note, h.Elem("ellipse", noteFill.Sheet(),
			xy("cx", x), xy("cy", y), xy("rx", r*1.3), xy("ry", r),
			h.Attr("transform", "rotate(-20 "+f(x)+" "+f(y)+")")))
		svg = append(svg, h.Elem("g", note...))
	}
	sweep := sweepWide
	if g == narrowGeom {
		sweep = sweepNarrow
	}
	svg = append(svg, h.Line(playhead.Sheet(), sweep.Sheet(), xy("x1", 0), xy("x2", 0), xy("y1", g.top-g.gap), xy("y2", bottom+g.gap), h.Attr("vector-effect", "non-scaling-stroke")))
	return h.Svg(svg...)
}

// months labels the bar lines with month names.
func months(ctx context.Context, starts []string) h.Node {
	labels := []h.Item{monthGrid.Sheet(), weeksIs(len(starts)).Sheet(), h.Attr("aria-hidden", "true")}
	for _, i := range monthStarts(starts) {
		d, _ := time.Parse("2006-01-02", starts[i])
		labels = append(labels, h.Span(monthAt(i).Sheet(), h.T(monthShort(ctx, d.AddDate(0, 0, 6)))))
	}
	return h.Div(scoreMonth.Sheet(), h.Div(labels...))
}

// monthStarts is the week index at which each month begins.
func monthStarts(starts []string) []int {
	var out []int
	for i, d := range starts {
		t, _ := time.Parse("2006-01-02", d)
		if i == 0 || t.AddDate(0, 0, 6).Month() != t.AddDate(0, 0, -1).Month() {
			out = append(out, i)
		}
	}
	return out
}

// activeWeeks counts the weeks with commits, out of all the weeks.
func activeWeeks(weeks []int) (n, total int) {
	for _, v := range weeks {
		if v > 0 {
			n++
		}
	}
	return n, len(weeks)
}

// heatmap is the same data as a chart and an accessible table.
func heatmap(ctx context.Context) h.Node {
	s := content.Commits
	x := make([]kit.Text, len(s.WeekStarts))
	for i, d := range s.WeekStarts {
		day, _ := time.Parse("2006-01-02", d)
		x[i] = kit.Lit(dayMonth(ctx, day))
	}
	rs := scoreRows()
	y := make([]kit.Text, len(rs))
	cells := make([][]float64, len(rs))
	for i, r := range rs {
		y[i] = kit.Lit(r.Name)
		for _, v := range r.Weeks {
			cells[i] = append(cells[i], float64(v))
		}
	}
	return charts.Heatmap(ctx, charts.HeatmapOpts{
		Title: msg(ctx, "heat.title"), XLabels: rx.Const(x), YLabels: rx.Const(y), Cells: rx.Const(cells),
		Domain: charts.Domain{Min: 0, Max: 400}, FormatValue: func(v float64) string { return commitsText(ctx, int(v)) }, MissingLabel: msg(ctx, "heat.none"),
	})
}

func xy(k string, v float64) h.Item { return h.Attr(k, f(v)) }

func f(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
