//go:build !js || !wasm

package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// joinFrom posts to the door as a browser at addr would, with its cookie.
func joinFrom(t *testing.T, h http.Handler, addr, cookie string, body map[string]any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/watch/api/rooms", strings.NewReader(string(raw)))
	r.RemoteAddr = addr + ":4000"
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: GuestCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func cookieOf(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == GuestCookie {
			return c.Value
		}
	}
	return ""
}

func TestPinIsAskedForWithoutAnError(t *testing.T) {
	s := openTestStore(t)
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "pin-room", Pin: "4821"})
	h := NewHandler(HandlerDeps{Store: s})

	// Asking isn't guessing, however often it happens.
	for range pinTries * 3 {
		w, out := joinFrom(t, h, "203.0.113.5", "", map[string]any{"name": "Maya", "roomId": "pin-room"})
		if w.Code != http.StatusOK || out["pinRequired"] != true || out["needPin"] != true || out["code"] != "pin_required" {
			t.Fatalf("no PIN: %d %s", w.Code, w.Body)
		}
		if cookieOf(w) != "" || out["snapshot"] != nil || out["member"] != nil {
			t.Fatalf("no PIN, and yet let in: %s", w.Body)
		}
	}
	if w, out := joinFrom(t, h, "203.0.113.5", "", map[string]any{"name": "Maya", "roomId": "pin-room", "pin": "1111"}); w.Code != http.StatusForbidden || out["code"] != "pin_wrong" {
		t.Fatalf("wrong PIN: %d %s", w.Code, w.Body)
	}
	if w, _ := joinFrom(t, h, "203.0.113.5", "", map[string]any{"name": "Maya", "roomId": "pin-room", "pin": "4821"}); w.Code != http.StatusOK || cookieOf(w) == "" {
		t.Fatalf("right PIN after a typo: %d %s", w.Code, w.Body)
	}
}

func TestPinGuessesAreSlowedDown(t *testing.T) {
	s := openTestStore(t)
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "pin-room", Pin: "4821"})
	h := NewHandler(HandlerDeps{Store: s})
	try := func(addr, pin string) (*httptest.ResponseRecorder, map[string]any) {
		return joinFrom(t, h, addr, "", map[string]any{"name": "Guest " + addr, "roomId": "pin-room", "pin": pin})
	}

	// All at once, or a script would slip its guesses past the count.
	codes := make(chan int, 40)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			w, _ := try("203.0.113.5", fmt.Sprintf("%04d", i))
			codes <- w.Code
		})
	}
	wg.Wait()
	close(codes)
	seen := map[int]int{}
	for c := range codes {
		seen[c]++
	}
	if seen[http.StatusForbidden] != pinTries || seen[http.StatusTooManyRequests] != 40-pinTries {
		t.Fatalf("40 guesses at once: %v, want %d compared and the rest refused", seen, pinTries)
	}

	w, out := try("203.0.113.5", "4821")
	wait, _ := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != http.StatusTooManyRequests || out["code"] != "pin_throttled" || wait < 1 || wait > pinWindowMS/1000 || out["retryAfter"] != float64(wait) {
		t.Fatalf("the right PIN after too many guesses: %d, Retry-After %d, %s", w.Code, wait, w.Body)
	}
	if w, _ := try("198.51.100.7", "4821"); w.Code != http.StatusOK {
		t.Fatalf("someone else pays for it: %d %s", w.Code, w.Body)
	}

	// The host picks a new PIN, and everyone starts afresh.
	ms, _ := s.RequireMembership(context.Background(), "pin-room", "", true)
	if err := s.ApplyCommand(context.Background(), ms, RoomCommand{Type: "setPin", Pin: "9000"}); err != nil {
		t.Fatal(err)
	}
	if w, _ := try("203.0.113.5", "9000"); w.Code != http.StatusOK {
		t.Fatalf("after a new PIN: %d %s", w.Code, w.Body)
	}
}

