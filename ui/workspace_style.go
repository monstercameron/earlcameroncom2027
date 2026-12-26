package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Workspace header and frame, hub dashboard, security & tokens, and Screening
// Room lobby styles.
// Built with typed css.* helpers and GoWebFrameWidgets design tokens.

var (
	wsStack        = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")), css.PaddingY(css.Length("var(--fw-space-lg)")), css.MinInlineSize("0"))
	wsHead         = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsEnd(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-md)")), css.PaddingBlockStart(css.Length("var(--fw-space-md)")), css.Background(adminSplashBar))
	wsTitleGroup   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-xs)")), css.MinInlineSize("0"))
	wsTitle        = typedSheet(css.Margin(css.Length("0")), css.FontFamily("var(--fw-font-display)"), css.FontNormal(), css.Decls("font-size: clamp(2.25rem, 4.5vw, 3.25rem); line-height: 1"))
	wsLead         = typedSheet(css.Margin(css.Length("0")), css.Color("var(--fw-fg-soft)"), css.FontSize(css.Length("var(--fw-text-md)")), css.MaxInlineSize(css.Length("60ch")))
	wsQuickActions = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-sm)")))
	wsMetricRow    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-lg)")), css.AlignItems("baseline"))
	wsMetric       = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-2xs)")))
	wsMetricNum    = typedSheet(css.FontFamily("var(--fw-font-display)"), css.Decls("font-size: clamp(2rem, 3.2vw, 2.6rem); line-height: 1; font-variant-numeric: lining-nums tabular-nums; color: var(--ws-accent, var(--fw-fg))"))
	wsMetricLbl    = typedSheet(css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("var(--fw-fg-soft)"))
	wsCardMeta     = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")))
	wsNavGlyph     = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.JustifyCenter(), css.LineHeight("0"), css.Color("var(--ws-accent, var(--fw-fg-soft))"))
	wsTiles        = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, max(26rem, (100% - var(--fw-space-md)) / 2)), 1fr))"))

	// The frame of a page. The palette and the drawer stay out of its flow: the
	// palette leaves an empty inline box behind, a blank line above the header
	// (Widgets #347).
	wsFrame    = typedSheet(css.Decls("padding-block-end: var(--w-bottom-bar-space, 0px)"))
	wsOverlays = typedSheet(css.Decls("position: absolute; inline-size: 0; block-size: 0"))
	wsMain     = typedSheet(css.Decls("box-sizing: border-box; inline-size: 100%; max-inline-size: 120rem; min-inline-size: 0; margin-inline: auto; padding: 0 var(--ws-gutter) var(--fw-space-xl)"))

	// The header. The side columns are equal, so the switcher keeps its place.
	wsBar      = typedSheet(css.Decls("position: sticky; inset-block-start: 0; z-index: var(--fw-z-sticky); flex: none; box-sizing: border-box; inline-size: 100%; block-size: var(--ws-bar); display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); column-gap: var(--fw-space-md); padding-inline: var(--ws-gutter); background: var(--fw-surface); border-block-end: var(--fw-border-width) solid var(--fw-border-strong)"), css.Media(wsBelowWide, css.Decls("grid-template-columns: minmax(0, 1fr) auto; column-gap: var(--fw-space-xs); padding-inline: var(--fw-space-xs) var(--fw-space-sm)")))
	wsBarStart = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.MinInlineSize("0"))
	wsBarEnd   = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.Decls("justify-content: flex-end"), css.Gap(css.Length("var(--fw-space-xs)")), css.MinInlineSize("0"))
	wsActions  = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.Decls("flex: none"))
	wsJump     = typedSheet(css.DisplayInlineFlex(), css.Decls("flex: none"))
	wsNarrow   = typedSheet(css.Decls("display: none"), css.Media(wsBelowWide, css.Decls("display: inline-flex")))
	wsWide     = typedSheet(css.Decls("display: inline-flex; flex: none"), css.Media(wsBelowWide, css.Decls("display: none")))
	wsSep      = typedSheet(css.Decls("flex: none; inline-size: var(--fw-border-width); block-size: 1.25rem; background: var(--fw-border-strong)"), css.Media(wsBelowWide, css.Decls("display: none")))
	wsBrand    = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: center; block-size: 2.25rem; margin-inline-start: calc(-1 * var(--fw-space-2xs)); padding-inline: var(--fw-space-2xs); border-radius: var(--fw-radius-sm); font-family: var(--fw-font-display); font-size: 1.375rem; line-height: 1; white-space: nowrap; color: var(--fw-fg); text-decoration: none"), css.Hover(css.Decls("text-decoration: underline; text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.3em")), ds.FocusRing, css.Media(wsBelowWide, css.Decls("display: none")))
	wsNav      = typedSheet(css.Decls("display: flex; align-items: stretch; gap: var(--fw-space-2xs)"), css.Media(wsBelowWide, css.Decls("display: none")))
	wsLink     = typedSheet(css.Decls("display: flex; align-items: center; gap: 0.4rem; padding-inline: 0.65rem; border-block: var(--fw-border-width-accent) solid transparent; color: var(--fw-fg); font-size: 1rem; white-space: nowrap; text-decoration: none"), css.Transition("background-color var(--fw-duration-fast) var(--fw-ease-out)"), ds.FocusRing)

	// Where one is.
	wsCrumbs = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs)")), css.MinInlineSize("0"))
	wsBack   = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: center; gap: 0.35rem; min-block-size: 2.25rem; padding-inline: 0.5rem; border: 0; border-radius: var(--fw-radius-sm); background: none; color: var(--fw-fg); font: inherit; font-size: 1rem; font-weight: 500; white-space: nowrap; text-decoration: none; cursor: pointer"), css.Hover(css.Decls("background: color-mix(in srgb, var(--ws-accent) 14%, transparent)")), ds.FocusRing, ds.Touch())
	wsSlash  = typedSheet(css.Color("var(--fw-fg-soft)"))
	wsHere   = typedSheet(css.Decls("display: block; min-inline-size: 0; margin: 0; padding-inline: var(--fw-space-2xs); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--fw-font-body); font-size: 1rem; font-weight: 600; line-height: 1.5; color: var(--fw-fg)"))

	// The drawer behind the menu button.
	wsMenu     = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")))
	wsMenuNav  = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-2xs)")))
	wsMenuFoot = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.PaddingBlockStart(css.Length("var(--fw-space-md)")), css.BorderBlockStart("var(--fw-border-width) solid var(--fw-border-strong)"))
	wsMenuLink = typedSheet(css.Decls("display: flex; align-items: center; gap: var(--fw-space-sm); min-block-size: 2.75rem; padding-inline: var(--fw-space-sm); border-radius: var(--fw-radius-sm); color: var(--fw-fg); text-decoration: none"), ds.FocusRing)
	wsMenuRow  = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-sm)")))

	// The owner's way back from the guests' side of Watch: as high as the
	// workspace's bar, and in line with the page's own column. A stronger tint
	// takes the switch's soft text under 4.5:1 in the dark theme.
	wsReturn    = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md); box-sizing: border-box; min-block-size: var(--ws-bar); padding: var(--fw-space-xs) max(clamp(1rem, 4vw, 2.5rem), calc((100% - 75rem) / 2)); background: color-mix(in srgb, var(--ws-watch) 8%, var(--fw-surface)); border-block-end: var(--fw-border-width) solid var(--ws-watch)"))
	wsReturnGap = typedSheet(css.Decls("flex: 1 1 0"))

	// Security & Tokens.
	wsTokenReveal  = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-sm)")), css.Padding(css.Length("var(--fw-space-md)")), css.Bg("color-mix(in srgb, var(--fw-amber) 12%, var(--fw-surface))"), css.Border("var(--fw-border-width-strong) solid var(--fw-amber)"), css.Radius(css.Length("var(--fw-radius-md)")))
	wsTokenCodeRow = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-sm)")))
	wsTokenCode    = typedSheet(css.Margin(css.Length("0")), css.PaddingX(css.Length("var(--fw-space-sm)")), css.PaddingY(css.Length("var(--fw-space-xs)")), css.Bg("var(--fw-surface-elev)"), css.Border("var(--fw-border-width) solid var(--fw-border-strong)"), css.Radius(css.Length("var(--fw-radius-sm)")), css.FontFamily("var(--fw-font-code)"), css.FontSize(css.Length("var(--fw-text-sm)")), css.Decls("overflow-wrap: anywhere; user-select: all; flex: 1 1 16rem"))
	wsFormGrid     = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.MaxInlineSize(css.Length("42rem")))
	wsFormRow      = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr))"))
	wsSection      = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.MinInlineSize("0"))
	wsSectionTitle = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-xl)")), css.FontSemibold())
	wsMono         = typedSheet(css.FontFamily("var(--fw-font-code)"), css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("var(--fw-fg-soft)"), css.WhiteSpace("nowrap"))
	wsScopeList    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-2xs)")))
	wsAgentCell    = typedSheet(css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("var(--fw-fg-soft)"), css.Decls("max-inline-size: 28rem; overflow-wrap: anywhere"))
	wsSectionHead  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-md)")))
	wsPlaces       = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")), css.MinInlineSize("0"))
	wsPolicy       = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md) var(--fw-space-lg)")), css.Margin(css.Length("0")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr))"))
	wsPolicyItem   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-2xs)")), css.Decls("align-content: start"))
	wsPolicyText   = typedSheet(css.Margin(css.Length("0")), css.Color("var(--fw-fg-soft)"), css.FontSize(css.Length("var(--fw-text-sm)")))
	wsPlace        = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-2xs)")), css.MinInlineSize("0"))
	wsPlaceName    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs) var(--fw-space-sm)")), css.FontSemibold())
	wsLandingBox   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.MaxInlineSize(css.Length("46rem")))
)

