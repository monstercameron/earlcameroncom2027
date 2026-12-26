package ui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/sanitize"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// watchRoom is one visit to a room: its state, and what the parts of the page
// share.
type watchRoom struct {
	*watchRoomState
	rc   *router.Context
	mode *widgets.ModeToggle

	// The message being written.
	draft     *rx.Signal[string]
	replyTo   *rx.Signal[int64]
	spoiler   *rx.Signal[bool]
	stampTime *rx.Signal[bool]

	toaster *widgets.Toaster
}

func (r *watchRoom) t(key string) string { return wt(r.lang, key) }

func (r *watchRoom) lobby() {
	if r.rc != nil {
		goPage(r.rc, watchPathFor(r.lang, ""))
	}
}

// WatchRoomPage is a room, at /watch/{code} and /es/watch/{code}. The video
// lives in an element that reads no signal, so it is never drawn again; every
// other thing on screen listens only to what it shows.
func WatchRoomPage(ctx context.Context, rc *router.Context) h.Node {
	i18n.SyncDocumentLang(ctx)
	lang := langOf(ctx)
	code := ""
	if rc != nil {
		code = watch.NormalizeRoomID(rc.PeekPathValue("code"))
	}
	r := &watchRoom{
		watchRoomState: newWatchRoomState(code, lang), rc: rc,
		draft: rx.New(""), replyTo: rx.New(int64(0)), spoiler: rx.New(false), stampTime: rx.New(false),
	}
	rx.OnCleanup(ctx, r.rt.Destroy)
	r.mode, _ = newMode(ctx)
	r.toaster = watchToaster(ctx, lang, r.theme, widgets.ToastTop)

	yes := func(on rx.Getter[bool]) rx.Getter[string] {
		return func(t *rx.Track) string {
			if on(t) {
				return "yes"
			}
			return ""
		}
	}
	m := pageMeta{Path: watchPathFor(lang, code), Title: wt(lang, "title") + ": " + code, Extra: []h.Item{head.Robots("noindex, nofollow")}}
	return h.WithContext(ctx, h.Div(
		watchShell.Sheet(),
		h.Data("ec", "watch-room"),
		h.BindAttr("data-theme", r.theme),
		// The page's shape, for the style sheet.
		h.BindAttr("data-immersive", yes(r.covers)),
		h.BindAttr("data-idle", yes(r.idle.Get)),
		h.BindAttr("data-kb", yes(r.keyboard.Get)),
		h.BindAttr("data-panel", func(t *rx.Track) string {
			if r.panelShown(t) {
				return "open"
			}
			return "closed"
		}),
		h.OnMount(func(context.Context, *h.ElRef) { r.rt.Start(ctx) }),
		h.Group(m.items(ctx)...),
		h.Div(bootBar.Sheet(), h.Attr("data-ec", "boot"), h.Attr("aria-hidden", "true"), h.Div(bootFill.Sheet())),
		r.topBar(ctx),
		h.Main(watchBody.Sheet(), h.ID("main"),
			h.If(r.inTheater, r.theater),
			h.If(func(t *rx.Track) bool { return !r.inTheater(t) }, r.door),
		),
		r.detailsDialog(ctx),
		r.toaster.Node(ctx),
	))
}

// covers reports whether the video fills the screen. A phone on its side has the
// shape for it at the door too, but there the bar stays: it holds the page's
// title, the way back and the other language.
func (r *watchRoom) covers(t *rx.Track) bool { return r.immersive.Get(t) && r.inTheater(t) }

// theme is the visitor's, but a video that fills the screen is watched in the dark.
func (r *watchRoom) theme(t *rx.Track) string {
	if r.covers(t) {
		return "dark"
	}
	return r.mode.Mode()(t)
}

// ---------- The bar above ----------