func TestPinGuardWindow(t *testing.T) {
	g, now := newPinGuard(), int64(1_000_000)
	for i := range pinTries {
		if w := g.wait("room", "a", now); w != 0 {
			t.Fatalf("held up after %d tries", i)
		}
		g.fail("room", "a", now)
		now += 1000
	}
	left := g.wait("room", "a", now)
	if want := int64(pinWindowMS - pinTries*1000); left != want {
		t.Fatalf("wait is %d, want %d", left, want)
	}
	if g.wait("room", "a", now+left-1) == 0 || g.wait("room", "a", now+left) != 0 {
		t.Fatal("the wait doesn't end when it says")
	}

	// Room after room, from one address.
	g = newPinGuard()
	for i := range pinTriesAnyRoom {
		g.fail("room"+strconv.Itoa(i), "a", now)
	}
	if g.wait("another", "a", now) == 0 || g.wait("another", "b", now) != 0 {
		t.Fatal("an address that tries every room isn't stopped, or someone else is")
	}

	// A crowd of addresses at one room leaves each fewer tries, but not none.
	g = newPinGuard()
	for i := range pinRoomAlarm {
		g.fail("room", "bot"+strconv.Itoa(i), now)
	}
	for range pinTriesAlarmed {
		if g.wait("room", "guest", now) != 0 {
			t.Fatal("a guest is locked out by strangers' guesses")
		}
		g.fail("room", "guest", now)
	}
	if g.wait("room", "guest", now) == 0 {
		t.Fatal("still the full number of tries while the room is under attack")
	}
	g.sweep(now + pinWindowMS)
	if len(g.wrong) != 0 {
		t.Fatalf("%d keys kept for ever", len(g.wrong))
	}
}

func TestClientAddr(t *testing.T) {
	for _, c := range []struct{ peer, real, forwarded, want string }{
		{"203.0.113.5:99", "", "", "203.0.113.5"},
		{"203.0.113.5:99", "198.51.100.1", "198.51.100.2", "203.0.113.5"}, // not our proxy's word
		{"127.0.0.1:99", "198.51.100.1", "", "198.51.100.1"},
		{"10.0.0.2:99", "", "192.0.2.1, 198.51.100.2", "198.51.100.2"}, // the first is made up
		{"[::1]:99", "2001:db8:1:2:3:4:5:6", "", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2:aaaa::1]:99", "", "", "2001:db8:1:2::/64"},
		{"[::ffff:203.0.113.5]:99", "", "", "203.0.113.5"},
		{"127.0.0.1:99", "nonsense", "", "127.0.0.1"},
		{"", "", "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.peer
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := ClientAddr(r); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestKickedGuestStaysOut(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	h := NewHandler(HandlerDeps{Store: s})
	in := map[string]any{"name": "Maya", "roomId": "open-room"}
	w, out := joinFrom(t, h, "203.0.113.5", "", in)
	cookie, id := cookieOf(w), out["member"].(map[string]any)["id"].(string)
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "kickMember", MemberID: id}); err != nil {
		t.Fatal(err)
	}

	refused := func(what, addr, cookie, name string) {
		t.Helper()
		w, out := joinFrom(t, h, addr, cookie, map[string]any{"name": name, "roomId": "open-room"})
		if w.Code != http.StatusForbidden || out["code"] != "kicked" {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	refused("Join again", "203.0.113.5", cookie, "Maya")
	refused("under another name", "203.0.113.5", cookie, "Someone Else")
	refused("from another network", "198.51.100.9", cookie, "Maya")
	refused("with the cookie cleared", "203.0.113.5", "", " MAYA ")
	// Others in the same home aren't meant.
	if w, _ := joinFrom(t, h, "203.0.113.5", "", map[string]any{"name": "Leo", "roomId": "open-room"}); w.Code != http.StatusOK {
		t.Errorf("Leo, at the same address: %d %s", w.Code, w.Body)
	}
	if err := s.db.QueryRow(`SELECT 1 FROM room_bans WHERE addr_hash LIKE '%203.0.113%'`).Scan(new(int)); err == nil {
		t.Error("the address itself is in the database")
	}

	snap, _ := s.RoomSnapshot(ctx, "open-room", host.Member.ID, true, 0)
	if len(snap.Removed) != 1 || snap.Removed[0].Name != "Maya" {
		t.Fatalf("the host sees %+v removed", snap.Removed)
	}
	leo, _ := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Ana", RoomID: "open-room"})
	if leo.Snapshot.Removed != nil {
		t.Error("a guest sees who was removed")
	}
	guest, _ := s.RequireMembership(ctx, "open-room", leo.Token, false)
	if err := s.ApplyCommand(ctx, guest, RoomCommand{Type: "allowBack", MemberID: snap.Removed[0].ID}); codeOf(err) != "host_only" {
		t.Errorf("a guest allows someone back: %v", err)
	}
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "allowBack", MemberID: snap.Removed[0].ID}); err != nil {
		t.Fatal(err)
	}
	if w, _ := joinFrom(t, h, "203.0.113.5", cookie, in); w.Code != http.StatusOK {
		t.Fatalf("allowed back: %d %s", w.Code, w.Body)
	}
}

func TestLeavingAndClosingBanNobody(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	maya := joinTestGuest(t, s, "open-room", "Maya")
	if err := s.KickMember(ctx, "open-room", maya.Member.ID, true); err != nil {
		t.Fatal(err)
	}
	back, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Maya", RoomID: "open-room", SessionToken: maya.Token})
	if err != nil {
		t.Fatalf("back after leaving: %v", err)
	}
	_ = s.ApplyCommand(ctx, host, RoomCommand{Type: "kickMember", MemberID: back.Member.ID})
	if err := s.CloseRoom(ctx, "open-room"); err != nil {
		t.Fatal(err)
	}
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Maya", RoomID: "open-room", SessionToken: maya.Token}); err != nil {
		t.Fatalf("a new room of the same name: %v", err)
	}
}

