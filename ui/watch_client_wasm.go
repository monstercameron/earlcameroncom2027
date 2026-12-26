//go:build js && wasm

package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

const (
	watchSubStorageKey     = "ec-watch-subtitles"
	watchPerfStorageKey    = "ec-watch-perf"
	watchLeadStorageKey    = "ec-watch-lead"
	watchNameStorageKey    = "ec-watch-name"
	watchChimeStorageKey   = "ec-watch-chime"
	watchOverlayStorageKey = "ec-watch-overlays"
	watchPanelStorageKey   = "ec-watch-panel"
	watchTabChannelName    = "ec-watch-playback-tab"
)

// Where the room changes shape. The style sheet has the same two conditions.
const (
	watchWideQuery  = "(min-width: 921px)"
	watchShortQuery = "(orientation: landscape) and (max-height: 540px)"
)

// watchRuntime is the browser's half of a room: the player, the live
// connection, the clock and the subtitles.
type watchRuntime struct {
	s        *watchRoomState
	ctx      context.Context
	started  bool
	disposed bool
	ended    bool // kicked, left or closed: don't reconnect

	hostEl  js.Value
	videoEl js.Value
	hlsInst js.Value
	ytInst  js.Value
	ytReady bool

	mountedMediaID    string
	mountedMediaVer   string
	mountedKind       string
	mediaCleanups     []func() // released with the video they belong to
	mediaRecoverTries int
	mediaNetRetries   int
	mediaPendingKind  string
	seekingActive     bool
	jumpIssuedAt      float64
	lastSeekBufEnd    float64
	lastProgTime      float64
	lastProgAt        float64
	healthySince      float64
	stallStage        int

	playback         watch.Playback
	hasPlayback      bool
	clockOffset      float64 // server time minus performance.now()
	hasClock         bool
	netRTT           float64 // smoothed network RTT (ms) for adaptive sync deadband
	leadSec          float64
	lastJumpMS   float64
	appliedRev   int64
	nudging      bool
	held         bool
	autoMuted    bool
	playPending  bool
	playBlocked  bool
	ytAskedAt    float64
	settledTicks int
	scrubbing    bool
	lastMsgID        int64
	lastEventID      int64
	tabID            string
	claimedByOtherAt float64

	cues         watch.CueList
	loadedCapKey string
	lastCueHTML  string

	// One of each for the room's whole life; they are set again, not made again.
	subTimer        *watchTimer
	syncTimer       *watchTimer
	spinTimer       *watchTimer
	slowBufTimer    *watchTimer
	clearBufTimer   *watchTimer
	bufferTimer     *watchTimer
	idleTimer       *watchTimer
	retryTimer      *watchTimer
	connectTimer    *watchTimer
	mediaRetryTimer *watchTimer
	scrubTimer      *watchTimer
	errTimer        *watchTimer

	bufferingSent  bool
	healthReported string
	struggled      bool
	stallStamps    []float64 // recent buffering stall timestamps (for auto-lite on poor links)
	saverByLite    bool
	lastDropped      int
	lastTotalFrame   int
	lastFrameCheckAt float64

	conn           *watchConn
	sseLastByte    float64
	sseFailures    int
	disconnectedAt float64
	hiddenAt       float64
	stopWaiting    func()
	bc          js.Value
	audio       js.Value
	cleanups    []func()

	pseudoFS     bool
	shortScreen  bool
	shapeWidth   int // the width shortScreen was found at
	viewWidth    int
	viewTallest  float64 // the most height seen at that width
	lastPoke     float64
	typingSentAt float64
	typingOn     bool
	typingTimers map[string]*watchTimer
	floatCounter int

	uploadFiles  map[string]js.Value
	uploadXHR    js.Value
	uploadID     string
	uploadCount  int
	uploadActive bool
}

func newWatchRuntime(s *watchRoomState) *watchRuntime {
	r := &watchRuntime{
		s:            s,
		ctx:          context.Background(),
		leadSec:      readSavedLead(),
		tabID:        fmt.Sprintf("%d-%d", js.Global().Get("Date").Call("now").Int(), int(js.Global().Get("Math").Call("random").Float()*1e9)),
		typingTimers: map[string]*watchTimer{},
		uploadFiles:  map[string]js.Value{},
	}
	r.subTimer = newWatchTimer(r.rescheduleSubtitles)
	r.syncTimer = newWatchTimer(func() { r.scheduleSync(true) })
	r.spinTimer = newWatchTimer(func() {
		if r.disposed || r.s.mediaErr.Peek() != "" {
			return
		}
		kind := r.mediaPendingKind
		if kind == "" {
			kind = "buffering"
		}
		r.batch(func() {
			r.s.buffering.Set(true)
			if cur := r.s.bufferKind.Peek(); cur != "recovering" && cur != "offline" {
				r.s.bufferKind.Set(kind)
			}
		})
	})
	r.slowBufTimer = newWatchTimer(func() {
		if !r.disposed && r.s.buffering.Peek() {
			r.s.bufferSlow.Set(true)
		}
	})
	r.clearBufTimer = newWatchTimer(func() {
		if r.disposed {
			return
		}
		r.batch(func() {
			r.s.buffering.Set(false)
			r.s.bufferSlow.Set(false)
			if cur := r.s.bufferKind.Peek(); cur == "buffering" || cur == "seeking" {
				r.s.bufferKind.Set("")
			}
		})
	})
	r.bufferTimer = newWatchTimer(func() {
		if !r.disposed && !r.bufferingSent && r.s.connected.Peek() {
			r.bufferingSent = true
			r.send(watch.RoomCommand{Type: "buffering", On: true}, true)
		}
	})
	r.idleTimer = newWatchTimer(r.rest)
	r.retryTimer = newWatchTimer(r.connect)
	r.connectTimer = newWatchTimer(func() {
		if r.conn != nil && !r.s.connected.Peek() {
			c := r.conn
			c.abort()
			r.lost(c)
		}
	})
	r.mediaRetryTimer = newWatchTimer(r.runMediaRetry)
	r.scrubTimer = newWatchTimer(func() { r.scrubbing = false })
	r.errTimer = newWatchTimer(func() { r.s.roomErr.Set("") })
	r.loadPrefs()
	return r
}

