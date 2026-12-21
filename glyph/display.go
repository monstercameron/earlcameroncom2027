package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Display: sun, moon, contrast, eye.
func init() {
	register(def{name: "sun", cat: Display, special: "the rays turn an eighth while the core glows", shapes: func() []h.Item {
		return []h.Item{
			c(12, 12, 4, part("core")),
			g("rays",
				p("M12 2.5v2"), p("M12 19.5v2"), p("M2.5 12h2"), p("M19.5 12h2"),
				p("M5.3 5.3l1.4 1.4"), p("M17.3 17.3l1.4 1.4"), p("M5.3 18.7l1.4-1.4"), p("M17.3 6.7l1.4-1.4"),
			),
		}
	}})
	addCSS(
		kf("glyph-sun-rays", "from", "transform: rotate(-45deg) scale(0.7); opacity: 0.3"),
		kf("glyph-sun-core", "50%", "transform: scale(1.15)"),
		play("sun", `[data-p="rays"]`, "glyph-sun-rays", 900, "var(--fw-ease-out)"),
		play("sun", `[data-p="core"]`, "glyph-sun-core", 900, "var(--fw-ease-in-out)"),
	)

	register(def{name: "moon", cat: Display, special: "the moon rocks and a star twinkles beside it", shapes: func() []h.Item {
		return []h.Item{
			p("M20 14.5A8 8 0 1 1 9.5 4a7 7 0 0 0 10.5 10.5z", part("moon")),
			p("M18 3v3M16.5 4.5h3", part("star"), accent()),
		}
	}})
	addCSS(
		origin("moon", `[data-p="star"]`, 18, 4.5),
		kf("glyph-moon", "30%", "transform: rotate(-12deg)", "65%", "transform: rotate(6deg)"),
		play("moon", `[data-p="moon"]`, "glyph-moon", 1000, "var(--fw-ease-in-out)"),
		play("moon", `[data-p="star"]`, "glyph-twinkle", 800, "var(--fw-ease-in-out)", after(250)),
	)

	register(def{name: "contrast", cat: Display, special: "the filled half turns over", shapes: func() []h.Item {
		return []h.Item{c(12, 12, 9, part("ring")), p("M12 3a9 9 0 0 1 0 18z", part("half"), filled())}
	}})
	addCSS(
		kf("glyph-contrast", "to", "transform: rotate(180deg)"),
		play("contrast", `[data-p="half"]`, "glyph-contrast", 700, "var(--fw-ease-in-out)"),
	)

	register(def{name: "eye", cat: Display, stateful: true, special: "blinks; Active strikes it through", shapes: func() []h.Item {
		return []h.Item{
			g("eye",
				p("M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z"),
				c(12, 12, 3),
			),
			p("M4 4l16 16", part("slash"), accent()),
		}
	}})
	addCSS(
		rest("eye", `[data-p="slash"]`, "stroke-dasharray: 1; stroke-dashoffset: 1"),
		kf("glyph-eye-blink", "0%, 70%, 100%", "transform: none", "80%", "transform: scaleY(0.1)"),
		play("eye", `[data-p="eye"]`, "glyph-eye-blink", 1100, "var(--fw-ease-in-out)"),
	)
	addCSS(whenActive("eye", `[data-p="slash"]`, "stroke-dashoffset: 0", "stroke-dashoffset var(--fw-duration-moderate) var(--fw-ease-out)")...)
	addCSS(whenActive("eye", `[data-p="eye"]`, "opacity: 0.6", "opacity var(--fw-duration-moderate) var(--fw-ease-out)")...)
}
