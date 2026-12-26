package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// Triage shows one lead at a time and asks one question: is it worth an
// application? The answer is always in reach, by key or at the bottom of the
// screen, and the last one can always be taken back.

const jobsTriageFirst = "new"

// jobsTriageStages are the parts of the queue, by the name the server counts them.
var jobsTriageStages = []struct{ id, label string }{{jobsTriageFirst, "New"}, {"interested", "Maybe"}, {"preparing", "Preparing"}}

func loadJobsTriage(ctx context.Context, rc *router.Context) (JobsTriageOut, error) {
	return JobsTriage.Call(ctx, newJobsTriageFilters(rc).in(jobsTriageStage(rc)))
}

func jobsTriageStage(rc *router.Context) string {
	if rc != nil {
		if v := rc.PeekQuery("show"); v == "interested" || v == "preparing" {
			return v
		}
	}
	return jobsTriageFirst
}

// jobsTriageSorts are the orders the queue can be in. The first is the default.
var jobsTriageSorts = []kit.Option{
	{Value: "", Label: kit.Lit("Best fit")},
	{Value: "deadline", Label: kit.Lit("Deadline soonest")},
	{Value: "posted", Label: kit.Lit("Recently posted")},
	{Value: "found", Label: kit.Lit("Recently found")},
	{Value: "company", Label: kit.Lit("Company A–Z")},
	{Value: "title", Label: kit.Lit("Title A–Z")},
}

var jobsArrangementLabel = map[string]string{"remote": "Remote", "hybrid": "Hybrid", "office": "On-site", "none": "Not stated"}

// jobsTriageFilters is what the queue is narrowed down to, and its order. The
// address holds all of it, so a view can be kept and returned to.
type jobsTriageFilters struct {
	text, work, industry, prio, minScore, sort *rx.Signal[string]
}

func newJobsTriageFilters(rc *router.Context) *jobsTriageFilters {
	get := func(k string) string {
		if rc == nil {
			return ""
		}
		return strings.TrimSpace(rc.PeekQuery(k))
	}
	sort := get("sort")
	if !slices.ContainsFunc(jobsTriageSorts, func(o kit.Option) bool { return o.Value == sort }) {
		sort = "" // also "score", which is the default by another name
	}
	score := ""
	if n, _ := strconv.Atoi(get("min_score")); n > 0 {
		score = strconv.Itoa(min(n, 100))
	}
	return &jobsTriageFilters{
		text: rx.New(get("q")), work: rx.New(strings.ToLower(get("arrangement"))), industry: rx.New(get("industry")),
		prio: rx.New(get("priority")), minScore: rx.New(score), sort: rx.New(sort),
	}
}

func (f *jobsTriageFilters) in(stage string) JobsTriageIn {
	score, _ := strconv.Atoi(f.minScore.Peek())
	return JobsTriageIn{
		Stage: stage, Q: strings.TrimSpace(f.text.Peek()), Arrangement: f.work.Peek(), Industry: f.industry.Peek(),
		Priority: f.prio.Peek(), MinScore: score, Sort: f.sort.Peek(),
	}
}

// active is how many filters are on, the search included. The order hides
// nothing, so it doesn't count.
func (f *jobsTriageFilters) active(t *rx.Track) int {
	n := 0
	for _, s := range []*rx.Signal[string]{f.text, f.work, f.industry, f.prio, f.minScore} {
		if strings.TrimSpace(s.Get(t)) != "" {
			n++
		}
	}
	return n
}

type jobsTriage struct {
	ctx     context.Context
	rc      *router.Context
	data    *rx.Signal[JobsTriageOut]
	stage   *rx.Signal[string]
	at      *rx.Signal[int]
	toaster *widgets.Toaster
	asked   int
	start   bool // the next answer is read from its first lead
	limit   int  // how many leads to ask for, 0 for the usual number

	// Decisions take effect on the page at once and go to the server one by one.
	steps   []jobsTriageStep
	past    []*jobsDecision // those that can be taken back, the last one last
	sending bool
	pending *rx.Signal[int]
	filters *jobsTriageFilters
	wait    jobsPause // the search waits for a pause in the typing
}

func (q *jobsTriage) current(t *rx.Track) (JobCardOut, bool) {
	list, i := q.data.Get(t).Jobs, q.at.Get(t)
	if i < 0 || i >= len(list) {
		return JobCardOut{}, false
	}
	return list[i], true
}

