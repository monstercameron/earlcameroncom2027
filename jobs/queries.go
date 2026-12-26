//go:build !js || !wasm

package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const jobSelectBase = `SELECT
	j.id, j.company, j.title, COALESCE(j.category,''), COALESCE(j.industry,''), COALESCE(j.location,''),
	COALESCE(j.location_eligibility,''), j.url, COALESCE(j.status,'Research'),
	COALESCE(a.status,''), COALESCE(j.priority,''), COALESCE(j.work_arrangement,''),
	COALESCE(j.employment_type,''), COALESCE(j.seniority,''),
	COALESCE(j.salary_min,0), COALESCE(j.salary_max,0), COALESCE(j.currency,''), COALESCE(j.salary_period,''),
	COALESCE(j.compensation_notes,''),
	j.score_total, COALESCE(j.score_role,0), COALESCE(j.score_qualifications,0),
	COALESCE(j.score_location,0), COALESCE(j.score_pay,0), COALESCE(j.score_availability,0),
	COALESCE(j.score_confidence,''), COALESCE(j.score_explanation,''), COALESCE(j.score_as_of,''), COALESCE(j.score_version,''),
	COALESCE(j.date_found,''), COALESCE(j.posting_date,''),
	COALESCE(NULLIF(trim(a.applied_date),''), NULLIF(trim(j.applied_date),''), ''),
	COALESCE(NULLIF(trim(a.follow_up_date),''), NULLIF(trim(j.follow_up_date),''), ''),
	COALESCE(j.application_deadline,''), COALESCE(j.last_checked,''),
	COALESCE(NULLIF(trim(a.updated_at),''), NULLIF(trim(j.updated_at),''), j.date_found, ''),
	COALESCE(j.posting_status,''), COALESCE(j.source,''),
	COALESCE(NULLIF(trim(a.contact),''), NULLIF(trim(j.contact),''), ''),
	COALESCE(j.next_action,''), COALESCE(j.resume_version,''), COALESCE(a.resume_variant,''),
	COALESCE(a.feeling,''), COALESCE(j.notes,''), COALESCE(j.fit_notes,''), COALESCE(j.gaps_questions,''),
	COALESCE(j.skills_required,''), COALESCE(j.skills_preferred,''),
	COALESCE(j.responsibilities,''), COALESCE(j.benefits,''),
	COALESCE(j.experience_required,''), COALESCE(j.education_requirement,''),
	COALESCE((SELECT MAX(d.id) FROM application_documents d WHERE d.application_id = a.id AND d.kind='Resume'), 0),
	COALESCE((SELECT COUNT(*) FROM interviews i WHERE i.application_id = a.id), 0),
	COALESCE((SELECT MIN(i.scheduled_at) FROM interviews i WHERE i.application_id = a.id AND i.scheduled_at >= ?), ''),
	EXISTS(SELECT 1 FROM job_dismissals dm WHERE dm.job_id = j.id)
FROM jobs j
LEFT JOIN applications a ON a.job_id = j.id`

func (s *Store) scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var j Job
	var scoreTotal sql.NullInt64
	var sRole, sQual, sLoc, sPay, sAvail int
	var latestDocID int64
	var dismissed int
	err := row.Scan(
		&j.ID, &j.Company, &j.Title, &j.Category, &j.Industry, &j.Location,
		&j.LocationEligibility, &j.URL, &j.RawStatus,
		&j.AppStatus, &j.Priority, &j.WorkArrangement,
		&j.EmploymentType, &j.Seniority,
		&j.SalaryMin, &j.SalaryMax, &j.Currency, &j.SalaryPeriod,
		&j.CompensationNotes,
		&scoreTotal, &sRole, &sQual, &sLoc, &sPay, &sAvail,
		&j.ScoreConfidence, &j.ScoreExplanation, &j.ScoreAsOf, &j.ScoreVersion,
		&j.DateFound, &j.PostingDate,
		&j.AppliedDate, &j.FollowUpDate,
		&j.Deadline, &j.LastChecked, &j.UpdatedAt,
		&j.PostingStatus, &j.Source,
		&j.Contact, &j.NextAction, &j.ResumeVersion, &j.ResumeVariant,
		&j.Feeling, &j.Notes, &j.FitNotes, &j.GapsQuestions,
		&j.SkillsRequired, &j.SkillsPreferred,
		&j.Responsibilities, &j.Benefits,
		&j.ExperienceRequired, &j.EducationReq,
		&latestDocID, &j.InterviewCount, &j.NextInterviewAt, &dismissed,
	)
	if err != nil {
		return Job{}, err
	}
	now := s.now()
	j.Status = firstNonEmpty(j.AppStatus, j.RawStatus)
	if j.Status == "" {
		j.Status = "Research"
	}
	j.Stage = StageOfStatus(j.Status)
	if strings.TrimSpace(j.Industry) == "" {
		j.Industry = "Unknown"
	}
	j.SalaryDisplay = FormatSalary(j.SalaryMin, j.SalaryMax, j.Currency, j.SalaryPeriod)
	j.PayAnnual = annualizedMin(j)
	for _, wp := range ClassifyWorkplace(j.WorkArrangement, j.Location) {
		if lbl := choiceLabel(workplaceChoices, wp); lbl != "" {
			j.WorkBadges = append(j.WorkBadges, lbl)
		}
	}
	for _, jt := range ClassifyJobType(j.EmploymentType, j.Notes) {
		if jt == "contract" {
			j.WorkBadges = append(j.WorkBadges, "Contract")
		}
	}
	if scoreTotal.Valid {
		j.HasScore = true
		j.Score = int(scoreTotal.Int64)
		vals := []int{sRole, sQual, sLoc, sPay, sAvail}
		weakest := 100
		for i, def := range scoreFieldDefs {
			pct := 0
			if def.max > 0 {
				pct = min(100, max(0, vals[i]*100/def.max))
			}
			j.ScoreParts = append(j.ScoreParts, ScorePart{
				Key: def.key, Label: def.label, Got: vals[i], Max: def.max, Pct: pct,
			})
			if pct < weakest {
				weakest = pct
				j.WeakPart = strings.ToLower(def.label)
			}
		}
		if weakest >= 60 {
			j.WeakPart = ""
		}
	}
	j.PostedAge = DateAge(j.PostingDate, now)
	if d, ok := DaysSince(j.AppliedDate, now); ok && d >= 0 {
		j.DaysSinceApplied = d
	}
	j.FollowUpState = FollowUpState(j.FollowUpDate, j.Status, now)
	if d, ok := DaysSince(j.FollowUpDate, now); ok {
		j.FollowUpInDays = -d
	}
	j.PostingState = PostingState(j.PostingStatus)
	j.NeedsCheck = PostingNeedsCheck(j.PostingStatus)
	j.LatestResumeDocID = latestDocID
	j.HasTailoredResume = latestDocID > 0
	j.Dismissed = dismissed != 0
	return j, nil
}

