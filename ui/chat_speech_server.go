//go:build !js || !wasm

package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// serveSpeech is Glimmer's voice and hearing for the owner's browser. The
// speech server's key stays here.
//
//	GET  ear.js   the piece of JavaScript that has to run beside the microphone
//	POST say      a text; answers with sound as it is made, 16 bits and one channel
//	POST hear     the next piece of sound from the microphone; answers with what was heard
//	POST write    a WAV file; answers with what is said in it
//	POST warm     has the voice made ready
func serveSpeech(w http.ResponseWriter, r *http.Request, what string) {
	s := chatBackend.Speech
	h := w.Header()
	if what == "ear.js" && r.Method == http.MethodGet {
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, frameScript("ear", nil))
		return
	}
	if s == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		h.Set("Allow", http.MethodPost)
		http.Error(w, "Send a POST request.", http.StatusMethodNotAllowed)
		return
	}
	if !sameSite(r) {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	}
	sorry := func(err error) {
		if r.Context().Err() == nil {
			http.Error(w, strings.TrimPrefix(err.Error(), "chat: ")+".", http.StatusServiceUnavailable)
		}
	}
	body := func(most int64) ([]byte, bool) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, most))
		if big := (*http.MaxBytesError)(nil); errors.As(err, &big) {
			http.Error(w, "That is too much sound at once.", http.StatusRequestEntityTooLarge)
		}
		return b, err == nil // otherwise the browser has gone
	}
	answer := func(v any) {
		h.Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch what {
	case "say":
		var in struct {
			Text, Voice, Style string
			Speed              float64
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in) != nil {
			http.Error(w, "That can't be read out.", http.StatusBadRequest)
			return
		}
		sound, rate, err := s.Say(r.Context(), in.Text, in.Voice, in.Style)
		if err != nil {
			sorry(err)
			return
		}
		if in.Speed > 0 {
			sound = chat.Paced(sound, rate, in.Speed)
		}
		defer sound.Close()
		h.Set("Content-Type", "audio/pcm")
		h.Set("X-Audio-Sample-Rate", strconv.Itoa(rate))
		out, b := http.NewResponseController(w), make([]byte, 16<<10)
		_ = out.Flush()
		for {
			n, err := sound.Read(b)
			if n > 0 {
				if _, err := w.Write(b[:n]); err != nil {
					return
				}
				_ = out.Flush()
			}
			if err == io.EOF {
				return
			} else if err != nil {
				panic(http.ErrAbortHandler) // so that the browser doesn't take half of it for all of it
			}
		}
	case "hear":
		q := r.URL.Query()
		id := q.Get("id")
		if len(id) < 8 || len(id) > 80 {
			http.Error(w, "Which ear?", http.StatusBadRequest)
			return
		}
		if q.Has("drop") {
			s.Drop(id)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		b, ok := body(chat.HearMost)
		if !ok {
			return
		}
		have, _ := strconv.Atoi(q.Get("have"))
		piece, _ := strconv.Atoi(q.Get("piece"))
		answer(s.Hear(r.Context(), id, max(piece, 1), have, b[:len(b)&^1], q.Has("end")))
	case "write":
		b, ok := body(chat.WriteMost)
		if !ok {
			return
		}
		l, err := s.Write(r.Context(), b)
		if err != nil {
			sorry(err)
			return
		}
		answer(append([]chat.Phrase{}, l...))
	case "warm":
		s.Warm(r.Context())
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}
