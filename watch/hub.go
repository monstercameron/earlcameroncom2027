//go:build !js || !wasm

package watch

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

const (
	maxRingEvents    = 128
	reactionWindowMS = 2000
	reactionBurstMax = 16
	typingCooldownMS = 1000
	// One person's messages in a window. Nobody types this fast for long, and
	// every message costs each phone in the room some work.
	chatWindowMS    = 10_000
	chatBurstMax    = 10
	askAgainAfterMS = 10_000
	offlineForgetMS = 10 * 60 * 1000

	// What waits for a viewer whose connection is slower than the room. Past
	// subQueueBusy reactions and typing are left out for them; when it is full
	// they are cut off, and catch up when they reconnect.
	subQueue     = 128
	subQueueBusy = subQueue * 3 / 4
	// A reaction this old belongs to a moment that has passed.
	reactionReplayMS = 5000
)

// SSEEvent is a serialized server-sent event for a room stream.
type SSEEvent struct {
	ID       int64
	Event    string
	Data     []byte
	TargetID string // optional: if non-empty, delivered only to this memberID
	// StateChange marks room-wide state updates so each subscriber gets a personalized snapshot/state.
	StateChange bool
	at          int64
}

// fleeting events are worth nothing a moment later.
func (ev SSEEvent) fleeting() bool { return ev.Event == "typing" || ev.Event == "reaction" }

type subscriber struct {
	id       uint64
	memberID string
	isOwner  bool
	ch       chan SSEEvent
}

type pauseMark struct {
	memberID string
	revision int64
}

type wantEntry struct {
	at       int64
	revision int64
}

type healthEntry struct {
	mediaID string
	level   string
}

type roomRing struct {
	nextID int64
	events []SSEEvent
}

// Hub manages real-time SSE fanout, Last-Event-ID catch-up buffers, online presence,
// and ephemeral room signals (reactions, typing, buffering, device health, Ask Host).
type Hub struct {
	mu           sync.RWMutex
	nextSubID    uint64
	subs         map[string]map[uint64]*subscriber
	rings        map[string]*roomRing
	openSubs     map[uint64]chan struct{}
	online       map[string]int
	offlineSince map[string]int64
	buffering    map[string]string // memberID -> mediaID
	health       map[string]healthEntry
	pausers      map[string]pauseMark            // roomID -> pauseMark
	wants        map[string]map[string]wantEntry // roomID -> memberID -> wantEntry
	reactionRate map[string][]int64
	chatRate     map[string][]int64
	typingRate   map[string]int64
}

// NewHub creates a fresh in-memory Screening Room real-time hub.
func NewHub() *Hub {
	return &Hub{
		subs:         make(map[string]map[uint64]*subscriber),
		rings:        make(map[string]*roomRing),
		openSubs:     make(map[uint64]chan struct{}),
		online:       make(map[string]int),
		offlineSince: make(map[string]int64),
		buffering:    make(map[string]string),
		health:       make(map[string]healthEntry),
		pausers:      make(map[string]pauseMark),
		wants:        make(map[string]map[string]wantEntry),
		reactionRate: make(map[string][]int64),
		chatRate:     make(map[string][]int64),
		typingRate:   make(map[string]int64),
	}
}

// SubscribeOpen registers a Waiting Room listener notified when the site unlocks.
func (h *Hub) SubscribeOpen() (<-chan struct{}, func()) {
	h.mu.Lock()
	h.nextSubID++
	id := h.nextSubID
	ch := make(chan struct{}, 1)
	h.openSubs[id] = ch
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.openSubs, id)
		h.mu.Unlock()
	}
}

// BroadcastSiteOpen wakes all Waiting Room SSE connections.
func (h *Hub) BroadcastSiteOpen() {
	h.mu.RLock()
	for _, ch := range h.openSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	h.mu.RUnlock()
}

// SubscribeRoom attaches a live SSE client to roomID.
// Returns the event channel, a replay of missed events after lastEventID, and an unsubscribe func.
// The channel is closed when the room is gone, or the client fell too far behind.
func (h *Hub) SubscribeRoom(roomID, memberID string, isOwner bool, lastEventID int64) (<-chan SSEEvent, []SSEEvent, func()) {
	ch, replay, _, unsub := h.subscribe(roomID, memberID, isOwner, lastEventID)
	return ch, replay, unsub
}

