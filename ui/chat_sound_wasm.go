//go:build js && wasm

package ui

import (
	"context"
	"errors"
	"math"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// Listening, and looking through the camera or at the screen: the browser's
// part of chat_sound.go and chat_sight.go.

func recogniser() js.Value {
	if r := js.Global().Get("SpeechRecognition"); !r.IsUndefined() {
		return r
	}
	return js.Global().Get("webkitSpeechRecognition")
}

// chrome is the version of a browser built on Chromium, or 0.
func chrome() int {
	d := js.Global().Get("navigator").Get("userAgentData")
	if d.IsUndefined() {
		return 0
	}
	for l, i := d.Get("brands"), 0; i < l.Length(); i++ {
		if l.Index(i).Get("brand").String() == "Chromium" {
			return js.Global().Call("parseInt", l.Index(i).Get("version")).Int()
		}
	}
	return 0
}

// canTranscribe says whether the recogniser takes sound from elsewhere than
// the microphone. The browser can't be asked; Chrome does since 135.
func canTranscribe() bool {
	return browserListens() && (chrome() >= 135 || js.Global().Get("ecSpeechTrack").Truthy())
}

// ear is a recogniser at work. Browsers end one after a silence, or after
// each phrase on phones, so it is started again until it is told to stop.
type ear struct {
	hearing
	r     js.Value
	kept  string // from recognisers that have ended
	now   string // from this one
	from  int    // how many of its results are final
	since time.Time
	last  time.Time // when something was heard
	short int       // ends in a row that came at once
	stop  bool

	own *ownEar // while Glimmer listens, not the browser
	all string  // what Heard was told last
}

var listening *ear

func listen(o hearing) {
	holdSpeech(false)             // what is heard and what is read out share a way
	if e := listening; e != nil { // the newest takes the microphone
		if e.Who != "" && e.Who == o.Who {
			e.Done = func(string) {}
		}
		e.quit("")
	}
	e := &ear{hearing: o, last: time.Now()}
	listening = e
	if o.Sound == nil && ownHears(o.Lang) {
		e.beginOwn()
	} else if browserListens() {
		e.begin()
	} else {
		time.AfterFunc(0, func() {
			e.quit("Glimmer can't listen right now, and this browser has no speech recognition of its own.")
		})
	}
}

func stopListening() {
	if e := listening; e != nil && !e.stop {
		e.stop = true
		if e.own != nil {
			e.own.end()
			return
		}
		if e.r.IsUndefined() {
			e.quit("")
			return
		}
		e.r.Call("stop")
		time.AfterFunc(1500*time.Millisecond, func() { e.quit("") }) // some never say that they ended
	}
}

func (e *ear) quit(problem string) {
	if listening != e {
		return
	}
	listening = nil
	e.stop = true
	if e.own != nil {
		e.own.close()
	}
	if !e.r.IsUndefined() {
		for _, k := range []string{"onresult", "onerror", "onend"} {
			e.r.Set(k, nil)
		}
		e.r.Call("abort")
	}
	e.Done(problem)
}

func (e *ear) begin() {
	defer func() {
		if recover() != nil { // the one before hasn't let go yet
			e.again(400 * time.Millisecond)
		}
	}()
	r := recogniser().New()
	phone := strings.Contains(js.Global().Get("navigator").Get("userAgent").String(), "Android")
	r.Set("continuous", !phone) // Android repeats itself when this is on
	r.Set("interimResults", true)
	if e.Lang != "" {
		r.Set("lang", e.Lang)
	} else {
		r.Set("lang", js.Global().Get("navigator").Get("language"))
	}
	if speechHere && !hereOnly(r) {
		listening = nil
		time.AfterFunc(0, func() { e.Done(speechShut) })
		return
	}
	e.from, e.now, e.since = 0, "", time.Now()
	problem := ""
	var result, failed, ended js.Func
	result = js.FuncOf(func(_ js.Value, args []js.Value) any {
		l := args[0].Get("results")
		s := ""
		for i := range l.Length() {
			t := strings.TrimSpace(l.Index(i).Index(0).Get("transcript").String())
			if t != "" && s != "" {
				s += " "
			}
			s += t
			if l.Index(i).Get("isFinal").Truthy() && i >= e.from {
				e.from = i + 1
				if e.Said != nil && t != "" {
					e.Said(t)
				}
			}
		}
		e.now, e.last = s, time.Now()
		if e.Heard != nil && listening == e {
			e.Heard(strings.TrimSpace(e.kept + " " + s))
		}
		return nil
	})
	failed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		switch args[0].Get("error").String() {
		case "not-allowed", "service-not-allowed":
			problem = "The browser is blocking the microphone. Allow it in the site settings, then try again."
		case "audio-capture":
			problem = "No microphone was found."
		case "network":
			problem = "This browser's speech recognition isn't available right now."
		case "language-not-supported":
			problem = "This browser doesn't understand that language."
			if speechHere {
				problem = "Lockdown is on, and this browser can't write that language down on this device."
				if fetchWords(r.Get("lang").String()) {
					problem = "Lockdown is on, so speech is written down on this device. The browser is fetching what it needs for that language: try again in a few minutes."
				}
			}
		}
		return nil
	})
	ended = js.FuncOf(func(js.Value, []js.Value) any {
		result.Release()
		failed.Release()
		ended.Release()
		e.r = js.Undefined()
		if e.now != "" {
			e.kept = strings.TrimSpace(e.kept + " " + e.now)
			e.now = ""
		}
		if time.Since(e.since) < 700*time.Millisecond {
			e.short++
		} else {
			e.short = 0
		}
		switch {
		case listening != e:
		case e.stop, problem != "", e.Quiet > 0 && time.Since(e.last) > e.Quiet:
			listening = nil
			e.Done(problem)
		case e.short > 4:
			listening = nil
			e.Done("This browser's speech recognition keeps stopping.")
		default:
			e.again(120 * time.Millisecond)
		}
		return nil
	})
	r.Set("onresult", result)
	r.Set("onerror", failed)
	r.Set("onend", ended)
	e.r = r
	if e.Sound != nil {
		r.Call("start", e.Sound.(js.Value))
	} else {
		r.Call("start")
	}
}

