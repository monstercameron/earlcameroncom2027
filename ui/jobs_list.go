package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

type jobsListBundle struct {
	Query     JobsQueryOut    `json:"query"`
	Workbench JobWorkbenchOut `json:"workbench"`
}

// jobsListSize is how many jobs a page of the list has.
const jobsListSize = 25

func loadJobsList(ctx context.Context, rc *router.Context) (jobsListBundle, error) {
	in := jobsFilterFromRC(rc, jobsListSize)
	in.Direction = jobsListDir(in.Direction != "asc")
	if rc != nil {
		in.Page, _ = strconv.Atoi(rc.PeekQuery("page"))
	}
	q, err := JobsQuery.Call(ctx, in)
	if err != nil {
		return jobsListBundle{}, err
	}
	wb, err := JobsWorkbench.Call(ctx, struct{}{})
	if err != nil {
		return jobsListBundle{}, err
	}
	return jobsListBundle{Query: q, Workbench: wb}, nil
}

// jobsListDir is the direction the table's header shows, in the server's words.
// Always said: without one, the server picks what suits the column.
func jobsListDir(descending bool) string {
	if descending {
		return "desc"
	}
	return "asc"
}

// jobsListRows is a row for every job that matches, in the server's order. The
// table counts, pages and selects by them. Only those in cards are filled; the
// others have their ID alone until their page is opened.
func jobsListRows(ids []int64, cards map[int64]JobCardOut) []JobCardOut {
	out := make([]JobCardOut, len(ids))
	for i, id := range ids {
		if card, ok := cards[id]; ok {
			out[i] = card
		} else {
			out[i].ID = id
		}
	}
	return out
}

// jobsListWaits says whether a row is still only an ID. Every job has a stage.
func jobsListWaits(r JobCardOut) bool { return r.Stage == "" }

// jobsListColumns are the columns of the table. Their IDs are the sort keys in
// the address, which the server knows too: it does the sorting, since most rows
// are not here.
func jobsListColumns(open func(int64)) []widgets.Column[JobCardOut] {
	dash := func(v string) h.Node {
		if v == "" {
			return h.Span(jobsNote.Sheet(), h.Data("jobs-blank", "true"), h.T("–"))
		}
		return h.Span(h.T(v))
	}
	cols := []widgets.Column[JobCardOut]{
		{
			ID: "company", Title: kit.Lit("Job"), RowHeader: true, Sortable: true, MinWidth: widgets.ColumnWidthStandard,
			Value: func(r JobCardOut) string { return r.Company + " " + r.Title },
			Cell: func(ctx context.Context, r JobCardOut) h.Node {
				return h.Div(
					h.A(jobsTableTitle.Sheet(), h.Href("/jobs/"+strconv.FormatInt(r.ID, 10)), h.OnClick(func(e h.Event) {
						e.StopPropagation()
						if plainClick(e) {
							e.PreventDefault()
							open(r.ID)
						}
					}), h.T(r.Title)),
					h.Span(jobsNote.Sheet(), h.T(r.Company)),
				)
			},
		},
		{
			ID: "score", Title: kit.Lit("Fit"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return strconv.Itoa(r.Score) },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return jobsFitMark(r) },
		},
		{
			ID: "status", Title: kit.Lit("Stage"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.Status },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return jobsStatusBadge(ctx, r.Status) },
		},
		{
			ID: "followup", Title: kit.Lit("Follow-up"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.FollowUpDate },
			Cell: func(ctx context.Context, r JobCardOut) h.Node {
				if tone, text := jobsFollowUp(r); text != "" {
					return jobsSignalNode(tone, strings.TrimPrefix(text, "Follow up "))
				}
				return dash("")
			},
		},
		{
			ID: "applied", Title: kit.Lit("Applied"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.AppliedDate },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(jobsDay(r.AppliedDate)) },
		},
		{
			ID: "salary", Title: kit.Lit("Pay"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.SalaryDisplay },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(r.SalaryDisplay) },
		},
		{
			ID: "work", Title: kit.Lit("Work type"), Sortable: true,
			Value: jobsWork,
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(jobsWork(r)) },
		},
		{
			ID: "priority", Title: kit.Lit("Priority"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.Priority },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(r.Priority) },
		},
	}
	for i := range cols {
		cell, first := cols[i].Cell, i == 0
		cols[i].Less = func(a, b JobCardOut) int { return 0 } // the table sorts stably, so this keeps the server's order
		cols[i].Cell = func(ctx context.Context, r JobCardOut) h.Node {
			switch {
			case !jobsListWaits(r):
				return cell(ctx, r)
			case first:
				return h.Span(jobsNote.Sheet(), h.T("Loading…"))
			}
			return dash("")
		}
	}
	return cols
}

