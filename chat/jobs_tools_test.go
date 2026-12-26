//go:build !js || !wasm

package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/jobs"
)

func TestPassiveJobsTools(t *testing.T) {
	ctx := context.Background()
	js, err := jobs.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("jobs.Open: %v", err)
	}
	t.Cleanup(func() { _ = js.Close() })
	if _, err := js.LoadSampleData(ctx); err != nil {
		t.Fatalf("LoadSampleData: %v", err)
	}

	c := &Chat{Web: &Web{}}
	c.UseJobs(js)
	ts := &toolSet{c: c}

	// Verify jobsDefs advertises passive jobs tools
	var defs []ToolDef
	ts.jobsDefs(func(name, about, params string) {
		defs = append(defs, ToolDef{Name: name, About: about, Params: schema(params)})
	})
	foundSummary := false
	for _, d := range defs {
		if d.Name == "jobs_summary" {
			foundSummary = true
			break
		}
	}
	if !foundSummary {
		t.Fatal("expected jobs_summary tool definition when chat.Jobs is configured")
	}

	// Execute jobs_summary
	call := &Call{Name: "jobs_summary"}
	mine, err := ts.jobsCall(ctx, call, map[string]any{})
	if !mine || err != nil {
		t.Fatalf("jobs_summary: mine=%v err=%v", mine, err)
	}
	if !strings.Contains(call.Result, `"totalLeads": 6`) {
		t.Fatalf("unexpected jobs_summary result: %s", call.Result)
	}

	// Execute jobs_search
	call2 := &Call{Name: "jobs_search"}
	mine, err = ts.jobsCall(ctx, call2, map[string]any{"query": "Brightwater"})
	if !mine || err != nil {
		t.Fatalf("jobs_search: mine=%v err=%v", mine, err)
	}
	if !strings.Contains(call2.Result, "Brightwater Analytics") {
		t.Fatalf("unexpected jobs_search result: %s", call2.Result)
	}

	// Execute jobs_update
	call3 := &Call{Name: "jobs_update"}
	mine, err = ts.jobsCall(ctx, call3, map[string]any{"job_id": float64(1), "status": "Preparing", "log_note": "Checked posting via Glimmer"})
	if !mine || err != nil {
		t.Fatalf("jobs_update: mine=%v err=%v", mine, err)
	}
	d, err := js.GetJobDetail(ctx, 1)
	if err != nil || d.Job.Status != "Preparing" {
		t.Fatalf("expected job 1 status Preparing, got %q (err=%v)", d.Job.Status, err)
	}
}

func TestJobsWorkflowTools(t *testing.T) {
	ctx := t.Context()
	js, err := jobs.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = js.Close() })
	c := &Chat{Web: &Web{}}
	c.UseJobs(js)
	ts := &toolSet{c: c}
	call := func(name string, args map[string]any) (string, error) {
		t.Helper()
		got := &Call{Name: name}
		mine, err := ts.jobsCall(ctx, got, args)
		if !mine {
			t.Fatalf("%s isn't handled", name)
		}
		if got.Label == "" || strings.Contains(got.Label, "jobs_") {
			t.Errorf("%s is shown as %q", name, got.Label)
		}
		return got.Result, err
	}

	// Every tool the model is told of works, and an empty tracker gives lists, not null.
	names := []string{"jobs_today", "jobs_workflow_readiness", "jobs_screening_questions", "jobs_employer_messages", "jobs_outcomes"}
	told := map[string]bool{}
	ts.jobsDefs(func(name, _, _ string) { told[name] = true })
	for _, name := range names {
		if !told[name] {
			t.Errorf("%s isn't offered", name)
		}
		if out, err := call(name, nil); err != nil || strings.Contains(out, "null") {
			t.Errorf("%s on an empty tracker: %v %s", name, err, out)
		}
	}

	for i, title := range []string{"Engineer", "Engineer, East"} {
		if _, err := js.CreateJob(ctx, jobs.CreateJobIn{Company: "Acme", Title: title, URL: "https://example.com/" + title, Source: "Referral", Status: "Interested"}); err != nil {
			t.Fatal(err)
		}
		if err := js.SaveFormProgress(ctx, int64(i+1), "", "https://example.com/form"); err != nil {
			t.Fatal(err)
		}
	}
	if err := js.LinkScreeningQuestion(ctx, 1, "Why us?", "employer"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.SaveScreeningAnswerByPrompt(ctx, "Start date?", "general", "In two weeks"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.ImportEmployerMail(ctx, jobs.EmployerMailIn{MessageID: "m", JobID: 2, Company: "Acme", Role: "Engineer, East", Received: "2026-12-01", Kind: "Interview"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		args  map[string]any
		wants []string
	}{
		{"jobs_today", nil, []string{`"open": 1`, "Arrange interview"}},
		{"jobs_workflow_readiness", nil, []string{`"needs_answers_count": 1`, "Why us?", `"formUrl": "https://example.com/form"`}},
		{"jobs_screening_questions", nil, []string{`"unanswered_count": 1`, "/jobs/1", "In two weeks"}},
		{"jobs_employer_messages", map[string]any{"kind": "Interview", "limit": float64(5)}, []string{`"shown": 1`, "Engineer, East"}},
		{"jobs_outcomes", nil, []string{"Lead source", "Referral", `"interviewRate": 100`}},
	} {
		out, err := call(tc.name, tc.args)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		for _, want := range tc.wants {
			if !strings.Contains(out, want) {
				t.Errorf("%s lacks %s: %s", tc.name, want, out)
			}
		}
	}
	if _, err := call("jobs_employer_messages", map[string]any{"kind": "Spam"}); err == nil {
		t.Error("an unknown kind should fail")
	}

	// A temporary chat has no way in.
	ts.conv.Temporary = true
	if _, err := ts.jobsCall(ctx, &Call{Name: "jobs_today"}, nil); err == nil {
		t.Error("a temporary chat must not read the tracker")
	}
}

// A model reads every word of an answer, so a search gives it the facts it needs
// to go on and not every field.
func TestJobsToolsAreBriefAndCanClear(t *testing.T) {
	ctx := context.Background()
	js, err := jobs.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = js.Close() })
	if _, err := js.LoadSampleData(ctx); err != nil {
		t.Fatal(err)
	}
	c := &Chat{Web: &Web{}}
	c.UseJobs(js)
	ts := &toolSet{c: c}
	do := func(name string, args map[string]any) string {
		t.Helper()
		call := &Call{Name: name}
		if mine, err := ts.jobsCall(ctx, call, args); !mine || err != nil {
			t.Fatalf("%s: %v %v", name, mine, err)
		}
		return call.Result
	}
	if got := do("jobs_search", map[string]any{"query": "Brightwater"}); !strings.Contains(got, `"company"`) || strings.Contains(got, `"scoreParts"`) || strings.Contains(got, `"scoreExplanation"`) {
		t.Errorf("%s", got)
	}
	do("jobs_update", map[string]any{"job_id": float64(1), "follow_up_date": "2026-12-30", "next_action": "Write to them"})
	if got := do("jobs_followups", map[string]any{}); strings.Contains(got, `"scoreParts"`) {
		t.Errorf("%s", got)
	}
	do("jobs_update", map[string]any{"job_id": float64(1), "follow_up_date": "none", "next_action": "none"})
	if d, err := js.GetJobDetail(ctx, 1); err != nil || d.Job.FollowUpDate != "" || d.Job.NextAction != "" {
		t.Errorf("%q %q %v", d.Job.FollowUpDate, d.Job.NextAction, err)
	}
}
