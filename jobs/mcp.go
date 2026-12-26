//go:build !js || !wasm

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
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

// auditRedacted is an input that holds text read off someone else's page: what a
// form filled in, or an employer's preview. The checks compare it and forget it,
// so the audit log must not keep it either.
type auditRedacted interface{ forAudit() any }

func auditSummary(in any) string {
	if r, ok := in.(auditRedacted); ok {
		in = r.forAudit()
	}
	if b, err := json.Marshal(in); err == nil && len(b) > 2 {
		return string(b)
	}
	return "ok"
}

func addAuditedTool[In any, Out any](s *mcp.Server, store *Store, tool *mcp.Tool, fn func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) {
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		start := time.Now()
		res, out, err := fn(ctx, req, in)
		dur := time.Since(start)
		summary := auditSummary(in)
		if err != nil {
			summary = err.Error()
		}
		store.RecordMCPCall(ctx, tokenPrefixFrom(ctx), tool.Name, err == nil, dur, summary)
		return res, out, err
	})
}

type mcpUploadIn struct {
	JobID         int64  `json:"job_id,omitempty" jsonschema:"Saved job; its newest saved résumé is used, or the base résumé when it has none"`
	DocumentID    int64  `json:"document_id,omitempty" jsonschema:"A specific saved résumé"`
	Accept        string `json:"accept,omitempty" jsonschema:"Comma-separated extensions or MIME types on the résumé field, for example .pdf,.docx. Leave blank if unspecified."`
	MaxSize       string `json:"max_size,omitempty" jsonschema:"Maximum size shown for this field, for example 500 KB, 2 MiB, or a byte count. Prefix with < for a strict limit."`
	Instructions  string `json:"instructions,omitempty" jsonschema:"Exact instructions beside the résumé field, excluding other attachments"`
	PreviewFormat string `json:"preview_format,omitempty" jsonschema:"Format of the earlier upload that produced the employer preview: pdf, docx or txt"`
	PreviewText   string `json:"preview_text,omitempty" jsonschema:"Full résumé text from that employer preview"`
}

func (in mcpUploadIn) forAudit() any {
	in.PreviewText = ""
	return in
}

type mcpPreviewIn struct {
	JobID      int64  `json:"job_id,omitempty"`
	DocumentID int64  `json:"document_id,omitempty" jsonschema:"A specific saved résumé; omit for the job's newest"`
	Text       string `json:"text" jsonschema:"Full text shown in the employer's résumé preview"`
}

type mcpAutofillIn struct {
	JobID       int64   `json:"job_id,omitempty"`
	DocumentID  int64   `json:"document_id,omitempty" jsonschema:"A specific saved résumé; omit for the job's newest"`
	Name        *string `json:"name,omitempty" jsonschema:"Name shown on the form. An empty string means the field is blank; omit a field the form lacks."`
	Email       *string `json:"email,omitempty"`
	Phone       *string `json:"phone,omitempty"`
	CallingCode *string `json:"calling_code,omitempty" jsonschema:"Country code from the form's own menu, for example +1"`
}

type mcpEducationIn struct {
	JobID      int64   `json:"job_id,omitempty"`
	DocumentID int64   `json:"document_id,omitempty" jsonschema:"A specific saved résumé; omit for the job's newest"`
	Entry      int     `json:"entry,omitempty" jsonschema:"One-based education entry from the list; omit to match the closest"`
	School     *string `json:"school,omitempty" jsonschema:"School shown on the form. An empty string means the field is blank; omit a field the form lacks."`
	Credential *string `json:"credential,omitempty" jsonschema:"Full degree or program field"`
	Dates      *string `json:"dates,omitempty" jsonschema:"Complete dates as shown"`
}

type mcpEmploymentIn struct {
	JobID      int64   `json:"job_id,omitempty"`
	DocumentID int64   `json:"document_id,omitempty" jsonschema:"A specific saved résumé; omit for the job's newest"`
	Entry      int     `json:"entry,omitempty" jsonschema:"One-based work entry from the list; omit to match the closest"`
	JobTitle   *string `json:"job_title,omitempty" jsonschema:"Title shown on the form. An empty string means the field is blank; omit a field the form lacks."`
	Employer   *string `json:"employer,omitempty" jsonschema:"Employer shown on the same form row"`
	Dates      *string `json:"dates,omitempty" jsonschema:"Complete dates as shown"`
}

// The forAudit methods keep which résumé was checked, and nothing observed.
func (in mcpPreviewIn) forAudit() any { return resumeRef(in.JobID, in.DocumentID, 0) }

func (in mcpAutofillIn) forAudit() any { return resumeRef(in.JobID, in.DocumentID, 0) }

func (in mcpEducationIn) forAudit() any { return resumeRef(in.JobID, in.DocumentID, in.Entry) }

