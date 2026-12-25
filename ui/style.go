package ui

import (
	"strconv"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The few styles the widgets don't cover: the hero, the score and the
// movement headings. Every value is a design token or a ratio of one.
// Each is a class, built once on first use.
func sheet(decls string, narrow ...string) *ds.Lazy {
	return &ds.Lazy{Build: func() css.Sheet {
		rules := []css.Rule{css.Decls(decls)}
		if len(narrow) > 0 {
			rules = append(rules, css.Media(ds.BelowMD, css.Decls(narrow[0])))
		}
		return css.Style(rules...)
	}}
}

// yellow is the signature's third primary, the same in both themes. Widgets'
// --fw-yellow is another yellow, and its light amber reads as brown.
const yellow = "#E0A84A"

// pageReset removes the browser's default body margin.
var pageReset = css.Global(css.LayerReset, "body", css.Decls("margin: 0"))

// The canvas behind the page (overscroll, the instant before the shell
// paints) is the theme's background too, never the browser's white.
var (
	// Not in the reset layer: Widgets sets a :root background there too.
	rootDark  = css.Global(css.LayerBaseState, ":root", css.Decls("background: "+bgDark+"; color-scheme: dark"))
	rootLight = css.Global(css.LayerBaseState, `:root:has([data-theme="light"])`, css.Decls("background: "+bgLight+"; color-scheme: light"))
)

// Two project colours of their own: the theme's accent and signal are ink,
// and the widgets derive --fw-cobalt and --fw-red from them.
var (
	partLight = css.Global(css.LayerBaseState, `[data-theme]`, css.Decls("--ec-cobalt: #2148A0; --ec-red: #D2291C"))
	partDark  = css.Global(css.LayerBaseState, `[data-theme="dark"]`, css.Decls("--ec-cobalt: #8FA9F0; --ec-red: #FF5B45"))
)

// The wordmark is larger than NavBar's brand. (Its weight is the token
// --fw-weight-brand, in theme.go.) Scoped to the site navbar so it cannot
// leak into page <header> blocks inside <main>.
var brandWeight = css.Global(css.LayerBaseState, `[data-theme] > div > header > div > a:first-child`, css.Decls("font-size: 1.75rem; letter-spacing: 0.01em"))

// The role list's dates read as labels, not footnotes, beside a thin rule.
var cvRule = css.Global(css.LayerBaseState, `[data-ec="cv"]`, css.Decls("padding-inline-start: var(--fw-space-lg); border-inline-start: var(--fw-border-width) solid var(--fw-border-strong)"))
var cvDates = css.Global(css.LayerBaseState, `[data-ec="cv"] dt`, css.Decls("font-size: var(--fw-text-md); color: var(--fw-fg-soft); font-style: italic"))

// Screenshots dim a little in the dark theme so a light capture doesn't glare.
var darkShots = css.Global(css.LayerBaseState, `[data-theme="dark"] main img`, css.Decls("filter: brightness(0.82)"))

// On phones the wordmark shrinks so the toggle and menu stay on one row.
// The current page or section is marked with a hairline under the word itself,
// in place of NavBar's bar across the whole padded link.
var (
	navLine    = css.Global(css.LayerBaseState, `[data-theme] > div > header nav a:not([target])`, css.Decls("text-decoration-line: underline; text-decoration-color: transparent; text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.45em; transition: text-decoration-color var(--fw-duration-long) var(--fw-ease-out), color var(--fw-duration-long) var(--fw-ease-out)"))
	navHover   = css.Global(css.LayerBaseState, `[data-theme] > div > header nav a:not([target]):hover`, css.Decls("text-decoration-color: var(--fw-border-strong)"))
	navCurrent = css.Global(css.LayerBaseState, `[data-theme] > div > header nav a[aria-current="page"]`, css.Decls("--fw-shadow-current: none; text-decoration-color: currentColor"))
)

// The NavBar folds its links into a Menu button below --fw-bp-split, which
// the app cannot move (it is read from Go when the CSS is built).
var belowSplit = "(width < " + ds.Value("--fw-bp-split") + ")"

// The live services sit in the same menu as the page links. Wide, they are a
// Services panel beside the links; folded, they are links in the Menu, under
// a hairline.
var (
	servicesBtn = css.Global(css.LayerBaseState, `[data-ec="services"] button[aria-expanded]`, css.Decls("font-weight: var(--fw-weight-medium); color: var(--fw-fg-soft); font-size: var(--fw-text-base)"))
	servicesCue = css.Global(css.LayerBaseState, `[data-ec="services"] button[aria-expanded]::after`, css.Decls(`content: " ▾" / ""; font-size: 0.75em`))
	newTabFirst = css.GlobalMedia(css.LayerBaseState, belowSplit, `[data-theme] > div > header nav a:not([target]) + a[target="_blank"]`, css.Decls("margin-block-start: var(--fw-space-xs); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); border-radius: 0"))
)

// Between the split and 72rem the seven links, the switch, the apps and the
// toggle only fit beside the name when everything is a step smaller; on the
// narrowest phones the name gives way so the bar stays one row. audit.mjs
// fails when anything touches the name.
var (
	navSnug      = "(min-width: " + ds.Value("--fw-bp-split") + ") and (width < 72rem)"
	navTight     = css.GlobalMedia(css.LayerBaseState, navSnug, `[data-theme] > div > header nav a, [data-ec="services"] button[aria-expanded]`, css.Decls("font-size: 1rem; padding-inline: 0.4rem"))
	brandTight   = css.GlobalMedia(css.LayerBaseState, navSnug, `[data-theme] > div > header > div > a:first-child`, css.Decls("font-size: 1.4rem"))
	brandSmall   = css.GlobalMedia(css.LayerBaseState, "(width < 22.5rem)", `[data-theme] > div > header > div > a:first-child`, css.Decls("font-size: 1.1rem"))
	barSmall     = css.GlobalMedia(css.LayerBaseState, "(width < 22.5rem)", `[data-theme] > div > header > div:has(> a:first-child)`, css.Decls("column-gap: var(--fw-space-xs)"))
	navTightest  = css.GlobalMedia(css.LayerBaseState, "(min-width: "+ds.Value("--fw-bp-split")+") and (width < 60rem)", `[data-theme] > div > header nav a, [data-ec="services"] button[aria-expanded]`, css.Decls("padding-inline: 0.25rem"))
	navOwnerSnug = css.GlobalMedia(css.LayerBaseState, navSnug, `[data-owner="yes"] header nav a, [data-owner="yes"] [data-ec="services"] button[aria-expanded]`, css.Decls("font-size: 0.9375rem; padding-inline: 0.28rem; white-space: nowrap"))
	navOwner     = css.GlobalMedia(css.LayerBaseState, "(min-width: "+ds.Value("--fw-bp-split")+") and (width < 60rem)", `[data-owner="yes"] header nav a, [data-owner="yes"] [data-ec="services"] button[aria-expanded]`, css.Decls("font-size: 0.875rem; padding-inline: 0.12rem; white-space: nowrap"))
)

var brandNarrow = css.GlobalMedia(css.LayerBaseState, ds.BelowMD, `[data-theme] > div > header > div > a:first-child`, css.Decls("font-size: 1.3rem; letter-spacing: 0"))

// A screenshot with a light and a dark capture shows the one for the theme.
var (
	darkOnly     = css.Global(css.LayerBaseState, `[data-ec="dark-only"]`, css.Decls("display: none"))
	darkOnlyOn   = css.Global(css.LayerBaseState, `[data-theme="dark"] [data-ec="dark-only"]`, css.Decls("display: block"))
	lightOnlyOff = css.Global(css.LayerBaseState, `[data-theme="dark"] [data-ec="light-only"]`, css.Decls("display: none"))
)

// The write-ups' disclosures read as text under a hairline, not as boxes.
var (
	moreBox     = css.Global(css.LayerBaseState, `main [data-ec="more"], main [data-ec="more"][open]`, css.Decls("border: 0; border-block-start: var(--fw-border-width) solid var(--fw-border); border-radius: 0; background: transparent; box-shadow: none; padding: 0"))
	moreList    = css.Global(css.LayerBaseState, `[data-ec="more"] ul`, css.Decls("margin: 0 0 var(--fw-space-md); padding-inline-start: 1.1rem; max-inline-size: 42rem"))
	moreItem    = css.Global(css.LayerBaseState, `[data-ec="more"] li::marker`, css.Decls("color: var(--part)"))
	moreSummary = css.Global(css.LayerBaseState, `[data-ec="more"] > summary`, css.Decls("padding: var(--fw-space-sm) 0; min-block-size: 2.75rem; border: 0; font-size: var(--fw-text-base); background: transparent"))
	moreMarker  = css.Global(css.LayerBaseState, `[data-ec="more"] > summary::marker`, css.Decls("color: var(--part)"))
	engageFill  = css.GlobalMedia(css.LayerBaseState, ds.BelowMD, `[data-ec="engage"] > *`, css.Decls("inline-size: 100%; justify-content: center"))
	moreBody    = css.Global(css.LayerBaseState, `[data-ec="more"] div`, css.Decls("padding-inline: 0; border-top: 0"))
)

// motionOK gates every decorative movement: a reader who asks for reduced
// motion gets the finished page at once.
const motionOK = "(prefers-reduced-motion: no-preference)"

// enter is the opening: the hero's lines rise into place one after another
// with their own rise keyframe (ec-rise: longer travel than fw-rise, plus a
// blur) and the motion tokens, before the score plays.
func enter(delayMS int) *ds.Lazy {
	return &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(motionOK, css.Decls(riseAnim+"; animation-delay: "+strconv.Itoa(delayMS)+"ms")))
	}}
}

