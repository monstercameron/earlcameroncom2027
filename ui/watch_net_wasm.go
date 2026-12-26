//go:build js && wasm

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// ---------- Library ----------

func (r *watchRuntime) takeLibrary(p watch.LibraryPayload) {
	r.batch(func() {
		r.s.library.Set(p)
		r.s.libItems.SetAll(p.Items)
		r.s.libReady.Set(true)
		r.s.libErr.Set("")
	})
}

func (r *watchRuntime) LoadLibrary() {
	fetchJSON(r.roomURL("/library"), "GET", nil, func(status int, body string, err error) {
		var p watch.LibraryPayload
		if r.disposed {
			return
		}
		if err != nil || status != 200 || json.Unmarshal([]byte(body), &p) != nil {
			r.s.libErr.Set(errCode(body, err))
			return
		}
		r.takeLibrary(p)
	})
}

// libraryAct changes the library; the answer is the new one.
func (r *watchRuntime) libraryAct(in map[string]any, done func(mediaID, errCode string)) {
	r.s.libBusy.Set(true)
	fetchJSON(r.roomURL("/library"), "POST", in, func(status int, body string, err error) {
		if r.disposed {
			return
		}
		r.s.libBusy.Set(false)
		var out struct {
			MediaID string               `json:"mediaId"`
			Library watch.LibraryPayload `json:"library"`
		}
		if err != nil || status >= 400 || json.Unmarshal([]byte(body), &out) != nil {
			done("", errCode(body, err))
			return
		}
		r.takeLibrary(out.Library)
		done(out.MediaID, "")
	})
}

func (r *watchRuntime) failed(_, code string) {
	if code != "" {
		r.fail(code)
	}
}

func (r *watchRuntime) RescanLibrary() {
	r.libraryAct(map[string]any{"action": "rescan"}, r.failed)
}

func (r *watchRuntime) DeleteMedia(id string) {
	r.libraryAct(map[string]any{"action": "delete", "mediaId": id}, r.failed)
}

func (r *watchRuntime) AddYouTube(link string, done func(errCode string)) {
	r.libraryAct(map[string]any{"action": "youtube", "url": link}, func(id, code string) {
		if id != "" {
			r.SendCommand(watch.RoomCommand{Type: "load", MediaID: id})
		}
		done(code)
	})
}

// Details shows what is known about a video, looking it up first when find is
// set.
func (r *watchRuntime) Details(id string, find bool) {
	if r.s.metaBusy.Peek() != "" {
		return
	}
	r.s.metaBusy.Set(id)
	r.s.metaErr.Set(watchMetaErr{})
	got := func(status int, body string, err error) {
		if r.disposed {
			return
		}
		r.s.metaBusy.Set("")
		var out struct {
			Meta *watch.MediaMeta `json:"meta"`
		}
		if err != nil || status >= 400 || json.Unmarshal([]byte(body), &out) != nil || out.Meta == nil {
			r.s.metaErr.Set(watchMetaErr{ID: id, Code: errCode(body, err)})
			return
		}
		r.s.metaFor = id
		r.s.mediaMeta.Set(out.Meta)
		r.s.metaModalOpen.Set(true)
		if find {
			r.LoadLibrary()
		}
	}
	if find {
		fetchJSONTimeout(r.roomURL("/library/enrich"), "POST", map[string]any{"mediaId": id}, 35_000, got)
		return
	}
	fetchJSON(r.roomURL("/meta?media="+url.QueryEscape(id)), "GET", nil, got)
}

// ForgetDetails takes away the details on show, for when they are of another
// film. The video goes back to the name of its file.
func (r *watchRuntime) ForgetDetails() {
	r.s.metaModalOpen.Set(false)
	fetchJSON(r.roomURL("/library/enrich?media="+url.QueryEscape(r.s.metaFor)), "DELETE", nil, func(status int, body string, err error) {
		if r.disposed {
			return
		}
		if err != nil || status >= 400 {
			r.fail(errCode(body, err))
			return
		}
		r.LoadLibrary()
	})
}

