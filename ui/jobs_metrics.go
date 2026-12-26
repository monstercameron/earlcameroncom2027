package ui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// jobsOutcomeGrid puts tables of six columns side by side only where each has
// the room for them.
var jobsOutcomeGrid = typedSheet(css.Decls("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 34rem), 1fr)); align-items: start; gap: var(--fw-space-lg)"))

func loadJobsAnalytics(ctx context.Context, _ *router.Context) (JobAnalyticsOut, error) {
	return JobsAnalytics.Call(ctx, struct{}{})
}

// jobsRows holds rows that do not change. A table that is only given RowsFn
// logs that its Rows are missing, though it needs just one of the two:
// https://github.com/monstercameron/GoWebFrameWidgets/issues/349
func jobsRows[T any](rows []T) *rx.Signal[[]T] {
	return rx.NewEqual(rows, func(a, b []T) bool { return false })
}

func jobsPercent(v float64) string { return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + "%" }

// jobsFigure is one of the big numbers at the top of Analytics and Data.
func jobsFigure(label, value, sub string) h.Node {
	return h.Div(jobsKPICard.Sheet(), h.Span(jobsKPILabel.Sheet(), h.T(label)), h.Span(jobsKPIVal.Sheet(), h.T(value)), h.Span(jobsKPISub.Sheet(), h.T(sub)))
}

// jobsBars is a chart of counts by name.
func jobsBars(ctx context.Context, title, unit string, rows []CountRowOut, across bool) h.Node {
	if len(rows) == 0 {
		return jobsNoRows(title, "There is nothing to count yet.")
	}
	labels, vals := make([]kit.Text, 0, len(rows)), make([]float64, 0, len(rows))
	for _, r := range rows {
		// A bar prints its number only where it has room, and the short ones are
		// the point of a funnel. So there the number goes with the name.
		name := r.Name
		if across {
			name = fmt.Sprintf("%s, %d", r.Name, r.Count)
		}
		labels, vals = append(labels, kit.Lit(name)), append(vals, float64(r.Count))
	}
	return h.Div(jobsPanel.Sheet(), jobsChart.Sheet(), charts.Bar(ctx, charts.BarOpts{
		Title: kit.Lit(title), Horizontal: across, ShowValues: !across, DataToggle: true, Labels: rx.Const(labels),
		Series: rx.Const([]charts.Values{{Key: "count", Name: kit.Lit(unit), Values: vals}}),
	}))
}

// jobsWeeks is a chart of the applications sent in each week.
func jobsWeeks(ctx context.Context, weekly []WeeklyPointOut) h.Node {
	const title = "Applications sent each week"
	// A line of zeros gets an axis that starts below zero.
	if !slices.ContainsFunc(weekly, func(w WeeklyPointOut) bool { return w.Count > 0 }) {
		return jobsNoRows(title, "No application was sent in these weeks.")
	}
	weeks := make([]charts.Point, 0, len(weekly))
	for i, w := range weekly {
		weeks = append(weeks, charts.Point{X: float64(i), Y: float64(w.Count)})
	}
	week := func(x float64) string {
		if i := int(math.Round(x)); math.Abs(x-math.Round(x)) < 0.01 && i >= 0 && i < len(weekly) {
			return weekly[i].Label
		}
		return ""
	}
	return h.Div(jobsPanel.Sheet(), jobsChart.Sheet(), charts.Area(ctx, charts.AreaOpts{
		Title: kit.Lit(title), Curve: charts.CurveLinear, Markers: true, DataToggle: true, FormatX: week,
		FormatY: func(y float64) string { // half an application is none
			if y != math.Trunc(y) {
				return ""
			}
			return strconv.Itoa(int(y))
		},
		Series: rx.Const([]charts.Series{{Key: "weekly", Name: kit.Lit("Sent"), Points: weeks}}),
	}))
}

// jobsNoRows stands in for a table that has none. Without rows, a table puts
// role="status" on the only cell it draws, and its row is left without a cell.
func jobsNoRows(title, empty string) h.Node {
	return h.Div(jobsPanel.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), h.P(jobsNote.Sheet(), h.T(empty)))
}

