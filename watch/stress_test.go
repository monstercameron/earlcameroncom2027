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
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func noPartsLeft(t *testing.T, s *Store) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(s.MediaDir(), ".incoming", "*")); len(left) != 0 {
		t.Errorf("unfinished uploads left behind: %v", left)
	}
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	if s.inFlightBytes != 0 || len(s.activeParts) != 0 {
		t.Errorf("%d bytes and %d parts still reserved", s.inFlightBytes, len(s.activeParts))
	}
}

// slowBody hands out its bytes in small pieces, so that uploads overlap.
type slowBody struct{ left int }

func (b *slowBody) Read(p []byte) (int, error) {
	if b.left == 0 {
		return 0, io.EOF
	}
	time.Sleep(time.Millisecond)
	n := min(len(p), b.left, 32<<10)
	for i := range p[:n] {
		p[i] = 'x'
	}
	b.left -= n
	return n, nil
}

func TestParallelUploadsNeverPassTheQuota(t *testing.T) {
	const size = 256 << 10
	for _, declared := range []bool{true, false} {
		t.Run(fmt.Sprintf("declared=%v", declared), func(t *testing.T) {
			s := openTestStore(t)
			seedTestMedia(t, s, "already.mp4", bytes.Repeat([]byte("x"), size))
			s.quotaForTest = 5*size + size/2 // room for four more
			ctx := context.Background()

			var over atomic.Bool
			stop := make(chan struct{})
			var watcher, wg sync.WaitGroup
			watcher.Go(func() {
				for {
					select {
					case <-stop:
						return
					case <-time.After(2 * time.Millisecond):
						if s.MediaUsedBytes() > s.quotaForTest {
							over.Store(true)
						}
					}
				}
			})
			var ok, full atomic.Int32
			for range 16 {
				wg.Go(func() {
					length := int64(-1)
					if declared {
						length = size
					}
					// One name for all: none may replace another.
					_, err := s.SaveUpload(ctx, "film.mp4", "", "", &slowBody{left: size}, length)
					switch {
					case err == nil:
						ok.Add(1)
					case codeOf(err) == "no_space":
						full.Add(1)
					default:
						t.Errorf("upload: %v", err)
					}
				})
			}
			wg.Wait()
			close(stop)
			watcher.Wait()
			if over.Load() || s.MediaUsedBytes() > s.quotaForTest {
				t.Errorf("%d bytes in a library of %d", s.MediaUsedBytes(), s.quotaForTest)
			}
			if ok.Load()+full.Load() != 16 || ok.Load() > 4 || (declared && ok.Load() != 4) {
				t.Errorf("%d uploads fitted and %d didn't", ok.Load(), full.Load())
			}
			files, _ := filepath.Glob(filepath.Join(s.MediaDir(), "film*.mp4"))
			if len(files) != int(ok.Load()) {
				t.Errorf("%d uploads were accepted, %d files are there: %v", ok.Load(), len(files), files)
			}
			for _, f := range files {
				if fi, err := os.Stat(f); err != nil || fi.Size() != size {
					t.Errorf("%s is damaged", f)
				}
			}
			noPartsLeft(t, s)
			// What was refused left no mark: with room made, the next one fits.
			s.quotaForTest += size
			if _, err := s.SaveUpload(ctx, "next.mp4", "", "", &slowBody{left: size}, size); err != nil {
				t.Errorf("after making room: %v", err)
			}
		})
	}
}

type brokenBody struct {
	n     int
	panic bool
}

func (b *brokenBody) Read(p []byte) (int, error) {
	if b.n--; b.n >= 0 {
		return copy(p, "some of the film"), nil
	}
	if b.panic {
		panic("the reader broke")
	}
	return 0, errors.New("connection reset")
}

