package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func loadJobsDetail(ctx context.Context, rc *router.Context) (JobDetailOut, error) {
	idStr := ""
	if rc != nil {
		idStr = rc.PeekPathValue("id")
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id < 1 {
		return JobDetailOut{}, router.ErrRouteNotFound
	}
	out, err := JobsGet.Call(ctx, id)
	if err != nil && statusOf(err) == 404 {
		return JobDetailOut{}, router.ErrRouteNotFound
	}
	return out, err
}

// jobsPage is the state of /jobs/{id}.
type jobsPage struct {
	ctx     context.Context
	id      int64
	detail  *rx.Signal[JobDetailOut]
	rev     *rx.Signal[int] // counts the answers, for the parts that are drawn again
	toaster *widgets.Toaster
	tracker *jobsTracker
	resume  *jobsResume
	asked   int
}

func (p *jobsPage) reload() {
	p.asked++
	mine := p.asked
	app.Go(p.ctx, func(ctx context.Context) {
		d, err := JobsGet.Call(ctx, p.id)
		if mine != p.asked {
			return
		}
		if err != nil {
			jobsFailed(p.toaster, "The job could not be read again", err)
			return
		}
		p.tracker.load(d)
		p.detail.Set(d)
		p.rev.Update(func(n int) int { return n + 1 })
	})
}

// save runs one change of the page. again, if set, takes a deletion back.
func (p *jobsPage) save(busy *rx.Signal[bool], done, failed string, do, again func(context.Context) error) {
	if busy != nil {
		if busy.Peek() {
			return
		}
		busy.Set(true)
	}
	app.Go(p.ctx, func(ctx context.Context) {
		err := do(ctx)
		if busy != nil {
			busy.Set(false)
		}
		if err != nil {
			jobsFailed(p.toaster, failed, err)
			return
		}
		note := widgets.Toast{Title: kit.Lit(done), Tone: widgets.ToneSuccess}
		if again != nil {
			note.ActionLabel = kit.Lit("Undo")
			note.OnAction = func() { p.save(nil, "Put back", "It could not be put back", again, nil) }
		}
		p.toaster.Show(note)
		p.reload()
	})
}

// drawn is a part of the page that follows the server's answer.
func (p *jobsPage) drawn(draw func(context.Context, JobDetailOut) h.Node) h.Node {
	return h.Key(p.rev.Get, func(ctx context.Context, _ int) h.Node { return draw(ctx, p.detail.Peek()) })
}

func jobsPanelOf(title string, body ...h.Item) h.Node {
	return h.Section(append([]h.Item{jobsPanel.Sheet(), h.H2(jobsPanelTitle.Sheet(), h.T(title))}, body...)...)
}

// jobsNoteOf is a titled paragraph, or nothing when there is no text.
func jobsNoteOf(title, text string) h.Item {
	if strings.TrimSpace(text) == "" {
		return h.None()
	}
	return h.Div(jobsPart.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T(title)), h.P(jobsProse.Sheet(), h.T(strings.TrimSpace(text))))
}

func (p *jobsPage) head(ctx context.Context, d JobDetailOut) h.Node {
	j := d.Job
	facts := []h.Item{jobsKeyFacts.Sheet(), jobsFitMark(j), jobsStatusBadge(ctx, j.Status)}
	seen := map[string]bool{"": true}
	for _, f := range []string{j.SalaryDisplay, jobsWork(j), j.Location} {
		if !seen[f] {
			seen[f] = true
			facts = append(facts, h.Span(h.T(f)))
		}
	}
	for _, n := range jobsSignals(j) {
		facts = append(facts, n)
	}
	var same h.Node = h.None()
	if len(d.DuplicateJobIDs) > 0 {
		links := []h.Item{jobsNote.Sheet(), h.T("The same application form is also saved as ")}
		for i, id := range d.DuplicateJobIDs {
			if i > 0 {
				links = append(links, h.T(", "))
			}
			links = append(links, kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(fmt.Sprintf("job %d", id)), Href: fmt.Sprintf("/jobs/%d", id)}))
		}
		same = h.P(links...)
	}
	return h.Header(jobsPart.Sheet(),
		h.H1(jobsTitle.Sheet(), h.ID("job-detail-title"), h.T(j.Title)),
		h.P(jobsLead.Sheet(), h.T(jobsCompany(j))),
		h.Div(facts...), same)
}

