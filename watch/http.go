//go:build !js || !wasm

package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// GuestCookie is the room-scoped HttpOnly guest session cookie.
// Scoped exclusively to /watch — grants zero access to /admin, /hub, /chat, /jobs, or /watch/admin.
const GuestCookie = "ec_watch_guest"

// HandlerDeps wires external owner auth and scoped API token verification into the Watch HTTP handler.
type HandlerDeps struct {
	Store             *Store
	IsOwner           func(context.Context) bool
	VerifyUploadToken func(ctx context.Context, raw string) (bool, error)
}

// Handler serves all /watch/api/* routes (REST, streaming uploads, media serving, and SSE).
type Handler struct {
	store             *Store
	isOwner           func(context.Context) bool
	verifyUploadToken func(ctx context.Context, raw string) (bool, error)
}

// NewHandler creates the HTTP handler for /watch/api/*.
func NewHandler(deps HandlerDeps) *Handler {
	isOwner := deps.IsOwner
	if isOwner == nil {
		isOwner = func(context.Context) bool { return false }
	}
	return &Handler{
		store:             deps.Store,
		isOwner:           isOwner,
		verifyUploadToken: deps.VerifyUploadToken,
	}
}

// ServeHTTP dispatches /watch/api/* requests.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/watch/api")
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")

	switch {
	case rest == "/time" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"serverTime": NowMS()})
		return

	case rest == "/status" && r.Method == http.MethodGet:
		h.handleStatus(w, r)
		return

	case rest == "/open" && r.Method == http.MethodGet:
		h.handleOpenSSE(w, r)
		return

	case rest == "/upload" && (r.Method == http.MethodPost || r.Method == http.MethodPut):
		h.handleCLIUpload(w, r)
		return

	case rest == "/admin":
		h.handleAdmin(w, r)
		return

	case rest == "/rooms" && r.Method == http.MethodPost:
		h.handleCreateOrJoin(w, r)
		return

	case strings.HasPrefix(rest, "/rooms/"):
		h.handleRoomRoute(w, r, strings.TrimPrefix(rest, "/rooms/"))
		return
	}

	writeError(w, newRoomError(http.StatusNotFound, "not_found", "Endpoint not found."))
}

func guestToken(r *http.Request) string {
	c, err := r.Cookie(GuestCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func setGuestCookie(w http.ResponseWriter, r *http.Request, token string) {
	if token == "" {
		return
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     GuestCookie,
		Value:    token,
		Path:     "/watch",
		MaxAge:   14 * 24 * 3600,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func checkSameOrigin(r *http.Request) error {
	// The browser's own word, where it gives it: it also tells a page on
	// another host of the same domain, for which the cookies come along.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return newRoomError(http.StatusForbidden, "bad_origin", "Cross-origin requests are not allowed.")
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return newRoomError(http.StatusForbidden, "bad_origin", "Cross-origin requests are not allowed.")
	}
	if !strings.EqualFold(u.Host, r.Host) {
		return newRoomError(http.StatusForbidden, "bad_origin", "Cross-origin requests are not allowed.")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var re *RoomError
	if errors.As(err, &re) {
		if re.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(re.RetryAfter))
		}
		writeJSON(w, re.Status, re)
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{
		"code":  "internal",
		"error": "Something went wrong on the server.",
	})
}

func decodeJSON(r *http.Request, dst any, maxBytes int64) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBytes))
	if err := dec.Decode(dst); err != nil {
		return newRoomError(http.StatusBadRequest, "bad_json", "Invalid request body.")
	}
	return nil
}

func (h *Handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	isOwner := h.isOwner(r.Context())
	tok := guestToken(r)
	locked := h.store.SiteLocked(r.Context())
	rooms := h.store.ListOwnedRooms(r.Context(), tok, isOwner)
	if rooms == nil {
		rooms = []OwnedRoom{}
	}
	out := LobbyStatus{
		SiteLocked: locked,
		IsOwner:    isOwner,
		Rooms:      rooms,
		ServerTime: NowMS(),
		NeedsPin:   !locked && !isOwner && h.store.AsksPin(r.Context(), r.URL.Query().Get("code"), tok),
	}
	if isOwner { // what is in the library is nobody else's business
		out.MediaCount, out.HasGlimmer = h.store.mediaCount(r.Context()), h.store.HasEnricher()
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) handleOpenSSE(w http.ResponseWriter, r *http.Request) {
	out := newEventStream(w)

	// Listen first and look then, or an unlock in between goes unheard.
	ch, unsub := h.store.Hub().SubscribeOpen()
	defer unsub()
	open := func() { _ = out.event(0, "open", []byte(`{"open":true}`)) }
	if !h.store.SiteLocked(r.Context()) {
		open()
		return
	}
	if out.comment("waiting") != nil {
		return
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			open()
			return
		case <-keepalive.C:
			if out.comment("keepalive") != nil {
				return
			}
		}
	}
}

