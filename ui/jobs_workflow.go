package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Workflow is the paperwork across all jobs: which applications can go out, the
// answers forms ask for again and again, what employers wrote, and the research
// log of each application. One call brings all four, so they always agree.

var (
	// A preview of a log: three lines of each part, side by side where it fits.
	jobsFlowPreviews = typedSheet(css.Decls("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: var(--fw-space-xs) var(--fw-space-md); min-inline-size: 0"))
	jobsFlowClamp    = typedSheet(css.Decls("margin: 0; font-size: var(--fw-text-sm); line-height: 1.45; color: var(--fw-fg-soft); overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden"))
	jobsFlowEntry    = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); padding-block: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border); min-inline-size: 0"))
	jobsFlowSort     = typedSheet(css.Decls("flex: 0 1 14rem; min-inline-size: 11rem"), css.Media(jobsNarrow, css.Decls("flex: 1 1 100%")))
	// Stacked cells of a ruled table have no titles, and a date alone says little.
	jobsFlowCellName = typedSheet(css.Decls("display: none"), css.Media("(width < 40rem)", css.Decls("display: inline; color: var(--fw-fg-soft)")))
	jobsFlowLink     = typedSheet(css.Decls("min-inline-size: 0; max-inline-size: 100%; overflow-wrap: anywhere"))
)

const (
	jobsFlowFirst = 20  // rows of a long list that are drawn at first
	jobsFlowSent  = 100 // rows of one that the server sends unless asked for more

	jobsFlowMailMost = 500 // emails the server sends, the latest first
)

var (
	jobsFlowViews = []string{"readiness", "answers", "mail", "logs"}
	jobsFlowMail  = []struct{ kind, chip string }{{"", "All"}, {"Interview", "Interview"}, {"Recruiter reply", "Recruiter reply"}, {"Receipt", "Receipt"}, {"Rejection", "Rejection"}}
	// The first is what the page starts with: a missing log is what this list is for.
	jobsFlowSorts  = []struct{ id, label string }{{"missing", "Missing log first"}, {"applied", "Applied date"}, {"recent", "Recently updated"}, {"company", "Company A–Z"}}
	jobsFlowFields = []string{"The company", "The job", "Fit and gaps", "Notes", "Sources"}
)

// jobsFlowFromRC reads what the page is filtered by. A value the server does not
// know would fail the whole page, so it counts as none.
func jobsFlowFromRC(rc *router.Context) JobsWorkflowIn {
	in := JobsWorkflowIn{LogSort: jobsFlowSorts[0].id}
	if rc == nil {
		return in
	}
	in.LogQuery = strings.TrimSpace(rc.PeekQuery("log_q"))
	for _, s := range jobsFlowSorts {
		if s.id == rc.PeekQuery("log_sort") {
			in.LogSort = s.id
		}
	}
	for _, m := range jobsFlowMail {
		if m.kind == rc.PeekQuery("mail_kind") {
			in.MailKind = m.kind
		}
	}
	return in
}

func loadJobsWorkflow(ctx context.Context, rc *router.Context) (JobsWorkflowOut, error) {
	return JobsWorkflow.Call(ctx, jobsFlowFromRC(rc))
}

// jobsFlowDraft is a text that is being edited, and what the server has. A
// refresh after one answer was saved must not take the words of another.
type jobsFlowDraft struct {
	value  *rx.Signal[string]
	stored *rx.Signal[string]
}

func newJobsFlowDraft(v string) *jobsFlowDraft { return &jobsFlowDraft{rx.New(v), rx.New(v)} }

func (d *jobsFlowDraft) fresh(v string) {
	if d.value.Peek() == d.stored.Peek() {
		d.value.Set(v)
	}
	d.stored.Set(v)
}

func (d *jobsFlowDraft) changed(t *rx.Track) bool {
	return strings.TrimSpace(d.value.Get(t)) != strings.TrimSpace(d.stored.Get(t))
}

// jobsFlowLog is the editor of one application's log.
type jobsFlowLog struct {
	fields []*jobsFlowDraft // in the order of jobsFlowFields
	open   *rx.Signal[bool]
	busy   *rx.Signal[bool]
}

func jobsFlowLogTexts(l ApplicationLogOut) []string {
	return []string{l.CompanySummary, l.JobSummary, l.FitNotes, l.Notes, l.Sources}
}

// jobsFlow is the state of /jobs/workflow.
type jobsFlow struct {
	ctx     context.Context
	rc      *router.Context
	data    *rx.Signal[JobsWorkflowOut]
	rev     *rx.Signal[int]
	view    *rx.Signal[string]
	mail    *rx.Signal[string]
	logQ    *rx.Signal[string]
	logSort *rx.Signal[string]
	loading *rx.Signal[bool]
	today   *rx.Signal[string]
	toaster *widgets.Toaster
	drawer  *rx.Signal[bool]
	jobID   *rx.Signal[int64]
	asked   int
	wait    func() // stops the search that waits for more typing
	after   func() // runs once, when the next answer is on the page

	bankShow *rx.Signal[string] // "" or "open", for the unanswered questions only
	answers  map[int64]*jobsFlowDraft
	logs     map[int64]*jobsFlowLog
	known    map[int64]LinkedJobOut // the jobs the page has heard of, for their names
	rows     int                    // how much of the long lists to ask for
	forms    []rx.Getter[bool]      // the forms for something new, while they hold any words
}

// unsaved says whether leaving the page would lose something.
func (f *jobsFlow) unsaved(t *rx.Track) bool {
	for _, d := range f.answers {
		if d.changed(t) {
			return true
		}
	}
	for _, e := range f.logs {
		if slices.ContainsFunc(e.fields, func(d *jobsFlowDraft) bool { return d.changed(t) }) {
			return true
		}
	}
	return jobsAny(f.forms)
}

func (f *jobsFlow) open(id int64) {
	f.jobID.Set(id)
	f.drawer.Set(true)
}

func (f *jobsFlow) in() JobsWorkflowIn {
	return JobsWorkflowIn{LogQuery: strings.TrimSpace(f.logQ.Peek()), LogSort: f.logSort.Peek(), MailKind: f.mail.Peek(), Rows: f.rows}
}

func (f *jobsFlow) sync() {
	if f.rc == nil {
		return
	}
	in, view := f.in(), f.view.Peek()
	if view == jobsFlowViews[0] {
		view = ""
	}
	if in.LogSort == jobsFlowSorts[0].id {
		in.LogSort = ""
	}
	f.rc.SetQueries(map[string]string{"view": view, "log_q": in.LogQuery, "log_sort": in.LogSort, "mail_kind": in.MailKind}, router.WithReplace())
}

// take puts an answer of the server on the page.
func (f *jobsFlow) take(out JobsWorkflowOut) {
	f.learn(out.Jobs)
	f.learn(out.Twins)
	for _, q := range out.Questions {
		if d := f.answers[q.ID]; d != nil {
			d.fresh(q.Answer)
		}
	}
	for _, l := range out.Logs {
		if e := f.logs[l.JobID]; e != nil {
			for i, text := range jobsFlowLogTexts(l) {
				e.fields[i].fresh(text)
			}
		}
	}
	f.data.Set(out)
	f.rev.Update(func(n int) int { return n + 1 })
}

func (f *jobsFlow) learn(list []LinkedJobOut) {
	for _, j := range list {
		f.known[j.JobID] = j
	}
}

