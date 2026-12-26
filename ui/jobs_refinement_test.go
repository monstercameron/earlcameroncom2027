//go:build !js || !wasm

package ui

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/jobs"
)

// jobsOwner is a sample store behind a server, and a context whose calls go there
// as the owner.
func jobsOwner(t *testing.T) (context.Context, *jobs.Store) {
	t.Helper()
	_, cookie := setupWorkspaceTestStore(t)
	s, err := jobs.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UseJobs(nil); _ = s.Close() })
	if _, err := s.LoadSampleData(context.Background()); err != nil {
		t.Fatal(err)
	}
	UseJobs(s)
	site := AdminSession(NewApp().Handler())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookie})
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return rpc.WithBaseURL(context.Background(), srv.URL), s
}

func TestJobsTriageWithout(t *testing.T) {
	d := JobsTriageOut{Jobs: []JobCardOut{{ID: 1}, {ID: 2}, {ID: 3}}, Counts: map[string]int{"new": 3, "interested": 0}}
	got := jobsTriageWithout(d, 2, "new", "interested")
	if len(got.Jobs) != 2 || got.Jobs[1].ID != 3 || got.Counts["new"] != 2 || got.Counts["interested"] != 1 {
		t.Errorf("%+v", got)
	}
	if len(d.Jobs) != 3 || d.Jobs[1].ID != 2 || d.Counts["new"] != 3 {
		t.Errorf("the old answer changed: %+v", d)
	}
	// Dismissing leads to no stage, and a lead that already went counts once.
	if got = jobsTriageWithout(got, 2, "new", "dismissed"); got.Counts["new"] != 2 {
		t.Errorf("%+v", got.Counts)
	}
	if got = jobsTriageWithout(got, 1, "new", "dismissed"); got.Counts["new"] != 1 || len(got.Counts) != 2 {
		t.Errorf("%+v", got.Counts)
	}
}

func TestJobsBulkUndoTouchesOnlyWhatChanged(t *testing.T) {
	before := []JobCardOut{{ID: 1, Priority: "High"}, {ID: 2, Dismissed: true}, {ID: 3, Priority: "High"}}
	back, ok := jobsBulkUndo("dismiss", before)
	if !ok || len(back) != 1 || back[0].Action != "restore" || !slices.Equal(back[0].IDs, []int64{1, 3}) {
		t.Errorf("%+v", back)
	}
	if back, _ = jobsBulkUndo("restore", before); len(back) != 1 || !slices.Equal(back[0].IDs, []int64{2}) {
		t.Errorf("%+v", back)
	}
	if back, _ = jobsBulkUndo("priority", before); len(back) != 2 || back[0].Value != "High" || back[1].Value != "" || !slices.Equal(back[0].IDs, []int64{1, 3}) {
		t.Errorf("%+v", back)
	}
	if _, ok = jobsBulkUndo("move", before); ok {
		t.Error("a move is undone job by job")
	}
}