func (in mcpEmploymentIn) forAudit() any { return resumeRef(in.JobID, in.DocumentID, in.Entry) }

func resumeRef(jobID, documentID int64, entry int) any {
	return struct {
		JobID      int64 `json:"job_id,omitempty"`
		DocumentID int64 `json:"document_id,omitempty"`
		Entry      int   `json:"entry,omitempty"`
	}{jobID, documentID, entry}
}

// submittedFileLink describes a file sent to an employer and where to download
// it, with the owner's session or a jobs:mcp token. Its bytes never go through
// MCP.
type submittedFileLink struct {
	SubmissionID int64  `json:"submission_id"`
	JobID        int64  `json:"job_id"`
	Kind         string `json:"kind"`
	Filename     string `json:"filename"`
	ContentType  string `json:"content_type,omitempty"`
	SizeBytes    int    `json:"size_bytes"`
	Download     string `json:"download"`
}

func submittedFilePath(submissionID int64, kind string) string {
	return fmt.Sprintf("/jobs/workflow/file?submission=%d&kind=%s", submissionID, kind)
}

// checkResumeFor checks a résumé against a job, or with no job against the
// profile and the general rules alone.
func (s *Store) checkResumeFor(ctx context.Context, jobID int64, text string) (ResumeCheck, error) {
	if jobID != 0 {
		return s.CheckJobResume(ctx, jobID, text)
	}
	prof, err := s.ReadProfile(ctx)
	if err != nil {
		return ResumeCheck{}, err
	}
	return CheckResume(text, prof, "", ""), nil
}

