package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The chat page fills the window: the list on the left, the conversation in
// a reading column, the composer under it. The site's faces and primaries
// carry over; the four notes of the signature play while the model thinks.
var (
	chatFrame      = sheet("block-size: 100dvh; overflow: hidden")
	chatShell      = sheet("display: grid; grid-template-columns: 17.5rem minmax(0, 1fr); block-size: 100dvh; min-block-size: 0; overflow: hidden", "grid-template-columns: minmax(0, 1fr)")
	chatSide       = sheet("display: grid; grid-template-rows: auto auto auto minmax(0, 1fr) auto; gap: var(--fw-space-sm); min-block-size: 0; padding: var(--fw-space-sm) var(--fw-space-sm) var(--fw-space-md); background: var(--fw-surface); border-inline-end: var(--fw-border-width) solid var(--fw-border)", "position: fixed; inset-block: 0; inset-inline-start: 0; z-index: 30; inline-size: min(19rem, 86vw); visibility: hidden; transform: translateX(-100%)")
	chatVeil       = sheet("display: none", "position: fixed; inset: 0; z-index: 20; background: rgb(0 0 0 / 0.5); display: none")
	chatSideTop    = sheet("display: flex; align-items: center; justify-content: space-between; min-block-size: 2.75rem; padding-inline: var(--fw-space-xs)")
	chatBrand      = sheet("font-family: var(--fw-font-display); font-size: 1.5rem; color: var(--fw-fg); text-decoration: none")
	chatList       = sheet("min-block-size: 0; overflow-y: auto; overflow-anchor: none; overscroll-behavior: contain; scrollbar-width: thin; display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; gap: 0.1rem")
	chatDay        = sheet("margin: var(--fw-space-md) 0 var(--fw-space-2xs, 0.25rem); padding-inline: var(--fw-space-sm); font-size: var(--fw-text-sm); font-weight: 400; font-style: italic; color: var(--fw-fg-soft)")
	chatNaming     = sheet("display: flex; align-items: center; gap: 0.6rem; margin: 0; padding: 0.35rem 0.6rem; min-block-size: 2.25rem; font-style: italic; color: var(--fw-fg-soft)")
	chatRowBox     = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; border-radius: var(--fw-radius-sm)")
	chatFoldHead   = sheet("margin-block-start: var(--fw-space-sm); min-block-size: 2.25rem")
	chatFoldName   = sheet("margin: 0; font: inherit; min-inline-size: 0")
	chatFold       = sheet("display: flex; align-items: center; gap: 0.4rem; min-block-size: 1.9rem; inline-size: 100%; padding: 0.2rem var(--fw-space-sm); border: 0; background: none; color: var(--fw-fg-soft); font: inherit; font-size: var(--fw-text-sm); font-style: normal; font-weight: 600; text-align: start; cursor: pointer; border-radius: var(--fw-radius-sm)")
	chatFoldMark   = sheet("display: inline-block; inline-size: 0.7em; font-style: normal; font-size: 1.25em; line-height: 1; text-align: center")
	chatShelfList  = sheet("margin: 0; padding: 0; list-style: none; display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.1rem")
	chatShelfRow   = sheet("grid-template-columns: auto minmax(0, 1fr) auto")
	chatShelfChats = sheet("margin-inline-start: 0.95rem; padding-inline-start: 0.4rem; border-inline-start: var(--fw-border-width) solid var(--fw-border)")
	chatHint       = sheet("margin: 0; padding: 0.3rem var(--fw-space-sm); font-size: var(--fw-text-sm); color: var(--fw-fg-soft)")
	chatLink       = sheet("display: block; padding: 0.4rem var(--fw-space-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fw-text-md); line-height: 1.4; color: var(--fw-fg); text-decoration: none; border-radius: var(--fw-radius-sm)")
	chatConfirm    = sheet("display: grid; gap: var(--fw-space-xs); padding: var(--fw-space-sm); border-radius: var(--fw-radius-sm); background: var(--fw-surface-alt); font-size: var(--fw-text-md)")
	chatDot        = sheet("display: inline-block; inline-size: 0.5rem; block-size: 0.5rem; margin-inline-start: 0.5rem; border-radius: 50%; background: var(--part, var(--fw-emerald))")
	chatSideEnd    = sheet("padding: var(--fw-space-xs) var(--fw-space-sm) 0; border-block-start: var(--fw-border-width) solid var(--fw-border); font-size: var(--fw-text-sm)")

	chatMain       = sheet("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); min-inline-size: 0; min-block-size: 0")
	chatCol        = sheet("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) auto; min-inline-size: 0; min-block-size: 0; outline: none")
	chatBar        = sheet("display: flex; align-items: center; gap: var(--fw-space-sm); min-block-size: 3.5rem; padding-inline: var(--fw-space-md)", "min-block-size: 3.25rem; padding-inline: var(--fw-space-sm)")
	chatTitle      = sheet("flex: 0 1 auto; min-inline-size: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fw-text-base); font-weight: 500; color: var(--fw-fg-soft)")
	chatOnlyNarrow = sheet("display: none", "display: contents")
	chatOnlyWide   = sheet("display: contents", "display: none")
	chatScroll     = sheet("min-block-size: 0; overflow-y: auto; overflow-anchor: none; overscroll-behavior: contain; scrollbar-gutter: stable both-edges; outline: none")
	chatThread     = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xl); max-inline-size: 46rem; min-block-size: 100%; align-content: start; margin-inline: auto; padding: var(--fw-space-md) var(--fw-space-md) var(--fw-space-xl)", "gap: var(--fw-space-lg)")
	chatEmpty      = sheet("display: grid; justify-items: start; align-content: center; gap: var(--fw-space-md); min-block-size: 50dvh")
	chatHello      = sheet("margin: 0; font-family: var(--fw-font-display); font-size: clamp(2.5rem, 6vw, 4rem); line-height: 1; text-wrap: balance")

	chatMine      = sheet("display: grid; justify-items: end; gap: var(--fw-space-xs); min-inline-size: 0")
	chatSaid      = sheet("margin: 0; margin-inline-start: auto; inline-size: fit-content; max-inline-size: min(100%, 36rem); padding: 0.7rem 1rem; background: color-mix(in oklab, var(--ec-accent, var(--fw-surface)) 18%, var(--fw-surface)); border: var(--fw-border-width) solid var(--ec-accent, var(--fw-border)); border-radius: var(--fw-radius-md); white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--fw-text-base); line-height: 1.55")
	chatEditBox   = sheet("display: grid; gap: var(--fw-space-sm); inline-size: min(100%, 36rem)")
	chatReply     = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); min-inline-size: 0")
	chatThink     = sheet("color: var(--fw-fg-soft); font-size: var(--fw-text-md)")
	chatThinkText = sheet("margin: var(--fw-space-xs) 0 0; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-border-width-accent) solid var(--fw-border-strong); max-block-size: 22rem; overflow-y: auto; white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--fw-text-md); line-height: 1.55")
	chatActs      = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs); margin-inline-start: -0.5rem")
	chatActsMine  = sheet("justify-content: end; margin-inline: 0 -0.5rem")
	chatVersions  = sheet("display: inline-flex; align-items: center; gap: 0.15rem; font-size: var(--fw-text-sm); font-variant-numeric: lining-nums tabular-nums; color: var(--fw-fg-soft)")

	chatFiles = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-sm); margin: 0; padding: 0; list-style: none; align-items: center")
	chatPic   = sheet("display: block; max-inline-size: 14rem; max-block-size: 11rem; border-radius: var(--fw-radius-sm); border: var(--fw-border-width) solid var(--fw-border-strong)")
	// The gallery takes its thumbnail width from --fw-size-slide: this one
	// puts two in a row on phones.
	chatGallery = sheet("inline-size: 100%; margin-block: var(--fw-space-xs); --fw-size-slide: 9rem")
	openerLink  = &ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; border-radius: var(--fw-radius-sm); cursor: zoom-in"), ds.FocusRing)
	}}
	chatDoc  = sheet("display: inline-block; max-inline-size: 16rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 0.35rem 0.75rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); color: var(--fw-fg); text-decoration: none; font-size: var(--fw-text-md)")
	chatChip = sheet("display: flex; align-items: start; gap: 0.15rem")

	chatTalk        = sheet("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr) auto; min-inline-size: 0; min-block-size: 0")
	chatPlaces      = sheet("margin: 0; padding: var(--fw-space-xs) 0 0; list-style: none; border-block-start: var(--fw-border-width) solid var(--fw-border); display: grid; grid-template-columns: 1fr 1fr")
	chatPlace       = sheet("display: block; padding: 0.3rem var(--fw-space-sm); font-size: var(--fw-text-md); color: var(--fw-fg); text-decoration: none; border-radius: var(--fw-radius-sm)")
	chatFilter      = sheet("display: flex; align-items: center; justify-content: space-between; gap: var(--fw-space-xs); padding-inline: var(--fw-space-sm) 0; font-style: italic; color: var(--fw-fg-soft)")
	chatSay         = sheet("margin: 0; font-size: var(--fw-text-md); color: var(--fw-fg-soft)")
	chatNotMine     = sheet("margin-inline-start: auto; max-inline-size: min(100%, 36rem); min-inline-size: 0")
	chatNotMineText = sheet("margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--fw-text-md); color: var(--fw-fg-soft)")
	chatQuotes      = sheet("display: grid; gap: var(--fw-space-2xs); min-inline-size: 0")
	chatQuote       = sheet("margin: 0 0 var(--fw-space-xs) auto; max-inline-size: min(100%, 36rem); padding-inline-start: var(--fw-space-sm); border-inline-start: var(--fw-border-width-accent) solid var(--fw-border-strong); color: var(--fw-fg-soft); font-size: var(--fw-text-md); display: -webkit-box; -webkit-line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden")
	chatTool        = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); min-inline-size: 0")
	chatIO          = sheet("margin: var(--fw-space-xs) 0 0; padding: 0.7rem 0.9rem; max-block-size: 18rem; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; background: var(--fw-code-bg); color: var(--fw-code-fg); border-radius: var(--fw-radius-sm); font-family: var(--fw-font-code); font-size: 0.8125rem; font-style: normal; line-height: 1.55")
	chatIOTall      = sheet("max-block-size: none")
	chatSources     = sheet("margin: var(--fw-space-xs) 0 0; padding-inline-start: 1.2rem; display: grid; gap: 0.3rem; font-size: var(--fw-text-md)")
	chatDocCard     = sheet("display: grid; justify-items: start; gap: 0.15rem; inline-size: 100%; padding: var(--fw-space-sm) var(--fw-space-md); text-align: start; font: inherit; color: var(--fw-fg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-inline-start: var(--fw-border-width-accent) solid var(--ec-cobalt); border-radius: var(--fw-radius-sm); cursor: pointer")
	chatChipText    = sheet("min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fw-text-md); font-style: italic; padding-inline-start: 0.5rem; align-self: center")
	chatSlash       = sheet("display: grid; background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); overflow: hidden")
	chatSlashRow    = sheet("display: flex; gap: var(--fw-space-sm); align-items: baseline; padding: 0.5rem 0.9rem; border: 0; background: transparent; color: var(--fw-fg); font: inherit; text-align: start; cursor: pointer; min-inline-size: 0; white-space: nowrap; overflow: hidden")

	chatStack    = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md)")
	chatLead     = sheet("margin: 0; font-size: var(--fw-text-lg); line-height: 1.5; max-inline-size: 38rem; text-wrap: pretty")
	chatForm     = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md); padding-block: var(--fw-space-sm)")
	chatCard     = sheet("display: grid; gap: var(--fw-space-xs); padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	chatCardName = sheet("margin: 0; font-size: var(--fw-text-xl); font-weight: 600; line-height: 1.2")
	chatHead     = sheet("margin: var(--fw-space-lg) 0 0; padding-block-start: var(--fw-space-xs); background: " + splashTop + "; font-family: var(--fw-font-display); font-weight: 400; font-size: var(--fw-text-xl); line-height: 1.1")
	chatSub      = sheet("margin: 0; font-size: var(--fw-text-base); font-weight: 600")
	chatRows2    = sheet("margin: 0; padding: 0; list-style: none; display: grid")
	chatLine     = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: end; gap: var(--fw-space-sm); padding-block: 0.35rem; overflow-wrap: anywhere")
	longBox      = sheet("min-inline-size: 0; margin-block-end: calc(-1 * var(--ec-row-gap))")
	longRow      = sheet("min-inline-size: 0; padding-block-end: var(--ec-row-gap)")
	longGap      = sheet("block-size: var(--ec-gap)")
	gapTurns     = sheet("--ec-row-gap: var(--fw-space-xl)", "--ec-row-gap: var(--fw-space-lg)")
	gapChats     = sheet("--ec-row-gap: 0.1rem")
	gapDocs      = sheet("--ec-row-gap: var(--fw-space-md)")
	chatStub     = sheet("block-size: var(--ec-gap); border-radius: var(--fw-radius-md); background: var(--fw-surface); opacity: 0.6")
	chatFact     = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-sm); padding-block: 0.35rem; overflow-wrap: anywhere")
	chatKeys     = sheet("margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 0.3rem var(--fw-space-lg)")

	chatSheet    = sheet("min-inline-size: 0; min-block-size: 0; display: grid", "position: fixed; inset: 0; z-index: 25; background: var(--fw-bg); visibility: hidden; transform: translateX(100%)")
	chatDocBox   = sheet("min-inline-size: 0; min-block-size: 0; display: grid; border-inline-start: var(--fw-border-width) solid var(--fw-border); background: var(--fw-surface)")
	chatDocCol   = sheet("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto auto minmax(0, 1fr); gap: var(--fw-space-xs); min-inline-size: 0; min-block-size: 0; block-size: 100%; padding: var(--fw-space-sm) var(--fw-space-md) 0")
	chatDocTop   = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center")
	chatDocName  = sheet("margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fw-text-lg); font-weight: 600")
	chatDocBody  = sheet("min-block-size: 0; overflow: auto; padding-block: var(--fw-space-sm) var(--fw-space-lg)")
	chatTabLink  = sheet("display: inline-flex; align-items: center; min-block-size: 2rem; padding-inline: 0.6rem; border-radius: var(--fw-radius-sm); font-size: var(--fw-text-sm); color: inherit; text-decoration: none")
	chatShareBox = sheet("gap: var(--fw-space-sm); padding-block: 0")
	chatAddress  = sheet("margin: 0; padding: var(--fw-space-xs) var(--fw-space-sm); background: var(--fw-surface-alt); border-radius: var(--fw-radius-sm); font-family: var(--fw-font-code); font-size: var(--fw-text-xs); overflow-wrap: anywhere; user-select: all")
	chatDocFrom  = sheet("margin-inline-start: 0")
	chatUnder    = sheet("padding-inline: 0.25rem; text-decoration: underline; text-underline-offset: 0.2em")
	chatLeadIn   = sheet("margin: 0")
	chatDocRow   = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-xs)")
	chatFrameBox = sheet("block-size: 100%; min-block-size: 20rem; border-radius: var(--fw-radius-sm); overflow: hidden; background: white")

	chatDock      = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); inline-size: 100%; max-inline-size: 48rem; margin-inline: auto; padding: 0 var(--fw-space-md) max(var(--fw-space-sm), env(safe-area-inset-bottom))", "padding-inline: var(--fw-space-sm)")
	chatBox       = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); padding: var(--fw-space-sm); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); box-shadow: var(--fw-shadow-md)")
	chatTools     = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm)", "gap: var(--fw-space-xs)")
	chatSpace     = sheet("flex: 1")
	chatTyping    = sheet("display: grid; grid-template-columns: minmax(0, 1fr); align-items: start")
	chatGuess     = sheet("grid-area: 1 / 1; padding: 0.35rem 0.5rem; font-size: var(--fw-text-base); line-height: 1.5; white-space: pre-wrap; overflow-wrap: break-word; color: var(--fw-fg-soft); pointer-events: none")
	chatGuessGap  = sheet("visibility: hidden")
	chatGuessKey  = sheet("pointer-events: auto; padding: 0 0.4rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); background: none; color: var(--fw-fg-soft); font: inherit; font-size: var(--fw-text-sm); line-height: 1.4; cursor: pointer")
	chatPickSm    = sheet("min-block-size: 2rem; font-size: 0.9375rem; font-weight: 500; color: var(--fw-fg)")
	chatPick      = sheet("white-space: nowrap; display: inline-flex; align-items: center; gap: 0.4rem; min-block-size: 2.25rem; padding-inline: 0.5rem; border-radius: var(--fw-radius-sm); cursor: pointer; font-size: var(--fw-text-md); color: var(--fw-fg-soft)")
	chatQueue     = sheet("display: grid; gap: 0.15rem; padding: var(--fw-space-xs) var(--fw-space-sm); border-inline-start: var(--fw-border-width-accent) solid var(--fw-border-strong)")
	chatWaiting   = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-xs)", "grid-template-columns: minmax(0, 1fr); gap: 0")
	chatDraftText = sheet("margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.6")
	chatWaitActs  = sheet("display: flex; flex-wrap: nowrap")
	chatTitleBox    = typedSheet(css.Decls("flex: 1; min-inline-size: 0"), css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")))
	chatOptionsWrap = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.Decls("flex: none"))
	chatBarActs     = typedSheet(css.DisplayInlineFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.Decls("flex: none"))
	chatIdeas     = sheet("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs)")
	chatIdea      = sheet("max-inline-size: 100%; padding: 0.4rem 0.85rem; font: inherit; font-size: var(--fw-text-md); line-height: 1.4; text-align: start; color: var(--fw-fg); background: transparent; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); cursor: pointer")
	chatWholeRow  = sheet("inline-size: 100%; border-radius: var(--fw-radius-sm)")
	chatFound     = sheet("display: grid; gap: 0.1rem; padding-block: 0.5rem; border-block-end: var(--fw-border-width) solid var(--fw-border); overflow-wrap: anywhere")
	chatFoundLink = sheet("color: inherit; text-decoration-thickness: 1px; text-underline-offset: 0.2em")
	chatDropping  = sheet("position: fixed; inset: 0; z-index: 60; display: grid; place-content: center; background: color-mix(in oklab, var(--fw-bg) 88%, transparent); font-family: var(--fw-font-display); font-size: 2rem; pointer-events: none")
	chatOut       = sheet("display: contents") // no place in the grid
	chatJump      = sheet("display: flex; justify-content: center")
	chatVoice     = sheet("display: grid; gap: var(--fw-space-xs); padding: var(--fw-space-md); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md)")
	chatVoiceText = sheet("margin: 0; min-block-size: 1.5em; font-size: var(--fw-text-lg); line-height: 1.4")
	chatGrid      = sheet("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(12rem, 100%), 1fr)); gap: var(--fw-space-md)")
	chatHued      = sheet("padding-inline-start: var(--fw-space-md); border-inline-start: 0.3rem solid var(--part, transparent)")
	chatBench     = sheet("display: grid; gap: var(--fw-space-md)")
	chatBenchCode = sheet("min-inline-size: 0")
	chatCode      = sheet("display: flex; max-block-size: 70dvh; overflow: auto; background: var(--fw-code-bg); color: var(--fw-code-fg); border-radius: var(--fw-radius-md); scrollbar-width: thin; scrollbar-color: #5A6470 transparent")
	chatBenchPage = sheet("block-size: 60dvh; border: var(--fw-border-width) solid var(--fw-border-strong)", "block-size: 45dvh")
	chatWrong     = sheet("margin: 0; font-size: var(--fw-text-md); overflow-wrap: anywhere")
	chatLook      = sheet("overflow: hidden; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); inline-size: 20rem; max-inline-size: 100%; block-size: 12.5rem")
	chatInline    = sheet("margin: 0; min-inline-size: 0; display: grid; gap: var(--fw-space-xs)")
	chatCite      = sheet("position: fixed; z-index: 40; inset-block-start: var(--ec-y); inset-inline-start: var(--ec-x); inline-size: min(22rem, calc(100vw - 1rem)); display: grid; gap: 0.2rem; padding: var(--fw-space-sm) var(--fw-space-md); background: var(--fw-surface); color: var(--fw-fg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); box-shadow: var(--fw-shadow-md); font-size: var(--fw-text-md); line-height: 1.4; overflow-wrap: anywhere")
	chatCiteText  = sheet("margin: 0.2rem 0 0; color: var(--fw-fg-soft); display: -webkit-box; -webkit-line-clamp: 6; -webkit-box-orient: vertical; overflow: hidden")
	chatCited     = sheet("margin: 0; padding: var(--fw-space-xs) var(--fw-space-sm); border-inline-start: 4px solid " + yellow + "; font-style: italic; overflow-wrap: anywhere")
	chatPages     = sheet("margin: 0; padding: 0; list-style: none; display: grid; gap: var(--fw-space-md); justify-items: center")
	chatLeaf      = sheet("display: block; inline-size: min(100%, 58rem); block-size: auto; border: var(--fw-border-width) solid var(--fw-border-strong); background: white")
	chatNoteList  = sheet("margin: var(--fw-space-lg) 0 0; padding: var(--fw-space-md) 0 0; list-style: none; display: grid; gap: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border-strong)")
	chatRemark    = sheet("display: grid; gap: 0.25rem; overflow-wrap: anywhere")
	chatDocAsk    = sheet("display: grid; gap: var(--fw-space-xs); padding: var(--fw-space-sm); background: var(--fw-surface-alt); border-radius: var(--fw-radius-md)")
	chatDocErr    = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm); padding: var(--fw-space-xs) var(--fw-space-sm); border-inline-start: var(--fw-border-width-accent) solid var(--ec-red); font-size: var(--fw-text-md); overflow-wrap: anywhere; margin-block-end: var(--fw-space-sm)")
	chatLeft      = sheet("margin-inline: 0")
	chatDiffPart  = sheet("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: var(--fw-space-xs); margin-block: 0.25rem")
	chatDiffGap   = sheet("display: block; padding-block: 0.25rem; font-family: var(--fw-font-body); font-style: italic; color: var(--fw-fg-soft)")
	chatDiff      = sheet("margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-family: var(--fw-font-code); font-size: 0.8125rem; line-height: 1.6")
	chatRich      = sheet("outline: none; min-block-size: 12rem")
	chatRichBar   = sheet("position: sticky; inset-block-start: calc(-1 * var(--fw-space-sm)); z-index: 2; display: flex; flex-wrap: wrap; gap: 0.15rem; padding-block: var(--fw-space-xs); background: var(--fw-surface); border-block-end: var(--fw-border-width) solid var(--fw-border)")
	// Cards in a reply.
	chatSlip       = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md); min-inline-size: 0; padding: var(--fw-space-md) var(--fw-space-lg) var(--fw-space-lg); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); overflow-wrap: anywhere", "padding: var(--fw-space-md)")
	chatSlipTitle  = sheet("margin: 0; font-family: var(--fw-font-display); font-weight: 400; font-size: 1.75rem; line-height: 1.1; text-wrap: balance")
	chatSlipActs   = sheet("margin-block-start: var(--fw-space-md); margin-inline-start: 0")
	chatAsk        = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); margin: 0; padding: 0; border: 0; min-inline-size: 0")
	chatChoice     = sheet("max-inline-size: 100%; padding: 0.4rem 0.85rem; font: inherit; font-size: var(--fw-text-md); line-height: 1.4; text-align: start; color: var(--fw-fg); background: transparent; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); cursor: pointer")
	chatRank       = sheet("margin: 0; padding: 0; list-style: none; display: grid; gap: 0.25rem")
	chatRankRow    = sheet("display: grid; grid-template-columns: 1.2rem minmax(0, 1fr) auto auto; align-items: center; gap: var(--fw-space-xs); padding-inline-start: 0.6rem; border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-sm)")
	chatPlan       = sheet("margin: 0; padding-inline-start: 1.4em; display: grid; gap: 0.5rem; line-height: 1.5")
	chatQuizAsk    = sheet("margin: 0; font-size: var(--fw-text-lg); line-height: 1.4; text-wrap: pretty")
	chatQuizOpts   = sheet("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs)")
	chatFlash      = sheet("display: grid; place-items: center; gap: var(--fw-space-sm); min-block-size: 12rem; inline-size: 100%; padding: var(--fw-space-lg) var(--fw-space-md); font: inherit; color: var(--fw-fg); background: var(--fw-bg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); cursor: pointer; text-align: center")
	chatFlashText  = sheet("margin: 0; align-self: end; font-size: 1.5rem; line-height: 1.3; text-wrap: balance; white-space: pre-wrap")
	chatClock      = sheet("font-variant-numeric: lining-nums tabular-nums; font-weight: 600; white-space: nowrap")
	chatNow        = sheet("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md); line-height: 1.4")
	chatNowTemp    = sheet("font-family: var(--fw-font-display); font-size: 3.5rem; line-height: 1; font-variant-numeric: lining-nums")
	chatWeather    = sheet("margin: 0; padding: 0; list-style: none; display: grid")
	chatWeatherRow = sheet("display: grid; grid-template-columns: 6.5rem minmax(0, 1fr) 5.5rem auto; gap: var(--fw-space-sm); padding-block: 0.3rem; border-block-start: var(--fw-border-width) solid var(--fw-border)", "grid-template-columns: 5.5rem minmax(0, 1fr) auto; font-size: var(--fw-text-md)")
	chatMapBox     = sheet("position: relative; overflow: clip; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); background: #aad3df")
	chatMap        = sheet("display: block; inline-size: 100%; block-size: 19rem; touch-action: pan-y pinch-zoom; cursor: grab; user-select: none", "block-size: 15rem")
	chatPin        = sheet("cursor: pointer; font: 700 15px/1 var(--fw-font-sans, sans-serif); outline: none")
	chatMapTools   = sheet("position: absolute; inset-block-start: var(--fw-space-xs); inset-inline-end: var(--fw-space-xs); display: grid; gap: 0.25rem")
	chatMapKey     = sheet("min-inline-size: 2.25rem; block-size: 2.25rem; padding: 0 0.4rem; font: inherit; font-size: var(--fw-text-md); line-height: 1; color: var(--fw-fg); background: var(--fw-bg); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); cursor: pointer")
	chatMapBy      = sheet("position: absolute; inset-block-end: 0; inset-inline-end: 0; padding: 0.1rem 0.4rem; font-size: var(--fw-text-sm); line-height: 1.4; color: #1D2327; background: rgb(255 255 255 / 0.85); text-decoration: none")
	chatSpotRow    = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--fw-space-sm); padding-block: 0.5rem; border-block-start: var(--fw-border-width) solid var(--fw-border)")
	chatPlaceNum   = sheet("inline-size: 1.9rem; block-size: 1.9rem; padding: 0; font: inherit; font-size: var(--fw-text-md); font-variant-numeric: lining-nums; font-weight: 600; color: var(--fw-fg); background: none; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: 50%; cursor: pointer")
	chatPlaceText  = sheet("display: grid; gap: 0.1rem; line-height: 1.45; overflow-wrap: anywhere")
	chatPlaceLinks = sheet("display: flex; flex-wrap: wrap; gap: 0.1rem var(--fw-space-sm); margin-inline-start: -0.25rem")
	chatRain       = sheet("text-align: end", "display: none")
	chatArg        = sheet("margin: 0; white-space: pre-wrap; max-block-size: 12rem; overflow-y: auto")
	chatTodoBox    = sheet("display: grid; gap: var(--fw-space-xs); padding-block: var(--fw-space-xs)")
	chatTodo       = sheet("margin: 0; padding: 0; list-style: none; display: grid; gap: 0.35rem; line-height: 1.45")
	chatTodoRow    = sheet("display: flex; align-items: flex-start; gap: var(--fw-space-sm)")
	chatTodoMark   = sheet("display: inline-grid; place-items: center; flex: none; inline-size: 1.15em; block-size: 1.15em; margin-block-start: 0.15em; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: 50%; font-size: 0.85em; line-height: 1")
	chatStepNote   = sheet("margin: 0; font-size: var(--fw-text-md); font-style: italic; color: var(--fw-fg-soft)")

	chatNote = sheet("margin: 0; text-align: center; font-size: var(--fw-text-xs); color: var(--fw-fg-soft)")
)

