//go:build js && wasm

package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// The player: one <video> or YouTube frame inside an element that nothing else
// touches, kept in step with the server's timeline.

// MountStage takes the element the video lives in. After the theater has been
// away it is a new one, so the old video doesn't count.
func (r *watchRuntime) MountStage(el *h.ElRef) {
	v, ok := elJS(el)
	if !ok {
		return
	}
	if isNil(r.hostEl) || !r.hostEl.Equal(v) {
		r.teardownPlayer()
	}
	r.hostEl = v
	if m := r.s.media.Peek(); m != nil {
		r.syncMediaElement(m)
		r.scheduleSync(true)
	}
}

func elJS(el *h.ElRef) (js.Value, bool) {
	if el == nil {
		return js.Undefined(), false
	}
	v, ok := el.JS()
	return v, ok && !isNil(v)
}

func (r *watchRuntime) teardownPlayer() {
	for _, c := range r.mediaCleanups {
		c()
	}
	r.mediaCleanups = nil
	if !isNil(r.hlsInst) {
		r.hlsInst.Call("destroy")
		r.hlsInst = js.Undefined()
	}
	if !isNil(r.ytInst) {
		if r.ytInst.Get("destroy").Type() == js.TypeFunction {
			r.ytInst.Call("destroy")
		}
		r.ytInst = js.Undefined()
	}
	r.ytReady = false
	if !isNil(r.videoEl) {
		r.videoEl.Call("pause")
		r.videoEl.Call("removeAttribute", "src")
		r.videoEl.Call("load")
		r.videoEl = js.Undefined()
	}
	if !isNil(r.hostEl) {
		r.hostEl.Call("replaceChildren")
	}
	if r.mountedMediaID == "" {
		return
	}
	r.mountedMediaID, r.mountedMediaVer, r.mountedKind = "", "", ""
	r.loadedCapKey, r.cues = "", watch.CueList{}
	r.seekingActive, r.jumpIssuedAt, r.lastSeekBufEnd = false, 0, 0
	r.lastProgTime, r.lastProgAt, r.healthySince = 0, 0, 0
	r.mediaRecoverTries, r.mediaNetRetries, r.stallStage = 0, 0, 0
	r.mediaPendingKind = ""
	if !r.disposed {
		r.subTimer.stop()
		r.mediaRetryTimer.stop()
		r.setCue("")
		r.clearBufferingNow()
		r.s.qualityLevels.Set(nil)
	}
}

// syncMediaElement mounts the room's video, and does nothing while it is
// already there.
func (r *watchRuntime) syncMediaElement(m *watch.MediaInfo) {
	if isNil(r.hostEl) || (r.mountedMediaID == m.ID && r.mountedMediaVer == m.Version && r.mountedKind == m.Kind) {
		return
	}
	r.teardownPlayer()
	r.mountedMediaID, r.mountedMediaVer, r.mountedKind = m.ID, m.Version, m.Kind
	r.playBlocked, r.playPending = false, false
	r.mediaRecoverTries, r.mediaNetRetries, r.stallStage = 0, 0, 0
	r.ytAskedAt, r.healthReported = 0, ""
	r.lastDropped, r.lastTotalFrame = 0, 0
	r.s.needsTap.Set(false)
	r.s.soundBlocked.Set(false)
	r.s.mediaErr.Set("")
	r.s.bufferKind.Set("")
	r.s.bufferSlow.Set(false)
	r.s.duration.Set(m.Duration)
	r.s.setTime(0)
	r.s.bufferedPct.Set(0)
	if m.Kind == "youtube" {
		r.mountYouTube(m)
		return
	}
	r.mountVideo(m)
}

// ReloadMedia mounts the video afresh, for whoever presses "Try again".
func (r *watchRuntime) ReloadMedia() {
	m := r.s.media.Peek()
	if m == nil {
		return
	}
	r.teardownPlayer()
	r.syncMediaElement(m)
	r.unlockSound()
	r.scheduleSync(true)
}

func (r *watchRuntime) mediaListen(target js.Value, event string, fn func()) {
	r.mediaCleanups = append(r.mediaCleanups, watchListen(target, event, func(js.Value) { fn() }))
}

func (r *watchRuntime) mediaURL(m *watch.MediaInfo, part string) string {
	return watchMediaURL(r.s.roomCode, *m, part)
}

