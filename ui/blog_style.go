package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The blog's styles, in the same vocabulary as the rest of the site: the
// display face for titles, italic labels in the soft ink, and the hairline
// with a splash of a part's colour above each entry.

// splashRule is the divider the movements use, for any element with --part.
const splashRule = "background: linear-gradient(var(--part, var(--fw-fg)), var(--part, var(--fw-fg))) no-repeat left top / var(--ec-splash) var(--fw-border-width-accent), linear-gradient(var(--fw-border-strong), var(--fw-border-strong)) no-repeat left top / 100% var(--fw-border-width)"

var (
	blogWrap    = sheet("display: grid; gap: var(--fw-space-xl)")
	blogMetaRow = sheet("margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-lg); font-size: var(--fw-text-sm); color: var(--fw-fg-soft); font-style: italic")
	feedLinks   = sheet("display: inline-flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs)")
	ownerBar    = sheet("display: inline-flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-md); font-style: normal")
	// The tag index sits in the margin beside the posts on wide screens.
	blogBody = sheet("display: grid; grid-template-columns: 11rem minmax(0, 1fr); gap: var(--fw-space-xl); align-items: start", "grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)")
	postsCol = sheet("display: grid; gap: var(--fw-space-xl); max-inline-size: 52rem")
	postItem = sheet("display: grid; grid-template-columns: 10rem minmax(0, 1fr); gap: var(--fw-space-lg); padding-block-start: var(--fw-space-md); "+splashRule,
		"grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs)")
	postWhen    = sheet("font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-md); padding-block-start: 0.35rem")
	postText    = sheet("display: grid; gap: var(--fw-space-sm)")
	postTitle   = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(1.9rem, 3.2vw, 2.6rem); line-height: 1.05; text-wrap: balance")
	postSummary = sheet("margin: 0; font-size: var(--fw-text-lg); line-height: 1.5; max-inline-size: 60ch")
	tagRow      = sheet("margin: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--fw-space-xs) var(--fw-space-md); font-size: var(--fw-text-sm); font-style: italic; color: var(--fw-fg-soft)")
	tagNav      = sheet("position: sticky; top: 6rem", "position: static")
	tagList     = sheet("display: grid; gap: var(--fw-space-xs); margin: 0; padding: 0; list-style: none", "display: flex; flex-wrap: wrap; gap: var(--fw-space-xs) var(--fw-space-md)")
	tagCount    = sheet("color: var(--fw-fg-soft); font-variant-numeric: lining-nums")
	pagerRow    = sheet("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-md); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border)")

	// The title's link takes the title's colour; the underline comes on hover.
	postLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("color: inherit; text-decoration-line: underline; text-decoration-color: transparent; text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.18em; transition: text-decoration-color var(--fw-duration-long) var(--fw-ease-out); border-radius: var(--fw-radius-sm)"),
			css.Hover(css.Decls("text-decoration-color: var(--part, currentColor)")), ds.FocusRing)
	}}
	// Quiet text links with a touch-sized target: tags, back links.
	tagLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; min-block-size: 1.5rem; min-inline-size: 1.5rem; color: var(--fw-fg); text-decoration-line: underline; text-decoration-color: var(--fw-border-strong); text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.3em; border-radius: var(--fw-radius-sm)"),
			css.Hover(css.Decls("text-decoration-color: currentColor")), ds.FocusRing)
	}}
	backLink = tagLink
	feedLink = tagLink

	// A post.
	postArticle = sheet("display: grid; gap: var(--fw-space-xl); container-type: inline-size")
	postHead    = sheet("display: grid; gap: var(--fw-space-md); padding-block-start: var(--fw-space-lg); max-inline-size: 56rem")
	postH1      = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.6rem, 6vw, 5rem); line-height: 0.98; letter-spacing: -0.015em; text-wrap: balance", "font-size: 2.5rem; line-height: 1.02")
	postDek     = sheet("margin: 0; font-style: italic; font-size: var(--fw-text-xl); line-height: 1.4; color: var(--fw-fg-soft); max-inline-size: 44ch; text-wrap: pretty", "font-size: var(--fw-text-lg)")
	postByline   = sheet("margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-lg); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); font-size: var(--fw-text-md); color: var(--fw-fg-soft); font-style: italic")
	editPostLink = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; min-block-size: 1.5rem; min-inline-size: 1.5rem; font-style: normal; color: var(--fw-fg); text-decoration-line: underline; text-decoration-color: var(--fw-border-strong); text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.3em; border-radius: var(--fw-radius-sm)"),
			css.Hover(css.Decls("text-decoration-color: currentColor")), ds.FocusRing)
	}}
	postCover   = sheet("display: block; inline-size: 100%; block-size: auto; border-radius: var(--fw-radius-md); border: var(--fw-border-width) solid var(--fw-border-strong)")
	coverLink   = sheet("inline-size: 100%; max-inline-size: 64rem")
	// The text keeps a serif measure; the contents sit in the margin.
	postGrid = sheet("display: grid; grid-template-columns: minmax(0, 40rem) minmax(0, 14rem); grid-template-areas: 'text toc'; gap: var(--fw-space-xl); align-items: start",
		"grid-template-columns: minmax(0, 1fr); grid-template-areas: 'toc' 'text'; gap: var(--fw-space-lg)")
	proseBox = sheet("min-inline-size: 0; font-size: 1.1875rem; line-height: 1.7", "font-size: var(--fw-text-lg); line-height: 1.65")
	// In a post the text sits in the grid's text area, beside the contents.
	proseArea = sheet("grid-area: text")
	tocBox    = sheet("grid-area: toc; position: sticky; top: 6rem; display: grid; gap: var(--fw-space-sm); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width-accent) solid var(--fw-fg)", "position: static")
	tocTitle  = sheet("margin: 0; font-size: var(--fw-text-sm); font-weight: 600; color: var(--fw-fg)")
	tocList   = sheet("display: grid; gap: var(--fw-space-xs); margin: 0; padding: 0; list-style: none; font-size: var(--fw-text-sm); line-height: 1.35")
	tocSub    = sheet("padding-inline-start: var(--fw-space-md)")
	tocLink   = tagLink

	postFoot       = sheet("display: grid; gap: var(--fw-space-lg); max-inline-size: 40rem")
	neighbours     = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-lg)", "grid-template-columns: minmax(0, 1fr)")
	neighbourOlder = sheet("grid-column: 2; text-align: end", "grid-column: 1; text-align: start")
	neighbourName  = sheet("font-family: var(--fw-font-display); font-size: var(--fw-text-xl); line-height: 1.15")
	neighbour      = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-xs); padding-block-start: var(--fw-space-sm); color: inherit; text-decoration: none; border-radius: var(--fw-radius-sm); "+splashRule),
			css.Hover(css.Decls("color: var(--fw-fg-soft)")), ds.FocusRing)
	}}
)