func (r *watchRuntime) DeleteSubtitle(id string, index int) {
	r.s.subBusy.Set(true)
	fetchJSON(r.roomURL(fmt.Sprintf("/library/upload?media=%s&index=%d", url.QueryEscape(id), index)), "DELETE", nil, func(status int, body string, err error) {
		if r.disposed {
			return
		}
		r.s.subBusy.Set(false)
		if err != nil || status >= 400 {
			r.fail(errCode(body, err))
			return
		}
		r.LoadLibrary()
	})
}

// ---------- Uploads, one at a time ----------

func (r *watchRuntime) AddUploads(files []device.File) {
	for _, f := range files {
		blob, ok := f.JSBlob()
		if !ok {
			continue
		}
		if file, ok := blob.(js.Value); ok {
			r.uploadCount++
			id := strconv.Itoa(r.uploadCount)
			r.uploadFiles[id] = file
			r.s.uploads.Append(watchUpload{ID: id, Name: f.Name, Size: int64(file.Get("size").Float()), Status: "queued"})
		}
	}
	r.nextUpload()
}

func (r *watchRuntime) nextUpload() {
	if r.uploadActive || r.disposed {
		return
	}
	for _, u := range r.s.uploads.PeekAll() {
		if u.Status != "queued" {
			continue
		}
		r.uploadActive, r.uploadID = true, u.ID
		r.s.uploads.UpdateKey(u.ID, func(u *watchUpload) { u.Status, u.Pct, u.Err = "running", 0, "" })
		r.uploadXHR = r.putFile(r.uploadFiles[u.ID], u.Name, "", func(pct int) {
			r.s.uploads.UpdateKey(u.ID, func(u *watchUpload) { u.Pct = pct })
		}, func(code string) {
			r.uploadActive, r.uploadID, r.uploadXHR = false, "", js.Undefined()
			switch code {
			case "":
				r.s.uploads.UpdateKey(u.ID, func(u *watchUpload) { u.Status, u.Pct = "done", 100 })
				r.LoadLibrary()
				watchAfter(5000, func() { r.DropUpload(u.ID) })
			case "canceled":
				r.s.uploads.UpdateKey(u.ID, func(u *watchUpload) { u.Status = "canceled" })
			default:
				r.s.uploads.UpdateKey(u.ID, func(u *watchUpload) { u.Status, u.Err = "failed", code })
			}
			r.nextUpload()
		})
		return
	}
}

// DropUpload stops an upload, or takes a finished one off the list.
func (r *watchRuntime) DropUpload(id string) {
	if r.disposed {
		return
	}
	if r.uploadID == id && !isNil(r.uploadXHR) {
		r.uploadXHR.Call("abort")
		return
	}
	delete(r.uploadFiles, id)
	r.s.uploads.RemoveKey(id)
}

func (r *watchRuntime) RetryUpload(id string) {
	r.s.uploads.UpdateKey(id, func(u *watchUpload) { u.Status, u.Err, u.Pct = "queued", "", 0 })
	r.nextUpload()
}

// PickSubtitle asks for a subtitle file and adds it to a video.
func (r *watchRuntime) PickSubtitle(mediaID string) {
	inp := js.Global().Get("document").Call("createElement", "input")
	inp.Set("type", "file")
	inp.Set("accept", ".vtt,.srt")
	var picked, canceled func()
	stop := func() { picked(); canceled() }
	canceled = watchListen(inp, "cancel", func(js.Value) { stop() })
	picked = watchListen(inp, "change", func(js.Value) {
		defer stop()
		files := inp.Get("files")
		if files.Length() == 0 {
			return
		}
		f := files.Index(0)
		r.s.subBusy.Set(true)
		r.putFile(f, f.Get("name").String(), mediaID, nil, func(code string) {
			r.s.subBusy.Set(false)
			if code != "" {
				r.fail(code)
				return
			}
			r.LoadLibrary()
		})
	})
	inp.Call("click")
}

