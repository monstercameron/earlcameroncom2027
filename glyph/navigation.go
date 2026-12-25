package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Navigation: menu, close, chevron, arrow-right, arrow-left, expand,
// external, home, search.
func init() {
	register(def{name: "menu", cat: Navigation, stateful: true, special: "the bars fold into a cross and back; Active keeps the cross", shapes: func() []h.Item {
		return []h.Item{p("M4 6h16", part("top")), p("M4 12h16", part("mid")), p("M4 18h16", part("bot"))}
	}})
	ease := "transform var(--fw-duration-moderate) var(--fw-ease-out), opacity var(--fw-duration-moderate) var(--fw-ease-out)"
	addCSS(origin("menu", `[data-p="top"]`, 12, 6), origin("menu", `[data-p="bot"]`, 12, 18))
	addCSS(whenActive("menu", `[data-p="top"]`, "transform: translateY(6px) rotate(45deg)", ease)...)
	addCSS(whenActive("menu", `[data-p="mid"]`, "transform: scaleX(0); opacity: 0", ease)...)
	addCSS(whenActive("menu", `[data-p="bot"]`, "transform: translateY(-6px) rotate(-45deg)", ease)...)
	addCSS(
		kf("glyph-menu-top", "45%, 55%", "transform: translateY(6px) rotate(45deg)"),
		kf("glyph-menu-mid", "45%, 55%", "transform: scaleX(0); opacity: 0"),
		kf("glyph-menu-bot", "45%, 55%", "transform: translateY(-6px) rotate(-45deg)"),
		play("menu", `[data-p="top"]`, "glyph-menu-top", 900, "var(--fw-ease-in-out)"),
		play("menu", `[data-p="mid"]`, "glyph-menu-mid", 900, "var(--fw-ease-in-out)"),
		play("menu", `[data-p="bot"]`, "glyph-menu-bot", 900, "var(--fw-ease-in-out)"),
	)

	register(def{name: "close", cat: Navigation, special: "the cross turns a quarter and settles", shapes: func() []h.Item {
		return []h.Item{g("x", p("M6 6l12 12"), p("M18 6 6 18"))}
	}})
	addCSS(
		kf("glyph-close", "from", "transform: rotate(-90deg) scale(0.6)", "70%", "transform: rotate(8deg) scale(1.05)"),
		play("close", `[data-p="x"]`, "glyph-close", 520, "var(--fw-ease-out)"),
	)

	register(def{name: "chevron", cat: Navigation, stateful: true, special: "nudges downward twice; Active turns it over", shapes: func() []h.Item {
		return []h.Item{p("M6 9l6 6 6-6", part("v"))}
	}})
	addCSS(whenActive("chevron", `[data-p="v"]`, "transform: rotate(180deg)", "transform var(--fw-duration-moderate) var(--fw-ease-out)")...)
	addCSS(
		kf("glyph-chevron", "20%, 60%", "translate: 0 2px", "40%, 80%", "translate: 0 0"),
		play("chevron", `[data-p="v"]`, "glyph-chevron", 800, "var(--fw-ease-in-out)"),
	)

	register(def{name: "arrow-right", cat: Navigation, mirror: true, special: "darts forward and springs back", shapes: func() []h.Item {
		return []h.Item{g("arrow", p("M5 12h14", part("shaft")), p("M13 6l6 6-6 6", part("head")))}
	}})
	addCSS(
		kf("glyph-arrow-right", "40%", "transform: translateX(4px)", "70%", "transform: translateX(-1px)"),
		play("arrow-right", `[data-p="arrow"]`, "glyph-arrow-right", 600, "var(--fw-ease-out)"),
	)

	register(def{name: "arrow-left", cat: Navigation, mirror: true, special: "darts back and springs forward", shapes: func() []h.Item {
		return []h.Item{g("arrow", p("M19 12H5", part("shaft")), p("M11 6l-6 6 6 6", part("head")))}
	}})
	addCSS(
		kf("glyph-arrow-left", "40%", "transform: translateX(-4px)", "70%", "transform: translateX(1px)"),
		play("arrow-left", `[data-p="arrow"]`, "glyph-arrow-left", 600, "var(--fw-ease-out)"),
	)

	register(def{name: "expand", cat: Navigation, special: "the corners spread to the edges and settle", shapes: func() []h.Item {
		return []h.Item{p("M4 9V4h5", part("nw")), p("M15 4h5v5", part("ne")), p("M20 15v5h-5", part("se")), p("M9 20H4v-5", part("sw"))}
	}})
	addCSS(
		kf("glyph-expand-nw", "45%", "transform: translate(-1.5px, -1.5px)"),
		kf("glyph-expand-ne", "45%", "transform: translate(1.5px, -1.5px)"),
		kf("glyph-expand-se", "45%", "transform: translate(1.5px, 1.5px)"),
		kf("glyph-expand-sw", "45%", "transform: translate(-1.5px, 1.5px)"),
		play("expand", `[data-p="nw"]`, "glyph-expand-nw", 560, "var(--fw-ease-out)"),
		play("expand", `[data-p="ne"]`, "glyph-expand-ne", 560, "var(--fw-ease-out)"),
		play("expand", `[data-p="se"]`, "glyph-expand-se", 560, "var(--fw-ease-out)"),
		play("expand", `[data-p="sw"]`, "glyph-expand-sw", 560, "var(--fw-ease-out)"),
	)

	register(def{name: "external", cat: Navigation, mirror: true, special: "the arrow lifts out of the box and drops back in", shapes: func() []h.Item {
		return []h.Item{
			p("M18 13.5V18a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4.5", part("box")),
			g("arrow", p("M14 4h6v6"), p("M20 4 10.5 13.5")),
		}
	}})
	addCSS(
		kf("glyph-external", "45%", "transform: translate(2.5px, -2.5px)", "75%", "transform: translate(-0.5px, 0.5px)"),
		play("external", `[data-p="arrow"]`, "glyph-external", 640, "var(--fw-ease-out)"),
	)

	register(def{name: "home", cat: Navigation, special: "the roof settles onto the walls and the door draws in", shapes: func() []h.Item {
		return []h.Item{
			p("M3 11 12 4l9 7", part("roof")),
			p("M5.5 9.5V20h13V9.5", part("walls")),
			p("M10 20v-5h4v5", part("door"), accent()),
		}
	}})
	addCSS(
		drawable("home", `[data-p="door"]`),
		kf("glyph-home-roof", "from", "transform: translateY(-4px); opacity: 0", "60%", "transform: translateY(0.75px); opacity: 1"),
		play("home", `[data-p="roof"]`, "glyph-home-roof", 600, "var(--fw-ease-out)", "both"),
		play("home", `[data-p="door"]`, "glyph-draw-part", 500, "var(--fw-ease-out)", after(300), "both"),
	)

	register(def{name: "search", cat: Navigation, special: "the lens circles as if scanning", shapes: func() []h.Item {
		return []h.Item{g("lens", c(11, 11, 6.5), p("M20 20l-4.4-4.4"))}
	}})
	addCSS(
		kf("glyph-search", "25%", "transform: translate(-1.5px, -1px)", "50%", "transform: translate(1px, -1.5px)", "75%", "transform: translate(1.5px, 1px)"),
		play("search", `[data-p="lens"]`, "glyph-search", 1100, "var(--fw-ease-in-out)"),
	)

	register(def{name: "logout", cat: Navigation, mirror: true, special: "the arrow slides out through the doorway and settles", shapes: func() []h.Item {
		return []h.Item{
			p("M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4", part("door")),
			g("arrow", p("M16 17l5-5-5-5"), p("M21 12H9")),
		}
	}})
	addCSS(
		kf("glyph-logout", "45%", "transform: translateX(3px)", "75%", "transform: translateX(-0.5px)"),
		play("logout", `[data-p="arrow"]`, "glyph-logout", 600, "var(--fw-ease-out)"),
	)
}
