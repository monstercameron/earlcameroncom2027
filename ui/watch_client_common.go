package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/earlcameroncom2027/watch"
)

// watchSubSettings holds per-viewer subtitle styling & timing (persisted in localStorage).
type watchSubSettings struct {
	TrackIndex int     `json:"trackIndex"` // -1 = off, -2 = auto, >=0 = explicit track index
	Size       float64 `json:"size"`       // 0.5..2.5
	Position   float64 `json:"position"`   // 2..40 (% from bottom)
	Delay      float64 `json:"delay"`      // -30..30s
	Stay       float64 `json:"stay"`       // 0..10s
	Stack      int     `json:"stack"`      // 1..4
	Color      string  `json:"color"`
	Opacity    float64 `json:"opacity"`
	Background string  `json:"background"`
	BgOpacity  float64 `json:"bgOpacity"`
	Outline    float64 `json:"outline"` // 0..5
	Font       string  `json:"font"`    // sans, serif, mono
	Bold       bool    `json:"bold"`

	// The track by what it is. Its index belongs to one video: the next one has
	// its languages in another order.
	Lang  string `json:"lang,omitempty"`
	Label string `json:"label,omitempty"`
}

func defaultWatchSubSettings() watchSubSettings {
	return watchSubSettings{
		TrackIndex: -2,
		Size:       1.0,
		Position:   7,
		Delay:      0,
		Stay:       0,
		Stack:      2,
		Color:      "#ffffff",
		Opacity:    1.0,
		Background: "#000000",
		BgOpacity:  0.6,
		Outline:    1,
		Font:       "sans",
		Bold:       false,
	}
}

// watchSubPresets are the one-tap looks, in the order they are shown.
var watchSubPresets = []string{"default", "cinema", "contrast", "large", "minimal"}

// watchSubColors are the text colours on offer; the first is the default.
var watchSubColors = []struct{ Key, Hex string }{
	{"colorWhite", "#ffffff"}, {"colorYellow", "#ffe14d"}, {"colorCyan", "#8fe8ff"}, {"colorGreen", "#9df5a5"}, {"colorGrey", "#c9ced6"},
}

// cleanSubSettings brings saved settings back into range, so an old or edited
// value never leaves someone without readable subtitles.
func cleanSubSettings(s watchSubSettings) watchSubSettings {
	d := defaultWatchSubSettings()
	within := func(v, lo, hi, def float64) float64 {
		if math.IsNaN(v) || v < lo || v > hi {
			return def
		}
		return v
	}
	s.TrackIndex = max(s.TrackIndex, -2)
	if len(s.Lang) > 35 || len(s.Label) > 200 {
		s.Lang, s.Label = "", ""
	}
	s.Size = within(s.Size, 0.6, 2.2, d.Size)
	s.Position = within(s.Position, 2, 40, d.Position)
	s.Delay = within(s.Delay, -30, 30, 0)
	s.Stay = within(s.Stay, 0, 8, 0)
	s.Opacity = within(s.Opacity, 0.3, 1, d.Opacity)
	s.BgOpacity = within(s.BgOpacity, 0, 1, d.BgOpacity)
	s.Outline = within(s.Outline, 0, 5, d.Outline)
	if s.Stack < 1 || s.Stack > 4 {
		s.Stack = d.Stack
	}
	if !slices.ContainsFunc(watchSubColors, func(c struct{ Key, Hex string }) bool { return c.Hex == s.Color }) {
		s.Color = d.Color
	}
	if s.Background == "" {
		s.Background = d.Background
	}
	if s.Font != "serif" && s.Font != "mono" {
		s.Font = "sans"
	}
	return s
}

// subPresetOf names the preset s looks like, or "" once it has been adjusted.
// Track and timing are a person's own and don't count.
func subPresetOf(s watchSubSettings) string {
	for _, p := range watchSubPresets {
		if applySubPreset(s, p) == s {
			return p
		}
	}
	return ""
}

