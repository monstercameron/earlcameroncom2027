//go:build !js || !wasm

package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/jobs"
)

var jobsBackend *jobs.Store

// UseJobs connects the Job Search OS SQLite store to the UI RPCs and file handlers.
func UseJobs(s *jobs.Store) {
	jobsBackend = s
}

func jobsStore(ctx context.Context) (*jobs.Store, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	if jobsBackend == nil {
		return nil, rpc.Error(http.StatusServiceUnavailable, "jobs_unavailable", "Job Search OS database is not configured.")
	}
	return jobsBackend, nil
}

func jobsRPCErr(ctx context.Context, op string, err error) error {
	var ie jobs.InputError
	switch {
	case errors.As(err, &ie):
		return rpc.Error(http.StatusUnprocessableEntity, "invalid_input", ie.Error())
	case errors.Is(err, jobs.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return rpc.Error(http.StatusNotFound, "not_found", "Record not found.")
	default:
		return internal(ctx, op, err)
	}
}

// JobsHTTPMiddleware handles owner-gated file endpoints (/jobs/export, /jobs/import,
// /jobs/resume/*, /jobs/workflow/file, /jobs/upload-base-resume). Must run INSIDE ui.AdminSession.
// JobsMCPMiddleware also hands out the two downloads, for a token.
func JobsHTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if jobsBackend == nil {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/jobs/export" && r.Method == http.MethodGet:
			handleJobsExport(w, r)
			return
		case p == "/jobs/import" && r.Method == http.MethodPost:
			handleJobsImport(w, r)
			return
		case p == "/jobs/upload-base-resume" && r.Method == http.MethodPost:
			handleJobsUploadBaseResume(w, r)
			return
		case strings.HasPrefix(p, "/jobs/resume/") && r.Method == http.MethodGet:
			handleJobsResumeDownload(w, r)
			return
		case p == "/jobs/workflow/file" && r.Method == http.MethodGet:
			handleJobsSubmittedFile(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// JobsMCPMiddleware serves /jobs/mcp using jobs:mcp Bearer tokens (or authenticated
// owner session), and the files its tools point to using the same tokens. Must run
// OUTSIDE ui.AdminSession so Bearer clients don't get redirected to /admin/login!
func JobsMCPMiddleware(next http.Handler) http.Handler {
	var mu sync.Mutex // an assistant may send its first calls side by side
	var mcpHandler http.Handler
	var boundStore *jobs.Store
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if jobsBackend == nil {
			next.ServeHTTP(w, r)
			return
		}
		if serve := jobsTokenDownload(r); serve != nil {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// Without the header it is the owner's browser, and the session decides.
			if len(r.Header.Values("Authorization")) == 0 {
				next.ServeHTTP(w, r)
			} else if jobsTokenOK(w, r) {
				serve(w, r)
			}
			return
		}
		if r.URL.Path != "/jobs/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		if mcpHandler == nil || boundStore != jobsBackend {
			boundStore = jobsBackend
			mcpHandler = jobsBackend.MCPHandler(blogBackend.store, func(req *http.Request) bool {
				// A cookie comes along whoever asks; a bearer token doesn't.
				if blogBackend.store == nil || !sameSite(req) {
					return false
				}
				c, err := req.Cookie(AdminCookie)
				if err != nil {
					return false
				}
				ok, err := blogBackend.store.Session(req.Context(), c.Value)
				return err == nil && ok
			})
		}
		handler := mcpHandler
		mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		handler.ServeHTTP(w, r)
	})
}

// jobsTokenDownload is what serves the files an assistant may fetch with its
// token, or nil for any other request. Importing and exporting the database and
// replacing the base résumé are not among them: those stay in the owner's browser.
func jobsTokenDownload(r *http.Request) http.HandlerFunc {
	switch {
	case r.Method != http.MethodGet:
		return nil
	case strings.HasPrefix(r.URL.Path, "/jobs/resume/"):
		return serveJobsResume
	case r.URL.Path == "/jobs/workflow/file":
		return serveJobsSubmittedFile
	}
	return nil
}

// jobsTokenOK checks the jobs:mcp Bearer token of a download, and answers the
// request itself when there is none that is valid. It never looks at the cookie:
// a client that sends a token wants to know that the token is wrong.
func jobsTokenOK(w http.ResponseWriter, r *http.Request) bool {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if raw = strings.TrimSpace(raw); strings.EqualFold(scheme, "Bearer") && raw != "" && blogBackend.store != nil {
		_, ok, err := blogBackend.store.VerifyToken(r.Context(), raw, blog.ScopeJobsMCP)
		if err != nil {
			_ = internal(r.Context(), "jobs.download.token", err) // logs it
			http.Error(w, "Could not check the token", http.StatusInternalServerError)
			return false
		}
		if ok {
			return true
		}
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="jobs:mcp"`)
	http.Error(w, "A valid jobs:mcp token is required", http.StatusUnauthorized)
	return false
}

// ownerPost lets the signed-in owner's own pages send a form, and refuses the
// rest. A form needs no CORS, and SameSite=Lax lets the cookie come along from
// any other host under the same domain.
func ownerPost(w http.ResponseWriter, r *http.Request) bool {
	if !sessionOf(r.Context()).ok {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return false
	}
	if !sameSite(r) {
		http.Error(w, "Not from this page", http.StatusForbidden)
		return false
	}
	return true
}

func handleJobsExport(w http.ResponseWriter, r *http.Request) {
	if !sessionOf(r.Context()).ok {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return
	}
	data, err := jobsBackend.ExportSQLite(r.Context())
	if err != nil {
		http.Error(w, "Could not export database", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="job-search-%s.sqlite3"`, time.Now().Format(time.DateOnly)))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func handleJobsImport(w http.ResponseWriter, r *http.Request) {
	if !ownerPost(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			http.Error(w, "The file is larger than 256 MB", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Could not parse upload form", http.StatusBadRequest)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Choose a .sqlite3 or .zip file to upload", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "Could not read upload", http.StatusBadRequest)
		return
	}
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	w.Header().Set("Content-Type", "application/json")
	refuse := func(err error) {
		code, why := http.StatusBadRequest, "The file could not be imported. Try it once more."
		if bad := jobs.InputError(""); errors.As(err, &bad) {
			why = bad.Error()
		} else { // what went wrong inside is for the log
			code = http.StatusInternalServerError
			_ = internal(r.Context(), "jobs.import", err)
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": why})
	}
	if ext == ".zip" {
		n, err := jobsBackend.ImportApplicationsZip(data)
		if err != nil {
			refuse(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "kind": "zip", "files": n, "message": fmt.Sprintf("Extracted %d application file(s).", n)})
		return
	}
	jc, ac, err := jobsBackend.ImportSQLite(r.Context(), data)
	if err != nil {
		refuse(err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "kind": "sqlite", "jobs": jc, "applications": ac, "message": fmt.Sprintf("Imported %d jobs and %d applications.", jc, ac)})
}

func handleJobsUploadBaseResume(w http.ResponseWriter, r *http.Request) {
	if !ownerPost(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 15<<20)
	if err := r.ParseMultipartForm(15 << 20); err != nil {
		http.Error(w, "Invalid upload", http.StatusBadRequest)
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Choose a .pdf, .docx, or .txt résumé", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "Could not read file", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	text, err := jobs.ParseUploadedResume(hdr.Filename, data)
	if err != nil {
		why := "The text of this file could not be read."
		if bad := jobs.InputError(""); errors.As(err, &bad) {
			why = bad.Error()
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": why})
		return
	}
	if err := jobsBackend.SetBaseResume(r.Context(), text); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Could not save base résumé"})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "text": text})
}

func handleJobsResumeDownload(w http.ResponseWriter, r *http.Request) {
	if !sessionOf(r.Context()).ok {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return
	}
	serveJobsResume(w, r)
}

// serveJobsResume writes a résumé as a file. The caller has checked who asks.
func serveJobsResume(w http.ResponseWriter, r *http.Request) {
	tail := strings.TrimPrefix(r.URL.Path, "/jobs/resume/")
	stem, ext, ok := strings.Cut(tail, ".")
	if !ok {
		http.NotFound(w, r)
		return
	}
	ext = strings.ToLower(ext)
	var content, name, title string
	if stem == "base" {
		prof, err := jobsBackend.ReadProfile(r.Context())
		if err != nil {
			http.Error(w, "Could not load profile", http.StatusInternalServerError)
			return
		}
		name = prof.Fields["name"]
		content = prof.BaseResume
		if strings.TrimSpace(content) == "" {
			content = prof.GeneratedText
		}
		title = strings.TrimSpace(name + " Base Résumé")
	} else {
		docID, err := strconv.ParseInt(stem, 10, 64)
		if err != nil || docID < 1 {
			http.NotFound(w, r)
			return
		}
		doc, candName, err := jobsBackend.GetDocument(r.Context(), docID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content, name, title = doc.Content, candName, doc.Title
	}
	if strings.TrimSpace(content) == "" {
		http.Error(w, "Résumé is empty", http.StatusUnprocessableEntity)
		return
	}
	baseFile := jobs.ResumeFilename(name)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch ext {
	case "pdf":
		b, _, _, err := jobs.RenderResumePDF(content, title, name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": baseFile + ".pdf"}))
		_, _ = w.Write(b)
	case "docx":
		b, err := jobs.RenderResumeDOCX(content, title, name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": baseFile + ".docx"}))
		_, _ = w.Write(b)
	case "txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": baseFile + ".txt"}))
		_, _ = w.Write([]byte(strings.TrimSpace(content) + "\n"))
	default:
		http.NotFound(w, r)
	}
}

func handleJobsSubmittedFile(w http.ResponseWriter, r *http.Request) {
	if !sessionOf(r.Context()).ok {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return
	}
	serveJobsSubmittedFile(w, r)
}

// serveJobsSubmittedFile downloads a file exactly as an employer got it. It
// came from outside once, so it is always an attachment and never a page. The
// caller has checked who asks.
func serveJobsSubmittedFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("submission"), 10, 64)
	kind := q.Get("kind")
	if err != nil || id < 1 || (kind != "resume" && kind != "letter") {
		http.Error(w, "Choose a submission and either its resume or its letter", http.StatusBadRequest)
		return
	}
	f, err := jobsBackend.GetSubmittedFile(r.Context(), id, kind)
	if errors.Is(err, jobs.ErrNotFound) {
		http.Error(w, "No such file was saved with this submission", http.StatusNotFound)
		return
	}
	if err != nil {
		_ = internal(r.Context(), "jobs.submittedFile", err) // logs it
		http.Error(w, "Could not read the file", http.StatusInternalServerError)
		return
	}
	contentType := f.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Filename}))
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Content)))
	_, _ = w.Write(f.Content)
}

