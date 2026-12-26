package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The styles of the Jobs section. Its chrome is as quiet as the rest of the
// Workspace; colour is kept for what has to be seen first: which stage a job is
// in, how well it fits, and what is late.

// jobsNarrow is where the board stops being six columns and shows one stage.
const jobsNarrow = "(width < 48rem)"

// jobsPanelDecls is the one box of the section. Its single column can shrink,
// so a long word or a wide table scrolls inside it and not the page.
const jobsPanelDecls = "display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; min-inline-size: 0; background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-md)"

var (
	jobsPageWrap    = typedSheet(css.DisplayGrid(), css.Decls("grid-template-columns: minmax(0, 1fr)"), css.Gap(css.Length("var(--fw-space-md)")), css.PaddingY(css.Length("var(--fw-space-sm)")), css.MinInlineSize("0"))
	jobsSubnav      = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-sm)")), css.Decls("border-block-end: var(--fw-border-width) solid var(--fw-border-strong)"), css.Media("(width < 64rem)", css.Decls("flex-wrap: wrap-reverse; row-gap: var(--fw-space-xs)")))
	jobsSubnavLinks = typedSheet(css.DisplayFlex(), css.MinInlineSize("0"), css.MaxInlineSize(css.Length("100%")), css.Decls("overflow-x: auto; scrollbar-width: none; margin-block-end: calc(-1 * var(--fw-border-width))"))
	jobsSubnavLink  = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: center; gap: 0.4rem; min-block-size: 2.75rem; box-sizing: border-box; padding-inline: 0.75rem; border-block: var(--fw-border-width-accent) solid transparent; color: var(--fw-fg); font-size: 1rem; white-space: nowrap; text-decoration: none"), ds.FocusRing)

	// A page's name with its live counts beside it. The counts are controls:
	// each one filters or leads somewhere.
	jobsHead  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-lg)")))
	jobsTitle = typedSheet(css.Margin(css.Length("0")), css.FontFamily("var(--fw-font-display)"), css.FontNormal(), css.Decls("font-size: clamp(1.875rem, 3vw, 2.5rem); line-height: 1.1; overflow-wrap: anywhere"))
	// A posting may call itself anything up to 1,000 letters long: four lines are
	// enough to know it by, and the padding keeps the last line's tails.
	jobsTitleClamp = typedSheet(css.Decls("display: -webkit-box; -webkit-line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; padding-block-end: 0.12em"))
	jobsFacts      = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.Gap(css.Length("var(--fw-space-2xs)")), css.Decls("margin-inline: -0.625rem"), css.Media(jobsNarrow, css.Decls("display: grid; grid-template-columns: repeat(4, auto); justify-content: space-between; inline-size: 100%; margin-inline: 0")))
	jobsFact       = typedSheet(css.Decls("display: inline-flex; align-items: baseline; gap: 0.4rem; box-sizing: border-box; min-block-size: 2.25rem; padding: 0.3rem 0.625rem; border: var(--fw-border-width) solid transparent; border-radius: var(--fw-radius-sm); background: none; color: var(--fw-fg-soft); font: inherit; font-size: var(--fw-text-sm); text-decoration: none; white-space: nowrap"), css.Media(jobsNarrow, css.Decls("flex-direction: column; gap: 0.2rem; padding-inline: 0.375rem")), ds.FocusRing, ds.Touch())
	jobsFactNum    = typedSheet(css.Decls("font-size: var(--fw-text-lg); font-weight: 600; line-height: 1; color: var(--fw-fg); font-variant-numeric: lining-nums tabular-nums"))

	// The big figures of Analytics and Data.
	jobsKPIStrip = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-sm)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, 9.5rem), 1fr))"))
	jobsKPICard  = typedSheet(css.Decls(jobsPanelDecls + "; gap: var(--fw-space-2xs); padding: var(--fw-space-sm) var(--fw-space-md)"))
	jobsKPILabel = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs)")), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"))
	jobsKPIVal   = typedSheet(css.Decls("font-size: clamp(1.625rem, 2.4vw, 2rem); font-weight: 500; line-height: 1.1; font-variant-numeric: lining-nums tabular-nums"))
	jobsKPISub   = typedSheet(css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"), css.Decls("font-variant-numeric: lining-nums"))

	// The filters: one row of controls that say what they do in their own
	// text, so it needs no labels above and leaves the room to the jobs.
	jobsFilterBar  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")))
	jobsFilterQ    = typedSheet(css.Decls("flex: 1 1 14rem; min-inline-size: 11rem"), css.Media(jobsNarrow, css.Decls("flex-basis: 0")))
	jobsFilterSel  = typedSheet(css.Decls("flex: 0 1 auto; min-inline-size: 8.25rem"), css.Media(jobsNarrow, css.Decls("flex: 1 1 calc(50% - var(--fw-space-xs)); min-inline-size: 0")))
	jobsFilterMore = typedSheet(css.Decls("display: none"), css.Media(jobsNarrow, css.Decls("display: block")))
	jobsFilterAct  = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-2xs)")))
	jobsCountRow   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-2xs) var(--fw-space-md)")), css.Decls("min-block-size: 1.75rem"), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"))

	// The board. Six columns fit from 86rem on; below that it scrolls sideways
	// a column at a time, and on a phone it shows the stage that was picked.
	jobsKanbanScroll = typedSheet(css.Decls("overflow-x: auto; min-inline-size: 0; scroll-snap-type: x proximity; scrollbar-width: thin; padding-block-end: var(--fw-space-2xs)"), css.Media(jobsNarrow, css.Decls("overflow: visible")))
	jobsKanbanGrid   = typedSheet(css.Decls("display: grid; gap: var(--fw-space-xs); grid-template-columns: repeat(6, minmax(13.25rem, 1fr)); align-items: start"), css.Media(jobsNarrow, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsKanbanCol    = typedSheet(css.Decls("scroll-snap-align: start; display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); box-sizing: border-box; min-inline-size: 0; max-block-size: max(24rem, calc(100dvh - 17.5rem)); background: var(--fw-surface-alt); border: var(--fw-border-width) solid var(--fw-border); border-block-start: var(--fw-border-width-accent) solid var(--j-stage, var(--fw-border-strong)); border-radius: var(--fw-radius-md)"),
		css.Transition("background-color var(--fw-duration-fast) var(--fw-ease-out)"), css.Media(jobsNarrow, css.Decls("max-block-size: none")))
	jobsKanbanHead  = typedSheet(css.Decls("display: flex; align-items: baseline; justify-content: space-between; gap: var(--fw-space-xs); margin: 0; padding: 0.45rem 0.7rem 0.3rem; font-size: var(--fw-text-md); font-weight: 600; line-height: 1.3"))
	jobsKanbanCount = typedSheet(css.Decls("font-size: var(--fw-text-sm); font-weight: 500; color: var(--fw-fg-soft); font-variant-numeric: lining-nums tabular-nums"))
	jobsKanbanCards = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; gap: 0.4rem; min-block-size: 5rem; padding: 0.25rem 0.4rem 0.4rem; overflow-y: auto; overscroll-behavior-y: contain; scrollbar-width: thin"), css.Media(jobsNarrow, css.Decls("overflow: visible")))
	jobsEmptyCol    = typedSheet(css.Decls("margin: 0; padding: var(--fw-space-md) var(--fw-space-xs); text-align: center; font-size: var(--fw-text-sm); color: var(--fw-fg-soft)"))
	jobsMoreBox     = typedSheet(css.Decls("display: grid; justify-items: center; padding-block: var(--fw-space-2xs)"))

	// The stage picker of phones.
	jobsStages    = typedSheet(css.Decls("display: none"), css.Media(jobsNarrow, css.Decls("display: flex; gap: var(--fw-space-2xs); margin-inline: calc(-1 * var(--ws-gutter)); padding-inline: var(--ws-gutter); overflow-x: auto; scrollbar-width: none")))
	jobsStagePick = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: baseline; gap: 0.4rem; min-block-size: 2.75rem; box-sizing: border-box; padding: 0.55rem 0.75rem; border: var(--fw-border-width) solid var(--fw-border); border-block-end: var(--fw-border-width-accent) solid var(--j-stage); border-radius: var(--fw-radius-sm); background: var(--fw-surface); color: var(--fw-fg); font: inherit; font-size: var(--fw-text-md); white-space: nowrap; cursor: pointer"), ds.FocusRing)

	// A card on the board.
	jobsCard        = typedSheet(css.Decls("position: relative; display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.2rem; padding: 0.55rem 0.65rem; background: var(--fw-surface); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-sm); text-align: start; cursor: pointer"), css.Transition("border-color var(--fw-duration-fast) var(--fw-ease-out), opacity var(--fw-duration-fast) var(--fw-ease-out)"))
	jobsCardTop     = typedSheet(css.DisplayFlex(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs)")))
	jobsCardCompany = typedSheet(css.Decls("min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fw-text-sm); color: var(--fw-fg-soft)"))
	jobsCardTitle   = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-md); font-weight: 600; line-height: 1.25"))
	jobsCardLink    = typedSheet(css.Decls("display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; color: inherit; text-decoration: none; outline: none"))
	jobsCardLine    = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.05rem 0.7rem; font-size: var(--fw-text-sm); line-height: 1.4; color: var(--fw-fg-soft); font-variant-numeric: lining-nums"))
	jobsCardNext    = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-sm); line-height: 1.35; color: var(--fw-fg-soft); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden"))
	jobsCardFoot    = typedSheet(css.Decls("display: flex; align-items: center; justify-content: space-between; gap: var(--fw-space-xs); min-inline-size: 0"))
	jobsCardFlags   = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.05rem 0.7rem; min-inline-size: 0; font-size: var(--fw-text-sm); line-height: 1.4; color: var(--fw-fg-soft); font-variant-numeric: lining-nums"))
	jobsSignal      = typedSheet(css.Decls("display: inline-flex; align-items: baseline; gap: 0.3rem; font-weight: 500; color: var(--fw-fg); white-space: nowrap; font-variant-numeric: lining-nums"))

	// The fit mark: the score beside its five parts, drawn as five bars.
	jobsFit     = typedSheet(css.Decls("flex: none; display: inline-flex; align-items: center; gap: 0.4rem; font-weight: 600; line-height: 1; color: var(--fw-fg); font-variant-numeric: lining-nums tabular-nums"))
	jobsFitBars = typedSheet(css.Decls("display: block; inline-size: 1.75rem; block-size: 1rem"))

	// The drawer and a job's own page.
	jobsDrawerBody = typedSheet(css.DisplayGrid(), css.Decls("grid-template-columns: minmax(0, 1fr)"), css.Gap(css.Length("var(--fw-space-md)")), css.MinInlineSize("0"))
	jobsDetailGrid = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")), css.Decls("grid-template-columns: minmax(0, 1fr) 20rem; align-items: start"), css.Media("(width < 64rem)", css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsDetailMain = typedSheet(css.DisplayGrid(), css.Decls("grid-template-columns: minmax(0, 1fr)"), css.Gap(css.Length("var(--fw-space-md)")), css.MinInlineSize("0"))
	jobsDetailSide = typedSheet(css.Decls("position: sticky; inset-block-start: calc(var(--ws-bar) + var(--fw-space-sm)); display: grid; min-inline-size: 0; max-block-size: calc(100dvh - var(--ws-bar) - 2 * var(--fw-space-sm)); overflow-y: auto; scrollbar-width: thin"), css.Media("(width < 64rem)", css.Decls("position: static; max-block-size: none; overflow: visible")))
	jobsPanel      = typedSheet(css.Decls(jobsPanelDecls + "; gap: var(--fw-space-sm); padding: var(--fw-space-md)"))
	// Charts set their titles in the display face. Here that face is for the page's
	// own title, and a chart is a panel among others.
	jobsChart      = typedSheet(css.Decls("--fw-font-display: var(--fw-font-body); --fw-text-lg: var(--fw-text-base)"))
	jobsPart       = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); min-inline-size: 0"))
	jobsRule       = typedSheet(css.Decls("padding-block-start: var(--fw-space-md); border-block-start: var(--fw-border-width) solid var(--fw-border)"))
	jobsPanelTitle = typedSheet(css.Margin(css.Length("0")), css.DisplayFlex(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.FontSize(css.Length("var(--fw-text-base)")), css.FontSemibold(), css.Decls("line-height: 1.3"))
	jobsSubTitle   = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-md)")), css.FontSemibold(), css.Decls("line-height: 1.35"))
	jobsNote       = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-sm); line-height: 1.5; color: var(--fw-fg-soft); max-inline-size: 75ch; overflow-wrap: anywhere; font-variant-numeric: lining-nums"))
	jobsNoScore    = typedSheet(css.Decls("flex: none; font-size: var(--fw-text-sm); line-height: 1.5; color: var(--fw-fg-soft); white-space: nowrap"))
	jobsScoreGrid  = typedSheet(css.DisplayGrid(), css.Gap(css.Length("0.45rem")), css.MaxInlineSize(css.Length("38rem")))
	jobsScoreRow   = typedSheet(css.Decls("display: grid; grid-template-columns: 7.5rem minmax(0, 1fr) 3.25rem; align-items: center; gap: var(--fw-space-sm); font-size: var(--fw-text-sm)"))
	jobsScoreNum   = typedSheet(css.Decls("text-align: end; white-space: nowrap; font-variant-numeric: lining-nums tabular-nums"))
	jobsScoreMeter = typedSheet(css.Decls("inline-size: 100%; block-size: 0.625rem"))
	jobsOverview   = typedSheet(css.Decls("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 25rem), 1fr)); gap: var(--fw-space-md)"))
	jobsSplit2     = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, 22rem), 1fr)); align-items: start"))
	jobsSplit3     = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-md)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr)); align-items: start"))
	jobsProse      = typedSheet(css.Margin(css.Length("0")), css.FontSize(css.Length("var(--fw-text-md)")), css.Decls("white-space: pre-wrap; line-height: 1.5; max-inline-size: 72ch; overflow-wrap: anywhere; font-variant-numeric: lining-nums"))

	jobsBullets = typedSheet(css.Decls("display: grid; gap: 0.2rem; padding-inline-start: 1.1rem"))

	// Skills, each with whether the profile has it.
	jobsSkillRow   = typedSheet(css.Decls("display: flex; flex-wrap: wrap; gap: 0.35rem; margin: 0; padding: 0; list-style: none"))
	jobsSkill      = typedSheet(css.Decls("display: inline-flex; align-items: baseline; gap: 0.35rem; padding: 0.1rem 0.55rem; border: var(--fw-border-width) solid var(--j-skill-line, var(--fw-border-strong)); border-radius: var(--fw-radius-sm); background: var(--j-skill-fill, transparent); font-size: var(--fw-text-sm); line-height: 1.5; overflow-wrap: anywhere"))
	jobsSkillMark  = typedSheet(css.Decls("font-weight: 600; color: var(--j-skill-ink, var(--fw-fg-soft))"))
	jobsSkillAside = typedSheet(css.Decls("color: var(--fw-fg-soft)"))

	// What happened on a job, newest first.
	jobsTimeline    = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); margin: 0; padding: 0; list-style: none"))
	jobsTimelineRow = typedSheet(css.Decls("position: relative; display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.15rem; padding: 0 0 var(--fw-space-md) 1.5rem"))
	jobsTimelineTop = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 0 var(--fw-space-sm)"))
	jobsWhen        = typedSheet(css.Decls("font-size: var(--fw-text-sm); color: var(--fw-fg-soft); white-space: nowrap; font-variant-numeric: lining-nums"))

	// A list of small records: standing answers, sent files, watched postings.
	jobsRecords   = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); margin: 0; padding: 0; list-style: none"))
	jobsRecord    = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-2xs) var(--fw-space-md); padding-block: var(--fw-space-xs); border-block-start: var(--fw-border-width) solid var(--fw-border); min-inline-size: 0"))
	jobsRecordT   = typedSheet(css.Decls("flex: 1 1 14rem; min-inline-size: 0; overflow-wrap: anywhere"))
	jobsEntryRow  = typedSheet(css.Decls("padding-block: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border); min-inline-size: 0"))
	jobsEntry     = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: var(--fw-space-xs) var(--fw-space-md)"), css.Media(jobsNarrow, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsEntryActs = typedSheet(css.Decls("display: flex; align-items: center; gap: var(--fw-space-2xs)"))

	// Triage. The decision stays in view whatever the length of the posting.
	jobsTriageWrap   = typedSheet(css.DisplayGrid(), css.Decls("grid-template-columns: minmax(0, 1fr); inline-size: 100%"), css.Gap(css.Length("var(--fw-space-sm)")), css.MaxInlineSize(css.Length("96rem")))
	jobsTriageCard   = typedSheet(css.Decls(jobsPanelDecls + "; gap: var(--fw-space-md); padding: clamp(var(--fw-space-md), 2.5vw, var(--fw-space-lg))"))
	jobsTriageCols   = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")), css.Decls("grid-template-columns: minmax(0, 7fr) minmax(0, 5fr); align-items: start"), css.Media("(width < 60rem)", css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsTriageAction = typedSheet(css.Decls("position: sticky; inset-block-end: var(--w-bottom-bar-space, 0px); z-index: 2; display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs); padding: var(--fw-space-sm) var(--fw-space-md); background: var(--fw-surface-elev); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-md); box-shadow: var(--fw-shadow-md)"), css.Media(jobsNarrow, css.Decls("padding: var(--fw-space-xs)")))
	jobsDecide       = typedSheet(css.Decls("display: flex; gap: var(--fw-space-2xs)"), css.Media(jobsNarrow, css.Decls("display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); inline-size: 100%")))
	jobsTriageTitle  = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-xl); font-weight: 600; line-height: 1.15; overflow-wrap: anywhere"))
	jobsLead         = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-lg); line-height: 1.3; color: var(--fw-fg-soft)"))
	jobsKeyFacts     = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-md); font-size: var(--fw-text-md); font-variant-numeric: lining-nums"))

	// The résumé: its rules, its requirements and the page as it will print.
	jobsAuditList   = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.35rem; margin: 0; padding: 0; list-style: none"))
	jobsAuditItem   = typedSheet(css.Decls("display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: start; gap: 0.5rem; padding: 0.4rem 0.6rem; border-inline-start: var(--fw-border-width-accent) solid var(--j-audit); background: color-mix(in srgb, var(--j-audit) 9%, var(--fw-surface)); font-size: var(--fw-text-sm); line-height: 1.45; overflow-wrap: anywhere"))
	jobsAuditGlyph  = typedSheet(css.Decls("display: inline-flex; padding-block-start: 0.15rem; color: var(--j-audit)"))
	jobsResumePaper = typedSheet(css.Decls("box-sizing: border-box; padding: clamp(var(--fw-space-md), 4vw, 2.5rem); background: var(--fw-surface-elev); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-xs, 2px); max-block-size: 48rem; overflow-y: auto; scrollbar-width: thin; font-size: 0.9375rem; line-height: 1.42; overflow-wrap: anywhere; font-variant-numeric: lining-nums"))
	jobsPaperName   = typedSheet(css.Decls("margin: 0; font-size: 1.5rem; font-weight: 600; line-height: 1.2"))
	jobsPaperHead   = typedSheet(css.Decls("margin: 0.9rem 0 0.25rem; padding-block-end: 0.1rem; border-block-end: var(--fw-border-width) solid var(--fw-border-strong); font-size: 0.9375rem; font-weight: 600; letter-spacing: 0.04em"))
	jobsPaperLine   = typedSheet(css.Decls("margin: 0"))
	jobsPaperBullet = typedSheet(css.Decls("margin: 0; padding-inline-start: 1.1rem; text-indent: -0.8rem"))

	jobsQuestions  = typedSheet(css.Decls("display: grid; gap: 0.5rem; margin: 0; padding-inline-start: 1.5rem; font-size: var(--fw-text-md); line-height: 1.45; max-inline-size: 65ch"))
	jobsPaperRole  = typedSheet(css.Decls("margin-block-start: 0.4rem; font-weight: 600"))
	jobsResumeCols = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-lg)")), css.Decls("grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); align-items: start"), css.Media("(width < 80rem)", css.Decls("grid-template-columns: minmax(0, 1fr)")))

	jobsShortcutHint = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("0.35rem")), css.FontSize(css.Length("var(--fw-text-sm)")), css.Color("var(--fw-fg-soft)"), css.Media("(width < 64rem)", css.Decls("display: none")), css.Media(ds.Coarse, css.Decls("display: none")))
	jobsShortcutGap  = typedSheet(css.Decls("margin-inline-end: 0.6rem"))
	jobsInlineRow    = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.Gap(css.Length("var(--fw-space-xs)")), css.MinInlineSize("0"))
	jobsBetweenRow   = typedSheet(css.DisplayFlex(), css.FlexWrap(), css.ItemsCenter(), css.JustifyBetween(), css.Gap(css.Length("var(--fw-space-xs) var(--fw-space-md)")), css.MinInlineSize("0"))
	jobsFieldGrid    = typedSheet(css.DisplayGrid(), css.Gap(css.Length("var(--fw-space-sm)")), css.Decls("grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); align-items: start"))
	jobsUploadInput  = typedSheet(css.Decls("box-sizing: border-box; max-inline-size: 100%; min-inline-size: 0; padding: var(--fw-space-xs); background: var(--fw-surface-alt); border: var(--fw-border-width) dashed var(--fw-border-strong); border-radius: var(--fw-radius-sm); color: var(--fw-fg); font: inherit; font-size: var(--fw-text-sm)"), ds.FocusRing)
	jobsLabelRow     = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) minmax(8rem, 16rem); align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm); padding-block: var(--fw-space-xs); border-block-start: var(--fw-border-width) solid var(--fw-border)"), css.Media(jobsNarrow, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsTableTitle   = typedSheet(css.Decls("display: block; font-weight: 600; line-height: 1.3; color: var(--fw-fg); text-decoration: none; overflow-wrap: anywhere"), css.Hover(css.Decls("text-decoration: underline; text-underline-offset: 0.2em")), ds.FocusRing)
)