func (r *watchRoom) topBar(ctx context.Context) h.Node {
	copied, mark := watchCopied(ctx)
	return h.Header(watchBar.Sheet(), h.Data("ec", "watch-bar"),
		h.Button(watchBarBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t("backToLobby")), h.Attr("title", r.t("backToLobby")), h.OnClick(func(h.Event) { r.lobby() }), wicon(ctx, "arrow-left")),
		h.If(r.isOwner.Get, func(ctx context.Context) h.Node {
			return h.A(watchBarBtn.Sheet(), h.Data("ec", "ws-return"), h.Href("/hub"), h.Attr("aria-label", r.t("hubBtn")), wicon(ctx, "home"), h.Span(watchWideOnly.Sheet(), h.T(r.t("hubBtn"))))
		}),
		h.Div(watchBarTitle.Sheet(),
			h.H1(watchBarName.Sheet(), h.Text(func(t *rx.Track) string {
				if m := r.media.Get(t); m != nil && m.Title != "" {
					return m.Title
				}
				return r.t("title")
			})),
			h.P(watchBarCode.Sheet(), h.T(r.roomCode)),
		),
		h.If(func(t *rx.Track) bool { m := r.media.Get(t); return m != nil && m.Described && r.inTheater(t) }, func(ctx context.Context) h.Node {
			return h.Button(watchBarBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t("movieDetails")), h.Attr("title", r.t("movieDetails")), h.OnClick(func(h.Event) {
				if m := r.media.Peek(); m != nil {
					r.rt.Details(m.ID, false)
				}
			}), wicon(ctx, "info"))
		}),
		h.Span(watchBarGap.Sheet()),
		h.If(r.inTheater, func(ctx context.Context) h.Node {
			label := func(t *rx.Track) string {
				if copied.Get(t) {
					return r.t("copied")
				}
				return r.t("inviteBtn")
			}
			return h.Fragment(
				h.Button(watchBarBtn.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-invite"), h.BindAttr("aria-label", label), h.Attr("title", r.t("inviteFriends")),
					h.OnClick(func(h.Event) { r.invite(mark) }),
					// A phone shows only the icon, so it has to say it too.
					h.Key(copied.Get, func(ctx context.Context, done bool) h.Node {
						if done {
							return wicon(ctx, "check")
						}
						return wicon(ctx, "share")
					}),
					h.Span(watchWideOnly.Sheet(), h.Text(label)),
				),
			)
		}),
		h.If(r.inTheater, func(ctx context.Context) h.Node {
			return h.Button(watchBarBtn.Sheet(), watchWideFlex.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-overlays"),
				h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(r.hideOverlays.Get(t)) }),
				h.OnClick(func(h.Event) { r.rt.SetOverlays(r.hideOverlays.Peek()) }), wicon(ctx, "overlays"), h.Span(h.T(r.t("hideOverlays"))))
		}),
		// On a phone it moves into the settings, which aren't there at the door.
		h.IfElse(r.inTheater, func(context.Context) h.Node {
			return router.Link(watchPathFor(watchOtherLang(r.lang), r.roomCode), watchBarBtn.Sheet(), watchWideFlex.Sheet(), h.Attr("lang", watchOtherLang(r.lang)), h.T(r.t("langToggle")))
		}, func(context.Context) h.Node {
			return router.Link(watchPathFor(watchOtherLang(r.lang), r.roomCode), watchBarBtn.Sheet(), h.Attr("lang", watchOtherLang(r.lang)), h.T(r.t("langToggle")))
		}),
		h.Span(watchLiveBox.Sheet(), h.Attr("role", "status"), h.Key(r.liveState, func(ctx context.Context, st string) h.Node {
			if st == "" {
				return h.None()
			}
			if st == "live" {
				return h.Span(watchLive.Sheet(), h.Data("ec", "watch-live"), h.Data("state", st),
					h.Span(watchLiveDot.Sheet(), h.Data("ec", "watch-live-dot"), h.Attr("aria-hidden", "true")),
					h.Span(watchLiveText.Sheet(), h.T(r.t(st))),
				)
			}
			return h.Button(watchLiveBtn.Sheet(), h.Data("ec", "watch-live"), h.Attr("type", "button"),
				h.Data("state", st), h.Attr("title", r.t("reconnectNow")), h.Attr("aria-label", r.t(st)+" — "+r.t("reconnectNow")),
				h.OnClick(func(h.Event) { r.rt.ReconnectNow() }),
				h.Span(watchLiveDot.Sheet(), h.Data("ec", "watch-live-dot"), h.Attr("aria-hidden", "true")),
				h.Span(watchLiveText.Sheet(), h.T(r.t(st))),
			)
		})),
		h.If(func(t *rx.Track) bool { return r.inTheater(t) && r.wide.Get(t) }, func(ctx context.Context) h.Node {
			return h.Button(watchBarBtn.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-panel-toggle"),
				h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(r.panelOpen.Get(t)) }),
				h.Attr("aria-label", r.t("panelToggle")), h.Attr("title", r.t("panelToggle")),
				h.OnClick(func(h.Event) {
					r.rt.SetPanel(!r.panelOpen.Peek())
					if r.panelOpen.Peek() && r.tab.Peek() == "chat" {
						r.unread.Set(0)
					}
				}),
				wicon(ctx, "panel"), r.unreadBadge(func(t *rx.Track) bool { return !r.panelOpen.Get(t) }),
			)
		}),
	)
}

func (r *watchRoom) liveState(t *rx.Track) string {
	switch {
	case !r.joined.Get(t) || r.endedReason.Get(t) != "":
		return ""
	case r.offline.Get(t):
		return "offline"
	case r.connected.Get(t):
		return "live"
	case r.reconnecting.Get(t):
		return "reconnecting"
	}
	return "offline"
}

func (r *watchRoom) unreadBadge(when rx.Getter[bool]) h.Node {
	return h.If(func(t *rx.Track) bool { return r.unread.Get(t) > 0 && when(t) }, func(context.Context) h.Node {
		return h.Span(watchBadge.Sheet(), h.Text(func(t *rx.Track) string {
			if n := r.unread.Get(t); n < 100 {
				return strconv.Itoa(n)
			}
			return "99+"
		}), h.Span(ds.SrOnly, h.T(" "+r.t("unreadWord"))))
	})
}

// invite opens the phone's share sheet, or copies the link where there is none.
func (r *watchRoom) invite(mark func(bool)) { watchInvite(r.lang, r.roomCode, r.toaster, mark) }

// copied passes on whether something was copied, and says so when it wasn't.
func (r *watchRoom) copied(mark func(bool)) func(bool) {
	return func(ok bool) {
		mark(ok)
		if !ok {
			r.rt.Fail("copy_failed")
		}
	}
}

// ---------- The door: before the room, and after it ----------

