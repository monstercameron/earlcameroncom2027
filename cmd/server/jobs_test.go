//go:build !js || !wasm

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/jobs"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// jobsSite serves the job tracker the way run does, over an empty database.
func jobsSite(t *testing.T) (*jobs.Store, http.Handler, *http.Cookie) {
	t.Helper()
	ctx, quiet := t.Context(), slog.New(slog.DiscardHandler)
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bs.Close() })
	if _, err := ui.UseBlog(ctx, bs, quiet); err != nil {
		t.Fatal(err)
	}
	token, err := bs.StartSession(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	js, err := openJobs(ctx, t.TempDir(), nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ui.UseJobs(nil)
		js.Close()
	})
	h := ui.JobsMCPMiddleware(ui.AdminSession(ui.JobsHTTPMiddleware(ui.NewApp().Handler())))
	return js, h, &http.Cookie{Name: ui.AdminCookie, Value: token}
}

func addSubmission(t *testing.T, js *jobs.Store) (jobID, submissionID int64) {
	t.Helper()
	ctx := t.Context()
	jobID, err := js.CreateJob(ctx, jobs.CreateJobIn{Company: "Acme", Title: "Engineer", URL: "https://example.com/1", Source: "Referral", WorkArrangement: "Remote", Industry: "Maps", Priority: "High"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.TrackApplication(ctx, jobs.TrackAppIn{JobID: jobID, Status: "Applied", Submission: &jobs.SentMaterials{
		ResumeFile: &jobs.SubmittedFile{Name: `Zoë "CV".pdf`, Content: []byte("%PDF-1.4 sent")}, Answers: "Question: Why?\nAnswer: Because.",
	}}); err != nil {
		t.Fatal(err)
	}
	d, err := js.GetJobDetail(ctx, jobID)
	if err != nil || len(d.Submissions) != 1 {
		t.Fatal(d.Submissions, err)
	}
	return jobID, d.Submissions[0].ID
}

func TestSubmittedFileDownload(t *testing.T) {
	js, h, cookie := jobsSite(t)
	_, sub := addSubmission(t, js)
	get := func(h http.Handler, query string, owner bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/jobs/workflow/file"+query, nil)
		if owner {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	good := fmt.Sprintf("?submission=%d&kind=resume", sub)

	rec := get(h, good, true)
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-1.4 sent" {
		t.Fatalf("%d %q", rec.Code, rec.Body)
	}
	for k, want := range map[string]string{"Content-Type": "application/pdf", "X-Content-Type-Options": "nosniff", "Cache-Control": "private, no-store"} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if disposition, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition")); err != nil || disposition != "attachment" || params["filename"] != "Zoë CV.pdf" {
		t.Error(rec.Header().Get("Content-Disposition"), err)
	}

	// The site sends a stranger to the sign-in page, and the handler refuses on its own as well.
	if rec := get(h, good, false); rec.Code != http.StatusSeeOther || strings.Contains(rec.Body.String(), "%PDF") {
		t.Errorf("signed out: %d %q", rec.Code, rec.Body)
	}
	if rec := get(ui.JobsHTTPMiddleware(http.NotFoundHandler()), good, true); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a checked session: %d", rec.Code)
	}
	for query, want := range map[string]int{
		"": http.StatusBadRequest, "?submission=0&kind=resume": http.StatusBadRequest, "?submission=-1&kind=resume": http.StatusBadRequest,
		"?submission=x&kind=resume": http.StatusBadRequest, fmt.Sprintf("?submission=%d", sub): http.StatusBadRequest,
		fmt.Sprintf("?submission=%d&kind=Resume", sub): http.StatusBadRequest,
		fmt.Sprintf("?submission=%d&kind=letter", sub): http.StatusNotFound, "?submission=9999&kind=resume": http.StatusNotFound,
	} {
		if rec := get(h, query, true); rec.Code != want {
			t.Errorf("%q: %d, want %d", query, rec.Code, want)
		}
	}
}

// An assistant can fetch the files its tools point to with the token it already
// has, and nothing else of the site.
func TestJobsDownloadsWithToken(t *testing.T) {
	js, h, cookie := jobsSite(t)
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bs.Close() })
	if _, err := ui.UseBlog(t.Context(), bs, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	session, err := bs.StartSession(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	cookie = &http.Cookie{Name: cookie.Name, Value: session}
	token := func(scope string) string {
		t.Helper()
		raw, _, err := bs.CreateToken(t.Context(), scope, []string{scope}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	good, wrong := token(blog.ScopeJobsMCP), token(blog.ScopeWatchUpload)
	_, sub := addSubmission(t, js)
	if err := js.SetBaseResume(t.Context(), "Sam Example\nEXPERIENCE\n- Built it."); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, auth string, owner bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if owner {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	resume, file := "/jobs/resume/base.txt", fmt.Sprintf("/jobs/workflow/file?submission=%d&kind=resume", sub)
	for path, want := range map[string]string{resume: "Sam Example", file: "%PDF-1.4 sent"} {
		safe := func(rec *httptest.ResponseRecorder, how string) {
			t.Helper()
			if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s %s: %v", path, how, rec.Header())
			}
		}
		for _, auth := range []string{"Bearer " + good, "bearer " + good} {
			rec := do(http.MethodGet, path, auth, false)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
				t.Errorf("%s with a token: %d %q", path, rec.Code, rec.Body)
			}
			safe(rec, "with a token")
		}
		// A wrong token is refused, even next to a good session.
		for _, auth := range []string{"Bearer " + wrong, "Bearer nonsense", "Bearer ", "Bearer", "Basic c2FtOnNhbQ==", good} {
			for _, owner := range []bool{false, true} {
				rec := do(http.MethodGet, path, auth, owner)
				if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != `Bearer realm="jobs:mcp"` || strings.Contains(rec.Body.String(), want) {
					t.Errorf("%s with %.12q: %d %q", path, auth, rec.Code, rec.Header().Get("WWW-Authenticate"))
				}
				safe(rec, "refused")
			}
		}
		// Without one, the session decides as before.
		rec := do(http.MethodGet, path, "", true)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s with the session: %d %q", path, rec.Code, rec.Body)
		}
		safe(rec, "with the session")
		rec = do(http.MethodGet, path, "", false)
		if rec.Code != http.StatusSeeOther || strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s signed out: %d %q", path, rec.Code, rec.Body)
		}
		safe(rec, "signed out")
	}
	// The database and the base résumé are for the owner's browser alone.
	for _, c := range [][2]string{{http.MethodPost, "/jobs/import"}, {http.MethodPost, "/jobs/upload-base-resume"}, {http.MethodGet, "/jobs/export"}, {http.MethodGet, "/jobs/report"}, {http.MethodGet, "/jobs"}} {
		rec := do(c[0], c[1], "Bearer "+good, false)
		if rec.Code == http.StatusOK || rec.Code >= 500 || strings.Contains(rec.Body.String(), "SQLite") {
			t.Errorf("%s %s with only a token: %d", c[0], c[1], rec.Code)
		}
	}
	if p, err := js.ReadProfile(t.Context()); err != nil || !strings.HasPrefix(p.BaseResume, "Sam Example") {
		t.Error("the base résumé changed", err)
	}
}

