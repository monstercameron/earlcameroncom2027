//go:build !js || !wasm

package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/jobs"
)

// jobsManySite is a tracker with n made-up jobs, as an owner of years has it:
// long prose, five score parts, skills, and about one job in ten with something
// due today. get reads a page as the owner.
func jobsManySite(t *testing.T, n int) (ctx context.Context, get func(path string) (int, string)) {
	t.Helper()
	_, cookie := setupWorkspaceTestStore(t)
	s, err := jobs.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UseJobs(nil); _ = s.Close() })
	UseJobs(s)
	site := AdminSession(NewApp().Handler())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookie})
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ctx = rpc.WithBaseURL(context.Background(), srv.URL)
	db, err := sql.Open("sqlite", s.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	do := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("%.60s: %v", query, err)
		}
	}
	day := func(ahead int) any { return time.Now().AddDate(0, 0, ahead).Format(time.DateOnly) }
	prose := strings.Repeat("Builds and runs services with a small team. ", 60)
	statuses := []string{"Research", "Research", "Interested", "Preparing", "Applied", "Research", "Screening", "Rejected", "Interviewing", "Closed"}
	for i := range n {
		id, st := 1000+i, statuses[i%len(statuses)]
		var follow, applied, deadline any
		if st == "Applied" || st == "Screening" || st == "Interviewing" || st == "Rejected" {
			applied = day(-i % 60)
			follow = day(20 + i%30)
			if i%20 < 10 {
				follow = day(-i % 9)
			}
		}
		if st == "Preparing" {
			deadline = day(i%40 - 5)
		}
		do(`INSERT INTO jobs(id, company, title, url, location, work_arrangement, industry, skills_required, responsibilities, notes, fit_notes, next_action, contact, status, priority, salary_min, salary_max, currency, salary_period, date_found, posting_date, application_deadline, follow_up_date, applied_date, score_total, score_role, score_qualifications, score_location, score_pay, score_availability, source, category, updated_at)
			VALUES(?,?,?,?,'Remote, US','Remote',?,'Go; SQL; Kubernetes',?,?,?,?,?,?,'High',150000,190000,'USD','year',?,?,?,?,?,?,20,20,10,10,8,'LinkedIn','Backend',?)`,
			id, fmt.Sprintf("Company %04d", i%(n*3/4)), fmt.Sprintf("Senior Platform Engineer %d", i), fmt.Sprintf("https://example.com/jobs/%d", id), fmt.Sprintf("Industry %d", i%12), prose, prose, prose,
			"Read the posting again and write to the recruiter", "Robin Example, "+prose, st, day(-20), day(-25), deadline, follow, applied, 40+i%60, fmt.Sprint(day(-i%50))+" 10:11:12")
		for r := range 5 {
			do(`INSERT INTO job_requirements(job_id, kind, name, required, owner_has) VALUES(?,'skill',?,1,?)`, id, fmt.Sprintf("Skill %d", (i+r*7)%40), []string{"yes", "no", "yes", "no", "partly"}[r])
		}
		if applied != nil {
			do(`INSERT INTO applications(job_id, status, applied_date, follow_up_date) VALUES(?,?,?,?)`, id, st, applied, follow)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return ctx, func(path string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookie})
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
}

