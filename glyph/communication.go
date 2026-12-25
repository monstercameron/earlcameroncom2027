package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Communication: mail, chat, send, link, bell, linkedin.
func init() {
	register(def{name: "mail", cat: Communication, special: "the flap opens and closes", shapes: func() []h.Item {
		return []h.Item{r(3, 5, 18, 14, 2, part("env")), p("M3.5 7l8.5 6 8.5-6", part("flap"))}
	}})
	addCSS(
		origin("mail", `[data-p="flap"]`, 12, 7),
		kf("glyph-mail", "35%, 60%", "transform: scaleY(-0.7)"),
		play("mail", `[data-p="flap"]`, "glyph-mail", 900, "var(--fw-ease-in-out)"),
	)

	register(def{name: "chat", cat: Communication, special: "the typing dots bounce in turn", shapes: func() []h.Item {
		return []h.Item{
			p("M4 5.5A1.5 1.5 0 0 1 5.5 4h13A1.5 1.5 0 0 1 20 5.5v10a1.5 1.5 0 0 1-1.5 1.5H9l-5 4z", part("bubble")),
			c(8.5, 10.5, 1, part("d1"), filled(), accent()),
			c(12, 10.5, 1, part("d2"), filled(), accent()),
			c(15.5, 10.5, 1, part("d3"), filled(), accent()),
		}
	}})
	addCSS(
		kf("glyph-chat-dot", "0%, 60%, 100%", "transform: none", "30%", "transform: translateY(-2px)"),
		play("chat", `[data-p="d1"]`, "glyph-chat-dot", 900, "var(--fw-ease-in-out)"),
		play("chat", `[data-p="d2"]`, "glyph-chat-dot", 900, "var(--fw-ease-in-out)", after(150)),
		play("chat", `[data-p="d3"]`, "glyph-chat-dot", 900, "var(--fw-ease-in-out)", after(300)),
	)

	register(def{name: "send", cat: Communication, mirror: true, special: "the plane flies off and a new one glides in", shapes: func() []h.Item {
		return []h.Item{g("plane", p("M21 3l-6.5 18-4-7.5-7.5-4z"), p("M21 3 10.5 13.5"))}
	}})
	addCSS(
		kf("glyph-send", "40%", "transform: translate(7px, -7px); opacity: 0", "41%", "transform: translate(-7px, 7px); opacity: 0", "to", "transform: none; opacity: 1"),
		play("send", `[data-p="plane"]`, "glyph-send", 820, "var(--fw-ease-in-out)"),
	)

	register(def{name: "link", cat: Communication, special: "the links pull apart and snap back together", shapes: func() []h.Item {
		return []h.Item{
			p("M10 13.5a4 4 0 0 0 6 .4l3-3a4 4 0 0 0-5.7-5.7l-1.6 1.6", part("a")),
			p("M14 10.5a4 4 0 0 0-6-.4l-3 3a4 4 0 0 0 5.7 5.7l1.6-1.6", part("b")),
		}
	}})
	addCSS(
		kf("glyph-link-a", "40%", "transform: translate(1.75px, -1.75px)"),
		kf("glyph-link-b", "40%", "transform: translate(-1.75px, 1.75px)"),
		play("link", `[data-p="a"]`, "glyph-link-a", 640, "var(--fw-ease-spring)"),
		play("link", `[data-p="b"]`, "glyph-link-b", 640, "var(--fw-ease-spring)"),
	)

	register(def{name: "bell", cat: Communication, special: "the bell swings, the clapper lags and the dot pops", shapes: func() []h.Item {
		return []h.Item{
			p("M6 16v-5a6 6 0 0 1 12 0v5l1.5 2h-15z", part("bell")),
			p("M10 20.5a2 2 0 0 0 4 0", part("clapper")),
			c(18, 5, 2.25, part("dot"), filled(), accent()),
		}
	}})
	addCSS(
		origin("bell", `:is([data-p="bell"], [data-p="clapper"])`, 12, 4),
		origin("bell", `[data-p="dot"]`, 18, 5),
		kf("glyph-bell", "15%", "transform: rotate(14deg)", "35%", "transform: rotate(-11deg)", "55%", "transform: rotate(7deg)", "75%", "transform: rotate(-3deg)"),
		kf("glyph-bell-dot", "from", "transform: scale(0)", "70%", "transform: scale(1.3)"),
		play("bell", `[data-p="bell"]`, "glyph-bell", 900, "var(--fw-ease-out)"),
		play("bell", `[data-p="clapper"]`, "glyph-bell", 900, "var(--fw-ease-out)", after(70)),
		play("bell", `[data-p="dot"]`, "glyph-bell-dot", 420, "var(--fw-ease-spring)", after(500), "both"),
	)

	register(def{name: "linkedin", cat: Communication, special: "the dot hops inside the mark", shapes: func() []h.Item {
		return []h.Item{
			r(3.5, 3.5, 17, 17, 3, part("frame")),
			c(7.5, 7.6, 0.9, part("dot"), filled()),
			p("M7.5 10.7v5.8", part("i")),
			g("n", p("M11 16.5v-6"), p("M11 13a2.75 2.75 0 0 1 5.5 0v3.5")),
		}
	}})
	addCSS(
		origin("linkedin", `[data-p="dot"]`, 7.5, 7.6),
		kf("glyph-linkedin-dot", "35%", "transform: translateY(-1.5px) scale(1.15)", "70%", "transform: translateY(0.4px) scale(0.95)"),
		play("linkedin", `[data-p="dot"]`, "glyph-linkedin-dot", 560, "var(--fw-ease-out)"),
	)
}
