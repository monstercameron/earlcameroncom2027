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
	blogWrap = sheet("display: grid; gap: var(--fw-space-xl)")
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
	postByline  = sheet("margin: 0; display: flex; flex-wrap: wrap; gap: var(--fw-space-xs) var(--fw-space-lg); padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); font-size: var(--fw-text-md); color: var(--fw-fg-soft); font-style: italic")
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
	proseRule("h2", "margin-block: 1.8em 0.5em; font-family: var(--fw-font-display); font-weight: 400; font-size: 2.1rem; line-height: 1.1; scroll-margin-top: 6rem"),
	proseRule("h3", "margin-block: 1.5em 0.4em; font-weight: 600; font-size: 1.3rem; line-height: 1.25; scroll-margin-top: 6rem"),
	proseRule(":is(h4, h5, h6)", "margin-block: 1.3em 0.3em; font-weight: 600; font-size: 1.1rem; scroll-margin-top: 6rem"),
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
}

// The editor.
var (
	adminNarrow   = sheet("display: grid; gap: var(--fw-space-lg); max-inline-size: 30rem; padding-block: var(--fw-space-lg)")
	adminWide     = sheet("display: grid; gap: var(--fw-space-xl); padding-block: var(--fw-space-lg)")
	adminTop      = sheet("display: flex; flex-wrap: wrap; align-items: end; justify-content: space-between; gap: var(--fw-space-md)")
	adminTitle    = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: clamp(2.4rem, 5vw, 3.5rem); line-height: 1")
	adminForm     = sheet("display: grid; gap: var(--fw-space-lg)")
	adminSet      = sheet("display: grid; gap: var(--fw-space-md); margin: 0; padding: var(--fw-space-md) 0 0; border: 0; border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	adminLegend   = sheet("padding: 0; font-weight: 600; font-size: var(--fw-text-lg)")
	qrRow         = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-lg); align-items: center")
	qrBox         = sheet("display: block; inline-size: 11rem; block-size: 11rem; border-radius: var(--fw-radius-sm)")
	keyText       = sheet(`margin: 0; font-family: ui-monospace, "JetBrains Mono", Menlo, Consolas, monospace; font-size: var(--fw-text-lg); letter-spacing: 0.04em; overflow-wrap: anywhere; user-select: all`)
	adminList     = sheet("display: grid; gap: var(--fw-space-lg); margin: 0; padding: 0; list-style: none; max-inline-size: 52rem")
	adminRow      = sheet("display: grid; padding-block-start: var(--fw-space-sm); " + splashRule)
	adminRowTitle = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: var(--fw-text-2xl); line-height: 1.1")
	stateMark     = sheet("font-style: normal; font-weight: 600; color: var(--fw-fg)")
	saveState     = sheet("font-style: italic; color: var(--fw-fg-soft); font-size: var(--fw-text-sm); margin-inline-end: var(--fw-space-sm)")

	editorWrap   = sheet("display: grid; gap: var(--fw-space-lg); padding-block: var(--fw-space-lg)")
	editorMeta   = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-md) var(--fw-space-lg); align-items: start", "grid-template-columns: minmax(0, 1fr)")
	editorPanes  = sheet("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-lg); align-items: start", "grid-template-columns: minmax(0, 1fr)")
	editorPane   = sheet("display: grid; gap: var(--fw-space-sm); min-inline-size: 0")
	previewPane  = sheet("container-type: inline-size; position: sticky; top: 5.5rem; max-block-size: calc(100vh - 7rem); overflow: auto; padding: var(--fw-space-md) var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-md)", "position: static; max-block-size: none")
	paneTitle    = sheet("margin: 0; font-weight: 600; font-size: var(--fw-text-lg)")
	bodyField    = sheet(`font-family: ui-monospace, "JetBrains Mono", Menlo, Consolas, monospace; font-size: 0.95rem; line-height: 1.6`)
	picturesBox  = sheet("display: grid; gap: var(--fw-space-md); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	pictureGrid  = sheet("display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: var(--fw-space-md)")
	pictureCard  = sheet("margin: 0; display: grid; gap: var(--fw-space-xs); align-content: start")
	pictureThumb = sheet("display: block; inline-size: 100%; block-size: auto; aspect-ratio: 4 / 3; object-fit: cover; border-radius: var(--fw-radius-sm); border: var(--fw-border-width) solid var(--fw-border-strong); background: var(--fw-surface-alt)")
	blockBar     = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs)")
	videoList    = sheet("display: grid; gap: var(--fw-space-sm)")
	videoRows    = sheet("display: grid; gap: var(--fw-space-sm); margin: 0; padding: 0; list-style: none")
	videoRow     = sheet("display: grid; grid-template-columns: 8rem minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-md)", "grid-template-columns: 6rem minmax(0, 1fr)")
	videoThumb   = sheet("display: block; inline-size: 100%; aspect-ratio: 16 / 9; object-fit: cover; border-radius: var(--fw-radius-sm); background: black")
	pictureActs  = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs)")
	galleryBar   = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm)")
	dangerZone   = sheet("display: grid; gap: var(--fw-space-sm); justify-items: start; padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
)