// HubStats computes live overview counts for /hub and the Jobs summary strip.
func (s *Store) HubStats(ctx context.Context) (HubStats, error) {
	db := s.conn()
	today := s.todayISO()
	weekOut := s.now().AddDate(0, 0, 7).Format(time.DateOnly)
	var st HubStats
	rows, err := db.QueryContext(ctx, `SELECT
		COALESCE(NULLIF(trim(a.status),''), NULLIF(trim(j.status),''), 'Research') AS st,
		COALESCE(NULLIF(trim(a.follow_up_date),''), NULLIF(trim(j.follow_up_date),''), '') AS fu,
		COALESCE(NULLIF(trim(a.applied_date),''), NULLIF(trim(j.applied_date),''), '') AS ap,
		EXISTS(SELECT 1 FROM job_dismissals d WHERE d.job_id = j.id) AS dis
	FROM jobs j LEFT JOIN applications a ON a.job_id = j.id`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var status, fu, ap string
		var dis int
		if err := rows.Scan(&status, &fu, &ap, &dis); err != nil {
			return st, err
		}
		st.TotalLeads++
		switch status {
		case "Preparing":
			st.Preparing++
			st.ActivePipeline++
		case "Applied":
			st.Applied++
			st.ActivePipeline++
		case "Screening":
			st.Screening++
			st.ActivePipeline++
		case "Interviewing":
			st.Interviewing++
			st.ActivePipeline++
		case "Offer":
			st.Offers++
			st.ActivePipeline++
		}
		// A dismissed lead is off the board, so its date is nobody's to do.
		if dis == 0 && statusStageKind[status] != "closed" && fu != "" && validDate(fu) {
			if fu < today {
				st.OverdueFollowUps++
			} else if fu <= weekOut {
				st.DueThisWeek++
			}
		}
		if dis == 0 && ap == "" && (status == "Research" || status == "Interested" || status == "") {
			st.UnreviewedLeads++
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM interviews WHERE scheduled_at >= ?`, today).Scan(&st.UpcomingInterview)
	return st, nil
}

// QueryJobs returns filtered, sorted jobs (with profile skill counts) for Board and List views.
func (s *Store) QueryJobs(ctx context.Context, fq FilterQuery) (QueryResult, error) {
	db := s.conn()
	today := s.todayISO()
	stats, err := s.HubStats(ctx)
	if err != nil {
		return QueryResult{}, err
	}
	rows, err := db.QueryContext(ctx, jobSelectBase, today)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()

	var all []Job
	industriesSet := map[string]bool{}
	prioritiesSet := map[string]bool{}
	for rows.Next() {
		j, err := s.scanJob(rows)
		if err != nil {
			return QueryResult{}, err
		}
		industriesSet[j.Industry] = true
		if j.Priority != "" {
			prioritiesSet[j.Priority] = true
		}
		all = append(all, j)
	}
	if err := rows.Err(); err != nil {
		return QueryResult{}, err
	}

	// The required skills the profile has and lacks, from job_requirements.
	reqCounts, err := s.loadSkillMatches(ctx)
	if err != nil {
		return QueryResult{}, err
	}
	for i := range all {
		if rc, ok := reqCounts[all[i].ID]; ok {
			all[i].MatchedSkills, all[i].MissingSkills = rc.have, rc.lack
			all[i].MatchedSkillsCount, all[i].MissingSkillsCount = len(rc.have), len(rc.lack)
		}
	}

	// Apply filters in memory (259–2000 rows is sub-millisecond and guarantees
	// identical workplace/follow-up semantics across Board, List, and MCP).
	// Every word has to be somewhere on the job, in any order: "go miami".
	qWords := strings.Fields(strings.ToLower(fq.Q))
	var filtered []Job
	for _, j := range all {
		if !fq.ShowDismissed && j.Dismissed && fq.Stage != StageClosed {
			continue
		}
		if len(qWords) > 0 {
			hay := strings.ToLower(j.Company + " " + j.Title + " " + j.Location + " " + j.SkillsRequired + " " + j.Notes + " " + j.FitNotes + " " + j.Industry + " " + j.NextAction + " " + j.Contact)
			if slices.ContainsFunc(qWords, func(w string) bool { return !strings.Contains(hay, w) }) {
				continue
			}
		}
		if fq.Stage != "" && j.Stage != fq.Stage {
			continue
		}
		if fq.Status != "" && !strings.EqualFold(j.Status, fq.Status) {
			continue
		}
		if fq.Priority != "" && !strings.EqualFold(j.Priority, fq.Priority) {
			continue
		}
		if fq.Industry != "" && !strings.EqualFold(j.Industry, fq.Industry) {
			continue
		}
		if fq.MinScore > 0 && (!j.HasScore || j.Score < fq.MinScore) {
			continue
		}
		if fq.WorkArrangement != "" {
			wps := ClassifyWorkplace(j.WorkArrangement, j.Location)
			matched := false
			if fq.WorkArrangement == notStated && len(wps) == 0 {
				matched = true
			}
			for _, w := range wps {
				if strings.EqualFold(w, fq.WorkArrangement) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		switch fq.FollowUp {
		case "overdue":
			if j.FollowUpState != "overdue" {
				continue
			}
		case "week":
			if j.FollowUpState != "overdue" && j.FollowUpState != "soon" {
				continue
			}
		}
		filtered = append(filtered, j)
	}

	sortJobs(filtered, fq.Sort, fq.Direction)

	industries := make([]string, 0, len(industriesSet))
	for k := range industriesSet {
		industries = append(industries, k)
	}
	sort.Strings(industries)
	priorities := []string{"High", "Medium", "Low"}

	total := len(filtered)
	pageSize := fq.PageSize
	page := max(1, fq.Page)
	totalPages := 1
	out := filtered
	if pageSize > 0 {
		totalPages = max(1, (total+pageSize-1)/pageSize)
		if page > totalPages {
			page = totalPages
		}
		start := (page - 1) * pageSize
		end := min(total, start+pageSize)
		if start < total {
			out = filtered[start:end]
		} else {
			out = nil
		}
	}

	return QueryResult{
		Jobs:       out,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		Stats:      stats,
		Industries: industries,
		Priorities: priorities,
	}, nil
}

// skillMatch is one posting's required skills, split by whether the profile has them.
type skillMatch struct{ have, lack []string }

func (s *Store) loadSkillMatches(ctx context.Context) (map[int64]skillMatch, error) {
	rows, err := s.conn().QueryContext(ctx, `SELECT job_id, name, owner_has FROM job_requirements WHERE required = 1 AND owner_has != '' ORDER BY job_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]skillMatch{}
	for rows.Next() {
		var id int64
		var name, has string
		if err := rows.Scan(&id, &name, &has); err != nil {
			return out, err
		}
		m := out[id]
		switch has {
		case "yes", "partly":
			m.have = append(m.have, name)
		case "no":
			m.lack = append(m.lack, name)
		}
		out[id] = m
	}
	return out, rows.Err()
}

func annualizedMin(j Job) int {
	switch strings.ToLower(strings.TrimSpace(j.SalaryPeriod)) {
	case "hour", "hourly":
		return j.SalaryMin * 2080
	case "week", "weekly":
		return j.SalaryMin * 52
	case "month", "monthly":
		return j.SalaryMin * 12
	default:
		return j.SalaryMin
	}
}

func priorityRank(p string) int {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}

func sortJobs(list []Job, key, dir string) {
	if key == "" {
		key = "score"
	}
	desc := dir == "desc"
	if dir != "asc" && dir != "desc" {
		desc = key == "score" || key == "salary" || key == "posted" || key == "updated"
	}
	cmpStr := func(a, b string) int {
		if a == "" && b == "" {
			return 0
		}
		if a == "" {
			return 1
		}
		if b == "" {
			return -1
		}
		r := strings.Compare(strings.ToLower(a), strings.ToLower(b))
		if desc {
			return -r
		}
		return r
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		var r int
		switch key {
		case "score":
			if !a.HasScore && !b.HasScore {
				r = 0
			} else if !a.HasScore {
				return false
			} else if !b.HasScore {
				return true
			} else {
				r = a.Score - b.Score
				if desc {
					r = -r
				}
			}
		case "salary":
			sa, sb := annualizedMin(a), annualizedMin(b)
			if sa == 0 && sb == 0 {
				r = 0
			} else if sa == 0 {
				return false
			} else if sb == 0 {
				return true
			} else {
				r = sa - sb
				if desc {
					r = -r
				}
			}
		case "priority":
			pa, pb := priorityRank(a.Priority), priorityRank(b.Priority)
			if pa == 4 && pb == 4 {
				r = 0
			} else if pa == 4 {
				return false
			} else if pb == 4 {
				return true
			} else {
				r = pa - pb
				if desc {
					r = -r
				}
			}
		case "posted":
			r = cmpStr(a.PostingDate, b.PostingDate)
		case "updated":
			r = cmpStr(a.UpdatedAt, b.UpdatedAt)
		case "followup":
			r = cmpStr(a.FollowUpDate, b.FollowUpDate)
		case "company":
			r = cmpStr(a.Company, b.Company)
		case "title":
			r = cmpStr(a.Title, b.Title)
		case "status":
			r = statusRank(a.Status) - statusRank(b.Status)
			if desc {
				r = -r
			}
		default:
			r = b.Score - a.Score
		}
		if r != 0 {
			return r < 0
		}
		if c := strings.Compare(strings.ToLower(a.Company), strings.ToLower(b.Company)); c != 0 {
			return c < 0
		}
		return a.ID < b.ID
	})
}

