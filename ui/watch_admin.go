package ui

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// Watch Admin's owner-only calls, for /watch/admin inside cmd/private.
var (
	WatchAdminGet = rpc.Query[struct{}, watch.AdminState](API, "watch.adminGet")
	WatchAdminAct = rpc.Action[WatchAdminActIn, watch.AdminState](API, "watch.adminAct")
)

// WatchAdminActIn is one thing done on /watch/admin: to a room, a person in it,
// a video or a setting.
type WatchAdminActIn struct {
	Action     string  `json:"action"`
	Locked     bool    `json:"locked,omitempty"`
	RoomID     string  `json:"roomId,omitempty"`
	MemberID   string  `json:"memberId,omitempty"`
	MediaID    string  `json:"mediaId,omitempty"`
	QuotaGB    float64 `json:"quotaGB,omitempty"`
	EmptyHours int     `json:"emptyHours,omitempty"`
	IdleHours  int     `json:"idleHours,omitempty"`
}

// watchAdminPoll is how often the page looks at the rooms again.
const watchAdminPoll = 15 * time.Second

func loadWatchAdmin(ctx context.Context, _ *router.Context) (watch.AdminState, error) {
	return WatchAdminGet.Call(ctx, struct{}{})
}

// watchAdmin is what the page's parts share. Each kind of thing has a signal of
// its own, so looking again redraws only what changed: a half-confirmed button
// or a half-typed number stays.
type watchAdmin struct {
	ctx                  context.Context
	locked, busy         *rx.Signal[bool]
	rooms                *rx.Signal[[]watch.AdminRoom]
	media                *rx.Signal[[]watch.MediaInfo]
	used, quota          *rx.Signal[int64]
	quotaGB, empty, idle *rx.Signal[string]
	toaster              *widgets.Toaster // what came of it, in sight wherever the page is scrolled to
}

func (a *watchAdmin) done(text string) {
	a.toaster.Show(widgets.Toast{Title: kit.Lit(text), Tone: widgets.ToneSuccess})
}

func (a *watchAdmin) failed(what, why string) {
	a.toaster.Show(widgets.Toast{Title: kit.Lit(what), Text: kit.Lit(why), Tone: widgets.ToneDanger})
}

func (a *watchAdmin) take(st watch.AdminState, settings bool) {
	rooms := make([]watch.AdminRoom, len(st.Rooms))
	for i, r := range st.Rooms {
		// To the minute, so that a video that plays isn't a change every time.
		r.Position = float64(int(r.Position) / 60 * 60)
		r.LastActiveAt = 0
		rooms[i] = r
	}
	rx.Batch(a.ctx, func() {
		a.locked.Set(st.SiteLocked)
		a.rooms.Set(rooms)
		a.media.Set(st.Media)
		a.used.Set(st.UsedBytes)
		a.quota.Set(st.QuotaBytes)
		if settings {
			a.quotaGB.Set(strconv.FormatFloat(st.QuotaGB, 'f', -1, 64))
			a.empty.Set(strconv.Itoa(st.Retention.EmptyHours))
			a.idle.Set(strconv.Itoa(st.Retention.IdleHours))
		}
	})
}

func (a *watchAdmin) act(in WatchAdminActIn, done string) {
	if a.busy.Peek() {
		return
	}
	a.busy.Set(true)
	app.Go(a.ctx, func(ctx context.Context) {
		next, err := WatchAdminAct.Call(ctx, in)
		a.busy.Set(false)
		if err != nil {
			a.failed("That didn't work", messageOf(err))
			if in.Action == "setLock" {
				a.locked.Set(!in.Locked) // the switch goes back
			}
			return
		}
		a.take(next, in.Action == "setQuota" || in.Action == "setRetention")
		a.done(done)
	})
}

// button is a small button that does one thing, asking first if sure is set.
func (a *watchAdmin) button(ctx context.Context, label, sure, name string, variant kit.Variant, in WatchAdminActIn, done string) h.Node {
	o := kit.ButtonOpts{Label: kit.Lit(label), Variant: variant, Common: kit.Common{Size: kit.SizeSm, Disabled: a.busy.Get}, OnClick: func() { a.act(in, done) }}
	if sure != "" {
		o.ConfirmLabel = kit.Lit(sure)
	}
	switch {
	case name == "":
	case sure != "":
		// An AriaLabel would stay on while the button asks, and nobody would hear
		// the question (Widgets #352).
		o.Common.Attrs = []h.Item{h.Attr("title", name)}
	default:
		o.AriaLabel = kit.Lit(label + " " + name)
	}
	return kit.Button(ctx, o)
}