// now is current for handlers, which don't track.
func (q *jobsTriage) now() (JobCardOut, bool) {
	list, i := q.data.Peek().Jobs, q.at.Peek()
	if i < 0 || i >= len(list) {
		return JobCardOut{}, false
	}
	return list[i], true
}

// reload reads the queue. The lead on the page stays the one on the page, wherever
// the answer has it now; start goes to the first instead.
func (q *jobsTriage) reload(start bool) {
	q.asked++
	q.start = q.start || start
	if q.sending { // an answer now would still have the leads that were just decided
		return
	}
	mine := q.asked
	in := q.filters.in(q.stage.Peek())
	in.Limit = q.limit
	app.Go(q.ctx, func(ctx context.Context) {
		res, err := JobsTriage.Call(ctx, in)
		if mine != q.asked {
			return
		}
		if err != nil {
			jobsFailed(q.toaster, "The queue could not be read", err)
			return
		}
		at := min(q.at.Peek(), max(0, len(res.Jobs)-1))
		if q.start {
			at = 0
		} else if now, ok := q.now(); ok {
			if i := slices.IndexFunc(res.Jobs, func(j JobCardOut) bool { return j.ID == now.ID }); i >= 0 {
				at = i
			}
		}
		q.start = false
		rx.Batch(ctx, func() {
			q.data.Set(res)
			q.at.Set(at)
		})
	})
}

// refilter writes the choices to the address and reads the queue from its start.
func (q *jobsTriage) refilter() {
	q.wait.cancel()
	q.limit = 0
	if q.rc != nil {
		show, f := q.stage.Peek(), q.filters
		if show == jobsTriageFirst {
			show = ""
		}
		q.rc.SetQueries(map[string]string{
			"show": show, "q": strings.TrimSpace(f.text.Peek()), "arrangement": f.work.Peek(), "industry": f.industry.Peek(),
			"priority": f.prio.Peek(), "min_score": f.minScore.Peek(), "sort": f.sort.Peek(),
		}, router.WithReplace())
	}
	q.reload(true)
}

func (q *jobsTriage) resetFilters() {
	f := q.filters
	for _, s := range []*rx.Signal[string]{f.text, f.work, f.industry, f.prio, f.minScore} {
		s.Set("")
	}
	q.refilter()
}

// filterBar is the search, the filters and the order in one row. On a phone all
// but the search wait behind a button; see data-jobs-filters in jobsGlobals.
func (q *jobsTriage) filterBar(ctx context.Context) h.Node {
	f, more := q.filters, rx.New(false)
	// choice is one select. What it can be set to comes from the leads there are,
	// and one of them can go while it is chosen: it then stays in the list, so the
	// select still says what the queue is filtered by.
	choice := func(name, all string, value *rx.Signal[string], label func(string) string, vals func(*rx.Track) []string) h.Node {
		return h.Div(jobsFilterSel.Sheet(), kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit(name), HideLabel: true, Value: value, OnChange: func(string) { q.refilter() },
			OptionsFn: func(t *rx.Track) []kit.Option {
				out := []kit.Option{{Value: "", Label: kit.Lit(all)}}
				list, chosen := vals(t), value.Get(t)
				if chosen != "" && !slices.Contains(list, chosen) {
					list = append(slices.Clone(list), chosen)
				}
				for _, v := range list {
					if v != "" {
						out = append(out, kit.Option{Value: v, Label: kit.Lit(label(v))})
					}
				}
				return out
			},
		}))
	}
	return h.Div(jobsFilterBar.Sheet(), h.Role("search"), h.Aria("label", "Filter and sort leads"),
		h.BindAttr("data-jobs-filters", func(t *rx.Track) string {
			if more.Get(t) {
				return "open"
			}
			return "closed"
		}),
		h.Div(jobsFilterQ.Sheet(), h.Data("jobs-keep", "true"), kit.TextField(ctx, kit.TextFieldOpts{
			Common: kit.Common{ID: jobsSearchID, Size: kit.SizeSm}, Label: kit.Lit("Search leads"), HideLabel: true, Kind: kit.KindSearch, Clearable: true,
			Placeholder: kit.Lit("Search company, title, skill or note"), Value: f.text,
			OnInput: func(string) { q.wait.then(ctx, 300*time.Millisecond, q.refilter) },
		})),
		h.Div(jobsFilterMore.Sheet(), h.Data("jobs-keep", "true"), kit.Button(ctx, kit.ButtonOpts{
			Variant: kit.Secondary, Leading: cue("sliders"), Expanded: more.Get, OnClick: func() { more.Update(func(v bool) bool { return !v }) }, Common: kit.Common{Size: kit.SizeSm},
			Label: kit.Fn(func(t *rx.Track) string {
				if n := f.active(t); n > 0 {
					return fmt.Sprintf("Filters, %d on", n)
				}
				return "Filter and sort"
			}),
		})),
		h.Div(jobsFilterSel.Sheet(), kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Order"), HideLabel: true, Value: f.sort, Options: jobsTriageSorts, OnChange: func(string) { q.refilter() },
		})),
		choice("Work type", "Any work type", f.work, func(v string) string { return firstNonEmptyUI(jobsArrangementLabel[v], v) }, func(t *rx.Track) []string { return q.data.Get(t).Arrangements }),
		choice("Priority", "Any priority", f.prio, func(v string) string { return v + " priority" }, func(t *rx.Track) []string { return q.data.Get(t).Priorities }),
		choice("Industry", "Any industry", f.industry, func(v string) string { return v }, func(t *rx.Track) []string { return q.data.Get(t).Industries }),
		choice("Lowest score", "Any score", f.minScore, func(v string) string { return v + " and up" }, func(*rx.Track) []string { return []string{"80", "70", "60"} }),
		h.If(func(t *rx.Track) bool { return f.active(t) > 0 }, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Reset filters"), Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: q.resetFilters})
		}),
	)
}

