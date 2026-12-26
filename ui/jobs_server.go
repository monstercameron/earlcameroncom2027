//go:build !js || !wasm

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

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
	case errors.Is(err, jobs.ErrNotFound):
		return rpc.Error(http.StatusNotFound, "not_found", "Record not found.")
	default:
		return internal(ctx, op, err)
	}
}

// JobsHTTPMiddleware handles owner-gated file endpoints (/jobs/export, /jobs/import,
// /jobs/resume/*, /jobs/upload-base-resume). Must run INSIDE ui.AdminSession.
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
		}
		next.ServeHTTP(w, r)
	})
}

// JobsMCPMiddleware serves /jobs/mcp using jobs:mcp Bearer tokens (or authenticated
// owner session). Must run OUTSIDE ui.AdminSession so Bearer clients don't get
// redirected to /admin/login!
func JobsMCPMiddleware(next http.Handler) http.Handler {
	var mcpHandler http.Handler
	var boundStore *jobs.Store
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jobs/mcp" || jobsBackend == nil {
			next.ServeHTTP(w, r)
			return
		}
		if mcpHandler == nil || boundStore != jobsBackend {
			boundStore = jobsBackend
			mcpHandler = jobsBackend.MCPHandler(blogBackend.store, func(req *http.Request) bool {
				if blogBackend.store == nil {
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
		w.Header().Set("Cache-Control", "no-store")
		mcpHandler.ServeHTTP(w, r)
	})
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
	if !sessionOf(r.Context()).ok {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "Could not parse upload form", http.StatusBadRequest)
		return
	}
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
	if ext == ".zip" {
		n, err := jobsBackend.ImportApplicationsZip(data)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "kind": "zip", "files": n, "message": fmt.Sprintf("Extracted %d application file(s).", n)})
		return
	}
	jc, ac, err := jobsBackend.ImportSQLite(r.Context(), data)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "kind": "sqlite", "jobs": jc, "applications": ac, "message": fmt.Sprintf("Imported %d jobs and %d applications.", jc, ac)})
}

