//go:build !js || !wasm

package watch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func openTestStore(t *testing.T, opts ...Option) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, opts...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func seedTestMedia(t *testing.T, s *Store, name string, content []byte) MediaRecord {
	t.Helper()
	// Exercise graceful fallback when ffprobe is unavailable on synthetic byte fixtures.
	t.Setenv("FFPROBE_PATH", "nonexistent-ffprobe-for-test")
	p := filepath.Join(s.MediaDir(), name)
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}
	if _, err := s.ScanLibrary(context.Background()); err != nil {
		t.Fatalf("ScanLibrary: %v", err)
	}
	id := MediaIDFromRelPath(name)
	// Ensure deterministic non-zero duration for tests even when ffprobe is absent.
	_, _ = s.db.Exec(`UPDATE media SET duration = 120 WHERE id = ?`, id)
	rec, ok := s.GetMediaRecord(context.Background(), id)
	if !ok {
		t.Fatalf("media %s not indexed", name)
	}
	return rec
}

func TestPlaybackPositionAndClockMath(t *testing.T) {
	pb := Playback{Playing: true, Position: 10.0, AnchorAt: 1000, Revision: 1}
	if got := PlaybackPosition(pb, 500, 120); got != 10.0 {
		t.Fatalf("before anchorAt: got %v, want 10.0", got)
	}
	if got := PlaybackPosition(pb, 3500, 120); got != 12.5 {
		t.Fatalf("2.5s after anchorAt: got %v, want 12.5", got)
	}
	if got := PlaybackPosition(pb, 200_000, 120); got != 120 {
		t.Fatalf("clamped to duration: got %v, want 120", got)
	}
	pb.Playing = false
	if got := PlaybackPosition(pb, 50_000, 120); got != 10.0 {
		t.Fatalf("paused: got %v, want 10.0", got)
	}
}

func TestRestartPositionPreservation(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	media := seedTestMedia(t, s, "clip.mp4", []byte("fake-mp4-data"))
	ctx := context.Background()

	res, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Host", CustomCode: "movie-night", IsOwner: true})
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	ms, err := s.RequireMembership(ctx, res.RoomID, "", true)
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	if err := s.ApplyCommand(ctx, ms, RoomCommand{Type: "load", MediaID: media.ID}); err != nil {
		t.Fatalf("load: %v", err)
	}
	// Simulate room playing starting 5 seconds ago at position 20s.
	anchor := NowMS() - 5000
	if _, err := s.db.Exec(`UPDATE rooms SET playing = 1, position = 20.0, anchor_at = ?, revision = 3 WHERE id = ?`, anchor, res.RoomID); err != nil {
		t.Fatalf("force playing: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Reopen store — startup recovery should pause at ~25s and write bookmark.
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()

	snap, err := s2.RoomSnapshot(ctx, res.RoomID, res.Member.ID, true, 0)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Playback.Playing {
		t.Fatalf("expected room paused after restart recovery")
	}
	if snap.Playback.Position < 24.0 || snap.Playback.Position > 30.0 {
		t.Fatalf("expected recovered position ~25s, got %v", snap.Playback.Position)
	}
	if snap.Playback.Revision != 4 {
		t.Fatalf("expected revision bumped to 4, got %d", snap.Playback.Revision)
	}
	if bm := s2.savedProgress(ctx, res.RoomID, media.ID, 120); bm < 24.0 {
		t.Fatalf("expected saved bookmark ~25s, got %v", bm)
	}
}

func TestPermissionModes(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	media := seedTestMedia(t, s, "film.mp4", []byte("fake-mp4"))

	hostJoin, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{
		Name: "Host", CustomCode: "perms-room", ControlMode: ControlDefault, IsOwner: true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	guestJoin, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{
		Name: "Guest", RoomID: hostJoin.RoomID,
	})
	if err != nil {
		t.Fatalf("guest join: %v", err)
	}
	hostMS, _ := s.RequireMembership(ctx, hostJoin.RoomID, "", true)
	guestMS, _ := s.RequireMembership(ctx, hostJoin.RoomID, guestJoin.Token, false)

	_ = s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "load", MediaID: media.ID})

	// Default mode: guest cannot play or seek, but CAN pause once host plays.
	if err := s.ApplyCommand(ctx, guestMS, RoomCommand{Type: "play"}); err == nil {
		t.Fatalf("default mode: guest play should fail")
	}
	if err := s.ApplyCommand(ctx, guestMS, RoomCommand{Type: "seek", Position: 10}); err == nil {
		t.Fatalf("default mode: guest seek should fail")
	}
	hostMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, "", true)
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "play"}); err != nil {
		t.Fatalf("host play: %v", err)
	}
	guestMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, guestJoin.Token, false)
	if err := s.ApplyCommand(ctx, guestMS, RoomCommand{Type: "pause"}); err != nil {
		t.Fatalf("default mode: guest pause should succeed: %v", err)
	}
	snap, _ := s.RoomSnapshot(ctx, hostJoin.RoomID, hostJoin.Member.ID, true, 0)
	if snap.PausedBy != "Guest" {
		t.Fatalf("expected PausedBy=Guest, got %q", snap.PausedBy)
	}

	// Strict host mode: guest cannot pause either.
	hostMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, "", true)
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "setControlMode", ControlMode: ControlStrictHost}); err != nil {
		t.Fatalf("set strict_host: %v", err)
	}
	hostMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, "", true)
	_ = s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "play"})
	guestMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, guestJoin.Token, false)
	if err := s.ApplyCommand(ctx, guestMS, RoomCommand{Type: "pause"}); err == nil {
		t.Fatalf("strict_host mode: guest pause should fail")
	}

	// Shared mode: guest can play, pause, and seek.
	hostMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, "", true)
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "setControlMode", ControlMode: ControlShared}); err != nil {
		t.Fatalf("set shared: %v", err)
	}
	guestMS, _ = s.RequireMembership(ctx, hostJoin.RoomID, guestJoin.Token, false)
	if err := s.ApplyCommand(ctx, guestMS, RoomCommand{Type: "seek", Position: 42}); err != nil {
		t.Fatalf("shared mode: guest seek should succeed: %v", err)
	}
}