// reload reads all four parts again. Only the latest answer counts.
func (f *jobsFlow) reload() {
	f.asked++
	mine, in := f.asked, f.in()
	f.loading.Set(true)
	app.Go(f.ctx, func(ctx context.Context) {
		out, err := JobsWorkflow.Call(ctx, in)
		if mine != f.asked {
			return
		}
		f.loading.Set(false)
		if err != nil {
			jobsFailed(f.toaster, "The page could not be refreshed", err)
			return
		}
		rx.Batch(ctx, func() { f.take(out) })
		if then := f.after; then != nil {
			f.after = nil
			rx.After(f.ctx, 50*time.Millisecond, then)
		}
	})
}

func (f *jobsFlow) search() {
	if f.wait != nil {
		f.wait()
		f.wait = nil
	}
	f.sync()
	f.reload()
}

// save runs one change, says how it went and reads the page again.
func (f *jobsFlow) save(busy *rx.Signal[bool], failed string, do func(context.Context) (widgets.Toast, error)) {
	if busy != nil {
		if busy.Peek() {
			return
		}
		busy.Set(true)
	}
	app.Go(f.ctx, func(ctx context.Context) {
		note, err := do(ctx)
		if busy != nil {
			busy.Set(false)
		}
		if err != nil {
			jobsFailed(f.toaster, failed, err)
			return
		}
		if note.Tone == "" {
			note.Tone = widgets.ToneSuccess
		}
		f.toaster.Show(note)
		f.reload()
	})
}

// jobsFlowOptions are the options of a job picker, by company. Text that is typed
// into one is matched by label, so two that read the same say what sets them
// apart: the stage, or else the number.
func jobsFlowOptions(list []LinkedJobOut) []kit.Option {
	list = slices.Clone(list)
	slices.SortFunc(list, func(a, b LinkedJobOut) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Company), strings.ToLower(b.Company)), cmp.Compare(a.Title, b.Title), cmp.Compare(a.JobID, b.JobID))
	})
	plain, staged := map[string]int{}, map[string]int{}
	name := func(j LinkedJobOut) string { return j.Company + ", " + j.Title }
	for _, j := range list {
		plain[name(j)]++
		staged[name(j)+j.Status]++
	}
	opts := make([]kit.Option, 0, len(list))
	for _, j := range list {
		label := name(j)
		switch {
		case staged[name(j)+j.Status] > 1:
			label += fmt.Sprintf(" (%s, job %d)", j.Status, j.JobID)
		case plain[name(j)] > 1:
			label += " (" + j.Status + ")"
		}
		opts = append(opts, kit.Option{Value: strconv.FormatInt(j.JobID, 10), Label: kit.Lit(label)})
	}
	return opts
}

// jobsFinder looks for jobs on the server while someone types into a picker. The
// page holds only the few it offers first: with thousands of jobs, a list of all
// of them would weigh more than the rest of the page.
type jobsFinder struct {
	f       *jobsFlow
	company string // only this employer's jobs, if set
	typed   *rx.Signal[string]
	found   *rx.Signal[[]LinkedJobOut]
	loading *rx.Signal[bool]
	failed  *rx.Signal[bool]
	asked   int
	wait    jobsPause
}

func (f *jobsFlow) finder(company string) *jobsFinder {
	return &jobsFinder{f: f, company: company, typed: rx.New(""), loading: rx.New(false), failed: rx.New(false),
		found: rx.NewEqual([]LinkedJobOut(nil), func(a, b []LinkedJobOut) bool { return false })}
}

// look finds the jobs for a text. Only the latest question gets an answer.
func (s *jobsFinder) look(ctx context.Context, text string) {
	s.wait.cancel()
	s.asked++
	mine, text := s.asked, strings.TrimSpace(text)
	s.typed.Set(text)
	s.failed.Set(false)
	if text == "" && s.company == "" {
		s.loading.Set(false)
		return
	}
	s.loading.Set(true)
	s.wait.then(ctx, 150*time.Millisecond, func() {
		app.Go(ctx, func(ctx context.Context) {
			out, err := JobsPick.Call(ctx, JobsPickIn{Q: text, Company: s.company})
			if mine != s.asked {
				return
			}
			rx.Batch(ctx, func() {
				s.f.learn(out.Jobs)
				s.found.Set(out.Jobs)
				s.failed.Set(err != nil)
				s.loading.Set(false)
			})
		})
	})
}

// jobs are what the picker offers now.
func (s *jobsFinder) jobs(t *rx.Track) []LinkedJobOut {
	if s.typed.Get(t) == "" && s.company == "" {
		return s.f.data.Get(t).Jobs
	}
	return s.found.Get(t)
}

func (s *jobsFinder) box(ctx context.Context, o kit.ComboboxOpts) h.Node {
	o.Filter, o.Loading, o.LoadError, o.LoadErrorText = true, s.loading.Get, s.failed.Get, kit.Lit("The jobs could not be searched")
	o.OnInput = func(text string) { s.look(ctx, text) }
	return kit.Combobox(ctx, o)
}

// picker finds a job by its company or title. There are too many for a list.
func (f *jobsFlow) picker(ctx context.Context, label string, value *rx.Signal[string], required bool, company string, keep func(*rx.Track, LinkedJobOut) bool) h.Node {
	s := f.finder(company)
	if company != "" {
		s.look(ctx, "")
	}
	return s.box(ctx, kit.ComboboxOpts{
		Label: kit.Lit(label), Value: value, Required: required, Placeholder: kit.Lit("Type a company or title"), NoResults: kit.Lit("No job matches"),
		OptionsFn: func(t *rx.Track) []kit.Option {
			var list []LinkedJobOut
			for _, j := range s.jobs(t) {
				if keep == nil || keep(t, j) {
					list = append(list, j)
				}
			}
			return jobsFlowOptions(list)
		},
	})
}

// jobsFlowNext is how many rows to show after the button was pressed.
func jobsFlowNext(limit int) int {
	if limit < jobsFlowSent {
		return jobsFlowSent
	}
	return limit + jobsFlowSent
}

// more is the button under a list that is longer than what is drawn. When the
// server has kept rows back too (sent), it is asked for them.
func (f *jobsFlow) more(total rx.Getter[int], limit *rx.Signal[int], sent bool) h.Node {
	return h.If(func(t *rx.Track) bool { return total(t) > limit.Get(t) }, func(ctx context.Context) h.Node {
		return h.Div(jobsMoreBox.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Fn(func(t *rx.Track) string {
				n, now := total(t), limit.Get(t)
				if next := jobsFlowNext(now); next < n {
					return fmt.Sprintf("Show %d more of %d", next-now, n)
				}
				return fmt.Sprintf("Show all %d", n)
			}), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm},
			OnClick: func() {
				limit.Update(jobsFlowNext)
				if n := limit.Peek(); sent && n > max(f.rows, jobsFlowSent) {
					f.rows = n
					f.reload()
				}
			},
		}))
	})
}

// jobsFlowLinked is a list of jobs, each a link to its own page.
func jobsFlowLinked(ctx context.Context, list []LinkedJobOut) h.Node {
	items := []h.Item{jobsAuditList.Sheet()}
	for _, j := range list {
		items = append(items, h.Li(jobsInlineRow.Sheet(),
			kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(j.Company + ", " + j.Title), Href: fmt.Sprintf("/jobs/%d", j.JobID)}),
			h.WhenItem(j.Status != "", jobsStatusBadge(ctx, j.Status)),
		))
	}
	return h.Ul(items...)
}

// --- Readiness ---