// GetJobDetail loads the complete workspace view for one job ID.
func (s *Store) GetJobDetail(ctx context.Context, id int64) (JobDetail, error) {
	db := s.conn()
	today := s.todayISO()
	row := db.QueryRowContext(ctx, jobSelectBase+` WHERE j.id = ?`, today, id)
	j, err := s.scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return JobDetail{}, ErrNotFound
	}
	if err != nil {
		return JobDetail{}, err
	}

	d := JobDetail{
		Job:             j,
		Interviews:      []Interview{},
		Communications:  []Communication{},
		Documents:       []Document{},
		Events:          []AppEvent{},
		Submissions:     []Submission{},
		PostingChecks:   []PostingCheck{},
		ScreeningQs:     []ScreeningQuestion{},
		Answers:         []ApplicationAnswer{},
		Locations:       []JobLocation{},
		Requirements:    []JobRequirement{},
		Credentials:     []CredentialMeta{},
		StandingAnswers: map[string]string{},
	}

	// Extra job profile metadata columns
	var years sql.NullInt64
	var deg, sen sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT years_min, degree_level, seniority_level FROM jobs WHERE id=?`, id).Scan(&years, &deg, &sen); err == nil {
		if years.Valid {
			v := int(years.Int64)
			d.YearsMin = &v
		}
		if deg.Valid {
			d.DegreeLevel = deg.String
		}
		if sen.Valid {
			d.SeniorityLevel = sen.String
		}
	}

	// Application + child tables
	var app Application
	err = db.QueryRowContext(ctx, `SELECT id, job_id, COALESCE(status,'Research'), COALESCE(applied_date,''), COALESCE(follow_up_date,''),
		COALESCE(contact,''), COALESCE(notes,''), COALESCE(feeling,''), COALESCE(feeling_notes,''), COALESCE(resume_variant,''), COALESCE(updated_at,'')
		FROM applications WHERE job_id=?`, id).Scan(
		&app.ID, &app.JobID, &app.Status, &app.AppliedDate, &app.FollowUpDate,
		&app.Contact, &app.Notes, &app.Feeling, &app.FeelingNotes, &app.ResumeVariant, &app.UpdatedAt,
	)
	if err == nil {
		d.Application = &app
		// Interviews
		if rows, err := db.QueryContext(ctx, `SELECT id, application_id, COALESCE(scheduled_at,''), COALESCE(kind,''), COALESCE(interviewer,''), COALESCE(outcome,''), COALESCE(notes,''), COALESCE(updated_at,'') FROM interviews WHERE application_id=? ORDER BY scheduled_at DESC, id DESC`, app.ID); err == nil {
			for rows.Next() {
				var x Interview
				if rows.Scan(&x.ID, &x.ApplicationID, &x.ScheduledAt, &x.Kind, &x.Interviewer, &x.Outcome, &x.Notes, &x.UpdatedAt) == nil {
					d.Interviews = append(d.Interviews, x)
				}
			}
			_ = rows.Err()
			rows.Close()
		}
		// Communications
		if rows, err := db.QueryContext(ctx, `SELECT id, application_id, COALESCE(occurred_at,''), COALESCE(channel,''), COALESCE(direction,''), COALESCE(contact,''), COALESCE(notes,''), COALESCE(updated_at,'') FROM communications WHERE application_id=? ORDER BY occurred_at DESC, id DESC`, app.ID); err == nil {
			for rows.Next() {
				var x Communication
				if rows.Scan(&x.ID, &x.ApplicationID, &x.OccurredAt, &x.Channel, &x.Direction, &x.Contact, &x.Notes, &x.UpdatedAt) == nil {
					d.Communications = append(d.Communications, x)
				}
			}
			_ = rows.Err()
			rows.Close()
		}
		// Documents
		if rows, err := db.QueryContext(ctx, `SELECT id, application_id, kind, title, content, COALESCE(created_at,''), COALESCE(updated_at,'') FROM application_documents WHERE application_id=? ORDER BY updated_at DESC, id DESC`, app.ID); err == nil {
			for rows.Next() {
				var x Document
				if rows.Scan(&x.ID, &x.ApplicationID, &x.Kind, &x.Title, &x.Content, &x.CreatedAt, &x.UpdatedAt) == nil {
					d.Documents = append(d.Documents, x)
				}
			}
			_ = rows.Err()
			rows.Close()
		}
		// Events
		if rows, err := db.QueryContext(ctx, `SELECT id, application_id, occurred_at, kind, detail FROM application_events WHERE application_id=? ORDER BY occurred_at DESC, id DESC`, app.ID); err == nil {
			for rows.Next() {
				var x AppEvent
				if rows.Scan(&x.ID, &x.ApplicationID, &x.OccurredAt, &x.Kind, &x.Detail) == nil {
					d.Events = append(d.Events, x)
				}
			}
			_ = rows.Err()
			rows.Close()
		}
	}

	// Application log
	var lg ApplicationLog
	if err := db.QueryRowContext(ctx, `SELECT job_id, company_summary, job_summary, fit_notes, notes, sources, updated_at FROM application_logs WHERE job_id=?`, id).Scan(
		&lg.JobID, &lg.CompanySummary, &lg.JobSummary, &lg.FitNotes, &lg.Notes, &lg.Sources, &lg.UpdatedAt,
	); err == nil {
		d.Log = &lg
	}

	// Submissions & files
	if rows, err := db.QueryContext(ctx, `SELECT id, job_id, submission_key, submitted_at, recorded_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers FROM submission_history WHERE job_id=? ORDER BY submitted_at DESC, id DESC`, id); err == nil {
		for rows.Next() {
			var sub Submission
			if rows.Scan(&sub.ID, &sub.JobID, &sub.SubmissionKey, &sub.SubmittedAt, &sub.RecordedAt, &sub.Confirmation, &sub.ResumeName, &sub.ResumeText, &sub.LetterName, &sub.LetterText, &sub.Answers) == nil {
				if frows, err := db.QueryContext(ctx, `SELECT submission_id, kind, filename, length(content) FROM submitted_files WHERE submission_id=?`, sub.ID); err == nil {
					for frows.Next() {
						var fi SubmittedFileInfo
						if frows.Scan(&fi.SubmissionID, &fi.Kind, &fi.Filename, &fi.SizeBytes) == nil {
							sub.Files = append(sub.Files, fi)
						}
					}
					_ = frows.Err()
					frows.Close()
				}
				d.Submissions = append(d.Submissions, sub)
			}
		}
		_ = rows.Err()
		rows.Close()
	}

	// Posting checks
	if rows, err := db.QueryContext(ctx, `SELECT id, job_id, posting_url, checked_at, result, evidence FROM posting_checks WHERE job_id=? ORDER BY id DESC LIMIT 15`, id); err == nil {
		for rows.Next() {
			var pc PostingCheck
			if rows.Scan(&pc.ID, &pc.JobID, &pc.PostingURL, &pc.CheckedAt, &pc.Result, &pc.Evidence) == nil {
				d.PostingChecks = append(d.PostingChecks, pc)
			}
		}
		_ = rows.Err()
		rows.Close()
	}

	// Form progress
	var fp FormProgress
	if err := db.QueryRowContext(ctx, `SELECT job_id, action, form_url FROM form_progress WHERE job_id=?`, id).Scan(&fp.JobID, &fp.Action, &fp.FormURL); err == nil {
		d.FormProgress = &fp
	}

	// Linked screening questions
	if rows, err := db.QueryContext(ctx, `SELECT q.id, q.prompt, q.scope, q.answer FROM job_questions l JOIN screening_questions q ON q.id=l.question_id WHERE l.job_id=? ORDER BY q.prompt`, id); err == nil {
		for rows.Next() {
			var q ScreeningQuestion
			if rows.Scan(&q.ID, &q.Prompt, &q.Scope, &q.Answer) == nil {
				d.ScreeningQs = append(d.ScreeningQs, q)
			}
		}
		_ = rows.Err()
		rows.Close()
	}

	// Application answers
	if rows, err := db.QueryContext(ctx, `SELECT id, job_id, question, answer FROM application_answers WHERE job_id=? ORDER BY id`, id); err == nil {
		for rows.Next() {
			var a ApplicationAnswer
			if rows.Scan(&a.ID, &a.JobID, &a.Question, &a.Answer) == nil {
				d.Answers = append(d.Answers, a)
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	_ = db.QueryRowContext(ctx, `SELECT complete FROM application_answer_status WHERE job_id=?`, id).Scan(&d.AnswersComplete)

	// Company dossier
	var comp CompanyInfo
	var founded sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT name, hq_city, hq_region, hq_country, size_band, ownership, founded_year, website, notes FROM companies WHERE name = ? COLLATE NOCASE`, strings.Join(strings.Fields(j.Company), " ")).Scan(
		&comp.Name, &comp.HQCity, &comp.HQRegion, &comp.HQCountry, &comp.SizeBand, &comp.Ownership, &founded, &comp.Website, &comp.Notes,
	); err == nil {
		if founded.Valid {
			comp.FoundedYear = int(founded.Int64)
		}
		d.Company = &comp
	}

	// Structured locations & requirements
	if rows, err := db.QueryContext(ctx, `SELECT kind, country, region, city FROM job_locations WHERE job_id=? ORDER BY id`, id); err == nil {
		for rows.Next() {
			var l JobLocation
			if rows.Scan(&l.Kind, &l.Country, &l.Region, &l.City) == nil {
				d.Locations = append(d.Locations, l)
			}
		}
		_ = rows.Err()
		rows.Close()
	}
	if rows, err := db.QueryContext(ctx, `SELECT kind, name, required, COALESCE(years,0), owner_has FROM job_requirements WHERE job_id=? ORDER BY required DESC, id`, id); err == nil {
		for rows.Next() {
			var r JobRequirement
			var req int
			if rows.Scan(&r.Kind, &r.Name, &req, &r.Years, &r.OwnerHas) == nil {
				r.Required = req != 0
				d.Requirements = append(d.Requirements, r)
			}
		}
		_ = rows.Err()
		rows.Close()
	}

	// Safe credential metadata (NEVER passwords)
	if rows, err := db.QueryContext(ctx, `SELECT id, site_origin, username, site_name, COALESCE(job_id,0), notes, updated_at FROM generated_credentials WHERE job_id=? OR lower(site_name) LIKE ? ORDER BY site_origin`, id, "%"+strings.ToLower(j.Company)+"%"); err == nil {
		for rows.Next() {
			var cm CredentialMeta
			if rows.Scan(&cm.ID, &cm.SiteOrigin, &cm.Username, &cm.SiteName, &cm.JobID, &cm.Notes, &cm.UpdatedAt) == nil {
				d.Credentials = append(d.Credentials, cm)
			}
		}
		_ = rows.Err()
		rows.Close()
	}

	// Profile, base résumé, standing answers, ATS check
	prof, _ := s.LoadProfile(ctx)
	d.BaseResume = prof.BaseResume
	if strings.TrimSpace(d.BaseResume) == "" {
		d.BaseResume = prof.GeneratedText
	}
	d.StandingAnswers = StandingAnswers(prof, j.CompensationNotes)

	// Combine structured requirements with skills_required / skills_preferred
	reqStr, prefStr := j.SkillsRequired, j.SkillsPreferred
	for _, r := range d.Requirements {
		if r.Required {
			reqStr = strings.TrimSpace(reqStr + "\n" + r.Name)
		} else {
			prefStr = strings.TrimSpace(prefStr + "\n" + r.Name)
		}
	}
	resumeToCheck := d.BaseResume
	for _, doc := range d.Documents {
		if doc.Kind == "Resume" && strings.TrimSpace(doc.Content) != "" {
			resumeToCheck = doc.Content
			break
		}
	}
	if strings.TrimSpace(resumeToCheck) != "" {
		chk := CheckResume(resumeToCheck, prof, reqStr, prefStr)
		d.ResumeCheck = &chk
		// Without recorded requirements, what the résumé check found is the
		// best answer there is.
		d.Job.MatchedSkills = chk.MatchedSkills
		d.Job.MissingSkills = append(slices.Clone(chk.MissingInProfile), chk.MissingNotProfile...)
	}

	// The posting's own requirements win, so a job's page and its card on the
	// board count the same skills.
	var match skillMatch
	for _, r := range d.Requirements {
		switch {
		case !r.Required:
		case r.OwnerHas == "yes" || r.OwnerHas == "partly":
			match.have = append(match.have, r.Name)
		case r.OwnerHas == "no":
			match.lack = append(match.lack, r.Name)
		}
	}
	if len(match.have)+len(match.lack) > 0 {
		d.Job.MatchedSkills, d.Job.MissingSkills = match.have, match.lack
	}
	d.Job.MatchedSkillsCount, d.Job.MissingSkillsCount = len(d.Job.MatchedSkills), len(d.Job.MissingSkills)

	// Interview prep
	d.Prep = s.buildInterviewPrep(ctx, j, d.Interviews, d.Requirements, "")
	if dups, err := s.duplicateForms(ctx); err == nil {
		d.DuplicateJobIDs = dups[id]
	}
	return d, nil
}

// --- Triage Queue ---

// TriageQueue returns unreviewed / unapplied leads ordered by best match & priority.
func (s *Store) TriageQueue(ctx context.Context, stage, q string, minScore int) ([]Job, map[string]int, error) {
	res, err := s.QueryJobs(ctx, FilterQuery{
		Q:             q,
		MinScore:      minScore,
		ShowDismissed: false,
		Sort:          "score",
		Direction:     "desc",
	})
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]int{"all": 0, "new": 0, "interested": 0, "preparing": 0}
	var queue []Job
	for _, j := range res.Jobs {
		if j.AppliedDate != "" {
			continue
		}
		if j.Status != "Research" && j.Status != "Interested" && j.Status != "Preparing" && j.Status != "" {
			continue
		}
		counts["all"]++
		switch j.Status {
		case "Interested":
			counts["interested"]++
		case "Preparing":
			counts["preparing"]++
		default:
			counts["new"]++
		}
		switch stage {
		case "new":
			if j.Status == "Interested" || j.Status == "Preparing" {
				continue
			}
		case "interested":
			if j.Status != "Interested" {
				continue
			}
		case "preparing":
			if j.Status != "Preparing" {
				continue
			}
		}
		queue = append(queue, j)
	}
	return queue, counts, nil
}

