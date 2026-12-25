package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Code: code, terminal, branch, commit, package, bug, sparkle, github.
func init() {
	register(def{name: "code", cat: Code, special: "the brackets open out and the slash draws between them", shapes: func() []h.Item {
		return []h.Item{
			p("M8.5 7l-5 5 5 5", part("l")),
			p("M15.5 7l5 5-5 5", part("r")),
			p("M13.5 5l-3 14", part("slash"), accent()),
		}
	}})
	addCSS(
		drawable("code", `[data-p="slash"]`),
		kf("glyph-code-l", "40%", "transform: translateX(-2px)"),
		kf("glyph-code-r", "40%", "transform: translateX(2px)"),
		play("code", `[data-p="l"]`, "glyph-code-l", 600, "var(--fw-ease-out)"),
		play("code", `[data-p="r"]`, "glyph-code-r", 600, "var(--fw-ease-out)"),
		play("code", `[data-p="slash"]`, "glyph-draw-part", 420, "var(--fw-ease-out)", after(180), "both"),
	)

	register(def{name: "terminal", cat: Code, special: "the cursor blinks after the prompt", shapes: func() []h.Item {
		return []h.Item{
			r(3, 4, 18, 16, 2, part("frame")),
			p("M7 9.5l3 2.5-3 2.5", part("prompt")),
			p("M12.5 15H17", part("cursor"), accent()),
		}
	}})
	addCSS(
		kf("glyph-terminal", "0%, 49%", "opacity: 1", "50%, 100%", "opacity: 0"),
		play("terminal", `[data-p="cursor"]`, "glyph-terminal", 1000, "steps(1, end)"),
	)

	register(def{name: "branch", cat: Code, special: "the fork draws out and the new head pops", shapes: func() []h.Item {
		return []h.Item{
			c(6, 5.5, 2, part("root")), c(6, 18.5, 2, part("tip")),
			p("M6 7.5v9", part("trunk")),
			p("M18 9.5v1a4 4 0 0 1-4 4h-4a4 4 0 0 0-4 2", part("fork")),
			c(18, 7.5, 2, part("head"), accent()),
		}
	}})
	addCSS(
		drawable("branch", `[data-p="fork"]`),
		origin("branch", `[data-p="head"]`, 18, 7.5),
		play("branch", `[data-p="fork"]`, "glyph-draw-part", 520, "var(--fw-ease-out)", "both"),
		play("branch", `[data-p="head"]`, "glyph-pop-part", 360, "var(--fw-ease-spring)", after(420), "both"),
	)

	register(def{name: "commit", cat: Code, special: "the line runs through and the commit pops onto it", shapes: func() []h.Item {
		return []h.Item{
			p("M3 12h5.5", part("in")), p("M15.5 12H21", part("out")),
			c(12, 12, 3.5, part("dot"), accent()),
		}
	}})
	addCSS(
		drawable("commit", `:is([data-p="in"], [data-p="out"])`),
		play("commit", `[data-p="in"]`, "glyph-draw-part", 260, "linear", "both"),
		play("commit", `[data-p="dot"]`, "glyph-pop-part", 380, "var(--fw-ease-spring)", after(220), "both"),
		play("commit", `[data-p="out"]`, "glyph-draw-part", 260, "linear", after(440), "both"),
	)

	register(def{name: "package", cat: Code, special: "the box hops and lands with a squash", shapes: func() []h.Item {
		return []h.Item{g("box",
			p("M12 3l8 4.5v9L12 21l-8-4.5v-9z"),
			p("M4 7.5l8 4.5 8-4.5M12 12v9"),
			p("M8 5.25l8 4.5", part("tape"), accent()),
		)}
	}})
	addCSS(
		origin("package", `[data-p="box"]`, 12, 21),
		kf("glyph-package", "30%", "transform: translateY(-3px) scale(0.97, 1.04)", "60%", "transform: translateY(0) scale(1.06, 0.92)", "80%", "transform: scale(0.98, 1.02)"),
		play("package", `[data-p="box"]`, "glyph-package", 760, "var(--fw-ease-out)"),
	)

	register(def{name: "bug", cat: Code, special: "the legs scuttle and the body sways", shapes: func() []h.Item {
		return []h.Item{
			p("M9.5 6.5a2.5 2.5 0 0 1 5 0", part("head")),
			p("M8 10a4 4 0 0 1 8 0v4a4 4 0 0 1-8 0z", part("body")),
			p("M12 10v8", part("seam"), accent()),
			g("legs-l", p("M8 12H4.5"), p("M8.3 9 5.5 7"), p("M8.3 15.5 5.5 18")),
			g("legs-r", p("M16 12h3.5"), p("M15.7 9l2.8-2"), p("M15.7 15.5l2.8 2.5")),
		}
	}})
	addCSS(
		origin("bug", `[data-p="legs-l"]`, 8, 12), origin("bug", `[data-p="legs-r"]`, 16, 12),
		kf("glyph-bug-legs", "0%, 50%, 100%", "transform: none", "25%, 75%", "transform: scaleX(0.75) rotate(8deg)"),
		kf("glyph-bug-body", "25%", "transform: rotate(-4deg)", "75%", "transform: rotate(4deg)"),
		play("bug", `[data-p="legs-l"]`, "glyph-bug-legs", 600, "linear"),
		play("bug", `[data-p="legs-r"]`, "glyph-bug-legs", 600, "linear", after(150)),
		play("bug", `:is([data-p="body"], [data-p="head"], [data-p="seam"])`, "glyph-bug-body", 600, "var(--fw-ease-in-out)"),
	)

	register(def{name: "sparkle", cat: Code, special: "the star flares and the sparks twinkle in turn", shapes: func() []h.Item {
		return []h.Item{
			p("M11 4c.6 4.6 2.4 6.4 7 7-4.6.6-6.4 2.4-7 7-.6-4.6-2.4-6.4-7-7 4.6-.6 6.4-2.4 7-7z", part("star")),
			p("M19 3v4M17 5h4", part("s1"), accent()),
			p("M18.5 17.5v3M17 19h3", part("s2"), accent()),
		}
	}})
	addCSS(
		origin("sparkle", `[data-p="star"]`, 11, 11),
		origin("sparkle", `[data-p="s1"]`, 19, 5), origin("sparkle", `[data-p="s2"]`, 18.5, 19),
		kf("glyph-sparkle", "40%", "transform: scale(1.18) rotate(12deg)"),
		play("sparkle", `[data-p="star"]`, "glyph-sparkle", 800, "var(--fw-ease-in-out)"),
		play("sparkle", `[data-p="s1"]`, "glyph-twinkle", 800, "var(--fw-ease-in-out)", after(200)),
		play("sparkle", `[data-p="s2"]`, "glyph-twinkle", 800, "var(--fw-ease-in-out)", after(400)),
	)

	register(def{name: "github", cat: Code, special: "the tail wags once", shapes: func() []h.Item {
		return []h.Item{
			p("M15 20.5v-3.1c0-1-.35-1.9-.95-2.6 3.1-.35 5.95-1.5 5.95-6.1a4.7 4.7 0 0 0-1.25-3.2 4.3 4.3 0 0 0-.1-3.1s-1-.3-3.35 1.25a11.5 11.5 0 0 0-6.6 0C6.3 2.1 5.3 2.4 5.3 2.4a4.3 4.3 0 0 0-.1 3.1A4.7 4.7 0 0 0 4 8.7c0 4.6 2.85 5.75 5.95 6.1-.6.7-.95 1.6-.95 2.6v3.1", part("cat")),
			p("M9 18c-3.8 1.2-3.9-2-5.5-2.1", part("tail")),
		}
	}})
	addCSS(
		origin("github", `[data-p="tail"]`, 9, 18),
		kf("glyph-github-tail", "25%", "transform: rotate(16deg)", "55%", "transform: rotate(-10deg)", "80%", "transform: rotate(4deg)"),
		play("github", `[data-p="tail"]`, "glyph-github-tail", 680, "var(--fw-ease-in-out)"),
	)
}