func jobsCountTable(ctx context.Context, title, column, empty string, rows []CountRowOut) h.Node {
	if len(rows) == 0 {
		return jobsNoRows(title, empty)
	}
	return h.Div(jobsPanel.Sheet(), widgets.Table(ctx, widgets.TableOpts[CountRowOut]{
		Title: kit.Lit(title), Rows: jobsRows(rows), Key: func(x CountRowOut) string { return x.Name }, Dense: true, Ruled: true, PageSize: jobsPages(len(rows), 10),
		Columns: []widgets.Column[CountRowOut]{
			{ID: "name", Title: kit.Lit(column), RowHeader: true, Sortable: true, Value: func(x CountRowOut) string { return x.Name }},
			{ID: "count", Title: kit.Lit("Jobs"), Numeric: true, Sortable: true, Value: func(x CountRowOut) string { return strconv.Itoa(x.Count) }, Less: func(a, b CountRowOut) int { return a.Count - b.Count }},
		},
	}))
}

func jobsShares(ctx context.Context, title string, rows []CountRowOut, most int) h.Node {
	var shares []charts.Share
	rest := 0
	for i, c := range rows {
		if c.Count == 0 {
			continue
		}
		if i >= most {
			rest += c.Count
			continue
		}
		shares = append(shares, charts.Share{ID: c.Name, Label: kit.Lit(c.Name), Value: float64(c.Count), Text: kit.Lit(strconv.Itoa(c.Count))})
	}
	if rest > 0 {
		shares = append(shares, charts.Share{ID: "rest", Label: kit.Lit("Everything else"), Value: float64(rest), Text: kit.Lit(strconv.Itoa(rest))})
	}
	return h.Div(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), charts.ShareBar(ctx, charts.ShareBarOpts{Common: kit.Common{AriaLabel: kit.Lit(title)}, Shares: rx.Const(shares)}))
}

func jobsReqTable(ctx context.Context, title, empty string, rows []ReqCountOut) h.Node {
	if len(rows) == 0 {
		return jobsNoRows(title, empty)
	}
	num := func(id, name string, get func(ReqCountOut) int) widgets.Column[ReqCountOut] {
		return widgets.Column[ReqCountOut]{ID: id, Title: kit.Lit(name), Numeric: true, Sortable: true, Value: func(x ReqCountOut) string { return strconv.Itoa(get(x)) }, Less: func(a, b ReqCountOut) int { return get(a) - get(b) }}
	}
	return h.Div(jobsPanel.Sheet(), widgets.Table(ctx, widgets.TableOpts[ReqCountOut]{
		Title: kit.Lit(title), Rows: jobsRows(rows), Key: func(x ReqCountOut) string { return x.Name }, Dense: true, Ruled: true, PageSize: jobsPages(len(rows), 12),
		Columns: []widgets.Column[ReqCountOut]{
			{ID: "name", Title: kit.Lit("Skill"), RowHeader: true, Sortable: true, Value: func(x ReqCountOut) string { return x.Name }},
			num("jobs", "Jobs", func(x ReqCountOut) int { return x.Jobs }),
			num("required", "Required", func(x ReqCountOut) int { return x.Required }),
			{ID: "has", Title: kit.Lit("You"), NoWrap: true, Sortable: true, Less: func(a, b ReqCountOut) int { return jobsHasRank(a) - jobsHasRank(b) }, Value: func(x ReqCountOut) string { return strconv.Itoa(jobsHasRank(x)) }, Cell: jobsHasCell},
		},
	}))
}

// jobsHasCell says whether the profile has a skill.
func jobsHasCell(_ context.Context, x ReqCountOut) h.Node {
	switch jobsHasRank(x) {
	case 0:
		return jobsSignalNode("poor", "Missing")
	case 1:
		return jobsSignalNode("fair", "Partly")
	case 2:
		return jobsSignalNode("good", "Have")
	}
	return h.Span(jobsNote.Sheet(), h.T("Not known"))
}

// jobsHasRank orders skills by how well the profile covers them, worst first.
func jobsHasRank(x ReqCountOut) int {
	switch {
	case x.OwnerNo > 0:
		return 0
	case x.OwnerPartly > 0:
		return 1
	case x.OwnerYes > 0:
		return 2
	}
	return 3
}

