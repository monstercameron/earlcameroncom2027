package ui

import (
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

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Today is what the job search asks for now: interviews to arrange or attend,
// application windows that close, and follow-ups that are due. The server
// decides what belongs on it; this page only groups, answers and puts off.

var (
	// A row's text and its buttons: side by side, and on a phone the buttons
	// below, across the whole width.
	jobsTodayRow  = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md); padding-block: var(--fw-space-sm); border-block-start: var(--fw-border-width) solid var(--fw-border); min-inline-size: 0"), css.Media(jobsNarrow, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	jobsTodayText = typedSheet(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.15rem; min-inline-size: 0; overflow-wrap: anywhere"))
	jobsTodayLine = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.1rem 0.8rem; min-inline-size: 0; font-size: var(--fw-text-sm); line-height: 1.5; color: var(--fw-fg-soft); font-variant-numeric: lining-nums"))
	// The four answers stay on one line, also on a phone.
	jobsTodayActs = typedSheet(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-2xs)"), css.Media(jobsNarrow, css.Decls("column-gap: 0")))
	jobsTodayGo   = typedSheet(css.Decls("color: var(--fw-fg); text-underline-offset: 0.2em; padding-block: 0.15rem"), ds.FocusRing)
	// What is done or waits stays readable, but no longer calls.
	jobsTodayQuiet = typedSheet(css.Decls("display: block; font-weight: 500; line-height: 1.3; color: var(--fw-fg-soft); text-decoration: none; overflow-wrap: anywhere"), css.Hover(css.Decls("text-decoration: underline; text-underline-offset: 0.2em")), ds.FocusRing)
)

// jobsTodaySections are the kinds of work, the most pressing first.
var jobsTodaySections = []struct{ kind, chip, title, note, none string }{
	{"invite", "Invites", "Interview invites", "They want to talk. Agree on a time, then add the interview to the job.", "No invite is waiting for a time."},
	{"interview", "Interviews", "Upcoming and unlogged interviews", "The next seven days, and past ones without an outcome.", "No interview in the next seven days, and none to write up."},
	{"deadline", "Deadlines", "Application deadlines", "Jobs you have not applied to yet, closing within seven days.", "No application window closes within seven days."},
	{"follow", "Follow-ups", "Follow-ups due", "Your own reminders, and the replies employers promised.", "Nobody is due a follow-up."},
}

func jobsTodayAll(rc *router.Context) bool { return rc != nil && rc.PeekQuery("all") != "" }

// jobsTodayKind is the kind of action the address asks for, or "".
func jobsTodayKind(rc *router.Context) string {
	if rc != nil {
		for _, s := range jobsTodaySections {
			if s.kind == rc.PeekQuery("kind") {
				return s.kind
			}
		}
	}
	return ""
}

// jobsTodayFirst is how many actions the page has at first, and how many its
// button adds. jobsTodayMost is as many as one answer can have.
const (
	jobsTodayFirst = 20
	jobsTodayMost  = 500
)

func loadJobsToday(ctx context.Context, rc *router.Context) (JobsTodayOut, error) {
	return JobsToday.Call(ctx, JobsTodayIn{IncludeDone: jobsTodayAll(rc), Kind: jobsTodayKind(rc)})
}

func jobsTodaySettled(it TodayItemOut) bool { return it.Done || it.SnoozedUntil != "" }

// jobsTodayDistance is how many days lie between two dates, of which the first can
// have a time of day.
func jobsTodayDistance(due, today string) (int, bool) {
	d, err := time.Parse(time.DateOnly, due[:min(len(due), 10)])
	now, err2 := time.Parse(time.DateOnly, today)
	if err != nil || err2 != nil {
		return 0, false
	}
	return int(d.Sub(now).Hours() / 24), true
}

// jobsTodayWhen says how far off a date is: "today", "in 3 days", "2 days ago".
func jobsTodayWhen(days int) string {
	switch {
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days == -1:
		return "yesterday"
	case days < 0:
		return jobsDays(-days) + " ago"
	}
	return "in " + jobsDays(days)
}

// jobsTodayTone is red for what is past, amber for the next three days.
func jobsTodayTone(days int) string {
	switch {
	case days < 0:
		return "poor"
	case days <= 3:
		return "fair"
	}
	return "none"
}