// DismissJob hides a lead from Triage & active Board without deleting it.
func (s *Store) DismissJob(ctx context.Context, id int64) error {
	_, err := s.conn().ExecContext(ctx, `INSERT OR IGNORE INTO job_dismissals(job_id) VALUES(?)`, id)
	return err
}

// RestoreJob puts a dismissed lead back into Triage & active Board.
func (s *Store) RestoreJob(ctx context.Context, id int64) error {
	_, err := s.conn().ExecContext(ctx, `DELETE FROM job_dismissals WHERE job_id=?`, id)
	return err
}

// --- CRUD Mutations ---

// CreateJobIn holds fields to add a new job lead.
type CreateJobIn struct {
	Company         string `json:"company"`
	Title           string `json:"title"`
	URL             string `json:"url"`
	Location        string `json:"location,omitempty"`
	Category        string `json:"category,omitempty"`
	Industry        string `json:"industry,omitempty"`
	WorkArrangement string `json:"workArrangement,omitempty"`
	EmploymentType  string `json:"employmentType,omitempty"`
	Priority        string `json:"priority,omitempty"`
	Status          string `json:"status,omitempty"`
	SalaryMin       int    `json:"salaryMin,omitempty"`
	SalaryMax       int    `json:"salaryMax,omitempty"`
	Currency        string `json:"currency,omitempty"`
	SalaryPeriod    string `json:"salaryPeriod,omitempty"`
	SkillsRequired  string `json:"skillsRequired,omitempty"`
	SkillsPreferred string `json:"skillsPreferred,omitempty"`
	Notes           string `json:"notes,omitempty"`
	Source          string `json:"source,omitempty"`
	PostingStatus   string `json:"postingStatus,omitempty"`
	FitNotes        string `json:"fitNotes,omitempty"`
	GapsQuestions   string `json:"gapsQuestions,omitempty"`
	PostingDate     string `json:"postingDate,omitempty"`
	NextAction      string `json:"nextAction,omitempty"`
}