func TestBrokenUploadsLeaveNothingBehind(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, err := s.SaveUpload(ctx, "film.mp4", "", "", &brokenBody{n: 3}, 1<<20); codeOf(err) != "upload_dropped" {
		t.Fatalf("dropped connection: %v", err)
	}
	noPartsLeft(t, s)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		_, _ = s.SaveUpload(ctx, "film.mp4", "", "", &brokenBody{n: 3, panic: true}, -1)
	}()
	noPartsLeft(t, s)

	// A real connection that goes away in the middle of a film.
	h := NewHandler(HandlerDeps{Store: s, IsOwner: func(context.Context) bool { return true }})
	srv := httptest.NewServer(h)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "PUT /watch/api/upload?name=film.mp4 HTTP/1.1\r\nHost: x\r\nContent-Length: 1000000\r\n\r\n%s", strings.Repeat("x", 5000))
	time.Sleep(200 * time.Millisecond)
	s.quotaMu.Lock()
	reserved := s.inFlightBytes
	s.quotaMu.Unlock()
	if reserved != 1000000 {
		t.Errorf("%d bytes reserved while it runs", reserved)
	}
	conn.Close()
	srv.Close() // waits for the handler
	noPartsLeft(t, s)

	// A server that stopped leaves its parts; the next one clears them, but not
	// one that is still being written.
	dir := filepath.Join(s.MediaDir(), ".incoming")
	old, fresh := filepath.Join(dir, "old.part"), filepath.Join(dir, "fresh.part")
	for _, p := range []string{old, fresh} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * stalePartMaxAge)
	_ = os.Chtimes(old, past, past)
	s.cleanStaleIncoming()
	if _, err := os.Stat(old); err == nil {
		t.Error("an abandoned part is kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a fresh part is gone")
	}
}

func TestStalledViewerIsCutOffAndHoldsNobodyUp(t *testing.T) {
	hub := NewHub()
	stalled, _, leave := hub.SubscribeRoom("room", "stalled", false, 0)
	defer leave()
	healthy, _, leave2 := hub.SubscribeRoom("room", "healthy", false, 0)
	defer leave2()
	<-stalled // the healthy one coming in

	const n = subQueue * 3
	got := make(chan int, 1)
	go func() {
		count, last := 0, int64(0)
		for ev := range healthy {
			if ev.ID <= last {
				t.Errorf("event %d after %d", ev.ID, last)
			}
			last = ev.ID
			if ev.Event == "chat" {
				count++
			}
			if ev.Event == "closed" {
				break
			}
		}
		got <- count
	}()
	start := time.Now()
	for i := range n {
		hub.PublishJSON("room", "chat", i, "")
		time.Sleep(50 * time.Microsecond) // as fast as nobody chats, but the reader gets its turn
	}
	hub.PublishJSON("room", "closed", nil, "")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("a stalled viewer held the room up for %v", took)
	}
	if c := <-got; c != n {
		t.Errorf("the healthy viewer got %d of %d messages", c, n)
	}
	count := 0
	for range stalled { // ends: the channel is closed
		count++
	}
	if count != subQueue {
		t.Errorf("%d events were waiting for the stalled viewer", count)
	}
	if hub.ConnectedCount("room") != 1 {
		t.Error("the stalled viewer is still in the room")
	}
}

func TestReactionsGiveWayToWhatMatters(t *testing.T) {
	hub := NewHub()
	ch, _, leave := hub.SubscribeRoom("room", "slow", false, 0)
	defer leave()
	for range subQueue * 4 {
		hub.PublishJSON("room", "reaction", nil, "")
		hub.PublishJSON("room", "typing", nil, "")
	}
	hub.PublishJSON("room", "kick", nil, "slow")
	last := SSEEvent{}
	for len(ch) > 0 {
		last = <-ch
	}
	if last.Event != "kick" {
		t.Fatalf("a burst of reactions pushed out the kick; last is %q", last.Event)
	}
}

func TestClosedRoomLeavesNothingInTheHub(t *testing.T) {
	hub := NewHub()
	ch, _, leave := hub.SubscribeRoom("room", "someone", false, 0)
	hub.PublishJSON("room", "closed", nil, "")
	hub.ForgetRoom("room")
	if ev := <-ch; ev.Event != "closed" {
		t.Fatalf("got %q", ev.Event)
	}
	if _, open := <-ch; open {
		t.Fatal("the stream goes on")
	}
	leave()
	leave() // harmless
	hub.BroadcastState("room")
	if len(hub.rings) != 0 || len(hub.subs) != 0 || len(hub.online) != 0 {
		t.Fatalf("left behind: %d rings, %d subs, %d online", len(hub.rings), len(hub.subs), len(hub.online))
	}
}

