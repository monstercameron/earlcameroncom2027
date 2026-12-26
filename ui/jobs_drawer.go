package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// jobsTracker edits where a job stands: its stage, priority, dates and next
// step. The drawer and the job's own page share it. Each field saves itself when
// it is left, so nothing is lost by closing the drawer or going on to the next
// job, and there is no button to forget.
type jobsTracker struct {
	ctx     context.Context
	toaster *widgets.Toaster
	saved   func() // after a change reached the server

	id     int64
	fields map[string]*rx.Signal[string]
	stored map[string]string // what the server has
	busy   *rx.Signal[int]
}

func newJobsTracker(ctx context.Context, toaster *widgets.Toaster, saved func()) *jobsTracker {
	tr := &jobsTracker{ctx: ctx, toaster: toaster, saved: saved, fields: map[string]*rx.Signal[string]{}, stored: map[string]string{}, busy: rx.New(0)}
	for _, k := range []string{"status", "priority", "deadline", "applied", "follow", "next", "contact", "variant", "feeling", "notes"} {
		tr.fields[k] = rx.New("")
	}
	return tr
}

func jobsTracked(d JobDetailOut) map[string]string {
	v := map[string]string{
		"status": d.Job.Status, "priority": d.Job.Priority, "deadline": d.Job.Deadline, "applied": d.Job.AppliedDate, "follow": d.Job.FollowUpDate,
		"next": d.Job.NextAction, "contact": d.Job.Contact, "variant": d.Job.ResumeVariant, "feeling": d.Job.Feeling, "notes": "",
	}
	if d.Application != nil {
		v["notes"] = d.Application.Notes
	}
	return v
}

// load takes the server's values. A field that is being edited keeps what was
// typed: a refresh must not take words from under the cursor.
func (tr *jobsTracker) load(d JobDetailOut) {
	fresh := jobsTracked(d)
	same := tr.id == d.Job.ID
	for k, s := range tr.fields {
		if !same || s.Peek() == tr.stored[k] {
			s.Set(fresh[k])
		}
	}
	tr.id, tr.stored = d.Job.ID, fresh
}

// flush saves every field that differs from the server.
func (tr *jobsTracker) flush() {
	in := JobUpdateIn{JobID: tr.id}
	into := map[string]**string{
		"status": &in.Status, "priority": &in.Priority, "deadline": &in.Deadline, "applied": &in.AppliedDate, "follow": &in.FollowUpDate, "next": &in.NextAction,
		"contact": &in.Contact, "variant": &in.ResumeVariant, "feeling": &in.Feeling, "notes": &in.Notes,
	}
	before := map[string]string{}
	for k, s := range tr.fields {
		if v := strings.TrimSpace(s.Peek()); v != strings.TrimSpace(tr.stored[k]) {
			before[k] = tr.stored[k]
			tr.stored[k] = v
			*into[k] = &v
		}
	}
	if len(before) == 0 || tr.id == 0 {
		return
	}
	// An application starts today and is worth asking about in a week, unless
	// something else was already written down. Dragging a card does the same.
	if in.Status != nil && *in.Status == "Applied" {
		for k, days := range map[string]int{"applied": 0, "follow": 7} {
			if tr.fields[k].Peek() == "" {
				v := time.Now().AddDate(0, 0, days).Format(time.DateOnly)
				before[k], tr.stored[k] = "", v
				tr.fields[k].Set(v)
				*into[k] = &v
			}
		}
	}
	id := tr.id
	tr.busy.Update(func(n int) int { return n + 1 })
	app.Go(tr.ctx, func(ctx context.Context) {
		// Following a link leaves the field and the page at once. The change still
		// has to arrive.
		_, err := JobsUpdate.Call(context.WithoutCancel(ctx), in)
		if ctx.Err() != nil {
			return
		}
		tr.busy.Update(func(n int) int { return n - 1 })
		if err != nil {
			jobsFailed(tr.toaster, "The change was not saved", err)
			// Keep the text for another try, and know that it is not saved.
			if tr.id == id {
				for k, v := range before {
					tr.stored[k] = v
				}
			}
			return
		}
		if tr.saved != nil {
			tr.saved()
		}
	})
}