// WatchAdminPage runs the Screening Room, at /watch/admin inside cmd/private.
func WatchAdminPage(ctx context.Context, _ *router.Context, data rx.Read[watch.AdminState]) h.Node {
	a := &watchAdmin{
		ctx: ctx, locked: rx.New(false), busy: rx.New(false),
		rooms: rx.NewEqual(nil, func(x, y []watch.AdminRoom) bool { return reflect.DeepEqual(x, y) }),
		media: rx.NewEqual(nil, func(x, y []watch.MediaInfo) bool { return reflect.DeepEqual(x, y) }),
		used:  rx.New(int64(0)), quota: rx.New(int64(0)),
		quotaGB: rx.New(""), empty: rx.New(""), idle: rx.New(""),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}),
	}
	a.take(data.Peek(), true)
	rx.Interval(ctx, watchAdminPoll, func() {
		if watchDocHidden() || a.busy.Peek() {
			return
		}
		app.Go(ctx, func(ctx context.Context) {
			if st, err := WatchAdminGet.Call(ctx, struct{}{}); err == nil && !a.busy.Peek() {
				a.take(st, false)
			}
		})
	})

	return workspaceShell(ctx, wsPage{Key: "watch", Title: "Watch Admin", Actions: func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open lobby"), Href: "/watch", Leading: cue("play"), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{cta.Sheet()}}})
	}}, func(ctx context.Context) h.Node {
		return h.Section(wsStack.Sheet(), h.Data("ec", "watch-admin"), h.Attr("aria-labelledby", "watch-admin-title"),
			wsHeader(ctx, "watch-admin-title", "Watch Admin", "Who can come in, what is on, and what is in the library."),
			h.Div(watchAdminLock.Sheet(),
				h.P(watchZero.Sheet(), h.Text(func(t *rx.Track) string {
					if a.locked.Get(t) {
						return "The site is locked. Guests see a waiting room that opens by itself when you unlock."
					}
					return "The site is open. Guests with a room code can join."
				})),
				kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Lock the site"), On: a.locked, Pending: a.busy.Get, OnText: kit.Lit("Locked"), OffText: kit.Lit("Open"), OnChange: func(v bool) {
					done := "Site unlocked. Waiting guests can join now."
					if v {
						done = "Site locked. New guests wait outside."
					}
					a.act(WatchAdminActIn{Action: "setLock", Locked: v}, done)
				}}),
			),
			a.toaster.Node(ctx),
			a.roomSection(ctx),
			a.librarySection(ctx),
			h.Div(watchAdminGrid.Sheet(), a.quotaForm(ctx), a.retentionForm(ctx)),
		)
	})
}

func (a *watchAdmin) roomSection(ctx context.Context) h.Node {
	return h.Section(watchAdminBox.Sheet(), h.Attr("aria-label", "Rooms"),
		h.Div(watchAdminHead.Sheet(),
			h.H2(watchSectionTitle.Sheet(), h.Text(func(t *rx.Track) string {
				if n := len(a.rooms.Get(t)); n > 0 {
					return fmt.Sprintf("Open rooms (%d)", n)
				}
				return "Open rooms"
			})),
			h.If(func(t *rx.Track) bool { return len(a.rooms.Get(t)) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(watchRow.Sheet(),
					a.button(ctx, "Close unused rooms", "", "", kit.Secondary, WatchAdminActIn{Action: "prune"}, "Unused rooms closed."),
					a.button(ctx, "Close all", "Close every room?", "", kit.Ghost, WatchAdminActIn{Action: "closeAll"}, "All rooms closed."),
				)
			}),
		),
		widgets.Table(ctx, widgets.TableOpts[watch.AdminRoom]{
			Common: kit.Common{AriaLabel: kit.Lit("Open rooms")}, Rows: a.rooms, Key: func(r watch.AdminRoom) string { return r.ID }, Stack: true, Ruled: true,
			Empty: kit.Lit("No rooms are open. Open one from the lobby."),
			Columns: []widgets.Column[watch.AdminRoom]{
				{ID: "room", Title: kit.Lit("Room"), RowHeader: true, Value: func(r watch.AdminRoom) string { return r.ID }, Cell: func(_ context.Context, r watch.AdminRoom) h.Node {
					return h.Div(watchAdminCell.Sheet(), h.Strong(h.T(r.ID)), h.Span(watchSmall.Sheet(), h.T(watchRoomRules(r))))
				}},
				{ID: "video", Title: kit.Lit("Video"), Value: func(r watch.AdminRoom) string { return r.Video }, Cell: func(_ context.Context, r watch.AdminRoom) h.Node {
					if r.Video == "" {
						return h.Span(watchQuiet.Sheet(), h.T("None yet"))
					}
					state := "Paused"
					if r.Playing {
						state = "Playing"
					}
					return h.Div(watchAdminCell.Sheet(), h.Span(h.T(r.Video)), h.Span(watchSmall.Sheet(), h.T(fmt.Sprintf("%s, %d of %d min", state, int(r.Position)/60, int(r.Duration+59)/60))))
				}},
				{ID: "people", Title: kit.Lit("People"), Value: func(r watch.AdminRoom) string { return strconv.Itoa(len(r.Members)) }, Cell: a.people},
				{ID: "acts", Title: kit.Lit("Actions"), Value: func(watch.AdminRoom) string { return "" }, Cell: func(ctx context.Context, r watch.AdminRoom) h.Node {
					return h.Div(watchRow.Sheet(),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Enter"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Enter " + r.ID)}, OnClick: func() { loadPage("/watch/" + r.ID) }}),
						a.button(ctx, "Close room", "Close it for everyone?", "", kit.Ghost, WatchAdminActIn{Action: "closeRoom", RoomID: r.ID}, "Closed "+r.ID+"."),
					)
				}},
			},
		}),
	)
}