func TestPinAndApprovalGate(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	seedTestMedia(t, s, "secret.mp4", []byte("mp4-bytes"))

	_, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{
		Name: "Host", CustomCode: "vip-room", Pin: "4821", RequireApproval: true, IsOwner: true,
	})
	if err != nil {
		t.Fatalf("create vip room: %v", err)
	}

	// Guest without PIN is rejected with 403 pin_required.
	if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Bob", RoomID: "vip-room"}); err == nil {
		t.Fatalf("expected PIN rejection")
	}
	if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Bob", RoomID: "vip-room", Pin: "0000"}); err == nil {
		t.Fatalf("expected wrong PIN rejection")
	}

	// Guest with right PIN joins in pending-approval state (no media or chat exposed).
	bob, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Bob", RoomID: "vip-room", Pin: "4821"})
	if err != nil {
		t.Fatalf("valid PIN join: %v", err)
	}
	if bob.Member.Approved {
		t.Fatalf("expected Bob to start unapproved")
	}
	if bob.Snapshot.Media != nil {
		t.Fatalf("unapproved guest must not see room media")
	}
	bobMS, _ := s.RequireMembership(ctx, "vip-room", bob.Token, false)
	if err := s.ApplyCommand(ctx, bobMS, RoomCommand{Type: "chat", Text: "hello"}); err == nil {
		t.Fatalf("unapproved guest must not send chat")
	}

	// Host approves Bob.
	hostMS, _ := s.RequireMembership(ctx, "vip-room", "", true)
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "approveMember", MemberID: bob.Member.ID, Approve: true}); err != nil {
		t.Fatalf("approve Bob: %v", err)
	}
	bobMS, _ = s.RequireMembership(ctx, "vip-room", bob.Token, false)
	if !bobMS.Member.Approved {
		t.Fatalf("Bob should now be approved")
	}
	if err := s.ApplyCommand(ctx, bobMS, RoomCommand{Type: "chat", Text: "hello!"}); err != nil {
		t.Fatalf("approved guest chat failed: %v", err)
	}
}

