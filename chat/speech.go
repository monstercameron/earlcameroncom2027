//go:build !js || !wasm

package chat

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Speech is Glimmer's own voice and hearing: two models beside the chat
// model, behind an address and a key of their own, in the form of OpenAI's
// audio API. The key stays here; browsers send and get sound through this
// server. Nothing that is said is logged or kept.
type Speech struct {
	Base       string // http://host:port, without /v1
	Key        string
	Log        *slog.Logger
	HTTP       *http.Client
	RetryDelay time.Duration // backoff for transient transport retries; defaults to 400ms

	mu     sync.Mutex
	state  SpeechState
	asked  time.Time
	asking bool
	tell   func() // when the state has changed
	ears   map[string]*earing
}

const (
	speakModel = "qwen3-tts"
	hearModel  = "nemotron-speech-streaming-en"
	HearRate   = 16000 // of the sound that is listened to: 16 bits, one channel
	SayMost    = 4000  // letters at once
	WriteMost  = 25 << 20
	HearMost   = 90 * HearRate * 2 // bytes at once: what is said while a connection is down

	hearPause = 700              // ms of silence that end a phrase
	hearTail  = 600              // ms of silence after the last word
	hearIdle  = 20 * time.Second // after this without sound the browser has gone
	hearQueue = HearMost
	hearKept  = 30 * time.Second // an ear that has ended, for a browser that didn't get the answer
)

// SpeechState is what can be done now.
type SpeechState struct {
	On     bool     // it answers
	Hear   string   // unloaded, loading, ready, busy…; "" when it isn't known
	Say    string   //
	Voices []string // the names it speaks with
	Langs  []string // two letters each, that it can read out
}

// ErrNoSpeech means Glimmer's speech can't be had.
var ErrNoSpeech = errors.New("chat: Glimmer's speech isn't available right now")

// speechLangs are what the voices speak, until the server says otherwise.
var speechLangs = []string{"en", "zh", "ja", "ko", "de", "fr", "ru", "pt", "es", "it"}