// jobsBulkUndo is what takes back a change to several jobs at once. Moves and
// follow-ups are not here: they fill in dates, which go back job by job.
func jobsBulkUndo(act string, before []JobCardOut) ([]JobBulkIn, bool) {
	var out []JobBulkIn
	put := func(id int64, action, value string) {
		for i := range out {
			if out[i].Value == value {
				out[i].IDs = append(out[i].IDs, id)
				return
			}
		}
		out = append(out, JobBulkIn{IDs: []int64{id}, Action: action, Value: value})
	}
	for _, j := range before {
		switch act {
		case "dismiss", "restore":
			// What already was so before stays so.
			if j.Dismissed != (act == "dismiss") {
				put(j.ID, map[string]string{"dismiss": "restore", "restore": "dismiss"}[act], "")
			}
		case "priority":
			put(j.ID, act, j.Priority)
		default:
			return nil, false
		}
	}
	return out, true
}

func JobsListPage(ctx context.Context, rc *router.Context, data rx.Read[jobsListBundle]) h.Node {
	first := data.Peek()
	cards := map[int64]JobCardOut{} // what has been loaded since the list last changed
	keep := func(q JobsQueryOut) []JobCardOut {
		for _, j := range q.Jobs {
			cards[j.ID] = j
		}
		return jobsListRows(q.IDs, cards)
	}
	rows, loading := rx.NewEqual(keep(first.Query), func(a, b []JobCardOut) bool { return false }), rx.New(false)
	wb := rx.NewEqual(first.Workbench, func(a, b JobWorkbenchOut) bool { return false })
	view := rx.New("table")
	page := rx.New(max(1, first.Query.Page))
	f := newJobsFilters(rc)
	sort := rx.New(widgets.TableSortState{Column: f.sort.Peek(), Descending: f.dir.Peek() != "asc"})
	if rc != nil {
		if v := rc.PeekQuery("view"); v == "searches" || v == "research" {
			view.Set(v)
		}
	}
	selected, bar := kit.NewList(), rx.New(false)
	drawerOpen, drawerJobID, newLead := rx.New(false), rx.New(int64(0)), rx.New(false)
	toaster := widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd})
	rx.WatchSync(ctx, func(t *rx.Track) { bar.Set(len(selected.Get(t)) > 0) })

	f.own = func() map[string]string {
		own := map[string]string{"view": "", "page": ""}
		if v := view.Peek(); v != "table" {
			own["view"] = v
		}
		if n := page.Peek(); n > 1 {
			own["page"] = strconv.Itoa(n)
		}
		return own
	}
	asked := 0
	// load gets one page. The table goes there once it is here, so that a new
	// filter doesn't pass through a page of rows that are still empty.
	var load func(at int)
	load = func(at int) {
		asked++
		mine := asked
		in := f.in()
		in.Direction, in.Page, in.PageSize = jobsListDir(f.dir.Peek() != "asc"), at, jobsListSize
		loading.Set(true)
		app.Go(ctx, func(ctx context.Context) {
			res, err := JobsQuery.Call(ctx, in)
			if mine != asked {
				return
			}
			loading.Set(false)
			if err != nil {
				toaster.Show(widgets.Toast{ID: "jobs-list-load", Title: kit.Lit("The list could not be loaded"), Text: kit.Lit(messageOf(err)), Tone: widgets.ToneDanger,
					ActionLabel: kit.Lit("Try again"), OnAction: func() { load(at) }})
				return
			}
			rx.Batch(ctx, func() {
				rows.Set(keep(res))
				if page.Peek() != res.Page {
					page.Set(res.Page)
					f.sync()
				}
			})
		})
	}
	// refresh is for when jobs have changed: what other pages had is old.
	refresh := func() {
		clear(cards)
		load(page.Peek())
	}
	f.changed = func() {
		// What is selected must be what is seen, or a bulk action would reach
		// jobs that a filter has hidden.
		selected.Set(nil)
		clear(cards)
		load(1)
	}
	open := func(id int64) {
		drawerJobID.Set(id)
		drawerOpen.Set(true)
	}

	bulk := func(action string, keys []string) {
		act, val, _ := strings.Cut(action, ":")
		var ids []int64
		for _, k := range keys {
			if id, err := strconv.ParseInt(k, 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return
		}
		app.Go(ctx, func(ctx context.Context) {
			res, err := JobsBulk.Call(ctx, JobBulkIn{IDs: ids, Action: act, Value: val})
			if err != nil {
				jobsFailed(toaster, "Not every job was changed", err)
				refresh()
				return
			}
			selected.Set(nil)
			refresh()
			done := map[string]string{"dismiss": "dismissed", "restore": "restored"}[act]
			toaster.Show(widgets.Toast{
				ID: "jobs-bulk", Title: kit.Lit(jobsCount(res.Changed, "job", "jobs") + " " + firstNonEmptyUI(done, "changed")), Tone: widgets.ToneSuccess, Duration: 10 * time.Second,
				ActionLabel: kit.Lit("Undo"),
				OnAction: func() {
					app.Go(ctx, func(ctx context.Context) {
						var err error
						if calls, ok := jobsBulkUndo(act, res.Before); ok {
							for _, c := range calls {
								if _, e := JobsBulk.Call(ctx, c); e != nil {
									err = e
								}
							}
						} else {
							for _, r := range res.Before {
								if _, e := JobsUpdate.Call(ctx, JobUpdateIn{JobID: r.ID, Status: &r.Status, AppliedDate: &r.AppliedDate, FollowUpDate: &r.FollowUpDate}); e != nil {
									err = e
								}
							}
						}
						if err != nil {
							jobsFailed(toaster, "Not every change was undone", err)
						}
						refresh()
					})
				},
			})
		})
	}

	keys := h.OnDocument("keydown", func(e h.Event) {
		if e.IsComposing() || e.CtrlKey() || e.MetaKey() || e.AltKey() || newLead.Peek() || drawerOpen.Peek() {
			return
		}
		if jobsIsTypingTarget() {
			if e.Key() == "Escape" {
				jobsBlur()
			}
			return
		}
		switch e.Key() {
		case "/":
			if view.Peek() == "table" {
				e.PreventDefault()
				jobsFocusByID(jobsSearchID)
			}
		case "n", "N":
			e.PreventDefault()
			newLead.Set(true)
		}
	})

	table := func(ctx context.Context) h.Node {
		menu := func(id, label, icon string, items ...widgets.MenuEntry) widgets.SelectionAction {
			return widgets.SelectionAction{Action: widgets.Action{ID: id, Label: kit.Lit(label), Variant: kit.Secondary}, Children: items}
		}
		var stages []widgets.MenuEntry
		for _, st := range allJobStatuses {
			stages = append(stages, widgets.MenuEntry{ID: "stage:" + st, Label: kit.Lit(st)})
		}
		return h.Div(jobsDetailMain.Sheet(),
			f.bar(ctx, true, kit.Checkbox(ctx, kit.CheckboxOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Show dismissed"), Checked: f.dismissed, OnChange: func(bool) { f.apply() }})),
			h.Div(jobsCountRow.Sheet(),
				h.Span(h.Role("status"), h.Text(func(t *rx.Track) string {
					if n := len(rows.Get(t)); f.active(t) > 0 {
						return jobsCount(n, "job matches", "jobs match")
					} else {
						return jobsCount(n, "job", "jobs")
					}
				})),
				h.Div(jobsShortcutHint.Sheet(), jobsKeyHint(ctx, "search", "/"), jobsKeyHint(ctx, "new lead", "N")),
			),
			widgets.SelectionBar(ctx, widgets.SelectionBarOpts{
				Label: kit.Lit("Change the selected jobs"), Selected: selected, Open: bar, Fixed: true,
				All: func(t *rx.Track) []string {
					var out []string
					for _, r := range rows.Get(t) {
						out = append(out, strconv.FormatInt(r.ID, 10))
					}
					return out
				},
				Commands: []widgets.SelectionAction{
					menu("stage", "Move to", "sliders", stages...),
					menu("followup", "Follow up", "calendar",
						widgets.MenuEntry{ID: "followup:3", Label: kit.Lit("In 3 days")}, widgets.MenuEntry{ID: "followup:7", Label: kit.Lit("In a week")},
						widgets.MenuEntry{ID: "followup:14", Label: kit.Lit("In 2 weeks")}, widgets.MenuEntry{ID: "followup:", Label: kit.Lit("Remove the date")}),
					menu("priority", "Priority", "tag",
						widgets.MenuEntry{ID: "priority:High", Label: kit.Lit("High")}, widgets.MenuEntry{ID: "priority:Medium", Label: kit.Lit("Medium")},
						widgets.MenuEntry{ID: "priority:Low", Label: kit.Lit("Low")}, widgets.MenuEntry{ID: "priority:", Label: kit.Lit("Not set")}),
					{Action: widgets.Action{ID: "dismiss", Label: kit.Lit("Dismiss"), Variant: kit.Ghost, Leading: cue("close")}},
					{Action: widgets.Action{ID: "restore", Label: kit.Lit("Restore"), Variant: kit.Ghost, Leading: cue("refresh")}},
				},
				OnAction: bulk,
			}),
			// A table without rows puts role="status" on the only cell it has, which
			// leaves its row without one for a screen reader.
			h.IfElse(func(t *rx.Track) bool { return len(rows.Get(t)) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(h.Data("jobs-list", "true"), h.BindAttr("aria-busy", func(t *rx.Track) string { return jobsBoolAttr(loading.Get(t)) }), widgets.Table(ctx, widgets.TableOpts[JobCardOut]{
					Common:  kit.Common{AriaLabel: kit.Lit("Jobs")},
					Columns: jobsListColumns(open), Rows: rows, Key: func(r JobCardOut) string { return strconv.FormatInt(r.ID, 10) },
					Selection: widgets.SelectMultiple, Selected: selected, PageSize: jobsListSize, Page: page, Sort: sort,
					Dense: true, Ruled: true, Stack: true,
					OnSort: func(col string, desc bool) {
						f.sort.Set(firstNonEmptyUI(col, "score")) // a third press takes the sorting off
						f.dir.Set("asc")
						if desc || col == "" {
							f.dir.Set("")
						}
						f.sync()
						refresh()
					},
					OnPage: func(at int) {
						f.sync()
						load(at)
					},
					OnRowClick: func(r JobCardOut) { open(r.ID) },
				}))
			}, func(ctx context.Context) h.Node {
				return h.IfElse(func(t *rx.Track) bool { return f.active(t) > 0 }, func(ctx context.Context) h.Node {
					return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("search"), Title: kit.Lit("No job matches these filters"), Bordered: true, Compact: true, HeadingLevel: 2,
						Actions: []widgets.Action{{ID: "clear", Label: kit.Lit("Show every job"), Variant: kit.Secondary, OnClick: f.clear}}})
				}, func(ctx context.Context) h.Node {
					return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("folder"), Title: kit.Lit("No jobs yet"), Text: kit.Lit("Save a posting as a lead, or watch an employer's job board for new ones."), Bordered: true, Compact: true, HeadingLevel: 2,
						Actions: []widgets.Action{{ID: "new", Label: kit.Lit("Add a lead"), Leading: cue("plus"), Variant: kit.Secondary, OnClick: func() { newLead.Set(true) }}}})
				})
			}),
		)
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Jobs list", Crumb: "List", Actions: jobsNewLead(newLead)}, func(ctx context.Context) h.Node {
		bench := &jobsWorkbench{ctx: ctx, data: wb, toaster: toaster, tracked: refresh}
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-list-title"), keys,
			toaster.Node(ctx),
			jobsNewLeadDialog(ctx, newLead, func(id int64) {
				refresh()
				rx.After(ctx, 50*time.Millisecond, func() { open(id) })
			}),
			jobsDetailDrawer(ctx, drawerOpen, drawerJobID, toaster, refresh),
			jobsSubnavBar(ctx, "list"),
			h.H1(jobsTitle.Sheet(), h.ID("jobs-list-title"), h.T("Jobs list")),
			widgets.Tabs(ctx, widgets.TabsOpts{
				// A panel that is not kept fades in again when the page wakes up:
				// https://github.com/monstercameron/GoWebFrameWidgets/issues/350
				KeepMounted: true,
				Label:       kit.Lit("Lists"), Value: view, Variant: widgets.TabLine, OnChange: func(string) { f.sync() },
				Tabs: []widgets.Tab{
					{ID: "table", Label: kit.Lit("All jobs"), Leading: cue("menu"), Body: table},
					{ID: "searches", Label: kit.Lit("Employer searches"), Leading: cue("search"), Body: bench.searches},
					{ID: "research", Label: kit.Lit("Research queue"), Leading: cue("folder"), Body: bench.research},
				},
			}),
		)
	})
}

