package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// jobsResume edits a résumé: the base one on the profile page, and a job's own
// on its page. It is checked while it is written, without being saved.
type jobsResume struct {
	ctx     context.Context
	toaster *widgets.Toaster
	jobID   int64 // 0 for the base résumé
	text    *rx.Signal[string]
	saved   *rx.Signal[string]
	check   *rx.Signal[*ResumeCheckOut]
	view    *rx.Signal[string]
	wait    jobsPause
	asked   int
}

func newJobsResume(ctx context.Context, toaster *widgets.Toaster, jobID int64, text string, check *ResumeCheckOut) *jobsResume {
	return &jobsResume{
		ctx: ctx, toaster: toaster, jobID: jobID, text: rx.New(text), saved: rx.New(text), view: rx.New("write"),
		check: rx.NewEqual(check, func(a, b *ResumeCheckOut) bool { return false }),
	}
}

func (r *jobsResume) dirty(t *rx.Track) bool { return r.text.Get(t) != r.saved.Get(t) }

// put replaces the text and checks it at once.
func (r *jobsResume) put(text string) {
	r.text.Set(text)
	r.audit()
}

func (r *jobsResume) audit() {
	r.wait.cancel()
	r.asked++
	mine, text := r.asked, r.text.Peek()
	app.Go(r.ctx, func(ctx context.Context) {
		out, err := JobsAuditResume.Call(ctx, JobAuditIn{JobID: r.jobID, Content: text})
		if mine != r.asked {
			return
		}
		if err != nil {
			jobsFailed(r.toaster, "The résumé could not be checked", err)
			return
		}
		r.check.Set(&out.Check)
	})
}

// node is the text beside its check.
func (r *jobsResume) node(ctx context.Context, label string) h.Node {
	return h.Div(jobsResumeCols.Sheet(),
		h.Div(jobsPart.Sheet(),
			h.Div(jobsBetweenRow.Sheet(),
				kit.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Lit("Résumé view"), Value: r.view, Options: []kit.Option{
					{Value: "write", Label: kit.Lit("Write")}, {Value: "preview", Label: kit.Lit("Preview")},
				}}),
				h.Span(jobsNote.Sheet(), h.Role("status"), h.Text(func(t *rx.Track) string {
					if r.dirty(t) {
						return "Not saved yet"
					}
					return "Saved"
				})),
			),
			h.IfElse(func(t *rx.Track) bool { return r.view.Get(t) == "write" }, func(ctx context.Context) h.Node {
				return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(label), HideLabel: true, Multiline: true, Rows: 28, Value: r.text, OnInput: func(string) {
					r.wait.then(r.ctx, 700*time.Millisecond, r.audit)
				}})
			}, func(ctx context.Context) h.Node {
				return h.Key(r.text.Get, func(_ context.Context, text string) h.Node { return jobsPaper(text) })
			}),
		),
		h.Key(r.checkRev, func(ctx context.Context, _ string) h.Node {
			c := r.check.Peek()
			if c == nil {
				return h.P(jobsNote.Sheet(), h.T("Write something, and the check appears here."))
			}
			return jobsAuditPanel(ctx, *c)
		}),
	)
}

func (r *jobsResume) checkRev(t *rx.Track) string {
	c := r.check.Get(t)
	if c == nil {
		return ""
	}
	rev := fmt.Sprint(c.Errors, c.Warnings, c.Passes, c.Words, c.Pages)
	// Field by field: printed whole, a count is its address, which is new each time.
	for _, q := range c.Requirements {
		rev += fmt.Sprintf("|%q", []string{q.Requirement, q.Priority, q.Status, q.Snippet, q.Note, jobsEvidenceHint(q)})
	}
	return rev
}

// --- The check ---

