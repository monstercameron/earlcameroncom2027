//go:build !js || !wasm

package jobs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// isInput reports an error whose words are meant for the person who typed.
func isInput(err error) bool {
	var in InputError
	return errors.As(err, &in)
}

func TestOnlyWebAddressesAreKept(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id := addJob(t, s, "Acme", "Engineer", "Applied")
	for _, bad := range []string{
		"javascript:alert(1)", " JavaScript:alert(1)", "java\nscript:alert(1)", "data:text/html,<script>alert(1)</script>", "vbscript:x", "file:///etc/passwd",
		"//example.com/x", "https:", "http://", "https://user:pw@example.com/", "ftp://example.com/x", "example.com", "https://example.com/" + strings.Repeat("a", maxURL),
	} {
		if _, err := s.CreateJob(ctx, CreateJobIn{Company: "A", Title: "B", URL: bad}); !isInput(err) {
			t.Errorf("CreateJob took %.40q: %v", bad, err)
		}
		if err := s.UpdateJob(ctx, id, map[string]any{"url": bad}); !isInput(err) {
			t.Errorf("UpdateJob took %.40q: %v", bad, err)
		}
		if err := s.SaveFormProgress(ctx, id, "x", bad); !isInput(err) {
			t.Errorf("SaveFormProgress took %.40q: %v", bad, err)
		}
		if _, _, err := s.SaveCompany(ctx, CompanyIn{Company: "Acme", Website: &bad}); !isInput(err) {
			t.Errorf("SaveCompany took %.40q: %v", bad, err)
		}
		if _, err := s.EnqueueResearchTargets(ctx, "b", []string{bad}); !isInput(err) {
			t.Errorf("EnqueueResearchTargets took %.40q: %v", bad, err)
		}
	}
}

func TestBoardAddressesAreAllowlisted(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	fakeBoard(t, func(r *http.Request) (int, string) {
		t.Errorf("a request went to %s", r.URL)
		return 500, ""
	})
	for _, bad := range []string{
		"http://169.254.169.254/latest/meta-data", "https://169.254.169.254/acme", "file:///etc/passwd", "http://boards.greenhouse.io/acme", "https://boards.greenhouse.io",
		"https://boards.greenhouse.io.example.com/acme", "https://boards.greenhouse.io@example.com/acme", "https://boards.greenhouse.io:8080/acme", "https://user@boards.greenhouse.io/acme",
		"https://example.com/?u=https://boards.greenhouse.io/acme", "https://jobs.ashbyhq.com/..%2f..%2fx", "https://boards.greenhouse.io/a?b=c/../../x y", "https://localhost/acme", "gopher://jobs.ashbyhq.com/acme", "",
	} {
		_, slug, err := ParseSearchBoardURL(bad)
		if bad == "https://boards.greenhouse.io/a?b=c/../../x y" {
			if err != nil || slug != "a" { // only the board's name is taken from an address
				t.Errorf("%q: %q, %v", bad, slug, err)
			}
			continue
		}
		if !isInput(err) {
			t.Errorf("%q is taken as a board", bad)
		}
		if _, err := s.SaveEmployerSearchIn(ctx, EmployerSearchIn{Name: "X", Company: "X", BoardURL: bad}); !isInput(err) {
			t.Errorf("%q is saved as a board: %v", bad, err)
		}
	}
	// A row that came with an imported file is not trusted either.
	for i, row := range [][2]string{{"Greenhouse", "../../secret"}, {"Greenhouse", "a/b?x=1"}, {"http://169.254.169.254", "acme"}} {
		mustExec(t, s, `INSERT INTO employer_searches(id, name, company, provider, slug, keywords, location, levels, remote, days) VALUES(?,'x','x',?,?,'','','',0,0)`, i+1, row[0], row[1])
		if _, err := s.CheckEmployerSearch(ctx, int64(i+1)); !isInput(err) {
			t.Errorf("%v was checked: %v", row, err)
		}
	}
	// A posting check only calls the boards it knows. Any other address stays unread.
	id := addJob(t, s, "Acme", "Engineer", "Research")
	for _, u := range []string{"http://169.254.169.254/latest", "https://boards.greenhouse.io.example.com/acme/jobs/1", "http://127.0.0.1:1/x"} {
		mustExec(t, s, `UPDATE jobs SET url=? WHERE id=?`, u, id)
		if pc, err := s.CheckPosting(ctx, id, "Check", ""); err != nil || pc.Result != "Unverified" {
			t.Errorf("%s: %+v %v", u, pc, err)
		}
	}
}