// The post body is HTML from the Markdown renderer, so it is styled by
// element under the prose box.
func proseRule(sel, decls string) css.GlobalRule {
	return css.Global(css.LayerBaseState, `[data-ec="prose"] `+sel, css.Decls(decls))
}

var blogGlobals = []css.GlobalRule{
	// Prose arrives in chunks between pictures; each chunk is display:
	// contents, so its paragraphs flow as the box's own.
	proseRule("> *", "margin-block: 0 1.1em"),
	proseRule("> :last-child", "margin-block-end: 0"),
	proseRule("h2", "margin-block: 1.8em 0.5em; font-family: var(--fw-font-display); font-weight: 400; font-size: 2.1rem; line-height: 1.1; scroll-margin-top: var(--fw-space-lg)"),
	proseRule("h3", "margin-block: 1.5em 0.4em; font-weight: 600; font-size: 1.3rem; line-height: 1.25; scroll-margin-top: var(--fw-space-lg)"),
	proseRule(":is(h4, h5, h6)", "margin-block: 1.3em 0.3em; font-weight: 600; font-size: 1.1rem; scroll-margin-top: var(--fw-space-lg)"),
	proseRule("a", "color: var(--ec-cobalt); text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.18em"),
	proseRule("a:hover", "text-decoration-thickness: var(--fw-border-width-accent)"),
	proseRule(":is(ul, ol)", "padding-inline-start: 1.3em"),
	proseRule("li + li", "margin-block-start: 0.35em"),
	proseRule("li::marker", "color: var(--fw-fg-soft)"),
	proseRule("blockquote", "margin-inline: 0; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-border-width-accent) solid var(--ec-red); font-style: italic; color: var(--fw-fg)"),
	proseRule("hr", "border: 0; block-size: var(--fw-border-width-accent); margin-block: 2em; "+splashRule+"; --part: "+yellow),
	// Code wraps rather than scrolling, so no block needs a keyboard stop.
	proseRule(":is(code, kbd)", `font-family: ui-monospace, "JetBrains Mono", "SFMono-Regular", Menlo, Consolas, monospace; font-size: 0.84em`),
	proseRule(":not(pre) > code", "padding: 0.08em 0.3em; background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-sm)"),
	proseRule("pre", "padding: var(--fw-space-md) var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-inline-start: var(--fw-border-width-accent) solid var(--fw-fg); border-radius: var(--fw-radius-sm); white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.55"),
	proseRule("img", "display: block; inline-size: auto; max-inline-size: 100%; block-size: auto; border-radius: var(--fw-radius-md); border: var(--fw-border-width) solid var(--fw-border-strong)"),
	// Tables fit the column and wrap their cells, again so nothing scrolls.
	proseRule("table", "inline-size: 100%; border-collapse: collapse; font-size: 0.92em; table-layout: fixed"),
	proseRule(":is(th, td)", "padding: var(--fw-space-xs) var(--fw-space-sm); border-block-end: var(--fw-border-width) solid var(--fw-border); text-align: start; overflow-wrap: anywhere; vertical-align: top"),
	proseRule("th", "font-weight: 600; border-block-end-color: var(--fw-border-strong)"),
	proseRule("mark", "background: color-mix(in srgb, "+yellow+" 40%, transparent); color: inherit"),
	// Pictures dim a little in the dark theme, like the project screenshots.
	css.Global(css.LayerBaseState, `[data-theme="dark"] [data-ec="prose"] img`, css.Decls("filter: brightness(0.88)")),
	// Work around GoWebFrameWidgets kit.Button omitting btnSlot on its Leading
	// wrapper span: keep leading glyphs flex-centered so buttons with icons
	// match the height of text-only siblings at the same kit.Size.
	css.Global(css.LayerBaseState, `:is(a, button)[data-size] > span[aria-hidden="true"]:has(> svg[data-glyph])`, css.Decls("display: inline-flex; flex: none; align-items: center; justify-content: center; line-height: 0")),
	css.Global(css.LayerBaseState, `:is(a, button)[data-size] > span[aria-hidden="true"] > svg[data-glyph][data-inline]`, css.Decls("inline-size: 1.05em; block-size: 1.05em; vertical-align: 0")),
	// Work around GoWebFrameWidgets kit.TextField rendering its own Clearable
	// button alongside Chromium/WebKit's native search cancel button (× ×).
	css.Global(css.LayerBaseState, `input[type="search"]::-webkit-search-decoration, input[type="search"]::-webkit-search-cancel-button`, css.Decls("-webkit-appearance: none; appearance: none; display: none")),

	// Admin back-of-house color accents using the site's 4-part palette
	// (emerald, cobalt, amber, red). Works in both dark and light modes.
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] > header`, css.Decls("padding-block-start: var(--fw-space-md)"), css.Background(adminSplashBar)),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="act-view"]:hover`, css.BorderColor("var(--ec-cobalt)"), css.Color("var(--ec-cobalt)"), css.Bg("color-mix(in srgb, var(--ec-cobalt) 10%, var(--fw-surface-elev))")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="act-signout"]:hover`, css.Color("var(--ec-red)"), css.Bg("color-mix(in srgb, var(--ec-red) 12%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="act-clear"]:hover`, css.Color("var(--ec-red)"), css.Bg("color-mix(in srgb, var(--ec-red) 10%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status]`, css.DisplayInlineFlex(), css.ItemsCenter(), css.JustifyCenter(), css.LineHeight("var(--fw-leading-tight)"), css.CustomProp("--st", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status] > span`, css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)"))),
	// Work around GoWebFrameWidgets#325: kit.Segmented optionContent wraps
	// Leading in an inline span, shifting glyphs upward off the vertical center.
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status] span[aria-hidden="true"]`, css.DisplayInlineFlex(), css.ItemsCenter(), css.JustifyCenter(), css.LineHeight("0"), css.Color("var(--st)"), css.Decls("flex: none")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status] svg[data-glyph][data-inline]`, css.Decls("inline-size: 1em; block-size: 1em; vertical-align: 0")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status="all"]`, css.CustomProp("--st", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status="published"]`, css.CustomProp("--st", "var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status="draft"]`, css.CustomProp("--st", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status="scheduled"]`, css.CustomProp("--st", "var(--fw-amber)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [role="group"] > button[data-status][aria-pressed="true"]`, css.Bg("color-mix(in srgb, var(--st) 22%, var(--fw-surface-elev))"), css.Color("var(--fw-fg)"), css.Shadow("inset 0 calc(-1 * var(--fw-border-width-strong)) 0 var(--st)"), css.FontSemibold()),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="admin-scroll"]`, css.Position("relative"), css.Overflow("auto"), css.Border("var(--fw-border-width) solid color-mix(in srgb, var(--ec-cobalt) 24%, var(--fw-border))"), css.Radius(css.Length("var(--fw-radius-md)")), css.Background(adminSplashBar), css.Decls("max-inline-size: 100%; overflow-y: hidden; padding-block-start: var(--fw-border-width-accent)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] thead th`, css.Bg("color-mix(in srgb, var(--ec-cobalt) 8%, var(--fw-surface-alt))")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] thead th[aria-sort] > button`, css.Color("var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] thead th[aria-sort] > button svg[data-glyph]`, css.Color("var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] thead th[aria-sort="descending"] [data-ec="sort-mark"]`, css.Transform("rotate(180deg)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] tbody tr[data-stripe="true"]`, css.Bg("var(--fw-surface)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] tbody tr:hover`, css.Bg("color-mix(in srgb, var(--ec-cobalt) 7%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] thead th svg[data-glyph][data-inline]`, css.Color("var(--th-tone, var(--fw-fg-soft))"), css.Decls("inline-size: 0.95em; block-size: 0.95em; vertical-align: 0")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-th-tone="cobalt"]`, css.CustomProp("--th-tone", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-th-tone="emerald"]`, css.CustomProp("--th-tone", "var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-th-tone="amber"]`, css.CustomProp("--th-tone", "var(--fw-amber)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-th-tone="red"]`, css.CustomProp("--th-tone", "var(--ec-red)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-th-tone="soft"]`, css.CustomProp("--th-tone", "var(--fw-fg-soft)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="row-edit"]:hover`, css.BorderColor("var(--ec-cobalt)"), css.Color("var(--ec-cobalt)"), css.Bg("color-mix(in srgb, var(--ec-cobalt) 10%, var(--fw-surface-elev))")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-ec="row-view"]:hover`, css.Color("var(--fw-emerald)"), css.Bg("color-mix(in srgb, var(--fw-emerald) 12%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] nav[aria-label="Posts pagination"] button[aria-current="page"]`, css.Bg("var(--ec-cobalt)"), css.Color("var(--fw-bg)"), css.BorderColor("var(--ec-cobalt)"), css.FontSemibold()),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-tag-tone="0"]`, css.CustomProp("--part", "var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-tag-tone="1"]`, css.CustomProp("--part", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-tag-tone="2"]`, css.CustomProp("--part", "var(--fw-amber)")),
	css.Global(css.LayerBaseState, `[data-ec="admin-posts"] [data-tag-tone="3"]`, css.CustomProp("--part", "var(--ec-red)")),
	// Image asset library palette accents matching the posts admin surface.
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-tag-tone="0"]`, css.CustomProp("--part", "var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-tag-tone="1"]`, css.CustomProp("--part", "var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-tag-tone="2"]`, css.CustomProp("--part", "var(--fw-amber)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-tag-tone="3"]`, css.CustomProp("--part", "var(--ec-red)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] button[data-tag-tone][aria-pressed="true"]`, css.Bg("color-mix(in srgb, var(--part, var(--ec-cobalt)) 24%, var(--fw-surface-elev))"), css.BorderColor("var(--part, var(--ec-cobalt))"), css.Color("var(--fw-fg)"), css.FontSemibold()),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] nav[aria-label="Pictures pagination"] button[aria-current="page"]`, css.Bg("var(--ec-cobalt)"), css.Color("var(--fw-bg)"), css.BorderColor("var(--ec-cobalt)"), css.FontSemibold()),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-ec="pic-card"]:hover`, css.BorderColor("color-mix(in srgb, var(--ec-cobalt) 55%, var(--fw-border-strong))")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-ec="pic-card"][data-cover="true"]`, css.BorderColor("var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-ec="pic-card"][data-picked="true"]`, css.BorderColor("var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="picture-library"] [data-ec="pic-card"] [data-ec="pic-acts"] button[aria-pressed="true"]`, css.Bg("color-mix(in srgb, var(--ec-cobalt) 18%, var(--fw-surface-elev))"), css.Color("var(--fw-fg)")),
}