// jobsAuditPanel sorts the findings by what they cost: what a parser stumbles
// over, what is worth another look, and what is fine and needs no reading.
func jobsAuditPanel(ctx context.Context, c ResumeCheckOut) h.Node {
	tone, verdict := "good", "Ready to send"
	switch {
	case len(c.Errors) > 0:
		tone, verdict = "poor", jobsCount(len(c.Errors), "problem to fix", "problems to fix")
	case len(c.Warnings) > 0:
		tone, verdict = "fair", "Sendable, "+jobsCount(len(c.Warnings), "thing to look at", "things to look at")
	}
	facts := []string{jobsCount(c.Words, "word", "words"), jobsCount(c.Pages, "page", "pages")}
	if c.RequiredTotal > 0 {
		facts = append(facts, fmt.Sprintf("%d of %d required skills", c.RequiredFound, c.RequiredTotal))
	}
	if c.PreferredTotal > 0 {
		facts = append(facts, fmt.Sprintf("%d of %d preferred", c.PreferredFound, c.PreferredTotal))
	}
	out := []h.Item{jobsPart.Sheet(), h.Aria("label", "Résumé check"),
		h.Div(jobsBetweenRow.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("Résumé check")), jobsSignalNode(tone, verdict)),
		h.P(jobsNote.Sheet(), h.T(strings.Join(facts, ", "))),
	}
	list := func(kind string, lines []string) h.Node {
		items := []h.Item{jobsAuditList.Sheet()}
		for _, l := range lines {
			mark := cue("check")
			word := "Fine: "
			switch kind {
			case "error":
				mark, word = cue("error"), "Problem: "
			case "warn":
				mark, word = cue("warning"), "Look at: "
			}
			items = append(items, h.Li(jobsAuditItem.Sheet(), h.Data("jobs-audit", kind), h.Span(jobsAuditGlyph.Sheet(), mark(ctx)), h.Span(jobsSrText(word), h.T(l))))
		}
		return h.Ul(items...)
	}
	if len(c.Errors) > 0 {
		out = append(out, list("error", c.Errors))
	}
	if len(c.Warnings) > 0 {
		out = append(out, list("warn", c.Warnings))
	}
	if len(c.Passes) > 0 {
		out = append(out, kit.Disclosure(ctx, kit.DisclosureOpts{Quiet: true, Summary: kit.Lit(jobsCount(len(c.Passes), "rule passed", "rules passed")), Body: func(context.Context) h.Node { return list("pass", c.Passes) }}))
	}
	if len(c.Requirements) > 0 {
		out = append(out, jobsEvidence(ctx, c.Requirements))
	}
	return h.Section(out...)
}

// jobsEvidenceHint is what else is known about a skill: how many of a list the
// résumé shows, and where it is named without showing that it was used.
func jobsEvidenceHint(r ReqEvidenceOut) string {
	var out []string
	if c := r.Count; c != nil {
		out = append(out, fmt.Sprintf("The posting asks for at least %d of these, and the résumé shows %d.", c.Minimum, c.Matched))
	}
	if len(r.ContextFields) > 0 {
		out = append(out, "It is only named in the "+strings.Join(r.ContextFields, " and the ")+", which doesn't show experience with it.")
	}
	return strings.Join(out, " ")
}

// jobsEvidence says for each skill of the posting whether the résumé shows it,
// and in which line.
func jobsEvidence(ctx context.Context, reqs []ReqEvidenceOut) h.Node {
	groups := []struct{ is, has, title string }{
		{"missing", "no", "Not in the résumé or the profile"}, {"profile", "partly", "In the profile, not in the résumé"},
		{"partial", "partly", "Only partly in the résumé"}, {"found", "yes", "In the résumé"},
	}
	by := map[string][]ReqEvidenceOut{}
	for _, r := range reqs {
		is := "missing"
		switch r.Status {
		case "exact", "alias":
			is = "found"
		case "partial", "profile", "review":
			is = r.Status
		}
		by[is] = append(by[is], r)
	}
	name := func(r ReqEvidenceOut) string {
		if r.Priority == "Preferred" {
			return r.Requirement + " (nice to have)"
		}
		return r.Requirement
	}
	out := []h.Item{jobsPart.Sheet(), jobsRule.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("Skills the posting asks for"))}
	// What the check can't settle comes first, as only a person can: whether an
	// exam that is being prepared for counts, or a posting's own way of counting.
	if review := by["review"]; len(review) > 0 {
		rows := []h.Item{jobsRecords.Sheet()}
		for _, r := range review {
			why := r.Note
			switch {
			case why != "":
			case r.Snippet != "":
				why = "This line mentions it, but may not show that you have it."
			default:
				why = "The check could not tell whether the résumé covers this."
			}
			hint := jobsEvidenceHint(r)
			rows = append(rows, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"),
				h.Div(jobsRecordT.Sheet(), h.Strong(h.T(name(r))), h.P(jobsNote.Sheet(), h.T(why)),
					h.WhenItem(hint != "", h.P(jobsNote.Sheet(), h.T(hint))),
					h.WhenItem(r.Snippet != "", h.P(jobsNote.Sheet(), h.T("In the résumé: "+r.Snippet)))),
				widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Review"), Tone: widgets.ToneWarning, Common: kit.Common{Size: kit.SizeSm}})))
		}
		out = append(out, h.P(jobsNote.Sheet(), h.T("Check these yourself")), h.Ul(rows...))
	}
	for _, g := range groups {
		if len(by[g.is]) == 0 {
			continue
		}
		var chips []JobReqOut
		for _, r := range by[g.is] {
			chips = append(chips, JobReqOut{Name: name(r), OwnerHas: g.has})
		}
		out = append(out, h.P(jobsNote.Sheet(), h.T(g.title)), jobsSkillList(g.title, chips))
		for _, r := range by[g.is] {
			if hint := jobsEvidenceHint(r); hint != "" && g.is != "found" {
				out = append(out, h.P(jobsNote.Sheet(), h.Strong(h.T(r.Requirement+": ")), h.T(hint)))
			}
		}
	}
	rows := []h.Item{jobsRecords.Sheet()}
	for _, r := range reqs {
		if r.Snippet != "" && r.Status != "review" {
			rows = append(rows, h.Li(jobsRecord.Sheet(), h.Data("jobs-record", "true"), h.Div(jobsRecordT.Sheet(), h.Strong(h.T(r.Requirement)), h.P(jobsNote.Sheet(), h.T(r.Snippet)))))
		}
	}
	if len(rows) > 1 {
		out = append(out, kit.Disclosure(ctx, kit.DisclosureOpts{Quiet: true, Summary: kit.Lit("Where each one was found"), Body: func(context.Context) h.Node { return h.Ul(rows...) }}))
	}
	return h.Section(out...)
}