// --- Overview ---

func (p *jobsPage) overview(ctx context.Context) h.Node {
	return h.Div(jobsDetailMain.Sheet(),
		h.Div(jobsOverview.Sheet(), p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			j := d.Job
			if len(j.ScoreParts) == 0 {
				return h.None()
			}
			return jobsPanelOf(fmt.Sprintf("Fit, %d of 100", j.Score), jobsScoreRows(j),
				h.WhenItem(j.ScoreExplanation != "", h.P(jobsProse.Sheet(), h.T(j.ScoreExplanation))),
				h.WhenItem(j.ScoreAsOf != "", h.P(jobsNote.Sheet(), h.T(strings.TrimSuffix("Scored "+jobsDay(j.ScoreAsOf)+", with "+strings.ToLower(j.ScoreConfidence)+" confidence", ", with  confidence")))))
		}), p.posting(ctx)),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			j := d.Job
			required, preferred := jobsSkillReqs(d)
			have, partly := 0, 0
			for _, r := range required {
				switch r.OwnerHas {
				case "yes":
					have++
				case "partly":
					partly++
				}
			}
			covered := fmt.Sprintf("You have %d of the %d it requires", have, len(required))
			if partly > 0 {
				covered += fmt.Sprintf(", and part of %d more", partly)
			}
			skills := []h.Item{}
			switch {
			case len(required)+len(preferred) > 0:
				if len(required) > 0 {
					skills = append(skills, h.P(jobsNote.Sheet(), h.T(covered+".")), jobsSkillList("Required skills", required))
				}
				if len(preferred) > 0 {
					skills = append(skills, h.H3(jobsSubTitle.Sheet(), h.T("Nice to have")), jobsSkillList("Preferred skills", preferred))
				}
			case j.SkillsRequired != "" || j.SkillsPreferred != "":
				skills = append(skills, jobsNoteOf("Required", j.SkillsRequired), jobsNoteOf("Nice to have", j.SkillsPreferred))
			default:
				skills = append(skills, h.P(jobsNote.Sheet(), h.T("No skills are recorded for this job.")))
			}
			first := []h.Item{jobsOverview.Sheet(), jobsPanelOf("Skills it asks for", skills...)}
			if j.FitNotes+j.GapsQuestions != "" {
				first = append(first, jobsPanelOf("Your notes on the fit", jobsNoteOf("Why it fits", j.FitNotes), jobsNoteOf("Gaps and open questions", j.GapsQuestions)))
			}
			items := []h.Item{jobsDetailMain.Sheet(), h.Div(first...)}
			if j.Responsibilities+j.Benefits+j.CompensationNotes+j.LocationEligibility+j.ExperienceRequired+j.EducationReq+j.Notes != "" {
				items = append(items, jobsPanelOf("The job", jobsNoteOf("What the work is", j.Responsibilities), jobsNoteOf("Experience", j.ExperienceRequired), jobsNoteOf("Education", j.EducationReq),
					jobsNoteOf("Pay", j.CompensationNotes), jobsNoteOf("Who can apply", j.LocationEligibility), jobsNoteOf("Benefits", j.Benefits), jobsNoteOf("Notes", j.Notes)))
			}
			return h.Div(append(items, p.company(ctx, d))...)
		}),
	)
}

