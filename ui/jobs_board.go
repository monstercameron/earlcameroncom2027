package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func loadJobsBoard(ctx context.Context, rc *router.Context) (JobsQueryOut, error) {
	in := jobsFilterFromRC(rc, 0)
	in.Stage = "" // here the stage picks a column, it does not filter
	in.StageRows = map[string]int{}
	for _, st := range jobStages {
		in.StageRows[st.ID] = jobsColumnFirst
	}
	return JobsQuery.Call(ctx, in)
}

// jobsColumnFirst is how many cards a column has at first, and jobsColumnMore how
// many its button adds. A column can hold thousands, and nobody reads past the
// first screens of a sorted list, so the rest stay on the server.
const (
	jobsColumnFirst = 20
	jobsColumnMore  = 100
)

// jobsBoard is the state of /jobs: the first jobs of each stage, in six columns.
type jobsBoard struct {
	ctx     context.Context
	data    *rx.Signal[JobsQueryOut]
	filters *jobsFilters
	toaster *widgets.Toaster
	density *rx.Signal[string]
	stage   *rx.Signal[string]         // the one stage a phone shows
	limit   map[string]*rx.Signal[int] // how many cards each column has
	more    *rx.Signal[string]         // the column that waits for more cards
	picked  *rx.Signal[int64]          // the card the keyboard is on, or the drawer is open for
	drawer  *rx.Signal[bool]
	jobID   *rx.Signal[int64]
	newLead *rx.Signal[bool]
	dragged *rx.Signal[int64]
	over    *rx.Signal[string]
	asked   int
}

func jobsCardID(id int64) string { return "job-" + strconv.FormatInt(id, 10) }

// refresh asks for the board again. Only the latest answer counts: a slow one
// must not undo what was filtered or moved since.
func (b *jobsBoard) refresh() { b.ask(nil) }

// ask is refresh, and runs then, if set, once the answer is on the page.
func (b *jobsBoard) ask(then func()) {
	b.asked++
	mine := b.asked
	in := b.filters.in()
	in.StageRows = map[string]int{}
	for id, n := range b.limit {
		in.StageRows[id] = n.Peek()
	}
	app.Go(b.ctx, func(ctx context.Context) {
		res, err := JobsQuery.Call(ctx, in)
		if mine != b.asked {
			return
		}
		b.more.Set("")
		if err != nil {
			jobsFailed(b.toaster, "The board could not be refreshed", err)
			return
		}
		b.data.Set(res)
		if then != nil {
			then()
		}
	})
}

// showMore gets the next cards of a column, and puts the keyboard on the first of
// them: the button it was on moves away, or is gone.
func (b *jobsBoard) showMore(stage string) {
	if b.more.Peek() != "" {
		return
	}
	had, _ := b.column(rx.Untracked(), stage)
	b.more.Set(stage)
	b.limit[stage].Set(len(had) + jobsColumnMore)
	b.ask(func() {
		if cards, _ := b.column(rx.Untracked(), stage); len(cards) > len(had) {
			rx.After(b.ctx, 50*time.Millisecond, func() { jobsFocusByID(jobsCardID(cards[len(had)].ID)) })
		}
	})
}

func (b *jobsBoard) find(id int64) (JobCardOut, bool) {
	for _, j := range b.data.Peek().Jobs {
		if j.ID == id {
			return j, true
		}
	}
	return JobCardOut{}, false
}

// put changes one card at once, before the server has answered.
func (b *jobsBoard) put(card JobCardOut) {
	b.asked++ // an answer that is on its way is older than this
	b.more.Set("")
	d := b.data.Peek()
	d.Jobs, d.StageCounts = slices.Clone(d.Jobs), maps.Clone(d.StageCounts)
	for i, old := range d.Jobs {
		if old.ID != card.ID {
			continue
		}
		if old.Stage != card.Stage && d.StageCounts != nil {
			d.StageCounts[old.Stage]--
			d.StageCounts[card.Stage]++
		}
		d.Jobs[i] = card
	}
	b.data.Set(d)
}

