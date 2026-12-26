package ui

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// What the pages of the Jobs section share: their routes, the tab strip, the
// marks for fit and urgency, the filters, and the form for a new lead. The board
// is in jobs_board.go, the drawer in jobs_drawer.go.

func jobsRoutes(mux *router.Mux) {
	mux.Handle("/jobs", router.Loaded(loadJobsBoard, JobsBoardPage))
	mux.Handle("/jobs/today", router.Loaded(loadJobsToday, JobsTodayPage))
	mux.Handle("/jobs/list", router.Loaded(loadJobsList, JobsListPage))
	mux.Handle("/jobs/triage", router.Loaded(loadJobsTriage, JobsTriagePage))
	mux.Handle("/jobs/workflow", router.Loaded(loadJobsWorkflow, JobsWorkflowPage))
	mux.Handle("/jobs/profile", router.Loaded(loadJobsProfile, JobsProfilePage))
	mux.Handle("/jobs/metrics", router.Loaded(loadJobsAnalytics, JobsMetricsPage))
	mux.Handle("/jobs/report", router.Loaded(loadJobsReport, JobsReportPage))
	mux.Handle("/jobs/data", router.Loaded(loadJobsData, JobsDataPage))
	mux.Handle("/jobs/{id}", router.Loaded(loadJobsDetail, JobsDetailPage))
}

// --- The tab strip ---

type jobsSubTab struct {
	Key   string
	Label string
	Href  string
	Icon  glyph.Name
}

var jobsSubTabs = []jobsSubTab{
	{Key: "board", Label: "Board", Href: "/jobs", Icon: "sliders"},
	{Key: "today", Label: "Today", Href: "/jobs/today", Icon: "calendar"},
	{Key: "triage", Label: "Triage", Href: "/jobs/triage", Icon: "check-circle"},
	{Key: "list", Label: "List & searches", Href: "/jobs/list", Icon: "menu"},
	{Key: "workflow", Label: "Workflow", Href: "/jobs/workflow", Icon: "check"},
	{Key: "profile", Label: "Profile & résumé", Href: "/jobs/profile", Icon: "file"},
	{Key: "metrics", Label: "Analytics", Href: "/jobs/metrics", Icon: "chart"},
	{Key: "report", Label: "Report", Href: "/jobs/report", Icon: "eye"},
	{Key: "data", Label: "Data & MCP", Href: "/jobs/data", Icon: "folder"},
}

// jobsNewLead is the header's button for a lead of one's own.
func jobsNewLead(open *rx.Signal[bool]) slot {
	return func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New lead"), Leading: cue("plus"), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{cta.Sheet()}}, OnClick: func() { open.Set(true) }})
	}
}

// jobsSubnavBar is the tab strip of the Jobs section, under the header on all
// of its pages. A job's own page is not a tab: active is "" there.
func jobsSubnavBar(ctx context.Context, active string, rightActions ...h.Node) h.Node {
	links := []h.Item{jobsSubnavLinks.Sheet()}
	here := &h.ElRef{}
	for _, tab := range jobsSubTabs {
		attrs := []h.Item{
			jobsSubnavLink.Sheet(),
			h.Data("jobs-subnav", "true"),
			cue(tab.Icon)(ctx),
			h.Span(h.T(tab.Label)),
		}
		if tab.Key == active {
			attrs = append(attrs, h.Aria("current", "page"), h.Ref(here))
		}
		links = append(links, router.Link(tab.Href, attrs...))
	}
	// On a phone the strip is wider than the screen: bring the current view in,
	// once it is laid out.
	if active != "" {
		rx.After(ctx, 150*time.Millisecond, func() { here.ScrollIntoView(h.ScrollOpts{Block: "nearest", Inline: "center"}) })
	}
	nav := []h.Item{jobsSubnav.Sheet(), h.Aria("label", "Jobs views"), h.Div(links...)}
	if len(rightActions) > 0 {
		right := []h.Item{jobsInlineRow.Sheet()}
		for _, n := range rightActions {
			right = append(right, n)
		}
		nav = append(nav, h.Div(right...))
	}
	return h.Nav(nav...)
}

