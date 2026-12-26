//go:build !js || !wasm

package jobs

import (
	"context"
	"testing"
)

func TestPostingState(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Unverified": "", "Closed": PostingClosed, "No longer listed - checked today": PostingClosed,
		"Open - the page lists Apply": PostingOpen, "Something else": "",
	} {
		if got := PostingState(in); got != want {
			t.Errorf("PostingState(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearchTriageAndBulkFollowUp(t *testing.T) {
	ctx := context.Background()
	s := openTempStore(t)
	var ids []int64
	for _, j := range []CreateJobIn{
		{Company: "Acme Tools", Title: "Platform Engineer", URL: "https://example.com/1"},
		{Company: "Acme Tools", Title: "Designer", URL: "https://example.com/2"},
		{Company: "Other", Title: "Platform Engineer", URL: "https://example.com/3", Status: "Preparing"},
	} {
		id, err := s.CreateJob(ctx, j)
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		ids = append(ids, id)
	}
	// Every word has to match, in any field.
	res, err := s.QueryJobs(ctx, FilterQuery{Q: "platform acme"})
	if err != nil || res.Total != 1 || res.Jobs[0].ID != ids[0] {
		t.Errorf("search found %d jobs (%v)", res.Total, err)
	}
	st, err := s.HubStats(ctx)
	if err != nil || st.UnreviewedLeads != 2 {
		t.Errorf("to triage: %d, want the 2 that are not being prepared (%v)", st.UnreviewedLeads, err)
	}
	if n, err := s.BulkUpdateJobs(ctx, ids[:2], "followup", "7"); err != nil || n != 2 {
		t.Fatalf("bulk follow-up changed %d (%v)", n, err)
	}
	d, err := s.GetJobDetail(ctx, ids[0])
	if err != nil || d.Job.FollowUpDate != s.now().AddDate(0, 0, 7).Format("2006-01-02") {
		t.Errorf("follow-up is %q (%v)", d.Job.FollowUpDate, err)
	}
	if _, err := s.BulkUpdateJobs(ctx, ids[:1], "followup", ""); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.GetJobDetail(ctx, ids[0]); d.Job.FollowUpDate != "" {
		t.Errorf("follow-up is still %q", d.Job.FollowUpDate)
	}
}

func TestMergeReqKinds(t *testing.T) {
	got := mergeReqKinds([]*ReqCount{
		{Name: "Queues", Kind: "tool", Jobs: 2, Required: 2, OwnerPartly: 2, JobIDs: []int64{3, 4}},
		{Name: "queues", Kind: "domain", Jobs: 3, Required: 1, OwnerPartly: 3, JobIDs: []int64{1, 2, 3}},
		{Name: "Go", Kind: "tool", Jobs: 1, JobIDs: []int64{1}},
	})
	if len(got) != 2 || got[0].Kind != "domain" || got[0].Jobs != 4 || got[0].Required != 3 || got[0].OwnerPartly != 5 {
		t.Errorf("got %+v", got)
	}
}

func TestFollowUpWeekFilterMatchesDueThisWeekKPI(t *testing.T) {
	ctx := context.Background()
	s := openTempStore(t)
	overdueID, err := s.CreateJob(ctx, CreateJobIn{Company: "Overdue Co", Title: "SWE", URL: "https://example.com/od", Status: "Applied"})
	if err != nil {
		t.Fatal(err)
	}
	weekID, err := s.CreateJob(ctx, CreateJobIn{Company: "Soon Co", Title: "SWE", URL: "https://example.com/soon", Status: "Applied"})
	if err != nil {
		t.Fatal(err)
	}
	yesterday := s.now().AddDate(0, 0, -2).Format("2006-01-02")
	inThreeDays := s.now().AddDate(0, 0, 3).Format("2006-01-02")
	if err := s.UpdateApplication(ctx, UpdateAppIn{JobID: overdueID, FollowUpDate: &yesterday}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateApplication(ctx, UpdateAppIn{JobID: weekID, FollowUpDate: &inThreeDays}); err != nil {
		t.Fatal(err)
	}
	st, err := s.HubStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	od, err := s.QueryJobs(ctx, FilterQuery{FollowUp: "overdue"})
	if err != nil || od.Total != st.OverdueFollowUps || od.Total != 1 {
		t.Fatalf("overdue filter = %d, HubStats.OverdueFollowUps = %d (err=%v)", od.Total, st.OverdueFollowUps, err)
	}
	wk, err := s.QueryJobs(ctx, FilterQuery{FollowUp: "week"})
	if err != nil || wk.Total != st.DueThisWeek || wk.Total != 1 || wk.Jobs[0].ID != weekID {
		t.Fatalf("week filter = %d, HubStats.DueThisWeek = %d (err=%v)", wk.Total, st.DueThisWeek, err)
	}
}