// --- Employer searches and the research queue ---

type jobsWorkbench struct {
	ctx     context.Context
	data    *rx.Signal[JobWorkbenchOut]
	toaster *widgets.Toaster
	tracked func() // after a listing became a job
	open    map[int64]*rx.Signal[bool]
}

// editing says whether the form of a search is open. It outlives the row, which
// is drawn again when another search was checked.
func (w *jobsWorkbench) editing(id int64) *rx.Signal[bool] {
	if w.open == nil {
		w.open = map[int64]*rx.Signal[bool]{}
	}
	if w.open[id] == nil {
		w.open[id] = rx.New(false)
	}
	return w.open[id]
}

// jobsSearchFilters says in words what a search looks for.
func jobsSearchFilters(s EmployerSearchOut) string {
	what := []string{"any title"}
	if words := strings.Join(strings.FieldsFunc(s.Keywords, func(r rune) bool { return r == ',' }), " or "); strings.TrimSpace(words) != "" {
		what[0] = strings.Join(strings.Fields(words), " ")
	}
	if s.Levels != "" {
		what = append(what, jobsLevels(s.Levels))
	}
	if s.Remote {
		what = append(what, "remote only")
	}
	if s.Location != "" {
		what = append(what, "in "+s.Location)
	}
	if s.Days > 0 {
		what = append(what, "posted within "+jobsDays(s.Days))
	}
	return strings.Join(what, ", ")
}