func (tr *jobsTracker) choose(ctx context.Context, key, label string, opts []kit.Option) h.Node {
	return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit(label), Value: tr.fields[key], Options: opts, OnChange: func(string) { tr.flush() }})
}

func (tr *jobsTracker) date(ctx context.Context, key, label string) h.Node {
	return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Kind: kit.DateDay, Value: tr.fields[key], Clearable: true, Validate: jobsFullYear, OnChange: func(string) { tr.flush() }})
}

func (tr *jobsTracker) text(ctx context.Context, key, label string, rows int) h.Node {
	return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Value: tr.fields[key], Multiline: rows > 0, Rows: rows, AutoGrow: rows > 0, OnChange: func(string) { tr.flush() }})
}

// state says whether the last change has been saved.
func (tr *jobsTracker) state() h.Node {
	return h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
		if tr.busy.Get(t) > 0 {
			return "Saving…"
		}
		return "Changes save as you go"
	}))
}

// snooze are the three dates a follow-up is nearly always moved to.
func (tr *jobsTracker) snooze(ctx context.Context) h.Node {
	items := []h.Item{jobsInlineRow.Sheet(), h.Role("group"), h.Aria("label", "Follow up in")}
	for _, o := range []struct {
		label string
		days  int
	}{{"3 days", 3}, {"1 week", 7}, {"2 weeks", 14}} {
		days := o.days
		items = append(items, kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(o.label), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Follow up in " + o.label)},
			OnClick: func() {
				tr.fields["follow"].Set(time.Now().AddDate(0, 0, days).Format(time.DateOnly))
				tr.flush()
			},
		}))
	}
	return h.Div(items...)
}

// jobsScoreRows is a score taken apart: each part, its bar and its points.
func jobsScoreRows(j JobCardOut) h.Node {
	rows := []h.Item{jobsScoreGrid.Sheet()}
	for _, p := range j.ScoreParts {
		got := fmt.Sprintf("%d of %d", p.Got, p.Max)
		rows = append(rows, h.Div(jobsScoreRow.Sheet(),
			h.Span(h.T(p.Label)),
			h.Elem("meter", jobsScoreMeter.Sheet(), h.Aria("label", p.Label+", "+got),
				h.Attr("min", "0"), h.Attr("max", strconv.Itoa(p.Max)),
				h.Attr("low", strconv.Itoa(p.Max*60/100)), h.Attr("high", strconv.Itoa(p.Max*80/100)), h.Attr("optimum", strconv.Itoa(p.Max)),
				h.Attr("value", strconv.Itoa(p.Got))),
			h.Span(jobsScoreNum.Sheet(), h.Aria("hidden", "true"), h.T(got)),
		))
	}
	return h.Div(rows...)
}

var jobsHasMark = map[string]string{"yes": "✓", "partly": "~", "no": "✕"}

// jobsSkillList draws skills with whether the profile has each: "yes", "partly",
// "no", or "" when nobody has said.
func jobsSkillList(label string, skills []JobReqOut) h.Node {
	if len(skills) == 0 {
		return h.None()
	}
	items := []h.Item{jobsSkillRow.Sheet(), h.Aria("label", label)}
	for _, s := range skills {
		has := strings.ToLower(strings.TrimSpace(s.OwnerHas))
		mark, known := jobsHasMark[has]
		if !known {
			has = ""
		}
		li := []h.Item{jobsSkill.Sheet(), h.Data("jobs-has", has)}
		if known {
			li = append(li, h.Span(jobsSkillMark.Sheet(), h.Role("img"), h.Aria("label", map[string]string{"yes": "Have", "partly": "Partly", "no": "Missing"}[has]), h.T(mark)))
		}
		li = append(li, h.Span(h.T(s.Name)))
		if s.Years > 0 {
			li = append(li, h.Span(jobsSkillAside.Sheet(), h.T(jobsCount(s.Years, "year", "years"))))
		}
		items = append(items, h.Li(li...))
	}
	return h.Ul(items...)
}

