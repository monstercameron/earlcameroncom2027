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

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// jobsSentText is a text exactly as it was sent: every line break kept, and a
// long one scrolls in its box, so that the next one stays in reach.
var jobsSentText = typedSheet(css.Decls("box-sizing: border-box; margin: 0; padding: var(--fw-space-sm) var(--fw-space-md); max-block-size: 26rem; overflow-y: auto; scrollbar-width: thin; background: var(--fw-surface-alt); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-sm); white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--fw-text-md); line-height: 1.5; font-variant-numeric: lining-nums"), ds.FocusRing)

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
	after   func()            // runs once, when the next answer is on the page
	texts   []rx.Getter[bool] // the parts of the page with a save button, while they hold unsaved words
}

func (p *jobsPage) unsaved(t *rx.Track) bool { return p.resume.dirty(t) || jobsAny(p.texts) }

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
		if then := p.after; then != nil {
			p.after = nil
			rx.After(p.ctx, 50*time.Millisecond, then)
		}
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

// jobsDeadlineMark says when applications close, or that they have. It is only
// urgent while the application is still to be sent.
func jobsDeadlineMark(j JobCardOut) (tone, text string) {
	if j.Deadline == "" {
		return "", ""
	}
	if _, err := time.Parse(time.DateOnly, j.Deadline); err != nil {
		return "none", "Deadline " + j.Deadline
	}
	if j.Stage != "leads" && j.Stage != "preparing" {
		return "none", "Deadline " + jobsDay(j.Deadline)
	}
	// The server counts the days. Its clock can be on another day than the
	// reader's, and a page that differs from its HTML is drawn from scratch.
	switch left := j.DeadlineInDays; {
	case left < 0:
		return "poor", "Deadline passed " + jobsDay(j.Deadline)
	case left == 0:
		return "poor", "Closes today"
	case left == 1:
		return "fair", "Closes tomorrow"
	case left <= 7:
		return "fair", "Closes in " + jobsDays(left)
	}
	return "none", "Closes " + jobsDay(j.Deadline)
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
	if tone, text := jobsDeadlineMark(j); text != "" {
		facts = append(facts, jobsSignalNode(tone, text))
	}
	for _, n := range jobsSignals(j) {
		facts = append(facts, n)
	}
	var same h.Node = h.None()
	if len(d.DuplicateJobs) > 0 {
		links := []h.Item{jobsNote.Sheet(), h.T("The same application form is also saved for ")}
		for i, twin := range d.DuplicateJobs {
			if i > 0 {
				links = append(links, h.T(", "))
			}
			links = append(links, kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(twin.Company + ", " + twin.Title), Href: fmt.Sprintf("/jobs/%d", twin.JobID)}), h.T(" ("+strings.ToLower(twin.Status)+")"))
		}
		same = h.P(links...)
	}
	return h.Header(jobsPart.Sheet(),
		h.H1(jobsTitle.Sheet(), jobsTitleClamp.Sheet(), h.ID("job-detail-title"), h.Attr("title", j.Title), h.T(j.Title)),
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
		items = append(items, h.P(jobsWebLink(ctx, strings.TrimSuffix(strings.TrimPrefix(c.Website, "https://"), "/"), c.Website, kit.LinkOpts{})))
	}
	return jobsPanelOf("The company", items...)
}