// move gives a job another stage or an exact status. The toast can take it back,
// with the dates the move filled in.
func (b *jobsBoard) move(id int64, target string) {
	before, ok := b.find(id)
	if !ok || before.Stage == target || before.Status == target {
		return
	}
	status := target
	for _, st := range jobStages {
		if st.ID == target {
			status = st.DefaultStatus
		}
	}
	after := before
	after.Status, after.Stage = status, jobsStageOf(status).ID
	b.put(after)
	app.Go(b.ctx, func(ctx context.Context) {
		if _, err := JobsMoveStage.Call(ctx, JobMoveIn{JobID: id, Target: target}); err != nil {
			b.put(before)
			jobsFailed(b.toaster, "The job was not moved", err)
			return
		}
		b.toaster.Show(widgets.Toast{
			ID: "jobs-move", Title: kit.Lit("Moved to " + status), Text: kit.Lit(before.Company + ", " + before.Title), Tone: widgets.ToneSuccess,
			ActionLabel: kit.Lit("Undo"), OnAction: func() { b.restore(before) },
		})
		b.refresh()
	})
}

func (b *jobsBoard) restore(card JobCardOut) {
	b.put(card)
	app.Go(b.ctx, func(ctx context.Context) {
		if _, err := JobsUpdate.Call(ctx, JobUpdateIn{JobID: card.ID, Status: &card.Status, AppliedDate: &card.AppliedDate, FollowUpDate: &card.FollowUpDate}); err != nil {
			jobsFailed(b.toaster, "The move was not undone", err)
		}
		b.refresh()
	})
}

func (b *jobsBoard) open(id int64) {
	b.picked.Set(id)
	b.jobID.Set(id)
	b.drawer.Set(true)
}

// column are the cards of a stage that are here, and how many jobs it has.
func (b *jobsBoard) column(t *rx.Track, stage string) (cards []JobCardOut, total int) {
	d := b.data.Get(t)
	for _, j := range d.Jobs {
		if j.Stage == stage {
			cards = append(cards, j)
		}
	}
	total = max(len(cards), d.StageCounts[stage])
	if n := b.limit[stage].Get(t); n < len(cards) {
		cards = cards[:n]
	}
	return cards, total
}

// step goes to the next or the previous card, down one column and then the next.
func (b *jobsBoard) step(by int) {
	var order []JobCardOut
	at := -1
	for _, st := range jobStages {
		cards, _ := b.column(rx.Untracked(), st.ID)
		for _, j := range cards {
			if j.ID == b.picked.Peek() {
				at = len(order)
			}
			order = append(order, j)
		}
	}
	if len(order) == 0 {
		return
	}
	next := order[min(len(order)-1, max(0, at+by))]
	b.picked.Set(next.ID)
	b.stage.Set(next.Stage)
	if b.drawer.Peek() {
		b.jobID.Set(next.ID)
		return
	}
	jobsFocusByID(jobsCardID(next.ID))
}

func (b *jobsBoard) key(e h.Event) {
	if e.IsComposing() || e.CtrlKey() || e.MetaKey() || e.AltKey() || b.newLead.Peek() {
		return
	}
	if jobsIsTypingTarget() {
		if e.Key() == "Escape" && !b.drawer.Peek() {
			jobsBlur()
		}
		return
	}
	if jobsFocusIn(jobsOwnLetters) {
		return
	}
	switch e.Key() {
	case "j", "J":
		b.step(1)
	case "k", "K":
		b.step(-1)
	case "/", "n", "N":
		if b.drawer.Peek() {
			return
		}
		e.PreventDefault()
		if e.Key() == "/" {
			jobsFocusByID(jobsSearchID)
		} else {
			b.newLead.Set(true)
		}
	}
}

// jobsCardSame says whether two answers draw the same card.
func jobsCardSame(a, b JobCardOut) bool {
	return a.ID == b.ID && a.UpdatedAt == b.UpdatedAt && a.Status == b.Status && a.Stage == b.Stage && a.Priority == b.Priority &&
		a.HasScore == b.HasScore && a.Score == b.Score && a.FollowUpDate == b.FollowUpDate && a.FollowUpInDays == b.FollowUpInDays &&
		a.AppliedDate == b.AppliedDate && a.Deadline == b.Deadline && a.DeadlineInDays == b.DeadlineInDays && a.NextAction == b.NextAction && a.PostingState == b.PostingState && a.SalaryDisplay == b.SalaryDisplay &&
		a.HasTailoredResume == b.HasTailoredResume && a.NextInterviewAt == b.NextInterviewAt && a.Title == b.Title && a.Company == b.Company &&
		jobsWork(a) == jobsWork(b) && jobsMissing(a) == jobsMissing(b)
}