func (p *jobsPage) company(ctx context.Context, d JobDetailOut) h.Node {
	c := d.Company
	if c == nil {
		return jobsPanelOf("The company", h.P(jobsNote.Sheet(), h.T("Nothing is recorded about "+d.Job.Company+" yet.")))
	}
	var where []string
	for _, s := range []string{c.HQCity, c.HQRegion, c.HQCountry} {
		if s != "" {
			where = append(where, s)
		}
	}
	founded := ""
	if c.FoundedYear > 0 {
		founded = strconv.Itoa(c.FoundedYear)
	}
	var rows []widgets.Description
	for _, r := range [][2]string{{"Headquarters", strings.Join(where, ", ")}, {"Size", c.SizeBand}, {"Ownership", c.Ownership}, {"Founded", founded}} {
		if r[1] != "" {
			rows = append(rows, widgets.Description{Term: kit.Lit(r[0]), Value: kit.Lit(r[1])})
		}
	}
	items := []h.Item{}
	if len(rows) > 0 {
		items = append(items, widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: rows, Columns: 2}))
	}
	if c.Notes != "" {
		items = append(items, h.P(jobsProse.Sheet(), h.T(c.Notes)))
	}
	if strings.HasPrefix(c.Website, "http") {
		items = append(items, h.P(kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(strings.TrimSuffix(strings.TrimPrefix(c.Website, "https://"), "/")), Href: c.Website, External: true})))
	}
	return jobsPanelOf("The company", items...)
}

// posting says whether the job is still open, on what evidence, and lets it be
// checked again: by asking the job board, or by saying what the page showed.
func (p *jobsPage) posting(ctx context.Context) h.Node {
	checking, seen, open := rx.New(false), rx.New(""), rx.New(false)
	check := func(result, note string) {
		p.save(checking, "Posting checked", "The posting could not be checked", func(ctx context.Context) error {
			_, err := JobsCheckPosting.Call(ctx, JobCheckPostingIn{JobID: p.id, Result: result, Note: note})
			if err == nil {
				open.Set(false)
			}
			return clearOn(err, seen)
		}, nil)
	}
	return h.Section(jobsPanel.Sheet(),
		h.Div(jobsBetweenRow.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T("Is it still open?")),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Check now"), Leading: cue("refresh"), Variant: kit.Secondary, Busy: checking.Get, BusyLabel: kit.Lit("Checking…"), Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { check("Check", "") }}),
		),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			tone, word := "none", "Not known"
			switch d.Job.PostingState {
			case "open":
				tone, word = "good", "Open"
			case "closed":
				tone, word = "poor", "Closed"
			}
			items := []h.Item{jobsPart.Sheet(), h.Div(jobsSignalNode(tone, word))}
			if len(d.PostingChecks) > 0 {
				last := slices.MaxFunc(d.PostingChecks, func(a, b PostingCheckOut) int { return cmp.Compare(a.ID, b.ID) })
				items = append(items, h.P(jobsNote.Sheet(), h.T("Checked "+jobsDay(last.CheckedAt)+": "+last.Evidence)))
			} else if d.Job.PostingStatus != "" {
				items = append(items, h.P(jobsNote.Sheet(), h.T(d.Job.PostingStatus)))
			}
			return h.Div(items...)
		}),
		kit.Disclosure(ctx, kit.DisclosureOpts{Quiet: true, State: open, Summary: kit.Lit("I looked at it myself"), Body: func(ctx context.Context) h.Node {
			mark := func(label, result string) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: checking.Get}, OnClick: func() {
					check(result, firstNonEmptyUI(seen.Peek(), "Looked at the posting"))
				}})
			}
			return h.Div(jobsPart.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("What the page showed"), Placeholder: kit.Lit("The Apply button is still there"), Value: seen}),
				h.Div(jobsInlineRow.Sheet(), mark("It is open", "Open"), mark("It is closed", "Closed")))
		}}),
	)
}

// --- Timeline ---

type jobsMoment struct {
	at, kind, title, text string
	remove                func()
	files                 []string
}

