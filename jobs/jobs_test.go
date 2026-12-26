//go:build !js || !wasm

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

func openTempStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSampleDataAndKanbanStages(t *testing.T) {
	ctx := context.Background()
	s := openTempStore(t)

	n, err := s.LoadSampleData(ctx)
	if err != nil {
		t.Fatalf("LoadSampleData: %v", err)
	}
	if n != 6 {
		t.Fatalf("expected 6 sample jobs, got %d", n)
	}
	// Second call must refuse non-empty DB
	if _, err := s.LoadSampleData(ctx); err == nil {
		t.Fatal("expected error loading sample data into non-empty DB")
	}

	res, err := s.QueryJobs(ctx, FilterQuery{Sort: "score", Direction: "desc"})
	if err != nil {
		t.Fatalf("QueryJobs: %v", err)
	}
	if res.Total != 6 {
		t.Fatalf("expected 6 jobs, got %d", res.Total)
	}
	if res.Stats.TotalLeads != 6 {
		t.Fatalf("expected TotalLeads=6, got %d", res.Stats.TotalLeads)
	}

	// Move first job across Kanban stages and verify DB synchronization
	jobID := res.Jobs[0].ID
	st, err := s.MoveJobStage(ctx, jobID, StageApplied)
	if err != nil {
		t.Fatalf("MoveJobStage: %v", err)
	}
	if st != "Applied" {
		t.Fatalf("expected Applied, got %q", st)
	}
	detail, err := s.GetJobDetail(ctx, jobID)
	if err != nil {
		t.Fatalf("GetJobDetail: %v", err)
	}
	if detail.Job.Status != "Applied" || detail.Job.Stage != StageApplied {
		t.Fatalf("expected Applied/applied, got %s/%s", detail.Job.Status, detail.Job.Stage)
	}
	if detail.Job.AppliedDate == "" || detail.Job.FollowUpDate == "" {
		t.Fatalf("expected default applied_date and follow_up_date on transition to Applied")
	}
	if len(detail.Events) == 0 {
		t.Fatalf("expected status change event recorded")
	}

	// Test bulk dismiss and restore
	cnt, err := s.BulkUpdateJobs(ctx, []int64{jobID}, "dismiss", "")
	if err != nil || cnt != 1 {
		t.Fatalf("BulkUpdateJobs dismiss: cnt=%d err=%v", cnt, err)
	}
	res2, err := s.QueryJobs(ctx, FilterQuery{})
	if err != nil || res2.Total != 5 {
		t.Fatalf("expected 5 non-dismissed jobs, got %d (err=%v)", res2.Total, err)
	}
	if _, err := s.BulkUpdateJobs(ctx, []int64{jobID}, "restore", ""); err != nil {
		t.Fatalf("BulkUpdateJobs restore: %v", err)
	}
}