// --- Dates and words ---

// jobsDay writes a date the way a person would: "Jan 9", with the year only when
// it is another one. A time of day is kept. Anything else is returned as it is.
func jobsDay(v string) string {
	v = strings.TrimSpace(v)
	for _, f := range []struct {
		layout string
		clock  bool
	}{{time.DateOnly, false}, {"2006-01-02T15:04", true}, {"2006-01-02T15:04:05", true}, {time.DateTime, true}, {time.RFC3339, true}} {
		d, err := time.Parse(f.layout, v)
		if err != nil {
			continue
		}
		out := d.Format("Jan 2")
		if d.Year() != time.Now().Year() {
			out = d.Format("Jan 2, 2006")
		}
		if f.clock && (d.Hour() != 0 || d.Minute() != 0) {
			out += d.Format(", 3:04 PM")
		}
		return out
	}
	return v
}

// jobsFullYear rejects the years a browser reports on the way to the one that is
// typed, such as 0002 and 0020 for 2026, so that no field saves them. It also
// takes the five and six digits that a date field lets through.
func jobsFullYear(v string) kit.Text {
	year, _, _ := strings.Cut(v, "-")
	if n, err := strconv.Atoi(year); v != "" && (err != nil || n < 2000 || n > 2199) {
		return kit.Lit("Enter the full year, such as " + strconv.Itoa(time.Now().Year()) + ".")
	}
	return kit.Text{}
}

// jobsWebURL is an address that is safe to link to, or "". Addresses here were
// typed, imported, or read from a job board. Only a web address is a link: not
// javascript: or data:, and not one with a name in front of the host, which
// makes a stranger's site look like a known one.
func jobsWebURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return raw
}

// jobsWebLink is text that leads to an outside page, or the text alone when the
// address is none.
func jobsWebLink(ctx context.Context, text, raw string, o kit.LinkOpts) h.Node {
	if o.Href = jobsWebURL(raw); o.Href == "" {
		return h.Span(h.T(text))
	}
	o.Label, o.External = kit.Lit(text), true
	return kit.Link(ctx, o)
}

// jobsMonth is "Jan 2025" for 2025-01, and what it was given for all else.
func jobsMonth(v string) string {
	if d, err := time.Parse("2006-01", strings.TrimSpace(v)); err == nil {
		return d.Format("Jan 2006")
	}
	return v
}

// jobsLines is text of several lines as a list, and one line as a paragraph.
func jobsLines(text string) h.Item {
	items := []h.Item{jobsBullets.Sheet(), jobsProse.Sheet()}
	last := ""
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-•*")); l != "" {
			items, last = append(items, h.Li(h.T(l))), l
		}
	}
	switch len(items) {
	case 2:
		return h.WhenItem(false, h.Span())
	case 3:
		return h.P(jobsProse.Sheet(), h.T(last))
	}
	return h.Ul(items...)
}

// jobsCompany is the company, and its industry where one is known.
func jobsCompany(j JobCardOut) string {
	if j.Industry == "" || strings.EqualFold(j.Industry, "unknown") {
		return j.Company
	}
	return strings.TrimPrefix(j.Company+", "+j.Industry, ", ")
}

// jobsCount is "1 job" or "12 jobs".
func jobsCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func jobsDays(n int) string { return jobsCount(n, "day", "days") }