func (f *jobsFlow) readiness(ctx context.Context) h.Node {
	limits := map[string]*rx.Signal[int]{"ready": rx.New(jobsFlowFirst), "answers": rx.New(jobsFlowFirst), "blocked": rx.New(jobsFlowFirst)}
	return h.Key(f.rev.Get, func(ctx context.Context, _ int) h.Node {
		r := f.data.Peek().Readiness
		out := []h.Item{jobsDetailMain.Sheet(),
			h.Div(jobsKPIStrip.Sheet(),
				jobsFigure("Not sent yet", strconv.Itoa(r.Total), "leads and prepared jobs"),
				jobsFigure("Ready to apply", strconv.Itoa(r.Counts.Ready), "nothing in the way"),
				jobsFigure("Need answers", strconv.Itoa(r.Counts.NeedsAnswers), "a screening question is open"),
				jobsFigure("Blocked", strconv.Itoa(r.Counts.Blocked), "something to settle first"),
				jobsFigure("Duplicate forms", strconv.Itoa(r.Counts.DuplicateForms), "one form, several jobs"),
			),
		}
		if len(r.DuplicateForms) > 0 {
			rows := []h.Item{jobsRecords.Sheet()}
			for _, d := range r.DuplicateForms {
				rows = append(rows, h.Li(jobsFlowEntry.Sheet(), h.Data("jobs-record", "true"),
					h.Div(jobsFlowLink.Sheet(), jobsWebLink(ctx, strings.TrimPrefix(d.FormURL, "https://"), d.FormURL, kit.LinkOpts{})),
					f.twins(ctx, d.Jobs)))
			}
			out = append(out, h.Section(jobsPanel.Sheet(), h.Aria("labelledby", "jobs-flow-dup"),
				h.H2(jobsPanelTitle.Sheet(), h.ID("jobs-flow-dup"), h.T("Forms that several jobs share")),
				widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit("Employers can drop a second application to the same form. Send one, and dismiss the others.")}),
				h.Ul(rows...),
				h.WhenItem(r.Counts.DuplicateForms > len(r.DuplicateForms), h.P(jobsNote.Sheet(), h.T(fmt.Sprintf("The first %d of %d. The others follow once these are settled.", len(r.DuplicateForms), r.Counts.DuplicateForms))))))
		}
		if r.Total == 0 {
			out = append(out, widgets.EmptyState(ctx, widgets.EmptyOpts{
				Leading: cue("check-circle"), Title: kit.Lit("Nothing is waiting to be sent"), Text: kit.Lit("Leads and prepared jobs appear here with what stands in their way."),
				Bordered: true, HeadingLevel: 2, Actions: []widgets.Action{{ID: "board", Label: kit.Lit("Go to the board"), Href: "/jobs", Variant: kit.Secondary}},
			}))
			return h.Div(out...)
		}
		return h.Div(append(out,
			f.group("ready", "Ready to apply", "Every known question has an answer, and the posting is open.", "Nothing is ready yet.", r.Ready, r.Counts.Ready, limits["ready"], nil),
			f.group("answers", "Needs screening answers", "Answer once in the bank, and every job that asks has it.", "No job waits for an answer.", r.NeedsAnswers, r.Counts.NeedsAnswers, limits["answers"],
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open the answers bank"), Leading: cue("chat"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
					f.bankShow.Set("open")
					f.view.Set("answers")
					f.sync()
				}})),
			f.group("blocked", "Blocked", "Something to settle in the browser before the application can go out.", "Nothing is blocked.", r.Blocked, r.Counts.Blocked, limits["blocked"], nil),
		)...)
	})
}

func (f *jobsFlow) group(id, title, note, none string, list []ReadinessItemOut, total int, limit *rx.Signal[int], action h.Node) h.Node {
	id = "jobs-flow-" + id
	out := []h.Item{jobsPanel.Sheet(), h.Aria("labelledby", id),
		h.Div(jobsBetweenRow.Sheet(),
			h.Div(
				h.H2(jobsPanelTitle.Sheet(), h.ID(id), h.T(title), h.Span(jobsKanbanCount.Sheet(), h.T(strconv.Itoa(total)))),
				h.P(jobsNote.Sheet(), h.T(note)),
			),
			h.WhenItem(action != nil && len(list) > 0, action),
		),
	}
	if len(list) == 0 {
		return h.Section(append(out, h.P(jobsNote.Sheet(), h.T(none)))...)
	}
	return h.Section(append(out,
		h.Key(limit.Get, func(ctx context.Context, n int) h.Node {
			rows := []h.Item{jobsRecords.Sheet()}
			for i, r := range list[:min(n, len(list))] {
				near := []int64{r.JobID}
				if i+1 < len(list) {
					near = append(near, list[i+1].JobID)
				}
				if i > 0 {
					near = append(near, list[i-1].JobID)
				}
				rows = append(rows, f.ready(ctx, r, near))
			}
			return h.Ul(rows...)
		}),
		f.more(rx.Const(total), limit, true),
	)...)
}

func jobsFlowRowID(id int64) string { return fmt.Sprintf("jobs-flow-row-%d", id) }

// settle runs one change that can move a job to another list. The row that had
// the focus is drawn again or goes, so the focus goes to the first of near that
// is still there. undo, if set, takes the change back.
func (f *jobsFlow) settle(busy *rx.Signal[bool], near []int64, said, text, failed string, do, undo func(context.Context) error) {
	f.save(busy, failed, func(ctx context.Context) (widgets.Toast, error) {
		if err := do(ctx); err != nil {
			return widgets.Toast{}, err
		}
		f.after = func() {
			for _, id := range near {
				if jobsFocusByID(jobsFlowRowID(id)); jobsFocusIn("#" + jobsFlowRowID(id)) {
					return
				}
			}
		}
		note := widgets.Toast{Title: kit.Lit(said), Text: kit.Lit(text)}
		if undo != nil {
			note.Duration, note.ActionLabel = 10*time.Second, kit.Lit("Undo")
			note.OnAction = func() { f.settle(nil, near[:1], "Put back", text, "It could not be put back", undo, nil) }
		}
		return note, nil
	})
}

func (f *jobsFlow) dismiss(busy *rx.Signal[bool], near []int64, id int64, name string) {
	set := func(on bool) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := JobsDismiss.Call(ctx, JobDismissIn{JobID: id, Dismiss: on})
			return err
		}
	}
	f.settle(busy, near, "Dismissed", name, "The job was not dismissed", set(true), set(false))
}

// twins are the jobs behind one form. Those not sent yet can be dismissed there.
func (f *jobsFlow) twins(ctx context.Context, list []LinkedJobOut) h.Node {
	items := []h.Item{jobsAuditList.Sheet()}
	for _, j := range list {
		name, busy := j.Title+" at "+j.Company, rx.New(false)
		var drop h.Node = h.None()
		if jobsFlowUnsent(j.Status) {
			drop = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Dismiss"), Leading: cue("close"), Variant: kit.Ghost, Busy: busy.Get, OnClick: func() { f.dismiss(busy, []int64{j.JobID}, j.JobID, name) },
				Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Dismiss " + name)}})
		}
		items = append(items, h.Li(jobsInlineRow.Sheet(),
			kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(j.Company + ", " + j.Title), Href: fmt.Sprintf("/jobs/%d", j.JobID)}),
			h.WhenItem(j.Status != "", jobsStatusBadge(ctx, j.Status)), drop))
	}
	return h.Ul(items...)
}

// jobsFlowUnsent is true of the stages before an application.
func jobsFlowUnsent(status string) bool {
	return status == "" || status == "Research" || status == "Interested" || status == "Preparing"
}