// subscribe is SubscribeRoom that also says which event was the latest when the
// client was attached: everything after it comes through the channel.
func (h *Hub) subscribe(roomID, memberID string, isOwner bool, lastEventID int64) (<-chan SSEEvent, []SSEEvent, int64, func()) {
	h.mu.Lock()
	h.nextSubID++
	id := h.nextSubID
	sub := &subscriber{
		id:       id,
		memberID: memberID,
		isOwner:  isOwner,
		ch:       make(chan SSEEvent, subQueue),
	}
	if h.subs[roomID] == nil {
		h.subs[roomID] = make(map[uint64]*subscriber)
	}
	h.subs[roomID][id] = sub
	var wentOnline bool
	var otherListeners bool
	if memberID != "" {
		h.online[memberID]++
		wentOnline = h.online[memberID] == 1
		delete(h.offlineSince, memberID)
		otherListeners = len(h.subs[roomID]) > 1
	}
	var replay []SSEEvent
	var latest int64
	if ring := h.rings[roomID]; ring != nil {
		latest = ring.nextID
		if lastEventID > 0 {
			now := NowMS()
			for _, ev := range ring.events {
				if ev.Event == "reaction" && now-ev.at > reactionReplayMS {
					continue
				}
				if ev.ID > lastEventID && (ev.TargetID == "" || ev.TargetID == memberID) {
					replay = append(replay, ev)
				}
			}
		}
	}
	h.mu.Unlock()

	if wentOnline && otherListeners {
		h.BroadcastState(roomID)
	}

	unsub := sync.OnceFunc(func() {
		var wentOffline, clearedBuffering bool
		var remaining int
		h.mu.Lock()
		if m := h.subs[roomID]; m != nil {
			delete(m, id)
			remaining = len(m)
			if remaining == 0 {
				delete(h.subs, roomID)
			}
		}
		if memberID != "" {
			if n := h.online[memberID] - 1; n > 0 {
				h.online[memberID] = n
			} else {
				delete(h.online, memberID)
				h.offlineSince[memberID] = NowMS()
				wentOffline = true
				if _, ok := h.buffering[memberID]; ok {
					delete(h.buffering, memberID)
					clearedBuffering = true
				}
			}
		}
		h.mu.Unlock()

		if wentOffline && remaining > 0 {
			h.PublishJSON(roomID, "typing", map[string]any{
				"memberId": memberID,
				"on":       false,
				"at":       NowMS(),
			}, "")
			if clearedBuffering {
				h.BroadcastState(roomID)
			} else {
				// Debounce brief hiccups/refreshes before marking someone away.
				time.AfterFunc(2*time.Second, func() {
					if !h.IsOnline(memberID) && h.HasListeners(roomID) {
						h.BroadcastState(roomID)
					}
				})
			}
		}
	})
	return sub.ch, replay, latest, unsub
}

// PublishJSON broadcasts a JSON event to a room (or single TargetID) and records it in the catch-up ring.
func (h *Hub) PublishJSON(roomID, event string, payload any, targetID string) int64 {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0
	}
	return h.publish(roomID, SSEEvent{Event: event, Data: raw, TargetID: targetID})
}

// BroadcastState notifies all connected room clients that shared state changed.
func (h *Hub) BroadcastState(roomID string) int64 {
	return h.publish(roomID, SSEEvent{Event: "state", StateChange: true})
}

func (h *Hub) publish(roomID string, ev SSEEvent) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	ring := h.rings[roomID]
	if ring == nil {
		if ev.StateChange && len(h.subs[roomID]) == 0 {
			return 0 // nobody to tell, and the room may just have closed
		}
		// IDs go on from the time, so that they still rise after a restart and a
		// viewer who comes back with an old one misses nothing.
		ring = &roomRing{nextID: NowMS()}
		h.rings[roomID] = ring
	}
	ring.nextID++
	ev.ID = ring.nextID
	ev.at = NowMS()
	// Only cache concrete non-ephemeral events (skip typing; state changes are served fresh on reconnect).
	if ev.Event != "typing" && !ev.StateChange {
		ring.events = append(ring.events, ev)
		if len(ring.events) > maxRingEvents {
			ring.events = ring.events[len(ring.events)-maxRingEvents:]
		}
	}
	// Sent while the lock is held, so that everyone gets events in order. No send
	// waits: one stalled phone must not hold up the room.
	for id, s := range h.subs[roomID] {
		if ev.TargetID != "" && s.memberID != ev.TargetID {
			continue
		}
		if ev.fleeting() && len(s.ch) >= subQueueBusy {
			continue
		}
		select {
		case s.ch <- ev:
		default:
			// Leaving out a message, a kick or the room's end would go unnoticed.
			// Cut off, they reconnect to a fresh snapshot.
			h.cutOff(roomID, id)
		}
	}
	return ev.ID
}