func TestATSCheckDiffAndExports(t *testing.T) {
	prof := Profile{
		Fields: map[string]string{
			"name":     "Earl Cameron",
			"email":    "earl@example.com",
			"phone":    "555-234-5678",
			"location": "Miami, FL",
		},
		Experience: []ProfileEntry{
			{Title: "Senior Engineer", Org: "Acme Corp", Start: "2022-01", Bullets: "Built Go services handling 10,000 req/s with PostgreSQL and Kubernetes.", OnResume: true},
		},
		Skills: []ProfileEntry{
			{Title: "Languages", Bullets: "Go, TypeScript, SQL", OnResume: true},
		},
	}

	badResume := `Earl Cameron
Engineer
Miami, FL | x.com/earl
EDUCATION
B.S. in Computer Science
EXPERIENCE
Senior Engineer, Acme Corp | 2022 – Present
- Responsible for building I helped with things`

	badChk := CheckResume(badResume, prof, "Go, PostgreSQL", "Kubernetes")
	if badChk.OK {
		t.Fatalf("expected hard blockers for degree, twitter, missing email")
	}
	if len(badChk.Errors) < 3 {
		t.Fatalf("expected >= 3 hard errors, got %v", badChk.Errors)
	}

	goodResume := `Earl Cameron
Senior Software Engineer
Miami, FL | earl@example.com | 555-234-5678 | github.com/earl

SUMMARY
Backend engineer specializing in Go, PostgreSQL, and distributed systems.

EXPERIENCE
Senior Engineer, Acme Corp | Jan 2022 – Present
- Built Go services handling 10,000 req/s backed by PostgreSQL and Kubernetes.

SKILLS
Languages: Go, TypeScript, SQL
Platforms: PostgreSQL, Kubernetes`

	goodChk := CheckResume(goodResume, prof, "Go, PostgreSQL", "Kubernetes")
	if !goodChk.OK {
		t.Fatalf("expected clean ATS pass, got errors: %v", goodChk.Errors)
	}
	if len(goodChk.MatchedSkills) != 2 {
		t.Fatalf("expected 2 matched required skills, got %v", goodChk.MatchedSkills)
	}
	if len(goodChk.Passes) == 0 {
		t.Fatal("expected non-empty Passes list")
	}

	// Diff check
	diffs := DiffResume(badResume, goodResume)
	if len(diffs) == 0 {
		t.Fatal("expected non-empty resume diff")
	}

	// PDF generation
	pdfBytes, pages, _, err := RenderResumePDF(goodResume, "Earl Cameron Resume", "Earl Cameron")
	if err != nil {
		t.Fatalf("RenderResumePDF: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatal("expected valid %PDF- header")
	}
	if pages != 1 {
		t.Fatalf("expected 1 page, got %d", pages)
	}

	// DOCX generation + upload parse round-trip
	docxBytes, err := RenderResumeDOCX(goodResume, "Earl Cameron Resume", "Earl Cameron")
	if err != nil {
		t.Fatalf("RenderResumeDOCX: %v", err)
	}
	if !bytes.HasPrefix(docxBytes, []byte("PK\x03\x04")) {
		t.Fatal("expected valid ZIP/DOCX header")
	}
	parsed, err := ParseUploadedResume("resume.docx", docxBytes)
	if err != nil {
		t.Fatalf("ParseUploadedResume docx: %v", err)
	}
	if !strings.Contains(parsed, "Earl Cameron") || !strings.Contains(parsed, "PostgreSQL") {
		t.Fatalf("parsed DOCX missing content: %q", parsed)
	}
}

func TestExportImportSQLiteAndAnalytics(t *testing.T) {
	ctx := context.Background()
	s := openTempStore(t)
	if _, err := s.LoadSampleData(ctx); err != nil {
		t.Fatalf("LoadSampleData: %v", err)
	}
	// Plant a secret setting to confirm export strips it
	_, _ = s.conn().ExecContext(ctx, `INSERT INTO tracker_settings(key,value) VALUES('mcp_http_token','super-secret-value')`)

	exported, err := s.ExportSQLite(ctx)
	if err != nil {
		t.Fatalf("ExportSQLite: %v", err)
	}
	if !bytes.HasPrefix(exported, sqliteMagic) {
		t.Fatal("exported bytes do not start with SQLite magic")
	}
	if bytes.Contains(exported, []byte("super-secret-value")) {
		t.Fatal("exported SQLite leaked secret mcp_http_token")
	}

	// Import into a second fresh store
	s2 := openTempStore(t)
	jc, ac, err := s2.ImportSQLite(ctx, exported)
	if err != nil {
		t.Fatalf("ImportSQLite: %v", err)
	}
	if jc != 6 || ac != 3 {
		t.Fatalf("expected 6 jobs and 3 apps imported, got %d and %d", jc, ac)
	}

	rep, err := s2.ComputeAnalytics(ctx)
	if err != nil {
		t.Fatalf("ComputeAnalytics: %v", err)
	}
	if rep.TotalLeads != 6 || rep.AppliedCount != 3 {
		t.Fatalf("unexpected analytics: total=%d applied=%d", rep.TotalLeads, rep.AppliedCount)
	}
	if len(rep.Funnel) != 6 || len(rep.Weekly) != 12 {
		t.Fatalf("unexpected funnel/weekly shapes: %d / %d", len(rep.Funnel), len(rep.Weekly))
	}
}

func TestMCPAuthAndAuditLog(t *testing.T) {
	ctx := context.Background()
	blogDir := t.TempDir()
	bs, err := blog.Open(blogDir)
	if err != nil {
		t.Fatalf("blog.Open: %v", err)
	}
	t.Cleanup(func() { _ = bs.Close() })

	js := openTempStore(t)
	if _, err := js.LoadSampleData(ctx); err != nil {
		t.Fatalf("LoadSampleData: %v", err)
	}

	jobsTok, info, err := bs.CreateToken(ctx, "Claude MCP", []string{blog.ScopeJobsMCP}, 0)
	if err != nil {
		t.Fatalf("CreateToken jobs:mcp: %v", err)
	}
	watchTok, _, err := bs.CreateToken(ctx, "Watch CLI", []string{blog.ScopeWatchUpload}, 0)
	if err != nil {
		t.Fatalf("CreateToken watch:upload: %v", err)
	}

	handler := js.MCPHandler(bs, nil)

	// 1. Missing Authorization -> 401
	req := httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Wrong scope token (watch:upload) -> 401
	req = httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+watchTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with watch:upload token, got %d", rec.Code)
	}

	// 3. Valid jobs:mcp token -> initialize + tools/call
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`
	req = httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader(initBody))
	req.Header.Set("Authorization", "Bearer "+jobsTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		body, _ := io.ReadAll(rec.Body)
		t.Fatalf("expected 200 on initialize, got %d: %s", rec.Code, string(body))
	}
	sessionID := rec.Header().Get("Mcp-Session-Id")

	callBody := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_jobs","arguments":{"query":"Brightwater"}}}`
	req = httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader(callBody))
	req.Header.Set("Authorization", "Bearer "+jobsTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		body, _ := io.ReadAll(rec.Body)
		t.Fatalf("expected 200 on tools/call, got %d: %s", rec.Code, string(body))
	}
	if !strings.Contains(rec.Body.String(), "Brightwater Analytics") {
		t.Fatalf("expected Brightwater Analytics in tool output, got: %s", rec.Body.String())
	}

	// Verify audit log captured the call with token prefix
	ds, err := js.DataSummary(ctx)
	if err != nil {
		t.Fatalf("DataSummary: %v", err)
	}
	if len(ds.MCPAudit) == 0 {
		t.Fatal("expected mcp_audit_log entry after tools/call")
	}
	if ds.MCPAudit[0].Tool != "search_jobs" || ds.MCPAudit[0].TokenPrefix != info.Prefix || !ds.MCPAudit[0].OK {
		b, _ := json.Marshal(ds.MCPAudit[0])
		t.Fatalf("unexpected audit entry: %s", string(b))
	}
}

