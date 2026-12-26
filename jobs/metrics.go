//go:build !js || !wasm

package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ABMinPerArm   = 10
	maxVariantLen = 40
	z95           = 1.959964
)

// NormalizeVariant trims, collapses whitespace, and caps a résumé variant label.
func NormalizeVariant(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxVariantLen {
		s = string([]rune(s)[:maxVariantLen])
	}
	return strings.TrimSpace(s)
}

// SetResumeVariant sets or clears applications.resume_variant for a job.
func (s *Store) SetResumeVariant(ctx context.Context, jobID int64, label string) error {
	label = NormalizeVariant(label)
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := s.ensureApplicationTx(ctx, tx, jobID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE applications SET resume_variant=?, updated_at=CURRENT_TIMESTAMP WHERE job_id=?`, nullIfEmpty(label), jobID); err != nil {
		return err
	}
	return tx.Commit()
}

// Wilson computes the 95% Wilson score confidence interval for k successes in n trials.
func Wilson(k, n int) (lo, hi float64) {
	if n <= 0 {
		return 0, 1
	}
	p := float64(k) / float64(n)
	nf := float64(n)
	den := 1 + z95*z95/nf
	centre := (p + z95*z95/(2*nf)) / den
	half := z95 * math.Sqrt(p*(1-p)/nf+z95*z95/(4*nf*nf)) / den
	return math.Max(0, centre-half), math.Min(1, centre+half)
}

// Newcombe computes the 95% CI for p2 - p1 using Newcombe's hybrid score method.
func Newcombe(k1, n1, k2, n2 int) (diff, lo, hi float64) {
	p1, p2 := float64(k1)/float64(n1), float64(k2)/float64(n2)
	l1, u1 := Wilson(k1, n1)
	l2, u2 := Wilson(k2, n2)
	diff = p2 - p1
	lo = diff - math.Sqrt((p2-l2)*(p2-l2)+(u1-p1)*(u1-p1))
	hi = diff + math.Sqrt((u2-p2)*(u2-p2)+(p1-l1)*(p1-l1))
	return
}

// FunnelStep is one stage of the application pipeline funnel.
type FunnelStep struct {
	Label      string  `json:"label"`
	Count      int     `json:"count"`
	ShareOfTop float64 `json:"shareOfTop"`
	SharePrev  string  `json:"sharePrev"`
}

// WeeklyPoint is one week of application volume.
type WeeklyPoint struct {
	WeekStart string `json:"weekStart"` // YYYY-MM-DD
	Label     string `json:"label"`     // "Jan 2"
	Count     int    `json:"count"`
}

// ScoreBand is one 5-point bucket in the match-score distribution.
type ScoreBand struct {
	Label   string `json:"label"`
	Low     int    `json:"low"`
	Count   int    `json:"count"`
	Meaning string `json:"meaning"` // strong, fair, weak
}

// CountRow is a labelled count bucket for charts and tables.
type CountRow struct {
	Name  string `json:"name"`
	Code  string `json:"code,omitempty"`
	Count int    `json:"count"`
}

// VariantArm is one résumé variant A/B arm with Wilson 95% CI.
type VariantArm struct {
	Name       string  `json:"name"`
	Unlabelled bool    `json:"unlabelled"`
	N          int     `json:"n"`
	Heard      int     `json:"heard"`
	Screening  int     `json:"screening"`
	Interview  int     `json:"interview"`
	Offer      int     `json:"offer"`
	Rejected   int     `json:"rejected"`
	Rate       float64 `json:"rate"`   // 0..100
	CILow      float64 `json:"ciLow"`  // 0..100
	CIHigh     float64 `json:"ciHigh"` // 0..100
	Enough     bool    `json:"enough"` // N >= 10 && !Unlabelled
}

// VariantCompare compares two labelled arms with >= 10 applications each.
type VariantCompare struct {
	Base    string  `json:"base"`
	Other   string  `json:"other"`
	DiffPct float64 `json:"diffPct"`
	LoPct   float64 `json:"loPct"`
	HiPct   float64 `json:"hiPct"`
	Tone    string  `json:"tone"` // good, wait, bad
	Verdict string  `json:"verdict"`
}

// VariantAppRow lets the user assign/edit résumé variants inline on /jobs/metrics.
type VariantAppRow struct {
	JobID   int64  `json:"jobId"`
	Company string `json:"company"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Variant string `json:"variant"`
	Applied bool   `json:"applied"`
}

// ReqCount summarizes a skill/requirement ask across postings.
type ReqCount struct {
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Jobs        int     `json:"jobs"`
	Required    int     `json:"required"`
	Preferred   int     `json:"preferred"`
	OwnerYes    int     `json:"ownerYes"`
	OwnerPartly int     `json:"ownerPartly"`
	OwnerNo     int     `json:"ownerNo"`
	JobIDs      []int64 `json:"jobIds,omitempty"`
}

// mergeReqKinds counts each skill once. Postings are read one at a time, so the
// same skill can be a "domain" in one and a "tool" in another; in a list of
// skills that would be two lines with one name. The kind most jobs give it stays.
func mergeReqKinds(list []*ReqCount) []ReqCount {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Jobs != list[j].Jobs {
			return list[i].Jobs > list[j].Jobs
		}
		return list[i].Kind < list[j].Kind
	})
	at := map[string]int{}
	var seen []map[int64]bool // the jobs of each line that has more than one kind
	var out []ReqCount
	for _, rc := range list {
		key := strings.ToLower(rc.Name)
		i, ok := at[key]
		if !ok {
			at[key] = len(out)
			c := *rc
			c.JobIDs = slices.Clone(rc.JobIDs)
			out, seen = append(out, c), append(seen, nil)
			continue
		}
		m := &out[i]
		if seen[i] == nil {
			seen[i] = make(map[int64]bool, len(m.JobIDs))
			for _, id := range m.JobIDs {
				seen[i][id] = true
			}
		}
		for _, id := range rc.JobIDs {
			if !seen[i][id] {
				seen[i][id] = true
				m.JobIDs = append(m.JobIDs, id)
			}
		}
		m.Jobs = len(m.JobIDs)
		// A job that lists it under both kinds still asks for it once.
		m.Required = min(m.Required+rc.Required, m.Jobs)
		m.Preferred = min(m.Preferred+rc.Preferred, m.Jobs)
		m.OwnerYes, m.OwnerPartly, m.OwnerNo = m.OwnerYes+rc.OwnerYes, m.OwnerPartly+rc.OwnerPartly, m.OwnerNo+rc.OwnerNo
	}
	return out
}