// ---------- Browser glue ----------

func isNil(v js.Value) bool { return v.IsUndefined() || v.IsNull() }

// watchTimer is a timeout with one JavaScript callback for its whole life. A
// new callback for each tick would never be freed: over a film that is tens of
// thousands of them.
type watchTimer struct {
	id js.Value
	fn js.Func
}

func newWatchTimer(run func()) *watchTimer {
	t := &watchTimer{}
	t.fn = js.FuncOf(func(js.Value, []js.Value) any {
		t.id = js.Undefined()
		run()
		return nil
	})
	return t
}

func (t *watchTimer) after(ms int) {
	t.stop()
	t.id = js.Global().Call("setTimeout", t.fn, ms)
}

func (t *watchTimer) stop() {
	if !isNil(t.id) {
		js.Global().Call("clearTimeout", t.id)
		t.id = js.Undefined()
	}
}

func (t *watchTimer) release() {
	t.stop()
	t.fn.Release()
}

// watchAfter runs fn once and frees its callback.
func watchAfter(ms int, fn func()) {
	var f js.Func
	f = js.FuncOf(func(js.Value, []js.Value) any {
		f.Release()
		fn()
		return nil
	})
	js.Global().Call("setTimeout", f, ms)
}

// watchThen follows a promise and frees both callbacks once it settles.
func watchThen(p js.Value, ok, failed func(js.Value)) {
	if isNil(p) || p.Get("then").Type() != js.TypeFunction { // older browsers return nothing
		if ok != nil {
			ok(js.Undefined())
		}
		return
	}
	var okF, errF js.Func
	settle := func(fn func(js.Value)) func(js.Value, []js.Value) any {
		return func(_ js.Value, args []js.Value) any {
			okF.Release()
			errF.Release()
			v := js.Undefined()
			if len(args) > 0 {
				v = args[0]
			}
			if fn != nil {
				fn(v)
			}
			return nil
		}
	}
	okF, errF = js.FuncOf(settle(ok)), js.FuncOf(settle(failed))
	p.Call("then", okF, errF)
}

// watchListen adds a listener and returns what removes it.
func watchListen(target js.Value, event string, fn func(js.Value)) func() {
	f := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			fn(args[0])
		} else {
			fn(js.Undefined())
		}
		return nil
	})
	target.Call("addEventListener", event, f)
	return func() {
		target.Call("removeEventListener", event, f)
		f.Release()
	}
}

func (r *watchRuntime) listen(target js.Value, event string, fn func(js.Value)) {
	if !isNil(target) {
		r.cleanups = append(r.cleanups, watchListen(target, event, fn))
	}
}

// batch makes one pass over the page of several changes.
func (r *watchRuntime) batch(fn func()) { rx.Batch(r.ctx, fn) }

func watchStored(key string) string {
	ls := js.Global().Get("localStorage")
	if isNil(ls) {
		return ""
	}
	if raw := ls.Call("getItem", key); raw.Type() == js.TypeString {
		return raw.String()
	}
	return ""
}

func watchStore(key, value string) {
	defer func() { _ = recover() }() // a full or blocked storage throws
	if ls := js.Global().Get("localStorage"); !isNil(ls) {
		ls.Call("setItem", key, value)
	}
}

func perfNow() float64 { return js.Global().Get("performance").Call("now").Float() }

// ---------- Preferences ----------

