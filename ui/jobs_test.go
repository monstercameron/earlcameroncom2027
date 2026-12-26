//go:build !js || !wasm

package ui

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/jobs"
)

func TestJobsPagesExportsAndMCP(t *testing.T) {
	bs, cookieTok := setupWorkspaceTestStore(t)
	ctx := context.Background()

	js, err := jobs.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("jobs.Open: %v", err)
	}
	t.Cleanup(func() {
		UseJobs(nil)
		_ = js.Close()
	})
	if _, err := js.LoadSampleData(ctx); err != nil {
		t.Fatalf("LoadSampleData: %v", err)
	}
	if err := js.SaveProfileFields(ctx, map[string]string{
		"name":     "Earl Cameron",
		"email":    "earl@example.com",
		"location": "Miami, FL",
	}); err != nil {
		t.Fatalf("SaveProfileFields: %v", err)
	}
	if err := js.SetBaseResume(ctx, "Earl Cameron\nSenior Engineer\nMiami, FL | earl@example.com\n\nEXPERIENCE\nSenior Engineer, Acme | Jan 2022 – Present\n- Built Go services.\n\nSKILLS\nLanguages: Go, SQL"); err != nil {
		t.Fatalf("SetBaseResume: %v", err)
	}
	UseJobs(js)

	h := JobsMCPMiddleware(AdminSession(JobsHTTPMiddleware(NewApp().Handler())))

	// 1. All 7 Jobs views + /hub SSR render cleanly with owner session cookie
	pages := []struct {
		path    string
		contain string
	}{
		{"/hub", "Triage leads"},
		{"/jobs", "Job board"},
		{"/jobs/list", "Jobs list"},
		{"/jobs/triage", "Preparing ("},
		{"/jobs/profile", "Profile and résumé"},
		{"/jobs/metrics", "How far applications get"},
		{"/jobs/data", "Connect an assistant"},
		{"/jobs/1", "Is it still open?"},
	}
	for _, tc := range pages {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookieTok})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", tc.path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.contain) {
			t.Errorf("GET %s missing expected content %q", tc.path, tc.contain)
		}
	}

	// 2. Real PDF, DOCX, TXT downloads of base résumé
	for _, tc := range []struct {
		path   string
		prefix []byte
	}{
		{"/jobs/resume/base.pdf", []byte("%PDF-")},
		{"/jobs/resume/base.docx", []byte("PK\x03\x04")},
		{"/jobs/resume/base.txt", []byte("Earl Cameron")},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookieTok})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200 (body: %s)", tc.path, rec.Code, rec.Body.String())
		}
		if !bytes.HasPrefix(rec.Body.Bytes(), tc.prefix) {
			t.Fatalf("GET %s unexpected prefix", tc.path)
		}
	}

	// 3. SQLite Export endpoint
	req := httptest.NewRequest(http.MethodGet, "/jobs/export", nil)
	req.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookieTok})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("GET /jobs/export = %d len=%d", rec.Code, rec.Body.Len())
	}

	// 4. External MCP endpoint works WITHOUT session cookie when given a jobs:mcp Bearer token
	mcpTok, _, err := bs.CreateToken(ctx, "Test MCP", []string{blog.ScopeJobsMCP}, 0)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"ui-test","version":"1.0"}}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/jobs/mcp", strings.NewReader(initBody))
	mcpReq.Header.Set("Authorization", "Bearer "+mcpTok)
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Accept", "application/json, text/event-stream")
	mcpRec := httptest.NewRecorder()
	h.ServeHTTP(mcpRec, mcpReq)
	if mcpRec.Code != http.StatusOK {
		t.Fatalf("POST /jobs/mcp with jobs:mcp token = %d, want 200: %s", mcpRec.Code, mcpRec.Body.String())
	}

	// 5. Signed-out request to /jobs redirects to /admin/login
	anonReq := httptest.NewRequest(http.MethodGet, "/jobs", nil)
	anonRec := httptest.NewRecorder()
	h.ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusSeeOther || !strings.HasPrefix(anonRec.Header().Get("Location"), "/admin/login") {
		t.Fatalf("GET /jobs unauthenticated = %d loc=%q", anonRec.Code, anonRec.Header().Get("Location"))
	}

	// 6. Invalid job ID returns 404
	badReq := httptest.NewRequest(http.MethodGet, "/jobs/999999", nil)
	badReq.AddCookie(&http.Cookie{Name: AdminCookie, Value: cookieTok})
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusNotFound {
		t.Fatalf("GET /jobs/999999 = %d, want 404", badRec.Code)
	}
	_ = fmt.Sprint(badRec.Code)
}
