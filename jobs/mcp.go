//go:build !js || !wasm

package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

type mcpTokenCtxKey struct{}

func withTokenPrefix(ctx context.Context, prefix string) context.Context {
	return context.WithValue(ctx, mcpTokenCtxKey{}, prefix)
}

func tokenPrefixFrom(ctx context.Context) string {
	if v, ok := ctx.Value(mcpTokenCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// MCPHandler mounts the Streamable HTTP MCP server at /jobs/mcp, gated by
// Authorization: Bearer <token> verified via blogStore.VerifyToken(..., blog.ScopeJobsMCP)
// (or an authenticated owner browser session when isOwner returns true).
func (s *Store) MCPHandler(blogStore *blog.Store, isOwner func(*http.Request) bool) http.Handler {
	srv := s.NewMCPServer()
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(auth, "Bearer ") || strings.HasPrefix(auth, "bearer ") {
			raw := strings.TrimSpace(auth[7:])
			if blogStore == nil {
				http.Error(w, "Auth store unavailable", http.StatusServiceUnavailable)
				return
			}
			info, ok, err := blogStore.VerifyToken(r.Context(), raw, blog.ScopeJobsMCP)
			if err != nil {
				http.Error(w, "Token verification error", http.StatusInternalServerError)
				return
			}
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="jobs:mcp", error="invalid_token"`)
				http.Error(w, "Valid jobs:mcp bearer token required", http.StatusUnauthorized)
				return
			}
			inner.ServeHTTP(w, r.WithContext(withTokenPrefix(r.Context(), info.Prefix)))
			return
		}
		if isOwner != nil && isOwner(r) {
			inner.ServeHTTP(w, r.WithContext(withTokenPrefix(r.Context(), "session")))
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="jobs:mcp"`)
		http.Error(w, "Authorization: Bearer <jobs:mcp token> required", http.StatusUnauthorized)
	})
}

func addAuditedTool[In any, Out any](s *mcp.Server, store *Store, tool *mcp.Tool, fn func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) {
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		start := time.Now()
		res, out, err := fn(ctx, req, in)
		dur := time.Since(start)
		summary := "ok"
		if err != nil {
			summary = err.Error()
		} else if b, merr := json.Marshal(in); merr == nil && len(b) > 2 {
			summary = string(b)
		}
		store.RecordMCPCall(ctx, tokenPrefixFrom(ctx), tool.Name, err == nil, dur, summary)
		return res, out, err
	})
}