// jobsTriageMore is how many leads the server sends at a time.
const jobsTriageMore = 100

func (q *jobsTriage) step(by int) {
	d, at := q.data.Peek(), q.at.Peek()+by
	q.at.Set(max(0, min(len(d.Jobs)-1, at)))
	if by > 0 && at >= len(d.Jobs)-10 && len(d.Jobs) < d.Total && max(q.limit, jobsTriageMore) <= len(d.Jobs) {
		q.limit = len(d.Jobs) + jobsTriageMore
		q.reload(false)
	}
}

// jobsDecision is one answer about one lead. It holds the lead it was given for,
// so that nothing that happens to the page meanwhile can point it at another.
type jobsDecision struct {
	job            JobCardOut
	done, from, to string
	at             int // where the lead was in the queue
	do, back       func(context.Context, JobCardOut) error
	failed         bool
}

// jobsTriageStep sends a decision, or takes one back.
type jobsTriageStep struct {
	d    *jobsDecision
	back bool
}

// decide answers for the lead on the page and goes on to the next. It does not
// wait for the server, so quick presses are neither lost nor held against the
// same lead twice.
func (q *jobsTriage) decide(done, to string, do, back func(context.Context, JobCardOut) error) {
	j, ok := q.now()
	if !ok {
		return
	}
	d := &jobsDecision{job: j, done: done, from: jobsTriageStageOf(j.Status), to: to, at: q.at.Peek(), do: do, back: back}
	rx.Batch(q.ctx, func() {
		q.data.Set(jobsTriageWithout(q.data.Peek(), j.ID, d.from, to))
		q.at.Set(max(0, min(d.at, len(q.data.Peek().Jobs)-1)))
	})
	q.past = append(q.past, d)
	q.send(jobsTriageStep{d: d})
}

// show puts a lead back where it was, and the page on it.
func (q *jobsTriage) show(d *jobsDecision) {
	if now := q.stage.Peek(); now != d.from {
		return // another part of the queue is shown
	}
	rx.Batch(q.ctx, func() {
		data, at := jobsTriagePutBack(q.data.Peek(), d.job, d.from, d.to, d.at)
		q.data.Set(data)
		q.at.Set(at)
	})
}

// undo takes the last decision back, and the one before it the next time.
func (q *jobsTriage) undo() {
	if n := len(q.past); n > 0 {
		q.takeBack(q.past[n-1])
	}
}

func (q *jobsTriage) takeBack(d *jobsDecision) {
	i := slices.Index(q.past, d)
	if i < 0 {
		return
	}
	q.past = slices.Delete(q.past, i, i+1)
	q.toaster.Dismiss("jobs-triage")
	q.show(d)
	q.send(jobsTriageStep{d: d, back: true})
}