func handleJobsUploadBaseResume(w http.ResponseWriter, r *http.Request) {
	if !sessionOf(r.Context()).ok {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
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
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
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
	tail := strings.TrimPrefix(r.URL.Path, "/jobs/resume/")
	stem, ext, ok := strings.Cut(tail, ".")
	if !ok {
		http.NotFound(w, r)
		return
	}
	ext = strings.ToLower(ext)
	var content, name, title string
	if stem == "base" {
		prof, err := jobsBackend.LoadProfile(r.Context())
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
			Industries: res.Industries,
			Priorities: res.Priorities,
		}
		for _, j := range res.Jobs {
			out.Jobs = append(out.Jobs, toJobCardBrief(j))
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
		return toJobDetailOut(d), nil
	})

	rpc.Handle(API, JobsTriage, func(ctx context.Context, in JobsTriageIn) (JobsTriageOut, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return JobsTriageOut{}, err
		}
		list, counts, err := s.TriageQueue(ctx, in.Stage, in.Q, in.MinScore)
		if err != nil {
			return JobsTriageOut{}, jobsRPCErr(ctx, "jobs.triage", err)
		}
		out := JobsTriageOut{Jobs: make([]JobCardOut, 0, len(list)), Counts: counts}
		for _, j := range list {
			out.Jobs = append(out.Jobs, toJobCardOut(j))
		}
		return out, nil
	})

	rpc.Handle(API, JobsCreate, func(ctx context.Context, in JobCreateIn) (int64, error) {
		s, err := jobsStore(ctx)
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
		return id, nil
	})

	rpc.Handle(API, JobsUpdate, func(ctx context.Context, in JobUpdateIn) (struct{}, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return struct{}{}, err
		}
		err = s.UpdateApplication(ctx, jobs.UpdateAppIn{
			JobID: in.JobID, Status: in.Status, Priority: in.Priority,
			AppliedDate: in.AppliedDate, FollowUpDate: in.FollowUpDate,
			NextAction: in.NextAction, Contact: in.Contact, Notes: in.Notes,
			Feeling: in.Feeling, FeelingNotes: in.FeelingNotes, ResumeVariant: in.ResumeVariant,
		})
		if err != nil {
			return struct{}{}, jobsRPCErr(ctx, "jobs.update", err)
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

	rpc.Handle(API, JobsBulk, func(ctx context.Context, in JobBulkIn) (int, error) {
		s, err := jobsStore(ctx)
		if err != nil {
			return 0, err
		}
		n, err := s.BulkUpdateJobs(ctx, in.IDs, in.Action, in.Value)
		if err != nil {
			return 0, jobsRPCErr(ctx, "jobs.bulk", err)
		}
		return n, nil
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
		d, err := s.GetJobDetail(ctx, in.JobID)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc", err)
		}
		prof, err := s.LoadProfile(ctx)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc.profile", err)
		}
		docID, err := s.SaveDocument(ctx, in.JobID, in.RecordID, in.Kind, in.Title, in.Content)
		if err != nil {
			return JobDocSavedOut{}, jobsRPCErr(ctx, "jobs.saveDoc", err)
		}
		if strings.TrimSpace(in.Variant) != "" {
			_ = s.SetResumeVariant(ctx, in.JobID, in.Variant)
		}
		reqStr, prefStr := combinedSkills(d)
		chk := jobs.CheckResume(in.Content, prof, reqStr, prefStr)
		if chk.OK && (in.Kind == "" || in.Kind == "Resume") {
			_, _ = jobs.ExportResumeFiles(s.AppsDir(), prof.Fields["name"], d.Job.Company, in.JobID, in.Content)
		}
		return JobDocSavedOut{
			DocumentID: docID,
			Check:      toResumeCheckOut(chk),
			Diff:       toResumeDiffOut(jobs.DiffResume(d.BaseResume, in.Content)),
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
		prof, err := s.LoadProfile(ctx)
		if err != nil {
			return JobAuditOut{}, jobsRPCErr(ctx, "jobs.audit.profile", err)
		}
		var reqStr, prefStr, base string
		base = prof.BaseResume
		if strings.TrimSpace(base) == "" {
			base = prof.GeneratedText
		}
		if in.JobID > 0 {
			if d, err := s.GetJobDetail(ctx, in.JobID); err == nil {
				reqStr, prefStr = combinedSkills(d)
			}
		}
		chk := jobs.CheckResume(in.Content, prof, reqStr, prefStr)
		return JobAuditOut{
			Check: toResumeCheckOut(chk),
			Diff:  toResumeDiffOut(jobs.DiffResume(base, in.Content)),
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
					Remote: m.Remote, Published: m.Published, Repost: m.Repost, JobID: m.JobID,
				})
			}
			out.Searches = append(out.Searches, EmployerSearchOut{
				ID: es.ID, Name: es.Name, Company: es.Company, Provider: es.Provider,
				Slug: es.Slug, Keywords: es.Keywords, Location: es.Location, Remote: es.Remote,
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
		id, err := s.SaveEmployerSearch(ctx, in.ID, in.Name, in.Company, in.BoardURL, in.Keywords, in.Location, in.Remote, in.Days)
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
}

func combinedSkills(d jobs.JobDetail) (string, string) {
	reqStr, prefStr := d.Job.SkillsRequired, d.Job.SkillsPreferred
	for _, r := range d.Requirements {
		if r.Required {
			reqStr = strings.TrimSpace(reqStr + "\n" + r.Name)
		} else {
			prefStr = strings.TrimSpace(prefStr + "\n" + r.Name)
		}
	}
	return reqStr, prefStr
}

func toJobsStatsOut(st jobs.HubStats) JobsStatsOut {
	return JobsStatsOut{
		TotalLeads: st.TotalLeads, ActivePipeline: st.ActivePipeline, Preparing: st.Preparing,
		Applied: st.Applied, Screening: st.Screening, Interviewing: st.Interviewing, Offers: st.Offers,
		OverdueFollowUps: st.OverdueFollowUps, DueThisWeek: st.DueThisWeek,
		UpcomingInterview: st.UpcomingInterview, UnreviewedLeads: st.UnreviewedLeads,
	}
}

// toJobCardBrief is a card without the posting's prose, for the board and the
// list. They never show it, and with a few hundred jobs it was most of a
// 600 kB answer. The drawer and the job's own page ask for the whole record.
func toJobCardBrief(j jobs.Job) JobCardOut {
	c := toJobCardOut(j)
	c.CompensationNotes, c.LocationEligibility, c.ScoreExplanation = "", "", ""
	c.Notes, c.FitNotes, c.GapsQuestions = "", "", ""
	c.SkillsRequired, c.SkillsPreferred, c.Responsibilities, c.Benefits = "", "", "", ""
	c.ExperienceRequired, c.EducationReq, c.PostingStatus, c.URL = "", "", "", ""
	c.MatchedSkills = nil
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
		FollowUpDate: j.FollowUpDate, FollowUpState: j.FollowUpState, FollowUpInDays: j.FollowUpInDays, Deadline: j.Deadline,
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
		reqs = append(reqs, ReqEvidenceOut{Requirement: r.Requirement, Priority: r.Priority, Status: r.Status, Snippet: snip})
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
		Submissions:     make([]JobSubmissionOut, 0, len(d.Submissions)),
		PostingChecks:   make([]PostingCheckOut, 0, len(d.PostingChecks)),
		Answers:         make([]JobAnswerOut, 0, len(d.Answers)),
		AnswersComplete: d.AnswersComplete,
		Requirements:    make([]JobReqOut, 0, len(d.Requirements)),
		Credentials:     make([]JobCredMetaOut, 0, len(d.Credentials)),
		BaseResume:      d.BaseResume,
		StandingAnswers: d.StandingAnswers,
		DuplicateJobIDs: d.DuplicateJobIDs,
		Prep: JobPrepOut{
			Round: d.Prep.Round, Scheduled: d.Prep.Scheduled, Questions: d.Prep.Questions,
			Examples: make([]JobPrepExampleOut, 0, len(d.Prep.Examples)),
		},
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
	for _, s := range d.Submissions {
		fs := make([]JobSubFileOut, 0, len(s.Files))
		for _, f := range s.Files {
			fs = append(fs, JobSubFileOut{Kind: f.Kind, Filename: f.Filename, SizeBytes: f.SizeBytes})
		}
		out.Submissions = append(out.Submissions, JobSubmissionOut{ID: s.ID, SubmissionKey: s.SubmissionKey, SubmittedAt: s.SubmittedAt, Confirmation: s.Confirmation, ResumeName: s.ResumeName, LetterName: s.LetterName, Answers: s.Answers, Files: fs})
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
	for _, ex := range d.Prep.Examples {
		out.Prep.Examples = append(out.Prep.Examples, JobPrepExampleOut{Source: ex.Source, Bullet: ex.Bullet, Score: ex.Score})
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

func toJobAnalyticsOut(r jobs.AnalyticsReport) JobAnalyticsOut {
	convCounts := func(in []jobs.CountRow) []CountRowOut {
		out := make([]CountRowOut, 0, len(in))
		for _, x := range in {
			out = append(out, CountRowOut{Name: x.Name, Code: x.Code, Count: x.Count})
		}
		return out
	}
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
		ScreeningCount: r.ScreeningCount, InterviewCount: r.InterviewCount, OfferCount: r.OfferCount, RejectedCount: r.RejectedCount,
		ResponseRate: r.ResponseRate, ResponseCILow: r.ResponseCILow, ResponseCIHigh: r.ResponseCIHigh, ResponseNote: r.ResponseNote,
		LeadsProfiled: r.LeadsProfiled, CompaniesTotal: r.CompaniesTotal, CompaniesWithHQ: r.CompaniesWithHQ,
		HomeState: r.HomeState, OpenNationwide: r.OpenNationwide,
		Markets: convCounts(r.Markets), Arrangements: convCounts(r.Arrangements), ListingAges: convCounts(r.ListingAges),
		HQByState: convCounts(r.HQByState), HQByCountry: convCounts(r.HQByCountry), HQCities: convCounts(r.HQCities),
		OpenByState: convCounts(r.OpenByState), RemoteReach: convCounts(r.RemoteReach), OfficeCities: convCounts(r.OfficeCities),
		CompanySizes: convCounts(r.CompanySizes), CompanyOwnership: convCounts(r.CompanyOwnership),
		TopRequirements: convReqs(r.TopRequirements), ProfileGaps: convReqs(r.ProfileGaps),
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
