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
