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
	add("jobs_update", "Update a job's stage/status, follow-up date, next action, or log a communication/interview note in Job Search OS when the owner asks.",
		`{"type":"object","properties":{"job_id":{"type":"integer"},"status":{"type":"string","enum":["Research","Interested","Preparing","Applied","Screening","Interviewing","Offer","Accepted","Rejected","Withdrawn","Closed"]},"follow_up_date":{"type":"string","description":"YYYY-MM-DD"},"next_action":{"type":"string"},"log_note":{"type":"string","description":"Optional communication note to append"}},"required":["job_id"]}`)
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
	case "jobs_update":
		return "Updated your job tracker"
	}
	return ""
}

func (t *toolSet) jobsCall(ctx context.Context, call *Call, args map[string]any) (bool, error) {
	if !strings.HasPrefix(call.Name, "jobs_") {
		return false, nil
	}
	if !t.jobsOn() {
		return true, errors.New("job search tools are not available in this chat")
	}
	store := t.c.Jobs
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
		type item struct {
			ID       int64  `json:"id"`
			Company  string `json:"company"`
			Title    string `json:"title"`
			Status   string `json:"status"`
			Score    int    `json:"score"`
			Salary   string `json:"salary,omitempty"`
			Location string `json:"location,omitempty"`
			FollowUp string `json:"followUp,omitempty"`
			Next     string `json:"nextAction,omitempty"`
		}
		out := make([]item, 0, len(res.Jobs))
		for _, j := range res.Jobs {
			out = append(out, item{
				ID: j.ID, Company: j.Company, Title: j.Title, Status: j.Status,
				Score: j.Score, Salary: j.SalaryDisplay, Location: j.Location,
				FollowUp: j.FollowUpDate, Next: j.NextAction,
			})
		}
		return true, writeJSON(map[string]any{"total": res.Total, "shown": len(out), "jobs": out})

	case "jobs_get":
		id := num("job_id")
		d, err := store.GetJobDetail(ctx, id)
		if err != nil {
			return true, err
		}
		// Keep response compact by omitting full base résumé text unless needed
		d.BaseResume = ""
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
			"overdue_count":      overdue.Total,
			"overdue":            overdue.Jobs,
			"due_this_week":      week.Jobs,
			"interviewing_stage": interviews.Jobs,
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

	case "jobs_update":
		id := num("job_id")
		if id < 1 {
			return true, errors.New("job_id is required")
		}
		in := jobs.UpdateAppIn{JobID: id}
		if st := str("status"); st != "" {
			in.Status = &st
		}
		if fu := str("follow_up_date"); fu != "" {
			in.FollowUpDate = &fu
		}
		if na := str("next_action"); na != "" {
			in.NextAction = &na
		}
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
