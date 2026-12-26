//go:build !js || !wasm

package jobs

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The job page loads a job once and works its interview preparation out of that.
// It has to be the same preparation as the one asked for by itself.
func TestPrepFromDetailEqualsPrepAlone(t *testing.T) {
	ctx, s := context.Background(), openTempStore(t)
	if _, err := s.LoadSampleData(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveProfileFields(ctx, map[string]string{"name": "Sam Example"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBaseResume(ctx, "Sam Example\n\nEXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Built Go services with SQL."); err != nil {
		t.Fatal(err)
	}
	all, err := s.QueryJobs(ctx, FilterQuery{})
	if err != nil || len(all.Jobs) == 0 {
		t.Fatal(err)
	}
	mustExec(t, s, `INSERT INTO submission_history(job_id, submission_key, submitted_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers, input_hash) VALUES(?, 'k', '2026-12-01', '', 'CV', 'The résumé as sent', '', '', '', '')`, all.Jobs[0].ID)
	for _, j := range all.Jobs {
		d, err := s.GetJobDetail(ctx, j.ID)
		if err != nil {
			t.Fatal(err)
		}
		alone, err := s.BuildInterviewPrep(ctx, j.ID, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.PrepWithSubmission(); !reflect.DeepEqual(got, alone) {
			t.Errorf("job %d:\n%+v\n%+v", j.ID, got, alone)
		}
	}
}

// Reading the profile is cheap; only the page that shows the check of the base
// résumé pays for it.
func TestReadProfileLeavesTheCheckOut(t *testing.T) {
	ctx, s := context.Background(), openTempStore(t)
	if err := s.SaveProfileFields(ctx, map[string]string{"name": "Sam Example"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBaseResume(ctx, "Sam Example\n\nEXPERIENCE\nEngineer, Acme | Jan 2022 – Present\n- Raised throughput by 40%."); err != nil {
		t.Fatal(err)
	}
	read, err := s.ReadProfile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	full, err := s.LoadProfile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read.BaseCheck, ResumeCheck{}) || reflect.DeepEqual(full.BaseCheck, ResumeCheck{}) {
		t.Errorf("read %+v, full %+v", read.BaseCheck, full.BaseCheck)
	}
	full.BaseCheck = ResumeCheck{}
	if !reflect.DeepEqual(read, full) {
		t.Errorf("%+v\n%+v", read, full)
	}
}

func TestPercentageTokensKeepTheirPlace(t *testing.T) {
	text := "Led 12 people in 2024\nCut cost by about 40% and time by 9 percent\nShipped 3 apps\nGrew 5% → 8%"
	var got []string
	for _, m := range percentageTokens(text) {
		got = append(got, strings.TrimSpace(text[m[0]:m[1]]))
	}
	for _, n := range []string{"12", "2024", "3"} {
		if slices.Contains(got, n) {
			t.Errorf("%s is on a line without a percentage: %q", n, got)
		}
	}
	if claims, other := percentageClaims(text); len(claims) == 0 || !strings.Contains(other, "12 people") || !strings.Contains(other, "3 apps") {
		t.Errorf("%+v %q", claims, other)
	}
}

func TestDeadlineInDaysIsCountedByTheServer(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	today := s.todayISO()
	soon, none := addJob(t, s, "Soon", "Engineer", "Interested"), addJob(t, s, "None", "Engineer", "Interested")
	mustExec(t, s, `UPDATE jobs SET application_deadline=date(?, '+3 day') WHERE id=?`, today, soon)
	res, err := s.QueryJobs(ctx, FilterQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range res.Jobs {
		if want := map[int64]int{soon: 3, none: 0}[j.ID]; j.DeadlineInDays != want {
			t.Errorf("%s: %d days, want %d", j.Company, j.DeadlineInDays, want)
		}
	}
}

func TestReadinessNamesWhatBlocksAndHowItIsSettled(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	a, b := addJob(t, s, "Twin A", "Engineer", "Interested"), addJob(t, s, "Twin B", "Engineer", "Interested")
	mustExec(t, s, `UPDATE jobs SET posting_status='Open', posting_date='2026-12-01', last_checked='2026-12-03'`)
	for _, id := range []int64{a, b} {
		mustExec(t, s, `INSERT INTO posting_checks(job_id, posting_url, result, evidence) SELECT id, url, 'Open', '' FROM jobs WHERE id=?`, id)
		mustExec(t, s, `INSERT INTO form_progress(job_id, action, form_url) VALUES(?, '', 'https://apply.example.com/form/9')`, id)
	}
	mustExec(t, s, `UPDATE form_progress SET action='Solve the captcha' WHERE job_id=?`, a)
	blocked := func() map[int64]ReadinessItem {
		t.Helper()
		rep, err := s.ReadinessQueue(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]ReadinessItem{}
		for _, it := range rep.Blocked {
			if len(it.Blocks) != len(it.Reasons) {
				t.Errorf("every reason needs its kind: %+v", it)
			}
			out[it.JobID] = it
		}
		if want := len(out) == 2; (len(rep.DuplicateForms) == 1) != want {
			t.Errorf("groups %+v", rep.DuplicateForms)
		}
		return out
	}
	all := blocked()
	if !slices.Equal(all[a].Blocks, []string{BlockDuplicate, BlockAction}) || !slices.Equal(all[b].Blocks, []string{BlockDuplicate}) || all[a].RecordedForm != "https://apply.example.com/form/9" {
		t.Fatalf("%+v", all)
	}
	// The page says to dismiss the others. Doing that has to settle it.
	if err := s.DismissJob(ctx, b); err != nil {
		t.Fatal(err)
	}
	if all = blocked(); !slices.Equal(all[a].Blocks, []string{BlockAction}) {
		t.Errorf("the dismissed twin still blocks: %+v", all[a])
	}
	// The dismissed one still says whose form it shares.
	if d, err := s.GetJobDetail(ctx, b); err != nil || !slices.Equal(d.DuplicateJobIDs, []int64{a}) {
		t.Errorf("%v %v", d.DuplicateJobIDs, err)
	}
	// One that was applied to stays a reason, dismissed or not.
	mustExec(t, s, `INSERT INTO applications(job_id, status, applied_date) VALUES(?, 'Applied', '2026-12-01') ON CONFLICT(job_id) DO UPDATE SET status='Applied', applied_date='2026-12-01'`, b)
	if rep, err := s.ReadinessQueue(ctx); err != nil || len(rep.Blocked) != 1 || rep.Blocked[0].Blocks[0] != BlockDuplicate {
		t.Errorf("%+v %v", rep.Blocked, err)
	}
	if err := s.SaveFormProgress(ctx, a, "", "https://apply.example.com/form/9"); err != nil {
		t.Fatal(err)
	}
	if rep, err := s.ReadinessQueue(ctx); err != nil || slices.Contains(rep.Blocked[0].Blocks, BlockAction) {
		t.Errorf("a settled step still blocks: %+v %v", rep.Blocked, err)
	}
}

func TestJobNames(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	z, a := addJob(t, s, "zeta", "Engineer", "Applied"), addJob(t, s, "Alpha", "Engineer", "Interested")
	all, err := s.JobNames(ctx)
	if err != nil || len(all) != 2 || all[0].JobID != a || all[1].JobID != z || all[1].Status != "Applied" {
		t.Fatalf("%+v %v", all, err)
	}
	if one, err := s.JobNames(ctx, z, 9999); err != nil || len(one) != 1 || one[0].Company != "zeta" {
		t.Errorf("%+v %v", one, err)
	}
}

func TestLeadSource(t *testing.T) {
	for in, want := range map[string]string{
		"":                                      "Unknown",
		"Referral":                              "Referral",
		"Meetup":                                "Meetup",
		"https://jobs.lever.co/acme/1":          "Lever",
		"https://jobs.ashbyhq.com/acme/1":       "Ashby",
		"Greenhouse employer posting":           "Greenhouse",
		"Indeed jk=1 and Breezy employer page":  "Indeed",
		"https://careers.example.com/jobs/1":    "Employer's own site",
		"https://clever.example.com/openings/1": "Employer's own site",
		"A long note that says nothing at all about any place where it was found": "Other",
	} {
		if got := leadSource(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestMCPSearchCanBeBrief(t *testing.T) {
	ctx, s := context.Background(), openTempStore(t)
	if _, err := s.LoadSampleData(ctx); err != nil {
		t.Fatal(err)
	}
	_, call := localMCP(t, s)
	var full, brief struct {
		Jobs  []map[string]any `json:"jobs"`
		Total int              `json:"total"`
	}
	if e := call("search_jobs", map[string]any{}, &full); e != "" {
		t.Fatal(e)
	}
	if e := call("search_jobs", map[string]any{"brief": true, "page_size": 2}, &brief); e != "" {
		t.Fatal(e)
	}
	if len(brief.Jobs) != 2 || brief.Total != full.Total || len(full.Jobs) < 3 {
		t.Fatalf("%d of %d, full %d of %d", len(brief.Jobs), brief.Total, len(full.Jobs), full.Total)
	}
	if len(brief.Jobs[0])*2 > len(full.Jobs[0]) || brief.Jobs[0]["company"] != full.Jobs[0]["company"] {
		t.Errorf("brief %v\nfull %v", brief.Jobs[0], full.Jobs[0])
	}
}