// LatestEventID returns the most recent event ID issued for roomID.
func (h *Hub) LatestEventID(roomID string) int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if ring := h.rings[roomID]; ring != nil {
		return ring.nextID
	}
	return 0
}

// HasListeners reports whether at least one SSE client is currently connected to roomID.
func (h *Hub) HasListeners(roomID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[roomID]) > 0
}

// ConnectedCount returns how many people are in roomID now. Someone with two
// tabs open counts as one.
func (h *Hub) ConnectedCount(roomID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := make(map[string]bool, len(h.subs[roomID]))
	for _, s := range h.subs[roomID] {
		seen[s.memberID] = true
	}
	return len(seen)
}

// TotalOnlineViewers returns the number of unique online members across all rooms.
func (h *Hub) TotalOnlineViewers() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.online)
}

// ActiveRoomIDs returns all room IDs with at least one connected listener.
func (h *Hub) ActiveRoomIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, 0, len(h.subs))
	for id, m := range h.subs {
		if len(m) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// IsOnline reports whether memberID currently has at least one active SSE connection.
func (h *Hub) IsOnline(memberID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.online[memberID] > 0
}

// RecordReaction rate-limits and constructs a new Reaction.
func (h *Hub) RecordReaction(memberID, emoji string, now int64) (Reaction, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.reactionRate[memberID]
	kept := prev[:0]
	for _, ts := range prev {
		if now-ts < reactionWindowMS {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= reactionBurstMax {
		h.reactionRate[memberID] = kept
		return Reaction{}, false
	}
	kept = append(kept, now)
	h.reactionRate[memberID] = kept
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return Reaction{
		ID:       hex.EncodeToString(buf[:]),
		AuthorID: memberID,
		Emoji:    emoji,
		At:       now,
	}, true
}

// AllowChat counts a message of memberID's. When they have sent too many in a
// short while it isn't counted, and wait is how many milliseconds until the next
// one can go.
func (h *Hub) AllowChat(memberID string, now int64) (wait int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	kept := h.chatRate[memberID][:0]
	for _, ts := range h.chatRate[memberID] {
		if now-ts < chatWindowMS {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= chatBurstMax {
		wait = kept[0] + chatWindowMS - now
	} else {
		kept = append(kept, now)
	}
	h.chatRate[memberID] = kept
	return wait
}

// AllowTyping rate-limits typing pings to 1/sec.
func (h *Hub) AllowTyping(memberID string, on bool, now int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !on {
		delete(h.typingRate, memberID)
		return true
	}
	if last := h.typingRate[memberID]; now-last < typingCooldownMS {
		return false
	}
	h.typingRate[memberID] = now
	return true
}

// SetBuffering updates a member's buffering state; returns true if changed.
func (h *Hub) SetBuffering(memberID, mediaID string, on bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if on {
		if h.buffering[memberID] == mediaID {
			return false
		}
		h.buffering[memberID] = mediaID
		return true
	}
	if _, ok := h.buffering[memberID]; !ok {
		return false
	}
	delete(h.buffering, memberID)
	return true
}

// SetHealth updates a member's reported playback health; returns true if changed.
func (h *Hub) SetHealth(memberID, mediaID, level string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if prev, ok := h.health[memberID]; ok && prev.mediaID == mediaID && prev.level == level {
		return false
	}
	h.health[memberID] = healthEntry{mediaID: mediaID, level: level}
	return true
}

// MemberHealth returns "struggling" if memberID reported struggling on mediaID.
func (h *Hub) MemberHealth(memberID, mediaID string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if e, ok := h.health[memberID]; ok && e.mediaID == mediaID && e.level == "struggling" {
		return "struggling"
	}
	return ""
}

// BufferingMembers returns member IDs currently buffering on mediaID.
func (h *Hub) BufferingMembers(members []RoomMember, mediaID string) []string {
	if mediaID == "" {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []string
	for _, m := range members {
		if h.buffering[m.ID] == mediaID {
			out = append(out, m.ID)
		}
	}
	return out
}

// SetPausedBy remembers which non-host viewer paused the room at revision.
func (h *Hub) SetPausedBy(roomID, memberID string, revision int64) {
	h.mu.Lock()
	h.pausers[roomID] = pauseMark{memberID: memberID, revision: revision}
	h.mu.Unlock()
}

// PausedByName returns the name of the viewer who paused at this revision, if applicable.
func (h *Hub) PausedByName(roomID string, playing bool, revision int64, members []RoomMember) string {
	if playing {
		return ""
	}
	h.mu.RLock()
	mark, ok := h.pausers[roomID]
	h.mu.RUnlock()
	if !ok || mark.revision != revision {
		return ""
	}
	for _, m := range members {
		if m.ID == mark.memberID {
			return m.Name
		}
	}
	return ""
}

// RecordNudge records a viewer asking the host to press play; returns true if accepted.
func (h *Hub) RecordNudge(roomID, memberID string, revision, now int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.wants[roomID]
	if m == nil {
		m = make(map[string]wantEntry)
		h.wants[roomID] = m
	}
	if prev, ok := m[memberID]; ok && prev.revision == revision && now-prev.at < askAgainAfterMS {
		return false
	}
	m[memberID] = wantEntry{at: now, revision: revision}
	return true
}

// WantPlayFor computes the personalized WantPlay state for viewerID.
// Entries are scoped to the current playback revision, so replay asks at the
// end of a playing video stay visible until the host starts/restarts (bumping revision).
func (h *Hub) WantPlayFor(roomID, viewerID string, _ bool, revision int64, members []RoomMember) *WantPlay {
	h.mu.RLock()
	m := h.wants[roomID]
	if len(m) == 0 {
		h.mu.RUnlock()
		return nil
	}
	nameByID := make(map[string]string, len(members))
	for _, mb := range members {
		nameByID[mb.ID] = mb.Name
	}
	var names []string
	var mine bool
	var latest int64
	for askerID, req := range m {
		if req.revision != revision {
			continue
		}
		name, ok := nameByID[askerID]
		if !ok {
			continue
		}
		if req.at > latest {
			latest = req.at
		}
		if askerID == viewerID {
			mine = true
		} else {
			names = append(names, name)
		}
	}
	h.mu.RUnlock()
	if latest == 0 {
		return nil
	}
	return &WantPlay{Names: names, Mine: mine, Ping: latest}
}

// ForgetMember clears ephemeral maps for a removed member.
func (h *Hub) ForgetMember(roomID, memberID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.health, memberID)
	delete(h.buffering, memberID)
	delete(h.online, memberID)
	delete(h.offlineSince, memberID)
	delete(h.reactionRate, memberID)
	delete(h.chatRate, memberID)
	delete(h.typingRate, memberID)
	if w := h.wants[roomID]; w != nil {
		delete(w, memberID)
	}
}

// ForgetRoom clears all ephemeral room state when a room closes.
func (h *Hub) ForgetRoom(roomID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.rings, roomID)
	delete(h.pausers, roomID)
	delete(h.wants, roomID)
	for id := range h.subs[roomID] {
		h.cutOff(roomID, id)
	}
}

// cutOff ends one client's stream after what is already queued for it. The
// caller holds the lock.
func (h *Hub) cutOff(roomID string, id uint64) {
	if sub := h.subs[roomID][id]; sub != nil {
		close(sub.ch)
		delete(h.subs[roomID], id)
		if len(h.subs[roomID]) == 0 {
			delete(h.subs, roomID)
		}
	}
}

// Sweep prunes expired rate-limit entries and stale offline member telemetry.
func (h *Hub) Sweep(now int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, times := range h.reactionRate {
		if len(times) == 0 || now-times[len(times)-1] > 10_000 {
			delete(h.reactionRate, id)
		}
	}
	for id, times := range h.chatRate {
		if len(times) == 0 || now-times[len(times)-1] >= chatWindowMS {
			delete(h.chatRate, id)
		}
	}
	for id, since := range h.offlineSince {
		if now-since > offlineForgetMS {
			delete(h.offlineSince, id)
			delete(h.health, id)
			delete(h.buffering, id)
		}
	}
	for roomID := range h.pausers {
		if len(h.subs[roomID]) == 0 {
			delete(h.pausers, roomID)
		}
	}
	for roomID := range h.wants {
		if len(h.subs[roomID]) == 0 {
			delete(h.wants, roomID)
		}
	}
}

// NowMS returns the current Unix timestamp in milliseconds.
func NowMS() int64 {
	return time.Now().UnixMilli()
}