// jobsSkillReqs are the skills a job asks for: from its recorded requirements,
// or, for a job without any, from what the résumé check found.
func jobsSkillReqs(d JobDetailOut) (required, preferred []JobReqOut) {
	for _, r := range d.Requirements {
		if r.Required {
			required = append(required, r)
		} else {
			preferred = append(preferred, r)
		}
	}
	if len(d.Requirements) == 0 {
		for _, s := range d.Job.MatchedSkills {
			required = append(required, JobReqOut{Name: s, OwnerHas: "yes"})
		}
		for _, s := range d.Job.MissingSkills {
			required = append(required, JobReqOut{Name: s, OwnerHas: "no"})
		}
	}
	return required, preferred
}

// jobsResumeDoc is the job's own résumé, or nil.
func jobsResumeDoc(d JobDetailOut) *JobDocOut {
	for i := range d.Documents {
		if d.Documents[i].Kind == "Resume" {
			return &d.Documents[i]
		}
	}
	return nil
}

// jobsResumeFiles are the three ways to take a résumé along. base is its address
// without an ending.
func jobsResumeFiles(ctx context.Context, base string) h.Node {
	items := []h.Item{jobsInlineRow.Sheet(), h.Role("group"), h.Aria("label", "Download résumé")}
	for _, ext := range []string{"pdf", "docx", "txt"} {
		name := strings.ToUpper(ext)
		items = append(items, kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(name), Href: base + "." + ext, Leading: cue("download"), Variant: kit.Secondary,
			// A link without it is a page to the router, which then shows none.
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Download résumé as " + name), Attrs: []h.Item{h.Attr("download", "")}},
		}))
	}
	return h.Div(items...)
}