func TestRealJobSearchSQLiteCompatibility(t *testing.T) {
	realDB := filepath.Join("..", "data", "jobs", "jobs.db")
	if _, err := os.Stat(realDB); err != nil {
		t.Skip("real data/jobs/jobs.db not present")
	}
	// Copy to temp dir so we never mutate the live file in tests
	b, err := os.ReadFile(realDB)
	if err != nil {
		t.Fatalf("read real db: %v", err)
	}
	tmpDB := filepath.Join(t.TempDir(), "jobs.db")
	if err := os.WriteFile(tmpDB, b, 0o640); err != nil {
		t.Fatalf("write temp db: %v", err)
	}
	s, err := OpenFile(context.Background(), tmpDB, t.TempDir())
	if err != nil {
		t.Fatalf("OpenFile on real job_search.sqlite3: %v", err)
	}
	defer s.Close()

	res, err := s.QueryJobs(context.Background(), FilterQuery{})
	if err != nil {
		t.Fatalf("QueryJobs on real DB: %v", err)
	}
	if res.Total < 100 {
		t.Fatalf("expected real DB to contain >= 100 jobs, got %d", res.Total)
	}
	detail, err := s.GetJobDetail(context.Background(), res.Jobs[0].ID)
	if err != nil {
		t.Fatalf("GetJobDetail on real DB: %v", err)
	}
	if detail.Job.Company == "" {
		t.Fatal("expected company on real job")
	}
	prof, err := s.LoadProfile(context.Background())
	if err != nil {
		t.Fatalf("LoadProfile on real DB: %v", err)
	}
	if prof.Fields["name"] == "" {
		t.Fatal("expected real profile name to load")
	}
	rep, err := s.ComputeAnalytics(context.Background())
	if err != nil {
		t.Fatalf("ComputeAnalytics on real DB: %v", err)
	}
	if rep.TotalLeads != res.Total {
		t.Fatalf("analytics total %d != query total %d", rep.TotalLeads, res.Total)
	}
}