func (r *watchRuntime) loadPrefs() {
	if raw := watchStored(watchSubStorageKey); raw != "" {
		sub := defaultWatchSubSettings()
		if json.Unmarshal([]byte(raw), &sub) == nil {
			r.s.subSettings.Set(cleanSubSettings(sub))
		}
	}
	r.s.soundChime.Set(watchStored(watchChimeStorageKey) != "off")
	r.s.hideOverlays.Set(watchStored(watchOverlayStorageKey) == "off")
	r.s.panelOpen.Set(watchStored(watchPanelStorageKey) != "closed")
	pref := watchStored(watchPerfStorageKey)
	if pref != "lite" && pref != "full" {
		pref = "auto"
	}
	r.applyLite(pref)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (r *watchRuntime) SetChime(on bool) {
	r.s.soundChime.Set(on)
	watchStore(watchChimeStorageKey, onOff(on))
	if on {
		r.playChime()
	}
}

func (r *watchRuntime) SetOverlays(on bool) {
	r.batch(func() {
		r.s.hideOverlays.Set(!on)
		if !on {
			r.s.floats.Clear()
			r.s.bubbles.Clear()
		}
	})
	watchStore(watchOverlayStorageKey, onOff(on))
}

func (r *watchRuntime) SetPanel(open bool) {
	r.s.panelOpen.Set(open)
	if open {
		watchStore(watchPanelStorageKey, "open")
	} else {
		watchStore(watchPanelStorageKey, "closed")
	}
}

// weakDevice guesses at a phone or connection that needs the lite mode.
func weakDevice() bool {
	nav := js.Global().Get("navigator")
	if isNil(nav) {
		return false
	}
	if conn := nav.Get("connection"); !isNil(conn) {
		if conn.Get("saveData").Truthy() {
			return true
		}
		if et := conn.Get("effectiveType"); et.Type() == js.TypeString && et.String() != "4g" {
			return true
		}
		if dl := conn.Get("downlink"); dl.Type() == js.TypeNumber && dl.Float() > 0 && dl.Float() < 2.5 {
			return true
		}
	}
	if mem := nav.Get("deviceMemory"); mem.Type() == js.TypeNumber && mem.Float() <= 3 {
		return true
	}
	cores := nav.Get("hardwareConcurrency")
	return watchMatches("(pointer: coarse)") && cores.Type() == js.TypeNumber && cores.Float() <= 4
}

func watchMatches(query string) bool {
	return js.Global().Call("matchMedia", query).Get("matches").Truthy()
}

func (r *watchRuntime) applyLite(pref string) {
	active := pref == "lite" || pref == "auto" && (r.struggled || weakDevice())
	r.s.litePref.Set(pref)
	r.s.liteActive.Set(active)
	root := js.Global().Get("document").Get("documentElement")
	if active {
		root.Call("setAttribute", "data-perf", "lite")
	} else {
		root.Call("removeAttribute", "data-perf")
	}
	// Lite brings Data Saver with it, unless someone chose a quality, and takes
	// it away again.
	switch {
	case active && r.s.qualityMode.Peek() == "auto":
		r.saverByLite = true
		r.setQuality("saver")
	case !active && r.saverByLite:
		r.saverByLite = false
		r.setQuality("auto")
	}
}

func (r *watchRuntime) SetLitePref(pref string) {
	watchStore(watchPerfStorageKey, pref)
	r.struggled = false
	r.applyLite(pref)
}

// ---------- Life of the room ----------

// Start wires the room to the page. It runs once.
func (r *watchRuntime) Start(ctx context.Context) {
	if r.started || r.disposed {
		return
	}
	r.started = true
	r.ctx = ctx
	win := js.Global()
	doc := win.Get("document")

	r.trackViewport(win, doc)

	r.listen(doc, "fullscreenchange", func(js.Value) {
		r.s.fullscreen.Set(!isNil(doc.Get("fullscreenElement")))
		r.updateShape()
	})
	r.listen(doc, "keydown", r.shortcut)

	// Two tabs of one room would play the sound twice, a moment apart.
	if ctor := win.Get("BroadcastChannel"); !isNil(ctor) {
		r.bc = ctor.New(watchTabChannelName)
		r.listen(r.bc, "message", func(e js.Value) {
			d := e.Get("data")
			if !isNil(d) && d.Get("type").String() == "claim" && d.Get("roomId").String() == r.s.roomCode && d.Get("tabId").String() != r.tabID {
				r.claimedByOtherAt = perfNow()
				r.HoldLocal()
			}
		})
	}

	r.s.offline.Set(!watchIsOnline())
	r.calibrateClock(4)
	r.every(60_000, func() {
		if watchIsOnline() && !doc.Get("hidden").Bool() {
			r.calibrateClock(1)
		}
	})

	// A stream can die without a word: a sleeping phone, a changed network.
	stale := func(ms float64) bool { return r.s.joined.Peek() && perfNow()-r.sseLastByte > ms }
	r.every(5000, func() {
		if watchIsOnline() && stale(35_000) {
			r.reconnect()
		}
	})
	r.listen(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			r.hiddenAt = perfNow()
			return
		}
		awayMS := 0.0
		if r.hiddenAt > 0 {
			awayMS = perfNow() - r.hiddenAt
			r.hiddenAt = 0
		}
		if !watchIsOnline() {
			r.handleOffline()
			return
		}
		if stale(17_000) {
			r.reconnect()
			return
		}
		// Even if SSE survived backgrounding, mobile browsers throttle timers
		// and pause video while hidden: resync and nudge the clock immediately.
		if r.s.joined.Peek() {
			if awayMS > 15_000 {
				r.calibrateClock(1)
			}
			r.scheduleSync(true)
		}
	})
	r.listen(win, "offline", func(js.Value) {
		r.handleOffline()
	})
	r.listen(win, "online", func(js.Value) {
		r.handleOnline()
	})
	if nav := win.Get("navigator"); !isNil(nav) {
		if conn := nav.Get("connection"); !isNil(conn) && conn.Get("addEventListener").Type() == js.TypeFunction {
			r.listen(conn, "change", func(js.Value) {
				if r.s.litePref.Peek() == "auto" {
					r.applyLite("auto")
				}
			})
		}
	}

	// Someone who hasn't joined goes to the door without first being refused the
	// room, which the browser would log as an error.
	watchFetchStatus(func(st watch.LobbyStatus, err error) {
		if r.disposed {
			return
		}
		mine := slices.ContainsFunc(st.Rooms, func(o watch.OwnedRoom) bool { return o.ID == r.s.roomCode && o.Member })
		if err != nil || mine { // the lock is for newcomers
			r.connect()
			return
		}
		r.s.loaded.Set(true)
		r.atDoor(st)
	})
}

func (r *watchRuntime) every(ms int, fn func()) {
	f := js.FuncOf(func(js.Value, []js.Value) any { fn(); return nil })
	id := js.Global().Call("setInterval", f, ms)
	r.cleanups = append(r.cleanups, func() {
		js.Global().Call("clearInterval", id)
		f.Release()
	})
}

func (r *watchRuntime) Destroy() {
	if r.disposed {
		return
	}
	r.disposed = true
	if r.conn != nil {
		r.conn.abort()
		r.conn = nil
	}
	if r.stopWaiting != nil {
		r.stopWaiting()
		r.stopWaiting = nil
	}
	r.teardownPlayer()
	if !isNil(r.uploadXHR) {
		r.uploadXHR.Call("abort")
	}
	for _, c := range r.cleanups {
		c()
	}
	r.cleanups = nil
	for _, t := range r.typingTimers {
		t.release()
	}
	for _, t := range []*watchTimer{r.subTimer, r.syncTimer, r.spinTimer, r.slowBufTimer, r.clearBufTimer, r.bufferTimer, r.idleTimer, r.retryTimer, r.connectTimer, r.mediaRetryTimer, r.scrubTimer, r.errTimer} {
		t.release()
	}
	if !isNil(r.bc) {
		r.bc.Call("close")
	}
	if !isNil(r.audio) {
		r.audio.Call("close")
	}
	doc := js.Global().Get("document")
	if !isNil(doc.Get("fullscreenElement")) {
		doc.Call("exitFullscreen")
	}
	style := doc.Get("documentElement").Get("style")
	style.Call("removeProperty", "--watch-vvh")
	style.Call("removeProperty", "--watch-vvtop")
	doc.Get("documentElement").Call("removeAttribute", "data-perf")
}

func (r *watchRuntime) claimTab() {
	if !isNil(r.bc) {
		r.bc.Call("postMessage", map[string]any{"type": "claim", "roomId": r.s.roomCode, "tabId": r.tabID})
	}
}

// ---------- The room's shape ----------