// posting says whether the job is still open, on what evidence, and lets it be
// checked again: by asking the job board, or by saying what the page showed.
func (p *jobsPage) posting(ctx context.Context) h.Node {
	checking, seen, open := rx.New(false), rx.New(""), rx.New(false)
	check := func(result, note string) {
		if checking.Peek() {
			return
		}
		checking.Set(true)
		app.Go(p.ctx, func(ctx context.Context) {
			out, err := JobsCheckPosting.Call(ctx, JobCheckPostingIn{JobID: p.id, Result: result, Note: note})
			checking.Set(false)
			if err != nil {
				jobsFailed(p.toaster, "The posting could not be checked", err)
				return
			}
			open.Set(false)
			seen.Set("")
			p.toaster.Show(jobsCheckedNote(out))
			p.reload()
		})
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

// jobsCheckedNote says what the check found. "Checked" alone would read as good
// news for a posting that is gone.
func jobsCheckedNote(out PostingCheckOut) widgets.Toast {
	note := widgets.Toast{Title: kit.Lit("The posting is open"), Text: kit.Lit(out.Evidence), Tone: widgets.ToneSuccess}
	switch out.Result {
	case "Open":
	case "Closed":
		note.Title, note.Tone = kit.Lit("The posting is closed"), widgets.ToneWarning
	default:
		note.Title, note.Tone = kit.Lit("Could not tell whether it is open"), widgets.ToneInfo
	}
	return note
}

// --- Timeline ---

type jobsMoment struct {
	at, kind, title, text string
	remove                func()
	files                 []JobSubmittedFileOut
	// For an interview or a message, which can be edited: its ID and what the form
	// is filled with, in the order of jobsMomentForm.
	id   int64
	form []string
	put  func(context.Context) error // writes it as it is now
}

// jobsMomentForm is the form of the timeline, for a new entry or an old one.
type jobsMomentForm struct {
	what, when, person, notes, channel, direction, round, outcome *rx.Signal[string]
}

func newJobsMomentForm(status string) *jobsMomentForm {
	f := &jobsMomentForm{rx.New("message"), rx.New(""), rx.New(""), rx.New(""), rx.New("Email"), rx.New("Received"), rx.New("Recruiter screen"), rx.New("")}
	if status == "Interviewing" {
		f.what.Set("interview")
	}
	return f
}

func (f *jobsMomentForm) all() []*rx.Signal[string] {
	return []*rx.Signal[string]{f.what, f.when, f.person, f.notes, f.channel, f.direction, f.round, f.outcome}
}

func (f *jobsMomentForm) values() (out []string) {
	for _, s := range f.all() {
		out = append(out, s.Peek())
	}
	return out
}

func (f *jobsMomentForm) fill(values []string) {
	for i, s := range f.all() {
		s.Set(values[i])
	}
}

// jobsFieldTime is a stored time as a date and time field shows it. Imported
// entries have a day alone, seconds, or a space in the middle.
func jobsFieldTime(at string) string {
	at = strings.Replace(strings.TrimSpace(at), " ", "T", 1)
	if len(at) == len(time.DateOnly) {
		return at + "T00:00"
	}
	return at[:min(len(at), len("2006-01-02T15:04"))]
}

// jobsKeptTime is the time to save: the stored one while the field still shows
// it, so that saving another change does not give a day alone an hour.
func jobsKeptTime(field, stored string) string {
	if len(stored) == len(time.DateOnly) && field == jobsFieldTime(stored) {
		return stored
	}
	return field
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
		put := func(ctx context.Context) error {
			_, err := JobsSaveInterview.Call(ctx, JobInterviewIn{JobID: p.id, RecordID: iv.ID, ScheduledAt: iv.ScheduledAt, Kind: iv.Kind, Interviewer: iv.Interviewer, Outcome: iv.Outcome, Notes: iv.Notes})
			return err
		}
		form := []string{"interview", jobsFieldTime(iv.ScheduledAt), iv.Interviewer, iv.Notes, "Email", "Received", iv.Kind, iv.Outcome}
		out = append(out, jobsMoment{at: iv.ScheduledAt, kind: "interview", title: title, text: text, id: iv.ID, form: form, put: put, remove: func() {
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
		put := func(ctx context.Context) error {
			_, err := JobsSaveComm.Call(ctx, JobCommIn{JobID: p.id, RecordID: cm.ID, OccurredAt: cm.OccurredAt, Channel: cm.Channel, Direction: cm.Direction, Contact: cm.Contact, Notes: cm.Notes})
			return err
		}
		form := []string{"message", jobsFieldTime(cm.OccurredAt), cm.Contact, cm.Notes, firstNonEmptyUI(cm.Channel, "Note"), firstNonEmptyUI(cm.Direction, "Received"), "Recruiter screen", ""}
		out = append(out, jobsMoment{at: cm.OccurredAt, kind: "comm", title: title, text: cm.Notes, id: cm.ID, form: form, put: put, remove: func() {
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
		out = append(out, jobsMoment{at: s.SubmittedAt, kind: "submission", title: "Application sent", text: s.Confirmation, files: s.Files})
	}
	for _, e := range d.Events {
		out = append(out, jobsMoment{at: e.OccurredAt, kind: "event", title: e.Kind, text: e.Detail})
	}
	// Newest first. The times are ISO, some with a "T" and some with a space.
	key := func(m jobsMoment) string { return strings.Replace(m.at, "T", " ", 1) }
	slices.SortStableFunc(out, func(a, b jobsMoment) int { return strings.Compare(key(b), key(a)) })
	return out
}

func jobsMomentEditID(kind string, id int64) string { return fmt.Sprintf("jobs-tl-%s-%d", kind, id) }

func (p *jobsPage) timeline(ctx context.Context) h.Node {
	const firstField = "jobs-tl-notes"
	f, busy := newJobsMomentForm(p.detail.Peek().Job.Status), rx.New(false)
	editing := rx.NewEqual((*jobsMoment)(nil), func(a, b *jobsMoment) bool { return a == b })
	var draft []string // a new entry that was begun, kept while an old one is edited
	p.texts = append(p.texts, func(t *rx.Track) bool {
		now := strings.TrimSpace(f.notes.Get(t) + f.person.Get(t) + f.outcome.Get(t))
		if m := editing.Get(t); m != nil {
			begun := len(draft) > 0 && strings.TrimSpace(draft[2]+draft[3]+draft[7]) != ""
			return begun || !slices.Equal(f.values(), m.form)
		}
		return now != ""
	})
	done := func() {
		rx.Batch(ctx, func() {
			f.fill(draft)
			editing.Set(nil)
		})
	}
	edit := func(m jobsMoment) {
		if editing.Peek() == nil {
			draft = f.values()
		}
		rx.Batch(ctx, func() {
			f.fill(m.form)
			editing.Set(&m)
		})
		rx.After(p.ctx, 50*time.Millisecond, func() { jobsFocusByID(firstField) })
	}
	// The form is far from the entry, so the keyboard goes back to where it was.
	back := func(m *jobsMoment) func() { return func() { jobsFocusByID(jobsMomentEditID(m.kind, m.id)) } }
	save := func() {
		m, record, when := editing.Peek(), int64(0), f.when.Peek()
		if m != nil {
			record, when = m.id, jobsKeptTime(when, m.at)
		}
		var do func(context.Context) error
		said, failed := "Added to the timeline", "Not added to the timeline"
		if f.what.Peek() == "interview" {
			in := JobInterviewIn{JobID: p.id, RecordID: record, ScheduledAt: when, Kind: f.round.Peek(), Interviewer: f.person.Peek(), Outcome: f.outcome.Peek(), Notes: f.notes.Peek()}
			said, failed = "Interview saved", "The interview was not saved"
			do = func(ctx context.Context) error { _, err := JobsSaveInterview.Call(ctx, in); return err }
		} else {
			if strings.TrimSpace(f.notes.Peek()) == "" {
				p.toaster.Show(widgets.Toast{Title: kit.Lit("Say what happened first"), Tone: widgets.ToneWarning})
				jobsFocusByID(firstField)
				return
			}
			in := JobCommIn{JobID: p.id, RecordID: record, OccurredAt: when, Channel: f.channel.Peek(), Direction: f.direction.Peek(), Contact: f.person.Peek(), Notes: f.notes.Peek()}
			if in.Channel == "Note" {
				in.Direction = ""
			}
			do = func(ctx context.Context) error { _, err := JobsSaveComm.Call(ctx, in); return err }
		}
		if m == nil {
			p.save(busy, said, failed, func(ctx context.Context) error { return clearOn(do(ctx), f.when, f.person, f.outcome, f.notes) }, nil)
			return
		}
		p.save(busy, "Changes saved", "The changes were not saved", func(ctx context.Context) error {
			err := do(ctx)
			if err == nil {
				done()
				p.after = back(m)
			}
			return err
		}, m.put)
	}
	is := func(v string) rx.Getter[bool] { return func(t *rx.Track) bool { return f.what.Get(t) == v } }
	// An imported entry can have a kind that is not in the list. It stays what it is.
	opts := func(value *rx.Signal[string], vals ...string) func(*rx.Track) []kit.Option {
		return func(t *rx.Track) (out []kit.Option) {
			all := vals
			if v := value.Get(t); !slices.Contains(vals, v) {
				all = append([]string{v}, vals...)
			}
			for _, v := range all {
				out = append(out, kit.Option{Value: v, Label: kit.Lit(firstNonEmptyUI(v, "Not set"))})
			}
			return out
		}
	}
	return h.Div(jobsDetailMain.Sheet(),
		h.Section(jobsPanel.Sheet(),
			h.Div(jobsBetweenRow.Sheet(),
				h.H2(jobsPanelTitle.Sheet(), h.Text(func(t *rx.Track) string {
					if m := editing.Get(t); m != nil {
						return "Edit: " + m.title
					}
					return "Add to the timeline"
				})),
				h.If(func(t *rx.Track) bool { return editing.Get(t) == nil }, func(ctx context.Context) h.Node {
					return kit.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("What to add"), Value: f.what, Options: []kit.Option{
						{Value: "message", Label: kit.Lit("Message or note")}, {Value: "interview", Label: kit.Lit("Interview")},
					}})
				})),
			h.Div(jobsFieldGrid.Sheet(),
				h.If(is("message"), func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Kind"), Value: f.channel, OptionsFn: opts(f.channel, "Email", "LinkedIn", "Phone", "Application", "Note")})
				}),
				h.If(func(t *rx.Track) bool { return f.what.Get(t) == "message" && f.channel.Get(t) != "Note" }, func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Direction"), Value: f.direction, OptionsFn: opts(f.direction, "Received", "Sent")})
				}),
				h.If(is("interview"), func(ctx context.Context) h.Node {
					return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Round"), Value: f.round, OptionsFn: opts(f.round, "Recruiter screen", "Hiring manager", "Coding", "System design", "Behavioral", "Final loop")})
				}),
				kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit("When"), Kind: kit.DateLocal, Value: f.when, Clearable: true, Validate: jobsFullYear}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Who with"), Value: f.person}),
				h.If(is("interview"), func(ctx context.Context) h.Node {
					return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Outcome"), Placeholder: kit.Lit("Scheduled, passed, waiting"), Value: f.outcome})
				}),
			),
			kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: firstField}, Label: kit.Lit("What happened"), Multiline: true, Rows: 2, AutoGrow: true, Value: f.notes}),
			h.Div(jobsBetweenRow.Sheet(),
				h.Span(jobsNote.Sheet(), h.Text(func(t *rx.Track) string {
					if f.what.Get(t) == "interview" {
						return "An interview without a date shows as “No date yet”."
					}
					return "Without a date, a message is saved as of now."
				})),
				h.Div(jobsInlineRow.Sheet(),
					h.If(func(t *rx.Track) bool { return editing.Get(t) != nil }, func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Cancel"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}, OnClick: func() {
							m := editing.Peek()
							done()
							back(m)()
						}})
					}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
						if editing.Get(t) != nil {
							return "Save changes"
						}
						return "Add"
					}), Leading: cue("check"), Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: save}))),
		),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
			all := p.moments(d)
			if len(all) == 0 {
				return jobsPanelOf("Timeline", h.P(jobsNote.Sheet(), h.T("Nothing has happened yet. Moving the job to another stage is recorded here by itself.")))
			}
			rows := []h.Item{jobsTimeline.Sheet()}
			for _, m := range all {
				var change, remove h.Node = h.None(), h.None()
				if m.remove != nil {
					name := m.title + ", " + firstNonEmptyUI(jobsDay(m.at), "no date yet") // two emails read the same without the day
					change = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Leading: cue("edit"), IconOnly: true, Variant: kit.Ghost, OnClick: func() { edit(m) },
						Common: kit.Common{ID: jobsMomentEditID(m.kind, m.id), Size: kit.SizeSm, AriaLabel: kit.Lit("Edit " + name)}})
					remove = kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), IconOnly: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete " + name)}, OnClick: func() {
						if now := editing.Peek(); now != nil && now.kind == m.kind && now.id == m.id {
							done()
						}
						m.remove()
					}})
				}
				rows = append(rows, h.Li(jobsTimelineRow.Sheet(), h.Data("jobs-tl", m.kind),
					h.Div(jobsTimelineTop.Sheet(), h.Strong(h.T(m.title)), h.Div(jobsInlineRow.Sheet(), h.Span(jobsWhen.Sheet(), h.T(firstNonEmptyUI(jobsDay(m.at), "No date yet"))), change, remove)),
					h.WhenItem(m.text != "", h.P(jobsProse.Sheet(), h.T(m.text))),
					jobsSentFiles(ctx, m.files)))
			}
			return jobsPanelOf("Timeline", h.Ol(rows...))
		}),
		p.log(ctx),
	)
}

