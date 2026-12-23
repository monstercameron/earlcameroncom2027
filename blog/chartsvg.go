package blog

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
)

// chartInks are readable on white and apart from each other.
var chartInks = []string{"#2F5BD0", "#C8402F", "#2E7D4F", "#B7791F", "#6B46A8", "#1F7F8C", "#A83E74", "#59636B"}

// SVG draws a chart as a picture that stands alone, on white: for exports,
// prints and shared pages, which don't run the site's client.
func (c Chart) SVG() string {
	const w, h = 720.0, 420.0
	var b strings.Builder
	esc := html.EscapeString
	text := func(x, y float64, anchor string, size int, s string) {
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="%s" font-size="%d" fill="#333">%s</text>`, x, y, anchor, size, esc(s))
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" role="img" aria-label="%s" font-family="Georgia, serif"><rect width="100%%" height="100%%" fill="#fff"/>`, w, h, w, h, esc(c.Title))
	top := 20.0
	if c.Title != "" {
		text(w/2, 30, "middle", 18, c.Title)
		top = 48
	}
	round := c.Type == "pie" || c.Type == "donut"
	names := []string{}
	if round {
		names = c.Labels
	} else if len(c.Series) > 1 {
		for _, s := range c.Series {
			names = append(names, s.Name)
		}
	}
	bottom := h - 14
	if n := len(names); n > 0 { // the key, along the bottom
		x, rows := 24.0, [][]int{{}}
		for i, s := range names {
			need := 26 + 7*float64(len([]rune(clipLabel(s, 28))))
			if x+need > w-20 && len(rows[len(rows)-1]) > 0 {
				rows, x = append(rows, []int{}), 24
			}
			x += need
			rows[len(rows)-1] = append(rows[len(rows)-1], i)
		}
		rows = rows[:min(len(rows), 4)]
		bottom -= float64(len(rows)) * 18
		for r, row := range rows {
			x := 24.0
			y := bottom + 14 + float64(r)*18
			for _, i := range row {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="11" height="11" rx="2" fill="%s"/>`, x, y-10, chartInks[i%len(chartInks)])
				text(x+16, y, "start", 12, clipLabel(names[i], 28))
				x += 26 + 7*float64(len([]rune(clipLabel(names[i], 28))))
			}
		}
	}
	switch {
	case round:
		c.round(&b, w/2, (top+bottom)/2, (bottom-top)/2-12, text)
	case c.Type == "radar":
		c.radar(&b, w/2, (top+bottom)/2, (bottom-top)/2-24, text)
	default:
		c.axes(&b, w, top, bottom, text)
	}
	b.WriteString("</svg>")
	return b.String()
}

func clipLabel(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (c Chart) value(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if a := math.Abs(v); a >= 1000 || v != math.Trunc(v) && a >= 0.01 {
		s = strconv.FormatFloat(v, 'f', max(0, 2-int(math.Log10(max(a, 1)))), 64)
	}
	switch {
	case c.Unit == "%":
		return s + "%"
	case c.Unit != "":
		return s + " " + c.Unit
	}
	return s
}

func at(s ChartSeries, i int) float64 {
	if i < len(s.Values) {
		return s.Values[i]
	}
	return math.NaN()
}

type drawText func(x, y float64, anchor string, size int, s string)

func (c Chart) round(b *strings.Builder, cx, cy, r float64, text drawText) {
	if len(c.Series) == 0 {
		return
	}
	total := 0.0
	for i := range c.Labels {
		if v := at(c.Series[0], i); v > 0 {
			total += v
		}
	}
	a := -math.Pi / 2
	for i := range c.Labels {
		v := at(c.Series[0], i)
		if !(v > 0) || total == 0 {
			continue
		}
		turn := v / total * 2 * math.Pi
		ink := chartInks[i%len(chartInks)]
		if turn > 2*math.Pi-1e-6 {
			fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`, cx, cy, r, ink)
		} else {
			big := 0
			if turn > math.Pi {
				big = 1
			}
			fmt.Fprintf(b, `<path d="M%.2f %.2f L%.2f %.2f A%.2f %.2f 0 %d 1 %.2f %.2f Z" fill="%s" stroke="#fff" stroke-width="1.5"/>`, cx, cy, cx+r*math.Cos(a), cy+r*math.Sin(a), r, r, big, cx+r*math.Cos(a+turn), cy+r*math.Sin(a+turn), ink)
		}
		if turn > 0.25 {
			m, d := a+turn/2, r*0.72
			fmt.Fprintf(b, `<text x="%.1f" y="%.1f" text-anchor="middle" font-size="12" fill="#fff">%.0f%%</text>`, cx+d*math.Cos(m), cy+d*math.Sin(m)+4, v/total*100)
		}
		a += turn
	}
	if c.Type == "donut" {
		fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="#fff"/>`, cx, cy, r*0.5)
		text(cx, cy+5, "middle", 16, c.value(total))
	}
}

func (c Chart) radar(b *strings.Builder, cx, cy, r float64, text drawText) {
	n := len(c.Labels)
	if n < 3 {
		return
	}
	top := 0.0
	for _, s := range c.Series {
		for _, v := range s.Values {
			if v > top {
				top = v
			}
		}
	}
	if c.HasDomain {
		top = c.Max
	}
	if top == 0 {
		top = 1
	}
	spot := func(i int, v float64) (float64, float64) {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
		return cx + r*v/top*math.Cos(a), cy + r*v/top*math.Sin(a)
	}
	ring := func(of func(int) float64) string {
		p := []string{}
		for i := range n {
			x, y := spot(i, of(i))
			p = append(p, fmt.Sprintf("%.1f,%.1f", x, y))
		}
		return strings.Join(p, " ")
	}
	for k := 1; k <= 4; k++ {
		fmt.Fprintf(b, `<polygon points="%s" fill="none" stroke="#ddd"/>`, ring(func(int) float64 { return top * float64(k) / 4 }))
	}
	for i, l := range c.Labels {
		x, y := spot(i, top*1.09)
		anchor := "middle"
		if x > cx+10 {
			anchor = "start"
		} else if x < cx-10 {
			anchor = "end"
		}
		text(x, y+4, anchor, 12, clipLabel(l, 22))
	}
	for k, s := range c.Series {
		ink := chartInks[k%len(chartInks)]
		fmt.Fprintf(b, `<polygon points="%s" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="2"/>`, ring(func(i int) float64 {
			if v := at(s, i); v > 0 {
				return v
			}
			return 0
		}), ink, ink)
	}
}

// axes draws bars, lines and areas.
func (c Chart) axes(b *strings.Builder, w, top, bottom float64, text drawText) {
	n := len(c.Labels)
	if n == 0 || len(c.Series) == 0 {
		return
	}
	lo, hi := 0.0, 0.0
	if c.Type == "line" {
		lo, hi = math.Inf(1), math.Inf(-1)
	}
	for i := range n {
		up, down := 0.0, 0.0
		for _, s := range c.Series {
			v := at(s, i)
			if math.IsNaN(v) {
				continue
			}
			if c.Stacked && c.Type != "line" {
				if v > 0 {
					up += v
				} else {
					down += v
				}
				v = up
				lo = min(lo, down)
			}
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	if math.IsInf(lo, 0) {
		lo, hi = 0, 1
	}
	step := niceStep((hi - lo) / 5)
	if c.HasDomain {
		lo, hi = c.Min, c.Max
		step = niceStep((hi - lo) / 5)
	} else {
		lo, hi = math.Floor(lo/step)*step, math.Ceil(hi/step)*step
	}
	if hi <= lo {
		hi = lo + step
	}
	side := c.Type == "bar" && c.Horizontal
	left, right := 58.0, w-20
	if c.YTitle != "" {
		left += 18
	}
	if side {
		left = 150
	}
	low := bottom - 24
	if c.XTitle != "" {
		low -= 18
	}
	val := func(v float64) float64 { return low - (v-lo)/(hi-lo)*(low-top) }
	if side {
		val = func(v float64) float64 { return left + (v-lo)/(hi-lo)*(right-left) }
	}
	for v := lo; v <= hi+step/1e6; v += step {
		if p := val(v); side {
			fmt.Fprintf(b, `<line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke="#e3e3e3"/>`, p, p, top, low)
			text(p, low+16, "middle", 11, c.value(v))
		} else {
			fmt.Fprintf(b, `<line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke="#e3e3e3"/>`, left, right, p, p)
			text(left-7, p+4, "end", 11, c.value(v))
		}
	}
	span := (right - left) / float64(n)
	if side {
		span = (low - top) / float64(n)
	}
	mid := func(i int) float64 {
		if side {
			return top + span*(float64(i)+0.5)
		}
		return left + span*(float64(i)+0.5)
	}
	each := max(1, int(math.Ceil(float64(n)*62/(right-left))))
	if side {
		each = max(1, int(math.Ceil(float64(n)*15/(low-top))))
	}
	for i, l := range c.Labels {
		if i%each != 0 {
			continue
		}
		if side {
			text(left-8, mid(i)+4, "end", 12, clipLabel(l, 20))
		} else {
			text(mid(i), low+16, "middle", 11, clipLabel(l, max(4, int(span*float64(each)/6.5))))
		}
	}
	if c.XTitle != "" {
		text((left+right)/2, bottom-4, "middle", 12, c.XTitle)
	}
	if c.YTitle != "" && !side {
		fmt.Fprintf(b, `<text transform="translate(16 %.1f) rotate(-90)" text-anchor="middle" font-size="12" fill="#333">%s</text>`, (top+low)/2, html.EscapeString(c.YTitle))
	}
	up, down := make([]float64, n), make([]float64, n)
	for k, s := range c.Series {
		ink := chartInks[k%len(chartInks)]
		if c.Type == "bar" {
			wide := span * 0.72
			if !c.Stacked {
				wide /= float64(len(c.Series))
			}
			for i := range n {
				v := at(s, i)
				if math.IsNaN(v) {
					continue
				}
				from, to := max(lo, min(0, hi)), v
				at := mid(i) - span*0.36
				if c.Stacked {
					base := &up[i]
					if v < 0 {
						base = &down[i]
					}
					from, to = *base, *base+v
					*base = to
				} else {
					at += wide * float64(k)
				}
				p, q := val(from), val(to)
				if side {
					fmt.Fprintf(b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, min(p, q), at, math.Abs(q-p), max(wide-1, 1), ink)
				} else {
					fmt.Fprintf(b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, at, min(p, q), max(wide-1, 1), math.Abs(q-p), ink)
				}
				if c.Values && !c.Stacked {
					if side {
						text(max(p, q)+4, at+wide/2+4, "start", 11, c.value(v))
					} else {
						text(at+wide/2, min(p, q)-4, "middle", 11, c.value(v))
					}
				}
			}
			continue
		}
		var run []string
		first, last := 0.0, 0.0
		end := func() {
			if len(run) == 0 {
				return
			}
			line := "M" + strings.Join(run, " L")
			if c.Type == "area" {
				base := val(max(lo, min(0, hi)))
				fmt.Fprintf(b, `<path d="%s L%.1f %.1f L%.1f %.1f Z" fill="%s" fill-opacity="0.25"/>`, line, last, base, first, base, ink)
			}
			fmt.Fprintf(b, `<path d="%s" fill="none" stroke="%s" stroke-width="2.2" stroke-linejoin="round"/>`, line, ink)
			run = nil
		}
		for i := range n {
			v := at(s, i)
			if math.IsNaN(v) {
				end()
				continue
			}
			if c.Stacked && c.Type == "area" {
				up[i] += v
				v = up[i]
			}
			if len(run) == 0 {
				first = mid(i)
			}
			last = mid(i)
			run = append(run, fmt.Sprintf("%.1f %.1f", last, val(v)))
			if n <= 24 {
				fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="2.8" fill="%s"/>`, last, val(v), ink)
			}
		}
		end()
	}
}

func niceStep(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if v <= m*p {
			return m * p
		}
	}
	return 10 * p
}

// Rows are a chart's data as a table, with its headings first.
func (c Chart) Rows() [][]string {
	head := []string{c.XTitle}
	for _, s := range c.Series {
		head = append(head, s.Name)
	}
	out := [][]string{head}
	for i, l := range c.Labels {
		row := []string{l}
		for _, s := range c.Series {
			if v := at(s, i); math.IsNaN(v) {
				row = append(row, "")
			} else {
				row = append(row, strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
		out = append(out, row)
	}
	return out
}