// jobsPages is the page size of a table that needs pages, and 0 for one that
// fits: a single page has nothing to turn to.
func jobsPages(rows, size int) int {
	if rows <= size {
		return 0
	}
	return size
}

// jobsVariants compares the résumé versions: which one gets replies, and
// whether the difference could as well be luck.
func jobsVariants(ctx context.Context, r JobAnalyticsOut, toaster *widgets.Toaster, refresh func()) h.Node {
	labelled := []VariantArmOut{}
	for _, a := range r.VariantArms {
		if !a.Unlabelled && a.N > 0 {
			labelled = append(labelled, a)
		}
	}
	items := []h.Item{}
	switch {
	case r.AppliedCount == 0:
		items = append(items, h.P(jobsNote.Sheet(), h.T("Once applications are out, the replies each version of the résumé gets are compared here.")))
	case len(labelled) == 0:
		// One range alone compares nothing, so it is a sentence and not a chart.
		items = append(items, h.P(jobsProse.Sheet(), h.T(fmt.Sprintf("%s of the %d applications sent got a reply. The true rate is likely between %s and %s. Label the résumé each one went out with, and the versions are compared here.",
			jobsPercent(r.ResponseRate), r.AppliedCount, jobsPercent(r.ResponseCILow), jobsPercent(r.ResponseCIHigh)))))
	default:
		items = append(items, h.P(jobsNote.Sheet(), h.T("The line is the reply rate so far. The band is the range the true rate is in, 95 times out of 100. Where bands overlap, the difference could be luck.")))
	}

	// One mark for each version, side by side. A band joins the points of one
	// series, so each version is a series of its own, a short stretch wide.
	// https://github.com/monstercameron/GoWebFrameWidgets/issues/348
	type arm struct {
		name            string
		n               int
		low, high, rate float64
	}
	arms := []arm{{"All applications", r.AppliedCount, r.ResponseCILow, r.ResponseCIHigh, r.ResponseRate}}
	for _, a := range r.VariantArms {
		if a.N > 0 {
			arms = append(arms, arm{a.Name, a.N, a.CILow, a.CIHigh, a.Rate})
		}
	}
	if r.AppliedCount > 0 && len(labelled) > 0 {
		var series []charts.RangeSeries
		for i, a := range arms {
			x := float64(i)
			at := func(x float64) charts.RangePoint {
				return charts.RangePoint{X: x, Low: a.low, High: a.high, Center: a.rate, HasCenter: true}
			}
			series = append(series, charts.RangeSeries{Key: strconv.Itoa(i), Name: kit.Lit(fmt.Sprintf("%s, %d sent", a.name, a.n)), Points: []charts.RangePoint{at(x - 0.3), at(x + 0.3)}})
		}
		full := func(x float64) string {
			if i := int(math.Round(x)); i >= 0 && i < len(arms) {
				return arms[i].name
			}
			return ""
		}
		items = append(items, h.Div(jobsChart.Sheet(), charts.RangeBand(ctx, charts.RangeBandOpts{
			Title: kit.Lit("Share of applications that got a reply"), YDomain: charts.Domain{Min: 0, Max: 100}, DataToggle: true, FormatY: jobsPercent, FormatXFull: full,
			// The axis has numbers only, and picks its own. The legend has the names.
			FormatX: func(float64) string { return "" },
			Legend:  charts.LegendBottom, Series: rx.Const(series),
		})))
	}
	if len(labelled) > 0 {
		num := func(id, name string, get func(VariantArmOut) int) widgets.Column[VariantArmOut] {
			return widgets.Column[VariantArmOut]{ID: id, Title: kit.Lit(name), Numeric: true, Value: func(x VariantArmOut) string { return strconv.Itoa(get(x)) }}
		}
		items = append(items, widgets.Table(ctx, widgets.TableOpts[VariantArmOut]{
			Common: kit.Common{AriaLabel: kit.Lit("Résumé versions")}, Rows: jobsRows(r.VariantArms), Key: func(x VariantArmOut) string { return x.Name }, Dense: true, Stack: true, // not Ruled, as in jobsOutcomes
			Columns: []widgets.Column[VariantArmOut]{
				{ID: "name", Title: kit.Lit("Version"), RowHeader: true, Value: func(x VariantArmOut) string { return x.Name }},
				num("n", "Sent", func(x VariantArmOut) int { return x.N }), num("heard", "Replies", func(x VariantArmOut) int { return x.Heard }),
				{ID: "rate", Title: kit.Lit("Reply rate"), Numeric: true, NoWrap: true, Value: func(x VariantArmOut) string { return jobsPercent(x.Rate) }},
				{ID: "range", Title: kit.Lit("Likely range"), Numeric: true, NoWrap: true, Value: func(x VariantArmOut) string { return jobsPercent(x.CILow) + " to " + jobsPercent(x.CIHigh) }},
				num("interviews", "Interviews", func(x VariantArmOut) int { return x.Interview }), num("offers", "Offers", func(x VariantArmOut) int { return x.Offer }),
			},
		}))
	}
	for _, c := range r.VariantCompares {
		tone := map[string]widgets.Tone{"good": widgets.ToneSuccess, "bad": widgets.ToneDanger}[c.Tone]
		if tone == "" {
			tone = widgets.ToneInfo
		}
		items = append(items, widgets.Alert(ctx, widgets.AlertOpts{Tone: tone, Text: kit.Lit(c.Verdict)}))
	}
	if len(r.VariantApps) > 0 {
		items = append(items, kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Lit("Label your applications"), Body: func(ctx context.Context) h.Node { return jobsLabeller(ctx, r, toaster, refresh) }}))
	}
	return jobsPanelOf("Which résumé gets replies", items...)
}