func TestJobsReportRPC(t *testing.T) {
	js, h, cookie := jobsSite(t)
	addSubmission(t, js)
	call := func(owner bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/_fw/rpc/jobs.report", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if owner {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := call(false); rec.Code != http.StatusUnauthorized {
		t.Errorf("a stranger gets %d", rec.Code)
	}
	var out ui.JobReportOut
	if rec := call(true); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatal(rec.Code, rec.Body)
	}
	if out.Analytics.AppliedCount != 1 || out.Activity.Submissions != 1 || out.Activity.SubmittedFiles != 1 || out.ActivePipeline != 1 || len(out.Stages) == 0 || out.Analytics.VariantApps != nil ||
		!strings.HasPrefix(out.Markdown, "# Job search report") || strings.Contains(out.Markdown, "Acme") {
		t.Errorf("%+v", out)
	}
}

func TestJobsWorkflowRPCs(t *testing.T) {
	js, h, cookie := jobsSite(t)
	job, sub := addSubmission(t, js)
	send := func(proc string, in any, owner bool) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/_fw/rpc/"+proc, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if owner {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	call := func(proc string, in, out any) {
		t.Helper()
		rec := send(proc, in, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", proc, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v %s", proc, err, rec.Body)
		}
	}
	refused := func(proc string, in any, want int) {
		t.Helper()
		if rec := send(proc, in, true); rec.Code != want {
			t.Errorf("%s %+v: %d, want %d: %s", proc, in, rec.Code, want, rec.Body)
		}
	}
	for _, proc := range []string{"jobs.today", "jobs.todayAction", "jobs.workflow", "jobs.saveScreeningAnswer", "jobs.linkScreeningQuestion", "jobs.importEmployerMail", "jobs.completeAnswers", "jobs.prep"} {
		if rec := send(proc, struct{}{}, false); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s answers a stranger with %d", proc, rec.Code)
		}
	}
	var id int64
	var ok bool

	// Deadlines, on a new lead and on an old one.
	soon := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	call("jobs.create", ui.JobCreateIn{Company: "Birch", Title: "Analyst", URL: "https://example.com/2", WorkArrangement: "Hybrid", Industry: "Trees", Deadline: soon}, &id)
	lead := id
	refused("jobs.create", ui.JobCreateIn{Company: "Cedar", Title: "Analyst", URL: "https://example.com/3", Deadline: "soon"}, http.StatusUnprocessableEntity)
	refused("jobs.update", ui.JobUpdateIn{JobID: lead, Status: new("Interested"), Deadline: new("soon")}, http.StatusUnprocessableEntity)
	detail := func(id int64) (d ui.JobDetailOut) {
		t.Helper()
		call("jobs.get", id, &d)
		return d
	}
	if d := detail(lead); d.Job.Deadline != soon || d.Job.Status != "Research" {
		t.Error("a bad date saves nothing", d.Job.Deadline, d.Job.Status)
	}
	call("jobs.update", ui.JobUpdateIn{JobID: lead, Deadline: new("")}, &struct{}{})
	if d := detail(lead); d.Job.Deadline != "" || d.Application != nil {
		t.Error("a deadline alone starts no application", d.Job.Deadline, d.Application)
	}
	call("jobs.update", ui.JobUpdateIn{JobID: lead, Deadline: &soon, Status: new("Interested")}, &struct{}{})

	// Today.
	var today ui.JobsTodayOut
	call("jobs.today", ui.JobsTodayIn{}, &today)
	if today.OpenCount != 1 || len(today.Items) != 1 || today.Items[0].Kind != "deadline" {
		t.Fatalf("%+v", today)
	}
	key := today.Items[0].ActionKey
	if call("jobs.todayAction", ui.TodayActionIn{ActionKey: key, Action: "done"}, &ok); !ok {
		t.Error("not saved")
	}
	call("jobs.today", ui.JobsTodayIn{}, &today)
	if today.OpenCount != 0 || today.DoneCount != 1 || today.Items == nil || len(today.Items) != 0 {
		t.Errorf("%+v", today)
	}
	if call("jobs.today", ui.JobsTodayIn{IncludeDone: true}, &today); len(today.Items) != 1 || !today.Items[0].Done {
		t.Errorf("%+v", today)
	}
	refused("jobs.todayAction", ui.TodayActionIn{ActionKey: key, Action: "snooze"}, http.StatusUnprocessableEntity)
	refused("jobs.todayAction", ui.TodayActionIn{ActionKey: "deadline:0:x", Action: "done"}, http.StatusNotFound)

	// Triage offers its filters whatever is chosen.
	var triage ui.JobsTriageOut
	call("jobs.triage", ui.JobsTriageIn{Arrangement: "remote", Sort: "deadline"}, &triage)
	if len(triage.Jobs) != 0 || !slices.Equal(triage.Arrangements, []string{"hybrid"}) || !slices.Equal(triage.Industries, []string{"Trees"}) || triage.Priorities == nil {
		t.Errorf("%+v", triage)
	}
	if call("jobs.triage", ui.JobsTriageIn{Arrangement: "hybrid", Industry: "Trees", Stage: "interested"}, &triage); len(triage.Jobs) != 1 {
		t.Errorf("%+v", triage)
	}

	// The workflow page.
	call("jobs.linkScreeningQuestion", ui.LinkScreeningQuestionIn{JobID: lead, Prompt: "Why us?", Scope: "employer"}, &ok)
	refused("jobs.linkScreeningQuestion", ui.LinkScreeningQuestionIn{JobID: 9999, Prompt: "Why us?", Scope: "employer"}, http.StatusNotFound)
	refused("jobs.linkScreeningQuestion", ui.LinkScreeningQuestionIn{JobID: lead, Prompt: "Why us?"}, http.StatusUnprocessableEntity)
	mail := ui.ImportEmployerMailIn{JobID: job, MessageKey: "m1", Received: "2026-12-01", Kind: "Interview", FollowUp: "2026-12-20"}
	if call("jobs.importEmployerMail", mail, &ok); !ok {
		t.Error("a new message")
	}
	if call("jobs.importEmployerMail", mail, &ok); ok {
		t.Error("the same message again")
	}
	mail.MessageKey, mail.FollowUp = "m2", "next week"
	refused("jobs.importEmployerMail", mail, http.StatusUnprocessableEntity)
	mail.JobID, mail.FollowUp = 9999, ""
	refused("jobs.importEmployerMail", mail, http.StatusNotFound)
	var flow ui.JobsWorkflowOut
	call("jobs.workflow", ui.JobsWorkflowIn{LogSort: "missing", MailKind: "all"}, &flow)
	if flow.Readiness.Total != 1 || len(flow.Readiness.NeedsAnswers) != 1 || len(flow.Questions) != 1 || flow.Questions[0].LinkedJobs[0].JobID != lead ||
		len(flow.Messages) != 1 || flow.Messages[0].FollowUp != "2026-12-20" || len(flow.Logs) != 1 || !flow.Logs[0].Missing {
		t.Errorf("%+v", flow)
	}
	refused("jobs.workflow", ui.JobsWorkflowIn{LogSort: "salary"}, http.StatusUnprocessableEntity)
	call("jobs.saveScreeningAnswer", ui.SaveScreeningAnswerIn{QuestionID: flow.Questions[0].ID, Answer: "The trees"}, &id)
	if id != flow.Questions[0].ID {
		t.Error(id)
	}
	call("jobs.saveScreeningAnswer", ui.SaveScreeningAnswerIn{Prompt: "Start date?", Answer: "Soon"}, &id)
	if call("jobs.workflow", ui.JobsWorkflowIn{}, &flow); len(flow.Readiness.NeedsAnswers) != 0 || len(flow.Questions) != 2 {
		t.Errorf("%+v", flow)
	}
	if call("jobs.completeAnswers", ui.JobCompleteAnswersIn{JobID: lead, Complete: true}, &ok); !ok || !detail(lead).AnswersComplete {
		t.Error("answers should be complete")
	}
	refused("jobs.completeAnswers", ui.JobCompleteAnswersIn{JobID: 9999, Complete: true}, http.StatusNotFound)

	// What was sent, on the job and in its interview prep.
	link := fmt.Sprintf("/jobs/workflow/file?submission=%d&kind=resume", sub)
	d := detail(job)
	if len(d.Submissions) != 1 || d.Submissions[0].ID != sub || !strings.Contains(d.Submissions[0].Answers, "Because") || len(d.Submissions[0].Files) != 1 || d.Submissions[0].Files[0].DownloadURL != link {
		t.Errorf("%+v", d.Submissions)
	}
	if d.Prep.Submission == nil || len(d.Prep.AvailableRounds) != 4 || len(d.Prep.Submissions) != 1 {
		t.Errorf("%+v", d.Prep)
	}
	var prep ui.JobPrepOut
	call("jobs.prep", ui.JobPrepIn{JobID: job, Round: "System design", SubmissionID: sub}, &prep)
	if prep.Round != "System design" || prep.Submission == nil || prep.Submission.Files[0].DownloadURL != link || len(prep.Questions) == 0 {
		t.Errorf("%+v", prep)
	}
	refused("jobs.prep", ui.JobPrepIn{JobID: job, Round: "Lunch"}, http.StatusUnprocessableEntity)
	refused("jobs.prep", ui.JobPrepIn{JobID: job, SubmissionID: 9999}, http.StatusNotFound)

	// A letter is kept as a letter, and no résumé rule stands in its way.
	var saved ui.JobDocSavedOut
	call("jobs.saveDoc", ui.JobDocIn{JobID: job, Kind: "Cover letter", Title: "Letter", Content: "Dear team"}, &saved)
	if !saved.Check.OK || len(saved.Check.Errors) != 0 {
		t.Errorf("%+v", saved)
	}
	call("jobs.saveDoc", ui.JobDocIn{JobID: job, Kind: "Resume", Title: "CV", Content: "Sam Example\nEXPERIENCE\n- Built it."}, &saved)
	if saved.Check.OK || len(saved.Check.Errors) == 0 {
		t.Error("a résumé is still checked", saved.Check)
	}
	kinds := []string{}
	for _, doc := range detail(job).Documents {
		kinds = append(kinds, doc.Kind)
	}
	if slices.Sort(kinds); !slices.Equal(kinds, []string{"Cover letter", "Resume"}) {
		t.Error(kinds)
	}
	var audit ui.JobAuditOut
	call("jobs.auditResume", ui.JobAuditIn{JobID: job, Content: "Sam Example"}, &audit)
	refused("jobs.auditResume", ui.JobAuditIn{JobID: 9999, Content: "Sam Example"}, http.StatusNotFound)

	// Saved searches and outcomes.
	call("jobs.searchSave", ui.EmployerSearchIn{Name: "Go", Company: "Acme", BoardURL: "https://jobs.ashbyhq.com/acme", Levels: "2,3", Days: 14}, &id)
	refused("jobs.searchSave", ui.EmployerSearchIn{Name: "Go", Company: "Acme", BoardURL: "https://jobs.ashbyhq.com/acme", Levels: "9"}, http.StatusUnprocessableEntity)
	var bench ui.JobWorkbenchOut
	if call("jobs.workbench", struct{}{}, &bench); len(bench.Searches) != 1 || bench.Searches[0].Levels != "23" || bench.Searches[0].BoardURL != "https://jobs.ashbyhq.com/acme" {
		t.Errorf("%+v", bench.Searches)
	}
	var numbers ui.JobAnalyticsOut
	if call("jobs.analytics", struct{}{}, &numbers); !slices.ContainsFunc(numbers.OutcomeGroups, func(g ui.OutcomeGroupOut) bool {
		return g.Dimension == "Lead source" && g.Label == "Referral" && g.Sent == 1 && g.InterviewRate == 100
	}) {
		t.Errorf("%+v", numbers.OutcomeGroups)
	}
}

// The watch on employer boards ends with the server, and before the database does.
func TestWatchBoardsStops(t *testing.T) {
	js, err := jobs.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer js.Close()
	for _, how := range []string{"stop", "signal"} {
		ctx, cancel := context.WithCancel(t.Context())
		stop := watchBoards(ctx, js)
		if how == "signal" {
			cancel()
		}
		ended := make(chan struct{})
		go func() {
			stop()
			close(ended)
		}()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the watch goes on", how)
		}
		cancel()
	}
}
