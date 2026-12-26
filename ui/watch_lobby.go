package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
	"github.com/monstercameron/earlcameroncom2027/watch"
)

// watchLobby is what the lobby knows, for its parts to share.
type watchLobby struct {
	lang string
	rc   *router.Context

	loaded, locked, owner *rx.Signal[bool]
	lockBusy              *rx.Signal[bool]
	err                   *rx.Signal[string]
	rooms                 *rx.KeyedList[string, watch.OwnedRoom]

	joinCode, joinName, joinPin, joinErr *rx.Signal[string]
	joinBusy, askPin                     *rx.Signal[bool]
	invited                              bool   // the address brought a room's code
	filled                               string // the name the page put in the field, not the visitor
	toaster                              *widgets.Toaster

	refresh func()
}

func (l *watchLobby) t(key string) string { return wt(l.lang, key) }

func (l *watchLobby) enter(roomID string) {
	if l.rc != nil {
		goPage(l.rc, watchPathFor(l.lang, roomID))
	}
}

// fillName puts the name last used here in the field, the owner's or a guest's,
// unless someone has typed there.
func (l *watchLobby) fillName(owner bool) {
	if l.joinName.Peek() != l.filled {
		return
	}
	l.filled = watchNameFor(owner)
	l.joinName.Set(l.filled)
}

// watchLobbyPoll is how often the list of rooms is asked for again.
const watchLobbyPoll = 20 * time.Second

