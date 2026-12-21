package ui

import (
	"context"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"
	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Code, video and chart blocks in a post (see blog/code.go, video.go and
// chart.go for how they are written). Each one also has plain HTML in the
// feed and in the prerendered page: the code as text, the video as a link
// or a player, the chart as a table.

// ---- Code -------------------------------------------------------------------

// codeBlock is highlighted code with a Copy button. The highlighting is
// done on the server (Widgets' CodeBlock has no tokens yet,
// GoWebFrameWidgets#175), so the page only draws classed spans.
func codeBlock(ctx context.Context, c *BlogCode) h.Node {
	status := rx.New("") // the message key shown after a press
	marked := map[int]bool{}
	for _, n := range c.Marked {
		marked[n] = true
	}
	lines := make([]h.Item, 0, len(c.Lines)*2)
	for i, line := range c.Lines {
		toks := []h.Item{h.Attr("data-line", strconv.Itoa(i+1))}
		if marked[i+1] {
			toks = append(toks, h.Attr("data-mark", ""))
		}
		for _, tok := range line {
			if tok.C == "" {
				toks = append(toks, h.T(tok.T))
				continue
			}
			toks = append(toks, h.Span(h.Attr("data-t", tok.C), h.T(tok.T)))
		}
		lines = append(lines, h.Span(toks...), h.T("\n"))
	}
	name := c.Label
	if name == "" {
		name = t(ctx, "code.plain")
	}
	region := t(ctx, "code.region", i18n.Str("lang", name))
	if c.Title != "" {
		region = c.Title + ", " + region
	}
	head := []h.Item{codeHead.Sheet(), h.Span(codeLang.Sheet(), h.T(name))}
	if c.Title != "" {
		head = append(head, h.Span(codeTitle.Sheet(), h.T(c.Title)))
	}
	head = append(head,
		h.Span(codeStatus.Sheet(), h.Attr("role", "status"), h.Text(func(tr *rx.Track) string {
			if key := status.Get(tr); key != "" {
				return t(ctx, key)
			}
			return ""
		})),
		kit.Button(ctx, kit.ButtonOpts{
			Label: msg(ctx, "code.copy"), Leading: cue("copy"), Variant: kit.Ghost,
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(t(ctx, "code.copyLabel", i18n.Str("lang", name)))},
			OnClick: func() {
				ds.Copy(c.Text, func(ok bool) {
					// Browsers refuse the clipboard on plain HTTP, or when the
					// reader has blocked it.
					key, hold := "code.copied", 2*time.Second
					if !ok {
						key, hold = "code.copyFailed", 6*time.Second
					}
					status.Set(key)
					app.Go(ctx, func(context.Context) {
						time.Sleep(hold)
						status.Set("")
					})
				})
			}}))
	return h.Figure(codeBox.Sheet(), h.Attr("data-ec", "code"),
		h.Div(head...),
		h.Pre(codePre.Sheet(), h.Attr("tabindex", "0"), h.Attr("role", "region"), h.Attr("aria-label", region),
			h.Code(append([]h.Item{h.Attr("data-lang", c.Lang)}, lines...)...)))
}

// ---- Video ------------------------------------------------------------------

// videoBlock is a video file in the browser's own player, or a YouTube or
// Vimeo video. An embed is a poster and a play button until it is
// pressed; only then is the provider's player loaded, so reading a post
// sends nothing to them (the poster is fetched and kept by this server).
// Widgets has no video or embed component yet (GoWebFrameWidgets#176).
func videoBlock(ctx context.Context, v *BlogVideo) h.Node {
	frame := []h.Item{videoFrame.Sheet()}
	if v.Vertical {
		frame = append(frame, h.Attr("data-vertical", ""))
	}
	var body h.Node
	if v.Provider == "" {
		label := v.Alt
		if label == "" {
			label = t(ctx, "video.file")
		}
		body = h.Div(append(frame, h.Video(videoEl.Sheet(), h.Src(v.Src+"#t=0.1"), h.Attr("controls", ""),
			h.Attr("preload", "metadata"), h.Attr("playsinline", ""), h.Attr("aria-label", label),
			h.A(h.Href(v.Src), h.T(t(ctx, "video.download")))))...)
	} else {
		body = embedFrame(ctx, v, frame)
	}
	box := []h.Item{videoBox.Sheet(), body}
	if v.Caption != "" {
		box = append(box, h.Figcaption(picCaption.Sheet(), h.Lang("en"), h.T(v.Caption)))
	}
	return h.Figure(box...)
}

// embedFrame is the poster-then-player of a YouTube or Vimeo video.
func embedFrame(ctx context.Context, v *BlogVideo, frame []h.Item) h.Node {
	playing := rx.New(false)
	provider := "YouTube"
	if v.Provider == "vimeo" {
		provider = "Vimeo"
	}
	title := v.Alt
	if title == "" {
		title = t(ctx, "video.untitled")
	}
	return h.IfElse(playing.Get, func(ctx context.Context) h.Node {
		// The poster that had focus is gone, so focus moves to the player's
		// frame; Tab goes on into the player.
		ref := &h.ElRef{}
		app.Go(ctx, func(context.Context) { ref.Focus() })
		return h.Div(append(frame, h.Ref(ref), h.Attr("tabindex", "-1"), h.Attr("role", "group"), h.Attr("aria-label", title),
			h.RawHTML(playerHTML(v.Embed, title)))...)
	}, func(ctx context.Context) h.Node {
		poster := []h.Item{videoPoster.Sheet(), h.Href(v.Src), h.Attr("target", "_blank"), h.Attr("rel", "noopener"),
			h.Attr("aria-label", t(ctx, "video.play", i18n.Str("title", title), i18n.Str("site", provider))),
			h.On("click", func(e h.Event) {
				// Modified clicks still open the provider's page.
				if e.CtrlKey() || e.MetaKey() || e.ShiftKey() || e.Button() != 0 || !trustedEmbed(v.Embed) {
					return
				}
				e.PreventDefault()
				playing.Set(true)
			})}
		if v.Poster != "" {
			poster = append(poster, h.Img(videoImg.Sheet(), h.Src(v.Poster), h.Alt(""), h.Attr("loading", "lazy"), h.Attr("decoding", "async"),
				h.Attr("width", "1280"), h.Attr("height", "720")))
		}
		poster = append(poster,
			h.Span(videoPlay.Sheet(), h.Attr("aria-hidden", "true"), cue("play")(ctx)),
			h.Span(videoSite.Sheet(), h.Attr("aria-hidden", "true"), h.T(t(ctx, "video.on", i18n.Str("site", provider)))))
		return h.Div(append(frame, h.A(poster...))...)
	})
}

// trustedEmbed reports whether a player address is one of the two the
// page's frame-src allows; anything else stays a link.
func trustedEmbed(u string) bool {
	return strings.HasPrefix(u, "https://www.youtube-nocookie.com/embed/") || strings.HasPrefix(u, "https://player.vimeo.com/video/")
}

// playerHTML is the provider's player. Werks has no iframe element
// (h.Elem refuses one, GoWebFrameWerks#208), so it is written as audited
// HTML: the address is checked against the two players and every
// attribute is escaped.
func playerHTML(embed, title string) sanitize.SafeHTML {
	if !trustedEmbed(embed) {
		return sanitize.HTML("", sanitize.Policy{})
	}
	return sanitize.TrustedHTML(fmt.Sprintf(`<iframe src="%s" title="%s" allow="autoplay; encrypted-media; picture-in-picture; fullscreen" allowfullscreen referrerpolicy="strict-origin-when-cross-origin"></iframe>`,
		html.EscapeString(embed), html.EscapeString(title)))
}

// ---- Charts -----------------------------------------------------------------

// chartBlock draws a chart fence with Widgets' charts. Every chart has the
// "Show data" switch, so its numbers are a table for anyone who wants
// them.
func chartBlock(ctx context.Context, c *BlogChart) h.Node {
	box := []h.Item{chartBox.Sheet()}
	if c.Error != "" {
		box = append(box,
			widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Title: msg(ctx, "chart.error"), Text: kit.Lit(c.Error)}),
			h.Pre(codePre.Sheet(), h.Attr("data-ec", "code"), h.Attr("tabindex", "0"), h.Code(h.T(c.Source))))
		return h.Figure(box...)
	}
	box = append(box, h.Div(chartPlot.Sheet(), h.Lang("en"), drawChart(ctx, c)))
	if c.Caption != "" {
		box = append(box, h.Figcaption(picCaption.Sheet(), h.Lang("en"), h.T(c.Caption)))
	}
	return h.Figure(box...)
}

