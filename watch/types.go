// Package watch implements the Screening Room synchronized watch-party backend
// and shared client/server playback, subtitle, and room primitives.
package watch

import (
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Reactions is the curated emoji reaction palette for watch parties.
var Reactions = []string{
	"❤️", "😂", "🔥", "👏", "😮", "😭", "💀", "🤯",
	"👀", "😱", "😍", "🎉", "👍", "💯", "🍿", "🤡",
}

// MaxMessageRunes is the longest chat message. The composer stops there too, so
// nobody loses the end of what they wrote.
const MaxMessageRunes = 500

// IsReaction reports whether emoji is one of Reactions. A reaction is drawn on
// everyone's screen, so it can't be a text of the sender's choosing.
func IsReaction(emoji string) bool { return slices.Contains(Reactions, emoji) }

// ControlMode controls who may play, pause, and seek a room.
type ControlMode string

const (
	// ControlDefault lets anyone pause; only the host (or owner) plays and seeks.
	ControlDefault ControlMode = "default"
	// ControlStrictHost restricts play, pause, and seek exclusively to the host (or owner).
	ControlStrictHost ControlMode = "strict_host"
	// ControlShared lets any approved member play, pause, and seek.
	ControlShared ControlMode = "shared"
)

// ValidControlMode reports whether m is a recognized room control mode.
func ValidControlMode(m ControlMode) bool {
	return m == ControlDefault || m == ControlStrictHost || m == ControlShared
}

// Playback is the server-anchored timeline state for a room.
type Playback struct {
	Playing  bool    `json:"playing"`
	Position float64 `json:"position"`
	AnchorAt int64   `json:"anchorAt"`
	Revision int64   `json:"revision"`
}

// PlaybackPosition computes where a room's playback currently is (in seconds)
// given a server-aligned timestamp nowMS and video duration.
func PlaybackPosition(p Playback, nowMS int64, duration float64) float64 {
	elapsed := 0.0
	if p.Playing && nowMS > p.AnchorAt {
		elapsed = float64(nowMS-p.AnchorAt) / 1000.0
	}
	pos := p.Position + elapsed
	if pos < 0 || math.IsNaN(pos) || math.IsInf(pos, 0) {
		pos = 0
	}
	if duration > 0 && pos > duration {
		pos = duration
	}
	return pos
}

// CaptionRef describes one selectable subtitle track on a media item.
type CaptionRef struct {
	File  string `json:"file,omitempty"`
	Lang  string `json:"lang"`
	Label string `json:"label"`
	Sig   string `json:"sig,omitempty"`
}

// MediaCompat describes direct browser playback compatibility.
type MediaCompat string

const (
	CompatUniversal MediaCompat = "universal"
	CompatLimited   MediaCompat = "limited"
	CompatConvert   MediaCompat = "convert"
)

// MediaInfo is the public room/library view of a video.
type MediaInfo struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	MetaVersion     string       `json:"metaVersion,omitempty"`
	Duration        float64      `json:"duration"`
	Kind            string       `json:"kind"` // "file", "hls", or "youtube"
	Version         string       `json:"version,omitempty"`
	Entry           string       `json:"entry,omitempty"` // "file" or "hls/master.m3u8"
	CaptionsVersion string       `json:"captionsVersion,omitempty"`
	Width           int          `json:"width"`
	Height          int          `json:"height"`
	VCodec          string       `json:"vcodec,omitempty"`
	ACodec          string       `json:"acodec,omitempty"`
	Container       string       `json:"container,omitempty"`
	Size            int64        `json:"size"`
	Bitrate         int64        `json:"bitrate"`
	Compat          MediaCompat  `json:"compat"`
	Notes           []string     `json:"notes,omitempty"`
	Captions        []CaptionRef `json:"captions,omitempty"`
	HasPoster       bool         `json:"hasPoster"`
	YouTubeID       string       `json:"youtubeId,omitempty"`
	Described       bool         `json:"described,omitempty"`
	Faststart       bool         `json:"faststart,omitempty"`
	Bookmark        float64      `json:"bookmark,omitempty"`
}

