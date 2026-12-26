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

func loadJobsList(ctx context.Context, rc *router.Context) (jobsListBundle, error) {
	q, err := JobsQuery.Call(ctx, jobsFilterFromRC(rc, 0))
	if err != nil {
		return jobsListBundle{}, err
	}
	wb, err := JobsWorkbench.Call(ctx, struct{}{})
	if err != nil {
		return jobsListBundle{}, err
	}
	return jobsListBundle{Query: q, Workbench: wb}, nil
}

// jobsPriorityRank puts High before Low, and jobs without a priority last.
func jobsPriorityRank(p string) int {
	if i := slices.Index([]string{"High", "Medium", "Low"}, p); i >= 0 {
		return i
	}
	return 3
}

// jobsBlankLast compares two values of which either can be missing. A job
// without a date or a salary belongs at the end, whichever way it is sorted.
func jobsBlankLast[T cmp.Ordered](a, b T, descending bool) int {
	var none T
	switch {
	case a == b:
		return 0
	case a == none || b == none:
		last := 1
		if b == none {
			last = -1
		}
		if descending {
			last = -last
		}
		return last
	}
	return cmp.Compare(a, b)
}

// jobsListColumns are the columns of the table. Their IDs are the sort keys in
// the address.
func jobsListColumns(sort *rx.Signal[widgets.TableSortState], open func(int64)) []widgets.Column[JobCardOut] {
	down := func() bool { return sort.Peek().Descending }
	dash := func(v string) h.Node {
		if v == "" {
			return h.Span(jobsNote.Sheet(), h.Data("jobs-blank", "true"), h.T("–"))
		}
		return h.Span(h.T(v))
	}
	return []widgets.Column[JobCardOut]{
		{
			ID: "company", Title: kit.Lit("Job"), RowHeader: true, Sortable: true, MinWidth: widgets.ColumnWidthStandard,
			Value: func(r JobCardOut) string { return r.Company + " " + r.Title },
			Less: func(a, b JobCardOut) int {
				return strings.Compare(strings.ToLower(a.Company+a.Title), strings.ToLower(b.Company+b.Title))
			},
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
			Less:  func(a, b JobCardOut) int { return a.Score - b.Score },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return jobsFitMark(r) },
		},
		{
			ID: "status", Title: kit.Lit("Stage"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.Status },
			Less: func(a, b JobCardOut) int {
				return slices.Index(allJobStatuses, a.Status) - slices.Index(allJobStatuses, b.Status)
			},
			Cell: func(ctx context.Context, r JobCardOut) h.Node { return jobsStatusBadge(ctx, r.Status) },
		},
		{
			ID: "followup", Title: kit.Lit("Follow-up"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.FollowUpDate },
			Less: func(a, b JobCardOut) int {
				// Closed jobs keep their date but nobody has to follow them up.
				due := func(j JobCardOut) string {
					if j.FollowUpState == "" {
						return ""
					}
					return j.FollowUpDate
				}
				return jobsBlankLast(due(a), due(b), down())
			},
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
			Less:  func(a, b JobCardOut) int { return jobsBlankLast(a.AppliedDate, b.AppliedDate, down()) },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(jobsDay(r.AppliedDate)) },
		},
		{
			ID: "salary", Title: kit.Lit("Pay"), Sortable: true, NoWrap: true,
			Value: func(r JobCardOut) string { return r.SalaryDisplay },
			Less:  func(a, b JobCardOut) int { return jobsBlankLast(a.PayAnnual, b.PayAnnual, down()) },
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
			Less:  func(a, b JobCardOut) int { return jobsPriorityRank(a.Priority) - jobsPriorityRank(b.Priority) },
			Cell:  func(ctx context.Context, r JobCardOut) h.Node { return dash(r.Priority) },
		},
	}
}