// AnalyticsReport is the complete data package for /jobs/metrics and get_market_insights.
type AnalyticsReport struct {
	TotalLeads        int                   `json:"totalLeads"`
	OpenInTriage      int                   `json:"openInTriage"`
	Dismissed         int                   `json:"dismissed"`
	TrackedApps       int                   `json:"trackedApps"`
	AppliedCount      int                   `json:"appliedCount"`
	HeardBackCount    int                   `json:"heardBackCount"`
	ScreeningCount    int                   `json:"screeningCount"`
	InterviewCount    int                   `json:"interviewCount"`
	OfferCount        int                   `json:"offerCount"`
	RejectedCount     int                   `json:"rejectedCount"`
	WithdrawnCount    int                   `json:"withdrawnCount"` // after applying
	ResponseRate      float64               `json:"responseRate"`   // 0..100
	ResponseCILow     float64               `json:"responseCiLow"`
	ResponseCIHigh    float64               `json:"responseCiHigh"`
	ResponseNote      string                `json:"responseNote"`
	Funnel            []FunnelStep          `json:"funnel"`
	Weekly            []WeeklyPoint         `json:"weekly"`
	ScoreBands        []ScoreBand           `json:"scoreBands"`
	Markets           []CountRow            `json:"markets"`
	Arrangements      []CountRow            `json:"arrangements"`
	ListingAges       []CountRow            `json:"listingAges"`
	VariantArms       []VariantArm          `json:"variantArms"`
	VariantCompares   []VariantCompare      `json:"variantCompares"`
	VariantApps       []VariantAppRow       `json:"variantApps"`
	LeadsProfiled     int                   `json:"leadsProfiled"`
	CompaniesTotal    int                   `json:"companiesTotal"`
	CompaniesWithHQ   int                   `json:"companiesWithHq"`
	HomeState         string                `json:"homeState,omitempty"`
	HQByState         []CountRow            `json:"hqByState"`
	HQByCountry       []CountRow            `json:"hqByCountry"`
	HQCities          []CountRow            `json:"hqCities"`
	OpenByState       []CountRow            `json:"openByState"`
	OpenNationwide    int                   `json:"openNationwide"`
	RemoteReach       []CountRow            `json:"remoteReach"`
	OfficeCities      []CountRow            `json:"officeCities"`
	CompanySizes      []CountRow            `json:"companySizes"`
	CompanyOwnership  []CountRow            `json:"companyOwnership"`
	YearsExperience   []CountRow            `json:"yearsExperience"`
	DegreeReq         []CountRow            `json:"degreeReq"`
	SeniorityMix      []CountRow            `json:"seniorityMix"`
	TopRequirements   []ReqCount            `json:"topRequirements"`
	RequirementsByKnd map[string][]ReqCount `json:"requirementsByKind"`
	ProfileGaps       []ReqCount            `json:"profileGaps"`
	OutcomeGroups     []OutcomeGroup        `json:"outcomeGroups"`
}