// mover is the way to change a card's stage without dragging it.
func (b *jobsBoard) mover(ctx context.Context, j JobCardOut) h.Node {
	entry := func(id, label string, here bool) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Lit(label), Radio: true, Checked: rx.Const(here), OnSelect: func() { b.move(j.ID, id) }}
	}
	entries := []widgets.MenuEntry{{ID: "stages", Label: kit.Lit("Move to"), Heading: true}}
	for _, st := range jobStages[:5] {
		entries = append(entries, entry(st.ID, st.Label, j.Stage == st.ID))
	}
	entries = append(entries, widgets.MenuEntry{ID: "line", Separator: true})
	for _, st := range []string{"Offer", "Accepted", "Rejected", "Withdrawn", "Closed"} {
		entries = append(entries, entry(st, st, j.Status == st))
	}
	return widgets.Menu(ctx, widgets.MenuOpts{
		Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Move " + j.Title + " at " + j.Company)},
		Label:  kit.Lit("Move"), Leading: cue("sliders"), IconOnly: true, NoCaret: true, Variant: kit.Ghost, Items: entries,
	})
}

func (b *jobsBoard) card(ctx context.Context, item rx.Read[JobCardOut]) h.Node {
	id := item.Peek().ID
	return h.Article(jobsCard.Sheet(), h.Data("jobs-card", "true"), h.Attr("draggable", "true"),
		h.BindAttr("data-selected", func(t *rx.Track) string { return jobsBoolAttr(b.drawer.Get(t) && b.jobID.Get(t) == id) }),
		h.BindAttr("data-dragging", func(t *rx.Track) string { return jobsBoolAttr(b.dragged.Get(t) == id) }),
		h.On("dragstart", func(e h.Event) {
			jobsDragDataTransfer(e, strconv.FormatInt(id, 10))
			b.dragged.Set(id)
		}),
		h.On("dragend", func(h.Event) {
			b.dragged.Set(0)
			b.over.Set("")
		}),
		// The title is a link to the job's page, for a new tab or a copied
		// address. A plain click anywhere on the card opens the drawer.
		h.OnClick(func(e h.Event) {
			if plainClick(e) {
				e.PreventDefault()
				b.open(id)
			}
		}),
		h.Key(func(t *rx.Track) string {
			// The item only changes when the card would look different.
			j := item.Get(t)
			return fmt.Sprint(j.UpdatedAt, j.Status, j.Priority, j.Score, j.FollowUpDate, j.AppliedDate, j.Deadline, j.DeadlineInDays, j.NextAction, j.PostingState, j.HasTailoredResume, j.NextInterviewAt, j.Title)
		}, func(ctx context.Context, _ string) h.Node { return b.face(ctx, item.Peek()) }),
	)
}

func (b *jobsBoard) face(ctx context.Context, j JobCardOut) h.Node {
	facts := []h.Item{jobsCardLine.Sheet(), h.Data("jobs-detail", "true")}
	for _, f := range []string{j.SalaryDisplay, jobsWork(j)} {
		if f != "" {
			facts = append(facts, h.Span(h.T(f)))
		}
	}
	flags := []h.Item{jobsCardFlags.Sheet()}
	// The column already says the stage; only another status is news.
	if st := jobsStageOf(j.Status); j.Status != st.DefaultStatus && j.Status != "" {
		flags = append(flags, h.Strong(h.T(j.Status)))
	}
	// A date weeks away is no news on a card. What closes soon goes first.
	if tone, text := jobsDeadlineMark(j); tone != "none" && text != "" {
		flags = append(flags, jobsSignalNode(tone, text))
	}
	for _, n := range jobsSignals(j) {
		flags = append(flags, n)
	}
	if j.HasTailoredResume && j.Stage == "preparing" {
		flags = append(flags, h.Span(h.T("Résumé ready")))
	}
	missing := jobsMissing(j)
	return h.Fragment(
		h.Div(jobsCardTop.Sheet(), h.Span(jobsCardCompany.Sheet(), h.T(j.Company)), jobsFitMark(j)),
		h.H3(jobsCardTitle.Sheet(), h.A(jobsCardLink.Sheet(), h.ID(jobsCardID(j.ID)), h.Href("/jobs/"+strconv.FormatInt(j.ID, 10)), h.Attr("draggable", "false"), h.T(j.Title))),
		h.WhenItem(len(facts) > 2, h.Div(facts...)),
		h.WhenItem(missing != "", h.P(jobsCardNext.Sheet(), h.Data("jobs-detail", "true"), h.T(missing))),
		h.WhenItem(j.NextAction != "", h.P(jobsCardNext.Sheet(), h.Data("jobs-detail", "true"), h.T("Next: "+j.NextAction))),
		h.Div(jobsCardFoot.Sheet(), h.Div(flags...),
			h.Div(h.OnClick(func(e h.Event) { e.StopPropagation() }), b.mover(ctx, j))),
	)
}

