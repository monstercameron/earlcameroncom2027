//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/jobs"
)

// UseJobs connects the in-process Job Search OS store to Glimmer so chat can
// passively answer questions about leads, follow-ups, profile gaps, and résumés.
func (c *Chat) UseJobs(s *jobs.Store) {
	c.Jobs = s
}

func (t *toolSet) jobsOn() bool {
	return t.c != nil && t.c.Jobs != nil && t.on("jobs") && !t.conv.Temporary
}

func (t *toolSet) jobsDefs(add func(name, about, params string)) {
	if !t.jobsOn() {
		return
	}
	add("jobs_summary", "Summarize the owner's Job Search OS pipeline: total leads, active stages, overdue follow-ups, due this week, and upcoming interviews. Link relevant jobs as /jobs/<id>.",
		`{"type":"object","properties":{}}`)
	add("jobs_search", "Search and filter saved jobs in Job Search OS by text, stage, priority, work arrangement, follow-up due state, or minimum match score.",
		`{"type":"object","properties":{"query":{"type":"string"},"stage":{"type":"string","enum":["leads","preparing","applied","screening","interviewing","closed"]},"priority":{"type":"string","enum":["High","Medium","Low"]},"work_arrangement":{"type":"string","enum":["remote","hybrid","office"]},"follow_up":{"type":"string","enum":["overdue","week"]},"min_score":{"type":"integer"},"limit":{"type":"integer"}}}`)
	add("jobs_get", "Read full stored details for one job by ID: 5-part score, skills, application status, interviews, communications, documents, and company dossier.",
		`{"type":"object","properties":{"job_id":{"type":"integer"}},"required":["job_id"]}`)
	add("jobs_followups", "List active applications with overdue follow-ups, follow-ups due this week, or upcoming interviews.",
		`{"type":"object","properties":{}}`)
	add("jobs_profile_gaps", "Return Job Search OS market insights and skills most frequently asked for by saved postings that are missing or partial in the owner's profile.",
		`{"type":"object","properties":{}}`)
	add("jobs_compare_resume", "Run the ATS rule audit and job skill comparison against a job's tailored résumé (or the base résumé).",
		`{"type":"object","properties":{"job_id":{"type":"integer"}},"required":["job_id"]}`)
	add("jobs_today", "List what the owner's job search needs today, most pressing first: interviews to arrange or attend, closing deadlines, and follow-ups or employer replies that are due.",
		`{"type":"object","properties":{}}`)
	add("jobs_workflow_readiness", "Show which leads that aren't applied to yet are ready to send, need answers to screening questions, or are blocked, with the reasons, and which jobs share one application form.",
		`{"type":"object","properties":{}}`)
	add("jobs_screening_questions", "Read the reusable screening questions employers asked across jobs, with the owner's saved answers. Unanswered ones come first.",
		`{"type":"object","properties":{}}`)
	add("jobs_employer_messages", "List recent employer emails recorded in the job tracker: date, kind, job, and any promised reply date. The tracker keeps no message text.",
		`{"type":"object","properties":{"kind":{"type":"string","enum":["Receipt","Recruiter reply","Interview","Rejection"]},"limit":{"type":"integer"}}}`)
	add("jobs_outcomes", "Compare reply and interview rates of sent applications by lead source, role type and fit score. Say so when a group is too small to mean much.",
		`{"type":"object","properties":{}}`)
	add("jobs_update", "Update a job's stage/status, follow-up date, next action, or log a communication/interview note in Job Search OS when the owner asks.",
		`{"type":"object","properties":{"job_id":{"type":"integer"},"status":{"type":"string","enum":["Research","Interested","Preparing","Applied","Screening","Interviewing","Offer","Accepted","Rejected","Withdrawn","Closed"]},"follow_up_date":{"type":"string","description":"YYYY-MM-DD, or none to clear it"},"next_action":{"type":"string","description":"What to do next, or none to clear it"},"log_note":{"type":"string","description":"Optional communication note to append"}},"required":["job_id"]}`)
}

func jobsToolLabel(name string, s func(string) string) string {
	switch name {
	case "jobs_summary":
		return "Checked your job pipeline"
	case "jobs_search":
		if q := s("query"); q != "" {
			return "Searched jobs for “" + q + "”"
		}
		return "Searched your job pipeline"
	case "jobs_get":
		return "Read a job record"
	case "jobs_followups":
		return "Checked overdue follow-ups and interviews"
	case "jobs_profile_gaps":
		return "Reviewed skill gaps and job market insights"
	case "jobs_compare_resume":
		return "Audited résumé fit against a job"
	case "jobs_today":
		return "Checked what your job search needs today"
	case "jobs_workflow_readiness":
		return "Checked which applications are ready to send"
	case "jobs_screening_questions":
		return "Read your screening questions"
	case "jobs_employer_messages":
		return "Checked messages from employers"
	case "jobs_outcomes":
		return "Compared how applications turned out"
	case "jobs_update":
		return "Updated your job tracker"
	}
	return ""
}

