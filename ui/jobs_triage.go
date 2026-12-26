package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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

func loadJobsTriage(ctx context.Context, rc *router.Context) (JobsTriageOut, error) {
	return JobsTriage.Call(ctx, JobsTriageIn{Stage: jobsTriageStage(rc)})
}

func jobsTriageStage(rc *router.Context) string {
	if rc != nil {
		if v := rc.PeekQuery("show"); v == "interested" || v == "preparing" {
			return v
		}
	}
	return jobsTriageFirst
}

type jobsTriage struct {
	ctx     context.Context
	rc      *router.Context
	data    *rx.Signal[JobsTriageOut]
	stage   *rx.Signal[string]
	at      *rx.Signal[int]
	busy    *rx.Signal[bool]
	toaster *widgets.Toaster
	undo    func()
	asked   int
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

// reload reads the queue and goes to the job with the given id, or stays at the
// same place, where the next lead has moved up.
func (q *jobsTriage) reload(id int64) {
	q.asked++
	mine := q.asked
	app.Go(q.ctx, func(ctx context.Context) {
		res, err := JobsTriage.Call(ctx, JobsTriageIn{Stage: q.stage.Peek()})
		if mine != q.asked {
			return
		}
		if err != nil {
			jobsFailed(q.toaster, "The queue could not be read", err)
			return
		}
		at := min(q.at.Peek(), max(0, len(res.Jobs)-1))
		for i, j := range res.Jobs {
			if j.ID == id {
				at = i
			}
		}
		rx.Batch(ctx, func() {
			q.data.Set(res)
			q.at.Set(at)
		})
	})
}

func (q *jobsTriage) step(by int) {
	q.at.Set(max(0, min(len(q.data.Peek().Jobs)-1, q.at.Peek()+by)))
}

// decide carries out an answer and offers to take it back.
func (q *jobsTriage) decide(done string, do, back func(context.Context, JobCardOut) error) {
	j, ok := q.now()
	if !ok || q.busy.Peek() {
		return
	}
	q.busy.Set(true)
	app.Go(q.ctx, func(ctx context.Context) {
		err := do(ctx, j)
		q.busy.Set(false)
		if err != nil {
			jobsFailed(q.toaster, "Nothing was changed", err)
			return
		}
		q.undo = func() {
			q.undo = nil
			q.toaster.Dismiss("jobs-triage")
			app.Go(q.ctx, func(ctx context.Context) {
				if err := back(ctx, j); err != nil {
					jobsFailed(q.toaster, "The decision was not undone", err)
				}
				q.reload(j.ID)
			})
		}
		q.toaster.Show(widgets.Toast{
			ID: "jobs-triage", Title: kit.Lit(done), Text: kit.Lit(j.Company + ", " + j.Title), Tone: widgets.ToneSuccess,
			ActionLabel: kit.Lit("Undo (U)"), OnAction: func() {
				if q.undo != nil {
					q.undo()
				}
			},
		})
		q.reload(0)
	})
}

func jobsPutBack(ctx context.Context, j JobCardOut) error {
	_, err := JobsUpdate.Call(ctx, JobUpdateIn{JobID: j.ID, Status: &j.Status, AppliedDate: &j.AppliedDate, FollowUpDate: &j.FollowUpDate})
	return err
}

func (q *jobsTriage) moveTo(status string) {
	q.decide("Moved to "+status, func(ctx context.Context, j JobCardOut) error {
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
	q.decide("Dismissed", set(true), set(false))
}

func (q *jobsTriage) key(e h.Event) {
	if e.IsComposing() || e.CtrlKey() || e.MetaKey() || e.AltKey() || jobsIsTypingTarget() {
		return
	}
	switch strings.ToLower(e.Key()) {
	case "j": // not the arrows, which move between the choices above the lead
		q.step(1)
	case "k":
		q.step(-1)
	case "a":
		q.accept()
	case "i":
		q.maybe()
	case "x":
		q.dismiss()
	case "u":
		if q.undo != nil {
			q.undo()
		}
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
				h.WhenItem(j.URL != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open posting"), Trailing: cue("external"), Href: j.URL, External: true, Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}})),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Full page"), Leading: cue("expand"), Href: "/jobs/" + strconv.FormatInt(j.ID, 10), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}}),
			),
		),
		h.Div(facts...),
		h.Div(jobsTriageCols.Sheet(), h.Div(left...), h.Div(right...)),
	)...)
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
			h.Span(jobsWhen.Sheet(), h.Text(func(t *rx.Track) string { return fmt.Sprintf("%d of %d", q.at.Get(t)+1, n(t)) })),
			arrow("Next lead", "arrow-right", 1, func(t *rx.Track) bool { return q.at.Get(t) >= n(t)-1 }),
		),
		h.Div(jobsDecide.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Dismiss"), Leading: cue("close"), Variant: kit.Secondary, Shortcut: "X", OnClick: q.dismiss}),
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

func JobsTriagePage(ctx context.Context, rc *router.Context, data rx.Read[JobsTriageOut]) h.Node {
	q := &jobsTriage{
		ctx: ctx, rc: rc, data: rx.NewEqual(data.Peek(), func(a, b JobsTriageOut) bool { return false }), stage: rx.New(jobsTriageStage(rc)),
		at: rx.New(0), busy: rx.New(false), toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastTopEnd}),
	}
	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Triage", Crumb: "Triage"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-triage-title"), h.OnDocument("keydown", q.key),
			q.toaster.Node(ctx),
			jobsSubnavBar(ctx, "triage"),
			h.Div(jobsTriageWrap.Sheet(),
				h.Div(jobsHead.Sheet(),
					h.H1(jobsTitle.Sheet(), h.ID("jobs-triage-title"), h.T("Triage")),
					kit.Segmented(ctx, kit.SegmentedOpts{
						Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Leads shown"), Value: q.stage, Wrap: true,
						OnChange: func(v string) {
							q.at.Set(0)
							if q.rc != nil {
								show := v
								if v == jobsTriageFirst {
									show = ""
								}
								q.rc.SetQueries(map[string]string{"show": show}, router.WithReplace())
							}
							q.reload(0)
						},
						OptionsFn: func(t *rx.Track) []kit.Option {
							c := q.data.Get(t).Counts
							return []kit.Option{
								{Value: "new", Label: kit.Lit(fmt.Sprintf("New (%d)", c["new"]))},
								{Value: "interested", Label: kit.Lit(fmt.Sprintf("Maybe (%d)", c["interested"]))},
								{Value: "preparing", Label: kit.Lit(fmt.Sprintf("Preparing (%d)", c["preparing"]))},
							}
						},
					}),
				),
				h.Div(jobsShortcutHint.Sheet(),
					jobsKeyHint(ctx, "next and previous", "J", "K"), jobsKeyHint(ctx, "prepare", "A"), jobsKeyHint(ctx, "maybe", "I"),
					jobsKeyHint(ctx, "dismiss", "X"), jobsKeyHint(ctx, "undo", "U"), jobsKeyHint(ctx, "open posting", "O")),
				h.Key(func(t *rx.Track) string {
					j, _ := q.current(t)
					return fmt.Sprint(j.ID, j.UpdatedAt)
				}, func(ctx context.Context, _ string) h.Node {
					j, ok := q.now()
					if !ok {
						return widgets.EmptyState(ctx, widgets.EmptyOpts{
							Leading: cue("check-circle"), Title: kit.Lit("Nothing left to decide"), Text: kit.Lit("New leads appear here as you save them, best fit first."),
							Bordered: true, HeadingLevel: 2, Actions: []widgets.Action{{ID: "board", Label: kit.Lit("Go to the board"), Href: "/jobs", Variant: kit.Secondary}},
						})
					}
					return q.lead(ctx, j)
				}),
				h.If(func(t *rx.Track) bool { return len(q.data.Get(t).Jobs) > 0 }, q.bar),
			),
		)
	})
}