// putFile sends a file. It uses XMLHttpRequest because fetch can't tell how
// much of an upload has left.
func (r *watchRuntime) putFile(file js.Value, name, mediaID string, onProgress func(int), done func(errCode string)) js.Value {
	u := r.roomURL("/library/upload?name=" + url.QueryEscape(name))
	if mediaID != "" {
		u += "&media=" + url.QueryEscape(mediaID)
	}
	xhr := js.Global().Get("XMLHttpRequest").New()
	xhr.Call("open", "PUT", u, true)
	var stops []func()
	var stallTimer *watchTimer
	doneCalled := false
	end := func(code string) {
		if doneCalled {
			return
		}
		doneCalled = true
		if stallTimer != nil {
			stallTimer.release()
			stallTimer = nil
		}
		for _, s := range stops {
			s()
		}
		stops = nil
		if !r.disposed {
			done(code)
		}
	}
	// Abort stalled uploads after 60s of zero progress so the queue never hangs.
	// Say why first: abort() reports back at once, as if someone had canceled.
	drop := func() {
		if !doneCalled {
			end("upload_dropped")
			xhr.Call("abort")
		}
	}
	stallTimer = newWatchTimer(drop)
	stallTimer.after(60_000)
	last := -1
	stops = append(stops,
		watchListen(xhr.Get("upload"), "progress", func(e js.Value) {
			if doneCalled || r.disposed {
				return
			}
			stallTimer.after(60_000)
			if onProgress == nil || !e.Get("lengthComputable").Bool() {
				return
			}
			if pct := int(math.Round(e.Get("loaded").Float() / math.Max(1, e.Get("total").Float()) * 100)); pct != last {
				last = pct
				onProgress(pct)
			}
		}),
		watchListen(xhr, "load", func(js.Value) {
			if xhr.Get("status").Int() >= 400 {
				end(errCode(xhr.Get("responseText").String(), nil))
				return
			}
			end("")
		}),
		watchListen(xhr, "error", func(js.Value) { end("upload_dropped") }),
		watchListen(xhr, "timeout", func(js.Value) { end("upload_dropped") }),
		watchListen(xhr, "abort", func(js.Value) { end("canceled") }),
		watchListen(js.Global(), "offline", func(js.Value) { drop() }),
	)
	xhr.Call("send", file)
	return xhr
}

// ---------- Small browser helpers ----------

func readSavedLead() float64 {
	if v, err := strconv.ParseFloat(watchStored(watchLeadStorageKey), 64); err == nil && v >= 0.05 && v <= 1.5 {
		return v
	}
	return 0.2
}

func watchDownlinkMbps() float64 {
	nav := js.Global().Get("navigator")
	if isNil(nav) {
		return 0
	}
	conn := nav.Get("connection")
	if isNil(conn) {
		return 0
	}
	if dl := conn.Get("downlink"); dl.Type() == js.TypeNumber && dl.Float() > 0 {
		return dl.Float()
	}
	return 0
}

func watchSaveData() bool {
	nav := js.Global().Get("navigator")
	if isNil(nav) {
		return false
	}
	conn := nav.Get("connection")
	return !isNil(conn) && conn.Get("saveData").Truthy()
}

// watchSavedName is the name last used here to get into a room, by the owner or
// by a guest. The place both once shared is emptied: whose name it holds is
// anyone's guess.
func watchSavedName(owner bool) string {
	watchLocal(func(ls js.Value) { ls.Call("removeItem", watchOldNameStorageKey) })
	return watchStored(watchNameKey(owner))
}

func watchSaveName(owner bool, name string) {
	if s := watchTidyName(name); s != "" {
		watchStore(watchNameKey(owner), s)
	}
}