func (q *jobsTriage) send(s jobsTriageStep) {
	q.asked++ // a list that is on its way is older than this
	q.steps = append(q.steps, s)
	q.pending.Set(len(q.steps))
	if q.sending {
		return
	}
	q.sending = true
	app.Go(q.ctx, func(ctx context.Context) {
		for len(q.steps) > 0 {
			// Leaving the page must not lose what was already decided on it.
			q.carryOut(context.WithoutCancel(ctx), q.steps[0])
			q.steps = q.steps[1:]
			q.pending.Set(len(q.steps))
		}
		q.sending = false
		if ctx.Err() == nil {
			q.reload(false)
		}
	})
}

func (q *jobsTriage) carryOut(ctx context.Context, s jobsTriageStep) {
	d, about := s.d, kit.Lit(s.d.job.Company+", "+s.d.job.Title)
	if s.back {
		if d.failed {
			return // it never took place
		}
		if err := d.back(ctx, d.job); err != nil {
			jobsFailed(q.toaster, "The decision about "+d.job.Title+" was not undone", err)
		}
		return
	}
	err := d.do(ctx, d.job)
	i := slices.Index(q.past, d)
	if err != nil {
		d.failed = true
		if i >= 0 { // not taken back meanwhile
			q.past = slices.Delete(q.past, i, i+1)
			q.show(d)
		}
		q.toaster.Show(widgets.Toast{Title: kit.Lit("Not saved: " + d.job.Company + ", " + d.job.Title), Text: kit.Lit(messageOf(err)), Tone: widgets.ToneDanger})
		return
	}
	if i >= 0 {
		q.toaster.Show(widgets.Toast{
			ID: "jobs-triage", Title: kit.Lit(d.done), Text: about, Tone: widgets.ToneSuccess,
			ActionLabel: kit.Lit("Undo (U)"), OnAction: func() { q.takeBack(d) },
		})
	}
}

// jobsTriageStageOf is the part of the queue a lead is in.
func jobsTriageStageOf(status string) string {
	switch status {
	case "Interested":
		return "interested"
	case "Preparing":
		return "preparing"
	}
	return jobsTriageFirst
}

// jobsTriageWithout is the queue once a lead has left it for another stage, or
// for none.
func jobsTriageWithout(d JobsTriageOut, id int64, from, to string) JobsTriageOut {
	i := slices.IndexFunc(d.Jobs, func(j JobCardOut) bool { return j.ID == id })
	if i < 0 {
		return d
	}
	d.Jobs = slices.Delete(slices.Clone(d.Jobs), i, i+1)
	return jobsTriageCount(d, from, to, 1)
}

// jobsTriagePutBack is the queue with a lead at its old place again, and where
// that is now.
func jobsTriagePutBack(d JobsTriageOut, j JobCardOut, from, to string, at int) (JobsTriageOut, int) {
	if i := slices.IndexFunc(d.Jobs, func(have JobCardOut) bool { return have.ID == j.ID }); i >= 0 {
		return d, i
	}
	at = min(at, len(d.Jobs))
	d.Jobs = slices.Insert(slices.Clone(d.Jobs), at, j)
	return jobsTriageCount(d, from, to, -1), at
}

// jobsTriageCount moves n leads from one count to another.
func jobsTriageCount(d JobsTriageOut, from, to string, n int) JobsTriageOut {
	d.Total -= n
	if d.Counts = maps.Clone(d.Counts); d.Counts != nil {
		d.Counts[from] -= n
		if _, ok := d.Counts[to]; ok {
			d.Counts[to] += n
		}
	}
	return d
}

func jobsPutBack(ctx context.Context, j JobCardOut) error {
	_, err := JobsUpdate.Call(ctx, JobUpdateIn{JobID: j.ID, Status: &j.Status, AppliedDate: &j.AppliedDate, FollowUpDate: &j.FollowUpDate})
	return err
}

func (q *jobsTriage) moveTo(status string) {
	q.decide("Moved to "+status, strings.ToLower(status), func(ctx context.Context, j JobCardOut) error {
		_, err := JobsMoveStage.Call(ctx, JobMoveIn{JobID: j.ID, Target: status})
		return err
	}, jobsPutBack)
}