// Turned away at the door is not removed from the room: they may ask again.
func TestTurnedAwayGuestMayAskAgainLater(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "door-room", RequireApproval: true})
	maya := joinTestGuest(t, s, "door-room", "Maya")
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "approveMember", MemberID: maya.Member.ID}); err != nil {
		t.Fatal(err)
	}
	again := CreateOrJoinOptions{Name: "Maya", RoomID: "door-room", SessionToken: maya.Token}
	_, err := s.CreateOrJoinRoom(ctx, again)
	if codeOf(err) != "denied_wait" || err.(*RoomError).RetryAfter < 1 {
		t.Fatalf("at once: %v", err)
	}
	if snap, _ := s.RoomSnapshot(ctx, "door-room", host.Member.ID, true, 0); len(snap.Removed) != 0 {
		t.Error("they are listed as removed")
	}
	if _, err := s.db.Exec(`UPDATE room_bans SET until_at = ?`, NowMS()-1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrJoinRoom(ctx, again); err != nil {
		t.Fatalf("later: %v", err)
	}
}

func TestTwoPeopleCantShareAName(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	openTestRoom(t, s, CreateOrJoinOptions{Name: "Priya", CustomCode: "open-room"})
	maya := joinTestGuest(t, s, "open-room", "Maya Lin")
	for _, name := range []string{"Maya Lin", "maya lin", "  MAYA   LIN ", "Ｍaya Lin", "Maya\u200b Lin", "\u202eMaya Lin", "priya"} {
		_, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: name, RoomID: "open-room"})
		if codeOf(err) != "name_taken" {
			t.Errorf("a stranger called %q: %v", name, err)
		}
	}
	for _, name := range []string{"", " ", "\u200b", "\u202e\u2066"} {
		if _, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: name, RoomID: "open-room"}); codeOf(err) != "name_required" {
			t.Errorf("a name nobody can see, %q: %v", name, err)
		}
	}

	same := CreateOrJoinOptions{Name: "maya lin", RoomID: "open-room", SessionToken: maya.Token}
	back, err := s.CreateOrJoinRoom(ctx, same)
	if err != nil || back.Member.ID != maya.Member.ID {
		t.Fatalf("Maya comes back: %+v, %v", back.Member, err)
	}
	same.Name = "Priya"
	if _, err := s.CreateOrJoinRoom(ctx, same); codeOf(err) != "name_taken" {
		t.Errorf("Maya comes back as the host: %v", err)
	}
	// The name is free again once she has gone.
	_ = s.KickMember(ctx, "open-room", maya.Member.ID, true)
	joinTestGuest(t, s, "open-room", "Maya Lin")

	// At the same moment, too.
	var wg sync.WaitGroup
	got := make(chan string, 12)
	for range 12 {
		wg.Go(func() {
			_, err := s.CreateOrJoinRoom(ctx, CreateOrJoinOptions{Name: "Leo", RoomID: "open-room"})
			got <- codeOf(err)
		})
	}
	wg.Wait()
	close(got)
	in := 0
	for code := range got {
		if code == "" {
			in++
		} else if code != "name_taken" {
			t.Errorf("Leo is refused with %q", code)
		}
	}
	if in != 1 {
		t.Errorf("%d people called Leo", in)
	}
}

