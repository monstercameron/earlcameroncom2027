//go:build !js || !wasm

package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fillStore writes n made-up jobs with everything that hangs off one: long
// prose, requirements, a company, an application, a log, linked questions, a
// timeline, interviews and mail. A quarter of them share one careers page, and
// one large employer board is watched.
func fillStore(t testing.TB, s *Store, n int) {
	t.Helper()
	ctx := context.Background()
	tx, err := s.conn().BeginTx(ctx, nil)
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
	day := func(i int) string { return s.now().AddDate(0, 0, i).Format(time.DateOnly) }
	prose := strings.Repeat("Builds and runs services with a small team. ", 60)
	statuses := []string{"Research", "Interested", "Preparing", "Applied", "Screening", "Interviewing", "Rejected", "Research"}
	kinds := []string{"language", "tool", "domain", "skill"}
	for q := 1; q <= 100; q++ {
		answer := ""
		if q%3 == 0 {
			answer = "Yes."
		}
		do(`INSERT INTO screening_questions(id, prompt, normalized, scope, answer) VALUES(?,?,?,'',?)`, q, fmt.Sprintf("Question %d?", q), fmt.Sprintf("question %d?", q), answer)
	}
	for i := 1; i <= n; i++ {
		st, company := statuses[i%len(statuses)], fmt.Sprintf("Company %04d", i%(n*3/4))
		do(`INSERT INTO jobs(id, company, title, url, location, work_arrangement, industry, skills_required, responsibilities, notes, status, priority, salary_min, salary_max, currency, salary_period, date_found, posting_date, application_deadline, follow_up_date, score_total, source, category, updated_at)
			VALUES(?,?,?,?,'Remote, US','Remote',?,'Go; SQL; Kubernetes',?,?,?,'High',150000,190000,'USD','year',?,?,?,?,?,'LinkedIn','Backend',?)`,
			i, company, fmt.Sprintf("Senior Engineer %d", i), fmt.Sprintf("https://example.com/jobs/%d", i), fmt.Sprintf("Industry %d", i%12), prose, prose, st, day(-20), day(-25), day(i%30-5), day(i%30-15), i%100, day(-i%50))
		do(`INSERT INTO companies(name, hq_country) VALUES(?, ?) ON CONFLICT(name) DO NOTHING`, company, []string{"US", ""}[i%2])
		do(`INSERT INTO job_locations(job_id, kind, country, region) VALUES(?,'remote','US',?)`, i, []string{"", "TX", "FL"}[i%3])
		for r := range 8 {
			do(`INSERT INTO job_requirements(job_id, kind, name, required, owner_has) VALUES(?,?,?,?,?)`, i, kinds[(i+r)%4], fmt.Sprintf("Skill %d", (i+r*7)%40), min(r%3, 1), []string{"yes", "no", "partly", ""}[(i+r)%4])
		}
		for q := range 4 {
			do(`INSERT OR IGNORE INTO job_questions(job_id, question_id) VALUES(?,?)`, i, (i*7+q*13)%100+1)
		}
		if i%4 == 0 {
			do(`INSERT INTO form_progress(job_id, action, form_url) VALUES(?, 'Attach the letter', 'https://example.com/careers')`, i)
		}
		do(`INSERT INTO posting_checks(job_id, posting_url, result, evidence) VALUES(?,?,'Open','seen')`, i, fmt.Sprintf("https://example.com/jobs/%d", i))
		if statusRank(st) >= rankApplied {
			do(`INSERT INTO applications(id, job_id, status, applied_date, follow_up_date) VALUES(?,?,?,?,?)`, i, i, st, day(-i%60), day(i%30-15))
			do(`INSERT INTO application_events(application_id, occurred_at, kind, detail) VALUES(?,?,'Status changed',?)`, i, day(-3), "Research → "+st)
			do(`INSERT INTO communications(application_id, occurred_at, channel, notes) VALUES(?,?,'Email','Thanks.')`, i, day(-2))
			do(`INSERT INTO interviews(application_id, scheduled_at, kind) VALUES(?,?,'Coding')`, i, day(i%10)+"T10:00")
			do(`INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES(?,?,?,'Receipt',?)`, fmt.Sprint("m", i), i, day(-2), day(i%30-15))
			if i%2 == 0 {
				do(`INSERT INTO application_logs(job_id, company_summary, notes) VALUES(?,?,?)`, i, prose, prose)
			}
		}
		if i%9 == 0 {
			do(`INSERT INTO job_dismissals(job_id) VALUES(?)`, i)
		}
		do(`INSERT INTO board_listings(provider, slug, external_id, title, url, location, remote, first_seen, published, updated, listed) VALUES('Greenhouse','acme',?,?,?,'Remote',1,?,?,'',?)`,
			fmt.Sprint(i), fmt.Sprintf("Engineer %d", i/2), fmt.Sprintf("https://example.com/board/%d", i), day(-3), day(-3), i%2)
	}
	do(`INSERT INTO employer_searches(name, company, provider, slug, keywords, location, levels, remote, days) VALUES('Go','Acme','Greenhouse','acme','','','',0,0)`)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// bigReads are the reads behind the pages and the tools. Each looks at every job.
var bigReads = []struct {
	name string
	run  func(context.Context, *Store) (any, error)
}{
	{"QueryJobs", func(ctx context.Context, s *Store) (any, error) { return s.QueryJobs(ctx, FilterQuery{PageSize: 50}) }},
	{"QueryJobs/salary", func(ctx context.Context, s *Store) (any, error) {
		return s.QueryJobs(ctx, FilterQuery{Q: "senior skill", Sort: "salary"})
	}},
	{"TriageQuery", func(ctx context.Context, s *Store) (any, error) { return s.TriageQuery(ctx, FilterQuery{PageSize: 60}) }},
	{"ListTodayActions", func(ctx context.Context, s *Store) (any, error) { return s.ListTodayActions(ctx, true) }},
	{"BuildSearchReport", func(ctx context.Context, s *Store) (any, error) { return s.BuildSearchReport(ctx) }},
	{"ReadinessQueue", func(ctx context.Context, s *Store) (any, error) { return s.ReadinessQueue(ctx) }},
	{"ListScreeningQuestions", func(ctx context.Context, s *Store) (any, error) { return s.ListScreeningQuestions(ctx) }},
	{"ListApplicationLogs", func(ctx context.Context, s *Store) (any, error) {
		return s.ListApplicationLogs(ctx, "thanks team", "recent")
	}},
	{"Analytics", func(ctx context.Context, s *Store) (any, error) { return s.ComputeAnalytics(ctx) }},
	{"ListProfileGaps", func(ctx context.Context, s *Store) (any, error) { return s.ListProfileGaps(ctx, 200) }},
	{"ListEmployerSearches", func(ctx context.Context, s *Store) (any, error) { return s.ListEmployerSearches(ctx) }},
	{"GetJobDetail", func(ctx context.Context, s *Store) (any, error) { return s.GetJobDetail(ctx, 4) }},
	{"HubStats", func(ctx context.Context, s *Store) (any, error) { return s.HubStats(ctx) }},
}

// fastest runs f a few times and returns the best time, which other work on the
// machine disturbs least.
func fastest(t testing.TB, runs int, f func() error) time.Duration {
	t.Helper()
	best := time.Hour
	for range runs {
		start := time.Now()
		if err := f(); err != nil {
			t.Fatal(err)
		}
		best = min(best, time.Since(start))
	}
	return best
}

// Four times the jobs may take about four times as long. Something that compares
// every job with every other takes sixteen times.
func TestReadsGrowWithTheJobs(t *testing.T) {
	ctx := context.Background()
	small, large := newDayStore(t), newDayStore(t)
	few, many := 500, 2000
	if raceOn { // the reads still run, and only their times are not judged
		few, many = 50, 200
	}
	fillStore(t, small, few)
	fillStore(t, large, many)
	for _, r := range bigReads {
		of := func(s *Store) time.Duration {
			return fastest(t, 5, func() error { _, err := r.run(ctx, s); return err })
		}
		a, b := of(small), of(large)
		t.Logf("%-24s %8s at %d jobs, %8s at %d", r.name, a.Round(10*time.Microsecond), few, b.Round(10*time.Microsecond), many)
		if raceOn {
			continue
		}
		if b > 60*time.Millisecond && b > 10*a {
			t.Errorf("%s takes %s for 2,000 jobs and %s for 500: that is not in proportion", r.name, b, a)
		}
		if b > 5*time.Second {
			t.Errorf("%s takes %s", r.name, b)
		}
	}
}

// The list counts the summary while it reads the jobs; the hub reads only what
// the summary needs. Both have to say the same.
func TestTheListAndTheHubCountAlike(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	fillStore(t, s, 300)
	hub, err := s.HubStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.QueryJobs(ctx, FilterQuery{Q: "nothing like it"})
	if err != nil || list.Stats != hub || hub.OverdueFollowUps == 0 || hub.UpcomingInterview == 0 {
		t.Errorf("the list says %+v, the hub %+v (%v)", list.Stats, hub, err)
	}
}

func TestFindJobsAmongThousands(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	jobs := 5000
	if raceOn {
		jobs = 500
	}
	fillStore(t, s, jobs)
	last, odd := int64(jobs-1), int64(jobs/2+3)
	mustExec(t, s, `UPDATE jobs SET company='100% Élan_Labs', title='Go \ Rust' WHERE id=?`, odd)

	first, more, err := s.FindJobs(ctx, "", "", 50)
	if err != nil || len(first) != 50 || !more {
		t.Fatalf("%d suggestions, more %v, %v", len(first), more, err)
	}
	if statusStageKind[first[0].Status] == "closed" || statusRank(first[0].Status) < rankApplied {
		t.Errorf("the first suggestion is %+v, not one in progress", first[0])
	}
	if data, _ := json.Marshal(first); len(data) > 8<<10 {
		t.Errorf("the first suggestions weigh %d bytes", len(data))
	}
	for q, want := range map[string]int64{
		fmt.Sprint("senior ", last): last, fmt.Sprint("ENGINEER ", last): last, fmt.Sprint("#", last): last, "company 9999": 0,
		"élan": odd, "ÉLAN labs": odd, "100%": odd, "elan": 0, `go \`: odd, "n_l": odd, "%": odd, "": 0,
	} {
		list, _, err := s.FindJobs(ctx, q, "", 0)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if q == "" {
			continue
		}
		if want == 0 && len(list) != 0 || want != 0 && (len(list) == 0 || list[0].JobID != want) {
			t.Errorf("%q found %+v, want job %d", q, list, want)
		}
	}
	// One employer's jobs, however the name is written.
	list, more, err := s.FindJobs(ctx, "rust", " 100% éLAN_labs ", 0)
	if err != nil || more || len(list) != 1 || list[0].JobID != odd {
		t.Errorf("one employer: %+v %v %v", list, more, err)
	}
	if list, _, err := s.FindJobs(ctx, "", "Nobody", 0); err != nil || len(list) != 0 {
		t.Errorf("an unknown employer: %+v %v", list, err)
	}
	for _, q := range []string{strings.Repeat("a", 100_000), strings.Repeat("a ", 5000), "\x00\xff", "';DROP TABLE jobs;--", strings.Repeat("%", 300)} {
		if list, _, err := s.FindJobs(ctx, q, "", 1_000_000); err != nil || len(list) > 100 {
			t.Errorf("%.10q: %d jobs, %v", q, len(list), err)
		}
	}
	for _, q := range []string{"", "s", "senior 49", "nothing like it"} {
		took := fastest(t, 10, func() error { _, _, err := s.FindJobs(ctx, q, "", 30); return err })
		t.Logf("%q among %d jobs: %s", q, jobs, took)
		if took > 50*time.Millisecond && !raceOn { // about 4 ms on the machine this was written on
			t.Errorf("%q takes %s", q, took)
		}
	}
}

func TestLongListsAreCut(t *testing.T) {
	ctx, s := context.Background(), newDayStore(t)
	fillStore(t, s, 800)
	rep, err := s.ReadinessQueue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]ReadinessItem{rep.Ready, rep.NeedsAnswers, rep.Blocked} {
		for _, it := range list {
			if len(it.DuplicateJobIDs) > maxTwins {
				t.Fatalf("job %d names %d others", it.JobID, len(it.DuplicateJobIDs))
			}
		}
	}
	top := rep.Top(10)
	if len(top.NeedsAnswers) != 10 || top.Counts != rep.Counts || top.Counts.NeedsAnswers != len(rep.NeedsAnswers) || len(top.DuplicateForms[0].Jobs) != maxTwins {
		t.Errorf("%d of %+v", len(top.NeedsAnswers), top.Counts)
	}
	if len(rep.DuplicateForms[0].Jobs) <= maxTwins {
		t.Error("cutting the copy cut the report")
	}
	an, err := s.ComputeAnalytics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, rc := range an.TopRequirements {
		if len(rc.JobIDs) > maxTwins || rc.Jobs < len(rc.JobIDs) {
			t.Errorf("%s: %d IDs for %d jobs", rc.Name, len(rc.JobIDs), rc.Jobs)
		}
	}
	// What an assistant reads in one call has to stay a readable size.
	_, call := localMCP(t, s)
	for _, name := range []string{"list_application_readiness", "list_screening_questions", "get_today_actions", "get_market_insights"} {
		var out json.RawMessage
		if e := call(name, nil, &out); e != "" || len(out) > 200<<10 {
			t.Errorf("%s: %q, %d KB", name, e, len(out)>>10)
		}
	}
}

func BenchmarkReads2000(b *testing.B) {
	ctx, s := context.Background(), benchStore(b, 2000)
	for _, r := range bigReads {
		b.Run(r.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := r.run(ctx, s); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkFindJobs5000(b *testing.B) {
	ctx, s := context.Background(), benchStore(b, 5000)
	for _, q := range []string{"", "s", "senior 49", "nothing like it"} {
		b.Run(fmt.Sprintf("%q", q), func(b *testing.B) {
			for b.Loop() {
				if _, _, err := s.FindJobs(ctx, q, "", 30); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchStore(b *testing.B, n int) *Store {
	b.Helper()
	s, err := Open(context.Background(), b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })
	fillStore(b, s, n)
	return s
}