// NewMCPServer builds the full Job Search OS MCP server with all review-app tools.
func (s *Store) NewMCPServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "job-search-os",
		Version: "2.0.0",
	}, &mcp.ServerOptions{
		Instructions: "Job Search OS for one person. Use get_application_kit before tailoring a résumé, save_tailored_resume to validate/save/export PDF+DOCX+TXT, and track_application to record Preparing or Applied status. Start the day with get_today_actions and mark items with update_today_action; list_application_readiness shows which leads are ready to send, need answers or are blocked. On an employer's form, choose the file with select_resume_upload, then check what the site read or filled in with compare_resume_preview, compare_resume_autofill, compare_resume_education and compare_resume_employment. Reuse answers from list_screening_questions, and save only answers the owner confirmed. list_employer_messages, list_application_logs, get_interview_prep and get_outcome_breakdown cover what happens after applying, and get_job_search_report has every statistic in one report. Triage leads with dismiss_job, or many at once with bulk_update_jobs. Find new postings with check_employer_search and save one as a lead with track_watched_listing. Read the owner's facts with get_profile, and change them with update_profile_fields and save_profile_entry only when the owner confirmed them. delete_timeline_record, delete_profile_entry and delete_employer_search can't be undone, so ask first. The download paths that tools return take the same bearer token as this server. Use set_company and set_job_profile to populate structured company HQ and posting requirements. Never invent facts, never claim a degree not on the Profile, never enter X/Twitter, and let the owner submit applications themselves.",
	})

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	// 1. search_jobs
	type mcpSearchIn struct {
		Query       string `json:"query,omitempty"`
		Status      string `json:"status,omitempty" jsonschema:"Exact application status, such as Preparing or Applied"`
		Stage       string `json:"stage,omitempty" jsonschema:"leads, preparing, applied, screening, interviewing or closed"`
		Priority    string `json:"priority,omitempty" jsonschema:"High, Medium or Low"`
		Arrangement string `json:"arrangement,omitempty" jsonschema:"remote, hybrid or office"`
		Industry    string `json:"industry,omitempty"`
		MinScore    int    `json:"min_score,omitempty" jsonschema:"Lowest match score, 0 to 100"`
		FollowUp    string `json:"follow_up,omitempty" jsonschema:"overdue, or week for due within seven days"`
		Sort        string `json:"sort,omitempty" jsonschema:"score (default), salary, priority, posted, found, updated, deadline or followup"`
		Direction   string `json:"direction,omitempty" jsonschema:"asc or desc"`
		Page        int    `json:"page,omitempty"`
		PageSize    int    `json:"page_size,omitempty" jsonschema:"Jobs per page, up to 100"`
		Brief       bool   `json:"brief,omitempty" jsonschema:"One short record per job instead of every stored field"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "search_jobs",
		Annotations: readOnly,
		Description: "Search and filter saved jobs, 25 per page unless page_size says otherwise. Set brief to get one short record per job, which is enough to pick from; get_job has the rest.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSearchIn) (*mcp.CallToolResult, map[string]any, error) {
		size := 25
		if in.PageSize > 0 {
			size = min(in.PageSize, 100)
		}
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
			PageSize:        size,
		})
		if err != nil {
			return nil, nil, err
		}
		out := map[string]any{"count": res.Total, "page": res.Page, "total_pages": res.TotalPages, "jobs": res.Jobs}
		if in.Brief {
			out["jobs"] = BriefJobs(res.Jobs)
		}
		return nil, out, nil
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
		tx, err := s.conn().BeginTx(ctx, nil) // nobody changes the record between reading and saving it
		if err != nil {
			return nil, nil, err
		}
		defer tx.Rollback()
		if in.RecordID > 0 {
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(scheduled_at,''), COALESCE(kind,''), COALESCE(interviewer,''), COALESCE(outcome,''), COALESCE(notes,'') FROM interviews WHERE id=?`, in.RecordID).Scan(&w, &t, &p, &o, &n)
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
		id, err := s.saveInterviewTx(ctx, tx, in.JobID, in.RecordID, w, t, p, o, n)
		if err != nil {
			return nil, nil, err
		}
		if err := tx.Commit(); err != nil {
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
		tx, err := s.conn().BeginTx(ctx, nil)
		if err != nil {
			return nil, nil, err
		}
		defer tx.Rollback()
		if in.RecordID > 0 {
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(occurred_at,''), COALESCE(channel,''), COALESCE(direction,''), COALESCE(contact,''), COALESCE(notes,'') FROM communications WHERE id=?`, in.RecordID).Scan(&w, &ch, &dir, &p, &n)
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
		id, err := s.saveCommunicationTx(ctx, tx, in.JobID, in.RecordID, w, ch, dir, p, n)
		if err != nil {
			return nil, nil, err
		}
		if err := tx.Commit(); err != nil {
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
		tx, err := s.conn().BeginTx(ctx, nil)
		if err != nil {
			return nil, nil, err
		}
		defer tx.Rollback()
		if in.RecordID > 0 {
			_ = tx.QueryRowContext(ctx, `SELECT kind, title, content FROM application_documents WHERE id=?`, in.RecordID).Scan(&kind, &title, &content)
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
		id, err := s.saveDocumentTx(ctx, tx, in.JobID, in.RecordID, kind, title, content)
		if err != nil {
			return nil, nil, err
		}
		if err := tx.Commit(); err != nil {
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
		JobID  int64   `json:"job_id,omitempty" jsonschema:"Omit to check the text against the profile and the general ATS rules only"`
		Resume *string `json:"resume,omitempty"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume",
		Annotations: readOnly,
		Description: "Check supplied or base résumé text against a job's recorded skills, minimum years and certifications, returning the full ATS check and evidence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpCompareIn) (*mcp.CallToolResult, map[string]any, error) {
		var text string
		if in.Resume != nil {
			text = *in.Resume
		} else {
			prof, err := s.ReadProfile(ctx)
			if err != nil {
				return nil, nil, err
			}
			text = firstNonEmpty(prof.BaseResume, prof.GeneratedText)
		}
		chk, err := s.checkResumeFor(ctx, in.JobID, text)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{
			"matched":  strings.Join(chk.MatchedSkills, ", "),
			"missing":  strings.Join(slices.Concat(chk.MissingInProfile, chk.MissingNotProfile), ", "),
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
		prof, err := s.ReadProfile(ctx)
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
		prof, err := s.ReadProfile(ctx)
		if err != nil {
			return nil, nil, err
		}
		chk, err := s.checkResumeFor(ctx, in.JobID, in.Content)
		if err != nil {
			return nil, nil, err
		}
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
		Description: "Sort unsubmitted leads into ready, needsAnswers (open screening questions) and blocked (something to settle in the browser), each with its reasons and the form to resume, plus groups of jobs that share one form. Each list has the best 100; counts has the whole numbers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ReadinessReport, error) {
		rep, err := s.ReadinessQueue(ctx)
		return nil, rep.Top(100), err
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
		QuestionID int64  `json:"question_id,omitempty" jsonschema:"From list_screening_questions; or give prompt and scope instead"`
		Prompt     string `json:"prompt,omitempty" jsonschema:"The question in its own words; it is added if it is new"`
		Scope      string `json:"scope,omitempty" jsonschema:"With prompt: general (the default) for any employer, or one employer's name"`
		Answer     string `json:"answer" jsonschema:"Owner-confirmed answer; blank marks it unanswered"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_screening_answer",
		Description: "Save a confirmed reusable answer for every job that asks this question. Identify it with question_id, or with prompt and scope.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSaveScreenAns) (*mcp.CallToolResult, map[string]any, error) {
		id := in.QuestionID
		var err error
		switch {
		case id != 0 && strings.TrimSpace(in.Prompt) != "":
			// They could name two different questions.
			err = InputError("Give question_id or prompt, not both.")
		case id != 0:
			err = s.SaveScreeningAnswerByID(ctx, id, in.Answer)
		default:
			id, err = s.SaveScreeningAnswerByPrompt(ctx, in.Prompt, in.Scope, in.Answer)
		}
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "question_id": id}, nil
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

	s.addResumeFormTools(srv)
	s.addWorkflowTools(srv)
	s.addTriageTools(srv)
	s.addProfileTools(srv)
	s.addReportTool(srv)
	return srv
}

// maxMCPBulk is how many jobs one call changes. The page allows more, but there
// a person has seen the selection.
const maxMCPBulk = 500

type mcpProfileFieldsIn struct {
	Fields map[string]string `json:"fields" jsonschema:"Only the fields to change, by the keys of get_profile, for example headline or target_roles. An empty string clears a field."`
}

// forAudit names the fields: their values are the owner's address, phone and pay.
func (in mcpProfileFieldsIn) forAudit() any {
	return map[string]any{"fields": slices.Sorted(maps.Keys(in.Fields))}
}

type mcpProfileEntryIn struct {
	EntryID  int64   `json:"entry_id,omitempty" jsonschema:"Edit this entry of get_profile; omit to add one"`
	Section  string  `json:"section,omitempty" jsonschema:"experience, skill, project or education; needed for a new entry"`
	Title    *string `json:"title,omitempty" jsonschema:"Job title, skill group, project name or credential; needed for a new entry"`
	Org      *string `json:"org,omitempty" jsonschema:"Employer or school"`
	Place    *string `json:"place,omitempty"`
	Start    *string `json:"start,omitempty" jsonschema:"YYYY-MM or YYYY"`
	End      *string `json:"end,omitempty" jsonschema:"YYYY-MM or YYYY; blank means ongoing"`
	URL      *string `json:"url,omitempty"`
	Bullets  *string `json:"bullets,omitempty" jsonschema:"One point per line"`
	OnResume *bool   `json:"on_resume,omitempty" jsonschema:"Whether the résumé text includes it; a new entry is included unless this is false"`
}

// forAudit says which entry was saved, not what the owner's history is.
func (in mcpProfileEntryIn) forAudit() any {
	return struct {
		EntryID int64  `json:"entry_id,omitempty"`
		Section string `json:"section,omitempty"`
	}{in.EntryID, in.Section}
}

// addTriageTools registers what the Triage page, the List and a job's timeline
// can do: put leads aside, change many at once, and remove a record.
func (s *Store) addTriageTools(srv *mcp.Server) {
	type dismissIn struct {
		JobID   int64 `json:"job_id"`
		Restore bool  `json:"restore,omitempty" jsonschema:"true puts a dismissed lead back"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "dismiss_job",
		Description: "Put a lead aside, so that it leaves Triage and the Board, or bring it back with restore. Nothing is deleted.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dismissIn) (*mcp.CallToolResult, map[string]any, error) {
		// Restoring a job that isn't there would pass for a success.
		if _, _, err := s.JobName(ctx, in.JobID); err != nil {
			return nil, nil, err
		}
		change := s.DismissJob
		if in.Restore {
			change = s.RestoreJob
		}
		if err := change(ctx, in.JobID); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "job_id": in.JobID, "dismissed": !in.Restore}, nil
	})

	type bulkIn struct {
		JobIDs []int64 `json:"job_ids" jsonschema:"1 to 500 jobs"`
		Action string  `json:"action" jsonschema:"stage, priority, followup, dismiss or restore"`
		Value  string  `json:"value,omitempty" jsonschema:"For stage: a stage or exact status, such as Preparing. For priority: High, Medium, Low, or blank to clear it. For followup: days from today, 0 to 365, or blank to clear the date."`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "bulk_update_jobs",
		Description: "Change the stage, priority or follow-up date of up to 500 jobs at once, or dismiss or restore them. All of them change, or none when one can't.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in bulkIn) (*mcp.CallToolResult, map[string]any, error) {
		switch {
		case len(in.JobIDs) == 0 || len(in.JobIDs) > maxMCPBulk:
			return nil, nil, InputError(fmt.Sprintf("Give 1 to %d job_ids.", maxMCPBulk))
		case !slices.Contains([]string{"stage", "priority", "followup", "dismiss", "restore"}, in.Action):
			return nil, nil, InputError("Action must be stage, priority, followup, dismiss, or restore.")
		case in.Action == "priority" && !slices.Contains([]string{"", "High", "Medium", "Low"}, in.Value):
			return nil, nil, InputError("Priority must be High, Medium, Low, or blank.")
		}
		n, err := s.BulkUpdateJobs(ctx, in.JobIDs, in.Action, in.Value)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "action": in.Action, "changed": n}, nil
	})

	type deleteRecordIn struct {
		Kind     string `json:"kind" jsonschema:"interview, communication or answer"`
		RecordID int64  `json:"record_id"`
		JobID    int64  `json:"job_id,omitempty" jsonschema:"Required for an answer"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "delete_timeline_record",
		Description: "Delete one interview, one communication, or one recorded application answer for good. The IDs are in get_job.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deleteRecordIn) (*mcp.CallToolResult, map[string]any, error) {
		var err error
		switch in.Kind {
		case "interview":
			err = s.DeleteInterview(ctx, in.RecordID)
		case "communication":
			err = s.DeleteCommunication(ctx, in.RecordID)
		case "answer":
			if in.JobID < 1 {
				return nil, nil, InputError("Give the job_id of the answer.")
			}
			err = s.DeleteApplicationAnswer(ctx, in.JobID, in.RecordID)
		default:
			err = InputError("Kind must be interview, communication, or answer.")
		}
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"deleted": true, "kind": in.Kind, "record_id": in.RecordID}, nil
	})
}

// addProfileTools registers the owner's own facts: what every résumé is made of.
func (s *Store) addProfileTools(srv *mcp.Server) {
	type profileOut struct {
		Fields     map[string]string `json:"fields"`
		Experience []ProfileEntry    `json:"experience"`
		Skills     []ProfileEntry    `json:"skills"`
		Projects   []ProfileEntry    `json:"projects"`
		Education  []ProfileEntry    `json:"education"`
		BaseResume string            `json:"base_resume"`
		BaseCheck  ResumeCheck       `json:"base_check"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_profile",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Description: "Read the owner's whole profile: single fields, experience, skills, projects, education, the saved base résumé and its check.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, profileOut, error) {
		p, err := s.LoadProfile(ctx)
		if err != nil {
			return nil, profileOut{}, err
		}
		return nil, profileOut{
			Fields: p.Fields, Experience: append([]ProfileEntry{}, p.Experience...), Skills: append([]ProfileEntry{}, p.Skills...),
			Projects: append([]ProfileEntry{}, p.Projects...), Education: append([]ProfileEntry{}, p.Education...),
			BaseResume: p.BaseResume, BaseCheck: p.BaseCheck,
		}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "update_profile_fields",
		Description: "Change single profile fields, such as headline, summary or target_roles. Fields that are not named are preserved. Save only facts the owner confirmed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProfileFieldsIn) (*mcp.CallToolResult, map[string]any, error) {
		var known []string
		for _, f := range profileFieldDefs {
			known = append(known, f.Key)
		}
		keys := slices.Sorted(maps.Keys(in.Fields))
		// The store skips a key it doesn't know, which an assistant would take for saved.
		if len(keys) == 0 || slices.ContainsFunc(keys, func(k string) bool { return !slices.Contains(known, k) }) {
			return nil, nil, InputError("Fields can be " + strings.Join(known, ", ") + ".")
		}
		if err := s.SaveProfileFields(ctx, in.Fields); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "fields": keys}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_profile_entry",
		Description: "Add or edit one experience, skill, project or education entry. A new one needs section and title; on an edit, omitted fields are preserved. Save only facts the owner confirmed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProfileEntryIn) (*mcp.CallToolResult, map[string]any, error) {
		e := ProfileEntry{Section: in.Section, OnResume: true}
		if in.EntryID != 0 {
			p, err := s.ReadProfile(ctx)
			if err != nil {
				return nil, nil, err
			}
			all := slices.Concat(p.Experience, p.Skills, p.Projects, p.Education)
			i := slices.IndexFunc(all, func(e ProfileEntry) bool { return e.ID == in.EntryID })
			if i < 0 {
				return nil, nil, ErrNotFound
			}
			if e = all[i]; in.Section != "" && in.Section != e.Section {
				return nil, nil, InputError("That entry belongs to " + e.Section + ". An entry can't change its section.")
			}
		}
		setIf(&e.Title, in.Title)
		setIf(&e.Org, in.Org)
		setIf(&e.Place, in.Place)
		setIf(&e.Start, in.Start)
		setIf(&e.End, in.End)
		setIf(&e.URL, in.URL)
		setIf(&e.Bullets, in.Bullets)
		setIf(&e.OnResume, in.OnResume)
		id, err := s.SaveProfileEntry(ctx, e)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "entry_id": id, "section": e.Section}, nil
	})

	type entryID struct {
		EntryID int64 `json:"entry_id"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "delete_profile_entry",
		Description: "Delete one profile entry for good. To keep it but leave it out of the résumé, use save_profile_entry with on_resume false.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in entryID) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.DeleteProfileEntry(ctx, in.EntryID); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"deleted": true, "entry_id": in.EntryID}, nil
	})
}

// addReportTool registers the report of /jobs/report.
func (s *Store) addReportTool(srv *mcp.Server) {
	type reportOut struct {
		Report   SearchReport `json:"report"`
		Markdown string       `json:"markdown"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_job_search_report",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Description: "Every statistic of the job search in one report: pipeline, conversion, today's workload, pay, fit scores, activity, outcomes, skills and markets. Returns the numbers and the same report as Markdown, as on /jobs/report.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, reportOut, error) {
		rep, err := s.BuildSearchReport(ctx)
		if err != nil {
			return nil, reportOut{}, err
		}
		return nil, reportOut{Report: rep, Markdown: rep.Markdown()}, nil
	})
}