// accept is the yes: a lead gets prepared, and a prepared one has been sent.
func (q *jobsTriage) accept() {
	if j, ok := q.now(); ok && j.Status == "Preparing" {
		q.moveTo("Applied")
		return
	}
	q.moveTo("Preparing")
}

func (q *jobsTriage) maybe() {
	if j, ok := q.now(); ok && jobsStageOf(j.Status).ID == "leads" && j.Status != "Interested" {
		q.moveTo("Interested")
	}
}

func (q *jobsTriage) dismiss() {
	set := func(off bool) func(context.Context, JobCardOut) error {
		return func(ctx context.Context, j JobCardOut) error {
			_, err := JobsDismiss.Call(ctx, JobDismissIn{JobID: j.ID, Dismiss: off})
			return err
		}
	}
	q.decide("Dismissed", "", set(true), set(false))
}

func (q *jobsTriage) key(e h.Event) {
	if e.IsComposing() || e.CtrlKey() || e.MetaKey() || e.AltKey() {
		return
	}
	if jobsIsTypingTarget() {
		if e.Key() == "Escape" { // back to the keys below
			jobsBlur()
		}
		return
	}
	switch e.Key() {
	case "ArrowRight", "ArrowLeft": // unless they move between the choices above the lead
		if jobsFocusIn(jobsOwnArrows) {
			return
		}
		e.PreventDefault()
		by := 1
		if e.Key() == "ArrowLeft" {
			by = -1
		}
		q.step(by)
		return
	}
	if jobsFocusIn(jobsOwnLetters) {
		return
	}
	switch strings.ToLower(e.Key()) {
	case "/":
		e.PreventDefault()
		jobsFocusByID(jobsSearchID)
	case "j":
		q.step(1)
	case "k":
		q.step(-1)
	}
	if e.Repeat() { // a key that is held down is one answer, not one for each lead
		return
	}
	switch strings.ToLower(e.Key()) {
	case "a":
		q.accept()
	case "p": // P prepares and nothing else: it must not say that Earl applied
		if j, ok := q.now(); ok && j.Status != "Preparing" {
			q.accept()
		}
	case "i":
		q.maybe()
	case "x", "d":
		q.dismiss()
	case "u":
		q.undo()
	case "o":
		if j, ok := q.now(); ok && j.URL != "" {
			jobsOpenTab(j.URL)
		}
	}
}

func (q *jobsTriage) lead(ctx context.Context, j JobCardOut) h.Node {
	facts := []h.Item{jobsKeyFacts.Sheet(), jobsFitMark(j)}
	seen := map[string]bool{"": true} // where and how can be the same word
	for _, f := range []string{j.SalaryDisplay, jobsWork(j), j.Location, j.Seniority} {
		if !seen[f] {
			seen[f] = true
			facts = append(facts, h.Span(h.T(f)))
		}
	}
	if tone, text := jobsDeadlineMark(j); text != "" {
		facts = append(facts, jobsSignalNode(tone, text))
	}
	if j.PostingDate != "" {
		facts = append(facts, h.Span(h.T("Posted "+jobsDay(j.PostingDate))))
	}
	if j.Priority == "High" {
		facts = append(facts, h.Span(h.T("High priority")))
	}

	note := func(title, text string) h.Item {
		return h.WhenItem(strings.TrimSpace(text) != "", h.Section(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), h.P(jobsProse.Sheet(), h.T(text))))
	}
	var skills []JobReqOut
	for _, s := range j.MatchedSkills {
		skills = append(skills, JobReqOut{Name: s, OwnerHas: "yes"})
	}
	for _, s := range j.MissingSkills {
		skills = append(skills, JobReqOut{Name: s, OwnerHas: "no"})
	}
	left := []h.Item{jobsDrawerBody.Sheet()}
	if len(skills) > 0 {
		left = append(left, h.Section(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(fmt.Sprintf("Skills, %d of %d", len(j.MatchedSkills), len(skills)))), jobsSkillList("Skills it asks for", skills)))
	} else {
		left = append(left, note("Skills it asks for", j.SkillsRequired))
	}
	left = append(left, note("Why it fits", j.FitNotes), note("Gaps and open questions", j.GapsQuestions), note("What the work is", j.Responsibilities))

	right := []h.Item{jobsDrawerBody.Sheet()}
	if len(j.ScoreParts) > 0 {
		right = append(right, h.Section(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(fmt.Sprintf("Fit, %d of 100", j.Score))), jobsScoreRows(j),
			h.WhenItem(j.ScoreExplanation != "", h.P(jobsNote.Sheet(), h.T(j.ScoreExplanation)))))
	}
	right = append(right, note("Pay", j.CompensationNotes), note("Who can apply", j.LocationEligibility), note("Notes", j.Notes))

	posting := jobsWebURL(j.URL)
	items := []h.Item{jobsTriageCard.Sheet(), h.Aria("labelledby", "jobs-triage-lead")}
	if j.PostingState == "closed" {
		items = append(items, widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Title: kit.Lit("This posting is closed"), Text: kit.Lit(j.PostingStatus)}))
	}
	return h.Article(append(items,
		h.Header(jobsBetweenRow.Sheet(),
			h.Div(jobsPart.Sheet(),
				h.H2(jobsTriageTitle.Sheet(), h.ID("jobs-triage-lead"), h.T(j.Title)),
				h.P(jobsLead.Sheet(), h.T(jobsCompany(j))),
			),
			h.Div(jobsInlineRow.Sheet(),
				h.WhenItem(posting != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open posting"), Trailing: cue("external"), Href: posting, External: true, Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}})),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Full page"), Leading: cue("expand"), Href: "/jobs/" + strconv.FormatInt(j.ID, 10), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}}),
			),
		),
		h.Div(facts...),
		h.Div(jobsTriageCols.Sheet(), h.Div(left...), h.Div(right...)),
	)...)
}