// MediaMeta holds AI-enriched details for a movie or episode.
type MediaMeta struct {
	Title        string       `json:"title,omitempty"`
	Kind         string       `json:"kind,omitempty"` // movie, episode, show, other
	Year         int          `json:"year,omitempty"`
	Series       string       `json:"series,omitempty"`
	Season       int          `json:"season,omitempty"`
	Episode      int          `json:"episode,omitempty"`
	EpisodeTitle string       `json:"episodeTitle,omitempty"`
	Synopsis     string       `json:"synopsis,omitempty"`
	Genres       []string     `json:"genres,omitempty"`
	Directors    []string     `json:"directors,omitempty"`
	Cast         []CastMember `json:"cast,omitempty"`
	Rating       string       `json:"rating,omitempty"`
	Network      string       `json:"network,omitempty"`
	Language     string       `json:"language,omitempty"`
	Runtime      int          `json:"runtime,omitempty"`
	Confidence   string       `json:"confidence,omitempty"`
	FetchedAt    int64        `json:"fetchedAt,omitempty"`
	Model        string       `json:"model,omitempty"`
}

// CastMember is one cast credit in MediaMeta.
type CastMember struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// RoomMember is one participant in a Screening Room.
type RoomMember struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Approved bool   `json:"approved"`
	Online   bool   `json:"online,omitempty"`
	Health   string `json:"health,omitempty"` // "", "ok", "struggling"
}

// RoomMessage is a chat message inside a room.
type RoomMessage struct {
	ID             int64    `json:"id"`
	AuthorID       string   `json:"authorId"`
	AuthorName     string   `json:"authorName,omitempty"`
	Text           string   `json:"text"`
	SentAt         int64    `json:"sentAt"`
	ReplyToID      int64    `json:"replyToId,omitempty"`
	VideoTimestamp *float64 `json:"videoTimestamp,omitempty"`
	Spoiler        bool     `json:"spoiler,omitempty"`
}

// Reaction is an ephemeral emoji burst relayed to connected viewers.
type Reaction struct {
	ID       string `json:"id"`
	AuthorID string `json:"authorId"`
	Emoji    string `json:"emoji"`
	At       int64  `json:"at"`
}

// WantPlay summarizes viewers asking the host to start playback.
type WantPlay struct {
	Names []string `json:"names"`
	Mine  bool     `json:"mine"`
	Ping  int64    `json:"ping"`
}

// RoomSnapshot is the full room state sent on join/connect/reconnect.
type RoomSnapshot struct {
	ID              string        `json:"id"`
	YouID           string        `json:"youId"`
	YouApproved     bool          `json:"youApproved"`
	IsOwner         bool          `json:"isOwner"`
	HostID          string        `json:"hostId"`
	ControlMode     ControlMode   `json:"controlMode"`
	HasPin          bool          `json:"hasPin"`
	RequireApproval bool          `json:"requireApproval"`
	Members         []RoomMember  `json:"members"`
	Pending         []RoomMember  `json:"pending,omitempty"`
	Removed         []RoomMember  `json:"removed,omitempty"`  // for the host: who can't come back; ID is what "allowBack" takes
	HostAway        bool          `json:"hostAway,omitempty"` // nobody who runs the room is connected
	Messages        []RoomMessage `json:"messages,omitempty"`
	Media           *MediaInfo    `json:"media"`
	Playback        Playback      `json:"playback"`
	PausedBy        string        `json:"pausedBy,omitempty"`
	Buffering       []string      `json:"buffering,omitempty"`
	WantPlay        *WantPlay     `json:"wantPlay,omitempty"`
	ServerTime      int64         `json:"serverTime"`
}