func (r *watchRoom) door(ctx context.Context) h.Node {
	state := func(t *rx.Track) string {
		switch {
		case r.endedReason.Get(t) != "":
			return r.endedReason.Get(t)
		case !r.loaded.Get(t):
			return "opening"
		case !r.joined.Get(t) && r.siteLocked.Get(t):
			return "locked"
		case !r.joined.Get(t):
			return "join"
		}
		return "pending"
	}
	return h.Div(watchDoorWrap.Sheet(), watchTicket(r.lang, watchLit(r.roomCode), h.Key(state, func(ctx context.Context, st string) h.Node {
		say := func(title, body string, more ...h.Item) h.Node {
			waiting := h.None()
			if st == "locked" || st == "pending" {
				waiting = h.Span(watchWaitDot.Sheet(), h.Attr("aria-hidden", "true"))
			}
			items := []h.Item{watchStack.Sheet(), h.Attr("role", "status"), h.Data("door", st),
				h.Div(watchWaitRow.Sheet(), waiting, h.H2(watchTicketTitle.Sheet(), h.T(r.t(title)))), h.P(watchZero.Sheet(), h.T(r.t(body)))}
			return h.Div(append(items, more...)...)
		}
		back := func() h.Node {
			return h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("backToLobby")), Leading: cue("arrow-left"), Variant: kit.Secondary, OnClick: r.lobby}))
		}
		switch st {
		case "opening":
			return h.P(watchQuiet.Sheet(), h.T(r.t("opening")))
		case "kicked":
			return say("kickedTitle", "kickedBody", back())
		case "denied":
			return say("deniedTitle", "deniedBody", back())
		case "closed":
			return say("closedTitle", "closedBody", back())
		case "locked":
			return say("lockedTitle", "lockedBody")
		case "pending":
			return say("pendingTitle", "pendingBody", back())
		}
		return r.joinForm(ctx)
	})))
}

func (r *watchRoom) joinForm(ctx context.Context) h.Node {
	name, pin, failed, busy := rx.New(watchNameFor(r.isOwner.Peek())), rx.New(""), rx.New(""), rx.New(false)
	submit := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		failed.Set("")
		r.rt.JoinRoom(name.Peek(), pin.Peek(), func(errCode string) {
			busy.Set(false)
			failed.Set(errCode)
			if field := watchErrField(errCode); field != "" {
				watchFocus(field)
			}
		})
	}
	return h.Form(watchStack.Sheet(), h.Data("ec", "watch-join"), h.Data("door", "join"), h.FormSubmit(busy.Get, submit),
		h.OnMount(func(context.Context, *h.ElRef) {
			watchFocus(watchDoorFocus(r.roomCode, name.Peek(), r.needsPin.Peek()))
		}),
		h.H2(watchTicketTitle.Sheet(), h.T(r.t("gateTitle"))),
		watchNameField(ctx, r.lang, name),
		h.If(r.needsPin.Get, func(ctx context.Context) h.Node { return watchPinField(ctx, r.lang, pin) }),
		watchErr(r.lang, failed.Get),
		h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(r.t("joinBtn")), Leading: cue("play"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit(r.t("joining")),
			Common: kit.Common{Attrs: []h.Item{cta.Sheet()}},
		})),
	)
}

// ---------- The theater ----------

func (r *watchRoom) theater(ctx context.Context) h.Node {
	return h.Div(watchGrid.Sheet(), h.Data("ec", "watch-grid"),
		h.OnPointerMove(func(h.Event) {
			if r.immersive.Peek() {
				r.rt.Poke()
			}
		}),
		h.OnDocument("pointerdown", func(e h.Event) {
			if r.settings.Peek() && !watchInside(e, `[data-ec="watch-settings"], [data-ec="watch-settings-btn"]`) {
				r.settings.Set(false)
			}
		}),

		h.Div(watchStageCol.Sheet(), h.Data("ec", "watch-console"),
			h.Div(watchConsole.Sheet(), h.Data("ec", "watch-console-box"), r.stage(ctx), r.deck(ctx)),
		),
		r.panel(ctx),
	)
}

func (r *watchRoom) stage(ctx context.Context) h.Node {
	host := &h.ElRef{}
	hasMedia := func(t *rx.Track) bool { return r.media.Get(t) != nil }
	return h.Div(watchStage.Sheet(), h.Data("ec", "watch-stage"), h.Attr("data-theme", "dark"),
		// The video's own element. It reads no signal and has no children of ours:
		// the player fills it and nothing here ever draws it again.
		h.Div(watchMediaHost.Sheet(), h.Data("ec", "watch-media-host"), h.Ref(host), h.OnMount(func(context.Context, *h.ElRef) { r.rt.MountStage(host) })),

		// Presses land here, not in YouTube's frame, whose own controls would move
		// one person out of step.
		h.Div(watchShield.Sheet(), h.Data("ec", "watch-shield"),
			h.OnClick(func(h.Event) {
				if r.held.Peek() || (r.needsTap.Peek() && r.playing.Peek()) {
					r.rt.CatchUp()
					return
				}
				r.rt.TapStage()
			}),
			h.OnDblClick(func(h.Event) { r.rt.ToggleFullscreen() }),
		),

		h.If(func(t *rx.Track) bool { return !hasMedia(t) }, func(ctx context.Context) h.Node {
			return h.Div(watchEmpty.Sheet(), wicon(ctx, "film"),
				h.P(watchZero.Sheet(), h.Text(func(t *rx.Track) string {
					if r.isHost(t) {
						return r.t("noVideoHost")
					}
					return r.t("noVideoGuest")
				})),
				h.If(r.isHost, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("chooseVideo")), Variant: kit.Secondary, OnClick: func() { r.showTab("library") }})
				}),
			)
		}),
		r.cue(),
		r.skipCue(ctx),
		r.floating(ctx),
		r.notices(ctx),
	)
}

