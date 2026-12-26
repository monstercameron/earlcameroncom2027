package ui

import (
	"context"
	"fmt"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The report: every number of the search on one page, to read, print or paste
// elsewhere. Analytics has the charts to explore; this has the figures.

// jobsReportRows is how long a list of the report may be. It has no pages, so
// that it prints as a whole.
const jobsReportRows = 10

var (
	jobsReportBody  = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); min-inline-size: 0"))
	jobsReportPart  = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); min-inline-size: 0"))
	jobsReportTitle = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-lg); font-weight: 600; line-height: 1.3"))
	jobsReportList  = typedSheet(css.Decls("list-style: none; margin: 0; padding: 0; border-block-start: var(--fw-border-width) solid var(--fw-border)"))
	jobsReportLine  = typedSheet(css.Decls("display: flex; align-items: center; justify-content: space-between; gap: var(--fw-space-md); min-block-size: 2.5rem; padding-inline: var(--fw-space-2xs); border-block-end: var(--fw-border-width) solid var(--fw-border); color: inherit; font-size: var(--fw-text-md); text-decoration: none"),
		css.Hover(css.Decls("background: var(--fw-surface-alt); text-decoration: underline; text-underline-offset: 0.2em")), ds.FocusRing)
	jobsReportNum = typedSheet(css.Decls("font-weight: 600; font-variant-numeric: lining-nums tabular-nums"))
)

func loadJobsReport(ctx context.Context, _ *router.Context) (JobReportOut, error) {
	return JobsReport.Call(ctx, struct{}{})
}

// jobsReportSection is one numbered part of the report.
func jobsReportSection(id, title string, body ...h.Item) h.Node {
	id = "jobs-report-" + id
	return h.Section(append([]h.Item{jobsReportPart.Sheet(), h.Aria("labelledby", id), h.H2(jobsReportTitle.Sheet(), h.ID(id), h.T(title))}, body...)...)
}

// jobsReportRow is a line of a table, already written out.
type jobsReportRow struct {
	at    int
	cells []string
}

// jobsReportTable is a table with a name in its first column and numbers in the
// others, or a sentence when there is nothing to list.
func jobsReportTable(ctx context.Context, title, empty string, head []string, lines [][]string) h.Node {
	if len(lines) == 0 {
		return jobsNoRows(title, empty)
	}
	rows := make([]jobsReportRow, 0, len(lines))
	for i, l := range lines {
		rows = append(rows, jobsReportRow{i, l})
	}
	cols := make([]widgets.Column[jobsReportRow], 0, len(head))
	for i, name := range head {
		cols = append(cols, widgets.Column[jobsReportRow]{ID: strconv.Itoa(i), Title: kit.Lit(name), RowHeader: i == 0, Numeric: i > 0, NoWrap: i > 0,
			Value: func(x jobsReportRow) string { return x.cells[i] }})
	}
	// Four columns and more stack on a phone. A ruled table that stacks leaves
	// out the names of its columns, so it is one or the other.
	wide := len(head) > 3
	// The name is a heading, and not the caption of the table: a table that stacks
	// makes its caption as narrow as its longest word.
	return h.Div(jobsPanel.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), widgets.Table(ctx, widgets.TableOpts[jobsReportRow]{
		Common: kit.Common{AriaLabel: kit.Lit(title)}, Rows: jobsRows(rows), Key: func(x jobsReportRow) string { return strconv.Itoa(x.at) }, Dense: true, Ruled: !wide, Stack: wide, Columns: cols,
	}))
}

// jobsReportSkills lists the first skills. It can't be sorted as on Analytics:
// the arrows push the last column out of sight on a phone.
func jobsReportSkills(ctx context.Context, title, empty string, list []ReqCountOut) h.Node {
	if len(list) == 0 {
		return jobsNoRows(title, empty)
	}
	num := func(id, name string, get func(ReqCountOut) int) widgets.Column[ReqCountOut] {
		return widgets.Column[ReqCountOut]{ID: id, Title: kit.Lit(name), Numeric: true, Value: func(x ReqCountOut) string { return strconv.Itoa(get(x)) }}
	}
	return h.Div(jobsPanel.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), widgets.Table(ctx, widgets.TableOpts[ReqCountOut]{
		Common: kit.Common{AriaLabel: kit.Lit(title)}, Rows: jobsRows(list[:min(len(list), jobsReportRows)]), Key: func(x ReqCountOut) string { return x.Name }, Dense: true, Ruled: true,
		Columns: []widgets.Column[ReqCountOut]{
			{ID: "name", Title: kit.Lit("Skill"), RowHeader: true, Value: func(x ReqCountOut) string { return x.Name }},
			num("jobs", "Jobs", func(x ReqCountOut) int { return x.Jobs }),
			num("required", "Required", func(x ReqCountOut) int { return x.Required }),
			{ID: "has", Title: kit.Lit("You"), NoWrap: true, Value: func(x ReqCountOut) string { return strconv.Itoa(jobsHasRank(x)) }, Cell: jobsHasCell},
		},
	}))
}