// jobsClip shortens a long text and says so.
func jobsClip(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	return string(r[:most]) + "… [cut; the job's page has all of it]"
}

func (t *toolSet) jobsCall(ctx context.Context, call *Call, args map[string]any) (bool, error) {
	if !strings.HasPrefix(call.Name, "jobs_") {
		return false, nil
	}
	if !t.jobsOn() {
		return true, errors.New("job search tools are not available in this chat")
	}
	store := t.c.Jobs
	if l := jobsToolLabel(call.Name, func(k string) string { v, _ := args[k].(string); return v }); l != "" {
		call.Label = l
	}
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	num := func(k string) int64 {
		switch v := args[k].(type) {
		case float64:
			return int64(v)
		case int:
			return int64(v)
		case int64:
			return v
		}
		return 0
	}
	writeJSON := func(v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		call.Result = "Job Search OS data (private owner tracker; link jobs as /jobs/<id>):\n" + string(b)
		return nil
	}

	switch call.Name {
	case "jobs_summary":
		st, err := store.HubStats(ctx)
		if err != nil {
			return true, err
		}
		return true, writeJSON(st)

	case "jobs_search":
		lim := int(num("limit"))
		if lim <= 0 || lim > 30 {
			lim = 15
		}
		res, err := store.QueryJobs(ctx, jobs.FilterQuery{
			Q:               str("query"),
			Stage:           str("stage"),
			Priority:        str("priority"),
			WorkArrangement: str("work_arrangement"),
			FollowUp:        str("follow_up"),
			MinScore:        int(num("min_score")),
			Sort:            "score",
			Direction:       "desc",
			Page:            1,
			PageSize:        lim,
		})
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{"total": res.Total, "shown": len(res.Jobs), "jobs": jobs.BriefJobs(res.Jobs)})

	case "jobs_get":
		id := num("job_id")
		d, err := store.GetJobDetail(ctx, id)
		if err != nil {
			return true, err
		}
		// Keep response compact by omitting full base résumé text unless needed
		d.BaseResume = ""
		// Only the newest drafts matter to an answer, and a pasted posting can be
		// longer than everything else in the chat.
		d.Documents = d.Documents[:min(len(d.Documents), 4)]
		for i := range d.Documents {
			d.Documents[i].Content = jobsClip(d.Documents[i].Content, 12000)
		}
		for _, text := range []*string{&d.Job.Notes, &d.Job.FitNotes, &d.Job.SkillsRequired, &d.Job.SkillsPreferred, &d.Job.Responsibilities, &d.Job.Benefits, &d.Job.GapsQuestions} {
			*text = jobsClip(*text, 6000)
		}
		return true, writeJSON(d)

	case "jobs_followups":
		overdue, err := store.QueryJobs(ctx, jobs.FilterQuery{FollowUp: "overdue", Sort: "followup", Direction: "asc", Page: 1, PageSize: 25})
		if err != nil {
			return true, err
		}
		week, err := store.QueryJobs(ctx, jobs.FilterQuery{FollowUp: "week", Sort: "followup", Direction: "asc", Page: 1, PageSize: 25})
		if err != nil {
			return true, err
		}
		interviews, err := store.QueryJobs(ctx, jobs.FilterQuery{Stage: jobs.StageInterviewing, Sort: "updated", Direction: "desc", Page: 1, PageSize: 15})
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{
			"overdue_count":       overdue.Total,
			"overdue":             jobs.BriefJobs(overdue.Jobs),
			"due_this_week_count": week.Total,
			"due_this_week":       jobs.BriefJobs(week.Jobs),
			"interviewing_stage":  jobs.BriefJobs(interviews.Jobs),
		})

	case "jobs_profile_gaps":
		rep, err := store.ComputeAnalytics(ctx)
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{
			"total_leads":    rep.TotalLeads,
			"applied":        rep.AppliedCount,
			"heard_back":     rep.HeardBackCount,
			"response_rate":  fmt.Sprintf("%.1f%%", rep.ResponseRate),
			"profile_gaps":   rep.ProfileGaps,
			"top_skill_asks": rep.TopRequirements,
		})

	case "jobs_compare_resume":
		id := num("job_id")
		d, err := store.GetJobDetail(ctx, id)
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{
			"job_id":  d.Job.ID,
			"company": d.Job.Company,
			"title":   d.Job.Title,
			"check":   d.ResumeCheck,
		})

	case "jobs_today":
		items, err := store.ListTodayActions(ctx, false)
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{"open": len(items), "items": items[:min(len(items), 60)]})

	case "jobs_workflow_readiness":
		rep, err := store.ReadinessQueue(ctx)
		if err != nil {
			return true, err
		}
		// The best matches of each state; the counts tell of the rest.
		top := rep.Top(15)
		return true, writeJSON(map[string]any{
			"total":                 rep.Total,
			"ready_count":           rep.Counts.Ready,
			"ready":                 top.Ready,
			"needs_answers_count":   rep.Counts.NeedsAnswers,
			"needs_answers":         top.NeedsAnswers,
			"blocked_count":         rep.Counts.Blocked,
			"blocked":               top.Blocked,
			"duplicate_forms_count": rep.Counts.DuplicateForms,
			"duplicate_forms":       top.DuplicateForms,
		})

	case "jobs_screening_questions":
		bank, err := store.ListScreeningQuestions(ctx)
		if err != nil {
			return true, err
		}
		type question struct {
			Prompt string   `json:"prompt"`
			Answer string   `json:"answer,omitempty"`
			For    string   `json:"for"`
			Count  int      `json:"jobCount"`
			Jobs   []string `json:"askedBy,omitempty"` // a few of them
		}
		unanswered, answered := []question{}, []question{}
		for _, b := range bank {
			q := question{Prompt: b.Prompt, Answer: b.Answer, For: b.Scope, Count: b.JobCount}
			if q.For == "" {
				q.For = "any employer"
			}
			for _, j := range b.LinkedJobs[:min(len(b.LinkedJobs), 5)] {
				q.Jobs = append(q.Jobs, fmt.Sprintf("%s, %s (/jobs/%d)", j.Company, j.Title, j.JobID))
			}
			if strings.TrimSpace(b.Answer) == "" {
				unanswered = append(unanswered, q)
			} else {
				answered = append(answered, q)
			}
		}
		return true, writeJSON(map[string]any{
			"unanswered_count": len(unanswered), "unanswered": unanswered[:min(len(unanswered), 40)],
			"answered_count": len(answered), "answered": answered[:min(len(answered), 40)],
		})

	case "jobs_employer_messages":
		lim := int(num("limit"))
		if lim <= 0 || lim > 50 {
			lim = 20
		}
		list, err := store.ListEmployerMessages(ctx, str("kind"), lim)
		if err != nil {
			return true, err
		}
		type message struct {
			JobID    int64  `json:"jobId"`
			Company  string `json:"company"`
			Title    string `json:"title"`
			Status   string `json:"status"`
			Received string `json:"received"`
			Kind     string `json:"kind"`
			ReplyBy  string `json:"replyExpectedBy,omitempty"`
		}
		out := make([]message, 0, len(list))
		for _, m := range list {
			out = append(out, message{m.JobID, m.Company, m.Title, m.Status, m.Received, m.Kind, m.FollowUp})
		}
		return true, writeJSON(map[string]any{"shown": len(out), "messages": out})

	case "jobs_outcomes":
		rep, err := store.ComputeAnalytics(ctx)
		if err != nil {
			return true, err
		}
		return true, writeJSON(map[string]any{"rates_are": "percent of sent", "groups": rep.OutcomeGroups})

	case "jobs_update":
		id := num("job_id")
		if id < 1 {
			return true, errors.New("job_id is required")
		}
		in := jobs.UpdateAppIn{JobID: id}
		if st := str("status"); st != "" {
			in.Status = &st
		}
		// A model sends "" for what it doesn't mean to change, so clearing has a
		// word of its own.
		opt := func(k string) *string {
			v := str(k)
			if v == "" {
				return nil
			}
			if strings.EqualFold(v, "none") {
				v = ""
			}
			return &v
		}
		in.FollowUpDate, in.NextAction = opt("follow_up_date"), opt("next_action")
		if in.Status != nil || in.FollowUpDate != nil || in.NextAction != nil {
			if err := store.UpdateApplication(ctx, in); err != nil {
				return true, err
			}
		}
		if note := str("log_note"); note != "" {
			if _, err := store.SaveCommunication(ctx, id, 0, "", "Note", "", "", note); err != nil {
				return true, err
			}
		}
		return true, writeJSON(map[string]any{"updated": true, "job_id": id, "url": fmt.Sprintf("/jobs/%d", id)})
	}
	return false, nil
}