func (p *jobsPage) moments(d JobDetailOut) []jobsMoment {
	var out []jobsMoment
	for _, iv := range d.Interviews {
		title := firstNonEmptyUI(iv.Kind, "Interview")
		if iv.Interviewer != "" {
			title += " with " + iv.Interviewer
		}
		text := iv.Notes
		if iv.Outcome != "" {
			text = strings.TrimSpace("Outcome: " + iv.Outcome + "\n" + text)
		}
		out = append(out, jobsMoment{at: iv.ScheduledAt, kind: "interview", title: title, text: text, remove: func() {
			p.save(nil, "Interview deleted", "The interview was not deleted", func(ctx context.Context) error {
				_, err := JobsDeleteInterview.Call(ctx, iv.ID)
				return err
			}, func(ctx context.Context) error {
				_, err := JobsSaveInterview.Call(ctx, JobInterviewIn{JobID: p.id, ScheduledAt: iv.ScheduledAt, Kind: iv.Kind, Interviewer: iv.Interviewer, Outcome: iv.Outcome, Notes: iv.Notes})
				return err
			})
		}})
	}
	for _, cm := range d.Communications {
		title := firstNonEmptyUI(cm.Channel, "Note")
		if cm.Direction != "" {
			title += " " + strings.ToLower(cm.Direction)
		}
		if cm.Contact != "" && title != "Note" {
			title += ", " + cm.Contact
		}
		out = append(out, jobsMoment{at: cm.OccurredAt, kind: "comm", title: title, text: cm.Notes, remove: func() {
			p.save(nil, "Entry deleted", "The entry was not deleted", func(ctx context.Context) error {
				_, err := JobsDeleteComm.Call(ctx, cm.ID)
				return err
			}, func(ctx context.Context) error {
				_, err := JobsSaveComm.Call(ctx, JobCommIn{JobID: p.id, OccurredAt: cm.OccurredAt, Channel: cm.Channel, Direction: cm.Direction, Contact: cm.Contact, Notes: cm.Notes})
				return err
			})
		}})
	}
	for _, s := range d.Submissions {
		m := jobsMoment{at: s.SubmittedAt, kind: "submission", title: "Application sent", text: s.Confirmation}
		for _, f := range s.Files {
			m.files = append(m.files, f.Filename)
		}
		out = append(out, m)
	}
	for _, e := range d.Events {
		out = append(out, jobsMoment{at: e.OccurredAt, kind: "event", title: e.Kind, text: e.Detail})
	}
	// Newest first. The times are ISO, some with a "T" and some with a space.
	key := func(m jobsMoment) string { return strings.Replace(m.at, "T", " ", 1) }
	slices.SortStableFunc(out, func(a, b jobsMoment) int { return strings.Compare(key(b), key(a)) })
	return out
}