// state says that decisions are on their way to the server.
func (q *jobsTriage) state() h.Node {
	return h.Span(jobsNote.Sheet(), h.Role("status"), h.Data("jobs-saving", "true"), h.Text(func(t *rx.Track) string {
		switch n := q.pending.Get(t); n {
		case 0:
			return ""
		case 1:
			return "Saving…"
		default:
			return fmt.Sprintf("Saving %d…", n)
		}
	}))
}

// waiting is true when nothing is on the page but more leads are to come.
func (q *jobsTriage) waiting(t *rx.Track) bool {
	d := q.data.Get(t)
	return len(d.Jobs) == 0 && d.Total > 0
}

func (q *jobsTriage) bar(ctx context.Context) h.Node {
	n := func(t *rx.Track) int { return len(q.data.Get(t).Jobs) }
	preparing := func(t *rx.Track) bool { return q.stage.Get(t) == "preparing" }
	arrow := func(label string, icon glyph.Name, by int, off rx.Getter[bool]) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Leading: cue(icon), IconOnly: true, Variant: kit.Ghost, Common: kit.Common{Disabled: off}, OnClick: func() { q.step(by) }})
	}
	return h.Div(jobsTriageAction.Sheet(), h.Data("jobs-decide", "true"), h.Role("group"), h.Aria("label", "Decide on this lead"),
		h.Div(jobsInlineRow.Sheet(),
			arrow("Previous lead", "arrow-left", -1, func(t *rx.Track) bool { return q.at.Get(t) <= 0 }),
			h.Span(jobsWhen.Sheet(), h.Text(func(t *rx.Track) string {
				return fmt.Sprintf("%d of %d", q.at.Get(t)+1, max(n(t), q.data.Get(t).Total))
			})),
			arrow("Next lead", "arrow-right", 1, func(t *rx.Track) bool { return q.at.Get(t) >= n(t)-1 }),
			q.state(),
		),
		h.Div(jobsDecide.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Dismiss"), Leading: cue("close"), Variant: kit.Secondary, Shortcut: "D", OnClick: q.dismiss}),
			h.If(func(t *rx.Track) bool { return q.stage.Get(t) == jobsTriageFirst }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Maybe"), Leading: cue("clock"), Variant: kit.Secondary, Shortcut: "I", OnClick: q.maybe})
			}),
			kit.Button(ctx, kit.ButtonOpts{Leading: cue("check"), Shortcut: "A", OnClick: q.accept, Label: kit.Fn(func(t *rx.Track) string {
				if preparing(t) {
					return "I applied"
				}
				return "Prepare"
			})}),
		),
	)
}