func init() {
	rpc.Handle(API, JobsQuery, func(ctx context.Context, in JobsFilterIn) (JobsQueryOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsQueryOut{}, err
		}
		res, err := s.QueryJobs(ctx, jobs.FilterQuery{
			Q: in.Q, Stage: in.Stage, Status: in.Status, WorkArrangement: in.WorkArrangement,
			Priority: in.Priority, Industry: in.Industry, MinScore: in.MinScore,
			FollowUp: in.FollowUp, ShowDismissed: in.ShowDismissed,
			Sort: in.Sort, Direction: in.Direction, Page: in.Page, PageSize: in.PageSize,
			StageRows: in.StageRows,
		})
		if err != nil {
			return JobsQueryOut{}, jobsRPCErr(ctx, "jobs.query", err)
		}
		out := JobsQueryOut{
			Jobs:       make([]JobCardOut, 0, len(res.Jobs)),
			Total:      res.Total,
			Page:       res.Page,
			PageSize:   res.PageSize,
			TotalPages: res.TotalPages,
			Stats:      toJobsStatsOut(res.Stats),
		}
		if in.PageSize > 0 {
			out.IDs = res.IDs
		} else if in.StageRows != nil {
			out.StageCounts = res.StageCounts
		}
		for _, j := range res.Jobs {
			out.Jobs = append(out.Jobs, toJobCardBrief(j))
		}
		if in.PageSize == 0 { // the Board, which leads on to Today
			today, err := s.ListTodayPage(ctx, jobs.TodayQuery{Limit: 1})
			if err != nil {
				return JobsQueryOut{}, jobsRPCErr(ctx, "jobs.query.today", err)
			}
			out.Stats.TodayOpen = today.Open
		}
		return out, nil
	})

	rpc.Handle(API, JobsGet, func(ctx context.Context, id int64) (JobDetailOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobDetailOut{}, err
		}
		d, err := s.GetJobDetail(ctx, id)
		if err != nil {
			return JobDetailOut{}, jobsRPCErr(ctx, "jobs.get", err)
		}
		d.Prep = d.PrepWithSubmission()
		out := toJobDetailOut(d)
		if len(d.DuplicateJobIDs) > 0 {
			twins, err := s.JobNames(ctx, d.DuplicateJobIDs...)
			if err != nil {
				return JobDetailOut{}, jobsRPCErr(ctx, "jobs.get.duplicates", err)
			}
			out.DuplicateJobs = mapped(twins, func(j jobs.LinkedJob) LinkedJobOut { return LinkedJobOut(j) })
		}
		return out, nil
	})

	rpc.Handle(API, JobsTriage, func(ctx context.Context, in JobsTriageIn) (JobsTriageOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsTriageOut{}, err
		}
		res, err := s.TriageQuery(ctx, jobs.FilterQuery{
			Stage: in.Stage, Q: in.Q, WorkArrangement: in.Arrangement, Industry: in.Industry,
			Priority: in.Priority, MinScore: in.MinScore, Sort: in.Sort, PageSize: jobsRowLimit(in.Limit),
		})
		if err != nil {
			return JobsTriageOut{}, jobsRPCErr(ctx, "jobs.triage", err)
		}
		return JobsTriageOut{
			Jobs: mapped(res.Jobs, toJobCardOut), Total: res.Total, Counts: res.Counts,
			// The code is what the filter takes: "remote", or "none" for not stated.
			Arrangements: mapped(res.Arrangements, func(c jobs.CountRow) string { return c.Code }),
			Industries:   mapped(res.Industries, func(c jobs.CountRow) string { return c.Name }),
			Priorities:   mapped(res.Priorities, func(c jobs.CountRow) string { return c.Name }),
		}, nil
	})

	rpc.Handle(API, JobsCreate, func(ctx context.Context, in JobCreateIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		deadline, err := jobsDeadline(in.Deadline)
		if err != nil {
			return 0, err
		}
		id, err := s.CreateJob(ctx, jobs.CreateJobIn{
			Company: in.Company, Title: in.Title, URL: in.URL, Location: in.Location,
			Industry: in.Industry, WorkArrangement: in.WorkArrangement, Priority: in.Priority,
			Status: in.Status, SalaryMin: in.SalaryMin, SalaryMax: in.SalaryMax,
			SalaryPeriod: in.SalaryPeriod, SkillsRequired: in.SkillsRequired,
			Notes: in.Notes, NextAction: in.NextAction,
		})
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.create", err)
		}
		if deadline != nil {
			if err := s.UpdateJob(ctx, id, map[string]any{"application_deadline": deadline}); err != nil {
				return 0, jobsRPCErr(ctx, "jobs.create.deadline", err)
			}
		}
		return id, nil
	})

	rpc.Handle(API, JobsUpdate, func(ctx context.Context, in JobUpdateIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		app := jobs.UpdateAppIn{
			JobID: in.JobID, Status: in.Status, Priority: in.Priority,
			AppliedDate: in.AppliedDate, FollowUpDate: in.FollowUpDate,
			NextAction: in.NextAction, Contact: in.Contact, Notes: in.Notes,
			Feeling: in.Feeling, FeelingNotes: in.FeelingNotes, ResumeVariant: in.ResumeVariant,
		}
		var deadline any
		if in.Deadline != nil {
			// Checked first, so a bad date doesn't leave the rest half saved.
			if deadline, err = jobsDeadline(*in.Deadline); err != nil {
				return struct{}{}, err
			}
		}
		// A deadline belongs to the posting: on its own it starts no application.
		if in.Deadline == nil || app != (jobs.UpdateAppIn{JobID: in.JobID}) {
			if err := s.UpdateApplication(ctx, app); err != nil {
				return struct{}{}, jobsRPCErr(ctx, "jobs.update", err)
			}
		}
		if in.Deadline != nil {
			if err := s.UpdateJob(ctx, in.JobID, map[string]any{"application_deadline": deadline}); err != nil {
				return struct{}{}, jobsRPCErr(ctx, "jobs.update.deadline", err)
			}
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsMoveStage, func(ctx context.Context, in JobMoveIn) (string, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return "", err
		}
		st, err := s.MoveJobStage(ctx, in.JobID, in.Target)
		if err != nil {
			return "", jobsRPCErr(ctx, "jobs.moveStage", err)
		}
		return st, nil
	})

	rpc.Handle(API, JobsBulk, func(ctx context.Context, in JobBulkIn) (JobBulkOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobBulkOut{}, err
		}
		// The List has the cards of one page only, so it can't tell by itself what
		// to go back to.
		before, err := s.JobStates(ctx, in.IDs)
		if err != nil {
			return JobBulkOut{}, jobsRPCErr(ctx, "jobs.bulk.before", err)
		}
		n, err := s.BulkUpdateJobs(ctx, in.IDs, in.Action, in.Value)
		if err != nil {
			return JobBulkOut{}, jobsRPCErr(ctx, "jobs.bulk", err)
		}
		return JobBulkOut{Changed: n, Before: mapped(before, func(j jobs.JobState) JobCardOut {
			return JobCardOut{ID: j.ID, Status: j.Status, Priority: j.Priority, AppliedDate: j.AppliedDate, FollowUpDate: j.FollowUpDate, Dismissed: j.Dismissed}
		})}, nil
	})

	rpc.Handle(API, JobsDismiss, func(ctx context.Context, in JobDismissIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		var derr error
		if in.Dismiss {
			derr = s.DismissJob(ctx, in.JobID)
		} else {
			derr = s.RestoreJob(ctx, in.JobID)
		}
		if derr != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.dismiss", derr)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsCheckPosting, func(ctx context.Context, in JobCheckPostingIn) (PostingCheckOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return PostingCheckOut{}, err
		}
		pc, err := s.CheckPosting(ctx, in.JobID, in.Result, in.Note)
		if err != nil {
			return PostingCheckOut{}, jobsRPCErr(ctx, "jobs.checkPosting", err)
		}
		return PostingCheckOut{ID: pc.ID, CheckedAt: pc.CheckedAt, Result: pc.Result, Evidence: pc.Evidence, PostingURL: pc.PostingURL}, nil
	})

	rpc.Handle(API, JobsSaveInterview, func(ctx context.Context, in JobInterviewIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id, err := s.SaveInterview(ctx, in.JobID, in.RecordID, in.ScheduledAt, in.Kind, in.Interviewer, in.Outcome, in.Notes)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.saveInterview", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsDeleteInterview, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteInterview(ctx, id); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.deleteInterview", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSaveComm, func(ctx context.Context, in JobCommIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id, err := s.SaveCommunication(ctx, in.JobID, in.RecordID, in.OccurredAt, in.Channel, in.Direction, in.Contact, in.Notes)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.saveComm", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsDeleteComm, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteCommunication(ctx, id); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.deleteComm", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSaveDoc, func(ctx context.Context, in JobDocIn) (JobDocSavedOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobDocSavedOut{}, err
		}
		company, _, err := s.JobName(ctx, in.JobID)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc", err)
		}
		prof, err := s.ReadProfile(ctx)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc.profile", err)
		}
		letter := isCoverLetter(in.Kind)
		kind := "Resume"
		if letter {
			kind = "Cover letter"
		}
		docID, err := s.SaveDocument(ctx, in.JobID, in.RecordID, kind, in.Title, in.Content)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc", err)
		}
		if letter {
			return JobDocSavedOut{DocumentID: docID, Check: letterCheck(), Diff: []ResumeDiffItemOut{}}, nil
		}
		// An empty label is saved too, so that a wrong one can be taken off.
		if err := s.SetResumeVariant(ctx, in.JobID, in.Variant); err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc.variant", err)
		}
		chk, err := s.CheckJobResume(ctx, in.JobID, in.Content)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc.check", err)
		}
		if chk.OK {
			_, _ = jobs.ExportResumeFiles(s.AppsDir(), prof.Fields["name"], company, in.JobID, in.Content)
		}
		return JobDocSavedOut{
			DocumentID: docID,
			Check:      toResumeCheckOut(chk),
			Diff:       toResumeDiffOut(jobs.DiffResume(prof.BaseText(), in.Content)),
		}, nil
	})

	rpc.Handle(API, JobsDeleteDoc, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteDocument(ctx, id); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.deleteDoc", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsAuditResume, func(ctx context.Context, in JobAuditIn) (JobAuditOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobAuditOut{}, err
		}
		if isCoverLetter(in.Kind) {
			return JobAuditOut{Check: letterCheck(), Diff: []ResumeDiffItemOut{}}, nil
		}
		prof, err := s.ReadProfile(ctx)
		if err != nil {
			return JobAuditOut{}, jobsRPCErr(ctx, "jobs.audit.profile", err)
		}
		var chk jobs.ResumeCheck
		if in.JobID > 0 {
			if chk, err = s.CheckJobResume(ctx, in.JobID, in.Content); err != nil {
				return JobAuditOut{}, jobsRPCErr(ctx, "jobs.audit", err)
			}
		} else {
			chk = jobs.CheckResume(in.Content, prof, "", "")
		}
		return JobAuditOut{
			Check: toResumeCheckOut(chk),
			Diff:  toResumeDiffOut(jobs.DiffResume(prof.BaseText(), in.Content)),
		}, nil
	})

	rpc.Handle(API, JobsSaveLog, func(ctx context.Context, in JobLogIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.SaveApplicationLog(ctx, in.JobID, &in.CompanySummary, &in.JobSummary, &in.FitNotes, &in.Notes, &in.Sources); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.saveLog", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSaveAnswer, func(ctx context.Context, in JobAnswerIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.SaveApplicationAnswer(ctx, in.JobID, in.RecordID, in.Question, in.Answer); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.saveAnswer", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsDeleteAnswer, func(ctx context.Context, in JobAnswerDelIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteApplicationAnswer(ctx, in.JobID, in.RecordID); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.deleteAnswer", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSaveFormProgress, func(ctx context.Context, in JobFormProgIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.SaveFormProgress(ctx, in.JobID, in.Action, in.FormURL); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.saveFormProgress", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSaveVariant, func(ctx context.Context, in JobVariantIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.SetResumeVariant(ctx, in.JobID, in.Variant); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.saveVariant", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsProfileGet, func(ctx context.Context, _ struct{}) (JobProfileOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobProfileOut{}, err
		}
		p, err := s.LoadProfile(ctx)
		if err != nil {
			return JobProfileOut{}, jobsRPCErr(ctx, "jobs.profileGet", err)
		}
		return toJobProfileOut(p), nil
	})

	rpc.Handle(API, JobsProfileSaveFields, func(ctx context.Context, vals map[string]string) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.SaveProfileFields(ctx, vals); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.profileSaveFields", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsProfileSaveEntry, func(ctx context.Context, in JobProfileEntryDTO) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id, err := s.SaveProfileEntry(ctx, jobs.ProfileEntry{
			ID: in.ID, Section: in.Section, Title: in.Title, Org: in.Org, Place: in.Place,
			Start: in.Start, End: in.End, URL: in.URL, Bullets: in.Bullets, OnResume: in.OnResume,
		})
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.profileSaveEntry", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsProfileDeleteEntry, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteProfileEntry(ctx, id); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.profileDeleteEntry", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsProfileMoveEntry, func(ctx context.Context, in JobProfileMoveIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.MoveProfileEntry(ctx, in.ID, in.Dir); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.profileMoveEntry", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsProfileToBase, func(ctx context.Context, _ struct{}) (string, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return "", err
		}
		txt, err := s.ProfileToBaseResume(ctx)
		if err != nil {
			return "", jobsRPCErr(ctx, "jobs.profileToBase", err)
		}
		return txt, nil
	})

	rpc.Handle(API, JobsSetBaseResume, func(ctx context.Context, text string) (ResumeCheckOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return ResumeCheckOut{}, err
		}
		if err := s.SetBaseResume(ctx, text); err != nil {
			return ResumeCheckOut{}, jobsRPCErr(ctx, "jobs.setBaseResume", err)
		}
		p, err := s.LoadProfile(ctx)
		if err != nil {
			return ResumeCheckOut{}, jobsRPCErr(ctx, "jobs.setBaseResume.load", err)
		}
		return toResumeCheckOut(p.BaseCheck), nil
	})

	rpc.Handle(API, JobsAnalytics, func(ctx context.Context, _ struct{}) (JobAnalyticsOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobAnalyticsOut{}, err
		}
		rep, err := s.ComputeAnalytics(ctx)
		if err != nil {
			return JobAnalyticsOut{}, jobsRPCErr(ctx, "jobs.analytics", err)
		}
		return toJobAnalyticsOut(rep), nil
	})

	rpc.Handle(API, JobsReport, func(ctx context.Context, _ struct{}) (JobReportOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobReportOut{}, err
		}
		r, err := s.BuildSearchReport(ctx)
		if err != nil {
			return JobReportOut{}, jobsRPCErr(ctx, "jobs.report", err)
		}
		return toJobReportOut(r), nil
	})

	rpc.Handle(API, JobsDataSummary, func(ctx context.Context, _ struct{}) (JobDataSummaryOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobDataSummaryOut{}, err
		}
		ds, err := s.DataSummary(ctx)
		if err != nil {
			return JobDataSummaryOut{}, jobsRPCErr(ctx, "jobs.dataSummary", err)
		}
		out := JobDataSummaryOut{
			Jobs: ds.Jobs, Applications: ds.Applications, Documents: ds.Documents,
			Communications: ds.Communications, Interviews: ds.Interviews,
			Companies: ds.Companies, Requirements: ds.Requirements, Submissions: ds.Submissions,
			DBBytes: ds.DBBytes, MCPAudit: make([]MCPAuditOut, 0, len(ds.MCPAudit)),
		}
		for _, a := range ds.MCPAudit {
			out.MCPAudit = append(out.MCPAudit, MCPAuditOut{
				ID: a.ID, At: a.At, TokenPrefix: a.TokenPrefix, Tool: a.Tool,
				OK: a.OK, DurationMs: a.DurationMs, Summary: a.Summary,
			})
		}
		return out, nil
	})

	rpc.Handle(API, JobsLoadSample, func(ctx context.Context, _ struct{}) (int, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		n, err := s.LoadSampleData(ctx)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.loadSample", err)
		}
		return n, nil
	})

	rpc.Handle(API, JobsWorkbench, func(ctx context.Context, _ struct{}) (JobWorkbenchOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobWorkbenchOut{}, err
		}
		searches, err := s.ListEmployerSearches(ctx)
		if err != nil {
			return JobWorkbenchOut{}, jobsRPCErr(ctx, "jobs.workbench.searches", err)
		}
		tasks, err := s.ListResearchTasks(ctx, "")
		if err != nil {
			return JobWorkbenchOut{}, jobsRPCErr(ctx, "jobs.workbench.tasks", err)
		}
		out := JobWorkbenchOut{
			Searches: make([]EmployerSearchOut, 0, len(searches)),
			Tasks:    make([]ResearchTaskOut, 0, len(tasks)),
		}
		for _, es := range searches {
			ms := make([]WatchedListingOut, 0, len(es.Matches))
			for _, m := range es.Matches {
				ms = append(ms, WatchedListingOut{
					ID: m.ID, Title: m.Title, URL: m.URL, Location: m.Location,
					Remote: m.Remote, Published: m.Published, Repost: m.Repost, Level: m.Level, JobID: m.JobID,
				})
			}
			out.Searches = append(out.Searches, EmployerSearchOut{
				ID: es.ID, Name: es.Name, Company: es.Company, Provider: es.Provider,
				Slug: es.Slug, Keywords: es.Keywords, Location: es.Location, Remote: es.Remote,
				Levels: es.Levels, BoardURL: es.BoardURL,
				Days: es.Days, LastChecked: es.LastChecked, LastError: es.LastError, Matches: ms,
			})
		}
		for _, rt := range tasks {
			out.Tasks = append(out.Tasks, ResearchTaskOut{
				ID: rt.ID, Batch: rt.Batch, Target: rt.Target, Owner: rt.Owner,
				State: rt.State, Summary: rt.Summary, Leads: rt.Leads, Finished: rt.Finished,
			})
		}
		return out, nil
	})

	rpc.Handle(API, JobsSearchSave, func(ctx context.Context, in EmployerSearchIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id, err := s.SaveEmployerSearchIn(ctx, jobs.EmployerSearchIn{
			ID: in.ID, Name: in.Name, Company: in.Company, BoardURL: in.BoardURL, Keywords: in.Keywords,
			Location: in.Location, Levels: in.Levels, Remote: in.Remote, Days: in.Days,
		})
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.searchSave", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsSearchCheck, func(ctx context.Context, id int64) (int, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		n, err := s.CheckEmployerSearch(ctx, id)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.searchCheck", err)
		}
		return n, nil
	})

	rpc.Handle(API, JobsSearchDelete, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeleteEmployerSearch(ctx, id); err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.searchDelete", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, JobsSearchTrack, func(ctx context.Context, in SearchTrackIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id, err := s.TrackWatchedListing(ctx, in.SearchID, in.ListingID)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.searchTrack", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsResearchEnqueue, func(ctx context.Context, in ResearchEnqueueIn) (int, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		n, err := s.EnqueueResearchTargets(ctx, in.Batch, in.Targets)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.researchEnqueue", err)
		}
		return n, nil
	})

	rpc.Handle(API, JobsToday, func(ctx context.Context, in JobsTodayIn) (JobsTodayOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsTodayOut{}, err
		}
		if in.Limit <= 0 {
			in.Limit = jobsTodayFirst
		}
		page, err := s.ListTodayPage(ctx, jobs.TodayQuery{Kind: in.Kind, IncludeDone: in.IncludeDone, Limit: min(in.Limit, jobsTodayMost), Offset: in.Offset})
		if err != nil {
			return JobsTodayOut{}, jobsRPCErr(ctx, "jobs.today", err)
		}
		return JobsTodayOut{
			Items: mapped(page.Items, func(it jobs.TodayItem) TodayItemOut {
				it.URL = jobsWebURL(it.URL)
				return TodayItemOut(it)
			}),
			OpenCount: page.Open, DoneCount: page.Done, Snoozed: page.Snoozed, OpenOf: page.OpenOf, Total: page.Total,
		}, nil
	})

	rpc.Handle(API, JobsTodayAction, func(ctx context.Context, in TodayActionIn) (bool, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return false, err
		}
		if err := s.UpdateTodayAction(ctx, in.ActionKey, in.Action, in.SnoozeUntil); err != nil {
			return false, jobsRPCErr(ctx, "jobs.todayAction", err)
		}
		return true, nil
	})

	rpc.Handle(API, JobsWorkflow, func(ctx context.Context, in JobsWorkflowIn) (JobsWorkflowOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsWorkflowOut{}, err
		}
		rep, err := s.ReadinessQueue(ctx)
		if err != nil {
			return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.readiness", err)
		}
		questions, err := s.ListScreeningQuestions(ctx)
		if err != nil {
			return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.questions", err)
		}
		messages, err := s.ListEmployerMessages(ctx, in.MailKind, jobsFlowMailMost)
		if err != nil {
			return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.messages", err)
		}
		logs, err := s.ListApplicationLogs(ctx, in.LogQuery, in.LogSort)
		if err != nil {
			return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.logs", err)
		}
		names, _, err := s.FindJobs(ctx, "", "", 50)
		if err != nil {
			return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.names", err)
		}
		// Whole, the lists of a few thousand jobs are megabytes that nobody reads.
		most, unset := jobsRowLimit(in.Rows), 0
		rep = rep.Top(most)
		var twinIDs []int64
		for _, list := range [][]jobs.ReadinessItem{rep.Ready, rep.NeedsAnswers, rep.Blocked} {
			for _, it := range list {
				twinIDs = append(twinIDs, it.DuplicateJobIDs...)
			}
		}
		slices.Sort(twinIDs)
		twins := []jobs.LinkedJob{}
		if twinIDs = slices.Compact(twinIDs); len(twinIDs) > 0 { // no ID at all would mean every job
			if twins, err = s.JobNames(ctx, twinIDs...); err != nil {
				return JobsWorkflowOut{}, jobsRPCErr(ctx, "jobs.workflow.twins", err)
			}
		}
		for _, l := range logs {
			if l.Missing {
				unset++
			}
		}
		linked := func(j jobs.LinkedJob) LinkedJobOut { return LinkedJobOut(j) }
		ready := func(it jobs.ReadinessItem) ReadinessItemOut { return ReadinessItemOut(it) }
		return JobsWorkflowOut{
			Readiness: ReadinessOut{
				Total: rep.Total, Counts: ReadinessCountsOut(rep.Counts), Ready: mapped(rep.Ready, ready), NeedsAnswers: mapped(rep.NeedsAnswers, ready), Blocked: mapped(rep.Blocked, ready),
				DuplicateForms: mapped(rep.DuplicateForms, func(g jobs.DuplicateFormGroup) DuplicateFormOut {
					return DuplicateFormOut{FormURL: g.FormURL, Jobs: mapped(g.Jobs, linked)}
				}),
			},
			Questions: mapped(questions, func(q jobs.ScreeningQuestionBankItem) ScreeningQuestionBankOut {
				return ScreeningQuestionBankOut{ID: q.ID, Scope: q.Scope, Prompt: q.Prompt, Answer: q.Answer, JobCount: q.JobCount, LinkedJobs: mapped(q.LinkedJobs[:min(len(q.LinkedJobs), 50)], linked)}
			}),
			Messages: mapped(messages, func(m jobs.EmployerMessageRow) EmployerMessageOut { return EmployerMessageOut(m) }),
			Logs:     mapped(logs[:min(len(logs), most)], func(l jobs.ApplicationLogRow) ApplicationLogOut { return ApplicationLogOut(l) }),
			LogCount: len(logs), LogsUnset: unset, Jobs: mapped(names, linked), Twins: mapped(twins, linked),
		}, nil
	})

	rpc.Handle(API, JobsPick, func(ctx context.Context, in JobsPickIn) (JobsPickOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsPickOut{}, err
		}
		found, more, err := s.FindJobs(ctx, in.Q, in.Company, 30)
		if err != nil {
			return JobsPickOut{}, jobsRPCErr(ctx, "jobs.pick", err)
		}
		return JobsPickOut{Jobs: mapped(found, func(j jobs.LinkedJob) LinkedJobOut { return LinkedJobOut(j) }), More: more}, nil
	})

	rpc.Handle(API, JobsSaveScreeningAnswer, func(ctx context.Context, in SaveScreeningAnswerIn) (int64, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		id := in.QuestionID
		if id != 0 {
			err = s.SaveScreeningAnswerByID(ctx, id, in.Answer)
		} else {
			id, err = s.SaveScreeningAnswerByPrompt(ctx, in.Prompt, in.Scope, in.Answer)
		}
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.saveScreeningAnswer", err)
		}
		return id, nil
	})

	rpc.Handle(API, JobsLinkScreeningQuestion, func(ctx context.Context, in LinkScreeningQuestionIn) (bool, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return false, err
		}
		if err := s.LinkScreeningQuestion(ctx, in.JobID, in.Prompt, in.Scope); err != nil {
			return false, jobsRPCErr(ctx, "jobs.linkScreeningQuestion", err)
		}
		return true, nil
	})

	rpc.Handle(API, JobsImportEmployerMail, func(ctx context.Context, in ImportEmployerMailIn) (bool, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return false, err
		}
		if strings.TrimSpace(in.MessageKey) == "" {
			return false, rpc.Error(http.StatusUnprocessableEntity, "invalid_input", "Enter the message's ID.")
		}
		followUp := strings.TrimSpace(in.FollowUp)
		if followUp != "" {
			// The import takes any text here, and it becomes the job's follow-up date.
			if !jobs.IsDate(followUp) {
				return false, rpc.Error(http.StatusUnprocessableEntity, "invalid_input", "The reply date must use YYYY-MM-DD.")
			}
		}
		company, title, err := s.JobName(ctx, in.JobID)
		if err != nil {
			return false, jobsRPCErr(ctx, "jobs.importEmployerMail.job", err)
		}
		res, err := s.ImportEmployerMail(ctx, jobs.EmployerMailIn{
			MessageID: in.MessageKey, JobID: in.JobID, Company: company, Role: title,
			Received: strings.TrimSpace(in.Received), Kind: in.Kind, FollowUp: followUp,
		})
		if err != nil {
			return false, jobsRPCErr(ctx, "jobs.importEmployerMail", err)
		}
		return !res.Duplicate, nil
	})

	rpc.Handle(API, JobsCompleteAnswers, func(ctx context.Context, in JobCompleteAnswersIn) (bool, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return false, err
		}
		if err := s.SetApplicationAnswersComplete(ctx, in.JobID, in.Complete); err != nil {
			return false, jobsRPCErr(ctx, "jobs.completeAnswers", err)
		}
		return in.Complete, nil
	})

	rpc.Handle(API, JobsPrep, func(ctx context.Context, in JobPrepIn) (JobPrepOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobPrepOut{}, err
		}
		prep, err := s.BuildInterviewPrep(ctx, in.JobID, in.Round, in.SubmissionID)
		if err != nil {
			return JobPrepOut{}, jobsRPCErr(ctx, "jobs.prep", err)
		}
		return toJobPrepOut(prep), nil
	})
}

