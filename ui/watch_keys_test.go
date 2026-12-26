//go:build !js || !wasm

package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

func TestWatchShortcuts(t *testing.T) {
	for _, c := range []struct {
		press watchKeyPress
		want  string
	}{
		{watchKeyPress{Key: " "}, "play"},
		{watchKeyPress{Key: "k"}, "play"},
		{watchKeyPress{Key: "K", Shift: true}, "play"},
		{watchKeyPress{Key: "m"}, "mute"},
		{watchKeyPress{Key: "F"}, "fullscreen"},
		{watchKeyPress{Key: "ArrowLeft"}, "back"},
		{watchKeyPress{Key: "ArrowRight", Repeat: true}, "forward"},
		{watchKeyPress{Key: "Escape"}, "escape"},
		{watchKeyPress{Key: "x"}, ""},
		{watchKeyPress{Key: ""}, ""},

		// Nothing a person types reaches the video.
		{watchKeyPress{Key: " ", In: "field"}, ""},
		{watchKeyPress{Key: "k", In: "field"}, ""},
		{watchKeyPress{Key: "ArrowLeft", In: "field"}, ""},
		{watchKeyPress{Key: "Escape", In: "field"}, "escapeField"},

		// After a press on a button the letters go on working; Space presses it.
		{watchKeyPress{Key: "m", In: "press"}, "mute"},
		{watchKeyPress{Key: " ", In: "press"}, ""},
		{watchKeyPress{Key: "Enter", In: "press"}, ""},
		{watchKeyPress{Key: "ArrowRight", In: "press"}, "forward"},

		// Sliders, tabs and radio buttons use the arrows themselves.
		{watchKeyPress{Key: "ArrowRight", In: "slider"}, ""},
		{watchKeyPress{Key: "ArrowRight", In: "choice"}, ""},
		{watchKeyPress{Key: " ", In: "slider"}, "play"},
		{watchKeyPress{Key: " ", In: "choice"}, ""},

		// A key held down doesn't switch back and forth.
		{watchKeyPress{Key: "k", Repeat: true}, ""},
		{watchKeyPress{Key: "f", Repeat: true}, ""},

		{watchKeyPress{Key: "Escape", In: "dialog"}, ""},
		{watchKeyPress{Key: "k", In: "dialog"}, ""},
	} {
		if got := watchShortcut(c.press); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.press, got, c.want)
		}
	}
	if watchSeekKey("ArrowUp") <= 0 || watchSeekKey("ArrowDown") >= 0 || watchSeekKey("PageUp") <= watchSeekKey("ArrowRight") || watchSeekKey("Tab") != 0 {
		t.Error("the timeline's keys move it the wrong way")
	}
}

func TestWatchAdminNumbers(t *testing.T) {
	for in, want := range map[string]float64{"4": 4, " 0,5 ": 0.5, "500": 500} {
		if got, why := watchQuotaOf(in); got != want || why != "" {
			t.Errorf("quota %q: got %v, %q", in, got, why)
		}
	}
	for _, in := range []string{"", "0", "0.1", "501", "-3", "NaN", "Inf", "1e9", "four"} {
		if got, why := watchQuotaOf(in); why == "" {
			t.Errorf("quota %q was taken as %v", in, got)
		}
	}
	if e, i, why := watchHoursOf("0", "2160"); e != 0 || i != 2160 || why != "" {
		t.Errorf("0 and 2160 hours: %d, %d, %q", e, i, why)
	}
	for _, in := range [][2]string{{"721", "24"}, {"24", "2161"}, {"-1", "24"}, {"1.5", "24"}, {"", ""}} {
		if _, _, why := watchHoursOf(in[0], in[1]); why == "" {
			t.Errorf("hours %v were taken", in)
		}
	}
	// What the page accepts, the server keeps as it is.
	s, _, _, _ := setupWatchTest(t)
	for _, gb := range []float64{watchQuotaMin, 7.5, watchQuotaMax} {
		if err := s.SetQuotaGB(t.Context(), gb); err != nil || s.QuotaGB() != gb {
			t.Errorf("limit %v became %v (%v)", gb, s.QuotaGB(), err)
		}
	}
	cfg := watch.RetentionConfig{EmptyHours: watchEmptyMax, IdleHours: watchIdleMax}
	if got, err := s.SetRetentionConfig(t.Context(), cfg); err != nil || got != cfg {
		t.Errorf("hours %+v became %+v (%v)", cfg, got, err)
	}
	for n, want := range map[int]string{0: "No room", 1: "1 unused room.", 3: "3 unused rooms."} {
		if got := watchPruned(n); !strings.Contains(got, want) {
			t.Errorf("%d rooms closed reads %q", n, got)
		}
	}
}

// The room's page, as the server draws it for a guest who hasn't joined.
func TestWatchRoomDoor(t *testing.T) {
	_, _, _, h := setupWatchTest(t)
	for lang, p := range map[string]string{"en": "/watch/friday-film", "es": "/es/watch/friday-film"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		body := bodyOf(w.Body.String())
		if !strings.Contains(body, wt(lang, "langToggle")) {
			t.Errorf("GET %s has no way to the other language", p)
		}
		for _, leak := range []string{"/admin/login", wt(lang, "ownerSignIn")} {
			if strings.Contains(body, leak) {
				t.Errorf("GET %s offers a guest %q", p, leak)
			}
		}
	}
}

// A phone on its side gives the whole screen to the video, but not to the door:
// that would hide the way back and the page's title.
func TestWatchDoorKeepsItsBar(t *testing.T) {
	r := &watchRoom{watchRoomState: newWatchRoomState("side-room", "en")}
	r.immersive.Set(true)
	if r.covers(rx.Untracked()) {
		t.Error("the door covers the bar")
	}
	r.joined.Set(true)
	r.approved.Set(true)
	if !r.covers(rx.Untracked()) || r.theme(rx.Untracked()) != "dark" {
		t.Error("the room doesn't fill the screen in the dark")
	}
	r.endedReason.Set("closed")
	if r.covers(rx.Untracked()) {
		t.Error("the end of a room covers the bar")
	}
}

func TestWatchShowTabKeepsUnread(t *testing.T) {
	s := newWatchRoomState("tab-room", "en")
	s.unread.Set(3)
	s.showTab("people")
	if s.unread.Peek() != 3 || s.tab.Peek() != "people" {
		t.Errorf("another tab: unread %d, tab %q", s.unread.Peek(), s.tab.Peek())
	}
	s.immersive.Set(true)
	s.showTab("chat")
	if s.unread.Peek() != 0 || !s.panelShown(rx.Untracked()) {
		t.Errorf("the chat: unread %d, shown %v", s.unread.Peek(), s.panelShown(rx.Untracked()))
	}
}