// stressViewer follows a room as the page does, coming back when it is cut off.
type stressViewer struct {
	name, token string
	id          string
	messages    map[int64]int
	ended       string // the event that ended it
}

func (v *stressViewer) follow(ctx context.Context, base string) error {
	since, lastEvent := int64(0), ""
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/watch/api/rooms/party/events?since=%d", base, since), nil)
		req.AddCookie(&http.Cookie{Name: GuestCookie, Value: v.token})
		req.Header.Set("Last-Event-ID", lastEvent)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			v.ended = strconv.Itoa(res.StatusCode)
			return nil
		}
		lines := bufio.NewScanner(res.Body)
		lines.Buffer(nil, 4<<20)
		event := ""
		keep := func(m RoomMessage) { v.messages[m.ID]++; since = max(since, m.ID) }
		for lines.Scan() {
			field, value, _ := strings.Cut(lines.Text(), ": ")
			switch field {
			case "id":
				lastEvent = value
			case "event":
				event = value
			case "data":
				switch event {
				case "snapshot":
					var snap RoomSnapshot
					if err := json.Unmarshal([]byte(value), &snap); err != nil {
						res.Body.Close()
						return err
					}
					for _, m := range snap.Messages {
						keep(m)
					}
				case "chat":
					var p struct{ Message RoomMessage }
					if err := json.Unmarshal([]byte(value), &p); err != nil {
						res.Body.Close()
						return err
					}
					keep(p.Message)
				case "kick", "closed":
					v.ended = event
				}
			}
		}
		_ = lines.Err() // cut off, which is what happens here: come back
		res.Body.Close()
		if v.ended != "" {
			return nil
		}
	}
	return ctx.Err()
}