// jobsSentFiles are links to the files as they went out, or nothing.
func jobsSentFiles(ctx context.Context, files []JobSubmittedFileOut) h.Node {
	if len(files) == 0 {
		return h.None()
	}
	items := []h.Item{jobsInlineRow.Sheet(), h.Role("group"), h.Aria("label", "Files sent")}
	for _, f := range files {
		what := "résumé"
		if f.Kind == "letter" {
			what = "cover letter"
		}
		items = append(items, kit.Link(ctx, kit.LinkOpts{
			// Download also keeps the router from opening the file as a page.
			Label: kit.Lit(f.Filename), Href: f.DownloadURL, Download: f.Filename, Leading: cue("download"), Standalone: true,
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Download the " + what + " sent, " + f.Filename)},
		}))
	}
	return h.Div(items...)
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
	drafts, busy := make([]*jobsFlowDraft, 0, 5), rx.New(false)
	for _, text := range []string{in.CompanySummary, in.JobSummary, in.FitNotes, in.Notes, in.Sources} {
		drafts = append(drafts, newJobsFlowDraft(text))
	}
	dirty := func(t *rx.Track) bool {
		return slices.ContainsFunc(drafts, func(d *jobsFlowDraft) bool { return d.changed(t) })
	}
	p.texts = append(p.texts, dirty)
	field := func(label string, i int) h.Node {
		return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), Multiline: true, Rows: 3, AutoGrow: true, Value: drafts[i].value})
	}
	return jobsPanelOf("Research log",
		h.P(jobsNote.Sheet(), h.T("What you found out while applying, to read again before an interview.")),
		h.Div(jobsSplit2.Sheet(), field("The company", 0), field("The job", 1), field("Fit and gaps, with evidence", 2), field("Notes and reflections", 3)),
		field("Sources", 4),
		h.Div(jobsBetweenRow.Sheet(), jobsUnsavedNote(dirty), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save research log"), Leading: cue("check"), Variant: kit.Secondary, Busy: busy.Get, OnClick: func() {
			text := make([]string, len(drafts))
			for i, d := range drafts {
				text[i] = d.value.Peek()
			}
			p.save(busy, "Research log saved", "The research log was not saved", func(ctx context.Context) error {
				_, err := JobsSaveLog.Call(ctx, JobLogIn{JobID: p.id, CompanySummary: text[0], JobSummary: text[1], FitNotes: text[2], Notes: text[3], Sources: text[4]})
				if err == nil {
					for i, d := range drafts {
						d.stored.Set(text[i])
					}
				}
				return err
			}, nil)
		}, Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return !dirty(t) }}})),
	)
}