// jobsReportFacts is a table of single numbers.
func jobsReportFacts(ctx context.Context, title string, lines ...[]string) h.Node {
	return jobsReportTable(ctx, title, "", []string{"Measure", "Count"}, lines)
}

func jobsReportFact(name string, n int) []string { return []string{name, strconv.Itoa(n)} }

// jobsReportCounts lists what was counted, without the zeros.
func jobsReportCounts(ctx context.Context, title, column, unit, empty string, list []CountRowOut) h.Node {
	var lines [][]string
	for _, c := range list {
		if c.Count > 0 && len(lines) < jobsReportRows {
			lines = append(lines, jobsReportFact(c.Name, c.Count))
		}
	}
	return jobsReportTable(ctx, title, empty, []string{column, unit}, lines)
}

// jobsReportLink is a number that leads to the page where it can be worked on.
type jobsReportLink struct {
	label string
	n     int
	href  string
}

func jobsReportLinks(title string, links ...jobsReportLink) h.Node {
	items := []h.Item{jobsReportList.Sheet()}
	for _, l := range links {
		items = append(items, h.Li(router.Link(l.href, jobsReportLine.Sheet(), h.Span(h.T(l.label)), h.Span(jobsReportNum.Sheet(), h.T(strconv.Itoa(l.n))))))
	}
	return h.Div(jobsPanel.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), h.Ul(items...))
}

// jobsReportShare is n of all in per cent, or a dash when there is no all.
func jobsReportShare(n, all int) string {
	if all == 0 {
		return "–"
	}
	return jobsPercent(100 * float64(n) / float64(all))
}