// streamWriteTimeout is how long one event may take to leave. A phone that has
// gone out of reach would otherwise hold its connection, and its place among
// those online, until TCP gives up.
const streamWriteTimeout = 20 * time.Second

// eventStream writes server-sent events.
type eventStream struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newEventStream(w http.ResponseWriter) eventStream {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	return eventStream{w: w, rc: http.NewResponseController(w)}
}

func (s eventStream) write(text string) error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	if _, err := io.WriteString(s.w, text); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil {
		return err
	}
	// Lifted in between: HTTP/2 ends a stream whose deadline passes even when
	// there is nothing to write.
	_ = s.rc.SetWriteDeadline(time.Time{})
	return nil
}

func (s eventStream) comment(text string) error { return s.write(": " + text + "\n\n") }

func (s eventStream) event(id int64, name string, data []byte) error {
	head := ""
	if id > 0 {
		head = fmt.Sprintf("id: %d\n", id)
	}
	return s.write(fmt.Sprintf("%sevent: %s\ndata: %s\n\n", head, name, data))
}

func (h *Handler) handleCreateOrJoin(w http.ResponseWriter, r *http.Request) {
	if err := checkSameOrigin(r); err != nil {
		writeError(w, err)
		return
	}
	var in struct {
		Name            string      `json:"name"`
		RoomID          string      `json:"roomId"`
		Code            string      `json:"code"`
		Pin             string      `json:"pin"`
		RequireApproval bool        `json:"requireApproval"`
		ControlMode     ControlMode `json:"controlMode"`
	}
	if err := decodeJSON(r, &in, 16<<10); err != nil {
		writeError(w, err)
		return
	}
	isOwner := h.isOwner(r.Context())
	res, err := h.store.CreateOrJoinRoom(r.Context(), CreateOrJoinOptions{
		Name:            in.Name,
		RoomID:          in.RoomID,
		CustomCode:      in.Code,
		Pin:             in.Pin,
		RequireApproval: in.RequireApproval,
		ControlMode:     in.ControlMode,
		SessionToken:    guestToken(r),
		Addr:            ClientAddr(r),
		IsOwner:         isOwner,
	})
	var re *RoomError
	if errors.As(err, &re) && re.Code == "pin_required" {
		// A question, not a fault: a 403 would put an error in the console of
		// everyone who opens an invitation.
		writeJSON(w, http.StatusOK, map[string]any{"pinRequired": true, "needPin": true, "code": re.Code, "error": re.Message})
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if res.Token != "" {
		setGuestCookie(w, r, res.Token)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roomId":   res.RoomID,
		"member":   res.Member,
		"snapshot": res.Snapshot,
	})
}