// --- The page as it will print ---

// jobsResumeHeading says whether a line is a section heading, as the exports
// (jobs.ParseResume) read it.
func jobsResumeHeading(s string) bool {
	letters := 0
	for _, r := range s {
		switch {
		case unicode.IsUpper(r):
			letters++
		case !strings.ContainsRune(" &/,-:", r):
			return false
		}
	}
	return letters >= 3 && len(s) <= 41
}

// jobsPaper draws a résumé the way the PDF lays it out.
func jobsPaper(text string) h.Node {
	page := []h.Item{jobsResumePaper.Sheet(), h.TabIndex(0), h.Role("region"), h.Aria("label", "Résumé preview")}
	head, started := 0, false
	for _, raw := range strings.Split(text, "\n") {
		s := strings.TrimSpace(raw)
		switch {
		case s == "":
			continue
		case head == 0:
			page = append(page, h.P(jobsPaperName.Sheet(), h.T(s)))
			head++
		case jobsResumeHeading(s):
			started = true
			page = append(page, h.H4(jobsPaperHead.Sheet(), h.T(strings.TrimSuffix(s, ":"))))
		case !started:
			page = append(page, h.P(jobsPaperLine.Sheet(), h.T(s)))
		case strings.HasPrefix(s, "- "), strings.HasPrefix(s, "• "), strings.HasPrefix(s, "* "):
			_, s, _ = strings.Cut(s, " ")
			page = append(page, h.P(jobsPaperBullet.Sheet(), h.T("•  "+strings.TrimSpace(s))))
		case strings.Contains(s, " | "):
			page = append(page, h.P(jobsPaperLine.Sheet(), jobsPaperRole.Sheet(), h.T(s)))
		default:
			page = append(page, h.P(jobsPaperLine.Sheet(), h.T(s)))
		}
	}
	return h.Div(page...)
}

// --- What differs from the base résumé ---

// jobsResumeChange is one place where a tailored résumé differs from the base.
type jobsResumeChange struct {
	part          int // in textdiff.Parts
	section       string
	before, after string
	lines         []jobsLinePair
}

// jobsLinePair is a line and what became of it. One of the two can be empty.
type jobsLinePair struct{ before, after string }