// fixes are the buttons that settle what blocks a job.
func (f *jobsFlow) fixes(ctx context.Context, r ReadinessItemOut, near []int64) []h.Item {
	if len(r.Blocks) == 0 {
		return nil
	}
	busy, name := rx.New(false), r.Title+" at "+r.Company
	button := func(label string, icon func(context.Context) h.Node, variant kit.Variant, act func()) h.Item {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Leading: icon, Variant: variant, OnClick: act,
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(label + ": " + name), Disabled: busy.Get}})
	}
	looked := func(result, note string) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := JobsCheckPosting.Call(ctx, JobCheckPostingIn{JobID: r.JobID, Result: result, Note: note})
			return err
		}
	}
	left := func(action string) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := JobsSaveFormProgress.Call(ctx, JobFormProgIn{JobID: r.JobID, Action: action, FormURL: r.RecordedForm})
			return err
		}
	}
	const seen = "Looked at the posting"
	back := looked("Unverified", "Marked by mistake, to be looked at again")
	var out []h.Item
	for i, kind := range r.Blocks {
		switch kind {
		case "verify":
			out = append(out,
				button("It is open", cue("check"), kit.Secondary, func() {
					f.settle(busy, near, "Marked as open", name, "The posting was not marked", looked("Open", seen), back)
				}),
				button("It is closed", cue("close"), kit.Ghost, func() {
					f.settle(busy, near, "Marked as closed", name, "The posting was not marked", looked("Closed", seen), back)
				}))
		case "action":
			out = append(out, button("Step done", cue("check"), kit.Secondary, func() {
				f.settle(busy, near, "Nothing is left to do on the form", name, "The step was not marked as done", left(""), left(r.Reasons[i]))
			}))
		}
	}
	return append(out, button("Dismiss", cue("close"), kit.Ghost, func() { f.dismiss(busy, near, r.JobID, name) }))
}

// why says what stands in the way. The other jobs behind the same form are
// named, with links: a number says nothing to a reader.
func (f *jobsFlow) why(ctx context.Context, r ReadinessItemOut, i int) h.Node {
	if i >= len(r.Blocks) || r.Blocks[i] != "duplicate" {
		return h.Li(h.T(r.Reasons[i]))
	}
	line := []h.Item{h.T("Same posting or form as ")}
	for n, id := range r.DuplicateJobIDs {
		j, ok := f.known[id]
		if !ok {
			j.Title = fmt.Sprintf("job %d", id)
		}
		if n > 0 {
			line = append(line, h.T(", "))
		}
		line = append(line, kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(strings.TrimPrefix(j.Company+", "+j.Title, ", ")), Href: fmt.Sprintf("/jobs/%d", id)}))
		if j.Status != "" {
			line = append(line, h.T(" ("+strings.ToLower(j.Status)+")"))
		}
	}
	return h.Li(line...)
}

func (f *jobsFlow) ready(ctx context.Context, r ReadinessItemOut, near []int64) h.Node {
	facts := []h.Item{jobsKeyFacts.Sheet(), jobsFitMark(JobCardOut{HasScore: r.HasScore, Score: r.Score}), jobsStatusBadge(ctx, r.Status)}
	if r.Priority != "" {
		facts = append(facts, h.Span(h.T(r.Priority+" priority")))
	}
	if r.Deadline != "" {
		facts = append(facts, jobsTodayLive(f.today, func(today string) (string, string) { return jobsTodayDeadline(r.Deadline, today) }))
	}
	if r.AnswersComplete {
		facts = append(facts, widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Answers complete"), Tone: widgets.ToneSuccess, Common: kit.Common{Size: kit.SizeSm}}))
	}
	body := []h.Item{jobsTodayText.Sheet(),
		jobsTodayLink(jobsTableTitle, jobsFlowRowID(r.JobID), r.JobID, r.Title, f.open),
		h.Span(jobsNote.Sheet(), h.T(r.Company)),
		h.Div(facts...),
	}
	reasons := []h.Item{jobsBullets.Sheet(), jobsNote.Sheet(), h.Aria("label", "What stands in the way")}
	for i, why := range r.Reasons {
		// The open questions are listed below, with their number.
		if !strings.Contains(why, "unanswered screening question") {
			reasons = append(reasons, f.why(ctx, r, i))
		}
	}
	if len(reasons) > 3 {
		body = append(body, h.Ul(reasons...))
	}
	if n := len(r.OpenQuestions); n > 0 {
		body = append(body, kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{Size: kit.SizeSm}, Quiet: true, Summary: kit.Lit(jobsCount(n, "open question", "open questions")),
			Body: func(context.Context) h.Node {
				items := []h.Item{jobsBullets.Sheet(), jobsProse.Sheet()}
				for _, q := range r.OpenQuestions {
					items = append(items, h.Li(h.T(q)))
				}
				return h.Ul(items...)
			},
		}))
	}
	var form h.Node = h.Span(jobsNote.Sheet(), h.T("No form address"))
	if href := jobsWebURL(r.FormURL); href != "" {
		form = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open form"), Trailing: cue("external"), Href: href, External: true, Variant: kit.Secondary,
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Open form: " + r.Title + " at " + r.Company + ", opens in a new tab"), Attrs: []h.Item{h.TitleAttr(r.FormURL)}}})
	}
	return h.Li(jobsTodayRow.Sheet(), h.Data("jobs-record", "true"), h.Div(body...), h.Div(append([]h.Item{jobsInlineRow.Sheet(), form}, f.fixes(ctx, r, near)...)...))
}

// --- The answers bank ---

// jobsFlowScope is who a question is for. The bank keeps an employer's name in
// lower case; a job that asks the question knows how it is written.
func jobsFlowScope(q ScreeningQuestionBankOut) string {
	if q.Scope == "" {
		return "General"
	}
	for _, j := range q.LinkedJobs {
		if strings.EqualFold(strings.TrimSpace(j.Company), q.Scope) {
			return j.Company
		}
	}
	return q.Scope
}

func jobsFlowSameQuestion(a, b ScreeningQuestionBankOut) bool {
	return a.ID == b.ID && a.Scope == b.Scope && a.Prompt == b.Prompt && a.Answer == b.Answer && a.JobCount == b.JobCount && slices.Equal(a.LinkedJobs, b.LinkedJobs)
}

func (f *jobsFlow) unanswered(t *rx.Track) int {
	n := 0
	for _, q := range f.data.Get(t).Questions {
		if strings.TrimSpace(q.Answer) == "" {
			n++
		}
	}
	return n
}