// CreateJob inserts a new job lead after validating required fields and URL.
func (s *Store) CreateJob(ctx context.Context, in CreateJobIn) (int64, error) {
	in.Company = strings.TrimSpace(in.Company)
	in.Title = strings.TrimSpace(in.Title)
	in.URL = strings.TrimSpace(in.URL)
	if in.Company == "" || in.Title == "" || !ValidWebURL(in.URL) {
		return 0, InputError("Company, title, and a valid HTTP(S) posting URL are required.")
	}
	if !validDate(in.PostingDate) {
		return 0, InputError("Posting date must use YYYY-MM-DD.")
	}
	status := strings.TrimSpace(in.Status)
	if status == "" || !IsValidStatus(status) {
		status = "Research"
	}
	today := s.todayISO()
	var salMin, salMax any
	if in.SalaryMin > 0 {
		salMin = in.SalaryMin
	}
	if in.SalaryMax > 0 {
		salMax = in.SalaryMax
	}
	res, err := s.conn().ExecContext(ctx, `INSERT INTO jobs(
		company, title, url, location, category, industry, work_arrangement, employment_type,
		priority, salary_min, salary_max, currency, salary_period, skills_required, skills_preferred,
		notes, source, posting_status, fit_notes, gaps_questions, posting_date, next_action,
		date_found, last_checked, updated_at, status)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.Company, in.Title, in.URL, in.Location, in.Category, in.Industry, in.WorkArrangement, in.EmploymentType,
		in.Priority, salMin, salMax, firstNonEmpty(in.Currency, "USD"), firstNonEmpty(in.SalaryPeriod, "year"),
		in.SkillsRequired, in.SkillsPreferred, in.Notes, in.Source, in.PostingStatus, in.FitNotes,
		in.GapsQuestions, nullIfEmpty(in.PostingDate), in.NextAction, today, today, today, status)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return 0, InputError("A job with that exact posting URL already exists.")
		}
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateJob updates allowed columns on the jobs table.
func (s *Store) UpdateJob(ctx context.Context, jobID int64, fields map[string]any) error {
	allowed := map[string]bool{}
	for _, k := range strings.Fields("company title url location category industry notes priority work_arrangement employment_type seniority city region country location_eligibility skills_required skills_preferred responsibilities benefits compensation_notes experience_required education_requirement fit_notes gaps_questions salary_min salary_max currency salary_period source posting_status posting_date application_deadline contact next_action resume_version score_total score_role score_qualifications score_location score_pay score_availability score_confidence score_explanation score_as_of score_version") {
		allowed[k] = true
	}
	if jobID < 1 || len(fields) == 0 {
		return InputError("Job ID and at least one field are required.")
	}
	maxScores := map[string]float64{
		"score_total": 100, "score_role": 30, "score_qualifications": 25,
		"score_location": 20, "score_pay": 15, "score_availability": 10,
	}
	var sets []string
	var args []any
	for k, v := range fields {
		if !allowed[k] {
			return InputError(fmt.Sprintf("Field %q is not allowed.", k))
		}
		limit, isScore := maxScores[k]
		if k == "salary_min" || k == "salary_max" || isScore {
			if v != nil {
				var f float64
				switch n := v.(type) {
				case float64:
					f = n
				case int:
					f = float64(n)
				case int64:
					f = float64(n)
				default:
					return InputError(fmt.Sprintf("%s must be a nonnegative integer or null.", k))
				}
				if f < 0 || f != float64(int64(f)) {
					return InputError(fmt.Sprintf("%s must be a nonnegative integer or null.", k))
				}
				if isScore && f > limit {
					return InputError(fmt.Sprintf("%s must be at most %.0f.", k, limit))
				}
				v = int64(f)
			}
		} else if v != nil {
			sv, ok := v.(string)
			if !ok {
				return InputError(fmt.Sprintf("%s must be a string or null.", k))
			}
			if (k == "company" || k == "title" || k == "url") && strings.TrimSpace(sv) == "" {
				return InputError(fmt.Sprintf("%s cannot be empty.", k))
			}
			if k == "url" && !ValidWebURL(sv) {
				return InputError("URL must be a valid HTTP(S) address.")
			}
			if (k == "posting_date" || k == "application_deadline" || k == "score_as_of") && !validDate(sv) {
				return InputError(fmt.Sprintf("%s must use YYYY-MM-DD.", k))
			}
		} else if k == "company" || k == "title" || k == "url" {
			return InputError(fmt.Sprintf("%s cannot be empty.", k))
		}
		sets = append(sets, k+"=?")
		args = append(args, v)
	}
	sets = append(sets, "updated_at=CURRENT_TIMESTAMP")
	args = append(args, jobID)
	res, err := s.conn().ExecContext(ctx, "UPDATE jobs SET "+strings.Join(sets, ",")+" WHERE id=?", args...)
	return checkedUpdate(res, err)
}

// MoveJobStage moves a job to a target Kanban stage ID or exact SQLite status,
// synchronizing jobs & applications and logging an application_event.
func (s *Store) MoveJobStage(ctx context.Context, jobID int64, target string) (string, error) {
	status := DefaultStatusForStage(target)
	if IsValidStatus(target) {
		status = target
	}
	var appliedPtr, followPtr *string
	if status == "Applied" {
		today := s.todayISO()
		fu := s.now().AddDate(0, 0, 7).Format(time.DateOnly)
		// Only populate if currently blank
		var curAp, curFu string
		_ = s.conn().QueryRowContext(ctx, `SELECT COALESCE(NULLIF(trim(a.applied_date),''), COALESCE(j.applied_date,'')),
			COALESCE(NULLIF(trim(a.follow_up_date),''), COALESCE(j.follow_up_date,''))
			FROM jobs j LEFT JOIN applications a ON a.job_id=j.id WHERE j.id=?`, jobID).Scan(&curAp, &curFu)
		if curAp == "" {
			appliedPtr = &today
		}
		if curFu == "" {
			followPtr = &fu
		}
	}
	err := s.UpdateApplication(ctx, UpdateAppIn{
		JobID:        jobID,
		Status:       &status,
		AppliedDate:  appliedPtr,
		FollowUpDate: followPtr,
	})
	return status, err
}

// BulkUpdateJobs applies a bulk action across job IDs: "stage", "priority",
// "dismiss", "restore", or "followup", whose value is the number of days from
// today, or empty to clear the date.
func (s *Store) BulkUpdateJobs(ctx context.Context, ids []int64, action, value string) (int, error) {
	updated := 0
	var followUp string
	if action == "followup" && value != "" {
		days, err := strconv.Atoi(value)
		if err != nil || days < 0 || days > 365 {
			return 0, InputError("A follow-up must be 0 to 365 days from today.")
		}
		followUp = s.now().AddDate(0, 0, days).Format(time.DateOnly)
	}
	for _, id := range ids {
		var err error
		switch action {
		case "stage", "status":
			_, err = s.MoveJobStage(ctx, id, value)
		case "priority":
			err = s.UpdateJob(ctx, id, map[string]any{"priority": value})
		case "dismiss":
			err = s.DismissJob(ctx, id)
		case "restore":
			err = s.RestoreJob(ctx, id)
		case "followup":
			err = s.UpdateApplication(ctx, UpdateAppIn{JobID: id, FollowUpDate: &followUp})
		default:
			return updated, InputError("Unknown bulk action.")
		}
		if err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// UpdateAppIn patches an application row (omitted pointers are preserved).
type UpdateAppIn struct {
	JobID         int64   `json:"jobId"`
	Status        *string `json:"status,omitempty"`
	AppliedDate   *string `json:"appliedDate,omitempty"`
	FollowUpDate  *string `json:"followUpDate,omitempty"`
	Contact       *string `json:"contact,omitempty"`
	Notes         *string `json:"notes,omitempty"`
	Feeling       *string `json:"feeling,omitempty"`
	FeelingNotes  *string `json:"feelingNotes,omitempty"`
	ResumeVariant *string `json:"resumeVariant,omitempty"`
	Priority      *string `json:"priority,omitempty"`
	NextAction    *string `json:"nextAction,omitempty"`
}

// UpdateApplication creates or updates the application row & mirrors status/dates to jobs.
func (s *Store) UpdateApplication(ctx context.Context, in UpdateAppIn) error {
	if in.JobID < 1 {
		return InputError("Invalid job ID.")
	}
	if in.Status != nil && !IsValidStatus(*in.Status) {
		return InputError("Invalid application status.")
	}
	if in.Feeling != nil && *in.Feeling != "" && *in.Feeling != "Low" && *in.Feeling != "Medium" && *in.Feeling != "High" && *in.Feeling != "Unsure" {
		return InputError("Feeling must be Low, Medium, High, Unsure, or blank.")
	}
	for _, pair := range []struct {
		n string
		p *string
	}{{"applied_date", in.AppliedDate}, {"follow_up_date", in.FollowUpDate}} {
		if pair.p != nil && !validDate(*pair.p) {
			return InputError(pair.n + " must use YYYY-MM-DD.")
		}
	}

	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM jobs WHERE id=?`, in.JobID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO applications(job_id, status)
		SELECT id, COALESCE(NULLIF(status,''), 'Research') FROM jobs WHERE id=? ON CONFLICT(job_id) DO NOTHING`, in.JobID); err != nil {
		return err
	}
	var aid int64
	var oldStatus, oldFeeling, oldFeelingNotes string
	if err := tx.QueryRowContext(ctx, `SELECT id, status, COALESCE(feeling,''), COALESCE(feeling_notes,'') FROM applications WHERE job_id=?`, in.JobID).Scan(&aid, &oldStatus, &oldFeeling, &oldFeelingNotes); err != nil {
		return err
	}

	var sets []string
	var args []any
	for _, p := range []struct {
		name  string
		value *string
	}{
		{"status", in.Status},
		{"applied_date", in.AppliedDate},
		{"follow_up_date", in.FollowUpDate},
		{"contact", in.Contact},
		{"notes", in.Notes},
		{"feeling", in.Feeling},
		{"feeling_notes", in.FeelingNotes},
		{"resume_variant", in.ResumeVariant},
	} {
		if p.value != nil {
			sets = append(sets, p.name+"=?")
			switch p.name {
			case "resume_variant":
				args = append(args, nullIfEmpty(NormalizeVariant(*p.value)))
			case "applied_date", "follow_up_date":
				args = append(args, nullIfEmpty(*p.value))
			default:
				args = append(args, *p.value)
			}
		}
	}
	if len(sets) > 0 {
		args = append(args, aid)
		if _, err := tx.ExecContext(ctx, "UPDATE applications SET "+strings.Join(sets, ",")+", updated_at=CURRENT_TIMESTAMP WHERE id=?", args...); err != nil {
			return err
		}
	}

	var jSets []string
	var jArgs []any
	for _, p := range []struct {
		name  string
		value *string
	}{
		{"status", in.Status},
		{"applied_date", in.AppliedDate},
		{"follow_up_date", in.FollowUpDate},
		{"priority", in.Priority},
		{"next_action", in.NextAction},
	} {
		if p.value != nil {
			jSets = append(jSets, p.name+"=?")
			if p.name == "applied_date" || p.name == "follow_up_date" {
				jArgs = append(jArgs, nullIfEmpty(*p.value))
			} else {
				jArgs = append(jArgs, *p.value)
			}
		}
	}
	if len(jSets) > 0 {
		jSets = append(jSets, "updated_at=CURRENT_TIMESTAMP")
		jArgs = append(jArgs, in.JobID)
		if _, err := tx.ExecContext(ctx, "UPDATE jobs SET "+strings.Join(jSets, ",")+" WHERE id=?", jArgs...); err != nil {
			return err
		}
	}

	stamp := s.now().Format("2006-01-02T15:04")
	if in.Status != nil && *in.Status != oldStatus {
		if _, err := tx.ExecContext(ctx, `INSERT INTO application_events(application_id, occurred_at, kind, detail) VALUES(?,?,?,?)`,
			aid, stamp, "Status changed", oldStatus+" → "+*in.Status); err != nil {
			return err
		}
	}
	newFeeling := oldFeeling
	if in.Feeling != nil {
		newFeeling = *in.Feeling
	}
	newFNotes := oldFeelingNotes
	if in.FeelingNotes != nil {
		newFNotes = *in.FeelingNotes
	}
	if newFeeling != oldFeeling || newFNotes != oldFeelingNotes {
		detail := firstNonEmpty(newFeeling, "Not set")
		if strings.TrimSpace(newFNotes) != "" {
			detail += " — " + strings.TrimSpace(newFNotes)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO application_events(application_id, occurred_at, kind, detail) VALUES(?,?,?,?)`,
			aid, stamp, "Confidence updated", detail); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ensureApplicationTx(ctx context.Context, tx *sql.Tx, jobID int64) (int64, error) {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM jobs WHERE id=?`, jobID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO applications(job_id, status)
		SELECT id, COALESCE(NULLIF(status,''), 'Research') FROM jobs WHERE id=? ON CONFLICT(job_id) DO NOTHING`, jobID); err != nil {
		return 0, err
	}
	var aid int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM applications WHERE job_id=?`, jobID).Scan(&aid)
	return aid, err
}

// SaveInterview creates or updates an interview record.
func (s *Store) SaveInterview(ctx context.Context, jobID, recordID int64, scheduledAt, kind, interviewer, outcome, notes string) (int64, error) {
	if err := validLocalTime(scheduledAt); err != nil {
		return 0, err
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	aid, err := s.ensureApplicationTx(ctx, tx, jobID)
	if err != nil {
		return 0, err
	}
	if recordID > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE interviews SET scheduled_at=?, kind=?, interviewer=?, outcome=?, notes=?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND application_id=?`,
			scheduledAt, kind, interviewer, outcome, notes, recordID, aid)
		if err := checkedUpdate(res, err); err != nil {
			return 0, err
		}
		return recordID, tx.Commit()
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO interviews(application_id, scheduled_at, kind, interviewer, outcome, notes) VALUES(?,?,?,?,?,?)`,
		aid, scheduledAt, kind, interviewer, outcome, notes)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, tx.Commit()
}

// DeleteInterview removes an interview record.
func (s *Store) DeleteInterview(ctx context.Context, recordID int64) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `DELETE FROM interviews WHERE id=?`, recordID))
}

// SaveCommunication creates or updates a communication log entry.
func (s *Store) SaveCommunication(ctx context.Context, jobID, recordID int64, occurredAt, channel, direction, contact, notes string) (int64, error) {
	if occurredAt == "" {
		occurredAt = s.now().Format("2006-01-02T15:04")
	}
	if err := validLocalTime(occurredAt); err != nil {
		return 0, err
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	aid, err := s.ensureApplicationTx(ctx, tx, jobID)
	if err != nil {
		return 0, err
	}
	if recordID > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE communications SET occurred_at=?, channel=?, direction=?, contact=?, notes=?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND application_id=?`,
			occurredAt, channel, direction, contact, notes, recordID, aid)
		if err := checkedUpdate(res, err); err != nil {
			return 0, err
		}
		return recordID, tx.Commit()
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO communications(application_id, occurred_at, channel, direction, contact, notes) VALUES(?,?,?,?,?,?)`,
		aid, occurredAt, firstNonEmpty(channel, "Note"), direction, contact, notes)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, tx.Commit()
}

// DeleteCommunication removes a communication entry.
func (s *Store) DeleteCommunication(ctx context.Context, recordID int64) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `DELETE FROM communications WHERE id=?`, recordID))
}

// SaveDocument creates or updates a tailored résumé or cover letter draft.
func (s *Store) SaveDocument(ctx context.Context, jobID, recordID int64, kind, title, content string) (int64, error) {
	kind = strings.TrimSpace(kind)
	if kind != "Resume" && kind != "Cover letter" {
		kind = "Resume"
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = kind + " draft"
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	aid, err := s.ensureApplicationTx(ctx, tx, jobID)
	if err != nil {
		return 0, err
	}
	if recordID > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE application_documents SET kind=?, title=?, content=?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND application_id=?`,
			kind, title, content, recordID, aid)
		if err := checkedUpdate(res, err); err != nil {
			return 0, err
		}
		return recordID, tx.Commit()
	}
	// Upsert by title for Resume documents so saving the same tailored title updates cleanly.
	var existingID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM application_documents WHERE application_id=? AND kind=? AND title=?`, aid, kind, title).Scan(&existingID); err == nil {
		if _, err := tx.ExecContext(ctx, `UPDATE application_documents SET content=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, content, existingID); err != nil {
			return 0, err
		}
		return existingID, tx.Commit()
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO application_documents(application_id, kind, title, content) VALUES(?,?,?,?)`,
		aid, kind, title, content)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, tx.Commit()
}

// GetDocument fetches one application_documents row and the candidate's name for export.
func (s *Store) GetDocument(ctx context.Context, docID int64) (Document, string, error) {
	var d Document
	var name string
	err := s.conn().QueryRowContext(ctx, `SELECT d.id, d.application_id, d.kind, d.title, d.content, d.created_at, d.updated_at,
		COALESCE((SELECT value FROM profile_fields WHERE key='name'), '')
		FROM application_documents d WHERE d.id=?`, docID).Scan(
		&d.ID, &d.ApplicationID, &d.Kind, &d.Title, &d.Content, &d.CreatedAt, &d.UpdatedAt, &name,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, "", ErrNotFound
	}
	return d, name, err
}

// DeleteDocument removes an application document.
func (s *Store) DeleteDocument(ctx context.Context, docID int64) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `DELETE FROM application_documents WHERE id=?`, docID))
}

// SaveApplicationLog upserts private post-application notes (omitted pointers preserved).
func (s *Store) SaveApplicationLog(ctx context.Context, jobID int64, companySummary, jobSummary, fitNotes, notes, sources *string) error {
	if jobID < 1 {
		return InputError("Invalid job ID.")
	}
	for _, v := range []*string{companySummary, jobSummary, fitNotes, notes, sources} {
		if v != nil && len(*v) > 16000 {
			return InputError("Each log field must be 16,000 characters or fewer.")
		}
	}
	_, err := s.conn().ExecContext(ctx, `INSERT INTO application_logs(job_id, company_summary, job_summary, fit_notes, notes, sources)
		VALUES(?, coalesce(?,''), coalesce(?,''), coalesce(?,''), coalesce(?,''), coalesce(?,''))
		ON CONFLICT(job_id) DO UPDATE SET
			company_summary=coalesce(?, company_summary),
			job_summary=coalesce(?, job_summary),
			fit_notes=coalesce(?, fit_notes),
			notes=coalesce(?, notes),
			sources=coalesce(?, sources),
			updated_at=CURRENT_TIMESTAMP`,
		jobID, companySummary, jobSummary, fitNotes, notes, sources,
		companySummary, jobSummary, fitNotes, notes, sources)
	return err
}

// SaveApplicationAnswer creates or updates a recorded form Q&A for a job.
func (s *Store) SaveApplicationAnswer(ctx context.Context, jobID, recordID int64, question, answer string) error {
	question, answer = strings.TrimSpace(question), strings.TrimSpace(answer)
	if jobID < 1 || question == "" || answer == "" {
		return InputError("Enter both the question and the answer.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if recordID > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE application_answers SET question=?, answer=? WHERE id=? AND job_id=?`, question, answer, recordID, jobID)
		if err := checkedUpdate(res, err); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `INSERT INTO application_answers(job_id, question, answer) VALUES(?,?,?) ON CONFLICT(job_id, question, answer) DO NOTHING`, jobID, question, answer); err != nil {
			return err
		}
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM application_answer_status WHERE job_id=?`, jobID)
	return tx.Commit()
}

// DeleteApplicationAnswer deletes one form Q&A entry.
func (s *Store) DeleteApplicationAnswer(ctx context.Context, jobID, recordID int64) error {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkedUpdate(tx.ExecContext(ctx, `DELETE FROM application_answers WHERE job_id=? AND id=?`, jobID, recordID)); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM application_answer_status WHERE job_id=?`, jobID)
	return tx.Commit()
}

