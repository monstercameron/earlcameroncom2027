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

// The owner lets a removed guest back in from Watch Admin, without entering the room.
func TestWatchAdminAllowsBack(t *testing.T) {
	ws, _, ownerTok, h := setupWatchTest(t)
	ctx := context.Background()
	if _, err := ws.CreateOrJoinRoom(ctx, watch.CreateOrJoinOptions{Name: "Earl", CustomCode: "friday-film", IsOwner: true}); err != nil {
		t.Fatal(err)
	}
	maya, err := ws.CreateOrJoinRoom(ctx, watch.CreateOrJoinOptions{Name: "Maya", RoomID: "friday-film"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.KickMember(ctx, "friday-film", maya.Member.ID, false); err != nil {
		t.Fatal(err)
	}
	removed := ws.AdminState(ctx).Rooms[0].Removed
	if len(removed) != 1 || removed[0].Name != "Maya" {
		t.Fatalf("removed: %+v", removed)
	}
	act := func(tok, member string) int {
		r := httptest.NewRequest(http.MethodPost, "/_fw/rpc/watch.adminAct", strings.NewReader(`{"action":"allowBack","roomId":"friday-film","memberId":"`+member+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if tok != "" {
			r.AddCookie(&http.Cookie{Name: AdminCookie, Value: tok})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if act("", removed[0].ID) == http.StatusOK || act(ownerTok, "") == http.StatusOK || len(ws.AdminState(ctx).Rooms[0].Removed) != 1 {
		t.Fatal("a stranger, or a request that names nobody, lets someone back in")
	}
	if code := act(ownerTok, removed[0].ID); code != http.StatusOK || len(ws.AdminState(ctx).Rooms[0].Removed) != 0 {
		t.Fatalf("allow back: %d", code)
	}
	if _, err := ws.CreateOrJoinRoom(ctx, watch.CreateOrJoinOptions{Name: "Maya", RoomID: "friday-film", SessionToken: maya.Token}); err != nil {
		t.Fatalf("Maya comes back: %v", err)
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

func TestWatchClockStep(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if d := got - want; d > 0.001 || d < -0.001 {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	near("a quick answer that agrees moves it a little", watchClockStep(1000, 1010, 40), 1002)
	near("a slow answer that could agree changes nothing", watchClockStep(1000, 1900, 2000), 1000)
	near("a phone that slept is hours out", watchClockStep(1000, 3_601_000, 60), 3_601_000)
	near("also when the network is slow", watchClockStep(1000, 3_601_000, 3000), 3_601_000)

	// On a 2G line whose trips are lopsided, the clock never ends up further out
	// than the best trip allows.
	truth, cur := 5000.0, 0.0
	for i := range 40 {
		out, back := 200.0+float64(i%5)*300, 150.0+float64(i%3)*700
		cur = watchClockStep(cur, truth+(out-back)/2, out+back)
	}
	if d := cur - truth; d > 500 || d < -500 {
		t.Errorf("after 40 measurements the clock is %v ms out", d)
	}
}

// With nothing in them the tables of Watch Admin give way to a line saying so: an
// empty table is one that screen readers trip over.
func TestWatchAdminEmpty(t *testing.T) {
	ws, _, ownerTok, h := setupWatchTest(t)
	page := func() string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/watch/admin", nil)
		r.AddCookie(&http.Cookie{Name: AdminCookie, Value: ownerTok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /watch/admin: %d", w.Code)
		}
		return bodyOf(w.Body.String())
	}
	body := page()
	if n := strings.Count(body, "<table"); n != 0 {
		t.Errorf("%d tables with nothing in them", n)
	}
	for _, say := range []string{"No rooms are open", "No videos yet"} {
		if !strings.Contains(body, say) {
			t.Errorf("the page doesn't say %q", say)
		}
	}
	if _, err := ws.CreateOrJoinRoom(t.Context(), watch.CreateOrJoinOptions{Name: "Earl", CustomCode: "friday-film", IsOwner: true}); err != nil {
		t.Fatal(err)
	}
	body = page()
	if n := strings.Count(body, "<table"); n != 1 || strings.Contains(body, "No rooms are open") || !strings.Contains(body, "friday-film") {
		t.Errorf("with one room: %d tables", n)
	}
}

// The owner and the guests of one browser each find their own name again.
func TestWatchNames(t *testing.T) {
	if watchNameKey(true) == watchNameKey(false) {
		t.Fatal("a guest would be offered the owner's name")
	}
	if got := watchNameFor(false); got != "" {
		t.Errorf("a new guest starts as %q", got)
	}
	for in, want := range map[string]string{" Ana \n María ": "Ana María", "": "", "a\xffb": "ab", strings.Repeat("ñ", 40): strings.Repeat("ñ", 32)} {
		if got := watchTidyName(in); got != want {
			t.Errorf("%q is kept as %q", in, got)
		}
	}
}

// The focus goes to the first thing left to do, and Enter does the rest.
func TestWatchDoorFocus(t *testing.T) {
	for _, c := range []struct {
		code, name string
		pin        bool
		want       string
	}{
		{"", "", false, watchCodeField},
		{"", "Maya", true, watchCodeField},
		{"movie-night", "", true, watchNameInput},
		{"movie-night", "  ", false, watchNameInput},
		{"movie-night", "Maya", true, watchPinInput},
		{"movie-night", "Maya", false, watchJoinBtn},
	} {
		if got := watchDoorFocus(c.code, c.name, c.pin); got != c.want {
			t.Errorf("code %q, name %q, PIN %v: %s", c.code, c.name, c.pin, got)
		}
	}
	for code, want := range map[string]string{"pin_required": watchPinInput, "pin_wrong": watchPinInput, "name_taken": watchNameInput, "room_not_found": watchCodeField, "network": ""} {
		if got := watchErrField(code); got != want {
			t.Errorf("%s points at %q", code, got)
		}
	}
}

func TestWatchKeptSound(t *testing.T) {
	full := watchSound{Volume: 1}
	for raw, want := range map[string]watchSound{
		`{"volume":0.35,"muted":true}`: {Volume: 0.35, Muted: true},
		`{"volume":0,"muted":true}`:    {Muted: true},
		`{"muted":true}`:               {Volume: 1, Muted: true},
		"":                             full, "null": full, "loud": full, `{"volume":7}`: full, `{"volume":-1}`: full, `{"volume":"x","muted":true}`: full,
	} {
		if got := readWatchSound(raw); got != want {
			t.Errorf("%q reads as %+v", raw, got)
		}
	}
}

// A choice of subtitles is one of language: it holds in the next video, whose
// tracks come in another order, and waits out one that doesn't have it.
func TestWatchSubtitleChoice(t *testing.T) {
	one := []watch.CaptionRef{{Lang: "en", Label: "English"}, {Lang: "es", Label: "Spanish"}, {Lang: "es", Label: "Spanish (forced)"}}
	two := []watch.CaptionRef{{Lang: "es-MX", Label: "Spanish"}, {Lang: "en", Label: "English"}}
	three := []watch.CaptionRef{{Lang: "fr", Label: "French"}}

	s := chooseTrack(defaultWatchSubSettings(), one, 2)
	for _, c := range []struct {
		what   string
		tracks []watch.CaptionRef
		want   int
	}{{"the same video", one, 2}, {"another order", two, 0}, {"without it", three, -2}, {"no subtitles", nil, -2}, {"back again", one, 2}} {
		if s = settleTrack(cleanSubSettings(s), c.tracks); s.TrackIndex != c.want {
			t.Errorf("%s: track %d, want %d", c.what, s.TrackIndex, c.want)
		}
	}
	if off := settleTrack(chooseTrack(s, one, -1), two); off.TrackIndex != -1 {
		t.Errorf("off came back as %d", off.TrackIndex)
	}
	if auto := settleTrack(chooseTrack(s, one, -2), one); auto.TrackIndex != -2 {
		t.Errorf("auto became %d", auto.TrackIndex)
	}
	// Kept before languages were: which one track 1 was, nobody knows.
	old := defaultWatchSubSettings()
	old.TrackIndex = 1
	if got := settleTrack(old, two); got.TrackIndex != -2 {
		t.Errorf("an old index picks track %d", got.TrackIndex)
	}
	if p := applySubPreset(chooseTrack(s, one, 1), "default"); p.Lang != "es" || p.TrackIndex != 1 {
		t.Errorf("a look changed the language: %+v", p)
	}
}

func TestWatchSkip(t *testing.T) {
	var s watchSkip
	for _, c := range []struct {
		at, by float64
		going  bool
		text   string
		to     float64
	}{
		{10, 5, false, "+5 s", 15},
		{15, 5, true, "+10 s", 20},
		{20, 30, true, "+40 s", 50},
		{50, -5, true, "−5 s", 45},       // turning round starts again
		{45.25, 5, false, "+5 s", 50.25}, // so does a pause
		{98, 5, false, "+2 s", 100},
		{100, 5, false, "+0 s", 100},
		{3, -5, false, "−3 s", 0},
	} {
		s = s.add(c.at, c.by, 100, c.going)
		if s.text() != c.text || s.To != c.to {
			t.Errorf("%v from %v: %s to %v, want %s to %v", c.by, c.at, s.text(), s.To, c.text, c.to)
		}
	}
	if got := (watchSkip{From: 70, To: 80}).say("en"); got != "Forward 10 seconds, now at 1:20" {
		t.Error(got)
	}
	if got := (watchSkip{From: 81, To: 80}).say("es"); got != "Atrás 1 segundo, ahora en 1:20" {
		t.Error(got)
	}
}