// wsBelowWide is where the switcher folds into the drawer: narrower, seven
// labels don't fit beside a page's name and controls.
const wsBelowWide = "(width < 64rem)"

// wsTokens are the header's measures and the sections' colours, which the
// owner's strip on /watch uses too.
var wsTokens = []css.GlobalRule{
	// One colour for each section, the same in the switcher, the bottom bar, the
	// palette and the hub.
	css.Global(css.LayerBaseState, `[data-theme]`, css.Decls("--ws-bar: 3.5rem; --ws-gutter: clamp(1rem, 2vw, 2rem); --ws-hub: var(--fw-fg); --ws-chat: var(--ec-cobalt); --ws-notebook: "+yellow+"; --ws-jobs: var(--fw-emerald); --ws-watch: #8B2FC9; --ws-editor: var(--ec-red); --ws-security: #0F766E")),
	css.Global(css.LayerBaseState, `[data-theme="dark"]`, css.Decls("--ws-watch: #D8B4FE; --ws-security: #5FD4C6")),

	// Italiana has one weight; without this the browser draws a false bold.
	// font-synthesis-weight would say it better, but css.Decls refuses it (Werks
	// #290).
	css.Global(css.LayerBaseState, `:is([data-ec="workspace"], [data-ec="chat-frame"], [data-ec="watch-lobby"], [role="dialog"])`, css.Decls("font-synthesis: style")),
}