// jobsTodayDeadline says when an application window closes. today is "" until the
// page is awake; see jobsTodayClock.
func jobsTodayDeadline(deadline, today string) (tone, text string) {
	days, ok := jobsTodayDistance(deadline, today)
	switch {
	case !ok:
		return "none", "Closes " + jobsDay(deadline)
	case days < 0:
		return "poor", "Closed " + jobsDay(deadline) + ", " + jobsTodayWhen(days)
	}
	return jobsTodayTone(days), "Closes " + jobsDay(deadline) + ", " + jobsTodayWhen(days)
}

// jobsTodayMark says how urgent an open item is.
func jobsTodayMark(it TodayItemOut, today string) (tone, text string) {
	if it.Kind == "invite" { // its date is always today's
		return "poor", "No time agreed yet"
	}
	if it.Kind == "deadline" {
		tone, text = jobsTodayDeadline(it.DueDate, today)
		if it.Summary == "Application deadline passed" {
			tone = "poor"
		}
		return tone, text
	}
	word := "Due "
	if it.Kind == "interview" {
		word = ""
	}
	text = word + jobsDay(it.DueDate)
	days, ok := jobsTodayDistance(it.DueDate, today)
	if !ok {
		return "fair", text
	}
	if days < 0 && it.Kind == "follow" {
		return "poor", text + ", " + jobsDays(-days) + " overdue"
	}
	return jobsTodayTone(days), text + ", " + jobsTodayWhen(days)
}

// jobsTodayClock is today's date for a part of the page, "" until that part is on
// screen. The server's clock can be on another day than the reader's, and HTML
// that differs from what the browser draws would throw the page away.
func jobsTodayClock() (today *rx.Signal[string], start h.Item) {
	today = rx.New("")
	return today, h.OnMount(func(context.Context, *h.ElRef) { today.Set(time.Now().Format(time.DateOnly)) })
}

// jobsTodayLive is a dot with a word that follows the clock.
func jobsTodayLive(today *rx.Signal[string], mark func(today string) (tone, text string)) h.Node {
	return h.Span(jobsSignal.Sheet(), h.Data("jobs-signal", "true"),
		h.BindAttr("data-jobs-tone", func(t *rx.Track) string { tone, _ := mark(today.Get(t)); return tone }),
		h.Text(func(t *rx.Track) string { _, text := mark(today.Get(t)); return text }))
}

// jobsTodayLink is the name of a job. A plain press opens it beside the page; a
// middle press, a long press or "open in new tab" gets its own page.
func jobsTodayLink(look *ds.Lazy, elID string, jobID int64, title string, open func(int64)) h.Node {
	return h.A(look.Sheet(), h.WhenItem(elID != "", h.ID(elID)), h.Href("/jobs/"+strconv.FormatInt(jobID, 10)), h.OnClick(func(e h.Event) {
		if plainClick(e) {
			e.PreventDefault()
			open(jobID)
		}
	}), h.T(title))
}

type jobsTodayBusy struct{ key, action string }

// jobsTodayView is the state of /jobs/today.
type jobsTodayView struct {
	ctx     context.Context
	rc      *router.Context
	data    *rx.Signal[JobsTodayOut]
	rev     *rx.Signal[int]
	all     *rx.Signal[bool] // also the done and the snoozed
	kind    *rx.Signal[string]
	drawn   string // the kind that data was asked for
	busy    *rx.Signal[jobsTodayBusy]
	loading *rx.Signal[bool]
	today   *rx.Signal[string]
	toaster *widgets.Toaster
	drawer  *rx.Signal[bool]
	jobID   *rx.Signal[int64]
	asked   int
}

func (v *jobsTodayView) open(id int64) {
	v.jobID.Set(id)
	v.drawer.Set(true)
}

func (v *jobsTodayView) sync() {
	if v.rc == nil {
		return
	}
	all := ""
	if v.all.Peek() {
		all = "1"
	}
	v.rc.SetQueries(map[string]string{"all": all, "kind": v.kind.Peek()}, router.WithReplace())
}

// reload reads what the page has again, all of it that was loaded. then, if set,
// runs once the new list is there.
func (v *jobsTodayView) reload(then func()) {
	v.ask(JobsTodayIn{Limit: min(jobsTodayMost, max(jobsTodayFirst, len(v.data.Peek().Items)))}, then)
}