// adminSplashBar is the site's 4-part concert accent rule for admin surfaces.
const adminSplashBar = "linear-gradient(90deg, var(--fw-emerald) 0 25%, var(--ec-cobalt) 25% 50%, var(--fw-amber) 50% 75%, var(--ec-red) 75% 100%) no-repeat left top / 100% var(--fw-border-width-accent)"

func typedSheet(rules ...css.Rule) *ds.Lazy {
	return &ds.Lazy{Build: func() css.Sheet { return css.Style(rules...) }}
}

// The editor.
var (
	adminNarrow   = sheet("display: grid; gap: var(--fw-space-lg); max-inline-size: 30rem; padding-block: var(--fw-space-lg)")
	adminWide     = sheet("display: grid; gap: var(--fw-space-xl); padding-block: var(--fw-space-lg)")
	adminTop      = sheet("display: flex; flex-wrap: wrap; align-items: end; justify-content: space-between; gap: var(--fw-space-md)")
	adminTitle    = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.4rem, 5vw, 3.5rem); line-height: 1")
	adminForm     = sheet("display: grid; gap: var(--fw-space-lg)")
	devLoginBox   = sheet("display: grid; gap: var(--fw-space-sm); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border)")
	adminSet      = sheet("display: grid; gap: var(--fw-space-md); margin: 0; padding: var(--fw-space-md) 0 0; border: 0; border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	adminLegend   = sheet("padding: 0; font-weight: 600; font-size: var(--fw-text-lg)")
	qrRow         = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-lg); align-items: center")
	qrBox         = sheet("display: block; inline-size: 11rem; block-size: 11rem; border-radius: var(--fw-radius-sm)")
	keyText       = sheet(`margin: 0; font-family: ui-monospace, "JetBrains Mono", Menlo, Consolas, monospace; font-size: var(--fw-text-lg); letter-spacing: 0.04em; overflow-wrap: anywhere; user-select: all`)
	adminTableWrap = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("min-inline-size: 0"))
	adminTableEl   = typedSheet(css.WidthFull(), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg)"), css.Decls("border-collapse: collapse"))
	adminTh        = typedSheet(css.PaddingX(css.Length("var(--fw-space-sm)")), css.PaddingY(css.Length("var(--fw-space-xs)")), css.TextAlign("start"), css.FontSemibold(), css.WhiteSpace("nowrap"), css.Decls("border-block-end: var(--fw-border-width) solid var(--fw-border-strong)"))
	adminThEnd     = typedSheet(css.TextAlign("end"))
	adminThLabel   = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.LineHeight("var(--fw-leading-tight)"))
	adminSortBtn   = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.Padding(css.Length("0")), css.Border("0"), css.Bg("transparent"), css.Color("inherit"), css.FontSemibold(), css.CursorPointer(), css.Radius(css.Length("var(--fw-radius-sm)")), css.Decls("font: inherit; font-weight: var(--fw-weight-semibold)"), css.Hover(css.Color("var(--ec-cobalt)")), ds.FocusRing)
	adminGlyphSlot = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.JustifyCenter(), css.LineHeight("0"), css.Decls("flex: none"))
	adminSortMark  = typedSheet(css.Opacity(0.7), css.TextAlign("center"), css.Transition("transform var(--fw-duration-fast) var(--fw-ease-out)"), css.Decls("display: inline-block; inline-size: 0.9em"))
	adminTd        = typedSheet(css.PaddingX(css.Length("var(--fw-space-sm)")), css.PaddingY(css.Length("var(--fw-space-xs)")), css.TextAlign("start"), css.Decls("vertical-align: middle; border-block-end: var(--fw-border-width) solid var(--fw-border)"))
	adminTdEnd     = typedSheet(css.TextAlign("end"))
	adminTdEmpty   = typedSheet(css.Padding(css.Length("var(--fw-space-lg)")), css.TextAlign("center"), css.Color("var(--fw-fg-soft)"))
	adminToolbar   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsEnd(), css.Gap(css.Length("var(--fw-space-sm) var(--fw-space-md)")), css.Decls("min-inline-size: 0"))
	adminSearchBox = typedSheet(css.Decls("flex: 1 1 var(--fw-size-col-form); min-inline-size: var(--fw-size-col-card)"))
	adminSizeBox   = typedSheet(css.Decls("flex: 0 0 var(--fw-size-col-cell)"))
	adminMetaBar   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-md)")), css.Decls("min-inline-size: 0"))
	adminCount     = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"), css.Decls("font-variant-numeric: tabular-nums"))
	adminPostTitle = typedSheet(css.Decls("min-inline-size: var(--fw-size-col-card); max-inline-size: calc(var(--fw-size-col-name) * 2)"))
	adminDateCell  = typedSheet(css.DisplayInlineFlex(), css.FlexWrap(), css.JustifyEnd(), css.Gap(css.Length("0 var(--fw-space-xs)")), css.WhiteSpace("nowrap"), css.Decls("align-items: baseline; font-variant-numeric: tabular-nums"))
	adminDateKind  = typedSheet(css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("var(--fw-fg-soft)"))
	adminSlugCell  = typedSheet(css.FontFamily("var(--fw-font-code)"), css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("color-mix(in srgb, var(--ec-cobalt) 72%, var(--fw-fg-soft))"), css.WhiteSpace("nowrap"))
	adminTagList   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-2xs)")), css.Decls("min-inline-size: var(--fw-size-col-name-min)"))
	adminTagChip   = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.PaddingX(css.Length("var(--fw-space-xs)")), css.PaddingY(css.Length("calc(var(--fw-space-2xs) * 0.5)")), css.Border("var(--fw-border-width) solid color-mix(in srgb, var(--part, var(--ec-cobalt)) 38%, var(--fw-border))"), css.Radius(css.Length("var(--fw-radius-sm)")), css.Bg("color-mix(in srgb, var(--part, var(--ec-cobalt)) 14%, transparent)"), css.FontSize(css.Length("var(--fw-text-xs)")), css.LineHeight("var(--fw-leading-tight)"), css.Color("color-mix(in srgb, var(--part, var(--ec-cobalt)) 78%, var(--fw-fg))"), css.WhiteSpace("nowrap"))
	adminPostLink  = typedSheet(css.Color("inherit"), css.FontMedium(), css.Radius(css.Length("var(--fw-radius-sm)")), css.Transition("color var(--fw-duration-fast) var(--fw-ease-out), text-decoration-color var(--fw-duration-fast) var(--fw-ease-out)"), css.Decls("text-decoration-line: underline; text-decoration-color: transparent; text-decoration-thickness: var(--fw-border-width); text-underline-offset: 0.18em"), css.Hover(css.Color("var(--ec-cobalt)"), css.Decls("text-decoration-color: var(--ec-cobalt)")), ds.FocusRing)
	adminMutedDash = typedSheet(css.Color("var(--fw-fg-soft)"))
	adminActRow    = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.JustifyEnd(), css.Gap(css.Length("var(--fw-space-2xs)")), css.WhiteSpace("nowrap"), css.Decls("flex-wrap: nowrap"))
	adminPagerBar  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-sm) var(--fw-space-md)")), css.Decls("padding-block-start: var(--fw-space-xs)"))
	adminPageInfo  = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"), css.Decls("font-variant-numeric: tabular-nums"))
	saveState      = sheet("font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-sm); margin-inline-end: var(--fw-space-sm)")

	editorWrap   = sheet("display: grid; gap: var(--fw-space-lg); padding-block: var(--fw-space-lg)")
	editorMeta   = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-md) var(--fw-space-lg); align-items: start", "grid-template-columns: minmax(0, 1fr)")
	editorPanes  = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-lg); align-items: start", "grid-template-columns: minmax(0, 1fr)")
	editorPane   = sheet("display: grid; gap: var(--fw-space-sm); min-inline-size: 0")
	previewPane  = sheet("container-type: inline-size; position: sticky; top: 5.5rem; max-block-size: calc(100vh - 7rem); overflow: auto; padding: var(--fw-space-md) var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-md)", "position: static; max-block-size: none")
	paneTitle    = sheet("margin: 0; font-weight: 600; font-size: var(--fw-text-lg)")
	bodyField    = sheet(`font-family: ui-monospace, "JetBrains Mono", Menlo, Consolas, monospace; font-size: 0.95rem; line-height: 1.6`)
	picturesBox   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); background: " + adminSplashBar))
	picHeaderRow  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-md)")))
	picToolbar    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsEnd(), css.Gap(css.Length("var(--fw-space-sm) var(--fw-space-md)")), css.Decls("min-inline-size: 0"))
	picSearchBox  = typedSheet(css.Decls("flex: 1 1 var(--fw-size-col-form); min-inline-size: var(--fw-size-col-card)"))
	picSizeBox    = typedSheet(css.Decls("flex: 0 0 var(--fw-size-col-cell)"))
	picTagBar     = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.Decls("min-inline-size: 0"))
	picTagFilter  = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs)")), css.PaddingX(css.Length("var(--fw-space-sm)")), css.PaddingY(css.Length("var(--fw-space-2xs)")), css.Border("var(--fw-border-width) solid color-mix(in srgb, var(--part, var(--ec-cobalt)) 36%, var(--fw-border))"), css.Radius(css.Length("var(--fw-radius-full)")), css.Bg("color-mix(in srgb, var(--part, var(--ec-cobalt)) 10%, var(--fw-surface))"), css.Color("color-mix(in srgb, var(--part, var(--ec-cobalt)) 82%, var(--fw-fg))"), css.FontSize(css.Length("var(--fw-text-xs)")), css.LineHeight("var(--fw-leading-tight)"), css.CursorPointer(), css.Transition("background-color var(--fw-duration-fast) var(--fw-ease-out), border-color var(--fw-duration-fast) var(--fw-ease-out)"), css.Hover(css.Bg("color-mix(in srgb, var(--part, var(--ec-cobalt)) 18%, var(--fw-surface-elev))")), ds.FocusRing)
	picTagCount   = typedSheet(css.Opacity(0.75), css.Decls("font-variant-numeric: tabular-nums"))
	picGrid       = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("grid-template-columns: repeat(auto-fill, minmax(15.5rem, 1fr))"))
	picCard       = typedSheet(css.Margin(css.Length("0")), css.DisplayGrid(), css.Overflow("hidden"), css.Bg("var(--fw-surface)"), css.Border("var(--fw-border-width) solid var(--fw-border)"), css.Radius(css.Length("var(--fw-radius-md)")), css.Transition("border-color var(--fw-duration-fast) var(--fw-ease-out)"), css.Decls("align-content: start; grid-template-rows: auto 1fr"))
	picThumbWrap  = typedSheet(css.Position("relative"), css.Overflow("hidden"), css.Bg("var(--fw-surface-alt)"))
	picThumbLink  = typedSheet(css.DisplayBlock(), css.WidthFull(), css.Radius(css.Length("0")), css.Decls("cursor: zoom-in"), ds.FocusRing)
	picThumb      = typedSheet(css.DisplayBlock(), css.WidthFull(), css.Decls("block-size: auto; aspect-ratio: 16 / 10; object-fit: cover"))
	picCorner     = typedSheet(css.Position("absolute"), css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs)")), css.PaddingX(css.Length("var(--fw-space-xs)")), css.PaddingY(css.Length("calc(var(--fw-space-2xs) * 0.5)")), css.Radius(css.Length("var(--fw-radius-sm)")), css.FontSize(css.Length("var(--fw-text-xs)")), css.FontSemibold(), css.Decls("inset-block-start: var(--fw-space-xs); inset-inline-start: var(--fw-space-xs); pointer-events: none; background: color-mix(in srgb, var(--fw-emerald) 90%, var(--fw-bg)); color: var(--fw-bg)"))
	picPickBadge  = typedSheet(css.Position("absolute"), css.DisplayInlineFlex(), css.ItemsCenter(), css.PaddingX(css.Length("var(--fw-space-xs)")), css.PaddingY(css.Length("calc(var(--fw-space-2xs) * 0.5)")), css.Radius(css.Length("var(--fw-radius-sm)")), css.FontSize(css.Length("var(--fw-text-xs)")), css.FontSemibold(), css.Decls("inset-block-start: var(--fw-space-xs); inset-inline-end: var(--fw-space-xs); pointer-events: none; background: var(--ec-cobalt); color: var(--fw-bg); font-variant-numeric: tabular-nums"))
	picCardBody   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-xs)")), css.Padding(css.Length("var(--fw-space-sm)")), css.Decls("align-content: space-between; min-inline-size: 0"))
	picCardHead   = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs)")), css.Decls("min-inline-size: 0"))
	picCardName   = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-sm)")), css.FontMedium(), css.Color("var(--fw-fg)"), css.Overflow("hidden"), css.WhiteSpace("nowrap"), css.Decls("text-overflow: ellipsis; min-inline-size: 0"))
	picCardDims   = typedSheet(css.FontSize(css.Length("var(--fw-text-xs)")), css.Color("var(--fw-fg-soft)"), css.WhiteSpace("nowrap"), css.Decls("flex: none; font-variant-numeric: tabular-nums"))
	picCardTags   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-2xs)")))
	picTagChipBtn = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.PaddingX(css.Length("var(--fw-space-xs)")), css.PaddingY(css.Length("calc(var(--fw-space-2xs) * 0.5)")), css.Border("var(--fw-border-width) solid color-mix(in srgb, var(--part, var(--ec-cobalt)) 38%, var(--fw-border))"), css.Radius(css.Length("var(--fw-radius-sm)")), css.Bg("color-mix(in srgb, var(--part, var(--ec-cobalt)) 14%, transparent)"), css.FontSize(css.Length("var(--fw-text-xs)")), css.LineHeight("var(--fw-leading-tight)"), css.Color("color-mix(in srgb, var(--part, var(--ec-cobalt)) 78%, var(--fw-fg))"), css.WhiteSpace("nowrap"), css.CursorPointer(), ds.FocusRing)
	picCardActs   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-2xs)")), css.Decls("padding-block-start: var(--fw-space-2xs); border-block-start: var(--fw-border-width) solid var(--fw-border)"))
	picMetaForm   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-xs)")), css.Padding(css.Length("var(--fw-space-sm)")), css.Bg("var(--fw-surface-alt)"), css.Radius(css.Length("var(--fw-radius-sm)")), css.Border("var(--fw-border-width) solid var(--fw-border)"))
	picMetaBtns   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")))
	blockBar      = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs)")
	videoList     = sheet("display: grid; gap: var(--fw-space-sm)")
	videoRows     = sheet("display: grid; gap: var(--fw-space-sm); margin: 0; padding: 0; list-style: none")
	videoRow      = sheet("display: grid; grid-template-columns: 8rem minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-md)", "grid-template-columns: 6rem minmax(0, 1fr)")
	videoThumb    = sheet("display: block; inline-size: 100%; aspect-ratio: 16 / 9; object-fit: cover; border-radius: var(--fw-radius-sm); background: black")
	galleryBar    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-md)")), css.PaddingX(css.Length("var(--fw-space-sm)")), css.PaddingY(css.Length("var(--fw-space-xs)")), css.Bg("var(--fw-surface)"), css.Border("var(--fw-border-width) solid var(--fw-border)"), css.Radius(css.Length("var(--fw-radius-md)")))
	galleryBarAct = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")))
	dangerZone    = sheet("display: grid; gap: var(--fw-space-sm); justify-items: start; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
)

