//go:build js && wasm

package ui

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// The browser's part of chat_speech.go: sound to the loudspeaker as it is
// made, and from the microphone as it is spoken.

const speechPath = "/chat/speech/"

var (
	own         ownSpeech // what is wanted, and can be done now
	speechOut   time.Time // until then it isn't asked: it has just failed
	speechWaits = func(bool) {}
	speechSorry = func(string) {}
)

// keepOwn takes what the shelf says. waits is told when the voice takes long
// to begin, and sorry what went wrong.
func keepOwn(o ownSpeech, waits func(bool), sorry func(string)) {
	if o.Can.On && !own.Can.On {
		speechOut = time.Time{}
	}
	own, speechWaits, speechSorry = o, waits, sorry
}

func ownSays(lang string) bool { return own.speaks(lang) && time.Now().After(speechOut) }

// ownHears says whether Glimmer can listen here. "" is the browser's language.
func ownHears(lang string) bool {
	if lang == "" {
		lang = js.Global().Get("navigator").Get("language").String()
	}
	return own.hears(lang) && time.Now().After(speechOut) && hasMicrophone()
}

// hasMicrophone says whether this browser can pass its sound on.
func hasMicrophone() bool {
	return canSee(false) && js.Global().Get("AudioWorkletNode").Truthy()
}

func browserListens() bool { return !recogniser().IsUndefined() }

func canListen() bool { return browserListens() || own.Can.On && own.Hear && hasMicrophone() }

func canSpeak() bool {
	return js.Global().Get("speechSynthesis").Truthy() || own.Can.On && own.Speak
}

// warmVoice has the voice made ready while the reply is being thought about.
func warmVoice() {
	if ownSays("") {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_, _ = askSpeech(ctx, "warm", js.Undefined(), "")
		}()
	}
}

var loudspeaker js.Value

// sounds is the page's way to the loudspeaker and from the microphone. Both
// go through one, so that the browser can take what it plays out of what it
// hears.
func sounds() js.Value {
	if !loudspeaker.Truthy() {
		loudspeaker = js.Global().Get("AudioContext").New()
	}
	if loudspeaker.Get("state").String() != "running" && !held {
		loudspeaker.Call("resume").Call("catch", js.Global().Get("Function").Get("prototype"))
	}
	return loudspeaker
}

// held is on while the owner has paused the reading.
var held bool

// holdSpeech pauses the reading, or lets it go on.
func holdSpeech(on bool) {
	if held == on {
		return
	}
	held = on
	if loudspeaker.Truthy() {
		loudspeaker.Call(map[bool]string{true: "suspend", false: "resume"}[on]).Call("catch", js.Global().Get("Function").Get("prototype"))
	}
	if s := js.Global().Get("speechSynthesis"); s.Truthy() {
		s.Call(map[bool]string{true: "pause", false: "resume"}[on])
	}
}

func soundsRun(ctx context.Context) bool {
	for held && rest(ctx, 100*time.Millisecond) {
	}
	for range 30 {
		if sounds().Get("state").String() == "running" {
			return true
		}
		if !rest(ctx, 100*time.Millisecond) {
			break
		}
	}
	return false
}