// jobsOutcomeBands is the order of the fit scores, best first. The other groups
// come with the largest one first.
var jobsOutcomeBands = []string{"80 and above", "60–79", "Below 60", "Unscored"}

func jobsSortBands(rows []OutcomeGroupOut) {
	slices.SortStableFunc(rows, func(a, b OutcomeGroupOut) int {
		return slices.Index(jobsOutcomeBands, a.Label) - slices.Index(jobsOutcomeBands, b.Label)
	})
}

// jobsOutcomes compares what became of the applications by where the lead came
// from, what the role was and how well it fitted.
func jobsOutcomes(ctx context.Context, groups []OutcomeGroupOut) h.Node {
	const title = "Outcomes by source, role and fit"
	if len(groups) == 0 {
		return jobsPanelOf(title, h.P(jobsNote.Sheet(), h.T("No application has been sent yet. Once some are out, this shows which sources, roles and scores lead to replies and interviews.")))
	}
	// Not sortable: the arrows would take the room the names need.
	num := func(id, name string, get func(OutcomeGroupOut) string) widgets.Column[OutcomeGroupOut] {
		return widgets.Column[OutcomeGroupOut]{ID: id, Title: kit.Lit(name), Numeric: true, NoWrap: true, Value: get}
	}
	tables := []h.Item{jobsOutcomeGrid.Sheet()}
	for _, d := range []struct{ dimension, title, column string }{
		{"Lead source", "By lead source", "Source"}, {"Role type", "By role type", "Role"}, {"Fit score", "By fit score", "Score"},
	} {
		var rows []OutcomeGroupOut
		for _, g := range groups {
			if g.Dimension == d.dimension {
				rows = append(rows, g)
			}
		}
		if len(rows) == 0 {
			continue
		}
		if d.dimension == "Fit score" {
			jobsSortBands(rows)
		}
		// Not Ruled: on a phone a ruled table that stacks leaves out the names of
		// its columns, and these are all numbers.
		tables = append(tables, h.Div(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(d.title)), widgets.Table(ctx, widgets.TableOpts[OutcomeGroupOut]{
			Common: kit.Common{AriaLabel: kit.Lit(d.title), Size: kit.SizeSm}, Rows: jobsRows(rows), Key: func(x OutcomeGroupOut) string { return x.Label }, Dense: true, Stack: true, PageSize: jobsPages(len(rows), 10),
			Columns: []widgets.Column[OutcomeGroupOut]{
				{ID: "label", Title: kit.Lit(d.column), RowHeader: true, Value: func(x OutcomeGroupOut) string { return x.Label }},
				num("sent", "Sent", func(x OutcomeGroupOut) string { return strconv.Itoa(x.Sent) }),
				num("replies", "Replies", func(x OutcomeGroupOut) string { return strconv.Itoa(x.Replies) }),
				num("replyRate", "Reply rate", func(x OutcomeGroupOut) string { return jobsPercent(x.ReplyRate) }),
				num("interviews", "Interviews", func(x OutcomeGroupOut) string { return strconv.Itoa(x.Interviews) }),
				num("interviewRate", "Interview rate", func(x OutcomeGroupOut) string { return jobsPercent(x.InterviewRate) }),
			},
		})))
	}
	return jobsPanelOf(title,
		h.P(jobsNote.Sheet(), h.T("Replies are the ones recorded from employers' email. A rate from a handful of applications can change with the next one.")),
		h.Div(tables...))
}