func applySubPreset(cur watchSubSettings, preset string) watchSubSettings {
	switch preset {
	case "cinema":
		cur.Size, cur.Position, cur.Color, cur.Opacity = 1.15, 8, "#ffe14d", 1.0
		cur.Background, cur.BgOpacity, cur.Outline, cur.Font, cur.Bold = "#000000", 0, 3, "sans", true
	case "contrast":
		cur.Size, cur.Position, cur.Color, cur.Opacity = 1.2, 7, "#ffffff", 1.0
		cur.Background, cur.BgOpacity, cur.Outline, cur.Font, cur.Bold = "#000000", 0.92, 0, "sans", true
	case "large":
		cur.Size, cur.Position, cur.Color, cur.Opacity = 1.75, 9, "#ffffff", 1.0
		cur.Background, cur.BgOpacity, cur.Outline, cur.Font, cur.Bold = "#000000", 0.72, 0, "sans", true
	case "minimal":
		cur.Size, cur.Position, cur.Color, cur.Opacity = 0.92, 5, "#ffffff", 0.88
		cur.Background, cur.BgOpacity, cur.Outline, cur.Font, cur.Bold = "#000000", 0, 2.5, "sans", false
	default:
		d := defaultWatchSubSettings()
		d.Delay, d.Stay, d.Stack = cur.Delay, cur.Stay, cur.Stack
		d.TrackIndex, d.Lang, d.Label = cur.TrackIndex, cur.Lang, cur.Label
		return d
	}
	return cur
}

func subFontStack(font string) string {
	switch font {
	case "serif":
		return "Georgia, 'Times New Roman', serif"
	case "mono":
		return "ui-monospace, Menlo, Consolas, monospace"
	default:
		return "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
	}
}

func subCueCSSVars(s watchSubSettings, lite bool) map[string]string {
	weight := "500"
	if s.Bold {
		weight = "700"
	}
	shadow := "none"
	if s.Outline > 0 {
		px := math.Round(s.Outline*10) / 10
		if lite {
			// Single crisp drop shadow avoids 5-pass software text rasterization on budget GPUs.
			shadow = fmt.Sprintf("0 1px %.1fpx #000", math.Max(1.5, px))
		} else {
			shadow = fmt.Sprintf("0 0 %.1fpx #000, %.1fpx %.1fpx 0 #000, -%.1fpx %.1fpx 0 #000, %.1fpx -%.1fpx 0 #000, -%.1fpx -%.1fpx 0 #000",
				px*1.5, px*0.6, px*0.6, px*0.6, px*0.6, px*0.6, px*0.6, px*0.6, px*0.6)
		}
	}
	return map[string]string{
		"--sub-scale":      fmt.Sprintf("%.2f", s.Size),
		"--sub-color":      s.Color,
		"--sub-opacity":    fmt.Sprintf("%.2f", s.Opacity),
		"--sub-bg":         s.Background,
		"--sub-bg-opacity": fmt.Sprintf("%.2f", s.BgOpacity),
		"--sub-font":       subFontStack(s.Font),
		"--sub-weight":     weight,
		"--sub-shadow":     shadow,
	}
}

// chooseTrack is s with someone's choice of track: an index into tracks, -1 for
// none, or -2 for whichever fits.
func chooseTrack(s watchSubSettings, tracks []watch.CaptionRef, i int) watchSubSettings {
	s.TrackIndex, s.Lang, s.Label = i, "", ""
	if i >= 0 && i < len(tracks) {
		s.Lang, s.Label = tracks[i].Lang, tracks[i].Label
	}
	return s
}

// settleTrack finds the chosen track among those of the video on screen: the
// same one, else one in its language, else whichever fits. The choice itself
// stays, for the next video that has it.
func settleTrack(s watchSubSettings, tracks []watch.CaptionRef) watchSubSettings {
	if s.TrackIndex == -1 || len(tracks) == 0 {
		return s
	}
	if s.Lang == "" {
		s.TrackIndex = -2
		return s
	}
	same := func(c watch.CaptionRef) bool { return c.Lang == s.Lang && c.Label == s.Label }
	if s.TrackIndex >= 0 && s.TrackIndex < len(tracks) && same(tracks[s.TrackIndex]) {
		return s
	}
	base := func(lang string) string {
		b, _, _ := strings.Cut(strings.ToLower(lang), "-")
		return b
	}
	for _, fits := range []func(watch.CaptionRef) bool{
		same,
		func(c watch.CaptionRef) bool { return c.Lang == s.Lang },
		func(c watch.CaptionRef) bool { return base(c.Lang) == base(s.Lang) },
	} {
		if i := slices.IndexFunc(tracks, fits); i >= 0 {
			s.TrackIndex = i
			return s
		}
	}
	s.TrackIndex = -2
	return s
}

// ---------- What a browser remembers ----------

// watchNameKey is where a browser keeps a name. The owner's has a place of its
// own, so that a guest on the same browser is never offered it.
func watchNameKey(owner bool) string {
	if owner {
		return "ec-watch-owner-name"
	}
	return "ec-watch-guest-name"
}

