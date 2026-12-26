//go:build !js || !wasm

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/jobs"
)

// jobsParitySite is the tracker with something on every page: a job that closes
// soon, one that was sent with its documents, an interview, mail and a question.
func jobsParitySite(t *testing.T) func(path string) (int, string) {
	t.Helper()
	_, cookie := setupWorkspaceTestStore(t)
	ctx := t.Context()
	js, err := jobs.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		UseJobs(nil)
		_ = js.Close()
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = js.LoadSampleData(ctx)
	must(err)
	day := func(ahead int) string { return time.Now().AddDate(0, 0, ahead).Format(time.DateOnly) }
	resume := "Pat Example\nEngineer\npat@example.com\n\nEXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Built Go services.\n\nCERTIFICATIONS\nCertified Kubernetes Administrator (in progress)"
	must(js.SaveProfileFields(ctx, map[string]string{"name": "Pat Example", "email": "pat@example.com"}))
	must(js.SetBaseResume(ctx, resume))
	must(js.UpdateJob(ctx, 1, map[string]any{"application_deadline": day(3), "skills_required": "Certified Kubernetes Administrator; two of Go, Rust and Zig"}))
	// The check is only drawn for a job with a résumé of its own.
	_, err = js.SaveDocument(ctx, 1, 0, "Resume", "Résumé for Brightwater", resume)
	must(err)
	_, err = js.SaveDocument(ctx, 1, 0, "Cover Letter", "Letter to Brightwater", "Dear team,\nI build services.")
	must(err)
	must(js.LinkScreeningQuestion(ctx, 1, "Why this team?", "general"))
	_, err = js.TrackApplication(ctx, jobs.TrackAppIn{JobID: 4, Status: "Applied", AppliedDate: day(-5), Submission: &jobs.SentMaterials{
		ResumeFile: &jobs.SubmittedFile{Name: "sent.pdf", Content: []byte("%PDF-1.4 sent")}, Confirmation: "Confirmation 42", Answers: "Question: Why?\nAnswer: Because.",
	}})
	must(err)
	_, err = js.SaveInterview(ctx, 4, 0, day(2)+"T10:00", "System design", "Robin", "", "")
	must(err)
	_, err = js.ImportEmployerMail(ctx, jobs.EmployerMailIn{JobID: 4, MessageID: "mail-1@example.com", Company: "Civic Lantern", Role: "Software Engineer, Public Data", Received: day(-1), Kind: "Interview"})
	must(err)
	UseJobs(js)

	site := JobsMCPMiddleware(AdminSession(JobsHTTPMiddleware(NewApp().Handler())))
	return func(path string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookie})
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
}

// Every page of the section is drawn on the server, in both modes, without an
// inline style: the site's policy blocks those.
func TestJobsParityPages(t *testing.T) {
	get := jobsParitySite(t)
	inline := regexp.MustCompile(`<[^>]*\sstyle="[^"]*"`)
	for _, c := range []struct {
		path string
		want []string
	}{
		{"/jobs/today", []string{"Application deadlines", "Brightwater Analytics", "Civic Lantern"}},
		{"/jobs/today?all=1", []string{"Application deadlines"}},
		{"/jobs/workflow", []string{"Application workflow", "Answers bank (1 open)", "Brightwater Analytics"}},
		{"/jobs/workflow?view=answers", []string{"Why this team?"}},
		{"/jobs/workflow?view=mail", []string{"Employer emails", "Civic Lantern"}},
		{"/jobs/workflow?view=logs", []string{"Missing log first"}},
		{"/jobs/workflow?view=nothing&mail_kind=Spam&log_sort=salary", []string{"Application workflow"}},
		{"/jobs/triage?show=new&sort=deadline", []string{"Deadline soonest", "Brightwater Analytics"}},
		{"/jobs/triage?minScore=99&q=zzz", []string{"Reset filters"}},
		{"/jobs/list?view=searches", []string{"Level 1", "Level 2", "Level 3"}},
		{"/jobs/1?tab=resume", []string{"Cover letter", "Application deadline", "Closes in 3 days"}},
		{"/jobs/4?tab=prep", []string{"Interview round", "System design", "What you sent", "Confirmation 42", "All form answers recorded &amp; verified", "/jobs/workflow/file?submission="}},
		{"/jobs/metrics", []string{"Lead source", "Role type", "Fit score", "Full report", `href="/jobs/report`}},
		{"/jobs/report", []string{"Executive summary", "Pipeline and conversion", "Today and workflow health", "Compensation and fit", "Activity and sourcing", "Outcomes and résumé performance", "Market, skills and geography",
			"Copy Markdown", "Print / PDF", "Refresh", "95% CI", "Jobs by stage", "75th percentile", "Top hiring states", "/jobs/workflow?view=answers"}},
	} {
		for _, mode := range []string{"dark", "light"} {
			path := c.path + "?mode=" + mode
			if strings.Contains(c.path, "?") {
				path = c.path + "&mode=" + mode
			}
			code, body := get(path)
			if code != http.StatusOK {
				t.Errorf("GET %s = %d", path, code)
				continue
			}
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("GET %s has no %q", path, w)
				}
			}
			if bad := inline.FindString(body); bad != "" {
				t.Errorf("GET %s has an inline style: %s", path, bad)
			}
		}
	}
}