func (f *jobsFlow) bank(ctx context.Context) h.Node {
	show, query, limit := f.bankShow, rx.New(""), rx.New(jobsFlowFirst)
	matches := func(t *rx.Track) []ScreeningQuestionBankOut {
		open, words := show.Get(t) == "open", strings.Fields(strings.ToLower(query.Get(t)))
		out := []ScreeningQuestionBankOut{}
		for _, q := range f.data.Get(t).Questions {
			hay := strings.ToLower(q.Prompt + " " + q.Answer + " " + jobsFlowScope(q))
			for _, j := range q.LinkedJobs {
				hay += " " + strings.ToLower(j.Company+" "+j.Title)
			}
			if (open && strings.TrimSpace(q.Answer) != "") || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
				continue
			}
			out = append(out, q)
		}
		return out
	}
	total := func(t *rx.Track) int { return len(matches(t)) }
	return h.Div(jobsDetailMain.Sheet(),
		f.newAnswer(ctx),
		h.Search(jobsFilterBar.Sheet(), h.Aria("label", "Filter the answers bank"),
			h.Div(jobsFilterQ.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Search the answers bank"), HideLabel: true, Kind: kit.KindSearch, Clearable: true,
				Placeholder: kit.Lit("Search question, answer or company"), Value: query,
			})),
			kit.Segmented(ctx, kit.SegmentedOpts{
				Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Questions shown"), Value: show, Wrap: true,
				OptionsFn: func(t *rx.Track) []kit.Option {
					return []kit.Option{
						{Value: "", Label: kit.Lit(fmt.Sprintf("All (%d)", len(f.data.Get(t).Questions)))},
						{Value: "open", Label: kit.Lit(fmt.Sprintf("Unanswered only (%d)", f.unanswered(t)))},
					}
				},
			}),
		),
		h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string { return jobsCount(total(t), "question", "questions") })),
		h.If(func(t *rx.Track) bool { return total(t) == 0 }, func(ctx context.Context) h.Node {
			return h.Key(func(t *rx.Track) bool { return len(f.data.Get(t).Questions) == 0 }, func(ctx context.Context, empty bool) h.Node {
				title, text := "No question matches", "Try other words, or show all questions."
				if empty {
					title, text = "The bank is empty", "Questions that forms ask are kept here with their answers. Add one above, or let an assistant collect them from a form."
				}
				return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("chat"), Title: kit.Lit(title), Text: kit.Lit(text), Bordered: true, Compact: true, HeadingLevel: 2})
			})
		}),
		// Each question keeps its place in the page by its ID, so that saving one
		// leaves the cursor in the next.
		h.Div(jobsDetailMain.Sheet(), h.ForSlice(func(t *rx.Track) []ScreeningQuestionBankOut {
			all := matches(t)
			return all[:min(limit.Get(t), len(all))]
		}, func(q ScreeningQuestionBankOut) int64 { return q.ID }, jobsFlowSameQuestion,
			func(ctx context.Context, item rx.Read[ScreeningQuestionBankOut], _ rx.Read[int]) h.Node {
				return f.question(ctx, item)
			})),
		f.more(total, limit, false),
	)
}

func (f *jobsFlow) question(ctx context.Context, item rx.Read[ScreeningQuestionBankOut]) h.Node {
	q := item.Peek()
	d := f.answers[q.ID]
	if d == nil {
		d = newJobsFlowDraft(q.Answer)
		f.answers[q.ID] = d
	}
	busy, linking, pick := rx.New(false), rx.New(false), rx.New("")

	save := func() {
		before, now, jobs := d.stored.Peek(), strings.TrimSpace(d.value.Peek()), item.Peek().JobCount
		f.save(busy, "The answer was not saved", func(ctx context.Context) (widgets.Toast, error) {
			if _, err := JobsSaveScreeningAnswer.Call(ctx, SaveScreeningAnswerIn{QuestionID: q.ID, Answer: now}); err != nil {
				return widgets.Toast{}, err
			}
			d.stored.Set(now)
			note := widgets.Toast{Title: kit.Lit("Answer saved"), Text: kit.Lit("Used for " + jobsCount(jobs, "job", "jobs")), Duration: 10 * time.Second, ActionLabel: kit.Lit("Undo"), OnAction: func() {
				f.save(nil, "The answer was not put back", func(ctx context.Context) (widgets.Toast, error) {
					_, err := JobsSaveScreeningAnswer.Call(ctx, SaveScreeningAnswerIn{QuestionID: q.ID, Answer: before})
					return widgets.Toast{Title: kit.Lit("The earlier answer is back")}, err
				})
			}}
			if now == "" {
				note.Title, note.Text = kit.Lit("Answer removed"), kit.Lit("The question is open again")
			}
			return note, nil
		})
	}
	link := func() {
		id, _ := strconv.ParseInt(pick.Peek(), 10, 64)
		scope := "general"
		if q.Scope != "" {
			scope = "employer"
		}
		f.save(linking, "The job was not linked", func(ctx context.Context) (widgets.Toast, error) {
			_, err := JobsLinkScreeningQuestion.Call(ctx, LinkScreeningQuestionIn{JobID: id, Prompt: q.Prompt, Scope: scope})
			if err == nil {
				pick.Set("")
			}
			return widgets.Toast{Title: kit.Lit("Job linked"), Text: kit.Lit(f.known[id].Company + ", " + f.known[id].Title)}, err
		})
	}

	return h.Article(jobsPanel.Sheet(), h.Aria("label", q.Prompt),
		h.Div(jobsPart.Sheet(),
			h.Div(jobsTodayLine.Sheet(),
				h.Key(func(t *rx.Track) string { return jobsFlowScope(item.Get(t)) }, func(ctx context.Context, scope string) h.Node {
					tone := widgets.ToneInfo
					if q.Scope == "" {
						tone = widgets.ToneNeutral
					}
					return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(scope), Tone: tone, Common: kit.Common{Size: kit.SizeSm}})
				}),
				h.If(func(t *rx.Track) bool { return strings.TrimSpace(item.Get(t).Answer) == "" }, func(context.Context) h.Node { return jobsSignalNode("fair", "Unanswered") }),
			),
			h.H2(jobsPanelTitle.Sheet(), h.T(q.Prompt)),
		),
		kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{AriaLabel: kit.Lit("Answer: " + q.Prompt)}, Label: kit.Lit("Answer"), Multiline: true, Rows: 2, AutoGrow: true, Value: d.value}),
		h.Div(jobsBetweenRow.Sheet(),
			h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
				if d.changed(t) {
					return "Not saved yet"
				}
				return ""
			})),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save answer"), Leading: cue("check"), Variant: kit.Secondary, Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), OnClick: save,
				Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Save answer: " + q.Prompt), Disabled: func(t *rx.Track) bool { return !d.changed(t) }}}),
		),
		h.Key(func(t *rx.Track) string { return fmt.Sprint(item.Get(t).JobCount, item.Get(t).LinkedJobs) }, func(ctx context.Context, _ string) h.Node {
			list, all := item.Peek().LinkedJobs, max(item.Peek().JobCount, len(item.Peek().LinkedJobs))
			said := "Asked by " + jobsCount(all, "job", "jobs")
			switch {
			case len(list) == 0:
				return h.P(jobsNote.Sheet(), h.T("No job asks this yet."))
			case len(list) > 4:
				return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{Size: kit.SizeSm}, Quiet: true, Summary: kit.Lit(said), Body: func(ctx context.Context) h.Node {
					return h.Div(jobsPart.Sheet(), jobsFlowLinked(ctx, list), h.WhenItem(all > len(list), h.P(jobsNote.Sheet(), h.T(fmt.Sprintf("And %d more.", all-len(list))))))
				}})
			}
			return h.Div(jobsPart.Sheet(), h.P(jobsNote.Sheet(), h.T(said)), jobsFlowLinked(ctx, list))
		}),
		// The picker of an employer's question asks the server at once, so it is only
		// built for a question that needs it.
		kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{Size: kit.SizeSm}, Quiet: true, Mount: kit.DisclosureLazyOnce, Summary: kit.Lit("Link another job"), Body: func(ctx context.Context) h.Node {
			return h.Div(jobsFilterBar.Sheet(),
				h.Div(jobsFilterQ.Sheet(), f.picker(ctx, "Job that asks this too", pick, false, q.Scope, func(t *rx.Track, j LinkedJobOut) bool {
					return !slices.ContainsFunc(item.Get(t).LinkedJobs, func(l LinkedJobOut) bool { return l.JobID == j.JobID })
				})),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Link job"), Leading: cue("link"), Variant: kit.Secondary, Busy: linking.Get, OnClick: link,
					Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return pick.Get(t) == "" }}}),
			)
		}}),
	)
}