func (h *Handler) handleRoomRoute(w http.ResponseWriter, r *http.Request, tail string) {
	roomCode, sub, hasSub := strings.Cut(tail, "/")
	roomID := NormalizeRoomID(roomCode)
	if !IsRoomID(roomID) {
		writeError(w, newRoomError(http.StatusUnauthorized, "join_required", "Join this room to continue."))
		return
	}
	isOwner := h.isOwner(r.Context())
	tok := guestToken(r)

	if !hasSub || sub == "" {
		switch r.Method {
		case http.MethodGet:
			ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
			if err != nil {
				writeError(w, err)
				return
			}
			snap, err := h.store.RoomSnapshot(r.Context(), roomID, ms.Member.ID, isOwner, 0)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, snap)
			return
		case http.MethodPost:
			if err := checkSameOrigin(r); err != nil {
				writeError(w, err)
				return
			}
			ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
			if err != nil {
				writeError(w, err)
				return
			}
			var cmd RoomCommand
			if err := decodeJSON(r, &cmd, 32<<10); err != nil {
				writeError(w, err)
				return
			}
			if err := h.store.ApplyCommand(r.Context(), ms, cmd); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "serverTime": NowMS()})
			return
		case http.MethodDelete:
			if err := checkSameOrigin(r); err != nil {
				writeError(w, err)
				return
			}
			if err := h.store.CloseRoomIfAllowed(r.Context(), roomID, tok, isOwner); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		writeError(w, newRoomError(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
		return
	}

	switch {
	case sub == "events" && r.Method == http.MethodGet:
		h.handleRoomSSE(w, r, roomID, tok, isOwner)
		return

	case sub == "library":
		h.handleRoomLibrary(w, r, roomID, tok, isOwner)
		return

	case sub == "library/upload":
		h.handleRoomUpload(w, r, roomID, tok, isOwner)
		return

	case sub == "library/enrich" && (r.Method == http.MethodPost || r.Method == http.MethodDelete):
		h.handleRoomEnrich(w, r, roomID, tok, isOwner)
		return

	case sub == "meta" && r.Method == http.MethodGet:
		ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
		if err != nil {
			writeError(w, err)
			return
		}
		if !ms.Member.Approved {
			writeError(w, newRoomError(http.StatusForbidden, "pending_approval", "Waiting for host approval."))
			return
		}
		mediaID := r.URL.Query().Get("media")
		if mediaID == "" {
			mediaID = ms.Room.mediaID
		}
		meta, ok := h.store.GetMediaMeta(r.Context(), mediaID)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"meta": nil})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"meta": meta})
		return

	case strings.HasPrefix(sub, "media/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		h.handleRoomMedia(w, r, roomID, tok, isOwner, strings.TrimPrefix(sub, "media/"))
		return
	}

	writeError(w, newRoomError(http.StatusNotFound, "not_found", "Room resource not found."))
}

func (h *Handler) handleRoomSSE(w http.ResponseWriter, r *http.Request, roomID, tok string, isOwner bool) {
	ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
	if err != nil {
		writeError(w, err)
		return
	}
	lastEventID, _ := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Last-Event-ID")), 10, 64)
	sinceMsgID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("since")), 10, 64)

	out := newEventStream(w)

	ch, replay, latest, unsub := h.store.Hub().subscribe(roomID, ms.Member.ID, isOwner, lastEventID)
	defer unsub()

	// Always deliver a fresh snapshot on connect/reconnect (carrying only messages > sinceMsgID).
	snap, err := h.store.RoomSnapshot(r.Context(), roomID, ms.Member.ID, isOwner, sinceMsgID)
	if err != nil {
		return
	}
	// A guest still at the door hears only about their own entry, the room's
	// state (which leaves out what they may not know) and its end.
	letIn := snap.YouApproved
	mayHear := func(event string) bool {
		return letIn || event == "approved" || event == "kick" || event == "closed"
	}
	snapBytes, _ := json.Marshal(snap)
	if err := out.event(latest, "snapshot", snapBytes); err != nil {
		return
	}

	// Replay any missed events after Last-Event-ID (e.g., kick/closed/reactions/chats).
	for _, ev := range replay {
		if ev.Event == "chat" && sinceMsgID > 0 {
			// Already included in snapshot when sinceMsgID was sent.
			continue
		}
		if !mayHear(ev.Event) {
			continue
		}
		if err := out.event(ev.ID, ev.Event, ev.Data); err != nil {
			return
		}
		if ev.Event == "closed" || (ev.Event == "kick" && ev.TargetID == ms.Member.ID) {
			return
		}
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	var removed <-chan time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-removed:
			return
		case <-keepalive.C:
			if out.comment("keepalive") != nil {
				return
			}
		case ev, ok := <-ch:
			if !ok {
				return // the room is gone, or this client fell behind: it reconnects
			}
			batch := []SSEEvent{ev}
			lastState := -1
			for more := true; more; {
				if batch[len(batch)-1].StateChange {
					lastState = len(batch) - 1
				}
				select {
				case ev, ok := <-ch:
					if more = ok; ok {
						batch = append(batch, ev)
					}
				default:
					more = false
				}
			}
			for i, ev := range batch {
				if ev.StateChange {
					// Of several that are waiting, a slow client needs only the last.
					if i < lastState || removed != nil {
						continue
					}
					st, err := h.store.RoomSnapshot(r.Context(), roomID, ms.Member.ID, isOwner, -1)
					if err != nil {
						// They were just removed. The event that says so is on its way.
						letIn, removed = false, time.After(2*time.Second)
						continue
					}
					letIn = st.YouApproved
					raw, _ := json.Marshal(st)
					if out.event(ev.ID, "state", raw) != nil {
						return
					}
					continue
				}
				if ev.Event == "approved" {
					letIn = true
				}
				if !mayHear(ev.Event) {
					continue
				}
				if out.event(ev.ID, ev.Event, ev.Data) != nil {
					return
				}
				if ev.Event == "closed" || (ev.Event == "kick" && ev.TargetID == ms.Member.ID) {
					return
				}
			}
		}
	}
}