type failing struct{ err error }

func (f failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestABoardThatFailsSaysWhy(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id, err := s.SaveEmployerSearchIn(ctx, EmployerSearchIn{Name: "Go", Company: "Acme", BoardURL: "https://boards.greenhouse.io/acme"})
	if err != nil {
		t.Fatal(err)
	}
	fakeBoard(t, func(*http.Request) (int, string) { return 200, greenhouseFeed })
	if n, err := s.CheckEmployerSearch(ctx, id); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	noon, step := s.now(), 0
	check := func(name string, want string) {
		t.Helper()
		step++
		s.now = func() time.Time { return noon.Add(time.Duration(step) * time.Hour) }
		if _, err := s.CheckEmployerSearch(ctx, id); !isInput(err) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		list, err := s.ListEmployerSearches(ctx)
		if err != nil || len(list[0].Matches) != 2 || !strings.Contains(list[0].LastError, want) || strings.Contains(list[0].LastError, "api.") {
			t.Errorf("%s: %d listings, last error %q, %v", name, len(list[0].Matches), list[0].LastError, err)
		}
	}
	for name, r := range map[string]struct {
		code int
		body string
		want string
	}{
		"404": {404, `{"status":404}`, "HTTP 404"}, "500": {500, "", "HTTP 500"}, "redirect": {302, "", "HTTP 302"},
		"html": {200, "<html>", "unreadable"}, "cut": {200, greenhouseFeed[:40], "unreadable"}, "no list": {200, `{}`, "unreadable"}, "null": {200, `null`, "unreadable"},
		"other shape": {200, `{"jobs":[{"id":"x"},7,null]}`, "unreadable"}, "bad links": {200, `{"jobs":[{"id":1,"title":"X","absolute_url":"javascript:alert(1)"}]}`, "unreadable"},
	} {
		fakeBoard(t, func(*http.Request) (int, string) { return r.code, r.body })
		check(name, r.want)
	}
	boardHTTPCli = &http.Client{Transport: failing{context.DeadlineExceeded}}
	check("timeout", "in time")
	boardHTTPCli = &http.Client{Transport: failing{errors.New("dial tcp: lookup boards-api.greenhouse.io: no such host")}}
	check("no network", "Could not reach")
	// Titles from outside are cut and cleaned like any other text.
	fakeBoard(t, func(*http.Request) (int, string) {
		return 200, fmt.Sprintf(`{"jobs":[{"id":1,"title":"%s","absolute_url":"https://example.com/1","location":{"name":"a\u0000b"}}]}`, strings.Repeat("é", 5000))
	})
	step++
	if _, err := s.CheckEmployerSearch(ctx, id); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListEmployerSearches(ctx)
	if m := list[0].Matches[0]; len(m.Title) > maxLine+4 || !utf8.ValidString(m.Title) || m.Location != "ab" {
		t.Errorf("%d bytes, %q", len(m.Title), m.Location)
	}
}

func TestDatesHaveToBeDates(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id := addJob(t, s, "Acme", "Engineer", "Applied")
	setFollowUp(t, s, id, "2026-12-03")
	key := todayOf(t, s, false)[0].ActionKey
	_, call := localMCP(t, s)
	for _, bad := range []string{"0002-01-01", "2026-13-45", "2026-02-30", "not-a-date", "12/31/2026", "99999-01-01", "2026-1-2", "9999-12-31", "0026-12-03", "<script>"} {
		str := &bad
		for name, err := range map[string]error{
			"UpdateApplication applied":   s.UpdateApplication(ctx, UpdateAppIn{JobID: id, AppliedDate: str}),
			"UpdateApplication follow-up": s.UpdateApplication(ctx, UpdateAppIn{JobID: id, FollowUpDate: str}),
			"UpdateJob deadline":          s.UpdateJob(ctx, id, map[string]any{"application_deadline": bad}),
			"UpdateJob posted":            s.UpdateJob(ctx, id, map[string]any{"posting_date": bad}),
			"UpdateTodayAction":           s.UpdateTodayAction(ctx, key, "snooze", bad),
			"CreateJob":                   second(s.CreateJob(ctx, CreateJobIn{Company: "A", Title: "B", URL: "https://example.com/new", PostingDate: bad})),
			"SaveInterview":               second(s.SaveInterview(ctx, id, 0, bad, "", "", "", "")),
			"SaveInterview time":          second(s.SaveInterview(ctx, id, 0, bad+"T10:00", "", "", "", "")),
			"SaveCommunication":           second(s.SaveCommunication(ctx, id, 0, bad, "", "", "", "")),
			"TrackApplication":            second(s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: "Applied", AppliedDate: bad})),
			"TrackApplication submitted":  second(s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: "Applied", Submission: &SentMaterials{SubmittedAt: bad}})),
			"ImportEmployerMail received": second(s.ImportEmployerMail(ctx, EmployerMailIn{MessageID: bad, Company: "Acme", Role: "Engineer", Kind: "Receipt", Received: bad})),
			"ImportEmployerMail reply":    second(s.ImportEmployerMail(ctx, EmployerMailIn{MessageID: bad, Company: "Acme", Role: "Engineer", Kind: "Receipt", Received: "2026-12-01", FollowUp: bad})),
			"SaveProfileEntry":            second(s.SaveProfileEntry(ctx, ProfileEntry{Section: "experience", Title: "X", Start: strings.TrimSuffix(bad, "-01")})),
		} {
			if !isInput(err) {
				t.Errorf("%s took %q: %v", name, bad, err)
			}
		}
		for tool, args := range map[string]map[string]any{
			"update_application":  {"job_id": id, "follow_up_date": bad},
			"save_interview":      {"job_id": id, "when": bad},
			"save_communication":  {"job_id": id, "when": bad},
			"track_application":   {"job_id": id, "status": "Applied", "applied_date": bad},
			"import_gmail_update": {"message_id": "x" + bad, "company": "Acme", "role": "Engineer", "kind": "Receipt", "received": bad},
			"update_today_action": {"action_key": key, "action": "snooze", "snooze_until": bad},
			"create_job":          {"company": "A", "title": "B", "url": "https://example.com/new", "posting_date": bad},
			"update_job":          {"job_id": id, "fields": map[string]any{"posting_date": bad}},
		} {
			if e := call(tool, args, nil); e == "" {
				t.Errorf("%s took %q", tool, bad)
			}
		}
	}
	if n := rowsIn(t, s, `SELECT count(*) FROM interviews`) + rowsIn(t, s, `SELECT count(*) FROM communications`) + rowsIn(t, s, `SELECT count(*) FROM employer_messages`); n != 0 {
		t.Errorf("%d records were kept from refused calls", n)
	}
	// Old files have such dates in them. They must not count as long overdue.
	mustExec(t, s, `UPDATE jobs SET follow_up_date='0002-01-01', application_deadline='2026-13-45', posting_date='0001-01-01'`)
	mustExec(t, s, `UPDATE applications SET follow_up_date='0002-01-01', applied_date='not-a-date'`)
	if items := todayOf(t, s, true); len(items) != 0 {
		t.Errorf("%+v", items)
	}
	if st, err := s.HubStats(ctx); err != nil || st.OverdueFollowUps != 0 {
		t.Errorf("%+v %v", st, err)
	}
	if _, err := s.GetJobDetail(ctx, id); err != nil {
		t.Error(err)
	}
	if _, err := s.ComputeAnalytics(ctx); err != nil {
		t.Error(err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestNumbersHaveLimits(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	id := addJob(t, s, "Acme", "Engineer", "Applied")
	for _, bad := range []any{-1.0, 1.5, 1e18, math.Inf(1), math.NaN(), "90000", true, []any{1.0}, int64(math.MaxInt64), int(-5)} {
		if err := s.UpdateJob(ctx, id, map[string]any{"salary_min": bad}); !isInput(err) {
			t.Errorf("salary_min took %v: %v", bad, err)
		}
		if err := s.UpdateJob(ctx, id, map[string]any{"score_total": bad}); !isInput(err) {
			t.Errorf("score_total took %v: %v", bad, err)
		}
	}
	for _, in := range []CreateJobIn{{SalaryMin: -1}, {SalaryMax: -1}, {SalaryMin: math.MaxInt}, {SalaryMax: maxSalary + 1}} {
		in.Company, in.Title, in.URL = "A", "B", "https://example.com/new"
		if _, err := s.CreateJob(ctx, in); !isInput(err) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	start := time.Now()
	for _, w := range []int{-1, 366, math.MaxInt} {
		if _, err := s.ImportEmployerMail(ctx, EmployerMailIn{MessageID: fmt.Sprint(w), Company: "Acme", Role: "Engineer", Kind: "Receipt", Received: "2026-12-01", Window: w, Unit: "business days"}); !isInput(err) {
			t.Errorf("a window of %d: %v", w, err)
		}
	}
	if time.Since(start) > 5*time.Second {
		t.Error("counting business days took", time.Since(start))
	}
	year, years := 30000, 500
	if _, _, err := s.SaveCompany(ctx, CompanyIn{Company: "Acme", FoundedYear: &year}); !isInput(err) {
		t.Error("founded in 30000:", err)
	}
	if err := s.SaveJobProfile(ctx, JobProfileIn{JobID: id, YearsMin: &years}); !isInput(err) {
		t.Error("500 years of experience:", err)
	}
	for _, fq := range []FilterQuery{{Page: math.MaxInt, PageSize: math.MaxInt}, {Page: math.MinInt, PageSize: 1}, {PageSize: math.MinInt}, {MinScore: math.MaxInt}} {
		if _, err := s.QueryJobs(ctx, fq); err != nil {
			t.Errorf("%+v: %v", fq, err)
		}
	}
	_, call := localMCP(t, s)
	for tool, args := range map[string]map[string]any{
		"get_job": {"job_id": -1}, "update_job": {"job_id": 0, "fields": map[string]any{"notes": "x"}}, "save_interview": {"job_id": 1 << 40, "when": "2026-12-05"},
		"save_document": {"job_id": id, "record_id": 999, "content": "x"}, "save_communication": {"job_id": id, "record_id": 999, "notes": "x"},
	} {
		if e := call(tool, args, nil); e == "" {
			t.Errorf("%s took %v", tool, args)
		}
	}
	for _, limit := range []int{-5, 0, 1 << 40} {
		for _, tool := range []string{"list_employer_messages", "list_application_logs", "list_profile_gaps"} {
			if e := call(tool, map[string]any{"limit": limit}, nil); e != "" {
				t.Errorf("%s with limit %d: %s", tool, limit, e)
			}
		}
	}
}

func TestAJobThatIsGone(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	const gone = 999
	text := "x"
	for name, err := range map[string]error{
		"DismissJob": s.DismissJob(ctx, gone), "SaveApplicationLog": s.SaveApplicationLog(ctx, gone, &text, nil, nil, nil, nil),
		"SaveApplicationAnswer": s.SaveApplicationAnswer(ctx, gone, 0, "Q", "A"), "SetApplicationAnswersComplete": s.SetApplicationAnswersComplete(ctx, gone, true),
		"SaveFormProgress": s.SaveFormProgress(ctx, gone, "x", ""), "LinkScreeningQuestion": s.LinkScreeningQuestion(ctx, gone, "Q?", "general"),
		"UpdateApplication": s.UpdateApplication(ctx, UpdateAppIn{JobID: gone}), "MoveJobStage": second(s.MoveJobStage(ctx, gone, "applied")),
		"TrackApplication": second(s.TrackApplication(ctx, TrackAppIn{JobID: gone, Status: "Applied"})), "CheckPosting": second(s.CheckPosting(ctx, gone, "Open", "seen")),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// One job of a selection is gone: nothing changes, and Undo has nothing to undo.
	id := addJob(t, s, "Acme", "Engineer", "Research")
	for _, action := range []string{"stage", "priority", "dismiss", "followup"} {
		value := map[string]string{"stage": "applied", "priority": "High", "followup": "3"}[action]
		if n, err := s.BulkUpdateJobs(ctx, []int64{id, gone}, action, value); n != 0 || !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %d, %v", action, n, err)
		}
	}
	d, err := s.GetJobDetail(ctx, id)
	if err != nil || d.Job.Status != "Research" || d.Job.Priority != "" || d.Job.Dismissed || d.Job.FollowUpDate != "" {
		t.Errorf("%+v %v", d.Job, err)
	}
	if n, err := s.BulkUpdateJobs(ctx, []int64{id, id, id}, "stage", "applied"); n != 1 || err != nil {
		t.Errorf("the same job three times counts as %d, %v", n, err)
	}
}

func TestHugeAndStrangeText(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	posting := strings.Repeat("Responsibilities: ship Go services, own SQL; مرحبا 👩‍💻 日本語. ", 1800) // over 100 KB
	title := strings.Repeat("W", 1000)
	id, err := s.CreateJob(ctx, CreateJobIn{Company: "Ac\x00me \u202egro.elpmaxe\u202c", Title: title, URL: "https://example.com/huge", Notes: posting, SkillsRequired: posting, FitNotes: "\xff\xfe<script>alert(1)</script>"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateJob(ctx, id, map[string]any{"responsibilities": posting}); err != nil {
		t.Fatal(err)
	}
	doc, err := s.SaveDocument(ctx, id, 0, "Resume", "Long", posting)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDocument(ctx, id, 0, "Cover letter", "Long", posting); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveApplicationAnswer(ctx, id, 0, "Why?", posting); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	d, err := s.GetJobDetail(ctx, id)
	if err != nil || d.Job.Company != "Acme gro.elpmaxe" || d.Job.Title != title || d.Job.Notes != strings.TrimSpace(posting) && d.Job.Notes != posting || !utf8.ValidString(d.Job.FitNotes) {
		t.Errorf("%q, %d title, %d notes, %v", d.Job.Company, len(d.Job.Title), len(d.Job.Notes), err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the page of a job with a long posting takes %s", took)
	} else {
		t.Logf("the page of a job with a %d KB posting: %s", len(posting)>>10, took)
	}
	if _, err := s.TrackApplication(ctx, TrackAppIn{JobID: id, Status: "Applied", Submission: &SentMaterials{ResumeID: doc, ResumeFile: &SubmittedFile{Name: `C:\x\..\` + strings.Repeat("é", 900) + ".pdf", Content: []byte("x")}}}); err != nil {
		t.Fatal(err)
	}
	subs, err := s.loadSubmissions(ctx, id)
	if err != nil || len(subs) != 1 {
		t.Fatal(subs, err)
	}
	if f, err := s.GetSubmittedFile(ctx, subs[0].ID, "resume"); err != nil || len([]rune(f.Filename)) > 120 || !utf8.ValidString(f.Filename) {
		t.Errorf("%q %v", f.Filename, err)
	}
	if err := s.ProfileAndResumeText(ctx, posting); err != nil {
		t.Error(err)
	}
	s.RecordMCPCall(ctx, "p", "tool", true, 0, strings.Repeat("é", 1000)+"\x00")
	if ds, err := s.DataSummary(ctx); err != nil || !utf8.ValidString(ds.MCPAudit[0].Summary) {
		t.Errorf("the audit line broke a character: %v", err)
	}

	tooLong, over := strings.Repeat("W", maxLine+1), strings.Repeat("W", maxProse+1)
	for name, err := range map[string]error{
		"title":     second(s.CreateJob(ctx, CreateJobIn{Company: "A", Title: tooLong, URL: "https://example.com/n"})),
		"company":   s.UpdateJob(ctx, id, map[string]any{"company": tooLong}),
		"notes":     s.UpdateJob(ctx, id, map[string]any{"notes": over}),
		"document":  second(s.SaveDocument(ctx, id, 0, "Resume", "x", over)),
		"answer":    s.SaveApplicationAnswer(ctx, id, 0, "Q", over),
		"log":       s.SaveApplicationLog(ctx, id, &over, nil, nil, nil, nil),
		"screening": second(s.SaveScreeningAnswerByPrompt(ctx, "Q", "", over)),
		"résumé":    s.SetBaseResume(ctx, over),
		"search":    second(s.SaveEmployerSearchIn(ctx, EmployerSearchIn{Name: tooLong, Company: "x", BoardURL: "https://boards.greenhouse.io/acme"})),
		"mail":      second(s.ImportEmployerMail(ctx, EmployerMailIn{MessageID: "x", Company: "A", Role: "B", Kind: "Receipt", Received: "2026-12-01", Summary: over})),
	} {
		if !isInput(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// ProfileAndResumeText runs the text through everything that reads a résumé.
func (s *Store) ProfileAndResumeText(ctx context.Context, text string) error {
	if err := s.SetBaseResume(ctx, text); err != nil {
		return err
	}
	if _, _, _, err := RenderResumePDF(text, "x", "x"); err != nil {
		return err
	}
	_, err := RenderResumeDOCX(text, "x", "x")
	return err
}

// A stage nobody knows is refused. It used to put the job back among the leads.
func TestUnknownStagesAreRefused(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	fillStore(t, s, 3)
	if _, err := s.MoveJobStage(ctx, 1, "applied"); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"", "nowhere", "APPLIED!", "<script>"} {
		if _, err := s.MoveJobStage(ctx, 1, target); !isInput(err) {
			t.Errorf("moving to %q: %v", target, err)
		}
		if _, err := s.BulkUpdateJobs(ctx, []int64{1, 2}, "stage", target); !isInput(err) {
			t.Errorf("moving two to %q: %v", target, err)
		}
	}
	if d, err := s.GetJobDetail(ctx, 1); err != nil || d.Job.Status != "Applied" {
		t.Errorf("the job is %q now, %v", d.Job.Status, err)
	}
}