// addResumeFormTools registers the checks for the moment a résumé goes into an
// employer's form. They read, compare and forget.
func (s *Store) addResumeFormTools(srv *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "select_resume_upload",
		Annotations: readOnly,
		Description: "Choose the résumé format (PDF, DOCX or TXT) that fits an employer's upload field, from its written instructions, accepted types and size limit. Returns every format with its real size, the instruction the choice rests on, and warnings. An earlier employer preview can steer a retry away from a format that came out damaged.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpUploadIn) (*mcp.CallToolResult, ResumeUploadChoice, error) {
		out, err := s.SelectResumeUpload(ctx, ResumeUploadIn{
			JobID: in.JobID, DocumentID: in.DocumentID, Accept: in.Accept, MaxSize: in.MaxSize,
			Instructions: in.Instructions, PreviewFormat: in.PreviewFormat, PreviewText: in.PreviewText,
		})
		return nil, out, err
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume_preview",
		Annotations: readOnly,
		Description: "Compare the full text shown in an employer's résumé preview with the saved résumé. Returns changed or missing lines, omitted sections or jobs, and character encoding damage. The preview is not stored.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpPreviewIn) (*mcp.CallToolResult, ResumePreview, error) {
		out, err := s.CompareResumePreview(ctx, ResumePreviewIn{JobID: in.JobID, DocumentID: in.DocumentID, Text: in.Text})
		return nil, out, err
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume_autofill",
		Annotations: readOnly,
		Description: "Check the name, email, phone and calling code an employer's form filled in against the résumé, or the profile where the résumé has none. Observed values are not stored.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpAutofillIn) (*mcp.CallToolResult, ResumeAutofill, error) {
		out, err := s.CompareResumeAutofill(ctx, ResumeAutofillIn{
			JobID: in.JobID, DocumentID: in.DocumentID, Name: in.Name, Email: in.Email, Phone: in.Phone, CallingCode: in.CallingCode,
		})
		return nil, out, err
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume_education",
		Annotations: readOnly,
		Description: "List the résumé's education entries, or check one education row of an employer's form (school, credential, dates) against them. Coursework is told apart from a degree. Observed values are not stored.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpEducationIn) (*mcp.CallToolResult, ResumeEducationCheck, error) {
		out, err := s.CompareResumeEducation(ctx, ResumeEducationIn{
			JobID: in.JobID, DocumentID: in.DocumentID, Entry: in.Entry, School: in.School, Credential: in.Credential, Dates: in.Dates,
		})
		return nil, out, err
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "compare_resume_employment",
		Annotations: readOnly,
		Description: "List the résumé's work entries, or check one work row of an employer's form (job_title, employer, dates) against them. Observed values are not stored.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpEmploymentIn) (*mcp.CallToolResult, ResumeEmploymentCheck, error) {
		out, err := s.CompareResumeEmployment(ctx, ResumeEmploymentIn{
			JobID: in.JobID, DocumentID: in.DocumentID, Entry: in.Entry, JobTitle: in.JobTitle, Employer: in.Employer, Dates: in.Dates,
		})
		return nil, out, err
	})
}