func firstNonEmptyUI(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// jobsSrText is a word for a screen reader where a colour says it to the eye.
func jobsSrText(s string) h.Node { return h.Span(ds.SrOnly, h.T(s)) }

func jobsBoolAttr(on bool) string {
	if on {
		return "true"
	}
	return "false"
}

// jobsWork is where the work is done, in a word or two.
func jobsWork(j JobCardOut) string {
	return firstNonEmptyUI(strings.Join(j.WorkBadges, ", "), j.WorkArrangement, j.Location)
}

// --- Stages ---

// jobsStageOf is the column a status belongs to.
func jobsStageOf(status string) jobStageInfo {
	id := "closed"
	switch status {
	case "", "Research", "Interested":
		id = "leads"
	case "Preparing", "Applied", "Screening", "Interviewing":
		id = strings.ToLower(status)
	}
	for _, st := range jobStages {
		if st.ID == id {
			return st
		}
	}
	return jobStages[0]
}

func jobsStatusTone(status string) widgets.Tone {
	switch status {
	case "Interviewing", "Offer", "Accepted":
		return widgets.ToneSuccess
	case "Applied", "Screening":
		return widgets.ToneInfo
	case "Preparing", "Interested":
		return widgets.ToneWarning
	case "Rejected":
		return widgets.ToneDanger
	default:
		return widgets.ToneNeutral
	}
}

func jobsStatusBadge(ctx context.Context, status string) h.Node {
	return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(status), Tone: jobsStatusTone(status), Common: kit.Common{Size: kit.SizeSm}})
}

func jobsStatusOptions() []kit.Option {
	opts := make([]kit.Option, 0, len(allJobStatuses))
	for _, st := range allJobStatuses {
		opts = append(opts, kit.Option{Value: st, Label: kit.Lit(st)})
	}
	return opts
}

func jobsPriorityOptions(none string) []kit.Option {
	return []kit.Option{
		{Value: "", Label: kit.Lit(none)},
		{Value: "High", Label: kit.Lit("High priority")},
		{Value: "Medium", Label: kit.Lit("Medium priority")},
		{Value: "Low", Label: kit.Lit("Low priority")},
	}
}

// --- The marks for fit and urgency ---

// jobsScoreTone is the band of a score: good from 80, fair from 60.
func jobsScoreTone(score int, has bool) string {
	switch {
	case !has:
		return "none"
	case score >= 80:
		return "good"
	case score >= 60:
		return "fair"
	default:
		return "poor"
	}
}

var jobsScoreWord = map[string]string{"good": "strong match", "fair": "fair match", "poor": "weak match"}

// jobsFitMark is a job's score beside its five parts, drawn as five bars: role,
// qualifications, location, pay and whether it is still open. Two jobs with 74
// points can be very different jobs, and the bars show it. A part under 60% is
// red whatever the total.
func jobsFitMark(j JobCardOut) h.Node {
	tone := jobsScoreTone(j.Score, j.HasScore)
	if !j.HasScore {
		return h.Span(jobsNoScore.Sheet(), h.T("No score"))
	}
	bars := []h.Item{jobsFitBars.Sheet(), h.Attr("viewBox", "0 0 28 16"), h.Aria("hidden", "true"), h.Attr("focusable", "false")}
	weakest := ""
	low := 101
	for i, p := range j.ScoreParts {
		if i == 5 {
			break
		}
		x := strconv.Itoa(i * 6)
		height := min(16, max(1, (p.Pct*16+50)/100))
		bars = append(bars,
			h.SVGRect(h.Data("track", "true"), h.Attr("x", x), h.Attr("y", "0"), h.Attr("width", "4"), h.Attr("height", "16")),
			h.SVGRect(h.Attr("x", x), h.Attr("y", strconv.Itoa(16-height)), h.Attr("width", "4"), h.Attr("height", strconv.Itoa(height)), h.WhenItem(p.Pct < 60, h.Data("weak", "true"))),
		)
		if p.Pct < low {
			low, weakest = p.Pct, strings.ToLower(p.Label)
		}
	}
	text := fmt.Sprintf("Fit %d of 100, %s", j.Score, jobsScoreWord[tone])
	if weakest != "" && low < 80 {
		text += ", weakest on " + weakest
	}
	items := []h.Item{jobsFit.Sheet(), h.Data("jobs-fit", "true"), h.Data("jobs-tone", tone), h.TitleAttr(text)}
	if len(j.ScoreParts) > 0 {
		items = append(items, h.Svg(bars...))
	}
	return h.Span(append(items,
		h.Span(h.Aria("hidden", "true"), h.T(strconv.Itoa(j.Score))),
		h.Span(ds.SrOnly, h.T(text)),
	)...)
}