func TestGuestCookieIsolationAndCLIUpload(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	type ctxKey struct{}
	isOwner := func(c context.Context) bool {
		v, _ := c.Value(ctxKey{}).(bool)
		return v
	}
	h := NewHandler(HandlerDeps{
		Store:   s,
		IsOwner: isOwner,
		VerifyUploadToken: func(_ context.Context, raw string) (bool, error) {
			return raw == "valid-watch-upload-token", nil
		},
	})

	// Create two rooms as owner.
	r1, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Owner", CustomCode: "room-one", IsOwner: true})
	if err != nil {
		t.Fatalf("room-one: %v", err)
	}
	_, err = s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Owner", CustomCode: "room-two", IsOwner: true})
	if err != nil {
		t.Fatalf("room-two: %v", err)
	}

	// Guest joins room-one via HTTP and gets ec_watch_guest cookie.
	joinReq := httptest.NewRequest(http.MethodPost, "/watch/api/rooms", strings.NewReader(`{"name":"Alice","roomId":"room-one"}`))
	joinRec := httptest.NewRecorder()
	h.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("guest join status %d: %s", joinRec.Code, joinRec.Body.String())
	}
	var guestCookie *http.Cookie
	for _, c := range joinRec.Result().Cookies() {
		if c.Name == GuestCookie {
			guestCookie = c
		}
	}
	if guestCookie == nil || !guestCookie.HttpOnly || guestCookie.Path != "/watch" {
		t.Fatalf("expected HttpOnly /watch-scoped guest cookie, got %+v", guestCookie)
	}

	// Guest CAN access room-one.
	okReq := httptest.NewRequest(http.MethodGet, "/watch/api/rooms/"+r1.RoomID, nil)
	okReq.AddCookie(guestCookie)
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("guest access to own room: got %d", okRec.Code)
	}

	// Guest CANNOT access room-two.
	otherReq := httptest.NewRequest(http.MethodGet, "/watch/api/rooms/room-two", nil)
	otherReq.AddCookie(guestCookie)
	otherRec := httptest.NewRecorder()
	h.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusUnauthorized {
		t.Fatalf("guest access to other room: got %d, want 401", otherRec.Code)
	}

	// Guest CANNOT access /watch/api/admin.
	adminReq := httptest.NewRequest(http.MethodGet, "/watch/api/admin", nil)
	adminReq.AddCookie(guestCookie)
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusUnauthorized {
		t.Fatalf("guest access to /watch/api/admin: got %d, want 401", adminRec.Code)
	}

	// Guest CANNOT upload via /watch/api/upload.
	upGuest := httptest.NewRequest(http.MethodPost, "/watch/api/upload?name=test.mp4", strings.NewReader("video-data"))
	upGuest.AddCookie(guestCookie)
	upGuestRec := httptest.NewRecorder()
	h.ServeHTTP(upGuestRec, upGuest)
	if upGuestRec.Code != http.StatusUnauthorized {
		t.Fatalf("guest upload should be 401, got %d", upGuestRec.Code)
	}

	// Bearer token with watch:upload scope CAN upload via /watch/api/upload.
	upTok := httptest.NewRequest(http.MethodPost, "/watch/api/upload?name=cli-video.mp4", strings.NewReader("video-data"))
	upTok.Header.Set("Authorization", "Bearer valid-watch-upload-token")
	upTokRec := httptest.NewRecorder()
	h.ServeHTTP(upTokRec, upTok)
	if upTokRec.Code != http.StatusCreated {
		t.Fatalf("bearer token upload: got %d: %s", upTokRec.Code, upTokRec.Body.String())
	}

	// Owner CAN access /watch/api/admin.
	ownerReq := httptest.NewRequest(http.MethodGet, "/watch/api/admin", nil).WithContext(context.WithValue(ctx, ctxKey{}, true))
	ownerRec := httptest.NewRecorder()
	h.ServeHTTP(ownerRec, ownerReq)
	if ownerRec.Code != http.StatusOK {
		t.Fatalf("owner admin: got %d", ownerRec.Code)
	}
}