// Pictures in a post. A figure keeps the text's measure; a banner spans the
// article, over the contents column (the article is the container its
// width is measured against); a gallery is a tight grid whose first picture
// leads when there are three or five or more. Captions carry a short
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

	galleryBox  = sheet("margin: 1.7em 0 1.9em; --part: " + yellow)
	galleryGrid = sheet("display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); grid-auto-flow: dense; gap: var(--fw-space-xs); margin: 0; padding: 0; list-style: none", "grid-template-columns: repeat(2, minmax(0, 1fr))")
	galleryCell = sheet("min-inline-size: 0; margin: 0")
	galleryLink = sheet("inline-size: 100%; block-size: 100%; border-radius: var(--fw-radius-sm); overflow: hidden")
	galleryImg  = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; inline-size: 100%; block-size: 100%; aspect-ratio: 1; object-fit: cover; background: var(--fw-surface)"),
			css.Media(motionOK, css.Decls("transition: transform var(--fw-duration-moderate) var(--fw-ease-out)")))
	}}

	// The viewer fills the screen, dark whatever the page's mode, so the
	// picture is the only thing lit.
	viewerBox    = sheet("position: fixed; inset: 0; inline-size: 100vw; block-size: 100dvh; max-inline-size: none; max-block-size: none; margin: 0; padding: 0; border: 0; background: color-mix(in srgb, black 97%, transparent); backdrop-filter: blur(18px); color: var(--fw-fg); overscroll-behavior: contain")
	viewerFrame  = sheet("display: grid; grid-template-rows: minmax(0, 1fr) auto; block-size: 100%")
	viewerStage  = sheet("display: grid; place-items: center; min-block-size: 0; padding: var(--fw-space-lg) var(--fw-space-lg) 0; touch-action: pan-y pinch-zoom; cursor: zoom-out; user-select: none", "padding: var(--fw-space-sm) 0 0")
	viewerFigure = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; justify-items: center; gap: var(--fw-space-sm); margin: 0; min-block-size: 0; max-block-size: 100%; cursor: auto"),
			css.Media(motionOK, css.Decls("animation: ec-pic-in var(--fw-duration-moderate) var(--fw-ease-out) backwards")))
	}}
	viewerImg     = sheet("display: block; inline-size: auto; block-size: auto; max-inline-size: 100%; max-block-size: calc(100dvh - 9rem); object-fit: contain; border-radius: var(--fw-radius-sm)", "border-radius: 0; max-block-size: calc(100dvh - 8rem)")
	viewerCaption = sheet("max-inline-size: 60ch; padding-inline: var(--fw-space-md); text-align: center; font-style: italic; font-size: var(--fw-text-md); line-height: 1.4; color: var(--fw-fg-soft)")
	viewerBar     = sheet("display: flex; align-items: center; justify-content: space-between; gap: var(--fw-space-md); padding: var(--fw-space-sm) var(--fw-space-lg) max(var(--fw-space-sm), env(safe-area-inset-bottom))", "padding-inline: var(--fw-space-md)")
	viewerCount   = sheet("margin: 0; font-variant-numeric: tabular-nums; font-size: var(--fw-text-sm); color: var(--fw-fg-soft)")
	viewerActs    = sheet("display: flex; gap: var(--fw-space-xs)")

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
	css.Keyframes("ec-pic-in", css.KeyframeStop{Offset: "from", Rules: []css.Rule{css.Decls("opacity: 0; transform: scale(0.985)")}}),
	// The page stays put behind the viewer.
	css.Global(css.LayerBaseState, `:root:has(dialog[open])`, css.Decls("overflow: hidden")),
	css.Global(css.LayerBaseState, `dialog[data-theme]::backdrop`, css.Decls("background: transparent")),
	// The expand hint shows on hover and focus, and always on touch screens.
	css.Global(css.LayerBaseState, `a[aria-haspopup="dialog"]:is(:hover, :focus-visible) > span[aria-hidden]`, css.Decls("opacity: 1")),
	css.GlobalMedia(css.LayerBaseState, "(hover: none)", `a[aria-haspopup="dialog"] > span[aria-hidden]`, css.Decls("opacity: 0.9")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `a[aria-haspopup="dialog"]:hover > img`, css.Decls("transform: scale(1.025)")),
	// Galleries of three: the first picture leads, two high.
	css.Global(css.LayerBaseState, `ul[data-count="3"]`, css.Decls("grid-template-columns: repeat(2, minmax(0, 1fr))")),
	css.Global(css.LayerBaseState, `ul[data-count="3"] > li:first-child`, css.Decls("grid-row: span 2; position: relative")),
	css.Global(css.LayerBaseState, `ul[data-count="3"] > li:first-child > a`, css.Decls("position: absolute; inset: 0")),
	css.Global(css.LayerBaseState, `ul[data-count="3"] > li:first-child img`, css.Decls("aspect-ratio: auto")),
	// Two and four sit in pairs; five and more lead with a large square.
	css.Global(css.LayerBaseState, `ul:is([data-count="2"], [data-count="4"])`, css.Decls("grid-template-columns: repeat(2, minmax(0, 1fr))")),
	css.Global(css.LayerBaseState, `ul[data-count="5"] > li:first-child`, css.Decls("grid-column: span 2; grid-row: span 2")),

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