var workspaceGlobals = append(wsAccentRules(), []css.GlobalRule{
	// What takes the focus, or what a link leads to, stops clear of the sticky
	// header and, on phones, of the bar at the bottom. The first is the header's
	// 3.5rem (--ws-bar, which :root can't see) and room to breathe.
	css.Global(css.LayerBaseState, `:root:has([data-ec="ws-header"])`, css.Decls("scroll-padding-top: 4.5rem; scroll-padding-bottom: calc(var(--w-bottom-bar-space, 0px) + var(--fw-space-sm))")),
	css.Global(css.LayerBaseState, `[data-ec="ws-link"] svg[data-glyph], [data-ec="ws-back"] svg[data-glyph]`, css.Color("var(--ws-accent)")),
	// The label keeps the room of its semibold form, so the current section
	// doesn't move the others.
	css.Global(css.LayerBaseState, `[data-ec="ws-link"] [data-label]::after`, css.Decls("content: attr(data-label) / \"\"; display: block; block-size: 0; overflow: hidden; visibility: hidden; font-weight: 600")),
	css.Global(css.LayerBaseState, `[data-ec="ws-link"][aria-current="page"]`, css.Decls("font-weight: 600; background: color-mix(in srgb, var(--ws-accent) 14%, transparent); border-block-end-color: var(--ws-accent)")),
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="ws-link"]:not([aria-current="page"]):hover`, css.Decls("background: var(--fw-surface-alt); border-block-end-color: color-mix(in srgb, var(--ws-accent) 55%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="ws-menu"] [data-ec="ws-link"]`, css.Decls("min-block-size: 2.75rem; gap: var(--fw-space-sm); border-block: 0; border-inline-start: var(--fw-border-width-accent) solid transparent; border-radius: 0 var(--fw-radius-sm) var(--fw-radius-sm) 0; font-size: 1.125rem")),
	css.Global(css.LayerBaseState, `[data-ec="ws-menu"] [data-ec="ws-link"][aria-current="page"]`, css.Decls("border-inline-start-color: var(--ws-accent)")),
	// One height for everything on the right, and a full target under a finger.
	css.Global(css.LayerBaseState, `[data-ec="ws-end"] button, [data-ec="ws-end"] a`, css.Decls("box-sizing: border-box; min-block-size: 2.25rem; min-inline-size: 2.25rem; box-shadow: none")),
	css.GlobalMedia(css.LayerBaseState, ds.Coarse, `[data-ec="ws-end"] button, [data-ec="ws-end"] a`, css.Decls("min-block-size: 2.75rem; min-inline-size: 2.75rem")),
	css.Global(css.LayerBaseState, `[data-ec="ws-end"] [data-testid="mode-toggle"] svg`, css.Decls("inline-size: 1.25rem; block-size: 1.25rem")),
	css.Global(css.LayerBaseState, `[data-ec="ws-menu"] [data-testid="mode-toggle"]`, css.Decls("min-block-size: 2.75rem")),
	css.Global(css.LayerBaseState, `[data-ec="ws-menu"] [data-testid="mode-toggle"] svg`, css.Decls("inline-size: 1.25rem; block-size: 1.25rem")),
	// The palette's chosen row is inverted, and its mark with it.
	css.Global(css.LayerBaseState, `[role="option"][data-active="true"] [data-ws-accent]`, css.Color("currentColor")),
	// On a phone a chat's name needs the room more than the word Share does.
	css.GlobalMedia(css.LayerBaseState, "(width < 40rem)", `[data-ec="ws-end"] [data-ec="act-share"] > span:not([aria-hidden])`, css.Decls("position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap")),
	// Where room is short, Jump loses its key hint, then its word, which stays
	// as its name; the switcher keeps its words and drops its glyphs.
	css.GlobalMedia(css.LayerBaseState, "(width < 88rem)", `[data-ec="ws-jump"] button > :last-child`, css.Decls("display: none")),
	css.GlobalMedia(css.LayerBaseState, "(width < 80rem)", `[data-ec="ws-jump"] button > :not(:first-child):not(:last-child)`, css.Decls("position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap")),
	css.GlobalMedia(css.LayerBaseState, "(min-width: 64rem) and (width < 88rem)", `[data-ec="ws-nav"] svg[data-glyph]`, css.Decls("display: none")),
	css.GlobalMedia(css.LayerBaseState, "(min-width: 64rem) and (width < 76rem)", `[data-ec="ws-nav"] [data-ec="ws-link"]`, css.Decls("padding-inline: 0.45rem")),
	css.GlobalMedia(css.LayerBaseState, "print", `[data-ec="ws-header"], [data-bottom-bar]`, css.Decls("display: none")),

	// Hub overview tiles: crisp top accent bar, balanced full height, subtle hover cue.
	css.Global(css.LayerBaseState, `[data-ec="ws-tile"]`, css.Decls("display: grid; min-inline-size: 0")),
	css.Global(css.LayerBaseState, `[data-ec="ws-tile"] > *`, css.Decls("block-size: 100%; border-block-start: var(--fw-border-width-accent) solid var(--ws-accent, var(--fw-border-strong)); display: flex; flex-direction: column; justify-content: space-between; transition: border-color var(--fw-duration-fast) var(--fw-ease-out), box-shadow var(--fw-duration-fast) var(--fw-ease-out)")),
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="ws-tile"]:hover > *`, css.Decls("border-color: color-mix(in srgb, var(--ws-accent, var(--fw-fg)) 55%, var(--fw-border)); border-block-start-color: var(--ws-accent, var(--fw-fg)); box-shadow: var(--fw-shadow-sm)")),

	// Ensure Editor pages nested inside workspaceShell feel well-proportioned and never double-pad.
	css.Global(css.LayerBaseState, `[data-ec="workspace"] [data-ec="editor-wrap"]`, css.Decls("container-type: inline-size")),
	css.Global(css.LayerBaseState, `[data-ec="workspace"] [data-ec="admin-posts"], [data-ec="workspace"] [data-ec="editor-wrap"]`, css.Decls("padding-block-start: var(--fw-space-md)")),
	css.GlobalMedia(css.LayerBaseState, "(width < 68rem)", `[data-ec="workspace"] [data-ec="editor-panes"], [data-ec="workspace"] [data-ec="editor-meta"]`, css.Decls("grid-template-columns: minmax(0, 1fr)")),
	css.GlobalMedia(css.LayerBaseState, "(width < 68rem)", `[data-ec="workspace"] [data-ec="editor-panes"] > section`, css.Decls("position: static; max-block-size: none")),
	// A post's save and publish buttons stay in reach while one writes.
	css.GlobalMedia(css.LayerBaseState, "(min-width: 48rem) and (min-height: 40rem)", `[data-ec="editor-top"]`, css.Decls("position: sticky; inset-block-start: var(--ws-bar); z-index: 2; padding-block: var(--fw-space-sm); background: var(--fw-bg); border-block-end: var(--fw-border-width) solid var(--fw-border)")),
}...)

// wsAccentRules give each section's mark its colour, wherever it is drawn.
func wsAccentRules() []css.GlobalRule {
	var out []css.GlobalRule
	for _, d := range workspaceDests {
		out = append(out,
			css.Global(css.LayerBaseState, `[data-ws-accent="`+d.Key+`"]`, css.CustomProp("--ws-accent", "var(--ws-"+d.Key+")")),
			css.Global(css.LayerBaseState, `[data-bottom-bar] a:has([data-ws-accent="`+d.Key+`"])`, css.CustomProp("--fw-bar-accent", "var(--ws-"+d.Key+")")),
		)
	}
	return out
}