// trackViewport follows the part of the screen the on-screen keyboard leaves
// free. The room is fixed to it, so typing neither scrolls nor resizes the page.
func (r *watchRuntime) trackViewport(win, doc js.Value) {
	style := doc.Get("documentElement").Get("style")
	vv := win.Get("visualViewport")
	lastH, lastTop := -1, -1
	update := func(js.Value) {
		if isNil(vv) || vv.Get("scale").Float() > 1.05 { // zoomed in: leave it be
			return
		}
		height, top := vv.Get("height").Float(), vv.Get("offsetTop").Float()
		if height < 120 {
			return
		}
		rh, rt := int(math.Round(height)), int(math.Round(top))
		if rh != lastH {
			lastH = rh
			style.Call("setProperty", "--watch-vvh", strconv.Itoa(rh)+"px")
		}
		if rt != lastTop {
			lastTop = rt
			style.Call("setProperty", "--watch-vvtop", strconv.Itoa(rt)+"px")
		}
		// Most browsers lay the keyboard over the page; Firefox on Android shrinks
		// the page itself, which shows only against how tall it was before.
		w, inner := win.Get("innerWidth").Int(), win.Get("innerHeight").Float()
		if w != r.viewWidth {
			r.viewWidth, r.viewTallest = w, 0
		}
		r.viewTallest = math.Max(r.viewTallest, inner)
		kb := watchMatches("(pointer: coarse)") && (inner-height > 120 || (watchEditing() && r.viewTallest-inner > 120))
		if kb != r.s.keyboard.Peek() {
			r.s.keyboard.Set(kb)
		}
	}
	update(js.Undefined())
	r.listen(vv, "resize", update)
	r.listen(vv, "scroll", update)
	for _, q := range []string{watchWideQuery, watchShortQuery} {
		r.listen(win.Call("matchMedia", q), "change", func(js.Value) { r.updateShape() })
	}
	r.updateShape()
}

// watchEditing says whether the cursor is in a field.
func watchEditing() bool {
	el := js.Global().Get("document").Get("activeElement")
	return !isNil(el) && (el.Get("tagName").String() == "INPUT" || el.Get("tagName").String() == "TEXTAREA")
}

func (r *watchRuntime) updateShape() {
	// A page shrunk by the keyboard can be wider than it is high without anyone
	// having turned the phone. Only a turn changes the width.
	if w := js.Global().Get("innerWidth").Int(); w != r.shapeWidth || !watchEditing() {
		r.shapeWidth, r.shortScreen = w, watchMatches(watchShortQuery)
	}
	full := r.s.fullscreen.Peek() || r.pseudoFS
	r.batch(func() {
		r.s.wide.Set(watchMatches(watchWideQuery))
		was := r.s.immersive.Peek()
		now := full || r.shortScreen
		r.s.immersive.Set(now)
		if now && !was {
			r.s.sideOpen.Set(false)
		}
		if !now {
			r.s.idle.Set(false)
			if r.s.panelShown(rx.Untracked()) && r.s.tab.Peek() == "chat" {
				r.s.unread.Set(0)
			}
		}
	})
	r.Poke()
}

// Poke brings the controls over the video back, and lets them rest again after
// a while.
func (r *watchRuntime) Poke() {
	if r.disposed || !r.s.immersive.Peek() {
		return
	}
	now := perfNow()
	if !r.s.idle.Peek() && now-r.lastPoke < 400 {
		return
	}
	r.lastPoke = now
	r.s.idle.Set(false)
	r.idleTimer.after(3500)
}

// TapStage shows the controls, or hides them if they are already there.
func (r *watchRuntime) TapStage() {
	if !r.s.immersive.Peek() {
		return
	}
	if r.s.idle.Peek() {
		r.Poke()
		return
	}
	if perfNow()-r.lastPoke > 400 {
		r.rest()
	}
}

func (r *watchRuntime) rest() {
	if !r.s.immersive.Peek() {
		return
	}
	// Controls that hold the focus, an open settings box or a paused video keep
	// them on screen.
	active := js.Global().Get("document").Get("activeElement")
	busy := !isNil(active) && !isNil(active.Call("closest", `[data-ec="watch-deck"], [data-ec="watch-settings"]`)) && active.Call("matches", ":focus-visible").Bool()
	if busy || r.s.settings.Peek() || !r.s.playing.Peek() || r.s.held.Peek() {
		r.idleTimer.after(3500)
		return
	}
	r.s.idle.Set(true)
}

// ToggleFullscreen fills the screen with the room, chat and all. iPhones let
// only a bare video do that, so there the room covers the page instead.
func (r *watchRuntime) ToggleFullscreen() {
	doc := js.Global().Get("document")
	if !isNil(doc.Get("fullscreenElement")) {
		doc.Call("exitFullscreen")
		return
	}
	if r.pseudoFS {
		r.setPseudoFS(false)
		return
	}
	root := doc.Get("documentElement")
	if root.Get("requestFullscreen").Type() != js.TypeFunction {
		r.setPseudoFS(true)
		return
	}
	watchThen(root.Call("requestFullscreen"), nil, func(js.Value) { r.setPseudoFS(true) })
}

func (r *watchRuntime) setPseudoFS(on bool) {
	if r.disposed {
		return
	}
	r.pseudoFS = on
	r.s.fullscreen.Set(on)
	r.updateShape()
}

// shortcut handles the keys a video player usually has.
func (r *watchRuntime) shortcut(e js.Value) {
	if e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool() || e.Get("altKey").Bool() || e.Get("defaultPrevented").Bool() || !r.s.inTheater(rx.Untracked()) {
		return
	}
	if t := e.Get("target"); !isNil(t) && t.Get("closest").Type() == js.TypeFunction &&
		!isNil(t.Call("closest", `input, textarea, select, button, a, [contenteditable], [role="dialog"], [role="radio"], [role="tab"]`)) {
		if key := e.Get("key").String(); key != "Escape" {
			return
		}
	}
	switch strings.ToLower(e.Get("key").String()) {
	case " ", "k":
		e.Call("preventDefault")
		r.PressPlay()
	case "f":
		r.ToggleFullscreen()
	case "m":
		r.ToggleMute()
	case "escape":
		if r.pseudoFS {
			r.setPseudoFS(false)
		}
	default:
		return
	}
	r.Poke()
}

// ---------- Clock ----------