// rest waits, and says whether to go on.
func rest(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// askSpeech sends a request, and gives up with ctx. An answer that isn't a
// good one is an error in words for the owner.
func askSpeech(ctx context.Context, what string, body js.Value, kind string) (js.Value, error) {
	stop := js.Global().Get("AbortController").New()
	context.AfterFunc(ctx, func() { stop.Call("abort") })
	o := map[string]any{"method": "POST", "signal": stop.Get("signal"), "credentials": "same-origin"}
	if body.Truthy() {
		o["body"], o["headers"] = body, map[string]any{"Content-Type": kind}
	}
	res, err := await(ctx, js.Global().Call("fetch", speechPath+what, o))
	if err != nil {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		return res, speechErr{status: 0, msg: err.Error()}
	}
	if !res.Get("ok").Bool() || res.Get("redirected").Bool() {
		status := res.Get("status").Int()
		if res.Get("redirected").Bool() && status < 400 {
			status = 401
		}
		s := "Glimmer's speech isn't available right now."
		if status == 401 {
			s = "You're signed out. Sign in again to use Glimmer's speech."
		} else if t, err := await(ctx, res.Call("text")); err == nil && status == 503 {
			if v := strings.TrimSpace(t.String()); v != "" && len(v) < 300 && !strings.Contains(v, "<") {
				s = strings.ToUpper(v[:1]) + v[1:]
			}
		}
		return res, speechErr{status: status, msg: s}
	}
	return res, nil
}

func bytesJS(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}

// ---- Speaking ------------------------------------------------------------------------------------

type utterance struct {
	text, voice, lang string
	rate              float64
	done              func()
	over              bool
}

func (u *utterance) finish() {
	if !u.over {
		u.over = true
		u.done()
	}
}

// mouth reads one thing out after another. The next is fetched while the
// one before is still heard.
var mouth struct {
	line   []*utterance // waiting, or not heard to the end
	next   int          // the first in line that isn't being read yet
	stop   context.CancelFunc
	voices []planned
	head   float64 // when the last of them ends, on the clock of sounds
}

// planned is a sound that is heard until end, on the clock of sounds.
type planned struct {
	js.Value
	end float64
}

// aloud counts what the browser reads out by itself, not in the mouth's line.
var aloud struct{ n, turn int }

// say puts something in line.
func say(u *utterance) {
	mouth.line = append(mouth.line, u)
	if mouth.stop == nil {
		var ctx context.Context
		ctx, mouth.stop = context.WithCancel(context.Background())
		sounds() // now, while the browser knows that the owner pressed something
		go readLine(ctx)
	}
}

// hush stops the reading. What was waiting counts as read.
func hush() {
	line := mouth.line
	if mouth.stop != nil {
		mouth.stop()
	}
	for _, v := range mouth.voices {
		v.Call("stop")
		v.Call("disconnect")
	}
	mouth.line, mouth.next, mouth.stop, mouth.voices, mouth.head = nil, 0, nil, nil, 0
	aloud.n, aloud.turn = 0, aloud.turn+1
	holdSpeech(false)
	speechWaits(false)
	if s := js.Global().Get("speechSynthesis"); s.Truthy() {
		s.Call("cancel")
	}
	if len(line) > 0 {
		time.AfterFunc(0, func() {
			for _, u := range line {
				u.finish()
			}
		})
	}
}

func readLine(ctx context.Context) {
	for aloud.n > 0 && rest(ctx, 30*time.Millisecond) { // the browser is still speaking
	}
	for ctx.Err() == nil {
		if mouth.next >= len(mouth.line) {
			if len(mouth.line) == 0 {
				mouth.stop()
				mouth.stop, mouth.next = nil, 0
				return
			}
			rest(ctx, 30*time.Millisecond)
			continue
		}
		u := mouth.line[mouth.next]
		mouth.next++
		left := u.text
		if ownSays(u.lang) {
			left = u.speak(ctx)
		}
		if left != "" && ctx.Err() == nil {
			heardOut(ctx)
			ch := make(chan struct{}, 1)
			if ctx.Err() == nil {
				browserSpeak(left, u.voice, u.lang, u.rate, func() { ch <- struct{}{} })
				select {
				case <-ch:
				case <-ctx.Done():
				}
			}
		}
		at := mouth.head
		go func() { // it is over when it has been heard
			for ctx.Err() == nil && mouth.head > 0 && loudspeaker.Get("currentTime").Float() < at {
				rest(ctx, 40*time.Millisecond)
			}
			if ctx.Err() != nil {
				return
			}
			for i, o := range mouth.line {
				if o == u {
					mouth.line = append(mouth.line[:i:i], mouth.line[i+1:]...)
					mouth.next--
					break
				}
			}
			u.finish()
		}()
	}
}

func heardOut(ctx context.Context) {
	for ctx.Err() == nil && mouth.head > 0 && loudspeaker.Get("currentTime").Float() < mouth.head {
		rest(ctx, 40*time.Millisecond)
	}
}

// speak reads it out in Glimmer's voice, and returns what it couldn't.
func (u *utterance) speak(ctx context.Context) string {
	if !soundsRun(ctx) {
		return u.text
	}
	backoffs := [...]time.Duration{400 * time.Millisecond, time.Second, 2 * time.Second}
	parts, retries := stretches(u.text), 0
	for i := 0; i < len(parts); i++ {
		for ctx.Err() == nil && mouth.head-loudspeaker.Get("currentTime").Float() > 20 { // far enough ahead
			rest(ctx, 200*time.Millisecond)
		}
		secs, err := u.stream(ctx, parts[i])
		if ctx.Err() != nil {
			return ""
		}
		if err == nil {
			retries = 0
			continue
		}
		if secs > 0 {
			parts[i] = leftOf(parts[i], secs, u.rate)
			if parts[i] == "" {
				retries = 0
				continue
			}
		}
		kind := classifySpeechErr(err)
		if kind == speechErrAuth {
			speechSorry(err.Error())
			return ""
		}
		if kind == speechErrRecoverable && retries < len(backoffs) {
			if !rest(ctx, backoffs[retries]) {
				return ""
			}
			retries++
			i--
			continue
		}
		speechOut = time.Now().Add(time.Minute)
		if !js.Global().Get("speechSynthesis").Truthy() {
			speechSorry(err.Error())
			return ""
		}
		return strings.Join(parts[i:], "\n")
	}
	return ""
}

// stream plays a stretch as it comes, and says how much there was.
func (u *utterance) stream(ctx context.Context, text string) (secs float64, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = errors.New("This browser can't play the voice.")
		}
	}()
	late := time.AfterFunc(1200*time.Millisecond, func() {
		if ctx.Err() == nil && loudspeaker.Get("currentTime").Float() >= mouth.head {
			speechWaits(true)
		}
	})
	defer func() {
		late.Stop()
		if ctx.Err() == nil {
			speechWaits(false)
		}
	}()
	ask, cancel := context.WithCancel(ctx)
	defer cancel()
	in, _ := json.Marshal(map[string]any{"text": text, "voice": own.Voice, "style": own.Manner, "speed": u.rate})
	res, err := askSpeech(ask, "say", js.ValueOf(string(in)), "application/json")
	if err != nil {
		return 0, err
	}
	rate, _ := strconv.Atoi(res.Get("headers").Call("get", "X-Audio-Sample-Rate").String())
	if rate < 8000 {
		return 0, errors.New("Glimmer's voice can't be understood.")
	}
	from, wait := res.Get("body").Call("getReader"), []byte{}
	for {
		v, err := await(ask, from.Call("read"))
		if err != nil {
			if ctx.Err() != nil {
				return secs, ctx.Err()
			}
			return secs, speechErr{status: 0, msg: err.Error()}
		}
		over := v.Get("done").Bool()
		if !over {
			s := v.Get("value")
			b := make([]byte, s.Get("length").Int())
			js.CopyBytesToGo(b, s)
			wait = append(wait, b...)
		}
		if n := len(wait) &^ 1; n > 0 && (over || n >= rate/5) {
			if late.Stop(); ctx.Err() != nil {
				return secs, ctx.Err()
			}
			speechWaits(false)
			secs += play(wait[:n], rate)
			wait = append([]byte{}, wait[n:]...)
		}
		if over {
			if secs == 0 {
				return 0, errors.New("Glimmer's voice said nothing.")
			}
			return secs, nil
		}
	}
}