// watchSetCSSVars sets custom properties through the CSSOM: the page's security
// policy allows no style attributes.
func watchSetCSSVars(el *h.ElRef, vars map[string]string) {
	v, ok := elJS(el)
	if !ok {
		return
	}
	style := v.Get("style")
	for k, val := range vars {
		style.Call("setProperty", k, val)
	}
}

// watchSetCSSVar updates one CSS custom property without allocating a map.
func watchSetCSSVar(el *h.ElRef, key, val string) {
	if v, ok := elJS(el); ok {
		v.Get("style").Call("setProperty", key, val)
	}
}

func watchDocHidden() bool {
	doc := js.Global().Get("document")
	return !isNil(doc) && doc.Get("hidden").Bool()
}

// watchSetValue moves a slider. Its value attribute is only where it starts:
// once someone has dragged it, only the property counts.
func watchSetValue(el *h.ElRef, value string) {
	if v, ok := elJS(el); ok && v.Get("value").String() != value {
		v.Set("value", value)
	}
}

// watchFocus gives the first match the focus once the page has caught up.
func watchFocus(selector string) {
	watchAfter(0, func() {
		if el := js.Global().Get("document").Call("querySelector", selector); !isNil(el) {
			el.Call("focus", map[string]any{"preventScroll": true})
		}
	})
}

// watchFocused reports whether a match has the focus.
func watchFocused(selector string) bool {
	el := js.Global().Get("document").Get("activeElement")
	return !isNil(el) && el.Call("matches", selector).Bool()
}

// watchInside reports whether an event happened inside a match.
func watchInside(e h.Event, selector string) bool {
	raw, ok := e.Raw()
	if !ok {
		return false
	}
	t := raw.Get("target")
	return !isNil(t) && t.Get("closest").Type() == js.TypeFunction && !isNil(t.Call("closest", selector))
}

// watchCoarse reports whether the main pointer is a finger.
func watchCoarse() bool { return watchMatches("(pointer: coarse)") }

func watchOrigin() string { return js.Global().Get("location").Get("origin").String() }

// watchCopyText puts text on the clipboard. Without the clipboard's API, as on
// a plain-http address, or where a browser refuses it, it falls back to the
// older command.
func watchCopyText(text string, cb func(bool)) {
	doc := js.Global().Get("document")
	older := func(js.Value) {
		had := doc.Get("activeElement")
		area := doc.Call("createElement", "textarea")
		area.Set("value", text)
		area.Set("readOnly", true) // or a phone would bring its keyboard up
		doc.Get("body").Call("appendChild", area)
		area.Call("select")
		ok := doc.Call("execCommand", "copy").Truthy()
		area.Call("remove")
		if !isNil(had) && had.Get("focus").Type() == js.TypeFunction {
			had.Call("focus", map[string]any{"preventScroll": true})
		}
		cb(ok)
	}
	if clip := js.Global().Get("navigator").Get("clipboard"); !isNil(clip) {
		watchThen(clip.Call("writeText", text), func(js.Value) { cb(true) }, older)
		return
	}
	older(js.Undefined())
}

// watchCanShare reports whether the device has a share sheet.
func watchCanShare() bool {
	return watchCoarse() && js.Global().Get("navigator").Get("share").Type() == js.TypeFunction
}

// watchShareLink opens the phone's share sheet, or copies the link where there
// is none or it doesn't open. done gets one of the watchLink results.
func watchShareLink(title, link string, done func(string)) {
	copyIt := func() {
		watchCopyText(link, func(ok bool) {
			if ok {
				done(watchLinkCopied)
				return
			}
			done(watchLinkFailed)
		})
	}
	if !watchCanShare() {
		copyIt()
		return
	}
	watchThen(js.Global().Get("navigator").Call("share", map[string]any{"title": title, "url": link}), func(js.Value) { done(watchLinkShared) }, func(err js.Value) {
		// Closed without choosing, or pressed twice: nothing went wrong.
		if name := js.Global().Get("String").Invoke(err).String(); strings.HasPrefix(name, "AbortError") || strings.HasPrefix(name, "InvalidStateError") {
			done(watchLinkCanceled)
			return
		}
		copyIt()
	})
}