// jobsUnsavedNote says that a form with a save button holds something new.
func jobsUnsavedNote(dirty rx.Getter[bool]) h.Node {
	return h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
		if dirty(t) {
			return "Not saved yet"
		}
		return ""
	}))
}

// --- Documents: the résumé and the cover letter ---

func (p *jobsPage) resumeTab(ctx context.Context) h.Node {
	d := p.detail.Peek()
	doc := jobsResumeDoc(d)
	title := strings.TrimSpace(d.Job.Company + " " + d.Job.Title)
	docID := int64(0)
	if doc != nil {
		docID, title = doc.ID, doc.Title
	}
	id, name, variant, busy := rx.New(docID), rx.New(title), rx.New(d.Job.ResumeVariant), rx.New(false)
	savedName, savedVariant := rx.New(title), rx.New(d.Job.ResumeVariant)
	labels := func(t *rx.Track) bool {
		return name.Get(t) != savedName.Get(t) || variant.Get(t) != savedVariant.Get(t)
	}
	p.texts = append(p.texts, labels)
	r := p.resume
	dirty := func(t *rx.Track) bool { return r.dirty(t) || labels(t) }
	save := func() {
		text, called, label := r.text.Peek(), name.Peek(), variant.Peek()
		p.save(busy, "Résumé saved", "The résumé was not saved", func(ctx context.Context) error {
			out, err := JobsSaveDoc.Call(ctx, JobDocIn{JobID: p.id, RecordID: id.Peek(), Kind: "Resume", Title: called, Content: text, Variant: label})
			if err == nil {
				savedName.Set(called)
				savedVariant.Set(label)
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
					jobsCopy(ctx, p.toaster, "résumé", r.text),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save résumé"), Leading: cue("check"), Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), OnClick: save,
						// The copy of the base résumé can be saved as it is.
						Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return id.Get(t) != 0 && !dirty(t) }}}),
				),
			),
			h.Div(jobsFieldGrid.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name of the document"), Value: name}),
				kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{Description: kit.Lit("Analytics compares the replies each version gets.")}, Label: kit.Lit("Version label"), Placeholder: kit.Lit("Go platform"), Value: variant}),
			),
			r.node(ctx, "Résumé text"),
		),
		h.WhenItem(strings.TrimSpace(d.BaseResume) != "", jobsPanelOf("Changes from the base résumé", r.changes(ctx, d.BaseResume))),
		p.letter(ctx),
	)
}

