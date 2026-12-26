package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// cue is a glyph beside a button's or link's text: decorative, sized to the
// text, and playing its own animation when the control around it is hovered
// or focused.
func cue(n glyph.Name) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return glyph.Glyph(ctx, glyph.Opts{Name: n, Decorative: true, Inline: true, Anim: glyph.AnimSpecial, Trigger: glyph.OnHover})
	}
}

// usedGlyphs are the glyphs the site draws; only their special animations
// ship in the global CSS.
var usedGlyphs = []glyph.Name{"arrow-right", "arrow-left", "close", "chevron", "expand", "external", "copy", "play", "chart", "mail", "send", "share", "code", "home", "live", "plus", "menu", "github", "linkedin", "edit", "eye", "logout", "check", "check-circle", "file", "clock", "link", "tag", "calendar", "sliders", "image", "chat", "search", "trash", "warning", "download", "info", "folder", "upload", "refresh", "error", "briefcase", "lock", "panel"}