// watchTidyName is a remembered name as the field takes it: one line of at most
// 32 characters.
func watchTidyName(name string) string {
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	if r := []rune(name); len(r) > 32 {
		name = strings.TrimSpace(string(r[:32]))
	}
	return name
}

// watchNameFor is the name to start from at the door.
func watchNameFor(owner bool) string {
	if n := watchTidyName(watchSavedName(owner)); n != "" || !owner {
		return n
	}
	return "Earl"
}

// watchSound is how loud someone likes it, kept from room to room.
type watchSound struct {
	Volume float64 `json:"volume"`
	Muted  bool    `json:"muted"`
}

// readWatchSound reads what was kept; anything odd is full volume.
func readWatchSound(raw string) watchSound {
	s := watchSound{Volume: 1}
	if json.Unmarshal([]byte(raw), &s) != nil || !(s.Volume >= 0 && s.Volume <= 1) {
		return watchSound{Volume: 1}
	}
	return s
}

// ---------- The door ----------

const (
	watchCodeField = `[name="room_code"]`
	watchNameInput = `[name="display_name"]`
	watchPinInput  = `[name="room_pin"]`
	watchJoinBtn   = `[data-ec="watch-join"] button[type="submit"]`
)

// watchDoorFocus is the first thing still to fill in at the door, or the button
// once Enter is all that is left.
func watchDoorFocus(code, name string, pin bool) string {
	switch {
	case strings.TrimSpace(code) == "":
		return watchCodeField
	case strings.TrimSpace(name) == "":
		return watchNameInput
	case pin:
		return watchPinInput
	}
	return watchJoinBtn
}

// watchErrField is the field an error at the door is about, or "".
func watchErrField(errCode string) string {
	switch errCode {
	case "pin_required", "pin_wrong":
		return watchPinInput
	case "name_required", "name_taken":
		return watchNameInput
	case "invalid_code", "room_not_found":
		return watchCodeField
	}
	return ""
}

// What came of handing a link over.
const (
	watchLinkShared   = "shared"
	watchLinkCopied   = "copied"
	watchLinkCanceled = "canceled"
	watchLinkFailed   = "failed"
)

// ---------- Skipping ----------

// watchStallMS is how long the video waits before the page says so. Most seeks
// are over by then.
const watchStallMS = 350

// watchSkip is a run of skips in one direction: where it began and has got to.
type watchSkip struct{ From, To float64 }

// add is the run after one more press at the position at. going says the last
// press was a moment ago; the other direction starts a new run.
func (s watchSkip) add(at, by, dur float64, going bool) watchSkip {
	next := watchSkip{From: at, To: math.Max(0, math.Min(dur, at+by))}
	if going && (s.To-s.From)*by > 0 {
		next.From = s.From
	}
	return next
}

func (s watchSkip) seconds() int { return int(math.Round(s.To - s.From)) }

// text is what the player shows, such as "+10 s".
func (s watchSkip) text() string {
	n := s.seconds()
	if n < 0 {
		return fmt.Sprintf("−%d s", -n)
	}
	return fmt.Sprintf("+%d s", n)
}

// say is the same for a screen reader, with where that leads.
func (s watchSkip) say(lang string) string {
	n, key := s.seconds(), "skipAhead"
	if n < 0 {
		n, key = -n, "skipBack"
	}
	return fmt.Sprintf(wt(lang, key), watchCount(lang, "skipSecond", n), watch.FormatDuration(s.To))
}

// watchFloatItemData is one emoji drifting up over the video.
type watchFloatItemData struct {
	ID      string
	Emoji   string
	Name    string
	LeftPct int
	DriftPx int
}

// watchBubbleData is one chat message shown over the video for a moment.
type watchBubbleData struct {
	ID         string
	MessageID  int64
	AuthorName string
	Text       string
	Spoiler    bool
}

type watchQualityLevel struct {
	Index int
	Label string
}

// watchUpload is one file in the upload queue. Status is "queued", "running",
// "done", "failed" or "canceled"; Err is an error code for watchErrText.
type watchUpload struct {
	ID     string
	Name   string
	Size   int64
	Pct    int
	Status string
	Err    string
}

// watchMetaErr is why looking up one video's details came to nothing.
type watchMetaErr struct{ ID, Code string }