// SetApplicationAnswersComplete marks a job's recorded answers complete/incomplete.
func (s *Store) SetApplicationAnswersComplete(ctx context.Context, jobID int64, complete bool) error {
	v := 0
	if complete {
		v = 1
	}
	_, err := s.conn().ExecContext(ctx, `INSERT INTO application_answer_status(job_id, complete) VALUES(?,?)
		ON CONFLICT(job_id) DO UPDATE SET complete=excluded.complete`, jobID, v)
	return err
}

// LinkScreeningQuestion links a reusable screening question to a job.
func (s *Store) LinkScreeningQuestion(ctx context.Context, jobID int64, prompt, scope string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || (scope != "employer" && scope != "general") {
		return InputError("Enter a question and choose employer or general scope.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var company string
	if err := tx.QueryRowContext(ctx, `SELECT trim(company) FROM jobs WHERE id=?`, jobID).Scan(&company); err != nil {
		return err
	}
	employer := ""
	if scope == "employer" {
		employer = strings.ToLower(company)
	}
	key := strings.ToLower(strings.Join(strings.Fields(prompt), " "))
	if _, err := tx.ExecContext(ctx, `INSERT INTO screening_questions(prompt, normalized, scope) VALUES(?,?,?) ON CONFLICT(normalized, scope) DO NOTHING`, prompt, key, employer); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO job_questions SELECT ?, id FROM screening_questions WHERE normalized=? AND scope=?`, jobID, key, employer); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveScreeningAnswer updates the reusable answer on a screening_questions row.
func (s *Store) SaveScreeningAnswer(ctx context.Context, questionID int64, answer string) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `UPDATE screening_questions SET answer=? WHERE id=?`, strings.TrimSpace(answer), questionID))
}

// SaveFormProgress saves or clears an outstanding browser action & form URL.
func (s *Store) SaveFormProgress(ctx context.Context, jobID int64, action, formURL string) error {
	formURL = strings.TrimSpace(formURL)
	if formURL != "" && !ValidWebURL(formURL) {
		return InputError("Enter an HTTP or HTTPS employer form URL.")
	}
	_, err := s.conn().ExecContext(ctx, `INSERT INTO form_progress(job_id, action, form_url) VALUES(?,?,?)
		ON CONFLICT(job_id) DO UPDATE SET action=excluded.action, form_url=excluded.form_url`, jobID, strings.TrimSpace(action), formURL)
	return err
}

// --- Posting Liveness Checker (Greenhouse, Lever, Ashby + manual browser check) ---

var (
	boardSlugRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	boardNumRe   = regexp.MustCompile(`^[0-9]{1,16}$`)
	boardUUIDRe  = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	boardHTTPCli = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

type publicPosting struct{ Provider, Endpoint, ID string }

func publicBoard(raw string) publicPosting {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return publicPosting{}
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 2 || !boardSlugRe.MatchString(p[0]) {
		return publicPosting{}
	}
	switch strings.ToLower(u.Host) {
	case "boards.greenhouse.io", "job-boards.greenhouse.io":
		if len(p) == 3 && p[1] == "jobs" && boardNumRe.MatchString(p[2]) {
			return publicPosting{"Greenhouse", "https://boards-api.greenhouse.io/v1/boards/" + p[0] + "/jobs/" + p[2], p[2]}
		}
	case "jobs.lever.co", "jobs.eu.lever.co", "jobs.ashbyhq.com":
		if (len(p) != 2 && !(len(p) == 3 && (p[2] == "apply" || p[2] == "application"))) || !boardUUIDRe.MatchString(p[1]) {
			break
		}
		if strings.EqualFold(u.Host, "jobs.ashbyhq.com") {
			return publicPosting{"Ashby", "https://api.ashbyhq.com/posting-api/job-board/" + p[0], strings.ToLower(p[1])}
		}
		api := "api.lever.co"
		if strings.EqualFold(u.Host, "jobs.eu.lever.co") {
			api = "api.eu.lever.co"
		}
		return publicPosting{"Lever", "https://" + api + "/v0/postings/" + p[0] + "/" + p[1], strings.ToLower(p[1])}
	}
	return publicPosting{}
}

func formIdentity(raw string) string {
	if p := publicBoard(raw); p.Provider != "" {
		return p.Endpoint + "#" + p.ID
	}
	if !ValidWebURL(raw) {
		return ""
	}
	u, _ := url.Parse(raw)
	u.Host = strings.ToLower(u.Host)
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") || k == "gh_src" || k == "lever-source" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}

func (s *Store) duplicateForms(ctx context.Context) (map[int64][]int64, error) {
	rows, err := s.conn().QueryContext(ctx, `SELECT j.id, j.url, COALESCE(f.form_url,'') FROM jobs j LEFT JOIN form_progress f ON f.job_id=j.id ORDER BY j.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := map[string][]int64{}
	for rows.Next() {
		var id int64
		var posting, form string
		if err := rows.Scan(&id, &posting, &form); err != nil {
			return nil, err
		}
		first, second := formIdentity(posting), formIdentity(form)
		if first != "" {
			groups[first] = append(groups[first], id)
		}
		if second != "" && second != first {
			groups[second] = append(groups[second], id)
		}
	}
	res := map[int64][]int64{}
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			for _, other := range ids {
				if other != id && !slices.Contains(res[id], other) {
					res[id] = append(res[id], other)
				}
			}
		}
	}
	for _, ids := range res {
		slices.Sort(ids)
	}
	return res, rows.Err()
}

// CheckPosting checks a public Greenhouse/Lever/Ashby board API (when result=="Check")
// or records a manual browser check ("Open"/"Closed"/"Unverified"), updating jobs.posting_status.
func (s *Store) CheckPosting(ctx context.Context, jobID int64, result, note string) (PostingCheck, error) {
	var rawURL string
	if err := s.conn().QueryRowContext(ctx, `SELECT url FROM jobs WHERE id=?`, jobID).Scan(&rawURL); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PostingCheck{}, ErrNotFound
		}
		return PostingCheck{}, err
	}
	if result == "" || result == "Check" {
		result, note = inspectPublicBoard(ctx, boardHTTPCli, rawURL)
	} else {
		if (result != "Open" && result != "Closed" && result != "Unverified") || strings.TrimSpace(note) == "" {
			return PostingCheck{}, InputError("Choose Open, Closed, or Unverified and provide evidence.")
		}
		note = "Browser check · " + strings.TrimSpace(note)
	}
	res, err := s.conn().ExecContext(ctx, `INSERT INTO posting_checks(job_id, posting_url, result, evidence) VALUES(?,?,?,?)`, jobID, rawURL, result, note)
	if err != nil {
		return PostingCheck{}, err
	}
	pcID, _ := res.LastInsertId()
	today := s.todayISO()
	_, _ = s.conn().ExecContext(ctx, `UPDATE jobs SET posting_status=?, last_checked=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, result+" — "+note, today, jobID)
	return PostingCheck{
		ID:         pcID,
		JobID:      jobID,
		PostingURL: rawURL,
		CheckedAt:  s.now().UTC().Format(time.RFC3339),
		Result:     result,
		Evidence:   note,
	}, nil
}

func inspectPublicBoard(ctx context.Context, client *http.Client, raw string) (string, string) {
	p := publicBoard(raw)
	if p.Provider == "" {
		return "Unverified", "Unsupported board for automatic check; open in browser to verify."
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Endpoint, nil)
	if err != nil {
		return "Unverified", "Invalid board address."
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "Unverified", p.Provider + " could not be reached."
	}
	defer resp.Body.Close()
	evidence := fmt.Sprintf("%s public board · HTTP %d", p.Provider, resp.StatusCode)
	if (resp.StatusCode == 404 || resp.StatusCode == 410) && p.Provider != "Ashby" {
		return "Closed", evidence + " · posting no longer published"
	}
	if resp.StatusCode != 200 {
		return "Unverified", evidence
	}
	var payload struct {
		ID    json.RawMessage `json:"id"`
		Title string          `json:"title"`
		Text  string          `json:"text"`
		Jobs  *[]struct {
			JobURL string `json:"jobUrl"`
		} `json:"jobs"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 12<<20)).Decode(&payload) != nil {
		return "Unverified", evidence + " · unexpected response"
	}
	if p.Provider == "Ashby" && payload.Jobs != nil {
		for _, jb := range *payload.Jobs {
			if publicBoard(jb.JobURL) == p {
				return "Open", evidence
			}
		}
		return "Unverified", evidence + " · absent from public list; verify direct link"
	}
	if p.Provider != "Ashby" && strings.EqualFold(strings.Trim(string(payload.ID), `"`), p.ID) && (payload.Title != "" || payload.Text != "") {
		return "Open", evidence
	}
	return "Unverified", evidence + " · requisition identity unconfirmed"
}