func JobsListPage(ctx context.Context, rc *router.Context, data rx.Read[jobsListBundle]) h.Node {
	first := data.Peek()
	rows := rx.NewEqual(first.Query.Jobs, func(a, b []JobCardOut) bool { return false })
	wb := rx.NewEqual(first.Workbench, func(a, b JobWorkbenchOut) bool { return false })
	view := rx.New("table")
	page := rx.New(1)
	f := newJobsFilters(rc)
	sort := rx.New(widgets.TableSortState{Column: f.sort.Peek(), Descending: f.dir.Peek() != "asc"})
	if rc != nil {
		if v := rc.PeekQuery("view"); v == "searches" || v == "research" {
			view.Set(v)
		}
		if n, _ := strconv.Atoi(rc.PeekQuery("page")); n > 1 {
			page.Set(n)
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
	refresh := func() {
		asked++
		mine := asked
		in := f.in()
		in.Sort, in.Direction = "", "" // the table sorts
		app.Go(ctx, func(ctx context.Context) {
			res, err := JobsQuery.Call(ctx, in)
			if mine != asked {
				return
			}
			if err != nil {
				jobsFailed(toaster, "The list could not be refreshed", err)
				return
			}
			rows.Set(res.Jobs)
		})
	}
	f.changed = func() {
		// What is selected must be what is seen, or a bulk action would reach
		// jobs that a filter has hidden.
		selected.Set(nil)
		if page.Peek() != 1 {
			page.Set(1)
			f.sync()
		}
		refresh()
	}
	open := func(id int64) {
		drawerJobID.Set(id)
		drawerOpen.Set(true)
	}

	bulk := func(action string, keys []string) {
		act, val, _ := strings.Cut(action, ":")
		var ids []int64
		var before []JobCardOut
		for _, r := range rows.Peek() {
			if slices.Contains(keys, strconv.FormatInt(r.ID, 10)) {
				ids, before = append(ids, r.ID), append(before, r)
			}
		}
		if len(ids) == 0 {
			return
		}
		app.Go(ctx, func(ctx context.Context) {
			n, err := JobsBulk.Call(ctx, JobBulkIn{IDs: ids, Action: act, Value: val})
			if err != nil {
				jobsFailed(toaster, "Not every job was changed", err)
				refresh()
				return
			}
			selected.Set(nil)
			refresh()
			done := map[string]string{"dismiss": "dismissed", "restore": "restored"}[act]
			toaster.Show(widgets.Toast{
				ID: "jobs-bulk", Title: kit.Lit(jobsCount(n, "job", "jobs") + " " + firstNonEmptyUI(done, "changed")), Tone: widgets.ToneSuccess, Duration: 10 * time.Second,
				ActionLabel: kit.Lit("Undo"),
				OnAction: func() {
					app.Go(ctx, func(ctx context.Context) {
						var err error
						switch act {
						case "dismiss":
							_, err = JobsBulk.Call(ctx, JobBulkIn{IDs: ids, Action: "restore"})
						case "restore":
							_, err = JobsBulk.Call(ctx, JobBulkIn{IDs: ids, Action: "dismiss"})
						default:
							for _, r := range before {
								if _, e := JobsUpdate.Call(ctx, JobUpdateIn{JobID: r.ID, Status: &r.Status, Priority: &r.Priority, AppliedDate: &r.AppliedDate, FollowUpDate: &r.FollowUpDate}); e != nil {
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
			h.Div(h.Data("jobs-list", "true"), widgets.Table(ctx, widgets.TableOpts[JobCardOut]{
				Common:  kit.Common{AriaLabel: kit.Lit("Jobs")},
				Columns: jobsListColumns(sort, open), Rows: rows, Key: func(r JobCardOut) string { return strconv.FormatInt(r.ID, 10) },
				Selection: widgets.SelectMultiple, Selected: selected, PageSize: 25, Page: page, Sort: sort,
				Dense: true, Ruled: true, Stack: true, Empty: kit.Lit("No job matches these filters."),
				OnSort: func(col string, desc bool) {
					f.sort.Set(col)
					f.dir.Set("asc")
					if desc {
						f.dir.Set("")
					}
					f.sync()
				},
				OnPage:     func(int) { f.sync() },
				OnRowClick: func(r JobCardOut) { open(r.ID) },
			})),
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

func (w *jobsWorkbench) searches(ctx context.Context) h.Node {
	name, company, board, words, place, days := rx.New(""), rx.New(""), rx.New(""), rx.New(""), rx.New(""), rx.New("14")
	remote, busy := rx.New(true), rx.New(false)
	add := func() {
		n, _ := strconv.Atoi(days.Peek())
		w.call("The search was not added", busy, func(ctx context.Context) (string, error) {
			id, err := JobsSearchSave.Call(ctx, EmployerSearchIn{
				Name: firstNonEmptyUI(name.Peek(), company.Peek()), Company: company.Peek(), BoardURL: board.Peek(),
				Keywords: words.Peek(), Location: place.Peek(), Remote: remote.Peek(), Days: n,
			})
			if err != nil {
				return "", err
			}
			for _, s := range []*rx.Signal[string]{name, company, board, words} {
				s.Set("")
			}
			if _, err := JobsSearchCheck.Call(ctx, id); err != nil {
				return "Search added. Its first check failed", nil
			}
			return "Search added and checked", nil
		})
	}
	return h.Div(jobsDetailMain.Sheet(),
		h.Div(jobsPanel.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T("Watch an employer's job board")),
			h.P(jobsNote.Sheet(), h.T("Works with Greenhouse and Ashby boards. New postings that match appear below, ready to save as a lead.")),
			h.Form(jobsPart.Sheet(), h.FormSubmit(busy.Get, add),
				h.Div(jobsFieldGrid.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Company"), Required: true, Value: company}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Board address"), Required: true, Kind: kit.KindURL, Placeholder: kit.Lit("https://boards.greenhouse.io/company"), Value: board}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Words in the title"), Placeholder: kit.Lit("Go, backend, platform"), Value: words}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Location"), Placeholder: kit.Lit("United States"), Value: place}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Posted in the last days"), Kind: kit.KindNumber, InputMode: "numeric", Value: days}),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name for this search"), Placeholder: kit.Lit("The company, if left empty"), Value: name}),
				),
				h.Div(jobsBetweenRow.Sheet(),
					kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Remote jobs only"), Checked: remote}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add search"), Leading: cue("plus"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit("Checking the board…"), Common: kit.Common{Size: kit.SizeSm}}),
				),
			),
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
	head := h.Div(jobsBetweenRow.Sheet(),
		h.Div(
			h.H2(jobsPanelTitle.Sheet(), h.T(s.Name)),
			h.P(jobsNote.Sheet(), h.T(strings.Join([]string{jobsCount(len(s.Matches), "match", "matches"), "last checked " + firstNonEmptyUI(jobsDay(s.LastChecked), "never")}, ", "))),
		),
		h.Div(jobsInlineRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Check now"), Leading: cue("refresh"), Variant: kit.Secondary, Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Check " + s.Name + " now")}, OnClick: func() {
				w.call("The board could not be checked", busy, func(ctx context.Context) (string, error) {
					n, err := JobsSearchCheck.Call(ctx, s.ID)
					return jobsCount(n, "posting", "postings") + " read", err
				})
			}}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), Variant: kit.Ghost, ConfirmLabel: kit.Lit("Delete this search?"), Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete " + s.Name)}, OnClick: func() {
				w.call("The search was not deleted", busy, func(ctx context.Context) (string, error) {
					_, err := JobsSearchDelete.Call(ctx, s.ID)
					return "Search deleted", err
				})
			}}),
		),
	)
	items := []h.Item{jobsPanel.Sheet(), head}
	if s.LastError != "" {
		items = append(items, widgets.Alert(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Title: kit.Lit("The last check failed"), Text: kit.Lit(s.LastError)}))
	}
	if len(s.Matches) > 0 {
		list := []h.Item{jobsRecords.Sheet()}
		for _, m := range s.Matches {
			where := []string{}
			for _, p := range []string{m.Location, jobsDay(m.Published)} {
				if p != "" {
					where = append(where, p)
				}
			}
			var act h.Node
			if m.JobID > 0 {
				act = kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("Saved, open it"), Href: fmt.Sprintf("/jobs/%d", m.JobID)})
			} else {
				act = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save as lead"), Leading: cue("plus"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Save " + m.Title + " as lead")}, OnClick: func() {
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
				h.Div(jobsRecordT.Sheet(), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(m.Title), Href: m.URL, External: true}), h.P(jobsNote.Sheet(), h.T(strings.Join(where, ", ")))),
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
	tones := map[string]widgets.Tone{"Checked": widgets.ToneSuccess, "Claimed": widgets.ToneWarning}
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
		widgets.Table(ctx, widgets.TableOpts[ResearchTaskOut]{
			Common: kit.Common{AriaLabel: kit.Lit("Research queue")}, Rows: tasks, Key: func(r ResearchTaskOut) string { return strconv.FormatInt(r.ID, 10) },
			Dense: true, Ruled: true, Stack: true, PageSize: jobsPages(len(w.data.Peek().Tasks), 25), Empty: kit.Lit("The queue is empty."),
			Columns: []widgets.Column[ResearchTaskOut]{
				{ID: "target", Title: kit.Lit("Page"), RowHeader: true, Value: func(r ResearchTaskOut) string { return r.Target }, Cell: func(ctx context.Context, r ResearchTaskOut) h.Node {
					return h.Div(jobsRecordT.Sheet(), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(strings.TrimPrefix(r.Target, "https://")), Href: r.Target, External: true}))
				}},
				{ID: "state", Title: kit.Lit("State"), NoWrap: true, Sortable: true, Value: func(r ResearchTaskOut) string { return r.State }, Cell: func(ctx context.Context, r ResearchTaskOut) h.Node {
					return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(r.State), Tone: tones[r.State], Common: kit.Common{Size: kit.SizeSm}})
				}},
				{ID: "batch", Title: kit.Lit("Batch"), Sortable: true, Value: func(r ResearchTaskOut) string { return r.Batch }},
				{ID: "owner", Title: kit.Lit("Taken by"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Owner, "–") }},
				{ID: "leads", Title: kit.Lit("Leads"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Leads, "–") }},
				{ID: "summary", Title: kit.Lit("Report"), Value: func(r ResearchTaskOut) string { return firstNonEmptyUI(r.Summary, "–") }},
			},
		}),
	)
}
