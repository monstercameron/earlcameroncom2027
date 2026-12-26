package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The Screening Room's look: a black picture, the site's own surfaces beside it
// in the visitor's theme, and one lamp, the gold of the ticket and of whatever
// is chosen. What lies on the picture is dark in both themes, and so is the
// whole room once the video fills the screen.
//
// Gold doesn't read as text on a light page, and a darker one reads as brown. So
// --lamp only ever fills, under ink; words that are "on" use --lamp-text, which
// is ink in the light theme, over --lamp-wash. The room is laid out for three shapes, which watch_client_wasm.go
// also knows: wide (panel beside the video), upright phone (video on top, panel
// below) and immersive (full screen, or a phone on its side), where the
// controls lie over the video.
//
// Everything that moves is an opacity or a transform, and nothing blurs what is
// behind it, so a cheap phone keeps its frames for the video.

const (
	watchNarrow = "(max-width: 920px)"
	watchTouch  = "(pointer: coarse), (max-width: 920px)"
	watchRoomed = `[data-ec="watch-room"]`
	watchFull   = `[data-ec="watch-room"][data-immersive="yes"]`
	watchLite   = `html[data-perf="lite"] `
	watchInk    = "#16181C" // text on the ticket's gold
)

func watchG(selector, decls string) css.GlobalRule {
	return css.Global(css.LayerBaseState, selector, css.Decls(decls))
}

func watchGM(query, selector, decls string) css.GlobalRule {
	return css.GlobalMedia(css.LayerBaseState, query, selector, css.Decls(decls))
}

func watchFrames(name string, stops ...string) css.GlobalRule {
	at := make([]css.KeyframeStop, 0, len(stops)/2)
	for i := 0; i < len(stops); i += 2 {
		at = append(at, css.KeyframeStop{Offset: stops[i], Rules: []css.Rule{css.Decls(stops[i+1])}})
	}
	return css.Keyframes(name, at...)
}