func TestRoomUnderStress(t *testing.T) {
	s := openTestStore(t)
	clip := seedTestMedia(t, s, "clip.mp4", []byte("fake"))
	other := seedTestMedia(t, s, "other.mp4", []byte("fake too"))
	srv := httptest.NewServer(NewHandler(HandlerDeps{Store: s}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	host := openTestRoom(t, s, CreateOrJoinOptions{CustomCode: "party", ControlMode: ControlShared})
	if err := s.ApplyCommand(ctx, host, RoomCommand{Type: "load", MediaID: clip.ID}); err != nil {
		t.Fatal(err)
	}

	const healthy, stalled = 20, 5
	viewers := make([]*stressViewer, healthy)
	var reading sync.WaitGroup
	for i := range viewers {
		name := fmt.Sprintf("Guest %d", i)
		res := joinTestGuest(t, s, "party", name)
		v := &stressViewer{name: name, token: res.Token, id: res.Member.ID, messages: map[int64]int{}}
		viewers[i] = v
		reading.Go(func() {
			if err := v.follow(ctx, srv.URL); err != nil {
				t.Errorf("%s: %v", v.name, err)
			}
		})
	}
	// These ask for the stream and then never read a byte of it.
	for i := range stalled {
		res := joinTestGuest(t, s, "party", fmt.Sprintf("Stalled %d", i))
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.(*net.TCPConn).SetReadBuffer(1024)
		fmt.Fprintf(conn, "GET /watch/api/rooms/party/events HTTP/1.1\r\nHost: x\r\nCookie: %s=%s\r\n\r\n", GuestCookie, res.Token)
	}
	for deadline := time.Now().Add(20 * time.Second); s.Hub().ConnectedCount("party") < healthy+stalled; {
		if time.Now().After(deadline) {
			t.Fatalf("%d connected", s.Hub().ConnectedCount("party"))
		}
		time.Sleep(5 * time.Millisecond)
	}

	kicked := map[string]bool{viewers[0].id: true, viewers[1].id: true, viewers[2].id: true}
	var slowest atomic.Int64
	var refused sync.Map
	do := func(ms Membership, cmd RoomCommand) {
		start := time.Now()
		err := s.ApplyCommand(ctx, ms, cmd)
		if took := int64(time.Since(start)); took > slowest.Load() {
			slowest.Store(took)
		}
		var re *RoomError
		if err != nil && !errors.As(err, &re) {
			t.Errorf("%s by %s: %v", cmd.Type, ms.Member.Name, err)
		} else if err != nil {
			refused.Store(cmd.Type+" "+re.Code, true)
			if !kicked[ms.Member.ID] && re.Code != "slow_down" && re.Code != "host_only" && re.Code != "media_not_found" {
				t.Errorf("%s by %s: %v", cmd.Type, ms.Member.Name, err)
			}
		}
	}
	before, _ := s.getRoomRow(ctx, "party")
	var busy sync.WaitGroup
	for i, v := range viewers {
		ms, err := s.RequireMembership(ctx, "party", v.token, false)
		if err != nil {
			t.Fatal(err)
		}
		busy.Go(func() {
			for n := range 5 {
				do(ms, RoomCommand{Type: "chat", Text: fmt.Sprintf("%s says %d", v.name, n)})
				do(ms, RoomCommand{Type: "react", Emoji: Reactions[n%len(Reactions)]})
				do(ms, RoomCommand{Type: "seek", Position: float64(i + n)})
				do(ms, RoomCommand{Type: []string{"play", "pause"}[n%2]})
				do(ms, RoomCommand{Type: "typing", On: n%2 == 0})
				do(ms, RoomCommand{Type: "buffering", On: n%2 == 0})
			}
		})
	}
	busy.Go(func() { // the host, meanwhile
		for i := range 3 {
			do(host, RoomCommand{Type: "kickMember", MemberID: viewers[i].id})
			do(host, RoomCommand{Type: "transferHost", MemberID: viewers[10+i].id})
			do(host, RoomCommand{Type: "load", MediaID: []string{other.ID, clip.ID}[i%2]})
			do(host, RoomCommand{Type: "setPin", Pin: strconv.Itoa(1000 + i)})
			if err := s.SetSiteLocked(ctx, i%2 == 0); err != nil {
				t.Error(err)
			}
		}
		if err := s.DeleteMedia(ctx, other.ID); err != nil {
			t.Errorf("delete the video on screen: %v", err)
		}
	})
	busy.Go(func() {
		for range 4 {
			if _, err := s.ScanLibrary(ctx); err != nil {
				t.Errorf("scan: %v", err)
			}
			s.ListOwnedRooms(ctx, "", true)
			s.AdminState(ctx)
			s.PruneStaleRooms(ctx, NowMS())
			s.Hub().Sweep(NowMS())
		}
	})
	busy.Wait()

	after, ok := s.getRoomRow(ctx, "party")
	if !ok || after.revision <= before.revision {
		t.Fatalf("room %v, revision %d", ok, after.revision)
	}
	if after.mediaID != clip.ID {
		t.Errorf("the room shows %q after its video was deleted", after.mediaID)
	}
	if room, _ := s.getRoomRow(ctx, "party"); !func() bool {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM members WHERE room_id = 'party' AND id = ? AND approved = 1`, room.hostID).Scan(&n)
		return n == 1
	}() {
		t.Error("the room's host isn't in the room")
	}
	if d := time.Duration(slowest.Load()); d > 15*time.Second {
		t.Errorf("one command took %v with stalled viewers in the room", d)
	}
	var ids []int64
	rows, err := s.db.Query(`SELECT id FROM messages WHERE room_id = 'party' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()

	if err := s.CloseRoom(ctx, "party"); err != nil {
		t.Fatal(err)
	}
	reading.Wait()
	for i, v := range viewers {
		if i < 3 {
			if v.ended != "kick" && v.ended != "401" {
				t.Errorf("%s was removed and saw %q", v.name, v.ended)
			}
			continue
		}
		if v.ended != "closed" && v.ended != "401" {
			t.Errorf("%s saw the room end with %q", v.name, v.ended)
		}
		missed := 0
		for _, id := range ids {
			if v.messages[id] == 0 {
				missed++
			}
		}
		if missed > 0 && v.ended == "closed" {
			t.Errorf("%s missed %d of %d messages", v.name, missed, len(ids))
		}
	}
	refused.Range(func(k, _ any) bool { t.Logf("refused: %v", k); return true })
	t.Logf("%d messages, revision %d, slowest command %v", len(ids), after.revision, time.Duration(slowest.Load()))
}