// calibrateClock measures the server's clock, trusting the quickest answers
// most: they had the least time to go wrong.
func (r *watchRuntime) calibrateClock(samples int) {
	type sample struct{ rtt, offset float64 }
	var got []sample
	var step func(int)
	step = func(left int) {
		if r.disposed {
			return
		}
		if left > 0 {
			sent := perfNow()
			fetchJSONTimeout("/watch/api/time", "GET", nil, 5000, func(_ int, body string, err error) {
				back := perfNow()
				var out struct {
					ServerTime int64 `json:"serverTime"`
				}
				if err == nil && json.Unmarshal([]byte(body), &out) == nil && out.ServerTime > 0 {
					rtt := back - sent
					// Reject congested/queued pings once we already have a clock offset
					// so a Range download spike can never poison playback sync.
					if !r.hasClock || rtt < 1500 {
						got = append(got, sample{rtt, float64(out.ServerTime) - (sent+back)/2})
					}
				}
				step(left - 1)
			})
			return
		}
		if len(got) == 0 {
			return
		}
		sort.Slice(got, func(i, j int) bool { return got[i].rtt < got[j].rtt })
		best := got[:(len(got)+1)/2]
		sort.Slice(best, func(i, j int) bool { return best[i].offset < best[j].offset })
		chosen := best[len(best)/2]
		if r.netRTT == 0 {
			r.netRTT = chosen.rtt
		} else {
			r.netRTT = r.netRTT*0.7 + chosen.rtt*0.3
		}
		if r.hasClock && math.Abs(chosen.offset-r.clockOffset) > 500 && chosen.rtt > 250 {
			return
		}
		r.nudgeClock(chosen.offset, 0.2)
	}
	step(samples)
}

func (r *watchRuntime) nudgeClock(offset, weight float64) {
	if !r.hasClock {
		r.clockOffset, r.hasClock = offset, true
		return
	}
	r.clockOffset = r.clockOffset*(1-weight) + offset*weight
}

func (r *watchRuntime) serverNowMS() int64 {
	if !r.hasClock {
		return int64(js.Global().Get("Date").Call("now").Float())
	}
	return int64(math.Round(perfNow() + r.clockOffset))
}

// ---------- The live connection ----------

// watchConn is one attempt at the room's event stream. Only the newest counts;
// what an older one still says is ignored.
type watchConn struct {
	ctrl    js.Value
	reader  js.Value
	decoder js.Value
	onChunk js.Func
	onFail  js.Func
	buf     string
	sentAt  float64
	first   bool
}

func (c *watchConn) abort() { c.ctrl.Call("abort") }

// ReconnectNow lets a viewer manually wake a waiting backoff immediately.
func (r *watchRuntime) ReconnectNow() {
	if r.disposed || r.ended {
		return
	}
	r.s.offline.Set(!watchIsOnline())
	r.sseFailures = 0
	r.connect()
	if r.s.media.Peek() != nil && (r.s.mediaErr.Peek() != "" || r.s.bufferKind.Peek() == "recovering" || r.s.bufferKind.Peek() == "offline") {
		r.recoverMediaNow()
	}
}

func (r *watchRuntime) handleOffline() {
	if r.disposed || r.ended {
		return
	}
	if r.disconnectedAt == 0 {
		r.disconnectedAt = perfNow()
	}
	r.retryTimer.stop()
	r.connectTimer.stop()
	r.mediaRetryTimer.stop()
	if r.conn != nil {
		r.conn.abort()
		r.conn = nil
	}
	r.batch(func() {
		r.s.offline.Set(true)
		r.s.connected.Set(false)
		r.s.reconnecting.Set(false)
		if r.s.media.Peek() != nil && r.s.mediaErr.Peek() == "" && (r.s.buffering.Peek() || r.s.bufferKind.Peek() == "recovering") {
			r.s.bufferKind.Set("offline")
		}
	})
}

func (r *watchRuntime) handleOnline() {
	if r.disposed || r.ended {
		return
	}
	r.s.offline.Set(false)
	if r.s.joined.Peek() {
		r.reconnect()
		r.calibrateClock(3)
	} else {
		r.checkDoor()
	}
	r.recoverMediaNow()
}

// reconnect drops the stream there is and opens another at once.
func (r *watchRuntime) reconnect() {
	r.sseFailures = 0
	r.connect()
}

func (r *watchRuntime) connect() {
	if r.disposed || r.ended {
		return
	}
	r.retryTimer.stop()
	r.connectTimer.stop()
	if !watchIsOnline() {
		r.handleOffline()
		return
	}
	if r.conn != nil {
		r.conn.abort()
	}
	win := js.Global()
	c := &watchConn{ctrl: win.Get("AbortController").New(), sentAt: perfNow(), first: true}
	r.conn = c
	r.sseLastByte = c.sentAt
	r.s.offline.Set(false)
	// Abort a hung fetch if response headers don't arrive within 10s.
	r.connectTimer.after(10_000)

	endpoint := "/watch/api/rooms/" + url.PathEscape(r.s.roomCode) + "/events"
	if r.lastMsgID > 0 {
		endpoint += "?since=" + strconv.FormatInt(r.lastMsgID, 10)
	}
	headers := map[string]any{"Accept": "text/event-stream"}
	if r.lastEventID > 0 {
		headers["Last-Event-ID"] = strconv.FormatInt(r.lastEventID, 10)
	}
	watchThen(win.Call("fetch", endpoint, map[string]any{
		"cache": "no-store", "credentials": "same-origin", "signal": c.ctrl.Get("signal"), "headers": headers,
	}), func(resp js.Value) {
		if c != r.conn || r.disposed {
			return
		}
		r.connectTimer.stop()
		if resp.Get("ok").Bool() && !isNil(resp.Get("body")) {
			r.openStream(c, resp)
			return
		}
		switch resp.Get("status").Int() {
		case 401, 403, 404: // not in the room yet: the door is on screen instead
			r.teardownPlayer() // the video would play on without its page
			r.batch(func() {
				r.s.loaded.Set(true)
				r.s.joined.Set(false)
				r.s.connected.Set(false)
				r.s.reconnecting.Set(false)
			})
			r.checkDoor()
		default:
			r.lost(c)
		}
	}, func(js.Value) {
		if c == r.conn {
			r.connectTimer.stop()
			r.lost(c)
		}
	})
}