// riseAnim brings a line up into place and into focus, slowly.
const riseAnim = "animation: ec-rise calc(var(--fw-duration-long) * 3) var(--fw-ease-out) backwards"

var ecRise = css.Keyframes("ec-rise",
	css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateY(var(--fw-motion-slide-sm)); filter: blur(4px)")}},
	css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("opacity: 1; transform: none; filter: none")}},
)

var enterRole, enterActs, enterStats, enterShot = enter(0), enter(520), enter(340), enter(580)

// The headline, the claim and the opening paragraph are the largest text on
// the first screen, so they are painted at once and only settle into place:
// starting them invisible would hold back the largest contentful paint.
var enterName, enterClaim, enterBody = settle(0), settle(90), settle(180)

func settle(delayMS int) *ds.Lazy {
	return &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(motionOK, css.Decls(settleAnim+"; animation-delay: "+strconv.Itoa(delayMS)+"ms")))
	}}
}

const settleAnim = "animation: ec-settle calc(var(--fw-duration-long) * 3) var(--fw-ease-out) backwards"

var ecSettle = css.Keyframes("ec-settle",
	css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0.35; transform: translateY(var(--fw-motion-slide-sm)); filter: blur(3px)")}},
)

// loadStagger brings a grid's items in one after another on load, after the
// heading: the Encores index of ten pictures. They settle rather than rise,
// because one of them is the page's largest contentful paint.
var loadStagger = func() []css.GlobalRule {
	var out []css.GlobalRule
	for k := 1; k <= 10; k++ {
		out = append(out, css.GlobalMedia(css.LayerBaseState, motionOK, `[data-stagger="load"] > :nth-child(`+strconv.Itoa(k)+`)`, css.Decls(settleAnim+"; animation-delay: "+strconv.Itoa(480+k*70)+"ms")))
	}
	return out
}()