// Pictures in a post. A figure keeps the text's measure; a banner spans the
// article, over the contents column (the article is the container its
// width is measured against); a gallery is a Widgets ImageGallery.
// Captions carry a short
// primary rule, like the rest of the site's labels.
var (
	proseChunk   = sheet("display: contents")
	picLinkStyle = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: block; inline-size: fit-content; max-inline-size: 100%; overflow: hidden; color: inherit; border-radius: var(--fw-radius-md); cursor: zoom-in"), ds.FocusRing)
	}}
	picHint    = sheet("position: absolute; inset-block-start: var(--fw-space-sm); inset-inline-end: var(--fw-space-sm); display: grid; place-items: center; inline-size: 2.25rem; block-size: 2.25rem; border-radius: var(--fw-radius-full); background: color-mix(in srgb, var(--fw-bg) 82%, transparent); color: var(--fw-fg); font-size: 1.1rem; opacity: 0; transition: opacity var(--fw-duration-fast) var(--fw-ease-out); pointer-events: none")
	picCaption = sheet("max-inline-size: 60ch; padding-inline-start: var(--fw-space-sm); border-inline-start: var(--fw-border-width-accent) solid var(--part, var(--ec-red)); font-size: var(--fw-text-md); line-height: 1.45; font-style: italic; color: var(--fw-fg-soft)")

	figureBox = sheet("display: grid; gap: var(--fw-space-sm); margin: 1.7em 0 1.9em")
	// A figure is as wide as its picture, up to the column, and reserves
	// that space before a lazy picture loads (the width comes from its
	// width attribute; browsers without typed attr() fill the column).
	figureImg = sheet("display: block; inline-size: 100%; inline-size: attr(width px, 100%); max-inline-size: 100%; block-size: auto; border-radius: var(--fw-radius-md); border: var(--fw-border-width) solid var(--fw-border-strong); background: var(--fw-surface)")

	bannerBox  = sheet("position: relative; z-index: 1; display: grid; gap: var(--fw-space-sm); inline-size: max(100%, min(100cqi, 64rem)); margin: 2.2em 0 2.4em; pointer-events: none; --part: var(--ec-cobalt)")
	bannerLink = sheet("inline-size: 100%; overflow: hidden; pointer-events: auto")
	bannerImg  = sheet("display: block; inline-size: 100%; block-size: auto; aspect-ratio: 21 / 9; max-block-size: 75vh; object-fit: cover; border-radius: var(--fw-radius-md); background: var(--fw-surface)", "aspect-ratio: 4 / 3")

	galleryBox = sheet("margin: 1.7em 0 1.9em", "--fw-size-slide: 9rem") // two in a row on phones

	// Code sits on Widgets' code colours, dark in both modes, under a
	// header in the page's own: the language in the italic label voice,
	// the file name, and Copy. A long line scrolls inside its block.
	codeBox    = sheet("display: grid; gap: 0; margin: 1.6em 0 1.8em; min-inline-size: 0; --part: var(--ec-cobalt)")
	codeHead   = sheet("display: flex; align-items: center; gap: var(--fw-space-sm); min-block-size: 2.25rem; padding: var(--fw-space-2xs, 0.25rem) 0 var(--fw-space-2xs, 0.25rem) 0.15rem; " + splashRule)
	codeLang   = sheet("font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-sm)")
	codeTitle  = sheet("min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--fw-font-code); font-size: var(--fw-text-sm)")
	codeStatus = sheet("margin-inline-start: auto; font-size: var(--fw-text-sm); font-style: italic; color: var(--fw-fg-soft)")
	codePre    = sheet("margin: 0; padding: var(--fw-space-md) 0; overflow-x: auto; background: var(--fw-code-bg); color: var(--fw-code-fg); border-radius: var(--fw-radius-md); font-family: var(--fw-font-code); font-size: 0.875rem; line-height: 1.65; tab-size: 4; -webkit-text-size-adjust: none; scrollbar-width: thin; scrollbar-color: #5A6470 transparent", "font-size: 0.8125rem")

	// A video is 16:9 across the column; a Short is 9:16 and narrower.
	videoBox    = sheet("display: grid; gap: var(--fw-space-sm); margin: 1.7em 0 1.9em; --part: var(--ec-red)")
	videoFrame  = sheet("position: relative; inline-size: 100%; aspect-ratio: 16 / 9; overflow: hidden; border-radius: var(--fw-radius-md); background: black")
	videoEl     = sheet("display: block; position: absolute; inset: 0; inline-size: 100%; block-size: 100%; background: black")
	videoPoster = sheet("position: absolute; inset: 0; display: grid; place-items: center; color: white; text-decoration: none; cursor: pointer")
	videoImg    = sheet("position: absolute; inset: 0; inline-size: 100%; block-size: 100%; object-fit: cover; opacity: 0.88")
	videoPlay   = sheet("position: relative; display: grid; place-items: center; inline-size: 4.5rem; aspect-ratio: 1; border-radius: 50%; background: var(--ec-red); color: white; font-size: 1.6rem; padding-inline-start: 0.2rem; box-shadow: 0 0.5rem 2rem rgb(0 0 0 / 0.35)", "inline-size: 3.5rem; font-size: 1.3rem")
	videoSite   = sheet("position: absolute; inset-inline-start: var(--fw-space-sm); inset-block-end: var(--fw-space-sm); padding: 0.15rem 0.55rem; border-radius: var(--fw-radius-sm); background: rgb(0 0 0 / 0.6); font-size: var(--fw-text-sm); font-style: italic")

	chartBox  = sheet("display: grid; gap: var(--fw-space-sm); margin: 1.7em 0 1.9em; min-inline-size: 0; --part: " + yellow + "; --fw-chart-1: var(--ec-cobalt); --fw-chart-2: var(--ec-red); --fw-chart-3: " + yellow)
	chartPlot = sheet("min-inline-size: 0; padding-block-start: var(--fw-space-sm); " + splashRule)
)