func (h *Handler) handleRoomLibrary(w http.ResponseWriter, r *http.Request, roomID, tok string, isOwner bool) {
	ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ms.Member.Approved {
		writeError(w, newRoomError(http.StatusForbidden, "pending_approval", "Waiting for host approval."))
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, h.store.LibraryPayload(r.Context(), roomID))
		return
	case http.MethodPost:
		if err := checkSameOrigin(r); err != nil {
			writeError(w, err)
			return
		}
		if !h.store.isHostOrOwner(ms) {
			writeError(w, newRoomError(http.StatusForbidden, "host_only", "Only the host can manage the library."))
			return
		}
		var in struct {
			Action  string `json:"action"`
			MediaID string `json:"mediaId"`
			URL     string `json:"url"`
			Title   string `json:"title"`
		}
		if err := decodeJSON(r, &in, 16<<10); err != nil {
			writeError(w, err)
			return
		}
		switch in.Action {
		case "rescan":
			res, err := h.store.ScanLibrary(r.Context())
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"scan": res, "library": h.store.LibraryPayload(r.Context(), roomID)})
			return
		case "delete":
			if !isOwner {
				writeError(w, newRoomError(http.StatusForbidden, "owner_only", "Only the site owner can delete videos."))
				return
			}
			if err := h.store.DeleteMedia(r.Context(), in.MediaID); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "library": h.store.LibraryPayload(r.Context(), roomID)})
			return
		case "youtube":
			rec, err := h.store.UpsertYouTubeVideo(r.Context(), in.URL, in.Title)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"mediaId": rec.ID, "library": h.store.LibraryPayload(r.Context(), roomID)})
			return
		default:
			writeError(w, newRoomError(http.StatusBadRequest, "bad_action", "Unknown library action."))
			return
		}
	}
	writeError(w, newRoomError(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
}

func (h *Handler) handleRoomEnrich(w http.ResponseWriter, r *http.Request, roomID, tok string, isOwner bool) {
	if err := checkSameOrigin(r); err != nil {
		writeError(w, err)
		return
	}
	ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
	if err != nil {
		writeError(w, err)
		return
	}
	if !h.store.isHostOrOwner(ms) {
		writeError(w, newRoomError(http.StatusForbidden, "host_only", "Only the host can look up movie details."))
		return
	}
	if r.Method == http.MethodDelete {
		if err := h.store.ForgetMediaMeta(r.Context(), r.URL.Query().Get("media")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	var in struct {
		MediaID string `json:"mediaId"`
	}
	if err := decodeJSON(r, &in, 8<<10); err != nil {
		writeError(w, err)
		return
	}
	meta, err := h.store.EnrichMedia(r.Context(), in.MediaID)
	var re *RoomError
	if errors.As(err, &re) && re.Code == "enrich_failed" && re.Status == http.StatusNotFound {
		// Finding nothing is an answer, not a fault for the browser's console.
		writeJSON(w, http.StatusOK, re)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"meta": meta})
}

func (h *Handler) handleRoomUpload(w http.ResponseWriter, r *http.Request, roomID, tok string, isOwner bool) {
	if err := checkSameOrigin(r); err != nil {
		writeError(w, err)
		return
	}
	ms, err := h.store.RequireMembership(r.Context(), roomID, tok, isOwner)
	if err != nil {
		writeError(w, err)
		return
	}
	if !h.store.isHostOrOwner(ms) {
		writeError(w, newRoomError(http.StatusForbidden, "host_only", "Only the host can upload media."))
		return
	}
	if !isOwner {
		writeError(w, newRoomError(http.StatusForbidden, "owner_only", "Uploading to the library requires owner sign-in."))
		return
	}
	switch r.Method {
	case http.MethodPut, http.MethodPost:
		h.processUploadStream(w, r, ms.Room.mediaID)
		return
	case http.MethodDelete:
		mediaID := r.URL.Query().Get("media")
		idx, err := strconv.Atoi(r.URL.Query().Get("index"))
		if err != nil {
			writeError(w, newRoomError(http.StatusBadRequest, "bad_index", "Invalid subtitle track index."))
			return
		}
		if err := h.store.DeleteSubtitle(r.Context(), mediaID, idx); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeError(w, newRoomError(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
}

// handleCLIUpload handles POST/PUT /watch/api/upload accepting EITHER owner ec_admin
// session OR a scoped bearer token (`watch:upload`).
func (h *Handler) handleCLIUpload(w http.ResponseWriter, r *http.Request) {
	authorized := h.isOwner(r.Context())
	if authorized {
		// The owner's cookie comes along from other pages too; a token doesn't.
		if err := checkSameOrigin(r); err != nil {
			writeError(w, err)
			return
		}
	} else {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if raw, ok := strings.CutPrefix(auth, "Bearer "); ok && strings.TrimSpace(raw) != "" && h.verifyUploadToken != nil {
			okTok, err := h.verifyUploadToken(r.Context(), strings.TrimSpace(raw))
			if err == nil && okTok {
				authorized = true
			}
		}
	}
	if !authorized {
		writeError(w, newRoomError(http.StatusUnauthorized, "unauthorized", "Owner session or watch:upload bearer token required."))
		return
	}
	h.processUploadStream(w, r, "")
}

func (h *Handler) processUploadStream(w http.ResponseWriter, r *http.Request, fallbackMediaID string) {
	// Large uploads over slow/spotty links easily exceed http.Server's 15s
	// ReadTimeout. Switch to a rolling 60s per-read idle deadline instead so
	// active slow uploads finish cleanly while dead sockets still time out.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(60 * time.Second))
	body := &rollingDeadlineReader{r: r.Body, rc: rc, idle: 60 * time.Second}

	q := r.URL.Query()
	name := q.Get("name")
	targetMedia := q.Get("media")
	lang := q.Get("lang")
	var reader io.Reader = body
	declaredSize := r.ContentLength

	// Support both raw PUT/POST body (?name=Movie.mp4) and multipart/form-data.
	if ct := r.Header.Get("Content-Type"); strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
		r.Body = io.NopCloser(body)
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, newRoomError(http.StatusBadRequest, "bad_multipart", "Invalid multipart upload."))
			return
		}
		var found bool
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				writeError(w, newRoomError(http.StatusBadRequest, "bad_multipart", "Malformed upload stream."))
				return
			}
			if part.FileName() != "" {
				if name == "" {
					name = part.FileName()
				}
				reader = part
				declaredSize = -1
				found = true
				break
			}
			_ = part.Close()
		}
		if !found {
			writeError(w, newRoomError(http.StatusBadRequest, "empty_upload", "No file found in upload."))
			return
		}
	}

	// Subtitles belong to the video they are named after. Only those that name
	// none go to the one on screen: a film and its subtitles sent together would
	// otherwise be parted, and the film on screen lose a track of its own.
	if targetMedia == "" && fallbackMediaID != "" && subtitleExts[strings.ToLower(extOf(name))] &&
		h.store.videoNamedLike(r.Context(), CleanUploadName(name)) == "" {
		targetMedia = fallbackMediaID
	}

	res, err := h.store.SaveUpload(r.Context(), name, targetMedia, lang, reader, declaredSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func extOf(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

// rollingDeadlineReader extends the socket read deadline on each forward read
// so legitimate large uploads over low-bandwidth connections never hit the
// server's short ReadTimeout, while stalled/dead connections still drop.
type rollingDeadlineReader struct {
	r    io.Reader
	rc   *http.ResponseController
	idle time.Duration
}

func (rr *rollingDeadlineReader) Read(p []byte) (int, error) {
	n, err := rr.r.Read(p)
	if n > 0 {
		_ = rr.rc.SetReadDeadline(time.Now().Add(rr.idle))
	}
	return n, err
}

func (h *Handler) handleRoomMedia(w http.ResponseWriter, r *http.Request, roomID, tok string, isOwner bool, mediaTail string) {
	if !isOwner {
		ms, err := h.store.RequireMembership(r.Context(), roomID, tok, false)
		if err != nil || !ms.Member.Approved {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}
	parts := strings.Split(strings.Trim(mediaTail, "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	mediaID := parts[0]
	rest := parts[1:]
	if !IsMediaID(mediaID) {
		http.NotFound(w, r)
		return
	}
	rec, ok := h.store.GetMediaRecord(r.Context(), mediaID)
	if ok && rec.Kind == "youtube" && rest[0] == "poster" && h.store.youTubePoster != nil {
		h.store.youTubePoster(rec.YouTubeID, w, r)
		return
	}
	if !ok || rec.Kind == "youtube" {
		http.NotFound(w, r)
		return
	}

	if rest[0] == "captions" && len(rest) == 2 {
		idx, err := strconv.Atoi(rest[1])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		vtt, ok := h.store.ReadCaptionsVTT(rec, idx)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, vtt)
		return
	}

	absPath, ext, ok := h.store.ResolveMediaFile(rec, rest)
	if !ok {
		http.NotFound(w, r)
		return
	}
	cacheControl := "private, max-age=3600"
	if rest[0] == "hls" && strings.HasSuffix(strings.ToLower(ext), ".m3u8") {
		cacheControl = "private, max-age=60"
	}
	h.store.ServeMediaFile(w, r, absPath, ext, cacheControl)
}

func (h *Handler) handleAdmin(w http.ResponseWriter, r *http.Request) {
	// Strictly owner ec_admin only! Guest cookie has ZERO access to /watch/api/admin.
	if !h.isOwner(r.Context()) {
		writeError(w, newRoomError(http.StatusUnauthorized, "owner_required", "Owner sign-in required."))
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, h.store.AdminState(r.Context()))
		return
	case http.MethodPost:
		if err := checkSameOrigin(r); err != nil {
			writeError(w, err)
			return
		}
		var in struct {
			Action     string  `json:"action"`
			Locked     bool    `json:"locked"`
			RoomID     string  `json:"roomId"`
			MemberID   string  `json:"memberId"`
			MediaID    string  `json:"mediaId"`
			QuotaGB    float64 `json:"quotaGB"`
			EmptyHours int     `json:"emptyHours"`
			IdleHours  int     `json:"idleHours"`
		}
		if err := decodeJSON(r, &in, 16<<10); err != nil {
			writeError(w, err)
			return
		}
		switch in.Action {
		case "setLock":
			if err := h.store.SetSiteLocked(r.Context(), in.Locked); err != nil {
				writeError(w, err)
				return
			}
		case "kick":
			if err := h.store.KickMember(r.Context(), in.RoomID, in.MemberID, false); err != nil {
				writeError(w, err)
				return
			}
		case "approve":
			if err := h.store.ApproveMember(r.Context(), in.RoomID, in.MemberID); err != nil {
				writeError(w, err)
				return
			}
		case "transferHost":
			if err := h.store.TransferHost(r.Context(), in.RoomID, in.MemberID); err != nil {
				writeError(w, err)
				return
			}
		case "closeRoom":
			if err := h.store.CloseRoom(r.Context(), in.RoomID); err != nil {
				writeError(w, err)
				return
			}
		case "closeAll":
			h.store.CloseAllRooms(r.Context())
		case "setQuota":
			if err := h.store.SetQuotaGB(r.Context(), in.QuotaGB); err != nil {
				writeError(w, err)
				return
			}
		case "setRetention":
			if _, err := h.store.SetRetentionConfig(r.Context(), RetentionConfig{EmptyHours: in.EmptyHours, IdleHours: in.IdleHours}); err != nil {
				writeError(w, err)
				return
			}
		case "rescan":
			if _, err := h.store.ScanLibrary(r.Context()); err != nil {
				writeError(w, err)
				return
			}
		case "prune":
			h.store.PruneStaleRooms(r.Context(), NowMS())
		case "deleteMedia":
			if err := h.store.DeleteMedia(r.Context(), in.MediaID); err != nil {
				writeError(w, err)
				return
			}
		default:
			writeError(w, newRoomError(http.StatusBadRequest, "bad_action", "Unknown admin action."))
			return
		}
		writeJSON(w, http.StatusOK, h.store.AdminState(r.Context()))
		return
	}
	writeError(w, newRoomError(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
}
