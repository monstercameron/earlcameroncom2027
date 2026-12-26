//go:build !js || !wasm

package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// newDayStore is an empty store whose clock stands at noon on 3 December 2026.
func newDayStore(t *testing.T) *Store {
	t.Helper()
	s := openTempStore(t)
	s.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	return s
}

func addJob(t *testing.T, s *Store, company, title, status string) int64 {
	t.Helper()
	id, err := s.CreateJob(context.Background(), CreateJobIn{Company: company, Title: title, Status: status, URL: "https://example.com/" + company + "/" + title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustExec(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	if _, err := s.conn().ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func setFollowUp(t *testing.T, s *Store, id int64, day string) {
	t.Helper()
	if _, err := s.BulkUpdateJobs(context.Background(), []int64{id}, "followup", "7"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `UPDATE applications SET follow_up_date=? WHERE job_id=?`, day, id)
	mustExec(t, s, `UPDATE jobs SET follow_up_date=? WHERE id=?`, day, id)
}

func todayOf(t *testing.T, s *Store, includeDone bool) []TodayItem {
	t.Helper()
	items, err := s.ListTodayActions(context.Background(), includeDone)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestTodayListsWhatIsDue(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	invited := addJob(t, s, "Invited", "Engineer", "Interviewing")
	booked := addJob(t, s, "Booked", "Engineer", "Interviewing")
	for _, at := range []string{"2026-12-05T10:00", "2026-11-20T10:00", "2026-12-20T10:00"} {
		if _, err := s.SaveInterview(ctx, booked, 0, at, "Coding", "Alex Example", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	closing, passed, later := addJob(t, s, "Closing", "Engineer", "Interested"), addJob(t, s, "Passed", "Engineer", "Preparing"), addJob(t, s, "Later", "Engineer", "Interested")
	dismissed, vague := addJob(t, s, "Dismissed", "Engineer", "Interested"), addJob(t, s, "Vague", "Engineer", "Interested")
	for id, day := range map[int64]string{closing: "2026-12-10", passed: "2026-12-01", later: "2026-12-11", dismissed: "2026-12-04", vague: "end of year"} {
		mustExec(t, s, `UPDATE jobs SET application_deadline=? WHERE id=?`, day, id)
	}
	if err := s.DismissJob(ctx, dismissed); err != nil {
		t.Fatal(err)
	}
	follow, promised, rejected := addJob(t, s, "Follow", "Engineer", "Applied"), addJob(t, s, "Promised", "Engineer", "Applied"), addJob(t, s, "Rejected", "Engineer", "Rejected")
	setFollowUp(t, s, follow, "2026-12-03")
	setFollowUp(t, s, promised, "2026-12-08")
	setFollowUp(t, s, rejected, "2026-12-01")
	mustExec(t, s, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES('m1',?,'2026-12-01','Receipt','2026-12-08')`, promised)

	type row struct {
		company, summary string
		priority         int
	}
	var got []row
	for _, it := range todayOf(t, s, false) {
		got = append(got, row{it.Company, it.Summary, it.Priority})
	}
	want := []row{
		{"Invited", "Arrange interview", 0},
		{"Booked", "Interview follow-up", 1}, {"Booked", "Scheduled interview", 1},
		{"Passed", "Application deadline passed", 2}, {"Promised", "Employer response due", 2}, {"Closing", "Application closes", 2},
		{"Follow", "Follow up", 3},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	// Recording the outcome settles a past interview, and booking one settles the invitation.
	mustExec(t, s, `UPDATE interviews SET outcome='Passed' WHERE scheduled_at LIKE '2026-11-20%'`)
	if _, err := s.SaveInterview(ctx, invited, 0, "2026-12-30T09:00", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, it := range todayOf(t, s, true) {
		if it.Kind == TodayInvite || it.Summary == "Interview follow-up" {
			t.Errorf("still listed: %+v", it)
		}
	}
	// A new interview email after the booked one asks for another date.
	mustExec(t, s, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES('m2',?,'2026-12-31','Interview','')`, invited)
	if items := todayOf(t, s, false); items[0].Kind != TodayInvite || items[0].Detail != "Interview message received 2026-12-31" {
		t.Errorf("%+v", items[0])
	}
}

func TestTodayActions(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	job := addJob(t, s, "Closing", "Engineer", "Interested")
	mustExec(t, s, `UPDATE jobs SET application_deadline='2026-12-05' WHERE id=?`, job)
	key := todayOf(t, s, false)[0].ActionKey

	if err := s.UpdateTodayAction(ctx, key, "snooze", "2026-12-04"); err != nil {
		t.Fatal(err)
	}
	if open, all := todayOf(t, s, false), todayOf(t, s, true); len(open) != 0 || len(all) != 1 || all[0].SnoozedUntil != "2026-12-04" {
		t.Fatal(open, all)
	}
	noon := s.now()
	s.now = func() time.Time { return noon.AddDate(0, 0, 1) }
	if open := todayOf(t, s, false); len(open) != 1 || open[0].SnoozedUntil != "" {
		t.Fatal("a snooze ends on its day", open)
	}
	if err := s.UpdateTodayAction(ctx, key, "done", ""); err != nil {
		t.Fatal(err)
	}
	if open, all := todayOf(t, s, false), todayOf(t, s, true); len(open) != 0 || len(all) != 1 || !all[0].Done {
		t.Fatal(open, all)
	}
	if err := s.UpdateTodayAction(ctx, key, "reopen", ""); err != nil || len(todayOf(t, s, false)) != 1 {
		t.Fatal(err)
	}
	// A moved deadline is a new item, whatever happened to the old one.
	if err := s.UpdateTodayAction(ctx, key, "done", ""); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `UPDATE jobs SET application_deadline='2026-12-06' WHERE id=?`, job)
	open := todayOf(t, s, false)
	if len(open) != 1 || open[0].ActionKey == key {
		t.Fatal(open)
	}
	if err := s.UpdateTodayAction(ctx, key, "done", ""); !errors.Is(err, ErrNotFound) {
		t.Error("old key", err)
	}
	for _, bad := range [][2]string{{"snooze", ""}, {"snooze", "2026-12-04"}, {"snooze", "soon"}, {"archive", ""}} {
		if err := s.UpdateTodayAction(ctx, open[0].ActionKey, bad[0], bad[1]); !errors.As(err, new(InputError)) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestTodayFollowUpsMoveTheJobsDate(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	job := addJob(t, s, "Follow", "Engineer", "Applied")
	date := func() string {
		t.Helper()
		d, err := s.GetJobDetail(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		return d.Job.FollowUpDate
	}
	setFollowUp(t, s, job, "2026-12-02")
	key := todayOf(t, s, false)[0].ActionKey
	if err := s.UpdateTodayAction(ctx, key, "snooze", "2026-12-09"); err != nil || date() != "2026-12-09" {
		t.Fatal(date(), err)
	}
	if all := todayOf(t, s, true); len(all) != 1 || all[0].ActionKey != key || all[0].SnoozedUntil != "2026-12-09" {
		t.Fatal(all)
	}
	if err := s.UpdateTodayAction(ctx, key, "reopen", ""); err != nil || date() != "2026-12-02" {
		t.Fatal(date(), err)
	}
	if err := s.UpdateTodayAction(ctx, key, "done", ""); err != nil || date() != "" {
		t.Fatal(date(), err)
	}
	if all := todayOf(t, s, true); len(all) != 1 || !all[0].Done {
		t.Fatal(all)
	}
	if err := s.UpdateTodayAction(ctx, key, "reopen", ""); err != nil || date() != "2026-12-02" || len(todayOf(t, s, false)) != 1 {
		t.Fatal(date(), err)
	}
	// Setting the same date again after it was done asks for it again.
	if err := s.UpdateTodayAction(ctx, key, "done", ""); err != nil {
		t.Fatal(err)
	}
	setFollowUp(t, s, job, "2026-12-02")
	if open := todayOf(t, s, false); len(open) != 1 || open[0].Done {
		t.Fatal(open)
	}
	// An employer's own reply date stays on the job while the reminder waits.
	mustExec(t, s, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES('m1',?,'2026-12-01','Receipt','2026-12-02')`, job)
	if err := s.UpdateTodayAction(ctx, key, "snooze", "2026-12-06"); err != nil || date() != "2026-12-02" {
		t.Fatal(date(), err)
	}
	if len(todayOf(t, s, false)) != 0 || len(todayOf(t, s, true)) != 1 {
		t.Fatal(todayOf(t, s, true))
	}
}