// watchRoomState holds the room's signals, one for each thing on screen that
// changes by itself. The video's element subscribes to none of them, so
// nothing said or pressed can remount it.
type watchRoomState struct {
	roomCode string
	lang     string

	// Connection and lifecycle.
	loaded       *rx.Signal[bool]
	joined       *rx.Signal[bool]
	approved     *rx.Signal[bool]
	needsPin     *rx.Signal[bool]
	siteLocked   *rx.Signal[bool] // a guest at the door while the site is locked
	connected    *rx.Signal[bool]
	reconnecting *rx.Signal[bool]
	offline      *rx.Signal[bool]
	endedReason  *rx.Signal[string] // "closed", "kicked" or "denied"
	roomErr      *rx.Signal[string] // an error code, for watchErrText

	// Who is who, and the rules.
	youID           *rx.Signal[string]
	hostID          *rx.Signal[string]
	isOwner         *rx.Signal[bool]
	controlMode     *rx.Signal[watch.ControlMode]
	hasPin          *rx.Signal[bool]
	requireApproval *rx.Signal[bool]
	hostAway        *rx.Signal[bool] // nobody who runs the room is connected

	// The video.
	media         *rx.Signal[*watch.MediaInfo]
	mediaErr      *rx.Signal[string]
	mediaMeta     *rx.Signal[*watch.MediaMeta]
	metaBusy      *rx.Signal[string] // the video whose details are being fetched
	metaErr       *rx.Signal[watchMetaErr]
	metaFor       string // the video the details dialog is about
	metaModalOpen *rx.Signal[bool]
	settings      *rx.Signal[bool] // the settings box is open

	// Playback.
	playing        *rx.Signal[bool]
	held           *rx.Signal[bool]
	needsTap       *rx.Signal[bool]
	soundBlocked   *rx.Signal[bool]
	buffering      *rx.Signal[bool]
	bufferKind     *rx.Signal[string] // "", "buffering", "seeking", "recovering", "offline"
	bufferSlow     *rx.Signal[bool]
	pausedBy       *rx.Signal[string]
	wantPlayNames  *rx.Signal[string]
	wantPlayMine   *rx.Signal[bool]
	bufferingNames *rx.Signal[string]
	bufferingIDs   *rx.Signal[[]string]

	// The timeline.
	curTime     *rx.Signal[float64]
	curSec      *rx.Signal[int]
	isOver      *rx.Signal[bool]
	duration    *rx.Signal[float64]
	bufferedPct *rx.Signal[float64]
	muted       *rx.Signal[bool]
	volume      *rx.Signal[float64]
	skip        *rx.Signal[watchSkip] // the last skip by keyboard
	skipOn      *rx.Signal[bool]      // it is on screen
	skipSay     *rx.Signal[string]

	// The room's shape: what is on screen and what is folded away.
	fullscreen *rx.Signal[bool]
	immersive  *rx.Signal[bool] // the video fills the screen, with controls over it
	idle       *rx.Signal[bool] // controls over the video are hidden for now
	wide       *rx.Signal[bool] // the panel stands beside the video, and folds
	keyboard   *rx.Signal[bool] // the on-screen keyboard is open
	panelOpen  *rx.Signal[bool] // wide screens; remembered
	sideOpen   *rx.Signal[bool] // while immersive
	tab        *rx.Signal[string]
	unread     *rx.Signal[int]
	chatAway   *rx.Signal[bool] // scrolled up from the newest message
	chatNew    *rx.Signal[bool] // something arrived while scrolled up

	// Subtitles, woken only when the cue changes.
	activeCueHTML *rx.Signal[string]
	subSettings   *rx.Signal[watchSubSettings]
	subBusy       *rx.Signal[bool]

	// Quality and lite mode.
	qualityMode   *rx.Signal[string] // "auto", "saver", or a level's index
	qualityLevels *rx.Signal[[]watchQualityLevel]
	litePref      *rx.Signal[string] // "auto", "lite", "full"
	liteActive    *rx.Signal[bool]
	hideOverlays  *rx.Signal[bool]
	soundChime    *rx.Signal[bool]

	// Lists: one more item touches one more element.
	members    *rx.KeyedList[string, watch.RoomMember]
	pending    *rx.KeyedList[string, watch.RoomMember]
	removed    *rx.KeyedList[string, watch.RoomMember] // for the host: who may not come back
	messages   *rx.KeyedList[int64, watch.RoomMessage]
	floats     *rx.KeyedList[string, watchFloatItemData]
	bubbles    *rx.KeyedList[string, watchBubbleData]
	typingText *rx.Signal[string]

	// Library.
	library  *rx.Signal[watch.LibraryPayload]
	libItems *rx.KeyedList[string, watch.MediaInfo]
	libReady *rx.Signal[bool]
	libErr   *rx.Signal[string] // why it didn't load, while there is none to show
	libBusy  *rx.Signal[bool]
	uploads  *rx.KeyedList[string, watchUpload]

	// The browser's half (watch_client_wasm.go); does nothing on the server.
	rt *watchRuntime
}

