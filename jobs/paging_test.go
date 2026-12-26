//go:build !js || !wasm

package jobs

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Jobs without a value come last, whichever way the list is sorted.
func TestSortJobsBlanksLast(t *testing.T) {
	list := []Job{
		{ID: 1, Company: "a"},
		{ID: 2, Company: "b", AppliedDate: "2026-01-02", FollowUpDate: "2026-01-02", FollowUpState: "upcoming", WorkBadges: []string{"Remote"}},
		{ID: 3, Company: "c", AppliedDate: "2026-01-01", FollowUpDate: "2026-01-01", FollowUpState: "overdue", Location: "Austin"},
		{ID: 4, Company: "d", FollowUpDate: "2020-01-01"}, // closed: nobody follows it up
	}
	for _, c := range []struct {
		key, dir string
		want     []int64
	}{
		{"applied", "asc", []int64{3, 2, 1, 4}}, {"applied", "desc", []int64{2, 3, 1, 4}},
		{"followup", "asc", []int64{3, 2, 1, 4}}, {"followup", "desc", []int64{2, 3, 1, 4}},
		{"work", "asc", []int64{3, 2, 1, 4}}, {"work", "desc", []int64{2, 3, 1, 4}},
	} {
		got := slices.Clone(list)
		sortJobs(got, c.key, c.dir)
		var ids []int64
		for _, j := range got {
			ids = append(ids, j.ID)
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s %s: %v, want %v", c.key, c.dir, ids, c.want)
		}
	}
}

func TestQueryJobsSendsAPartAndCountsAll(t *testing.T) {
	s := newDayStore(t)
	fillStore(t, s, 200)
	ctx := t.Context()
	all, err := s.QueryJobs(ctx, FilterQuery{ShowDismissed: true})
	if err != nil {
		t.Fatal(err)
	}
	some, err := s.QueryJobs(ctx, FilterQuery{ShowDismissed: true, StageRows: map[string]int{"leads": 3, "applied": 1000}})
	if err != nil {
		t.Fatal(err)
	}
	counts, sent := map[string]int{}, map[string]int{}
	var ids, leads []int64
	for _, j := range all.Jobs {
		counts[j.Stage]++
		ids = append(ids, j.ID)
		if j.Stage == "leads" && len(leads) < 3 {
			leads = append(leads, j.ID)
		}
	}
	for _, j := range some.Jobs {
		if sent[j.Stage]++; j.Stage == "leads" && j.ID != leads[sent["leads"]-1] {
			t.Errorf("job %d is not one of the first leads", j.ID)
		}
	}
	if some.Total != 200 || !maps.Equal(some.StageCounts, counts) || !slices.Equal(some.IDs, ids) {
		t.Errorf("%d jobs, %v, want %v", some.Total, some.StageCounts, counts)
	}
	if !maps.Equal(sent, map[string]int{"leads": 3, "applied": counts["applied"]}) {
		t.Errorf("sent %v", sent)
	}
}

func TestListTodayPage(t *testing.T) {
	s := newDayStore(t)
	fillStore(t, s, 200)
	ctx := t.Context()
	mustExec(t, s, `UPDATE jobs SET contact=?`, "Robin Example\n"+strings.Repeat("ünsorted notes ", 200))
	open := todayOf(t, s, false)
	if err := s.UpdateTodayAction(ctx, open[0].ActionKey, "done", ""); err != nil {
		t.Fatal(err)
	}
	all := todayOf(t, s, true)
	seen, order := map[string]bool{}, ""
	var page TodayPage
	for at := 0; ; at += 30 {
		var err error
		if page, err = s.ListTodayPage(ctx, TodayQuery{IncludeDone: true, Limit: 30, Offset: at}); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) == 0 {
			break
		}
		for _, it := range page.Items {
			place := fmt.Sprint(slices.Index(todayKinds, it.Kind), it.Done)
			if seen[it.ActionKey] || place < order {
				t.Fatalf("%s came again, or %s after %s", it.ActionKey, place, order)
			}
			if n := len([]rune(it.Detail)); n > todayDetailMost || strings.ContainsAny(it.Detail, "\n") {
				t.Fatalf("a detail of %d letters: %q", n, it.Detail)
			}
			seen[it.ActionKey], order = true, place
		}
	}
	if len(seen) != len(all) || page.Total != len(all) || page.Open != len(open)-1 || page.Done != len(all)-page.Open-page.Snoozed {
		t.Errorf("%d of %d seen; %+v", len(seen), len(all), page)
	}
	one, err := s.ListTodayPage(ctx, TodayQuery{Kind: TodayDeadline})
	if err != nil || one.Total != one.OpenOf[TodayDeadline] || len(one.Items) != one.Total || one.Open != page.Open {
		t.Errorf("%d deadlines of %v (%v)", one.Total, one.OpenOf, err)
	}
}

func TestJobStatesOfManyJobs(t *testing.T) {
	s := newDayStore(t)
	fillStore(t, s, 40)
	ids := []int64{4, 9, 999}
	for i := range int64(40_000) { // more than SQLite takes parameters
		ids = append(ids, 1000+i)
	}
	got, err := s.JobStates(t.Context(), ids)
	if err != nil || len(got) != 2 {
		t.Fatalf("%d states (%v)", len(got), err)
	}
	if got[0].Status != "Screening" || got[0].Priority != "High" || got[0].AppliedDate == "" || got[0].Dismissed || !got[1].Dismissed {
		t.Errorf("%+v", got)
	}
}