// jobsLetters are the job's cover letters, the one saved last first.
func jobsLetters(d JobDetailOut) []JobDocOut {
	var out []JobDocOut
	for _, doc := range d.Documents {
		if strings.EqualFold(doc.Kind, "Cover letter") {
			out = append(out, doc)
		}
	}
	return out
}

// jobsLetterTitle is a name for a new letter that no other one has. The server
// takes a second letter of the same name for a new version of the first.
func jobsLetterTitle(company string, have []JobDocOut) string {
	base := strings.TrimSpace(company + " cover letter")
	name := base
	for n := 2; jobsHasLetter(have, 0, name); n++ {
		name = base + " " + strconv.Itoa(n)
	}
	return name
}

// jobsHasLetter says whether a letter other than id has the name.
func jobsHasLetter(have []JobDocOut, id int64, name string) bool {
	return slices.ContainsFunc(have, func(doc JobDocOut) bool {
		return doc.ID != id && strings.TrimSpace(doc.Title) == strings.TrimSpace(name)
	})
}

// letter writes the job's cover letters. Most jobs have one or none, so the
// choice between them only shows once there is one to choose.
func (p *jobsPage) letter(ctx context.Context) h.Node {
	d := p.detail.Peek()
	first := JobDocOut{Title: jobsLetterTitle(d.Job.Company, nil)}
	if have := jobsLetters(d); len(have) > 0 {
		first = have[0]
	}
	id, busy := rx.New(first.ID), rx.New(false)
	title, savedTitle := rx.New(first.Title), rx.New(first.Title)
	text, savedText := rx.New(first.Content), rx.New(first.Content)
	picked := rx.New(strconv.FormatInt(first.ID, 10))
	dirty := func(t *rx.Track) bool { return title.Get(t) != savedTitle.Get(t) || text.Get(t) != savedText.Get(t) }
	p.texts = append(p.texts, dirty)
	show := func(doc JobDocOut) {
		rx.Batch(ctx, func() {
			id.Set(doc.ID)
			picked.Set(strconv.FormatInt(doc.ID, 10))
			title.Set(doc.Title)
			savedTitle.Set(doc.Title)
			text.Set(doc.Content)
			savedText.Set(doc.Content)
		})
	}
	save := func() {
		doc := JobDocOut{ID: id.Peek(), Title: strings.TrimSpace(title.Peek()), Content: text.Peek()}
		have := jobsLetters(p.detail.Peek())
		if doc.Title == "" {
			doc.Title = jobsLetterTitle(d.Job.Company, have)
			title.Set(doc.Title)
		}
		if jobsHasLetter(have, doc.ID, doc.Title) {
			p.toaster.Show(widgets.Toast{Title: kit.Lit("Another letter for this job has that name"), Text: kit.Lit("Give this one its own name, then save it."), Tone: widgets.ToneWarning})
			return
		}
		p.save(busy, "Cover letter saved", "The cover letter was not saved", func(ctx context.Context) error {
			out, err := JobsSaveDoc.Call(ctx, JobDocIn{JobID: p.id, RecordID: doc.ID, Kind: "Cover letter", Title: doc.Title, Content: doc.Content})
			if err == nil {
				id.Set(out.DocumentID)
				picked.Set(strconv.FormatInt(out.DocumentID, 10))
				savedTitle.Set(doc.Title)
				savedText.Set(doc.Content)
			}
			return err
		}, nil)
	}
	return h.Section(jobsPanel.Sheet(), h.Aria("labelledby", "jobs-letter-title"),
		h.Div(jobsBetweenRow.Sheet(),
			h.H2(jobsPanelTitle.Sheet(), h.ID("jobs-letter-title"), h.T("Cover letter")),
			h.Div(jobsInlineRow.Sheet(),
				jobsCopy(ctx, p.toaster, "cover letter", text),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save cover letter"), Leading: cue("check"), Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), OnClick: save,
					Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return strings.TrimSpace(text.Get(t)) == "" }}}),
			),
		),
		h.If(func(t *rx.Track) bool { return len(jobsLetters(p.detail.Get(t))) > 0 }, func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{
				Label: kit.Lit("Letter"), Value: picked,
				// Opening another letter would drop what is not saved in this one.
				Common: kit.Common{Disabled: func(t *rx.Track) bool { return dirty(t) || busy.Get(t) }, Description: kit.Fn(func(t *rx.Track) string {
					if dirty(t) {
						return "Save or discard the changes to open another one."
					}
					return ""
				})},
				OptionsFn: func(t *rx.Track) (out []kit.Option) {
					for _, doc := range jobsLetters(p.detail.Get(t)) {
						out = append(out, kit.Option{Value: strconv.FormatInt(doc.ID, 10), Label: kit.Lit(doc.Title)})
					}
					return append(out, kit.Option{Value: "0", Label: kit.Lit("New letter")})
				},
				OnChange: func(v string) {
					have := jobsLetters(p.detail.Peek())
					for _, doc := range have {
						if strconv.FormatInt(doc.ID, 10) == v {
							show(doc)
							return
						}
					}
					show(JobDocOut{Title: jobsLetterTitle(d.Job.Company, have)})
				},
			})
		}),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Name of the letter"), Value: title}),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Cover letter text"), Multiline: true, Rows: 12, AutoGrow: true, Value: text}),
		h.Div(jobsBetweenRow.Sheet(),
			h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
				words := jobsCount(len(strings.Fields(text.Get(t))), "word", "words")
				switch {
				case dirty(t):
					return words + ", not saved yet"
				case id.Get(t) == 0:
					return "Not written yet"
				}
				return words + ", saved"
			})),
			h.If(dirty, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Discard changes"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}, OnClick: func() {
					title.Set(savedTitle.Peek())
					text.Set(savedText.Peek())
				}})
			}),
		),
	)
}