// choose reads the start of another list, after the kind or the box changed.
func (v *jobsTodayView) choose() {
	v.sync()
	v.ask(JobsTodayIn{}, nil)
}

// more adds the next actions to the list, and puts the keyboard on the first.
func (v *jobsTodayView) more() {
	had := len(v.data.Peek().Items)
	v.ask(JobsTodayIn{Offset: had}, func() { v.focusRow(had) })
}

// jobsTodayJoin adds the next items to a list. One that is on it already moved
// down since, because another came before it.
func jobsTodayJoin(have, next []TodayItemOut) []TodayItemOut {
	seen := make(map[string]bool, len(have))
	for _, it := range have {
		seen[it.ActionKey] = true
	}
	out := slices.Clone(have)
	for _, it := range next {
		if !seen[it.ActionKey] {
			out = append(out, it)
		}
	}
	return out
}

// ask gets a part of the list. Only the latest answer counts.
func (v *jobsTodayView) ask(in JobsTodayIn, then func()) {
	v.asked++
	mine := v.asked
	in.IncludeDone, in.Kind = v.all.Peek(), v.kind.Peek()
	v.loading.Set(true)
	app.Go(v.ctx, func(ctx context.Context) {
		out, err := JobsToday.Call(ctx, in)
		if mine != v.asked {
			return
		}
		v.loading.Set(false)
		if err != nil {
			jobsFailed(v.toaster, "The list could not be refreshed", err)
			return
		}
		if in.Offset > 0 {
			out.Items = jobsTodayJoin(v.data.Peek().Items, out.Items)
		}
		rx.Batch(ctx, func() {
			v.drawn = in.Kind
			v.data.Set(out)
			v.rev.Update(func(n int) int { return n + 1 })
		})
		if then != nil {
			then()
		}
	})
}

// focusRow puts the keyboard on the row that took the place of an answered one.
// Otherwise it falls back to the top of the page after every answer.
func (v *jobsTodayView) focusRow(at int) {
	n := 0
	for _, s := range v.shown() {
		n += len(s)
	}
	target := "jobs-today-count"
	if n > 0 {
		target = jobsTodayRowID(min(at, n-1))
	}
	rx.After(v.ctx, 50*time.Millisecond, func() {
		if !jobsIsTypingTarget() && !v.drawer.Peek() {
			jobsFocusByID(target)
		}
	})
}

func jobsTodayRowID(at int) string { return "jobs-today-" + strconv.Itoa(at) }

// shown are the items on the page, by section, the open ones first. The server
// sends them in the same order, so that what it sends next goes at the end.
func (v *jobsTodayView) shown() [][]TodayItemOut {
	out := make([][]TodayItemOut, len(jobsTodaySections))
	for i, s := range jobsTodaySections {
		for _, it := range v.data.Peek().Items {
			if it.Kind == s.kind {
				out[i] = append(out[i], it)
			}
		}
		slices.SortStableFunc(out[i], func(a, b TodayItemOut) int {
			switch {
			case jobsTodaySettled(a) == jobsTodaySettled(b):
				return 0
			case jobsTodaySettled(b):
				return -1
			}
			return 1
		})
	}
	return out
}

