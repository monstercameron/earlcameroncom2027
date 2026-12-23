package chat

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/parrot"
)

func bytesOf(s []int16) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, s)
	return b.Bytes()
}

func newParrot(t *testing.T) (*parrot.Bird, *Speech) {
	b := &parrot.Bird{Key: "k"}
	srv := httptest.NewServer(b.Handler())
	t.Cleanup(srv.Close)
	return b, NewSpeech(srv.URL+"/v1/", "k", slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func wavOf(s []int16) []byte {
	b := bytes.NewBufferString("RIFF")
	n := uint32(len(s) * 2)
	for _, v := range []any{36 + n, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(16000), uint32(32000), uint16(2), uint16(16), []byte("data"), n, s} {
		_ = binary.Write(b, binary.LittleEndian, v)
	}
	return b.Bytes()
}

func TestSpeechState(t *testing.T) {
	b, s := newParrot(t)
	told := 0
	s.tell = func() { told++ }
	st := s.look(t.Context())
	if !st.On || st.Say != "unloaded" || st.Hear != "unloaded" || strings.Join(st.Voices, " ") != "ryan serena" || strings.Join(st.Langs, " ") != "en es fr" {
		t.Errorf("%+v", st)
	}
	s.look(t.Context())
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if !s.look(gone).On || !s.State().On || told != 1 {
		t.Error("a browser that goes away takes the speech with it")
	}
	b.Mode("off")
	if st = s.look(t.Context()); st.On || told != 2 {
		t.Errorf("on %v, told %d times", st.On, told)
	}
	if (*Speech)(nil).State().On {
		t.Error("no speech is on")
	}
	for _, v := range []any{
		map[string]any{"models": []any{map[string]any{"id": "qwen3-tts", "status": "ready"}}},
		map[string]any{"tts": "ready"},
		map[string]any{"services": map[string]any{"speech": map[string]any{"state": "ready"}}},
	} {
		if s := stateOf(v, "tts", "speech", speakModel); s != "ready" {
			t.Errorf("%v: %q", v, s)
		}
	}
}

func TestSay(t *testing.T) {
	b, s := newParrot(t)
	r, rate, err := s.Say(t.Context(), " High at noon. ", "serena", "calmly")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil || rate != 24000 || !bytes.Equal(got, bytesOf(parrot.Tones("High at noon.", 24000))) {
		t.Errorf("%d bytes at %d, %v", len(got), rate, err)
	}
	if l := b.Said(); len(l) != 1 || l[0] != (parrot.Said{Input: "High at noon.", Voice: "serena", Instructions: "calmly"}) {
		t.Errorf("%+v", l)
	}
	b.Mode("cut") // a sound that breaks off isn't a whole one
	r, _, err = s.Say(t.Context(), "High at noon, low at six.", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadAll(r); err == nil {
		t.Error("nobody noticed that it broke off")
	}
	r.Close()
	b.Mode("busy")
	if _, _, err = s.Say(t.Context(), "Hello", "", ""); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Error(err)
	}
	s.Key = "x"
	if _, _, err = s.Say(t.Context(), "Hello", "", ""); err == nil || !strings.Contains(err.Error(), "SPEECH_KEY") {
		t.Error(err)
	}
	if _, _, err = s.Say(t.Context(), "\n", "", ""); err == nil {
		t.Error("nothing was read out")
	}
}

func TestWrite(t *testing.T) {
	_, s := newParrot(t)
	quiet := make([]int16, 16000)
	sound := append(append(append(parrot.Tones("Bring oars.", 16000), quiet...), parrot.Tones("And rope.", 16000)...), quiet...)
	l, err := s.Write(t.Context(), wavOf(sound))
	if err != nil || len(l) != 2 || l[0].Text != "Bring oars." || l[1].Text != "And rope." || l[1].At < 1.5 || l[1].At > 2 {
		t.Errorf("%+v, %v", l, err)
	}
	if l, err = s.Write(t.Context(), wavOf(quiet)); err != nil || len(l) != 0 {
		t.Errorf("silence is %+v, %v", l, err)
	}
	if _, err = s.Write(t.Context(), []byte("nothing like sound, but long enough to be looked at")); err == nil {
		t.Error("that isn't sound")
	}
}

// next sends a piece of sound that hasn't been sent before.
func (s *Speech) next(t *testing.T, id string, have int, sound []byte, end bool) Heard {
	s.mu.Lock()
	piece := 1
	if e := s.ears[id]; e != nil {
		e.mu.Lock()
		piece = e.taken + 1
		e.mu.Unlock()
	}
	s.mu.Unlock()
	return s.Hear(t.Context(), id, piece, have, sound, end)
}

// speakTo sends sound as the browser does, in quarters of a second.
func speakTo(t *testing.T, s *Speech, id string, sound []int16, said *[]string) (h Heard) {
	t.Helper()
	b := bytesOf(sound)
	for len(b) > 0 {
		n := min(len(b), 8000)
		h = s.next(t, id, len(*said), b[:n], false)
		*said = append(*said, h.Said...)
		if b = b[n:]; h.Problem != "" {
			t.Fatal(h.Problem)
		}
	}
	return h
}

func TestHear(t *testing.T) {
	b, s := newParrot(t)
	b.Slow = 300 * time.Millisecond // what is said while the model loads isn't lost
	quiet := make([]int16, 16000)
	said := []string{}
	if h := s.next(t, "a", 0, bytesOf(quiet[:1600]), false); !h.Slow {
		t.Errorf("%+v", h)
	}
	speakTo(t, s, "a", append(parrot.Tones("The first part", 16000), quiet...), &said)
	for i := 0; i < 100 && len(said) == 0; i++ {
		said = append(said, s.next(t, "a", len(said), nil, false).Said...)
	}
	if strings.Join(said, "|") != "The first part" {
		t.Fatalf("%q", said)
	}
	var h Heard
	for i := 0; i < 100 && h.Now != "and the sec"; i++ {
		var tail []int16
		if i == 0 {
			tail = append(parrot.Tones("and the sec", 16000), quiet[:800]...)
		}
		h = s.next(t, "a", 1, bytesOf(tail), false)
	}
	if h.Now != "and the sec" || h.Slow {
		t.Errorf("%+v", h)
	}
	h = s.next(t, "a", 1, bytesOf(parrot.Tones("ond", 16000)), true)
	if strings.Join(h.Said, "|") != "and the second" || h.Now != "" || !h.Over {
		t.Errorf("at the end: %+v", h)
	}
	if h = s.next(t, "a", 2, nil, true); !h.Over || len(h.Said) > 0 {
		t.Errorf("after the end: %+v", h)
	}
	s.next(t, "b", 0, bytesOf(quiet), false)
	s.Drop("b")
	for i := 0; i < 100 && b.Ears() > 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if b.Ears() != 0 || s.ears["b"] != nil {
		t.Errorf("%d are still listening, %d here", b.Ears(), len(s.ears))
	}
	b.Mode("busy")
	for i := 0; i < 50 && h.Problem == ""; i++ {
		h = s.next(t, "c", 0, bytesOf(quiet[:160]), false)
	}
	if !strings.Contains(h.Problem, "memory") {
		t.Errorf("%+v", h)
	}
	s.Drop("c")
}

func TestHearReconnects(t *testing.T) {
	b := &parrot.Bird{}
	srv := httptest.NewServer(b.Handler())
	t.Cleanup(srv.Close)
	s := NewSpeech(srv.URL, "k", slog.New(slog.NewTextHandler(io.Discard, nil)))
	quiet, said := make([]int16, 16000), []string{}
	speakTo(t, s, "a", append(parrot.Tones("Before", 16000), quiet...), &said)
	for i := 0; i < 50 && len(said) == 0; i++ {
		said = append(said, s.next(t, "a", len(said), nil, false).Said...)
	}
	b.HangUp()
	time.Sleep(100 * time.Millisecond)
	speakTo(t, s, "a", append(quiet[:800], parrot.Tones("after", 16000)...), &said)
	h := s.next(t, "a", len(said), nil, true)
	if said = append(said, h.Said...); strings.Join(said, "|") != "Before|after" {
		t.Errorf("%q %+v", said, h)
	}
}

// An answer that got lost, and an ear that is gone.
func TestHearAgain(t *testing.T) {
	b, s := newParrot(t)
	quiet := make([]int16, 16000)
	one, two := bytesOf(append(parrot.Tones("boat", 16000), quiet...)), bytesOf(parrot.Tones("oars", 16000))
	s.Hear(t.Context(), "again", 1, 0, one, false)
	s.Hear(t.Context(), "again", 1, 0, one, false)
	for range 2 { // the first of these answers is lost too
		if h := s.Hear(t.Context(), "again", 2, 0, two, true); strings.Join(h.Said, "|") != "boat|oars" || !h.Over {
			t.Errorf("%+v", h)
		}
	}
	for i := 0; i < 100 && b.Ears() > 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if b.Ears() != 0 {
		t.Error("it still listens")
	}
	if h := s.Hear(t.Context(), "gone", 7, 3, one, false); !h.Lost || len(s.ears) != 1 {
		t.Errorf("%+v", h)
	}
}

func TestWarm(t *testing.T) {
	b, s := newParrot(t)
	s.Warm(context.Background())
	s.Warm(context.Background()) // it is by now
	if n := len(b.Said()); n != 1 {
		t.Errorf("warmed %d times", n)
	}
}