// play plans a piece of sound for when the one before ends.
func play(b []byte, rate int) float64 {
	ac, n := sounds(), len(b)/2
	f := make([]byte, 4*n)
	for i := range n {
		v := float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
		binary.LittleEndian.PutUint32(f[4*i:], math.Float32bits(v))
	}
	buf := ac.Call("createBuffer", 1, n, rate)
	buf.Call("copyToChannel", js.Global().Get("Float32Array").New(bytesJS(f).Get("buffer")), 0)
	src := ac.Call("createBufferSource")
	src.Set("buffer", buf)
	src.Call("connect", ac.Get("destination"))
	now := ac.Get("currentTime").Float()
	if mouth.head < now+0.02 {
		mouth.head = now + 0.15 // a little in hand, for a piece that comes late
	}
	src.Call("start", mouth.head)
	long := float64(n) / float64(rate)
	mouth.head += long
	if len(mouth.voices) > 200 {
		mouth.voices = slices.DeleteFunc(mouth.voices, func(v planned) bool { return v.end < now })
	}
	mouth.voices = append(mouth.voices, planned{src, mouth.head})
	return long
}

// ---- Listening -----------------------------------------------------------------------------------

// ownEar is what an ear has while Glimmer listens.
type ownEar struct {
	id     string
	stop   context.CancelFunc
	stream js.Value
	source js.Value
	node   js.Value
	heard  js.Func
	wait   []byte // not sent yet
	flat   bool   // the microphone has given its last
	told   bool   // to
	fine   bool   // all was heard; there is nothing to drop
}

