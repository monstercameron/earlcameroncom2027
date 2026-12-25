package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Actions: plus, copy, download, upload, share, edit, trash, refresh.
func init() {
	register(def{name: "plus", cat: Actions, special: "turns a quarter as it grows in", shapes: func() []h.Item {
		return []h.Item{g("plus", p("M12 5v14"), p("M5 12h14"))}
	}})
	addCSS(
		kf("glyph-plus", "from", "transform: rotate(-90deg) scale(0.5)", "65%", "transform: rotate(6deg) scale(1.08)"),
		play("plus", `[data-p="plus"]`, "glyph-plus", 520, "var(--fw-ease-out)"),
	)

	register(def{name: "copy", cat: Actions, special: "the top sheet slides off the one beneath and settles", shapes: func() []h.Item {
		return []h.Item{
			p("M15 9V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h3", part("back")),
			r(9, 9, 11, 11, 2, part("front")),
		}
	}})
	addCSS(
		kf("glyph-copy", "from", "transform: translate(-5px, -5px)", "70%", "transform: translate(0.5px, 0.5px)"),
		play("copy", `[data-p="front"]`, "glyph-copy", 560, "var(--fw-ease-out)"),
	)

	register(def{name: "download", cat: Actions, special: "the arrow drops into the tray", shapes: func() []h.Item {
		return []h.Item{
			p("M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3", part("tray")),
			g("arrow", p("M12 4v11"), p("M7 10l5 5 5-5")),
		}
	}})
	addCSS(
		kf("glyph-download", "from", "transform: translateY(-7px); opacity: 0", "60%", "transform: translateY(1.5px); opacity: 1"),
		play("download", `[data-p="arrow"]`, "glyph-download", 620, "var(--fw-ease-out)"),
	)

	register(def{name: "upload", cat: Actions, special: "the arrow lifts out of the tray and returns", shapes: func() []h.Item {
		return []h.Item{
			p("M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3", part("tray")),
			g("arrow", p("M12 15V4"), p("M7 9l5-5 5 5")),
		}
	}})
	addCSS(
		kf("glyph-upload", "45%", "transform: translateY(-6px); opacity: 0", "46%", "transform: translateY(5px); opacity: 0", "to", "transform: none; opacity: 1"),
		play("upload", `[data-p="arrow"]`, "glyph-upload", 760, "var(--fw-ease-in-out)"),
	)

	register(def{name: "share", cat: Actions, special: "the links draw out from the source to each node", shapes: func() []h.Item {
		return []h.Item{
			c(6, 12, 2.5, part("src"), accent()),
			c(18, 5, 2.5, part("n1")), c(18, 19, 2.5, part("n2")),
			p("M8.2 10.7l7.6-4.4", part("link")), p("M8.2 13.3l7.6 4.4", part("link")),
		}
	}})
	addCSS(
		drawable("share", `[data-p="link"]`),
		kf("glyph-share-node", "from", "transform: scale(0)"),
		origin("share", `[data-p="n1"]`, 18, 5), origin("share", `[data-p="n2"]`, 18, 19),
		play("share", `[data-p="link"]`, "glyph-draw-part", 420, "var(--fw-ease-out)", "both"),
		play("share", `:is([data-p="n1"], [data-p="n2"])`, "glyph-share-node", 320, "var(--fw-ease-spring)", after(340), "both"),
	)

	register(def{name: "edit", cat: Actions, special: "the pencil scribbles and the line draws under it", shapes: func() []h.Item {
		return []h.Item{
			g("pencil", p("M15.5 4.5a2.12 2.12 0 0 1 3 3L8 18l-4 1 1-4z"), p("M13.5 6.5l3 3")),
			p("M13 20h7", part("line"), accent()),
		}
	}})
	addCSS(
		drawable("edit", `[data-p="line"]`),
		origin("edit", `[data-p="pencil"]`, 5, 19),
		kf("glyph-edit", "25%", "transform: rotate(-8deg)", "50%", "transform: rotate(4deg)", "75%", "transform: rotate(-4deg)"),
		play("edit", `[data-p="pencil"]`, "glyph-edit", 700, "var(--fw-ease-in-out)"),
		play("edit", `[data-p="line"]`, "glyph-draw-part", 500, "var(--fw-ease-out)", after(200), "both"),
	)

	register(def{name: "trash", cat: Actions, special: "the lid lifts on its hinge and settles", shapes: func() []h.Item {
		return []h.Item{
			g("lid", p("M4 7h16"), p("M9 7V4.5h6V7")),
			p("M6 7l1 13h10l1-13", part("can")),
			p("M10 11v5.5M14 11v5.5", part("slots")),
		}
	}})
	addCSS(
		origin("trash", `[data-p="lid"]`, 20, 7),
		kf("glyph-trash", "35%, 55%", "transform: translateY(-1.5px) rotate(16deg)", "80%", "transform: rotate(-2deg)"),
		play("trash", `[data-p="lid"]`, "glyph-trash", 760, "var(--fw-ease-in-out)"),
	)

	register(def{name: "refresh", cat: Actions, special: "a full turn that overshoots and settles", shapes: func() []h.Item {
		return []h.Item{g("ring",
			p("M19.5 9A8 8 0 0 0 5 7.5"), p("M5 3.5v4h4"),
			p("M4.5 15A8 8 0 0 0 19 16.5"), p("M19 20.5v-4h-4"),
		)}
	}})
	addCSS(
		kf("glyph-refresh", "to", "transform: rotate(1turn)"),
		play("refresh", `[data-p="ring"]`, "glyph-refresh", 800, "var(--fw-ease-spring)"),
	)

	register(def{name: "sliders", cat: Actions, special: "the knobs glide across their tracks", shapes: func() []h.Item {
		return []h.Item{
			p("M4 7h16M4 12h16M4 17h16", part("tracks")),
			c(9, 7, 1.75, part("k1"), filled(), accent()),
			c(15, 12, 1.75, part("k2"), filled()),
			c(10, 17, 1.75, part("k3"), filled(), accent()),
		}
	}})
	addCSS(
		kf("glyph-sliders-a", "45%", "transform: translateX(4px)"),
		kf("glyph-sliders-b", "45%", "transform: translateX(-4px)"),
		play("sliders", `[data-p="k1"]`, "glyph-sliders-a", 620, "var(--fw-ease-in-out)"),
		play("sliders", `[data-p="k2"]`, "glyph-sliders-b", 620, "var(--fw-ease-in-out)"),
		play("sliders", `[data-p="k3"]`, "glyph-sliders-a", 620, "var(--fw-ease-in-out)"),
	)
}
