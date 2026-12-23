// Package parrot stands in for Glimmer's speech server in tests. It speaks
// in tones, two for each letter, and understands the same tones, so that
// what is said can go all the way out of a loudspeaker and into a microphone.
package parrot

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Each half of a byte is a tone of one of two sets, in turns, so that a tone
// always differs from the one before it.
const (
	toneMS = 30
	low    = 500.0 // Hz; the second set begins 16 steps up
	step   = 100.0
)

// Tones are a text as sound.
func Tones(text string, rate int) []int16 {
	n := rate * toneMS / 1000
	out := make([]int16, 0, len(text)*2*n)
	for _, b := range []byte(text) {
		for i, half := range []byte{b >> 4, b & 15} {
			f := low + step*float64(int(half)+16*i)
			for k := range n {
				out = append(out, int16(9000*math.Sin(2*math.Pi*f*float64(k)/float64(rate))))
			}
		}
	}
	return out
}

// Ear understands tones at 16 kHz, piece by piece.
type Ear struct {
	in         []int16
	last, runs int
	had        bool
	half       int // the first half of a byte, or -1
	text       []byte
	Still      time.Duration // since the last tone
}

const window, hop = 240, 80 // 15 ms and 5 ms

func (e *Ear) Put(s []int16) {
	e.in = append(e.in, s...)
	for ; len(e.in) >= window; e.in = e.in[hop:] {
		e.tone(dominant(e.in[:window]))
	}
}

func (e *Ear) tone(t int) {
	if t < 0 {
		e.Still += 5 * time.Millisecond
		e.last, e.runs, e.had = -1, 0, false
		return
	}
	e.Still = 0
	if t != e.last {
		e.last, e.runs, e.had = t, 0, false
	}
	if e.runs++; e.runs < 3 || e.had {
		return
	}
	e.had = true
	if t < 16 {
		e.half = t + 1
	} else if e.half > 0 {
		e.text = append(e.text, byte((e.half-1)<<4|(t-16)))
		e.half = 0
	}
}

// Text is what was understood.
func (e *Ear) Text() string { return strings.ToValidUTF8(string(e.text), "") }

func (e *Ear) Clear() { e.text, e.half = nil, 0 }

func dominant(s []int16) int {
	all := 0.0
	for _, v := range s {
		all += float64(v) * float64(v)
	}
	if all/float64(len(s)) < 200*200 {
		return -1
	}
	best, most := -1, 0.0
	for k := range 32 {
		c := 2 * math.Cos(2*math.Pi*(low+step*float64(k))/16000)
		a, b := 0.0, 0.0
		for _, v := range s {
			a, b = float64(v)+c*a-b, a
		}
		if p := a*a + b*b - c*a*b; p > most {
			best, most = k, p
		}
	}
	if most*2/float64(len(s)) < all*0.7 {
		return -1
	}
	return best
}

// Bird is the server.
type Bird struct {
	Key  string        // that is asked for, or any
	Slow time.Duration // how long a model takes to load
	Pace float64       // how much faster than real time it speaks; 0 is at once

	mu    sync.Mutex
	said  []Said
	mode  string // "", off, busy or cut
	ready string
	ears  int
	lines map[*websocket.Conn]bool
}

type Said struct{ Input, Voice, Instructions string }

func (b *Bird) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/audio/status", b.gate(func(w http.ResponseWriter, _ *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		st := func(k string) string {
			if b.ready == k {
				return "ready"
			}
			return "unloaded"
		}
		answer(w, 200, map[string]any{"object": "audio.status", "tts": map[string]any{"model": "qwen3-tts", "state": st("tts")}, "stt": map[string]any{"model": "nemotron-speech-streaming-en", "state": st("stt")}})
	}))
	m.HandleFunc("GET /v1/audio/voices", b.gate(func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, map[string]any{"object": "list", "voices": []any{map[string]any{"id": "ryan", "name": "Ryan"}, map[string]any{"id": "serena", "name": "Serena"}}, "languages": []string{"English", "Spanish", "French"}})
	}))
	m.HandleFunc("POST /v1/audio/speech", b.gate(b.speak))
	m.HandleFunc("POST /v1/audio/transcriptions", b.gate(b.write))
	m.HandleFunc("GET /v1/audio/transcriptions/realtime", b.gate(b.hear))
	// For tests: what has been read out, and how to misbehave.
	m.HandleFunc("GET /parrot/said", func(w http.ResponseWriter, _ *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		answer(w, 200, map[string]any{"said": b.said, "ears": b.ears})
	})
	m.HandleFunc("POST /parrot/mode", func(w http.ResponseWriter, r *http.Request) {
		b.Mode(r.URL.Query().Get("is"))
		if d, err := time.ParseDuration(r.URL.Query().Get("slow")); err == nil {
			b.mu.Lock()
			b.Slow, b.ready = d, ""
			b.mu.Unlock()
		}
	})
	return m
}

func (b *Bird) Mode(s string) { b.mu.Lock(); b.mode = s; b.mu.Unlock() }

// Said is what has been read out.
func (b *Bird) Said() []Said {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Said{}, b.said...)
}

// HangUp ends the connections that listen, as the real one does after some
// minutes.
func (b *Bird) HangUp() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.lines {
		_ = c.CloseNow()
	}
}

// Ears is how many connections listen.
func (b *Bird) Ears() int { b.mu.Lock(); defer b.mu.Unlock(); return b.ears }

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, status int, code, message string) {
	answer(w, status, map[string]any{"error": map[string]any{"message": message, "code": code}})
}