// act answers an item. at is its row, or -1 when it was not answered from one.
// Every answer can be taken back but the taking back.
func (v *jobsTodayView) act(it TodayItemOut, action, until string, at int, undoable bool) {
	if v.busy.Peek().key != "" {
		return
	}
	v.busy.Set(jobsTodayBusy{it.ActionKey, action})
	app.Go(v.ctx, func(ctx context.Context) {
		_, err := JobsTodayAction.Call(ctx, TodayActionIn{ActionKey: it.ActionKey, Action: action, SnoozeUntil: until})
		v.busy.Set(jobsTodayBusy{})
		if err != nil {
			jobsFailed(v.toaster, "Nothing was changed", err)
			v.reload(nil) // it may have been answered elsewhere
			return
		}
		note := widgets.Toast{
			ID: "today-" + strings.ReplaceAll(it.ActionKey, " ", "-"), Text: kit.Lit(it.Company + ", " + it.Title), Tone: widgets.ToneSuccess, Duration: 10 * time.Second,
			Title: kit.Lit(map[string]string{"done": "Done", "snooze": "Snoozed until " + jobsDay(until), "reopen": "Back on the list"}[action]),
		}
		// Out of sight until it is too late is worth saying aloud.
		if action == "snooze" && it.Kind == "deadline" && until > it.DueDate && it.DueDate >= time.Now().Format(time.DateOnly) {
			note.Title, note.Tone = kit.Lit("Snoozed until "+jobsDay(until)+", after it closes on "+jobsDay(it.DueDate)), widgets.ToneWarning
		}
		if undoable {
			back, backUntil := "reopen", ""
			if action == "reopen" {
				if back = "done"; it.SnoozedUntil != "" {
					back, backUntil = "snooze", it.SnoozedUntil
				}
			}
			note.ActionLabel = kit.Lit("Undo")
			note.OnAction = func() { v.act(it, back, backUntil, -1, false) }
		}
		v.toaster.Show(note)
		v.reload(func() {
			if at >= 0 {
				v.focusRow(at)
			}
		})
	})
}

// button is one answer to an item. The others wait while it is on its way.
func (v *jobsTodayView) button(ctx context.Context, it TodayItemOut, action, label, says string, o kit.ButtonOpts) h.Node {
	o.Label = kit.Lit(label)
	o.Common = kit.Common{
		Size: kit.SizeSm, AriaLabel: kit.Lit(says + ": " + it.Title + " at " + it.Company),
		Disabled: func(t *rx.Track) bool { b := v.busy.Get(t); return b.key == it.ActionKey && b.action != action },
	}
	o.Busy = func(t *rx.Track) bool { return v.busy.Get(t) == jobsTodayBusy{it.ActionKey, action} }
	return kit.Button(ctx, o)
}

func (v *jobsTodayView) answers(ctx context.Context, it TodayItemOut, at int) h.Node {
	name := it.Title + " at " + it.Company
	if jobsTodaySettled(it) {
		return h.Div(jobsInlineRow.Sheet(), v.button(ctx, it, "reopen", "Reopen", "Reopen", kit.ButtonOpts{
			Leading: cue("refresh"), Variant: kit.Secondary, OnClick: func() { v.act(it, "reopen", "", at, true) },
		}))
	}
	snooze := func(days int) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(fmt.Sprintf("Snooze %dd", days)), Variant: kit.Ghost,
			Common: kit.Common{
				Size: kit.SizeSm, AriaLabel: kit.Lit(fmt.Sprintf("Snooze %dd: %s", days, name)),
				Disabled: func(t *rx.Track) bool { return v.busy.Get(t).key == it.ActionKey },
			},
			OnClick: func() { v.act(it, "snooze", time.Now().AddDate(0, 0, days).Format(time.DateOnly), at, true) },
		})
	}
	until := rx.New("")
	return h.Div(jobsTodayActs.Sheet(), h.Role("group"), h.Aria("label", "Answer "+name),
		v.button(ctx, it, "done", "Done", "Done", kit.ButtonOpts{Leading: cue("check"), Variant: kit.Secondary, OnClick: func() { v.act(it, "done", "", at, true) }}),
		snooze(3), snooze(7),
		widgets.Popover(ctx, widgets.PopoverOpts{
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Until… a date you choose, snooze " + name), Disabled: func(t *rx.Track) bool { return v.busy.Get(t).key == it.ActionKey }},
			Label:  kit.Lit("Until…"), Variant: kit.Ghost, Title: kit.Lit("Snooze until"),
			Body: func(ctx context.Context) h.Node {
				return kit.DateField(ctx, kit.DateFieldOpts{
					Label: kit.Lit("Bring it back on"), Kind: kit.DateDay, Value: until,
					Min: time.Now().AddDate(0, 0, 1).Format(time.DateOnly), Error: kit.Lit("Choose a day after today."), Validate: jobsFullYear,
				})
			},
			Actions: []widgets.Action{{ID: "snooze", Label: kit.Lit("Snooze"), Leading: cue("clock"), Disabled: func(t *rx.Track) bool { return until.Get(t) == "" },
				OnClick: func() { v.act(it, "snooze", until.Peek(), at, true) }}},
		}),
	)
}