// NewMCPServer builds the full Job Search OS MCP server with all review-app tools.
func (s *Store) NewMCPServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "job-search-os",
		Version: "2.0.0",
	}, &mcp.ServerOptions{
		Instructions: "Job Search OS for one person. Use get_application_kit before tailoring a résumé, save_tailored_resume to validate/save/export PDF+DOCX+TXT, and track_application to record Preparing or Applied status. Use set_company and set_job_profile to populate structured company HQ and posting requirements. Never invent facts, never claim a degree not on the Profile, never enter X/Twitter, and let the owner submit applications themselves.",
	})

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	// 1. search_jobs
	type mcpSearchIn struct {
		Query       string `json:"query,omitempty"`
		Status      string `json:"status,omitempty"`
		Stage       string `json:"stage,omitempty"`
		Priority    string `json:"priority,omitempty"`
		Arrangement string `json:"arrangement,omitempty"`
		Industry    string `json:"industry,omitempty"`
		MinScore    int    `json:"min_score,omitempty"`
		FollowUp    string `json:"follow_up,omitempty"`
		Sort        string `json:"sort,omitempty"`
		Direction   string `json:"direction,omitempty"`
		Page        int    `json:"page,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "search_jobs",
		Annotations: readOnly,
		Description: "Search and filter saved jobs (25 per page).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSearchIn) (*mcp.CallToolResult, map[string]any, error) {
		res, err := s.QueryJobs(ctx, FilterQuery{
			Q:               in.Query,
			Status:          in.Status,
			Stage:           in.Stage,
			Priority:        in.Priority,
			WorkArrangement: in.Arrangement,
			Industry:        in.Industry,
			MinScore:        in.MinScore,
			FollowUp:        in.FollowUp,
			Sort:            in.Sort,
			Direction:       in.Direction,
			Page:            max(1, in.Page),
			PageSize:        25,
		})
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{
			"count":       res.Total,
			"page":        res.Page,
			"total_pages": res.TotalPages,
			"jobs":        res.Jobs,
		}, nil
	})

	// 2. get_job
	type mcpJobID struct {
		JobID int64 `json:"job_id"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_job",
		Annotations: readOnly,
		Description: "Read all stored job fields, application status, interviews, communications, documents, timeline, company dossier, locations, and requirements.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpJobID) (*mcp.CallToolResult, JobDetail, error) {
		if in.JobID < 1 {
			return nil, JobDetail{}, fmt.Errorf("invalid job_id")
		}
		d, err := s.GetJobDetail(ctx, in.JobID)
		return nil, d, err
	})

	// 3. create_job
	type mcpNewJob struct {
		Company         string `json:"company"`
		Title           string `json:"title"`
		URL             string `json:"url"`
		Location        string `json:"location,omitempty"`
		Category        string `json:"category,omitempty"`
		Industry        string `json:"industry,omitempty"`
		WorkArrangement string `json:"work_arrangement,omitempty"`
		EmploymentType  string `json:"employment_type,omitempty"`
		SkillsRequired  string `json:"skills_required,omitempty"`
		SkillsPreferred string `json:"skills_preferred,omitempty"`
		Notes           string `json:"notes,omitempty"`
		Source          string `json:"source,omitempty"`
		PostingStatus   string `json:"posting_status,omitempty"`
		FitNotes        string `json:"fit_notes,omitempty"`
		GapsQuestions   string `json:"gaps_questions,omitempty"`
		PostingDate     string `json:"posting_date,omitempty"`
		Priority        string `json:"priority,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "create_job",
		Description: "Save a new job lead with its actual HTTP(S) posting URL. Rejects duplicate URLs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpNewJob) (*mcp.CallToolResult, map[string]any, error) {
		id, err := s.CreateJob(ctx, CreateJobIn{
			Company: in.Company, Title: in.Title, URL: in.URL, Location: in.Location,
			Category: in.Category, Industry: in.Industry, WorkArrangement: in.WorkArrangement,
			EmploymentType: in.EmploymentType, SkillsRequired: in.SkillsRequired,
			SkillsPreferred: in.SkillsPreferred, Notes: in.Notes, Source: in.Source,
			PostingStatus: in.PostingStatus, FitNotes: in.FitNotes, GapsQuestions: in.GapsQuestions,
			PostingDate: in.PostingDate, Priority: in.Priority,
		})
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"job_id": id, "created": true}, nil
	})

	// 4. update_job
	type mcpUpdateJob struct {
		JobID  int64          `json:"job_id"`
		Fields map[string]any `json:"fields"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "update_job",
		Description: "Update explicitly supplied job fields (scores, salary, skills, notes, priority, etc.). Omitted fields are preserved.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpUpdateJob) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.UpdateJob(ctx, in.JobID, in.Fields); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "kind": "job"}, nil
	})

	// 5. list_applications
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_applications",
		Annotations: readOnly,
		Description: "List tracked applications with statuses, feelings, variants, and follow-up dates.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		rows, err := s.conn().QueryContext(ctx, `SELECT j.id, j.company, j.title, a.status, COALESCE(a.applied_date,''), COALESCE(a.follow_up_date,''), COALESCE(a.feeling,''), COALESCE(a.resume_variant,''), COALESCE(a.notes,'')
			FROM applications a JOIN jobs j ON j.id=a.job_id
			ORDER BY CASE WHEN a.follow_up_date IS NULL OR a.follow_up_date='' THEN 1 ELSE 0 END, a.follow_up_date, j.company`)
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		var apps []map[string]any
		for rows.Next() {
			var jid int64
			var comp, title, st, ap, fu, fl, rv, notes string
			if rows.Scan(&jid, &comp, &title, &st, &ap, &fu, &fl, &rv, &notes) == nil {
				apps = append(apps, map[string]any{
					"job_id": jid, "company": comp, "title": title, "status": st,
					"applied_date": ap, "follow_up_date": fu, "feeling": fl, "resume_variant": rv, "notes": notes,
				})
			}
		}
		return nil, map[string]any{"applications": apps}, rows.Err()
	})

	// 6. update_application
	type mcpAppIn struct {
		JobID         int64   `json:"job_id"`
		Status        *string `json:"status,omitempty"`
		AppliedDate   *string `json:"applied_date,omitempty"`
		FollowUpDate  *string `json:"follow_up_date,omitempty"`
		Contact       *string `json:"contact,omitempty"`
		Notes         *string `json:"notes,omitempty"`
		Feeling       *string `json:"feeling,omitempty"`
		FeelingNotes  *string `json:"feeling_notes,omitempty"`
		ResumeVariant *string `json:"resume_variant,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "update_application",
		Description: "Create or update application status, dates, contact, notes, feeling, and resume_variant.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpAppIn) (*mcp.CallToolResult, map[string]any, error) {
		err := s.UpdateApplication(ctx, UpdateAppIn{
			JobID: in.JobID, Status: in.Status, AppliedDate: in.AppliedDate, FollowUpDate: in.FollowUpDate,
			Contact: in.Contact, Notes: in.Notes, Feeling: in.Feeling, FeelingNotes: in.FeelingNotes,
			ResumeVariant: in.ResumeVariant,
		})
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "kind": "application"}, nil
	})

	// 7. save_interview
	type mcpInterviewIn struct {
		JobID    int64   `json:"job_id"`
		RecordID int64   `json:"record_id,omitempty"`
		When     *string `json:"when,omitempty"`
		Type     *string `json:"type,omitempty"`
		Person   *string `json:"person,omitempty"`
		Outcome  *string `json:"outcome,omitempty"`
		Notes    *string `json:"notes,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_interview",
		Description: "Log or edit an interview (local date-time YYYY-MM-DDTHH:MM).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpInterviewIn) (*mcp.CallToolResult, map[string]any, error) {
		var w, t, p, o, n string
		if in.RecordID > 0 {
			_ = s.conn().QueryRowContext(ctx, `SELECT COALESCE(scheduled_at,''), COALESCE(kind,''), COALESCE(interviewer,''), COALESCE(outcome,''), COALESCE(notes,'') FROM interviews WHERE id=?`, in.RecordID).Scan(&w, &t, &p, &o, &n)
		}
		if in.When != nil {
			w = *in.When
		}
		if in.Type != nil {
			t = *in.Type
		}
		if in.Person != nil {
			p = *in.Person
		}
		if in.Outcome != nil {
			o = *in.Outcome
		}
		if in.Notes != nil {
			n = *in.Notes
		}
		id, err := s.SaveInterview(ctx, in.JobID, in.RecordID, w, t, p, o, n)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "record_id": id, "kind": "interview"}, nil
	})

	// 8. save_communication
	type mcpCommIn struct {
		JobID     int64   `json:"job_id"`
		RecordID  int64   `json:"record_id,omitempty"`
		When      *string `json:"when,omitempty"`
		Channel   *string `json:"channel,omitempty"`
		Direction *string `json:"direction,omitempty"`
		Person    *string `json:"person,omitempty"`
		Notes     *string `json:"notes,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_communication",
		Description: "Log or edit a communication note (never sends email or messages).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpCommIn) (*mcp.CallToolResult, map[string]any, error) {
		var w, ch, dir, p, n string
		if in.RecordID > 0 {
			_ = s.conn().QueryRowContext(ctx, `SELECT COALESCE(occurred_at,''), COALESCE(channel,''), COALESCE(direction,''), COALESCE(contact,''), COALESCE(notes,'') FROM communications WHERE id=?`, in.RecordID).Scan(&w, &ch, &dir, &p, &n)
		}
		if in.When != nil {
			w = *in.When
		}
		if in.Channel != nil {
			ch = *in.Channel
		}
		if in.Direction != nil {
			dir = *in.Direction
		}
		if in.Person != nil {
			p = *in.Person
		}
		if in.Notes != nil {
			n = *in.Notes
		}
		id, err := s.SaveCommunication(ctx, in.JobID, in.RecordID, w, ch, dir, p, n)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "record_id": id, "kind": "communication"}, nil
	})

	// 9. save_document
	type mcpDocIn struct {
		JobID    int64   `json:"job_id"`
		RecordID int64   `json:"record_id,omitempty"`
		Type     *string `json:"type,omitempty"`
		Title    *string `json:"title,omitempty"`
		Content  *string `json:"content,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_document",
		Description: "Create or update a local Resume or Cover letter draft for a job.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpDocIn) (*mcp.CallToolResult, map[string]any, error) {
		var kind, title, content string
		if in.RecordID > 0 {
			_ = s.conn().QueryRowContext(ctx, `SELECT kind, title, content FROM application_documents WHERE id=?`, in.RecordID).Scan(&kind, &title, &content)
		}
		if in.Type != nil {
			kind = *in.Type
		}
		if in.Title != nil {
			title = *in.Title
		}
		if in.Content != nil {
			content = *in.Content
		}
		id, err := s.SaveDocument(ctx, in.JobID, in.RecordID, kind, title, content)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "document_id": id, "kind": "document"}, nil
	})

	// 10. set_base_resume
	type mcpBaseIn struct {
		JobID   int64  `json:"job_id,omitempty"`
		Content string `json:"content"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "set_base_resume",
		Description: "Replace the locally stored base résumé text.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpBaseIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SetBaseResume(ctx, in.Content); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "kind": "base_resume"}, nil
	})

	// 11. compare_resume
	type mcpCompareIn struct {
		JobID  int64   `json:"job_id"`
		Resume *string `json:"resume,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume",
		Annotations: readOnly,
		Description: "Compare a job's recorded skills with supplied or base résumé text, returning full ATS check and evidence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpCompareIn) (*mcp.CallToolResult, map[string]any, error) {
		d, err := s.GetJobDetail(ctx, in.JobID)
		if err != nil {
			return nil, nil, err
		}
		prof, err := s.LoadProfile(ctx)
		if err != nil {
			return nil, nil, err
		}
		text := d.BaseResume
		if in.Resume != nil {
			text = *in.Resume
		}
		reqStr, prefStr := d.Job.SkillsRequired, d.Job.SkillsPreferred
		for _, r := range d.Requirements {
			if r.Required {
				reqStr = strings.TrimSpace(reqStr + "\n" + r.Name)
			} else {
				prefStr = strings.TrimSpace(prefStr + "\n" + r.Name)
			}
		}
		chk := CheckResume(text, prof, reqStr, prefStr)
		return nil, map[string]any{
			"matched":  strings.Join(chk.MatchedSkills, ", "),
			"missing":  strings.Join(append(chk.MissingInProfile, chk.MissingNotProfile...), ", "),
			"check":    chk,
			"evidence": chk.Evidence,
		}, nil
	})

	// 12. get_application_kit
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_application_kit",
		Annotations: readOnly,
		Description: "Everything needed to apply to one saved job: posting details, candidate contact/links, standing answers, full profile, accuracy rules, ATS rules, résumé layout, and saved documents.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpJobID) (*mcp.CallToolResult, map[string]any, error) {
		d, err := s.GetJobDetail(ctx, in.JobID)
		if err != nil {
			return nil, nil, err
		}
		prof, err := s.LoadProfile(ctx)
		if err != nil {
			return nil, nil, err
		}
		links := map[string]string{}
		for _, k := range []string{"website", "github", "linkedin", "devpost", "youtube"} {
			if v := linkFor(prof.Fields[k]); v != "" {
				links[k] = v
			}
		}
		first, last, _ := strings.Cut(strings.TrimSpace(prof.Fields["name"]), " ")
		return nil, map[string]any{
			"job": d.Job,
			"candidate": map[string]any{
				"name": prof.Fields["name"], "first_name": first, "last_name": last,
				"email": prof.Fields["email"], "phone": prof.Fields["phone"],
				"mailing_address": prof.Fields["mailing_address"], "location": prof.Fields["location"],
				"headline": prof.Fields["headline"], "links": links,
			},
			"standard_answers":             d.StandingAnswers,
			"linked_screening_questions":   d.ScreeningQs,
			"application_answers":          d.Answers,
			"application_answers_complete": d.AnswersComplete,
			"form_progress":                d.FormProgress,
			"summary":                      prof.Fields["summary"],
			"target_roles":                 prof.Fields["target_roles"],
			"experience":                   prof.Experience,
			"skills":                       prof.Skills,
			"projects":                     prof.Projects,
			"education_private":            prof.Education,
			"accuracy_rules":               prof.AccuracyNotes,
			"resume_rules":                 ATSRules,
			"resume_layout":                ResumeFormat,
			"current_base_resume":          d.BaseResume,
			"application":                  d.Application,
			"documents":                    d.Documents,
		}, nil
	})

	// 13. save_tailored_resume
	type mcpTailoredIn struct {
		JobID   int64  `json:"job_id"`
		Title   string `json:"title,omitempty"`
		Content string `json:"content"`
		Variant string `json:"variant,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_tailored_resume",
		Description: "Audit a tailored résumé against hard accuracy & ATS rules, save it as a job Resume document, and export PDF/DOCX/TXT files.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpTailoredIn) (*mcp.CallToolResult, map[string]any, error) {
		d, err := s.GetJobDetail(ctx, in.JobID)
		if err != nil {
			return nil, nil, err
		}
		prof, err := s.LoadProfile(ctx)
		if err != nil {
			return nil, nil, err
		}
		reqStr, prefStr := d.Job.SkillsRequired, d.Job.SkillsPreferred
		for _, r := range d.Requirements {
			if r.Required {
				reqStr = strings.TrimSpace(reqStr + "\n" + r.Name)
			} else {
				prefStr = strings.TrimSpace(prefStr + "\n" + r.Name)
			}
		}
		chk := CheckResume(in.Content, prof, reqStr, prefStr)
		if !chk.OK {
			return nil, map[string]any{"saved": false, "check": chk}, nil
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = strings.TrimSpace(d.Job.Company + " " + d.Job.Title)
		}
		docID, err := s.SaveDocument(ctx, in.JobID, 0, "Resume", title, in.Content)
		if err != nil {
			return nil, nil, err
		}
		if v := NormalizeVariant(in.Variant); v != "" {
			_ = s.SetResumeVariant(ctx, in.JobID, v)
		}
		files, _ := ExportResumeFiles(s.appsDir, prof.Fields["name"], d.Job.Company, in.JobID, in.Content)
		return nil, map[string]any{
			"saved":       true,
			"document_id": docID,
			"title":       title,
			"files":       files,
			"downloads": map[string]string{
				"pdf":  fmt.Sprintf("/jobs/resume/%d.pdf", docID),
				"docx": fmt.Sprintf("/jobs/resume/%d.docx", docID),
				"txt":  fmt.Sprintf("/jobs/resume/%d.txt", docID),
			},
			"view":  fmt.Sprintf("/jobs/%d", in.JobID),
			"check": chk,
		}, nil
	})

	// 14. track_application
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "track_application",
		Description: "Start or update tracking for Preparing or Applied status, with optional submission archival.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TrackAppIn) (*mcp.CallToolResult, map[string]any, error) {
		out, err := s.TrackApplication(ctx, in)
		return nil, out, err
	})

	// 15. set_company
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "set_company",
		Description: "Record structured company HQ, size band, ownership, website, and notes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CompanyIn) (*mcp.CallToolResult, map[string]any, error) {
		name, cnt, err := s.SaveCompany(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "company": name, "jobs": cnt}, nil
	})

	// 16. set_job_profile
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "set_job_profile",
		Description: "Record structured locations, requirements, years_min, degree, and seniority for a job.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in JobProfileIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SaveJobProfile(ctx, in); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "kind": "job_profile"}, nil
	})

	// 17. get_market_insights
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_market_insights",
		Annotations: readOnly,
		Description: "Summarize funnel, response rates, variant A/B arms, headquarters, eligible states, remote reach, requirements, and profile gaps.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, AnalyticsReport, error) {
		rep, err := s.ComputeAnalytics(ctx)
		return nil, rep, err
	})

	// 18. list_profile_gaps
	type mcpGapsIn struct {
		Limit int `json:"limit,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_profile_gaps",
		Annotations: readOnly,
		Description: "List jobs without structured profiles and companies without headquarters.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpGapsIn) (*mcp.CallToolResult, map[string]any, error) {
		out, err := s.ListProfileGaps(ctx, in.Limit)
		return nil, out, err
	})

	// 19. save_application_log
	type mcpAppLogIn struct {
		JobID          int64   `json:"job_id"`
		CompanySummary *string `json:"company_summary,omitempty"`
		JobSummary     *string `json:"job_summary,omitempty"`
		FitNotes       *string `json:"fit_notes,omitempty"`
		Notes          *string `json:"notes,omitempty"`
		Sources        *string `json:"sources,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_application_log",
		Description: "Save private post-application company/job summaries, fit notes, notes, and sources.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpAppLogIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SaveApplicationLog(ctx, in.JobID, in.CompanySummary, in.JobSummary, in.FitNotes, in.Notes, in.Sources); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID}, nil
	})

	// 20. list_application_readiness
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_application_readiness",
		Annotations: readOnly,
		Description: "List unsubmitted leads with browser/screening blockers and shared posting checks.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		rows, err := s.ListReadiness(ctx)
		return nil, map[string]any{"jobs": rows}, err
	})

	// 21. link_screening_question
	type mcpLinkQ struct {
		JobID  int64  `json:"job_id"`
		Prompt string `json:"prompt"`
		Scope  string `json:"scope"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "link_screening_question",
		Description: "Link a screening question (scope: employer or general) to a job.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpLinkQ) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.LinkScreeningQuestion(ctx, in.JobID, in.Prompt, in.Scope); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID}, nil
	})

	// 22. save_screening_answer
	type mcpSaveScreenAns struct {
		QuestionID int64  `json:"question_id"`
		Answer     string `json:"answer"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_screening_answer",
		Description: "Save a reusable answer for a screening question.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSaveScreenAns) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SaveScreeningAnswer(ctx, in.QuestionID, in.Answer); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "question_id": in.QuestionID}, nil
	})

	// 23. record_application_answer
	type mcpAppAnsIn struct {
		JobID    int64  `json:"job_id"`
		RecordID int64  `json:"record_id,omitempty"`
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "record_application_answer",
		Description: "Record a question and exact answer given on a specific job's application form.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpAppAnsIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SaveApplicationAnswer(ctx, in.JobID, in.RecordID, in.Question, in.Answer); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID}, nil
	})

	// 24. complete_application_answers
	type mcpAppAnsComplete struct {
		JobID    int64 `json:"job_id"`
		Complete bool  `json:"complete"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "complete_application_answers",
		Description: "Mark a job's recorded application answers complete or incomplete.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpAppAnsComplete) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SetApplicationAnswersComplete(ctx, in.JobID, in.Complete); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"job_id": in.JobID, "complete": in.Complete}, nil
	})

	// 25. save_form_progress
	type mcpFormProgIn struct {
		JobID   int64  `json:"job_id"`
		Action  string `json:"action"`
		FormURL string `json:"form_url,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_form_progress",
		Description: "Record or clear an outstanding browser action and employer form URL.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpFormProgIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.SaveFormProgress(ctx, in.JobID, in.Action, in.FormURL); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID}, nil
	})

	// 26. check_job_posting
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "check_job_posting",
		Description: "Verify a supported public Greenhouse/Lever/Ashby posting and record dated evidence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpJobID) (*mcp.CallToolResult, PostingCheck, error) {
		pc, err := s.CheckPosting(ctx, in.JobID, "Check", "")
		return nil, pc, err
	})

	// 27. import_gmail_update
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "import_gmail_update",
		Description: "Import a deduplicated employer email update (Receipt, Recruiter reply, Interview, Rejection) and advance stage & follow-up.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in EmployerMailIn) (*mcp.CallToolResult, MailResult, error) {
		out, err := s.ImportEmployerMail(ctx, in)
		return nil, out, err
	})

	// 28-31. Research queue tools
	type mcpResTargets struct {
		Batch   string   `json:"batch"`
		Targets []string `json:"targets"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "enqueue_research_targets",
		Description: "Add employer board or requisition URLs to a named research batch.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpResTargets) (*mcp.CallToolResult, map[string]any, error) {
		n, err := s.EnqueueResearchTargets(ctx, in.Batch, in.Targets)
		return nil, map[string]any{"batch": in.Batch, "added": n}, err
	})

	type mcpResClaim struct {
		Batch  string `json:"batch"`
		Owner  string `json:"owner"`
		TaskID int64  `json:"task_id,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "claim_research_target",
		Description: "Atomically claim an available research target for 30 minutes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpResClaim) (*mcp.CallToolResult, LeasedTarget, error) {
		out, err := s.ClaimResearchTarget(ctx, in.Batch, in.Owner, in.TaskID)
		return nil, out, err
	})

	type mcpResUpdate struct {
		TaskID  int64   `json:"task_id"`
		Token   string  `json:"token"`
		Action  string  `json:"action"`
		Summary string  `json:"summary,omitempty"`
		JobIDs  []int64 `json:"job_ids,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "update_research_claim",
		Description: "Renew, release, or complete a claimed research target.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpResUpdate) (*mcp.CallToolResult, map[string]any, error) {
		err := s.UpdateResearchClaim(ctx, in.TaskID, in.Token, in.Action, in.Summary, in.JobIDs)
		return nil, map[string]any{"id": in.TaskID, "ok": err == nil}, err
	})

	type mcpResBatch struct {
		Batch string `json:"batch,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_research_coverage",
		Annotations: readOnly,
		Description: "List checked, claimed, and available research targets.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpResBatch) (*mcp.CallToolResult, map[string]any, error) {
		tasks, err := s.ListResearchTasks(ctx, in.Batch)
		return nil, map[string]any{"targets": tasks}, err
	})

	// 32. list_generated_credentials (safe metadata only, never secrets)
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_generated_credentials",
		Annotations: readOnly,
		Description: "List saved employer credential site metadata without exposing passwords.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		rows, err := s.conn().QueryContext(ctx, `SELECT id, site_origin, username, site_name, COALESCE(job_id,0), notes, updated_at FROM generated_credentials ORDER BY site_origin, username`)
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		var list []CredentialMeta
		for rows.Next() {
			var cm CredentialMeta
			if rows.Scan(&cm.ID, &cm.SiteOrigin, &cm.Username, &cm.SiteName, &cm.JobID, &cm.Notes, &cm.UpdatedAt) == nil {
				list = append(list, cm)
			}
		}
		return nil, map[string]any{"credentials": list}, rows.Err()
	})

	// Keep sql referenced
	var _ = sql.ErrNoRows
	return srv
}