func (p *jobsPage) timeline(ctx context.Context) h.Node {
	what := rx.New("message")
	when, person, notes, busy := rx.New(""), rx.New(""), rx.New(""), rx.New(false)
	channel, direction := rx.New("Email"), rx.New("Received")
	round, outcome := rx.New("Recruiter screen"), rx.New("")
	add := func() {
		if what.Peek() == "interview" {
			p.save(busy, "Interview saved", "The interview was not saved", func(ctx context.Context) error {
				_, err := JobsSaveInterview.Call(ctx, JobInterviewIn{JobID: p.id, ScheduledAt: when.Peek(), Kind: round.Peek(), Interviewer: person.Peek(), Outcome: outcome.Peek(), Notes: notes.Peek()})
				return clearOn(err, when, person, outcome, notes)
			}, nil)
			return
		}
		if strings.TrimSpace(notes.Peek()) == "" {
			p.toaster.Show(widgets.Toast{Title: kit.Lit("Say what happened first"), Tone: widgets.ToneWarning})
			return
		}
		way := direction.Peek()
		if channel.Peek() == "Note" {
			way = ""
		}
		p.save(busy, "Added to the timeline", "Not added to the timeline", func(ctx context.Context) error {
			_, err := JobsSaveComm.Call(ctx, JobCommIn{JobID: p.id, OccurredAt: when.Peek(), Channel: channel.Peek(), Direction: way, Contact: person.Peek(), Notes: notes.Peek()})
			return clearOn(err, when, person, notes)
		}, nil)
	}
	is := func(v string) rx.Getter[bool] { return func(t *rx.Track) bool { return what.Get(t) == v } }
	opts := func(vals ...string) (out []kit.Option) {
		for _, v := range vals {
			out = append(out, kit.Option{Value: v, Label: kit.Lit(v)})
		}
		return out
	}
	return h.Div(jobsDetailMain.Sheet(),
		h.Section(jobsPanel.Sheet(),
			h.Div(jobsBetweenRow.Sheet(), h.H2(jobsPanelTitle.Sheet(), h.T("Add to the timeline")),
				kit.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("What to add"), Value: what, Options: []kit.Option{
					{Value: "message", Label: kit.Lit("Message or note")}, {Value: "interview", Label: kit.Lit("Interview")},
				}})),
			h.Div(jobsFieldGrid.Sheet(),
				h.If(is("message"), func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Kind"), Value: channel, Options: opts("Email", "LinkedIn", "Phone", "Application", "Note")})
				}),
				h.If(func(t *rx.Track) bool { return what.Get(t) == "message" && channel.Get(t) != "Note" }, func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Direction"), Value: direction, Options: opts("Received", "Sent")})
				}),
				h.If(is("interview"), func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Round"), Value: round, Options: opts("Recruiter screen", "Hiring manager", "Coding", "System design", "Behavioral", "Final loop")})
				}),
				kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit("When"), Kind: kit.DateLocal, Value: when, Clearable: true}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Who with"), Value: person}),
				h.If(is("interview"), func(ctx context.Context) h.Node {
					return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Outcome"), Placeholder: kit.Lit("Scheduled, passed, waiting"), Value: outcome})
				}),
			),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("What happened"), Multiline: true, Rows: 2, AutoGrow: true, Value: notes}),
			h.Div(jobsBetweenRow.Sheet(), h.Span(jobsNote.Sheet(), h.T("Without a date, a message is saved as of now.")),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add"), Leading: cue("plus"), Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: add})),
		),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			all := p.moments(d)
			if len(all) == 0 {
				return jobsPanelOf("Timeline", h.P(jobsNote.Sheet(), h.T("Nothing has happened yet. Moving the job to another stage is recorded here by itself.")))
			}
			rows := []h.Item{jobsTimeline.Sheet()}
			for _, m := range all {
				var remove h.Node = h.None()
				if m.remove != nil {
					remove = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), IconOnly: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete " + m.title)}, OnClick: m.remove})
				}
				rows = append(rows, h.Li(jobsTimelineRow.Sheet(), h.Data("jobs-tl", m.kind),
					h.Div(jobsTimelineTop.Sheet(), h.Strong(h.T(m.title)), h.Div(jobsInlineRow.Sheet(), h.Span(jobsWhen.Sheet(), h.T(firstNonEmptyUI(jobsDay(m.at), "No date yet"))), remove)),
					h.WhenItem(m.text != "", h.P(jobsProse.Sheet(), h.T(m.text))),
					h.WhenItem(len(m.files) > 0, h.P(jobsNote.Sheet(), h.T("Files: "+strings.Join(m.files, ", "))))))
			}
			return jobsPanelOf("Timeline", h.Ol(rows...))
		}),
		p.log(ctx),
	)
}

// clearOn empties a form once it has been saved.
func clearOn(err error, fields ...*rx.Signal[string]) error {
	if err == nil {
		for _, f := range fields {
			f.Set("")
		}
	}
	return err
}

func (p *jobsPage) log(ctx context.Context) h.Node {
	var in JobLogOut
	if l := p.detail.Peek().Log; l != nil {
		in = *l
	}
	company, job, fit, notes, sources, busy := rx.New(in.CompanySummary), rx.New(in.JobSummary), rx.New(in.FitNotes), rx.New(in.Notes), rx.New(in.Sources), rx.New(false)
	field := func(label string, v *rx.Signal[string]) h.Node {
		return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Multiline: true, Rows: 3, AutoGrow: true, Value: v})
	}
	return jobsPanelOf("Research log",
		h.P(jobsNote.Sheet(), h.T("What you found out while applying, to read again before an interview.")),
		h.Div(jobsSplit2.Sheet(), field("The company", company), field("The job", job), field("Fit and gaps, with evidence", fit), field("Notes and reflections", notes)),
		field("Sources", sources),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save research log"), Leading: cue("check"), Variant: kit.Secondary, Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			p.save(busy, "Research log saved", "The research log was not saved", func(ctx context.Context) error {
				_, err := JobsSaveLog.Call(ctx, JobLogIn{JobID: p.id, CompanySummary: company.Peek(), JobSummary: job.Peek(), FitNotes: fit.Peek(), Notes: notes.Peek(), Sources: sources.Peek()})
				return err
			}, nil)
		}})),
	)
}