// jobsSignalNode is a dot with a word: the only marks on a card that ask for
// something to be done.
func jobsSignalNode(tone, text string) h.Node {
	return h.Span(jobsSignal.Sheet(), h.Data("jobs-signal", "true"), h.Data("jobs-tone", tone), h.T(text))
}

// jobsFollowUp says how the follow-up of a job stands, or "".
func jobsFollowUp(j JobCardOut) (tone, text string) {
	switch j.FollowUpState {
	case "overdue":
		return "poor", jobsDays(-j.FollowUpInDays) + " overdue"
	case "soon":
		switch j.FollowUpInDays {
		case 0:
			return "fair", "Follow up today"
		case 1:
			return "fair", "Follow up tomorrow"
		}
		return "fair", "Follow up in " + jobsDays(j.FollowUpInDays)
	case "upcoming":
		return "none", "Follow up " + jobsDay(j.FollowUpDate)
	}
	return "", ""
}

// jobsSignals are what is worth knowing about a job before opening it, the most
// pressing first.
func jobsSignals(j JobCardOut) []h.Node {
	var out []h.Node
	if j.NextInterviewAt != "" {
		out = append(out, jobsSignalNode("good", "Interview "+jobsDay(j.NextInterviewAt)))
	}
	if tone, text := jobsFollowUp(j); text != "" {
		out = append(out, jobsSignalNode(tone, text))
	}
	// Once an application is in, a posting that closed is no longer news.
	if j.PostingState == "closed" && (j.Stage == "leads" || j.Stage == "preparing") {
		out = append(out, jobsSignalNode("poor", "Posting closed"))
	}
	if j.Priority == "High" && j.Stage != "closed" {
		out = append(out, h.Span(h.T("High priority")))
	}
	if j.AppliedDate != "" && j.Stage != "leads" && j.Stage != "preparing" {
		switch j.DaysSinceApplied {
		case 0:
			out = append(out, h.Span(h.T("Applied today")))
		default:
			out = append(out, h.Span(h.T("Applied "+jobsDays(j.DaysSinceApplied)+" ago")))
		}
	}
	return out
}

// jobsMissing names the first skill the posting asks for and the profile lacks.
func jobsMissing(j JobCardOut) string {
	// A card has the first two and how many there are.
	switch n := max(j.MissingSkillsCount, len(j.MissingSkills)); {
	case len(j.MissingSkills) == 0:
		return ""
	case n <= 2 || len(j.MissingSkills) < 2:
		return "Missing " + strings.Join(j.MissingSkills, ", ")
	default:
		return fmt.Sprintf("Missing %s, %s and %d more", j.MissingSkills[0], j.MissingSkills[1], n-2)
	}
}

// jobsFactLink, jobsFactToggle and jobsFactText are the live counts beside a
// page's name: a way there, a filter, or only a number.
func jobsFactLink(href string, n rx.Getter[int], label string) h.Node {
	return router.Link(href, jobsFact.Sheet(), h.Data("jobs-fact", "true"), jobsFactValue(n), h.Span(h.T(label)))
}

func jobsFactToggle(n rx.Getter[int], label string, on rx.Getter[bool], toggle func()) h.Node {
	return h.Button(jobsFact.Sheet(), h.Type("button"), h.Data("jobs-fact", "true"),
		h.BindAttr("aria-pressed", func(t *rx.Track) string { return jobsBoolAttr(on(t)) }),
		h.OnClick(func(h.Event) { toggle() }), jobsFactValue(n), h.Span(h.T(label)))
}

func jobsFactText(n rx.Getter[int], label string) h.Node {
	return h.Span(jobsFact.Sheet(), jobsFactValue(n), h.Span(h.T(label)))
}

func jobsFactValue(n rx.Getter[int]) h.Node {
	return h.Span(jobsFactNum.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(n(t)) }))
}

