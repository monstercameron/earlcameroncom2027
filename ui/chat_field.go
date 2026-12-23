package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Speaking into any field of the chat, not only the message box: the field
// that has the focus gets a Dictate button of its own at its upper right.

var (
	chatMic    = sheet("position: fixed; z-index: 1; display: grid; justify-items: end")
	chatMicBtn = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-block-size: 1.75rem; padding: 0.1rem 0.6rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); background: var(--fw-surface); color: var(--fw-fg); font: inherit; font-size: var(--fw-text-sm); line-height: 1.4; cursor: pointer; white-space: nowrap"), ds.FocusRing)
	}}
	chatMicNote = sheet("position: absolute; inset-block-end: calc(100% + 0.25rem); inset-inline-end: 0; margin: 0; inline-size: max-content; max-inline-size: min(18rem, 80vw); padding: 0.4rem 0.7rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); background: var(--fw-surface); color: var(--fw-fg); font-size: var(--fw-text-sm); line-height: 1.4")
)

// micMold is what the button is copied from. It is put beside whichever field
// has the focus, also in dialogs, outside of which nothing can be pressed.
func micMold() h.Node {
	return h.Div(h.Attr("hidden", ""), h.Attr("data-ec", "mic-mold"),
		h.Div(chatMic.Sheet(),
			h.Div(h.Attr("role", "status"), h.P(chatMicNote.Sheet(), h.Attr("hidden", ""))),
			h.Button(chatMicBtn.Sheet(), h.Attr("type", "button"), h.T("Dictate"))))
}

// spliced puts what was heard between what a field has before and after the
// caret, with the spaces that takes.
func spliced(before, heard, after string) (text string, caret int) {
	if heard == "" {
		return before + after, len(before)
	}
	if n := len(before); n > 0 && !blank(before[n-1]) {
		before += " "
	}
	text = before + heard
	caret = len(text)
	if after != "" && !blank(after[0]) && !closes(after[0]) {
		text += " "
	}
	return text + after, caret
}

func blank(b byte) bool { return b == ' ' || b == '\n' || b == '\t' }

func closes(b byte) bool {
	switch b {
	case '.', ',', ';', ':', '!', '?', ')':
		return true
	}
	return false
}