func (e *ear) again(after time.Duration) {
	e.r = js.Undefined()
	time.AfterFunc(after, func() {
		if listening == e && !e.stop {
			e.begin()
		}
	})
}

// ---- What survives a closed tab ----

func keepLocal(key, v string) {
	defer func() { _ = recover() }() // storage may be off, or full
	if v == "" {
		js.Global().Get("localStorage").Call("removeItem", key)
	} else {
		js.Global().Get("localStorage").Call("setItem", key, v)
	}
}

// forgetLocal removes everything whose key begins with prefix.
func forgetLocal(prefix string) {
	defer func() { _ = recover() }()
	s := js.Global().Get("localStorage")
	for i := s.Get("length").Int() - 1; i >= 0; i-- {
		if k := s.Call("key", i); strings.HasPrefix(k.String(), prefix) {
			s.Call("removeItem", k)
		}
	}
}

// onLeave calls fn when the page is hidden or closed, which may be its end.
func onLeave(ctx context.Context, fn func()) {
	doc := js.Global().Get("document")
	on(ctx, js.Global(), "pagehide", func(js.Value) { fn() })
	on(ctx, doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			fn()
		}
	})
}

func keptLocal(key string) (v string) {
	defer func() { _ = recover() }()
	if s := js.Global().Get("localStorage").Call("getItem", key); s.Type() == js.TypeString {
		v = s.String()
	}
	return
}

// ---- A recording ----

// reel is an audio or video file being gone through.
type reel struct {
	e     js.Value // a video element, which plays sound files too
	url   js.Value
	sound js.Value // the audio context
	long  float64
}