// revealStagger does the same for a grid inside a movement as it arrives:
// cards, steps and pictures follow the heading in turn.
var revealStagger = func() []css.GlobalRule {
	out := []css.GlobalRule{
		css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move]:not([data-seen]) [data-stagger] > *`, css.Decls("opacity: 0; transform: translateY(var(--fw-motion-slide-sm))")),
		css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move]:not([data-seen]) img`, css.Decls("transform: scale(0.97)")),
		css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move][data-seen] img`, css.Decls("transition: transform calc(var(--fw-duration-long) * 4) var(--fw-ease-out), box-shadow var(--fw-duration-long) var(--fw-ease-out)")),
	}
	for k := 1; k <= 8; k++ {
		d := "calc(var(--fw-duration-long) + " + strconv.Itoa(k*110) + "ms)"
		out = append(out, css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move][data-seen] [data-stagger] > :nth-child(`+strconv.Itoa(k)+`)`,
			css.Decls("transition: opacity calc(var(--fw-duration-long) * 3) var(--fw-ease-out) "+d+", transform calc(var(--fw-duration-long) * 3) var(--fw-ease-out) "+d)))
	}
	return out
}()

// The movements are drawn as they arrive. The client sets data-reveal on the
// page when motion is allowed and data-seen on each [data-move] section as it
// scrolls into view: the section's hairline draws across like a staff line,
// then its heading settles and its content fades in. Hiding is instant;
// only the arrival moves. Without the client nothing is hidden.
var (
	revealHide = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move]:not([data-seen])`, css.Decls("--ec-draw: 0%"))
	revealHead = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move]:not([data-seen]) > :first-child`, css.Decls("opacity: 0; transform: translateY(var(--fw-motion-slide-md))"))
	revealBody = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move]:not([data-seen]) > :not(:first-child)`, css.Decls("opacity: 0"))
	revealLine = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move][data-seen]`, css.Decls("transition: background-size calc(var(--fw-duration-long) * 3) var(--fw-ease-out)"))
	revealRise = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move][data-seen] > :first-child`, css.Decls("transition: opacity calc(var(--fw-duration-long) * 3) var(--fw-ease-out) var(--fw-duration-slow), transform calc(var(--fw-duration-long) * 3) var(--fw-ease-out) var(--fw-duration-slow)"))
	revealFade = css.Global(css.LayerBaseState, `html[data-reveal="on"] [data-move][data-seen] > :not(:first-child)`, css.Decls("transition: opacity calc(var(--fw-duration-long) * 3) var(--fw-ease-out) var(--fw-duration-long)"))
)

// Motion that answers the reader: screenshots lift a little under the
// pointer, and the colour mode crossfades instead of snapping.
// The section splash: the length of the coloured lead on each section's
// hairline, drawn in with the rest of the line.
var splashLen = css.Global(css.LayerBaseState, `:root`, css.Decls("--ec-splash: 4.5rem"))

// The boot bar: a hairline in the signature's four colours that fills toward
// the right while the Wasm client downloads, then fades once the client sets
// data-ec-ready on the html element. It waits 300ms before showing, so a
// cached client never flashes it, and gives up after 20s, so a reader without
// JavaScript isn't left with a bar that never finishes.
var (
	bootGrow = css.Keyframes("ec-boot-grow",
		css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("transform: scaleX(0)")}},
		css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("transform: scaleX(0.9)")}},
	)
	bootGiveUp = css.Keyframes("ec-boot-give-up",
		css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("opacity: 0; visibility: hidden")}},
	)
	bootDone     = css.Global(css.LayerBaseState, `html[data-ec-ready] [data-ec="boot"]`, css.Decls("opacity: 0; visibility: hidden; animation: none; transition: opacity var(--fw-duration-long) var(--fw-ease-out), visibility 0s linear var(--fw-duration-long)"))
	bootDoneFill = css.Global(css.LayerBaseState, `html[data-ec-ready] [data-ec="boot"] > div`, css.Decls("transform: scaleX(1); animation: none"))
)

// Page transitions: on a client navigation the old page eases out and the
// new one rises in, while the header holds still. The router runs them
// through the View Transitions API (router.WithViewTransition); browsers
// without it, and readers who ask for reduced motion, swap pages at once.
var (
	pageOut = css.Keyframes("ec-page-out",
		css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateY(calc(-1 * var(--fw-motion-rise)))")}},
	)
	pageIn = css.Keyframes("ec-page-in",
		css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateY(var(--fw-motion-slide-sm))")}},
	)
	pageOld    = css.GlobalMedia(css.LayerBaseState, motionOK, `::view-transition-old(root)`, css.Decls("animation: ec-page-out var(--fw-duration-moderate) var(--fw-ease-in, ease-in) both"))
	pageNew    = css.GlobalMedia(css.LayerBaseState, motionOK, `::view-transition-new(root)`, css.Decls("animation: ec-page-in calc(var(--fw-duration-long) * 1.5) var(--fw-ease-out) var(--fw-duration-fast) both"))
	pageHeader = css.Global(css.LayerBaseState, `[data-theme] > header`, css.Decls("view-transition-name: ec-header"))
	pageHold   = css.Global(css.LayerBaseState, `::view-transition-group(ec-header)`, css.Decls("animation: none"))
	pageStill  = css.GlobalMedia(css.LayerBaseState, "(prefers-reduced-motion: reduce)", `::view-transition-group(*), ::view-transition-old(*), ::view-transition-new(*)`, css.Decls("animation: none"))
)

var playheadMove = css.Keyframes("ec-playhead",
	css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateX(0)")}},
	css.KeyframeStop{Offset: "6%", Rules: []css.Rule{css.Decls("opacity: 0.85")}},
	css.KeyframeStop{Offset: "88%", Rules: []css.Rule{css.Decls("opacity: 0.85")}},
	css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateX(var(--sweep))")}},
)

var (
	liftReady = css.GlobalMedia(css.LayerBaseState, "(hover: hover) and "+motionOK, `main a img`, css.Decls("transition: var(--fw-transition-transform), box-shadow var(--fw-duration-long) var(--fw-ease-out)"))
	liftHover = css.GlobalMedia(css.LayerBaseState, "(hover: hover) and "+motionOK, `main a:hover img`, css.Decls("transform: translateY(var(--fw-motion-lift)); box-shadow: var(--fw-shadow-md)"))
)

// notePlay is the score's moment of motion: on load the notes enter left
// to right, as if the season were being played. Reduced motion skips it.
var notePlay = css.Keyframes("ec-note-play",
	css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0; transform: translateY(var(--fw-motion-rise))")}},
	css.KeyframeStop{Offset: "to", Rules: []css.Rule{css.Decls("opacity: 1; transform: none")}},
)

var (
	shellStyle = sheet("min-height: 100vh; min-height: 100dvh; display: flex; flex-direction: column; background: var(--fw-bg); color: var(--fw-fg); color-scheme: var(--fw-color-scheme); font-family: var(--fw-font-body); line-height: var(--fw-leading-normal); transition: background-color var(--fw-duration-long) var(--fw-ease-out), color var(--fw-duration-long) var(--fw-ease-out)")

	// The signature: a red square, a blue lamp and a yellow pill.
	sigRow       = sheet("display: inline-flex; align-items: center; gap: 0.3rem")
	sigSquare    = sheet("display: block; inline-size: 0.6rem; block-size: 0.6rem; background: var(--part); border-radius: var(--fw-radius-sm)")
	sigNote      = sheet("display: block; inline-size: 0.8rem; block-size: 0.55rem; border-radius: 50%; transform: rotate(-20deg); background: var(--part)")
	statOf       = sheet("font-family: var(--fw-font-body); font-style: italic; font-size: 0.7em")
	servicesPop  = &ds.Lazy{Build: func() css.Sheet { return css.Style(css.Media(belowSplit, css.Decls("display: none"))) }}
	servicesList = sheet("display: grid; gap: var(--fw-space-sm); margin: 0; padding: 0; list-style: none")
	serviceWhat  = sheet("display: block; color: var(--fw-fg-soft); font-size: var(--fw-text-sm)")
	trailing     = sheet("display: flex; align-items: center; gap: var(--fw-space-sm)")

	// The language switch reads as a quiet text link beside the toggle, with
	// a touch-sized hit area and the kit's focus ring.
	langLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; color: var(--fw-fg); font-size: var(--fw-text-sm); text-decoration-line: underline; text-decoration-color: var(--fw-border-strong); text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.35em; border-radius: var(--fw-radius-sm)"),
			ds.Touch(), ds.FocusRing)
	}}
	// In the header the switch gives way to the menu's copy on phones.
	langInHeader = &ds.Lazy{Build: func() css.Sheet { return css.Style(css.Media(belowSplit, css.Decls("display: none"))) }}
	bootBar      = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inset-block-start: 0; inset-inline: 0; z-index: var(--fw-z-toast); block-size: var(--fw-border-width-accent); pointer-events: none; opacity: 0; animation: fw-fade var(--fw-duration-long) var(--fw-ease-out) 300ms forwards, ec-boot-give-up var(--fw-duration-long) linear 20s forwards"))
	}}
	bootFill = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("block-size: 100%; transform-origin: left; transform: scaleX(0.6); background: linear-gradient(90deg, var(--fw-emerald) 0 25%, "+yellow+" 25% 50%, var(--ec-cobalt) 50% 75%, var(--ec-red) 75% 100%)"),
			css.Media(motionOK, css.Decls("transform: scaleX(0); animation: ec-boot-grow 8s cubic-bezier(0.1, 0.7, 0.2, 1) 300ms forwards")))
	}}
	// The skip link waits above the page until a keyboard reaches it (WCAG 2.4.1).
	skipLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--fw-space-md); top: calc(-1 * var(--fw-size-bar) - var(--fw-space-lg)); z-index: var(--fw-z-toast); padding: var(--fw-space-xs) var(--fw-space-sm); background: var(--fw-bg); color: var(--fw-fg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm)"),
			css.Focus(css.Decls("top: var(--fw-space-sm)")), ds.FocusRing)
	}}
	// Main takes focus only from the skip link, so it draws no ring.
	mainFocus = sheet("outline: none; flex: 1 0 auto")
	nowImg    = sheet("inline-size: 100%")
	sigLamp   = sheet("display: block; inline-size: 0.6rem; block-size: 0.6rem; background: var(--part); border-radius: var(--fw-radius-full)")
	sigPill   = sheet("display: block; inline-size: 1.3rem; block-size: 0.6rem; background: var(--part); border-radius: var(--fw-radius-full)")

	// Hero.
	heroWrap = sheet("display: grid; gap: var(--fw-space-lg); padding-block: var(--fw-space-lg) 0")
	heroTop  = sheet("display: grid; grid-template-columns: minmax(0, 8fr) minmax(0, 4fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)")
	heroCopy = sheet("display: grid; gap: var(--fw-space-md); align-content: start")
	stats    = sheet("display: grid; gap: var(--fw-space-md); margin: 3.4rem 0 0", "margin: 0")
	statList = sheet("display: grid; gap: var(--fw-space-md); margin: 0", "grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--fw-space-sm)")
	nowShot  = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: grid; gap: var(--fw-space-sm); color: inherit; text-decoration: none; margin-block-start: var(--fw-space-sm); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm)"),
			css.Media(ds.BelowMD, css.Decls("display: none")),
			ds.FocusRing,
		)
	}}
	stat      = sheet("display: grid; gap: 0.15rem; padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width-accent) solid var(--part)")
	statNum   = sheet("font-family: var(--fw-font-display); font-size: clamp(2.25rem, 4.6vw, 3.75rem); line-height: 1; font-variant-numeric: lining-nums", "font-size: 1.85rem")
	statLabel = sheet("margin: 0; font-size: var(--fw-text-md); color: var(--fw-fg-soft); line-height: 1.3", "font-size: var(--fw-text-xs)")
	cta       = sheet("background: var(--fw-emerald); border-color: var(--fw-emerald); color: var(--fw-cyan-ink)")
	// ctaInk is the main button for anything that isn't CashFlux.
	ctaInk    = sheet("background: var(--fw-fg); border-color: var(--fw-fg); color: var(--fw-bg)")
	heroRole  = sheet("margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm); font-size: var(--fw-text-lg); color: var(--fw-fg-soft)")
	heroName  = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(3rem, 9.5vw, 8rem); line-height: 0.88; letter-spacing: -0.025em; margin-inline-start: -0.04em", "font-size: 3.4rem; line-height: 0.95")
	heroClaim = sheet("margin: 0; text-wrap: balance; font-family: var(--fw-font-display); font-size: clamp(1.75rem, 3.4vw, 2.75rem); line-height: 1.12; max-inline-size: 24ch", "font-size: 1.75rem; line-height: 1.15")
	heroBody  = sheet("margin: 0; text-wrap: pretty; font-size: var(--fw-text-lg); line-height: 1.55; color: var(--fw-fg); max-inline-size: 38rem")
	heroProof = sheet("margin: 0; font-size: var(--fw-text-base); color: var(--fw-fg); max-inline-size: 38rem; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-border-width-accent) solid var(--fw-emerald)")
	proofNum  = sheet("font-family: var(--fw-font-display); font-size: 1.25em; font-variant-numeric: lining-nums")

	// Movements: a large red numeral beside the title.
	movementBox  = sheet("display: grid; gap: var(--fw-space-lg); padding-block: var(--fw-space-xl) 0; background: linear-gradient(var(--part, var(--fw-fg)), var(--part, var(--fw-fg))) no-repeat left top / min(var(--ec-draw, 100%), var(--ec-splash)) var(--fw-border-width-accent), linear-gradient(var(--fw-border-strong), var(--fw-border-strong)) no-repeat left top / var(--ec-draw, 100%) var(--fw-border-width); scroll-margin-top: var(--fw-space-md)")
	movementHead = sheet("display: grid; grid-template-columns: 10rem minmax(0, 1fr); align-items: end; column-gap: var(--fw-space-lg)", "grid-template-columns: minmax(0, 1fr); row-gap: var(--fw-space-sm)")
	movementNum  = sheet("font-family: var(--fw-font-body); font-weight: 400; color: var(--fw-fg-soft); font-size: clamp(4.5rem, 10vw, 8.5rem); line-height: 0.75", "font-size: 1.05rem; line-height: 1; letter-spacing: 0.08em")
	movementName = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.5rem, 5vw, 3.75rem); line-height: 1")
	movementNote = sheet("margin: var(--fw-space-xs) 0 0; text-wrap: balance; font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-lg)", "text-wrap: pretty")
	engageRow    = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-sm)", "display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr)); gap: var(--fw-space-sm); justify-items: stretch")

	// Two columns that stack on phones.
	split     = sheet("display: grid; grid-template-columns: minmax(0, 5fr) minmax(0, 7fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)")
	splitEven = sheet("display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)")
	trio      = sheet("display: grid; grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr)); gap: var(--fw-space-lg)")
	steps     = sheet("display: grid; grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr)); gap: var(--fw-space-lg); margin: 0; padding: 0; list-style: none", "gap: var(--fw-space-md)")

	// Project text.
	featureName = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.75rem, 4.5vw, 3.5rem); line-height: 0.95", "font-size: 2.75rem")
	featureText = sheet("margin: 0; font-size: var(--fw-text-lg); color: var(--fw-fg); max-inline-size: 68ch")
	prose       = sheet("display: grid; gap: var(--fw-space-md); align-content: start")
	meta        = sheet("margin: 0; font-size: var(--fw-text-sm); color: var(--fw-fg-soft); font-style: italic")
	workName    = sheet("margin: 0; font-weight: 600; font-size: var(--fw-text-xl); line-height: 1.15")
	// card is a workEntry whose link sits on the bottom line of its row.
	card    = sheet("display: grid; grid-template-rows: auto auto auto 1fr auto; gap: var(--fw-space-sm); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)")
	compact = sheet("grid-row: span 8; grid-template-rows: subgrid")
	// Services: a sample beside its text, cards that put the offer before
	// the proof, and the brief with its letter.
	sampleBox       = sheet("display: grid; gap: var(--fw-space-md); align-content: start; padding-inline-start: var(--fw-space-lg); border-inline-start: var(--fw-border-width) solid var(--fw-border-strong)", "padding-inline-start: 0; border-inline-start: 0; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	serviceCard     = sheet("display: grid; grid-template-rows: subgrid; grid-row: span 5; gap: var(--fw-space-sm); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)")
	proName         = sheet("font-size: clamp(2.25rem, 3.4vw, 3rem); line-height: 1.02; text-wrap: balance", "font-size: 2.25rem")
	proBox          = sheet("display: grid; gap: var(--fw-space-lg); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)", "display: grid; gap: var(--fw-space-md); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)")
	proFigure       = sheet("margin: 0; display: grid; gap: var(--fw-space-sm)")
	proCaption      = sheet("display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: var(--fw-space-sm) var(--fw-space-lg)")
	servicePair     = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-sm) var(--fw-space-lg); padding-block-start: var(--fw-space-lg)", "grid-template-columns: minmax(0, 1fr); row-gap: var(--fw-space-sm); padding-block-start: var(--fw-space-sm)")
	answers         = sheet("display: grid; max-inline-size: 48rem")
	briefSplit      = sheet("display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)")
	briefForm       = sheet("display: grid; gap: var(--fw-space-lg)")
	letterBox       = sheet("position: sticky; top: 6rem; display: grid; gap: var(--fw-space-md); padding: var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-block-start: var(--fw-border-width-accent) solid var(--part); border-radius: var(--fw-radius-sm); box-shadow: var(--fw-shadow-md)", "position: static; padding: var(--fw-space-md)")
	letterTitle     = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: var(--fw-text-2xl); line-height: 1.05")
	letterRows      = sheet("display: grid; gap: var(--fw-space-md); margin: 0")
	letterHead      = sheet("font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-md)")
	letterText      = sheet("margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--fw-text-lg); line-height: 1.45; min-block-size: 1.45em; border-block-end: var(--fw-border-width) solid var(--fw-border)")
	excerpt         = sheet("margin: 0; display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 8fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm)")
	featureRule     = sheet("display: grid", "display: grid; border-block-start: var(--fw-border-width-accent) solid var(--part); padding-block-start: var(--fw-space-md)")
	featureText2    = sheet("display: grid; gap: var(--fw-space-sm); align-content: start; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)", "padding-block-start: 0; border-block-start: 0")
	excerptBody     = sheet("margin: 0; display: grid; gap: var(--fw-space-sm); padding: var(--fw-space-md) var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-inline-start: var(--fw-border-width-accent) solid var(--fw-fg); border-radius: var(--fw-radius-sm); font-family: ui-monospace, \"JetBrains Mono\", \"SFMono-Regular\", Menlo, Consolas, monospace; font-size: 0.9375rem; line-height: 1.6")
	excerptFile     = sheet("margin: 0; font-size: var(--fw-text-xs); color: var(--fw-fg-soft); padding-block-end: var(--fw-space-xs); border-block-end: var(--fw-border-width) solid var(--fw-border)")
	excerptFileLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: inline-flex; align-items: center; gap: 0.35rem; min-width: 0; font: inherit; color: inherit; text-decoration: none; border-radius: var(--fw-radius-sm); cursor: pointer"),
			css.Media(motionOK, css.Decls("transition: var(--fw-transition-color)")),
			ds.Touch(), ds.FocusRing,
		)
	}}
	excerptLine = sheet("margin: 0")
	availRow    = sheet("margin: 0; padding-block-start: var(--fw-space-md); font-size: var(--fw-text-lg)")
	orderFirst  = sheet("display: block", "order: -1")
	compactBox  = sheet("display: grid; align-content: start; gap: var(--fw-space-md); grid-row: span 7; grid-template-rows: subgrid; scroll-margin-top: var(--fw-space-md)")
	factsBox    = sheet("position: sticky; top: 6rem; grid-column: 2; grid-row: 1 / span 5", "position: static; grid-column: 1; grid-row: 3")
	fullBody    = sheet("display: grid; grid-template-columns: minmax(0, 42rem) minmax(0, 1fr); gap: var(--fw-space-lg) var(--fw-space-xl); align-items: start; align-content: start", "grid-template-columns: minmax(0, 1fr)")
	workEntry   = sheet("display: grid; gap: var(--fw-space-sm); align-content: start; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--part)")
	stepEntry   = sheet("display: grid; gap: var(--fw-space-sm); align-content: start; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width-accent) solid var(--fw-fg)",
		"grid-template-columns: 2.25rem minmax(0, 1fr); gap: 0.2rem var(--fw-space-sm); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	stepNum  = sheet("font-family: var(--fw-font-body); color: var(--fw-fg-soft); font-size: var(--fw-text-2xl); line-height: 1", "grid-row: span 2; font-size: var(--fw-text-xl)")
	stepName = sheet("margin: 0; font-weight: 600; font-size: var(--fw-text-lg)")

	// Images: a framed screenshot that links to the project.
	shot = sheet("display: block; inline-size: 100%; block-size: auto; border-radius: var(--fw-radius-md); border: var(--fw-border-width) solid var(--fw-border-strong); box-shadow: var(--fw-shadow-md)")
	// frame gives every card image the same 16:10 box, so titles line up.
	frame     = sheet("aspect-ratio: 16 / 10; object-fit: cover; object-position: top center")
	shotLink  = sheet("display: block; border-radius: var(--fw-radius-md)")
	shotExt   = sheet("position: relative")
	shotBadge = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("position: absolute; inset-block-start: var(--fw-space-xs); inset-inline-end: var(--fw-space-xs); display: inline-flex; align-items: center; justify-content: center; inline-size: 1.85rem; block-size: 1.85rem; background: var(--fw-bg); color: var(--fw-fg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-full); box-shadow: var(--fw-shadow-sm); font-size: var(--fw-text-sm); line-height: 1; pointer-events: none; z-index: 1"),
			css.Media(motionOK, css.Decls("transition: var(--fw-transition-transform), border-color var(--fw-duration-long) var(--fw-ease-out), box-shadow var(--fw-duration-long) var(--fw-ease-out)")),
		)
	}}
	shotBadgeHover = css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="shot-ext"]:is(:hover, :focus-visible) [data-ec="shot-badge"]`, css.Decls("border-color: var(--part); box-shadow: var(--fw-shadow-md)"))
	shotBadgeLift  = css.GlobalMedia(css.LayerBaseState, "(hover: hover) and "+motionOK, `[data-ec="shot-ext"]:is(:hover, :focus-visible) [data-ec="shot-badge"]`, css.Decls("transform: translateY(var(--fw-motion-lift))"))
	extLink        = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: inline-flex; align-items: center; gap: 0.35rem; justify-self: start; min-width: 0; font-size: var(--fw-text-base); color: var(--fw-fg); text-decoration: none; border-radius: var(--fw-radius-sm); cursor: pointer"),
			css.Media(motionOK, css.Decls("transition: var(--fw-transition-color)")),
			ds.Touch(), ds.FocusRing,
		)
	}}
	extLinkText = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("text-decoration-line: underline; text-decoration-color: var(--fw-steel); text-decoration-thickness: var(--fw-border-width); text-underline-offset: var(--fw-size-underline-offset)"),
			css.Media(motionOK, css.Decls("transition: text-decoration-color var(--fw-duration-fast) var(--fw-ease)")),
		)
	}}
	extLinkHover = css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="ext-text"]:hover`, css.Decls("color: var(--fw-blue)"))
	extLinkLine  = css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="ext-text"]:hover [data-ec="ext-label"]`, css.Decls("text-decoration-color: var(--fw-blue)"))
	// wholeLink and fullLink hold a picture that opens the viewer. They have a width
	// of their own, so the space is there before a lazy picture loads.
	wholeLink = sheet("inline-size: min(100%, 56rem); justify-self: start")
	fullLink  = sheet("inline-size: 100%")

	// Contact.
	mailLink = sheet("font-family: var(--fw-font-display); font-size: clamp(2rem, 6vw, 4.5rem); line-height: 1; color: var(--fw-fg); text-decoration: none; border-block-end: var(--fw-border-width-accent) solid var(--fw-fg); overflow-wrap: anywhere")

	pieceBox   = sheet("display: grid; align-content: start; gap: var(--fw-space-lg); padding-block: var(--fw-space-xl) 0; background: linear-gradient(var(--part, var(--fw-fg)), var(--part, var(--fw-fg))) no-repeat left top / min(var(--ec-draw, 100%), var(--ec-splash)) var(--fw-border-width-accent), linear-gradient(var(--fw-border-strong), var(--fw-border-strong)) no-repeat left top / var(--ec-draw, 100%) var(--fw-border-width); scroll-margin-top: var(--fw-space-md)")
	pieceHead  = sheet("display: grid; justify-items: start; gap: var(--fw-space-md)")
	avail      = sheet("display: inline-flex; align-items: center; gap: 0.35rem; font-size: var(--fw-text-md); color: var(--fw-fg); font-style: italic")
	inkDot     = sheet("display: inline-block; inline-size: 0.5rem; block-size: 0.5rem; border-radius: var(--fw-radius-full); background: var(--fw-fg)")
	pieceQuote = sheet("margin: 0; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-border-width-accent) solid var(--part); font-style: italic; font-size: var(--fw-text-xl); line-height: 1.35; max-inline-size: 44ch", "font-size: var(--fw-text-lg)")
	pieceFacts = sheet("margin: 0; font-size: var(--fw-text-md); color: var(--fw-fg-soft)")
	pair       = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-xl) var(--fw-space-lg)", "grid-template-columns: minmax(0, 1fr)")
	figure     = sheet("margin: 0; display: grid; gap: var(--fw-space-xs)")
	thumbs     = sheet("display: grid; grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr)); gap: var(--fw-space-md)", "grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-sm)")
	thumb      = sheet("display: grid; gap: var(--fw-space-xs); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width-accent) solid var(--part); color: inherit; text-decoration: none; font-weight: 600; font-size: var(--fw-text-md); line-height: 1.2")
	thumbImg   = sheet("display: block; inline-size: 100%; aspect-ratio: 16 / 10; object-fit: cover; object-position: top center; background: var(--fw-surface-alt); border-radius: var(--fw-radius-md); border: var(--fw-border-width) solid var(--fw-border-strong)")

	footer     = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-lg); justify-content: space-between; padding-block: var(--fw-space-xl) var(--fw-space-lg); margin-block-start: var(--fw-space-xl); border-block-start: var(--fw-border-width) solid var(--fw-border); color: var(--fw-fg-soft); font-size: var(--fw-text-sm)")
	footerMeta = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-md)")
	footerLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; color: var(--fw-fg-soft); font-size: var(--fw-text-sm); text-decoration-line: underline; text-decoration-color: var(--fw-border); text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.35em; border-radius: var(--fw-radius-sm)"),
			css.Hover(css.Decls("color: var(--fw-fg); text-decoration-color: var(--fw-border-strong)")), ds.Touch(), ds.FocusRing)
	}}

	// The score: names, staves, totals and months.
	scoreWrap  = sheet("display: grid; gap: var(--fw-space-xs); margin: 0")
	scoreInner = sheet("display: grid; gap: 0.1rem", "gap: var(--fw-space-xs)")
	wideOnly   = sheet("display: block", "display: none")
	narrowOnly = sheet("display: none", "display: block")
	scoreTitle = sheet("margin: 0 0 var(--fw-space-sm); display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md); align-items: baseline")
	scoreHead  = sheet("font-family: var(--fw-font-display); font-size: var(--fw-text-xl)", "font-size: var(--fw-text-lg)")
	scoreSub   = sheet("font-style: italic; color: var(--fw-fg-soft)")
	scoreRow   = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: grid; grid-template-columns: 12.5rem minmax(0, 1fr) 6.5rem; align-items: center; column-gap: var(--fw-space-md); color: inherit; text-decoration: none; border-radius: var(--fw-radius-sm)"),
			css.Media(ds.BelowMD, css.Decls("grid-template-columns: minmax(0, 1fr) auto; column-gap: var(--fw-space-sm)")),
			ds.FocusRing,
		)
	}}
	scoreName  = sheet("font-weight: 600; font-size: var(--fw-text-md); line-height: 1.15")
	scoreCount = sheet("font-size: var(--fw-text-sm); color: var(--fw-fg-soft); text-align: end; font-variant-numeric: tabular-nums")
	scoreStaff = sheet("position: relative; min-inline-size: 0", "grid-column: 1 / -1; grid-row: 2")
	scoreHint  = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("position: absolute; inset-block-start: 50%; inset-inline-start: 50%; transform: translate(-50%, -50%); display: inline-flex; align-items: center; gap: 0.3rem; padding: 0.2rem 0.65rem; background: var(--fw-bg); color: var(--fw-fg); border: var(--fw-border-width) solid var(--part); border-radius: var(--fw-radius-full); box-shadow: var(--fw-shadow-sm); font-size: var(--fw-text-sm); font-weight: 500; line-height: 1.25; white-space: nowrap; opacity: 0; pointer-events: none; z-index: 1"),
			css.Media(motionOK, css.Decls("transform: translate(-50%, calc(-50% + 2px)); transition: opacity var(--fw-duration-moderate) var(--fw-ease-out), transform var(--fw-duration-moderate) var(--fw-ease-out)")),
		)
	}}
	scoreRowHover = css.Global(css.LayerBaseState, `[data-ec="score-row"]:is(:hover, :focus-visible) [data-ec="score-hint"]`, css.Decls("opacity: 1; transform: translate(-50%, -50%)"))
	scoreRowCount = css.Global(css.LayerBaseState, `[data-ec="score-row"]:is(:hover, :focus-visible) [data-ec="score-count"]`, css.Decls("color: var(--fw-fg)"))
	scoreSvg      = sheet("display: block; inline-size: 100%; block-size: auto; overflow: visible")
	scoreMonth    = sheet("display: grid; grid-template-columns: 12.5rem minmax(0, 1fr) 6.5rem; column-gap: var(--fw-space-md); font-size: var(--fw-text-sm); font-style: italic; color: var(--fw-fg-soft)", "grid-template-columns: minmax(0, 1fr)")
	monthGrid     = sheet("grid-column: 2; display: grid; grid-template-columns: repeat(var(--weeks), minmax(0, 1fr))", "grid-column: 1")
	staffLine     = sheet("stroke: var(--fw-border-strong); stroke-width: 1; opacity: 0.55")
	barLine       = sheet("stroke: var(--fw-border-strong); stroke-width: 1")

	// Playhead: a hairline in the staff's colour that crosses the score once
	// as its notes enter. Hidden unless motion is welcome.
	playhead = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("stroke: var(--part); stroke-width: 1.5; opacity: 0"),
			css.Media(motionOK, css.Decls("animation: ec-playhead 1450ms linear 860ms both")))
	}}
	sweepWide   = sheet("--sweep: 1000px")
	sweepNarrow = sheet("--sweep: 520px")

	partVar = map[string]*ds.Lazy{
		"emerald": sheet("--part: var(--fw-emerald)"),
		"cobalt":  sheet("--part: var(--ec-cobalt)"),
		"red":     sheet("--part: var(--ec-red)"),
		"yellow":  sheet("--part: " + yellow),
		"ink":     sheet("--part: var(--fw-fg)"),
		"rule":    sheet("--part: var(--fw-border-strong)"),
	}
	noteFill  = sheet("fill: var(--part)")
	noteStem  = sheet("stroke: var(--part); stroke-width: 1.5")
	melody    = sheet("display: inline-flex; align-items: center; gap: 0.3rem; margin-inline-start: 0.2rem; font-weight: 500; font-size: var(--fw-text-sm); color: var(--fw-emerald)")
	heroShort = sheet("display: none", "display: block; margin: 0; font-size: var(--fw-text-base); color: var(--fw-fg)")
	heroLong  = sheet("display: block", "display: none")
	weeksVar  = map[int]*ds.Lazy{}
	noteAt    = map[int]*ds.Lazy{}
)