// jobsReportPay is an amount a year, or a dash where none is listed.
func jobsReportPay(n int) string {
	if n <= 0 {
		return "–"
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return "$" + s
}

// jobsReportScore is a score, or a dash when it sums up no job.
func jobsReportScore(jobs int, v float64) string {
	if jobs == 0 {
		return "–"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func jobsReportSummary(r JobReportOut) h.Node {
	a := r.Analytics
	reply, of := "–", "no application sent yet"
	if a.AppliedCount > 0 {
		reply, of = jobsPercent(a.ResponseRate), fmt.Sprintf("%d of %d, 95%% CI %s to %s", a.HeardBackCount, a.AppliedCount, jobsPercent(a.ResponseCILow), jobsPercent(a.ResponseCIHigh))
	}
	pay := "no pay listed yet"
	if r.Pay.SavedMedian > 0 {
		pay = jobsReportPay(r.Pay.SavedMedian) + " median pay"
	}
	return jobsReportSection("summary", "Executive summary", h.Div(jobsKPIStrip.Sheet(),
		jobsFigure("Total leads", strconv.Itoa(a.TotalLeads), fmt.Sprintf("%d to triage, %d dismissed", a.OpenInTriage, a.Dismissed)),
		jobsFigure("Active pipeline", strconv.Itoa(r.ActivePipeline), "from preparing to an offer"),
		jobsFigure("Applications sent", strconv.Itoa(a.AppliedCount), fmt.Sprintf("%d being tracked", a.TrackedApps)),
		jobsFigure("Reply rate", reply, of),
		jobsFigure("Interviews", strconv.Itoa(a.InterviewCount), jobsCount(a.OfferCount, "offer", "offers")),
		jobsFigure("Median fit", jobsReportScore(r.Scores.SavedCount, r.Scores.SavedMedian), pay),
	))
}

func jobsReportPipeline(ctx context.Context, r JobReportOut) h.Node {
	a := r.Analytics
	var stages, funnel [][]string
	if a.TotalLeads > 0 {
		for _, s := range r.Stages {
			stages = append(stages, []string{s.Name, strconv.Itoa(s.Count), jobsReportShare(s.Count, a.TotalLeads)})
		}
	}
	if a.TrackedApps > 0 {
		for _, f := range a.Funnel {
			funnel = append(funnel, []string{f.Label, strconv.Itoa(f.Count), jobsPercent(f.ShareOfTop), f.SharePrev})
		}
	}
	closed := h.Item(h.None())
	if a.AppliedCount > 0 {
		closed = h.P(jobsNote.Sheet(), h.T(fmt.Sprintf("Of the applications sent, %s and %s.", jobsCount(a.RejectedCount, "was rejected", "were rejected"), jobsCount(a.WithdrawnCount, "was withdrawn", "were withdrawn"))))
	}
	return jobsReportSection("pipeline", "Pipeline and conversion", h.Div(jobsSplit2.Sheet(),
		jobsReportTable(ctx, "Jobs by stage", "No jobs are saved yet.", []string{"Stage", "Jobs", "Of all leads"}, stages),
		h.Div(jobsReportPart.Sheet(),
			jobsReportTable(ctx, "How far applications get", "No application is tracked yet.", []string{"Step", "Applications", "Of tracked", "Of the step before"}, funnel),
			closed,
		),
	))
}

func jobsReportHealth(w JobReportWorkflowOut) h.Node {
	return jobsReportSection("health", "Today and workflow health", h.Div(jobsSplit2.Sheet(),
		jobsReportLinks("On Today",
			jobsReportLink{"Open actions", w.OpenTodayActions, "/jobs/today"},
			jobsReportLink{"Overdue follow-ups", w.OverdueFollowUps, "/jobs/today?kind=follow"},
			jobsReportLink{"Follow-ups due within seven days", w.DueThisWeek, "/jobs/list?followUp=week"},
			jobsReportLink{"Upcoming interviews", w.UpcomingInterviews, "/jobs/today?kind=interview"},
			jobsReportLink{"Deadlines within seven days", w.DeadlinesSoon, "/jobs/today?kind=deadline"},
			jobsReportLink{"Deadlines passed", w.DeadlinesPassed, "/jobs/today?kind=deadline"},
		),
		jobsReportLinks("In Workflow",
			jobsReportLink{"Ready to apply", w.ReadyToApply, "/jobs/workflow"},
			jobsReportLink{"Need answers", w.NeedsAnswers, "/jobs/workflow"},
			jobsReportLink{"Blocked", w.Blocked, "/jobs/workflow"},
			jobsReportLink{"Forms shared by several jobs", w.DuplicateFormGroups, "/jobs/workflow"},
			jobsReportLink{"Unanswered questions", w.UnansweredQuestions, "/jobs/workflow?view=answers"},
			jobsReportLink{"Applications without a log", w.MissingLogs, "/jobs/workflow?view=logs"},
		),
	))
}

func jobsReportValue(ctx context.Context, r JobReportOut) h.Node {
	p, s := r.Pay, r.Scores
	var pay, fit [][]string
	if p.SavedWithPay > 0 {
		pay = [][]string{
			{"Jobs that list pay", strconv.Itoa(p.SavedWithPay), strconv.Itoa(p.AppliedWithPay)},
			{"Lowest listed", jobsReportPay(p.SavedMin), "–"},
			{"Median", jobsReportPay(p.SavedMedian), jobsReportPay(p.AppliedMedian)},
			{"75th percentile", jobsReportPay(p.SavedP75), "–"},
			{"Highest listed", jobsReportPay(p.SavedMax), jobsReportPay(p.AppliedMax)},
		}
	}
	if s.SavedCount > 0 {
		fit = [][]string{
			{"Jobs with a score", strconv.Itoa(s.SavedCount), strconv.Itoa(s.AppliedCount)},
			{"Average", jobsReportScore(s.SavedCount, s.SavedAvg), jobsReportScore(s.AppliedCount, s.AppliedAvg)},
			{"Median", jobsReportScore(s.SavedCount, s.SavedMedian), jobsReportScore(s.AppliedCount, s.AppliedMedian)},
		}
	}
	var bands []CountRowOut
	if r.Analytics.TotalLeads > 0 {
		bands = []CountRowOut{{Name: "Strong, 80+", Count: s.Strong80Plus}, {Name: "Fair, 60–79", Count: s.Fair60To79}, {Name: "Weak, under 60", Count: s.WeakBelow60}, {Name: "No score", Count: s.Unscored}}
	}
	return jobsReportSection("value", "Compensation and fit",
		h.Div(jobsSplit3.Sheet(),
			jobsReportTable(ctx, "Listed pay in US dollars a year", "No saved job lists its pay yet.", []string{"Pay", "Saved", "Applied"}, pay),
			jobsReportTable(ctx, "Fit score, 0 to 100", "No saved job has a score yet.", []string{"Score", "Saved", "Applied"}, fit),
			jobsBars(ctx, "Saved jobs by fit", "Jobs", bands, true),
		),
		h.P(jobsNote.Sheet(), h.T("Hourly, weekly and monthly pay counts as a full year. The median and the 75th percentile take the middle of each listed range.")),
	)
}

func jobsReportActivity(ctx context.Context, r JobReportOut) h.Node {
	a := r.Activity
	return jobsReportSection("activity", "Activity and sourcing",
		h.Div(jobsSplit2.Sheet(),
			jobsWeeks(ctx, r.Analytics.Weekly),
			jobsReportFacts(ctx, "Pace and coverage",
				[]string{"Applications a week, last four weeks", strconv.FormatFloat(a.WeeklyAvg4W, 'f', -1, 64)},
				jobsReportFact("Busiest week of the last twelve", a.WeeklyPeak),
				jobsReportFact("Employers with a saved job", a.Companies),
				jobsReportFact("Skills noted from postings", a.Requirements),
				jobsReportFact("Assistant calls over MCP", a.MCPCallsTotal),
			),
		),
		h.Div(jobsSplit3.Sheet(),
			jobsReportFacts(ctx, "Prepared and sent",
				jobsReportFact("Tailored résumés", a.TailoredResumes), jobsReportFact("Cover letters", a.CoverLetters), jobsReportFact("Submissions kept", a.Submissions),
				jobsReportFact("Submitted files", a.SubmittedFiles), jobsReportFact("Application logs", a.ApplicationLogs)),
			jobsReportFacts(ctx, "Searches and research",
				jobsReportFact("Saved employer searches", a.SavedSearches), jobsReportFact("Open postings on watched boards", a.WatchedListings),
				jobsReportFact("Research targets waiting", a.ResearchPending), jobsReportFact("Research targets claimed", a.ResearchClaimed), jobsReportFact("Research targets checked", a.ResearchChecked)),
			h.Div(jobsReportPart.Sheet(),
				jobsReportCounts(ctx, "Employer email by kind", "Kind", "Messages", "No employer email has been imported yet.", a.EmployerMessagesByKind),
				h.P(jobsNote.Sheet(), h.T(fmt.Sprintf("Also logged by hand: %s and %s.", jobsCount(a.Communications, "message", "messages"), jobsCount(a.InterviewsTotal, "interview", "interviews")))),
			),
		),
	)
}

func jobsReportOutcomes(ctx context.Context, r JobReportOut) h.Node {
	const none = "No application has been sent yet."
	var versions [][]string
	for _, v := range r.Analytics.VariantArms[:min(len(r.Analytics.VariantArms), jobsReportRows)] {
		versions = append(versions, []string{v.Name, strconv.Itoa(v.N), strconv.Itoa(v.Heard), jobsPercent(v.Rate), jobsPercent(v.CILow) + " to " + jobsPercent(v.CIHigh), strconv.Itoa(v.Interview), strconv.Itoa(v.Offer)})
	}
	tables := []h.Item{jobsOutcomeGrid.Sheet(),
		jobsReportTable(ctx, "By résumé version", none, []string{"Version", "Sent", "Replies", "Reply rate", "95% CI", "Interviews", "Offers"}, versions)}
	for _, d := range []struct{ dimension, title string }{{"Lead source", "By lead source"}, {"Role type", "By role type"}, {"Fit score", "By fit score"}} {
		var groups []OutcomeGroupOut
		for _, g := range r.Analytics.OutcomeGroups {
			if g.Dimension == d.dimension {
				groups = append(groups, g)
			}
		}
		if d.dimension == "Fit score" {
			jobsSortBands(groups)
		}
		var lines [][]string
		for _, g := range groups[:min(len(groups), jobsReportRows)] {
			lines = append(lines, []string{g.Label, strconv.Itoa(g.Sent), strconv.Itoa(g.Replies), jobsPercent(g.ReplyRate), strconv.Itoa(g.Interviews), jobsPercent(g.InterviewRate)})
		}
		tables = append(tables, jobsReportTable(ctx, d.title, none, []string{d.dimension, "Sent", "Replies", "Reply rate", "Interviews", "Interview rate"}, lines))
	}
	return jobsReportSection("outcomes", "Outcomes and résumé performance",
		h.P(jobsNote.Sheet(), h.T("By résumé version, a reply is any answer, as the stage reached shows. The other tables count only replies recorded from employers' email. A rate from a handful of applications can change with the next one.")),
		h.Div(tables...))
}

func jobsReportMarket(ctx context.Context, r JobReportOut) h.Node {
	a := r.Analytics
	gaps := "The profile covers every skill recorded."
	if len(a.TopRequirements) == 0 {
		gaps = "No skills are recorded yet."
	}
	return jobsReportSection("market", "Market, skills and geography",
		h.Div(jobsSplit2.Sheet(),
			jobsReportSkills(ctx, "Skills asked for most", "No skills are recorded yet.", a.TopRequirements),
			jobsReportSkills(ctx, "Profile gaps", gaps, a.ProfileGaps),
		),
		h.Div(jobsSplit3.Sheet(),
			jobsReportCounts(ctx, "Work type", "Work type", "Jobs", "No jobs are saved yet.", a.Arrangements),
			jobsReportCounts(ctx, "Top markets", "Market", "Jobs", "No jobs are saved yet.", a.Markets),
			jobsReportCounts(ctx, "Top hiring states", "State", "Jobs", "No job says which states it hires in.", a.OpenByState),
		),
		h.P(jobsNote.Sheet(), h.T(jobsCount(a.OpenNationwide, "job", "jobs")+" can be done from anywhere in the United States.")),
	)
}

func JobsReportPage(ctx context.Context, _ *router.Context, data rx.Read[JobReportOut]) h.Node {
	report := rx.NewEqual(data.Peek(), func(a, b JobReportOut) bool { return false })
	rev, busy := rx.New(0), rx.New(false)
	toaster := widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd})
	refresh := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		app.Go(ctx, func(ctx context.Context) {
			defer busy.Set(false)
			r, err := JobsReport.Call(ctx, struct{}{})
			if err != nil {
				jobsFailed(toaster, "The report could not be refreshed", err)
				return
			}
			report.Set(r)
			rev.Update(func(n int) int { return n + 1 })
			toaster.Show(widgets.Toast{ID: "jobs-report", Title: kit.Lit("Report refreshed"), Tone: widgets.ToneSuccess})
		})
	}
	copyText := func() {
		ds.Copy(report.Peek().Markdown, func(ok bool) {
			note := widgets.Toast{ID: "jobs-report", Title: kit.Lit("Report copied"), Tone: widgets.ToneSuccess}
			if !ok {
				note.Title, note.Tone = kit.Lit("The browser did not allow copying"), widgets.ToneDanger
			}
			toaster.Show(note)
		})
	}
	jobsPrintLight(ctx)

	button := func(ctx context.Context, label string, icon func(context.Context) h.Node, do func()) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Leading: icon, Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: do})
	}
	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Job search report", Crumb: "Report"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-report-title"), h.Data("jobs-report", "true"),
			toaster.Node(ctx),
			jobsSubnavBar(ctx, "report"),
			h.Div(jobsHead.Sheet(),
				h.Div(jobsPart.Sheet(),
					h.H1(jobsTitle.Sheet(), h.ID("jobs-report-title"), h.T("Report")),
					h.P(jobsNote.Sheet(), h.Text(func(t *rx.Track) string {
						return "Every number of the search, as of " + jobsDay(report.Get(t).GeneratedAt) + " UTC."
					})),
				),
				h.Div(jobsInlineRow.Sheet(), h.Data("jobs-report-actions", "true"),
					button(ctx, "Copy Markdown", cue("copy"), copyText),
					button(ctx, "Print / PDF", cue("file"), jobsPrint),
					button(ctx, "Refresh", cue("refresh"), refresh),
				),
			),
			h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
				r := report.Peek()
				return h.Div(jobsReportBody.Sheet(),
					jobsReportSummary(r),
					jobsReportPipeline(ctx, r),
					jobsReportHealth(r.Workflow),
					jobsReportValue(ctx, r),
					jobsReportActivity(ctx, r),
					jobsReportOutcomes(ctx, r),
					jobsReportMarket(ctx, r),
				)
			}),
		)
	})
}