func openReel(ctx context.Context, f device.File) (*reel, error) {
	b, ok := f.JSBlob()
	if !ok {
		return nil, errors.New("this file can't be read")
	}
	r := &reel{e: js.Global().Get("document").Call("createElement", "video"), url: js.Global().Get("URL").Call("createObjectURL", b)}
	r.e.Set("preload", "auto")
	r.e.Set("playsInline", true)
	if err := happens(ctx, r.e, "loadedmetadata", func() { r.e.Set("src", r.url) }); err != nil {
		r.close()
		return nil, errors.New("this browser can't play " + f.Name)
	}
	r.long = r.e.Get("duration").Float()
	if math.IsInf(r.long, 0) { // recordings made in a browser don't say; going to the end finds out
		_ = happens(ctx, r.e, "seeked", func() { r.e.Set("currentTime", 1e7) })
		if r.long = r.e.Get("duration").Float(); math.IsInf(r.long, 0) || math.IsNaN(r.long) {
			r.long = 0
		}
		_ = happens(ctx, r.e, "seeked", func() { r.e.Set("currentTime", 0) })
	}
	return r, nil
}

func (r *reel) close() {
	r.e.Call("pause")
	r.e.Call("removeAttribute", "src")
	r.e.Call("load")
	js.Global().Get("URL").Call("revokeObjectURL", r.url)
	if r.sound.Truthy() {
		r.sound.Call("close")
	}
}

func (r *reel) length() float64 { return r.long }
func (r *reel) at() float64     { return r.e.Get("currentTime").Float() }
func (r *reel) over() bool      { return r.e.Get("ended").Bool() }
func (r *reel) film() bool      { return r.e.Get("videoWidth").Int() > 0 }

// play runs it from the start, unheard, and gives its sound for listen.
func (r *reel) play(ctx context.Context) (sound any, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("this browser can't take the sound from a file")
		}
	}()
	r.sound = js.Global().Get("AudioContext").New()
	out := r.sound.Call("createMediaStreamDestination")
	r.sound.Call("createMediaElementSource", r.e).Call("connect", out)
	r.e.Set("currentTime", 0)
	if _, err := await(ctx, r.e.Call("play")); err != nil {
		return nil, errors.New("this browser can't play that file")
	}
	return out.Get("stream").Call("getAudioTracks").Index(0), nil
}

func (r *reel) still(ctx context.Context, at float64) (rpc.MultipartFile, error) {
	if err := happens(ctx, r.e, "seeked", func() { r.e.Set("currentTime", at) }); err != nil {
		return rpc.MultipartFile{}, err
	}
	return snapshot(ctx, r.e)
}