// WatchLobbyPage is the way in, at /watch and /es/watch. Guests get a ticket to
// fill in, or a waiting room that opens by itself while the site is locked. The
// owner, once the server says so, also gets the lock, the rooms there are, and
// a new one.
func WatchLobbyPage(ctx context.Context, rc *router.Context) h.Node {
	i18n.SyncDocumentLang(ctx)
	lang := langOf(ctx)
	mode, theme := newMode(ctx)

	invite := ""
	if rc != nil {
		for _, q := range []string{"code", "room"} {
			if invite == "" {
				invite = watch.NormalizeRoomID(rc.Query(rx.Untracked(), q))
			}
		}
	}
	owner, onOwner := ownerRef() // a first guess, so the owner's page doesn't start as a guest's
	l := &watchLobby{
		lang: lang, rc: rc,
		loaded: rx.New(false), locked: rx.New(false), owner: owner, lockBusy: rx.New(false), err: rx.New(""),
		rooms:    rx.NewKeyedList(nil, func(r watch.OwnedRoom) string { return r.ID }),
		joinCode: rx.New(invite), joinName: rx.New(""), joinPin: rx.New(""), joinErr: rx.New(""),
		joinBusy: rx.New(false), askPin: rx.New(false), invited: invite != "",
		toaster: watchToaster(ctx, lang, theme, widgets.ToastBottomEnd),
	}
	l.fillName(owner.Peek())

	gone := false
	focused := false
	var stopWaiting func()
	stopWait := func() {
		if stopWaiting != nil {
			stopWaiting()
			stopWaiting = nil
		}
	}
	rx.OnCleanup(ctx, func() { gone = true; stopWait() })
	l.refresh = func() {
		watchFetchStatus(watch.NormalizeRoomID(l.joinCode.Peek()), func(st watch.LobbyStatus, err error) {
			if gone {
				return
			}
			if err != nil {
				l.loaded.Set(true) // the form still says what is wrong
				return
			}
			rx.Batch(ctx, func() {
				l.locked.Set(st.SiteLocked)
				l.owner.Set(st.IsOwner)
				l.rooms.SetAll(st.Rooms)
				l.fillName(st.IsOwner)
				if st.NeedsPin && !st.IsOwner {
					l.askPin.Set(true)
				}
				l.loaded.Set(true)
			})
			// If a prefilled invite link points to a room this browser already belongs to, enter it directly.
			if invite != "" {
				for _, rm := range st.Rooms {
					if rm.ID == invite && rm.Member {
						l.enter(invite)
						return
					}
				}
			}
			if !st.SiteLocked || st.IsOwner {
				stopWait()
				if !st.IsOwner && !focused {
					focused = true
					watchFocus(watchDoorFocus(l.joinCode.Peek(), l.joinName.Peek(), l.askPin.Peek()))
				}
			} else if stopWaiting == nil {
				stopWaiting = watchOpenWaitingSSE(func() {
					stopWaiting = nil
					l.refresh()
				})
			}
		})
	}
	// Who is in a room changes while the lobby is on screen.
	rx.Interval(ctx, watchLobbyPoll, func() {
		if !watchDocHidden() && l.loaded.Peek() && (l.owner.Peek() || l.rooms.PeekLen() > 0) {
			l.refresh()
		}
	})

	altHref := watchPathFor(watchOtherLang(lang), "")
	if invite != "" {
		altHref += "?code=" + invite
	}
	waiting := func(t *rx.Track) bool { return l.locked.Get(t) && !l.owner.Get(t) }

	m := pageMeta{Path: watchPathFor(lang, ""), Title: wt(lang, "title"), Extra: []h.Item{head.Robots("noindex, nofollow")}}
	return h.WithContext(ctx, h.Div(
		watchPageShell.Sheet(),
		h.BindAttr("data-theme", theme),
		h.Data("ec", "watch-lobby"),
		onOwner,
		h.OnMount(func(context.Context, *h.ElRef) { l.refresh() }),
		h.Group(m.items(ctx)...),
		head.Preload("/fonts/italiana-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		head.Preload("/fonts/eb-garamond-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		h.Div(bootBar.Sheet(), h.Attr("data-ec", "boot"), h.Attr("aria-hidden", "true"), h.Div(bootFill.Sheet())),
		h.A(skipLink.Sheet(), h.Href("#main"), h.T(t(ctx, "skip"))),
		widgets.NavBar(ctx, widgets.NavBarOpts{
			Brand:     kit.Lit("Earl Cameron"),
			BrandHref: "/",
			NoMark:    true,
			Sticky:    true,
			Trailing: func(ctx context.Context) h.Node {
				return h.Div(trailing.Sheet(),
					router.Link(altHref, langLink.Sheet(), h.Attr("lang", watchOtherLang(lang)), h.T(wt(lang, "langToggle"))),
					mode.Node(ctx),
				)
			},
		}),
		l.toaster.Node(ctx),
		// Only the owner's page has this; a guest's has no trace of it.
		h.If(l.owner.Get, l.ownerStrip),
		h.Main(h.ID("main"), h.TabIndex(-1), mainFocus.Sheet(), widgets.Container(ctx, widgets.ContainerOpts{
			Body: func(ctx context.Context) h.Node {
				return h.IfElse(l.owner.Get, l.ownerView, func(ctx context.Context) h.Node {
					return h.Div(watchGuestView.Sheet(),
						h.Section(watchDoor.Sheet(), h.Attr("aria-labelledby", "watch-title"),
							h.Div(wsTitleGroup.Sheet(),
								h.H1(watchDisplay.Sheet(), h.ID("watch-title"), h.T(wt(lang, "title"))),
								h.P(watchDoorLead.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
									if waiting(t) {
										return wt(lang, "lockedLead")
									}
									return wt(lang, "joinLead")
								})),
							),
							watchTicket(lang, func(t *rx.Track) string { return watch.NormalizeRoomID(l.joinCode.Get(t)) },
								h.IfElse(l.loaded.Get, func(ctx context.Context) h.Node {
									return h.IfElse(waiting, l.waitingRoom, l.joinForm)
								}, func(context.Context) h.Node {
									return h.P(watchQuiet.Sheet(), h.T(wt(lang, "checking")))
								}),
							),
						),
						h.If(func(t *rx.Track) bool { return l.rooms.Len(t) > 0 && !waiting(t) }, func(ctx context.Context) h.Node {
							return h.Div(watchStack.Sheet(), watchErr(lang, l.err.Get), l.roomList(ctx, "yourRooms"))
						}),
					)
				})
			},
		})),
	))
}