func (v *jobsTodayView) row(ctx context.Context, it TodayItemOut, at int) h.Node {
	look := jobsTableTitle
	line := []h.Item{jobsTodayLine.Sheet()}
	switch {
	case it.SnoozedUntil != "":
		look = jobsTodayQuiet
		line = append(line, widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Snoozed until " + jobsDay(it.SnoozedUntil)), Common: kit.Common{Size: kit.SizeSm}}))
	case it.Done:
		look = jobsTodayQuiet
		line = append(line, widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Done"), Common: kit.Common{Size: kit.SizeSm}}))
	default:
		line = append(line, jobsTodayLive(v.today, func(today string) (string, string) { return jobsTodayMark(it, today) }))
	}
	line = append(line, h.Span(h.T(it.Summary)), h.WhenItem(it.Detail != "", h.Span(h.T(it.Detail))))
	// Agreeing on a time and writing up an interview both happen on the job's page.
	todo := ""
	if !jobsTodaySettled(it) {
		todo = map[string]string{"invite": "Add the interview", "interview": "Open the interview"}[it.Kind]
	}
	posting := jobsWebURL(it.URL)
	return h.Li(jobsTodayRow.Sheet(), h.Data("jobs-record", "true"),
		h.Div(jobsTodayText.Sheet(), h.Data("jobs-today-text", "true"),
			jobsTodayLink(look, jobsTodayRowID(at), it.JobID, it.Title, v.open),
			h.Div(jobsTodayLine.Sheet(), h.Span(h.T(it.Company)), jobsStatusBadge(ctx, it.Status)),
			h.Div(line...),
			h.WhenItem(todo != "" || posting != "", h.Div(jobsTodayLine.Sheet(),
				h.WhenItem(todo != "", router.Link(fmt.Sprintf("/jobs/%d?tab=timeline", it.JobID), jobsTodayGo.Sheet(), h.Aria("label", todo+": "+it.Title+" at "+it.Company), h.T(todo))),
				h.WhenItem(posting != "", jobsWebLink(ctx, "Open posting", posting, kit.LinkOpts{Common: kit.Common{AriaLabel: kit.Lit("Open posting: " + it.Title + " at " + it.Company)}, Quiet: true, Inherit: true})),
			)),
		),
		v.answers(ctx, it, at),
	)
}

func (v *jobsTodayView) list(ctx context.Context) h.Node {
	d, kind := v.data.Peek(), v.drawn
	out := []h.Item{jobsDetailMain.Sheet()}
	board := widgets.Action{ID: "board", Label: kit.Lit("Go to the board"), Href: "/jobs", Variant: kit.Secondary}
	if d.OpenCount == 0 {
		out = append(out, widgets.EmptyState(ctx, widgets.EmptyOpts{
			Leading: cue("check-circle"), Title: kit.Lit("All caught up for today"), Text: kit.Lit("Interviews and deadlines appear here a week ahead, follow-ups on the day they are due."),
			Bordered: true, HeadingLevel: 2, Actions: []widgets.Action{board},
		}))
	}
	at, any := 0, false
	for i, items := range v.shown() {
		if len(items) == 0 {
			continue
		}
		any = true
		s := jobsTodaySections[i]
		rows := []h.Item{jobsRecords.Sheet()}
		for _, it := range items {
			rows = append(rows, v.row(ctx, it, at))
			at++
		}
		id := "jobs-today-" + s.kind
		out = append(out, h.Section(jobsPanel.Sheet(), h.Aria("labelledby", id),
			h.Div(
				h.H2(jobsPanelTitle.Sheet(), h.ID(id), h.T(s.title), h.Span(jobsKanbanCount.Sheet(), h.T(strconv.Itoa(d.OpenOf[s.kind])), jobsSrText(" open"))),
				h.P(jobsNote.Sheet(), h.T(s.note)),
			),
			h.Ul(rows...),
		))
	}
	if !any && kind != "" && d.OpenCount > 0 {
		for _, s := range jobsTodaySections {
			if s.kind == kind {
				out = append(out, widgets.EmptyState(ctx, widgets.EmptyOpts{
					Leading: cue("check"), Title: kit.Lit(s.none), Bordered: true, Compact: true, HeadingLevel: 2,
					Actions: []widgets.Action{{ID: "all", Label: kit.Lit("Show everything"), Variant: kit.Secondary, OnClick: func() {
						v.kind.Set("")
						v.choose()
					}}},
				}))
			}
		}
	}
	if rest := d.Total - len(d.Items); rest > 0 {
		out = append(out, h.Div(jobsMoreBox.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(fmt.Sprintf("Show %d more", min(jobsTodayFirst, rest))), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm},
			Busy: v.loading.Get, BusyLabel: kit.Lit("Loading…"), OnClick: v.more,
		})))
	}
	return h.Div(out...)
}