// NewSpeech returns a client. Loading a model takes a while, so requests may
// wait for minutes, but connecting may not.
func NewSpeech(base, key string, log *slog.Logger) *Speech {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 20 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 4 * time.Minute,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Speech{Base: strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1"), Key: key, Log: log, HTTP: &http.Client{Transport: tr}, ears: map[string]*earing{}}
}

// UseSpeech gives Glimmer its voice.
func (c *Chat) UseSpeech(s *Speech) {
	s.tell = func() { c.Tell(Event{Kind: "shelf"}) }
	c.Speech = s
	go func() { // also notices when it comes and goes
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			c.safely("speech", func() { s.look(c.ctx) })
			select {
			case <-c.ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (s *Speech) retryDelay() time.Duration {
	if s.RetryDelay > 0 {
		return s.RetryDelay
	}
	return 400 * time.Millisecond
}

func (s *Speech) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, s.Base+"/v1/audio/"+path, body)
	if err == nil {
		r.Header.Set("Authorization", "Bearer "+s.Key)
	}
	return r, err
}

// State is what was known last, and has it looked up again if that is old.
func (s *Speech) State() SpeechState {
	if s == nil {
		return SpeechState{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.asking && time.Since(s.asked) > 20*time.Second {
		s.asking = true
		go s.look(context.Background())
	}
	return s.state
}

// look asks what can be done. It never loads a model.
func (s *Speech) look(asker context.Context) SpeechState {
	ctx, cancel := context.WithTimeout(asker, 6*time.Second)
	defer cancel()
	var now SpeechState
	get := func(path string) (map[string]any, bool) {
		r, err := s.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, false
		}
		res, err := s.HTTP.Do(r)
		if err != nil {
			return nil, false
		}
		defer res.Body.Close()
		var v map[string]any
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&v)
		return v, res.StatusCode == http.StatusOK && err == nil
	}
	st, ok := get("status")
	now.On = ok
	if ok {
		now.Hear, now.Say = stateOf(st, "stt", "transcription", hearModel), stateOf(st, "tts", "speech", speakModel)
		s.mu.Lock()
		now.Voices, now.Langs = s.state.Voices, s.state.Langs
		s.mu.Unlock()
		if len(now.Voices) == 0 {
			if v, ok := get("voices"); ok {
				now.Voices = idsIn(v["voices"], v["data"])
				now.Langs = langCodes(idsIn(v["languages"]))
			}
		}
		if len(now.Langs) == 0 {
			now.Langs = speechLangs
		}
	}
	s.mu.Lock()
	if asker.Err() != nil { // whoever asked has gone, which says nothing about the server
		defer s.mu.Unlock()
		s.asking = false
		return s.state
	}
	changed := s.state.On != now.On || !slices.Equal(s.state.Voices, now.Voices)
	s.state, s.asked, s.asking = now, time.Now(), false
	tell := s.tell
	s.mu.Unlock()
	if changed && tell != nil {
		tell()
	}
	return now
}

// stateOf finds a model's state in what the status route says, wherever it
// has it: {"stt":{"state":"ready"}} or {"models":[{"id":…,"state":…}]}.
func stateOf(v any, keys ...string) string {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range []string{"id", "model", "kind", "name"} {
			if id, _ := v[k].(string); id != "" && slices.Contains(keys, id) {
				if s, _ := v["state"].(string); s != "" {
					return s
				}
				if s, _ := v["status"].(string); s != "" {
					return s
				}
			}
		}
		for _, k := range keys {
			if m, ok := v[k].(map[string]any); ok {
				if s, _ := m["state"].(string); s != "" {
					return s
				}
				if s, _ := m["status"].(string); s != "" {
					return s
				}
			} else if s, ok := v[k].(string); ok {
				return s
			}
		}
		for _, e := range v {
			if s := stateOf(e, keys...); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range v {
			if s := stateOf(e, keys...); s != "" {
				return s
			}
		}
	}
	return ""
}

// idsIn are the entries of a list, which are strings or have an id.
func idsIn(lists ...any) (out []string) {
	for _, l := range lists {
		l, _ := l.([]any)
		for _, e := range l {
			switch e := e.(type) {
			case string:
				out = append(out, e)
			case map[string]any:
				for _, k := range []string{"id", "voice", "code", "name"} {
					if s, _ := e[k].(string); s != "" {
						out = append(out, s)
						break
					}
				}
			}
		}
	}
	return
}

var langNames = map[string]string{"english": "en", "chinese": "zh", "japanese": "ja", "korean": "ko", "german": "de", "french": "fr", "russian": "ru", "portuguese": "pt", "spanish": "es", "italian": "it"}

func langCodes(l []string) (out []string) {
	for _, s := range l {
		s = strings.ToLower(s)
		if c := langNames[s]; c != "" {
			s = c
		} else if s, _, _ = strings.Cut(s, "-"); len(s) != 2 {
			continue
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return
}

// problem puts a refusal in words for the owner.
func (s *Speech) problem(res *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var e struct {
		Error struct{ Message, Code string } `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	s.Log.Warn("speech", "status", res.StatusCode, "code", e.Error.Code, "err", clip(e.Error.Message, 200))
	return refusal(res.StatusCode, e.Error.Code, e.Error.Message)
}

func refusal(status int, code, message string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errors.New("chat: the speech server refused the key. Check SPEECH_KEY on the server")
	case code == "speech_low_memory":
		return errors.New("chat: the computer that Glimmer runs on has too little memory left for speech right now. Try again in a minute")
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return errors.New("chat: Glimmer's speech is busy. Try again in a moment")
	case message != "" && status < 500:
		return errors.New("chat: the speech server can't do that: " + clip(message, 160))
	}
	return ErrNoSpeech
}

// Say reads a text out. The sound comes as it is made: 16 bits, one channel,
// at the rate that is returned. Close it to stop.
func (s *Speech) Say(ctx context.Context, text, voice, style string) (io.ReadCloser, int, error) {
	if text = strings.TrimSpace(text); text == "" {
		return nil, 0, errors.New("chat: there is nothing to read out")
	}
	if len([]rune(text)) > SayMost {
		return nil, 0, errors.New("chat: that is too long to read out at once")
	}
	in := map[string]any{"model": speakModel, "input": text, "response_format": "pcm", "voice": cmp.Or(voice, s.voice())}
	if style = strings.TrimSpace(style); style != "" {
		in["instructions"] = clip(style, 900)
	}
	body, _ := json.Marshal(in)
	baseDelay := s.retryDelay()
	waits := [...]time.Duration{baseDelay, baseDelay * 3}
	netTries := 0
	for try := 0; ; try++ {
		r, err := s.request(ctx, http.MethodPost, "speech", bytes.NewReader(body))
		if err != nil {
			s.Log.Warn("speech server", "err", err)
			return nil, 0, ErrNoSpeech
		}
		r.Header.Set("Content-Type", "application/json")
		res, err := s.HTTP.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if netTries < len(waits) {
				s.HTTP.CloseIdleConnections()
				if err := waitCtx(ctx, waits[netTries]); err != nil {
					return nil, 0, err
				}
				netTries++
				continue
			}
			s.down(err)
			return nil, 0, ErrNoSpeech
		}
		if res.StatusCode == http.StatusOK {
			rate, _ := strconv.Atoi(res.Header.Get("X-Audio-Sample-Rate"))
			return res.Body, cmp.Or(rate, 24000), nil
		}
		wait, ok := again(res, try)
		err = s.problem(res)
		res.Body.Close()
		if !ok {
			return nil, 0, err
		}
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (s *Speech) voice() string {
	if v := s.State().Voices; len(v) > 0 {
		return v[0]
	}
	return "alloy" // OpenAI's names stand for the default one
}

// again says whether a request that was refused is worth another try, and
// when.
func again(res *http.Response, try int) (time.Duration, bool) {
	switch res.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
	default:
		return 0, false
	}
	if try > 2 {
		return 0, false
	}
	n, err := strconv.Atoi(res.Header.Get("Retry-After"))
	if err != nil {
		n = 1 + try
	}
	return time.Duration(max(n, 1)) * time.Second, n <= 10
}

// down notes that the server can't be reached.
func (s *Speech) down(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.Log.Warn("speech server", "err", err)
	s.mu.Lock()
	was, tell := s.state.On, s.tell
	s.state.On, s.asked = false, time.Now()
	s.mu.Unlock()
	if was && tell != nil {
		tell()
	}
}

// Phrase is something that was said, and when, in seconds.
type Phrase struct {
	At   float64
	Text string
}

// Write writes down a recording, a WAV file.
func (s *Speech) Write(ctx context.Context, wav []byte) ([]Phrase, error) {
	if len(wav) > WriteMost {
		return nil, errors.New("chat: that recording is too long to write down at once")
	}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	_ = m.WriteField("model", hearModel)
	_ = m.WriteField("response_format", "verbose_json")
	f, _ := m.CreateFormFile("file", "sound.wav")
	_, _ = f.Write(wav)
	_ = m.Close()
	baseDelay := s.retryDelay()
	waits := [...]time.Duration{baseDelay, baseDelay * 3}
	netTries := 0
	for try := 0; ; try++ {
		r, err := s.request(ctx, http.MethodPost, "transcriptions", bytes.NewReader(b.Bytes()))
		if err != nil {
			s.Log.Warn("speech server", "err", err)
			return nil, ErrNoSpeech
		}
		r.Header.Set("Content-Type", m.FormDataContentType())
		res, err := s.HTTP.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if netTries < len(waits) {
				s.HTTP.CloseIdleConnections()
				if err := waitCtx(ctx, waits[netTries]); err != nil {
					return nil, err
				}
				netTries++
				continue
			}
			s.down(err)
			return nil, ErrNoSpeech
		}
		if res.StatusCode == http.StatusOK {
			defer res.Body.Close()
			var v struct {
				Text     string
				Segments []struct {
					Start float64
					Text  string
				}
			}
			if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&v); err != nil {
				return nil, ErrNoSpeech
			}
			var out []Phrase
			for _, p := range v.Segments {
				if t := strings.TrimSpace(p.Text); t != "" {
					out = append(out, Phrase{p.Start, t})
				}
			}
			if len(out) == 0 && strings.TrimSpace(v.Text) != "" {
				out = []Phrase{{0, strings.TrimSpace(v.Text)}}
			}
			return out, nil
		}
		wait, ok := again(res, try)
		err = s.problem(res)
		res.Body.Close()
		if !ok {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// ---- Listening ------------------------------------------------------------------

// Heard is what an ear has heard so far.
type Heard struct {
	Said    []string `json:"said,omitempty"` // phrases that won't change any more, since the ones the browser has
	Now     string   `json:"now,omitempty"`  // the one being said
	Slow    bool     `json:"slow,omitempty"` // the model is being loaded; what is said meanwhile isn't lost
	Problem string   `json:"problem,omitempty"`
	Over    bool     `json:"over,omitempty"` // nothing more comes
	Lost    bool     `json:"lost,omitempty"` // that ear is gone: this sound wasn't taken, and belongs to a new one
}

// earing is one browser that is being listened to. The browser sends its
// sound in small pieces, one request after another, and each is answered with
// what was heard; between here and the model it is one connection.
type earing struct {
	s    *Speech
	id   string
	stop context.CancelFunc
	gone atomic.Bool // it has stopped; only what it heard is still here

	mu      sync.Mutex
	sound   []byte // not sent on yet
	taken   int    // the last piece of sound that came
	ended   bool   // no more sound comes
	said    []string
	now     string
	problem string
	over    bool
	open    bool // the model hears
	used    time.Time
	news    chan struct{} // closed when something has changed
	more    chan struct{}
}

// Drop ends an ear whose words nobody waits for.
func (s *Speech) Drop(id string) {
	s.mu.Lock()
	e := s.ears[id]
	s.mu.Unlock()
	if e != nil {
		e.close()
	}
}

// cold says that a model isn't there yet, from what the server calls it.
func cold(state string) bool {
	return slices.Contains([]string{"unloaded", "loading", "starting", "stopped", "off", "cold", "not_loaded"}, state)
}

// Warm has the voice made ready, if it isn't, so that a reply which is about
// to be read out doesn't have to wait for it.
func (s *Speech) Warm(ctx context.Context) {
	if st := s.look(ctx); !st.On || !cold(st.Say) {
		return
	}
	if r, _, err := s.Say(ctx, "Yes.", "", ""); err == nil {
		_, _ = io.Copy(io.Discard, r)
		r.Close()
	}
}

// Hear takes the next piece of sound for an ear and says what it has heard
// that the browser doesn't have yet: have is how many phrases it has. piece
// counts them from 1; one that comes again, because its answer was lost, is
// taken once. With end, it waits for the last words.
func (s *Speech) Hear(ctx context.Context, id string, piece, have int, sound []byte, end bool) Heard {
	s.mu.Lock()
	e := s.ears[id]
	if e == nil {
		busy := 0
		for _, o := range s.ears {
			if !o.gone.Load() {
				busy++
			}
		}
		if piece > 1 || busy >= 4 || end && len(sound) == 0 {
			s.mu.Unlock()
			switch {
			case piece > 1:
				return Heard{Lost: true}
			case end:
				return Heard{Over: true}
			}
			return Heard{Over: true, Problem: "Glimmer is listening in too many places already."}
		}
		run, stop := context.WithCancel(context.Background())
		e = &earing{s: s, id: id, stop: stop, used: time.Now(), news: make(chan struct{}), more: make(chan struct{}, 1)}
		s.ears[id] = e
		go e.run(run)
	}
	s.mu.Unlock()
	e.mu.Lock()
	e.used = time.Now()
	if piece > e.taken && e.over && e.problem == "" { // it stopped before this came
		e.mu.Unlock()
		h := e.heard(have)
		h.Lost = true
		return h
	}
	if piece > e.taken {
		e.taken = piece
		if room := hearQueue - len(e.sound); len(sound) > room {
			e.sound = e.sound[min(len(e.sound), len(sound)-room):] // the oldest goes
		}
		e.sound = append(e.sound, sound...)
	}
	e.ended = e.ended || end
	e.mu.Unlock()
	select {
	case e.more <- struct{}{}:
	default:
	}
	limit := time.After(40 * time.Millisecond)
	if end {
		limit = time.After(20 * time.Second)
	}
	for {
		e.mu.Lock()
		news, done := e.news, e.over || !end && (len(e.said) > have || e.problem != "")
		e.mu.Unlock()
		if !done {
			select {
			case <-news:
				continue
			case <-limit:
			case <-ctx.Done():
			}
		}
		break
	}
	if end {
		defer func() {
			if ctx.Err() == nil || e.isOver() {
				e.finish()
			}
		}()
	}
	return e.heard(have)
}

func (e *earing) isOver() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.over }

// finish stops listening. What was heard stays for a while.
func (e *earing) finish() {
	if e.gone.CompareAndSwap(false, true) {
		e.stop()
		time.AfterFunc(hearKept, e.close)
	}
}

func (e *earing) heard(have int) Heard {
	e.mu.Lock()
	defer e.mu.Unlock()
	h := Heard{Now: e.now, Problem: e.problem, Over: e.over, Slow: !e.over && !e.open}
	if have >= 0 && have < len(e.said) {
		h.Said = slices.Clone(e.said[have:])
	}
	return h
}

func (e *earing) close() {
	e.gone.Store(true)
	e.stop()
	e.s.mu.Lock()
	if e.s.ears[e.id] == e {
		delete(e.s.ears, e.id)
	}
	e.s.mu.Unlock()
}

func (e *earing) change(fn func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fn()
	close(e.news)
	e.news = make(chan struct{})
}

// run listens until the browser has ended or gone. The model's server ends a
// connection after some minutes; then the next one goes on.
func (e *earing) run(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			e.s.Log.Error("speech", "panic", fmt.Sprint(p))
		}
		e.change(func() { e.over = true; e.keepNow() })
	}()
	go func() { // a browser that goes away doesn't say so
		t := time.NewTicker(hearIdle / 4)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				e.mu.Lock()
				gone := time.Since(e.used) > hearIdle
				e.mu.Unlock()
				if gone {
					e.close()
					return
				}
			}
		}
	}()
	go func() { // is the model there yet?
		for range 60 {
			if !cold(e.s.look(ctx).Hear) || ctx.Err() != nil {
				break
			}
			time.Sleep(time.Second)
		}
		e.change(func() { e.open = true })
	}()
	for bad := 0; ctx.Err() == nil; {
		began := time.Now()
		done, err := e.listen(ctx)
		if done || ctx.Err() != nil {
			return
		}
		if time.Since(began) > 20*time.Second {
			bad = 0
		}
		if bad++; bad > 3 || err != nil && !errors.Is(err, errGoOn) {
			if err == nil || errors.Is(err, errGoOn) {
				err = ErrNoSpeech
			}
			if errors.Is(err, ErrNoSpeech) {
				e.s.down(err)
			}
			e.change(func() { e.problem = strings.TrimPrefix(err.Error(), "chat: ") + "." })
			return
		}
		e.change(e.keepNow) // what was being said when it closed
		if err := waitCtx(ctx, e.s.retryDelay()*time.Duration(bad)); err != nil {
			return
		}
	}
}

// keepNow makes the phrase that is being said a finished one.
func (e *earing) keepNow() {
	if t := strings.TrimSpace(e.now); t != "" {
		e.said = append(e.said, t)
	}
	e.now = ""
}

var errGoOn = errors.New("the connection has closed")

// listen holds one connection. done says that all was heard.
func (e *earing) listen(ctx context.Context) (done bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, res, err := websocket.Dial(ctx, e.s.Base+"/v1/audio/transcriptions/realtime", &websocket.DialOptions{HTTPClient: &http.Client{Transport: e.s.HTTP.Transport}, HTTPHeader: http.Header{"Authorization": {"Bearer " + e.s.Key}}})
	if err != nil {
		if res != nil && res.StatusCode >= 400 {
			if _, ok := again(res, 0); ok {
				if err := waitCtx(ctx, time.Second); err != nil {
					return false, err
				}
				return false, errGoOn
			}
			return false, e.s.problem(res)
		}
		if ctx.Err() == nil {
			e.s.HTTP.CloseIdleConnections()
			return false, errGoOn
		}
		e.s.down(err)
		return false, ErrNoSpeech
	}
	defer c.CloseNow()
	c.SetReadLimit(4 << 20)
	set, _ := json.Marshal(map[string]any{"type": "session.update", "session": map[string]any{"sample_rate": HearRate, "endpointing_ms": hearPause}})
	if err := c.Write(ctx, websocket.MessageText, set); err != nil {
		return false, errGoOn
	}
	var committed, acked, finished bool // under e.mu
	go func() {
		defer cancel()
		for {
			e.mu.Lock()
			b, ended := e.sound, e.ended
			e.sound = nil
			e.mu.Unlock()
			for len(b) > 0 {
				n := min(len(b), HearRate*2/5) &^ 1
				if n == 0 {
					break
				}
				if c.Write(ctx, websocket.MessageBinary, b[:n]) != nil {
					return
				}
				b = b[n:]
			}
			if ended {
				// The model hears a little behind: without some silence after
				// it, it leaves out the last word.
				if c.Write(ctx, websocket.MessageBinary, make([]byte, HearRate*2*hearTail/1000)) != nil {
					return
				}
				e.mu.Lock()
				committed, finished = true, false
				e.mu.Unlock()
				if c.Write(ctx, websocket.MessageText, []byte(`{"type":"input_audio_buffer.commit"}`)) != nil {
					return
				}
				select { // for the last words
				case <-ctx.Done():
				case <-time.After(15 * time.Second):
				}
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-e.more:
			}
		}
	}()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			e.mu.Lock()
			defer e.mu.Unlock()
			return committed, errGoOn
		}
		var v struct {
			Type, Text, Delta, Transcript string
			Error                         struct{ Message, Code string }
		}
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		kind := v.Type[strings.LastIndexByte(v.Type, '.')+1:]
		end := false
		e.change(func() {
			e.open = e.open || kind == "delta" || kind == "completed"
			switch kind {
			case "delta":
				if v.Text == "" {
					v.Text = e.now + v.Delta
				}
				e.now = v.Text
			case "completed":
				e.now = ""
				if t := strings.TrimSpace(v.Transcript); t != "" {
					e.said = append(e.said, t)
				}
				finished = true
			case "committed":
				acked = true
			}
			end = committed && acked && finished && e.now == ""
		})
		if kind == "error" {
			e.s.Log.Warn("speech", "code", v.Error.Code, "err", clip(v.Error.Message, 200))
			if strings.Contains(v.Error.Code, "empty") { // nothing was said
				return true, nil
			}
			return false, refusal(http.StatusServiceUnavailable, v.Error.Code, v.Error.Message)
		}
		if end {
			return true, nil
		}
	}
}
