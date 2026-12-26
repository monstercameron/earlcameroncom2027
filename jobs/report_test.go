package jobs

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func buildReport(t *testing.T, s *Store) SearchReport {
	t.Helper()
	r, err := s.BuildSearchReport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReportOfAnEmptyTracker(t *testing.T) {
	r := buildReport(t, newDayStore(t))
	if r.GeneratedAt != "2026-12-03T12:00:00Z" || r.ActivePipeline() != 0 || len(r.Stages) != len(AllStatuses)+1 {
		t.Errorf("%+v", r)
	}
	if !reflect.DeepEqual(r.Scores, ReportScores{}) || !reflect.DeepEqual(r.Pay, ReportPay{}) || !reflect.DeepEqual(r.Workflow, ReportWorkflow{}) {
		t.Errorf("%+v %+v %+v", r.Scores, r.Pay, r.Workflow)
	}
	md := r.Markdown()
	for _, want := range []string{"# Job search report", "No application sent yet", "No employer email has been imported yet.", "No skills are recorded yet."} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}
	for _, bad := range []string{"NaN", "Inf", "%!"} {
		if strings.Contains(md, bad) {
			t.Errorf("%q in\n%s", bad, md)
		}
	}
}

func TestReportNumbers(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	add := func(company, status string, score any, low, high int, currency, period string) int64 {
		t.Helper()
		id := addJob(t, s, company, "Engineer, "+status, status)
		mustExec(t, s, `UPDATE jobs SET score_total=?, salary_min=?, salary_max=?, currency=?, salary_period=? WHERE id=?`, score, low, high, currency, period, id)
		return id
	}
	lead := add("Acme", "Research", 90, 100000, 120000, "USD", "year")
	add("Acme", "Preparing", 70, 0, 0, "", "")
	add("Birch", "Interested", 50, 60, 80, "", "hour")
	add("Cedar", "Research", nil, 90000, 90000, "EUR", "year")
	gone := add("Dogwood", "Research", 10, 200000, 0, "USD", "year")
	sent := add("Elm", "Research", 80, 140000, 160000, "USD", "year")
	back := add("Fir", "Research", 61, 0, 0, "", "")
	for id, status := range map[int64]string{sent: "Applied", back: "Applied"} {
		if _, err := s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: status, AppliedDate: "2026-12-01"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BulkUpdateJobs(ctx, []int64{back}, "stage", "Withdrawn"); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissJob(ctx, gone); err != nil {
		t.Fatal(err)
	}
	setFollowUp(t, s, sent, "2026-12-02")
	mustExec(t, s, `UPDATE jobs SET application_deadline='2026-12-05' WHERE id=?`, lead)
	if err := s.LinkScreeningQuestion(ctx, lead, "Why us?", "general"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDocument(ctx, lead, 0, "Cover letter", "Letter", "Dear team"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportEmployerMail(ctx, EmployerMailIn{JobID: sent, MessageID: "m1", Company: "Elm", Role: "Engineer, Research", Received: "2026-12-02", Kind: "Receipt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveInterview(ctx, sent, 0, "2026-12-06T10:00", "Phone", "", "", ""); err != nil {
		t.Fatal(err)
	}

	r := buildReport(t, s)
	stages, sum := map[string]int{}, 0
	for _, st := range r.Stages {
		stages[st.Name] = st.Count
		sum += st.Count
	}
	if sum != 7 || sum != r.Analytics.TotalLeads || stages["Dismissed"] != 1 || stages["Research"] != 2 || stages["Withdrawn"] != 1 {
		t.Errorf("each job once: %+v of %d", stages, r.Analytics.TotalLeads)
	}
	if got, want := r.ActivePipeline(), stages["Preparing"]+stages["Applied"]+stages["Screening"]+stages["Interviewing"]+stages["Offer"]; got != want || got < 2 {
		t.Errorf("active %d, want %d", got, want)
	}
	if r.Analytics.AppliedCount != 2 || r.Analytics.WithdrawnCount != 1 || r.Analytics.VariantApps != nil {
		t.Errorf("%+v", r.Analytics)
	}
	if want := (ReportScores{SavedCount: 6, SavedAvg: 60.2, SavedMedian: 65.5, AppliedCount: 2, AppliedAvg: 70.5, AppliedMedian: 70.5, Strong80Plus: 2, Fair60To79: 2, WeakBelow60: 2, Unscored: 1}); r.Scores != want {
		t.Errorf("scores\n %+v\n %+v", r.Scores, want)
	}
	// 60 to 80 an hour is 124,800 to 166,400 a year. The euros are left out.
	if want := (ReportPay{SavedWithPay: 4, SavedMin: 100000, SavedMedian: 147800, SavedP75: 162500, SavedMax: 200000, AppliedWithPay: 1, AppliedMedian: 150000, AppliedMax: 160000}); r.Pay != want {
		t.Errorf("pay\n %+v\n %+v", r.Pay, want)
	}
	w := r.Workflow
	if w.OverdueFollowUps != 1 || w.DeadlinesSoon != 1 || w.DeadlinesPassed != 0 || w.UpcomingInterviews != 1 || w.UnansweredQuestions != 1 || w.NeedsAnswers != 1 || w.OpenTodayActions != len(todayOf(t, s, false)) {
		t.Errorf("%+v", w)
	}
	a := r.Activity
	if a.Companies != 6 || a.CoverLetters != 1 || a.TailoredResumes != 0 || a.EmployerMessagesTotal != 1 || a.InterviewsTotal != 1 || a.WeeklyPeak != 2 || a.WeeklyAvg4W != 0.5 {
		t.Errorf("%+v", a)
	}
	if len(a.EmployerMessagesByKind) != 4 || a.EmployerMessagesByKind[0] != (CountRow{Name: "Receipt", Count: 1}) {
		t.Errorf("%+v", a.EmployerMessagesByKind)
	}
	// It is the same count as on the page that lists them.
	if ds, err := s.DataSummary(ctx); err != nil || ds.Interviews != a.InterviewsTotal || ds.Requirements != a.Requirements {
		t.Errorf("%+v %v", ds, err)
	}
	logs, err := s.ListApplicationLogs(ctx, "", "missing")
	if err != nil {
		t.Fatal(err)
	}
	missing := 0
	for _, l := range logs {
		if l.Missing {
			missing++
		}
	}
	if w.MissingLogs != missing {
		t.Errorf("%d missing logs, the journal has %d", w.MissingLogs, missing)
	}
}

// The report is made to be pasted elsewhere, so nothing private may be in it,
// wherever in the tracker it was typed.
func TestReportHoldsNoContacts(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id, err := s.CreateJob(ctx, CreateJobIn{Company: "Secretive Ltd", Title: "Hidden Role", URL: "https://example.com/private", Source: "pat@example.com", Industry: "Maps | <b>Charts</b>", Notes: "call 555-0100"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveProfileFields(ctx, map[string]string{"name": "Sam Example", "email": "sam@example.com", "phone": "555-0101", "location": "Springfield, FL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: "Applied", AppliedDate: "2026-12-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCommunication(ctx, id, 0, "2026-12-02T10:00", "Email", "Inbound", "Robin Recruiter", "robin@example.com says hi"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveInterview(ctx, id, 0, "2026-12-06T10:00", "Phone", "Robin Recruiter", "", "door code 4711"); err != nil {
		t.Fatal(err)
	}
	r := buildReport(t, s)
	md := r.Markdown()
	js, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"Secretive", "Hidden Role", "example.com", "555-01", "Sam Example", "Springfield", "Robin", "4711"} {
		if strings.Contains(md, private) {
			t.Errorf("the Markdown has %q", private)
		}
		if private != "example.com" && strings.Contains(string(js), private) { // a source is a label of the owner's own
			t.Errorf("the report has %q", private)
		}
	}
	if !strings.Contains(md, `Maps \| &lt;b>Charts&lt;/b>`) || !strings.Contains(md, "(contact left out)") {
		t.Errorf("labels are not made safe:\n%s", md)
	}
	// Every table has as many cells in each row as in its head.
	width := 0
	for line := range strings.Lines(md) {
		if !strings.HasPrefix(line, "|") {
			width = 0
			continue
		}
		n := strings.Count(strings.ReplaceAll(line, `\|`, ""), "|")
		if width == 0 {
			width = n
		}
		if n != width {
			t.Errorf("a row of %d in a table of %d: %s", n, width, line)
		}
	}
}

func TestReportStatistics(t *testing.T) {
	for _, c := range []struct {
		v    []float64
		q    float64
		want float64
	}{{nil, 0.5, 0}, {[]float64{7}, 0.75, 7}, {[]float64{4, 1, 3, 2}, 0.5, 2.5}, {[]float64{1, 2, 3, 4, 5}, 0.75, 4}, {[]float64{1, 2}, 1, 2}} {
		if got := quantile(c.v, c.q); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("quantile(%v, %v) = %v, want %v", c.v, c.q, got, c.want)
		}
	}
	for _, c := range []struct {
		low, high        int
		currency, period string
		want             payRange
		ok               bool
	}{
		{100, 200, "USD", "year", payRange{100, 200}, true}, {100, 0, "usd", "year", payRange{100, 100}, true}, {0, 200, "", "year", payRange{200, 200}, true},
		{200, 100, "USD", "year", payRange{100, 200}, true}, {0, 0, "USD", "year", payRange{}, false}, {100, 200, "GBP", "year", payRange{}, false},
	} {
		if got, ok := listedPay(c.low, c.high, c.currency, c.period); ok != c.ok || ok && got != c.want {
			t.Errorf("%+v: %v %v", c, got, ok)
		}
	}
	if num(1234567) != "1,234,567" || usd(0) != "–" || share(1, 0) != "–" {
		t.Error(num(1234567), usd(0), share(1, 0))
	}
}