// RoomCommand is a client action posted to POST /watch/api/rooms/{code}.
type RoomCommand struct {
	Type            string      `json:"type"`
	Position        float64     `json:"position,omitempty"`
	Restart         bool        `json:"restart,omitempty"`
	MediaID         string      `json:"mediaId,omitempty"`
	URL             string      `json:"url,omitempty"`
	Title           string      `json:"title,omitempty"`
	Duration        float64     `json:"duration,omitempty"`
	Level           string      `json:"level,omitempty"`
	On              bool        `json:"on,omitempty"`
	Text            string      `json:"text,omitempty"`
	ReplyToID       int64       `json:"replyToId,omitempty"`
	VideoTimestamp  *float64    `json:"videoTimestamp,omitempty"`
	Spoiler         bool        `json:"spoiler,omitempty"`
	Emoji           string      `json:"emoji,omitempty"`
	ControlMode     ControlMode `json:"controlMode,omitempty"`
	MemberID        string      `json:"memberId,omitempty"`
	Approve         bool        `json:"approve,omitempty"`
	Pin             string      `json:"pin,omitempty"`
	RequireApproval *bool       `json:"requireApproval,omitempty"`
}

// OwnedRoom summarizes a room for the lobby quick-rejoin list.
type OwnedRoom struct {
	ID              string      `json:"id"`
	People          int         `json:"people"`
	Online          int         `json:"online"`
	Owned           bool        `json:"owned"`            // the caller may close it
	Member          bool        `json:"member,omitempty"` // the caller has joined it
	VideoTitle      string      `json:"videoTitle,omitempty"`
	Playing         bool        `json:"playing"`
	HasPin          bool        `json:"hasPin"`
	RequireApproval bool        `json:"requireApproval"`
	ControlMode     ControlMode `json:"controlMode"`
}

// LobbyStatus is returned by GET /watch/api/status.
type LobbyStatus struct {
	SiteLocked bool        `json:"siteLocked"`
	IsOwner    bool        `json:"isOwner"`
	Rooms      []OwnedRoom `json:"rooms"`
	ServerTime int64       `json:"serverTime"`
	MediaCount int         `json:"mediaCount"` // for the owner; 0 to others
	HasGlimmer bool        `json:"hasGlimmer"` // for the owner
	NeedsPin   bool        `json:"needsPin,omitempty"` // the room asked about with ?code= will want a PIN
}

// LibraryPayload is returned by GET /watch/api/rooms/{code}/library.
type LibraryPayload struct {
	Items      []MediaInfo `json:"items"`
	UsedBytes  int64       `json:"usedBytes"`
	QuotaBytes int64       `json:"quotaBytes"`
	MaxUpload  int64       `json:"maxUpload"`
	HasGlimmer bool        `json:"hasGlimmer"`
}

// RetentionConfig holds empty and idle room retention thresholds in hours.
type RetentionConfig struct {
	EmptyHours int `json:"emptyHours"`
	IdleHours  int `json:"idleHours"`
}

// AdminMember is one member row on /watch/admin.
type AdminMember struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     bool   `json:"host"`
	Online   bool   `json:"online"`
	Approved bool   `json:"approved"`
}

// AdminRoom is one room row on /watch/admin.
type AdminRoom struct {
	ID              string        `json:"id"`
	Custom          bool          `json:"custom"`
	HostID          string        `json:"hostId"`
	ControlMode     ControlMode   `json:"controlMode"`
	HasPin          bool          `json:"hasPin"`
	RequireApproval bool          `json:"requireApproval"`
	Video           string        `json:"video,omitempty"`
	Playing         bool          `json:"playing"`
	Position        float64       `json:"position"`
	Duration        float64       `json:"duration"`
	LastActiveAt    int64         `json:"lastActiveAt"`
	Empty           bool          `json:"empty"`
	Stale           bool          `json:"stale"`
	Members         []AdminMember `json:"members"`
	Removed         []RoomMember  `json:"removed,omitempty"` // who can't come back; ID is what AllowBack takes
}

// AdminState is returned by GET /watch/api/admin and used by /watch/admin UI.
type AdminState struct {
	SiteLocked bool            `json:"siteLocked"`
	Rooms      []AdminRoom     `json:"rooms"`
	Media      []MediaInfo     `json:"media"`
	UsedBytes  int64           `json:"usedBytes"`
	QuotaBytes int64           `json:"quotaBytes"`
	QuotaGB    float64         `json:"quotaGB"`
	Retention  RetentionConfig `json:"retention"`
	HasGlimmer bool            `json:"hasGlimmer"`
	ServerTime int64           `json:"serverTime"`
}