// jobsFlowCompanies are the employers of the jobs whose name has every word.
func jobsFlowCompanies(list []LinkedJobOut, typed string) []kit.Option {
	seen, out := map[string]bool{}, []kit.Option{}
	words := strings.Fields(strings.ToLower(typed))
	for _, j := range list {
		name := strings.ToLower(j.Company)
		if seen[j.Company] || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			continue
		}
		seen[j.Company] = true
		out = append(out, kit.Option{Value: j.Company, Label: kit.Lit(j.Company)})
	}
	slices.SortFunc(out, func(a, b kit.Option) int { return strings.Compare(a.Value, b.Value) })
	return out
}

func jobsFlowWords(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (f *jobsFlow) newAnswer(ctx context.Context) h.Node {
	scope, prompt, answer, busy := rx.New(""), rx.New(""), rx.New(""), rx.New(false)
	add := func() {
		in := SaveScreeningAnswerIn{Prompt: strings.TrimSpace(prompt.Peek()), Scope: strings.TrimSpace(scope.Peek()), Answer: strings.TrimSpace(answer.Peek())}
		if in.Prompt == "" || in.Answer == "" {
			f.toaster.Show(widgets.Toast{Title: kit.Lit("Enter the question and its answer first"), Tone: widgets.ToneWarning})
			return
		}
		// The same question in the same words is one entry: this would replace its answer.
		var old *ScreeningQuestionBankOut
		for _, q := range f.data.Peek().Questions {
			if jobsFlowWords(q.Prompt) == jobsFlowWords(in.Prompt) && (strings.EqualFold(q.Scope, in.Scope) || (q.Scope == "" && strings.EqualFold(in.Scope, "general"))) {
				old = &q
				break
			}
		}
		f.save(busy, "The answer was not added", func(ctx context.Context) (widgets.Toast, error) {
			id, err := JobsSaveScreeningAnswer.Call(ctx, in)
			if err != nil {
				return widgets.Toast{}, err
			}
			for _, s := range []*rx.Signal[string]{scope, prompt, answer} {
				s.Set("")
			}
			if old == nil || old.Answer == "" {
				return widgets.Toast{Title: kit.Lit("Answer added to the bank")}, nil
			}
			return widgets.Toast{Title: kit.Lit("The bank had this question"), Text: kit.Lit("Its answer has been replaced."), Duration: 10 * time.Second, ActionLabel: kit.Lit("Undo"), OnAction: func() {
				f.save(nil, "The answer was not put back", func(ctx context.Context) (widgets.Toast, error) {
					_, err := JobsSaveScreeningAnswer.Call(ctx, SaveScreeningAnswerIn{QuestionID: id, Answer: old.Answer})
					return widgets.Toast{Title: kit.Lit("The earlier answer is back")}, err
				})
			}}, nil
		})
	}
	f.forms = append(f.forms, func(t *rx.Track) bool { return strings.TrimSpace(prompt.Get(t)+answer.Get(t)) != "" })
	employers := f.finder("")
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Lit("Add reusable answer"), Body: func(ctx context.Context) h.Node {
		return h.Form(jobsPart.Sheet(), h.FormSubmit(busy.Get, add),
			h.Div(jobsFieldGrid.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Question"), Required: true, Placeholder: kit.Lit("Are you authorized to work in the United States?"), Value: prompt}),
				employers.box(ctx, kit.ComboboxOpts{Common: kit.Common{Description: kit.Lit("Leave it empty for an answer that suits any employer.")}, Label: kit.Lit("Only for this employer"), AllowCustom: true, Value: scope, NoResults: kit.Lit("No saved job is there"),
					OptionsFn: func(t *rx.Track) []kit.Option { return jobsFlowCompanies(employers.jobs(t), employers.typed.Get(t)) }}),
			),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Answer"), Required: true, Multiline: true, Rows: 3, AutoGrow: true, Value: answer}),
			h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add answer"), Leading: cue("plus"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), Common: kit.Common{Size: kit.SizeSm}})),
		)
	}})
}

// --- Employer mail ---

func jobsFlowMailTone(kind string) widgets.Tone {
	switch kind {
	case "Interview":
		return widgets.ToneSuccess
	case "Recruiter reply":
		return widgets.ToneInfo
	case "Rejection":
		return widgets.ToneDanger
	}
	return widgets.ToneNeutral
}

// jobsFlowMessageKey is what a message is recognised by. An ID of the mail
// service is used as it is, so an assistant that imports the same email later
// finds it here. A subject is not enough: "Thank you for applying" comes from
// many employers, and all but the first would count as already recorded.
func jobsFlowMessageKey(text, received string, jobID int64) string {
	text = strings.TrimSpace(text)
	if text == "" || (!strings.ContainsAny(text, " \t\n") && strings.ContainsAny(text, "@0123456789")) {
		return text
	}
	return fmt.Sprintf("job %d, %s, %s", jobID, received, jobsFlowWords(text))
}

func (f *jobsFlow) inbox(ctx context.Context) h.Node {
	chips := make([]kit.Option, 0, len(jobsFlowMail))
	for _, m := range jobsFlowMail {
		chips = append(chips, kit.Option{Value: m.kind, Label: kit.Lit(m.chip)})
	}
	named := func(name string, value h.Node) h.Node {
		return h.Span(h.Span(jobsFlowCellName.Sheet(), h.Aria("hidden", "true"), h.T(name+" ")), value)
	}
	day := func(name, v string) h.Node { return named(name, h.Span(h.T(firstNonEmptyUI(jobsDay(v), "–")))) }
	return h.Div(jobsDetailMain.Sheet(),
		f.newMail(ctx),
		h.Div(jobsBetweenRow.Sheet(),
			kit.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Kind of email"), Value: f.mail, Options: chips, Wrap: true, OnChange: func(string) {
				f.sync()
				f.reload()
			}}),
			h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
				if f.loading.Get(t) {
					return "Refreshing…"
				}
				if n := len(f.data.Get(t).Messages); n < jobsFlowMailMost {
					return jobsCount(n, "email", "emails")
				}
				return fmt.Sprintf("The latest %d emails", jobsFlowMailMost)
			})),
		),
		h.Key(f.rev.Get, func(ctx context.Context, _ int) h.Node {
			rows := f.data.Peek().Messages
			if len(rows) == 0 {
				title, text := "No employer has written yet", "Log an email above, or let an assistant connected over MCP import them."
				if kind := f.mail.Peek(); kind != "" {
					title, text = "No email of this kind", "Choose All to see the others."
				}
				return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("mail"), Title: kit.Lit(title), Text: kit.Lit(text), Bordered: true, Compact: true, HeadingLevel: 2})
			}
			return widgets.Table(ctx, widgets.TableOpts[EmployerMessageOut]{
				Common: kit.Common{AriaLabel: kit.Lit("Employer emails")}, Rows: jobsRows(rows), Key: func(m EmployerMessageOut) string { return m.MessageKey },
				Dense: true, Ruled: true, Stack: true, PageSize: jobsPages(len(rows), 25),
				Columns: []widgets.Column[EmployerMessageOut]{
					{ID: "job", Title: kit.Lit("Job"), RowHeader: true, Sortable: true, MinWidth: widgets.ColumnWidthStandard, Value: func(m EmployerMessageOut) string { return m.Company + " " + m.Title }, Cell: func(_ context.Context, m EmployerMessageOut) h.Node {
						return h.Div(jobsTodayLink(jobsTableTitle, "", m.JobID, m.Title, f.open), h.Span(jobsNote.Sheet(), h.T(m.Company)))
					}},
					{ID: "received", Title: kit.Lit("Received"), NoWrap: true, Sortable: true, Value: func(m EmployerMessageOut) string { return m.Received }, Cell: func(_ context.Context, m EmployerMessageOut) h.Node { return day("Received", m.Received) }},
					{ID: "kind", Title: kit.Lit("Kind"), NoWrap: true, Sortable: true, Value: func(m EmployerMessageOut) string { return m.Kind }, Cell: func(ctx context.Context, m EmployerMessageOut) h.Node {
						return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(m.Kind), Tone: jobsFlowMailTone(m.Kind), Common: kit.Common{Size: kit.SizeSm}})
					}},
					{ID: "status", Title: kit.Lit("Stage now"), NoWrap: true, Sortable: true, Value: func(m EmployerMessageOut) string { return m.Status }, Cell: func(ctx context.Context, m EmployerMessageOut) h.Node {
						return named("Stage now", jobsStatusBadge(ctx, m.Status))
					}},
					{ID: "follow", Title: kit.Lit("Reply promised by"), NoWrap: true, Sortable: true, Value: func(m EmployerMessageOut) string { return m.FollowUp }, Cell: func(_ context.Context, m EmployerMessageOut) h.Node { return day("Reply promised by", m.FollowUp) }},
					// The key is a long fingerprint of the email's ID; its start tells two apart.
					{ID: "key", Title: kit.Lit("Message key"), NoWrap: true, Sortable: true, Value: func(m EmployerMessageOut) string { return m.MessageKey }, Cell: func(_ context.Context, m EmployerMessageOut) h.Node {
						return named("Message key", h.Code(wsMono.Sheet(), h.T(m.MessageKey[:min(len(m.MessageKey), 10)])))
					}},
				},
			})
		}),
	)
}