var earAdded bool

// beginOwn has Glimmer listen.
func (e *ear) beginOwn() {
	ctx, stop := context.WithCancel(context.Background())
	o := &ownEar{stop: stop, id: js.Global().Get("crypto").Call("randomUUID").String()}
	e.own = o
	sounds()
	go func() {
		if err := o.open(ctx); err != nil {
			why := err.Error()
			switch {
			case ctx.Err() != nil || listening != e:
			case strings.Contains(why, "NotAllowed"):
				e.quit("The browser is blocking the microphone. Allow it in the site settings, then try again.")
			case strings.Contains(why, "NotFound"):
				e.quit("No microphone was found.")
			default:
				e.toBrowser("The microphone can't be used.")
			}
			o.close()
			return
		}
		if listening != e {
			o.close()
			return
		}
		if e.stop {
			o.end()
		}
		e.pass(ctx, o)
	}()
}

func (o *ownEar) open(ctx context.Context) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("no way to the microphone")
		}
	}()
	want := map[string]any{"channelCount": 1, "echoCancellation": true, "noiseSuppression": true, "autoGainControl": true}
	asked := js.Global().Get("navigator").Get("mediaDevices").Call("getUserMedia", map[string]any{"audio": want})
	s, err := await(ctx, asked)
	if err != nil {
		if ctx.Err() != nil { // the owner may still allow it, and then nobody would let go of it
			go func() {
				if s, err := await(context.Background(), asked); err == nil {
					letGo(s)
				}
			}()
		}
		return err
	}
	o.stream = s
	ac := sounds()
	if !earAdded {
		if _, err := await(ctx, ac.Get("audioWorklet").Call("addModule", speechPath+"ear.js")); err != nil {
			return err
		}
		earAdded = true
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	o.node = js.Global().Get("AudioWorkletNode").New(ac, "ec-ear")
	o.heard = js.FuncOf(func(_ js.Value, a []js.Value) any {
		if d := a[0].Get("data"); d.Type() == js.TypeString {
			o.flat = true
		} else {
			s := js.Global().Get("Uint8Array").New(d)
			b := make([]byte, s.Get("length").Int())
			js.CopyBytesToGo(b, s)
			o.wait = append(o.wait, b...)
		}
		return nil
	})
	o.node.Get("port").Set("onmessage", o.heard)
	o.source = ac.Call("createMediaStreamSource", s)
	o.source.Call("connect", o.node)
	o.node.Call("connect", ac.Get("destination")) // silent, but browsers run only what leads somewhere
	return nil
}