func fetchJSON(endpoint, method string, body any, cb func(status int, text string, err error)) {
	fetchJSONTimeout(endpoint, method, body, 12_000, cb)
}

// fetchJSONTimeout runs a same-origin JSON fetch with an explicit AbortController
// timeout so blackholed routes or dropped carrier NATs fail cleanly instead of
// hanging for 60-120s.
func fetchJSONTimeout(endpoint, method string, body any, timeoutMS int, cb func(status int, text string, err error)) {
	win := js.Global()
	headers := map[string]any{"Accept": "application/json"}
	opts := map[string]any{"method": method, "cache": "no-store", "credentials": "same-origin", "headers": headers}
	if body != nil {
		raw, _ := json.Marshal(body)
		opts["body"] = string(raw)
		headers["Content-Type"] = "application/json"
	}
	var timer *watchTimer
	settled := false
	finish := func(status int, text string, err error) {
		if settled {
			return
		}
		settled = true
		if timer != nil {
			timer.release()
			timer = nil
		}
		cb(status, text, err)
	}
	if timeoutMS > 0 {
		if ctor := win.Get("AbortController"); !isNil(ctor) {
			ctrl := ctor.New()
			opts["signal"] = ctrl.Get("signal")
			timer = newWatchTimer(func() {
				ctrl.Call("abort")
				finish(0, "", errNetwork)
			})
			timer.after(timeoutMS)
		}
	}
	watchThen(win.Call("fetch", endpoint, opts), func(resp js.Value) {
		status := resp.Get("status").Int()
		watchThen(resp.Call("text"), func(text js.Value) { finish(status, text.String(), nil) }, func(js.Value) { finish(status, "", errNetwork) })
	}, func(js.Value) { finish(0, "", errNetwork) })
}

var errNetwork = errors.New("network")

// errCode is the code of a refusal, for watchErrText.
func errCode(body string, err error) string {
	if err != nil {
		return "network"
	}
	var e struct {
		Code string `json:"code"`
	}
	if json.Unmarshal([]byte(body), &e) == nil && e.Code != "" {
		return e.Code
	}
	return "failed"
}

// joinRefusal is why someone isn't in a room, or "". Being asked for the PIN
// comes as an ordinary answer, so that the browser logs no error for it.
func joinRefusal(status int, body string, err error) string {
	var ask struct {
		PinRequired bool `json:"pinRequired"`
	}
	if err == nil && status < 400 && (json.Unmarshal([]byte(body), &ask) != nil || !ask.PinRequired) {
		return ""
	}
	return errCode(body, err)
}

// ---------- Lobby ----------

// watchFetchStatus asks how things are at the door, and whether the room with
// this code, if there is one, wants a PIN.
func watchFetchStatus(code string, cb func(watch.LobbyStatus, error)) {
	endpoint := "/watch/api/status"
	if code != "" {
		endpoint += "?code=" + url.QueryEscape(code)
	}
	fetchJSON(endpoint, "GET", nil, func(status int, body string, err error) {
		var out watch.LobbyStatus
		if err == nil && status != 200 {
			err = fmt.Errorf("status %d", status)
		}
		if err == nil {
			err = json.Unmarshal([]byte(body), &out)
		}
		cb(out, err)
	})
}

// watchIsOnline reports whether the browser believes it has network connectivity.
func watchIsOnline() bool {
	nav := js.Global().Get("navigator")
	if isNil(nav) {
		return true
	}
	on := nav.Get("onLine")
	if on.Type() != js.TypeBoolean {
		return true
	}
	return on.Bool()
}