var (
	monthMu  sync.Mutex
	monthCol = map[int]*ds.Lazy{}
)

// monthAt places a month label on the score's week column i.
func monthAt(i int) *ds.Lazy {
	monthMu.Lock()
	defer monthMu.Unlock()
	if l, ok := monthCol[i]; ok {
		return l
	}
	l := sheet("grid-column: " + strconv.Itoa(i+1) + " / span 4; white-space: nowrap")
	monthCol[i] = l
	return l
}

// weeksIs sets the number of week columns the month labels line up with.
func weeksIs(n int) *ds.Lazy {
	monthMu.Lock()
	defer monthMu.Unlock()
	if l, ok := weeksVar[n]; ok {
		return l
	}
	l := sheet("--weeks: " + strconv.Itoa(n))
	weeksVar[n] = l
	return l
}

// playAt delays week i's notes so the score plays left to right once.
func playAt(i int) *ds.Lazy {
	monthMu.Lock()
	defer monthMu.Unlock()
	if l, ok := noteAt[i]; ok {
		return l
	}
	l := &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(motionOK,
			css.Decls("animation: ec-note-play calc(var(--fw-duration-long) * 2) var(--fw-ease-out) both; animation-delay: "+strconv.Itoa(900+i*45)+"ms")))
	}}
	noteAt[i] = l
	return l
}