func (r *watchRuntime) openStream(c *watchConn, resp js.Value) {
	wasAway := 0.0
	if r.disconnectedAt > 0 {
		wasAway = perfNow() - r.disconnectedAt
		r.disconnectedAt = 0
	}
	r.sseFailures = 0
	r.batch(func() {
		r.s.offline.Set(false)
		r.s.connected.Set(true)
		r.s.reconnecting.Set(false)
		if r.s.roomErr.Peek() == "network" {
			r.s.roomErr.Set("")
		}
	})
	if wasAway > 10_000 {
		r.calibrateClock(2)
	}
	c.decoder = js.Global().Get("TextDecoder").New("utf-8")
	c.reader = resp.Get("body").Call("getReader")
	read := func() { c.reader.Call("read").Call("then", c.onChunk, c.onFail) }
	finish := func() {
		c.onChunk.Release()
		c.onFail.Release()
		r.lost(c)
	}
	opts := js.ValueOf(map[string]any{"stream": true})
	c.onChunk = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if c != r.conn || r.disposed || args[0].Get("done").Bool() {
			finish()
			return nil
		}
		r.sseLastByte = perfNow()
		c.buf += strings.ReplaceAll(c.decoder.Call("decode", args[0].Get("value"), opts).String(), "\r\n", "\n")
		r.drain(c)
		read()
		return nil
	})
	c.onFail = js.FuncOf(func(js.Value, []js.Value) any { finish(); return nil })
	read()
}

// lost tries again after a pause that grows, unless c is no longer the one.
func (r *watchRuntime) lost(c *watchConn) {
	if c != r.conn || r.disposed || r.ended {
		return
	}
	r.connectTimer.stop()
	if r.disconnectedAt == 0 {
		r.disconnectedAt = perfNow()
	}
	if !watchIsOnline() {
		r.handleOffline()
		return
	}
	r.batch(func() {
		r.s.offline.Set(false)
		r.s.connected.Set(false)
		r.s.reconnecting.Set(true)
	})
	delay := math.Min(5000, 250*math.Pow(2, float64(r.sseFailures))) * (0.75 + js.Global().Get("Math").Call("random").Float()*0.5)
	r.sseFailures = min(r.sseFailures+1, 8)
	r.retryTimer.after(int(delay))
}

// drain takes the complete events out of the buffer.
func (r *watchRuntime) drain(c *watchConn) {
	for {
		block, rest, ok := strings.Cut(c.buf, "\n\n")
		if !ok {
			return
		}
		c.buf = rest
		name := "message"
		var data []string
		for line := range strings.SplitSeq(block, "\n") {
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "id":
				if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
					r.lastEventID = id
				}
			case "event":
				name = value
			case "data":
				data = append(data, value)
			}
		}
		if len(data) == 0 {
			continue
		}
		r.handleEvent(c, name, []byte(strings.Join(data, "\n")))
		c.first = false
		if c != r.conn {
			return
		}
	}
}

func (r *watchRuntime) handleEvent(c *watchConn, name string, data []byte) {
	switch name {
	case "snapshot", "state":
		var snap watch.RoomSnapshot
		if json.Unmarshal(data, &snap) != nil {
			return
		}
		if c.first && snap.ServerTime > 0 {
			if rtt := r.sseLastByte - c.sentAt; rtt >= 0 && rtt < 1000 {
				r.nudgeClock(float64(snap.ServerTime)-(c.sentAt+r.sseLastByte)/2, 0.15)
			}
		}
		r.batch(func() { r.applySnapshot(snap, name == "snapshot") })
		r.scheduleSync(true)

	case "chat":
		var p struct {
			Message watch.RoomMessage `json:"message"`
		}
		if json.Unmarshal(data, &p) == nil {
			r.batch(func() { r.receiveMessage(p.Message) })
		}

	case "reaction":
		var p struct {
			Reaction watch.Reaction `json:"reaction"`
		}
		if json.Unmarshal(data, &p) == nil {
			r.floatReaction(p.Reaction)
		}

	case "typing":
		var p struct {
			MemberID string `json:"memberId"`
			On       bool   `json:"on"`
		}
		if json.Unmarshal(data, &p) == nil {
			r.showTyping(p.MemberID, p.On)
		}

	case "approved":
		r.s.approved.Set(true)
		r.reconnect() // for the video and the chat, which only members get

	case "kick":
		var p struct {
			MemberID string `json:"memberId"`
			Left     bool   `json:"left"`
		}
		if json.Unmarshal(data, &p) == nil && p.MemberID == r.s.youID.Peek() && !p.Left {
			r.end("kicked")
		}

	case "closed":
		r.end("closed")
	}
}

// end stops the room for good and says why.
func (r *watchRuntime) end(reason string) {
	r.ended = true
	r.teardownPlayer()
	r.s.endedReason.Set(reason)
	if r.conn != nil {
		r.conn.abort()
	}
}

func (r *watchRuntime) applySnapshot(snap watch.RoomSnapshot, full bool) {
	s := r.s
	s.loaded.Set(true)
	s.joined.Set(true)
	s.siteLocked.Set(false)
	s.youID.Set(snap.YouID)
	s.approved.Set(snap.YouApproved)
	s.isOwner.Set(snap.IsOwner)
	s.hostID.Set(snap.HostID)
	s.controlMode.Set(snap.ControlMode)
	s.hasPin.Set(snap.HasPin)
	s.requireApproval.Set(snap.RequireApproval)
	s.members.SetAll(snap.Members)
	s.pending.SetAll(snap.Pending)
	s.pausedBy.Set(snap.PausedBy)

	names, mine := "", false
	if w := snap.WantPlay; w != nil {
		names, mine = strings.Join(w.Names, ", "), w.Mine
	}
	s.wantPlayNames.Set(names)
	s.wantPlayMine.Set(mine)

	var slow []string
	for _, id := range snap.Buffering {
		if n := s.memberNameByID(id); n != "" && id != snap.YouID {
			slow = append(slow, n)
		}
	}
	s.bufferingNames.Set(strings.Join(slow, ", "))
	s.bufferingIDs.Set(slices.Clone(snap.Buffering))

	if full {
		for _, m := range snap.Messages {
			r.addMessage(m)
		}
	}

	// A new revision is a play, pause or seek for everyone: it ends "Pause me",
	// unless another tab in this browser just claimed playback moments ago.
	if snap.Playback.Revision != r.playback.Revision {
		if r.claimedByOtherAt == 0 || perfNow()-r.claimedByOtherAt > 2500 {
			r.held = false
			s.held.Set(false)
		}
	}
	r.playback = snap.Playback
	r.hasPlayback = true
	s.playing.Set(snap.Playback.Playing)
	if !snap.Playback.Playing && s.idle.Peek() {
		r.Poke()
	}

	s.media.Set(snap.Media)
	if snap.Media == nil {
		s.syncOver()
		r.teardownPlayer()
		return
	}
	if snap.Media.Duration > 0 {
		s.duration.Set(snap.Media.Duration)
	}
	s.syncOver()
	r.syncMediaElement(snap.Media)
	r.syncSubtitlesTrack(snap.Media)
}