var picGlobals = []css.GlobalRule{
	// The viewer's counter, which is too small for the display face.
	css.Global(css.LayerBaseState, `[role="dialog"] p[role="status"]`, css.Decls("font-family: var(--fw-font-body); font-size: var(--fw-text-md)")),
	// The expand hint shows on hover and focus, and always on touch screens.
	css.Global(css.LayerBaseState, `a[aria-haspopup="dialog"]:is(:hover, :focus-visible) > span[aria-hidden]`, css.Decls("opacity: 1")),
	css.GlobalMedia(css.LayerBaseState, "(hover: none)", `a[aria-haspopup="dialog"] > span[aria-hidden]`, css.Decls("opacity: 0.9")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `a[aria-haspopup="dialog"]:hover > img`, css.Decls("transform: scale(1.025)")),

	// Code: each line is a block, so a marked line can be tinted edge to
	// edge, and the colours come from the site's primaries, lightened for
	// the dark ground (all at least 4.5:1 on --fw-code-bg).
	css.Global(css.LayerBaseState, `figure[data-ec="code"] code`, css.Decls("display: grid; min-inline-size: max-content; font: inherit")),
	css.Global(css.LayerBaseState, `figure[data-ec="code"] code > span`, css.Decls("display: block; padding-inline: var(--fw-space-md); border-inline-start: 3px solid transparent")),
	css.Global(css.LayerBaseState, `figure[data-ec="code"] code > span:empty::before`, css.Decls(`content: " "`)),
	css.Global(css.LayerBaseState, `figure[data-ec="code"] code > span[data-mark]`, css.Decls("background: rgb(143 169 240 / 0.14); border-inline-start-color: #8FA9F0")),
	css.Global(css.LayerBaseState, `figure[data-ec="code"] pre:focus-visible`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, #8FA9F0); outline-offset: 2px")),
	css.Global(css.LayerBaseState, `[data-t="k"]`, css.Decls("color: #8FA9F0")),
	css.Global(css.LayerBaseState, `[data-t="t"]`, css.Decls("color: #7FD1D8")),
	css.Global(css.LayerBaseState, `[data-t="f"]`, css.Decls("color: #FF9B8C")),
	css.Global(css.LayerBaseState, `[data-t="s"]`, css.Decls("color: #9ED6A5")),
	css.Global(css.LayerBaseState, `[data-t="n"]`, css.Decls("color: #E8B865")),
	css.Global(css.LayerBaseState, `[data-t="c"]`, css.Decls("color: #98A39D; font-style: italic")),
	css.Global(css.LayerBaseState, `[data-t="m"]`, css.Decls("color: #C7A2F2")),
	css.Global(css.LayerBaseState, `[data-t="g"]`, css.Decls("color: #FF9B8C")),
	css.Global(css.LayerBaseState, `[data-t="a"]`, css.Decls("color: #E8B865")),
	css.Global(css.LayerBaseState, `[data-t="h"]`, css.Decls("color: #8FA9F0; font-weight: 700")),
	css.Global(css.LayerBaseState, `[data-t="i"]`, css.Decls("color: #9ED6A5; background: rgb(158 214 165 / 0.1)")),
	css.Global(css.LayerBaseState, `[data-t="d"]`, css.Decls("color: #FF9B8C; background: rgb(255 155 140 / 0.1)")),
	css.Global(css.LayerBaseState, `figure > pre[data-ec="code"]`, css.Decls("padding-inline: var(--fw-space-md)")),
	css.Global(css.LayerBaseState, `figure > div > iframe`, css.Decls("position: absolute; inset: 0; inline-size: 100%; block-size: 100%; border: 0")),
	// Shorts stand up, centred and no taller than the screen.
	css.Global(css.LayerBaseState, `div[data-vertical]`, css.Decls("aspect-ratio: 9 / 16; inline-size: min(100%, 22rem, calc(80dvh * 9 / 16)); justify-self: center")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `a:has(> img) > span:first-of-type`, css.Decls("transition: transform var(--fw-duration-fast) var(--fw-ease-out)")),
	css.Global(css.LayerBaseState, `div:is([data-vertical], *) > a:is(:hover, :focus-visible) > span[aria-hidden]:first-of-type`, css.Decls("transform: scale(1.08)")),
}