// --- Résumé ---

func (p *jobsPage) resumeTab(ctx context.Context) h.Node {
	d := p.detail.Peek()
	doc := jobsResumeDoc(d)
	title := strings.TrimSpace(d.Job.Company + " " + d.Job.Title)
	docID := int64(0)
	if doc != nil {
		docID, title = doc.ID, doc.Title
	}
	id, name, variant, busy := rx.New(docID), rx.New(title), rx.New(d.Job.ResumeVariant), rx.New(false)
	r := p.resume
	save := func() {
		text := r.text.Peek()
		p.save(busy, "Résumé saved", "The résumé was not saved", func(ctx context.Context) error {
			out, err := JobsSaveDoc.Call(ctx, JobDocIn{JobID: p.id, RecordID: id.Peek(), Kind: "Resume", Title: name.Peek(), Content: text, Variant: variant.Peek()})
			if err == nil {
				id.Set(out.DocumentID)
				r.saved.Set(text)
				r.check.Set(&out.Check)
			}
			return err
		}, nil)
	}
	return h.Div(jobsDetailMain.Sheet(),
		h.Section(jobsPanel.Sheet(),
			h.Div(jobsBetweenRow.Sheet(),
				h.H2(jobsPanelTitle.Sheet(), h.T("Résumé for this job")),
				h.Div(jobsInlineRow.Sheet(),
					h.Key(id.Get, func(ctx context.Context, id int64) h.Node {
						if id == 0 {
							return h.Span(jobsNote.Sheet(), h.T("Starts from the base résumé"))
						}
						return jobsResumeFiles(ctx, fmt.Sprintf("/jobs/resume/%d", id))
					}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save résumé"), Leading: cue("check"), Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), Common: kit.Common{Size: kit.SizeSm}, OnClick: save}),
				),
			),
			h.Div(jobsFieldGrid.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name of the document"), Value: name}),
				kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Description: kit.Lit("Analytics compares the replies each version gets.")}, Label: kit.Lit("Version label"), Placeholder: kit.Lit("Go platform"), Value: variant}),
			),
			r.node(ctx, "Résumé text"),
		),
		h.WhenItem(strings.TrimSpace(d.BaseResume) != "", jobsPanelOf("Changes from the base résumé", r.changes(ctx, d.BaseResume))),
	)
}

// --- Interview preparation and answers ---

var jobsStandingLabels = []struct{ key, label string }{
	{"work_authorization", "Work authorization"}, {"availability", "Availability"}, {"relocation", "Relocation"}, {"workplace", "Workplace"},
	{"salary_expectations", "Salary expectations"}, {"education", "Education"}, {"twitter_or_x", "Twitter or X"}, {"demographics", "Demographics"},
}