// jobsTint is a rule that gives everything inside a selector one tone.
func jobsTint(sel, prop, colour string) css.GlobalRule {
	return css.Global(css.LayerBaseState, sel, css.CustomProp(prop, colour))
}

// jobsPrintedStacks are the report's rows of panels, and the panels that have a
// note below them.
const jobsPrintedStacks = `[data-jobs-report] section:not([aria-labelledby="jobs-report-summary"]) > div, [data-jobs-report] section > div > div:has(> div > div > div > table)`

// jobsPrinted is a rule for the report when it is printed.
func jobsPrinted(sel, decls string) css.GlobalRule {
	return css.GlobalMedia(css.LayerBaseState, "print", `:root:has([data-jobs-report]) :is(`+sel+`)`, css.Decls(decls))
}

var jobsGlobals = []css.GlobalRule{
	// The browser draws the button of a file field in its own font and grey.
	css.Global(css.LayerBaseState, `[data-jobs-file="true"]::file-selector-button`, css.Decls("margin-inline-end: var(--fw-space-sm); padding: 0.25rem 0.75rem; font: inherit; font-weight: 600; color: var(--fw-fg); background: var(--fw-surface-elev); border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); cursor: pointer")),
	// Until a change is unticked, ChangeReview's button has nothing to do.
	css.Global(css.LayerBaseState, `[data-jobs-changes="none"] [role="group"] > div > button`, css.Decls("display: none")),

	css.Global(css.LayerBaseState, `[data-jobs-subnav="true"][aria-current="page"]`, css.Decls("border-block-end-color: var(--ws-jobs); font-weight: 600")),
	css.Global(css.LayerBaseState, `[data-jobs-subnav="true"][aria-current="page"] svg[data-glyph]`, css.Color("var(--ws-jobs)")),
	css.Global(css.LayerBaseState, `[data-jobs-subnav="true"]:not([aria-current="page"]):hover`, css.Decls("background: var(--fw-surface-alt); border-block-end-color: var(--fw-border-strong)")),

	// On paper the report is its numbers: no tabs, no toast, and no buttons but for
	// those that are the headings of a table. Colours change at once, or the paper
	// gets the first moment of the change to light. A sheet of paper is as narrow
	// as a phone, so the rules for one have to be overruled.
	jobsPrinted(`nav:has([data-jobs-subnav]), [data-bottom-bar], [data-toast-width], [data-jobs-report-actions], [data-jobs-report] button:not(th button)`, "display: none !important"),
	jobsPrinted(`*`, "transition: none !important"),
	// A box that scrolls is cut off, and gets a scroll bar, where the page ends.
	jobsPrinted(`[data-jobs-report] div:has(> table)`, "overflow: visible !important"),
	jobsPrinted(`[data-jobs-report] :is(tr, li, ul, figure, section > div > div)`, "break-inside: avoid"),
	// Grids inside grids print on top of each other where a page ends, so all but
	// the figures at the top become a single column of blocks.
	jobsPrinted(`[data-jobs-report], [data-jobs-report] > div:has(> section), [data-jobs-report] section, `+jobsPrintedStacks, "display: block !important"),
	jobsPrinted(`[data-jobs-report] section:not(:last-child), [data-jobs-report] > :not(:last-child)`, "margin-block-end: var(--fw-space-lg)"),
	jobsPrinted(`:is([data-jobs-report] section, `+jobsPrintedStacks+`) > :is(h2, p, div):not(:last-child)`, "margin-block-end: var(--fw-space-sm)"),
	// The room for the bottom bar would be a blank sheet.
	jobsPrinted(`main, [data-ec="workspace"]`, "min-block-size: 0 !important; padding-block-end: 0 !important"),
	jobsPrinted(`[data-jobs-report] :is(h2, h3, caption)`, "break-after: avoid"),
	// Tables that stack on a phone are tables again.
	jobsPrinted(`[data-jobs-report] table[data-stack="true"]`, "display: table !important"),
	jobsPrinted(`[data-jobs-report] thead[data-stack="true"]`, "display: table-header-group !important; position: static !important; inline-size: auto !important; block-size: auto !important; margin: 0 !important; overflow: visible !important; clip: auto !important; clip-path: none !important"),
	jobsPrinted(`[data-jobs-report] tbody[data-stack="true"]`, "display: table-row-group !important"),
	jobsPrinted(`[data-jobs-report] tr[data-stack="true"]`, "display: table-row !important"),
	jobsPrinted(`[data-jobs-report] :is(td, th)[data-stack="true"]`, "display: table-cell !important; border-block-end: var(--fw-line-subtle) !important"),
	css.GlobalMedia(css.LayerBaseState, "print", `[data-jobs-report] :is(td, th)[data-stack="true"]::before`, css.Decls("content: none !important")),
	jobsPrinted(`[data-jobs-report] tbody th[data-stack="true"]`, "text-align: start !important"),

	// On a phone the filters wait behind one button, so the jobs come first.
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-filters="closed"] > :not([data-jobs-keep])`, css.Decls("display: none")),
	// Nor are there keys on it to tell about.
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-decide] button[aria-keyshortcuts]`, css.Decls("inline-size: 100%; padding-inline: var(--fw-space-2xs)")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-decide] button[aria-keyshortcuts] > span[aria-hidden]:last-child`, css.Decls("display: none")),

	// The bottom bar of a phone gets out of the way while a longer text is written:
	// a résumé is taller than the screen, and the keyboard leaves half of it. The
	// bar only slides off, so that the Tab key still finds it, which brings it back.
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `:root:has([data-jobs-subnav]):has(textarea:focus) [data-bottom-bar]`, css.Decls("transform: translateY(100%)")),

	// The list on a phone. The table can stack its cells one below the other,
	// which makes a job as tall as the screen. Here a job is three lines: what and
	// how well it fits, then the stage, the follow-up, the pay and the place. The
	// date applied and the priority are one tap away.
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-list] tbody tr[data-clickable]`, css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-sm); padding-block: var(--fw-space-sm)")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-list] tbody tr[data-clickable] > *`, css.Decls("flex: 0 0 auto; inline-size: auto; padding: 0")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-list] tbody tr[data-clickable] > th`, css.Decls("flex: 1 1 calc(100% - 9rem)")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-list] tbody tr[data-clickable] > :nth-child(n + 4)`, css.Decls("font-size: var(--fw-text-sm)")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-list] tbody tr[data-clickable] > :is(:nth-child(6), :nth-child(9), :has([data-jobs-blank]))`, css.Decls("display: none")),

	// A stage has one colour: its column, its button on a phone, and its badge.
	jobsTint(`[data-jobs-stage="leads"]`, "--j-stage", "var(--fw-muted)"),
	jobsTint(`[data-jobs-stage="preparing"]`, "--j-stage", "var(--fw-amber)"),
	jobsTint(`[data-jobs-stage="applied"]`, "--j-stage", "var(--ec-cobalt)"),
	jobsTint(`[data-jobs-stage="screening"]`, "--j-stage", "var(--ws-watch)"),
	jobsTint(`[data-jobs-stage="interviewing"]`, "--j-stage", "var(--fw-emerald)"),
	jobsTint(`[data-jobs-stage="closed"]`, "--j-stage", "var(--ec-red)"),
	css.Global(css.LayerBaseState, `button[data-jobs-stage][aria-pressed="true"]`, css.Decls("background: color-mix(in srgb, var(--j-stage) 18%, var(--fw-surface)); border-color: var(--j-stage); font-weight: 600")),
	css.GlobalMedia(css.LayerBaseState, jobsNarrow, `[data-jobs-col][data-here="false"]`, css.Decls("display: none")),
	css.Global(css.LayerBaseState, `[data-jobs-col][data-drop-over="true"]`, css.Decls("background: color-mix(in srgb, var(--j-stage) 16%, var(--fw-surface-alt)); outline: var(--fw-border-width-strong) dashed var(--j-stage); outline-offset: -3px")),

	// The title is the card's link; the whole card is its target.
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `[data-jobs-card]:hover`, css.Decls("border-color: var(--fw-border-strong)")),
	css.Global(css.LayerBaseState, `[data-jobs-card]:has(a:focus-visible), [data-jobs-card][data-selected="true"]`, css.Decls("border-color: var(--fw-fg); outline: var(--fw-border-width-strong) solid var(--fw-fg); outline-offset: 0")),
	css.Global(css.LayerBaseState, `[data-jobs-card][data-dragging="true"]`, css.Decls("opacity: 0.4; cursor: grabbing")),
	css.Global(css.LayerBaseState, `[data-jobs-density="compact"] [data-jobs-detail]`, css.Decls("display: none")),

	// How good and how urgent.
	jobsTint(`[data-jobs-tone="good"]`, "--j-tone", "var(--fw-emerald)"),
	jobsTint(`[data-jobs-tone="fair"]`, "--j-tone", "var(--fw-amber)"),
	jobsTint(`[data-jobs-tone="poor"]`, "--j-tone", "var(--ec-red)"),
	jobsTint(`[data-jobs-tone="none"]`, "--j-tone", "var(--fw-muted)"),
	css.Global(css.LayerBaseState, `[data-jobs-signal]::before`, css.Decls(`content: ""; flex: none; align-self: center; inline-size: 0.5rem; block-size: 0.5rem; border-radius: 50%; background: var(--j-tone)`)),
	css.Global(css.LayerBaseState, `[data-jobs-fit] rect`, css.Decls("fill: var(--j-tone)")),
	css.Global(css.LayerBaseState, `[data-jobs-fit] rect[data-track]`, css.Decls("fill: var(--fw-fg); opacity: 0.14")),
	css.Global(css.LayerBaseState, `[data-jobs-fit] rect[data-weak]`, css.Decls("fill: var(--ec-red)")),
	css.GlobalMedia(css.LayerBaseState, "(hover: hover)", `:is(a, button)[data-jobs-fact]:hover`, css.Decls("background: var(--fw-surface-alt); cursor: pointer")),
	css.Global(css.LayerBaseState, `button[data-jobs-fact][aria-pressed="true"]`, css.Decls("background: var(--fw-surface-alt); border-color: var(--fw-fg); color: var(--fw-fg)")),

	jobsTint(`[data-jobs-has="yes"]`, "--j-skill-ink", "var(--fw-emerald)"),
	jobsTint(`[data-jobs-has="partly"]`, "--j-skill-ink", "var(--fw-amber)"),
	jobsTint(`[data-jobs-has="no"]`, "--j-skill-ink", "var(--ec-red)"),
	css.Global(css.LayerBaseState, `[data-jobs-has]:not([data-jobs-has=""])`, css.Decls("--j-skill-line: color-mix(in srgb, var(--j-skill-ink) 50%, var(--fw-border)); --j-skill-fill: color-mix(in srgb, var(--j-skill-ink) 10%, var(--fw-surface))")),

	jobsTint(`[data-jobs-audit="error"]`, "--j-audit", "var(--ec-red)"),
	jobsTint(`[data-jobs-audit="warn"]`, "--j-audit", "var(--fw-amber)"),
	jobsTint(`[data-jobs-audit="pass"]`, "--j-audit", "var(--fw-emerald)"),

	jobsTint(`[data-jobs-tl="interview"]`, "--j-tl", "var(--fw-emerald)"),
	jobsTint(`[data-jobs-tl="submission"]`, "--j-tl", "var(--fw-emerald)"),
	jobsTint(`[data-jobs-tl="comm"]`, "--j-tl", "var(--ec-cobalt)"),
	jobsTint(`[data-jobs-tl="event"]`, "--j-tl", "var(--fw-muted)"),
	css.Global(css.LayerBaseState, `[data-jobs-tl]::before`, css.Decls(`content: ""; position: absolute; inset-inline-start: 0.125rem; inset-block-start: 0.45rem; inline-size: 0.625rem; block-size: 0.625rem; border-radius: 50%; background: var(--j-tl)`)),
	css.Global(css.LayerBaseState, `[data-jobs-tl]:not(:last-child)::after`, css.Decls(`content: ""; position: absolute; inset-inline-start: 0.4rem; inset-block: 1.25rem -0.2rem; inline-size: var(--fw-border-width); background: var(--fw-border-strong)`)),
	css.Global(css.LayerBaseState, `[data-jobs-record]:first-child`, css.Decls("border-block-start: 0; padding-block-start: 0")),
}