func (r *watchRuntime) mountVideo(m *watch.MediaInfo) {
	vid := js.Global().Get("document").Call("createElement", "video")
	vid.Set("playsInline", true)
	preload := "auto"
	if !r.playback.Playing && (watchSaveData() || (watchDownlinkMbps() > 0 && watchDownlinkMbps() < 1.5)) {
		preload = "metadata"
	}
	vid.Set("preload", preload)
	vid.Call("setAttribute", "playsinline", "")
	vid.Call("setAttribute", "disableRemotePlayback", "")
	if m.HasPoster {
		vid.Set("poster", r.mediaURL(m, "poster"))
	}
	vid.Set("volume", r.s.volume.Peek())
	vid.Set("muted", r.s.muted.Peek())
	r.hostEl.Call("replaceChildren", vid)
	r.videoEl = vid

	last := 0.0
	coarse := watchCoarse()
	tick := func() {
		if watchDocHidden() {
			return
		}
		// A slow phone gets one update a second, touch phones 2/s, desktop 4/s;
		// when controls are hidden, 1/s is plenty.
		gap := 250.0
		if r.s.liteActive.Peek() || r.s.idle.Peek() {
			gap = 1000
		} else if coarse {
			gap = 500
		}
		if now := perfNow(); now-last >= gap {
			last = now
			r.showTime(vid)
		}
	}
	r.mediaListen(vid, "timeupdate", tick)
	r.mediaListen(vid, "progress", tick)
	r.mediaListen(vid, "loadedmetadata", func() {
		r.showTime(vid)
		if dur := vid.Get("duration").Float(); !math.IsNaN(dur) && !math.IsInf(dur, 0) && dur > 0 {
			if r.s.isHost(rx.Untracked()) && math.Abs(dur-m.Duration) >= 1 {
				r.send(watch.RoomCommand{Type: "syncDuration", MediaID: m.ID, Duration: dur}, true)
			}
		}
		r.scheduleSync(true)
		r.rescheduleSubtitles()
	})
	r.mediaListen(vid, "seeking", func() {
		if r.playback.Playing && !r.held {
			r.setBuffering(true, "seeking")
		}
	})
	r.mediaListen(vid, "seeked", func() {
		r.seekingActive = false
		if r.jumpIssuedAt > 0 {
			elapsed := (perfNow() - r.jumpIssuedAt) / 1000
			r.jumpIssuedAt = 0
			if elapsed >= 0 && elapsed < 10 {
				r.leadSec = math.Min(1.5, math.Max(0.05, r.leadSec*0.6+elapsed*0.4))
				watchStore(watchLeadStorageKey, fmt.Sprintf("%.3f", r.leadSec))
			}
		}
		// Fast seeks within buffered data fire seeked without re-firing canplay/playing.
		if vid.Get("readyState").Int() >= 3 {
			r.setBuffering(false, "")
		}
		r.showTime(vid)
		r.rescheduleSubtitles()
	})
	r.mediaListen(vid, "playing", func() {
		r.seekingActive = false
		r.stallStage = 0
		r.mediaNetRetries = 0
		r.mediaRetryTimer.stop()
		now := perfNow()
		r.lastProgTime = vid.Get("currentTime").Float()
		r.lastProgAt = now
		if r.healthySince == 0 {
			r.healthySince = now
		}
		if cur := r.s.bufferKind.Peek(); cur == "recovering" || cur == "offline" {
			r.s.bufferKind.Set("")
		}
		r.setBuffering(false, "")
		r.rescheduleSubtitles()
	})
	r.mediaListen(vid, "pause", func() {
		r.lastProgAt = 0
		r.healthySince = 0
		r.clearBufferingNow()
	})
	r.mediaListen(vid, "canplay", func() {
		r.seekingActive = false
		if cur := r.s.bufferKind.Peek(); cur == "recovering" || cur == "offline" {
			r.s.bufferKind.Set("")
		}
		r.setBuffering(false, "")
		r.scheduleSync(true)
	})
	r.mediaListen(vid, "waiting", func() {
		kind := "buffering"
		if r.seekingActive || vid.Get("seeking").Bool() {
			kind = "seeking"
		}
		r.setBuffering(true, kind)
	})
	r.mediaListen(vid, "stalled", func() {
		if !vid.Get("paused").Bool() && r.playback.Playing && !r.held && vid.Get("readyState").Int() < 3 {
			if !watchIsOnline() {
				r.s.bufferKind.Set("offline")
				return
			}
			r.setBuffering(true, "buffering")
		}
	})
	r.mediaListen(vid, "volumechange", func() {
		// Muted by the browser's rules, not by the person: the button says so.
		if !r.autoMuted {
			r.s.muted.Set(vid.Get("muted").Bool())
		}
	})
	r.mediaListen(vid, "error", func() {
		if !isNil(r.hlsInst) {
			return
		}
		code := 0
		if errObj := vid.Get("error"); !isNil(errObj) {
			code = errObj.Get("code").Int()
		}
		// Code 1 (MEDIA_ERR_ABORTED) happens on deliberate reload/teardown.
		if code == 1 {
			return
		}
		r.healthySince = 0
		if !watchIsOnline() {
			r.mediaRetryTimer.stop()
			r.s.bufferKind.Set("offline")
			r.s.bufferSlow.Set(false)
			return
		}
		// Network errors retry with backoff; decode/src errors get a brief grace
		// retry in case a transient 502/Range blip triggered them.
		maxRetries := len(watchNetRetryDelays)
		if code == 3 {
			maxRetries = 2
		} else if code == 4 {
			maxRetries = 1
		}
		if r.mediaNetRetries < maxRetries {
			r.scheduleMediaRetry(code == 2)
			return
		}
		r.clearBufferingNow()
		if code == 2 {
			r.s.mediaErr.Set("media_network")
		} else {
			r.s.mediaErr.Set("media_failed")
		}
	})

	src := r.mediaURL(m, m.Entry)
	if m.Kind == "hls" {
		r.attachHLS(vid, src)
		return
	}
	vid.Set("src", src)
}

var watchNetRetryDelays = []int{800, 1600, 3200, 6400, 8000}

func (r *watchRuntime) scheduleMediaRetry(network bool) {
	if r.disposed || r.ended || r.s.media.Peek() == nil {
		return
	}
	if !watchIsOnline() {
		r.mediaRetryTimer.stop()
		r.s.bufferKind.Set("offline")
		r.s.bufferSlow.Set(false)
		return
	}
	if r.mediaNetRetries >= len(watchNetRetryDelays) {
		r.clearBufferingNow()
		if network {
			r.s.mediaErr.Set("media_network")
		} else {
			r.s.mediaErr.Set("media_failed")
		}
		return
	}
	delay := watchNetRetryDelays[r.mediaNetRetries]
	r.mediaNetRetries++
	r.batch(func() {
		r.s.buffering.Set(true)
		r.s.bufferKind.Set("recovering")
		r.s.bufferSlow.Set(false)
	})
	if !r.bufferingSent && r.playback.Playing && !r.held && r.s.connected.Peek() {
		r.bufferTimer.after(2000)
	}
	r.mediaRetryTimer.after(delay)
}

func (r *watchRuntime) runMediaRetry() {
	if r.disposed || r.ended || r.s.mediaErr.Peek() != "" {
		return
	}
	if !watchIsOnline() {
		r.s.bufferKind.Set("offline")
		return
	}
	m := r.s.media.Peek()
	if m == nil {
		return
	}
	if r.mountedKind == "youtube" {
		r.ReloadMedia()
		return
	}
	if !isNil(r.hlsInst) {
		// After repeated network errors, do a fresh mount on the final try.
		if r.mediaNetRetries >= len(watchNetRetryDelays) {
			r.ReloadMedia()
			return
		}
		r.hlsInst.Call("startLoad")
		return
	}
	if vid := r.videoEl; !isNil(vid) {
		r.lastProgAt = perfNow()
		vid.Set("src", r.mediaURL(m, m.Entry))
		vid.Call("load")
	}
}