func (b *jobsBoard) col(ctx context.Context, st jobStageInfo) h.Node {
	total := func(t *rx.Track) int { _, n := b.column(t, st.ID); return n }
	rest := func(t *rx.Track) int { cards, n := b.column(t, st.ID); return n - len(cards) }
	return h.Section(jobsKanbanCol.Sheet(), h.Data("jobs-col", "true"), h.Data("jobs-stage", st.ID), h.Aria("labelledby", "jobs-col-"+st.ID),
		h.BindAttr("data-here", func(t *rx.Track) string { return jobsBoolAttr(b.stage.Get(t) == st.ID) }),
		h.BindAttr("data-drop-over", func(t *rx.Track) string { return jobsBoolAttr(b.over.Get(t) == st.ID) }),
		// The mark moves with the pointer and goes when the drag ends. Clearing it
		// on dragleave would make it flicker over every card inside.
		h.On("dragover", func(e h.Event) {
			if b.dragged.Peek() == 0 {
				return
			}
			e.PreventDefault()
			if b.over.Peek() != st.ID {
				b.over.Set(st.ID)
			}
		}),
		h.On("drop", func(e h.Event) {
			e.PreventDefault()
			id := b.dragged.Peek()
			b.over.Set("")
			b.dragged.Set(0)
			if id > 0 {
				b.move(id, st.ID)
			}
		}),
		h.H2(jobsKanbanHead.Sheet(), h.ID("jobs-col-"+st.ID), h.Span(h.T(st.Label)),
			h.Span(jobsKanbanCount.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(total(t)) }))),
		// It scrolls, so the keyboard must be able to reach it.
		h.Div(jobsKanbanCards.Sheet(), h.TabIndex(-1),
			h.WithContext(ctx, h.ForSlice(func(t *rx.Track) []JobCardOut { cards, _ := b.column(t, st.ID); return cards },
				func(j JobCardOut) int64 { return j.ID }, jobsCardSame,
				func(ctx context.Context, item rx.Read[JobCardOut], _ rx.Read[int]) h.Node { return b.card(ctx, item) })),
			h.If(func(t *rx.Track) bool { return total(t) == 0 }, func(ctx context.Context) h.Node {
				return h.P(jobsEmptyCol.Sheet(), h.Text(func(t *rx.Track) string {
					if b.filters.active(t) > 0 {
						return "No match in this stage"
					}
					return "No jobs in this stage"
				}))
			}),
			h.If(func(t *rx.Track) bool { return rest(t) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(jobsMoreBox.Sheet(), kit.Button(ctx, kit.ButtonOpts{
					Label:   kit.Fn(func(t *rx.Track) string { return fmt.Sprintf("Show %d more", min(jobsColumnMore, rest(t))) }),
					Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { b.showMore(st.ID) },
					Busy: func(t *rx.Track) bool { return b.more.Get(t) == st.ID }, BusyLabel: kit.Lit("Loading…"),
				}))
			}),
		),
	)
}