// call runs one change, says when it failed, and reads the workbench again.
func (w *jobsWorkbench) call(failed string, busy *rx.Signal[bool], fn func(context.Context) (string, error)) {
	if busy != nil {
		if busy.Peek() {
			return
		}
		busy.Set(true)
	}
	app.Go(w.ctx, func(ctx context.Context) {
		done, err := fn(ctx)
		if busy != nil {
			busy.Set(false)
		}
		if err != nil {
			jobsFailed(w.toaster, failed, err)
		} else if done != "" {
			w.toaster.Show(widgets.Toast{Title: kit.Lit(done), Tone: widgets.ToneSuccess})
		}
		if fresh, err := JobsWorkbench.Call(ctx, struct{}{}); err == nil {
			w.data.Set(fresh)
		}
	})
}

// jobsLevels names the levels of a search, stored as digits: "23" is levels 2
// and 3.
func jobsLevels(v string) string {
	d := strings.Split(v, "")
	switch len(d) {
	case 0:
		return ""
	case 1:
		return "level " + d[0]
	}
	return "levels " + strings.Join(d[:len(d)-1], ", ") + " and " + d[len(d)-1]
}

// jobsLevelOptions are the levels a board's titles can be told apart by; see
// listingLevel in the jobs package. Only a number in the title counts, as in
// Engineer II or L3: "Senior" and "Staff" are words for the title field. All
// that can be stored is here, so a search made over MCP shows its own levels.
var jobsLevelOptions = []kit.Option{
	{Value: "", Label: kit.Lit("Any level")},
	{Value: "1", Label: kit.Lit("Level 1 only (I, L1)")}, {Value: "2", Label: kit.Lit("Level 2 only (II, L2)")}, {Value: "3", Label: kit.Lit("Level 3 only (III, L3)")},
	{Value: "12", Label: kit.Lit("Levels 1 and 2 (I or II)")}, {Value: "23", Label: kit.Lit("Levels 2 and 3 (II or III)")},
	{Value: "13", Label: kit.Lit("Levels 1 and 3 (I or III)")}, {Value: "123", Label: kit.Lit("Levels 1 to 3 (I, II or III)")},
}