// jobsKeyHint is one keyboard shortcut and what it does.
func jobsKeyHint(ctx context.Context, does string, keys ...string) h.Node {
	items := []h.Item{jobsInlineRow.Sheet(), jobsShortcutGap.Sheet()}
	for _, k := range keys {
		items = append(items, kit.Kbd(ctx, kit.KbdOpts{Keys: k}))
	}
	return h.Span(append(items, h.Span(h.T(does)))...)
}

// jobsCopy is a button that puts a text on the clipboard, without its file and
// without selecting it. what it is goes to screen readers: a page can have more
// than one.
func jobsCopy(ctx context.Context, toaster *widgets.Toaster, what string, text *rx.Signal[string]) h.Node {
	return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Copy text"), Leading: cue("copy"), Variant: kit.Secondary, OnClick: func() {
		ds.Copy(text.Peek(), func(ok bool) {
			note := widgets.Toast{ID: "jobs-copy", Title: kit.Lit("Copied to clipboard"), Tone: widgets.ToneSuccess}
			if !ok {
				note.Title, note.Tone = kit.Lit("The browser did not allow copying"), widgets.ToneDanger
			}
			toaster.Show(note)
		})
	}, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Copy text of the " + what), Disabled: func(t *rx.Track) bool { return strings.TrimSpace(text.Get(t)) == "" }}})
}

// jobsFailed is the toast of a call that did not work.
func jobsFailed(toaster *widgets.Toaster, what string, err error) {
	toaster.Show(widgets.Toast{Title: kit.Lit(what), Text: kit.Lit(messageOf(err)), Tone: widgets.ToneDanger})
}

// jobsPause waits for a break in the typing. It ends with the page: a plain timer
// would still fire after the reader left and write its filters to the address of
// the page they went to.
type jobsPause struct{ stop func() }

func (p *jobsPause) then(ctx context.Context, d time.Duration, fn func()) {
	p.cancel()
	p.stop = rx.After(ctx, d, fn)
}

func (p *jobsPause) cancel() {
	if p.stop != nil {
		p.stop()
	}
}

// jobsLeaveGuard asks before words that are not saved are left behind, inside the
// app and when the tab closes. A tab or a filter only changes the query of the
// same page, which keeps them, so GuardDirty alone would ask too often: it is
// not told where the reader is going.
func jobsLeaveGuard(ctx context.Context, rc *router.Context, unsaved rx.Getter[bool]) {
	if rc == nil {
		return
	}
	router.OnBeforeLeave(ctx, func(to router.Location) bool {
		return to.Path == rc.Location(rx.Untracked()).Path || !unsaved(rx.Untracked()) ||
			jobsConfirm("Some of what you wrote on this page is not saved. Leave it and lose that?")
	})
	router.GuardDirty(ctx, unsaved, router.DirtyLeaveOptions{IncludeBeforeUnload: true, Confirm: func(string) bool { return true }})
}

// jobsAny is true while one of the texts of a page is not saved.
func jobsAny(list []rx.Getter[bool]) bool {
	return slices.ContainsFunc(list, func(unsaved rx.Getter[bool]) bool { return unsaved(rx.Untracked()) })
}

// jobsOwnKeys are the widgets with keys of their own. In a menu a letter picks an
// entry, and in a row of tabs or choices the arrows move along it.
const (
	jobsOwnLetters = "[role=menu],[role=listbox]"
	jobsOwnArrows  = jobsOwnLetters + ",[role=radiogroup],[role=tablist],[role=group] input,[role=slider]"
)

// --- The filters of the Board and the List ---

// jobsFilters is what the two pages are filtered by. Both read it from the
// address and write it back, so a filtered view can be kept, shared between the
// two, and returned to.
type jobsFilters struct {
	q, stage, work, minScore, prio, follow, sort, dir *rx.Signal[string]

	dismissed *rx.Signal[bool] // only the List can show what was dismissed

	rc      *router.Context
	own     func() map[string]string // the page's own parameters
	changed func()                   // asks the server again
	wait    jobsPause
}