// happens waits for an event that do brings about.
func happens(ctx context.Context, e js.Value, event string, do func()) error {
	ch := make(chan error, 2)
	good := js.FuncOf(func(js.Value, []js.Value) any { ch <- nil; return nil })
	bad := js.FuncOf(func(js.Value, []js.Value) any { ch <- errors.New("it failed"); return nil })
	defer func() {
		e.Call("removeEventListener", event, good)
		e.Call("removeEventListener", "error", bad)
		good.Release()
		bad.Release()
	}()
	e.Call("addEventListener", event, good)
	e.Call("addEventListener", "error", bad)
	do()
	select {
	case err := <-ch:
		return err
	case <-time.After(20 * time.Second):
		return errors.New("it took too long")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ---- Camera and screen ----

type eye struct {
	stream js.Value
	e      js.Value // an element that plays it, for pictures
}

func canSee(screen bool) bool {
	m := js.Global().Get("navigator").Get("mediaDevices")
	return !m.IsUndefined() && !m.Get(map[bool]string{true: "getDisplayMedia", false: "getUserMedia"}[screen]).IsUndefined()
}

// openEye asks for the screen or a camera. gone runs when the owner stops
// sharing from the browser's own bar.
func openEye(ctx context.Context, screen, front bool, gone func()) (*eye, error) {
	m := js.Global().Get("navigator").Get("mediaDevices")
	var p js.Value
	if screen {
		p = m.Call("getDisplayMedia", map[string]any{"video": true, "audio": false})
	} else {
		face := map[bool]string{true: "user", false: "environment"}[front]
		p = m.Call("getUserMedia", map[string]any{"audio": false, "video": map[string]any{"facingMode": face, "width": map[string]any{"ideal": 1920}, "height": map[string]any{"ideal": 1080}}})
	}
	s, err := await(ctx, p)
	if err != nil {
		switch why := err.Error(); {
		case strings.Contains(why, "NotAllowed") && screen:
			return nil, errors.New("Nothing was chosen to show.")
		case strings.Contains(why, "NotAllowed"):
			return nil, errors.New("The browser is blocking the camera. Allow it in the site settings, then try again.")
		case strings.Contains(why, "NotFound"):
			return nil, errors.New("No camera was found.")
		}
		return nil, errors.New("The browser couldn't open it.")
	}
	v := &eye{stream: s, e: js.Global().Get("document").Call("createElement", "video")}
	v.e.Set("muted", true)
	v.e.Set("playsInline", true)
	v.e.Set("srcObject", s)
	if _, err := await(ctx, v.e.Call("play")); err != nil {
		v.close()
		return nil, errors.New("The browser couldn't show the picture.")
	}
	if gone != nil {
		var f js.Func
		f = js.FuncOf(func(js.Value, []js.Value) any { f.Release(); gone(); return nil })
		s.Call("getVideoTracks").Index(0).Call("addEventListener", "ended", f)
	}
	return v, nil
}

func (v *eye) close() {
	for l, i := v.stream.Call("getTracks"), 0; i < l.Length(); i++ {
		l.Index(i).Call("stop")
	}
	v.e.Set("srcObject", nil)
}

// show plays what it sees in a video element of the page.
func (v *eye) show(ref *h.ElRef) {
	if e, ok := ref.JS(); ok {
		e.Set("muted", true)
		e.Set("playsInline", true)
		e.Set("srcObject", v.stream)
		e.Call("play")
	}
}

func (v *eye) snap(ctx context.Context) (rpc.MultipartFile, error) { return snapshot(ctx, v.e) }

// glance is a tiny copy of what it sees, to tell whether anything has changed
// since the last one: a cursor that blinks doesn't count.
func (v *eye) glance(last []byte) (now []byte, changed bool) {
	const w, tall = 96, 54
	if v.e.Get("videoWidth").Int() == 0 {
		return last, false
	}
	cv := js.Global().Get("document").Call("createElement", "canvas")
	cv.Set("width", w)
	cv.Set("height", tall)
	at := cv.Call("getContext", "2d", map[string]any{"willReadFrequently": true})
	at.Set("imageSmoothingQuality", "high")
	at.Call("drawImage", v.e, 0, 0, w, tall)
	now = make([]byte, w*tall*4)
	js.CopyBytesToGo(now, at.Call("getImageData", 0, 0, w, tall).Get("data"))
	if len(last) != len(now) {
		return now, true
	}
	n := 0
	for i := 0; i < len(now); i += 4 {
		d := 0
		for k := range 3 {
			x := int(now[i+k]) - int(last[i+k])
			d = max(d, x, -x)
		}
		if d > 10 {
			n++
		}
	}
	if n < 3 {
		return last, false
	}
	return now, true
}

// snapshot is what a video element shows now, as a JPEG.
func snapshot(ctx context.Context, e js.Value) (rpc.MultipartFile, error) {
	w, tall := e.Get("videoWidth").Int(), e.Get("videoHeight").Int()
	if w == 0 || tall == 0 {
		return rpc.MultipartFile{}, errors.New("There is no picture yet.")
	}
	cv := js.Global().Get("document").Call("createElement", "canvas")
	cv.Set("width", w)
	cv.Set("height", tall)
	cv.Call("getContext", "2d").Call("drawImage", e, 0, 0)
	return blobOf(ctx, cv, "image/jpeg")
}

// blobOf is the picture in a canvas element, as a file to upload.
func blobOf(ctx context.Context, cv js.Value, kind string) (rpc.MultipartFile, error) {
	ch := make(chan js.Value, 1)
	f := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- a[0]; return nil })
	defer f.Release()
	cv.Call("toBlob", f, kind, 0.9)
	select {
	case b := <-ch:
		if b.IsNull() {
			return rpc.MultipartFile{}, errors.New("The picture couldn't be taken.")
		}
		return rpc.MultipartFile{Field: "file", ContentType: kind, Size: int64(b.Get("size").Int()), Blob: b}, nil
	case <-ctx.Done():
		return rpc.MultipartFile{}, ctx.Err()
	}
}

// ---- Voices ----