// jobsLabeller gives the applications their version, one line each.
func jobsLabeller(ctx context.Context, r JobAnalyticsOut, toaster *widgets.Toaster, refresh func()) h.Node {
	limit := rx.New(10)
	var known []kit.Option
	for _, a := range r.VariantArms {
		if !a.Unlabelled {
			known = append(known, kit.Option{Value: a.Name, Label: kit.Lit(a.Name)})
		}
	}
	return h.Div(jobsPart.Sheet(),
		h.Key(limit.Get, func(ctx context.Context, n int) h.Node {
			rows := []h.Item{jobsRecords.Sheet()}
			for _, a := range r.VariantApps[:min(n, len(r.VariantApps))] {
				value, saved := rx.New(a.Variant), a.Variant
				save := func(string) {
					v := strings.TrimSpace(value.Peek())
					if v == saved {
						return
					}
					saved = v
					app.Go(ctx, func(ctx context.Context) {
						if _, err := JobsSaveVariant.Call(ctx, JobVariantIn{JobID: a.JobID, Variant: v}); err != nil {
							jobsFailed(toaster, "The label was not saved", err)
							return
						}
						toaster.Show(widgets.Toast{ID: "jobs-label", Title: kit.Lit("Label saved"), Text: kit.Lit(a.Company), Tone: widgets.ToneSuccess})
					})
				}
				rows = append(rows, h.Li(jobsLabelRow.Sheet(), h.Data("jobs-record", "true"),
					h.Div(jobsRecordT.Sheet(), h.Strong(h.T(a.Title)), h.P(jobsNote.Sheet(), h.T(a.Company+", "+strings.ToLower(a.Status)))),
					kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Version sent to " + a.Company), HideLabel: true, Placeholder: kit.Lit("Version"), Suggestions: known, Value: value, OnChange: save}),
				))
			}
			return h.Ul(rows...)
		}),
		h.Div(jobsBetweenRow.Sheet(),
			h.If(func(t *rx.Track) bool { return limit.Get(t) < len(r.VariantApps) }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Show all " + strconv.Itoa(len(r.VariantApps))), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { limit.Set(len(r.VariantApps)) }})
			}),
			// Every label changes the comparison above. Drawing it again after each
			// one would take the list away from under the cursor.
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Compare again"), Leading: cue("refresh"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: refresh}),
		),
	)
}