func (p *jobsPage) prep(ctx context.Context) h.Node {
	question, answer, busy := rx.New(""), rx.New(""), rx.New(false)
	formURL, formAct, formBusy := rx.New(p.detail.Peek().FormURL), rx.New(p.detail.Peek().FormAction), rx.New(false)
	return h.Div(jobsDetailMain.Sheet(),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			var questions []h.Item
			for _, q := range d.Prep.Questions {
				questions = append(questions, h.Li(h.T(q)))
			}
			stories := []h.Item{jobsRecords.Sheet()}
			for _, ex := range d.Prep.Examples {
				stories = append(stories, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"), h.Div(jobsRecordT.Sheet(), h.P(jobsProse.Sheet(), h.T(ex.Bullet)), h.P(jobsNote.Sheet(), h.T(strings.ReplaceAll(ex.Source, " · ", ", "))))))
			}
			var mine h.Node = h.Ul(stories...)
			if len(d.Prep.Examples) == 0 {
				mine = h.P(jobsNote.Sheet(), h.T("Add results from your work to the profile, and those that suit this job appear here."))
			}
			when := "Likely questions"
			if d.Prep.Scheduled != "" {
				when += ", " + jobsDay(d.Prep.Scheduled)
			}
			var standing []widgets.Description
			for _, s := range jobsStandingLabels {
				if v := strings.TrimSpace(d.StandingAnswers[s.key]); v != "" && v != "-" && v != "—" {
					standing = append(standing, widgets.Description{Term: kit.Lit(s.label), Value: kit.Lit(v)})
				}
			}
			var always h.Node = widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: standing, Columns: 2})
			if len(standing) == 0 {
				always = h.P(jobsNote.Sheet(), h.T("Fill in the search section of the profile to have these at hand."))
			}
			return h.Div(jobsDetailMain.Sheet(),
				h.Div(jobsSplit2.Sheet(),
					jobsPanelOf(when, h.P(jobsNote.Sheet(), h.T(d.Prep.Round)), h.Ol(append([]h.Item{jobsQuestions.Sheet()}, questions...)...)),
					jobsPanelOf("Your work that answers them", mine),
				),
				jobsPanelOf("Answers every form asks for", always),
			)
		}),
		h.Section(jobsPanel.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.T("Answers given on this form")),
			p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
				if len(d.Answers) == 0 {
					return h.P(jobsNote.Sheet(), h.T("Keep what you wrote on the form, to say the same thing in the interview."))
				}
				rows := []h.Item{jobsRecords.Sheet()}
				for _, a := range d.Answers {
					rows = append(rows, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"),
						h.Div(jobsRecordT.Sheet(), h.Strong(h.T(a.Question)), h.P(jobsProse.Sheet(), h.T(a.Answer))),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), IconOnly: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete the answer to: " + a.Question)}, OnClick: func() {
							p.save(nil, "Answer deleted", "The answer was not deleted", func(ctx context.Context) error {
								_, err := JobsDeleteAnswer.Call(ctx, JobAnswerDelIn{JobID: p.id, RecordID: a.ID})
								return err
							}, func(ctx context.Context) error {
								_, err := JobsSaveAnswer.Call(ctx, JobAnswerIn{JobID: p.id, Question: a.Question, Answer: a.Answer})
								return err
							})
						}})))
				}
				return h.Ul(rows...)
			}),
			h.Div(jobsPart.Sheet(), jobsRule.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Question"), Value: question}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Your answer"), Multiline: true, Rows: 2, AutoGrow: true, Value: answer}),
				h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add answer"), Leading: cue("plus"), Variant: kit.Secondary, Busy: busy.Get, OnClick: func() {
					p.save(busy, "Answer added", "The answer was not added", func(ctx context.Context) error {
						_, err := JobsSaveAnswer.Call(ctx, JobAnswerIn{JobID: p.id, Question: question.Peek(), Answer: answer.Peek()})
						return clearOn(err, question, answer)
					}, nil)
				}, Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool {
					return strings.TrimSpace(question.Get(t)) == "" || strings.TrimSpace(answer.Get(t)) == ""
				}}})),
			),
		),
		h.Div(jobsSplit2.Sheet(),
			jobsPanelOf("Where the form is",
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Address of the employer's form"), Kind: kit.KindURL, Placeholder: kit.Lit("https://"), Value: formURL}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("What is left to do there"), Placeholder: kit.Lit("Review and send"), Value: formAct}),
				h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save form progress"), Leading: cue("check"), Variant: kit.Secondary, Busy: formBusy.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
					p.save(formBusy, "Form progress saved", "The form progress was not saved", func(ctx context.Context) error {
						_, err := JobsSaveFormProgress.Call(ctx, JobFormProgIn{JobID: p.id, Action: formAct.Peek(), FormURL: formURL.Peek()})
						return err
					}, nil)
				}})),
			),
			p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
				note := h.P(jobsNote.Sheet(), h.T("Passwords are never shown here."))
				if len(d.Credentials) == 0 {
					return jobsPanelOf("Your account with the employer", h.P(jobsNote.Sheet(), h.T("No account is saved for this employer.")), note)
				}
				rows := []h.Item{jobsRecords.Sheet()}
				for _, c := range d.Credentials {
					rows = append(rows, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"), h.Div(jobsRecordT.Sheet(),
						h.Strong(h.T(firstNonEmptyUI(c.SiteName, c.SiteOrigin))), h.P(jobsNote.Sheet(), h.T(c.Username+" at "+c.SiteOrigin)), h.WhenItem(c.Notes != "", h.P(jobsNote.Sheet(), h.T(c.Notes))))))
				}
				return jobsPanelOf("Your account with the employer", h.Ul(rows...), note)
			}),
		),
	)
}