// --- Interview preparation and answers ---

var jobsStandingLabels = []struct{ key, label string }{
	{"work_authorization", "Work authorization"}, {"availability", "Availability"}, {"relocation", "Relocation"}, {"workplace", "Workplace"},
	{"salary_expectations", "Salary expectations"}, {"education", "Education"}, {"twitter_or_x", "Twitter or X"}, {"demographics", "Demographics"},
}

// jobsPrep is the round being prepared for and the application that is looked
// at. Until one of them is chosen, both follow the page.
type jobsPrep struct {
	p      *jobsPage
	data   *rx.Signal[JobPrepOut]
	round  *rx.Signal[string]
	sent   *rx.Signal[string] // the ID of a submission
	busy   *rx.Signal[bool]
	chosen bool
	asked  int
}

func newJobsPrep(ctx context.Context, p *jobsPage) *jobsPrep {
	r := &jobsPrep{p: p, data: rx.NewEqual(JobPrepOut{}, func(a, b JobPrepOut) bool { return false }), round: rx.New(""), sent: rx.New(""), busy: rx.New(false)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		p.rev.Get(t)
		if r.chosen {
			r.ask()
			return
		}
		r.show(p.detail.Peek().Prep)
	})
	return r
}

func (r *jobsPrep) show(out JobPrepOut) {
	r.data.Set(out)
	r.round.Set(out.Round)
	r.sent.Set("")
	if out.Submission != nil {
		r.sent.Set(strconv.FormatInt(out.Submission.ID, 10))
	}
}

func (r *jobsPrep) choose(string) {
	r.chosen = true
	r.ask()
}

// ask reads the chosen round and submission. Only the last question counts, and
// a failed one puts the choice back to what is on the page.
func (r *jobsPrep) ask() {
	r.asked++
	mine := r.asked
	sent, _ := strconv.ParseInt(r.sent.Peek(), 10, 64)
	in := JobPrepIn{JobID: r.p.id, Round: r.round.Peek(), SubmissionID: sent}
	r.busy.Set(true)
	app.Go(r.p.ctx, func(ctx context.Context) {
		out, err := JobsPrep.Call(ctx, in)
		if mine != r.asked {
			return
		}
		r.busy.Set(false)
		if err != nil {
			jobsFailed(r.p.toaster, "The preparation could not be read", err)
			out = r.data.Peek()
		}
		r.show(out)
	})
}