// searchForm adds a search, or changes the one it is given. done runs once it is
// saved.
func (w *jobsWorkbench) searchForm(ctx context.Context, old EmployerSearchOut, done func()) h.Node {
	name, company, board, words, place := rx.New(old.Name), rx.New(old.Company), rx.New(old.BoardURL), rx.New(old.Keywords), rx.New(old.Location)
	levels, days, remote, busy := rx.New(old.Levels), rx.New(strconv.Itoa(old.Days)), rx.New(old.Remote), rx.New(false)
	save := func() {
		n, err := strconv.Atoi(firstNonEmptyUI(days.Peek(), "0"))
		if err != nil || n < 0 || n > 365 {
			w.toaster.Show(widgets.Toast{Title: kit.Lit("The search was not saved"), Text: kit.Lit("Enter an age from 0 to 365 days."), Tone: widgets.ToneDanger})
			return
		}
		w.call("The search was not saved", busy, func(ctx context.Context) (string, error) {
			id, err := JobsSearchSave.Call(ctx, EmployerSearchIn{
				ID: old.ID, Name: firstNonEmptyUI(name.Peek(), company.Peek()), Company: company.Peek(), BoardURL: board.Peek(),
				Keywords: words.Peek(), Location: place.Peek(), Levels: levels.Peek(), Remote: remote.Peek(), Days: n,
			})
			if err != nil {
				return "", err
			}
			if old.ID == 0 {
				for _, s := range []*rx.Signal[string]{name, company, board, words} {
					s.Set("")
				}
			}
			if done != nil {
				done()
			}
			if _, err := JobsSearchCheck.Call(ctx, id); err != nil {
				return "Search saved. Its first check failed", nil
			}
			return "Search saved and checked", nil
		})
	}
	button := kit.ButtonOpts{Label: kit.Lit("Add search"), Leading: cue("plus"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Checking the board…"), Common: kit.Common{Size: kit.SizeSm}}
	label := "Add a search"
	if old.ID > 0 {
		label = "Change " + old.Name
		button.Label, button.Leading = kit.Lit("Save changes"), cue("check")
	}
	return h.Form(jobsPart.Sheet(), h.FormSubmit(busy.Get, save), h.Aria("label", label),
		h.Div(jobsFieldGrid.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Company"), Required: true, Value: company}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Board address"), Required: true, Kind: kit.KindURL, InputMode: "url", Placeholder: kit.Lit("https://boards.greenhouse.io/company"), Value: board}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Words in the title"), Placeholder: kit.Lit("Go, backend, platform"), Value: words}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Location"), Placeholder: kit.Lit("United States"), Value: place}),
			kit.Select(ctx, kit.SelectOpts{Common: kit.Common{Description: kit.Lit("Goes by the number in the title: Engineer II, L2 and P2 are level 2. With a level chosen, titles without a number are left out, Senior and Staff too.")}, Label: kit.Lit("Seniority"), Value: levels, Options: jobsLevelOptions}),
			kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Description: kit.Lit("Up to 365. 0 shows postings of any age.")}, Label: kit.Lit("Posted within how many days"), Kind: kit.KindNumber, InputMode: "numeric", Value: days}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name for this search"), Placeholder: kit.Lit("The company, if left empty"), Value: name}),
		),
		h.Div(jobsBetweenRow.Sheet(),
			kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Remote jobs only"), Checked: remote}),
			h.Div(jobsInlineRow.Sheet(),
				h.WhenItem(old.ID > 0, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Cancel"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: done})),
				kit.Button(ctx, button),
			),
		),
	)
}