// cue is the subtitle. While someone adjusts how it looks and nobody is
// speaking, a sample stands in.
func (r *watchRoom) cue() h.Node {
	markup := func(t *rx.Track) string {
		if c := r.activeCueHTML.Get(t); c != "" {
			return c
		}
		if r.tab.Get(t) == "subs" && r.panelShown(t) && r.subSettings.Get(t).TrackIndex != -1 {
			if m := r.media.Get(t); m != nil && len(m.Captions) > 0 {
				return r.t("subsSample")
			}
		}
		return ""
	}
	return h.Div(watchCueLayer.Sheet(), h.Data("ec", "watch-cue"),
		h.Attach(func(t *rx.Track, el *h.ElRef) func() {
			s := r.subSettings.Get(t)
			vars := subCueCSSVars(s, r.liteActive.Get(t))
			vars["--sub-pos"] = fmt.Sprintf("%.0f%%", s.Position)
			watchSetCSSVars(el, vars)
			return nil
		}),
		h.If(func(t *rx.Track) bool { return markup(t) != "" }, func(context.Context) h.Node {
			// watch.CueHTML escapes everything but <i>, <b> and <u>.
			return h.Div(watchCueText.Sheet(), h.Key(markup, func(_ context.Context, s string) h.Node {
				words := func() h.Node { return h.RawHTML(sanitize.TrustedHTML(s)) }
				return h.Fragment(
					h.If(func(t *rx.Track) bool { return r.subSettings.Get(t).BgOpacity >= 0.01 }, func(context.Context) h.Node {
						return h.Div(watchCuePart.Sheet(), watchCueBack.Sheet(), h.Attr("aria-hidden", "true"), h.Span(watchCuePlate.Sheet(), words()))
					}),
					h.Div(watchCuePart.Sheet(), watchCueFront.Sheet(), h.Data("ec", "watch-cue-text"), h.Span(watchCueWords.Sheet(), words())),
				)
			}))
		}),
	)
}

// skipCue shows how far the arrow keys have moved the video, on the side it went
// to. It says so to a screen reader once, when the presses are over.
func (r *watchRoom) skipCue(ctx context.Context) h.Node {
	side := func(t *rx.Track) string {
		if r.skip.Get(t).seconds() < 0 {
			return "back"
		}
		return "forward"
	}
	return h.Fragment(
		h.Div(watchSkipCue.Sheet(), h.Data("ec", "watch-skip"), h.Attr("aria-hidden", "true"), h.BindAttr("data-side", side),
			h.BindAttr("data-on", func(t *rx.Track) string {
				if r.skipOn.Get(t) {
					return "yes"
				}
				return ""
			}),
			h.Key(side, func(ctx context.Context, s string) h.Node { return wicon(ctx, "skip-"+s) }),
			h.Span(h.Text(func(t *rx.Track) string { return r.skip.Get(t).text() })),
		),
		h.Span(ds.SrOnly, h.Data("ec", "watch-skip-say"), h.Attr("role", "status"), h.Text(r.skipSay.Get)),
	)
}

// floating is what drifts over the video: reactions, messages while the chat is
// out of sight, and in full screen a few reactions to press and the way to the
// chat.
func (r *watchRoom) floating(ctx context.Context) h.Node {
	reactions := []h.Item{watchDockReacts.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("reactionsLabel"))}
	for _, e := range watch.Reactions[:6] {
		reactions = append(reactions, r.reactBtn(e))
	}
	return h.Fragment(
		h.Div(watchFloatLayer.Sheet(), h.Attr("aria-hidden", "true"), h.ForEach(r.floats, func(_ context.Context, row rx.Read[watchFloatItemData]) h.Node {
			f := row.Peek()
			name := h.None()
			if f.Name != "" {
				name = h.Span(watchFloatName.Sheet(), h.T(f.Name))
			}
			return h.Div(watchFloat.Sheet(), h.Data("ec", "watch-float"),
				h.OnMount(func(_ context.Context, el *h.ElRef) {
					watchSetCSSVars(el, map[string]string{"--wleft": strconv.Itoa(f.LeftPct) + "%", "--wx": strconv.Itoa(f.DriftPx) + "px"})
				}),
				h.Span(watchFloatEmoji.Sheet(), h.T(f.Emoji)), name)
		})),
		h.Div(watchBubbles.Sheet(), h.Data("ec", "watch-bubbles"), h.ForEach(r.bubbles, func(_ context.Context, row rx.Read[watchBubbleData]) h.Node {
			b := row.Peek()
			text := b.Text
			if b.Spoiler {
				text = r.t("spoilerHidden")
			}
			return h.Button(watchBubble.Sheet(), h.Data("ec", "watch-bubble"), h.Attr("type", "button"), h.Attr("title", r.t("bubbleReply")),
				h.OnClick(func(h.Event) {
					r.bubbles.RemoveKey(b.ID)
					r.answer(b.AuthorName, b.MessageID)
				}),
				h.Strong(watchAuthor.Sheet(), h.T(b.AuthorName)), h.Span(watchBubbleText.Sheet(), h.T(text)))
		})),
		h.Div(watchDock.Sheet(), h.Data("ec", "watch-dock"),
			h.Div(reactions...),
			h.Button(watchDockBtn.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-side-toggle"),
				h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(r.sideOpen.Get(t)) }),
				h.OnClick(func(h.Event) {
					if r.sideOpen.Peek() {
						r.sideOpen.Set(false)
						return
					}
					r.showTab(r.tab.Peek())
				}),
				wicon(ctx, "chat"), h.Span(h.T(r.t("tabChat"))), r.unreadBadge(func(t *rx.Track) bool { return !r.sideOpen.Get(t) }),
			),
		),
	)
}

func (r *watchRoom) reactBtn(emoji string) h.Node {
	return h.Button(watchReact.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t("reactWith")+" "+emoji), h.OnClick(func(h.Event) {
		r.rt.SendCommand(watch.RoomCommand{Type: "react", Emoji: emoji})
	}), h.T(emoji))
}

// answer goes to the chat with someone's name already written.
func (r *watchRoom) answer(name string, msgID int64) {
	r.showTab("chat")
	r.replyTo.Set(msgID)
	if !strings.Contains(r.draft.Peek(), "@"+name) {
		r.draft.Set(watchCompleteMention(r.draft.Peek(), name))
	}
	watchFocus(`[data-ec="watch-input"]`)
}