// empty says why there is no lead to show: the filters hide them, or this part of
// the queue is done. It leads to where there are some.
func (q *jobsTriage) empty(ctx context.Context) h.Node {
	if q.waiting(rx.Untracked()) {
		return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
	}
	filtered, counts := q.filters.active(rx.Untracked()) > 0, q.data.Peek().Counts
	o := widgets.EmptyOpts{Bordered: true, HeadingLevel: 2}
	if filtered {
		o.Leading, o.Title, o.Text = cue("search"), kit.Lit("No lead here matches the filters"), kit.Lit("Reset them to see the rest of the queue.")
		o.Actions = append(o.Actions, widgets.Action{ID: "reset", Label: kit.Lit("Reset filters"), Variant: kit.Secondary, OnClick: q.resetFilters})
	} else {
		o.Leading, o.Title, o.Text = cue("check-circle"), kit.Lit("Nothing left to decide here"), kit.Lit("New leads appear here as you save them, best fit first.")
	}
	for _, st := range jobsTriageStages {
		if n := counts[st.id]; n > 0 && st.id != q.stage.Peek() {
			o.Actions = append(o.Actions, widgets.Action{ID: st.id, Label: kit.Lit(fmt.Sprintf("Show %s (%d)", st.label, n)), Variant: kit.Secondary, OnClick: func() {
				q.stage.Set(st.id)
				q.refilter()
			}})
		}
	}
	if !filtered {
		o.Actions = append(o.Actions, widgets.Action{ID: "board", Label: kit.Lit("Go to the board"), Href: "/jobs", Variant: kit.Secondary})
	}
	return widgets.EmptyState(ctx, o)
}

func JobsTriagePage(ctx context.Context, rc *router.Context, data rx.Read[JobsTriageOut]) h.Node {
	q := &jobsTriage{
		ctx: ctx, rc: rc, data: rx.NewEqual(data.Peek(), func(a, b JobsTriageOut) bool { return false }), stage: rx.New(jobsTriageStage(rc)),
		filters: newJobsTriageFilters(rc),
		at:      rx.New(0), pending: rx.New(0), toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastTopEnd}),
	}
	// Inside the app the rest is still sent after leaving. A closed tab sends nothing.
	router.GuardDirty(ctx, func(t *rx.Track) bool { return q.pending.Get(t) > 0 }, router.DirtyLeaveOptions{IncludeBeforeUnload: true, Confirm: func(string) bool { return true }})
	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Triage", Crumb: "Triage"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-triage-title"), h.OnDocument("keydown", q.key),
			q.toaster.Node(ctx),
			jobsSubnavBar(ctx, "triage"),
			h.Div(jobsTriageWrap.Sheet(),
				h.Div(jobsHead.Sheet(),
					h.H1(jobsTitle.Sheet(), h.ID("jobs-triage-title"), h.T("Triage")),
					kit.Segmented(ctx, kit.SegmentedOpts{
						Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Leads shown"), Value: q.stage, Wrap: true,
						OnChange: func(string) { q.refilter() },
						OptionsFn: func(t *rx.Track) []kit.Option {
							c := q.data.Get(t).Counts
							var opts []kit.Option
							for _, st := range jobsTriageStages {
								opts = append(opts, kit.Option{Value: st.id, Label: kit.Lit(fmt.Sprintf("%s (%d)", st.label, c[st.id]))})
							}
							return opts
						},
					}),
				),
				q.filterBar(ctx),
				h.Div(jobsShortcutHint.Sheet(),
					jobsKeyHint(ctx, "next and previous", "J", "K"), jobsKeyHint(ctx, "prepare", "P"), jobsKeyHint(ctx, "maybe", "I"),
					jobsKeyHint(ctx, "dismiss", "D"), jobsKeyHint(ctx, "undo", "U"), jobsKeyHint(ctx, "open posting", "O"), jobsKeyHint(ctx, "search", "/")),
				h.Key(func(t *rx.Track) string {
					j, ok := q.current(t)
					if !ok { // the reason nothing is left differs
						return fmt.Sprint(q.filters.active(t) > 0, q.stage.Get(t), q.data.Get(t).Counts, q.waiting(t))
					}
					return fmt.Sprint(j.ID, j.UpdatedAt)
				}, func(ctx context.Context, _ string) h.Node {
					j, ok := q.now()
					if !ok {
						return q.empty(ctx)
					}
					return q.lead(ctx, j)
				}),
				h.If(func(t *rx.Track) bool { return len(q.data.Get(t).Jobs) > 0 }, q.bar),
			),
		)
	})
}