func (w *jobsWorkbench) searches(ctx context.Context) h.Node {
	return h.Div(jobsDetailMain.Sheet(),
		h.Div(jobsPanel.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T("Watch an employer's job board")),
			h.P(jobsNote.Sheet(), h.T("Works with Greenhouse and Ashby boards. New postings that match appear below, ready to save as a lead.")),
			w.searchForm(ctx, EmployerSearchOut{Remote: true, Days: 14}, nil),
		),
		h.Key(func(t *rx.Track) string { return fmt.Sprint(w.data.Get(t).Searches) }, func(ctx context.Context, _ string) h.Node {
			all := w.data.Peek().Searches
			if len(all) == 0 {
				return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("search"), Title: kit.Lit("No searches yet"), Text: kit.Lit("Add the board of a company you would like to work for."), Compact: true, HeadingLevel: 2})
			}
			items := []h.Item{jobsDetailMain.Sheet()}
			for _, s := range all {
				items = append(items, w.search(ctx, s))
			}
			return h.Div(items...)
		}),
	)
}

func (w *jobsWorkbench) search(ctx context.Context, s EmployerSearchOut) h.Node {
	busy := rx.New(false)
	editing := w.editing(s.ID)
	about := jobsCount(len(s.Matches), "match", "matches") + ", last checked " + firstNonEmptyUI(jobsDay(s.LastChecked), "never")
	head := h.Div(jobsBetweenRow.Sheet(),
		h.Div(jobsRecordT.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T(s.Name)),
			h.P(jobsNote.Sheet(), h.T(about)),
			h.P(jobsNote.Sheet(), h.T("Looks for "+jobsSearchFilters(s))),
			h.WhenItem(s.BoardURL != "", h.P(jobsNote.Sheet(), jobsWebLink(ctx, strings.TrimPrefix(s.BoardURL, "https://"), s.BoardURL, kit.LinkOpts{Quiet: true, Inherit: true}))),
		),
		h.Div(jobsInlineRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Check now"), Leading: cue("refresh"), Variant: kit.Secondary, Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Check now: " + s.Name)}, OnClick: func() {
				w.call("The board could not be checked", busy, func(ctx context.Context) (string, error) {
					n, err := JobsSearchCheck.Call(ctx, s.ID)
					return jobsCount(n, "posting", "postings") + " read", err
				})
			}}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Leading: cue("edit"), Variant: kit.Ghost, Expanded: editing.Get, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Edit " + s.Name)}, OnClick: func() { editing.Update(func(v bool) bool { return !v }) }}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), Variant: kit.Ghost, ConfirmLabel: kit.Lit("Delete this search?"), Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete " + s.Name)}, OnClick: func() {
				w.call("The search was not deleted", busy, func(ctx context.Context) (string, error) {
					_, err := JobsSearchDelete.Call(ctx, s.ID)
					return "Search deleted", err
				})
			}}),
		),
	)
	items := []h.Item{jobsPanel.Sheet(), head, h.If(editing.Get, func(ctx context.Context) h.Node {
		return w.searchForm(ctx, s, func() { editing.Set(false) })
	})}
	if s.LastError != "" {
		items = append(items, widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Title: kit.Lit("The last check failed"), Text: kit.Lit(s.LastError)}))
	}
	if len(s.Matches) > 0 {
		list := []h.Item{jobsRecords.Sheet()}
		for _, m := range s.Matches {
			where := []string{}
			for _, p := range []string{m.Location, jobsLevels(m.Level), jobsDay(m.Published)} {
				if p != "" {
					where = append(where, p)
				}
			}
			var act h.Node
			if m.JobID > 0 {
				act = kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("Saved, open it"), Href: fmt.Sprintf("/jobs/%d", m.JobID)})
			} else {
				act = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save as lead"), Leading: cue("plus"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Save as lead: " + m.Title)}, OnClick: func() {
					w.call("The posting was not saved", busy, func(ctx context.Context) (string, error) {
						_, err := JobsSearchTrack.Call(ctx, SearchTrackIn{SearchID: s.ID, ListingID: m.ID})
						if err == nil {
							w.tracked()
						}
						return "Lead saved", err
					})
				}})
			}
			list = append(list, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"),
				h.Div(jobsRecordT.Sheet(), jobsWebLink(ctx, m.Title, m.URL, kit.LinkOpts{}), h.P(jobsNote.Sheet(), h.T(strings.Join(where, ", ")))),
				act))
		}
		items = append(items, h.Ul(list...))
	}
	return h.Div(items...)
}