func TestSSEMultiClientFanoutAndLastEventID(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	host, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Host", CustomCode: "fanout-room", IsOwner: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	guest1, _ := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "G1", RoomID: "fanout-room"})
	guest2, _ := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "G2", RoomID: "fanout-room"})

	h := NewHandler(HandlerDeps{
		Store:   s,
		IsOwner: func(c context.Context) bool { return false },
	})
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Connect 2 SSE clients concurrently.
	var wg sync.WaitGroup
	gotChat := make(chan string, 4)
	startClient := func(tok string) func() {
		reqCtx, cancel := context.WithCancel(ctx)
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"/watch/api/rooms/fanout-room/events", nil)
		req.AddCookie(&http.Cookie{Name: GuestCookie, Value: tok})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("sse connect: %v", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer resp.Body.Close()
			sc := bufio.NewScanner(resp.Body)
			evName := ""
			for sc.Scan() {
				line := sc.Text()
				if strings.HasPrefix(line, "event:") {
					evName = strings.TrimSpace(line[6:])
				} else if strings.HasPrefix(line, "data:") && evName == "chat" {
					gotChat <- strings.TrimSpace(line[5:])
					return
				}
			}
			_ = sc.Err()
		}()
		return cancel
	}

	c1 := startClient(guest1.Token)
	c2 := startClient(guest2.Token)
	defer c1()
	defer c2()

	time.Sleep(80 * time.Millisecond)
	hostMS, _ := s.RequireMembership(ctx, "fanout-room", "", true)
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "chat", Text: "Hello everyone!", Spoiler: true}); err != nil {
		t.Fatalf("chat: %v", err)
	}
	if err := s.ApplyCommand(ctx, hostMS, RoomCommand{Type: "react", Emoji: "🍿"}); err != nil {
		t.Fatalf("react: %v", err)
	}

	for i := 0; i < 2; i++ {
		select {
		case raw := <-gotChat:
			if !strings.Contains(raw, "Hello everyone!") || !strings.Contains(raw, `"spoiler":true`) {
				t.Fatalf("unexpected chat event: %s", raw)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for SSE fanout client %d", i+1)
		}
	}

	// Verify Last-Event-ID catch-up replays missed reaction event.
	ch, replay, unsub := s.Hub().SubscribeRoom("fanout-room", host.Member.ID, true, 1)
	defer unsub()
	_ = ch
	foundReaction := false
	for _, ev := range replay {
		if ev.Event == "reaction" && strings.Contains(string(ev.Data), "🍿") {
			foundReaction = true
		}
	}
	if !foundReaction {
		t.Fatalf("expected Last-Event-ID replay to include missed reaction event (got %d events)", len(replay))
	}

	// Verify Waiting Room /watch/api/open auto-unlock SSE.
	_ = s.SetSiteLocked(ctx, true)
	openCtx, openCancel := context.WithTimeout(ctx, 2*time.Second)
	defer openCancel()
	openReq, _ := http.NewRequestWithContext(openCtx, http.MethodGet, srv.URL+"/watch/api/open", nil)
	openResp, err := http.DefaultClient.Do(openReq)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	defer openResp.Body.Close()

	go func() {
		time.Sleep(60 * time.Millisecond)
		_ = s.SetSiteLocked(ctx, false)
	}()

	bodyBytes, _ := io.ReadAll(openResp.Body)
	if !strings.Contains(string(bodyBytes), "event: open") {
		t.Fatalf("expected Waiting Room SSE unlock event, got: %s", string(bodyBytes))
	}
	c1()
	c2()
	wg.Wait()
}