// end takes no more from the microphone, but for what is on its way: people
// press Stop with the last word, and sound takes a moment to get here.
func (o *ownEar) end() {
	time.AfterFunc(250*time.Millisecond, func() {
		if !o.told && o.node.Truthy() {
			o.told = true
			o.node.Get("port").Call("postMessage", 0)
			time.AfterFunc(300*time.Millisecond, func() { o.flat = true })
		}
	})
}

// close lets go of the microphone.
func (o *ownEar) close() {
	o.stop()
	if o.source.Truthy() {
		o.source.Call("disconnect")
	}
	if o.node.Truthy() {
		o.node.Call("disconnect")
		o.node.Get("port").Set("onmessage", nil)
		o.node.Get("port").Call("postMessage", 0)
		o.heard.Release()
	}
	if o.stream.Truthy() {
		letGo(o.stream)
	}
	o.source, o.node, o.stream = js.Undefined(), js.Undefined(), js.Undefined()
	if !o.fine {
		o.fine = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = askSpeech(ctx, "hear?drop=1&id="+o.id, js.Undefined(), "")
		}()
	}
}

func letGo(stream js.Value) {
	for l, i := stream.Call("getTracks"), 0; i < l.Length(); i++ {
		l.Index(i).Call("stop")
	}
}

// pass sends what the microphone gives, a quarter of a second at a time, and
// takes what was heard.
func (e *ear) pass(ctx context.Context, o *ownEar) {
	have, bad, slow := 0, 0, false
	piece, b := 1, []byte(nil) // the sound on its way, which goes again as it is if the answer gets lost
	last := false
	var ended time.Time
	for ctx.Err() == nil {
		if !o.told {
			rest(ctx, 220*time.Millisecond)
		}
		for i := 0; o.told && !o.flat && i < 40; i++ {
			rest(ctx, 10*time.Millisecond)
		}
		if ctx.Err() != nil {
			return
		}
		if b == nil {
			b, o.wait = append([]byte{}, o.wait...), nil
			last = o.told // it can be told while this piece is on its way
		}
		path := "hear?id=" + o.id + "&piece=" + strconv.Itoa(piece) + "&have=" + strconv.Itoa(have)
		if last {
			if path += "&end=1"; ended.IsZero() {
				ended = time.Now()
				most := 6 * time.Second
				if slow { // what was said while the model loads isn't lost
					most = 25 * time.Second
				}
				time.AfterFunc(most, func() { e.quit("") })
			}
		}
		h, err := hearNext(ctx, path, b)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			switch classifySpeechErr(err) {
			case speechErrAuth:
				e.quit(err.Error())
				return
			case speechErrUnrecoverable:
				e.toBrowser(err.Error())
				return
			}
			if bad++; bad > 4 {
				e.toBrowser(err.Error())
				return
			}
			if !rest(ctx, time.Duration(bad)*300*time.Millisecond) {
				return
			}
			continue
		}
		bad, slow = 0, h.Slow
		if piece++; !h.Lost {
			b = nil
		}
		for _, p := range h.Said {
			have++
			e.kept = strings.TrimSpace(e.kept + " " + p)
			e.last = time.Now()
			if e.Said != nil {
				e.Said(p)
			}
		}
		if all := strings.TrimSpace(e.kept + " " + h.Now); all != e.all {
			e.all, e.last = all, time.Now()
			if e.Heard != nil && listening == e {
				e.Heard(all)
			}
		}
		e.now = h.Now
		switch {
		case ctx.Err() != nil:
			return
		case h.Problem != "":
			e.toBrowser(h.Problem)
			return
		case h.Lost: // it thought that nobody was here any more
			o.id, have, piece = js.Global().Get("crypto").Call("randomUUID").String(), 0, 1
		case last:
			o.fine = true
			e.quit("")
			return
		case e.Quiet > 0 && time.Since(e.last) > e.Quiet && !h.Slow:
			e.quit("")
			return
		}
	}
}