func TestRoomWithoutItsHost(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{Name: "Priya", CustomCode: "open-room"})
	maya := joinTestGuest(t, s, "open-room", "Maya")
	see := func() RoomSnapshot {
		t.Helper()
		snap, err := s.RoomSnapshot(ctx, "open-room", maya.Member.ID, false, 0)
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	_, _, leave := s.Hub().SubscribeRoom("open-room", host.Member.ID, true, 0)
	_, _, mayaLeaves := s.Hub().SubscribeRoom("open-room", maya.Member.ID, false, 0)
	defer mayaLeaves()
	if see().HostAway {
		t.Fatal("the host is here")
	}
	// A lost connection isn't leaving: the seat is kept.
	leave()
	if snap := see(); !snap.HostAway || snap.HostID != host.Member.ID {
		t.Fatalf("the host is offline: away %v, host %s", snap.HostAway, snap.HostID)
	}
	_, _, leave = s.Hub().SubscribeRoom("open-room", host.Member.ID, true, 0)
	if snap := see(); snap.HostAway || snap.HostID != host.Member.ID {
		t.Fatal("the host is back")
	}

	// Handed over, it stays so while the new host is here, even if the owner
	// comes in again, and goes back to them when nobody else is.
	if err := s.TransferHost(ctx, "open-room", maya.Member.ID); err != nil {
		t.Fatal(err)
	}
	openAgain := CreateOrJoinOptions{Name: "Priya", RoomID: "open-room", IsOwner: true}
	if _, err := s.CreateOrJoinRoom(ctx, openAgain); err != nil {
		t.Fatal(err)
	}
	if see().HostID != maya.Member.ID {
		t.Fatal("the owner took the room from a host who is here")
	}
	mayaLeaves()
	if _, err := s.CreateOrJoinRoom(ctx, openAgain); err != nil {
		t.Fatal(err)
	}
	if see().HostID != host.Member.ID {
		t.Fatal("the owner didn't get the room back from a host who is gone")
	}

	// A guest who hosts can't put the owner out.
	_ = s.TransferHost(ctx, "open-room", maya.Member.ID)
	ms, _ := s.RequireMembership(ctx, "open-room", maya.Token, false)
	if err := s.ApplyCommand(ctx, ms, RoomCommand{Type: "kickMember", MemberID: host.Member.ID}); codeOf(err) != "bad_member" {
		t.Fatalf("a guest removes the owner: %v", err)
	}
	// And the room goes to nobody who isn't in it.
	if err := s.TransferHost(ctx, "open-room", "someone-else"); codeOf(err) != "no_member" {
		t.Fatalf("handed to a stranger: %v", err)
	}
	leave()
}

func TestHostWhoLeavesIsFollowedBySomeoneWhoIsHere(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	joinTestGuest(t, s, "open-room", "Offline")
	here := joinTestGuest(t, s, "open-room", "Here")
	_, _, leave := s.Hub().SubscribeRoom("open-room", here.Member.ID, false, 0)
	defer leave()
	if err := s.KickMember(ctx, "open-room", host.Member.ID, true); err != nil {
		t.Fatal(err)
	}
	if room, _ := s.getRoomRow(ctx, "open-room"); room.hostID != here.Member.ID {
		t.Fatal("the room went to someone who isn't here")
	}
}