func TestWin1252SubtitlesQuotaAndXAccelSecurity(t *testing.T) {
	s := openTestStore(t, WithAccelPrefix("/_watch_media"))
	ctx := context.Background()

	// 1. Windows-1252 subtitle conversion (0xE9 = 'é', 0xF1 = 'ñ', 0x93/0x94 = smart quotes).
	win1252SRT := []byte{
		'1', '\r', '\n',
		'0', '0', ':', '0', '0', ':', '0', '1', ',', '5', '0', '0', ' ', '-', '-', '>', ' ', '0', '0', ':', '0', '0', ':', '0', '4', ',', '0', '0', '0', '\r', '\n',
		0x93, 'C', 'a', 'f', 0xE9, ' ', 'e', 's', 'p', 'a', 0xF1, 'o', 'l', 0x94, '\r', '\n',
	}
	vtt, err := ToWebVTT(win1252SRT)
	if err != nil {
		t.Fatalf("ToWebVTT win1252: %v", err)
	}
	if !strings.HasPrefix(vtt, "WEBVTT") || !strings.Contains(vtt, "00:00:01.500 --> 00:00:04.000") || !strings.Contains(vtt, "Café español") {
		t.Fatalf("unexpected converted VTT:\n%s", vtt)
	}
	cueList := ParseVTT(vtt)
	if len(cueList.Cues) != 1 {
		t.Fatalf("expected 1 cue, got %d", len(cueList.Cues))
	}
	vis := VisibleCues(cueList, 2.0, SubtitleTiming{Stack: 2})
	if len(vis) != 1 || !strings.Contains(vis[0].Text, "Café español") {
		t.Fatalf("VisibleCues mismatch: %+v", vis)
	}
	if htmlOut := CueHTML(`<i>Hello</i> <script>alert(1)</script>`); htmlOut != `<i>Hello</i> alert(1)` {
		t.Fatalf("CueHTML sanitization failed: %q", htmlOut)
	}

	// 2. X-Accel-Redirect path safety + traversal blocking.
	media := seedTestMedia(t, s, "safe movie.mp4", []byte("mp4-content"))
	abs, ext, ok := s.ResolveMediaFile(media, []string{"file"})
	if !ok || ext != ".mp4" {
		t.Fatalf("ResolveMediaFile valid file failed")
	}
	accel, ok := s.AccelRedirectPath(abs)
	if !ok || accel != "/_watch_media/safe%20movie.mp4" {
		t.Fatalf("unexpected X-Accel-Redirect: %q (ok=%v)", accel, ok)
	}
	// Traversal outside mediaDir must be rejected!
	outsideFile := filepath.Join(t.TempDir(), "secret.mp4")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o644)
	if bad, ok := s.AccelRedirectPath(outsideFile); ok {
		t.Fatalf("AccelRedirectPath must block outside file, got %q", bad)
	}
	if _, _, ok := s.ResolveMediaFile(media, []string{"hls", "..", "secret.mp4"}); ok {
		t.Fatalf("ResolveMediaFile must block path traversal")
	}

	// 3. Quota enforcement.
	_ = s.SetQuotaGB(ctx, 0.5) // 512 MB minimum via SetQuotaGB; simulate tight quota via declared size > 512 MB.
	_, err = s.SaveUpload(ctx, "huge.mp4", "", "", bytes.NewReader([]byte("x")), 600<<20)
	var re *RoomError
	if err == nil || !errors.As(err, &re) || re.Status != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 Insufficient Storage, got %v", err)
	}

	// Verify JSON serialization of AdminState.
	st := s.AdminState(ctx)
	if _, err := json.Marshal(st); err != nil {
		t.Fatalf("AdminState marshal: %v", err)
	}
}

// The lobby lists a room for whoever joined it, but only its creator or the
// site's owner may close it, and only a member goes straight in.
func TestOwnedRoomsSayWhoMayCloseAndEnter(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Host", CustomCode: "flag-room", IsOwner: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	guest, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Maya", RoomID: "flag-room"})
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	for _, c := range []struct {
		who           string
		token         string
		owner         bool
		owned, member bool
	}{
		{"the owner in the room", host.Token, true, true, true},
		{"the owner on a new device", "", true, true, true}, // one identity everywhere
		{"a guest", guest.Token, false, false, true},
	} {
		rooms := s.ListOwnedRooms(ctx, c.token, c.owner)
		if len(rooms) != 1 {
			t.Fatalf("%s: got %d rooms, want 1", c.who, len(rooms))
		}
		if rooms[0].Owned != c.owned || rooms[0].Member != c.member {
			t.Errorf("%s: owned=%v member=%v, want %v and %v", c.who, rooms[0].Owned, rooms[0].Member, c.owned, c.member)
		}
	}
	if rooms := s.ListOwnedRooms(ctx, "", false); len(rooms) != 0 {
		t.Errorf("a stranger sees %d rooms", len(rooms))
	}
}