// notices say what the video is waiting for. Those that need a press are
// buttons.
func (r *watchRoom) notices(ctx context.Context) h.Node {
	needsPress := func(t *rx.Track) bool { return r.held.Get(t) || (r.needsTap.Get(t) && r.playing.Get(t)) }
	showBuf := func(t *rx.Track) bool {
		if r.media.Get(t) == nil || r.mediaErr.Get(t) != "" {
			return false
		}
		k := r.bufferKind.Get(t)
		return k == "recovering" || k == "offline" || (k != "" && r.playing.Get(t) && !r.held.Get(t))
	}
	bufLabel := func(t *rx.Track) string {
		switch r.bufferKind.Get(t) {
		case "seeking":
			return r.t("seeking")
		case "recovering":
			return r.t("videoRecovering")
		case "offline":
			return r.t("videoOffline")
		case "buffering":
			return r.t("buffering")
		}
		return ""
	}
	status := func(t *rx.Track) string {
		switch {
		case r.mediaErr.Get(t) != "":
			return ""
		case r.hostAway.Get(t):
			return r.t("hostAway")
		case r.media.Get(t) == nil:
			return ""
		case r.bufferingNames.Get(t) != "":
			return fmt.Sprintf(r.t("waitingFor"), r.bufferingNames.Get(t))
		case !r.playing.Get(t) && r.pausedBy.Get(t) != "":
			return fmt.Sprintf(r.t("pausedBy"), r.pausedBy.Get(t))
		}
		return ""
	}
	return h.Fragment(
		h.Div(watchTopNotices.Sheet(), h.Data("ec", "watch-notices"), h.Attr("aria-live", "polite"),
			h.If(func(t *rx.Track) bool {
				st := r.liveState(t)
				return r.immersive.Get(t) && (st == "reconnecting" || st == "offline")
			}, func(ctx context.Context) h.Node {
				return h.Button(watchConnPill.Sheet(), h.Data("ec", "watch-conn-pill"), h.Attr("type", "button"),
					h.BindAttr("data-state", r.liveState),
					h.Attr("title", r.t("reconnectNow")),
					h.OnClick(func(h.Event) { r.rt.ReconnectNow() }),
					h.Span(watchLiveDot.Sheet(), h.Data("ec", "watch-live-dot"), h.Attr("aria-hidden", "true")),
					h.Span(h.Text(func(t *rx.Track) string { return r.t(r.liveState(t)) })),
				)
			}),
			h.If(func(t *rx.Track) bool { return r.soundBlocked.Get(t) && r.mediaErr.Get(t) == "" && !needsPress(t) }, func(ctx context.Context) h.Node {
				return h.Button(watchPill.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { r.rt.EnableSound() }), wicon(ctx, "mute"), h.T(r.t("tapForSound")))
			}),
			h.If(func(t *rx.Track) bool {
				return r.isHost(t) && (!r.playing.Get(t) || r.over(t)) && r.wantPlayNames.Get(t) != ""
			}, func(ctx context.Context) h.Node {
				return h.Button(watchPill.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { r.rt.PressPlay() }), wicon(ctx, "hand"),
					h.Span(h.Text(func(t *rx.Track) string { return fmt.Sprintf(r.t("wantsPlay"), r.wantPlayNames.Get(t)) })))
			}),
			// Someone waits outside, and the list they are on is out of sight.
			h.If(func(t *rx.Track) bool {
				return r.isHost(t) && r.pending.Len(t) > 0 && !(r.tab.Get(t) == "people" && r.panelShown(t))
			}, func(ctx context.Context) h.Node {
				return h.Button(watchPill.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-knock"), h.OnClick(func(h.Event) { r.showTab("people") }), wicon(ctx, "people"),
					h.Span(h.Text(func(t *rx.Track) string {
						all := r.pending.All(t)
						if len(all) == 1 {
							return fmt.Sprintf(r.t("wantsIn"), all[0].Name)
						}
						return fmt.Sprintf(r.t("wantInMany"), len(all))
					})))
			}),
		),
		h.If(showBuf, func(ctx context.Context) h.Node {
			return h.Div(watchBufLayer.Sheet(), h.Data("ec", "watch-buffering"), h.Attr("role", "status"),
				h.Div(watchBufCard.Sheet(),
					h.Div(watchBufRow.Sheet(),
						h.Span(watchSpinner.Sheet(), h.Data("ec", "watch-spinner"), h.Attr("aria-hidden", "true")),
						h.Span(h.Text(bufLabel)),
					),
					h.If(func(t *rx.Track) bool {
						k := r.bufferKind.Get(t)
						return r.bufferSlow.Get(t) && (k == "buffering" || k == "seeking")
					}, func(ctx context.Context) h.Node {
						return h.P(watchBufHint.Sheet(), h.T(r.t("bufferSlowHint")))
					}),
				),
			)
		}),
		h.If(func(t *rx.Track) bool { return needsPress(t) && r.mediaErr.Get(t) == "" && !showBuf(t) }, func(ctx context.Context) h.Node {
			return h.Button(watchCenter.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { r.rt.CatchUp() }), wicon(ctx, "play"),
				h.Span(h.Text(func(t *rx.Track) string {
					if r.held.Get(t) {
						return r.t("pausedForYou")
					}
					return r.t("tapToJoin")
				})))
		}),
		h.If(func(t *rx.Track) bool { return r.mediaErr.Get(t) != "" }, func(ctx context.Context) h.Node {
			return h.Div(watchEmpty.Sheet(), h.Attr("role", "alert"), wicon(ctx, "warning"), h.P(watchZero.Sheet(), h.Text(func(t *rx.Track) string { return watchErrText(r.lang, r.mediaErr.Get(t)) })),
				h.If(func(t *rx.Track) bool { e := r.mediaErr.Get(t); return e != "youtube_gone" && e != "youtube_embed" }, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("retry")), Variant: kit.Secondary, OnClick: r.rt.ReloadMedia})
				}))
		}),
		h.P(watchStatusLine.Sheet(), h.Data("ec", "watch-status"), h.Attr("role", "status"), h.Text(status)),
	)
}

