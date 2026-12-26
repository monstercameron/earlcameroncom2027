//go:build !js || !wasm

package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func codeOf(err error) string {
	var re *RoomError
	if errors.As(err, &re) {
		return re.Code
	}
	return ""
}

// openTestRoom is a room with its owner in it.
func openTestRoom(t *testing.T, s *Store, opts CreateOrJoinOptions) Membership {
	t.Helper()
	opts.IsOwner = true
	if opts.Name == "" {
		opts.Name = "Host"
	}
	res, err := s.CreateOrJoinRoom(context.Background(), opts)
	if err != nil {
		t.Fatalf("open room: %v", err)
	}
	ms, err := s.RequireMembership(context.Background(), res.RoomID, "", true)
	if err != nil {
		t.Fatalf("host membership: %v", err)
	}
	return ms
}

func joinTestGuest(t *testing.T, s *Store, room, name string) JoinResult {
	t.Helper()
	res, err := s.CreateOrJoinRoom(context.Background(), CreateOrJoinOptions{Name: name, RoomID: room})
	if err != nil {
		t.Fatalf("%s joins %s: %v", name, room, err)
	}
	return res
}

// Whoever opens a room is its host, and hosts reach the owner's library.
func TestOnlyTheOwnerOpensRooms(t *testing.T) {
	s := openTestStore(t)
	h := NewHandler(HandlerDeps{Store: s})
	for _, body := range []string{`{"name":"Maya"}`, `{"name":"Maya","code":"my-own-room"}`, `{"name":"Maya","roomId":""}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/watch/api/rooms", strings.NewReader(body)))
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"owner_required"`) {
			t.Errorf("guest posts %s: %d %s", body, w.Code, w.Body)
		}
	}
	if rooms := s.ListAdminRooms(context.Background()); len(rooms) != 0 {
		t.Fatalf("guests opened %d rooms", len(rooms))
	}
}

func TestWaitingGuestsLearnNothingAboutTheRoom(t *testing.T) {
	s := openTestStore(t)
	seedTestMedia(t, s, "secret film.mp4", []byte("fake"))
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{Name: "Priya", CustomCode: "door-room", RequireApproval: true})
	maya := joinTestGuest(t, s, "door-room", "Maya")
	if maya.Member.Approved {
		t.Fatal("Maya came in without approval")
	}
	raw, _ := json.Marshal(maya.Snapshot)
	for _, secret := range []string{"Priya", "secret film"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("a waiting guest's snapshot has %q: %s", secret, raw)
		}
	}

	srv := httptest.NewServer(NewHandler(HandlerDeps{Store: s}))
	defer srv.Close()
	sctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	// What the guest missed while away is held back too.
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "chat", Text: "before they came"}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(sctx, http.MethodGet, srv.URL+"/watch/api/rooms/door-room/events", nil)
	req.AddCookie(&http.Cookie{Name: GuestCookie, Value: maya.Token})
	req.Header.Set("Last-Event-ID", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	var heard strings.Builder
	until := func(want string) {
		t.Helper()
		for lines.Scan() {
			heard.WriteString(lines.Text() + "\n")
			if strings.Contains(lines.Text(), want) {
				return
			}
		}
		t.Fatalf("never heard %q (%v) in:\n%s", want, lines.Err(), heard.String())
	}
	until("event: snapshot")
	for _, cmd := range []RoomCommand{{Type: "chat", Text: "who is at the door?"}, {Type: "react", Emoji: Reactions[0]}, {Type: "typing", On: true}} {
		if err := s.ApplyCommand(ctx, host, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "approveMember", MemberID: maya.Member.ID, Approve: true}); err != nil {
		t.Fatal(err)
	}
	until("event: approved")
	for _, secret := range []string{"before they came", "who is at the door", "event: reaction", "event: typing", "Priya"} {
		if strings.Contains(heard.String(), secret) {
			t.Errorf("a waiting guest heard %q:\n%s", secret, heard.String())
		}
	}
	// Once in, they hear everything.
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "chat", Text: "welcome Maya"}); err != nil {
		t.Fatal(err)
	}
	until("welcome Maya")
}