// ---------- Chat, reactions, typing ----------

func (r *watchRuntime) addMessage(m watch.RoomMessage) bool {
	r.lastMsgID = max(r.lastMsgID, m.ID)
	if _, exists := r.s.messages.Peek(m.ID); exists {
		return false
	}
	r.s.messages.Append(m)
	keep := 150
	if r.s.liteActive.Peek() {
		keep = 60
	}
	for r.s.messages.PeekLen() > keep {
		first, ok := r.s.messages.PeekAt(0)
		if !ok {
			break
		}
		r.s.messages.RemoveKey(first.ID)
	}
	return true
}

func (r *watchRuntime) receiveMessage(m watch.RoomMessage) {
	if !r.addMessage(m) {
		return
	}
	s := r.s
	r.showTyping(m.AuthorID, false)
	if m.AuthorID == s.youID.Peek() {
		r.ScrollChat(0)
		return
	}
	reading := s.tab.Peek() == "chat" && s.panelShown(rx.Untracked())
	if !reading {
		s.unread.Set(s.unread.Peek() + 1)
		if !s.hideOverlays.Peek() {
			r.floatBubble(m)
		}
	} else if s.chatAway.Peek() {
		s.chatNew.Set(true)
	}
	if s.soundChime.Peek() {
		r.playChime()
	}
}

// ScrollChat goes to a message, or with 0 to the newest.
func (r *watchRuntime) ScrollChat(id int64) {
	doc := js.Global().Get("document")
	if id == 0 {
		r.s.chatNew.Set(false)
		if list := doc.Call("querySelector", `[data-ec="watch-chat-list"]`); !isNil(list) {
			list.Set("scrollTop", 0) // the list grows upwards, so 0 is the newest
		}
		return
	}
	row := doc.Call("querySelector", fmt.Sprintf(`[data-msg="%d"]`, id))
	if isNil(row) {
		return
	}
	row.Call("scrollIntoView", map[string]any{"block": "center"})
	row.Call("setAttribute", "data-flash", "")
	watchAfter(1600, func() { row.Call("removeAttribute", "data-flash") })
}

func (r *watchRuntime) floatReaction(rxn watch.Reaction) {
	if r.s.hideOverlays.Peek() || js.Global().Get("document").Get("hidden").Bool() {
		return
	}
	r.floatCounter++
	rnd := js.Global().Get("Math").Call("random").Float()
	item := watchFloatItemData{
		ID: fmt.Sprintf("f%d", r.floatCounter), Emoji: rxn.Emoji, Name: r.s.memberNameByID(rxn.AuthorID),
		LeftPct: 10 + int(rnd*72), DriftPx: int((rnd - 0.5) * 48),
	}
	most, stay := 12, 2700
	if r.s.liteActive.Peek() {
		most, stay = 5, 1900
	}
	r.batch(func() {
		r.s.floats.Append(item)
		if first, ok := r.s.floats.PeekAt(0); ok && r.s.floats.PeekLen() > most {
			r.s.floats.RemoveKey(first.ID)
		}
	})
	watchAfter(stay, func() {
		if !r.disposed {
			r.s.floats.RemoveKey(item.ID)
		}
	})
}

func (r *watchRuntime) floatBubble(m watch.RoomMessage) {
	if watchDocHidden() {
		return
	}
	b := watchBubbleData{ID: fmt.Sprintf("b%d", m.ID), MessageID: m.ID, AuthorName: m.AuthorName, Text: watchClip(m.Text, 120), Spoiler: m.Spoiler}
	r.s.bubbles.Append(b)
	most := 3
	if r.s.liteActive.Peek() {
		most = 2
	}
	if first, ok := r.s.bubbles.PeekAt(0); ok && r.s.bubbles.PeekLen() > most {
		r.s.bubbles.RemoveKey(first.ID)
	}
	watchAfter(6000, func() {
		if !r.disposed {
			r.s.bubbles.RemoveKey(b.ID)
		}
	})
}

// Typing says that this person is writing, at most every few seconds.
func (r *watchRuntime) Typing(on bool) {
	now := perfNow()
	if on == r.typingOn && (!on || now-r.typingSentAt < 2500) {
		return
	}
	r.typingOn, r.typingSentAt = on, now
	r.send(watch.RoomCommand{Type: "typing", On: on}, true)
}