// addWorkflowTools registers the daily list, the question bank, the records of
// what was sent and heard, and the saved employer searches.
func (s *Store) addWorkflowTools(srv *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	type todayIn struct {
		IncludeDone bool `json:"include_done,omitempty" jsonschema:"Also return done and snoozed items, which update_today_action can reopen"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_today_actions",
		Annotations: readOnly,
		Description: "List what needs doing now, most pressing first: interviews to arrange or attend, closing deadlines, and follow-ups or employer replies that are due. Lists up to 200 of total.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in todayIn) (*mcp.CallToolResult, map[string]any, error) {
		items, err := s.ListTodayActions(ctx, in.IncludeDone)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"total": len(items), "actions": items[:min(len(items), 200)]}, nil
	})

	type todayActionIn struct {
		ActionKey   string `json:"action_key" jsonschema:"actionKey from get_today_actions"`
		Action      string `json:"action" jsonschema:"done, snooze or reopen"`
		SnoozeUntil string `json:"snooze_until,omitempty" jsonschema:"Future date YYYY-MM-DD; required to snooze"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "update_today_action",
		Description: "Mark one item from get_today_actions done, snooze it until a future date, or reopen it. A done follow-up clears the job's follow-up date and a snoozed one moves it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in todayActionIn) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.UpdateTodayAction(ctx, in.ActionKey, in.Action, in.SnoozeUntil); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "action_key": in.ActionKey, "action": in.Action}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_screening_questions",
		Annotations: readOnly,
		Description: "List the reusable screening questions of every job with their answers and the jobs that ask them, unanswered ones first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		list, err := s.ListScreeningQuestions(ctx)
		if err != nil {
			return nil, nil, err
		}
		for i := range list { // jobCount has the whole number
			list[i].LinkedJobs = list[i].LinkedJobs[:min(len(list[i].LinkedJobs), maxTwins)]
		}
		return nil, map[string]any{"total": len(list), "questions": list[:min(len(list), 300)]}, nil
	})

	type messagesIn struct {
		Kind  string `json:"kind,omitempty" jsonschema:"Receipt, Recruiter reply, Interview or Rejection; omit for all"`
		Limit int    `json:"limit,omitempty" jsonschema:"100 unless given, 500 at most"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_employer_messages",
		Annotations: readOnly,
		Description: "List imported employer emails, newest first: when each came, what kind it was, its job, and any promised reply date. Message text is not kept.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in messagesIn) (*mcp.CallToolResult, map[string]any, error) {
		list, err := s.ListEmployerMessages(ctx, in.Kind, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"messages": list}, nil
	})

	type logsIn struct {
		Query string `json:"query,omitempty" jsonschema:"Words that all have to appear in the names or the log"`
		Sort  string `json:"sort,omitempty" jsonschema:"applied (the default), missing, recent or company"`
		Limit int    `json:"limit,omitempty" jsonschema:"50 unless given, 200 at most"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_application_logs",
		Annotations: readOnly,
		Description: "List submitted applications with their private logs. missing is true where no log was written yet; fill it with save_application_log.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in logsIn) (*mcp.CallToolResult, map[string]any, error) {
		list, err := s.ListApplicationLogs(ctx, in.Query, in.Sort)
		if err != nil {
			return nil, nil, err
		}
		if in.Limit <= 0 {
			in.Limit = 50
		}
		return nil, map[string]any{"total": len(list), "logs": list[:min(len(list), in.Limit, 200)]}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_outcome_breakdown",
		Annotations: readOnly,
		Description: "Compare how submitted applications turned out by Lead source, Role type and Fit score: sent, replies, interviews and their rates in percent.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		rep, err := s.ComputeAnalytics(ctx)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"groups": rep.OutcomeGroups}, nil
	})

	type prepIn struct {
		JobID        int64  `json:"job_id"`
		Round        string `json:"round,omitempty" jsonschema:"Recruiter screen, Coding, System design or Behavioral; omit to follow the next interview"`
		SubmissionID int64  `json:"submission_id,omitempty" jsonschema:"Which submission the interviewer has; omit for the newest"`
	}
	type prepOut struct {
		Prep  InterviewPrep       `json:"prep"`
		Files []submittedFileLink `json:"files"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_interview_prep",
		Annotations: readOnly,
		Description: "Prepare one interview round for a job: likely questions, matching examples from the profile, and exactly what was submitted (résumé, letter and answers) with links to the files.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in prepIn) (*mcp.CallToolResult, prepOut, error) {
		prep, err := s.BuildInterviewPrep(ctx, in.JobID, in.Round, in.SubmissionID)
		if err != nil {
			return nil, prepOut{}, err
		}
		out := prepOut{Prep: prep, Files: []submittedFileLink{}}
		if sub := prep.Submission; sub != nil {
			for _, f := range sub.Files {
				out.Files = append(out.Files, submittedFileLink{SubmissionID: sub.ID, JobID: sub.JobID, Kind: f.Kind, Filename: f.Filename, SizeBytes: f.SizeBytes, Download: submittedFilePath(sub.ID, f.Kind)})
			}
		}
		return nil, out, nil
	})

	type fileIn struct {
		SubmissionID int64  `json:"submission_id"`
		Kind         string `json:"kind,omitempty" jsonschema:"resume or letter; omit for both"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "get_submitted_file_info",
		Annotations: readOnly,
		Description: "Describe the files sent with one submission (name, type, size) and the path to download them from, with the owner's session or this server's bearer token. File contents are not returned.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in fileIn) (*mcp.CallToolResult, map[string]any, error) {
		kinds := []string{"resume", "letter"}
		if in.Kind != "" {
			kinds = []string{in.Kind}
		}
		files := []submittedFileLink{}
		for _, kind := range kinds {
			f, err := s.GetSubmittedFile(ctx, in.SubmissionID, kind)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			files = append(files, submittedFileLink{SubmissionID: f.SubmissionID, JobID: f.JobID, Kind: f.Kind, Filename: f.Filename, ContentType: f.ContentType, SizeBytes: len(f.Content), Download: submittedFilePath(f.SubmissionID, f.Kind)})
		}
		if len(files) == 0 {
			return nil, nil, ErrNotFound
		}
		return nil, map[string]any{"files": files}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "list_employer_searches",
		Annotations: readOnly,
		Description: "List the saved employer board searches with their filters, last check and matching postings.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
		list, err := s.ListEmployerSearches(ctx)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"searches": append([]EmployerSearch{}, list...)}, nil
	})

	type searchIn struct {
		SearchID int64   `json:"search_id,omitempty" jsonschema:"Edit this saved search; omit to add one"`
		Name     *string `json:"name,omitempty"`
		Company  *string `json:"company,omitempty"`
		BoardURL *string `json:"board_url,omitempty" jsonschema:"Public Greenhouse or Ashby board"`
		Keywords *string `json:"keywords,omitempty" jsonschema:"Separated by commas; one has to be in the title"`
		Location *string `json:"location,omitempty"`
		Levels   *string `json:"levels,omitempty" jsonschema:"Any of 1, 2 and 3, for example 2,3; blank for every level"`
		Remote   *bool   `json:"remote,omitempty" jsonschema:"Only remote postings"`
		Days     *int    `json:"days,omitempty" jsonschema:"Oldest posting to show, 0 to 365; 0 shows every age"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "save_employer_search",
		Description: "Add or edit a saved search of an employer's Greenhouse or Ashby board. A new one needs name, company and board_url; on an edit, omitted fields are preserved. The server checks saved boards on its own every few hours.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, map[string]any, error) {
		save := EmployerSearchIn{ID: in.SearchID}
		if in.SearchID != 0 {
			list, err := s.ListEmployerSearches(ctx)
			if err != nil {
				return nil, nil, err
			}
			i := slices.IndexFunc(list, func(es EmployerSearch) bool { return es.ID == in.SearchID })
			if i < 0 {
				return nil, nil, ErrNotFound
			}
			es := list[i]
			save = EmployerSearchIn{ID: es.ID, Name: es.Name, Company: es.Company, BoardURL: es.BoardURL, Keywords: es.Keywords, Location: es.Location, Levels: es.Levels, Remote: es.Remote, Days: es.Days}
		}
		setIf(&save.Name, in.Name)
		setIf(&save.Company, in.Company)
		setIf(&save.BoardURL, in.BoardURL)
		setIf(&save.Keywords, in.Keywords)
		setIf(&save.Location, in.Location)
		setIf(&save.Levels, in.Levels)
		setIf(&save.Remote, in.Remote)
		setIf(&save.Days, in.Days)
		id, err := s.SaveEmployerSearchIn(ctx, save)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"saved": true, "search_id": id}, nil
	})

	type searchID struct {
		SearchID int64 `json:"search_id"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "check_employer_search",
		Description: "Read a saved search's Greenhouse or Ashby board now, and return the postings that match it, newest first. Lists up to 200 of match_count.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchID) (*mcp.CallToolResult, map[string]any, error) {
		one, cancel := context.WithTimeout(ctx, boardCheckTimeout)
		listed, err := s.CheckEmployerSearch(one, in.SearchID)
		cancel()
		if err != nil {
			return nil, nil, err
		}
		list, err := s.ListEmployerSearches(ctx)
		if err != nil {
			return nil, nil, err
		}
		i := slices.IndexFunc(list, func(es EmployerSearch) bool { return es.ID == in.SearchID })
		if i < 0 { // deleted while its board was read
			return nil, nil, ErrNotFound
		}
		matches := append([]WatchedListing{}, list[i].Matches...)
		return nil, map[string]any{
			"search_id": in.SearchID, "last_checked": list[i].LastChecked, "board_listings": listed,
			"match_count": len(matches), "matches": matches[:min(len(matches), 200)],
		}, nil
	})

	type trackIn struct {
		SearchID  int64 `json:"search_id"`
		ListingID int64 `json:"listing_id" jsonschema:"id of a match from check_employer_search or list_employer_searches"`
	}
	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "track_watched_listing",
		Description: "Save one posting that a saved search found as a new lead. A match that already has a jobId is saved.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in trackIn) (*mcp.CallToolResult, map[string]any, error) {
		id, err := s.TrackWatchedListing(ctx, in.SearchID, in.ListingID)
		if err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"job_id": id, "created": true}, nil
	})

	addAuditedTool(srv, s, &mcp.Tool{
		Name:        "delete_employer_search",
		Description: "Delete a saved employer search. Leads that were saved from it stay.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchID) (*mcp.CallToolResult, map[string]any, error) {
		if err := s.DeleteEmployerSearch(ctx, in.SearchID); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"deleted": true, "search_id": in.SearchID}, nil
	})
}

func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}
