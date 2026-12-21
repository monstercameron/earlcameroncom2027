package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Status: check, check-circle, info, warning, error, spinner, live.
func init() {
	register(def{name: "check", cat: Status, special: "the tick draws itself", shapes: func() []h.Item {
		return []h.Item{p("M5 12.5l4.5 4.5L19 7.5", part("tick"))}
	}})
	addCSS(
		drawable("check", `[data-p="tick"]`),
		play("check", `[data-p="tick"]`, "glyph-draw-part", 520, "var(--fw-ease-out)", "both"),
	)

	register(def{name: "check-circle", cat: Status, special: "the ring closes, then the tick draws", shapes: func() []h.Item {
		return []h.Item{c(12, 12, 9, part("ring")), p("M8 12.5l2.75 2.75L16 9.75", part("tick"), accent())}
	}})
	addCSS(
		drawable("check-circle", `:is([data-p="ring"], [data-p="tick"])`),
		origin("check-circle", `[data-p="ring"]`, 12, 12),
		rest("check-circle", `[data-p="ring"]`, "rotate: -90deg"),
		play("check-circle", `[data-p="ring"]`, "glyph-draw-part", 560, "var(--fw-ease-in-out)", "both"),
		play("check-circle", `[data-p="tick"]`, "glyph-draw-part", 360, "var(--fw-ease-out)", after(480), "both"),
	)

	register(def{name: "info", cat: Status, special: "the dot drops onto the stem and bounces", shapes: func() []h.Item {
		return []h.Item{c(12, 12, 9, part("ring")), p("M12 11v5.5", part("stem")), c(12, 7.75, 1.1, part("dot"), filled(), accent())}
	}})
	addCSS(
		kf("glyph-info", "from", "transform: translateY(-5px); opacity: 0", "50%", "transform: translateY(0.75px); opacity: 1", "70%", "transform: translateY(-1px)"),
		play("info", `[data-p="dot"]`, "glyph-info", 640, "var(--fw-ease-out)", "both"),
	)

	register(def{name: "warning", cat: Status, special: "the sign shivers and the mark blinks", shapes: func() []h.Item {
		return []h.Item{
			p("M10.27 4.5a2 2 0 0 1 3.46 0l7.5 13a2 2 0 0 1-1.73 3H4.5a2 2 0 0 1-1.73-3z", part("sign")),
			p("M12 9.5V14", part("bang")),
			c(12, 17, 1.1, part("dot"), filled(), accent()),
		}
	}})
	addCSS(
		origin("warning", `[data-p="sign"]`, 12, 20),
		kf("glyph-warning", "15%, 45%", "transform: rotate(-4deg)", "30%, 60%", "transform: rotate(4deg)", "75%", "transform: none"),
		kf("glyph-blink", "0%, 100%", "opacity: 1", "50%", "opacity: 0.15"),
		play("warning", `[data-p="sign"]`, "glyph-warning", 620, "var(--fw-ease-in-out)"),
		play("warning", `:is([data-p="bang"], [data-p="dot"])`, "glyph-blink", 620, "steps(2, jump-none)", after(200)),
	)

	register(def{name: "error", cat: Status, special: "the frame jolts and the cross pops", shapes: func() []h.Item {
		return []h.Item{
			p("M8.3 3h7.4L21 8.3v7.4L15.7 21H8.3L3 15.7V8.3z", part("frame")),
			g("x", p("M9.5 9.5l5 5"), p("M14.5 9.5l-5 5")),
		}
	}})
	addCSS(
		rest("error", `[data-p="x"] path`, "stroke: var(--glyph-accent, currentColor)"),
		kf("glyph-error-frame", "20%", "transform: translateX(-1.5px)", "40%", "transform: translateX(1.5px)", "60%", "transform: translateX(-0.75px)"),
		kf("glyph-error-x", "from", "transform: scale(0.3)", "65%", "transform: scale(1.15)"),
		play("error", `[data-p="frame"]`, "glyph-error-frame", 480, "var(--fw-ease-in-out)"),
		play("error", `[data-p="x"]`, "glyph-error-x", 420, "var(--fw-ease-spring)", after(120), "both"),
	)

	register(def{name: "spinner", cat: Status, special: "the arc chases round the track, stretching and shrinking", shapes: func() []h.Item {
		return []h.Item{c(12, 12, 8.5, part("track")), c(12, 12, 8.5, part("arc"), accent())}
	}})
	addCSS(
		rest("spinner", `[data-p="track"]`, "opacity: 0.22"),
		rest("spinner", `[data-p="arc"]`, "stroke-dasharray: 0.28 1"),
		kf("glyph-spinner-turn", "to", "transform: rotate(1turn)"),
		kf("glyph-spinner-len", "0%, 100%", "stroke-dasharray: 0.12 1", "50%", "stroke-dasharray: 0.5 1"),
		playMany("spinner", `[data-p="arc"]`, span("glyph-spinner-turn", 900, "linear"), span("glyph-spinner-len", 1800, "var(--fw-ease-in-out)")),
	)

	register(def{name: "live", cat: Status, special: "the waves ripple out from the dot in turn", shapes: func() []h.Item {
		return []h.Item{
			c(12, 12, 2.25, part("dot"), filled(), accent()),
			g("w1", p("M8.5 8.5a5 5 0 0 0 0 7"), p("M15.5 8.5a5 5 0 0 1 0 7")),
			g("w2", p("M5.6 5.6a9 9 0 0 0 0 12.8"), p("M18.4 5.6a9 9 0 0 1 0 12.8")),
		}
	}})
	addCSS(
		kf("glyph-live-wave", "0%", "opacity: 0.15", "40%", "opacity: 1", "100%", "opacity: 0.15"),
		kf("glyph-live-dot", "50%", "transform: scale(1.3)"),
		play("live", `[data-p="dot"]`, "glyph-live-dot", 1200, "var(--fw-ease-in-out)"),
		play("live", `[data-p="w1"]`, "glyph-live-wave", 1200, "var(--fw-ease-out)", after(150)),
		play("live", `[data-p="w2"]`, "glyph-live-wave", 1200, "var(--fw-ease-out)", after(350)),
	)
}