var watchGlobals = []css.GlobalRule{
	// A sortable heading is a button with a size of its own (Widgets #351).
	watchG(`[data-ec="watch-admin"] th button`, "font-size: inherit"),
	watchGM(ds.BelowMD, `[data-ec="watch-library"] tbody td:not(:last-child)`, "display: none"),
	watchFrames("ec-watch-float",
		"0%", "opacity: 0; transform: translate3d(0, 12px, 0) scale(0.7)",
		"14%", "opacity: 1; transform: translate3d(var(--wx, 0px), -22px, 0) scale(1.06)",
		"80%", "opacity: 0.92; transform: translate3d(calc(var(--wx, 0px) * -0.7), -150px, 0) scale(1)",
		"100%", "opacity: 0; transform: translate3d(var(--wx, 0px), -210px, 0) scale(0.88)"),
	watchFrames("ec-watch-fade", "0%", "opacity: 0", "12%", "opacity: 1", "85%", "opacity: 1", "100%", "opacity: 0"),
	watchFrames("ec-watch-bubble",
		"0%", "opacity: 0; transform: translate3d(-12px, 0, 0)",
		"6%", "opacity: 1; transform: none",
		"92%", "opacity: 1; transform: none",
		"100%", "opacity: 0; transform: none"),
	watchFrames("ec-watch-breathe", "0%, 100%", "opacity: 1", "50%", "opacity: 0.35"),
	watchFrames("ec-watch-appear", "0%", "opacity: 0", "100%", "opacity: 1"),
	watchFrames("ec-watch-spin", "0%", "transform: rotate(0deg)", "100%", "transform: rotate(360deg)"),

	// The room is set in the system's sans. The picture has a theme of its own,
	// which would bring the site's serif back, so it is told again.
	watchG(watchRoomed+", "+watchRoomed+" [data-theme]", "--fw-font-body: system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif; --fw-text-lg: 1rem; --fw-text-base: 1rem; --fw-text-md: 0.9375rem; --fw-text-sm: 0.875rem; --fw-text-xs: 0.8125rem; --lamp: "+yellow+"; --lamp-text: var(--fw-fg); --lamp-wash: color-mix(in srgb, "+yellow+" 30%, transparent); --rail: color-mix(in srgb, var(--fw-fg) 22%, transparent); --rail-2: color-mix(in srgb, var(--fw-fg) 42%, transparent)"),
	watchG(watchRoomed+`[data-theme="dark"], `+watchRoomed+` [data-theme="dark"]`, "--lamp: var(--fw-amber-hi); --lamp-text: var(--fw-amber-hi); --lamp-wash: transparent"),

	// The mark is sized in em, and on phones this link has no text size.
	watchG(`a[data-ec="ws-return"] svg[data-glyph]`, "inline-size: 1.125rem; block-size: 1.125rem"),

	// ---------- The player's own elements ----------
	watchG(`[data-ec="watch-media-host"] video, [data-ec="watch-media-host"] iframe, [data-ec="watch-media-host"] > div`, "position: absolute; inset: 0; inline-size: 100%; block-size: 100%; border: 0; object-fit: contain; background: #000"),

	// Sliders: a thin line in a tall target, gold as far as it has got.
	watchG(watchRoomed+` input[type="range"]`, "--fill: linear-gradient(90deg, var(--rail) var(--from, 0%), var(--lamp) var(--from, 0%) var(--played, 0%), var(--rail-2) var(--played, 0%) max(var(--buffered, 0%), var(--played, 0%)), var(--rail) max(var(--buffered, 0%), var(--played, 0%))); outline: none; appearance: none; -webkit-appearance: none; box-sizing: border-box; inline-size: 100%; min-inline-size: 0; block-size: 2.75rem; margin: 0; background: transparent; cursor: pointer; touch-action: pan-y; border-radius: var(--fw-radius-sm)"),
	watchG(watchRoomed+` input[type="range"]::-webkit-slider-runnable-track`, "block-size: 0.3rem; border-radius: 99px; background: var(--fill)"),
	watchG(watchRoomed+` input[type="range"]::-moz-range-track`, "block-size: 0.3rem; border-radius: 99px; background: var(--fill)"),
	watchG(watchRoomed+` input[type="range"]::-webkit-slider-thumb`, "appearance: none; -webkit-appearance: none; inline-size: 1.05rem; block-size: 1.05rem; margin-block-start: -0.375rem; border: 0; border-radius: 50%; background: var(--fw-fg)"),
	watchG(watchRoomed+` input[type="range"]::-moz-range-thumb`, "inline-size: 1.05rem; block-size: 1.05rem; border: 0; border-radius: 50%; background: var(--fw-fg)"),
	watchG(watchRoomed+` input[type="range"]:focus-visible::-webkit-slider-thumb`, "outline: 2px solid var(--lamp-text); outline-offset: 3px"),
	watchG(watchRoomed+` input[type="range"]:focus-visible::-moz-range-thumb`, "outline: 2px solid var(--lamp-text); outline-offset: 3px"),
	watchG(watchRoomed+` input[type="range"]:disabled`, "cursor: default"),
	watchG(watchRoomed+` input[type="range"]:disabled::-webkit-slider-thumb`, "visibility: hidden"),
	watchG(watchRoomed+` input[type="range"]:disabled::-moz-range-thumb`, "visibility: hidden"),

	// The router moves the focus to the title on arrival, for screen readers.
	watchG(watchRoomed+` h1:focus`, "outline: none"),

	// The upload box takes the panel's type, not the site's display face, and
	// leaves out "No file chosen": the list below it says what is on its way.
	watchG(`[data-ec="watch-shelf"]`, "--fw-font-display: var(--fw-font-body); --fw-text-xl: 1rem"),
	watchG(`[data-ec="watch-shelf"] [data-compact]:not([data-over="true"]) > p[role="status"]`, "display: none"),

	watchG(`[data-look] > span`, "padding-inline: 0.3rem; background: var(--aa-pad)"),
	watchG(`[data-ec="watch-alert"]:empty, [data-ec="watch-status"]:empty, [data-ec="watch-typing"]:empty, [data-ec="watch-live"]:not([data-state])`, "display: none"),

	// ---------- Shapes ----------
	watchG(watchRoomed+`[data-panel="closed"] [data-ec="watch-side"]`, "display: none"),
	watchG(watchRoomed+`[data-panel="closed"] [data-ec="watch-grid"]`, "grid-template-columns: minmax(0, 1fr)"),

	// Between the phone and a wide desktop there is no room for words beside the icons.
	watchGM("(max-width: 1320px)", `[data-ec="watch-volume"]`, "display: none"),
	watchGM("(max-width: 1320px)", `[data-ec="watch-deck-row"] > button`, "flex-direction: column; gap: 0.15rem; padding: 0.35rem 0.55rem; font-size: 0.8125rem; line-height: 1.1; text-align: center"),

	// Upright phone.
	watchGM(watchNarrow, `[data-ec="watch-grid"]`, "grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr)"),
	watchGM(watchNarrow, `[data-ec="watch-console"]`, "padding: 0; overflow: visible; position: relative; z-index: 2"),
	watchGM(watchNarrow, `[data-ec="watch-console-box"]`, "inline-size: 100%; border: 0; border-radius: 0"),
	watchGM(watchNarrow, `[data-ec="watch-stage"]`, "max-block-size: calc(var(--watch-vvh, 100dvh) * 0.38); border-radius: 0"),
	watchGM(watchNarrow, `[data-ec="watch-deck"]`, "padding: 0 0.35rem 0.25rem"),
	// Each button starts as wide as its longest word, then they share the rest:
	// equal shares cut "Reproducir" in two. Very large text may still break.
	watchGM(watchNarrow, `[data-ec="watch-deck-row"]`, "gap: 0.15rem"),
	watchGM(watchNarrow, `[data-ec="watch-deck-row"] > span`, "display: none"),
	watchGM(watchNarrow, `[data-ec="watch-deck-row"] > button`, "flex: 1 1 min-content; min-block-size: 3.25rem; padding: 0.35rem 0.1rem; justify-content: start; font-size: 0.75rem; overflow-wrap: break-word"),
	watchGM(watchNarrow, `[data-ec="watch-side"]`, "border-inline-start: 0; border-block-start: var(--fw-border-width) solid var(--fw-border)"),
	watchGM(watchNarrow, `[data-ec="watch-settings"]`, "inset-block: calc(100% + 0.35rem) auto; inset-inline: 0.5rem; inline-size: auto; max-block-size: calc(var(--watch-vvh, 100dvh) * 0.45)"),
	watchGM(watchNarrow, `[data-ec="watch-reacts"]`, "display: flex; overflow-x: auto; overscroll-behavior-x: contain; scrollbar-width: none"),
	// With the keyboard up, what is left goes to the picture and the words.
	watchG(watchRoomed+`[data-kb="yes"] :is([data-ec="watch-deck"], [data-ec="watch-tabs"], [data-ec="watch-reacts"])`, "display: none"),
	watchG(watchRoomed+`[data-kb="yes"] [data-ec="watch-stage"]`, "max-block-size: calc(var(--watch-vvh, 100dvh) * 0.32)"),

	// Immersive: the video fills the screen and everything else lies on it.
	watchG(watchFull+` [data-ec="watch-bar"]`, "display: none"),
	watchG(watchFull+` [data-ec="watch-grid"]`, "grid-template-columns: minmax(0, 1fr) minmax(16rem, min(21rem, 42vw)); grid-template-rows: minmax(0, 1fr)"),
	watchG(watchFull+`[data-panel="closed"] [data-ec="watch-grid"]`, "grid-template-columns: minmax(0, 1fr)"),
	watchG(watchFull+` [data-ec="watch-console"]`, "padding: 0; position: relative"),
	watchG(watchFull+` [data-ec="watch-console-box"]`, "position: absolute; inset: 0; inline-size: auto; border: 0; border-radius: 0; background: #000"),
	watchG(watchFull+` [data-ec="watch-stage"]`, "position: absolute; inset: 0; block-size: auto; max-block-size: none; aspect-ratio: auto; border-radius: 0"),
	watchG(watchFull+` [data-ec="watch-deck"]`, "position: absolute; inset-inline: 0; inset-block-end: 0; z-index: 6; padding: 2.5rem max(0.75rem, env(safe-area-inset-right)) max(0.35rem, env(safe-area-inset-bottom)) max(0.75rem, env(safe-area-inset-left)); background: linear-gradient(transparent, rgb(0 0 0 / 0.55) 45%, rgb(0 0 0 / 0.85)); transition: opacity 160ms ease-out, visibility 160ms"),
	watchG(watchFull+` [data-ec="watch-settings"]`, "inset-block: auto calc(100% - 2rem); inset-inline: auto 0.75rem; inline-size: min(22rem, calc(100% - 1.5rem)); max-block-size: calc(var(--watch-vvh, 100dvh) - 9rem)"),
	watchG(watchFull+` [data-ec="watch-dock"]`, "display: flex"),
	watchG(watchFull+` [data-ec="watch-side-close"]`, "display: inline-flex"),
	watchG(watchFull+` :is([data-ec="watch-bubbles"], [data-ec="watch-notices"])`, "inset-block-start: 3.75rem"),
	// Messages over the video make room for what needs a press.
	watchG(watchRoomed+` [data-ec="watch-stage"]:has([data-ec="watch-notices"] button) [data-ec="watch-bubbles"]`, "inset-block-start: 4rem"),
	watchG(watchFull+` [data-ec="watch-stage"]:has([data-ec="watch-notices"] button) [data-ec="watch-bubbles"]`, "inset-block-start: 7rem"),
	// The panel is at its narrowest over a phone's video.
	watchG(watchFull+` [data-ec="watch-tabs"] [role="tab"]`, "gap: 0.2rem; padding-inline: 0.2rem; font-size: 0.875rem"),
	watchG(watchFull+` [data-ec="watch-video"]`, "grid-template-columns: 5rem minmax(0, 1fr); column-gap: 0.6rem"),
	watchG(watchFull+`:not([data-idle="yes"]) [data-ec="watch-cue"]`, "inset-block-end: max(var(--sub-pos, 7%), 7.75rem)"),
	watchG(watchFull+` [data-ec="watch-status"]`, "inset-block-end: 7.75rem"),
	watchG(watchFull+`[data-idle="yes"] [data-ec="watch-status"]`, "inset-block-end: 0.75rem"),
	watchG(watchFull+`[data-idle="yes"] :is([data-ec="watch-deck"], [data-ec="watch-dock"])`, "opacity: 0; visibility: hidden; pointer-events: none"),
	watchG(watchFull+`[data-idle="yes"] [data-ec="watch-shield"]`, "cursor: none"),
	// A phone on its side has no height to spare for the reactions in the panel.
	watchG(watchFull+` [data-ec="watch-side"] [data-ec="watch-reacts"]`, "display: none"),
	watchGM("(max-width: 700px) and (orientation: portrait)", watchFull+` [data-ec="watch-grid"]`, "grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) minmax(0, 1.2fr)"),
	watchGM("(max-width: 700px) and (orientation: portrait)", watchFull+`[data-panel="closed"] [data-ec="watch-grid"]`, "grid-template-rows: minmax(0, 1fr)"),

	// ---------- Fingers, lite, less motion ----------
	watchGM(watchTouch, `:is([data-ec="watch-room"], [data-ec="watch-lobby"], [data-ec="watch-admin"]) :is(button, input:not([type="checkbox"], [type="radio"]), select, a[href])`, "min-block-size: 2.75rem"),
	watchGM(watchTouch, `:is([data-ec="watch-lobby"], [data-ec="watch-settings"]) a[href]`, "display: inline-flex; align-items: center"),
	watchGM(watchTouch, `:is([data-ec="watch-room"], [data-ec="watch-lobby"], [data-ec="watch-admin"]) label:has(input)`, "min-block-size: 2.75rem"),
	watchGM(watchTouch, watchRoomed+` [data-ec="watch-reply"]`, "opacity: 0.75; min-inline-size: 2.75rem"),
	watchGM(watchTouch, watchRoomed+` [data-msg]`, "min-block-size: 2.75rem; padding-inline-end: 3rem; align-content: center"),
	watchG(watchRoomed+` [data-msg]:is(:hover, :focus-within) [data-ec="watch-reply"]`, "opacity: 1"),

	// Lite: nothing drifts, nothing is shaded, and no extra GPU compositor layers.
	// The subtitles keep their outline; without it they can't be read.
	watchG(watchLite+watchRoomed+` :not([data-color])`, "box-shadow: none !important; transition: none !important"),
	watchG(watchLite+`[data-ec="watch-float"]`, "animation-name: ec-watch-fade; animation-duration: 1.8s; will-change: auto"),
	watchG(watchLite+`[data-ec="watch-bubble"], `+watchLite+`[data-ec="watch-buffering"], `+watchLite+`[data-ec="watch-spinner"], `+watchLite+`[data-ec="watch-wait"], `+watchLite+`[data-state="reconnecting"] [data-ec="watch-live-dot"]`, "animation: none; will-change: auto"),
	watchG(`[data-state="reconnecting"] [data-ec="watch-live-dot"]`, "animation: ec-watch-breathe 1.6s ease-in-out infinite"),
	watchGM("(prefers-reduced-motion: reduce)", `[data-ec="watch-float"]`, "animation-name: ec-watch-fade; animation-duration: 1.8s"),
	watchGM("(prefers-reduced-motion: reduce)", `[data-ec="watch-bubble"], [data-ec="watch-wait"], [data-ec="watch-buffering"], [data-ec="watch-spinner"], [data-state="reconnecting"] *`, "animation: none"),
	watchGM("(prefers-reduced-motion: reduce)", `[data-ec="watch-deck"], [data-ec="watch-skip"]`, "transition: none"),
}