func (l *watchLobby) waitingRoom(ctx context.Context) h.Node {
	return h.Div(watchStack.Sheet(),
		h.Div(watchWaitRow.Sheet(), h.Span(watchWaitDot.Sheet(), h.Attr("aria-hidden", "true")), h.H2(watchTicketTitle.Sheet(), h.T(l.t("lockedTitle")))),
		h.P(watchZero.Sheet(), h.T(l.t("lockedBody"))),
		h.If(func(t *rx.Track) bool { return watch.NormalizeRoomID(l.joinCode.Get(t)) != "" }, func(context.Context) h.Node {
			return h.P(watchZero.Sheet(), h.T(l.t("lockedInvite")))
		}),
		h.Div(watchRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(l.t("checkAgain")), Leading: cue("refresh"), Variant: kit.Secondary, OnClick: l.refresh}),
			// Whoever came by an invite is a guest, and has no use for a sign-in.
			h.If(func(*rx.Track) bool { return !l.invited }, func(context.Context) h.Node {
				return h.A(watchQuietLink.Sheet(), h.Href("/admin/login?next="+watchPathFor(l.lang, "")), h.T(l.t("ownerSignIn")))
			}),
		),
	)
}

func (l *watchLobby) join() {
	if l.joinBusy.Peek() {
		return
	}
	code := watch.NormalizeRoomID(l.joinCode.Peek())
	if !watch.IsRoomID(code) {
		l.joinErr.Set("invalid_code")
		watchFocus(watchCodeField)
		return
	}
	l.joinBusy.Set(true)
	l.joinErr.Set("")
	name := l.joinName.Peek()
	watchLobbyJoin(code, name, l.joinPin.Peek(), func(roomID, errCode string) {
		if errCode == "" {
			watchSaveName(l.owner.Peek(), name)
			l.enter(roomID) // stays busy: the next page is on its way
			return
		}
		l.joinBusy.Set(false)
		switch errCode {
		case "pin_required":
			l.askPin.Set(true)
		case "site_locked":
			l.refresh()
		}
		l.joinErr.Set(errCode)
		if field := watchErrField(errCode); field != "" {
			watchFocus(field)
		}
	})
}

func (l *watchLobby) joinForm(ctx context.Context) h.Node {
	return h.Form(watchStack.Sheet(), h.Data("ec", "watch-join"), h.FormSubmit(l.joinBusy.Get, l.join),
		h.H2(watchTicketTitle.Sheet(), h.T(l.t("joinTitle"))),
		kit.TextField(ctx, kit.TextFieldOpts{
			Label: kit.Lit(l.t("roomCodeLabel")), Name: "room_code", Placeholder: kit.Lit(l.t("roomCodePh")), Required: true,
			Value: l.joinCode, NoSpellcheck: true, Autocomplete: "off", InputMode: "url",
			OnInput: func(string) { l.askPin.Set(false); l.joinErr.Set("") },
		}),
		watchNameField(ctx, l.lang, l.joinName),
		h.If(l.askPin.Get, func(ctx context.Context) h.Node { return watchPinField(ctx, l.lang, l.joinPin) }),
		watchErr(l.lang, l.joinErr.Get),
		h.Div(watchRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{
				Label: kit.Lit(l.t("joinBtn")), Leading: cue("play"), Type: kit.TypeSubmit, Busy: l.joinBusy.Get, BusyLabel: kit.Lit(l.t("joining")),
				Common: kit.Common{Attrs: []h.Item{cta.Sheet()}},
			}),
			h.If(func(t *rx.Track) bool { return !l.askPin.Get(t) }, func(context.Context) h.Node {
				return h.P(watchSmall.Sheet(), h.T(l.t("joinNote")))
			}),
		),
	)
}

func watchNameField(ctx context.Context, lang string, value *rx.Signal[string]) h.Node {
	return kit.TextField(ctx, kit.TextFieldOpts{
		Label: kit.Lit(wt(lang, "displayNameLabel")), Name: "display_name", Placeholder: kit.Lit(wt(lang, "displayNamePh")),
		Required: true, Value: value, Autocomplete: "nickname", Common: kit.Common{Attrs: []h.Item{h.Attr("maxlength", "32")}},
	})
}