// --- TrackApplication & Immutable Submission Archival ---

type SubmittedFile struct {
	Name    string `json:"name"`
	Content []byte `json:"content"`
}

type SentMaterials struct {
	ResumeFile   *SubmittedFile `json:"resume_file,omitempty"`
	LetterFile   *SubmittedFile `json:"letter_file,omitempty"`
	Key          string         `json:"key,omitempty"`
	SubmittedAt  string         `json:"submitted_at,omitempty"`
	Confirmation string         `json:"confirmation,omitempty"`
	ResumeID     int64          `json:"resume_id,omitempty"`
	LetterID     int64          `json:"letter_id,omitempty"`
	Answers      string         `json:"answers,omitempty"`
}

type TrackAppIn struct {
	JobID         int64          `json:"job_id"`
	Status        string         `json:"status"`
	AppliedDate   string         `json:"applied_date,omitempty"`
	FollowUpDate  string         `json:"follow_up_date,omitempty"`
	Via           string         `json:"via,omitempty"`
	ResumeTitle   string         `json:"resume_title,omitempty"`
	Notes         string         `json:"notes,omitempty"`
	ResumeVariant string         `json:"resume_variant,omitempty"`
	Submission    *SentMaterials `json:"submission,omitempty"`
}

// TrackApplication transitions a job to Preparing or Applied, archiving any submission snapshot.
func (s *Store) TrackApplication(ctx context.Context, in TrackAppIn) (map[string]any, error) {
	if in.Status != "Preparing" && in.Status != "Applied" {
		return nil, InputError("Status must be Preparing or Applied.")
	}
	applied, follow := strings.TrimSpace(in.AppliedDate), strings.TrimSpace(in.FollowUpDate)
	if !validDate(applied) || !validDate(follow) {
		return nil, InputError("Dates must use YYYY-MM-DD.")
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var company, title string
	if err := tx.QueryRowContext(ctx, `SELECT company, title FROM jobs WHERE id=?`, in.JobID).Scan(&company, &title); err != nil {
		return nil, fmt.Errorf("job %d not found", in.JobID)
	}
	aid, err := s.ensureApplicationTx(ctx, tx, in.JobID)
	if err != nil {
		return nil, err
	}
	var old, oldApplied, oldFollow string
	if err := tx.QueryRowContext(ctx, `SELECT status, COALESCE(applied_date,''), COALESCE(follow_up_date,'') FROM applications WHERE id=?`, aid).Scan(&old, &oldApplied, &oldFollow); err != nil {
		return nil, err
	}
	status := in.Status
	if statusRank(old) > statusRank(status) {
		status = old
	}
	now := s.now()
	if in.Status == "Applied" {
		if applied == "" && in.Submission != nil && len(in.Submission.SubmittedAt) >= 10 && validDate(in.Submission.SubmittedAt[:10]) {
			applied = in.Submission.SubmittedAt[:10]
		}
		if applied == "" {
			applied = firstNonEmpty(oldApplied, now.Format(time.DateOnly))
		}
		if follow == "" {
			follow = oldFollow
		}
		if follow == "" {
			t, _ := time.Parse(time.DateOnly, applied)
			follow = t.AddDate(0, 0, 7).Format(time.DateOnly)
		}
		if statusStageKind[status] == "closed" {
			follow = oldFollow
		}
	} else {
		applied = oldApplied
		follow = firstNonEmpty(follow, oldFollow)
	}

	stamp := now.Format("2006-01-02T15:04")
	if _, err := tx.ExecContext(ctx, `UPDATE applications SET status=?, applied_date=?, follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, nullIfEmpty(applied), nullIfEmpty(follow), aid); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status=?, applied_date=?, follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, nullIfEmpty(applied), nullIfEmpty(follow), in.JobID); err != nil {
		return nil, err
	}
	variant := NormalizeVariant(in.ResumeVariant)
	if variant != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE applications SET resume_variant=? WHERE id=?`, variant, aid); err != nil {
			return nil, err
		}
	}
	if status != old {
		_, _ = tx.ExecContext(ctx, `INSERT INTO application_events(application_id, occurred_at, kind, detail) VALUES(?,?,?,?)`, aid, stamp, "Status changed", old+" → "+status)
	}
	if in.Status == "Applied" && (statusRank(old) < rankApplied || in.Submission != nil) {
		mat := SentMaterials{Confirmation: in.Notes}
		if in.Submission != nil {
			mat = *in.Submission
		}
		if err := archiveSubmissionTx(ctx, tx, in.JobID, mat, applied, in.ResumeTitle); err != nil {
			return nil, err
		}
	}
	if in.Status == "Applied" && statusRank(old) < rankApplied {
		parts := []string{"Application submitted"}
		if v := strings.TrimSpace(in.Via); v != "" {
			parts[0] += " via " + v
		}
		if v := strings.TrimSpace(in.ResumeTitle); v != "" {
			parts = append(parts, "Résumé version: "+v)
		}
		if variant != "" {
			parts = append(parts, "Variant: "+variant)
		}
		if v := strings.TrimSpace(in.Notes); v != "" {
			parts = append(parts, v)
		}
		_, _ = tx.ExecContext(ctx, `INSERT INTO communications(occurred_at, channel, direction, contact, notes, application_id) VALUES(?,?,?,?,?,?)`,
			stamp, "Application", "Sent", company, strings.Join(parts, ". ")+".", aid)
	} else if v := strings.TrimSpace(in.Notes); v != "" {
		_, _ = tx.ExecContext(ctx, `INSERT INTO communications(occurred_at, channel, direction, contact, notes, application_id) VALUES(?,?,?,?,?,?)`,
			stamp, "Note", "", company, v, aid)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{
		"job_id":         in.JobID,
		"job":            title + " at " + company,
		"status":         status,
		"applied_date":   applied,
		"follow_up_date": follow,
		"view":           fmt.Sprintf("/jobs/%d", in.JobID),
	}, nil
}

func archiveSubmissionTx(ctx context.Context, tx *sql.Tx, jobID int64, s SentMaterials, applied, resumeTitle string) error {
	key := firstNonEmpty(s.Key, "initial")
	when := firstNonEmpty(s.SubmittedAt, applied)
	if _, _, ok := parseWhen(when); !ok {
		return InputError("Enter a valid submission date or timestamp.")
	}
	payload, _ := json.Marshal(struct {
		M SentMaterials
		W string
		T string
	}{s, when, resumeTitle})
	sig := fmt.Sprintf("%x", sha256.Sum256(payload))
	var prev string
	err := tx.QueryRowContext(ctx, `SELECT input_hash FROM submission_history WHERE job_id=? AND submission_key=?`, jobID, key).Scan(&prev)
	if err == nil {
		if prev != sig {
			return InputError("This submission key already has a frozen snapshot. Use a distinct key for a separate submission.")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	doc := func(id int64, kind string) (string, string, error) {
		if id == 0 {
			return "", "", nil
		}
		var name, content string
		err := tx.QueryRowContext(ctx, `SELECT d.title, d.content FROM application_documents d JOIN applications a ON a.id=d.application_id WHERE a.job_id=? AND d.id=? AND d.kind=?`, jobID, id, kind).Scan(&name, &content)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", InputError("Selected document does not match this job or kind.")
		}
		return name, content, err
	}
	rn, rt, err := doc(s.ResumeID, "Resume")
	if err != nil {
		return err
	}
	ln, lt, err := doc(s.LetterID, "Cover letter")
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO submission_history(job_id, submission_key, submitted_at, confirmation, resume_name, resume_text, letter_name, letter_text, answers, input_hash)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, jobID, key, when, s.Confirmation, firstNonEmpty(rn, resumeTitle), rt, ln, lt, s.Answers, sig)
	if err != nil {
		return err
	}
	subID, _ := res.LastInsertId()
	for kind, file := range map[string]*SubmittedFile{"resume": s.ResumeFile, "letter": s.LetterFile} {
		if file == nil {
			continue
		}
		name := path.Base(strings.ReplaceAll(file.Name, "\\", "/"))
		if name == "." || name == "/" || len(file.Content) == 0 || len(file.Content) > 5<<20 {
			return InputError("Attachment must be named, non-empty, and at most 5 MiB.")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO submitted_files(submission_id, kind, filename, content) VALUES(?,?,?,?)`, subID, kind, name, file.Content); err != nil {
			return err
		}
	}
	return nil
}

// --- Employer Mail Import ---

type EmployerMailIn struct {
	MessageID string `json:"message_id"`
	Company   string `json:"company"`
	Role      string `json:"role"`
	JobID     int64  `json:"job_id,omitempty"`
	Received  string `json:"received"`
	Kind      string `json:"kind"`
	Summary   string `json:"summary,omitempty"`
	FollowUp  string `json:"follow_up,omitempty"`
	Window    int    `json:"window,omitempty"`
	Unit      string `json:"unit,omitempty"`
}

type MailResult struct {
	JobID     int64  `json:"job_id"`
	Duplicate bool   `json:"already_imported"`
	FollowUp  string `json:"message_follow_up,omitempty"`
}

func (s *Store) ImportEmployerMail(ctx context.Context, in EmployerMailIn) (MailResult, error) {
	var out MailResult
	stages := map[string]string{"Receipt": "Applied", "Recruiter reply": "Screening", "Interview": "Interviewing", "Rejection": "Rejected"}
	target := stages[in.Kind]
	if target == "" || strings.TrimSpace(in.MessageID) == "" || strings.TrimSpace(in.Company) == "" || strings.TrimSpace(in.Role) == "" {
		return out, InputError("Supply message_id, company, role, and kind (Receipt, Recruiter reply, Interview, or Rejection).")
	}
	date, err := time.Parse(time.DateOnly, in.Received)
	if err != nil {
		return out, InputError("Received date must use YYYY-MM-DD.")
	}
	due := strings.TrimSpace(in.FollowUp)
	if in.Window > 0 {
		switch in.Unit {
		case "days":
			due = date.AddDate(0, 0, in.Window).Format(time.DateOnly)
		case "weeks":
			due = date.AddDate(0, 0, 7*in.Window).Format(time.DateOnly)
		case "business days":
			d := date
			for rem := in.Window; rem > 0; {
				d = d.AddDate(0, 0, 1)
				if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
					rem--
				}
			}
			due = d.Format(time.DateOnly)
		default:
			return out, InputError("Choose days, business days, or weeks.")
		}
	}
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var matches int
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(id),0) FROM jobs WHERE lower(trim(company))=lower(?) AND lower(trim(title))=lower(?) AND (?=0 OR id=?)`,
		strings.TrimSpace(in.Company), strings.TrimSpace(in.Role), in.JobID, in.JobID).Scan(&matches, &out.JobID); err != nil {
		return out, err
	}
	if matches != 1 {
		return out, InputError("No unique employer and role match; specify job_id for duplicate titles.")
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(in.MessageID))))
	res, err := tx.ExecContext(ctx, `INSERT INTO employer_messages(message_key, job_id, received, kind, follow_up) VALUES(?,?,?,?,?) ON CONFLICT(message_key) DO NOTHING`, key, out.JobID, in.Received, in.Kind, due)
	if err != nil {
		return out, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		out.Duplicate = true
		return out, nil
	}
	aid, err := s.ensureApplicationTx(ctx, tx, out.JobID)
	if err != nil {
		return out, err
	}
	var old, follow string
	_ = tx.QueryRowContext(ctx, `SELECT status, COALESCE(follow_up_date,'') FROM applications WHERE id=?`, aid).Scan(&old, &follow)
	status := old
	if statusStageKind[old] != "closed" && statusRank(target) > statusRank(old) {
		status = target
	}
	if due != "" && statusStageKind[status] != "closed" {
		follow = due
	}
	if statusStageKind[status] == "closed" {
		follow = ""
	}
	_, _ = tx.ExecContext(ctx, `UPDATE applications SET status=?, follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, nullIfEmpty(follow), aid)
	_, _ = tx.ExecContext(ctx, `UPDATE jobs SET status=?, follow_up_date=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, nullIfEmpty(follow), out.JobID)
	if status != old {
		_, _ = tx.ExecContext(ctx, `INSERT INTO application_events(application_id, occurred_at, kind, detail) VALUES(?,?,'Status changed',?)`, aid, in.Received, old+" → "+status)
	}
	note := in.Kind
	if sum := strings.TrimSpace(in.Summary); sum != "" {
		note += " · " + sum
	}
	if due != "" {
		note += " · Response expected by " + due
	}
	_, _ = tx.ExecContext(ctx, `INSERT INTO communications(application_id, occurred_at, channel, direction, contact, notes) VALUES(?,?,'Email','Received',?,?)`, aid, in.Received, in.Company, note)
	out.FollowUp = due
	return out, tx.Commit()
}