const watchFocusRing = "outline: 2px solid var(--lamp-text, var(--fw-blue)); outline-offset: 2px"

// watchBtn is a button of the room's own: dark, flat, and gold when on.
func watchBtn(decls string, rules ...css.Rule) *ds.Lazy {
	return typedSheet(append([]css.Rule{
		css.Decls("display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; margin: 0; border: 0; border-radius: var(--fw-radius-sm); background: transparent; color: var(--fw-fg); font: inherit; text-decoration: none; cursor: pointer; -webkit-tap-highlight-color: transparent; " + decls),
		css.FocusVisible(css.Decls(watchFocusRing)),
		css.Disabled(css.Decls("cursor: default; color: var(--fw-fg-soft)")),
	}, rules...)...)
}

// Safari knows box-decoration-break only by its prefixed name, and css.Decls
// doesn't know that one (Werks #294).
var watchCloneOld = css.RawDecl("-webkit-box-decoration-break", "clone")

var (
	watchHover   = css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-surface-hover)")))
	watchPressed = css.AttrSel(`[aria-pressed="true"]`, css.Decls("color: var(--lamp-text); background: var(--lamp-wash)"))
)

// The lobby and what the door shares with it.
var (
	watchPageShell = sheet("min-block-size: 100dvh; display: flex; flex-direction: column; background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body)")
	watchGuestView = sheet("display: grid; gap: clamp(2.5rem, 7vh, 4.5rem); padding-block: clamp(1.5rem, 9vh, 6rem) var(--fw-space-xl)")
	watchDoor      = sheet("display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 6fr); gap: clamp(1.5rem, 5vw, 4.5rem); align-items: center", "grid-template-columns: minmax(0, 1fr)")
	watchDisplay   = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.75rem, 6.5vw, 5rem); line-height: 1; text-wrap: balance")
	watchDoorLead  = sheet("margin: 0; max-inline-size: 26ch; font-size: var(--fw-text-lead); line-height: 1.4; color: var(--fw-fg-soft)", "max-inline-size: 34ch")
	watchOwnerView = sheet("display: grid; gap: clamp(2rem, 5vh, 3rem); padding-block: clamp(1.5rem, 5vh, 3rem) var(--fw-space-xl)")
	watchLobbyGrid = sheet("display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: clamp(2rem, 5vw, 4rem); align-items: start", "grid-template-columns: minmax(0, 1fr)")
	watchCreateBox = sheet("display: grid; gap: var(--fw-space-md); min-inline-size: 0")
	watchPair      = sheet("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr)); gap: var(--fw-space-md); align-items: start")

	watchStack        = sheet("display: grid; gap: var(--fw-space-md); min-inline-size: 0")
	watchRow          = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm)")
	watchZero         = sheet("margin: 0")
	watchQuiet        = sheet("margin: 0; color: var(--fw-fg-soft)")
	watchSmall        = sheet("margin: 0; font-size: var(--fw-text-xs); line-height: 1.4; color: var(--fw-fg-soft)")
	watchQuietLink    = typedSheet(css.Decls("color: var(--fw-fg); text-underline-offset: 0.25em; text-decoration-thickness: 1px"), css.FocusVisible(css.Decls(watchFocusRing)))
	watchErrLine      = sheet("margin: 0; padding-inline-start: var(--fw-space-sm); border-inline-start: 3px solid var(--fw-rose); color: var(--fw-fg)")
	watchSectionTitle = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: var(--fw-text-xl); line-height: 1.15")
	watchTicketTitle  = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: 1.875rem; line-height: 1.15")
	watchWaitRow      = sheet("display: flex; align-items: center; gap: var(--fw-space-sm)")
	watchWaitDot      = sheet("flex: none; inline-size: 0.75rem; block-size: 0.75rem; border-radius: 50%; background: " + yellow + "; animation: ec-watch-breathe 2.4s ease-in-out infinite")
	watchIconBox      = sheet("flex: none; display: inline-block; inline-size: 1.375em; block-size: 1.375em; line-height: 0; fill: none; stroke: currentColor; stroke-width: 1.75; stroke-linecap: round; stroke-linejoin: round")

	// The ticket. Its stub tears off along the dashes, with a bite out of the
	// card at either end of them.
	watchTicketBox  = sheet("position: relative; display: grid; grid-template-columns: minmax(0, 1fr) 7.5rem; min-inline-size: 0; border-radius: var(--fw-radius-md); overflow: hidden", "grid-template-columns: minmax(0, 1fr)")
	watchTicketMain = sheet("min-inline-size: 0; padding: clamp(1.25rem, 3vw, 2.25rem); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-inline-end: 0; border-start-start-radius: inherit; border-end-start-radius: inherit",
		"order: 2; border-block-start: 0; border-inline-end: var(--fw-border-width) solid var(--fw-border-strong); border-radius: 0 0 var(--fw-radius-md) var(--fw-radius-md)")
	watchTicketStub = typedSheet(
		css.Decls("position: relative; display: flex; flex-direction: column; align-items: center; justify-content: space-between; gap: var(--fw-space-sm); padding: 1.25rem 0.5rem; min-inline-size: 0; background: "+yellow+"; color: "+watchInk+"; border-inline-start: 2px dashed "+watchInk),
		css.Before(css.Decls(`content: ""; position: absolute; inset-block-start: -0.7rem; inset-inline-start: -0.7rem; inline-size: 1.4rem; block-size: 1.4rem; border-radius: 50%; background: var(--fw-bg)`)),
		css.After(css.Decls(`content: ""; position: absolute; inset-block-end: -0.7rem; inset-inline-start: -0.7rem; inline-size: 1.4rem; block-size: 1.4rem; border-radius: 50%; background: var(--fw-bg)`)),
		css.Media(ds.BelowMD,
			css.Decls("order: 1; flex-direction: row; align-items: baseline; justify-content: start; padding: 0.85rem 1.25rem; border-inline-start: 0; border-block-end: 2px dashed "+watchInk),
			css.Before(css.Decls("inset-block: auto -0.75rem")),
			css.After(css.Decls("inset-block: auto -0.75rem; inset-inline: auto -0.7rem")),
		),
	)
	watchStubLabel = sheet("font-size: var(--fw-text-sm); font-weight: 600")
	watchStubCode  = typedSheet(
		css.Decls("flex: 1; writing-mode: vertical-rl; transform: rotate(180deg); display: flex; align-items: center; justify-content: center; max-block-size: 24rem; font-family: var(--fw-font-display); font-size: 2.75rem; line-height: 1; overflow-wrap: anywhere"),
		css.AttrSel(`[data-size="long"]`, css.Decls("font-size: 1.875rem")),
		css.AttrSel(`[data-size="xl"]`, css.Decls("font-family: ui-monospace, Menlo, Consolas, monospace; font-size: 1.05rem")),
		css.Media(ds.BelowMD, css.Decls("writing-mode: horizontal-tb; transform: none; justify-content: start; min-inline-size: 0; font-size: 1.75rem"),
			css.AttrSel(`[data-size="long"]`, css.Decls("font-size: 1.375rem"))),
	)

	// Rooms to go back to.
	watchRoomGrid = sheet("list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr)); gap: var(--fw-space-md)")
	watchRoomCard = sheet("display: grid; align-content: space-between; gap: var(--fw-space-md); min-inline-size: 0; padding: var(--fw-space-md); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md)")
	watchRoomHead = sheet("display: grid; gap: var(--fw-space-2xs); min-inline-size: 0; overflow-wrap: anywhere")
	watchRoomCode = sheet("margin: 0; font-family: var(--fw-font-body); font-size: var(--fw-text-lg); font-weight: 600; line-height: 1.2; overflow: hidden; text-overflow: ellipsis; white-space: nowrap")
)