// jobsPairLines puts each line that was rewritten next to its new wording, so
// that a change of five lines reads as five small ones. Lines are the same line
// when they share enough words, and pairs keep the order of both texts.
func jobsPairLines(old, now []string) []jobsLinePair {
	clean := func(l []string) (out []string) {
		for _, s := range l {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	old, now = clean(old), clean(now)
	if len(old) == 1 && len(now) == 1 {
		return []jobsLinePair{{old[0], now[0]}}
	}
	like := func(a, b string) float64 {
		x, y := strings.Fields(strings.ToLower(a)), strings.Fields(strings.ToLower(b))
		total, shared := len(x)+len(y), 0
		for _, w := range x {
			if i := slices.Index(y, w); i >= 0 {
				shared++
				y = slices.Delete(y, i, i+1)
			}
		}
		if s := 2 * float64(shared) / float64(total); s >= 0.35 {
			return s
		}
		return 0
	}
	// best[i][j] is the most likeness the lines from i and j on can have.
	best := make([][]float64, len(old)+1)
	for i := range best {
		best[i] = make([]float64, len(now)+1)
	}
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(now) - 1; j >= 0; j-- {
			best[i][j] = max(best[i+1][j], best[i][j+1])
			if s := like(old[i], now[j]); s > 0 {
				best[i][j] = max(best[i][j], s+best[i+1][j+1])
			}
		}
	}
	var out []jobsLinePair
	i, j := 0, 0
	for i < len(old) && j < len(now) {
		switch s := like(old[i], now[j]); {
		case s > 0 && best[i][j] == s+best[i+1][j+1]:
			if old[i] != now[j] {
				out = append(out, jobsLinePair{old[i], now[j]})
			}
			i, j = i+1, j+1
		case best[i][j] == best[i+1][j]:
			out = append(out, jobsLinePair{before: old[i]})
			i++
		default:
			out = append(out, jobsLinePair{after: now[j]})
			j++
		}
	}
	for ; i < len(old); i++ {
		out = append(out, jobsLinePair{before: old[i]})
	}
	for ; j < len(now); j++ {
		out = append(out, jobsLinePair{after: now[j]})
	}
	return out
}

// jobsSectionOf is the heading a line is, in sentence case, or "".
func jobsSectionOf(line string) string {
	if line = strings.TrimSpace(line); !jobsResumeHeading(line) {
		return ""
	}
	line = strings.ToLower(strings.TrimSuffix(line, ":"))
	return strings.ToUpper(line[:1]) + line[1:]
}

func jobsResumeChanges(base, now string) (parts []textdiff.Part, changes []jobsResumeChange) {
	base, now = strings.ReplaceAll(base, "\r\n", "\n"), strings.ReplaceAll(now, "\r\n", "\n")
	parts = textdiff.Parts(base, now)
	section := "Top of the page"
	for i, p := range parts {
		if !p.Same {
			before, after := strings.TrimSpace(strings.Join(p.Old, "\n")), strings.TrimSpace(strings.Join(p.Now, "\n"))
			if before != after { // an empty line more or less is no change
				// A change can begin with the heading of the next section.
				name := section
				if first, _, _ := strings.Cut(firstNonEmptyUI(after, before), "\n"); jobsSectionOf(first) != "" {
					name = jobsSectionOf(first)
				}
				changes = append(changes, jobsResumeChange{part: i, section: name, before: before, after: after, lines: jobsPairLines(p.Old, p.Now)})
			}
		}
		for _, l := range p.Now {
			if s := jobsSectionOf(l); s != "" {
				section = s
			}
		}
	}
	return parts, changes
}

// changes lists what differs from the base résumé. A change that is unticked can
// be put back.
func (r *jobsResume) changes(ctx context.Context, base string) h.Node {
	excluded := kit.NewList()
	line := func(s, none string) string {
		if s == "" {
			return none
		}
		return strings.TrimSpace(strings.TrimLeft(s, "-•* "))
	}
	idle := func(t *rx.Track) string {
		if len(excluded.Get(t)) == 0 {
			return "none"
		}
		return "some"
	}
	return h.Div(jobsPart.Sheet(), h.BindAttr("data-jobs-changes", idle), h.P(jobsNote.Sheet(), h.T("Untick a change to go back to the base résumé there.")), widgets.ChangeReview(ctx, widgets.ChangeReviewOpts{
		Label: kit.Lit("Changes from the base résumé"), Excluded: excluded,
		Changes: func(t *rx.Track) []widgets.ProposedChange {
			_, list := jobsResumeChanges(base, r.text.Get(t))
			out := make([]widgets.ProposedChange, 0, len(list))
			for _, c := range list {
				detail := "Changed"
				if c.before == "" {
					detail = "Added"
				} else if c.after == "" {
					detail = "Taken out"
				}
				fields := make([]widgets.ChangedField, 0, len(c.lines))
				for _, l := range c.lines {
					fields = append(fields, widgets.ChangedField{Before: kit.Lit(line(l.before, "new line")), After: kit.Lit(line(l.after, "taken out"))})
				}
				out = append(out, widgets.ProposedChange{ID: strconv.Itoa(c.part), Title: kit.Lit(c.section), Detail: kit.Lit(detail), Fields: fields})
			}
			return out
		},
		Apply: func(n int) kit.Text {
			off := len(excluded.Peek())
			if off == 0 {
				return kit.Lit("Keep every change")
			}
			return kit.Lit("Put back " + jobsCount(off, "unticked change", "unticked changes"))
		},
		OnApply: func(keep []string) {
			parts, _ := jobsResumeChanges(base, r.text.Peek())
			if len(excluded.Peek()) == 0 {
				return
			}
			next := textdiff.Join(parts, func(i int) bool {
				return !slices.Contains(keep, strconv.Itoa(i)) && slices.Contains(excluded.Peek(), strconv.Itoa(i))
			})
			excluded.Set(nil)
			r.put(next)
		},
	}))
}