// --- Interview Prep Builder ---

var interviewQuestionBank = map[string][]string{
	"Coding": {
		"Choose a data structure for a core task in this posting. What trade-offs does it introduce?",
		"Walk through your solution, then test empty, invalid, and high-volume inputs.",
		"How would you measure runtime and memory, and what would you optimize first?",
	},
	"System design": {
		"Pick a system this role would own. What users, constraints, and scale would you clarify?",
		"Sketch the main interfaces and storage choices. Where would failures show up first?",
		"How would you observe, deploy, and recover the system while serving traffic?",
	},
	"Behavioral": {
		"Which of your examples best demonstrates a key responsibility in this posting? Use STAR (Situation, Task, Action, Result).",
		"Describe a difficult trade-off or technical disagreement. What did you personally do?",
		"When did feedback change your approach, and what happened afterward?",
	},
	"Recruiter screen": {
		"How does your recent work connect to the employer's main requirement?",
		"What do you need to clarify about level, team, location, or the interview loop?",
		"Which question will help you decide whether to continue?",
	},
}

func prepRoundFor(kind string) string {
	k := strings.ToLower(kind)
	switch {
	case strings.Contains(k, "design") || strings.Contains(k, "architecture"):
		return "System design"
	case strings.Contains(k, "cod") || strings.Contains(k, "technical") || strings.Contains(k, "algorithm"):
		return "Coding"
	case strings.Contains(k, "behavior") || strings.Contains(k, "manager"):
		return "Behavioral"
	default:
		return "Recruiter screen"
	}
}

func prepTerms(s string) map[string]bool {
	stop := " the and for with from that their your this will team work experience role requirements responsibilities including using have skills engineer engineering software "
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '+' && r != '#' }) {
		if len(w) >= 2 && !strings.Contains(stop, " "+w+" ") {
			out[w] = true
		}
	}
	return out
}

func (s *Store) buildInterviewPrep(ctx context.Context, j Job, interviews []Interview, reqs []JobRequirement, round string) InterviewPrep {
	scheduled := ""
	kind := ""
	if len(interviews) > 0 {
		kind = interviews[0].Kind
		scheduled = interviews[0].ScheduledAt
	}
	if round == "" {
		round = prepRoundFor(kind)
	}
	qs := append([]string(nil), interviewQuestionBank[round]...)
	if len(qs) == 0 {
		round = "Recruiter screen"
		qs = append([]string(nil), interviewQuestionBank[round]...)
	}
	topSkill := ""
	for _, r := range reqs {
		if r.Required {
			topSkill = r.Name
			break
		}
	}
	if topSkill != "" {
		prompts := map[string]string{
			"Coding":           "How would you implement and test a small feature using %s?",
			"System design":    "Where would %s fit in your design, and what happens if it becomes a bottleneck?",
			"Behavioral":       "What real example can you share of a decision involving %s?",
			"Recruiter screen": "How would you explain your hands-on experience with %s to a recruiter?",
		}
		qs = append([]string{fmt.Sprintf(prompts[round], topSkill)}, qs...)
	}

	// Match profile experience/project bullets to posting keywords
	terms := prepTerms(strings.Join([]string{j.Title, j.SkillsRequired, j.Responsibilities, topSkill}, " "))
	var examples []PrepExample
	rows, err := s.conn().QueryContext(ctx, `SELECT id, title, org, bullets FROM profile_entries WHERE section IN ('experience','project') AND bullets != '' ORDER BY position, id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var eid int64
			var title, org, bullets string
			if rows.Scan(&eid, &title, &org, &bullets) != nil {
				continue
			}
			src := strings.Trim(strings.Join([]string{title, org}, " · "), " ·")
			for _, line := range splitLines(bullets) {
				sc := 0
				for w := range prepTerms(line) {
					if terms[w] {
						sc++
					}
				}
				if sc > 0 {
					examples = append(examples, PrepExample{EntryID: eid, Source: src, Bullet: line, Score: sc})
				}
			}
		}
		_ = rows.Err()
	}
	sort.SliceStable(examples, func(i, j int) bool { return examples[i].Score > examples[j].Score })
	var best []PrepExample
	seen := map[string]bool{}
	for _, ex := range examples {
		if !seen[ex.Bullet] {
			seen[ex.Bullet] = true
			best = append(best, ex)
			if len(best) == 5 {
				break
			}
		}
	}
	return InterviewPrep{Round: round, Scheduled: scheduled, Questions: qs, Examples: best}
}

// ListReadiness returns unsubmitted jobs with any browser/screening blockers.
func (s *Store) ListReadiness(ctx context.Context) ([]map[string]any, error) {
	dups, _ := s.duplicateForms(ctx)
	queue, _, err := s.TriageQueue(ctx, "", "", 0)
	if err != nil {
		return nil, err
	}
	today := s.todayISO()
	out := make([]map[string]any, 0, len(queue))
	for _, j := range queue {
		var formURL, action string
		_ = s.conn().QueryRowContext(ctx, `SELECT form_url, action FROM form_progress WHERE job_id=?`, j.ID).Scan(&formURL, &action)
		var unanswered int
		_ = s.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM job_questions l JOIN screening_questions q ON q.id=l.question_id WHERE l.job_id=? AND q.answer=''`, j.ID).Scan(&unanswered)
		state := "Ready"
		var reasons []string
		if strings.Contains(strings.ToLower(j.PostingStatus), "closed") {
			reasons = append(reasons, "Posting closed")
		}
		if j.Deadline != "" && validDate(j.Deadline) && j.Deadline < today {
			reasons = append(reasons, "Deadline passed")
		}
		if j.NeedsCheck {
			reasons = append(reasons, "Verify posting in browser")
		}
		if len(dups[j.ID]) > 0 {
			reasons = append(reasons, fmt.Sprintf("Shared posting with job %v", dups[j.ID]))
		}
		if action != "" {
			reasons = append(reasons, action)
		}
		if len(reasons) > 0 {
			state = "Needs browser action"
		}
		if unanswered > 0 {
			state = "Needs answer"
			reasons = append(reasons, fmt.Sprintf("%d unanswered screening question(s)", unanswered))
		}
		out = append(out, map[string]any{
			"id":      j.ID,
			"company": j.Company,
			"title":   j.Title,
			"form":    firstNonEmpty(formURL, j.URL),
			"state":   state,
			"reason":  strings.Join(reasons, " · "),
		})
	}
	return out, nil
}