func watchRoomRules(r watch.AdminRoom) string {
	rules := []string{wt("en", "mode_"+string(r.ControlMode))}
	if r.HasPin {
		rules = append(rules, "PIN")
	}
	if r.RequireApproval {
		rules = append(rules, "approves guests")
	}
	if r.Stale {
		rules = append(rules, "unused")
	}
	return strings.Join(rules, ", ")
}

func (a *watchAdmin) people(ctx context.Context, r watch.AdminRoom) h.Node {
	if len(r.Members) == 0 {
		return h.Span(watchQuiet.Sheet(), h.T("Nobody"))
	}
	items := []h.Item{watchAdminPeople.Sheet()}
	for _, m := range r.Members {
		state := "away"
		if m.Online {
			state = "here"
		}
		if m.Host {
			state = "host, " + state
		} else if !m.Approved {
			state = "waiting to come in"
		}
		acts := h.None()
		if !m.Host {
			host := h.None()
			if m.Approved {
				host = a.button(ctx, "Make host", "", m.Name, kit.Ghost, WatchAdminActIn{Action: "transferHost", RoomID: r.ID, MemberID: m.ID}, m.Name+" is now the host of "+r.ID+".")
			}
			acts = h.Fragment(host, a.button(ctx, "Remove", "Remove them?", m.Name, kit.Ghost, WatchAdminActIn{Action: "kick", RoomID: r.ID, MemberID: m.ID}, "Removed "+m.Name+"."))
		}
		items = append(items, h.Li(watchAdminPerson.Sheet(), h.Span(h.T(m.Name)), h.Span(watchSmall.Sheet(), h.T(state)), acts))
	}
	return h.Ul(items...)
}

func (a *watchAdmin) librarySection(ctx context.Context) h.Node {
	kinds := map[string]string{"youtube": "YouTube", "hls": "Stream", "file": "File"}
	subs := func(m watch.MediaInfo) string {
		langs := make([]string, 0, len(m.Captions))
		for _, c := range m.Captions {
			langs = append(langs, c.Label)
		}
		return strings.Join(langs, ", ")
	}
	// A phone stacks the cells without their headings, where a bare "None" says
	// nothing. There one line under the title takes their place.
	facts := func(m watch.MediaInfo) string {
		out := []string{kinds[m.Kind]}
		if m.Duration > 0 {
			out = append(out, watch.FormatDuration(m.Duration))
		}
		if m.Size > 0 {
			out = append(out, watch.FormatSize(m.Size))
		}
		if s := subs(m); s != "" {
			out = append(out, "subtitles in "+s)
		}
		return strings.Join(out, ", ")
	}
	return h.Section(watchAdminBox.Sheet(), h.Data("ec", "watch-library"), h.Attr("aria-label", "Library"),
		h.Div(watchAdminHead.Sheet(),
			h.H2(watchSectionTitle.Sheet(), h.Text(func(t *rx.Track) string {
				if n := len(a.media.Get(t)); n > 0 {
					return fmt.Sprintf("Library (%d)", n)
				}
				return "Library"
			})),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Rescan the folder"), Leading: cue("refresh"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: a.busy.Get}, OnClick: func() {
				a.act(WatchAdminActIn{Action: "rescan"}, "Library rescanned.")
			}}),
		),
		widgets.Table(ctx, widgets.TableOpts[watch.MediaInfo]{
			Common: kit.Common{AriaLabel: kit.Lit("Library")}, Rows: a.media, Key: func(m watch.MediaInfo) string { return m.ID }, Stack: true, Ruled: true, SortBy: "title",
			Empty: kit.Lit("No videos yet. Upload them from a room's Library tab."),
			Columns: []widgets.Column[watch.MediaInfo]{
				{ID: "title", Title: kit.Lit("Title"), RowHeader: true, Sortable: true, Value: func(m watch.MediaInfo) string { return m.Title }, Cell: func(_ context.Context, m watch.MediaInfo) h.Node {
					return h.Div(watchAdminCell.Sheet(), h.Span(h.T(m.Title)), h.Div(watchNarrowOnly.Sheet(), h.Span(watchSmall.Sheet(), h.T(facts(m)))))
				}},
				{ID: "kind", Title: kit.Lit("Kind"), Value: func(m watch.MediaInfo) string { return kinds[m.Kind] }},
				{ID: "length", Title: kit.Lit("Length"), Numeric: true, Sortable: true, Less: func(x, y watch.MediaInfo) int { return int(x.Duration - y.Duration) }, Value: func(m watch.MediaInfo) string {
					if m.Duration <= 0 {
						return "Unknown"
					}
					return watch.FormatDuration(m.Duration)
				}},
				{ID: "size", Title: kit.Lit("Size"), Numeric: true, Sortable: true, Less: func(x, y watch.MediaInfo) int { return int((x.Size - y.Size) >> 10) }, Value: func(m watch.MediaInfo) string {
					if m.Size <= 0 {
						return "None"
					}
					return watch.FormatSize(m.Size)
				}},
				{ID: "subs", Title: kit.Lit("Subtitles"), Value: func(m watch.MediaInfo) string {
					if s := subs(m); s != "" {
						return s
					}
					return "None"
				}},
				{ID: "acts", Title: kit.Lit("Actions"), Value: func(watch.MediaInfo) string { return "" }, Cell: func(ctx context.Context, m watch.MediaInfo) h.Node {
					return a.button(ctx, "Delete", "Delete it for good?", m.Title, kit.Secondary, WatchAdminActIn{Action: "deleteMedia", MediaID: m.ID}, "Deleted "+m.Title+".")
				}},
			},
		}),
	)
}

