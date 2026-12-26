package glyph

import "github.com/monstercameron/GoWebFrameWerks/h"

// Workspace: briefcase, lock, panel. The owner's Workspace names its sections
// with these.
func init() {
	register(def{name: "briefcase", cat: Files, special: "the handle lifts", shapes: func() []h.Item {
		return []h.Item{
			r(3.5, 8, 17, 11.5, 2, part("case")),
			p("M9 8V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v2", part("handle")),
			p("M3.5 13h17", part("seam"), accent()),
		}
	}})
	addCSS(
		kf("glyph-briefcase", "40%", "transform: translateY(-1.5px)"),
		play("briefcase", `[data-p="handle"]`, "glyph-briefcase", 420, "var(--fw-ease-out)"),
	)

	register(def{name: "lock", cat: Status, special: "the shackle clicks shut", shapes: func() []h.Item {
		return []h.Item{
			r(5, 11, 14, 9.5, 2, part("body")),
			p("M8 11V8a4 4 0 0 1 8 0v3", part("shackle")),
			p("M12 14.75v2", part("key"), accent()),
		}
	}})
	addCSS(
		kf("glyph-lock", "from", "transform: translateY(-2px)"),
		play("lock", `[data-p="shackle"]`, "glyph-lock", 320, "var(--fw-ease-out)", "both"),
	)

	register(def{name: "panel", cat: Navigation, special: "the side panel slides in", shapes: func() []h.Item {
		return []h.Item{
			r(3.5, 5, 17, 14, 2, part("frame")),
			p("M9.5 5v14", part("side"), accent()),
		}
	}})
	addCSS(
		kf("glyph-panel", "from", "transform: translateX(-4px)"),
		play("panel", `[data-p="side"]`, "glyph-panel", 360, "var(--fw-ease-out)", "both"),
	)
}