// ---------- The controls ----------

func (r *watchRoom) deck(ctx context.Context) h.Node {
	return h.Div(watchDeck.Sheet(), h.Data("ec", "watch-deck"), h.OnFocusIn(func(h.Event) { r.rt.Poke() }),
		h.If(func(t *rx.Track) bool { return r.roomErr.Get(t) != "" }, func(context.Context) h.Node {
			return h.P(watchDeckErr.Sheet(), h.Attr("role", "alert"), h.Text(func(t *rx.Track) string { return watchErrText(r.lang, r.roomErr.Get(t)) }))
		}),
		r.timeline(),
		h.Div(watchDeckRow.Sheet(), h.Data("ec", "watch-deck-row"),
			r.playButton(ctx),
			h.If(func(t *rx.Track) bool { return r.canPause(t) }, func(ctx context.Context) h.Node {
				return h.Button(watchCtl.Sheet(), h.Attr("type", "button"), h.Attr("title", r.t("pauseMeHint")),
					h.BindBoolAttr("disabled", func(t *rx.Track) bool { return !r.playing.Get(t) || r.held.Get(t) || r.over(t) }),
					h.OnClick(func(h.Event) { r.rt.HoldLocal() }), wicon(ctx, "pause-me"), h.Span(h.T(r.t("pauseMe"))))
			}),
			h.Span(watchDeckGap.Sheet()),
			h.Button(watchCtl.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-subs-btn"), h.OnClick(func(h.Event) { r.showTab("subs") }), wicon(ctx, "captions"), h.Span(h.T(r.t("subtitles")))),
			// Its words change with what it does, so it isn't a pressed button too:
			// "Unmute, pressed" says the opposite of itself.
			h.Button(watchCtl.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-mute"), h.BindAttr("data-on", func(t *rx.Track) string { return strconv.FormatBool(r.silent(t)) }),
				h.OnClick(func(h.Event) { r.rt.ToggleMute() }),
				h.Key(r.silent, func(ctx context.Context, off bool) h.Node {
					if off {
						return wicon(ctx, "mute")
					}
					return wicon(ctx, "volume")
				}),
				h.Span(h.Text(func(t *rx.Track) string {
					if r.silent(t) {
						return r.t("unmute")
					}
					return r.t("mute")
				})),
			),
			h.Div(watchVolume.Sheet(), h.Data("ec", "watch-volume"), r.volumeSlider()),
			h.Button(watchCtl.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-settings-btn"), h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(r.settings.Get(t)) }),
				h.OnClick(func(h.Event) { r.settings.Set(!r.settings.Peek()) }), wicon(ctx, "sliders"), h.Span(h.T(r.t("settings")))),
			h.Button(watchCtl.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-full"), h.Attr("title", r.t("fullscreenHint")), h.OnClick(func(h.Event) { r.rt.ToggleFullscreen() }),
				h.Key(r.fullscreen.Get, func(ctx context.Context, on bool) h.Node {
					if on {
						return wicon(ctx, "shrink")
					}
					return wicon(ctx, "expand")
				}),
				h.Span(h.Text(func(t *rx.Track) string {
					if r.fullscreen.Get(t) {
						return r.t("exitFullscreen")
					}
					return r.t("fullscreen")
				})),
			),
		),
		h.If(r.settings.Get, r.settingsPop),
	)
}

func (r *watchRoom) silent(t *rx.Track) bool { return r.muted.Get(t) || r.soundBlocked.Get(t) }

// playButton does whatever this person may do now, and says which: play or
// pause for everyone, stop just for them, come back, or ask the host.
func (r *watchRoom) playButton(ctx context.Context) h.Node {
	act := func(t *rx.Track) string {
		switch {
		case r.media.Get(t) == nil && r.isHost(t):
			return "chooseVideo"
		case r.held.Get(t):
			return "rejoin"
		case r.over(t) && r.canControlPlaySeek(t):
			return "playAgain"
		case r.playing.Get(t) && !r.over(t) && r.canPause(t):
			return "pauseAll"
		case r.playing.Get(t) && !r.over(t):
			return "pauseMe"
		case r.canControlPlaySeek(t):
			return "playAll"
		case r.wantPlayMine.Get(t):
			return "askedHost"
		}
		return "askHost"
	}
	return h.Button(watchPrimary.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-play"),
		h.BindBoolAttr("disabled", func(t *rx.Track) bool {
			a := act(t)
			return a == "askedHost" || (a == "askHost" && r.media.Get(t) == nil)
		}),
		h.OnClick(func(h.Event) { r.rt.PressPlay() }),
		h.Key(act, func(ctx context.Context, a string) h.Node {
			icon := map[string]string{"chooseVideo": "film", "rejoin": "play", "playAll": "play", "playAgain": "refresh", "askedHost": "check", "askHost": "hand"}[a]
			if icon == "" { // both kinds of pause
				return h.Span(watchIconBox.Sheet(), h.Attr("aria-hidden", "true"), watchPauseIcon())
			}
			return wicon(ctx, icon)
		}),
		h.Span(h.Text(func(t *rx.Track) string { return r.t(act(t)) })),
	)
}

func watchPauseIcon() h.Node {
	return h.Svg(watchIconBox.Sheet(), h.Data("icon", "pause"), h.Attr("viewBox", "0 0 24 24"), h.Elem("path", h.Attr("d", "M8.5 5.5v13M15.500 5.500v13")))
}

func (r *watchRoom) timeline() h.Node {
	locked := func(t *rx.Track) bool { return !r.canControlPlaySeek(t) || r.duration.Get(t) <= 0 }
	var lastVal, lastPlayed, lastBuf string
	return h.Div(watchTimeline.Sheet(), h.Data("ec", "watch-timeline"),
		h.Span(h.Text(func(t *rx.Track) string { return watch.FormatDuration(float64(r.curSec.Get(t))) })),
		h.Input(h.Data("ec", "watch-seek"), h.Attr("type", "range"), h.Attr("min", "0"), h.Attr("step", "0.25"), h.Attr("aria-label", r.t("timeline")),
			h.BindBoolAttr("disabled", locked),
			h.BindAttr("max", func(t *rx.Track) string { return fmt.Sprintf("%.2f", math.Max(1, r.duration.Get(t))) }),
			h.BindAttr("aria-valuetext", func(t *rx.Track) string {
				return fmt.Sprintf(r.t("timeOf"), watch.FormatDuration(float64(r.curSec.Get(t))), watch.FormatDuration(r.duration.Get(t)))
			}),
			h.Attach(func(t *rx.Track, el *h.ElRef) func() {
				at, dur := r.curTime.Get(t), r.duration.Get(t)
				played := 0.0
				if dur > 0 {
					played = math.Min(100, at/dur*100)
				}
				step := 0.2
				if r.liteActive.Peek() {
					step = 0.5
				}
				played = math.Round(played/step) * step
				if val := strconv.FormatFloat(at, 'f', -1, 64); val != lastVal {
					lastVal = val
					watchSetValue(el, val)
				}
				if pStr := fmt.Sprintf("%.1f%%", played); pStr != lastPlayed {
					lastPlayed = pStr
					watchSetCSSVar(el, "--played", pStr)
				}
				if bStr := fmt.Sprintf("%.0f%%", math.Max(played, r.bufferedPct.Get(t))); bStr != lastBuf {
					lastBuf = bStr
					watchSetCSSVar(el, "--buffered", bStr)
				}
				return nil
			}),
			h.OnInput(func(e h.Event) { r.readRange(e, r.rt.Scrub) }),
			h.OnChange(func(e h.Event) { r.readRange(e, r.rt.SeekTo) }),
			h.OnKeyDown(func(e h.Event) {
				if by := watchSeekKey(e.Key()); by != 0 {
					e.PreventDefault()
					r.rt.SeekBy(by)
				}
			}),
		),
		h.Span(h.Text(func(t *rx.Track) string { return watch.FormatDuration(r.duration.Get(t)) })),
	)
}

func (r *watchRoom) readRange(e h.Event, use func(float64)) {
	if v, err := strconv.ParseFloat(e.Value(), 64); err == nil {
		use(v)
	}
}

func (r *watchRoom) volumeSlider() h.Node {
	level := func(t *rx.Track) float64 {
		if r.silent(t) {
			return 0
		}
		return math.Round(r.volume.Get(t) * 100)
	}
	return watchRange(r.t("volume"), 0, 100, 1, level, func(v float64) { r.rt.SetVolume(v / 100) })
}

// watchRange is a bare slider that follows value.
func watchRange(label string, lo, hi, step float64, value rx.Getter[float64], set func(float64)) h.Node {
	pct := func(v float64) string { return fmt.Sprintf("%.1f%%", (v-lo)/(hi-lo)*100) }
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return h.Input(h.Data("ec", "watch-range"), h.Attr("type", "range"), h.Attr("aria-label", label), h.Attr("min", num(lo)), h.Attr("max", num(hi)), h.Attr("step", num(step)),
		h.Attach(func(t *rx.Track, el *h.ElRef) func() {
			v := value(t)
			watchSetValue(el, num(v))
			// A slider that goes both ways fills from its zero.
			zero := math.Max(lo, 0)
			watchSetCSSVars(el, map[string]string{"--from": pct(math.Min(v, zero)), "--played": pct(math.Max(v, zero))})
			return nil
		}),
		h.OnInput(func(e h.Event) {
			if v, err := strconv.ParseFloat(e.Value(), 64); err == nil {
				set(v)
			}
		}),
	)
}

func (r *watchRoom) settingsPop(ctx context.Context) h.Node {
	chime, overlays := rx.New(r.soundChime.Peek()), rx.New(!r.hideOverlays.Peek())
	look := rx.New(r.mode.Mode()(rx.Untracked()))
	return h.Div(watchSettings.Sheet(), h.Data("ec", "watch-settings"), h.Attr("role", "group"), h.Attr("aria-label", r.t("settings")),
		h.Div(watchSettingsVolume.Sheet(), h.Span(watchLabel.Sheet(), h.T(r.t("volume"))), r.volumeSlider()),
		h.If(func(t *rx.Track) bool { return len(r.qualityLevels.Get(t)) > 1 }, func(ctx context.Context) h.Node {
			return h.Div(watchField.Sheet(), h.Span(watchLabel.Sheet(), h.T(r.t("quality"))), kit.Segmented(ctx, kit.SegmentedOpts{
				Label: kit.Lit(r.t("quality")), Value: r.qualityMode, Wrap: true, OnChange: r.rt.SetQuality,
				OptionsFn: func(t *rx.Track) []kit.Option {
					out := []kit.Option{{Value: "auto", Label: kit.Lit(r.t("auto"))}, {Value: "saver", Label: kit.Lit(r.t("qualitySaver"))}}
					for _, q := range r.qualityLevels.Get(t) {
						out = append(out, kit.Option{Value: strconv.Itoa(q.Index), Label: kit.Lit(q.Label)})
					}
					return out
				},
			}))
		}),
		h.Div(watchField.Sheet(), h.Data("ec", "watch-perf"), h.Span(watchLabel.Sheet(), h.T(r.t("liteMode"))),
			kit.Segmented(ctx, kit.SegmentedOpts{
				Label: kit.Lit(r.t("liteMode")), Value: r.litePref, EqualWidth: true, OnChange: r.rt.SetLitePref,
				Options: []kit.Option{{Value: "auto", Label: kit.Lit(r.t("auto"))}, {Value: "lite", Label: kit.Lit(r.t("liteOn"))}, {Value: "full", Label: kit.Lit(r.t("liteOff"))}},
			}),
			h.P(watchSmall.Sheet(), h.Text(func(t *rx.Track) string {
				switch {
				case r.litePref.Get(t) == "auto" && r.liteActive.Get(t):
					return r.t("liteAutoOn")
				case r.liteActive.Get(t):
					return r.t("liteOnNote")
				case r.litePref.Get(t) == "auto":
					return r.t("liteAutoOff")
				}
				return r.t("liteOffNote")
			})),
		),
		// A video that fills the screen is always dark, so there is nothing to pick.
		h.If(func(t *rx.Track) bool { return !r.immersive.Get(t) }, func(ctx context.Context) h.Node {
			return h.Div(watchField.Sheet(), h.Data("ec", "watch-theme"), h.Span(watchLabel.Sheet(), h.T(r.t("theme"))), kit.Segmented(ctx, kit.SegmentedOpts{
				Label: kit.Lit(r.t("theme")), Value: look, EqualWidth: true, OnChange: func(m string) {
					r.mode.Set(m)
					if r.rc != nil { // so that the next link carries it, as newMode does
						r.rc.SetQuery(modeParam, m, router.WithReplace(), router.WithScroll(false))
					}
				},
				Options: []kit.Option{{Value: "dark", Label: kit.Lit(r.t("themeDark"))}, {Value: "light", Label: kit.Lit(r.t("themeLight"))}},
			}))
		}),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit(r.t("overlaysLabel")), On: overlays, OnChange: r.rt.SetOverlays}),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit(r.t("chimeLabel")), On: chime, OnChange: r.rt.SetChime}),
		h.Div(watchNarrowOnly.Sheet(), router.Link(watchPathFor(watchOtherLang(r.lang), r.roomCode), watchQuietLink.Sheet(), h.Attr("lang", watchOtherLang(r.lang)), h.T(r.t("langToggle")))),
	)
}