func jobsWeight(t *testing.T, v any) int {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

// A page's data must not grow with the tracker. With these 5,000 jobs the Board
// and the List were each sent 4,716,709 bytes, and Today, with 1,375 open
// actions, 2,342,734.
func TestJobsPayload(t *testing.T) {
	ctx, get := jobsManySite(t, 5000)
	board, err := loadJobsBoard(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := loadJobsList(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	today, err := loadJobsToday(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if board.Total != 5000 || len(board.Jobs) != 6*jobsColumnFirst || board.StageCounts["leads"] != 2000 || board.Stats.TodayOpen != today.OpenCount {
		t.Errorf("the board has %d cards of %d jobs, %v", len(board.Jobs), board.Total, board.StageCounts)
	}
	if list.Query.Total != 5000 || len(list.Query.Jobs) != jobsListSize || len(list.Query.IDs) != 5000 {
		t.Errorf("the list has %d cards, %d IDs", len(list.Query.Jobs), len(list.Query.IDs))
	}
	if len(today.Items) != jobsTodayFirst || today.Total != today.OpenCount || today.OpenCount < 500 {
		t.Errorf("today has %d of %d", len(today.Items), today.Total)
	}
	for _, c := range []struct {
		path               string
		data               any
		was, most, pageMax int
	}{
		{"/jobs", board, 4_716_709, 80_000, 900_000},
		{"/jobs/list", list, 4_716_709, 80_000, 500_000},
		{"/jobs/today", today, 2_342_734, 20_000, 350_000},
	} {
		n := jobsWeight(t, c.data)
		code, body := get(c.path)
		t.Logf("%s: %d bytes of data, was %d (%.1f%% less); the page %d", c.path, n, c.was, 100-100*float64(n)/float64(c.was), len(body))
		if n > c.most || code != http.StatusOK || len(body) > c.pageMax {
			t.Errorf("%s: code %d, %d bytes of data, a page of %d", c.path, code, n, len(body))
		}
	}
}

// Paging must not lose a job or show one twice, and what is selected on another
// page can be changed and put back though its cards were never here.
func TestJobsListPages(t *testing.T) {
	ctx, _ := jobsManySite(t, 60)
	in := JobsFilterIn{Sort: "company", Direction: jobsListDir(false), PageSize: jobsListSize}
	cards := map[int64]JobCardOut{}
	var ids []int64
	for page := 1; page <= 3; page++ {
		in.Page = page
		out, err := JobsQuery.Call(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		ids = out.IDs
		for i, j := range out.Jobs {
			if want := ids[(page-1)*jobsListSize+i]; j.ID != want {
				t.Fatalf("page %d, row %d is job %d, want %d", page, i, j.ID, want)
			}
			if jobsListWaits(j) || len(j.ScoreParts) != 5 || j.Location != "" || j.PayAnnual != 0 {
				t.Errorf("a card is too thin or too thick: %+v", j)
			}
			cards[j.ID] = j
		}
		if rows := jobsListRows(ids, cards); len(rows) != 60 || jobsListWaits(rows[page*jobsListSize-jobsListSize]) || (page < 3 && !jobsListWaits(rows[59])) {
			t.Errorf("page %d: %d rows", page, len(rows))
		}
	}
	if len(cards) != 60 {
		t.Fatalf("three pages have %d jobs", len(cards))
	}
	// A page that is no longer there is the last one that is.
	in.Page = 9
	if out, err := JobsQuery.Call(ctx, in); err != nil || out.Page != 3 || len(out.Jobs) != 10 {
		t.Errorf("page %d with %d jobs (%v)", out.Page, len(out.Jobs), err)
	}

	res, err := JobsBulk.Call(ctx, JobBulkIn{IDs: ids, Action: "stage", Value: "Screening"})
	if err != nil || res.Changed != 60 || len(res.Before) != 60 {
		t.Fatalf("%d changed, %d before (%v)", res.Changed, len(res.Before), err)
	}
	for _, b := range res.Before {
		was := cards[b.ID]
		if b.Status != was.Status || b.Priority != was.Priority || b.AppliedDate != was.AppliedDate || b.FollowUpDate != was.FollowUpDate || b.Dismissed {
			t.Errorf("before %+v, the card said %+v", b, was)
		}
	}
	res, err = JobsBulk.Call(ctx, JobBulkIn{IDs: ids[40:], Action: "dismiss"})
	if err != nil {
		t.Fatal(err)
	}
	back, ok := jobsBulkUndo("dismiss", res.Before)
	if !ok || len(back) != 1 || len(back[0].IDs) != 20 {
		t.Fatalf("%+v", back)
	}
	if res, err = JobsBulk.Call(ctx, back[0]); err != nil || res.Changed != 20 || !res.Before[0].Dismissed {
		t.Errorf("%+v (%v)", res, err)
	}
}

func TestJobsTodayPages(t *testing.T) {
	ctx, get := jobsManySite(t, 300)
	first, err := JobsToday.Call(ctx, JobsTodayIn{})
	if err != nil {
		t.Fatal(err)
	}
	list := first
	for len(list.Items) < first.Total {
		had := len(list.Items)
		next, err := JobsToday.Call(ctx, JobsTodayIn{Offset: had})
		if err != nil {
			t.Fatal(err)
		}
		if list.Items = jobsTodayJoin(list.Items, next.Items); len(list.Items) == had {
			t.Fatalf("stopped at %d of %d", had, first.Total)
		}
	}
	if again := jobsTodayJoin(list.Items, first.Items); len(again) != first.Total {
		t.Errorf("an item is there twice: %d of %d", len(again), first.Total)
	}
	// The page counts on the order of the server when it numbers its rows.
	view := &jobsTodayView{data: rx.NewEqual(list, func(a, b JobsTodayOut) bool { return false })}
	at := 0
	for _, items := range view.shown() {
		for _, it := range items {
			if it.ActionKey != list.Items[at].ActionKey {
				t.Fatalf("row %d is %s, the server sent %s", at, it.ActionKey, list.Items[at].ActionKey)
			}
			at++
		}
	}
	for _, it := range list.Items {
		if len([]rune(it.Detail)) > 240 || !strings.HasPrefix(it.URL, "https://example.com/jobs/") {
			t.Fatalf("%d letters of detail, posting %q", len([]rune(it.Detail)), it.URL)
		}
	}
	due, err := JobsToday.Call(ctx, JobsTodayIn{Kind: "deadline", Limit: 500})
	if err != nil || due.Total == 0 || len(due.Items) != due.OpenOf["deadline"] || due.OpenCount != first.OpenCount {
		t.Errorf("%d deadlines of %v (%v)", len(due.Items), due.OpenOf, err)
	}
	_, page := get("/jobs/today")
	if n := strings.Count(page, `aria-label="Open posting: `); n != jobsTodayFirst || !strings.Contains(page, fmt.Sprintf("Show %d more", jobsTodayFirst)) {
		t.Errorf("%d links to a posting", n)
	}
	if _, page = get("/jobs/today?kind=deadline"); strings.Contains(page, "Follow-ups due") {
		t.Error("the address asked for deadlines only")
	}
}

// An address that was typed or imported is only a link when it is safe to follow.
func TestJobsTodayLinksOnlyToTheWeb(t *testing.T) {
	ctx, s := jobsOwner(t)
	day := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	db, err := sql.Open("sqlite", s.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	urls := []string{"javascript:alert(1)", "https://known.example.com@evil.example.com/", "http://example.com/jobs/3"}
	for i, u := range urls {
		if err := s.UpdateApplication(ctx, jobs.UpdateAppIn{JobID: int64(i + 1), FollowUpDate: &day}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE jobs SET url=? WHERE id=?`, u, i+1); err != nil {
			t.Fatal(err)
		}
	}
	out, err := JobsToday.Call(ctx, JobsTodayIn{Kind: "follow", Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, it := range out.Items {
		got[it.JobID] = it.URL
	}
	if u, ok := got[1]; !ok || u != "" || got[2] != "" || got[3] != urls[2] {
		t.Errorf("%v", got)
	}
}

func TestJobsBoardCountsWhatIsNotHere(t *testing.T) {
	never := func(a, b JobsQueryOut) bool { return false }
	b := &jobsBoard{
		data:  rx.NewEqual(JobsQueryOut{Jobs: []JobCardOut{{ID: 1, Stage: "leads"}, {ID: 2, Stage: "leads"}, {ID: 3, Stage: "applied"}}, StageCounts: map[string]int{"leads": 40, "applied": 1}}, never),
		limit: map[string]*rx.Signal[int]{}, more: rx.New(""),
	}
	for _, st := range jobStages {
		b.limit[st.ID] = rx.New(jobsColumnFirst)
	}
	want := func(when, stage string, cards, total int) {
		t.Helper()
		if got, n := b.column(rx.Untracked(), stage); len(got) != cards || n != total {
			t.Errorf("%s: %s has %d cards of %d, want %d of %d", when, stage, len(got), n, cards, total)
		}
	}
	want("at first", "leads", 2, 40)
	was := b.data.Peek()
	b.put(JobCardOut{ID: 1, Stage: "applied"})
	want("moved", "leads", 1, 39)
	want("moved", "applied", 2, 2)
	b.put(JobCardOut{ID: 1, Stage: "leads"})
	want("moved back", "leads", 2, 40)
	want("moved back", "applied", 1, 1)
	if was.StageCounts["leads"] != 40 || was.Jobs[0].Stage != "leads" {
		t.Error("the old answer changed")
	}
}

// The stage in the Board's address is the column a phone shows, not a filter.
func TestJobsBoardStageIsNoFilter(t *testing.T) {
	_, get := jobsManySite(t, 60)
	if _, page := get("/jobs?stage=applied"); strings.Count(page, `data-jobs-card="true"`) != 56 { // twenty of the 24 leads, and all the rest
		t.Errorf("%d cards", strings.Count(page, `data-jobs-card="true"`))
	}
}

// A table without rows has role="status" on its only cell, so that its row has no
// cell for a screen reader (axe: aria-required-children). No page draws one.
func TestJobsEmptyTrackerHasNoEmptyTable(t *testing.T) {
	_, cookie := setupWorkspaceTestStore(t)
	s, err := jobs.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UseJobs(nil); _ = s.Close() })
	UseJobs(s)
	site := AdminSession(NewApp().Handler())
	for _, path := range []string{
		"/jobs", "/jobs/today", "/jobs/triage", "/jobs/list", "/jobs/list?q=nothing", "/jobs/list?view=searches", "/jobs/list?view=research", "/jobs/workflow", "/jobs/workflow?view=mail",
		"/jobs/profile", "/jobs/metrics", "/jobs/metrics?view=skills", "/jobs/metrics?view=places", "/jobs/report", "/jobs/data",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookie})
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d", path, rec.Code)
		}
		for _, table := range strings.Split(rec.Body.String(), "<table")[1:] {
			table, _, _ = strings.Cut(table, "</table>")
			if strings.Contains(table, `role="status"`) || strings.Count(table, "<tr") < 2 {
				t.Errorf("%s has a table without rows: %.200s", path, table)
			}
		}
	}
}
