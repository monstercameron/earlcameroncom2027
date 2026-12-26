//go:build !js || !wasm

package ui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// A handler has no track of its own, and reading a signal without one panics.
// J, K and Enter on the Board go through step.
func TestJobsBoardStep(t *testing.T) {
	b := &jobsBoard{
		data: rx.NewEqual(JobsQueryOut{Jobs: []JobCardOut{{ID: 1, Stage: "leads"}, {ID: 2, Stage: "leads"}, {ID: 3, Stage: "applied"}}},
			func(a, b JobsQueryOut) bool { return false }),
		picked: rx.New(int64(0)), jobID: rx.New(int64(0)), stage: rx.New("leads"), drawer: rx.New(false), limit: map[string]*rx.Signal[int]{},
	}
	for _, st := range jobStages {
		b.limit[st.ID] = rx.New(20)
	}
	for i, want := range []int64{1, 2, 3, 3} {
		if b.step(1); b.picked.Peek() != want {
			t.Errorf("step %d went to %d, want %d", i+1, b.picked.Peek(), want)
		}
	}
	if b.stage.Peek() != "applied" {
		t.Errorf("a phone would still show %q", b.stage.Peek())
	}
	if b.step(-1); b.picked.Peek() != 2 {
		t.Errorf("back went to %d, want 2", b.picked.Peek())
	}
}

const (
	testBase = "Pat Example\nEngineer\n\nSUMMARY\nBuilds services.\n\nEXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Built Go services for billing teams.\n- Wrote the runbooks.\n"
	testNow  = "Pat Example\nEngineer\n\nSUMMARY\nBuilds reliable services.\n\nWORK EXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Built fast Go services for billing teams.\n- Led the on-call rota.\n"
)

func TestJobsResumeChanges(t *testing.T) {
	_, list := jobsResumeChanges(testBase, testNow)
	var got []string
	for _, c := range list {
		got = append(got, c.section)
	}
	// A renamed heading belongs to the section it begins, not to the one before.
	if s := strings.Join(got, ", "); s != "Summary, Work experience, Work experience" {
		t.Errorf("sections are %q", s)
	}
	if _, same := jobsResumeChanges(testBase, strings.ReplaceAll(testBase, "\n", "\r\n")); len(same) != 0 {
		t.Errorf("line endings alone gave %d changes", len(same))
	}
}

// Unticking a change puts back that one and leaves the others.
func TestJobsResumePutBack(t *testing.T) {
	parts, list := jobsResumeChanges(testBase, testNow)
	got := textdiff.Join(parts, func(i int) bool { return i == list[0].part })
	if !strings.Contains(got, "Builds services.") || !strings.Contains(got, "WORK EXPERIENCE") || !strings.Contains(got, "on-call rota") {
		t.Errorf("put back gave:\n%s", got)
	}
}

func TestJobsPairLines(t *testing.T) {
	got := jobsPairLines(
		[]string{"- Built Go services for billing teams.", "", "- Wrote the runbooks."},
		[]string{"- Led the rota.", "- Built fast Go services for billing teams."})
	want := []jobsLinePair{
		{after: "- Led the rota."},
		{before: "- Built Go services for billing teams.", after: "- Built fast Go services for billing teams."},
		{before: "- Wrote the runbooks."},
	}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d is %q, want %q", i, got[i], want[i])
		}
	}
}

func TestJobsWords(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{jobsMonth("2025-01"), "Jan 2025"}, {jobsMonth("Spring 2020"), "Spring 2020"},
		{jobsDay("2019-03-04"), "Mar 4, 2019"}, {jobsDay("soon"), "soon"},
		{jobsCompany(JobCardOut{Company: "Acme", Industry: "Unknown"}), "Acme"}, {jobsCompany(JobCardOut{Company: "Acme", Industry: "Tools"}), "Acme, Tools"},
		{jobsStageOf("").ID, "leads"}, {jobsStageOf("Interested").ID, "leads"}, {jobsStageOf("Screening").ID, "screening"}, {jobsStageOf("Withdrawn").ID, "closed"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	// Jobs without a value come last, whichever way the column is sorted. The
	// table turns the order round when it goes down.
	if jobsBlankLast("", "2026-01-01", false) <= 0 || -jobsBlankLast("", "2026-01-01", true) <= 0 {
		t.Error("a blank sorts before a date")
	}
	if jobsPages(12, 12) != 0 || jobsPages(13, 12) != 12 {
		t.Error("a table that fits has pages, or one that does not has none")
	}
}