func TestTurningAGuestAwayKeepsTheRoomOpen(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "quiet-room", RequireApproval: true})
	maya := joinTestGuest(t, s, "quiet-room", "Maya")
	leo := joinTestGuest(t, s, "quiet-room", "Leo")
	if err := s.KickMember(ctx, "quiet-room", host.Member.ID, true); err != nil {
		t.Fatalf("host leaves: %v", err)
	}
	if err := s.KickMember(ctx, "quiet-room", maya.Member.ID, false); err != nil {
		t.Fatalf("turn Maya away: %v", err)
	}
	if _, ok := s.getRoomRow(ctx, "quiet-room"); !ok {
		t.Fatal("turning a waiting guest away closed the room")
	}
	_, missed, stop := s.Hub().SubscribeRoom("quiet-room", maya.Member.ID, false, 1)
	stop()
	said := ""
	for _, ev := range missed {
		if ev.Event == "kick" {
			said = string(ev.Data)
		}
	}
	if !strings.Contains(said, `"denied":true`) {
		t.Errorf("a guest turned away is told %q, not that they were turned away", said)
	}

	// The owner lets the other one in from Watch Admin. Nobody runs the room, so
	// they do.
	if err := s.ApproveMember(ctx, "quiet-room", leo.Member.ID); err != nil {
		t.Fatalf("let Leo in: %v", err)
	}
	if room, _ := s.getRoomRow(ctx, "quiet-room"); room.hostID != leo.Member.ID {
		t.Errorf("host is %q, want Leo", room.hostID)
	}
	if err := s.ApproveMember(ctx, "quiet-room", "nobody"); codeOf(err) != "no_member" {
		t.Errorf("letting nobody in: %v", err)
	}
}

func TestMembersComeBackWhileTheSiteIsLocked(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "locked-room"})
	maya := joinTestGuest(t, s, "locked-room", "Maya")
	if err := s.SetSiteLocked(ctx, true); err != nil {
		t.Fatal(err)
	}
	for _, typed := range []string{"locked-room", "Locked Room", "https://example.com/watch?code=locked-room"} {
		if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Maya", RoomID: typed, SessionToken: maya.Token}); err != nil {
			t.Errorf("Maya comes back with %q: %v", typed, err)
		}
	}
	if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Leo", RoomID: "locked-room"}); codeOf(err) != "site_locked" {
		t.Errorf("a newcomer at a locked site: %v", err)
	}
}

func TestReactionsAreTheOnesOnOffer(t *testing.T) {
	s := openTestStore(t)
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "react-room"})
	for _, e := range Reactions {
		if err := s.ApplyCommand(context.Background(), host, RoomCommand{Type: "react", Emoji: e}); err != nil {
			t.Errorf("%s: %v", e, err)
		}
	}
	for _, e := range []string{"", "rude words", "<b>x</b>", "❤️❤️"} {
		if err := s.ApplyCommand(context.Background(), host, RoomCommand{Type: "react", Emoji: e}); codeOf(err) != "bad_reaction" {
			t.Errorf("%q: %v", e, err)
		}
	}
}

func TestInviteCodeFromPastedText(t *testing.T) {
	for in, want := range map[string]string{
		"Join me: https://example.com/watch?code=movie-night":             "movie-night",
		"https://example.com/es/watch?code=movie-night see you at eight":  "movie-night",
		"Screening Room\nhttps://example.com/watch?mode=dark&code=film-1": "film-1",
	} {
		if got := NormalizeRoomID(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A film and its subtitles are sent together, while another film is on screen.
func TestSubtitlesGoToTheVideoTheyAreNamedAfter(t *testing.T) {
	s := openTestStore(t)
	onScreen := seedTestMedia(t, s, "on screen.mp4", []byte("fake one"))
	film := seedTestMedia(t, s, "film.mp4", []byte("fake two"))
	second := seedTestMedia(t, s, "film.2.mp4", []byte("fake three"))
	ms := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "subs-room"})
	if err := s.ApplyCommand(context.Background(), ms, RoomCommand{Type: "load", MediaID: onScreen.ID}); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(HandlerDeps{Store: s, IsOwner: func(context.Context) bool { return true }})
	for _, c := range []struct{ file, id string }{
		{"film.fr.srt", film.ID}, {"Film.2.en.srt", second.ID}, {"other.de.srt", onScreen.ID},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/watch/api/rooms/subs-room/library/upload?name="+c.file, strings.NewReader("1\n00:00:01,000 --> 00:00:02,000\nBonjour\n")))
		if w.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", c.file, w.Code, w.Body)
		}
		rec, _ := s.GetMediaRecord(context.Background(), c.id)
		if len(rec.Captions) != 1 {
			t.Errorf("%s didn't go to its video, which has %d tracks", c.file, len(rec.Captions))
		}
	}
}