func newWatchRoomState(code, lang string) *watchRoomState {
	s := &watchRoomState{
		roomCode:        code,
		lang:            lang,
		loaded:          rx.New(false),
		joined:          rx.New(false),
		approved:        rx.New(false),
		needsPin:        rx.New(false),
		siteLocked:      rx.New(false),
		connected:       rx.New(false),
		reconnecting:    rx.New(false),
		offline:         rx.New(false),
		endedReason:     rx.New(""),
		roomErr:         rx.New(""),
		youID:           rx.New(""),
		hostID:          rx.New(""),
		isOwner:         rx.New(false),
		controlMode:     rx.New(watch.ControlDefault),
		hasPin:          rx.New(false),
		requireApproval: rx.New(false),
		hostAway:        rx.New(false),
		media:           rx.NewEqual[*watch.MediaInfo](nil, watchMediaEqual),
		mediaErr:        rx.New(""),
		mediaMeta:       rx.NewEqual[*watch.MediaMeta](nil, func(a, b *watch.MediaMeta) bool { return a == b }),
		metaBusy:        rx.New(""),
		metaErr:         rx.New(watchMetaErr{}),
		metaModalOpen:   rx.New(false),
		settings:        rx.New(false),
		playing:         rx.New(false),
		held:            rx.New(false),
		needsTap:        rx.New(false),
		soundBlocked:    rx.New(false),
		buffering:       rx.New(false),
		bufferKind:      rx.New(""),
		bufferSlow:      rx.New(false),
		pausedBy:        rx.New(""),
		wantPlayNames:   rx.New(""),
		wantPlayMine:    rx.New(false),
		bufferingNames:  rx.New(""),
		bufferingIDs:    rx.NewEqual[[]string](nil, slices.Equal[[]string]),
		curTime:         rx.New(0.0),
		curSec:          rx.New(0),
		isOver:          rx.New(false),
		duration:        rx.New(0.0),
		bufferedPct:     rx.New(0.0),
		muted:           rx.New(false),
		volume:          rx.New(1.0),
		skip:            rx.New(watchSkip{}),
		skipOn:          rx.New(false),
		skipSay:         rx.New(""),
		fullscreen:      rx.New(false),
		immersive:       rx.New(false),
		idle:            rx.New(false),
		wide:            rx.New(true),
		keyboard:        rx.New(false),
		panelOpen:       rx.New(true),
		sideOpen:        rx.New(false),
		tab:             rx.New("chat"),
		unread:          rx.New(0),
		chatAway:        rx.New(false),
		chatNew:         rx.New(false),
		activeCueHTML:   rx.New(""),
		subSettings:     rx.New(defaultWatchSubSettings()),
		subBusy:         rx.New(false),
		qualityMode:     rx.New("auto"),
		qualityLevels:   rx.NewEqual(nil, slices.Equal[[]watchQualityLevel]),
		litePref:        rx.New("auto"),
		liteActive:      rx.New(false),
		hideOverlays:    rx.New(false),
		soundChime:      rx.New(true),
		members:         rx.NewKeyedList(nil, func(m watch.RoomMember) string { return m.ID }),
		pending:         rx.NewKeyedList(nil, func(m watch.RoomMember) string { return m.ID }),
		removed:         rx.NewKeyedList(nil, func(m watch.RoomMember) string { return m.ID }),
		messages:        rx.NewKeyedListEqual(nil, func(m watch.RoomMessage) int64 { return m.ID }, func(a, b watch.RoomMessage) bool { return a.ID == b.ID && a.Text == b.Text && a.Spoiler == b.Spoiler }),
		floats:          rx.NewKeyedList(nil, func(f watchFloatItemData) string { return f.ID }),
		bubbles:         rx.NewKeyedList(nil, func(b watchBubbleData) string { return b.ID }),
		typingText:      rx.New(""),
		library:         rx.NewEqual(watch.LibraryPayload{}, func(a, b watch.LibraryPayload) bool { return false }),
		libItems:        rx.NewKeyedListEqual(nil, func(m watch.MediaInfo) string { return m.ID }, func(a, b watch.MediaInfo) bool { return watchMediaEqual(&a, &b) }),
		libReady:        rx.New(false),
		libErr:          rx.New(""),
		libBusy:         rx.New(false),
		uploads:         rx.NewKeyedList(nil, func(u watchUpload) string { return u.ID }),
	}
	s.rt = newWatchRuntime(s)
	return s
}