// The tabs, the palette and the routes have to name the same places, and a word
// must not be taken for the number of a job.
func TestJobsTabsHaveRoutes(t *testing.T) {
	get := jobsParitySite(t)
	var keys []string
	commands := map[string]string{}
	for _, c := range workspaceCommands(t.Context(), nil) {
		commands[c.ID] = c.Label.Resolve(t.Context())
	}
	for i, tab := range jobsSubTabs {
		keys = append(keys, tab.Key)
		code, body := get(tab.Href)
		if code != http.StatusOK {
			t.Errorf("GET %s = %d", tab.Href, code)
		}
		if !regexp.MustCompile(`<a [^>]*href="` + tab.Href + `"[^>]*aria-current="page"|<a [^>]*aria-current="page"[^>]*href="` + tab.Href + `"`).MatchString(body) {
			t.Errorf("%s does not mark its own tab", tab.Href)
		}
		if i > 0 && commands["jobs-"+tab.Key] != "Jobs: "+tab.Label {
			t.Errorf("the palette calls %s %q", tab.Key, commands["jobs-"+tab.Key])
		}
	}
	if got := strings.Join(keys, " "); got != "board today triage list workflow profile metrics report data" {
		t.Errorf("the tabs are %q", got)
	}
}

// What the check knows about a skill reaches the page, above all the reason why
// a person has to look.
func TestJobsEvidenceReasons(t *testing.T) {
	get := jobsParitySite(t)
	_, body := get("/jobs/1?tab=resume")
	for _, want := range []string{
		"The cited wording does not establish that the candidate holds this credential.",
		"The posting asks for at least 2 of these, and the résumé shows 1.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if strings.Contains(body, "The check could not tell whether") {
		t.Error("the reason is known, but the page gives the general one")
	}

	out := toResumeCheckOut(jobs.ResumeCheck{Evidence: jobs.ResumeEvidence{Requirements: []jobs.RequirementEvidence{
		{Requirement: "Oracle", Status: "missing", ContextFields: []string{"employer", "project name"}},
		{Requirement: "one of Go and C", Status: "exact", Count: &jobs.SkillCount{Minimum: 1, Matched: []string{"Go", "C"}}, Note: "n"},
	}}})
	if got := jobsEvidenceHint(out.Requirements[0]); got != "It is only named in the employer and the project name, which doesn't show experience with it." {
		t.Errorf("context: %q", got)
	}
	if q := out.Requirements[1]; q.Note != "n" || q.Count == nil || *q.Count != (SkillCountOut{Minimum: 1, Matched: 2}) {
		t.Errorf("%+v", q)
	}
}

// The drawer and the page of a job share the tracker, so its deadline follows the
// same rule as its other fields: a refresh keeps what is being typed.
func TestJobsTrackerDeadline(t *testing.T) {
	tr := newJobsTracker(context.Background(), nil, nil)
	d := JobDetailOut{Job: JobCardOut{ID: 1, Deadline: "2026-12-30"}}
	tr.load(d)
	if got := tr.fields["deadline"].Peek(); got != "2026-12-30" {
		t.Fatalf("loaded %q", got)
	}
	tr.fields["deadline"].Set("2027-01-02")
	tr.load(d)
	if got := tr.fields["deadline"].Peek(); got != "2027-01-02" {
		t.Errorf("a refresh put back %q", got)
	}
	tr.load(JobDetailOut{Job: JobCardOut{ID: 2}})
	if got := tr.fields["deadline"].Peek(); got != "" {
		t.Errorf("the next job shows %q", got)
	}
	for v, bad := range map[string]bool{"": false, "2026-12-30": false, "0002-12-30": true, "0202-12-30": true, "2026-12-30T09:30": false, "20260-01-01": true, "9999-12-30": true, "soon": true} {
		if got := !jobsFullYear(v).Zero(); got != bad {
			t.Errorf("%q rejected: %v", v, got)
		}
	}
}