func (w *jobsWorkbench) research(ctx context.Context) h.Node {
	batch, targets, busy := rx.New(""), rx.New(""), rx.New(false)
	tasks := rx.NewEqual(w.data.Peek().Tasks, func(a, b []ResearchTaskOut) bool { return false })
	rx.WatchSync(ctx, func(t *rx.Track) { tasks.Set(w.data.Get(t).Tasks) })
	return h.Div(jobsDetailMain.Sheet(),
		h.Div(jobsPanel.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T("Queue pages to research")),
			h.P(jobsNote.Sheet(), h.T("An assistant connected over MCP takes these one at a time and reports back which leads it found.")),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name of the batch"), Value: batch}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Addresses, one on each line"), Multiline: true, Rows: 4, Placeholder: kit.Lit("https://"), Value: targets}),
			h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add to queue"), Leading: cue("plus"), Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
				w.call("Nothing was queued", busy, func(ctx context.Context) (string, error) {
					n, err := JobsResearchEnqueue.Call(ctx, ResearchEnqueueIn{Batch: batch.Peek(), Targets: strings.Fields(targets.Peek())})
					if err == nil {
						targets.Set("")
					}
					return jobsCount(n, "page", "pages") + " queued", err
				})
			}})),
		),
		h.IfElse(func(t *rx.Track) bool { return len(tasks.Get(t)) > 0 }, func(ctx context.Context) h.Node { return w.queue(ctx, tasks) }, func(ctx context.Context) h.Node {
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Leading: cue("folder"), Title: kit.Lit("The queue is empty"), Text: kit.Lit("Pages you add above wait here until an assistant takes them."), Bordered: true, Compact: true, HeadingLevel: 2})
		}),
	)
}