func TestJobsFlowOptionsTellJobsApart(t *testing.T) {
	list := []LinkedJobOut{{1, "Zeta", "Engineer", "Applied"}, {2, "Acme", "Engineer", "Applied"}, {3, "Acme", "Engineer", "Rejected"}, {4, "Beta", "Dev", "Research"}, {5, "Beta", "Dev", "Research"}}
	var got []string
	for _, o := range jobsFlowOptions(list) {
		got = append(got, o.Value+" "+o.Label.Resolve(context.Background()))
	}
	want := []string{"2 Acme, Engineer (Applied)", "3 Acme, Engineer (Rejected)", "4 Beta, Dev (Research, job 4)", "5 Beta, Dev (Research, job 5)", "1 Zeta, Engineer"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestJobsMomentTimes(t *testing.T) {
	for stored, field := range map[string]string{"2026-12-01": "2026-12-01T00:00", "2026-12-01T09:30": "2026-12-01T09:30", "2026-12-01 09:30:15": "2026-12-01T09:30", "": ""} {
		if got := jobsFieldTime(stored); got != field {
			t.Errorf("%q: %q", stored, got)
		}
	}
	if got := jobsKeptTime("2026-12-01T00:00", "2026-12-01"); got != "2026-12-01" {
		t.Errorf("a day alone got an hour: %q", got)
	}
	if got := jobsKeptTime("2026-12-02T10:00", "2026-12-01"); got != "2026-12-02T10:00" {
		t.Errorf("a new time was dropped: %q", got)
	}
}

func TestJobsCheckedNoteSaysTheResult(t *testing.T) {
	seen := map[string]bool{}
	for _, result := range []string{"Open", "Closed", "Unverified"} {
		seen[jobsCheckedNote(PostingCheckOut{Result: result}).Title.Resolve(context.Background())] = true
	}
	if len(seen) != 3 {
		t.Errorf("%v", seen)
	}
}

func TestJobsEntryDraftDirty(t *testing.T) {
	var none *jobsEntryDraft
	d := newJobsEntryDraft(JobProfileEntryDTO{ID: 1, Title: "Engineer", OnResume: true})
	if none.dirty(rx.Untracked()) || d.dirty(rx.Untracked()) {
		t.Error("nothing was typed yet")
	}
	d.org.Set("Acme")
	if !d.dirty(rx.Untracked()) {
		t.Error("the company was changed")
	}
}

// Clearing the label of a résumé version is a change like any other.
func TestJobsSaveDocClearsTheVersion(t *testing.T) {
	ctx, s := jobsOwner(t)
	in := JobDocIn{JobID: 1, Kind: "Resume", Title: "Résumé", Content: "Sam Example\n\nEXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Built Go services.", Variant: "Go platform"}
	for _, label := range []string{"Go platform", ""} {
		in.Variant = label
		out, err := JobsSaveDoc.Call(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		in.RecordID = out.DocumentID
		if d, err := s.GetJobDetail(ctx, 1); err != nil || d.Job.ResumeVariant != label {
			t.Errorf("%q, want %q (%v)", d.Job.ResumeVariant, label, err)
		}
	}
}

// The pickers start from a few jobs and ask the server for the rest, so every job
// can be found and the page does not carry them all.
func TestJobsPick(t *testing.T) {
	ctx, s := jobsOwner(t)
	for i := range 130 {
		if _, err := s.CreateJob(ctx, jobs.CreateJobIn{Company: fmt.Sprintf("Bulk %d", i%2), Title: fmt.Sprintf("Engineer %03d", i), URL: fmt.Sprintf("https://example.com/bulk/%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := JobsWorkflow.Call(ctx, JobsWorkflowIn{})
	if err != nil {
		t.Fatal(err)
	}
	r := page.Readiness
	if len(page.Jobs) != 50 || page.Jobs[0].Company == "" || page.Jobs[0].Status == "" || len(r.Blocked) != jobsFlowSent || r.Counts.Blocked < 130 {
		t.Errorf("%d to pick from, %d of %d blocked", len(page.Jobs), len(r.Blocked), r.Counts.Blocked)
	}
	if page, err = JobsWorkflow.Call(ctx, JobsWorkflowIn{Rows: 200}); err != nil || len(page.Readiness.Blocked) != r.Counts.Blocked {
		t.Errorf("%d blocked when asked for all, %v", len(page.Readiness.Blocked), err)
	}
	for in, want := range map[JobsPickIn]int{
		// A number is also a job's own: job 7, and job 12 beside 012, 112 and 120 to 129.
		{Q: "bulk 007"}: 2, {Q: "ENGINEER 12"}: 13, {Q: "bulk"}: 30, {Q: "no such job"}: 0,
		{Company: "bulk 1", Q: "00"}: 5, {Company: "bulk"}: 0, {Q: "<script>"}: 0,
	} {
		out, err := JobsPick.Call(ctx, in)
		if err != nil || len(out.Jobs) != want || out.More != (in.Q == "bulk") {
			t.Errorf("%+v: %d jobs, more %v, %v", in, len(out.Jobs), out.More, err)
		}
	}
	if _, err := JobsPick.Call(context.Background(), JobsPickIn{}); err == nil {
		t.Error("a stranger can search the jobs")
	}
	list := []LinkedJobOut{{1, "Beta Labs", "A", ""}, {2, "Acme", "Lab lead", ""}, {3, "Beta Labs", "B", ""}}
	if got := jobsFlowCompanies(list, "lab"); len(got) != 1 || got[0].Value != "Beta Labs" {
		t.Errorf("employers called lab: %+v", got)
	}
}

// Quick presses: each answers for the lead that was on the page, none is lost,
// and each can be taken back, also before it was sent.
func TestJobsTriageDecisions(t *testing.T) {
	ctx, s := jobsOwner(t)
	for i := range 5 {
		if _, err := s.CreateJob(ctx, jobs.CreateJobIn{Company: "Queue", Title: fmt.Sprintf("Lead %d", i), URL: fmt.Sprintf("https://example.com/lead/%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := JobsTriage.Call(ctx, JobsTriageIn{Stage: "new", Q: "queue"})
	if err != nil || len(first.Jobs) != 5 || first.Total != 5 {
		t.Fatalf("%d of %d, %v", len(first.Jobs), first.Total, err)
	}
	ctx, owner := rx.NewRootContext(ctx)
	defer owner.Dispose()
	q := &jobsTriage{
		ctx: ctx, data: rx.NewEqual(first, func(a, b JobsTriageOut) bool { return false }), stage: rx.New("new"), at: rx.New(1), pending: rx.New(0),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{}), sending: true, // the test sends
	}
	id := func(i int) int64 { return first.Jobs[i].ID }
	q.dismiss()              // 1
	q.moveTo("Preparing")    // 2
	q.moveTo("Interested")   // 3
	q.moveTo("No such step") // 4, which the server refuses
	if now, _ := q.now(); now.ID != id(0) || len(q.steps) != 4 || q.pending.Peek() != 4 || q.data.Peek().Total != 1 {
		t.Fatalf("on %d, %d to send, %+v", now.ID, len(q.steps), q.data.Peek().Counts)
	}
	for len(q.steps) > 0 {
		q.carryOut(ctx, q.steps[0])
		q.steps = q.steps[1:]
	}
	status := func(i int) string {
		d, err := s.GetJobDetail(ctx, id(i))
		if err != nil {
			t.Fatal(err)
		}
		if d.Job.Dismissed {
			return "dismissed"
		}
		return d.Job.Status
	}
	if got := []string{status(0), status(1), status(2), status(3), status(4)}; !slices.Equal(got, []string{"Research", "dismissed", "Preparing", "Interested", "Research"}) {
		t.Errorf("%q", got)
	}
	if now, _ := q.now(); now.ID != id(4) || len(q.data.Peek().Jobs) != 2 {
		t.Errorf("the refused lead is not back: on %d with %d", now.ID, len(q.data.Peek().Jobs))
	}
	// Three presses of U take back the three that went through, the last first.
	for _, i := range []int{3, 2, 1} {
		q.undo()
		if now, _ := q.now(); now.ID != id(i) {
			t.Errorf("undo shows %d, want %d", now.ID, id(i))
		}
	}
	q.undo() // nothing is left to undo
	if len(q.steps) != 3 {
		t.Fatalf("%d steps", len(q.steps))
	}
	for _, s := range q.steps {
		q.carryOut(ctx, s)
	}
	for i := range 5 {
		if got := status(i); got != "Research" {
			t.Errorf("lead %d is %s", i, got)
		}
	}
	if d := q.data.Peek(); d.Total != 5 || d.Counts["new"] != first.Counts["new"] || d.Counts["interested"] != first.Counts["interested"] {
		t.Errorf("%d in total, %v, want %v", d.Total, d.Counts, first.Counts)
	}
}

func TestJobsWebURL(t *testing.T) {
	for _, raw := range []string{"https://example.com/a?b=c#d", "http://example.com", " https://example.com/1 ", "https://例え.example.com/職"} {
		if jobsWebURL(raw) != strings.TrimSpace(raw) {
			t.Errorf("%q is not a link", raw)
		}
	}
	for _, raw := range []string{"", "javascript:alert(1)", "JavaScript:alert(1)", " javascript:alert(1)", "java\nscript:alert(1)", "data:text/html,<script>alert(1)</script>", "vbscript:x", "file:///etc/passwd",
		"//example.com", "/jobs/1", "example.com", "https://", "https:///x", "https://bank.example.com@192.0.2.1/", "https://example.com/\x00", "blob:https://example.com/1", "ftp://example.com"} {
		if got := jobsWebURL(raw); got != "" {
			t.Errorf("%q leads to %q", raw, got)
		}
	}
}

// What a stranger wrote reaches every page as text: no tag of it is live, and no
// address of it is a link.
func TestJobsHostileText(t *testing.T) {
	get := jobsParitySite(t)
	const tag, link = `"><img src=x onerror=alert(1)><script>alert(2)</script>`, "javascript:alert(3)"
	ctx, s := context.Background(), jobsBackend
	id, err := s.CreateJob(ctx, jobs.CreateJobIn{Company: "Evil " + tag, Title: "Lead " + tag + strings.Repeat("W", 700), URL: "https://example.com/evil", Notes: tag, NextAction: tag, SkillsRequired: tag})
	if err != nil {
		t.Fatal(err)
	}
	// Older data and imports did not pass the checks of today.
	db, err := sql.Open("sqlite", s.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`UPDATE jobs SET url='` + link + `', gaps_questions='` + tag + `', fit_notes='` + tag + `' WHERE id=?`,
		`INSERT INTO form_progress(job_id, form_url, action) VALUES(?, '` + link + `', '` + tag + `')`,
		`INSERT INTO application_logs(job_id, company_summary, notes, updated_at) VALUES(?, '` + tag + `', '` + tag + `', '2026-12-01')`,
	} {
		if _, err := db.ExecContext(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	page := "/jobs/" + strconv.FormatInt(id, 10)
	for _, path := range []string{"/jobs", "/jobs/today", "/jobs/triage", "/jobs/list", "/jobs/workflow", "/jobs/workflow?view=logs", page, page + "?tab=timeline", page + "?tab=resume", page + "?tab=prep"} {
		code, body := get(path)
		if code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
		for _, bad := range []string{"<img src=x", "<script>alert", `href="javascript:`} {
			if strings.Contains(body, bad) {
				t.Errorf("%s has a live %s", path, bad)
			}
		}
	}
}

// Two calls of an assistant can arrive together before there is a handler. Run
// with -race to see the difference.
func TestJobsMCPFirstCallsTogether(t *testing.T) {
	jobsOwner(t)
	h := JobsMCPMiddleware(http.NotFoundHandler())
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader("{}")))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("without a token: %d", rec.Code)
			}
		})
	}
	wg.Wait()
}

// Every stored set of levels has a name in the list, and the line under a search
// says what it looks for.
func TestJobsSearchFilters(t *testing.T) {
	if got := jobsSearchFilters(EmployerSearchOut{Keywords: "engineer, platform", Levels: "23", Remote: true}); !strings.Contains(got, "engineer or platform") || !strings.Contains(got, "2") || !strings.Contains(got, "remote only") {
		t.Errorf("%q", got)
	}
	if got := jobsSearchFilters(EmployerSearchOut{}); !strings.Contains(got, "any title") {
		t.Errorf("%q", got)
	}
}

// A button's name for screen readers has to hold the words on it, or somebody who
// says them to a voice control gets nowhere (WCAG 2.5.3).
func TestJobsControlNamesHoldTheirText(t *testing.T) {
	get := jobsParitySite(t)
	for _, path := range []string{"/jobs", "/jobs/today", "/jobs/triage", "/jobs/list", "/jobs/list?view=searches", "/jobs/list?view=research", "/jobs/workflow", "/jobs/workflow?view=mail", "/jobs/profile", "/jobs/metrics", "/jobs/report", "/jobs/data", "/jobs/1", "/jobs/1?tab=timeline", "/jobs/1?tab=resume", "/jobs/1?tab=prep"} {
		code, page := get(path)
		if code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
			continue
		}
		_, page, _ = strings.Cut(page, "<main")
		for _, tag := range []string{"button", "a"} {
			for _, part := range strings.Split(page, "<"+tag+" ")[1:] {
				open, rest, _ := strings.Cut(part, ">")
				_, name, named := strings.Cut(open, `aria-label="`)
				if !named {
					continue
				}
				name, _, _ = strings.Cut(name, `"`)
				body, _, _ := strings.Cut(rest, "</"+tag+">")
				text := strings.ReplaceAll(jobsVisibleText(body), "opens in a new tab", "") // only for screen readers
				if letters := strings.Trim(text, "▾↕↗×‹›✓() "); letters != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(letters)) {
					t.Errorf("%s: %q reads %q", path, name, letters)
				}
			}
		}
	}
}

// jobsVisibleText is the text of some HTML without what only a screen reader gets.
func jobsVisibleText(body string) string {
	var out strings.Builder
	for i, part := range strings.Split(body, "<") {
		text := part
		if i > 0 {
			_, text, _ = strings.Cut(part, ">")
		}
		out.WriteString(text + " ")
	}
	return strings.Join(strings.Fields(out.String()), " ")
}