// speechHere is on in Lockdown. Many browsers send speech to their maker to
// write it down, and texts to have them read out.
var speechHere bool

func keepSpeechHere(on bool) {
	if on == speechHere {
		return
	}
	if speechHere = on; !on {
		return
	}
	if canSpeak() {
		hush()
	}
	if listening != nil && listening.own == nil {
		listening.quit(speechShut)
	}
	if k := js.Global().Get("BroadcastChannel"); !k.IsUndefined() {
		b := k.New("ec-lockdown")
		b.Call("postMessage", true)
		b.Call("close")
	}
}

const speechShut = "Lockdown is on, and this browser would send what you say to its maker to write it down. Type it, or turn Lockdown off in Settings."

// hereOnly has a recogniser work on this device, and says whether it can.
func hereOnly(r js.Value) bool {
	if !js.Global().Get("Reflect").Call("has", r, "processLocally").Bool() {
		return false
	}
	r.Set("processLocally", true)
	return true
}

// fetchWords has the browser fetch what it needs to understand a language on
// this device.
func fetchWords(lang string) bool {
	install := recogniser().Get("install")
	if install.Type() != js.TypeFunction {
		return false
	}
	recogniser().Call("install", map[string]any{"langs": []any{lang}, "processLocally": true}).Call("catch", js.Global().Get("Function").Get("prototype"))
	return true
}

// speak reads text out after what is being read, or in its place when
// fresh. done also runs when it is hushed.
func speak(text, voice, lang string, rate float64, fresh bool, done func()) {
	if fresh {
		hush()
	}
	if mouth.stop != nil || ownSays(lang) {
		say(&utterance{text: text, voice: voice, lang: lang, rate: rate, done: done})
		return
	}
	aloud.n++
	turn := aloud.turn
	browserSpeak(text, voice, lang, rate, func() {
		if aloud.turn == turn {
			aloud.n--
		}
		done()
	})
}

// leaveSound lets go of the microphone and stops the reading: the page is left.
func leaveSound() {
	if e := listening; e != nil {
		e.quit("")
	}
	if canSpeak() {
		hush()
	}
}

func browserSpeak(text, voice, lang string, rate float64, done func()) {
	syn := js.Global().Get("speechSynthesis")
	if !syn.Truthy() {
		time.AfterFunc(0, done)
		return
	}
	with := voiceFor(voice, lang)
	if speechHere && !with.Truthy() {
		speechSorry("Lockdown is on, and this browser has no voice on this device to read that with.")
		time.AfterFunc(0, done)
		return
	}
	// Long texts stall some browsers, so each paragraph is its own utterance.
	parts := []string{}
	for _, p := range strings.Split(text, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	for i, p := range parts {
		u := js.Global().Get("SpeechSynthesisUtterance").New(p)
		u.Set("rate", rate)
		if with.Truthy() {
			u.Set("voice", with)
			u.Set("lang", with.Get("lang"))
		} else if lang != "" {
			u.Set("lang", lang)
		}
		if i == len(parts)-1 {
			over := false
			f := js.FuncOf(func(js.Value, []js.Value) any { // onend and onerror can both come
				if !over {
					over = true
					done()
				}
				return nil
			})
			u.Set("onend", f)
			u.Set("onerror", f)
		}
		syn.Call("speak", u)
	}
	if len(parts) == 0 {
		done()
	}
}

// voiceFor is the voice that was chosen, if it speaks the language, or else
// the first that does.
// While speech stays here, only voices of this device do.
func voiceFor(uri, lang string) js.Value {
	var first js.Value
	short, _, _ := strings.Cut(strings.ToLower(lang), "-")
	for l, i := js.Global().Get("speechSynthesis").Call("getVoices"), 0; i < l.Length(); i++ {
		v := l.Index(i)
		has, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(v.Get("lang").String(), "_", "-")), "-")
		if speechHere && !v.Get("localService").Truthy() {
			continue
		}
		fits := short == "" || has == short
		if fits && v.Get("voiceURI").String() == uri {
			return v
		}
		if fits && (short != "" || speechHere) && first.IsUndefined() {
			first = v
		}
	}
	return first
}