// ComputeAnalytics computes all funnel, response, A/B, market, geography, and skills insights.
func (s *Store) ComputeAnalytics(ctx context.Context) (AnalyticsReport, error) {
	db := s.conn()
	now := s.now()
	var rep AnalyticsReport
	rep.RequirementsByKnd = map[string][]ReqCount{}

	// 1. Load highest reached stage per application from application_events
	reached := map[int64]int{}
	if evRows, err := db.QueryContext(ctx, `SELECT application_id, detail FROM application_events`); err == nil {
		for evRows.Next() {
			var aid int64
			var detail string
			if evRows.Scan(&aid, &detail) == nil {
				if _, to, ok := strings.Cut(detail, "→"); ok {
					if r := statusRank(strings.TrimSpace(to)); r >= rankApplied && r <= rankAccepted && r > reached[aid] {
						reached[aid] = r
					}
				}
			}
		}
		_ = evRows.Err()
		evRows.Close()
	}

	// 2. Load applications
	type appRec struct {
		JobID      int64
		Company    string
		Title      string
		Status     string
		AppliedOn  string
		Variant    string
		Interviews int
		Reached    int
		Applied    bool
		Skipped    bool
	}
	var apps []appRec
	aRows, err := db.QueryContext(ctx, `SELECT a.id, a.job_id, j.company, j.title, COALESCE(a.status,''), COALESCE(a.applied_date,''),
		COALESCE(NULLIF(trim(a.resume_variant),''), NULLIF(trim(j.resume_version),''), ''),
		(SELECT COUNT(*) FROM interviews i WHERE i.application_id = a.id)
		FROM applications a JOIN jobs j ON j.id = a.job_id ORDER BY a.id DESC`)
	if err != nil {
		return rep, err
	}
	for aRows.Next() {
		var a appRec
		var aid int64
		if err := aRows.Scan(&aid, &a.JobID, &a.Company, &a.Title, &a.Status, &a.AppliedOn, &a.Variant, &a.Interviews); err != nil {
			aRows.Close()
			return rep, err
		}
		a.Variant = NormalizeVariant(a.Variant)
		a.Reached = reached[aid]
		if r := statusRank(a.Status); r >= rankApplied && r <= rankAccepted && r > a.Reached {
			a.Reached = r
		}
		if a.Interviews > 0 && a.Reached < rankInterview {
			a.Reached = rankInterview
		}
		a.Applied = strings.TrimSpace(a.AppliedOn) != "" || a.Reached >= rankApplied
		a.Skipped = !a.Applied && (a.Status == "Closed" || a.Status == "Withdrawn")
		if !a.Skipped {
			apps = append(apps, a)
		}
	}
	if err := aRows.Err(); err != nil {
		aRows.Close()
		return rep, err
	}
	aRows.Close()

	outcomes := make(map[int64]outcomeApp, len(apps))
	for _, a := range apps {
		outcomes[a.JobID] = outcomeApp{applied: a.Applied, interviewed: a.Reached >= rankInterview}
	}
	if rep.OutcomeGroups, err = s.outcomeGroups(ctx, outcomes); err != nil {
		return rep, err
	}

	// 3. Load all jobs
	type jRow struct {
		ID          int64
		Company     string
		Industry    string
		Arrangement string
		Location    string
		Score       sql.NullInt64
		Posted      string
		Found       string
		YearsMin    sql.NullInt64
		Degree      string
		Seniority   string
		Profiled    bool
	}
	var allJobs []jRow
	jRows, err := db.QueryContext(ctx, `SELECT id, company, COALESCE(industry,''), COALESCE(work_arrangement,''), COALESCE(location,''),
		score_total, COALESCE(posting_date,''), COALESCE(date_found,''), years_min, COALESCE(degree_level,''), COALESCE(seniority_level,''), profiled_at IS NOT NULL
		FROM jobs ORDER BY id`)
	if err != nil {
		return rep, err
	}
	for jRows.Next() {
		var r jRow
		if err := jRows.Scan(&r.ID, &r.Company, &r.Industry, &r.Arrangement, &r.Location, &r.Score, &r.Posted, &r.Found, &r.YearsMin, &r.Degree, &r.Seniority, &r.Profiled); err != nil {
			jRows.Close()
			return rep, err
		}
		allJobs = append(allJobs, r)
		if r.Profiled {
			rep.LeadsProfiled++
		}
	}
	if err := jRows.Err(); err != nil {
		jRows.Close()
		return rep, err
	}
	jRows.Close()

	rep.TotalLeads = len(allJobs)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM job_dismissals`).Scan(&rep.Dismissed)
	if st, err := s.HubStats(ctx); err == nil {
		rep.OpenInTriage = st.UnreviewedLeads
	}

	// Funnel & A/B arms
	rep.TrackedApps = len(apps)
	armIdx := map[string]*VariantArm{}
	var armOrder []string
	var unlabelled *VariantArm

	for _, a := range apps {
		rep.VariantApps = append(rep.VariantApps, VariantAppRow{
			JobID: a.JobID, Company: a.Company, Title: a.Title, Status: a.Status, Variant: a.Variant, Applied: a.Applied,
		})
		if !a.Applied {
			continue
		}
		rep.AppliedCount++
		heard := a.Reached >= rankScreening || a.Status == "Rejected"
		if heard {
			rep.HeardBackCount++
		}
		if a.Reached >= rankScreening {
			rep.ScreeningCount++
		}
		if a.Reached >= rankInterview {
			rep.InterviewCount++
		}
		if a.Reached >= rankOffer {
			rep.OfferCount++
		}
		if a.Status == "Rejected" {
			rep.RejectedCount++
		}
		if a.Status == "Withdrawn" {
			rep.WithdrawnCount++
		}

		var arm *VariantArm
		if a.Variant == "" {
			if unlabelled == nil {
				unlabelled = &VariantArm{Name: "Not labelled", Unlabelled: true}
			}
			arm = unlabelled
		} else {
			key := strings.ToLower(a.Variant)
			if armIdx[key] == nil {
				armIdx[key] = &VariantArm{Name: a.Variant}
				armOrder = append(armOrder, key)
			}
			arm = armIdx[key]
		}
		arm.N++
		if heard {
			arm.Heard++
		}
		if a.Reached >= rankScreening {
			arm.Screening++
		}
		if a.Reached >= rankInterview {
			arm.Interview++
		}
		if a.Reached >= rankOffer {
			arm.Offer++
		}
		if a.Status == "Rejected" {
			arm.Rejected++
		}
	}

	// Build Funnel
	funnelDefs := []struct {
		label string
		n     int
	}{
		{"Tracked", rep.TrackedApps},
		{"Applied", rep.AppliedCount},
		{"Heard back", rep.HeardBackCount},
		{"Screening", rep.ScreeningCount},
		{"Interview", rep.InterviewCount},
		{"Offer", rep.OfferCount},
	}
	prev := 0
	for i, fd := range funnelDefs {
		sharePrev := "—"
		if i > 0 && prev > 0 {
			sharePrev = fmt.Sprintf("%.0f%%", 100*float64(fd.n)/float64(prev))
		}
		topPct := 0.0
		if rep.TrackedApps > 0 {
			topPct = 100 * float64(fd.n) / float64(rep.TrackedApps)
		}
		rep.Funnel = append(rep.Funnel, FunnelStep{
			Label: fd.label, Count: fd.n, ShareOfTop: topPct, SharePrev: sharePrev,
		})
		prev = fd.n
	}

	// Response rate + Wilson 95% CI
	if rep.AppliedCount > 0 {
		rep.ResponseRate = 100 * float64(rep.HeardBackCount) / float64(rep.AppliedCount)
		lo, hi := Wilson(rep.HeardBackCount, rep.AppliedCount)
		rep.ResponseCILow = 100 * lo
		rep.ResponseCIHigh = 100 * hi
		if rep.AppliedCount < ABMinPerArm {
			rep.ResponseNote = fmt.Sprintf("Only %d applied — 95%% confidence interval is wide (%.0f%%–%.0f%%).", rep.AppliedCount, rep.ResponseCILow, rep.ResponseCIHigh)
		} else {
			rep.ResponseNote = fmt.Sprintf("%d of %d heard back (%.1f%%; 95%% CI %.0f%%–%.0f%%).", rep.HeardBackCount, rep.AppliedCount, rep.ResponseRate, rep.ResponseCILow, rep.ResponseCIHigh)
		}
	}

	// Finalize Variant Arms & Newcombe Comparisons
	for _, k := range armOrder {
		arm := *armIdx[k]
		if arm.N > 0 {
			arm.Rate = 100 * float64(arm.Heard) / float64(arm.N)
			lo, hi := Wilson(arm.Heard, arm.N)
			arm.CILow, arm.CIHigh = 100*lo, 100*hi
			arm.Enough = arm.N >= ABMinPerArm
		}
		rep.VariantArms = append(rep.VariantArms, arm)
	}
	sort.SliceStable(rep.VariantArms, func(i, j int) bool { return rep.VariantArms[i].N > rep.VariantArms[j].N })
	if unlabelled != nil {
		u := *unlabelled
		if u.N > 0 {
			u.Rate = 100 * float64(u.Heard) / float64(u.N)
			lo, hi := Wilson(u.Heard, u.N)
			u.CILow, u.CIHigh = 100*lo, 100*hi
		}
		rep.VariantArms = append(rep.VariantArms, u)
	}
	var enoughArms []VariantArm
	for _, a := range rep.VariantArms {
		if a.Enough {
			enoughArms = append(enoughArms, a)
		}
	}
	if len(enoughArms) >= 2 {
		base := enoughArms[0]
		for _, other := range enoughArms[1:] {
			d, lo, hi := Newcombe(base.Heard, base.N, other.Heard, other.N)
			c := VariantCompare{Base: base.Name, Other: other.Name, DiffPct: 100 * d, LoPct: 100 * lo, HiPct: 100 * hi}
			switch {
			case lo > 0:
				c.Tone = "good"
				c.Verdict = fmt.Sprintf("%s outperformed %s by %+.0f pts (95%% CI %+.0f to %+.0f pts).", other.Name, base.Name, c.DiffPct, c.LoPct, c.HiPct)
			case hi < 0:
				c.Tone = "bad"
				c.Verdict = fmt.Sprintf("%s trailed %s by %+.0f pts (95%% CI %+.0f to %+.0f pts).", other.Name, base.Name, c.DiffPct, c.LoPct, c.HiPct)
			default:
				c.Tone = "wait"
				c.Verdict = fmt.Sprintf("No statistically clear difference between %s and %s (%+.0f pts, 95%% CI %+.0f to %+.0f pts).", other.Name, base.Name, c.DiffPct, c.LoPct, c.HiPct)
			}
			rep.VariantCompares = append(rep.VariantCompares, c)
		}
	}

	// Weekly applications (last 12 weeks)
	const numWeeks = 12
	dNow := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	off := (int(dNow.Weekday()) + 6) % 7
	thisWeek := dNow.AddDate(0, 0, -off)
	firstWeek := thisWeek.AddDate(0, 0, -7*(numWeeks-1))
	wkCounts := make([]int, numWeeks)
	for _, a := range apps {
		if !a.Applied {
			continue
		}
		t, _, ok := parseWhen(a.AppliedOn)
		if !ok {
			continue
		}
		td := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		wo := (int(td.Weekday()) + 6) % 7
		w := td.AddDate(0, 0, -wo)
		idx := int(math.Round(w.Sub(firstWeek).Hours() / (24 * 7)))
		if idx >= 0 && idx < numWeeks {
			wkCounts[idx]++
		}
	}
	for i := 0; i < numWeeks; i++ {
		d := firstWeek.AddDate(0, 0, 7*i)
		rep.Weekly = append(rep.Weekly, WeeklyPoint{
			WeekStart: d.Format(time.DateOnly),
			Label:     d.Format("Jan 2"),
			Count:     wkCounts[i],
		})
	}

	// Match-score distribution (5-point bands)
	minS, maxS, scored := 100, 0, 0
	for _, j := range allJobs {
		if j.Score.Valid {
			v := int(j.Score.Int64)
			scored++
			minS = min(minS, v)
			maxS = max(maxS, v)
		}
	}
	if scored > 0 {
		lo := min(minS/5*5, 60)
		hi := min(max(maxS/5*5, 80), 100)
		n := (hi-lo)/5 + 1
		counts := make([]int, n)
		for _, j := range allJobs {
			if j.Score.Valid {
				idx := min(max((int(j.Score.Int64)-lo)/5, 0), n-1)
				counts[idx]++
			}
		}
		for i := range counts {
			sVal := lo + 5*i
			endVal := min(100, sVal+4)
			meaning := "weak"
			if sVal >= 80 {
				meaning = "strong"
			} else if sVal >= 60 {
				meaning = "fair"
			}
			rep.ScoreBands = append(rep.ScoreBands, ScoreBand{
				Label: fmt.Sprintf("%d–%d", sVal, endVal), Low: sVal, Count: counts[i], Meaning: meaning,
			})
		}
	}

	// Company markets & work arrangements & listing age
	mktMap := map[string]int{}
	wpMap := map[string]int{}
	ageBuckets := []struct {
		label string
		max   int
	}{{"0–2 days", 2}, {"3–7 days", 7}, {"8–14 days", 14}, {"15–30 days", 30}, {"31–60 days", 60}, {"Over 60 days", math.MaxInt32}}
	ageCounts := make([]int, len(ageBuckets))

	yrsMap := map[string]int{}
	degMap := map[string]int{}
	senMap := map[string]int{}
	for _, j := range allJobs {
		mkt := strings.TrimSpace(j.Industry)
		if mkt == "" {
			mkt = "Unknown"
		}
		mktMap[mkt]++
		wps := ClassifyWorkplace(j.Arrangement, j.Location)
		if len(wps) == 0 {
			wpMap["Not stated"]++
		}
		for _, wp := range wps {
			wpMap[choiceLabel(workplaceChoices, wp)]++
		}
		if tp, _, ok1 := parseWhen(j.Posted); ok1 {
			if tf, _, ok2 := parseWhen(j.Found); ok2 {
				days := int(tf.Sub(tp).Hours() / 24)
				if days < 0 {
					days = 0
				}
				for bi, b := range ageBuckets {
					if days <= b.max {
						ageCounts[bi]++
						break
					}
				}
			}
		}
		if j.YearsMin.Valid {
			y := int(j.YearsMin.Int64)
			switch {
			case y <= 2:
				yrsMap["0–2 yrs"]++
			case y <= 4:
				yrsMap["3–4 yrs"]++
			case y <= 6:
				yrsMap["5–6 yrs"]++
			default:
				yrsMap["7+ yrs"]++
			}
		}
		if j.Degree != "" {
			degMap[j.Degree]++
		}
		if j.Seniority != "" {
			senMap[j.Seniority]++
		}
	}
	rep.Markets = mapToSortedCounts(mktMap, 10)
	for _, ch := range workplaceChoices {
		rep.Arrangements = append(rep.Arrangements, CountRow{Name: ch.Label, Code: ch.Value, Count: wpMap[ch.Label]})
	}
	for i, b := range ageBuckets {
		rep.ListingAges = append(rep.ListingAges, CountRow{Name: b.label, Count: ageCounts[i]})
	}
	rep.YearsExperience = mapToSortedCounts(yrsMap, 10)
	rep.DegreeReq = mapToSortedCounts(degMap, 10)
	rep.SeniorityMix = mapToSortedCounts(senMap, 10)

	// Geography, Company HQ, Size & Ownership
	s.computeGeographyAndReqs(ctx, &rep)
	return rep, nil
}

func (s *Store) computeGeographyAndReqs(ctx context.Context, rep *AnalyticsReport) {
	db := s.conn()
	// Home state
	var loc string
	_ = db.QueryRowContext(ctx, `SELECT COALESCE(value,'') FROM profile_fields WHERE key='location'`).Scan(&loc)
	parts := strings.Split(loc, ",")
	if len(parts) >= 2 {
		rep.HomeState = strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	}

	hqState := map[string]int{}
	hqCountry := map[string]int{}
	hqCity := map[string]int{}
	sizeMap := map[string]int{}
	ownMap := map[string]int{}
	if rows, err := db.QueryContext(ctx, `SELECT name, hq_city, hq_region, hq_country, size_band, ownership FROM companies`); err == nil {
		for rows.Next() {
			var name, city, region, country, size, own string
			if rows.Scan(&name, &city, &region, &country, &size, &own) != nil {
				continue
			}
			rep.CompaniesTotal++
			if country != "" {
				rep.CompaniesWithHQ++
				hqCountry[country]++
				if country == "US" && region != "" {
					hqState[region]++
				}
				if city != "" {
					lbl := city
					if region != "" {
						lbl += ", " + region
					}
					hqCity[lbl]++
				}
			}
			if size != "" {
				sizeMap[size]++
			}
			if own != "" {
				ownMap[own]++
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	rep.HQByState = mapToSortedCounts(hqState, 20)
	rep.HQByCountry = mapToSortedCounts(hqCountry, 15)
	rep.HQCities = mapToSortedCounts(hqCity, 15)
	rep.CompanySizes = mapToSortedCounts(sizeMap, 10)
	rep.CompanyOwnership = mapToSortedCounts(ownMap, 10)

	// Job locations: remote reach, eligible US states, office cities
	openState := map[string]map[int64]bool{}
	officeCity := map[string]map[int64]bool{}
	nationwide := map[int64]bool{}
	reachMap := map[string]int{}
	jobPlaces := map[int64][]JobLocation{}
	if rows, err := db.QueryContext(ctx, `SELECT job_id, kind, country, region, city FROM job_locations`); err == nil {
		for rows.Next() {
			var jid int64
			var l JobLocation
			if rows.Scan(&jid, &l.Kind, &l.Country, &l.Region, &l.City) == nil {
				jobPlaces[jid] = append(jobPlaces[jid], l)
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	for jid, ls := range jobPlaces {
		hasRemote := false
		hasWorld := false
		hasRegion := false
		hasNation := false
		hasState := false
		for _, l := range ls {
			if l.Kind == "office" {
				if l.City != "" {
					lbl := l.City
					if l.Region != "" {
						lbl += ", " + l.Region
					}
					if officeCity[lbl] == nil {
						officeCity[lbl] = map[int64]bool{}
					}
					officeCity[lbl][jid] = true
				}
				if l.Country == "US" && l.Region != "" {
					if openState[l.Region] == nil {
						openState[l.Region] = map[int64]bool{}
					}
					openState[l.Region][jid] = true
				}
				continue
			}
			hasRemote = true
			switch l.Country {
			case "WORLD":
				hasWorld = true
				nationwide[jid] = true
			case "AMERICAS", "NORTH_AMERICA":
				hasRegion = true
				nationwide[jid] = true
			case "US":
				if l.Region == "" {
					hasNation = true
					nationwide[jid] = true
				} else {
					hasState = true
					if openState[l.Region] == nil {
						openState[l.Region] = map[int64]bool{}
					}
					openState[l.Region][jid] = true
				}
			default:
				hasRegion = true
			}
		}
		switch {
		case !hasRemote:
			reachMap["Office / Hybrid only"]++
		case hasWorld:
			reachMap["Worldwide remote"]++
		case hasRegion:
			reachMap["Multi-country / Region"]++
		case hasNation:
			reachMap["US Nationwide remote"]++
		case hasState:
			reachMap["Selected US states"]++
		}
	}
	rep.OpenNationwide = len(nationwide)
	openStateCounts := map[string]int{}
	for st, set := range openState {
		openStateCounts[st] = len(set) + rep.OpenNationwide
	}
	rep.OpenByState = mapToSortedCounts(openStateCounts, 20)
	officeCounts := map[string]int{}
	for c, set := range officeCity {
		officeCounts[c] = len(set)
	}
	rep.OfficeCities = mapToSortedCounts(officeCounts, 15)
	rep.RemoteReach = mapToSortedCounts(reachMap, 10)

	// Requirements & Profile Gaps
	type reqKey struct{ kind, name string }
	reqAgg := map[reqKey]*ReqCount{}
	reqJobSeen := map[reqKey]map[int64]bool{}
	if rows, err := db.QueryContext(ctx, `SELECT job_id, kind, name, required, owner_has FROM job_requirements`); err == nil {
		for rows.Next() {
			var jid int64
			var kind, name, has string
			var req int
			if rows.Scan(&jid, &kind, &name, &req, &has) != nil {
				continue
			}
			k := reqKey{kind: strings.ToLower(kind), name: strings.ToLower(strings.TrimSpace(name))}
			if reqAgg[k] == nil {
				reqAgg[k] = &ReqCount{Name: strings.TrimSpace(name), Kind: kind}
				reqJobSeen[k] = map[int64]bool{}
			}
			if !reqJobSeen[k][jid] {
				reqJobSeen[k][jid] = true
				reqAgg[k].Jobs++
				reqAgg[k].JobIDs = append(reqAgg[k].JobIDs, jid)
			}
			if req != 0 {
				reqAgg[k].Required++
			} else {
				reqAgg[k].Preferred++
			}
			switch has {
			case "yes":
				reqAgg[k].OwnerYes++
			case "partly":
				reqAgg[k].OwnerPartly++
			case "no":
				reqAgg[k].OwnerNo++
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	for _, rc := range reqAgg {
		rep.RequirementsByKnd[rc.Kind] = append(rep.RequirementsByKnd[rc.Kind], *rc)
	}
	var allReqs, gaps []ReqCount
	for _, rc := range mergeReqKinds(slices.Collect(maps.Values(reqAgg))) {
		allReqs = append(allReqs, rc)
		if rc.OwnerNo > 0 || (rc.OwnerPartly > 0 && rc.OwnerYes == 0) {
			gaps = append(gaps, rc)
		}
	}
	sortReq := func(list []ReqCount) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Jobs != list[j].Jobs {
				return list[i].Jobs > list[j].Jobs
			}
			if list[i].Required != list[j].Required {
				return list[i].Required > list[j].Required
			}
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})
	}
	sortReq(allReqs)
	sortReq(gaps)
	for k := range rep.RequirementsByKnd {
		sortReq(rep.RequirementsByKnd[k])
		if len(rep.RequirementsByKnd[k]) > 25 {
			rep.RequirementsByKnd[k] = rep.RequirementsByKnd[k][:25]
		}
	}
	if len(allReqs) > 40 {
		allReqs = allReqs[:40]
	}
	if len(gaps) > 30 {
		gaps = gaps[:30]
	}
	rep.TopRequirements = allReqs
	rep.ProfileGaps = gaps
	// A common skill is in thousands of postings. Jobs counts them; a few are
	// enough to look at.
	for _, list := range append(slices.Collect(maps.Values(rep.RequirementsByKnd)), allReqs, gaps) {
		for i := range list {
			list[i].JobIDs = list[i].JobIDs[:min(len(list[i].JobIDs), maxTwins)]
		}
	}
}

func mapToSortedCounts(m map[string]int, limit int) []CountRow {
	out := make([]CountRow, 0, len(m))
	for k, v := range m {
		if v > 0 {
			out = append(out, CountRow{Name: k, Count: v})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// --- Structured Company & Job Profile Writers (used by MCP & Insights) ---

var countryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)

type CompanyIn struct {
	Company     string  `json:"company"`
	HQCity      *string `json:"hq_city,omitempty"`
	HQRegion    *string `json:"hq_region,omitempty"`
	HQCountry   *string `json:"hq_country,omitempty"`
	SizeBand    *string `json:"size_band,omitempty"`
	Ownership   *string `json:"ownership,omitempty"`
	FoundedYear *int    `json:"founded_year,omitempty"`
	Website     *string `json:"website,omitempty"`
	Notes       *string `json:"notes,omitempty"`
}

func (s *Store) SaveCompany(ctx context.Context, in CompanyIn) (string, int, error) {
	for _, f := range []struct {
		label string
		text  **string
		max   int
	}{
		{"The city", &in.HQCity, maxLine}, {"The region", &in.HQRegion, maxLine}, {"The size", &in.SizeBand, maxLine}, {"The ownership", &in.Ownership, maxLine},
		{"The website", &in.Website, maxURL}, {"The notes", &in.Notes, maxProse},
	} {
		if *f.text != nil {
			v := **f.text
			if err := cleanFields(textIn{f.label, &v, f.max}); err != nil {
				return "", 0, err
			}
			*f.text = &v
		}
	}
	if err := cleanFields(textIn{"The company", &in.Company, maxLine}); err != nil {
		return "", 0, err
	}
	if in.FoundedYear != nil && (*in.FoundedYear < 0 || *in.FoundedYear > s.now().Year()+1) {
		return "", 0, InputError("The founding year is not a year that has been.")
	}
	name := strings.Join(strings.Fields(in.Company), " ")
	if name == "" {
		return "", 0, InputError("Company name is required.")
	}
	if in.Website != nil && *in.Website != "" && !ValidWebURL(*in.Website) {
		return "", 0, InputError("Website must be an HTTP(S) URL.")
	}
	if in.HQCountry != nil && *in.HQCountry != "" && !countryCodeRe.MatchString(strings.ToUpper(*in.HQCountry)) {
		return "", 0, InputError("HQ country must be a 2-letter ISO code like US.")
	}
	db := s.conn()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO companies(name) VALUES(?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
		return "", 0, err
	}
	var sets []string
	var args []any
	addStr := func(col string, p *string, upper bool) {
		if p == nil {
			return
		}
		v := strings.TrimSpace(*p)
		if upper {
			v = strings.ToUpper(v)
		}
		sets = append(sets, col+"=?")
		args = append(args, v)
	}
	addStr("hq_city", in.HQCity, false)
	addStr("hq_region", in.HQRegion, true)
	addStr("hq_country", in.HQCountry, true)
	addStr("size_band", in.SizeBand, false)
	addStr("ownership", in.Ownership, false)
	addStr("website", in.Website, false)
	addStr("notes", in.Notes, false)
	if in.FoundedYear != nil {
		sets = append(sets, "founded_year=?")
		if *in.FoundedYear <= 0 {
			args = append(args, nil)
		} else {
			args = append(args, *in.FoundedYear)
		}
	}
	if len(sets) > 0 {
		sets = append(sets, "updated_at=CURRENT_TIMESTAMP")
		args = append(args, name)
		if _, err := tx.ExecContext(ctx, "UPDATE companies SET "+strings.Join(sets, ",")+" WHERE name=? COLLATE NOCASE", args...); err != nil {
			return "", 0, err
		}
	}
	var jobCount int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE lower(trim(company))=lower(?)`, name).Scan(&jobCount)
	return name, jobCount, tx.Commit()
}