// watchOpenWaitingSSE calls onOpen once the site is unlocked. The server's event
// is named "open", and so is EventSource's own for a connection made; only the
// server's has data. If a proxy drops the stream or the network blips, it
// reconnects with bounded backoff and re-checks status as soon as the browser
// comes back online.
func watchOpenWaitingSSE(onOpen func()) (stop func()) {
	win := js.Global()
	ctor := win.Get("EventSource")
	if isNil(ctor) {
		return func() {}
	}
	stopped := false
	failures := 0
	var es js.Value
	var unOpen, unErr, unOnline func()
	var retryTimer *watchTimer

	closeES := func() {
		if unOpen != nil {
			unOpen()
			unOpen = nil
		}
		if unErr != nil {
			unErr()
			unErr = nil
		}
		if !isNil(es) {
			es.Call("close")
			es = js.Undefined()
		}
	}

	stop = func() {
		if stopped {
			return
		}
		stopped = true
		closeES()
		if unOnline != nil {
			unOnline()
			unOnline = nil
		}
		if retryTimer != nil {
			retryTimer.release()
			retryTimer = nil
		}
	}

	var openES func()
	retryTimer = newWatchTimer(func() {
		if !stopped && watchIsOnline() {
			openES()
		}
	})

	openES = func() {
		if stopped {
			return
		}
		closeES()
		es = ctor.New("/watch/api/open")
		unOpen = watchListen(es, "open", func(e js.Value) {
			if stopped {
				return
			}
			if e.Get("data").Type() == js.TypeString {
				stop()
				onOpen()
				return
			}
			failures = 0
		})
		unErr = watchListen(es, "error", func(js.Value) {
			if stopped || isNil(es) {
				return
			}
			// ReadyState 2 (CLOSED) means the browser gave up reconnecting on its own.
			if es.Get("readyState").Int() == 2 {
				closeES()
				if !watchIsOnline() {
					return
				}
				delay := int(math.Min(8000, 1000*math.Pow(2, float64(failures))))
				failures = min(failures+1, 4)
				retryTimer.after(delay)
			}
		})
	}

	unOnline = watchListen(win, "online", func(js.Value) {
		if stopped {
			return
		}
		failures = 0
		watchFetchStatus("", func(st watch.LobbyStatus, err error) {
			if stopped {
				return
			}
			if err == nil && (!st.SiteLocked || st.IsOwner) {
				stop()
				onOpen()
				return
			}
			if isNil(es) {
				openES()
			}
		})
	})

	openES()
	return stop
}

func watchRoomRequest(in map[string]any, cb func(roomID, errCode string)) {
	fetchJSON("/watch/api/rooms", "POST", in, func(status int, body string, err error) {
		var out struct {
			RoomID string `json:"roomId"`
		}
		if code := joinRefusal(status, body, err); code != "" {
			cb("", code)
			return
		}
		if json.Unmarshal([]byte(body), &out) != nil {
			cb("", "failed")
			return
		}
		cb(out.RoomID, "")
	})
}

func watchLobbyCreate(name, code, pin string, approval bool, mode watch.ControlMode, cb func(roomID, errCode string)) {
	watchRoomRequest(map[string]any{"name": name, "code": code, "pin": pin, "requireApproval": approval, "controlMode": string(mode)}, cb)
}

func watchLobbyJoin(code, name, pin string, cb func(roomID, errCode string)) {
	watchRoomRequest(map[string]any{"roomId": code, "name": name, "pin": pin}, cb)
}

func watchLobbySetLock(locked bool, cb func(now bool, errCode string)) {
	fetchJSON("/watch/api/admin", "POST", map[string]any{"action": "setLock", "locked": locked}, func(status int, body string, err error) {
		var out watch.AdminState
		if err != nil || status >= 400 || json.Unmarshal([]byte(body), &out) != nil {
			cb(!locked, errCode(body, err))
			return
		}
		cb(out.SiteLocked, "")
	})
}

func watchLobbyCloseRoom(code string, cb func(errCode string)) {
	fetchJSON("/watch/api/rooms/"+url.PathEscape(code), "DELETE", nil, func(status int, body string, err error) {
		if err != nil || status >= 400 {
			cb(errCode(body, err))
			return
		}
		cb("")
	})
}