// questions are what a round is likely to ask, beside the work that answers it.
func (r *jobsPrep) questions(ctx context.Context) h.Node {
	var rounds []kit.Option
	for _, name := range r.data.Peek().AvailableRounds {
		rounds = append(rounds, kit.Option{Value: name, Label: kit.Lit(name)})
	}
	// Drawn again only when the words change, not with every save on the page.
	part := func(key func(JobPrepOut) string, draw func(context.Context, JobPrepOut) h.Node) h.Node {
		return h.Key(func(t *rx.Track) string { return key(r.data.Get(t)) }, func(ctx context.Context, _ string) h.Node { return draw(ctx, r.data.Peek()) })
	}
	return h.Div(jobsSplit2.Sheet(), h.BindAttr("aria-busy", func(t *rx.Track) string { return jobsBoolAttr(r.busy.Get(t)) }),
		jobsPanelOf("Likely questions",
			kit.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Interview round"), Value: r.round, Options: rounds, Wrap: true, OnChange: r.choose}),
			part(func(d JobPrepOut) string { return fmt.Sprint(d.Round, d.Scheduled, d.Questions) }, func(_ context.Context, d JobPrepOut) h.Node {
				list := []h.Item{jobsQuestions.Sheet(), h.Aria("label", d.Round+" questions")}
				for _, q := range d.Questions {
					list = append(list, h.Li(h.T(q)))
				}
				note := "No interview is on the timeline yet."
				if d.Scheduled != "" {
					note = "Interview on " + jobsDay(d.Scheduled) + "."
				}
				return h.Div(jobsPart.Sheet(), h.P(jobsNote.Sheet(), h.T(note)), h.Ol(list...))
			}),
		),
		jobsPanelOf("Your work that answers them", part(func(d JobPrepOut) string { return fmt.Sprint(d.Examples) }, func(_ context.Context, d JobPrepOut) h.Node {
			if len(d.Examples) == 0 {
				return h.P(jobsNote.Sheet(), h.T("Add results from your work to the profile, and those that suit this job appear here."))
			}
			stories := []h.Item{jobsRecords.Sheet()}
			for _, ex := range d.Examples {
				stories = append(stories, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"), h.Div(jobsRecordT.Sheet(), h.P(jobsProse.Sheet(), h.T(ex.Bullet)), h.P(jobsNote.Sheet(), h.T(strings.ReplaceAll(ex.Source, " · ", ", "))))))
			}
			return h.Ul(stories...)
		})),
	)
}

// submission shows what an application said when it was sent, whatever has been
// changed in the documents since.
func (r *jobsPrep) submission(ctx context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return r.data.Get(t).Submission != nil }, func(ctx context.Context) h.Node {
		return jobsPanelOf("What you sent",
			h.P(jobsNote.Sheet(), h.T("Kept as it was on the day. Later changes to your documents don't show here.")),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Application"), Value: r.sent, OnChange: r.choose, OptionsFn: func(t *rx.Track) (out []kit.Option) {
				for _, s := range r.data.Get(t).Submissions {
					name := firstNonEmptyUI(jobsDay(s.SubmittedAt), "No date")
					if s.ResumeName != "" {
						name += ", " + s.ResumeName
					}
					out = append(out, kit.Option{Value: strconv.FormatInt(s.ID, 10), Label: kit.Lit(name)})
				}
				return out
			}}),
			// A submission never changes, so its texts stay open while the page saves.
			h.Key(func(t *rx.Track) int64 {
				if s := r.data.Get(t).Submission; s != nil {
					return s.ID
				}
				return 0
			}, func(ctx context.Context, _ int64) h.Node {
				s := r.data.Peek().Submission
				if s == nil {
					return h.None()
				}
				items := []h.Item{jobsPart.Sheet(), h.P(jobsProse.Sheet(), h.T(firstNonEmptyUI(s.Confirmation, "No confirmation was noted."))), jobsSentFiles(ctx, s.Files)}
				some := false
				for _, x := range []struct{ title, name, text string }{{"Résumé", s.ResumeName, s.ResumeText}, {"Cover letter", s.LetterName, s.LetterText}, {"Answers", "", s.Answers}} {
					if strings.TrimSpace(x.text) == "" {
						continue
					}
					some = true
					title := x.title + " as sent"
					summary := title
					if x.name != "" {
						summary += ", " + x.name
					}
					items = append(items, kit.Disclosure(ctx, kit.DisclosureOpts{Quiet: true, Summary: kit.Lit(summary), Body: func(context.Context) h.Node {
						return h.Div(jobsSentText.Sheet(), h.TabIndex(0), h.Role("region"), h.Aria("label", title), h.T(x.text))
					}}))
				}
				if !some {
					items = append(items, h.P(jobsNote.Sheet(), h.T("The text of the documents was not kept with this application.")))
				}
				return h.Div(items...)
			}),
		)
	})
}

// answersDone is the last word on the form's questions: every one is recorded
// and checked.
func (p *jobsPage) answersDone(ctx context.Context) h.Node {
	done, busy := rx.New(false), rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) {
		p.rev.Get(t)
		if !busy.Peek() {
			done.Set(p.detail.Peek().AnswersComplete)
		}
	})
	return h.Div(jobsRule.Sheet(), kit.Checkbox(ctx, kit.CheckboxOpts{
		Label: kit.Lit("All form answers recorded & verified"), Checked: done,
		Common: kit.Common{Disabled: busy.Get, Description: kit.Lit("Leave it off while a question on the form is still open.")},
		OnChange: func(v bool) {
			said := "Answers marked as complete"
			if !v {
				said = "Answers marked as not complete"
			}
			p.save(busy, said, "The change was not saved", func(ctx context.Context) error {
				_, err := JobsCompleteAnswers.Call(ctx, JobCompleteAnswersIn{JobID: p.id, Complete: v})
				if err != nil {
					done.Set(!v)
				}
				return err
			}, nil)
		},
	}))
}