func jobsFilterFromRC(rc *router.Context, pageSize int) JobsFilterIn {
	if rc == nil {
		return JobsFilterIn{Sort: "score", PageSize: pageSize}
	}
	q := func(k string) string { return strings.TrimSpace(rc.PeekQuery(k)) }
	minS, _ := strconv.Atoi(q("minScore"))
	return JobsFilterIn{
		Q:               q("q"),
		Stage:           q("stage"),
		WorkArrangement: q("work"),
		Priority:        q("priority"),
		FollowUp:        q("followUp"),
		MinScore:        minS,
		Sort:            firstNonEmptyUI(q("sort"), "score"),
		Direction:       q("dir"),
		ShowDismissed:   q("dismissed") != "",
		PageSize:        pageSize,
	}
}

func newJobsFilters(rc *router.Context) *jobsFilters {
	in := jobsFilterFromRC(rc, 0)
	score := ""
	if in.MinScore > 0 {
		score = strconv.Itoa(in.MinScore)
	}
	return &jobsFilters{
		q: rx.New(in.Q), stage: rx.New(in.Stage), work: rx.New(in.WorkArrangement), minScore: rx.New(score),
		prio: rx.New(in.Priority), follow: rx.New(in.FollowUp), sort: rx.New(in.Sort), dir: rx.New(in.Direction),
		dismissed: rx.New(in.ShowDismissed),
		rc:        rc, own: func() map[string]string { return nil }, changed: func() {},
	}
}

func (f *jobsFilters) in() JobsFilterIn {
	ms, _ := strconv.Atoi(f.minScore.Peek())
	return JobsFilterIn{
		Q: strings.TrimSpace(f.q.Peek()), Stage: f.stage.Peek(), WorkArrangement: f.work.Peek(), MinScore: ms,
		Priority: f.prio.Peek(), FollowUp: f.follow.Peek(), Sort: f.sort.Peek(), Direction: f.dir.Peek(),
		ShowDismissed: f.dismissed.Peek(),
	}
}

// active is how many filters are on, the search included.
func (f *jobsFilters) active(t *rx.Track) int {
	n := 0
	for _, s := range []*rx.Signal[string]{f.q, f.stage, f.work, f.minScore, f.prio, f.follow} {
		if strings.TrimSpace(s.Get(t)) != "" {
			n++
		}
	}
	return n
}

// sync writes the filters to the address, without a new entry in the history.
func (f *jobsFilters) sync() {
	if f.rc == nil {
		return
	}
	sort := f.sort.Peek()
	if sort == "score" {
		sort = ""
	}
	params := map[string]string{
		"q": strings.TrimSpace(f.q.Peek()), "stage": f.stage.Peek(), "work": f.work.Peek(), "minScore": f.minScore.Peek(),
		"priority": f.prio.Peek(), "followUp": f.follow.Peek(), "sort": sort, "dir": f.dir.Peek(),
	}
	params["dismissed"] = ""
	if f.dismissed.Peek() {
		params["dismissed"] = "1"
	}
	for k, v := range f.own() {
		params[k] = v
	}
	f.rc.SetQueries(params, router.WithReplace())
}

func (f *jobsFilters) apply() {
	f.wait.cancel()
	f.sync()
	f.changed()
}

func (f *jobsFilters) clear() {
	for _, s := range []*rx.Signal[string]{f.q, f.stage, f.work, f.minScore, f.prio, f.follow} {
		s.Set("")
	}
	f.apply()
}

// toggle switches one filter between a value and off.
func (f *jobsFilters) toggle(s *rx.Signal[string], v string) {
	if s.Peek() == v {
		v = ""
	}
	s.Set(v)
	f.apply()
}

// jobsSearchID is the search field of the Board and the List, for the "/" key.
const jobsSearchID = "jobs-search"

func (f *jobsFilters) choice(ctx context.Context, name string, value *rx.Signal[string], opts []kit.Option) h.Node {
	return h.Div(jobsFilterSel.Sheet(), kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit(name), HideLabel: true, Value: value, Options: opts,
		OnChange: func(string) { f.apply() },
	}))
}