func JobsBoardPage(ctx context.Context, rc *router.Context, data rx.Read[JobsQueryOut]) h.Node {
	b := &jobsBoard{
		ctx: ctx, data: rx.NewEqual(data.Peek(), func(a, b JobsQueryOut) bool { return false }), filters: newJobsFilters(rc),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
		density: rx.New("detailed"), stage: rx.New("leads"), limit: map[string]*rx.Signal[int]{}, more: rx.New(""),
		picked: rx.New(int64(0)), drawer: rx.New(false), jobID: rx.New(int64(0)), newLead: rx.New(false),
		dragged: rx.New(int64(0)), over: rx.New(""),
	}
	for _, st := range jobStages {
		b.limit[st.ID] = rx.New(jobsColumnFirst)
	}
	if rc != nil {
		if rc.PeekQuery("density") == "compact" {
			b.density.Set("compact")
		}
		for _, st := range jobStages {
			if rc.PeekQuery("stage") == st.ID {
				b.stage.Set(st.ID)
			}
		}
	}
	f := b.filters
	f.stage.Set("") // here the stage picks a column, it does not filter
	f.changed = func() {
		// Other jobs: each column starts from its top again.
		for _, n := range b.limit {
			n.Set(jobsColumnFirst)
		}
		b.refresh()
	}
	f.own = func() map[string]string {
		own := map[string]string{"density": "", "stage": ""}
		if b.density.Peek() == "compact" {
			own["density"] = "compact"
		}
		if b.stage.Peek() != "leads" {
			own["stage"] = b.stage.Peek()
		}
		return own
	}
	stat := func(pick func(JobsStatsOut) int) rx.Getter[int] {
		return func(t *rx.Track) int { return pick(b.data.Get(t).Stats) }
	}
	is := func(s *rx.Signal[string], v string) rx.Getter[bool] {
		return func(t *rx.Track) bool { return s.Get(t) == v }
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Jobs", Actions: jobsNewLead(b.newLead)}, func(ctx context.Context) h.Node {
		b.ctx = ctx
		stages := []h.Item{jobsStages.Sheet(), h.Role("group"), h.Aria("label", "Stage shown")}
		cols := []h.Item{jobsKanbanGrid.Sheet()}
		for _, st := range jobStages {
			stages = append(stages, h.Button(jobsStagePick.Sheet(), h.Type("button"), h.Data("jobs-stage", st.ID),
				h.BindAttr("aria-pressed", func(t *rx.Track) string { return jobsBoolAttr(b.stage.Get(t) == st.ID) }),
				h.OnClick(func(h.Event) {
					b.stage.Set(st.ID)
					f.sync()
				}),
				h.Span(h.T(st.Label)),
				h.Span(jobsKanbanCount.Sheet(), h.Text(func(t *rx.Track) string { _, n := b.column(t, st.ID); return strconv.Itoa(n) }))))
			cols = append(cols, b.col(ctx, st))
		}
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-board-title"), h.OnDocument("keydown", b.key),
			b.toaster.Node(ctx),
			jobsNewLeadDialog(ctx, b.newLead, func(id int64) {
				b.toaster.Show(widgets.Toast{Title: kit.Lit("Lead saved"), Tone: widgets.ToneSuccess})
				b.refresh()
				rx.After(ctx, 50*time.Millisecond, func() { b.open(id) })
			}),
			jobsDetailDrawer(ctx, b.drawer, b.jobID, b.toaster, b.refresh),
			jobsSubnavBar(ctx, "board"),
			h.Div(jobsHead.Sheet(),
				h.H1(jobsTitle.Sheet(), h.ID("jobs-board-title"), h.T("Job board")),
				h.Div(jobsFacts.Sheet(),
					jobsFactText(stat(func(s JobsStatsOut) int { return s.ActivePipeline }), "in progress"),
					jobsFactToggle(stat(func(s JobsStatsOut) int { return s.OverdueFollowUps }), "overdue", is(f.follow, "overdue"), func() { f.toggle(f.follow, "overdue") }),
					jobsFactToggle(stat(func(s JobsStatsOut) int { return s.DueThisWeek }), "due this week", is(f.follow, "week"), func() { f.toggle(f.follow, "week") }),
					jobsFactLink("/jobs/today", stat(func(s JobsStatsOut) int { return s.TodayOpen }), "to do today"),
					jobsFactLink("/jobs/triage", stat(func(s JobsStatsOut) int { return s.UnreviewedLeads }), "to triage"),
				),
			),
			f.bar(ctx, false,
				f.choice(ctx, "Sort by", f.sort, []kit.Option{
					{Value: "score", Label: kit.Lit("Best fit first")},
					{Value: "followup", Label: kit.Lit("Follow-up first")},
					{Value: "salary", Label: kit.Lit("Highest pay first")},
					{Value: "priority", Label: kit.Lit("Priority first")},
					{Value: "posted", Label: kit.Lit("Newest posting first")},
					{Value: "updated", Label: kit.Lit("Last changed first")},
				}),
				kit.Segmented(ctx, kit.SegmentedOpts{
					Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Card size"), Value: b.density, OnChange: func(string) { f.sync() },
					Options: []kit.Option{{Value: "detailed", Label: kit.Lit("Detailed")}, {Value: "compact", Label: kit.Lit("Compact")}},
				}),
			),
			h.Div(jobsCountRow.Sheet(),
				h.Span(h.Role("status"), h.Text(func(t *rx.Track) string {
					n := b.data.Get(t).Total
					if f.active(t) > 0 {
						return jobsCount(n, "job matches", "jobs match")
					}
					return jobsCount(n, "job", "jobs")
				})),
				h.Div(jobsShortcutHint.Sheet(),
					jobsKeyHint(ctx, "next and previous", "J", "K"), jobsKeyHint(ctx, "open", "Enter"), jobsKeyHint(ctx, "search", "/"),
					jobsKeyHint(ctx, "new lead", "N"), jobsKeyHint(ctx, "close", "Esc")),
			),
			h.Div(stages...),
			h.Div(jobsKanbanScroll.Sheet(), h.BindAttr("data-jobs-density", b.density.Get), h.Div(cols...)),
		)
	})
}