func JobsTodayPage(ctx context.Context, rc *router.Context, data rx.Read[JobsTodayOut]) h.Node {
	today, clock := jobsTodayClock()
	v := &jobsTodayView{
		ctx: ctx, rc: rc, data: rx.NewEqual(data.Peek(), func(a, b JobsTodayOut) bool { return false }), rev: rx.New(0),
		all: rx.New(jobsTodayAll(rc)), kind: rx.New(jobsTodayKind(rc)), drawn: jobsTodayKind(rc), busy: rx.New(jobsTodayBusy{}), loading: rx.New(false), today: today,
		drawer: rx.New(false), jobID: rx.New(int64(0)),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Today", Crumb: "Today"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-today-title"), clock,
			v.toaster.Node(ctx),
			jobsDetailDrawer(ctx, v.drawer, v.jobID, v.toaster, func() { v.reload(nil) }),
			jobsSubnavBar(ctx, "today"),
			h.H1(jobsTitle.Sheet(), h.ID("jobs-today-title"), h.T("Today")),
			h.Key(v.rev.Get, func(ctx context.Context, _ int) h.Node {
				d := v.data.Peek()
				invites, interviews := d.OpenOf["invite"], d.OpenOf["interview"]
				return h.Div(jobsKPIStrip.Sheet(),
					jobsFigure("Open actions", strconv.Itoa(d.OpenCount), strconv.Itoa(d.DoneCount)+" completed"),
					jobsFigure("Invites and interviews", strconv.Itoa(invites+interviews), fmt.Sprintf("%d to arrange, %d to attend or write up", invites, interviews)),
					jobsFigure("Deadlines", strconv.Itoa(d.OpenOf["deadline"]), "closing within seven days, or passed"),
					jobsFigure("Follow-ups", strconv.Itoa(d.OpenOf["follow"]), "due now, or promised this week"),
				)
			}),
			h.Div(jobsBetweenRow.Sheet(),
				kit.Segmented(ctx, kit.SegmentedOpts{
					Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Actions shown"), Value: v.kind, Wrap: true, OnChange: func(string) { v.choose() },
					OptionsFn: func(t *rx.Track) []kit.Option {
						d := v.data.Get(t)
						opts := []kit.Option{{Value: "", Label: kit.Lit(fmt.Sprintf("All (%d)", d.OpenCount))}}
						for _, s := range jobsTodaySections {
							opts = append(opts, kit.Option{Value: s.kind, Label: kit.Lit(fmt.Sprintf("%s (%d)", s.chip, d.OpenOf[s.kind]))})
						}
						return opts
					},
				}),
				kit.Checkbox(ctx, kit.CheckboxOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Show done & snoozed"), Checked: v.all, OnChange: func(bool) { v.choose() }}),
			),
			h.Div(jobsCountRow.Sheet(), h.Span(h.ID("jobs-today-count"), h.TabIndex(-1), h.Role("status"), h.Text(func(t *rx.Track) string {
				if v.loading.Get(t) {
					return "Refreshing…"
				}
				d := v.data.Get(t)
				text := jobsCount(d.OpenCount, "open action", "open actions")
				if d.Snoozed > 0 {
					text += fmt.Sprintf(", %d snoozed", d.Snoozed)
				}
				if len(d.Items) < d.Total {
					text += fmt.Sprintf(". The first %d of %d are shown", len(d.Items), d.Total)
				}
				return text
			}))),
			h.Div(jobsDetailMain.Sheet(), h.BindAttr("aria-busy", func(t *rx.Track) string { return jobsBoolAttr(v.loading.Get(t)) }),
				h.Key(v.rev.Get, func(ctx context.Context, _ int) h.Node { return v.list(ctx) }),
			),
		)
	})
}