func (b *Bird) gate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		mode, key := b.mode, b.Key
		b.mu.Unlock()
		switch {
		case key != "" && r.Header.Get("Authorization") != "Bearer "+key:
			refuse(w, 401, "invalid_api_key", "Wrong key")
		case mode == "off":
			refuse(w, 502, "", "nobody is home")
		case mode == "busy" && r.Method == http.MethodPost, mode == "busy" && strings.HasSuffix(r.URL.Path, "/realtime"):
			w.Header().Set("Retry-After", "30")
			refuse(w, 503, "speech_low_memory", "Not enough memory")
		default:
			next(w, r)
		}
	}
}

// load makes one model ready; there is room for one only.
func (b *Bird) load(ctx context.Context, k string) {
	b.mu.Lock()
	wait := b.Slow
	if b.ready == k {
		wait = 0
	}
	b.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	}
	b.mu.Lock()
	b.ready = k
	b.mu.Unlock()
}

func (b *Bird) speak(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model, Input, Voice, Instructions string
		Format                            string `json:"response_format"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil || in.Model != "qwen3-tts" || in.Format != "pcm" || in.Input == "" || len(in.Input) > 4*4096 {
		refuse(w, 400, "invalid_request", "That isn't a request for speech")
		return
	}
	b.load(r.Context(), "tts")
	b.mu.Lock()
	b.said = append(b.said, Said{in.Input, in.Voice, in.Instructions})
	pace, mode := b.Pace, b.mode
	b.mu.Unlock()
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, Tones(in.Input, 24000))
	w.Header().Set("Content-Type", "audio/pcm")
	w.Header().Set("X-Audio-Sample-Rate", "24000")
	for i := 0; out.Len() > 0; i++ {
		if _, err := w.Write(out.Next(4801)); err != nil { // odd, as pieces of a stream can be
			return
		}
		_ = http.NewResponseController(w).Flush()
		if mode == "cut" && i == 3 {
			panic(http.ErrAbortHandler)
		}
		if pace > 0 {
			time.Sleep(time.Duration(float64(100*time.Millisecond) / pace))
		}
	}
}

func (b *Bird) write(w http.ResponseWriter, r *http.Request) {
	f, _, err := r.FormFile("file")
	if err != nil {
		refuse(w, 400, "invalid_request", "No file")
		return
	}
	s, _ := io.ReadAll(f)
	if len(s) < 44 || string(s[:4]) != "RIFF" || binary.LittleEndian.Uint32(s[24:]) != 16000 {
		refuse(w, 400, "invalid_audio", "Not a WAV file of 16 kHz")
		return
	}
	b.load(r.Context(), "stt")
	e, segments, all, from := &Ear{}, []any{}, "", 0.0
	end := func(at float64) {
		if t := e.Text(); t != "" {
			segments = append(segments, map[string]any{"start": from, "end": at, "text": t})
			all += t + " "
			e.Clear()
		}
	}
	for i, l := 0, pcm(s[44:]); i < len(l); i += 1600 {
		at := float64(i) / 16000
		if e.Text() == "" {
			from = at
		}
		if e.Put(l[i:min(i+1600, len(l))]); e.Still > 300*time.Millisecond {
			end(at)
		}
	}
	end(float64(len(s)-44) / 32000)
	answer(w, 200, map[string]any{"text": strings.TrimSpace(all), "segments": segments, "language": "en"})
}

func pcm(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

func (b *Bird) hear(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	b.mu.Lock()
	b.ears++
	if b.lines == nil {
		b.lines = map[*websocket.Conn]bool{}
	}
	b.lines[c] = true
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.ears--; delete(b.lines, c); b.mu.Unlock() }()
	ctx := r.Context()
	say := func(v map[string]any) { j, _ := json.Marshal(v); _ = c.Write(ctx, websocket.MessageText, j) }
	e, shown, pause := &Ear{}, "", 800*time.Millisecond
	done := func() {
		if t := strings.TrimSpace(e.Text()); t != "" {
			say(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": t})
		}
		e.Clear()
		shown = ""
	}
	for {
		kind, m, err := c.Read(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			b.load(ctx, "stt")
			e.Put(pcm(m))
			if t := e.Text(); t != shown {
				shown = t
				say(map[string]any{"type": "conversation.item.input_audio_transcription.delta", "text": t, "delta": ""})
			}
			if shown != "" && e.Still >= pause {
				done()
			}
			continue
		}
		var v struct {
			Type    string
			Session struct {
				Rate  int `json:"sample_rate"`
				Pause int `json:"endpointing_ms"`
			}
		}
		_ = json.Unmarshal(m, &v)
		switch v.Type {
		case "session.update":
			if v.Session.Rate != 16000 {
				say(map[string]any{"type": "error", "error": map[string]any{"code": "invalid_request", "message": "Only 16 kHz here"}})
				return
			}
			pause = time.Duration(v.Session.Pause) * time.Millisecond
			say(map[string]any{"type": "session.updated"})
		case "input_audio_buffer.commit":
			say(map[string]any{"type": "input_audio_buffer.committed"})
			t := strings.TrimSpace(e.Text())
			if t != "" && e.Still < 400*time.Millisecond { // as the real one: it hears a little behind
				t = t[:max(0, strings.LastIndexByte(t, ' '))]
			}
			e.Clear()
			shown = ""
			say(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": t})
		}
	}
}