// ---------- What is known about the video ----------

func (r *watchRoom) detailsDialog(ctx context.Context) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{Mode: r.theme}, Open: r.metaModalOpen, Dismissible: true, CloseOnOutside: true,
		Title: kit.Fn(func(t *rx.Track) string {
			if m := r.mediaMeta.Get(t); m != nil && m.Title != "" {
				return m.Title
			}
			return r.t("movieDetails")
		}),
		Body: func(ctx context.Context) h.Node {
			return h.Maybe(r.mediaMeta.Get, func(ctx context.Context, read rx.Read[watch.MediaMeta]) h.Node { return r.details(ctx, read.Peek()) })
		},
	}})
}

func (r *watchRoom) details(ctx context.Context, m watch.MediaMeta) h.Node {
	var facts []string
	if m.Series != "" {
		ep := m.Series
		if m.Season > 0 && m.Episode > 0 {
			ep += fmt.Sprintf(" %d×%02d", m.Season, m.Episode)
		}
		facts = append(facts, ep)
	}
	if m.Year > 0 {
		facts = append(facts, strconv.Itoa(m.Year))
	}
	if m.Runtime > 0 {
		facts = append(facts, fmt.Sprintf("%d min", m.Runtime))
	}
	if m.Rating != "" {
		facts = append(facts, m.Rating)
	}
	facts = append(facts, m.Genres...)
	items := []h.Item{watchDetails.Sheet(), h.Data("ec", "watch-details")}
	if len(facts) > 0 {
		items = append(items, h.P(watchFacts.Sheet(), h.T(strings.Join(facts, ", "))))
	}
	if m.Synopsis != "" {
		items = append(items, h.P(watchZero.Sheet(), h.T(m.Synopsis)))
	}
	if len(m.Directors) > 0 {
		items = append(items, h.P(watchZero.Sheet(), h.T(fmt.Sprintf(r.t("directedBy"), strings.Join(m.Directors, ", ")))))
	}
	if len(m.Cast) > 0 {
		cast := []h.Item{watchCast.Sheet(), h.Attr("aria-label", r.t("cast"))}
		for _, c := range m.Cast {
			role := h.None()
			if c.Role != "" {
				role = h.Span(watchSmall.Sheet(), h.T(c.Role))
			}
			cast = append(cast, h.Li(h.Span(h.T(c.Name)), role))
		}
		items = append(items, h.Ul(cast...))
	}
	// A model wrote these, and now and then it names the wrong person.
	items = append(items, h.Div(watchDetailsFoot.Sheet(), h.P(watchSmall.Sheet(), h.T(r.t("detailsBy"))),
		h.If(r.isHost, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("forgetDetails")), ConfirmLabel: kit.Lit(r.t("forgetDetailsSure")), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: r.rt.ForgetDetails})
		})))
	return h.Div(items...)
}
