package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Files: file, folder, chart, calendar, clock.
func init() {
	register(def{name: "file", cat: Files, special: "the corner folds down and the lines write themselves", shapes: func() []h.Item {
		return []h.Item{
			p("M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z", part("sheet")),
			p("M14 3v5h5", part("fold")),
			p("M9 13h6", part("l1"), accent()), p("M9 17h4", part("l2"), accent()),
		}
	}})
	addCSS(
		drawable("file", `:is([data-p="l1"], [data-p="l2"])`),
		origin("file", `[data-p="fold"]`, 16.5, 5.5),
		kf("glyph-file-fold", "from", "transform: scale(0); opacity: 0"),
		play("file", `[data-p="fold"]`, "glyph-file-fold", 360, "var(--fw-ease-out)", "both"),
		play("file", `[data-p="l1"]`, "glyph-draw-part", 300, "linear", after(260), "both"),
		play("file", `[data-p="l2"]`, "glyph-draw-part", 220, "linear", after(540), "both"),
	)

	register(def{name: "folder", cat: Files, special: "the front of the folder opens and closes", shapes: func() []h.Item {
		return []h.Item{
			p("M3.5 18.5v-12A1.5 1.5 0 0 1 5 5h4l2 2.5h7.5A1.5 1.5 0 0 1 20 9v2", part("back")),
			p("M3.5 18.5l2.4-6.5A1.5 1.5 0 0 1 7.3 11h13a1 1 0 0 1 .95 1.3l-2 6.3a1.5 1.5 0 0 1-1.4 1H5a1.5 1.5 0 0 1-1.5-1.1z", part("front")),
		}
	}})
	addCSS(
		origin("folder", `[data-p="front"]`, 4, 19.5),
		kf("glyph-folder", "40%, 60%", "transform: skewX(-12deg) scaleY(0.8)"),
		play("folder", `[data-p="front"]`, "glyph-folder", 800, "var(--fw-ease-in-out)"),
	)

	register(def{name: "chart", cat: Files, special: "the bars grow from the baseline in turn", shapes: func() []h.Item {
		return []h.Item{
			p("M4 4v16h16", part("axis")),
			p("M8.5 16v-4", part("b1")), p("M12.5 16V8", part("b2"), accent()), p("M16.5 16v-6", part("b3")),
		}
	}})
	addCSS(
		origin("chart", `[data-p="b1"]`, 8.5, 16), origin("chart", `[data-p="b2"]`, 12.5, 16), origin("chart", `[data-p="b3"]`, 16.5, 16),
		kf("glyph-chart", "from", "transform: scaleY(0)"),
		play("chart", `[data-p="b1"]`, "glyph-chart", 480, "var(--fw-ease-out)", "both"),
		play("chart", `[data-p="b2"]`, "glyph-chart", 480, "var(--fw-ease-out)", after(120), "both"),
		play("chart", `[data-p="b3"]`, "glyph-chart", 480, "var(--fw-ease-out)", after(240), "both"),
	)

	register(def{name: "calendar", cat: Files, special: "the rings hop and today's date pops", shapes: func() []h.Item {
		return []h.Item{
			r(3.5, 5, 17, 15, 2, part("page")),
			p("M8 3v4M16 3v4", part("rings")),
			p("M3.5 10h17", part("rule")),
			r(13, 13, 3.5, 3.5, 0.8, part("day"), filled(), accent()),
		}
	}})
	addCSS(
		origin("calendar", `[data-p="day"]`, 14.75, 14.75),
		kf("glyph-calendar-rings", "40%", "transform: translateY(-1.5px)"),
		play("calendar", `[data-p="rings"]`, "glyph-calendar-rings", 420, "var(--fw-ease-out)"),
		play("calendar", `[data-p="day"]`, "glyph-pop-part", 400, "var(--fw-ease-spring)", after(220), "both"),
	)

	register(def{name: "clock", cat: Files, special: "the minute hand sweeps an hour while the hour hand steps on", shapes: func() []h.Item {
		return []h.Item{
			c(12, 12, 9, part("face")),
			p("M12 12l3.5 2", part("hour")),
			p("M12 12V6.5", part("minute"), accent()),
		}
	}})
	addCSS(
		kf("glyph-clock-min", "to", "transform: rotate(1turn)"),
		kf("glyph-clock-hour", "from", "transform: rotate(-30deg)"),
		play("clock", `[data-p="minute"]`, "glyph-clock-min", 1200, "var(--fw-ease-in-out)"),
		play("clock", `[data-p="hour"]`, "glyph-clock-hour", 1200, "var(--fw-ease-in-out)"),
	)

	register(def{name: "tag", cat: Files, special: "the tag swings slightly from its hole", shapes: func() []h.Item {
		return []h.Item{g("tag",
			p("M3.5 11.5V5a1.5 1.5 0 0 1 1.5-1.5h6.5L20.5 12.5l-8 8z"),
			c(8, 8, 1.1, part("hole"), filled(), accent()),
		)}
	}})
	addCSS(
		origin("tag", `[data-p="tag"]`, 8, 8),
		kf("glyph-tag", "30%", "transform: rotate(-10deg)", "65%", "transform: rotate(5deg)"),
		play("tag", `[data-p="tag"]`, "glyph-tag", 680, "var(--fw-ease-in-out)"),
	)
}