func (r *watchRuntime) showTyping(memberID string, on bool) {
	if memberID == r.s.youID.Peek() {
		return
	}
	t, known := r.typingTimers[memberID]
	switch {
	case on && !known:
		t = newWatchTimer(func() { r.showTyping(memberID, false) })
		r.typingTimers[memberID] = t
		t.after(4500)
	case on:
		t.after(4500)
	case known:
		delete(r.typingTimers, memberID)
		t.release()
	default:
		return
	}
	var names []string
	for id := range r.typingTimers {
		if n := r.s.memberNameByID(id); n != "" {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	say := ""
	switch len(names) {
	case 0:
	case 1:
		say = fmt.Sprintf(wt(r.s.lang, "isTyping"), names[0])
	default:
		say = fmt.Sprintf(wt(r.s.lang, "areTyping"), strings.Join(names, ", "))
	}
	r.s.typingText.Set(say)
}

func (r *watchRuntime) playChime() {
	if isNil(r.audio) {
		ctor := js.Global().Get("AudioContext")
		if isNil(ctor) {
			ctor = js.Global().Get("webkitAudioContext")
		}
		if isNil(ctor) {
			return
		}
		r.audio = ctor.New()
	}
	ac := r.audio
	if ac.Get("state").String() == "suspended" {
		// Until the page has been pressed, the browser keeps it silent.
		watchThen(ac.Call("resume"), nil, nil)
		return
	}
	osc, gain, now := ac.Call("createOscillator"), ac.Call("createGain"), ac.Get("currentTime").Float()
	osc.Set("type", "sine")
	osc.Get("frequency").Call("setValueAtTime", 660, now)
	osc.Get("frequency").Call("exponentialRampToValueAtTime", 880, now+0.09)
	gain.Get("gain").Call("setValueAtTime", 0.06, now)
	gain.Get("gain").Call("exponentialRampToValueAtTime", 0.0001, now+0.22)
	osc.Call("connect", gain)
	gain.Call("connect", ac.Get("destination"))
	osc.Call("start", now)
	osc.Call("stop", now+0.23)
}

// ---------- Commands ----------

func (r *watchRuntime) roomURL(tail string) string {
	return "/watch/api/rooms/" + url.PathEscape(r.s.roomCode) + tail
}

// SendCommand asks the server for something and shows a refusal for a while.
func (r *watchRuntime) SendCommand(cmd watch.RoomCommand) { r.send(cmd, false) }

// SendChat posts a chat message and calls onFail if it could not be delivered
// so the composer can restore the user's draft instead of dropping it.
func (r *watchRuntime) SendChat(cmd watch.RoomCommand, onFail func()) {
	fetchJSON(r.roomURL(""), "POST", cmd, func(status int, body string, err error) {
		if r.disposed {
			return
		}
		if err == nil && status < 400 {
			return
		}
		if onFail != nil {
			onFail()
		}
		r.fail(errCode(body, err))
	})
}

func isRetryableWatchCmd(kind string) bool {
	switch kind {
	case "play", "pause", "seek", "nudge", "buffering", "health":
		return true
	}
	return false
}

func (r *watchRuntime) send(cmd watch.RoomCommand, quiet bool) {
	r.sendAttempt(cmd, quiet, true)
}

func (r *watchRuntime) sendAttempt(cmd watch.RoomCommand, quiet, allowRetry bool) {
	fetchJSON(r.roomURL(""), "POST", cmd, func(status int, body string, err error) {
		if r.disposed || (err == nil && status < 400) {
			return
		}
		transient := err != nil || status == 502 || status == 503 || status == 504
		if allowRetry && transient && isRetryableWatchCmd(cmd.Type) && watchIsOnline() {
			watchAfter(700, func() {
				if !r.disposed && !r.ended {
					r.sendAttempt(cmd, quiet, false)
				}
			})
			return
		}
		if !quiet {
			r.fail(errCode(body, err))
		}
	})
}

func (r *watchRuntime) fail(code string) {
	if r.disposed {
		return
	}
	r.s.roomErr.Set(code)
	r.errTimer.after(6000)
}

// checkDoor finds out whether the site is locked, and if so waits for it to
// open instead of asking again and again.
func (r *watchRuntime) checkDoor() {
	watchFetchStatus(func(st watch.LobbyStatus, err error) {
		if !r.disposed && err == nil {
			r.atDoor(st)
		}
	})
}

// atDoor shows the form, or while the site is locked the wait for it.
func (r *watchRuntime) atDoor(st watch.LobbyStatus) {
	locked := st.SiteLocked && !st.IsOwner
	r.s.siteLocked.Set(locked)
	if !locked || r.stopWaiting != nil {
		return
	}
	r.stopWaiting = watchOpenWaitingSSE(func() {
		r.stopWaiting = nil
		if !r.disposed {
			r.s.siteLocked.Set(false)
		}
	})
}

func (r *watchRuntime) JoinRoom(name, pin string, done func(errCode string)) {
	watchSaveName(name)
	fetchJSON("/watch/api/rooms", "POST", map[string]any{"roomId": r.s.roomCode, "name": name, "pin": pin}, func(status int, body string, err error) {
		if r.disposed {
			return
		}
		if err != nil || status >= 400 {
			code := errCode(body, err)
			switch code {
			case "pin_required":
				if !r.s.needsPin.Peek() {
					r.s.needsPin.Set(true)
				} else {
					code = "pin_wrong"
				}
			case "site_locked":
				r.checkDoor()
			}
			done(code)
			return
		}
		done("")
		r.reconnect()
	})
}

// Leave tells the room, then goes on; a slow answer doesn't hold anyone back.
func (r *watchRuntime) Leave(then func()) {
	r.ended = true
	r.send(watch.RoomCommand{Type: "leave"}, true)
	then()
}

func (r *watchRuntime) CloseRoom(then func()) {
	watchLobbyCloseRoom(r.s.roomCode, func(code string) {
		if code != "" {
			r.fail(code)
			return
		}
		r.ended = true
		then()
	})
}

// PressPlay is the main button: rejoin, pause, play, or ask the host, whichever
// this person may do now.
func (r *watchRuntime) PressPlay() {
	s, u := r.s, rx.Untracked()
	switch {
	case s.held.Peek() || (s.needsTap.Peek() && s.playing.Peek()):
		r.CatchUp()
	case s.over(u) && s.canControlPlaySeek(u):
		r.claimTab()
		r.unlockSound()
		r.SendCommand(watch.RoomCommand{Type: "play", Restart: true})
	case s.over(u):
		r.SendCommand(watch.RoomCommand{Type: "nudge", Restart: true})
	case s.playing.Peek() && s.canPause(u):
		r.SendCommand(watch.RoomCommand{Type: "pause"})
	case s.playing.Peek():
		r.HoldLocal()
	case s.media.Peek() == nil:
		s.showTab("library")
	case s.canControlPlaySeek(u):
		// This press lets the browser play sound; the server's answer comes too
		// late to count as one.
		r.claimTab()
		r.unlockSound()
		r.SendCommand(watch.RoomCommand{Type: "play"})
	default:
		r.unlockSound()
		r.SendCommand(watch.RoomCommand{Type: "nudge"})
	}
}
