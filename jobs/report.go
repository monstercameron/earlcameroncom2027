//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SearchReport is every number of the job search in one place: /jobs/report
// draws it, and get_job_search_report returns it. It counts and never names: no
// job, person or address is in it.
type SearchReport struct {
	GeneratedAt string          `json:"generatedAt"` // RFC 3339, UTC
	Analytics   AnalyticsReport `json:"analytics"`   // without its row per application
	Stages      []CountRow      `json:"stages"`      // each job once; a dismissed lead is under Dismissed only
	Scores      ReportScores    `json:"scores"`
	Pay         ReportPay       `json:"pay"`
	Workflow    ReportWorkflow  `json:"workflow"`
	Activity    ReportActivity  `json:"activity"`
}

// ReportScores sums up the fit scores, 0 to 100. The four bands add up to every
// saved job.
type ReportScores struct {
	SavedCount    int     `json:"savedCount"` // saved jobs that have a score
	SavedAvg      float64 `json:"savedAvg"`
	SavedMedian   float64 `json:"savedMedian"`
	AppliedCount  int     `json:"appliedCount"` // of the jobs applied to
	AppliedAvg    float64 `json:"appliedAvg"`
	AppliedMedian float64 `json:"appliedMedian"`
	Strong80Plus  int     `json:"strong80Plus"`
	Fair60To79    int     `json:"fair60To79"`
	WeakBelow60   int     `json:"weakBelow60"`
	Unscored      int     `json:"unscored"`
}

// ReportPay sums up the listed pay in US dollars a year. Min and Max are the
// ends of the listed ranges; the median and the 75th percentile take the middle
// of each range. Pay in another currency is left out.
type ReportPay struct {
	SavedWithPay   int `json:"savedWithPay"`
	SavedMin       int `json:"savedMin"`
	SavedMedian    int `json:"savedMedian"`
	SavedP75       int `json:"savedP75"`
	SavedMax       int `json:"savedMax"`
	AppliedWithPay int `json:"appliedWithPay"`
	AppliedMedian  int `json:"appliedMedian"`
	AppliedMax     int `json:"appliedMax"`
}

// ReportWorkflow counts what waits for the owner, by the rules of Today and
// Workflow, so that the numbers agree with the pages they lead to.
type ReportWorkflow struct {
	OpenTodayActions    int `json:"openTodayActions"`
	OverdueFollowUps    int `json:"overdueFollowUps"`
	DueThisWeek         int `json:"dueThisWeek"`
	UpcomingInterviews  int `json:"upcomingInterviews"`
	DeadlinesSoon       int `json:"deadlinesSoon"`   // within seven days, not applied yet
	DeadlinesPassed     int `json:"deadlinesPassed"` // not applied, and still open on Today
	ReadyToApply        int `json:"readyToApply"`
	NeedsAnswers        int `json:"needsAnswers"`
	Blocked             int `json:"blocked"`
	DuplicateFormGroups int `json:"duplicateFormGroups"`
	UnansweredQuestions int `json:"unansweredQuestions"`
	MissingLogs         int `json:"missingLogs"`
}

// ReportActivity counts what the search has produced so far.
type ReportActivity struct {
	Companies              int        `json:"companies"` // employers with a saved job
	Requirements           int        `json:"requirements"`
	TailoredResumes        int        `json:"tailoredResumes"`
	CoverLetters           int        `json:"coverLetters"`
	Submissions            int        `json:"submissions"`
	SubmittedFiles         int        `json:"submittedFiles"`
	Communications         int        `json:"communications"`
	EmployerMessagesTotal  int        `json:"employerMessagesTotal"`
	EmployerMessagesByKind []CountRow `json:"employerMessagesByKind"`
	InterviewsTotal        int        `json:"interviewsTotal"`
	ApplicationLogs        int        `json:"applicationLogs"`
	SavedSearches          int        `json:"savedSearches"`
	WatchedListings        int        `json:"watchedListings"` // open postings on the boards of the saved searches
	ResearchPending        int        `json:"researchPending"`
	ResearchClaimed        int        `json:"researchClaimed"`
	ResearchChecked        int        `json:"researchChecked"`
	WeeklyAvg4W            float64    `json:"weeklyAvg4w"` // applications a week, this week and the three before
	WeeklyPeak             int        `json:"weeklyPeak"`  // the busiest of the last twelve weeks
	MCPCallsTotal          int        `json:"mcpCallsTotal"`
}