func (w *jobsWorkbench) queue(ctx context.Context, tasks *rx.Signal[[]ResearchTaskOut]) h.Node {
	tones := map[string]widgets.Tone{"Checked": widgets.ToneSuccess, "Claimed": widgets.ToneWarning}
	return widgets.Table(ctx, widgets.TableOpts[ResearchTaskOut]{
		Common: kit.Common{AriaLabel: kit.Lit("Research queue")}, Rows: tasks, Key: func(r ResearchTaskOut) string { return strconv.FormatInt(r.ID, 10) },
		// Not Ruled: a ruled table that stacks on a phone leaves out the names of
		// its columns, and this one has values that say nothing without them.
		Dense: true, Stack: true, PageSize: jobsPages(len(w.data.Peek().Tasks), 25),
		Columns: []widgets.Column[ResearchTaskOut]{
			{ID: "target", Title: kit.Lit("Page"), RowHeader: true, Value: func(r ResearchTaskOut) string { return r.Target }, Cell: func(ctx context.Context, r ResearchTaskOut) h.Node {
				return h.Div(jobsRecordT.Sheet(), jobsWebLink(ctx, strings.TrimPrefix(r.Target, "https://"), r.Target, kit.LinkOpts{}))
			}},
			{ID: "state", Title: kit.Lit("State"), NoWrap: true, Sortable: true, Value: func(r ResearchTaskOut) string { return r.State }, Cell: func(ctx context.Context, r ResearchTaskOut) h.Node {
				return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(r.State), Tone: tones[r.State], Common: kit.Common{Size: kit.SizeSm}})
			}},
			{ID: "batch", Title: kit.Lit("Batch"), Sortable: true, Value: func(r ResearchTaskOut) string { return r.Batch }},
			{ID: "owner", Title: kit.Lit("Taken by"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Owner, "–") }},
			{ID: "leads", Title: kit.Lit("Leads"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Leads, "–") }},
			{ID: "summary", Title: kit.Lit("Report"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Summary, "–") }},
		},
	})
}