func JobsDetailPage(ctx context.Context, rc *router.Context, data rx.Read[JobDetailOut]) h.Node {
	d := data.Peek()
	p := &jobsPage{
		ctx: ctx, id: d.Job.ID, detail: rx.NewEqual(d, func(a, b JobDetailOut) bool { return false }), rev: rx.New(0),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
	}
	p.tracker = newJobsTracker(ctx, p.toaster, p.reload)
	p.tracker.load(d)
	text := d.BaseResume
	if doc := jobsResumeDoc(d); doc != nil {
		text = doc.Content
	}
	p.resume = newJobsResume(ctx, p.toaster, p.id, text, d.ResumeCheck)

	tabs := []string{"overview", "timeline", "resume", "prep"}
	tab := rx.New(tabs[0])
	if rc != nil && slices.Contains(tabs, rc.PeekQuery("tab")) {
		tab.Set(rc.PeekQuery("tab"))
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: d.Job.Title + " at " + d.Job.Company, Crumb: d.Job.Company, Actions: func(ctx context.Context) h.Node {
		if d.Job.URL == "" {
			return h.None()
		}
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open posting"), Href: d.Job.URL, External: true, Variant: kit.Secondary, Trailing: cue("external"), Common: kit.Common{Size: kit.SizeSm}})
	}}, func(ctx context.Context) h.Node {
		p.ctx = ctx
		tr := p.tracker
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "job-detail-title"),
			p.toaster.Node(ctx),
			jobsSubnavBar(ctx, ""),
			p.drawn(p.head),
			h.Div(jobsDetailGrid.Sheet(),
				h.Div(jobsDetailMain.Sheet(), widgets.Tabs(ctx, widgets.TabsOpts{
					Label: kit.Lit("Job"), Value: tab, Variant: widgets.TabLine, KeepMounted: true,
					OnChange: func(v string) {
						if rc != nil {
							if v == tabs[0] {
								v = ""
							}
							rc.SetQueries(map[string]string{"tab": v}, router.WithReplace())
						}
					},
					Tabs: []widgets.Tab{
						{ID: "overview", Label: kit.Lit("Overview"), Leading: cue("info"), Body: p.overview},
						{ID: "timeline", Label: kit.Lit("Timeline"), Leading: cue("clock"), Body: p.timeline},
						{ID: "resume", Label: kit.Lit("Résumé"), Leading: cue("file"), Body: p.resumeTab},
						{ID: "prep", Label: kit.Lit("Interview and answers"), Leading: cue("chat"), Body: p.prep},
					},
				})),
				h.Aside(jobsDetailSide.Sheet(), h.Aria("label", "Where it stands"),
					h.Div(jobsPanel.Sheet(),
						h.Div(jobsPart.Sheet(), h.H2(jobsPanelTitle.Sheet(), h.T("Where it stands")), tr.state()),
						tr.choose(ctx, "status", "Stage", jobsStatusOptions()),
						tr.date(ctx, "follow", "Follow up on"),
						tr.snooze(ctx),
						tr.text(ctx, "next", "Next step", 2),
						tr.choose(ctx, "priority", "Priority", jobsPriorityOptions("Not set")),
						tr.date(ctx, "applied", "Applied on"),
						tr.text(ctx, "contact", "Contact", 0),
						tr.choose(ctx, "feeling", "How sure you feel", []kit.Option{
							{Value: "", Label: kit.Lit("Not set")}, {Value: "High", Label: kit.Lit("Very")}, {Value: "Medium", Label: kit.Lit("Somewhat")}, {Value: "Low", Label: kit.Lit("Hardly")}, {Value: "Unsure", Label: kit.Lit("Can't tell")},
						}),
						tr.text(ctx, "notes", "Notes", 3),
					),
				),
			),
		)
	})
}