type heardJSON struct {
	Said             []string
	Now, Problem     string
	Slow, Over, Lost bool
}

func hearNext(ctx context.Context, path string, b []byte) (h heardJSON, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := askSpeech(reqCtx, path, bytesJS(b), "application/octet-stream")
	if err != nil {
		if ctx.Err() != nil {
			return h, ctx.Err()
		}
		if reqCtx.Err() != nil {
			return h, speechErr{status: 0, msg: "Glimmer's speech isn't available right now."}
		}
		return h, err
	}
	t, err := await(reqCtx, res.Call("text"))
	if err != nil {
		if ctx.Err() != nil {
			return h, ctx.Err()
		}
		return h, speechErr{status: 0, msg: err.Error()}
	}
	return h, json.Unmarshal([]byte(t.String()), &h)
}

// toBrowser goes on with the browser's own recogniser, if there is one.
func (e *ear) toBrowser(problem string) {
	if listening != e {
		return
	}
	speechOut = time.Now().Add(time.Minute)
	if t := strings.TrimSpace(e.now); t != "" { // half a phrase is better than none
		e.kept = strings.TrimSpace(e.kept + " " + t)
		if e.Said != nil {
			e.Said(t)
		}
	}
	e.now = ""
	if e.stop || !browserListens() {
		if e.stop {
			problem = ""
		}
		e.quit(problem)
		return
	}
	e.own.close()
	e.own, e.last = nil, time.Now()
	e.begin()
}

// ---- Recordings ----------------------------------------------------------------------------------

// writeDown has Glimmer write down what is said in a sound or film file. It
// needn't be played for that. at is told how far it is, in seconds.
func writeDown(ctx context.Context, f device.File, at func(float64), said func(secs float64, text string)) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("This browser can't take the sound from that file.")
		}
	}()
	b, ok := f.JSBlob()
	if !ok {
		return errors.New("This file can't be read.")
	}
	raw, err := await(ctx, b.(js.Value).Call("arrayBuffer"))
	if err != nil {
		return errors.New("This file can't be read.")
	}
	sound, err := await(ctx, js.Global().Get("OfflineAudioContext").New(1, 1, wavRate).Call("decodeAudioData", raw))
	if err != nil {
		return errors.New("This browser can't take the sound from that file.")
	}
	n, sides := sound.Get("length").Int(), sound.Get("numberOfChannels").Int()
	for from := 0; from < n; {
		s := make([]int16, min(wavPiece, n-from))
		for side := range sides {
			part := sound.Call("getChannelData", side).Call("subarray", from, from+len(s))
			raw := make([]byte, 4*len(s))
			js.CopyBytesToGo(raw, js.Global().Get("Uint8Array").New(part.Get("buffer"), part.Get("byteOffset"), part.Get("byteLength")))
			for i := range s {
				v := math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
				s[i] += int16(min(max(v, -1), 1) * 32767 / float32(sides))
			}
		}
		if from+len(s) < n {
			s = s[:quietest(s)]
		}
		wav := wavOf(s)
		backoffs := [...]time.Duration{500 * time.Millisecond, 1500 * time.Millisecond}
		var l []struct {
			At   float64
			Text string
		}
		for try := 0; ; try++ {
			res, err := askSpeech(ctx, "write", bytesJS(wav), "audio/wav")
			if err == nil {
				t, readErr := await(ctx, res.Call("text"))
				if readErr != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					err = speechErr{status: 0, msg: readErr.Error()}
				} else if json.Unmarshal([]byte(t.String()), &l) != nil {
					return errors.New("Glimmer's speech isn't available right now.")
				}
			}
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if classifySpeechErr(err) != speechErrRecoverable || try >= len(backoffs) {
				return err
			}
			if !rest(ctx, backoffs[try]) {
				return ctx.Err()
			}
		}
		for _, p := range l {
			said(float64(from)/wavRate+p.At, p.Text)
		}
		from += len(s)
		at(float64(from) / wavRate)
	}
	return nil
}