// An empty room keeps its door: whoever comes first isn't let in, let alone made
// its host.
func TestEmptyRoomStillAsksForApproval(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "door-room", RequireApproval: true})
	if err := s.KickMember(ctx, "door-room", host.Member.ID, true); err != nil {
		t.Fatal(err)
	}
	stranger := joinTestGuest(t, s, "door-room", "Stranger")
	if stranger.Member.Approved || stranger.Snapshot.HostID == stranger.Member.ID {
		t.Fatalf("a stranger walked into an empty room: %+v", stranger.Snapshot)
	}
	openTestRoom(t, s, CreateOrJoinOptions{RoomID: "door-room"})
	if room, _ := s.getRoomRow(ctx, "door-room"); room.hostID == "" || room.hostID == stranger.Member.ID {
		t.Fatal("the owner came back and isn't the host")
	}
}

// The room's rules have nothing to do with the video: changing one must not end
// anybody's "Pause me", which a new revision does.
func TestRulesLeaveThePlaybackAlone(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	seedTestMedia(t, s, "clip.mp4", []byte("fake"))
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	maya := joinTestGuest(t, s, "open-room", "Maya")
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "play"}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.getRoomRow(ctx, "open-room")
	on := true
	for _, cmd := range []RoomCommand{
		{Type: "setPin", Pin: "4821"}, {Type: "setControlMode", ControlMode: ControlShared},
		{Type: "setRequireApproval", RequireApproval: &on}, {Type: "transferHost", MemberID: maya.Member.ID},
	} {
		if err := s.ApplyCommand(ctx, host, cmd); err != nil {
			t.Fatalf("%s: %v", cmd.Type, err)
		}
	}
	after, _ := s.getRoomRow(ctx, "open-room")
	if after.revision != before.revision || !after.playing {
		t.Fatalf("revision %d became %d, playing %v", before.revision, after.revision, after.playing)
	}
}