func drawChart(ctx context.Context, c *BlogChart) h.Node {
	unit := c.Unit
	format := func(v float64) string {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if math.Abs(v) >= 1000 || (v != math.Trunc(v) && math.Abs(v) >= 10) {
			s = strconv.FormatFloat(v, 'f', max(0, 2-int(math.Log10(math.Abs(v)))), 64)
		}
		if unit == "%" {
			return s + "%"
		}
		if unit != "" {
			return s + " " + unit
		}
		return s
	}
	labels := make([]kit.Text, len(c.Labels))
	for i, l := range c.Labels {
		labels[i] = kit.Lit(l)
	}
	values := func(s BlogChartSeries) []float64 {
		out := make([]float64, len(s.Values))
		for i, v := range s.Values {
			out[i] = math.NaN()
			if v != nil {
				out[i] = *v
			}
		}
		return out
	}
	// No series keys: a key picks a hashed palette slot, not the site's
	// order (GoWebFrameWidgets#177).
	runs := make([]charts.Values, len(c.Series))
	for i, s := range c.Series {
		runs[i] = charts.Values{Name: kit.Lit(s.Name), Values: values(s)}
	}
	var domain charts.Domain
	if c.HasDomain {
		domain = charts.Domain{Min: c.Min, Max: c.Max}
	}
	title := kit.Lit(c.Title)
	switch c.Type {
	case "line", "area":
		series := make([]charts.Series, len(c.Series))
		for i, s := range c.Series {
			pts := make([]charts.Point, 0, len(s.Values))
			for x, y := range values(s) {
				pts = append(pts, charts.Point{X: float64(x), Y: y})
			}
			series[i] = charts.Series{Name: kit.Lit(s.Name), Points: pts}
		}
		// The rows are categories, so x is the row number, shown as its label.
		formatX := func(x float64) string {
			i := int(math.Round(x))
			if math.Abs(x-float64(i)) > 1e-6 || i < 0 || i >= len(c.Labels) {
				return ""
			}
			return c.Labels[i]
		}
		curve := charts.CurveLinear
		switch c.Curve {
		case "smooth":
			curve = charts.CurveSmooth
		case "step":
			curve = charts.CurveStep
		}
		if c.Type == "area" {
			return charts.Area(ctx, charts.AreaOpts{Title: title, Series: rx.Const(series), Curve: curve, Stacked: c.Stacked,
				XTitle: kit.Lit(c.XTitle), YTitle: kit.Lit(c.YTitle), YDomain: domain, FormatX: formatX, FormatY: format, DataToggle: true})
		}
		return charts.Line(ctx, charts.LineOpts{Title: title, Series: rx.Const(series), Curve: curve, Gaps: charts.GapBreak, Markers: len(c.Labels) <= 24,
			XTitle: kit.Lit(c.XTitle), YTitle: kit.Lit(c.YTitle), YDomain: domain, FormatX: formatX, FormatY: format, DataToggle: true})
	case "pie", "donut":
		var vals []float64
		if len(runs) > 0 {
			vals = runs[0].Values
		}
		return charts.Pie(ctx, charts.PieOpts{Title: title, Labels: rx.Const(labels), Values: rx.Const(vals), Donut: c.Type == "donut",
			ShowPercent: true, FormatValue: format, Legend: charts.LegendBottom, DataToggle: true})
	case "radar":
		return charts.Radar(ctx, charts.RadarOpts{Title: title, Axes: rx.Const(labels), Series: rx.Const(runs), Max: c.Max,
			AxisLabels: charts.LabelWrap, FormatValue: format, DataToggle: true})
	default:
		return charts.Bar(ctx, charts.BarOpts{Title: title, Labels: rx.Const(labels), Series: rx.Const(runs), Horizontal: c.Horizontal,
			Stacked: c.Stacked, ShowValues: c.Values, ValueTitle: kit.Lit(c.YTitle), CategoryTitle: kit.Lit(c.XTitle), Domain: domain,
			FormatValue: format, DataToggle: true})
	}
}