func JobsMetricsPage(ctx context.Context, _ *router.Context, data rx.Read[JobAnalyticsOut]) h.Node {
	report := rx.NewEqual(data.Peek(), func(a, b JobAnalyticsOut) bool { return false })
	rev := rx.New(0)
	toaster := widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd})
	refresh := func() {
		app.Go(ctx, func(ctx context.Context) {
			r, err := JobsAnalytics.Call(ctx, struct{}{})
			if err != nil {
				jobsFailed(toaster, "The numbers could not be refreshed", err)
				return
			}
			report.Set(r)
			rev.Update(func(n int) int { return n + 1 })
		})
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Job analytics", Crumb: "Analytics"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-metrics-title"),
			toaster.Node(ctx),
			jobsSubnavBar(ctx, "metrics"),
			h.Div(jobsHead.Sheet(),
				h.H1(jobsTitle.Sheet(), h.ID("jobs-metrics-title"), h.T("Analytics")),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Full report"), Href: "/jobs/report", Leading: cue("eye"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}}),
			),
			h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
				r := report.Peek()
				funnel := make([]CountRowOut, 0, len(r.Funnel))
				for _, f := range r.Funnel {
					funnel = append(funnel, CountRowOut{Name: f.Label, Count: f.Count})
				}
				scores := make([]CountRowOut, 0, len(r.ScoreBands))
				for _, b := range r.ScoreBands {
					scores = append(scores, CountRowOut{Name: b.Label, Count: b.Count})
				}
				// The title has the unit, so that every label fits under its bar.
				ages := slices.Clone(r.ListingAges)
				for i := range ages {
					ages[i].Name = strings.TrimSuffix(ages[i].Name, " days")
				}
				home := ""
				if r.HomeState != "" {
					home = " Your state is " + r.HomeState + "."
				}
				covered := "The profile covers every skill recorded."
				if len(r.TopRequirements) == 0 {
					covered = "No skills are recorded yet."
				}
				return h.Div(jobsDetailMain.Sheet(),
					h.Div(jobsKPIStrip.Sheet(),
						jobsFigure("Jobs saved", strconv.Itoa(r.TotalLeads), fmt.Sprintf("%d to triage, %d dismissed", r.OpenInTriage, r.Dismissed)),
						jobsFigure("Applications sent", strconv.Itoa(r.AppliedCount), fmt.Sprintf("%d being tracked", r.TrackedApps)),
						jobsFigure("Reply rate", jobsPercent(r.ResponseRate), fmt.Sprintf("%d of %d, likely %s to %s", r.HeardBackCount, r.AppliedCount, jobsPercent(r.ResponseCILow), jobsPercent(r.ResponseCIHigh))),
						jobsFigure("Interviews", strconv.Itoa(r.InterviewCount), jobsCount(r.OfferCount, "offer", "offers")+", "+jobsCount(r.RejectedCount, "rejection", "rejections")),
					),
					h.Div(jobsSplit2.Sheet(),
						jobsBars(ctx, "How far applications get", "Applications", funnel, true),
						jobsWeeks(ctx, r.Weekly),
					),
					jobsOutcomes(ctx, r.OutcomeGroups),
					jobsVariants(ctx, r, toaster, refresh),
					h.Div(jobsSplit2.Sheet(),
						jobsReqTable(ctx, "Skills the jobs ask for most", "No skills are recorded yet.", r.TopRequirements),
						jobsReqTable(ctx, "Skills to learn or to add to the profile", covered, r.ProfileGaps),
					),
					h.Div(jobsSplit2.Sheet(),
						jobsBars(ctx, "How well the saved jobs fit", "Jobs", scores, false),
						jobsBars(ctx, "How old postings were when saved, in days", "Jobs", ages, false),
					),
					jobsPanelOf("What kind of jobs", h.Div(jobsSplit2.Sheet(), jobsShares(ctx, "Work type", r.Arrangements, 6), jobsShares(ctx, "Market", r.Markets, 6))),
					h.Div(jobsPart.Sheet(),
						h.H2(jobsPanelTitle.Sheet(), h.T("Where the jobs are")),
						h.P(jobsNote.Sheet(), h.T(fmt.Sprintf("%s can be done from anywhere in the United States.%s The head office is known for %d of %d companies.", jobsCount(r.OpenNationwide, "job", "jobs"), home, r.CompaniesWithHQ, r.CompaniesTotal))),
					),
					h.Div(jobsSplit3.Sheet(),
						jobsCountTable(ctx, "Open to people in", "State", "No job says which states it hires in.", r.OpenByState),
						jobsCountTable(ctx, "How far remote reaches", "Reach", "No remote jobs yet.", r.RemoteReach),
						jobsCountTable(ctx, "Head office", "State", "No head offices are recorded yet.", r.HQByState),
					),
				)
			}),
		)
	})
}