// bar is the row of filters. extra are the page's own controls, at its end.
func (f *jobsFilters) bar(ctx context.Context, withStage bool, extra ...h.Node) h.Node {
	stages := []kit.Option{{Value: "", Label: kit.Lit("Any stage")}}
	for _, st := range jobStages {
		stages = append(stages, kit.Option{Value: st.ID, Label: kit.Lit(st.Label)})
	}
	more := rx.New(false)
	items := []h.Item{jobsFilterBar.Sheet(), h.Role("search"), h.Aria("label", "Filter jobs"),
		h.BindAttr("data-jobs-filters", func(t *rx.Track) string {
			if more.Get(t) {
				return "open"
			}
			return "closed"
		}),
		h.Div(jobsFilterQ.Sheet(), h.Data("jobs-keep", "true"), kit.TextField(ctx, kit.TextFieldOpts{
			Common: kit.Common{ID: jobsSearchID, Size: kit.SizeSm}, Label: kit.Lit("Search jobs"), HideLabel: true, Kind: kit.KindSearch, Clearable: true,
			Placeholder: kit.Lit("Search company, title, skill or note"), Value: f.q,
			// Typing waits a moment; Enter, leaving and clearing do not.
			OnInput: func(string) { f.wait.then(ctx, 300*time.Millisecond, f.apply) },
		})),
		// Only phones show this button; see data-jobs-filters in jobsGlobals.
		h.Div(jobsFilterMore.Sheet(), h.Data("jobs-keep", "true"), kit.Button(ctx, kit.ButtonOpts{
			Variant: kit.Secondary, Leading: cue("sliders"), OnClick: func() { more.Update(func(v bool) bool { return !v }) },
			Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.BindAttr("aria-expanded", func(t *rx.Track) string { return jobsBoolAttr(more.Get(t)) })}},
			Label: kit.Fn(func(t *rx.Track) string {
				if n := f.active(t); n > 0 {
					return fmt.Sprintf("Filters, %d on", n)
				}
				return "Filters"
			}),
		})),
		h.WhenItem(withStage, f.choice(ctx, "Stage", f.stage, stages)),
		f.choice(ctx, "Work type", f.work, []kit.Option{
			{Value: "", Label: kit.Lit("Any work type")},
			{Value: "remote", Label: kit.Lit("Remote")},
			{Value: "hybrid", Label: kit.Lit("Hybrid")},
			{Value: "office", Label: kit.Lit("Onsite")},
		}),
		f.choice(ctx, "Lowest score", f.minScore, []kit.Option{
			{Value: "", Label: kit.Lit("Any score")},
			{Value: "80", Label: kit.Lit("80 and up")},
			{Value: "70", Label: kit.Lit("70 and up")},
			{Value: "60", Label: kit.Lit("60 and up")},
		}),
		f.choice(ctx, "Priority", f.prio, jobsPriorityOptions("Any priority")),
		f.choice(ctx, "Follow-up", f.follow, []kit.Option{
			{Value: "", Label: kit.Lit("Any follow-up")},
			{Value: "overdue", Label: kit.Lit("Overdue")},
			{Value: "week", Label: kit.Lit("Due this week")},
		}),
	}
	for _, n := range extra {
		items = append(items, n)
	}
	return h.Div(append(items, h.If(func(t *rx.Track) bool { return f.active(t) > 0 }, func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Clear filters"), Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: f.clear})
	}))...)
}

// --- A new lead ---

// jobsMode is the colour mode for what opens over a page. Dialogs and drawers
// are drawn next to the page, not in it, so they don't inherit its data-theme.
// The address carries every choice of mode (newMode), and dark is the default.
func jobsMode(ctx context.Context) rx.Getter[string] {
	rc := router.From(ctx)
	return func(t *rx.Track) string {
		if rc != nil && rc.Query(t, modeParam) == "light" {
			return "light"
		}
		return "dark"
	}
}