// The room. It is set in the system's sans, which runs larger than the site's
// serif, so its text sizes are a step smaller. Fields stay at 16px: below that
// an iPhone zooms the page when one gets the focus.
var (
	watchShell = sheet("position: fixed; inset-inline: 0; inset-block-start: var(--watch-vvtop, 0px); block-size: var(--watch-vvh, 100dvh); display: flex; flex-direction: column; overflow: hidden; background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); font-size: 1rem; line-height: 1.45")
	watchBody  = sheet("flex: 1; min-block-size: 0; min-inline-size: 0; display: grid; grid-template: minmax(0, 1fr) / minmax(0, 1fr)")

	watchBar        = sheet("flex: none; display: flex; align-items: center; gap: 0.25rem; min-block-size: 3.5rem; box-sizing: border-box; padding-inline: 0.5rem; background: var(--fw-surface); border-block-end: var(--fw-border-width) solid var(--fw-border)")
	watchBarBtn     = watchBtn("flex: none; position: relative; gap: 0.45rem; min-inline-size: 2.75rem; min-block-size: 2.75rem; padding-inline: 0.6rem; font-size: 0.9375rem; white-space: nowrap", watchHover, watchPressed)
	watchBarTitle   = sheet("flex: 0 1 auto; min-inline-size: 0; padding-inline: 0.35rem")
	watchBarName    = sheet("margin: 0; font-family: var(--fw-font-body); font-size: 1rem; font-weight: 600; line-height: 1.25; overflow: hidden; text-overflow: ellipsis; white-space: nowrap")
	watchBarCode    = sheet("margin: 0; font-size: 0.8125rem; line-height: 1.25; color: var(--fw-fg-soft); overflow: hidden; text-overflow: ellipsis; white-space: nowrap")
	watchBarGap     = sheet("flex: 1")
	watchWideOnly   = sheet("display: inline", "display: none")
	watchWideFlex   = sheet("--wide: 1", "display: none !important")
	watchNarrowOnly = sheet("display: none", "display: block")
	watchLiveBox    = sheet("flex: none; display: inline-flex; align-items: center")
	watchLive       = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: center; gap: 0.4rem; padding-inline: 0.5rem; font-size: 0.875rem; color: var(--fw-fg-soft); --dot: var(--fw-rose)"),
		css.AttrSel(`[data-state="live"]`, css.Decls("--dot: var(--fw-emerald)")),
		css.AttrSel(`[data-state="reconnecting"]`, css.Decls("--dot: var(--lamp)")))
	watchLiveBtn = watchBtn("flex: none; gap: 0.4rem; min-block-size: 2.25rem; padding-inline: 0.65rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: 99px; font-size: 0.875rem; color: var(--fw-fg); --dot: var(--fw-rose)",
		watchHover,
		css.AttrSel(`[data-state="reconnecting"]`, css.Decls("--dot: var(--lamp)")))
	watchLiveDot  = sheet("inline-size: 0.55rem; block-size: 0.55rem; border-radius: 50%; background: var(--dot)")
	watchLiveText = sheet("display: inline")
	watchBadge    = sheet("flex: none; box-sizing: border-box; min-inline-size: 1.25rem; block-size: 1.25rem; padding-inline: 0.35rem; border-radius: 99px; background: var(--lamp); color: " + watchInk + "; font-size: 0.8125rem; font-weight: 700; line-height: 1.25rem; text-align: center")

	watchDoorWrap = sheet("display: grid; grid-template-columns: minmax(0, 34rem); place-content: center; padding: 1.25rem; overflow: auto; --fw-surface: var(--fw-surface-elev)")

	watchGrid     = sheet("display: grid; grid-template-columns: minmax(0, 1fr) 23.5rem; grid-template-rows: minmax(0, 1fr); min-block-size: 0; min-inline-size: 0")
	watchStageCol = sheet("display: grid; place-items: center; min-inline-size: 0; min-block-size: 0; padding: 1rem")
	// As wide as leaves the height for the bar, the timeline and the buttons.
	watchConsole   = sheet("position: relative; inline-size: min(100%, calc((var(--watch-vvh, 100dvh) - 13rem) * 16 / 9)); min-inline-size: 0; background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-md)")
	watchStage     = sheet("position: relative; inline-size: 100%; aspect-ratio: 16 / 9; overflow: hidden; background: #000; container-type: inline-size; border-start-start-radius: inherit; border-start-end-radius: inherit; contain: layout paint")
	watchMediaHost = sheet("position: absolute; inset: 0; background: #000")
	watchShield    = sheet("position: absolute; inset: 0; z-index: 1; -webkit-tap-highlight-color: transparent; touch-action: manipulation; user-select: none")
	watchEmpty     = sheet("position: absolute; inset: 0; z-index: 4; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 0.75rem; padding: 1rem; text-align: center; background: #000; color: var(--fw-fg)")

	watchCueLayer = sheet("position: absolute; inset-inline: 4%; inset-block-end: var(--sub-pos, 7%); z-index: 2; pointer-events: none; text-align: center; contain: layout style")
	// Sized by the picture, within what can be read on a phone and what looks
	// right on a television.
	//
	// It is drawn twice, one on the other: the plate behind, as wide as each line
	// and no wider, then the words. The plate is solid and faded as a whole, or
	// it would show a darker band wherever two lines of it overlap.
	watchCueText  = sheet("display: grid; isolation: isolate; font-family: var(--sub-font); font-weight: var(--sub-weight); font-size: clamp(calc(0.95rem * var(--sub-scale, 1)), calc(2.7cqi * var(--sub-scale, 1)), calc(2.75rem * var(--sub-scale, 1))); line-height: 1.3; white-space: pre-line; text-wrap: balance")
	watchCuePart  = sheet("grid-area: 1 / 1; min-inline-size: 0")
	watchCuePlate = typedSheet(css.Decls("padding: 0.12em 0.45em; border-radius: 0.2em; box-decoration-break: clone; background: var(--sub-bg); color: transparent"), watchCloneOld)
	watchCueWords = typedSheet(css.Decls("padding: 0.12em 0.45em; box-decoration-break: clone; color: var(--sub-color); text-shadow: var(--sub-shadow)"), watchCloneOld)
	watchCueBack  = sheet("opacity: var(--sub-bg-opacity)")
	watchCueFront = sheet("z-index: 1; opacity: var(--sub-opacity)") // the faded plate would paint over it

	watchFloatLayer = sheet("position: absolute; inset: 0; z-index: 3; overflow: hidden; pointer-events: none; contain: strict")
	watchFloat      = sheet("position: absolute; inset-block-end: 14%; inset-inline-start: var(--wleft, 50%); display: grid; justify-items: center; will-change: transform, opacity; animation: ec-watch-float 2.6s ease-out both")
	watchFloatEmoji = sheet("font-size: 2.1rem; line-height: 1.1")
	watchFloatName  = sheet("max-inline-size: 8rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-inline: 0.4rem; border-radius: 99px; background: rgb(0 0 0 / 0.7); color: #fff; font-size: 0.75rem")
	watchBubbles    = sheet("position: absolute; inset-block-start: 0.75rem; inset-inline-start: 0.75rem; z-index: 4; display: grid; justify-items: start; gap: 0.35rem; max-inline-size: min(22rem, 72%)")
	watchBubble     = watchBtn("display: block; max-inline-size: 100%; min-block-size: 2.75rem; padding: 0.4rem 0.75rem; border-radius: 0.9rem 0.9rem 0.9rem 0.2rem; background: rgb(12 16 20 / 0.86); color: #fff; font-size: 0.9375rem; line-height: 1.35; text-align: start; animation: ec-watch-bubble 6s ease-out both")
	watchBubbleText = sheet("display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; overflow-wrap: anywhere")

	watchDock       = sheet("position: absolute; inset-inline: max(0.5rem, env(safe-area-inset-left)) max(0.5rem, env(safe-area-inset-right)); inset-block-start: max(0.5rem, env(safe-area-inset-top)); z-index: 5; display: none; align-items: start; justify-content: space-between; gap: 0.5rem; pointer-events: none; transition: opacity 160ms ease-out, visibility 160ms")
	watchDockReacts = sheet("display: flex; min-inline-size: 0; overflow-x: auto; scrollbar-width: none; border-radius: 99px; background: rgb(12 16 20 / 0.72); pointer-events: auto")
	watchDockBtn    = watchBtn("flex: none; gap: 0.45rem; min-block-size: 2.75rem; padding-inline: 0.9rem; border-radius: 99px; background: rgb(12 16 20 / 0.72); color: #fff; font-size: 0.9375rem; pointer-events: auto")

	watchTopNotices = sheet("position: absolute; inset-inline: 0; inset-block-start: 0.75rem; z-index: 5; display: grid; justify-items: center; gap: 0.4rem; pointer-events: none")
	watchConnPill   = watchBtn("gap: 0.45rem; max-inline-size: 90%; min-block-size: 2.25rem; padding: 0.25rem 0.9rem; border-radius: 99px; background: rgb(12 16 20 / 0.86); color: #fff; font-size: 0.875rem; font-weight: 600; pointer-events: auto; --dot: var(--fw-rose)",
		css.AttrSel(`[data-state="reconnecting"]`, css.Decls("--dot: var(--lamp)")))
	watchPill     = watchBtn("gap: 0.5rem; max-inline-size: 90%; min-block-size: 2.75rem; padding: 0.3rem 1rem; border-radius: 99px; background: var(--lamp); color: " + watchInk + "; font-size: 0.9375rem; font-weight: 600; pointer-events: auto")
	watchBufLayer = sheet("position: absolute; inset: 0; z-index: 4; display: grid; place-items: center; padding: 1rem; pointer-events: none; animation: ec-watch-appear 180ms ease-out both")
	watchBufCard  = sheet("display: grid; justify-items: center; gap: 0.35rem; max-inline-size: min(24rem, 90%); padding: 0.75rem 1.15rem; border-radius: var(--fw-radius-md); background: rgb(12 16 20 / 0.84); color: #fff; text-align: center")
	watchBufRow   = sheet("display: inline-flex; align-items: center; gap: 0.6rem; font-size: 0.9875rem; font-weight: 600")
	watchSpinner  = sheet("flex: none; box-sizing: border-box; inline-size: 1.05rem; block-size: 1.05rem; border: 2px solid rgb(255 255 255 / 0.28); border-top-color: var(--lamp); border-radius: 50%; will-change: transform; animation: ec-watch-spin 0.8s linear infinite")
	watchBufHint  = sheet("margin: 0; font-size: 0.8125rem; line-height: 1.35; color: rgb(255 255 255 / 0.78)")
	watchSkipCue  = typedSheet(css.Decls("position: absolute; inset-block-start: 50%; transform: translateY(-50%); z-index: 4; display: inline-flex; align-items: center; gap: 0.35rem; padding: 0.45rem 0.9rem; border-radius: 99px; background: rgb(12 16 20 / 0.8); color: #fff; font-size: 1.0625rem; font-weight: 600; font-variant-numeric: tabular-nums; pointer-events: none; opacity: 0; visibility: hidden; transition: opacity 160ms ease-out, visibility 160ms"),
		css.AttrSel(`[data-side="back"]`, css.Decls("inset-inline-start: 7%")),
		css.AttrSel(`[data-side="forward"]`, css.Decls("inset-inline-end: 7%")),
		css.AttrSel(`[data-on="yes"]`, css.Decls("opacity: 1; visibility: visible")))
	watchCenter     = watchBtn("position: absolute; inset: 0; z-index: 4; flex-direction: column; gap: 0.6rem; padding: 1rem; border-radius: 0; background: rgb(0 0 0 / 0.55); color: #fff; font-size: 1.0625rem; font-weight: 600")
	watchStatusLine = typedSheet(css.Decls("position: absolute; inset-inline-start: 0.75rem; inset-block-end: 0.75rem; z-index: 3; max-inline-size: 80%; margin: 0; padding: 0.2rem 0.7rem; border-radius: 99px; background: rgb(12 16 20 / 0.8); color: #fff; font-size: 0.875rem; pointer-events: none"))

	watchDeck     = sheet("position: relative; padding: 0 0.75rem 0.5rem; min-inline-size: 0; contain: layout style")
	watchDeckErr  = sheet("margin: 0.5rem 0 0; padding-inline-start: 0.6rem; border-inline-start: 3px solid var(--fw-rose); font-size: 0.9375rem")
	watchTimeline = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 0.65rem; padding-inline: 0.25rem; font-size: 0.875rem; font-variant-numeric: tabular-nums; color: var(--fw-fg-soft)")
	watchDeckRow  = sheet("display: flex; align-items: stretch; gap: 0.25rem; min-inline-size: 0")
	watchDeckGap  = sheet("flex: 1")
	watchCtl      = watchBtn("gap: 0.5rem; min-inline-size: 0; min-block-size: 2.75rem; padding-inline: 0.75rem; font-size: 0.9375rem; line-height: 1.15", watchHover, watchPressed,
		css.AttrSel(`[aria-expanded="true"]`, css.Decls("color: var(--lamp-text); background: var(--lamp-wash)")),
		css.AttrSel(`[data-on="true"]`, css.Decls("color: var(--lamp-text); background: var(--lamp-wash)")))
	watchPrimary = watchBtn("gap: 0.5rem; min-inline-size: 0; min-block-size: 2.75rem; padding-inline: 1.1rem; background: var(--lamp); color: "+watchInk+"; font-size: 0.9375rem; font-weight: 600; line-height: 1.15",
		css.Disabled(css.Decls("background: var(--rail); color: var(--fw-fg)")))
	watchVolume         = sheet("inline-size: 6rem; display: flex; align-items: center")
	watchSettings       = sheet("position: absolute; inset-block-end: calc(100% + 0.5rem); inset-inline-end: 0.75rem; z-index: 8; box-sizing: border-box; inline-size: min(23rem, calc(100% - 1.5rem)); max-block-size: calc(var(--watch-vvh, 100dvh) - 15rem); overflow-y: auto; overscroll-behavior: contain; display: grid; gap: 1.1rem; padding: 1.1rem; background: var(--fw-surface-elev); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); box-shadow: 0 1rem 2.5rem rgb(0 0 0 / 0.5)")
	watchSettingsVolume = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 1rem")
	watchField          = sheet("display: grid; gap: 0.4rem; min-inline-size: 0")
	watchLabel          = sheet("font-size: 0.9375rem; font-weight: 600")
)