// wideScreen is where the list sits beside the conversation.
var wideScreen = "(min-width: " + ds.Value("--fw-bp-md") + ")"

var chatGlobals = []css.GlobalRule{
	css.Global(css.LayerBaseState, `[role="switch"]`, css.Decls("text-align: start")), // Widgets has this from v0.20 on
	css.Global(css.LayerBaseState, `[data-ec="doc"] a[target="_blank"]:hover`, css.Decls("text-decoration: underline")),
	fontFace("OpenDyslexic", "opendyslexic-latin-400-normal.woff2", "400", "normal"),
	css.Global(css.LayerBaseState, `[data-ec="chat"] input[type="search"]::-webkit-search-cancel-button`, css.Decls("display: none")), // the field has its own
	css.Global(css.LayerBaseState, `[data-ec="slash"] [aria-selected="true"], [data-ec="slash"] [role="option"]:hover, [data-ec="ideas"] button:hover`, css.Decls("background: var(--fw-surface-alt)")),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] button:focus-visible`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, currentColor); outline-offset: 2px")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button:focus-visible`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, currentColor); outline-offset: 2px")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[aria-pressed]:hover`, css.Decls("background: var(--fw-surface-alt)")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[aria-pressed="true"]:not([data-mark="right"], [data-mark="wrong"])`, css.Decls("background: var(--fw-surface-alt); border-color: var(--fw-fg); box-shadow: inset 0 0 0 1px var(--fw-fg)")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[data-mark="right"]`, css.Decls("border-color: var(--fw-emerald); background: color-mix(in oklab, var(--fw-emerald) 16%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[data-mark="wrong"]`, css.Decls("border-color: var(--ec-red); background: color-mix(in oklab, var(--ec-red) 14%, transparent)")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[data-mark]:not([data-mark=""])`, css.Decls("cursor: default")),
	css.Global(css.LayerBaseState, `[data-ec="card"] button[data-mark="rest"]`, css.Decls("border-color: var(--fw-border)")),
	css.Global(css.LayerBaseState, `[data-ec="card"] legend`, css.Decls("padding: 0; margin-block-end: var(--fw-space-xs)")),
	css.Global(css.LayerBaseState, `[data-ec="chat"] mark`, css.Decls("background: color-mix(in oklab, var(--fw-fg) 16%, transparent); color: inherit; font-weight: 600; border-radius: 2px")),
	css.Global(css.LayerBaseState, `[data-font="sans"]`, css.Decls("--fw-font-body: system-ui, sans-serif; font-family: system-ui, sans-serif")),
	css.Global(css.LayerBaseState, `[data-font="dyslexic"]`, css.Decls("--fw-font-body: OpenDyslexic, sans-serif; font-family: OpenDyslexic, sans-serif; letter-spacing: 0.01em; line-height: 1.7")),
	css.Global(css.LayerBaseState, `[data-accent="cobalt"]`, css.Decls("--ec-accent: var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-accent="emerald"]`, css.Decls("--ec-accent: var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-accent="red"]`, css.Decls("--ec-accent: var(--ec-red)")),
	css.Global(css.LayerBaseState, `[data-accent="yellow"]`, css.Decls("--ec-accent: "+yellow)),
	css.Global(css.LayerBaseState, `:is([data-ec="acts"], [data-ec="reading"]) > span:empty`, css.Decls("display: none")),
	css.Global(css.LayerBaseState, `[data-ec="mic"] [data-on]`, css.Decls("border-color: var(--ec-cobalt); box-shadow: inset 0 0 0 1px var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-size="small"] :is([data-ec="md"], [data-ec="turn"] p)`, css.Decls("font-size: 1rem")),
	css.Global(css.LayerBaseState, `[data-size="large"] :is([data-ec="md"], [data-ec="turn"] p)`, css.Decls("font-size: 1.35rem")),
	css.Global(css.LayerBaseState, `[data-size="larger"] :is([data-ec="md"], [data-ec="turn"] p)`, css.Decls("font-size: 1.6rem")),
	css.Global(css.LayerBaseState, `[data-ec="doc"] iframe`, css.Decls("display: block; inline-size: 100%; block-size: 100%; border: 0; background: white")),
	// The canvas has a column of its own, which is empty until one opens, so
	// that the column can grow and shrink. What is in it keeps its full width
	// all the while: a page that is sliding away is not laid out again.
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"]`, css.Decls("--ec-doc: calc((100vw - 17.5rem) * 0.524); grid-template-columns: 17.5rem minmax(0, 1fr) 0px")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"] > [data-ec="doc"]`, css.Decls("overflow: hidden")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"] > [data-ec="doc"] > *`, css.Decls("min-inline-size: var(--ec-doc)")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"]:not([data-doc="open"]) > [data-ec="doc"]`, css.Decls("visibility: hidden")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"][data-doc="open"]`, css.Decls("grid-template-columns: 17.5rem minmax(0, 1fr) var(--ec-doc)")),
	css.GlobalMedia(css.LayerBaseState, ds.BelowMD, `[data-doc="open"] > [data-ec="doc"]`, css.Decls("visibility: visible; transform: none")),
	css.GlobalMedia(css.LayerBaseState, "(min-width: 48rem) and (width < 75rem)", `[data-ec="chat"]`, css.Decls("--ec-doc: calc(100vw * 0.545)")),
	css.GlobalMedia(css.LayerBaseState, "(min-width: 48rem) and (width < 75rem)", `[data-ec="chat"][data-doc="open"]`, css.Decls("grid-template-columns: 0px minmax(0, 1fr) var(--ec-doc)")),
	css.GlobalMedia(css.LayerBaseState, "(min-width: 48rem) and (width < 75rem)", `[data-doc="open"] > [data-ec="chats"]`, css.Decls("visibility: hidden; overflow: hidden; padding-inline: 0; border: 0")),
	css.Global(css.LayerBaseState, `[data-ec="chats"] li a[aria-current]`, css.Decls("background: var(--fw-surface-alt); font-weight: 600")),
	css.Global(css.LayerBaseState, `[data-ec="chats"] li a:hover`, css.Decls("background: var(--fw-surface-alt)")),
	css.GlobalMedia(css.LayerBaseState, "print", `[data-ec="chats"], [data-ec="dock"], [data-ec="acts"], [data-ec="doc"], [data-ec="chat"] header`, css.Decls("display: none")),
	css.GlobalMedia(css.LayerBaseState, "print", `[data-ec="chat"], [data-ec="chat"] main, [data-ec="chat"] main > div, [data-ec="chat"] main > div > div`, css.Decls("display: block; block-size: auto; overflow: visible")),
	// The list slides in over the conversation on phones.
	css.GlobalMedia(css.LayerBaseState, ds.BelowMD, `[data-drawer="open"] > [data-ec="chats"]`, css.Decls("visibility: visible; transform: none")),
	css.GlobalMedia(css.LayerBaseState, ds.BelowMD, `[data-drawer="open"] > [data-ec="veil"]`, css.Decls("display: block")),
	// On wide screens the list folds away and the conversation takes the room.
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"][data-list="hidden"]:not([data-doc="open"])`, css.Decls("grid-template-columns: 0px minmax(0, 1fr) 0px")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"][data-list="hidden"]`, css.Decls("--ec-doc: calc(100vw * 0.545)")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"][data-list="hidden"][data-doc="open"]`, css.Decls("grid-template-columns: 0px minmax(0, 1fr) var(--ec-doc)")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-list="hidden"] > [data-ec="chats"]`, css.Decls("visibility: hidden; overflow: hidden; padding-inline: 0; border: 0")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"]:not([data-list="hidden"]) [data-ec="show-list"]`, css.Decls("display: none")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-list="hidden"] [data-ec="thread"]`, css.Decls("max-inline-size: 54rem")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-list="hidden"] [data-ec="dock"]`, css.Decls("max-inline-size: 56rem")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-ec="chat"]`, css.Decls("transition: grid-template-columns var(--fw-duration-long) var(--fw-ease-in-out)")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-ec="chat"] > [data-ec="doc"]`, css.Decls("transition: transform var(--fw-duration-long) var(--fw-ease-in-out), visibility var(--fw-duration-long)")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-ec="chats"]`, css.Decls("transition: transform var(--fw-duration-moderate) var(--fw-ease-out), visibility var(--fw-duration-moderate)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-row"]:is(:hover, :focus-within, :has([aria-current]))`, css.Decls("background: var(--fw-surface-alt)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-row"] a[aria-current]`, css.Decls("font-weight: 600")),
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="chat-row"]:not(:hover, :focus-within) button:not([data-ec="fold"])`, css.Decls("opacity: 0")),
	css.Global(css.LayerBaseState, `[aria-expanded] > [data-open="true"]`, css.Decls("transform: rotate(90deg)")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-ec="chats"] [data-open]`, css.Decls("transition: transform var(--fw-duration-short) var(--fw-ease-out)")),
	css.Global(css.LayerBaseState, `[data-ec="side-projects"] [data-project] > button[aria-expanded]`, css.Decls("inline-size: 1.9rem; padding-inline: 0; justify-content: center")),
	css.Global(css.LayerBaseState, `[data-ec="side-projects"] [data-project] > a`, css.Decls("padding-inline-start: 0.1rem")),
	css.Global(css.LayerBaseState, `[data-drop="in"]`, css.Decls("background: var(--fw-accent-tint, var(--fw-surface-alt)); outline: var(--fw-border-width-accent, 2px) solid var(--fw-focus); outline-offset: -2px; border-radius: var(--fw-radius-sm)")),
	css.Global(css.LayerBaseState, `[data-drop="before"]`, css.Decls("box-shadow: 0 -2px 0 var(--fw-focus)")),
	css.Global(css.LayerBaseState, `[data-drop="after"]`, css.Decls("box-shadow: 0 2px 0 var(--fw-focus)")),
	// The composer's field is the box itself, so it drops its own frame; its
	// visible label is the placeholder. LayerWhen outranks kit's cInput/cLabel
	// base and state layers regardless of sheet insertion order.
	css.Global(css.LayerWhen, `[data-ec="composer"] textarea`,
		css.Border("0"), css.Bg("transparent"), css.Shadow("none"), css.Outline("none"),
		css.Padding(css.Length("0.35rem 0.5rem")), css.FontSize(css.Length("var(--fw-text-base)")), css.LineHeight("1.5"),
		css.Decls("min-block-size: 2.4rem; max-block-size: 40dvh; resize: none; border-radius: 0")),
	css.Global(css.LayerWhen, `[data-ec="composer"]:focus-within`, css.BorderColor("var(--fw-fg)")),
	css.Global(css.LayerWhen, `[data-ec="typing"] label`,
		css.Position("absolute"), css.Overflow("hidden"), css.WhiteSpace("nowrap"),
		css.Decls("inline-size: 1px; block-size: 1px; clip-path: inset(50%)")),
	css.Global(css.LayerWhen, `[data-ec="composer"] label:has(+ select), [data-ec="composer"] label:has(+ * > select)`,
		css.Position("absolute"), css.Overflow("hidden"), css.WhiteSpace("nowrap"),
		css.Decls("inline-size: 1px; block-size: 1px; clip-path: inset(50%)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-find"] label, [data-ec="seek"] label, [data-ec="rules"] label`,
		css.Position("absolute"), css.Overflow("hidden"), css.WhiteSpace("nowrap"),
		css.Decls("inline-size: 1px; block-size: 1px; clip-path: inset(50%)")),
	css.Global(css.LayerBaseState, `[data-ec="typing"] > :first-child`, css.Decls("grid-area: 1 / 1")),
	css.Global(css.LayerBaseState, `[data-ec="typing"][data-guess="on"] textarea::placeholder`, css.Decls("color: transparent")),
	css.Global(css.LayerBaseState, `[data-ec="own"] textarea`, css.Decls("min-block-size: 0 !important; resize: none")),
	css.Global(css.LayerBaseState, `[data-ec="composer"] label:has(> input[type="file"]:focus-visible)`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, currentColor)")),
	css.Global(css.LayerBaseState, `[data-ec="attached"]`, css.Decls("max-block-size: 38dvh; overflow-y: auto; align-items: start")),
	css.Global(css.LayerBaseState, `[data-ec="attached"] img`, css.Decls("max-block-size: 5.5rem; max-inline-size: 9rem")),
	css.Global(css.LayerBaseState, `[data-ec="composer"] label:has(> input[type="file"]):hover`, css.Decls("color: var(--fw-fg); background: var(--fw-surface-alt)")),

	css.Global(css.LayerBaseState, `[data-ec="think"] > summary, [data-ec="wait"]`, css.Decls("display: inline-flex; align-items: center; gap: 0.6rem; min-block-size: 1.75rem; cursor: pointer; font-style: italic")),
	css.Global(css.LayerBaseState, `[data-ec="think"] > summary:hover`, css.Decls("color: var(--fw-fg)")),
	css.Global(css.LayerBaseState, `:is([data-ec="composer"], [data-ec="dock"], [data-ec="live"], [data-ec="thread"], [data-ec="title-box"], [data-ec="chat-bar-acts"]) > div:empty, [data-ec="chat"] header > div:empty`, css.Decls("display: none")),
	// Top-bar right action cluster: uniform height/alignment matching the theme toggle,
	// with concert-palette glyph accents and soft hover tints.
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-size="sm"]`, css.Gap(css.Length("var(--fw-space-xs)")), css.PaddingX(css.Length("var(--fw-space-sm)")), css.Radius(css.Length("var(--fw-radius-sm)")), css.Decls("min-block-size: calc(var(--fw-control-icon-sm) + 0.125rem); white-space: nowrap; box-shadow: none; --act: var(--ec-cobalt)"), css.Transition("background-color var(--fw-duration-fast) var(--fw-ease-out), border-color var(--fw-duration-fast) var(--fw-ease-out), color var(--fw-duration-fast) var(--fw-ease-out)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-size="sm"] svg[data-glyph][data-inline]`, css.Color("var(--act)"), css.Decls("inline-size: 1em; block-size: 1em")),
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-ec="act-keep"]`, css.CustomProp("--act", "var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-ec="act-temp"]`, css.CustomProp("--act", "var(--fw-amber)")),
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-ec="act-temp"][aria-pressed="true"] svg[data-glyph]`, css.Color("var(--fw-bg)")),
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-ec="chat-bar-acts"] button[data-size="sm"]:not([aria-pressed="true"]):hover`, css.BorderColor("var(--act)"), css.Bg("color-mix(in oklab, var(--act) 12%, var(--fw-surface-elev))")),
	css.Global(css.LayerBaseState, `[data-ec="chat-bar-acts"] button[data-ec="act-share"][aria-expanded="true"]`, css.BorderColor("var(--act)"), css.Bg("color-mix(in oklab, var(--act) 14%, var(--fw-surface-elev))")),
	// Work around GoWebFrameWidgets kit.Button coupling iconBtn font-size to
	// --fw-text-xl (1.75rem/28px under Garamond), which oversizes SizeSm (2rem)
	// icon-only buttons and breaks vertical centering.
	css.Global(css.LayerBaseState, `[data-ec="chat-options"] button[data-icon="true"]`, css.FontSize(css.Length("var(--fw-text-base)")), css.LineHeight("1")),
	css.Keyframes("ec-note-think", css.KeyframeStop{Offset: "0%, 60%, 100%", Rules: []css.Rule{css.Decls("transform: none")}}, css.KeyframeStop{Offset: "30%", Rules: []css.Rule{css.Decls("transform: translateY(-0.35rem)")}}),
	css.GlobalMedia(css.LayerBaseState, motionOK, `[data-busy="yes"] > span:first-child > span, [data-ec="wait"] > span:first-child > span`, css.Decls("animation: ec-note-think 1.4s ease-in-out infinite")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `:is([data-busy="yes"], [data-ec="wait"]) > span:first-child > span:nth-child(2)`, css.Decls("animation-delay: 0.15s")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `:is([data-busy="yes"], [data-ec="wait"]) > span:first-child > span:nth-child(3)`, css.Decls("animation-delay: 0.3s")),
	css.GlobalMedia(css.LayerBaseState, motionOK, `:is([data-busy="yes"], [data-ec="wait"]) > span:first-child > span:nth-child(4)`, css.Decls("animation-delay: 0.45s")),

	// A reply's Markdown, drawn by chat/render.go.
	css.Global(css.LayerBaseState, `[data-ec="md"]`, css.Decls("overflow-wrap: anywhere")),
	css.Global(css.LayerBaseState, `[data-ec="md"] div > :is(p, ul, ol, blockquote, h1, h2, h3, h4, h5, h6, figure, hr), [data-ec="md"] [data-md]:is(div)`, css.Decls("margin-block: 0 0.9em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] > div:last-child :is(p, ul, ol, figure, blockquote):last-child`, css.Decls("margin-block-end: 0")),
	css.Global(css.LayerBaseState, `[data-ec="md"] :is(h1, h2, h3, h4, h5, h6)`, css.Decls("font-weight: 600; font-size: 1.2em; line-height: 1.3; margin-block-start: 1.2em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] :is(h1, h2)`, css.Decls("font-size: 1.4em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] > div:first-child > :first-child, [data-ec="md"] > div:first-child > div > :first-child`, css.Decls("margin-block-start: 0")),
	css.Global(css.LayerBaseState, `[data-ec="md"] :is(ul, ol)`, css.Decls("padding-inline-start: 1.4em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] li`, css.Decls("margin-block: 0.25em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] a`, css.Decls("color: inherit; text-decoration-thickness: 1px; text-underline-offset: 0.2em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] blockquote`, css.Decls("margin-inline: 0; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-border-width-accent) solid var(--fw-border-strong); color: var(--fw-fg-soft)")),
	css.Global(css.LayerBaseState, `[data-ec="md"] :not(pre) > code`, css.Decls("padding: 0.1em 0.35em; background: var(--fw-surface-alt); border-radius: var(--fw-radius-sm); font-family: var(--fw-font-code); font-size: 0.84em")),
	css.Global(css.LayerBaseState, `[data-ec="md"] img`, css.Decls("max-inline-size: 100%; block-size: auto; border-radius: var(--fw-radius-sm)")),
	css.Global(css.LayerBaseState, `[data-md="table"]`, css.Decls("overflow-x: auto; scrollbar-width: thin")),
	css.Global(css.LayerBaseState, `[data-md="table"] table`, css.Decls("border-collapse: collapse; min-inline-size: 50%; font-size: 0.95em; font-variant-numeric: lining-nums")),
	css.Global(css.LayerBaseState, `[data-md="table"] :is(th, td)`, css.Decls("padding: 0.45em 1.2em 0.45em 0; text-align: start; vertical-align: top; border-block-end: var(--fw-border-width) solid var(--fw-border)")),
	css.Global(css.LayerBaseState, `[data-md="table"] th`, css.Decls("font-weight: 600; border-block-end-color: var(--fw-border-strong)")),
	css.Global(css.LayerBaseState, `div[data-md="math"]`, css.Decls("overflow-x: auto; padding-block: 0.3em")),
	css.Global(css.LayerBaseState, `[data-md="code"]`, css.Decls("margin-inline: 0; min-inline-size: 0; background: var(--fw-code-bg); color: var(--fw-code-fg); border-radius: var(--fw-radius-md)")),
	css.Global(css.LayerBaseState, `[data-md="code"] figcaption`, css.Decls("display: flex; align-items: center; justify-content: space-between; padding: 0.3rem 0.5rem 0 1rem; font-size: var(--fw-text-sm); font-style: italic; color: #B4BDB8")),
	css.Global(css.LayerBaseState, `[data-md="code"] button`, css.Decls("min-block-size: 1.75rem; padding: 0.1rem 0.6rem; border: 0; border-radius: var(--fw-radius-sm); background: transparent; color: inherit; font: inherit; font-style: normal; cursor: pointer")),
	css.Global(css.LayerBaseState, `[data-md="code"] button:is(:hover, :focus-visible)`, css.Decls("background: rgb(255 255 255 / 0.1); color: white")),
	css.Global(css.LayerBaseState, `[data-md="code"] pre`, css.Decls("margin: 0; padding: 0.5rem 1rem 0.9rem; overflow-x: auto; font-family: var(--fw-font-code); font-size: 0.875rem; line-height: 1.6; tab-size: 4; scrollbar-width: thin; scrollbar-color: #5A6470 transparent")),
	css.Global(css.LayerBaseState, `[data-md="code"] code`, css.Decls("font: inherit")),
	css.Global(css.LayerBaseState, `p[data-tools]`, css.Decls("display: flex; flex-wrap: wrap; gap: 0.15rem; margin: 0.2rem 0 0 -0.6rem")),
	css.Global(css.LayerBaseState, `:is([data-md="grid"], [data-md="drawing"], [data-md="draft"]) button`, css.Decls("min-block-size: 1.75rem; padding: 0.1rem 0.6rem; border: 0; border-radius: var(--fw-radius-sm); background: transparent; color: var(--fw-fg-soft); font: inherit; font-size: var(--fw-text-sm); cursor: pointer")),
	css.Global(css.LayerBaseState, `:is([data-md="grid"], [data-md="drawing"], [data-md="draft"]) button:is(:hover, :focus-visible)`, css.Decls("background: var(--fw-surface-alt); color: var(--fw-fg)")),
	css.Global(css.LayerBaseState, `[data-tools] button:focus-visible`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, currentColor)")),
	css.Global(css.LayerBaseState, `[data-md="grid"] > [data-md="table"]`, css.Decls("margin-block-end: 0")),
	css.Global(css.LayerBaseState, `[data-md="drawing"]`, css.Decls("margin-inline: 0; min-inline-size: 0")),
	css.Global(css.LayerBaseState, `[data-md="drawing"]:not([data-failed]) [data-do="draw-fix"]`, css.Decls("display: none")),
	css.Global(css.LayerBaseState, `:is([data-md="drawing"], [data-ec="inline"]) iframe`, css.Decls("display: block; inline-size: 100%; block-size: 22rem; border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-md)")),
	css.Global(css.LayerBaseState, `[data-size] > iframe`, css.Decls("display: block; inline-size: 1280px; block-size: 800px; border: 0; background: var(--fw-surface); transform: scale(0.25); transform-origin: 0 0")),
	css.Global(css.LayerBaseState, `[data-size="phone"]`, css.Decls("inline-size: 6.1rem")),
	css.Global(css.LayerBaseState, `[data-size="phone"] > iframe`, css.Decls("inline-size: 390px")),
	css.Global(css.LayerBaseState, `[data-ec="inline"] iframe`, css.Decls("background: var(--fw-surface)")),
	css.Global(css.LayerBaseState, `[data-bench]`, css.Decls("display: block; inline-size: 100%; block-size: 100%; border: 0; background: Canvas")),
	css.Global(css.LayerBaseState, `[data-ec="bench-code"] textarea, [data-ec="doc"] textarea[name="document"][spellcheck="false"]`, css.Decls("font-family: var(--fw-font-code); font-size: 0.875rem; line-height: 1.55; tab-size: 4")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ran="yes"]`, css.Decls("grid-template-columns: minmax(0, 1fr) minmax(0, 1fr)")),
	css.Global(css.LayerBaseState, `[data-md="draft"]`, css.Decls("margin-inline: 0; padding: var(--fw-space-sm) var(--fw-space-md); background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md)")),
	css.Global(css.LayerBaseState, `[data-md="draft"] figcaption`, css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0 var(--fw-space-sm); margin-block-end: var(--fw-space-xs); font-size: var(--fw-text-sm); font-style: italic; color: var(--fw-fg-soft)")),
	css.Global(css.LayerBaseState, `[data-md="draft"] a`, css.Decls("font-size: var(--fw-text-sm); color: inherit; padding-inline: 0.6rem")),
	css.Global(css.LayerBaseState, `[data-op]`, css.Decls("display: block; padding-inline: 0.5rem; border-inline-start: var(--fw-border-width-accent) solid var(--fw-emerald); background: color-mix(in oklab, var(--fw-emerald) 16%, transparent)")),
	css.Global(css.LayerBaseState, `[data-op][data-word]`, css.Decls("display: inline; padding-inline: 0; border-inline-start: 0; border-radius: 2px")),
	css.Global(css.LayerBaseState, `[data-back="yes"] [data-op="+"]`, css.Decls("text-decoration: line-through; background: transparent; color: var(--fw-fg-soft)")),
	css.Global(css.LayerBaseState, `[data-back="yes"] [data-op="-"]`, css.Decls("text-decoration: none")),
	css.Global(css.LayerBaseState, `[data-op="-"]`, css.Decls("border-color: var(--ec-red); background: color-mix(in oklab, var(--ec-red) 14%, transparent); text-decoration: line-through")),
	css.Global(css.LayerBaseState, `[data-rich]`, css.Decls("cursor: text")),
	css.Global(css.LayerBaseState, `[data-code] > div`, css.Decls("display: grid; flex: 1 0 auto; min-block-size: 16rem")),
	css.Global(css.LayerBaseState, `[data-code="prose"] > div`, css.Decls("flex: 1 1 0; min-inline-size: 0")),
	css.Global(css.LayerBaseState, `[data-code] :is(pre, textarea)`, css.Decls("margin: 0; padding: 0.75rem 1rem; border: 0; font: 400 0.875rem/1.6 var(--fw-font-code); letter-spacing: 0; tab-size: 4; font-variant-ligatures: none; white-space: pre")),
	css.Global(css.LayerBaseState, `[data-code] > div > *`, css.Decls("grid-area: 1 / 1; min-inline-size: 0")),
	css.Global(css.LayerBaseState, `[data-code="prose"] > div > *`, css.Decls("white-space: pre-wrap; overflow-wrap: anywhere")),
	css.Global(css.LayerBaseState, `[data-code] textarea`, css.Decls("inline-size: 100%; block-size: 100%; resize: none; overflow: hidden; background: transparent; color: transparent; caret-color: var(--fw-code-fg); outline: none; field-sizing: fixed; scroll-margin: 1.5rem")),
	css.Global(css.LayerBaseState, `[data-code] textarea::selection`, css.Decls("background: rgb(143 169 240 / 0.35); color: transparent")),
	css.Global(css.LayerBaseState, `[data-code]:focus-within`, css.Decls("outline: var(--fw-border-width-accent) solid var(--fw-focus-ring, #8FA9F0); outline-offset: 2px")),
	css.Global(css.LayerBaseState, `[data-code] [data-ink]`, css.Decls("pointer-events: none")),
	css.Global(css.LayerBaseState, `[data-code] [data-ink] [data-t]`, css.Decls("font-style: inherit; font-weight: inherit")),
	css.Global(css.LayerBaseState, `[data-code] [data-nums]`, css.Decls("position: sticky; inset-inline-start: 0; z-index: 1; flex: none; block-size: max-content; min-block-size: 100%; padding-inline: 0.75rem 0.5rem; background: var(--fw-code-bg); color: #98A39D; text-align: end; user-select: none")),
	css.Global(css.LayerBaseState, `[data-rich] table`, css.Decls("border-collapse: collapse; max-inline-size: 100%")),
	css.Global(css.LayerBaseState, `[data-rich] :is(td, th)`, css.Decls("border: var(--fw-border-width) solid var(--fw-border-strong); padding: 0.35em 0.7em; min-inline-size: 4rem; text-align: start; vertical-align: top")),
	css.Global(css.LayerBaseState, `[data-rich] img`, css.Decls("max-inline-size: 100%; block-size: auto")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-ec="chat"][data-full="yes"][data-doc="open"]:is(*, [data-list])`, css.Decls("--ec-doc: 100vw; grid-template-columns: 0px 0px 100vw")),
	css.GlobalMedia(css.LayerBaseState, wideScreen, `[data-full="yes"][data-doc="open"] > *:not([data-ec="doc"], dialog)`, css.Decls("visibility: hidden; overflow: hidden; padding-inline: 0; border: 0")),
	css.Global(css.LayerBaseState, `[data-above="true"]`, css.Decls("transform: translateY(-100%)")),
	// A dialog taller than the window scrolls (GoWebFrameWidgets doesn't limit its row).
	css.Global(css.LayerBaseState, `:has(> :is([role="dialog"], [role="alertdialog"]))`, css.Decls("grid-template-rows: minmax(0, 1fr)")),
	css.Global(css.LayerBaseState, `li[data-here] > img`, css.Decls("outline: 4px solid "+yellow+"; outline-offset: 3px")),
	css.Global(css.LayerBaseState, `::highlight(ec-place)`, css.Decls("background-color: color-mix(in oklab, "+yellow+" 45%, transparent)")),
	css.Global(css.LayerBaseState, `::highlight(ec-notes)`, css.Decls("background-color: color-mix(in oklab, "+yellow+" 45%, transparent)")),
}