// BuildSearchReport counts everything. It runs a fixed number of queries,
// however many jobs there are.
func (s *Store) BuildSearchReport(ctx context.Context) (SearchReport, error) {
	rep := SearchReport{GeneratedAt: s.now().UTC().Format(time.RFC3339)}
	var err error
	if rep.Analytics, err = s.ComputeAnalytics(ctx); err != nil {
		return rep, err
	}
	// The funnel decides what counts as applied. The rows that say so name
	// employers and grow with the search, so they stay behind.
	applied := make(map[int64]bool, rep.Analytics.AppliedCount)
	for _, a := range rep.Analytics.VariantApps {
		if a.Applied {
			applied[a.JobID] = true
		}
	}
	rep.Analytics.VariantApps = nil

	if err := s.reportJobs(ctx, &rep, applied); err != nil {
		return rep, err
	}
	if err := s.reportWorkflow(ctx, &rep.Workflow); err != nil {
		return rep, err
	}
	return rep, s.reportActivity(ctx, &rep)
}

// reportJobs reads each job once, for the stages, the scores and the pay.
func (s *Store) reportJobs(ctx context.Context, rep *SearchReport, applied map[int64]bool) error {
	stages, dismissed := map[string]int{}, 0
	var scores, appliedScores []float64
	var pay, appliedPay []payRange
	err := eachRow(ctx, s.conn(), `SELECT j.id, COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research'), `+notPursued+`,
		j.score_total, COALESCE(j.salary_min,0), COALESCE(j.salary_max,0), COALESCE(j.currency,''), COALESCE(j.salary_period,'')
		FROM jobs j LEFT JOIN applications a ON a.job_id=j.id`, func(rows *sql.Rows) error {
		var id int64
		var status, currency, period string
		var out bool
		var score sql.NullInt64
		var low, high int
		if err := rows.Scan(&id, &status, &out, &score, &low, &high, &currency, &period); err != nil {
			return err
		}
		switch {
		case out:
			dismissed++
		case IsValidStatus(status):
			stages[status]++
		default: // a status from elsewhere is a lead, as on the Board
			stages["Research"]++
		}
		if score.Valid {
			v := float64(score.Int64)
			scores = append(scores, v)
			if applied[id] {
				appliedScores = append(appliedScores, v)
			}
			switch {
			case v >= 80:
				rep.Scores.Strong80Plus++
			case v >= 60:
				rep.Scores.Fair60To79++
			default:
				rep.Scores.WeakBelow60++
			}
		} else {
			rep.Scores.Unscored++
		}
		if p, ok := listedPay(low, high, currency, period); ok {
			pay = append(pay, p)
			if applied[id] {
				appliedPay = append(appliedPay, p)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, st := range AllStatuses {
		rep.Stages = append(rep.Stages, CountRow{Name: st, Count: stages[st]})
	}
	rep.Stages = append(rep.Stages, CountRow{Name: "Dismissed", Count: dismissed})

	sc := &rep.Scores
	sc.SavedCount, sc.SavedAvg, sc.SavedMedian = len(scores), round1(mean(scores)), round1(quantile(scores, 0.5))
	sc.AppliedCount, sc.AppliedAvg, sc.AppliedMedian = len(appliedScores), round1(mean(appliedScores)), round1(quantile(appliedScores, 0.5))

	low, mid, high := paySpread(pay)
	rep.Pay = ReportPay{SavedWithPay: len(pay), SavedMin: low, SavedMedian: dollars(quantile(mid, 0.5)), SavedP75: dollars(quantile(mid, 0.75)), SavedMax: high}
	_, mid, high = paySpread(appliedPay)
	rep.Pay.AppliedWithPay, rep.Pay.AppliedMedian, rep.Pay.AppliedMax = len(appliedPay), dollars(quantile(mid, 0.5)), high
	return nil
}

func (s *Store) reportWorkflow(ctx context.Context, w *ReportWorkflow) error {
	hub, err := s.HubStats(ctx)
	if err != nil {
		return err
	}
	w.OverdueFollowUps, w.DueThisWeek, w.UpcomingInterviews = hub.OverdueFollowUps, hub.DueThisWeek, hub.UpcomingInterview
	items, err := s.ListTodayActions(ctx, false)
	if err != nil {
		return err
	}
	w.OpenTodayActions = len(items)
	today := s.todayISO()
	for _, it := range items {
		switch {
		case it.Kind != TodayDeadline:
		case it.DueDate < today:
			w.DeadlinesPassed++
		default:
			w.DeadlinesSoon++
		}
	}
	ready, err := s.ReadinessQueue(ctx)
	if err != nil {
		return err
	}
	w.ReadyToApply, w.NeedsAnswers, w.Blocked, w.DuplicateFormGroups = ready.Counts.Ready, ready.Counts.NeedsAnswers, ready.Counts.Blocked, ready.Counts.DuplicateForms
	return s.conn().QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM screening_questions WHERE trim(answer)=''),
		(SELECT COUNT(*) FROM jobs j LEFT JOIN applications a ON a.job_id=j.id
			WHERE NOT EXISTS(SELECT 1 FROM application_logs l WHERE l.job_id=j.id) AND `+wasSubmitted+`)`).Scan(&w.UnansweredQuestions, &w.MissingLogs)
}

// wasSubmitted is true of a job that ListApplicationLogs expects a log for.
const wasSubmitted = `(COALESCE(NULLIF(trim(a.applied_date),''), trim(j.applied_date), '')<>''
	OR COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research') IN ('Applied','Screening','Interviewing','Offer','Accepted'))`

// reportMailKinds are the kinds of employer mail, in the order things happen.
var reportMailKinds = []string{"Receipt", "Recruiter reply", "Interview", "Rejection"}

func (s *Store) reportActivity(ctx context.Context, rep *SearchReport) error {
	a := &rep.Activity
	err := s.conn().QueryRowContext(ctx, `SELECT
		(SELECT COUNT(DISTINCT lower(trim(company))) FROM jobs),
		(SELECT COUNT(*) FROM job_requirements),
		(SELECT COUNT(*) FROM application_documents WHERE kind='Resume'),
		(SELECT COUNT(*) FROM application_documents WHERE kind='Cover letter'),
		(SELECT COUNT(*) FROM submission_history),
		(SELECT COUNT(*) FROM submitted_files),
		(SELECT COUNT(*) FROM communications),
		(SELECT COUNT(*) FROM interviews),
		(SELECT COUNT(*) FROM application_logs),
		(SELECT COUNT(*) FROM employer_searches),
		(SELECT COUNT(*) FROM board_listings l WHERE l.listed=1 AND EXISTS(SELECT 1 FROM employer_searches e WHERE e.provider=l.provider AND e.slug=l.slug)),
		(SELECT COUNT(*) FROM mcp_audit_log)`).Scan(
		&a.Companies, &a.Requirements, &a.TailoredResumes, &a.CoverLetters, &a.Submissions, &a.SubmittedFiles,
		&a.Communications, &a.InterviewsTotal, &a.ApplicationLogs, &a.SavedSearches, &a.WatchedListings, &a.MCPCallsTotal)
	if err != nil {
		return err
	}
	// The states of ListResearchTasks, which stops at 300 rows.
	if err := s.conn().QueryRowContext(ctx, `SELECT
		COALESCE(SUM(finished='' AND expires<=CURRENT_TIMESTAMP),0), COALESCE(SUM(finished='' AND expires>CURRENT_TIMESTAMP),0), COALESCE(SUM(finished<>''),0)
		FROM research_tasks`).Scan(&a.ResearchPending, &a.ResearchClaimed, &a.ResearchChecked); err != nil {
		return err
	}
	kinds := map[string]int{}
	if err := eachRow(ctx, s.conn(), `SELECT kind, COUNT(*) FROM employer_messages GROUP BY kind`, func(rows *sql.Rows) error {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return err
		}
		if !slices.Contains(reportMailKinds, kind) {
			kind = "Other"
		}
		kinds[kind] += n
		a.EmployerMessagesTotal += n
		return nil
	}); err != nil {
		return err
	}
	for _, k := range reportMailKinds {
		a.EmployerMessagesByKind = append(a.EmployerMessagesByKind, CountRow{Name: k, Count: kinds[k]})
	}
	if n := kinds["Other"]; n > 0 { // from an imported database
		a.EmployerMessagesByKind = append(a.EmployerMessagesByKind, CountRow{Name: "Other", Count: n})
	}
	weeks, sum := rep.Analytics.Weekly, 0
	for i, w := range weeks {
		a.WeeklyPeak = max(a.WeeklyPeak, w.Count)
		if i >= len(weeks)-4 {
			sum += w.Count
		}
	}
	a.WeeklyAvg4W = float64(sum) / 4
	return nil
}

// --- Numbers ---

// payRange is what one posting lists, in dollars a year.
type payRange struct{ low, high int }

// listedPay is the listed range as a year's pay, or false when a posting lists
// none or lists it in another currency. A range with one end is that amount.
func listedPay(low, high int, currency, period string) (payRange, bool) {
	if c := strings.TrimSpace(currency); c != "" && !strings.EqualFold(c, "USD") {
		return payRange{}, false
	}
	low, high = max(0, annualPay(low, period)), max(0, annualPay(high, period))
	if low == 0 {
		low = high
	}
	if high == 0 {
		high = low
	}
	return payRange{min(low, high), max(low, high)}, high > 0
}

// paySpread is the lowest and the highest listed amount, and the middle of each
// range.
func paySpread(list []payRange) (low int, mid []float64, high int) {
	for i, p := range list {
		if i == 0 || p.low < low {
			low = p.low
		}
		high = max(high, p.high)
		mid = append(mid, (float64(p.low)+float64(p.high))/2)
	}
	return low, mid, high
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

// quantile is the value below which the share q of v lies, between two values
// where none is exactly there. It is 0 for no values.
func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Sorted(slices.Values(v))
	at := q * float64(len(v)-1)
	i := int(at)
	if i+1 >= len(v) {
		return v[i]
	}
	return v[i] + (at-float64(i))*(v[i+1]-v[i])
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func dollars(v float64) int { return int(math.Round(v)) }

// --- Markdown ---

// reportRows is how many lines a list of the report has at most.
const reportRows = 10

// Markdown writes the report as text to paste elsewhere, with the sections of
// /jobs/report.
func (r SearchReport) Markdown() string {
	var b strings.Builder
	a, w, act := r.Analytics, r.Workflow, r.Activity
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	section := func(title string) { line("\n## %s\n", title) }
	part := func(title string) { line("\n### %s\n", title) }
	table := func(empty string, rows [][]string, head ...string) {
		if len(rows) == 0 {
			line("%s", empty)
			return
		}
		rule := make([]string, len(head))
		for i := range rule {
			rule[i] = "---:"
		}
		rule[0] = "---"
		for _, row := range append([][]string{head, rule}, rows...) {
			line("| %s |", strings.Join(row, " | "))
		}
	}
	counts := func(empty, column, unit string, list []CountRow) {
		var rows [][]string
		for _, c := range list {
			if c.Count > 0 && len(rows) < reportRows {
				rows = append(rows, []string{mdCell(c.Name), num(c.Count)})
			}
		}
		table(empty, rows, column, unit)
	}
	facts := func(rows ...[]string) { table("", rows, "Measure", "Value") }
	fact := func(name string, n int) []string { return []string{name, num(n)} }

	line("# Job search report\n")
	line("Generated %s. Counts only: no employer contacts, messages or credentials.", r.GeneratedAt)

	section("Executive summary")
	reply := "No application sent yet"
	if a.AppliedCount > 0 {
		reply = fmt.Sprintf("%s (%d of %d; 95%% CI %s to %s)", pct(a.ResponseRate), a.HeardBackCount, a.AppliedCount, pct(a.ResponseCILow), pct(a.ResponseCIHigh))
	}
	facts(
		[]string{"Total leads", fmt.Sprintf("%s (%s to triage, %s dismissed)", num(a.TotalLeads), num(a.OpenInTriage), num(a.Dismissed))},
		fact("Active pipeline", r.ActivePipeline()),
		[]string{"Applications sent", fmt.Sprintf("%s (%s tracked)", num(a.AppliedCount), num(a.TrackedApps))},
		[]string{"Reply rate", reply},
		fact("Reached screening", a.ScreeningCount), fact("Reached interviews", a.InterviewCount), fact("Offers", a.OfferCount),
		fact("Rejections", a.RejectedCount), fact("Withdrawn after applying", a.WithdrawnCount),
		[]string{"Median fit, saved jobs", scoreText(r.Scores.SavedCount, r.Scores.SavedMedian)},
		[]string{"Median pay, saved jobs", usd(r.Pay.SavedMedian)},
	)

	section("Pipeline stages and conversion")
	var rows [][]string
	for _, st := range r.Stages {
		rows = append(rows, []string{st.Name, num(st.Count), share(st.Count, a.TotalLeads)})
	}
	table("No jobs are saved yet.", rows, "Stage", "Jobs", "Share of leads")
	part("How far applications get")
	rows = nil
	for _, f := range a.Funnel {
		rows = append(rows, []string{f.Label, num(f.Count), pct(f.ShareOfTop), f.SharePrev})
	}
	table("No application is tracked yet.", rows, "Step", "Applications", "Of tracked", "Of the step before")

	section("Today and workflow health")
	facts(fact("Open actions today", w.OpenTodayActions), fact("Overdue follow-ups", w.OverdueFollowUps), fact("Follow-ups due within seven days", w.DueThisWeek),
		fact("Upcoming interviews", w.UpcomingInterviews), fact("Deadlines within seven days", w.DeadlinesSoon), fact("Deadlines passed", w.DeadlinesPassed),
		fact("Ready to apply", w.ReadyToApply), fact("Needs answers", w.NeedsAnswers), fact("Blocked", w.Blocked), fact("Forms shared by several jobs", w.DuplicateFormGroups),
		fact("Unanswered questions", w.UnansweredQuestions), fact("Applications without a log", w.MissingLogs))

	section("Compensation and fit")
	p, sc := r.Pay, r.Scores
	table("", [][]string{
		{"Jobs that list pay", num(p.SavedWithPay), num(p.AppliedWithPay)}, {"Lowest listed", usd(p.SavedMin), "–"}, {"Median", usd(p.SavedMedian), usd(p.AppliedMedian)},
		{"75th percentile", usd(p.SavedP75), "–"}, {"Highest listed", usd(p.SavedMax), usd(p.AppliedMax)},
	}, "Pay a year (USD)", "Saved", "Applied")
	line("\nHourly, weekly and monthly pay counts as a full year. The median and the 75th percentile take the middle of each listed range.\n")
	table("", [][]string{
		{"Jobs with a score", num(sc.SavedCount), num(sc.AppliedCount)}, {"Average", scoreText(sc.SavedCount, sc.SavedAvg), scoreText(sc.AppliedCount, sc.AppliedAvg)},
		{"Median", scoreText(sc.SavedCount, sc.SavedMedian), scoreText(sc.AppliedCount, sc.AppliedMedian)},
	}, "Fit score (0 to 100)", "Saved", "Applied")
	line("")
	table("", [][]string{{"Strong, 80 and above", num(sc.Strong80Plus)}, {"Fair, 60 to 79", num(sc.Fair60To79)}, {"Weak, below 60", num(sc.WeakBelow60)}, {"No score", num(sc.Unscored)}}, "Fit", "Saved jobs")

	section("Activity, velocity and sourcing")
	facts([]string{"Applications a week, last four weeks", strconv.FormatFloat(act.WeeklyAvg4W, 'f', -1, 64)}, fact("Busiest week of the last twelve", act.WeeklyPeak),
		fact("Employers with a saved job", act.Companies), fact("Skills noted from postings", act.Requirements), fact("Tailored résumés", act.TailoredResumes), fact("Cover letters", act.CoverLetters),
		fact("Submissions kept", act.Submissions), fact("Submitted files", act.SubmittedFiles), fact("Communications logged", act.Communications), fact("Interviews logged", act.InterviewsTotal),
		fact("Application logs", act.ApplicationLogs), fact("Saved employer searches", act.SavedSearches), fact("Open postings on watched boards", act.WatchedListings),
		fact("Research targets waiting", act.ResearchPending), fact("Research targets claimed", act.ResearchClaimed), fact("Research targets checked", act.ResearchChecked),
		fact("Assistant calls over MCP", act.MCPCallsTotal))
	part("Applications each week")
	rows = nil
	for _, wk := range a.Weekly {
		rows = append(rows, []string{wk.WeekStart, num(wk.Count)})
	}
	table("No weeks to show.", rows, "Week of", "Sent")
	part("Employer messages by kind")
	counts("No employer email has been imported yet.", "Kind", "Messages", act.EmployerMessagesByKind)

	section("Outcomes and résumé performance")
	line("%s", "By résumé version, a reply is any answer, as the stage reached shows. The other tables count only replies recorded from employers' email. A rate from a handful of applications can change with the next one.")
	part("Résumé versions")
	rows = nil
	for _, v := range a.VariantArms {
		if len(rows) < reportRows {
			rows = append(rows, []string{mdCell(v.Name), num(v.N), num(v.Heard), pct(v.Rate), pct(v.CILow) + " to " + pct(v.CIHigh), num(v.Interview), num(v.Offer)})
		}
	}
	table("No application has been sent yet.", rows, "Version", "Sent", "Replies", "Reply rate", "95% CI", "Interviews", "Offers")
	for _, d := range []struct{ dimension, title string }{{"Lead source", "By lead source"}, {"Role type", "By role type"}, {"Fit score", "By fit score"}} {
		part(d.title)
		rows = nil
		for _, g := range a.OutcomeGroups {
			if g.Dimension == d.dimension && len(rows) < reportRows {
				rows = append(rows, []string{mdCell(g.Label), num(g.Sent), num(g.Replies), pct(g.ReplyRate), num(g.Interviews), pct(g.InterviewRate)})
			}
		}
		table("No application has been sent yet.", rows, d.dimension, "Sent", "Replies", "Reply rate", "Interviews", "Interview rate")
	}

	section("Market, skills and geography")
	part("Work type")
	counts("No jobs are saved yet.", "Work type", "Jobs", a.Arrangements)
	part("Top markets")
	counts("No jobs are saved yet.", "Market", "Jobs", a.Markets)
	skills := func(title, empty string, list []ReqCount) {
		part(title)
		rows = nil
		for _, q := range list[:min(len(list), reportRows)] {
			rows = append(rows, []string{mdCell(q.Name), num(q.Jobs), num(q.Required)})
		}
		table(empty, rows, "Skill", "Jobs", "Required")
	}
	skills("Skills asked for most", "No skills are recorded yet.", a.TopRequirements)
	skills("Profile gaps", "No gaps are recorded.", a.ProfileGaps)
	part("Where the jobs hire")
	line("%s can be done from anywhere in the United States.\n", countOf(a.OpenNationwide, "job", "jobs"))
	counts("No job says which states it hires in.", "State", "Jobs open to it", a.OpenByState)
	return b.String()
}

// ActivePipeline counts the applications in progress: being prepared, sent, or
// further along and not closed.
func (r SearchReport) ActivePipeline() int {
	n := 0
	for _, st := range r.Stages {
		switch st.Name {
		case "Preparing", "Applied", "Screening", "Interviewing", "Offer":
			n += st.Count
		}
	}
	return n
}

// mdCell makes a label safe inside a Markdown table. Labels are typed or come
// from postings, so one can hold markup, and even somebody's address.
func mdCell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if strings.Contains(s, "@") {
		return "(contact left out)"
	}
	return cmp.Or(strings.NewReplacer(`\`, `\\`, "|", `\|`, "<", "&lt;", "[", `\[`, "`", "\\`", "*", `\*`, "_", `\_`).Replace(s), "Unknown")
}

func num(n int) string { return thousands(n) }

func pct(v float64) string { return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + "%" }

func share(n, of int) string {
	if of == 0 {
		return "–"
	}
	return pct(100 * float64(n) / float64(of))
}

func usd(n int) string {
	if n <= 0 {
		return "–"
	}
	return "$" + thousands(n)
}

func scoreText(n int, v float64) string {
	if n == 0 {
		return "–"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return thousands(n) + " " + many
}