// A command that was on its way when its sender was removed changes nothing.
func TestCommandsFromSomeoneWhoWasRemoved(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	seedTestMedia(t, s, "clip.mp4", []byte("fake"))
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room", ControlMode: ControlShared})
	maya := joinTestGuest(t, s, "open-room", "Maya")
	ms, _ := s.RequireMembership(ctx, "open-room", maya.Token, false)
	if err := s.KickMember(ctx, "open-room", maya.Member.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []RoomCommand{{Type: "chat", Text: "still here"}, {Type: "play"}, {Type: "seek", Position: 5}} {
		if err := s.ApplyCommand(ctx, ms, cmd); codeOf(err) != "join_required" {
			t.Errorf("%s: %v", cmd.Type, err)
		}
	}
	if _, err := s.RoomSnapshot(ctx, "open-room", maya.Member.ID, false, 0); codeOf(err) != "join_required" {
		t.Errorf("snapshot: %v", err)
	}
}

func TestChatFloodIsSlowedDown(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	member := func(name string) Membership {
		t.Helper()
		ms, err := s.RequireMembership(ctx, "open-room", joinTestGuest(t, s, "open-room", name).Token, false)
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	maya, leo := member("Maya"), member("Leo")
	// All at once, as a script would.
	var sent atomic.Int32
	var wg sync.WaitGroup
	for i := range chatBurstMax * 3 {
		wg.Go(func() {
			err := s.ApplyCommand(ctx, maya, RoomCommand{Type: "chat", Text: fmt.Sprintf("message %d", i)})
			var re *RoomError
			switch {
			case err == nil:
				sent.Add(1)
			case !errors.As(err, &re) || re.Status != http.StatusTooManyRequests || re.Code != "chat_slow_down" || re.RetryAfter < 1 || re.RetryAfter > chatWindowMS/1000:
				t.Errorf("refused with %+v", err)
			}
		})
	}
	wg.Wait()
	var kept int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE author_id = ?`, maya.Member.ID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != chatBurstMax || kept != chatBurstMax {
		t.Fatalf("%d messages went out and %d are kept, want %d", sent.Load(), kept, chatBurstMax)
	}
	if err := s.ApplyCommand(ctx, leo, RoomCommand{Type: "chat", Text: "hello"}); err != nil {
		t.Fatalf("someone else pays for it: %v", err)
	}
}

func TestChatRateWindow(t *testing.T) {
	h, now := NewHub(), int64(1_000_000)
	for i := range chatBurstMax {
		if h.AllowChat("a", now+int64(i)*100) != 0 {
			t.Fatalf("held up after %d messages", i)
		}
	}
	now += chatBurstMax * 100
	left := h.AllowChat("a", now)
	if want := int64(chatWindowMS - chatBurstMax*100); left != want {
		t.Fatalf("wait is %d, want %d", left, want)
	}
	// Trying again doesn't make the wait any longer.
	if h.AllowChat("a", now+left-1) != 1 || h.AllowChat("a", now+left) != 0 {
		t.Fatal("the wait doesn't end when it says")
	}
	h.Sweep(now + left + chatWindowMS)
	if len(h.chatRate) != 0 {
		t.Fatalf("%d people kept for ever", len(h.chatRate))
	}
}

// Each lobby that polls held one database connection and waited for another.
func TestManyLobbiesAtOnce(t *testing.T) {
	s := openTestStore(t)
	seedTestMedia(t, s, "clip.mp4", []byte("fake"))
	for i := range 6 {
		openTestRoom(t, s, CreateOrJoinOptions{CustomCode: fmt.Sprintf("room-%d", i)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			for range 5 {
				if rooms := s.ListOwnedRooms(ctx, "", true); len(rooms) != 6 || rooms[0].VideoTitle != "clip" {
					t.Errorf("%d rooms: %+v (%v)", len(rooms), rooms, ctx.Err())
					return
				}
			}
		})
	}
	wg.Wait()
}

// A database from before removals were remembered gains what they need, and keeps
// its people.
func TestOlderDatabaseLearnsAboutRemovals(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	maya := joinTestGuest(t, s, "open-room", "Maya")
	for _, q := range []string{`DROP TABLE room_bans`, `ALTER TABLE members DROP COLUMN addr_hash`, `DELETE FROM settings WHERE key = 'addr_salt'`} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(dir); err != nil {
		t.Fatalf("open the older database: %v", err)
	}
	defer s.Close()
	again := CreateOrJoinOptions{Name: "Maya", RoomID: "open-room", SessionToken: maya.Token, Addr: "203.0.113.5"}
	if back, err := s.CreateOrJoinRoom(context.Background(), again); err != nil || back.Member.ID != maya.Member.ID {
		t.Fatalf("Maya comes back: %v", err)
	}
	if err := s.KickMember(context.Background(), "open-room", maya.Member.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrJoinRoom(context.Background(), again); codeOf(err) != "kicked" {
		t.Fatalf("after being removed: %v", err)
	}
}

// The door can show the PIN's field at once, and learns nothing that trying to
// join wouldn't tell.
func TestStatusSaysWhichRoomAsksForAPin(t *testing.T) {
	s := openTestStore(t)
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "pin-room", Pin: "4821"})
	openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "open-room"})
	h := NewHandler(HandlerDeps{Store: s})
	asks := func(code, cookie string) bool {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/watch/api/status?code="+code, nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: GuestCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var st LobbyStatus
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("status: %d %v", w.Code, err)
		}
		return st.NeedsPin
	}
	if !asks("pin-room", "") || !asks("Pin-Room", "") {
		t.Error("a room with a PIN doesn't say so")
	}
	for _, code := range []string{"open-room", "no-such-room", "", "x", "%27+OR+1%3D1"} {
		if asks(code, "") {
			t.Errorf("%q asks for a PIN", code)
		}
	}
	w, _ := joinFrom(t, h, "203.0.113.5", "", map[string]any{"name": "Maya", "roomId": "pin-room", "pin": "4821"})
	if asks("pin-room", cookieOf(w)) {
		t.Error("someone already in the room is asked again")
	}
	if err := s.SetSiteLocked(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if asks("pin-room", "") {
		t.Error("a locked site tells of its rooms")
	}
}
