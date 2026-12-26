package ui

import (
	"slices"

	"github.com/monstercameron/earlcameroncom2027/glyph"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// theme is the whole visual identity: the Widgets token system with the
// site's two typefaces. Colours, corners and spacing stay stock tokens.
// The page background in each mode.
const (
	bgLight = "#F2F4F3"
	bgDark  = "#1F2427"
)

var theme = ds.Config{
	// The chrome is ink: colour is kept for the four projects in the score.
	Accent: ds.Pair{Light: "#1D2327", Dark: "#E8ECEA"},
	Signal: ds.Pair{Light: "#1D2327", Dark: "#E8ECEA"},
	Fonts: ds.Fonts{
		Display: `"Italiana", "Didot", "Bodoni 72", serif`,
		Body:    `"EB Garamond", "Garamond", "Georgia", serif`,
	},
	// Garamond has a small x-height, so the whole scale moves up a step.
	Tokens: []ds.Token{
		// A paper-light page in light mode: the surface token, so cards
		// and rules keep their contrast. Dark mode is unchanged.
		{Name: "--fw-bg", Light: bgLight, Dark: bgDark},
		{Name: "--fw-text-xs", Light: "0.875rem"},
		{Name: "--fw-text-sm", Light: "0.9375rem"},
		{Name: "--fw-text-md", Light: "1.0625rem"},
		{Name: "--fw-text-base", Light: "1.1875rem"},
		{Name: "--fw-text-lg", Light: "1.375rem"},
		{Name: "--fw-text-xl", Light: "1.75rem"},
		{Name: "--fw-text-2xl", Light: "2.5rem"},
		{Name: "--fw-text-lead", Light: "1.375rem"},
		{Name: "--fw-text-display", Light: "clamp(2.75rem, 7vw, 5rem)"},
		{Name: "--fw-leading-normal", Light: "1.6"},
		{Name: "--fw-leading-display", Light: "1"},
		{Name: "--fw-tracking-display", Light: "0"},
		// Italiana has one weight; at the default the browser fakes a bold.
		{Name: "--fw-weight-brand", Light: "400"},
	},
}

// fontFace declares one self-hosted face from public/fonts.
func fontFace(family, file, weight, style string) css.GlobalRule {
	return css.FontFace(css.FontFaceDef{
		Family:  family,
		Src:     `url("/fonts/` + file + `") format("woff2")`,
		Weight:  weight,
		Style:   style,
		Display: "swap",
	})
}

// globalCSS is the reset, the tokens and the font faces. It is the only
// stylesheet the site has.
func globalCSS(private, includeWatch bool) []css.GlobalRule {
	extra := []css.GlobalRule{}
	if private {
		extra = slices.Concat(chatGlobals, cutGlobals, seekGlobals, mapGlobals, hueRules, workspaceGlobals, jobsGlobals)
	}
	if includeWatch {
		extra = append(append(extra, wsTokens...), watchGlobals...)
	}
	return append(append([]css.GlobalRule{
		pageReset, rootDark, rootLight, partLight, partDark, brandWeight, brandNarrow, brandSmall, barSmall, brandTight, navTight, navTightest, navOwnerSnug, navOwner, navLine, navHover, navCurrent, shotBadgeHover, shotBadgeLift, scoreRowHover, scoreRowCount, revealHide, revealHead, revealBody, revealLine, revealRise, revealFade, liftReady, liftHover, newTabFirst, servicesBtn, servicesCue, cvRule, cvDates, darkShots,
		darkOnly, darkOnlyOn, lightOnlyOff, moreBox, moreSummary, moreMarker, moreBody, engageFill, moreList, moreItem,
		notePlay, playheadMove, bootGrow, bootGiveUp, bootDone, bootDoneFill, pageOut, pageIn, pageOld, pageNew, pageHeader, pageHold, pageStill, splashLen, ecRise, ecSettle,
		fontFace("Italiana", "italiana-latin-400-normal.woff2", "400", "normal"),
		fontFace("EB Garamond", "eb-garamond-latin-400-normal.woff2", "400", "normal"),
		fontFace("EB Garamond", "eb-garamond-latin-400-italic.woff2", "400", "italic"),
		fontFace("EB Garamond", "eb-garamond-latin-500-normal.woff2", "500", "normal"),
		fontFace("EB Garamond", "eb-garamond-latin-600-normal.woff2", "600", "normal"),
	}, append(append(append(loadStagger, revealStagger...), append(append(append([]css.GlobalRule{}, blogGlobals...), picGlobals...), extra...)...), theme.Globals()...)...), glyph.GlobalsFor(usedGlyphs...)...)
}