func (f *jobsFlow) newMail(ctx context.Context) h.Node {
	job, received, kind := rx.New(""), rx.New(""), rx.New("Receipt")
	follow, key, busy := rx.New(""), rx.New(""), rx.New(false)
	add := func() {
		id, _ := strconv.ParseInt(job.Peek(), 10, 64)
		if id < 1 || strings.TrimSpace(key.Peek()) == "" {
			f.toaster.Show(widgets.Toast{Title: kit.Lit("Choose a job from the list, and enter the subject or message ID"), Tone: widgets.ToneWarning})
			return
		}
		day := firstNonEmptyUI(received.Peek(), time.Now().Format(time.DateOnly))
		in := ImportEmployerMailIn{JobID: id, MessageKey: jobsFlowMessageKey(key.Peek(), day, id), Received: day, Kind: kind.Peek(), FollowUp: follow.Peek()}
		f.save(busy, "The email was not logged", func(ctx context.Context) (widgets.Toast, error) {
			fresh, err := JobsImportEmployerMail.Call(ctx, in)
			if err != nil {
				return widgets.Toast{}, err
			}
			for _, s := range []*rx.Signal[string]{job, received, follow, key} {
				s.Set("")
			}
			if !fresh {
				return widgets.Toast{Title: kit.Lit("Already recorded"), Text: kit.Lit("Nothing was changed."), Tone: widgets.ToneInfo}, nil
			}
			return widgets.Toast{Title: kit.Lit("Email logged"), Text: kit.Lit(f.known[id].Company + ", " + f.known[id].Title + ". It is on the job's timeline too.")}, nil
		})
	}
	f.forms = append(f.forms, func(t *rx.Track) bool { return strings.TrimSpace(key.Get(t)) != "" })
	var kinds []kit.Option
	for _, k := range []string{"Receipt", "Recruiter reply", "Interview", "Rejection"} {
		kinds = append(kinds, kit.Option{Value: k, Label: kit.Lit(k)})
	}
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Lit("Log employer email"), Body: func(ctx context.Context) h.Node {
		return h.Form(jobsPart.Sheet(), h.FormSubmit(busy.Get, add),
			h.P(jobsNote.Sheet(), h.T("This also moves the job on: a receipt to Applied, a recruiter's reply to Screening, an interview to Interviewing, and a rejection closes it. It never moves a job back.")),
			h.Div(jobsFieldGrid.Sheet(),
				f.picker(ctx, "Job", job, true, "", nil),
				kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Kind"), Value: kind, Options: kinds}),
				kit.DateField(ctx, kit.DateFieldOpts{Common: kit.Common{Description: kit.Lit("Today, if left empty.")}, Label: kit.Lit("Received on"), Kind: kit.DateDay, Value: received, Clearable: true, Validate: jobsFullYear}),
				kit.DateField(ctx, kit.DateFieldOpts{Common: kit.Common{Description: kit.Lit("Becomes the job's follow-up date.")}, Label: kit.Lit("Reply promised by"), Kind: kit.DateDay, Value: follow, Clearable: true, Validate: jobsFullYear}),
			),
			kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Description: kit.Lit("Only used to notice the same email a second time.")}, Label: kit.Lit("Subject or message ID"), Required: true, Value: key}),
			h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Log email"), Leading: cue("plus"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), Common: kit.Common{Size: kit.SizeSm}})),
		)
	}})
}

// --- Application logs ---

func (f *jobsFlow) journal(ctx context.Context) h.Node {
	limit := rx.New(jobsFlowFirst)
	sorts := make([]kit.Option, 0, len(jobsFlowSorts))
	for _, s := range jobsFlowSorts {
		sorts = append(sorts, kit.Option{Value: s.id, Label: kit.Lit(s.label)})
	}
	total := func(t *rx.Track) int { return f.data.Get(t).LogCount }
	return h.Div(jobsDetailMain.Sheet(),
		h.Search(jobsFilterBar.Sheet(), h.Aria("label", "Filter application logs"),
			h.Div(jobsFilterQ.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Search application logs"), HideLabel: true, Kind: kit.KindSearch, Clearable: true,
				Placeholder: kit.Lit("Search company, title or log"), Value: f.logQ,
				OnInput: func(string) { // typing waits a moment
					if f.wait != nil {
						f.wait()
					}
					f.wait = rx.After(f.ctx, 300*time.Millisecond, f.search)
				},
			})),
			h.Div(jobsFlowSort.Sheet(), kit.Select(ctx, kit.SelectOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Sort logs by"), HideLabel: true, Value: f.logSort, Options: sorts, OnChange: func(string) { f.search() }})),
		),
		h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
			if f.loading.Get(t) {
				return "Refreshing…"
			}
			return fmt.Sprintf("%s, %d without a log", jobsCount(total(t), "application", "applications"), f.data.Get(t).LogsUnset)
		})),
		h.If(func(t *rx.Track) bool { return total(t) == 0 }, func(ctx context.Context) h.Node {
			return h.Key(f.rev.Get, func(ctx context.Context, _ int) h.Node {
				title, text := "No applications yet", "Once an application is out, write down here what you found out about the job."
				if strings.TrimSpace(f.logQ.Peek()) != "" {
					title, text = "No application matches", "Try fewer words, or the name of the company."
				}
				return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("file"), Title: kit.Lit(title), Text: kit.Lit(text), Bordered: true, Compact: true, HeadingLevel: 2})
			})
		}),
		h.If(func(t *rx.Track) bool { return total(t) > 0 }, func(ctx context.Context) h.Node {
			// As in the bank, a row stays the same row, with its editor open.
			return h.Div(jobsPanel.Sheet(), h.Ul(jobsRecords.Sheet(), h.ForSlice(func(t *rx.Track) []ApplicationLogOut {
				all := f.data.Get(t).Logs
				return all[:min(limit.Get(t), len(all))]
			}, func(l ApplicationLogOut) int64 { return l.JobID }, func(a, b ApplicationLogOut) bool { return a == b },
				func(ctx context.Context, item rx.Read[ApplicationLogOut], _ rx.Read[int]) h.Node {
					return f.entry(ctx, item)
				})))
		}),
		f.more(total, limit, true),
	)
}

