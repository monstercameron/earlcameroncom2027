//go:build !js || !wasm

package jobs

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadinessQueue(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	ready, asks, closed := addJob(t, s, "Ready", "Engineer", "Interested"), addJob(t, s, "Asks", "Engineer", "Preparing"), addJob(t, s, "Closed", "Engineer", "Interested")
	twin, sent := addJob(t, s, "Twin", "Engineer", "Interested"), addJob(t, s, "Sent", "Engineer", "Applied")
	mustExec(t, s, `UPDATE jobs SET posting_status='Open', posting_date='2026-12-01', last_checked='2026-12-03'`)
	for _, id := range []int64{ready, asks, twin, sent} {
		mustExec(t, s, `INSERT INTO posting_checks(job_id, posting_url, result, evidence) SELECT id, url, 'Open', '' FROM jobs WHERE id=?`, id)
	}
	mustExec(t, s, `INSERT INTO posting_checks(job_id, posting_url, result, evidence) SELECT id, url, 'Closed', '' FROM jobs WHERE id=?`, closed)
	for _, id := range []int64{twin, sent} {
		mustExec(t, s, `INSERT INTO form_progress(job_id, action, form_url) VALUES(?, '', 'https://apply.example.com/form/7')`, id)
	}
	if err := s.LinkScreeningQuestion(ctx, asks, "Do you need sponsorship?", "general"); err != nil {
		t.Fatal(err)
	}
	rep, err := s.ReadinessQueue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(items []ReadinessItem) (out []int64) {
		for _, it := range items {
			out = append(out, it.JobID)
		}
		slices.Sort(out)
		return out
	}
	if rep.Total != 4 || !slices.Equal(ids(rep.Ready), []int64{ready}) || !slices.Equal(ids(rep.NeedsAnswers), []int64{asks}) || !slices.Equal(ids(rep.Blocked), []int64{closed, twin}) {
		t.Fatalf("%+v", rep)
	}
	if q := rep.NeedsAnswers[0]; !slices.Equal(q.OpenQuestions, []string{"Do you need sponsorship?"}) || q.State != ReadinessNeedsAnswers {
		t.Errorf("%+v", q)
	}
	if len(rep.DuplicateForms) != 1 || len(rep.DuplicateForms[0].Jobs) != 2 {
		t.Errorf("the sent twin should stay in the group: %+v", rep.DuplicateForms)
	}
	// Answering the question clears it.
	bank, err := s.ListScreeningQuestions(ctx)
	if err != nil || len(bank) != 1 {
		t.Fatal(bank, err)
	}
	if err := s.SaveScreeningAnswerByID(ctx, bank[0].ID, "No"); err != nil {
		t.Fatal(err)
	}
	if rep, err = s.ReadinessQueue(ctx); err != nil || len(rep.NeedsAnswers) != 0 || !slices.Contains(ids(rep.Ready), asks) {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestScreeningQuestionBank(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	a, b := addJob(t, s, "Acme", "Engineer", "Interested"), addJob(t, s, "Birch", "Engineer", "Interested")
	for _, id := range []int64{a, b} {
		if err := s.LinkScreeningQuestion(ctx, id, "Why this role?", "general"); err != nil {
			t.Fatal(err)
		}
	}
	id, err := s.SaveScreeningAnswerByPrompt(ctx, "  why THIS   role? ", "", "I build tools.")
	if err != nil {
		t.Fatal(err)
	}
	own, err := s.SaveScreeningAnswerByPrompt(ctx, "Why this role?", "Acme", "Their product.")
	if err != nil || own == id {
		t.Fatal("one employer's answer is its own entry", own, err)
	}
	open, err := s.SaveScreeningAnswerByPrompt(ctx, "Start date?", "general", "")
	if err != nil {
		t.Fatal(err)
	}
	bank, err := s.ListScreeningQuestions(ctx)
	if err != nil || len(bank) != 3 || bank[0].ID != open || bank[1].ID != id || bank[1].JobCount != 2 || bank[1].LinkedJobs[0].Company != "Acme" || bank[1].Answer != "I build tools." || bank[2].Scope != "acme" {
		t.Fatalf("%+v %v", bank, err)
	}
	for _, in := range [][3]string{{"", "", "x"}, {"Q?", "employer", "x"}, {"Q?", "", strings.Repeat("x", 16001)}} {
		if _, err := s.SaveScreeningAnswerByPrompt(ctx, in[0], in[1], in[2]); !errors.As(err, new(InputError)) {
			t.Errorf("%.30q: %v", in, err)
		}
	}
	if err := s.SaveScreeningAnswerByID(ctx, 0, "x"); !errors.As(err, new(InputError)) {
		t.Error(err)
	}
	if err := s.SaveScreeningAnswerByID(ctx, 9999, "x"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestEmployerMessagesAndLogs(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	a, b := addJob(t, s, "Birch", "Engineer", "Applied"), addJob(t, s, "Acme", "Analyst", "Applied")
	addJob(t, s, "Lead", "Engineer", "Interested")
	mustExec(t, s, `UPDATE jobs SET applied_date='2026-11-01' WHERE id=?`, a)
	mustExec(t, s, `UPDATE jobs SET applied_date='2026-11-20' WHERE id=?`, b)
	mustExec(t, s, `UPDATE applications SET applied_date=NULL`)
	mustExec(t, s, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES('1',?,'2026-11-02','Receipt',''),('2',?,'2026-11-25','Interview','2026-12-01')`, a, b)
	for kind, want := range map[string]int{"": 2, "all": 2, "interview": 1, "Rejection": 0} {
		if got, err := s.ListEmployerMessages(ctx, kind, 0); err != nil || len(got) != want || got == nil {
			t.Errorf("%q: %v %v", kind, got, err)
		}
	}
	if got, err := s.ListEmployerMessages(ctx, "", 1); err != nil || len(got) != 1 || got[0].JobID != b || got[0].FollowUp != "2026-12-01" {
		t.Error("newest first", got, err)
	}
	if _, err := s.ListEmployerMessages(ctx, "Spam", 0); !errors.As(err, new(InputError)) {
		t.Error(err)
	}

	if err := s.SaveApplicationLog(ctx, b, new("Makes maps"), nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	for sort, want := range map[string][]int64{"": {b, a}, "applied": {b, a}, "missing": {a, b}, "recent": {b, a}, "company": {b, a}} {
		got, err := s.ListApplicationLogs(ctx, "", sort)
		if err != nil || len(got) != 2 || got[0].JobID != want[0] || got[1].JobID != want[1] {
			t.Errorf("%q: %+v %v", sort, got, err)
		}
	}
	if got, _ := s.ListApplicationLogs(ctx, "MAPS acme", ""); len(got) != 1 || got[0].Missing || got[0].CompanySummary != "Makes maps" {
		t.Error(got)
	}
	if got, _ := s.ListApplicationLogs(ctx, "maps birch", ""); len(got) != 0 {
		t.Error("every word has to match", got)
	}
	if _, err := s.ListApplicationLogs(ctx, "", "salary"); !errors.As(err, new(InputError)) {
		t.Error(err)
	}
}

func TestSubmittedFiles(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Applied")
	mustExec(t, s, `INSERT INTO submission_history(id, job_id, submission_key, submitted_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers, input_hash) VALUES(5,?,'k','2026-12-01','','','','','','','')`, job)
	mustExec(t, s, `INSERT INTO submitted_files(submission_id, kind, filename, content) VALUES(5,'resume','..\..\My "CV".pdf',?),(5,'letter','page.html',?)`, []byte("%PDF-1"), []byte("<p>"))
	f, err := s.GetSubmittedFile(ctx, 5, "Resume")
	if err != nil || f.JobID != job || f.Filename != "My CV.pdf" || f.ContentType != "application/pdf" || string(f.Content) != "%PDF-1" {
		t.Fatal(f, err)
	}
	if f, err = s.GetSubmittedFile(ctx, 5, "cover letter"); err != nil || f.ContentType != "application/octet-stream" {
		t.Fatal("a stored page must never be served as one", f, err)
	}
	if _, err := s.GetSubmittedFile(ctx, 6, "resume"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, err := s.GetSubmittedFile(ctx, 5, "photo"); !errors.As(err, new(InputError)) {
		t.Error(err)
	}
	for raw, want := range map[string]string{
		"": "resume", "..": "resume", "/etc/passwd": "passwd", "a\r\nb.pdf": "ab.pdf", "CON.pdf": "_CON.pdf", "lpt1": "_lpt1",
		"Zoë résumé.docx": "Zoë résumé.docx", "cv\u202Efdp.exe": "cvfdp.exe", ".pdf": "pdf", "a. ": "a",
		strings.Repeat("x", 300) + ".pdf": strings.Repeat("x", 100) + ".pdf",
	} {
		if got := safeFilename(raw, "resume"); got != want {
			t.Errorf("safeFilename(%.40q) = %q, want %q", raw, got, want)
		}
	}
}

func TestOutcomeGroups(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	add := func(company, status, source, category string, score any) int64 {
		id := addJob(t, s, company, "Engineer", status)
		if err := s.UpdateApplication(ctx, UpdateAppIn{JobID: id, Status: &status}); err != nil {
			t.Fatal(err)
		}
		mustExec(t, s, `UPDATE applications SET applied_date=CASE WHEN status='Interested' THEN NULL ELSE '2026-11-01' END WHERE job_id=?`, id)
		mustExec(t, s, `UPDATE jobs SET source=?, category=?, score_total=?, applied_date=CASE WHEN ?='Interested' THEN NULL ELSE '2026-11-01' END WHERE id=?`, source, category, score, status, id)
		return id
	}
	won := add("A", "Interviewing", "Referral", "Backend", 85)
	add("B", "Applied", "referral", "Backend", 70)
	add("C", "Applied", "", "", nil)
	add("D", "Interested", "Referral", "Backend", 95) // not sent
	mustExec(t, s, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES('1',?,'2026-11-05','Interview','')`, won)
	rep, err := s.ComputeAnalytics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	find := func(dimension, label string) OutcomeGroup {
		for _, g := range rep.OutcomeGroups {
			if g.Dimension == dimension && strings.EqualFold(g.Label, label) {
				return g
			}
		}
		t.Fatalf("no %s %s in %+v", dimension, label, rep.OutcomeGroups)
		return OutcomeGroup{}
	}
	if g := find("Lead source", "Referral"); g.Sent != 2 || g.Replies != 1 || g.Interviews != 1 || g.ReplyRate != 50 || g.InterviewRate != 50 {
		t.Errorf("%+v", g)
	}
	for _, label := range []string{"80 and above", "60–79", "Unscored"} {
		if g := find("Fit score", label); g.Sent != 1 {
			t.Errorf("%+v", g)
		}
	}
	if g := find("Role type", "Unknown"); g.Sent != 1 || g.ReplyRate != 0 {
		t.Errorf("%+v", g)
	}
	if rep, err = newDayStore(t).ComputeAnalytics(ctx); err != nil || rep.OutcomeGroups == nil || len(rep.OutcomeGroups) != 0 {
		t.Error("an empty tracker gives an empty list", rep.OutcomeGroups, err)
	}
}

func TestInterviewPrepRoundsAndSubmissions(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	job, other := addJob(t, s, "Acme", "Engineer", "Interviewing"), addJob(t, s, "Birch", "Engineer", "Applied")
	for _, iv := range [][2]string{{"2026-11-01T10:00", "Recruiter screen"}, {"2026-12-10T10:00", "System design"}, {"2026-12-20T10:00", "Behavioural interview"}} {
		if _, err := s.SaveInterview(ctx, job, 0, iv[0], iv[1], "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, s, `INSERT INTO submission_history(id, job_id, submission_key, submitted_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers, input_hash)
		VALUES(1,?,'a','2026-10-01','','Old CV','old text','','','',''),(2,?,'b','2026-10-05','','New CV','new text','','','',''),(3,?,'c','2026-10-05','','','','','','','')`, job, job, other)
	prep, err := s.BuildInterviewPrep(ctx, job, "", 0)
	if err != nil || prep.Round != "System design" || prep.Submission == nil || prep.Submission.ResumeText != "new text" || len(prep.Submissions) != 2 || !slices.Equal(prep.AvailableRounds, InterviewRounds()) {
		t.Fatalf("%+v %v", prep, err)
	}
	if prep, err = s.BuildInterviewPrep(ctx, job, "behavioral", 1); err != nil || prep.Round != "Behavioral" || prep.Submission.ResumeName != "Old CV" {
		t.Fatalf("%+v %v", prep, err)
	}
	if _, err := s.BuildInterviewPrep(ctx, job, "Karaoke", 0); !errors.As(err, new(InputError)) {
		t.Error(err)
	}
	for _, in := range [][2]int64{{job, 3}, {999, 0}} {
		if _, err := s.BuildInterviewPrep(ctx, in[0], "", in[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v: %v", in, err)
		}
	}
}

func TestTriageQuery(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	add := func(company, status, arrangement, priority, deadline string, score int) int64 {
		id := addJob(t, s, company, "Engineer", status)
		mustExec(t, s, `UPDATE jobs SET work_arrangement=?, priority=?, application_deadline=?, score_total=?, industry='Maps' WHERE id=?`, arrangement, priority, deadline, score, id)
		return id
	}
	low := add("Low", "Research", "Remote", "Low", "2026-12-05", 80)
	high := add("High", "Research", "Remote", "High", "", 80)
	best := add("Best", "Interested", "Onsite", "Medium", "2026-12-09", 90)
	add("Sent", "Applied", "Remote", "High", "", 99)
	res, err := s.TriageQuery(ctx, FilterQuery{})
	if err != nil || res.Total != 3 || res.Counts["new"] != 2 || res.Counts["interested"] != 1 || res.Counts["all"] != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	order := func(list []Job) (out []int64) {
		for _, j := range list {
			out = append(out, j.ID)
		}
		return out
	}
	if got := order(res.Jobs); !slices.Equal(got, []int64{best, high, low}) {
		t.Error("best match first, then priority", got)
	}
	if len(res.Priorities) != 3 || res.Priorities[0].Name != "High" || len(res.Industries) != 1 || res.Industries[0].Count != 3 || len(res.Arrangements) != 2 {
		t.Errorf("%+v %+v %+v", res.Priorities, res.Industries, res.Arrangements)
	}
	if res, _ = s.TriageQuery(ctx, FilterQuery{Stage: "new", Page: 2, PageSize: 1}); res.Total != 2 || res.TotalPages != 2 || !slices.Equal(order(res.Jobs), []int64{low}) || res.Counts["all"] != 3 {
		t.Errorf("%+v", res)
	}
	if res, _ = s.TriageQuery(ctx, FilterQuery{Sort: "deadline", Direction: "asc"}); !slices.Equal(order(res.Jobs), []int64{low, best, high}) {
		t.Error("jobs without a deadline come last", order(res.Jobs))
	}
	if list, counts, err := s.TriageQueue(ctx, "interested", "", 0); err != nil || len(list) != 1 || counts["new"] != 2 {
		t.Error(list, counts, err)
	}
	if err := s.SetApplicationAnswersComplete(ctx, 9999, true); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

// boardFunc answers board requests in place of the network.
type boardFunc func(*http.Request) (int, string)

func (f boardFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func fakeBoard(t *testing.T, f boardFunc) {
	t.Helper()
	old := boardHTTPCli
	boardHTTPCli = &http.Client{Transport: f}
	t.Cleanup(func() { boardHTTPCli = old })
}

const greenhouseFeed = `{"jobs":[
	{"id":1,"title":"Senior Go Engineer","location":{"name":"Remote - US"},"absolute_url":"https://example.com/1","updated_at":"2026-12-02T00:00:00Z","first_published":"2026-12-01T00:00:00Z"},
	{"id":2,"title":"Accountant","location":{"name":"Paris"},"absolute_url":"https://example.com/2","updated_at":"2026-12-02T00:00:00Z","first_published":"2026-12-01T00:00:00Z"}]}`

func TestEmployerSearchChecks(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	code, body := 200, greenhouseFeed
	fakeBoard(t, func(*http.Request) (int, string) { return code, body })
	id, err := s.SaveEmployerSearchIn(ctx, EmployerSearchIn{Name: "Go", Company: "Acme", BoardURL: "https://boards.greenhouse.io/acme", Keywords: "go", Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	matches := func() []WatchedListing {
		t.Helper()
		list, err := s.ListEmployerSearches(ctx)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		if (code != 200) != (list[0].LastError != "") {
			t.Errorf("last error is %q after HTTP %d", list[0].LastError, code)
		}
		return list[0].Matches
	}
	if n, err := s.CheckEmployerSearch(ctx, id); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if m := matches(); len(m) != 1 || m[0].Title != "Senior Go Engineer" || !m[0].Remote {
		t.Fatalf("%+v", m)
	}
	// A failed check says why and keeps what was known.
	noon := s.now()
	s.now = func() time.Time { return noon.Add(time.Hour) }
	code = 503
	if _, err := s.CheckEmployerSearch(ctx, id); err == nil {
		t.Fatal("no error from a failing board")
	}
	if len(matches()) != 1 {
		t.Error("a failed check dropped the listings")
	}
	s.now = func() time.Time { return noon.Add(2 * time.Hour) }
	code, body = 200, `{"jobs":[]}`
	if _, err := s.CheckEmployerSearch(ctx, id); err != nil || len(matches()) != 0 {
		t.Error("a taken-down listing is still shown", err)
	}
	for _, in := range []EmployerSearchIn{{Name: "X", Company: "X", BoardURL: "https://example.com/jobs"}, {Name: "X", Company: "X", BoardURL: "https://boards.greenhouse.io/acme", Levels: "9"}} {
		if _, err := s.SaveEmployerSearchIn(ctx, in); !errors.As(err, new(InputError)) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, err := s.CheckEmployerSearch(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestMonitorRefreshesOnlyStaleBoards(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	var calls atomic.Int32
	fakeBoard(t, func(*http.Request) (int, string) { calls.Add(1); return 200, greenhouseFeed })
	for _, name := range []string{"Go", "Rust"} { // two searches on one board
		if _, err := s.SaveEmployerSearchIn(ctx, EmployerSearchIn{Name: name, Company: "Acme", BoardURL: "https://boards.greenhouse.io/acme", Keywords: name}); err != nil {
			t.Fatal(err)
		}
	}
	noon := s.now()
	for _, step := range []struct {
		after time.Duration
		calls int32
	}{{0, 1}, {5 * time.Hour, 1}, {6 * time.Hour, 2}} {
		s.now = func() time.Time { return noon.Add(step.after) }
		if _, err := s.RefreshStaleBoards(ctx); err != nil || calls.Load() != step.calls {
			t.Errorf("after %v: %d requests, want %d (%v)", step.after, calls.Load(), step.calls, err)
		}
	}
	// The monitor checks at once, and stops with its context.
	s.now = func() time.Time { return noon.Add(24 * time.Hour) }
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.MonitorEmployerSearches(run, 0); close(done) }()
	for deadline := time.Now().Add(5 * time.Second); calls.Load() < 3 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the monitor kept running")
	}
	if calls.Load() != 3 {
		t.Errorf("%d requests", calls.Load())
	}
}

// Opening the same file again must neither fail nor change what is in it.
func TestMigrationsRunTwice(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "jobs")
	schema := func(s *Store) (out []string) {
		t.Helper()
		if err := eachRow(ctx, s.conn(), `SELECT name || ' ' || COALESCE(sql,'') FROM sqlite_master ORDER BY name`, func(rows *sql.Rows) error {
			var v string
			err := rows.Scan(&v)
			out = append(out, v)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	job := addJob(t, first, "Acme", "Engineer", "Interested")
	mustExec(t, first, `UPDATE jobs SET application_deadline=? WHERE id=?`, first.todayISO(), job)
	if err := first.UpdateTodayAction(ctx, todayOf(t, first, false)[0].ActionKey, "done", ""); err != nil {
		t.Fatal(err)
	}
	before := schema(first)
	if err := migrateAll(ctx, first.conn()); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if after := schema(second); !slices.Equal(before, after) {
		t.Errorf("the schema changed\n%v\n%v", before, after)
	}
	if all := todayOf(t, second, true); len(all) != 1 || !all[0].Done {
		t.Error("lost the saved action", all)
	}
}

// What was sent is frozen with the answers and the résumé it names.
func TestSubmissionKeepsAnswersAndResume(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Preparing")
	if err := s.SaveApplicationAnswer(ctx, job, 0, "Why us?", "The maps."); err != nil {
		t.Fatal(err)
	}
	if err := s.SetApplicationAnswersComplete(ctx, job, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDocument(ctx, job, 0, "Resume", "Maps CV", "Sam Example\nEXPERIENCE"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TrackApplication(ctx, TrackAppIn{JobID: job, Status: "Applied", ResumeTitle: "Maps CV"}); err != nil {
		t.Fatal(err)
	}
	subs, err := s.loadSubmissions(ctx, job)
	if err != nil || len(subs) != 1 || subs[0].Answers != "Question: Why us?\nAnswer: The maps." || subs[0].ResumeText != "Sam Example\nEXPERIENCE" {
		t.Fatalf("%+v %v", subs, err)
	}
}
