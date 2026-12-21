package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Media: play, volume, note, image.
func init() {
	register(def{name: "play", cat: Media, mirror: false, stateful: true, special: "nudges forward; Active turns it into pause", shapes: func() []h.Item {
		return []h.Item{
			p("M8 5.5v13l10.5-6.5z", part("tri")),
			g("bars", p("M8.5 5.5v13"), p("M15.5 5.5v13")),
		}
	}})
	fade := "transform var(--fw-duration-moderate) var(--fw-ease-out), opacity var(--fw-duration-moderate) var(--fw-ease-out)"
	addCSS(rest("play", `[data-p="bars"]`, "opacity: 0; transform: scaleY(0.4)"))
	addCSS(whenActive("play", `[data-p="tri"]`, "opacity: 0; transform: scale(0.5) rotate(90deg)", fade)...)
	addCSS(whenActive("play", `[data-p="bars"]`, "opacity: 1; transform: none", fade)...)
	addCSS(
		kf("glyph-play", "35%", "transform: translateX(2.5px)", "65%", "transform: translateX(-0.5px)"),
		play("play", `[data-p="tri"]`, "glyph-play", 560, "var(--fw-ease-out)"),
	)

	register(def{name: "volume", cat: Media, special: "the sound waves pulse out in turn", shapes: func() []h.Item {
		return []h.Item{
			p("M4 9.5h3.5L12 5.5v13l-4.5-4H4z", part("spk")),
			p("M15.5 9a4 4 0 0 1 0 6", part("w1")),
			p("M18.5 6.5a7.5 7.5 0 0 1 0 11", part("w2"), accent()),
		}
	}})
	addCSS(
		kf("glyph-volume", "0%", "opacity: 0.15; transform: translateX(-1.5px)", "50%", "opacity: 1; transform: none", "100%", "opacity: 0.15"),
		play("volume", `[data-p="w1"]`, "glyph-volume", 900, "var(--fw-ease-out)"),
		play("volume", `[data-p="w2"]`, "glyph-volume", 900, "var(--fw-ease-out)", after(180)),
	)

	register(def{name: "note", cat: Media, special: "the note bobs and tilts as if sung", shapes: func() []h.Item {
		return []h.Item{g("note", p("M9 18V5.5l10-2v12"), c(6.5, 18, 2.5), c(16.5, 15.5, 2.5, part("head2"), accent()))}
	}})
	addCSS(
		origin("note", `[data-p="note"]`, 12, 20),
		kf("glyph-note", "25%", "transform: translateY(-2px) rotate(-8deg)", "50%", "transform: none", "75%", "transform: translateY(-1px) rotate(6deg)"),
		play("note", `[data-p="note"]`, "glyph-note", 1100, "var(--fw-ease-in-out)"),
	)

	register(def{name: "image", cat: Media, special: "the sun rises over the hills", shapes: func() []h.Item {
		return []h.Item{
			r(3, 4, 18, 16, 2, part("frame")),
			c(8.5, 9.5, 1.75, part("sun"), accent()),
			p("M3.5 18l5.5-5.5 4 4 3-3 4.5 4.5", part("hill")),
		}
	}})
	addCSS(
		kf("glyph-image", "from", "transform: translateY(5px); opacity: 0"),
		play("image", `[data-p="sun"]`, "glyph-image", 800, "var(--fw-ease-out)", "both"),
	)
}