// jobsDetailDrawer shows a job beside the Board or the List: enough to decide
// and to move it on, without leaving the page.
func jobsDetailDrawer(ctx context.Context, open *rx.Signal[bool], jobID *rx.Signal[int64], toaster *widgets.Toaster, onChanged func()) h.Node {
	detail := rx.NewEqual((*JobDetailOut)(nil), func(a, b *JobDetailOut) bool { return false })
	rev := rx.New(0)
	errMsg := rx.New("")
	logKind, logNote, logging := rx.New("Note"), rx.New(""), rx.New(false)
	asked := 0

	var load func()
	tr := newJobsTracker(ctx, toaster, func() {
		load()
		onChanged()
	})
	load = func() {
		id := jobID.Peek()
		if id <= 0 {
			return
		}
		asked++
		mine := asked
		if d := detail.Peek(); d == nil || d.Job.ID != id {
			detail.Set(nil)
			logNote.Set("")
		}
		errMsg.Set("")
		app.Go(ctx, func(ctx context.Context) {
			d, err := JobsGet.Call(ctx, id)
			if mine != asked {
				return // another job was opened meanwhile
			}
			if err != nil {
				errMsg.Set(messageOf(err))
				return
			}
			tr.load(d)
			detail.Set(&d)
			rev.Update(func(n int) int { return n + 1 })
		})
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if open.Get(t) && jobID.Get(t) > 0 {
			tr.flush()
			load()
		}
	})

	addLog := func() {
		d, note := detail.Peek(), strings.TrimSpace(logNote.Peek())
		if d == nil || note == "" || logging.Peek() {
			return
		}
		logging.Set(true)
		kind, id := logKind.Peek(), d.Job.ID
		app.Go(ctx, func(ctx context.Context) {
			direction := "Sent"
			if kind == "Note" {
				direction = ""
			}
			_, err := JobsSaveComm.Call(ctx, JobCommIn{JobID: id, Channel: kind, Direction: direction, Contact: tr.fields["contact"].Peek(), Notes: note})
			logging.Set(false)
			if err != nil {
				jobsFailed(toaster, "Not added to the timeline", err)
				return
			}
			logNote.Set("")
			toaster.Show(widgets.Toast{Title: kit.Lit("Added to the timeline"), Tone: widgets.ToneSuccess})
			load()
			onChanged()
		})
	}

	job := func(t *rx.Track) *JobDetailOut { return detail.Get(t) }
	facts := func(ctx context.Context) h.Node {
		return h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
			d := detail.Peek()
			if d == nil {
				return h.None()
			}
			line := []h.Item{jobsKeyFacts.Sheet(), jobsFitMark(d.Job), jobsStatusBadge(ctx, d.Job.Status)}
			if tone, text := jobsDeadlineMark(d.Job); text != "" {
				line = append(line, jobsSignalNode(tone, text))
			}
			for _, n := range jobsSignals(d.Job) {
				line = append(line, n)
			}
			return h.Div(line...)
		})
	}
	rest := func(ctx context.Context) h.Node {
		return h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
			d := detail.Peek()
			if d == nil {
				return h.None()
			}
			j := d.Job
			out := []h.Item{jobsDrawerBody.Sheet()}
			if required, preferred := jobsSkillReqs(*d); len(required)+len(preferred) > 0 {
				skills := []h.Item{jobsPart.Sheet(), jobsRule.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("Skills it asks for")), jobsSkillList("Required skills", required)}
				if len(preferred) > 0 {
					skills = append(skills, h.P(jobsNote.Sheet(), h.T("Nice to have")), jobsSkillList("Preferred skills", preferred))
				}
				out = append(out, h.Section(skills...))
			}
			if len(j.ScoreParts) > 0 {
				out = append(out, h.Section(jobsPart.Sheet(), jobsRule.Sheet(),
					h.H3(jobsSubTitle.Sheet(), h.T(fmt.Sprintf("Fit, %d of 100", j.Score))),
					jobsScoreRows(j),
					h.WhenItem(j.ScoreExplanation != "", h.P(jobsNote.Sheet(), h.T(j.ScoreExplanation))),
				))
			}
			if j.CompensationNotes != "" || j.LocationEligibility != "" {
				out = append(out, h.Section(jobsPart.Sheet(), jobsRule.Sheet(),
					h.H3(jobsSubTitle.Sheet(), h.T("Pay and location")),
					h.WhenItem(j.CompensationNotes != "", h.P(jobsNote.Sheet(), h.T(j.CompensationNotes))),
					h.WhenItem(j.LocationEligibility != "", h.P(jobsNote.Sheet(), h.T(j.LocationEligibility))),
				))
			}
			resume := []h.Item{jobsPart.Sheet(), jobsRule.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("Tailored résumé"))}
			if doc := jobsResumeDoc(*d); doc != nil {
				resume = append(resume, jobsResumeFiles(ctx, fmt.Sprintf("/jobs/resume/%d", doc.ID)))
			} else {
				resume = append(resume, h.Div(jobsInlineRow.Sheet(),
					h.Span(jobsNote.Sheet(), h.T("None yet.")),
					kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("Write one from the base résumé"), Href: fmt.Sprintf("/jobs/%d?tab=resume", j.ID)}),
				))
			}
			return h.Div(append(out, h.Section(resume...))...)
		})
	}

	return widgets.Drawer(ctx, widgets.DrawerOpts{
		Edge: widgets.EdgeEnd,
		SurfaceOpts: widgets.SurfaceOpts{
			Common: kit.Common{Mode: jobsMode(ctx)},
			Open:   open, Width: widgets.WidthLg, Dismissible: true, CloseOnOutside: true,
			// Escape can close it with the cursor still in a field.
			OnOpenChange: func(on bool) {
				if on {
					return
				}
				tr.flush()
				// The link that opened it gets the focus back, unless a change drew the
				// list again. Then it goes to the job's new link, now or once the last
				// change has done the same.
				job := strconv.FormatInt(jobID.Peek(), 10)
				for _, wait := range []time.Duration{200 * time.Millisecond, time.Second} {
					rx.After(ctx, wait, func() {
						if !open.Peek() && jobsFocusLost() {
							jobsFocusFirst(`main a[href="/jobs/` + job + `"], main a[href^="/jobs/` + job + `?"]`)
						}
					})
				}
			},
			Title: kit.Fn(func(t *rx.Track) string {
				if d := job(t); d != nil {
					return d.Job.Title
				}
				return "Job"
			}),
			Text: kit.Fn(func(t *rx.Track) string {
				d := job(t)
				if d == nil {
					return ""
				}
				var parts []string
				for _, p := range []string{d.Job.Company, d.Job.SalaryDisplay, jobsWork(d.Job)} {
					if p != "" {
						parts = append(parts, p)
					}
				}
				return strings.Join(parts, ", ")
			}),
			Body: func(ctx context.Context) h.Node {
				return h.Div(jobsDrawerBody.Sheet(),
					problem(errMsg),
					h.If(func(t *rx.Track) bool { return job(t) == nil && errMsg.Get(t) == "" }, func(ctx context.Context) h.Node {
						return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
					}),
					h.If(func(t *rx.Track) bool { return job(t) != nil }, func(ctx context.Context) h.Node {
						return h.Div(jobsDrawerBody.Sheet(),
							facts(ctx),
							h.Div(jobsInlineRow.Sheet(),
								kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open full page"), Leading: cue("expand"), Common: kit.Common{Size: kit.SizeSm},
									HrefFn: func(t *rx.Track) string { return "/jobs/" + strconv.FormatInt(jobID.Get(t), 10) }}),
								h.If(func(t *rx.Track) bool { d := job(t); return d != nil && jobsWebURL(d.Job.URL) != "" }, func(ctx context.Context) h.Node {
									return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open posting"), Trailing: cue("external"), External: true, Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm},
										HrefFn: func(t *rx.Track) string {
											if d := job(t); d != nil {
												return jobsWebURL(d.Job.URL)
											}
											return ""
										}})
								}),
							),
							h.Section(jobsPart.Sheet(), jobsRule.Sheet(),
								h.Div(jobsBetweenRow.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("Where it stands")), tr.state()),
								h.Div(jobsFieldGrid.Sheet(),
									tr.choose(ctx, "status", "Stage", jobsStatusOptions()),
									tr.choose(ctx, "priority", "Priority", jobsPriorityOptions("Not set")),
									tr.date(ctx, "follow", "Follow up on"),
									tr.date(ctx, "deadline", "Application deadline"),
								),
								h.Div(jobsInlineRow.Sheet(), h.Span(jobsNote.Sheet(), h.T("Follow up in")), tr.snooze(ctx)),
								tr.text(ctx, "next", "Next step", 2),
							),
							rest(ctx),
							h.Section(jobsPart.Sheet(), jobsRule.Sheet(),
								h.H3(jobsSubTitle.Sheet(), h.T("Add to the timeline")),
								h.Div(jobsFieldGrid.Sheet(),
									kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Kind"), Value: logKind, Options: []kit.Option{
										{Value: "Note", Label: kit.Lit("Note")}, {Value: "Email", Label: kit.Lit("Email sent")},
										{Value: "LinkedIn", Label: kit.Lit("LinkedIn message sent")}, {Value: "Phone", Label: kit.Lit("Phone call")},
									}}),
									kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("What happened"), Value: logNote}),
								),
								h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add to timeline"), Leading: cue("plus"), Variant: kit.Secondary, Busy: logging.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: addLog})),
							),
						)
					}),
				)
			},
		},
	})
}
