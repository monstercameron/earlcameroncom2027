package ui

import "github.com/monstercameron/GoWebFrameWerks/h"

// Every project picture exists at 1200px and as a 720px "-phone" cut of the
// same 16:10 frame; sized lets the browser take the smaller one where the
// picture is drawn small.
func sized(repo, sizes string) []h.Item {
	return []h.Item{
		h.Src("/img/" + repo + ".webp"),
		h.Srcset("/img/" + repo + "-phone.webp 720w, /img/" + repo + ".webp 1200w"),
		h.Attr("sizes", sizes),
	}
}

// The Encores index thumbnails are two to a row on phones and about 14rem
// wide elsewhere; a write-up's picture fills the column.
const (
	thumbSizes = "(max-width: 47.99rem) 50vw, 16rem"
	// The two cuts are cropped differently; asking for more than the card's
	// width makes wide screens take the whole screen, not the phone's crop.
	cardSizes  = "(max-width: 47.99rem) 100vw, 75rem"
	pieceSizes = "(max-width: 47.99rem) 100vw, 60rem"
)

// lazy is how every picture loads unless it is the one thing a visitor sees
// first: only when it is on screen or scrolled near, never at all while it is
// hidden (the wide and narrow cuts of one picture are both in the page, and
// only the one shown is fetched), and decoded off the main thread.
func lazy() []h.Item {
	return []h.Item{h.Attr("loading", "lazy"), h.Attr("decoding", "async")}
}

// firstRow loads the index's first row at once, the first picture first.
// The row's thumbnails are all the same size, so the page's largest paint is
// whichever of them finishes last (the second on phones, the third on a wide
// screen); lazy loading any of them delays it. The rest load lazily.
func firstRow(i int) []h.Item {
	switch {
	case i == 0:
		return []h.Item{h.Attr("fetchpriority", "high"), h.Attr("decoding", "async")}
	case i < 4:
		return []h.Item{h.Attr("decoding", "async")}
	}
	return lazy()
}