func (a *watchAdmin) quotaForm(ctx context.Context) h.Node {
	save := func() {
		gb, err := strconv.ParseFloat(strings.TrimSpace(strings.Replace(a.quotaGB.Peek(), ",", ".", 1)), 64)
		if err != nil || gb <= 0 {
			a.failed("The limit wasn't saved", "Enter it as a number of gigabytes.")
			return
		}
		a.act(WatchAdminActIn{Action: "setQuota", QuotaGB: gb}, "Storage limit saved.")
	}
	return h.Form(watchAdminBox.Sheet(), h.FormSubmit(a.busy.Get, save), h.Attr("aria-label", "Storage"),
		h.H2(watchSectionTitle.Sheet(), h.T("Storage")),
		kit.Progress(ctx, kit.ProgressOpts{
			Label: kit.Fn(func(t *rx.Track) string {
				return watch.FormatSize(a.used.Get(t)) + " of " + watch.FormatSize(a.quota.Get(t)) + " used"
			}),
			Value: func(t *rx.Track) float64 {
				if q := a.quota.Get(t); q > 0 {
					return min(100, float64(a.used.Get(t))/float64(q)*100)
				}
				return 0
			},
		}),
		h.Div(watchPinRow.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Limit in GB"), Name: "quota", Value: a.quotaGB, InputMode: "decimal", Autocomplete: "off"}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save limit"), Type: kit.TypeSubmit, Variant: kit.Secondary}),
		),
	)
}

func (a *watchAdmin) retentionForm(ctx context.Context) h.Node {
	save := func() {
		empty, err1 := strconv.Atoi(strings.TrimSpace(a.empty.Peek()))
		idle, err2 := strconv.Atoi(strings.TrimSpace(a.idle.Peek()))
		if err1 != nil || err2 != nil || empty < 0 || idle < 0 {
			a.failed("The hours weren't saved", "Enter whole hours, or 0 for never.")
			return
		}
		a.act(WatchAdminActIn{Action: "setRetention", EmptyHours: empty, IdleHours: idle}, "Closing times saved.")
	}
	return h.Form(watchAdminBox.Sheet(), h.FormSubmit(a.busy.Get, save), h.Attr("aria-label", "Unused rooms"),
		h.H2(watchSectionTitle.Sheet(), h.T("Unused rooms")),
		h.P(watchZero.Sheet(), h.T("Rooms nobody is watching close by themselves after this many hours. 0 means never.")),
		h.Div(watchPair.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Once everyone has left"), Name: "empty_hours", Value: a.empty, InputMode: "numeric", Autocomplete: "off"}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("While members are away"), Name: "idle_hours", Value: a.idle, InputMode: "numeric", Autocomplete: "off"}),
		),
		h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save hours"), Type: kit.TypeSubmit, Variant: kit.Secondary})),
	)
}