func jobsNewLeadDialog(ctx context.Context, open *rx.Signal[bool], onCreated func(id int64)) h.Node {
	company, title, postURL, location := rx.New(""), rx.New(""), rx.New(""), rx.New("")
	arrangement, priority, status := rx.New("Remote"), rx.New(""), rx.New("Research")
	deadline, skills, notes := rx.New(""), rx.New(""), rx.New("")
	busy, errMsg := rx.New(false), rx.New("")
	first := new(h.ElRef)

	submit := func() {
		if busy.Peek() {
			return
		}
		link := strings.TrimSpace(postURL.Peek())
		switch {
		case strings.TrimSpace(company.Peek()) == "" || strings.TrimSpace(title.Peek()) == "":
			errMsg.Set("Add the company and the job title.")
			return
		case link == "":
			errMsg.Set("Add the address of the posting. It keeps the same job from being saved twice.")
			return
		case !strings.Contains(link, "://"):
			link = "https://" + link
		}
		busy.Set(true)
		errMsg.Set("")
		app.Go(ctx, func(ctx context.Context) {
			id, err := JobsCreate.Call(ctx, JobCreateIn{
				Company: company.Peek(), Title: title.Peek(), URL: link, Location: location.Peek(),
				WorkArrangement: arrangement.Peek(), Priority: priority.Peek(), Status: status.Peek(),
				Deadline: deadline.Peek(), SkillsRequired: skills.Peek(), Notes: notes.Peek(),
			})
			busy.Set(false)
			if err != nil {
				errMsg.Set(messageOf(err))
				return
			}
			for _, s := range []*rx.Signal[string]{company, title, postURL, location, deadline, skills, notes} {
				s.Set("")
			}
			open.Set(false)
			if onCreated != nil {
				onCreated(id)
			}
		})
	}

	return widgets.Dialog(ctx, widgets.DialogOpts{SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{Mode: jobsMode(ctx)}, InitialFocus: first,
		Open: open, Title: kit.Lit("New lead"), Text: kit.Lit("Company, title and the posting are enough. The rest can wait."),
		Width: widgets.WidthLg, Dismissible: true, CloseOnOutside: true,
		OnOpenChange: func(on bool) {
			if !on {
				errMsg.Set("")
			}
		},
		Body: func(ctx context.Context) h.Node {
			return h.Form(jobsDrawerBody.Sheet(), h.FormSubmit(busy.Get, submit),
				h.Div(jobsFieldGrid.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Attrs: []h.Item{h.Ref(first)}}, Label: kit.Lit("Company"), Required: true, Value: company}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Job title"), Required: true, Value: title}),
				),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Posting address"), Required: true, Kind: kit.KindURL, InputMode: "url", Placeholder: kit.Lit("https://"), Value: postURL}),
				h.Div(jobsFieldGrid.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Location"), Value: location}),
					kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Work type"), Value: arrangement, Options: []kit.Option{
						{Value: "Remote", Label: kit.Lit("Remote")}, {Value: "Hybrid", Label: kit.Lit("Hybrid")}, {Value: "Onsite", Label: kit.Lit("Onsite")},
					}}),
					kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Priority"), Value: priority, Options: jobsPriorityOptions("Not set")}),
					kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Stage"), Value: status, Options: []kit.Option{
						{Value: "Research", Label: kit.Lit("Leads")}, {Value: "Preparing", Label: kit.Lit("Preparing")}, {Value: "Applied", Label: kit.Lit("Applied")},
					}}),
					kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit("Application deadline"), Kind: kit.DateDay, Value: deadline, Clearable: true, Validate: jobsFullYear}),
				),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Skills it asks for"), Placeholder: kit.Lit("Go, PostgreSQL, Kubernetes"), Value: skills}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Notes"), Multiline: true, Rows: 3, Value: notes}),
				problem(errMsg),
				// Enter in a field saves, as in any form.
				h.Button(ds.SrOnly, h.Type("submit"), h.TabIndex(-1), h.Aria("hidden", "true")),
			)
		},
		Actions: []widgets.Action{
			{ID: "cancel", Label: kit.Lit("Cancel"), Variant: kit.Secondary, OnClick: func() { open.Set(false) }},
			{ID: "save", Label: kit.Lit("Save lead"), Leading: cue("plus"), Busy: busy.Get, Keep: true, OnClick: submit},
		},
	}})
}