// mapped converts a list and never returns nil, which the client would have to
// tell from an empty one.
func mapped[A, B any](in []A, f func(A) B) []B {
	out := make([]B, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// jobsRowLimit is how much of a long list to send when the page asks for n.
func jobsRowLimit(n int) int {
	if n <= 0 {
		n = jobsFlowSent
	}
	return min(n, 5000)
}

// jobsDeadline checks a date and returns the value to store, nil for none.
func jobsDeadline(raw string) (any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if !jobs.IsDate(raw) {
		return nil, rpc.Error(http.StatusUnprocessableEntity, "invalid_input", "The deadline must be a real day, as YYYY-MM-DD.")
	}
	return raw, nil
}

func isCoverLetter(kind string) bool {
	kind = strings.TrimSpace(kind)
	return strings.EqualFold(kind, "Cover letter") || strings.EqualFold(kind, "letter")
}

// letterCheck passes: the ATS rules are about résumés.
func letterCheck() ResumeCheckOut {
	return toResumeCheckOut(jobs.ResumeCheck{OK: true, Errors: []string{}, Warnings: []string{}, Passes: []string{}})
}

func toJobsStatsOut(st jobs.HubStats) JobsStatsOut {
	return JobsStatsOut{
		TotalLeads: st.TotalLeads, ActivePipeline: st.ActivePipeline, Preparing: st.Preparing,
		Applied: st.Applied, Screening: st.Screening, Interviewing: st.Interviewing, Offers: st.Offers,
		OverdueFollowUps: st.OverdueFollowUps, DueThisWeek: st.DueThisWeek,
		UpcomingInterview: st.UpcomingInterview, UnreviewedLeads: st.UnreviewedLeads,
	}
}

// toJobCardBrief is what the board and the list draw of a job, and no more. The
// drawer and the job's own page ask for the whole record.
func toJobCardBrief(j jobs.Job) JobCardOut {
	c := toJobCardOut(j)
	c.PayAnnual, c.WeakPart, c.NeedsCheck, c.LatestResumeDocID, c.InterviewCount, c.MatchedSkillsCount = 0, "", false, 0, 0, 0
	// jobsWork takes the first of these that is known.
	if c.WorkArrangement != "" || len(c.WorkBadges) > 0 {
		c.Location = ""
	}
	if len(c.WorkBadges) > 0 {
		c.WorkArrangement = ""
	}
	c.MissingSkills = c.MissingSkills[:min(2, len(c.MissingSkills))] // jobsMissing names two
	low := 0
	for i, p := range c.ScoreParts {
		if p.Pct < c.ScoreParts[low].Pct {
			low = i
		}
	}
	for i, p := range c.ScoreParts {
		c.ScoreParts[i] = ScorePartOut{Pct: p.Pct}
		if i == low {
			c.ScoreParts[i].Label = p.Label
		}
	}
	c.CompensationNotes, c.LocationEligibility, c.ScoreExplanation = "", "", ""
	c.Notes, c.FitNotes, c.GapsQuestions = "", "", ""
	c.SkillsRequired, c.SkillsPreferred, c.Responsibilities, c.Benefits = "", "", "", ""
	c.ExperienceRequired, c.EducationReq, c.PostingStatus, c.URL = "", "", "", ""
	c.MatchedSkills = nil
	c.Category, c.Industry, c.EmploymentType, c.Seniority, c.Source, c.Contact = "", "", "", "", "", ""
	c.Feeling, c.ResumeVariant, c.ScoreConfidence, c.ScoreAsOf, c.DateFound, c.PostingDate, c.PostedAge = "", "", "", "", "", "", ""
	if r := []rune(c.NextAction); len(r) > 180 {
		c.NextAction = strings.TrimSpace(string(r[:180])) + "…"
	}
	return c
}

func toJobCardOut(j jobs.Job) JobCardOut {
	parts := make([]ScorePartOut, 0, len(j.ScoreParts))
	for _, p := range j.ScoreParts {
		parts = append(parts, ScorePartOut{Key: p.Key, Label: p.Label, Got: p.Got, Max: p.Max, Pct: p.Pct})
	}
	return JobCardOut{
		ID: j.ID, Company: j.Company, Title: j.Title, Category: j.Category, Industry: j.Industry,
		Location: j.Location, LocationEligibility: j.LocationEligibility, URL: j.URL,
		Status: j.Status, Stage: j.Stage, Priority: j.Priority, WorkArrangement: j.WorkArrangement,
		WorkBadges: j.WorkBadges, EmploymentType: j.EmploymentType, Seniority: j.Seniority,
		SalaryDisplay: j.SalaryDisplay, PayAnnual: j.PayAnnual, CompensationNotes: j.CompensationNotes,
		HasScore: j.HasScore, Score: j.Score, ScoreParts: parts, ScoreConfidence: j.ScoreConfidence,
		ScoreExplanation: j.ScoreExplanation, ScoreAsOf: j.ScoreAsOf, WeakPart: j.WeakPart,
		DateFound: j.DateFound, PostingDate: j.PostingDate, PostedAge: j.PostedAge,
		AppliedDate: j.AppliedDate, DaysSinceApplied: j.DaysSinceApplied,
		FollowUpDate: j.FollowUpDate, FollowUpState: j.FollowUpState, FollowUpInDays: j.FollowUpInDays, Deadline: j.Deadline, DeadlineInDays: j.DeadlineInDays,
		UpdatedAt: j.UpdatedAt, PostingStatus: j.PostingStatus, PostingState: j.PostingState, NeedsCheck: j.NeedsCheck,
		Source: j.Source, Contact: j.Contact, NextAction: j.NextAction, ResumeVariant: j.ResumeVariant,
		Feeling: j.Feeling, Notes: j.Notes, FitNotes: j.FitNotes, GapsQuestions: j.GapsQuestions,
		SkillsRequired: j.SkillsRequired, SkillsPreferred: j.SkillsPreferred,
		Responsibilities: j.Responsibilities, Benefits: j.Benefits,
		ExperienceRequired: j.ExperienceRequired, EducationReq: j.EducationReq,
		MatchedSkillsCount: j.MatchedSkillsCount, MissingSkillsCount: j.MissingSkillsCount,
		MatchedSkills: j.MatchedSkills, MissingSkills: j.MissingSkills,
		HasTailoredResume: j.HasTailoredResume, LatestResumeDocID: j.LatestResumeDocID,
		InterviewCount: j.InterviewCount, NextInterviewAt: j.NextInterviewAt, Dismissed: j.Dismissed,
	}
}

func toResumeCheckOut(c jobs.ResumeCheck) ResumeCheckOut {
	reqs := make([]ReqEvidenceOut, 0, len(c.Evidence.Requirements))
	for _, r := range c.Evidence.Requirements {
		snip := ""
		if len(r.Lines) > 0 {
			snip = r.Lines[0].Line
		} else if len(r.ProfileLines) > 0 {
			snip = r.ProfileLines[0].Line
		}
		var count *SkillCountOut
		if r.Count != nil {
			count = &SkillCountOut{Minimum: r.Count.Minimum, Matched: len(r.Count.Matched)}
		}
		reqs = append(reqs, ReqEvidenceOut{Requirement: r.Requirement, Priority: r.Priority, Status: r.Status, Snippet: snip,
			Note: r.Note, Count: count, ContextFields: r.ContextFields})
	}
	return ResumeCheckOut{
		OK: c.OK, Errors: c.Errors, Warnings: c.Warnings, Passes: c.Passes,
		Words: c.Words, Pages: c.Pages, MatchedSkills: c.MatchedSkills,
		MissingInProfile: c.MissingInProfile, MissingNotProfile: c.MissingNotProfile,
		PreferredMatched: c.PreferredMatched, PreferredInProfile: c.PreferredInProfile,
		RequiredFound: c.Evidence.RequiredFound, RequiredTotal: c.Evidence.RequiredTotal,
		PreferredFound: c.Evidence.PreferredFound, PreferredTotal: c.Evidence.PreferredTotal,
		Requirements: reqs,
	}
}

func toResumeDiffOut(diffs []jobs.ResumeDiffChange) []ResumeDiffItemOut {
	out := make([]ResumeDiffItemOut, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, ResumeDiffItemOut{ID: d.ID, Title: d.Title, Detail: d.Detail, Before: d.Before, After: d.After})
	}
	return out
}

func toJobDetailOut(d jobs.JobDetail) JobDetailOut {
	out := JobDetailOut{
		Job:             toJobCardOut(d.Job),
		Interviews:      make([]JobInterviewOut, 0, len(d.Interviews)),
		Communications:  make([]JobCommOut, 0, len(d.Communications)),
		Documents:       make([]JobDocOut, 0, len(d.Documents)),
		Events:          make([]JobEventOut, 0, len(d.Events)),
		Submissions:     mapped(d.Submissions, toJobSubmissionOut),
		PostingChecks:   make([]PostingCheckOut, 0, len(d.PostingChecks)),
		Answers:         make([]JobAnswerOut, 0, len(d.Answers)),
		AnswersComplete: d.AnswersComplete,
		Requirements:    make([]JobReqOut, 0, len(d.Requirements)),
		Credentials:     make([]JobCredMetaOut, 0, len(d.Credentials)),
		BaseResume:      d.BaseResume,
		StandingAnswers: d.StandingAnswers,
		DuplicateJobIDs: d.DuplicateJobIDs,
		Prep:            toJobPrepOut(d.Prep),
	}
	if d.Application != nil {
		out.Application = &JobAppOut{
			ID: d.Application.ID, Status: d.Application.Status, AppliedDate: d.Application.AppliedDate,
			FollowUpDate: d.Application.FollowUpDate, Contact: d.Application.Contact, Notes: d.Application.Notes,
			Feeling: d.Application.Feeling, FeelingNotes: d.Application.FeelingNotes,
			ResumeVariant: d.Application.ResumeVariant, UpdatedAt: d.Application.UpdatedAt,
		}
	}
	for _, x := range d.Interviews {
		out.Interviews = append(out.Interviews, JobInterviewOut{ID: x.ID, ScheduledAt: x.ScheduledAt, Kind: x.Kind, Interviewer: x.Interviewer, Outcome: x.Outcome, Notes: x.Notes})
	}
	for _, x := range d.Communications {
		out.Communications = append(out.Communications, JobCommOut{ID: x.ID, OccurredAt: x.OccurredAt, Channel: x.Channel, Direction: x.Direction, Contact: x.Contact, Notes: x.Notes})
	}
	var latestResume string
	for _, x := range d.Documents {
		out.Documents = append(out.Documents, JobDocOut{ID: x.ID, Kind: x.Kind, Title: x.Title, Content: x.Content, UpdatedAt: x.UpdatedAt})
		if latestResume == "" && x.Kind == "Resume" && strings.TrimSpace(x.Content) != "" {
			latestResume = x.Content
		}
	}
	for _, x := range d.Events {
		out.Events = append(out.Events, JobEventOut{ID: x.ID, OccurredAt: x.OccurredAt, Kind: x.Kind, Detail: x.Detail})
	}
	if d.Log != nil {
		out.Log = &JobLogOut{CompanySummary: d.Log.CompanySummary, JobSummary: d.Log.JobSummary, FitNotes: d.Log.FitNotes, Notes: d.Log.Notes, Sources: d.Log.Sources, UpdatedAt: d.Log.UpdatedAt}
	}
	for _, pc := range d.PostingChecks {
		out.PostingChecks = append(out.PostingChecks, PostingCheckOut{ID: pc.ID, CheckedAt: pc.CheckedAt, Result: pc.Result, Evidence: pc.Evidence, PostingURL: pc.PostingURL})
	}
	if d.FormProgress != nil {
		out.FormAction, out.FormURL = d.FormProgress.Action, d.FormProgress.FormURL
	}
	for _, a := range d.Answers {
		out.Answers = append(out.Answers, JobAnswerOut{ID: a.ID, Question: a.Question, Answer: a.Answer})
	}
	if d.Company != nil {
		out.Company = &JobCompanyOut{Name: d.Company.Name, HQCity: d.Company.HQCity, HQRegion: d.Company.HQRegion, HQCountry: d.Company.HQCountry, SizeBand: d.Company.SizeBand, Ownership: d.Company.Ownership, FoundedYear: d.Company.FoundedYear, Website: d.Company.Website, Notes: d.Company.Notes}
	}
	for _, r := range d.Requirements {
		out.Requirements = append(out.Requirements, JobReqOut{Kind: r.Kind, Name: r.Name, Required: r.Required, Years: r.Years, OwnerHas: r.OwnerHas})
	}
	for _, c := range d.Credentials {
		out.Credentials = append(out.Credentials, JobCredMetaOut{ID: c.ID, SiteOrigin: c.SiteOrigin, Username: c.Username, SiteName: c.SiteName, Notes: c.Notes})
	}
	if d.ResumeCheck != nil {
		chk := toResumeCheckOut(*d.ResumeCheck)
		out.ResumeCheck = &chk
	}
	if latestResume != "" && strings.TrimSpace(d.BaseResume) != "" {
		out.ResumeDiff = toResumeDiffOut(jobs.DiffResume(d.BaseResume, latestResume))
	}
	return out
}

func toJobSubmissionOut(s jobs.Submission) JobSubmissionOut {
	return JobSubmissionOut{
		ID: s.ID, SubmissionKey: s.SubmissionKey, SubmittedAt: s.SubmittedAt, Confirmation: s.Confirmation,
		ResumeName: s.ResumeName, ResumeText: s.ResumeText, LetterName: s.LetterName, LetterText: s.LetterText, Answers: s.Answers,
		Files: mapped(s.Files, func(f jobs.SubmittedFileInfo) JobSubmittedFileOut {
			return JobSubmittedFileOut{
				SubmissionID: s.ID, Kind: f.Kind, Filename: f.Filename, SizeBytes: f.SizeBytes,
				DownloadURL: fmt.Sprintf("/jobs/workflow/file?submission=%d&kind=%s", s.ID, f.Kind),
			}
		}),
	}
}

func toJobPrepOut(p jobs.InterviewPrep) JobPrepOut {
	out := JobPrepOut{
		Round: p.Round, Scheduled: p.Scheduled, Questions: p.Questions, AvailableRounds: p.AvailableRounds,
		Examples: mapped(p.Examples, func(ex jobs.PrepExample) JobPrepExampleOut {
			return JobPrepExampleOut{Source: ex.Source, Bullet: ex.Bullet, Score: ex.Score}
		}),
		Submissions: mapped(p.Submissions, func(s jobs.PrepSubmission) PrepSubmissionOut { return PrepSubmissionOut(s) }),
	}
	if p.Submission != nil {
		sub := toJobSubmissionOut(*p.Submission)
		out.Submission = &sub
	}
	return out
}

func toJobProfileOut(p jobs.Profile) JobProfileOut {
	convFields := func(fs []jobs.ProfileField) []JobProfileFieldDTO {
		out := make([]JobProfileFieldDTO, 0, len(fs))
		for _, f := range fs {
			out = append(out, JobProfileFieldDTO{Key: f.Key, Label: f.Label, Hint: f.Hint, Group: f.Group, Type: f.Type, Long: f.Long, Value: f.Value})
		}
		return out
	}
	convEntries := func(es []jobs.ProfileEntry) []JobProfileEntryDTO {
		out := make([]JobProfileEntryDTO, 0, len(es))
		for _, e := range es {
			out = append(out, JobProfileEntryDTO{ID: e.ID, Section: e.Section, Title: e.Title, Org: e.Org, Place: e.Place, Start: e.Start, End: e.End, URL: e.URL, Bullets: e.Bullets, OnResume: e.OnResume})
		}
		return out
	}
	return JobProfileOut{
		Basics: convFields(p.Basics), Summary: convFields(p.Summary), Search: convFields(p.Search), Accuracy: convFields(p.Accuracy),
		Experience: convEntries(p.Experience), Skills: convEntries(p.Skills), Projects: convEntries(p.Projects), Education: convEntries(p.Education),
		AccuracyNotes: p.AccuracyNotes, GeneratedText: p.GeneratedText, BaseResume: p.BaseResume, BaseCheck: toResumeCheckOut(p.BaseCheck),
	}
}

func toCountRowsOut(in []jobs.CountRow) []CountRowOut {
	return mapped(in, func(x jobs.CountRow) CountRowOut { return CountRowOut{Name: x.Name, Code: x.Code, Count: x.Count} })
}

func toJobReportOut(r jobs.SearchReport) JobReportOut {
	a := r.Activity
	return JobReportOut{
		GeneratedAt: r.GeneratedAt, Analytics: toJobAnalyticsOut(r.Analytics), Stages: toCountRowsOut(r.Stages), ActivePipeline: r.ActivePipeline(),
		Scores: JobReportScoresOut(r.Scores), Pay: JobReportPayOut(r.Pay), Workflow: JobReportWorkflowOut(r.Workflow),
		Activity: JobReportActivityOut{
			Companies: a.Companies, Requirements: a.Requirements, TailoredResumes: a.TailoredResumes, CoverLetters: a.CoverLetters,
			Submissions: a.Submissions, SubmittedFiles: a.SubmittedFiles, Communications: a.Communications,
			EmployerMessagesTotal: a.EmployerMessagesTotal, EmployerMessagesByKind: toCountRowsOut(a.EmployerMessagesByKind),
			InterviewsTotal: a.InterviewsTotal, ApplicationLogs: a.ApplicationLogs, SavedSearches: a.SavedSearches, WatchedListings: a.WatchedListings,
			ResearchPending: a.ResearchPending, ResearchClaimed: a.ResearchClaimed, ResearchChecked: a.ResearchChecked,
			WeeklyAvg4W: a.WeeklyAvg4W, WeeklyPeak: a.WeeklyPeak, MCPCallsTotal: a.MCPCallsTotal,
		},
		Markdown: r.Markdown(),
	}
}

func toJobAnalyticsOut(r jobs.AnalyticsReport) JobAnalyticsOut {
	convReqs := func(in []jobs.ReqCount) []ReqCountOut {
		out := make([]ReqCountOut, 0, len(in))
		for _, x := range in {
			out = append(out, ReqCountOut{Name: x.Name, Kind: x.Kind, Jobs: x.Jobs, Required: x.Required, Preferred: x.Preferred, OwnerYes: x.OwnerYes, OwnerPartly: x.OwnerPartly, OwnerNo: x.OwnerNo})
		}
		return out
	}
	out := JobAnalyticsOut{
		TotalLeads: r.TotalLeads, OpenInTriage: r.OpenInTriage, Dismissed: r.Dismissed,
		TrackedApps: r.TrackedApps, AppliedCount: r.AppliedCount, HeardBackCount: r.HeardBackCount,
		ScreeningCount: r.ScreeningCount, InterviewCount: r.InterviewCount, OfferCount: r.OfferCount, RejectedCount: r.RejectedCount, WithdrawnCount: r.WithdrawnCount,
		ResponseRate: r.ResponseRate, ResponseCILow: r.ResponseCILow, ResponseCIHigh: r.ResponseCIHigh, ResponseNote: r.ResponseNote,
		LeadsProfiled: r.LeadsProfiled, CompaniesTotal: r.CompaniesTotal, CompaniesWithHQ: r.CompaniesWithHQ,
		HomeState: r.HomeState, OpenNationwide: r.OpenNationwide,
		Markets: toCountRowsOut(r.Markets), Arrangements: toCountRowsOut(r.Arrangements), ListingAges: toCountRowsOut(r.ListingAges),
		HQByState: toCountRowsOut(r.HQByState), HQByCountry: toCountRowsOut(r.HQByCountry), HQCities: toCountRowsOut(r.HQCities),
		OpenByState: toCountRowsOut(r.OpenByState), RemoteReach: toCountRowsOut(r.RemoteReach), OfficeCities: toCountRowsOut(r.OfficeCities),
		CompanySizes: toCountRowsOut(r.CompanySizes), CompanyOwnership: toCountRowsOut(r.CompanyOwnership),
		TopRequirements: convReqs(r.TopRequirements), ProfileGaps: convReqs(r.ProfileGaps),
		OutcomeGroups: mapped(r.OutcomeGroups, func(g jobs.OutcomeGroup) OutcomeGroupOut { return OutcomeGroupOut(g) }),
	}
	for _, f := range r.Funnel {
		out.Funnel = append(out.Funnel, FunnelStepOut{Label: f.Label, Count: f.Count, ShareOfTop: f.ShareOfTop, SharePrev: f.SharePrev})
	}
	for _, w := range r.Weekly {
		out.Weekly = append(out.Weekly, WeeklyPointOut{WeekStart: w.WeekStart, Label: w.Label, Count: w.Count})
	}
	for _, sb := range r.ScoreBands {
		out.ScoreBands = append(out.ScoreBands, ScoreBandOut{Label: sb.Label, Low: sb.Low, Count: sb.Count, Meaning: sb.Meaning})
	}
	for _, a := range r.VariantArms {
		out.VariantArms = append(out.VariantArms, VariantArmOut{Name: a.Name, Unlabelled: a.Unlabelled, N: a.N, Heard: a.Heard, Screening: a.Screening, Interview: a.Interview, Offer: a.Offer, Rejected: a.Rejected, Rate: a.Rate, CILow: a.CILow, CIHigh: a.CIHigh, Enough: a.Enough})
	}
	for _, c := range r.VariantCompares {
		out.VariantCompares = append(out.VariantCompares, VariantCompareOut{Base: c.Base, Other: c.Other, DiffPct: c.DiffPct, LoPct: c.LoPct, HiPct: c.HiPct, Tone: c.Tone, Verdict: c.Verdict})
	}
	for _, v := range r.VariantApps {
		out.VariantApps = append(out.VariantApps, VariantAppRowOut{JobID: v.JobID, Company: v.Company, Title: v.Title, Status: v.Status, Variant: v.Variant, Applied: v.Applied})
	}
	return out
}