// joinTestHost opens a room as the owner, with a video on.
func joinTestHost(t *testing.T, s *Store, code string, media MediaRecord) Membership {
	t.Helper()
	ctx := context.Background()
	res, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Host", CustomCode: code, IsOwner: true})
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	ms, err := s.RequireMembership(ctx, res.RoomID, "", true)
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	if err := s.ApplyCommand(ctx, ms, RoomCommand{Type: "load", MediaID: media.ID}); err != nil {
		t.Fatalf("load: %v", err)
	}
	return ms
}

// Adding subtitles to the film on screen must not make every player load the
// film again, which is what a new Version does.
func TestSubtitlesKeepTheVideosVersion(t *testing.T) {
	s, ctx := openTestStore(t), context.Background()
	rec := seedTestMedia(t, s, "clip.mp4", []byte("fake-mp4-data"))
	before := s.toMediaInfo(ctx, rec, "")
	if err := os.WriteFile(filepath.Join(s.MediaDir(), "clip.en.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScanLibrary(ctx); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.GetMediaRecord(ctx, rec.ID)
	after := s.toMediaInfo(ctx, rec, "")
	if len(after.Captions) != 1 || after.CaptionsVersion == "" {
		t.Fatalf("subtitles not picked up: %+v", after.Captions)
	}
	if before.Version == "" || before.Version != after.Version {
		t.Fatalf("version changed with the subtitles: %q, then %q", before.Version, after.Version)
	}
	if err := os.WriteFile(filepath.Join(s.MediaDir(), "clip.mp4"), []byte("another-film-altogether"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScanLibrary(ctx); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.GetMediaRecord(ctx, rec.ID)
	if got := s.toMediaInfo(ctx, rec, "").Version; got == before.Version {
		t.Fatal("a new file kept the old version")
	}
}

func TestClipTitle(t *testing.T) {
	if got := clipTitle("Short"); got != "Short" {
		t.Fatalf("got %q", got)
	}
	got := clipTitle(strings.Repeat("ñ", 100))
	if len(got) > 140 || strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("cut badly: %d bytes, %q", len(got), got)
	}
}

// A guess would rename the video for everyone, so only a sure answer is kept,
// and what was kept can be taken away again.
func TestDetailsKeepOnlySureAnswersAndCanBeForgotten(t *testing.T) {
	answer := MediaMeta{Title: "Something", Synopsis: "Maybe.", Confidence: "low"}
	s, ctx := openTestStore(t, WithEnricher(func(context.Context, string) (MediaMeta, error) { return answer, nil })), context.Background()
	rec := seedTestMedia(t, s, "clip.mp4", []byte("fake-mp4-data"))
	var re *RoomError
	for _, bad := range []MediaMeta{answer, {Confidence: "high", Synopsis: "No title."}, {Title: "No synopsis", Confidence: "high"}} {
		answer = bad
		if _, err := s.EnrichMedia(ctx, rec.ID); !errors.As(err, &re) || re.Code != "enrich_failed" {
			t.Fatalf("%+v: got %v, want enrich_failed", bad, err)
		}
		if _, ok := s.GetMediaMeta(ctx, rec.ID); ok {
			t.Fatalf("%+v was kept", bad)
		}
	}
	answer = MediaMeta{Title: "The Night Ferry", Synopsis: "A crossing.", Confidence: "high"}
	if _, err := s.EnrichMedia(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.toMediaInfo(ctx, rec, "").Title; got != "The Night Ferry" {
		t.Fatalf("title %q", got)
	}
	if err := s.ForgetMediaMeta(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.toMediaInfo(ctx, rec, ""); got.Title != rec.Title || got.Described {
		t.Fatalf("details still there: %+v", got)
	}
}

// Playing a video that has run to its end starts it over.
func TestPlayAfterTheEndStartsOver(t *testing.T) {
	s, ctx := openTestStore(t), context.Background()
	rec := seedTestMedia(t, s, "clip.mp4", []byte("fake-mp4-data"))
	ms := joinTestHost(t, s, "the-end", rec)
	if _, err := s.db.Exec(`UPDATE rooms SET playing = 1, position = 0, anchor_at = ? WHERE id = ?`, NowMS()-130_000, ms.Room.id); err != nil {
		t.Fatal(err)
	}
	ms, err := s.RequireMembership(ctx, ms.Room.id, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyCommand(ctx, ms, RoomCommand{Type: "play"}); err != nil {
		t.Fatal(err)
	}
	snap, err := s.RoomSnapshot(ctx, ms.Room.id, ms.Member.ID, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Playback.Playing || snap.Playback.Position != 0 {
		t.Fatalf("got %+v, want playing from 0", snap.Playback)
	}
}

func TestPeopleHereAreCountedOnce(t *testing.T) {
	s := openTestStore(t)
	for _, member := range []string{"a", "a", "b"} {
		_, _, leave := s.hub.SubscribeRoom("room", member, false, 0)
		defer leave()
	}
	if got := s.hub.ConnectedCount("room"); got != 2 {
		t.Fatalf("got %d people, want 2", got)
	}
}

func TestNormalizeRoomIDLinks(t *testing.T) {
	cases := map[string]string{
		"movie-night":                                         "movie-night",
		"https://www.earlcameron.com/watch?code=movie-night":  "movie-night",
		"https://www.earlcameron.com/es/watch?room=cine-noche": "cine-noche",
		"/watch?code=friday-film":                             "friday-film",
		"https://www.earlcameron.com/watch/movie-night":       "movie-night",
		"https://www.earlcameron.com/es/watch/cine-noche":     "cine-noche",
	}
	for in, want := range cases {
		if got := NormalizeRoomID(in); got != want {
			t.Errorf("NormalizeRoomID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHubReconnectPresenceAndBufferingCleanup(t *testing.T) {
	s := openTestStore(t)
	h := s.Hub()

	chA, _, leaveA := h.SubscribeRoom("r1", "member-a", true, 0)
	defer leaveA()

	// Member B joins -> member A receives a state update immediately.
	_, _, leaveB := h.SubscribeRoom("r1", "member-b", false, 0)
	select {
	case ev := <-chA:
		if !ev.StateChange {
			t.Fatalf("expected StateChange when member-b connected, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for online presence broadcast")
	}

	// Member B reports buffering, then drops -> member A sees buffering cleared immediately.
	if !h.SetBuffering("member-b", "vid-1", true) {
		t.Fatal("expected SetBuffering(true) to report change")
	}
	leaveB()

	gotState := false
	deadline := time.After(time.Second)
	for !gotState {
		select {
		case ev := <-chA:
			if ev.StateChange {
				gotState = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for buffering-clear state broadcast on disconnect")
		}
	}
	if ids := h.BufferingMembers([]RoomMember{{ID: "member-a"}, {ID: "member-b"}}, "vid-1"); len(ids) != 0 {
		t.Fatalf("expected buffering to be cleared on disconnect, got %v", ids)
	}
}

func TestRestartPlayAndNudgeWhenDurationUnknown(t *testing.T) {
	s, ctx := openTestStore(t), context.Background()
	rec := seedTestMedia(t, s, "unknown-len.mp4", []byte("fake-mp4-data"))
	if _, err := s.db.Exec(`UPDATE media SET duration = 0 WHERE id = ?`, rec.ID); err != nil {
		t.Fatal(err)
	}
	host := joinTestHost(t, s, "restart-room", rec)
	guestRes, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Guest", RoomID: "restart-room"})
	if err != nil {
		t.Fatal(err)
	}
	guest, err := s.RequireMembership(ctx, "restart-room", guestRes.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate playing past the end while server duration is still 0.
	if _, err := s.db.Exec(`UPDATE rooms SET playing = 1, position = 100, anchor_at = ? WHERE id = ?`, NowMS()-20_000, host.Room.id); err != nil {
		t.Fatal(err)
	}
	guest, _ = s.RequireMembership(ctx, host.Room.id, guestRes.Token, false)
	if err := s.ApplyCommand(ctx, guest, RoomCommand{Type: "nudge", Restart: true}); err != nil {
		t.Fatalf("guest restart nudge: %v", err)
	}
	snap, _ := s.RoomSnapshot(ctx, host.Room.id, host.Member.ID, true, 0)
	if snap.WantPlay == nil || len(snap.WantPlay.Names) != 1 || snap.WantPlay.Names[0] != "Guest" {
		t.Fatalf("expected Guest in WantPlay, got %+v", snap.WantPlay)
	}
	// Host sends play with Restart: true -> resets position to 0 even with unknown server duration.
	host, _ = s.RequireMembership(ctx, host.Room.id, "", true)
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "play", Restart: true}); err != nil {
		t.Fatalf("host restart play: %v", err)
	}
	snap, _ = s.RoomSnapshot(ctx, host.Room.id, host.Member.ID, true, 0)
	if !snap.Playback.Playing || snap.Playback.Position != 0 {
		t.Fatalf("expected playing from 0 after Restart, got %+v", snap.Playback)
	}
	// Host syncDuration persists probed MP4 duration onto media table.
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "syncDuration", MediaID: rec.ID, Duration: 108.7}); err != nil {
		t.Fatalf("syncDuration: %v", err)
	}
	updated, ok := s.GetMediaRecord(ctx, rec.ID)
	if !ok || updated.Duration < 108 {
		t.Fatalf("expected synced duration ~108.7, got %+v", updated)
	}
}

func TestOpenEndedRangeChunking(t *testing.T) {
	s := openTestStore(t)
	total := 5 << 20 // 5 MiB
	big := make([]byte, total)
	for i := range big {
		big[i] = byte(i % 251)
	}
	rec := seedTestMedia(t, s, "chunked.mp4", big)
	abs, ext, ok := s.ResolveMediaFile(rec, []string{"file"})
	if !ok {
		t.Fatal("ResolveMediaFile failed")
	}

	// 1. Open-ended Range: bytes=0- is capped to 4 MiB to prevent bufferbloat.
	req := httptest.NewRequest(http.MethodGet, "/file", nil)
	req.Header.Set("Range", "bytes=0-")
	w := httptest.NewRecorder()
	s.ServeMediaFile(w, req, abs, ext, "private, max-age=3600")
	if w.Code != http.StatusPartialContent {
		t.Fatalf("open range status = %d, want 206", w.Code)
	}
	wantCR := fmt.Sprintf("bytes 0-%d/%d", maxOpenRangeChunk-1, total)
	if got := w.Header().Get("Content-Range"); got != wantCR {
		t.Fatalf("Content-Range = %q, want %q", got, wantCR)
	}
	if w.Body.Len() != maxOpenRangeChunk {
		t.Fatalf("body len = %d, want %d", w.Body.Len(), maxOpenRangeChunk)
	}

	// 2. Tail open-ended Range returns the remaining 1 MiB cleanly.
	req2 := httptest.NewRequest(http.MethodGet, "/file", nil)
	req2.Header.Set("Range", fmt.Sprintf("bytes=%d-", maxOpenRangeChunk))
	w2 := httptest.NewRecorder()
	s.ServeMediaFile(w2, req2, abs, ext, "private, max-age=3600")
	if w2.Code != http.StatusPartialContent || w2.Body.Len() != (1<<20) {
		t.Fatalf("tail range: code=%d len=%d", w2.Code, w2.Body.Len())
	}

	// 3. Explicit closed range is honored verbatim.
	req3 := httptest.NewRequest(http.MethodGet, "/file", nil)
	req3.Header.Set("Range", "bytes=0-1023")
	w3 := httptest.NewRecorder()
	s.ServeMediaFile(w3, req3, abs, ext, "private, max-age=3600")
	if w3.Code != http.StatusPartialContent || w3.Body.Len() != 1024 {
		t.Fatalf("closed range: code=%d len=%d", w3.Code, w3.Body.Len())
	}

	// 4. HEAD returns headers with empty body.
	req4 := httptest.NewRequest(http.MethodHead, "/file", nil)
	req4.Header.Set("Range", "bytes=0-")
	w4 := httptest.NewRecorder()
	s.ServeMediaFile(w4, req4, abs, ext, "private, max-age=3600")
	if w4.Code != http.StatusPartialContent || w4.Body.Len() != 0 || w4.Header().Get("Content-Range") != wantCR {
		t.Fatalf("HEAD open range: code=%d len=%d cr=%q", w4.Code, w4.Body.Len(), w4.Header().Get("Content-Range"))
	}
}