// recoverMediaNow restarts playback immediately when the browser comes back
// online or the viewer taps Reconnect now.
func (r *watchRuntime) recoverMediaNow() {
	if r.disposed || r.ended || r.s.media.Peek() == nil {
		return
	}
	r.mediaRetryTimer.stop()
	r.mediaNetRetries = 0
	r.stallStage = 0
	if e := r.s.mediaErr.Peek(); e == "media_network" || e == "media_failed" || e == "youtube_failed" || e == "youtube_blocked" {
		r.ReloadMedia()
		return
	}
	kind := r.s.bufferKind.Peek()
	if kind != "offline" && kind != "recovering" && !r.s.buffering.Peek() {
		return
	}
	r.s.bufferKind.Set("recovering")
	if !isNil(r.hlsInst) {
		r.hlsInst.Call("startLoad")
		return
	}
	if vid := r.videoEl; !isNil(vid) {
		if !isNil(vid.Get("error")) || vid.Get("readyState").Int() == 0 {
			m := r.s.media.Peek()
			vid.Set("src", r.mediaURL(m, m.Entry))
			vid.Call("load")
			return
		}
		r.scheduleSync(true)
	}
}

// bufferedAheadEnd returns the end (in seconds) of the buffered range
// covering ct, so the timeline reflects what is actually ready ahead of the
// current playhead instead of an unrelated range from before a seek.
func bufferedAheadEnd(vid js.Value, ct float64) float64 {
	b := vid.Get("buffered")
	if isNil(b) {
		return 0
	}
	n := b.Get("length").Int()
	for i := range n {
		start := b.Call("start", i).Float()
		end := b.Call("end", i).Float()
		if start <= ct+0.5 && end >= ct-0.25 {
			return end
		}
	}
	return 0
}

// showTime moves the timeline, in steps small enough to look smooth and large
// enough not to redraw for nothing.
func (r *watchRuntime) showTime(vid js.Value) {
	if watchDocHidden() {
		return
	}
	ct, dur := vid.Get("currentTime").Float(), vid.Get("duration").Float()
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	nextCT, setCT := 0.0, false
	if finite(ct) && !r.scrubbing {
		if r.s.liteActive.Peek() {
			nextCT = math.Floor(ct)
		} else {
			nextCT = math.Round(ct*4) / 4
		}
		setCT = nextCT != r.s.curTime.Peek()
	}
	nextDur, setDur := 0.0, false
	nextBuf, setBuf := 0.0, false
	if finite(dur) && dur > 0 {
		nextDur = math.Round(dur*10) / 10
		setDur = nextDur != r.s.duration.Peek()
		if finite(ct) {
			ahead := bufferedAheadEnd(vid, ct)
			nextBuf = math.Round(math.Min(100, math.Max(0, ahead/dur*100)))
			setBuf = nextBuf != r.s.bufferedPct.Peek()
		}
	}
	if setCT || setDur || setBuf {
		r.batch(func() {
			if setDur {
				r.s.duration.Set(nextDur)
			}
			if setCT {
				r.s.setTime(nextCT)
			} else if setDur {
				r.s.syncOver()
			}
			if setBuf {
				r.s.bufferedPct.Set(nextBuf)
			}
		})
	}
	if now := perfNow(); now-r.lastFrameCheckAt >= 3000 {
		r.lastFrameCheckAt = now
		r.checkFrames(vid)
	}
}

// setBuffering shows a wait only once it lasts, and takes it away the moment it
// is over. The room hears of it only if it goes on: a seek always waits a little.
func (r *watchRuntime) setBuffering(on bool, kind string) {
	if on && r.playback.Playing && !r.held {
		if kind == "" {
			kind = "buffering"
		}
		waiting := r.mediaPendingKind != "" // since an earlier event
		if kind == "seeking" || r.mediaPendingKind == "" {
			r.mediaPendingKind = kind
		}
		if !watchIsOnline() {
			r.batch(func() {
				r.s.buffering.Set(true)
				r.s.bufferKind.Set("offline")
				r.s.bufferSlow.Set(false)
			})
			return
		}
		if r.s.buffering.Peek() {
			if cur := r.s.bufferKind.Peek(); cur != "recovering" && cur != "offline" {
				r.s.bufferKind.Set(r.mediaPendingKind)
			}
		} else if !waiting {
			r.spinTimer.after(watchStallMS)
			r.slowBufTimer.after(3500)
			r.bufferTimer.after(2500)
		}
		return
	}
	r.spinTimer.stop()
	r.slowBufTimer.stop()
	r.bufferTimer.stop()
	r.mediaPendingKind = ""
	if r.s.buffering.Peek() {
		r.batch(func() {
			r.s.buffering.Set(false)
			r.s.bufferSlow.Set(false)
			if cur := r.s.bufferKind.Peek(); cur == "buffering" || cur == "seeking" {
				r.s.bufferKind.Set("")
			}
		})
	}
	if r.bufferingSent {
		r.bufferingSent = false
		r.send(watch.RoomCommand{Type: "buffering", On: false}, true)
	}
}