type PlaceIn struct {
	Kind    string `json:"kind"`
	Country string `json:"country"`
	Region  string `json:"region,omitempty"`
	City    string `json:"city,omitempty"`
}

type RequirementIn struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Required *bool  `json:"required,omitempty"`
	Years    int    `json:"years,omitempty"`
	OwnerHas string `json:"owner_has,omitempty"`
}

type JobProfileIn struct {
	JobID        int64            `json:"job_id"`
	Locations    *[]PlaceIn       `json:"locations,omitempty"`
	Requirements *[]RequirementIn `json:"requirements,omitempty"`
	YearsMin     *int             `json:"years_min,omitempty"`
	Degree       *string          `json:"degree,omitempty"`
	Seniority    *string          `json:"seniority,omitempty"`
}

func (s *Store) SaveJobProfile(ctx context.Context, in JobProfileIn) error {
	if in.JobID < 1 {
		return InputError("Invalid job_id.")
	}
	if in.YearsMin != nil && *in.YearsMin > maxYears {
		return InputError("The years of experience must be 80 or fewer.")
	}
	if in.Locations != nil && len(*in.Locations) > 200 || in.Requirements != nil && len(*in.Requirements) > 500 {
		return InputError("A job can have at most 200 locations and 500 requirements.")
	}
	if err := cleanFields(textIn{"The degree", in.Degree, maxLine}, textIn{"The seniority", in.Seniority, maxLine}); err != nil {
		return err
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM jobs WHERE id=?`, in.JobID).Scan(&exists); err != nil {
		return ErrNotFound
	}
	if in.Locations != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM job_locations WHERE job_id=?`, in.JobID); err != nil {
			return err
		}
		for _, l := range *in.Locations {
			if err := cleanFields(textIn{"The country", &l.Country, maxLine}, textIn{"The region", &l.Region, maxLine}, textIn{"The city", &l.City, maxLine}); err != nil {
				return err
			}
			k := strings.ToLower(strings.TrimSpace(l.Kind))
			if k != "remote" && k != "office" {
				return InputError("Location kind must be remote or office.")
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_locations(job_id, kind, country, region, city) VALUES(?,?,?,?,?)`,
				in.JobID, k, strings.ToUpper(strings.TrimSpace(l.Country)), strings.ToUpper(strings.TrimSpace(l.Region)), strings.TrimSpace(l.City)); err != nil {
				return err
			}
		}
	}
	if in.Requirements != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM job_requirements WHERE job_id=?`, in.JobID); err != nil {
			return err
		}
		for _, r := range *in.Requirements {
			req := 1
			if r.Required != nil && !*r.Required {
				req = 0
			}
			var yrs any
			if r.Years > maxYears {
				return InputError("The years for a requirement must be 80 or fewer.")
			}
			if err := cleanFields(textIn{"The kind", &r.Kind, maxLine}, textIn{"The requirement", &r.Name, maxLine}, textIn{"Whether it is met", &r.OwnerHas, maxLine}); err != nil {
				return err
			}
			if strings.TrimSpace(r.Name) == "" {
				return InputError("Each requirement needs a name.")
			}
			if r.Years > 0 {
				yrs = r.Years
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_requirements(job_id, kind, name, required, years, owner_has) VALUES(?,?,?,?,?,?)`,
				in.JobID, strings.ToLower(strings.TrimSpace(r.Kind)), strings.TrimSpace(r.Name), req, yrs, strings.ToLower(strings.TrimSpace(r.OwnerHas))); err != nil {
				return err
			}
		}
	}
	var sets []string
	var args []any
	if in.YearsMin != nil {
		sets = append(sets, "years_min=?")
		if *in.YearsMin < 0 {
			args = append(args, nil)
		} else {
			args = append(args, *in.YearsMin)
		}
	}
	if in.Degree != nil {
		sets = append(sets, "degree_level=?")
		args = append(args, nullIfEmpty(strings.ToLower(*in.Degree)))
	}
	if in.Seniority != nil {
		sets = append(sets, "seniority_level=?")
		args = append(args, nullIfEmpty(strings.ToLower(*in.Seniority)))
	}
	sets = append(sets, "profiled_at=?")
	args = append(args, s.todayISO(), in.JobID)
	if _, err := tx.ExecContext(ctx, "UPDATE jobs SET "+strings.Join(sets, ",")+" WHERE id=?", args...); err != nil {
		return err
	}
	return tx.Commit()
}

// ListProfileGaps returns unprofiled jobs and companies missing headquarters.
func (s *Store) ListProfileGaps(ctx context.Context, limit int) (map[string]any, error) {
	if limit <= 0 {
		limit = 200
	}
	db := s.conn()
	var jobsList []map[string]any
	rows, err := db.QueryContext(ctx, `SELECT id, company, title FROM jobs WHERE profiled_at IS NULL ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var c, t string
		if rows.Scan(&id, &c, &t) == nil {
			jobsList = append(jobsList, map[string]any{"job_id": id, "company": c, "title": t})
		}
	}
	_ = rows.Err()
	rows.Close()

	var totalUnprofiled int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE profiled_at IS NULL`).Scan(&totalUnprofiled)

	var comps []map[string]any
	// The names are compared in the same form on both sides, which no index
	// covers. NOT IN builds its own once; a join would try every pair.
	crows, err := db.QueryContext(ctx, `SELECT j.company, COUNT(*) FROM jobs j
		WHERE lower(trim(j.company)) NOT IN (SELECT lower(trim(name)) FROM companies WHERE hq_country<>'')
		GROUP BY lower(trim(j.company)) ORDER BY COUNT(*) DESC, j.company LIMIT ?`, limit)
	if err == nil {
		for crows.Next() {
			var c string
			var n int
			if crows.Scan(&c, &n) == nil {
				comps = append(comps, map[string]any{"company": c, "jobs": n})
			}
		}
		_ = crows.Err()
		crows.Close()
	}
	return map[string]any{
		"jobs_without_profile":           jobsList,
		"jobs_without_profile_total":     totalUnprofiled,
		"companies_without_headquarters": comps,
	}, nil
}

// Keep strconv referenced if needed
var _ = strconv.Itoa