func watchPinField(ctx context.Context, lang string, value *rx.Signal[string]) h.Node {
	return kit.TextField(ctx, kit.TextFieldOpts{
		Label: kit.Lit(wt(lang, "pinLabel")), Name: "room_pin", Required: true, Value: value, Autocomplete: "one-time-code", NoSpellcheck: true,
		Common: kit.Common{Description: kit.Lit(wt(lang, "pinHint")), Attrs: []h.Item{h.Attr("maxlength", "32")}},
	})
}

// roomList are the rooms someone can go straight back to: their own for a
// guest, every one for the owner.
func (l *watchLobby) roomList(ctx context.Context, title string) h.Node {
	return h.Section(watchStack.Sheet(), h.Attr("aria-labelledby", "watch-rooms"),
		h.H2(watchSectionTitle.Sheet(), h.ID("watch-rooms"), h.T(l.t(title))),
		h.Ul(watchRoomGrid.Sheet(), h.ForEach(l.rooms, l.roomCard)),
	)
}

func (l *watchLobby) roomCard(ctx context.Context, row rx.Read[watch.OwnedRoom]) h.Node {
	id := row.Peek().ID
	copied, mark := watchCopied(ctx)
	send, icon := "copyLinkBtn", "copy"
	if watchCanShare() {
		send, icon = "inviteFriends", "share"
	}
	return h.Li(watchRoomCard.Sheet(), h.Data("ec", "watch-room-card"),
		h.Div(watchRoomHead.Sheet(),
			h.H3(watchRoomCode.Sheet(), h.Attr("title", id), h.T(id)),
			h.P(watchZero.Sheet(), h.Text(func(t *rx.Track) string {
				if v := row.Get(t).VideoTitle; v != "" {
					return v
				}
				return l.t("noVideoYet")
			})),
			h.P(watchSmall.Sheet(), h.Text(func(t *rx.Track) string {
				r := row.Get(t)
				facts := []string{fmt.Sprintf(l.t("herePeople"), r.Online, r.People)}
				if r.Playing {
					facts = append(facts, l.t("statePlaying"))
				}
				if r.HasPin {
					facts = append(facts, l.t("hasPin"))
				}
				if r.RequireApproval {
					facts = append(facts, l.t("hasApproval"))
				}
				return strings.Join(facts, ", ")
			})),
		),
		h.Div(watchRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(l.t("rejoinBtn")), Leading: cue("play"), Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(l.t("rejoinBtn") + " " + id)}, OnClick: func() { l.enter(id) }}),
			kit.Button(ctx, kit.ButtonOpts{
				Label: kit.Fn(func(t *rx.Track) string {
					if copied.Get(t) {
						return l.t("copied")
					}
					return l.t(send)
				}),
				Leading: cue(glyph.Name(icon)), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm},
				OnClick: func() { watchInvite(l.lang, id, l.toaster, mark) },
			}),
			h.If(func(t *rx.Track) bool { return row.Get(t).Owned }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{
					Label: kit.Lit(l.t("closeRoomBtn")), ConfirmLabel: kit.Lit(l.t("closeRoomSure")), Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm},
					OnClick: func() {
						watchLobbyCloseRoom(id, func(errCode string) {
							l.err.Set(errCode)
							l.refresh()
						})
					},
				})
			}),
		),
	)
}

// ---------- The owner's lobby ----------

func (l *watchLobby) ownerStrip(ctx context.Context) h.Node {
	return h.Nav(wsReturn.Sheet(), h.Data("ec", "ws-return"), h.Attr("aria-label", l.t("hubBtn")),
		kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(l.t("hubBtn")), Href: "/hub", Leading: cue("arrow-left"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}}),
		kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(l.t("watchAdminBtn")), Href: "/watch/admin", Leading: cue("sliders"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}}),
		h.Span(wsReturnGap.Sheet()),
		kit.Switch(ctx, kit.SwitchOpts{
			Label: kit.Lit(l.t("siteLockLabel")), On: l.locked, Pending: l.lockBusy.Get,
			OnText: kit.Lit(l.t("siteLockedOn")), OffText: kit.Lit(l.t("siteLockedOff")),
			OnChange: func(v bool) {
				l.lockBusy.Set(true)
				watchLobbySetLock(v, func(now bool, errCode string) {
					l.lockBusy.Set(false)
					l.locked.Set(now) // the switch goes back if the server refused
					l.err.Set(errCode)
				})
			},
		}),
	)
}