// Summary holds compact Screening Room stats for the /hub dashboard.
type Summary struct {
	SiteLocked    bool  `json:"siteLocked"`
	ActiveRooms   int   `json:"activeRooms"`
	ActiveViewers int   `json:"activeViewers"`
	MediaCount    int   `json:"mediaCount"`
	UsedBytes     int64 `json:"usedBytes"`
	QuotaBytes    int64 `json:"quotaBytes"`
}

// ---------- Room code & media ID validation ----------

var (
	reRandomRoomID   = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	reCustomCode     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9_-]{2,18})[a-z0-9]$`)
	reMediaID        = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	reYouTubeID      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	reYouTubeMediaID = regexp.MustCompile(`^yt_[A-Za-z0-9_-]{11}$`)
	reRoomLink       = regexp.MustCompile(`(?:/watch/|/es/watch/|[?&](?:room|code)=)([A-Za-z0-9_-]{4,22})`)
	reMultiDash      = regexp.MustCompile(`-{2,}`)
	reBadCodeChars   = regexp.MustCompile(`[^a-z0-9_-]`)
	reWhitespace     = regexp.MustCompile(`\s+`)
)

// IsCustomCode reports whether s is a valid custom room code (4-20 lowercase chars).
func IsCustomCode(s string) bool {
	return reCustomCode.MatchString(s) && s != "admin" && s != "api"
}

// IsRandomRoomID reports whether s is a generated 22-char base64url room ID.
func IsRandomRoomID(s string) bool { return reRandomRoomID.MatchString(s) }

// IsRoomID reports whether s is a valid random or custom room identifier.
func IsRoomID(s string) bool {
	return IsRandomRoomID(s) || IsCustomCode(s)
}

// IsMediaID reports whether s is a valid local or YouTube media ID.
func IsMediaID(s string) bool {
	return reMediaID.MatchString(s) || reYouTubeMediaID.MatchString(s)
}

// CleanCodeInput normalizes typed custom room code input.
func CleanCodeInput(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = reWhitespace.ReplaceAllString(s, "-")
	s = reBadCodeChars.ReplaceAllString(s, "")
	s = reMultiDash.ReplaceAllString(s, "-")
	return strings.Trim(s, "-_")
}

// NormalizeRoomID extracts and normalizes a room code from raw text or a pasted link
// (supporting /watch/{code}, /es/watch/{code}, /watch?code={code}, and /watch?room={code}).
func NormalizeRoomID(raw string) string {
	text := strings.TrimSpace(raw)
	if strings.Contains(text, "?") {
		candidate := text
		// A shared message can have words around the link.
		for _, word := range strings.Fields(text) {
			if strings.Contains(word, "/watch?") {
				candidate = word
				break
			}
		}
		if strings.HasPrefix(candidate, "/") {
			candidate = "https://local" + candidate
		} else if !strings.Contains(candidate, "://") && strings.Contains(candidate, "/watch?") {
			candidate = "https://" + candidate
		}
		if u, err := url.Parse(candidate); err == nil {
			for _, k := range []string{"code", "room"} {
				if v := strings.TrimSpace(u.Query().Get(k)); v != "" {
					text = v
					break
				}
			}
		}
	}
	if m := reRoomLink.FindStringSubmatch(text); len(m) == 2 {
		if decoded, err := url.PathUnescape(m[1]); err == nil && decoded != "" {
			text = decoded
		} else {
			text = m[1]
		}
	}
	if reRandomRoomID.MatchString(text) {
		return text
	}
	return CleanCodeInput(text)
}

// ---------- YouTube ID extraction ----------

// ExtractYouTubeID parses an 11-character YouTube video ID from any YouTube URL or bare ID.
func ExtractYouTubeID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if reYouTubeID.MatchString(trimmed) {
		return trimmed
	}
	candidate := trimmed
	low := strings.ToLower(candidate)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") &&
		(strings.Contains(low, "youtube.com/") || strings.Contains(low, "youtu.be/")) {
		candidate = "https://" + candidate
	}
	u, err := url.Parse(candidate)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	host = strings.TrimPrefix(host, "music.")

	var id string
	switch host {
	case "youtu.be":
		segs := splitPath(u.Path)
		if len(segs) > 0 {
			id = segs[0]
		}
	case "youtube.com", "youtube-nocookie.com":
		segs := splitPath(u.Path)
		if len(segs) == 0 || segs[0] == "watch" {
			id = u.Query().Get("v")
		} else if len(segs) >= 2 && (segs[0] == "embed" || segs[0] == "shorts" || segs[0] == "live" || segs[0] == "v") {
			id = segs[1]
		} else {
			id = u.Query().Get("v")
		}
	}
	if reYouTubeID.MatchString(id) {
		return id
	}
	return ""
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// YouTubeMediaID builds the internal media ID for a YouTube video.
func YouTubeMediaID(videoID string) string { return "yt_" + videoID }

// IsYouTubeMediaID reports whether mediaID refers to a YouTube item.
func IsYouTubeMediaID(mediaID string) bool { return reYouTubeMediaID.MatchString(mediaID) }

// YouTubeIDFromMediaID returns the 11-char YouTube ID for a yt_* media ID.
func YouTubeIDFromMediaID(mediaID string) string {
	if !IsYouTubeMediaID(mediaID) {
		return ""
	}
	return mediaID[3:]
}

// ---------- Subtitle Cue Engine (Pure Go, Server + Wasm) ----------

// Cue is a single parsed subtitle cue.
type Cue struct {
	ID    string
	Start float64
	End   float64
	Text  string
}

// CueList holds sorted cues and the longest cue duration for O(log n) lookups.
type CueList struct {
	Cues    []Cue
	Longest float64
}

// SubtitleTiming controls viewer-local subtitle sync and stacking.
type SubtitleTiming struct {
	Delay float64 // seconds; positive = later, negative = earlier
	Stay  float64 // extra seconds a cue lingers after End
	Stack int     // max concurrent lines (1..4)
}

func parseVTTTimestamp(raw string) (float64, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", ".")
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 2:
		m, err1 := strconv.ParseFloat(parts[0], 64)
		sec, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil || math.IsNaN(m) || math.IsNaN(sec) {
			return 0, false
		}
		return m*60 + sec, true
	case 3:
		h, err1 := strconv.ParseFloat(parts[0], 64)
		m, err2 := strconv.ParseFloat(parts[1], 64)
		sec, err3 := strconv.ParseFloat(parts[2], 64)
		if err1 != nil || err2 != nil || err3 != nil || math.IsNaN(h) || math.IsNaN(m) || math.IsNaN(sec) {
			return 0, false
		}
		return h*3600 + m*60 + sec, true
	default:
		return 0, false
	}
}

// ParseVTT parses WebVTT or SRT text into a sorted CueList.
func ParseVTT(input string) CueList {
	text := strings.TrimPrefix(input, "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var cues []Cue
	blocks := splitBlankLines(text)
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		if len(lines) == 0 {
			continue
		}
		head := strings.TrimSpace(lines[0])
		if strings.HasPrefix(head, "NOTE") || strings.HasPrefix(head, "STYLE") || strings.HasPrefix(head, "REGION") {
			continue
		}
		timingIdx := -1
		for i, l := range lines {
			if strings.Contains(l, "-->") {
				timingIdx = i
				break
			}
		}
		if timingIdx < 0 {
			continue
		}
		timing := lines[timingIdx]
		arrow := strings.Index(timing, "-->")
		start, ok1 := parseVTTTimestamp(timing[:arrow])
		endFields := strings.Fields(timing[arrow+3:])
		if !ok1 || len(endFields) == 0 {
			continue
		}
		end, ok2 := parseVTTTimestamp(endFields[0])
		if !ok2 || end <= start {
			continue
		}
		body := strings.TrimSpace(strings.Join(lines[timingIdx+1:], "\n"))
		if body == "" {
			continue
		}
		cues = append(cues, Cue{Start: start, End: end, Text: body})
	}
	sort.Slice(cues, func(i, j int) bool {
		if cues[i].Start != cues[j].Start {
			return cues[i].Start < cues[j].Start
		}
		return cues[i].End < cues[j].End
	})
	longest := 0.0
	for i := range cues {
		cues[i].ID = strconv.Itoa(i)
		if d := cues[i].End - cues[i].Start; d > longest {
			longest = d
		}
	}
	return CueList{Cues: cues, Longest: longest}
}

func splitBlankLines(s string) []string {
	var blocks []string
	var cur []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				blocks = append(blocks, strings.Join(cur, "\n"))
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		blocks = append(blocks, strings.Join(cur, "\n"))
	}
	return blocks
}

// VisibleCues returns the cues active at playback time t, oldest first.
func VisibleCues(list CueList, t float64, timing SubtitleTiming) []Cue {
	cues := list.Cues
	if len(cues) == 0 {
		return nil
	}
	stack := timing.Stack
	if stack < 1 {
		stack = 1
	}
	// First cue whose shifted start is > t.
	low, high := 0, len(cues)
	for low < high {
		mid := (low + high) >> 1
		if cues[mid].Start+timing.Delay > t {
			high = mid
		} else {
			low = mid + 1
		}
	}
	var found []Cue
	for i := low - 1; i >= 0 && len(found) < stack; i-- {
		c := cues[i]
		if c.Start+timing.Delay+list.Longest+timing.Stay < t {
			break
		}
		if t < c.End+timing.Delay+timing.Stay {
			found = append(found, c)
		}
	}
	for i, j := 0, len(found)-1; i < j; i, j = i+1, j-1 {
		found[i], found[j] = found[j], found[i]
	}
	return found
}

// SecondsUntilChange computes the exact seconds until the visible cue set can next change.
// Returns math.Inf(1) when no further cue events remain.
func SecondsUntilChange(list CueList, t float64, timing SubtitleTiming) float64 {
	cues := list.Cues
	if len(cues) == 0 {
		return math.Inf(1)
	}
	low, high := 0, len(cues)
	for low < high {
		mid := (low + high) >> 1
		if cues[mid].Start+timing.Delay > t {
			high = mid
		} else {
			low = mid + 1
		}
	}
	soonest := math.Inf(1)
	if low < len(cues) {
		soonest = cues[low].Start + timing.Delay - t
	}
	for i := low - 1; i >= 0; i-- {
		c := cues[i]
		if c.Start+timing.Delay+list.Longest+timing.Stay < t {
			break
		}
		ends := c.End + timing.Delay + timing.Stay - t
		if ends > 0 && ends < soonest {
			soonest = ends
		}
	}
	return soonest
}

var reTagSplit = regexp.MustCompile(`<[^>]*>`)
var reSimpleTag = regexp.MustCompile(`^<(/?)(i|b|u)(?:[.\s][^>]*)?>$`)

// CueHTML sanitizes a WebVTT cue into safe HTML preserving only <i>, <b>, and <u>.
func CueHTML(raw string) string {
	var b strings.Builder
	idxs := reTagSplit.FindAllStringIndex(raw, -1)
	pos := 0
	for _, idx := range idxs {
		if idx[0] > pos {
			b.WriteString(html.EscapeString(raw[pos:idx[0]]))
		}
		tok := raw[idx[0]:idx[1]]
		if m := reSimpleTag.FindStringSubmatch(strings.ToLower(tok)); len(m) == 3 {
			b.WriteByte('<')
			b.WriteString(m[1])
			b.WriteString(m[2])
			b.WriteByte('>')
		}
		pos = idx[1]
	}
	if pos < len(raw) {
		b.WriteString(html.EscapeString(raw[pos:]))
	}
	return b.String()
}

// ---------- Formatting helpers ----------

// FormatDuration formats seconds as M:SS or H:MM:SS.
func FormatDuration(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return "0:00"
	}
	total := int(math.Floor(seconds))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// FormatSize formats bytes cleanly (e.g. "1.4 GB", "24 MB").
func FormatSize(bytes int64) string {
	if bytes < 0 {
		bytes = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.1f GB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.0f MB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.0f KB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