func (f *jobsFlow) entry(ctx context.Context, item rx.Read[ApplicationLogOut]) h.Node {
	id := item.Peek().JobID
	e := f.logs[id]
	if e == nil {
		e = &jobsFlowLog{open: rx.New(false), busy: rx.New(false)}
		for _, text := range jobsFlowLogTexts(item.Peek()) {
			e.fields = append(e.fields, newJobsFlowDraft(text))
		}
		f.logs[id] = e
	}
	name := item.Peek().Title + " at " + item.Peek().Company
	linkID := fmt.Sprintf("jobs-flow-log-%d", id)
	changed := func(t *rx.Track) bool {
		return slices.ContainsFunc(e.fields, func(d *jobsFlowDraft) bool { return d.changed(t) })
	}
	save := func() {
		text := make([]string, len(e.fields))
		for i, d := range e.fields {
			text[i] = strings.TrimSpace(d.value.Peek())
		}
		f.save(e.busy, "The log was not saved", func(ctx context.Context) (widgets.Toast, error) {
			_, err := JobsSaveLog.Call(ctx, JobLogIn{JobID: id, CompanySummary: text[0], JobSummary: text[1], FitNotes: text[2], Notes: text[3], Sources: text[4]})
			if err != nil {
				return widgets.Toast{}, err
			}
			for i, d := range e.fields {
				d.stored.Set(text[i])
			}
			// The editor closes over its own button, and the row can move to another
			// place, so the keyboard goes to the row once it is there.
			e.open.Set(false)
			f.after = func() {
				if !jobsIsTypingTarget() {
					jobsFocusByID(linkID)
				}
			}
			return widgets.Toast{Title: kit.Lit("Log saved"), Text: kit.Lit(name)}, nil
		})
	}

	return h.Li(jobsFlowEntry.Sheet(), h.Data("jobs-record", "true"),
		h.Key(item.Get, func(ctx context.Context, l ApplicationLogOut) h.Node {
			facts := []h.Item{jobsKeyFacts.Sheet(), jobsStatusBadge(ctx, l.Status)}
			if l.Missing {
				facts = append(facts, widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Missing log"), Tone: widgets.ToneWarning, Common: kit.Common{Size: kit.SizeSm}}))
			}
			if l.AppliedDate != "" {
				facts = append(facts, h.Span(jobsWhen.Sheet(), h.T("Applied "+jobsDay(l.AppliedDate))))
			} else {
				facts = append(facts, h.Span(jobsWhen.Sheet(), h.T("No applied date")))
			}
			if l.UpdatedAt != "" {
				facts = append(facts, h.Span(jobsWhen.Sheet(), h.T("Log updated "+jobsDay(l.UpdatedAt[:min(len(l.UpdatedAt), 10)]))))
			}
			previews := []h.Item{jobsFlowPreviews.Sheet()}
			for i, text := range jobsFlowLogTexts(l) {
				if text = strings.TrimSpace(text); text != "" {
					previews = append(previews, h.Div(h.H3(jobsSubTitle.Sheet(), h.T(jobsFlowFields[i])), h.P(jobsFlowClamp.Sheet(), h.T(text))))
				}
			}
			return h.Div(jobsPart.Sheet(),
				h.Div(
					router.Link(fmt.Sprintf("/jobs/%d?tab=timeline", id), jobsTableTitle.Sheet(), h.ID(linkID), h.T(l.Title)),
					h.Span(jobsNote.Sheet(), h.T(l.Company)),
				),
				h.Div(facts...),
				h.WhenItem(len(previews) > 1, h.Div(previews...)),
			)
		}),
		kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{Size: kit.SizeSm}, Quiet: true, State: e.open, Mount: kit.DisclosureLazyOnce,
			Summary: kit.Fn(func(t *rx.Track) string {
				text := "Edit log"
				if item.Get(t).Missing {
					text = "Write log"
				}
				if changed(t) {
					text += ", not saved yet"
				}
				return text
			}),
			Body: func(ctx context.Context) h.Node {
				field := func(i int) h.Node {
					return kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{AriaLabel: kit.Lit(jobsFlowFields[i] + ": " + name)}, Label: kit.Lit(jobsFlowFields[i]), Multiline: true, Rows: 3, AutoGrow: true, Value: e.fields[i].value})
				}
				return h.Form(jobsPart.Sheet(), h.FormSubmit(e.busy.Get, save),
					h.Div(jobsSplit2.Sheet(), field(0), field(1), field(2), field(3)),
					field(4),
					h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save log"), Leading: cue("check"), Type: kit.TypeSubmit, Variant: kit.Secondary, Busy: e.busy.Get, BusyLabel: kit.Lit("Saving…"),
						Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Save log: " + name), Disabled: func(t *rx.Track) bool { return !changed(t) }}})),
				)
			},
		}),
	)
}

func JobsWorkflowPage(ctx context.Context, rc *router.Context, data rx.Read[JobsWorkflowOut]) h.Node {
	in := jobsFlowFromRC(rc)
	today, clock := jobsTodayClock()
	f := &jobsFlow{
		ctx: ctx, rc: rc, data: rx.NewEqual(JobsWorkflowOut{}, func(a, b JobsWorkflowOut) bool { return false }), rev: rx.New(0),
		view: rx.New(jobsFlowViews[0]), mail: rx.New(in.MailKind), logQ: rx.New(in.LogQuery), logSort: rx.New(in.LogSort), loading: rx.New(false), today: today,
		drawer: rx.New(false), jobID: rx.New(int64(0)),
		toaster:  widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
		bankShow: rx.New(""), answers: map[int64]*jobsFlowDraft{}, logs: map[int64]*jobsFlowLog{}, known: map[int64]LinkedJobOut{},
	}
	f.take(data.Peek())
	if rc != nil && slices.Contains(jobsFlowViews, rc.PeekQuery("view")) {
		f.view.Set(rc.PeekQuery("view"))
	}

	jobsLeaveGuard(ctx, rc, f.unsaved)

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Application workflow", Crumb: "Workflow"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-flow-title"), clock,
			f.toaster.Node(ctx),
			jobsDetailDrawer(ctx, f.drawer, f.jobID, f.toaster, f.reload),
			jobsSubnavBar(ctx, "workflow"),
			h.H1(jobsTitle.Sheet(), h.ID("jobs-flow-title"), h.T("Application workflow")),
			widgets.Tabs(ctx, widgets.TabsOpts{
				// Kept mounted for the reason in JobsListPage, and so that a half-written
				// answer survives a look at another tab.
				KeepMounted: true,
				Label:       kit.Lit("Workflow"), Value: f.view, Variant: widgets.TabLine, OnChange: func(string) { f.sync() },
				Tabs: []widgets.Tab{
					{ID: "readiness", Label: kit.Lit("Readiness"), Leading: cue("check-circle"), Body: f.readiness},
					{ID: "answers", Leading: cue("chat"), Body: f.bank, Label: kit.Fn(func(t *rx.Track) string {
						if n := f.unanswered(t); n > 0 {
							return fmt.Sprintf("Answers bank (%d open)", n)
						}
						return "Answers bank"
					})},
					{ID: "mail", Label: kit.Lit("Employer mail"), Leading: cue("mail"), Body: f.inbox},
					{ID: "logs", Label: kit.Lit("Application logs"), Leading: cue("file"), Body: f.journal},
				},
			}),
		)
	})
}