// watchMediaEqual compares what the room shows of a video. Every state event
// carries the video again, so without this each one would run every effect that
// reads it.
func watchMediaEqual(a, b *watch.MediaInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Title == b.Title && a.Version == b.Version && a.MetaVersion == b.MetaVersion &&
		a.Kind == b.Kind && a.Entry == b.Entry && a.YouTubeID == b.YouTubeID && a.Duration == b.Duration &&
		a.Height == b.Height && a.Size == b.Size && a.HasPoster == b.HasPoster && a.Described == b.Described &&
		a.Bookmark == b.Bookmark && a.CaptionsVersion == b.CaptionsVersion && slices.Equal(a.Captions, b.Captions)
}

func (s *watchRoomState) canControlPlaySeek(t *rx.Track) bool {
	return s.isHost(t) || s.controlMode.Get(t) == watch.ControlShared
}

func (s *watchRoomState) canPause(t *rx.Track) bool {
	return s.canControlPlaySeek(t) || s.controlMode.Get(t) != watch.ControlStrictHost
}

// isHost reports whether this person runs the room; the site's owner always does.
func (s *watchRoomState) isHost(t *rx.Track) bool {
	you := s.youID.Get(t)
	return s.isOwner.Get(t) || (you != "" && you == s.hostID.Get(t))
}

// inTheater reports whether the video and panel are on screen.
func (s *watchRoomState) inTheater(t *rx.Track) bool {
	return s.endedReason.Get(t) == "" && s.joined.Get(t) && s.approved.Get(t)
}

// panelShown reports whether the panel is on screen. On a phone held upright it
// always is, below the video.
func (s *watchRoomState) panelShown(t *rx.Track) bool {
	if s.immersive.Get(t) {
		return s.sideOpen.Get(t)
	}
	return !s.wide.Get(t) || s.panelOpen.Get(t)
}

// showTab brings a tab on screen, unfolding the panel if needed.
func (s *watchRoomState) showTab(tab string) {
	s.tab.Set(tab)
	if s.immersive.Peek() {
		s.sideOpen.Set(true)
	} else if s.wide.Peek() {
		s.rt.SetPanel(true)
	}
	switch tab {
	case "chat":
		s.unread.Set(0)
	case "library":
		// It is built once and kept, while bookmarks and videos move on.
		if s.libReady.Peek() {
			s.rt.LoadLibrary()
		}
	}
}

func (s *watchRoomState) memberNameByID(id string) string {
	if m, ok := s.members.Peek(id); ok {
		return m.Name
	}
	return ""
}

func (s *watchRoomState) myName() string { return s.memberNameByID(s.youID.Peek()) }

// ---------- Mentions ----------

// watchTextPart is a run of a message, marked when it is an @mention.
type watchTextPart struct {
	Text    string
	Mention bool
	Me      bool // it names the reader, or everyone
}