// The panel.
var (
	watchSide     = sheet("display: flex; flex-direction: column; min-block-size: 0; min-inline-size: 0; background: var(--fw-surface); border-inline-start: var(--fw-border-width) solid var(--fw-border); contain: layout style")
	watchTabBar   = sheet("flex: none; display: flex; border-block-end: var(--fw-border-width) solid var(--fw-border)")
	watchTabList  = sheet("flex: 1; display: flex; min-inline-size: 0")
	watchTab      = watchBtn("flex: 1 1 auto; gap: 0.35rem; min-block-size: 2.9rem; padding-inline: 0.4rem; border-radius: 0; color: var(--fw-fg-soft); font-size: 0.9375rem; box-shadow: inset 0 -3px 0 -1px transparent", css.FocusVisible(css.Decls("outline-offset: -3px")), css.AttrSel(`[aria-selected="true"]`, css.Decls("color: var(--fw-fg); font-weight: 600; background: linear-gradient(var(--lamp), var(--lamp)) no-repeat bottom / 100% 2px")))
	watchTabClose = watchBtn("display: none; flex: none; inline-size: 2.75rem; min-block-size: 2.75rem")
	watchPanel    = sheet("flex: 1; min-block-size: 0; display: flex; flex-direction: column")
	watchScroll   = typedSheet(css.Decls("flex: 1; min-block-size: 0; overflow-y: auto; overscroll-behavior: contain; display: grid; align-content: start; gap: 1.5rem; padding: 1rem"), css.FocusVisible(css.Decls("outline: 2px solid var(--lamp-text); outline-offset: -2px")))

	watchBlock      = sheet("display: grid; gap: 0.75rem; min-inline-size: 0")
	watchBlockTitle = sheet("margin: 0; font-family: var(--fw-font-body); font-size: 1rem; font-weight: 600; line-height: 1.3")
	watchList       = sheet("list-style: none; margin: 0; padding: 0; display: grid; gap: 0.25rem; min-inline-size: 0")

	watchChat       = sheet("flex: 1; min-block-size: 0; display: flex; flex-direction: column")
	watchChatScroll = typedSheet(css.Decls("flex: 1; min-block-size: 0; overflow-y: auto; overscroll-behavior: contain; display: flex; flex-direction: column-reverse; padding: 0.5rem 0.4rem; contain: layout style paint"), css.FocusVisible(css.Decls("outline: 2px solid var(--lamp-text); outline-offset: -2px")))
	watchChatInner  = sheet("display: flex; flex-direction: column; min-inline-size: 0")
	watchChatFoot   = sheet("position: relative; flex: none; display: grid; gap: 0.25rem; padding: 0 0.5rem 0.5rem; border-block-start: var(--fw-border-width) solid var(--fw-border)")
	watchMsg        = typedSheet(
		css.Decls("position: relative; margin-block-start: 0.45rem; padding: 0.15rem 2.6rem 0.15rem 0.6rem; border-inline-start: 3px solid transparent; border-radius: var(--fw-radius-sm); font-size: 0.9875rem; line-height: 1.4; overflow-wrap: anywhere; contain: layout style"),
		css.AttrSel(`[data-follows="yes"]`, css.Decls("margin-block-start: 0")),
		css.AttrSel(`[data-mine="yes"]`, css.Decls("background: color-mix(in srgb, var(--fw-cobalt) 18%, transparent)")),
		css.AttrSel(`[data-named="yes"]`, css.Decls("border-inline-start-color: var(--lamp); background: var(--fw-surface-hover)")),
		css.AttrSel(`[data-flash]`, css.Decls("outline: 2px solid var(--lamp-text)")),
	)
	watchMsgHead  = sheet("display: flex; align-items: baseline; gap: 0.5rem; margin: 0; min-inline-size: 0")
	watchAuthor   = sheet("font-weight: 600; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap")
	watchMsgTime  = sheet("flex: none; font-size: 0.8125rem; color: var(--fw-fg-soft)")
	watchMsgText  = sheet("min-inline-size: 0")
	watchMention  = sheet("padding-inline: 0.15em; border-radius: 0.2em; background: var(--lamp-wash); color: var(--lamp-text); font-weight: 600")
	watchQuote    = watchBtn("justify-content: start; gap: 0.35rem; max-inline-size: 100%; min-block-size: 1.75rem; padding: 0; color: var(--fw-fg-soft); font-size: 0.875rem; text-align: start")
	watchClipLine = sheet("min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap")
	watchSpoiler  = watchBtn("gap: 0.45rem; min-block-size: 2rem; padding: 0.2rem 0.7rem; border: 1px dashed var(--fw-border-strong); font-size: 0.9375rem; text-align: start", watchHover)
	watchStamp    = watchBtn("min-block-size: 1.6rem; margin-inline-end: 0.45rem; padding-inline: 0.45rem; background: var(--rail); font-size: 0.875rem; font-variant-numeric: tabular-nums; vertical-align: baseline")
	watchReplyBtn = watchBtn("position: absolute; inset-block-start: 0; inset-inline-end: 0; min-inline-size: 2.25rem; min-block-size: 1.75rem; color: var(--fw-fg-soft); opacity: 0", css.FocusVisible(css.Decls("opacity: 1")))
	watchNewPill  = watchBtn("position: absolute; inset-block-end: calc(100% + 0.5rem); inset-inline-start: 50%; transform: translateX(-50%); min-block-size: 2.75rem; padding-inline: 1.1rem; border-radius: 99px; background: var(--lamp); color: " + watchInk + "; font-size: 0.9375rem; font-weight: 600")
	watchTyping   = typedSheet(css.Decls("margin: 0; padding-block-start: 0.3rem; font-size: 0.875rem; color: var(--fw-fg-soft); overflow: hidden; text-overflow: ellipsis; white-space: nowrap"))
	watchReacts   = sheet("display: grid; grid-template-columns: repeat(8, minmax(0, 1fr)); padding-block-start: 0.25rem")
	watchReact    = watchBtn("flex: none; min-inline-size: 2.75rem; min-block-size: 2.5rem; padding: 0; font-size: 1.375rem; line-height: 1", watchHover, css.Decls("touch-action: manipulation"))

	watchComposer = sheet("display: grid; gap: 0.35rem; min-inline-size: 0")
	watchCompRow  = sheet("display: flex; align-items: center; gap: 0.15rem; min-inline-size: 0")
	watchInput    = typedSheet(css.Decls("flex: 1; min-inline-size: 0; box-sizing: border-box; min-block-size: 2.75rem; padding-inline: 0.8rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); background: var(--fw-bg); color: var(--fw-fg); font: inherit; font-size: 1rem"), css.FocusVisible(css.Decls("outline: 2px solid var(--lamp-text); outline-offset: -1px")))
	watchCompBtn  = watchBtn("flex: none; min-inline-size: 2.75rem; min-block-size: 2.75rem; padding: 0; color: var(--fw-fg-soft)", watchHover, watchPressed)
	watchSend     = watchBtn("flex: none; min-inline-size: 2.75rem; min-block-size: 2.75rem; padding: 0; margin-inline-start: 0.15rem; background: var(--lamp); color: " + watchInk)
	watchReplying = sheet("display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding-inline-start: 0.6rem; border-inline-start: 3px solid var(--lamp); font-size: 0.9375rem; color: var(--fw-fg-soft)")
	watchSuggest  = sheet("display: flex; flex-wrap: wrap; gap: 0.35rem")
	watchChips    = sheet("display: flex; flex-wrap: wrap; gap: 0.4rem")
	watchChip     = watchBtn("min-block-size: 2.75rem; padding: 0.25rem 0.85rem; border: var(--fw-border-width) solid var(--fw-border-strong); font-size: 0.9375rem; text-align: start", watchHover, css.AttrSel(`[aria-pressed="true"]`, css.Decls("border-color: var(--lamp); background: var(--lamp-wash); color: var(--lamp-text); font-weight: 600")))

	watchInviteBox  = sheet("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.75rem; padding-block-end: 1.1rem; border-block-end: 2px dashed var(--fw-border-strong)")
	watchInviteCode = sheet("margin: 0; font-size: 1.25rem; font-weight: 600; line-height: 1.25; overflow-wrap: anywhere; user-select: all")
	watchPerson     = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: 0.35rem 0.6rem; min-block-size: 2.75rem; min-inline-size: 0")
	watchPersonName = sheet("flex: 1 1 8rem; display: grid; min-inline-size: 0; line-height: 1.3; overflow-wrap: anywhere")
	watchPersonActs = sheet("flex: 1 0 100%; display: flex; flex-wrap: wrap; gap: 0.5rem; padding-inline-start: 1.2rem")
	watchOnline     = typedSheet(css.Decls("flex: none; box-sizing: border-box; inline-size: 0.6rem; block-size: 0.6rem; border-radius: 50%; border: 2px solid var(--fw-fg-soft)"), css.AttrSel(`[data-on="yes"]`, css.Decls("border-color: var(--fw-emerald); background: var(--fw-emerald)")))
	watchHostTag    = sheet("flex: none; padding-inline: 0.4rem; border-radius: var(--fw-radius-sm); background: var(--lamp-wash); color: var(--lamp-text); font-size: 0.9375rem; font-weight: 600")
	watchPinRow     = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: end; gap: 0.5rem")

	watchQuota      = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 0.75rem")
	watchUploadRow  = sheet("display: grid; gap: 0.25rem; padding-block: 0.5rem; overflow-wrap: anywhere")
	watchVideo      = typedSheet(css.Decls("display: grid; grid-template-columns: 7.5rem minmax(0, 1fr); gap: 0.35rem 0.85rem; align-items: start; padding-block: 0.85rem; border-block-end: var(--fw-border-width) solid var(--fw-border); contain: layout style; content-visibility: auto; contain-intrinsic-size: auto 7rem"))
	watchPoster     = sheet("position: relative; grid-row: span 2; display: grid; place-items: center; aspect-ratio: 16 / 9; overflow: hidden; border-radius: var(--fw-radius-sm); background: #000; color: var(--fw-fg-soft); font-size: 1.25rem")
	watchPosterImg  = sheet("position: absolute; inset: 0; inline-size: 100%; block-size: 100%; object-fit: cover")
	watchBookmark   = sheet("position: absolute; inset-inline: 0; inset-block-end: 0; block-size: 4px; background: linear-gradient(90deg, var(--lamp) var(--seen, 0%), rgb(0 0 0 / 0.6) var(--seen, 0%))")
	watchVideoText  = sheet("display: grid; gap: 0.15rem; min-inline-size: 0")
	watchVideoTitle = sheet("margin: 0; font-family: var(--fw-font-body); font-size: 1rem; font-weight: 600; line-height: 1.3; overflow-wrap: anywhere")
	watchVideoActs  = sheet("display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; min-block-size: 2.75rem")
	watchVideoMore  = sheet("grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 0.5rem")
	watchMoreNote   = sheet("flex-basis: 100%; margin: 0; font-size: 0.875rem; line-height: 1.4")
	watchNow        = sheet("padding-inline: 0.4rem; margin-inline-start: -0.4rem; border-radius: var(--fw-radius-sm); background: var(--lamp-wash); color: var(--lamp-text); font-size: 0.9375rem; font-weight: 600")
	watchWarn       = sheet("margin: 0; font-size: 0.875rem; line-height: 1.4")

	watchPresets   = sheet("display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 0.4rem")
	watchPreset    = watchBtn("flex-direction: column; justify-content: start; gap: 0.35rem; min-inline-size: 0; padding: 0.3rem 0.1rem; font-size: 0.8125rem; line-height: 1.2; text-align: center", css.AttrSel(`[aria-pressed="true"]`, css.Decls("color: var(--lamp-text); font-weight: 600; outline: 2px solid var(--lamp)")))
	watchPresetArt = typedSheet(
		css.Decls("inline-size: 100%; box-sizing: border-box; display: grid; place-items: center; block-size: 2.75rem; border-radius: var(--fw-radius-sm); background: linear-gradient(160deg, #56707f, #26323a); color: #fff; font-family: system-ui, sans-serif; font-size: 1.05rem; line-height: 1.35; font-weight: 500; --aa-pad: rgb(0 0 0 / 0.6)"),
		css.AttrSel(`[data-look="cinema"]`, css.Decls("--aa-pad: transparent; color: #ffe14d; font-weight: 700; text-shadow: 0 0 3px #000, 1px 1px 0 #000, -1px -1px 0 #000")),
		css.AttrSel(`[data-look="contrast"]`, css.Decls("--aa-pad: #000; font-weight: 700")),
		css.AttrSel(`[data-look="large"]`, css.Decls("--aa-pad: rgb(0 0 0 / 0.72); font-size: 1.6rem; font-weight: 700")),
		css.AttrSel(`[data-look="minimal"]`, css.Decls("--aa-pad: transparent; font-size: 0.95rem; text-shadow: 0 0 3px #000, 1px 1px 0 #000")),
	)
	watchSliderHead = sheet("display: flex; align-items: baseline; justify-content: space-between; gap: 0.75rem; margin-block-end: -0.6rem; font-size: 0.9375rem; font-variant-numeric: tabular-nums")
	watchDelay      = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 0.5rem")
	watchDelayOut   = sheet("text-align: center; font-size: 1.0625rem; font-weight: 600; font-variant-numeric: tabular-nums")
	watchStep       = watchBtn("min-inline-size: 3.25rem; min-block-size: 2.75rem; border: var(--fw-border-width) solid var(--fw-border-strong); font-size: 1.375rem; line-height: 1", watchHover)
	watchSwatch     = typedSheet(
		css.Decls("inline-size: 2.75rem; block-size: 2.75rem; padding: 0; border: 0.45rem solid transparent; border-radius: 50%; background: var(--swatch) padding-box; box-shadow: inset 0 0 0 1px var(--fw-border-strong); cursor: pointer"),
		css.AttrSel(`[data-color="colorWhite"]`, css.Decls("--swatch: #ffffff")),
		css.AttrSel(`[data-color="colorYellow"]`, css.Decls("--swatch: #ffe14d")),
		css.AttrSel(`[data-color="colorCyan"]`, css.Decls("--swatch: #8fe8ff")),
		css.AttrSel(`[data-color="colorGreen"]`, css.Decls("--swatch: #9df5a5")),
		css.AttrSel(`[data-color="colorGrey"]`, css.Decls("--swatch: #c9ced6")),
		css.AttrSel(`[aria-pressed="true"]`, css.Decls("outline: 2px solid var(--lamp-text); outline-offset: -2px")),
		css.FocusVisible(css.Decls("outline: 3px solid var(--fw-fg); outline-offset: 0")),
	)
	// Toasts hang outside the room too.
	watchToastType   = sheet("font-family: system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif; overflow-wrap: anywhere")
	watchDetailsFoot = sheet("display: grid; justify-items: start; gap: var(--fw-space-sm); padding-block-start: var(--fw-space-md); border-block-start: 1px solid color-mix(in srgb, var(--fw-fg) 22%, transparent)")
	// The dialog hangs outside the room, so it brings the room's type along.
	watchDetails = sheet("display: grid; gap: var(--fw-space-md); min-inline-size: 0; font-family: system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif; font-size: 1rem; line-height: 1.55; --fw-text-xs: 0.8125rem; --fw-text-sm: 0.875rem; --fw-font-body: system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif")
	watchFacts   = sheet("margin: 0; font-size: 0.9375rem; line-height: 1.4; color: var(--fw-fg-soft)")
	watchCast    = sheet("list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(10rem, 1fr)); gap: 0.6rem 1rem")
)

// Watch Admin.
var (
	watchAdminGrid   = sheet("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: var(--fw-space-lg)")
	watchAdminBox    = sheet("display: grid; align-content: start; gap: var(--fw-space-md); min-inline-size: 0")
	watchAdminHead   = sheet("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-sm)")
	watchAdminLock   = sheet("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-sm) var(--fw-space-lg); padding: var(--fw-space-md); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md)")
	watchAdminCell   = sheet("display: grid; gap: var(--fw-space-2xs); min-inline-size: 0; overflow-wrap: anywhere")
	watchAdminPeople = sheet("list-style: none; margin: 0; padding: 0; display: grid; gap: var(--fw-space-2xs)")
	// As a list item it keeps its arrow.
	watchAdminRemoved = typedSheet(css.Decls("display: list-item; inline-size: fit-content; padding-block: var(--fw-space-2xs); font-size: var(--fw-text-sm); color: var(--fw-fg-soft); cursor: pointer"), ds.FocusRing, css.Media(ds.Coarse, css.Decls("padding-block: 0.75rem")))
	watchAdminPerson  = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-xs)")
)