// noteNetworkStall tracks repeated playback stalls in a 60s window and
// automatically engages Lite + Data Saver when the connection can't keep up.
func (r *watchRuntime) noteNetworkStall() {
	now := perfNow()
	kept := r.stallStamps[:0]
	for _, ts := range r.stallStamps {
		if now-ts < 60_000 {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	r.stallStamps = kept
	if len(kept) < 3 {
		return
	}
	if r.healthReported != "struggling" {
		r.healthReported = "struggling"
		r.send(watch.RoomCommand{Type: "health", Level: "struggling"}, true)
	}
	if r.s.litePref.Peek() == "auto" && !r.struggled {
		r.struggled = true
		r.applyLite("auto")
	}
}

func (r *watchRuntime) clearBufferingNow() {
	r.spinTimer.stop()
	r.slowBufTimer.stop()
	r.bufferTimer.stop()
	r.mediaPendingKind = ""
	r.batch(func() {
		r.s.buffering.Set(false)
		r.s.bufferKind.Set("")
		r.s.bufferSlow.Set(false)
	})
	if r.bufferingSent {
		r.bufferingSent = false
		r.send(watch.RoomCommand{Type: "buffering", On: false}, true)
	}
}

// checkFrames notices a device that can't keep up, tells the host, and turns
// lite mode on where that is left to us.
func (r *watchRuntime) checkFrames(vid js.Value) {
	if vid.Get("getVideoPlaybackQuality").Type() != js.TypeFunction || js.Global().Get("document").Get("hidden").Bool() {
		return
	}
	q := vid.Call("getVideoPlaybackQuality")
	dropped, total := q.Get("droppedVideoFrames").Int(), q.Get("totalVideoFrames").Int()
	if total-r.lastTotalFrame < 90 {
		return
	}
	ratio := float64(dropped-r.lastDropped) / float64(total-r.lastTotalFrame)
	r.lastDropped, r.lastTotalFrame = dropped, total
	switch {
	case ratio > 0.10 && r.healthReported != "struggling":
		r.healthReported = "struggling"
		r.send(watch.RoomCommand{Type: "health", Level: "struggling"}, true)
		if r.s.litePref.Peek() == "auto" && !r.struggled {
			r.struggled = true
			r.applyLite("auto")
		}
	case ratio < 0.02 && r.healthReported == "struggling":
		r.healthReported = "ok"
		r.send(watch.RoomCommand{Type: "health", Level: "ok"}, true)
	}
}

// ---------- HLS ----------

// attachHLS loads hls.js the first time a stream needs it.
func (r *watchRuntime) attachHLS(vid js.Value, src string) {
	start := func() {
		if r.disposed || isNil(r.videoEl) || !r.videoEl.Equal(vid) {
			return
		}
		lib := js.Global().Get("Hls")
		if isNil(lib) || !lib.Call("isSupported").Bool() {
			// iPhones play HLS by themselves.
			if vid.Call("canPlayType", "application/vnd.apple.mpegurl").String() != "" {
				vid.Set("src", src)
			} else {
				r.s.mediaErr.Set("media_failed")
			}
			return
		}
		cfg := map[string]any{
			"enableWorker":           true,
			"lowLatencyMode":         false,
			"capLevelToPlayerSize":   true,
			"startLevel":             -1,
			"abrEwmaDefaultEstimate": 1_500_000,
			"maxBufferLength":        24,
			"maxMaxBufferLength":     45,
			"backBufferLength":       15,
			"fragLoadingTimeOut":     20_000,
			"fragLoadingMaxRetry":    4,
			"fragLoadingRetryDelay":  800,
			"manifestLoadingTimeOut": 15_000,
			"levelLoadingTimeOut":    15_000,
			"maxStarvationDelay":     4,
			"maxLoadingDelay":        4,
			"nudgeMaxRetry":          6,
		}
		if r.s.liteActive.Peek() || (watchDownlinkMbps() > 0 && watchDownlinkMbps() < 2.5) {
			cfg["abrEwmaDefaultEstimate"] = 500_000
			cfg["maxBufferLength"], cfg["maxMaxBufferLength"], cfg["backBufferLength"] = 12, 20, 8
		}
		hls := lib.New(cfg)
		r.hlsInst = hls
		on := func(event string, fn func(data js.Value)) {
			f := js.FuncOf(func(_ js.Value, args []js.Value) any {
				if len(args) > 1 && !isNil(r.hlsInst) {
					fn(args[1])
				}
				return nil
			})
			name := lib.Get("Events").Get(event)
			hls.Call("on", name, f)
			r.mediaCleanups = append(r.mediaCleanups, func() {
				hls.Call("off", name, f)
				f.Release()
			})
		}
		on("MANIFEST_PARSED", func(js.Value) {
			levels := hls.Get("levels")
			out := make([]watchQualityLevel, 0, levels.Length())
			for i := range levels.Length() {
				label := strconv.Itoa(i + 1)
				if px := levels.Index(i).Get("height"); px.Type() == js.TypeNumber && px.Int() > 0 {
					label = strconv.Itoa(px.Int()) + "p"
				}
				out = append(out, watchQualityLevel{Index: i, Label: label})
			}
			r.s.qualityLevels.Set(out)
			r.applyQuality()
		})
		on("FRAG_LOADED", func(js.Value) {
			r.mediaNetRetries = 0
			r.stallStage = 0
			r.mediaRetryTimer.stop()
			if cur := r.s.bufferKind.Peek(); cur == "recovering" || cur == "offline" {
				r.s.bufferKind.Set("")
			}
		})
		on("ERROR", func(data js.Value) {
			if !data.Get("fatal").Truthy() {
				return
			}
			r.healthySince = 0
			switch data.Get("type").String() {
			case "networkError":
				// Step down to Data Saver automatically on repeated stalls when quality is Auto.
				if r.mediaNetRetries >= 1 && r.s.qualityMode.Peek() == "auto" && len(r.s.qualityLevels.Peek()) > 1 {
					r.saverByLite = true
					r.setQuality("saver")
				}
				r.scheduleMediaRetry(true)
			case "mediaError":
				switch r.mediaRecoverTries {
				case 0:
					r.mediaRecoverTries = 1
					hls.Call("recoverMediaError")
				case 1:
					r.mediaRecoverTries = 2
					hls.Call("swapAudioCodec")
					hls.Call("recoverMediaError")
				default:
					r.clearBufferingNow()
					r.s.mediaErr.Set("media_failed")
				}
			default:
				r.clearBufferingNow()
				r.s.mediaErr.Set("media_failed")
			}
		})
		hls.Call("loadSource", src)
		hls.Call("attachMedia", vid)
	}
	loadScriptOnce("/vendor/hls.min.js", "ec-hls-script", start, func() { r.scriptFailed(vid) })
}

func (r *watchRuntime) scriptFailed(vid js.Value) {
	if !r.disposed && !isNil(r.videoEl) && r.videoEl.Equal(vid) {
		r.s.mediaErr.Set("media_failed")
	}
}

// SetQuality is a person's choice; lite mode no longer decides.
func (r *watchRuntime) SetQuality(mode string) {
	r.saverByLite = false
	r.setQuality(mode)
}

func (r *watchRuntime) setQuality(mode string) {
	r.s.qualityMode.Set(mode)
	r.applyQuality()
}

func (r *watchRuntime) applyQuality() {
	if isNil(r.hlsInst) {
		return
	}
	levels := r.s.qualityLevels.Peek()
	limit, next := -1, -1
	switch mode := r.s.qualityMode.Peek(); mode {
	case "auto":
	case "saver": // the best that isn't above 480 lines
		limit = 0
		all := r.hlsInst.Get("levels")
		for i := range all.Length() {
			if px := all.Index(i).Get("height"); px.Type() == js.TypeNumber && px.Int() > 0 && px.Int() <= 480 {
				limit = i
			}
		}
	default:
		if i, err := strconv.Atoi(mode); err == nil && i >= 0 && i < len(levels) {
			next = i
		}
	}
	r.hlsInst.Set("autoLevelCapping", limit)
	r.hlsInst.Set("nextLevel", next)
}

// ---------- YouTube ----------

// mountYouTube loads YouTube's player the first time a room shows a video of
// theirs.
func (r *watchRuntime) mountYouTube(m *watch.MediaInfo) {
	win := js.Global()
	node := win.Get("document").Call("createElement", "div")
	r.hostEl.Call("replaceChildren", node)

	start := func() {
		if r.disposed || r.mountedMediaID != m.ID || r.mountedKind != "youtube" {
			return
		}
		event := func(fn func(js.Value)) js.Func {
			f := js.FuncOf(func(_ js.Value, args []js.Value) any {
				if !r.disposed && r.mountedMediaID == m.ID && len(args) > 0 {
					fn(args[0])
				}
				return nil
			})
			// YouTube may still call in while its frame is being removed.
			r.mediaCleanups = append(r.mediaCleanups, func() { watchAfter(3000, f.Release) })
			return f
		}
		vars := map[string]any{
			"autoplay": 0, "controls": 0, "disablekb": 1, "fs": 0, "iv_load_policy": 3, "playsinline": 1, "rel": 0,
			"origin": win.Get("location").Get("origin").String(),
		}
		events := map[string]any{
			"onReady": event(func(e js.Value) {
				yt := e.Get("target")
				r.ytInst, r.ytReady = yt, true
				yt.Call("setVolume", int(r.s.volume.Peek()*100))
				if r.s.muted.Peek() {
					yt.Call("mute")
				}
				if dur := yt.Call("getDuration").Float(); dur > 0 {
					r.s.duration.Set(dur)
					r.s.syncOver()
					if r.s.isHost(rx.Untracked()) && math.Abs(dur-m.Duration) >= 1 {
						r.send(watch.RoomCommand{Type: "syncDuration", MediaID: m.ID, Duration: dur}, true)
					}
				}
				r.scheduleSync(true)
			}),
			"onStateChange": event(func(e js.Value) {
				st := e.Get("data").Int()
				r.setBuffering(st == 3, "buffering")
				if st == 1 {
					r.ytAskedAt, r.playBlocked = 0, false
					r.s.needsTap.Set(false)
					if r.healthySince == 0 {
						r.healthySince = perfNow()
					}
				} else {
					r.healthySince = 0
				}
			}),
			"onAutoplayBlocked": event(func(js.Value) { r.youTubeBlocked() }),
			"onError": event(func(e js.Value) {
				r.clearBufferingNow()
				switch e.Get("data").Int() {
				case 101, 150, 153:
					r.s.mediaErr.Set("youtube_embed")
				case 2, 100:
					r.s.mediaErr.Set("youtube_gone")
				default:
					// Code 5 is the player giving up for a moment, often after a
					// seek. Cueing the video again usually brings it back; once.
					if r.mediaRecoverTries > 0 {
						r.s.mediaErr.Set("youtube_failed")
						return
					}
					r.mediaRecoverTries, r.ytAskedAt = 1, 0
					e.Get("target").Call("cueVideoById", m.YouTubeID, watch.PlaybackPosition(r.playback, r.serverNowMS(), r.s.duration.Peek()))
					r.scheduleSync(false)
				}
			}),
		}
		r.ytInst = win.Get("YT").Get("Player").New(node, map[string]any{"videoId": m.YouTubeID, "width": "100%", "height": "100%", "playerVars": vars, "events": events})
	}

	if yt := win.Get("YT"); !isNil(yt) && !isNil(yt.Get("Player")) {
		start()
		return
	}
	prev := win.Get("onYouTubeIframeAPIReady")
	var ready js.Func
	ready = js.FuncOf(func(js.Value, []js.Value) any {
		ready.Release()
		if prev.Type() == js.TypeFunction {
			prev.Invoke()
		}
		start()
		return nil
	})
	win.Set("onYouTubeIframeAPIReady", ready)
	loadScriptOnce("https://www.youtube.com/iframe_api", "ec-yt-api", func() {}, func() {
		if !r.disposed && r.mountedMediaID == m.ID {
			r.s.mediaErr.Set("youtube_blocked")
		}
	})
}

// youTubeBlocked starts without sound where the browser wants a press first,
// and asks for one if even that is refused.
func (r *watchRuntime) youTubeBlocked() {
	if !r.autoMuted && !r.s.muted.Peek() {
		r.autoMuted = true
		r.s.soundBlocked.Set(true)
		r.ytInst.Call("mute")
		r.ytInst.Call("playVideo")
		r.ytAskedAt = perfNow()
		return
	}
	r.playBlocked = true
	r.s.needsTap.Set(true)
}

// loadScriptOnce adds a script to the page the first time it is needed.
func loadScriptOnce(src, id string, onLoad, onFail func()) {
	doc := js.Global().Get("document")
	el := doc.Call("getElementById", id)
	if !isNil(el) && el.Get("dataset").Get("state").String() == "loaded" {
		onLoad()
		return
	}
	if isNil(el) {
		el = doc.Call("createElement", "script")
		el.Set("id", id)
		el.Set("src", src)
		el.Set("async", true)
		defer doc.Get("head").Call("appendChild", el)
	}
	var stopLoad, stopErr func()
	stopLoad = watchListen(el, "load", func(js.Value) {
		stopLoad()
		stopErr()
		el.Get("dataset").Set("state", "loaded")
		onLoad()
	})
	stopErr = watchListen(el, "error", func(js.Value) {
		stopLoad()
		stopErr()
		el.Call("remove") // so another try fetches it again
		onFail()
	})
}

// ---------- Keeping in step ----------

func (r *watchRuntime) scheduleSync(now bool) {
	if r.disposed || r.ended {
		return
	}
	if now {
		r.syncStep()
	}
	wait := 250
	switch {
	case !r.playback.Playing && watchDocHidden():
		wait = 2500
	case !r.playback.Playing:
		wait = 1000
	case r.settledTicks >= 6 && r.s.liteActive.Peek():
		wait = 1200
	case r.settledTicks >= 6:
		wait = 750
	}
	// A start announced for a moment from now is met exactly.
	if r.playback.Playing {
		if until := int(r.playback.AnchorAt - r.serverNowMS()); until > 10 && until < wait {
			wait = until
		}
	}
	r.syncTimer.after(wait)
}

func (r *watchRuntime) syncStep() {
	if !r.hasPlayback {
		return
	}
	if r.mountedKind == "youtube" {
		r.syncYouTube()
		return
	}
	vid := r.videoEl
	if isNil(vid) || vid.Get("readyState").Int() < 1 || vid.Get("seeking").Bool() {
		return
	}
	nowMS := r.serverNowMS()
	dur := r.s.duration.Peek()
	if d := vid.Get("duration").Float(); !math.IsNaN(d) && !math.IsInf(d, 0) && d > 0 && (dur <= 0 || d < dur) {
		dur = d
	}
	target := watch.PlaybackPosition(r.playback, nowMS, dur)
	shouldPlay := r.playback.Playing && nowMS >= r.playback.AnchorAt && (dur <= 0 || target < dur)
	drift := target - vid.Get("currentTime").Float()
	newRev := r.appliedRev != r.playback.Revision
	r.appliedRev = r.playback.Revision
	rate := func(v float64) {
		if vid.Get("playbackRate").Float() != v {
			vid.Set("playbackRate", v)
		}
	}

	if !shouldPlay || r.held {
		if !vid.Get("paused").Bool() {
			vid.Call("pause")
		}
		if !r.held && math.Abs(drift) > 0.15 {
			r.jump(vid, target, false)
		}
		r.nudging = false
		rate(1)
		r.settledTicks++
		return
	}

	now := perfNow()
	ct := vid.Get("currentTime").Float()
	ready := vid.Get("readyState").Int()
	off := math.Abs(drift)
	// Widen sync thresholds modestly on high-RTT / poor-routing links so clock
	// jitter never triggers pitch wobble or re-buffering jump loops.
	jitterPad := math.Min(0.45, math.Max(0, r.netRTT/2000))
	jumpLimit := 1.2 + jitterPad*2
	nudgeHi := 0.35 + jitterPad
	nudgeLo := 0.12 + jitterPad*0.3
	if off > jumpLimit || (newRev && off > 0.25+jitterPad*0.5) {
		// While buffering a seek, let the download finish instead of cancelling
		// it over and over on a slow connection. Keep extending as long as data
		// is still arriving ahead of the playhead.
		if !newRev && (ready < 3 || r.seekingActive) {
			if ahead := bufferedAheadEnd(vid, ct); ahead > r.lastSeekBufEnd+0.5 {
				r.lastSeekBufEnd = ahead
				r.lastJumpMS = now
			}
		}
		settling := !newRev && (ready < 3 || r.seekingActive) && now-r.lastJumpMS < 8000
		if !settling {
			r.jump(vid, target, true)
			r.nudging = false
			rate(1)
		}
	} else if ready >= 3 && now-r.lastJumpMS > 1500 {
		// A small gap is closed by playing a little faster or slower.
		if off > nudgeHi {
			r.nudging = true
		} else if off < nudgeLo {
			r.nudging = false
		}
		switch {
		case r.nudging && drift > 0:
			rate(1.03)
		case r.nudging:
			rate(0.97)
		default:
			rate(1)
		}
	}

	if vid.Get("paused").Bool() && !r.playBlocked && !r.playPending {
		r.play(vid)
	}

	// Stall watchdog: catch silent playback stalls where the browser says
	// playing yet currentTime stops moving (common on mobile network handoffs),
	// and guarantee the buffering overlay can never stick while frames advance.
	if !vid.Get("paused").Bool() && !r.playBlocked && r.s.mediaErr.Peek() == "" {
		if math.Abs(ct-r.lastProgTime) > 0.05 || r.lastProgAt == 0 {
			moved := r.lastProgAt > 0 && math.Abs(ct-r.lastProgTime) > 0.05
			r.lastProgTime, r.lastProgAt = ct, now
			r.stallStage = 0
			if moved && ready >= 3 && !vid.Get("seeking").Bool() && (r.mediaPendingKind != "" || r.s.buffering.Peek() || r.s.bufferKind.Peek() != "") {
				r.s.bufferKind.Set("")
				r.setBuffering(false, "")
			}
			if r.healthySince == 0 {
				r.healthySince = now
			} else if now-r.healthySince > 15_000 {
				r.mediaRecoverTries = 0
				r.mediaNetRetries = 0
			}
		} else if now-r.lastProgAt >= 6000 {
			r.healthySince = 0
			if !watchIsOnline() {
				r.s.bufferKind.Set("offline")
			} else {
				r.lastProgAt = now
				switch r.stallStage {
				case 0:
					r.stallStage = 1
					r.setBuffering(true, "buffering")
					if !isNil(r.hlsInst) {
						r.hlsInst.Call("startLoad")
					} else {
						nudge := ct + 0.05
						if dur > 0 && nudge < dur {
							vid.Set("currentTime", nudge)
						}
						r.play(vid)
					}
				case 1:
					r.stallStage = 2
					if !isNil(r.hlsInst) {
						if r.s.qualityMode.Peek() == "auto" && len(r.s.qualityLevels.Peek()) > 1 {
							r.saverByLite = true
							r.setQuality("saver")
						}
						r.hlsInst.Call("startLoad")
					} else {
						r.scheduleMediaRetry(true)
					}
				default:
					r.scheduleMediaRetry(true)
				}
			}
		}
	}

	if off < 0.18 {
		r.settledTicks++
	} else {
		r.settledTicks = 0
	}
}

// play starts the video, without sound if the browser insists, and asks for a
// press as the last resort.
func (r *watchRuntime) play(vid js.Value) {
	r.playPending = true
	if !js.Global().Get("document").Get("hidden").Bool() && (r.claimedByOtherAt == 0 || perfNow()-r.claimedByOtherAt > 2500) {
		r.claimTab()
	}
	current := func() bool { return !r.disposed && !isNil(r.videoEl) && r.videoEl.Equal(vid) }
	watchThen(vid.Call("play"), func(js.Value) {
		if current() {
			r.playPending = false
			r.s.needsTap.Set(false)
		}
	}, func(err js.Value) {
		if !current() {
			return
		}
		r.playPending = false
		if isNil(err) || err.Get("name").String() != "NotAllowedError" {
			return // stopped by a pause or a new source; the next step tries again
		}
		if vid.Get("muted").Bool() {
			r.playBlocked = true
			r.s.needsTap.Set(true)
			return
		}
		r.autoMuted, r.playPending = true, true
		vid.Set("muted", true)
		watchThen(vid.Call("play"), func(js.Value) {
			if current() {
				r.playPending = false
				r.s.soundBlocked.Set(true)
			}
		}, func(js.Value) {
			if current() {
				r.autoMuted, r.playPending, r.playBlocked = false, false, true
				vid.Set("muted", r.s.muted.Peek())
				r.s.needsTap.Set(true)
			}
		})
	})
}

// jump seeks, a little ahead when playing: by the time the picture is there,
// the others have moved on. How far is learned from the last ones inside the
// single seeked listener on the video element (no per-jump listener leak).
func (r *watchRuntime) jump(vid js.Value, to float64, playing bool) {
	issued := perfNow()
	r.lastJumpMS = issued
	r.seekingActive = true
	if !playing {
		r.jumpIssuedAt = 0
		r.lastSeekBufEnd = bufferedAheadEnd(vid, to)
		vid.Set("currentTime", to)
		return
	}
	dest := to + r.leadSec
	if dur := r.s.duration.Peek(); dur > 0 && dest > dur {
		dest = dur
	}
	r.jumpIssuedAt = issued
	r.lastSeekBufEnd = bufferedAheadEnd(vid, dest)
	vid.Set("currentTime", dest)
	r.setBuffering(true, "seeking")
}

func (r *watchRuntime) syncYouTube() {
	yt := r.ytInst
	// A player that failed would only be muted by asking it again and again.
	if !r.ytReady || isNil(yt) || r.s.mediaErr.Peek() != "" {
		return
	}
	nowMS := r.serverNowMS()
	dur := r.s.duration.Peek()
	target := watch.PlaybackPosition(r.playback, nowMS, dur)
	shouldPlay := r.playback.Playing && nowMS >= r.playback.AnchorAt && (dur <= 0 || target < dur)
	at, state := yt.Call("getCurrentTime").Float(), yt.Call("getPlayerState").Int()
	if r.playback.Playing && dur > 0 && target >= dur {
		at = dur // someone who joins after the end never played it up to there
	}
	if !math.IsNaN(at) && !r.scrubbing && !watchDocHidden() && (!r.s.idle.Peek() || int(at)%2 == 0) {
		r.s.setTime(math.Round(at*4) / 4)
	}
	if f := yt.Call("getVideoLoadedFraction"); f.Type() == js.TypeNumber {
		r.s.bufferedPct.Set(math.Round(f.Float() * 100))
	}
	drift := target - at
	newRev := r.appliedRev != r.playback.Revision
	r.appliedRev = r.playback.Revision
	seek := func(to float64) {
		r.lastJumpMS = perfNow()
		yt.Call("seekTo", to, true)
	}

	if !shouldPlay || r.held {
		r.ytAskedAt = 0
		if state == 1 {
			yt.Call("pauseVideo")
		}
		if !r.held && math.Abs(drift) > 0.35 && perfNow()-r.lastJumpMS > 1500 && state != -1 && state != 5 {
			seek(target)
		}
		return
	}
	if (math.Abs(drift) > 1.25 && perfNow()-r.lastJumpMS > 2000) || (newRev && math.Abs(drift) > 0.35) {
		seek(target + 0.25)
	}
	if state == 1 && r.healthySince > 0 && perfNow()-r.healthySince > 15_000 {
		r.mediaRecoverTries = 0
	}
	if state == 1 || state == 3 || r.playBlocked {
		return
	}
	switch {
	case r.ytAskedAt == 0:
		if !js.Global().Get("document").Get("hidden").Bool() && (r.claimedByOtherAt == 0 || perfNow()-r.claimedByOtherAt > 2500) {
			r.claimTab()
		}
		r.ytAskedAt = perfNow()
		yt.Call("playVideo")
	case perfNow()-r.ytAskedAt > 3000: // it says nothing when a browser refuses
		r.ytAskedAt = 0
		r.youTubeBlocked()
	}
}

// ---------- Subtitles ----------

// watchPickTrack is the track to show: the chosen one, or the one that fits the
// browser's language.
func (r *watchRuntime) pickTrack(m *watch.MediaInfo) int {
	i := r.s.subSettings.Peek().TrackIndex
	if len(m.Captions) == 0 || i == -1 {
		return -1
	}
	if i >= 0 && i < len(m.Captions) {
		return i
	}
	return watchAutoTrack(m.Captions, r.s.lang, js.Global().Get("navigator").Get("language").String())
}

func (r *watchRuntime) syncSubtitlesTrack(m *watch.MediaInfo) {
	if cur := r.s.subSettings.Peek(); settleTrack(cur, m.Captions) != cur {
		r.s.subSettings.Set(settleTrack(cur, m.Captions))
	}
	i := r.pickTrack(m)
	if i < 0 {
		r.cues, r.loadedCapKey = watch.CueList{}, ""
		r.setCue("")
		return
	}
	key := fmt.Sprintf("%s|%d|%s", m.ID, i, m.CaptionsVersion)
	if r.loadedCapKey == key {
		return
	}
	r.loadedCapKey = key
	u := r.roomURL(fmt.Sprintf("/media/%s/captions/%d?v=%s", url.PathEscape(m.ID), i, url.QueryEscape(m.CaptionsVersion)))
	fetchJSON(u, "GET", nil, func(status int, body string, err error) {
		if r.disposed || r.loadedCapKey != key {
			return
		}
		if err != nil || status != 200 {
			r.loadedCapKey = "" // the next state event tries again
			return
		}
		r.cues = watch.ParseVTT(body)
		r.rescheduleSubtitles()
	})
}

// rescheduleSubtitles shows the cue for now and sleeps until the next change.
func (r *watchRuntime) rescheduleSubtitles() {
	if r.disposed {
		return
	}
	r.subTimer.stop()
	sub := r.s.subSettings.Peek()
	if len(r.cues.Cues) == 0 || isNil(r.videoEl) || sub.TrackIndex == -1 {
		r.setCue("")
		return
	}
	at := r.videoEl.Get("currentTime").Float()
	timing := watch.SubtitleTiming{Delay: sub.Delay, Stay: sub.Stay, Stack: sub.Stack}
	var lines []string
	for _, c := range watch.VisibleCues(r.cues, at, timing) {
		lines = append(lines, watch.CueHTML(c.Text))
	}
	r.setCue(strings.Join(lines, "\n"))
	if r.videoEl.Get("paused").Bool() {
		return
	}
	if next := watch.SecondsUntilChange(r.cues, at, timing); !math.IsInf(next, 0) && !math.IsNaN(next) {
		r.subTimer.after(int(math.Max(40, math.Min(15_000, next*1000+15))))
	}
}

func (r *watchRuntime) setCue(markup string) {
	if markup != r.lastCueHTML {
		r.lastCueHTML = markup
		r.s.activeCueHTML.Set(markup)
	}
}

func (r *watchRuntime) UpdateSubSettings(next watchSubSettings) {
	next = cleanSubSettings(next)
	r.s.subSettings.Set(next)
	if raw, err := json.Marshal(next); err == nil {
		watchStore(watchSubStorageKey, string(raw))
	}
	if m := r.s.media.Peek(); m != nil {
		r.syncSubtitlesTrack(m)
	}
	r.rescheduleSubtitles()
}

// ---------- A person's own controls ----------

func (r *watchRuntime) CatchUp() {
	r.held, r.playBlocked, r.playPending, r.ytAskedAt = false, false, false, 0
	r.s.held.Set(false)
	r.s.needsTap.Set(false)
	r.claimTab()
	target := watch.PlaybackPosition(r.playback, r.serverNowMS(), r.s.duration.Peek())
	switch {
	case r.mountedKind == "youtube" && r.ytReady:
		r.ytInst.Call("seekTo", target+0.25, true)
		r.EnableSound()
		r.ytInst.Call("playVideo")
	case !isNil(r.videoEl):
		r.jump(r.videoEl, target, true)
		r.EnableSound()
		if r.playback.Playing {
			r.play(r.videoEl)
		}
	}
}

func (r *watchRuntime) HoldLocal() {
	r.held = true
	r.s.held.Set(true)
	if r.mountedKind == "youtube" && r.ytReady {
		r.ytInst.Call("pauseVideo")
	} else if !isNil(r.videoEl) {
		r.videoEl.Call("pause")
	}
}

// unlockSound uses a press to earn the right to play later: some phones allow
// it only from inside one.
func (r *watchRuntime) unlockSound() {
	r.playBlocked = false
	r.s.needsTap.Set(false)
	if vid := r.videoEl; !isNil(vid) && vid.Get("paused").Bool() && vid.Get("readyState").Int() > 0 {
		watchThen(vid.Call("play"), nil, nil)
		vid.Call("pause")
	}
}

func (r *watchRuntime) setMuted(on bool) {
	if r.mountedKind == "youtube" && r.ytReady {
		if on {
			r.ytInst.Call("mute")
		} else {
			r.ytInst.Call("unMute")
		}
	} else if !isNil(r.videoEl) {
		r.videoEl.Set("muted", on)
	}
}

// EnableSound undoes a mute that was the browser's idea.
func (r *watchRuntime) EnableSound() {
	was := r.autoMuted
	r.autoMuted = false
	r.s.soundBlocked.Set(false)
	if was {
		r.setMuted(r.s.muted.Peek())
	}
}

func (r *watchRuntime) ToggleMute() {
	next := !r.s.muted.Peek()
	if r.autoMuted {
		next = false
	}
	r.autoMuted = false
	r.s.soundBlocked.Set(false)
	r.s.muted.Set(next)
	if !next && r.s.volume.Peek() < 0.05 {
		r.SetVolume(0.5)
		return
	}
	r.setMuted(next)
	r.keepSound()
}

// keepSound remembers the volume for the next room. A mute that was the
// browser's idea never gets here.
func (r *watchRuntime) keepSound() {
	if raw, err := json.Marshal(watchSound{Volume: r.s.volume.Peek(), Muted: r.s.muted.Peek()}); err == nil {
		watchStore(watchSoundStorageKey, string(raw))
	}
}

func (r *watchRuntime) SetVolume(v float64) {
	v = math.Min(1, math.Max(0, v))
	muted := v < 0.005
	r.autoMuted = false
	r.s.soundBlocked.Set(false)
	r.s.volume.Set(v)
	r.s.muted.Set(muted)
	if r.mountedKind == "youtube" && r.ytReady {
		r.ytInst.Call("setVolume", int(v*100))
	} else if !isNil(r.videoEl) {
		r.videoEl.Set("volume", v)
	}
	r.setMuted(muted)
	r.keepSound()
}

// Scrub follows a finger on the timeline without moving the room yet.
func (r *watchRuntime) Scrub(sec float64) {
	r.scrubbing = true
	r.s.setTime(sec)
	r.scrubTimer.after(4000)
	r.Poke()
}

func (r *watchRuntime) SeekTo(sec float64) {
	r.seekTimer.stop()
	// Hold the thumb where it was left until the room has moved too.
	r.scrubbing = true
	r.scrubTimer.after(600)
	r.s.setTime(sec)
	r.SendCommand(watch.RoomCommand{Type: "seek", Position: sec})
}

// SeekBy moves the video by some seconds. Presses in a row add up and move the
// room once, not once each.
func (r *watchRuntime) SeekBy(by float64) {
	dur := r.s.duration.Peek()
	if dur <= 0 || !r.s.canControlPlaySeek(rx.Untracked()) {
		return
	}
	run := r.s.skip.Peek().add(r.s.curTime.Peek(), by, dur, r.s.skipOn.Peek())
	r.seekGoal = run.To
	r.Scrub(r.seekGoal)
	r.batch(func() {
		r.s.skip.Set(run)
		r.s.skipOn.Set(run.seconds() != 0) // at either end there is nowhere to go
	})
	r.skipTimer.after(900)
	r.seekTimer.after(350)
}
