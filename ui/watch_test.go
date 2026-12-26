//go:build !js || !wasm

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/watch"
)

func setupWatchTest(t *testing.T) (*watch.Store, *blog.Store, string, http.Handler) {
	t.Helper()
	blogStore, ownerTok := setupWorkspaceTestStore(t)
	ws, err := watch.Open(t.TempDir())
	if err != nil {
		t.Fatalf("watch.Open: %v", err)
	}
	UseWatch(ws)
	t.Cleanup(func() {
		UseWatch(nil)
		_ = ws.Close()
	})
	handler := AdminSession(WatchFiles(NewApp().Handler()))
	return ws, blogStore, ownerTok, handler
}

func TestWatchGuestCookieCannotAccessOwnerPaths(t *testing.T) {
	ws, _, ownerTok, h := setupWatchTest(t)
	ctx := context.Background()

	// Owner creates a room.
	if _, err := ws.CreateOrJoinRoom(ctx, watch.CreateOrJoinOptions{
		Name: "Earl", CustomCode: "friday-film", IsOwner: true,
	}); err != nil {
		t.Fatalf("create room: %v", err)
	}

	// Guest joins room via HTTP and receives ec_watch_guest cookie.
	joinReq := httptest.NewRequest(http.MethodPost, "/watch/api/rooms", strings.NewReader(`{"name":"Maya","roomId":"friday-film"}`))
	joinRec := httptest.NewRecorder()
	h.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("guest join failed: %d %s", joinRec.Code, joinRec.Body.String())
	}
	var guestCookie *http.Cookie
	for _, c := range joinRec.Result().Cookies() {
		if c.Name == watch.GuestCookie {
			guestCookie = c
		}
	}
	if guestCookie == nil {
		t.Fatalf("expected %s cookie", watch.GuestCookie)
	}

	// Guest cookie CANNOT access any owner workspace path — must redirect to /admin/login!
	for _, p := range []string{"/hub", "/admin", "/admin/posts", "/admin/security", "/chat", "/jobs", "/watch/admin"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.AddCookie(guestCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
			t.Errorf("guest cookie on %s: got status=%d loc=%q, want 303 -> /admin/login", p, rec.Code, rec.Header().Get("Location"))
		}
	}

	// Guest cookie CANNOT access /watch/api/admin (401).
	req := httptest.NewRequest(http.MethodGet, "/watch/api/admin", nil)
	req.AddCookie(guestCookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("guest cookie on /watch/api/admin: got %d, want 401", rec.Code)
	}

	// Guest cookie CAN render EN & ES watch pages and fetch their joined room API.
	for _, p := range []string{"/watch", "/es/watch", "/watch/friday-film", "/es/watch/friday-film", "/watch/api/rooms/friday-film"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.AddCookie(guestCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("guest GET %s: got %d", p, rec.Code)
		}
	}

	// Owner ec_admin cookie CAN render /watch/admin inside workspaceShell.
	adminReq := httptest.NewRequest(http.MethodGet, "/watch/admin", nil)
	adminReq.AddCookie(&http.Cookie{Name: AdminCookie, Value: ownerTok})
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusOK || !strings.Contains(adminRec.Body.String(), "Watch Admin") {
		t.Errorf("owner GET /watch/admin: code=%d", adminRec.Code)
	}
}

func TestWatchScopedBearerUploadAndHubSummary(t *testing.T) {
	ws, blogStore, ownerTok, h := setupWatchTest(t)
	ctx := context.Background()
	t.Setenv("FFPROBE_PATH", "nonexistent-ffprobe-for-test")

	// Mint a watch:upload token in blog.Store and upload a video via POST /watch/api/upload.
	rawTok, _, err := blogStore.CreateToken(ctx, "CLI Uploader", []string{blog.ScopeWatchUpload}, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	upReq := httptest.NewRequest(http.MethodPost, "/watch/api/upload?name=screening-test.mp4", strings.NewReader("fake-video-bytes"))
	upReq.Header.Set("Authorization", "Bearer "+rawTok)
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("bearer upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	// Mint a jobs:mcp-only token and verify it is REJECTED on /watch/api/upload.
	wrongTok, _, err := blogStore.CreateToken(ctx, "MCP Only", []string{blog.ScopeJobsMCP}, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateToken wrong scope: %v", err)
	}
	badReq := httptest.NewRequest(http.MethodPost, "/watch/api/upload?name=nope.mp4", strings.NewReader("fake"))
	badReq.Header.Set("Authorization", "Bearer "+wrongTok)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("jobs:mcp token must not upload to watch: got %d", badRec.Code)
	}

	// Lock site & create room, then confirm HubSummary includes live Watch stats.
	_ = ws.SetSiteLocked(ctx, true)
	_, _ = ws.CreateOrJoinRoom(ctx, watch.CreateOrJoinOptions{Name: "Earl", CustomCode: "hub-stat-room", IsOwner: true})

	hubReq := httptest.NewRequest(http.MethodPost, "/_fw/rpc/hub.summary", strings.NewReader(`{}`))
	hubReq.Header.Set("Content-Type", "application/json")
	hubReq.Header.Set("Sec-Fetch-Site", "same-origin")
	hubReq.AddCookie(&http.Cookie{Name: AdminCookie, Value: ownerTok})
	hubRec := httptest.NewRecorder()
	h.ServeHTTP(hubRec, hubReq)
	body := hubRec.Body.String()
	if hubRec.Code != http.StatusOK || !strings.Contains(body, `"watchLocked":true`) || !strings.Contains(body, `"watchRooms":1`) {
		t.Fatalf("hub.summary missing live watch stats: %d %s", hubRec.Code, body)
	}
}

// A guest's page has no trace of the owner's way back.
func TestWatchGuestsSeeNoWorkspace(t *testing.T) {
	_, _, _, h := setupWatchTest(t)
	for _, p := range []string{"/watch", "/es/watch", "/watch/friday-film"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		body := bodyOf(w.Body.String())
		for _, trace := range []string{`data-ec="ws-return"`, `data-ec="ws-header"`, `href="/hub"`, `href="/watch/admin"`} {
			if strings.Contains(body, trace) {
				t.Errorf("guest GET %s has %s", p, trace)
			}
		}
	}
}

func TestWatchInviteLinkAndPrefill(t *testing.T) {
	if got := watchInviteURL("en", "movie-night"); got != "/watch?code=movie-night" {
		t.Fatalf("en invite URL = %q, want /watch?code=movie-night", got)
	}
	if got := watchInviteURL("es", "cine-noche"); got != "/es/watch?code=cine-noche" {
		t.Fatalf("es invite URL = %q, want /es/watch?code=cine-noche", got)
	}
	_, _, _, h := setupWatchTest(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/watch?code=movie-night", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /watch?code=movie-night status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "movie-night") {
		t.Fatalf("GET /watch?code=movie-night did not prefill room code on ticket")
	}
}