func (p *jobsPage) prep(ctx context.Context) h.Node {
	round := newJobsPrep(ctx, p)
	question, answer, busy := rx.New(""), rx.New(""), rx.New(false)
	changing := rx.New(JobAnswerOut{}) // the answer that is being edited, or none
	formURL, formAct, formBusy := newJobsFlowDraft(p.detail.Peek().FormURL), newJobsFlowDraft(p.detail.Peek().FormAction), rx.New(false)
	formDirty := func(t *rx.Track) bool { return formURL.changed(t) || formAct.changed(t) }
	p.texts = append(p.texts, formDirty, func(t *rx.Track) bool {
		a := changing.Get(t)
		return strings.TrimSpace(question.Get(t)) != strings.TrimSpace(a.Question) || strings.TrimSpace(answer.Get(t)) != strings.TrimSpace(a.Answer)
	})
	change := func(a JobAnswerOut) {
		rx.Batch(ctx, func() {
			changing.Set(a)
			question.Set(a.Question)
			answer.Set(a.Answer)
		})
	}
	const answerField = "jobs-answer-text"
	editID := func(a JobAnswerOut) string { return fmt.Sprintf("jobs-answer-%d", a.ID) }
	saveAnswer := func() {
		old := changing.Peek()
		in := JobAnswerIn{JobID: p.id, RecordID: old.ID, Question: question.Peek(), Answer: answer.Peek()}
		said, undo := "Answer added", (func(context.Context) error)(nil)
		if old.ID != 0 {
			said = "Answer changed"
			undo = func(ctx context.Context) error {
				_, err := JobsSaveAnswer.Call(ctx, JobAnswerIn{JobID: p.id, RecordID: old.ID, Question: old.Question, Answer: old.Answer})
				return err
			}
		}
		p.save(busy, said, "The answer was not saved", func(ctx context.Context) error {
			_, err := JobsSaveAnswer.Call(ctx, in)
			if err == nil {
				change(JobAnswerOut{})
				if old.ID != 0 {
					p.after = func() { jobsFocusByID(editID(old)) }
				}
			}
			return err
		}, undo)
	}
	return h.Div(jobsDetailMain.Sheet(),
		round.questions(ctx),
		round.submission(ctx),
		p.drawn(func(ctx context.Context, d JobDetailOut) h.Node {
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
			return jobsPanelOf("Answers every form asks for", always)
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
						h.Div(jobsInlineRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Leading: cue("edit"), IconOnly: true, Variant: kit.Ghost, OnClick: func() {
							change(a)
							jobsFocusByID(answerField)
						}, Common: kit.Common{ID: editID(a), Size: kit.SizeSm, AriaLabel: kit.Lit("Edit the answer to: " + a.Question)}}), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Leading: cue("trash"), IconOnly: true, Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Delete the answer to: " + a.Question)}, OnClick: func() {
							if changing.Peek().ID == a.ID {
								change(JobAnswerOut{})
							}
							p.save(nil, "Answer deleted", "The answer was not deleted", func(ctx context.Context) error {
								_, err := JobsDeleteAnswer.Call(ctx, JobAnswerDelIn{JobID: p.id, RecordID: a.ID})
								return err
							}, func(ctx context.Context) error {
								_, err := JobsSaveAnswer.Call(ctx, JobAnswerIn{JobID: p.id, Question: a.Question, Answer: a.Answer})
								return err
							})
						}}))))
				}
				return h.Ul(rows...)
			}),
			h.Div(jobsPart.Sheet(), jobsRule.Sheet(),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Question"), Value: question}),
				kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: answerField}, Label: kit.Lit("Your answer"), Multiline: true, Rows: 2, AutoGrow: true, Value: answer}),
				h.Div(jobsInlineRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if changing.Get(t).ID != 0 {
						return "Save answer"
					}
					return "Add answer"
				}), Leading: cue("check"), Variant: kit.Secondary, Busy: busy.Get, OnClick: saveAnswer, Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool {
					return strings.TrimSpace(question.Get(t)) == "" || strings.TrimSpace(answer.Get(t)) == ""
				}}}), h.If(func(t *rx.Track) bool { return changing.Get(t).ID != 0 }, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Cancel"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}, OnClick: func() {
						old := changing.Peek()
						change(JobAnswerOut{})
						jobsFocusByID(editID(old))
					}})
				})),
			),
			p.answersDone(ctx),
		),
		h.Div(jobsSplit2.Sheet(),
			jobsPanelOf("Where the form is",
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Address of the employer's form"), Kind: kit.KindURL, Placeholder: kit.Lit("https://"), Value: formURL.value}),
				kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("What is left to do there"), Placeholder: kit.Lit("Review and send"), Value: formAct.value}),
				h.Div(jobsBetweenRow.Sheet(), jobsUnsavedNote(formDirty), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save form progress"), Leading: cue("check"), Variant: kit.Secondary, Busy: formBusy.Get, OnClick: func() {
					act, at := formAct.value.Peek(), formURL.value.Peek()
					p.save(formBusy, "Form progress saved", "The form progress was not saved", func(ctx context.Context) error {
						_, err := JobsSaveFormProgress.Call(ctx, JobFormProgIn{JobID: p.id, Action: act, FormURL: at})
						if err == nil {
							formAct.stored.Set(act)
							formURL.stored.Set(at)
						}
						return err
					}, nil)
				}, Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return !formDirty(t) }}})),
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

	jobsLeaveGuard(ctx, rc, p.unsaved)

	tabs := []string{"overview", "timeline", "resume", "prep"}
	tab := rx.New(tabs[0])
	if rc != nil && slices.Contains(tabs, rc.PeekQuery("tab")) {
		tab.Set(rc.PeekQuery("tab"))
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: d.Job.Title + " at " + d.Job.Company, Crumb: d.Job.Company, Actions: func(ctx context.Context) h.Node {
		posting := jobsWebURL(d.Job.URL)
		if posting == "" {
			return h.None()
		}
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open posting"), Href: posting, External: true, Variant: kit.Secondary, Trailing: cue("external"), Common: kit.Common{Size: kit.SizeSm}})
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
						{ID: "resume", Label: kit.Lit("Documents"), Leading: cue("file"), Body: p.resumeTab},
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
						tr.date(ctx, "deadline", "Application deadline"),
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