func (l *watchLobby) ownerView(ctx context.Context) h.Node {
	return h.Div(watchOwnerView.Sheet(),
		h.H1(watchDisplay.Sheet(), h.ID("watch-title"), h.T(l.t("title"))),
		watchErr(l.lang, l.err.Get),
		h.If(func(t *rx.Track) bool { return l.rooms.Len(t) > 0 }, func(ctx context.Context) h.Node { return l.roomList(ctx, "activeRooms") }),
		h.Div(watchLobbyGrid.Sheet(), l.createForm(ctx),
			watchTicket(l.lang, func(t *rx.Track) string { return watch.NormalizeRoomID(l.joinCode.Get(t)) }, l.joinForm(ctx)),
		),
	)
}

func (l *watchLobby) createForm(ctx context.Context) h.Node {
	name := rx.New(watchNameFor(true)) // this view is only ever the owner's
	l.fillName(true)
	code, pin, mode, failed := rx.New(""), rx.New(""), rx.New(string(watch.ControlDefault)), rx.New("")
	approval, busy := rx.New(false), rx.New(false)
	submit := func() {
		if busy.Peek() {
			return
		}
		cleaned := watch.CleanCodeInput(code.Peek())
		if cleaned != "" && !watch.IsCustomCode(cleaned) {
			failed.Set("invalid_code")
			return
		}
		busy.Set(true)
		failed.Set("")
		watchLobbyCreate(name.Peek(), cleaned, pin.Peek(), approval.Peek(), watch.ControlMode(mode.Peek()), func(roomID, errCode string) {
			if errCode != "" {
				busy.Set(false)
				failed.Set(errCode)
				return
			}
			watchSaveName(true, name.Peek())
			l.enter(roomID)
		})
	}
	return h.Form(watchCreateBox.Sheet(), h.Data("ec", "watch-create"), h.FormSubmit(busy.Get, submit),
		h.H2(watchSectionTitle.Sheet(), h.T(l.t("createTitle"))),
		h.Div(watchPair.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(l.t("displayNameLabel")), Name: "host_name", Required: true, Value: name, Autocomplete: "nickname", Common: kit.Common{Attrs: []h.Item{h.Attr("maxlength", "32")}}}),
			kit.TextField(ctx, kit.TextFieldOpts{
				Label: kit.Lit(l.t("customCodeLabel")), Name: "custom_code", Placeholder: kit.Lit(l.t("roomCodePh")), Value: code, NoSpellcheck: true, Autocomplete: "off",
				Common: kit.Common{Description: kit.Lit(l.t("customCodeHint")), Attrs: []h.Item{h.Attr("maxlength", "20")}},
			}),
		),
		kit.RadioGroup(ctx, kit.RadioGroupOpts{Legend: kit.Lit(l.t("controlModeLabel")), Name: "control_mode", Value: mode, Options: watchModeOptions(l.lang)}),
		h.Div(watchPair.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{
				Label: kit.Lit(l.t("createPinLabel")), Name: "create_pin", Value: pin, NoSpellcheck: true, Autocomplete: "off",
				Common: kit.Common{Description: kit.Lit(l.t("createPinHint")), Attrs: []h.Item{h.Attr("maxlength", "32")}},
			}),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit(l.t("requireApproval")), On: approval, Common: kit.Common{Description: kit.Lit(l.t("requireApprovalHint"))}}),
		),
		watchErr(l.lang, failed.Get),
		h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Label: kit.Lit(l.t("createBtn")), Leading: cue("plus"), Type: kit.TypeSubmit, Busy: busy.Get, BusyLabel: kit.Lit(l.t("creating")),
			Common: kit.Common{Attrs: []h.Item{cta.Sheet()}},
		})),
	)
}
