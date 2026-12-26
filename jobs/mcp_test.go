//go:build !js || !wasm

package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// mcpCaller connects a client to the tracker's MCP server and returns a
// function that calls a tool and decodes its result into out. It returns the
// tool's own error text, or "" when the call worked.
func mcpCaller(t *testing.T, transport mcp.Transport) (*mcp.ClientSession, func(name string, args map[string]any, out any) string) {
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, func(name string, args map[string]any, out any) string {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.IsError {
			text := "failed"
			if len(res.Content) > 0 {
				if c, ok := res.Content[0].(*mcp.TextContent); ok {
					text = c.Text
				}
			}
			return text
		}
		if out != nil {
			b, err := json.Marshal(res.StructuredContent)
			if err == nil {
				err = json.Unmarshal(b, out)
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		return ""
	}
}

func localMCP(t *testing.T, s *Store) (*mcp.ClientSession, func(string, map[string]any, any) string) {
	t.Helper()
	client, server := mcp.NewInMemoryTransports()
	ss, err := s.NewMCPServer().Connect(t.Context(), server, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	return mcpCaller(t, client)
}

func TestMCPToolList(t *testing.T) {
	cs, _ := localMCP(t, openTempStore(t))
	readOnly := map[string]bool{}
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		readOnly[tool.Name] = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	}
	for name, want := range map[string]bool{
		"select_resume_upload": true, "compare_resume_preview": true, "compare_resume_autofill": true,
		"compare_resume_education": true, "compare_resume_employment": true,
		"get_today_actions": true, "update_today_action": false,
		"list_screening_questions": true, "save_screening_answer": false,
		"list_employer_messages": true, "list_application_logs": true, "get_outcome_breakdown": true,
		"get_submitted_file_info": true, "get_interview_prep": true, "list_application_readiness": true,
		"list_employer_searches": true, "save_employer_search": false,
		"check_employer_search": false, "track_watched_listing": false, "delete_employer_search": false,
		"dismiss_job": false, "bulk_update_jobs": false, "delete_timeline_record": false,
		"get_profile": true, "update_profile_fields": false, "save_profile_entry": false, "delete_profile_entry": false,
		"get_job_search_report": true,
	} {
		if got, ok := readOnly[name]; !ok || got != want {
			t.Errorf("%s: listed %v, read-only %v, want %v", name, ok, got, want)
		}
	}
	if len(readOnly) != 58 {
		t.Errorf("%d tools", len(readOnly))
	}
	// Replacing or copying the whole database stays with the owner's browser.
	for name := range readOnly {
		if strings.Contains(name, "import_database") || strings.Contains(name, "export") {
			t.Errorf("%s is a tool", name)
		}
	}
	// The instructions send a model to tools that have to exist.
	for word := range strings.FieldsFuncSeq(cs.InitializeResult().Instructions, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') }) {
		if _, ok := readOnly[word]; strings.Contains(word, "_") && !ok {
			t.Errorf("the instructions name %q, which is no tool", word)
		}
	}
}

func TestMCPResumeFormTools(t *testing.T) {
	ctx, s := t.Context(), openTempStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Preparing")
	doc, err := s.SaveDocument(ctx, job, 0, "Resume", "Tailored", workResume)
	if err != nil {
		t.Fatal(err)
	}
	_, call := localMCP(t, s)

	var up ResumeUploadChoice
	if e := call("select_resume_upload", map[string]any{"job_id": job, "accept": ".docx", "max_size": "2 MB"}, &up); e != "" || up.File == nil || up.File.Format != "docx" || up.Resume.DocumentID != doc {
		t.Error(e, up)
	}
	var prev ResumePreview
	if e := call("compare_resume_preview", map[string]any{"job_id": job, "text": workResume}, &prev); e != "" || prev.Status != PreviewMatch {
		t.Error(e, prev)
	}
	var fill ResumeAutofill
	if e := call("compare_resume_autofill", map[string]any{"document_id": doc, "name": "Robin Private"}, &fill); e != "" || fill.OK || len(fill.Fields) != 1 {
		t.Error(e, fill)
	}
	var edu ResumeEducationCheck
	if e := call("compare_resume_education", map[string]any{"job_id": job}, &edu); e != "" {
		t.Error(e)
	}
	var work ResumeEmploymentCheck
	if e := call("compare_resume_employment", map[string]any{"job_id": job, "job_title": "Analyst", "employer": "Maple Dispatch"}, &work); e != "" || work.Selected != 2 {
		t.Error(e, work)
	}

	for name, args := range map[string]map[string]any{
		"select_resume_upload":      {"job_id": 9999},
		"compare_resume_preview":    {"job_id": 9999, "text": "x"},
		"compare_resume_autofill":   {"job_id": job},
		"compare_resume_education":  {"document_id": 9999},
		"compare_resume_employment": {"job_id": 9999},
	} {
		if e := call(name, args, nil); e == "" {
			t.Errorf("%s %v should fail", name, args)
		}
	}

	// What a form showed is compared and forgotten, in the audit log too.
	ds, err := s.DataSummary(ctx)
	if err != nil || len(ds.MCPAudit) != 10 {
		t.Fatal(len(ds.MCPAudit), err)
	}
	for _, a := range ds.MCPAudit {
		for _, private := range []string{"Robin", "Maple", "EXPERIENCE"} {
			if strings.Contains(a.Summary, private) {
				t.Errorf("the audit log keeps %q: %s", private, a.Summary)
			}
		}
	}
	if !slices.ContainsFunc(ds.MCPAudit, func(a MCPAuditEntry) bool {
		return a.Tool == "compare_resume_preview" && a.OK && a.Summary == fmt.Sprintf(`{"job_id":%d}`, job)
	}) {
		t.Errorf("%+v", ds.MCPAudit)
	}
}

func TestMCPResumeChecksUseTheJob(t *testing.T) {
	ctx, s := t.Context(), openTempStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Preparing")
	mustExec(t, s, `UPDATE jobs SET years_min=30 WHERE id=?`, job)
	if _, err := s.SaveProfileEntry(ctx, ProfileEntry{Section: "experience", Title: "Analyst", Org: "Maple Dispatch", Start: "2019-01", End: "2022-03", OnResume: true}); err != nil {
		t.Fatal(err)
	}
	want, err := s.CheckJobResume(ctx, job, workResume)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.checkResumeFor(ctx, 0, workResume)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Equal(want.Warnings, plain.Warnings) {
		t.Fatal("the job's minimum years should add a warning", want.Warnings)
	}
	_, call := localMCP(t, s)
	var got struct{ Check ResumeCheck }
	if e := call("compare_resume", map[string]any{"job_id": job, "resume": workResume}, &got); e != "" || !slices.Equal(got.Check.Warnings, want.Warnings) {
		t.Error(e, got.Check.Warnings)
	}
	if e := call("compare_resume", map[string]any{"resume": workResume}, &got); e != "" || !slices.Equal(got.Check.Warnings, plain.Warnings) {
		t.Error("without a job", e, got.Check.Warnings)
	}
	if e := call("save_tailored_resume", map[string]any{"job_id": job, "content": workResume}, &got); e != "" || !slices.Equal(got.Check.Warnings, want.Warnings) {
		t.Error(e, got.Check.Warnings)
	}
	if e := call("compare_resume", map[string]any{"job_id": 9999}, nil); e == "" {
		t.Error("an unknown job should fail")
	}
}

func TestMCPTodayAndReadiness(t *testing.T) {
	s := newDayStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Interested")
	mustExec(t, s, `UPDATE jobs SET application_deadline='2026-12-05' WHERE id=?`, job)
	_, call := localMCP(t, s)
	today := func(done bool) []TodayItem {
		t.Helper()
		var out struct{ Actions []TodayItem }
		if e := call("get_today_actions", map[string]any{"include_done": done}, &out); e != "" || out.Actions == nil {
			t.Fatal(e, out)
		}
		return out.Actions
	}
	list := today(false)
	if len(list) != 1 || list[0].Kind != TodayDeadline {
		t.Fatal(list)
	}
	act := func(action, until string) string {
		t.Helper()
		return call("update_today_action", map[string]any{"action_key": list[0].ActionKey, "action": action, "snooze_until": until}, nil)
	}
	if e := act("done", ""); e != "" || len(today(false)) != 0 || !today(true)[0].Done {
		t.Error(e, today(true))
	}
	if e := act("reopen", ""); e != "" || len(today(false)) != 1 {
		t.Error(e)
	}
	if e := act("snooze", "2026-12-04"); e != "" || today(true)[0].SnoozedUntil != "2026-12-04" {
		t.Error(e, today(true))
	}
	for _, bad := range [][2]string{{"snooze", "2026-12-01"}, {"snooze", ""}, {"later", ""}} {
		if act(bad[0], bad[1]) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
	if e := call("update_today_action", map[string]any{"action_key": "deadline:9:x", "action": "done"}, nil); e == "" {
		t.Error("an unknown key should fail")
	}

	var rep ReadinessReport
	if e := call("list_application_readiness", nil, &rep); e != "" || rep.Total != 1 || rep.DuplicateForms == nil {
		t.Error(e, rep)
	}
	if e := call("link_screening_question", map[string]any{"job_id": job, "prompt": "Why us?", "scope": "employer"}, nil); e != "" {
		t.Error(e)
	}
	if e := call("list_application_readiness", nil, &rep); e != "" || len(rep.NeedsAnswers) != 1 || rep.NeedsAnswers[0].OpenQuestions[0] != "Why us?" {
		t.Error(e, rep)
	}
}

func TestMCPQuestionsMessagesAndLogs(t *testing.T) {
	s := newDayStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Applied")
	mustExec(t, s, `UPDATE jobs SET applied_date='2026-12-01', source='Referral' WHERE id=?`, job)
	_, call := localMCP(t, s)

	var saved struct {
		ID int64 `json:"question_id"`
	}
	if e := call("save_screening_answer", map[string]any{"prompt": "Start date?", "scope": "general", "answer": ""}, &saved); e != "" || saved.ID < 1 {
		t.Fatal(e, saved)
	}
	if e := call("save_screening_answer", map[string]any{"question_id": saved.ID, "answer": "In two weeks"}, nil); e != "" {
		t.Error(e)
	}
	for _, bad := range []map[string]any{
		{"answer": "x"}, {"question_id": 9999, "answer": "x"}, {"prompt": "Q?", "scope": "employer", "answer": "x"},
		{"question_id": saved.ID, "prompt": "Another?", "answer": "x"},
	} {
		if call("save_screening_answer", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
	var bank struct{ Questions []ScreeningQuestionBankItem }
	if e := call("list_screening_questions", nil, &bank); e != "" || len(bank.Questions) != 1 || bank.Questions[0].Answer != "In two weeks" {
		t.Error(e, bank)
	}

	if e := call("import_gmail_update", map[string]any{"message_id": "m1", "company": "Acme", "role": "Engineer", "received": "2026-12-02", "kind": "Recruiter reply"}, nil); e != "" {
		t.Fatal(e)
	}
	var mail struct{ Messages []EmployerMessageRow }
	if e := call("list_employer_messages", map[string]any{"kind": "Recruiter reply", "limit": 5}, &mail); e != "" || len(mail.Messages) != 1 || mail.Messages[0].JobID != job {
		t.Error(e, mail)
	}
	if e := call("list_employer_messages", map[string]any{"kind": "Interview"}, &mail); e != "" || mail.Messages == nil || len(mail.Messages) != 0 {
		t.Error("an empty list, not null", e, mail)
	}
	if call("list_employer_messages", map[string]any{"kind": "Spam"}, nil) == "" {
		t.Error("an unknown kind should fail")
	}

	var logs struct{ Logs []ApplicationLogRow }
	if e := call("list_application_logs", map[string]any{"query": "acme", "sort": "missing"}, &logs); e != "" || len(logs.Logs) != 1 || !logs.Logs[0].Missing {
		t.Error(e, logs)
	}
	if call("list_application_logs", map[string]any{"sort": "salary"}, nil) == "" {
		t.Error("an unknown order should fail")
	}

	var outcomes struct{ Groups []OutcomeGroup }
	if e := call("get_outcome_breakdown", nil, &outcomes); e != "" || !slices.ContainsFunc(outcomes.Groups, func(g OutcomeGroup) bool {
		return g.Dimension == "Lead source" && g.Label == "Referral" && g.Sent == 1 && g.Replies == 1
	}) {
		t.Error(e, outcomes)
	}
}

func TestMCPPrepAndSubmittedFiles(t *testing.T) {
	s := newDayStore(t)
	job := addJob(t, s, "Acme", "Engineer", "Applied")
	mustExec(t, s, `INSERT INTO submission_history(id, job_id, submission_key, submitted_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers, input_hash) VALUES(5,?,'k','2026-12-01','','CV','Sent text','','','','')`, job)
	mustExec(t, s, `INSERT INTO submitted_files(submission_id, kind, filename, content) VALUES(5,'resume','CV.pdf',?)`, []byte("%PDF-raw-bytes"))
	_, call := localMCP(t, s)

	var prep struct {
		Prep  InterviewPrep
		Files []submittedFileLink
	}
	if e := call("get_interview_prep", map[string]any{"job_id": job, "round": "coding", "submission_id": 5}, &prep); e != "" || prep.Prep.Round != "Coding" || prep.Prep.Submission == nil || prep.Prep.Submission.ResumeText != "Sent text" {
		t.Fatal(e, prep)
	}
	const path = "/jobs/workflow/file?submission=5&kind=resume"
	if len(prep.Files) != 1 || prep.Files[0].Download != path {
		t.Error(prep.Files)
	}
	for _, bad := range []map[string]any{{"job_id": 9999}, {"job_id": job, "round": "Lunch"}, {"job_id": job, "submission_id": 6}} {
		if call("get_interview_prep", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}

	var raw json.RawMessage
	if e := call("get_submitted_file_info", map[string]any{"submission_id": 5}, &raw); e != "" {
		t.Fatal(e)
	}
	var info struct{ Files []submittedFileLink }
	if err := json.Unmarshal(raw, &info); err != nil || len(info.Files) != 1 || info.Files[0].Download != path || info.Files[0].SizeBytes != 14 || info.Files[0].ContentType != "application/pdf" {
		t.Error(info, err)
	}
	if strings.Contains(string(raw), "content\"") {
		t.Error("the bytes stay on the server", string(raw))
	}
	for _, bad := range []map[string]any{{"submission_id": 5, "kind": "letter"}, {"submission_id": 6}, {"submission_id": 5, "kind": "photo"}} {
		if call("get_submitted_file_info", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
}

func TestMCPEmployerSearch(t *testing.T) {
	_, call := localMCP(t, openTempStore(t))
	var saved struct {
		ID int64 `json:"search_id"`
	}
	var none struct{ Searches []EmployerSearch }
	if e := call("list_employer_searches", nil, &none); e != "" || none.Searches == nil {
		t.Error("no searches is an empty list, not null", e)
	}
	if e := call("save_employer_search", map[string]any{"name": "Go", "company": "Acme", "board_url": "https://jobs.ashbyhq.com/acme", "keywords": "go", "levels": "3, 2", "remote": true, "days": 30}, &saved); e != "" || saved.ID < 1 {
		t.Fatal(e, saved)
	}
	if e := call("save_employer_search", map[string]any{"search_id": saved.ID, "keywords": "rust", "remote": false}, nil); e != "" {
		t.Fatal(e)
	}
	var list struct{ Searches []EmployerSearch }
	if e := call("list_employer_searches", nil, &list); e != "" || len(list.Searches) != 1 {
		t.Fatal(e, list)
	}
	if es := list.Searches[0]; es.Name != "Go" || es.Levels != "23" || es.Keywords != "rust" || es.Remote || es.Days != 30 || es.BoardURL != "https://jobs.ashbyhq.com/acme" {
		t.Errorf("an edit keeps what it doesn't name: %+v", es)
	}
	for _, bad := range []map[string]any{{"name": "x"}, {"search_id": 99, "name": "x"}, {"search_id": saved.ID, "levels": "7"}, {"search_id": saved.ID, "days": 999}} {
		if call("save_employer_search", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
}

func TestMCPBoardTools(t *testing.T) {
	s := newDayStore(t)
	code := 200
	fakeBoard(t, func(*http.Request) (int, string) { return code, greenhouseFeed })
	_, call := localMCP(t, s)
	var saved struct {
		ID int64 `json:"search_id"`
	}
	if e := call("save_employer_search", map[string]any{"name": "Go", "company": "Acme", "board_url": "https://boards.greenhouse.io/acme", "keywords": "go", "days": 30}, &saved); e != "" {
		t.Fatal(e)
	}
	var checked struct {
		Board   int              `json:"board_listings"`
		Count   int              `json:"match_count"`
		Checked string           `json:"last_checked"`
		Matches []WatchedListing `json:"matches"`
	}
	if e := call("check_employer_search", map[string]any{"search_id": saved.ID}, &checked); e != "" || checked.Board != 2 || checked.Count != 1 || checked.Checked == "" || len(checked.Matches) != 1 || checked.Matches[0].JobID != 0 {
		t.Fatal(e, checked)
	}
	listing := checked.Matches[0].ID
	var lead struct {
		ID int64 `json:"job_id"`
	}
	if e := call("track_watched_listing", map[string]any{"search_id": saved.ID, "listing_id": listing}, &lead); e != "" || lead.ID < 1 {
		t.Fatal(e, lead)
	}
	if company, title, err := s.JobName(t.Context(), lead.ID); err != nil || company != "Acme" || title != "Senior Go Engineer" {
		t.Error(company, title, err)
	}
	for tool, bad := range map[string]map[string]any{
		"check_employer_search": {"search_id": 99}, "track_watched_listing": {"search_id": saved.ID, "listing_id": 99}, "delete_employer_search": {"search_id": 99},
	} {
		if call(tool, bad, nil) == "" {
			t.Errorf("%s %v should fail", tool, bad)
		}
	}
	noon := s.now()
	s.now = func() time.Time { return noon.Add(time.Hour) }
	code = 503
	if call("check_employer_search", map[string]any{"search_id": saved.ID}, nil) == "" {
		t.Error("a board that fails is no success")
	}
	if e := call("delete_employer_search", map[string]any{"search_id": saved.ID}, nil); e != "" {
		t.Error(e)
	}
	if list, err := s.ListEmployerSearches(t.Context()); err != nil || len(list) != 0 {
		t.Error(list, err)
	}
	if _, _, err := s.JobName(t.Context(), lead.ID); err != nil {
		t.Error("the lead went with its search", err)
	}
}

func TestMCPTriageTools(t *testing.T) {
	ctx, s := t.Context(), newDayStore(t)
	a, b := addJob(t, s, "Acme", "Engineer", "Research"), addJob(t, s, "Birch", "Engineer", "Research")
	_, call := localMCP(t, s)
	dismissed := func(id int64) bool {
		t.Helper()
		var n int
		if err := s.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM job_dismissals WHERE job_id=?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	if e := call("dismiss_job", map[string]any{"job_id": a}, nil); e != "" || !dismissed(a) {
		t.Error(e)
	}
	if e := call("dismiss_job", map[string]any{"job_id": a, "restore": true}, nil); e != "" || dismissed(a) {
		t.Error(e)
	}
	for _, restore := range []bool{false, true} {
		if call("dismiss_job", map[string]any{"job_id": 999, "restore": restore}, nil) == "" {
			t.Error("no such job", restore)
		}
	}

	var out struct{ Changed int }
	if e := call("bulk_update_jobs", map[string]any{"job_ids": []int64{a, b}, "action": "priority", "value": "High"}, &out); e != "" || out.Changed != 2 {
		t.Error(e, out)
	}
	if e := call("bulk_update_jobs", map[string]any{"job_ids": []int64{a, b}, "action": "stage", "value": "Preparing"}, &out); e != "" || out.Changed != 2 {
		t.Error(e, out)
	}
	if e := call("bulk_update_jobs", map[string]any{"job_ids": []int64{b}, "action": "dismiss"}, &out); e != "" || out.Changed != 1 || !dismissed(b) {
		t.Error(e, out)
	}
	if d, err := s.GetJobDetail(ctx, a); err != nil || d.Job.Priority != "High" || d.Job.Status != "Preparing" {
		t.Error(d.Job.Priority, d.Job.Status, err)
	}
	many := make([]int64, maxMCPBulk+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for _, bad := range []map[string]any{
		{"job_ids": []int64{}, "action": "dismiss"}, {"job_ids": many, "action": "dismiss"}, {"job_ids": []int64{a}, "action": "delete"},
		{"job_ids": []int64{a}, "action": "priority", "value": "Urgent"}, {"job_ids": []int64{a}, "action": "stage", "value": "Lunch"},
		{"job_ids": []int64{a}, "action": "followup", "value": "soon"}, {"job_ids": []int64{a, 999}, "action": "dismiss"},
	} {
		if call("bulk_update_jobs", bad, nil) == "" {
			t.Errorf("%.80v should fail", bad)
		}
	}
	if dismissed(a) {
		t.Error("a call that failed changed a job")
	}

	interview, err := s.SaveInterview(ctx, a, 0, "2026-12-06T10:00", "Phone", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	comm, err := s.SaveCommunication(ctx, a, 0, "2026-12-02T10:00", "Email", "Inbound", "Robin", "Hello")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveApplicationAnswer(ctx, a, 0, "Why?", "Because."); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetJobDetail(ctx, a)
	if err != nil || len(d.Answers) != 1 {
		t.Fatal(d.Answers, err)
	}
	for _, bad := range []map[string]any{{"kind": "job", "record_id": a}, {"kind": "answer", "record_id": d.Answers[0].ID}, {"kind": "answer", "record_id": d.Answers[0].ID, "job_id": b}, {"kind": "interview", "record_id": 999}} {
		if call("delete_timeline_record", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
	for _, good := range []map[string]any{{"kind": "interview", "record_id": interview}, {"kind": "communication", "record_id": comm}, {"kind": "answer", "record_id": d.Answers[0].ID, "job_id": a}} {
		if e := call("delete_timeline_record", good, nil); e != "" {
			t.Errorf("%v: %s", good, e)
		}
	}
	if d, err = s.GetJobDetail(ctx, a); err != nil || len(d.Answers)+len(d.Interviews)+len(d.Communications) != 0 {
		t.Errorf("%+v %+v %+v %v", d.Answers, d.Interviews, d.Communications, err)
	}
}

func TestMCPProfileAndReport(t *testing.T) {
	ctx, s := t.Context(), newDayStore(t)
	_, call := localMCP(t, s)
	if e := call("update_profile_fields", map[string]any{"fields": map[string]string{"name": "Sam Example", "phone": "555-0101"}}, nil); e != "" {
		t.Fatal(e)
	}
	for _, bad := range []map[string]string{{}, {"nmae": "Sam"}, {"name": "Pat", "nmae": "Sam"}} {
		if e := call("update_profile_fields", map[string]any{"fields": bad}, nil); !strings.Contains(e, "Fields can be") {
			t.Errorf("%v: %q", bad, e)
		}
	}
	var entry struct {
		ID int64 `json:"entry_id"`
	}
	if e := call("save_profile_entry", map[string]any{"section": "experience", "title": "Engineer", "org": "Quietworks", "start": "2020-01", "bullets": "Built it."}, &entry); e != "" || entry.ID < 1 {
		t.Fatal(e)
	}
	if e := call("save_profile_entry", map[string]any{"entry_id": entry.ID, "title": "Lead Engineer"}, nil); e != "" {
		t.Error(e)
	}
	for _, bad := range []map[string]any{{"title": "x"}, {"section": "hobby", "title": "x"}, {"entry_id": 999, "title": "x"}, {"entry_id": entry.ID, "section": "skill"}} {
		if call("save_profile_entry", bad, nil) == "" {
			t.Errorf("%v should fail", bad)
		}
	}
	var prof struct {
		Fields     map[string]string
		Experience []ProfileEntry
		Skills     []ProfileEntry
	}
	if e := call("get_profile", nil, &prof); e != "" || prof.Fields["name"] != "Sam Example" || prof.Skills == nil || len(prof.Experience) != 1 {
		t.Fatal(e, prof)
	}
	if x := prof.Experience[0]; x.Title != "Lead Engineer" || x.Org != "Quietworks" || x.Bullets != "Built it." || !x.OnResume {
		t.Errorf("an edit keeps what it doesn't name: %+v", x)
	}
	if e := call("delete_profile_entry", map[string]any{"entry_id": entry.ID}, nil); e != "" {
		t.Error(e)
	}
	if call("delete_profile_entry", map[string]any{"entry_id": entry.ID}, nil) == "" {
		t.Error("it is gone already")
	}

	addJob(t, s, "Acme", "Engineer", "Research")
	var rep struct {
		Report   SearchReport
		Markdown string
	}
	if e := call("get_job_search_report", nil, &rep); e != "" || rep.Report.Analytics.TotalLeads != 1 || !strings.HasPrefix(rep.Markdown, "# Job search report") {
		t.Fatal(e, rep)
	}

	// The audit log says what was changed, not what the owner's facts are.
	var log string
	if err := s.conn().QueryRowContext(ctx, `SELECT group_concat(tool||' '||summary, char(10)) FROM mcp_audit_log`).Scan(&log); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"Sam", "555-0101", "Quietworks", "Built it"} {
		if strings.Contains(log, private) {
			t.Errorf("the audit log has %q", private)
		}
	}
	if !strings.Contains(log, "phone") || !strings.Contains(log, "save_profile_entry") {
		t.Error("the audit log lost the calls:", log)
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPWorkflowToolsOverHTTP(t *testing.T) {
	ctx := context.Background()
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bs.Close() })
	token, info, err := bs.CreateToken(ctx, "test", []string{blog.ScopeJobsMCP}, 0)
	if err != nil {
		t.Fatal(err)
	}
	wrong, _, err := bs.CreateToken(ctx, "watch", []string{blog.ScopeWatchUpload}, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := newDayStore(t)
	addJob(t, s, "Acme", "Engineer", "Interviewing")
	srv := httptest.NewServer(s.MCPHandler(bs, nil))
	t.Cleanup(srv.Close)

	for _, auth := range []string{"", "Bearer " + wrong, "Bearer nonsense"} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_today_actions","arguments":{}}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%.12q: %d", auth, res.StatusCode)
		}
	}

	_, call := mcpCaller(t, &mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: bearer(token)}})
	var out struct{ Actions []TodayItem }
	if e := call("get_today_actions", nil, &out); e != "" || len(out.Actions) != 1 || out.Actions[0].Kind != TodayInvite {
		t.Fatal(e, out)
	}
	ds, err := s.DataSummary(ctx)
	if err != nil || len(ds.MCPAudit) != 1 || ds.MCPAudit[0].Tool != "get_today_actions" || ds.MCPAudit[0].TokenPrefix != info.Prefix {
		t.Errorf("only the call that got in is logged: %+v %v", ds.MCPAudit, err)
	}
}