// watchMentionParts splits text at its mentions. names are the people in the
// room; the longest that fits wins, so "@Ana María" isn't taken for "@Ana".
// "@everyone" always counts, and in Spanish "@todos" too.
func watchMentionParts(text string, names []string, me string) []watchTextPart {
	if !strings.Contains(text, "@") {
		if text == "" {
			return nil
		}
		return []watchTextPart{{Text: text}}
	}
	type target struct {
		name string
		me   bool
	}
	targets := []target{{"everyone", true}, {"todos", true}}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			targets = append(targets, target{n, me != "" && strings.EqualFold(n, me)})
		}
	}
	slices.SortStableFunc(targets, func(a, b target) int { return len(b.name) - len(a.name) })

	var out []watchTextPart
	plain := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '@' {
			continue
		}
		// An address such as "ana@example.com" isn't a mention.
		if prev := []rune(text[:i]); len(prev) > 0 && isWordRune(prev[len(prev)-1]) {
			continue
		}
		rest := text[i+1:]
		for _, tg := range targets {
			if len(rest) < len(tg.name) || !strings.EqualFold(rest[:len(tg.name)], tg.name) {
				continue
			}
			if next := []rune(rest[len(tg.name):]); len(next) > 0 && isWordRune(next[0]) {
				continue
			}
			if i > plain {
				out = append(out, watchTextPart{Text: text[plain:i]})
			}
			end := i + 1 + len(tg.name)
			out = append(out, watchTextPart{Text: text[i:end], Mention: true, Me: tg.me})
			plain, i = end, end-1
			break
		}
	}
	if plain < len(text) {
		out = append(out, watchTextPart{Text: text[plain:]})
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// watchMentionQuery is the name being typed at the end of text, after its "@".
func watchMentionQuery(text string) (query string, ok bool) {
	i := strings.LastIndexByte(text, '@')
	if i < 0 {
		return "", false
	}
	if prev := []rune(text[:i]); len(prev) > 0 && isWordRune(prev[len(prev)-1]) {
		return "", false
	}
	query = text[i+1:]
	if strings.HasPrefix(query, " ") || strings.ContainsAny(query, "\n@") || len([]rune(query)) > 32 {
		return "", false
	}
	return query, true
}

// watchMentionMatches are the names that complete what is being typed, at most
// four, the reader's own left out.
func watchMentionMatches(text string, names []string, me, everyone string) []string {
	q, ok := watchMentionQuery(text)
	if !ok {
		return nil
	}
	q = strings.ToLower(q)
	var out []string
	for _, n := range append(slices.Clone(names), everyone) {
		if n == "" || strings.EqualFold(n, me) || !strings.HasPrefix(strings.ToLower(n), q) || strings.EqualFold(n, q) {
			continue
		}
		if out = append(out, n); len(out) == 4 {
			break
		}
	}
	return out
}

// watchCompleteMention finishes the name being typed.
func watchCompleteMention(text, name string) string {
	if _, ok := watchMentionQuery(text); !ok {
		if text != "" && !strings.HasSuffix(text, " ") {
			text += " "
		}
		return text + "@" + name + " "
	}
	return text[:strings.LastIndexByte(text, '@')] + "@" + name + " "
}

// ---------- Keys ----------

// watchKeyPress is a key pressed in the room. In says where the focus was:
// "field" for text, "slider", "choice" for tabs and radio buttons, which use the
// arrows themselves, "press" for any other button or link, "dialog", or "".
type watchKeyPress struct {
	Key           string
	Repeat, Shift bool
	In            string
}

// watchSeekStep is how many seconds an arrow key moves the video, and
// watchSeekLeap how many a page key does on the timeline.
const (
	watchSeekStep = 5.0
	watchSeekLeap = 30.0
)

// watchShortcut is what a key asks the room to do, or "". Whatever has the focus
// comes first: nobody typing pauses the film, and Space on a button presses it.
func watchShortcut(p watchKeyPress) string {
	switch p.In {
	case "dialog": // it closes itself
		return ""
	case "field":
		if p.Key == "Escape" {
			return "escapeField"
		}
		return ""
	}
	switch strings.ToLower(p.Key) {
	case "escape":
		return "escape"
	case "arrowleft", "arrowright":
		if p.Shift || p.In == "slider" || p.In == "choice" {
			return ""
		}
		if p.Key == "ArrowLeft" {
			return "back"
		}
		return "forward"
	}
	if p.Repeat { // a key held down would flicker between the two states
		return ""
	}
	switch strings.ToLower(p.Key) {
	case " ":
		if p.In == "" || p.In == "slider" {
			return "play"
		}
	case "k":
		return "play"
	case "m":
		return "mute"
	case "f":
		return "fullscreen"
	}
	return ""
}

// watchSeekKey is how far a key moves the timeline while the timeline has the
// focus. By itself a slider would go by its step, a quarter of a second.
func watchSeekKey(key string) float64 {
	switch key {
	case "ArrowRight", "ArrowUp":
		return watchSeekStep
	case "ArrowLeft", "ArrowDown":
		return -watchSeekStep
	case "PageUp":
		return watchSeekLeap
	case "PageDown":
		return -watchSeekLeap
	}
	return 0
}

// ---------- Text helpers ----------

// watchClock is the time a message was sent, the way the language writes it.
func watchClock(lang string, ms int64) string {
	layout := "3:04 PM"
	if lang == "es" {
		layout = "15:04"
	}
	return time.UnixMilli(ms).Local().Format(layout)
}

// watchClip shortens s to n characters.
func watchClip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// watchCount is a number with its noun: key names the singular, key+"s" the plural.
func watchCount(lang, key string, n int) string {
	if n != 1 {
		key += "s"
	}
	return fmt.Sprintf(wt(lang, key), n)
}

// setTime updates the timeline signals while keeping coarse clock text (curSec)
// and end-of-video state (isOver) silent unless they actually changed.
func (s *watchRoomState) setTime(at float64) {
	s.curTime.Set(at)
	sec := max(0, int(at))
	if sec != s.curSec.Peek() {
		s.curSec.Set(sec)
	}
	s.syncOver()
}

func (s *watchRoomState) syncOver() {
	dur := s.duration.Peek()
	over := s.playing.Peek() && dur > 0 && s.curTime.Peek() >= dur-0.5
	if over != s.isOver.Peek() {
		s.isOver.Set(over)
	}
}

// over says whether the video has run to its end. The server doesn't watch, so
// for it the room is still playing.
func (s *watchRoomState) over(t *rx.Track) bool {
	return s.isOver.Get(t)
}

// watchTongues are languages by their English names, which the server labels
// subtitles with, and their own, which whoever wants them can read.
var watchTongues = map[string][2]string{
	"en": {"English", "English"}, "es": {"Spanish", "Español"}, "fr": {"French", "Français"}, "de": {"German", "Deutsch"},
	"it": {"Italian", "Italiano"}, "pt": {"Portuguese", "Português"}, "nl": {"Dutch", "Nederlands"}, "pl": {"Polish", "Polski"},
	"ja": {"Japanese", "日本語"}, "ko": {"Korean", "한국어"}, "zh": {"Chinese", "中文"}, "ru": {"Russian", "Русский"},
	"uk": {"Ukrainian", "Українська"}, "ar": {"Arabic", "العربية"}, "hi": {"Hindi", "हिन्दी"}, "tr": {"Turkish", "Türkçe"},
}

// watchTrackLabel names a subtitle track. What follows the language, such as
// "(forced)", stays.
func watchTrackLabel(c watch.CaptionRef) string {
	if c.Label == "" {
		return strings.ToUpper(c.Lang)
	}
	if n, ok := watchTongues[c.Lang]; ok {
		if rest, found := strings.CutPrefix(c.Label, n[0]); found {
			return n[1] + rest
		}
	}
	return c.Label
}

// watchClockStep corrects cur, how far the server's clock is ahead, by a new
// measurement. The answer was written some time during the trip of rtt
// milliseconds, so the truth is at most half of that from offset. If cur lies
// further out it is wrong, however slow the network: a phone that slept stops
// counting. Within that span only a quick trip knows better.
func watchClockStep(cur, offset, rtt float64) float64 {
	const slack = 20 // the page may be busy when the answer comes
	switch {
	case math.Abs(offset-cur) > rtt/2+slack:
		return offset
	case rtt < 500:
		return cur + (offset-cur)*0.2
	}
	return cur
}

// watchErrText is what went wrong, and what to do about it, in the page's
// language. The server's errors carry a code; its own text is English only.
func watchErrText(lang, code string) string {
	if v, ok := watchStrings[lang]["err_"+code]; ok {
		return v
	}
	return wt(lang, "err_failed")
}

// watchMediaURL is where a room gets a part of a video: its file, stream,
// poster or captions.
func watchMediaURL(code string, m watch.MediaInfo, part string) string {
	u := "/watch/api/rooms/" + url.PathEscape(code) + "/media/" + url.PathEscape(m.ID) + "/" + part
	if m.Version != "" {
		u += "?v=" + url.QueryEscape(m.Version)
	}
	return u
}

// watchAutoTrack picks subtitles nobody chose: in the page's language, else
// the browser's, else the first.
func watchAutoTrack(tracks []watch.CaptionRef, pageLang, browserLang string) int {
	for _, l := range []string{pageLang, browserLang} {
		if len(l) < 2 {
			continue
		}
		for i, c := range tracks {
			if strings.HasPrefix(strings.ToLower(c.Lang), strings.ToLower(l[:2])) {
				return i
			}
		}
	}
	return 0
}

// watchInviteURL is the link that opens /watch with the room code prefilled.
func watchInviteURL(lang, code string) string {
	base := watchOrigin() + watchPathFor(lang, "")
	if code == "" {
		return base
	}
	return base + "?code=" + code
}
