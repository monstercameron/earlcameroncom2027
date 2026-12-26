package ui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

var watchTabs = []struct{ id, icon, label string }{
	{"chat", "chat", "tabChat"}, {"people", "people", "tabPeople"}, {"library", "film", "tabLibrary"}, {"subs", "captions", "subtitles"},
}

// panel stands beside the video, below it on a phone held upright, and over its
// edge in full screen. A tab is built the first time it is opened and kept
// after that, so going back to the chat doesn't build every message again.
func (r *watchRoom) panel(ctx context.Context) h.Node {
	tabs := []h.Item{watchTabList.Sheet(), h.Attr("role", "tablist"), h.Attr("aria-label", r.t("panelLabel")),
		h.OnKeyDown(func(e h.Event) {
			at := slices.IndexFunc(watchTabs, func(t struct{ id, icon, label string }) bool { return t.id == r.tab.Peek() })
			switch e.Key() {
			case "ArrowRight":
				at = (at + 1) % len(watchTabs)
			case "ArrowLeft":
				at = (at + len(watchTabs) - 1) % len(watchTabs)
			case "Home":
				at = 0
			case "End":
				at = len(watchTabs) - 1
			default:
				return
			}
			e.PreventDefault()
			r.showTab(watchTabs[at].id)
			watchFocus("#watch-tab-" + watchTabs[at].id)
		})}
	panels := []h.Item{watchSide.Sheet(), h.Data("ec", "watch-side")}
	build := map[string]func(context.Context) h.Node{"chat": r.chatPanel, "people": r.peoplePanel, "library": r.libraryPanel, "subs": r.subsPanel}
	for _, tb := range watchTabs {
		on := func(t *rx.Track) bool { return r.tab.Get(t) == tb.id }
		badge := h.None()
		switch tb.id {
		case "chat":
			badge = r.unreadBadge(func(t *rx.Track) bool { return !on(t) })
		case "people":
			badge = h.If(func(t *rx.Track) bool { return r.isHost(t) && r.pending.Len(t) > 0 }, func(context.Context) h.Node {
				return h.Span(watchBadge.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(r.pending.Len(t)) }), h.Span(ds.SrOnly, h.T(" "+r.t("pendingRequests"))))
			})
		}
		tabs = append(tabs, h.Button(watchTab.Sheet(), h.Attr("type", "button"), h.Attr("role", "tab"), h.ID("watch-tab-"+tb.id), h.Attr("aria-controls", "watch-panel-"+tb.id),
			h.BindAttr("aria-selected", func(t *rx.Track) string { return strconv.FormatBool(on(t)) }),
			h.BindAttr("tabindex", func(t *rx.Track) string {
				if on(t) {
					return "0"
				}
				return "-1"
			}),
			h.OnClick(func(h.Event) { r.showTab(tb.id) }),
			h.T(r.t(tb.label)), badge,
		))
		was := false
		opened := rx.NewMemo(ctx, func(t *rx.Track) bool {
			if on(t) && r.panelShown(t) {
				was = true
			}
			return was
		})
		panels = append(panels, h.Div(watchPanel.Sheet(), h.Attr("role", "tabpanel"), h.ID("watch-panel-"+tb.id), h.Attr("aria-labelledby", "watch-tab-"+tb.id),
			h.BindBoolAttr("hidden", func(t *rx.Track) bool { return !on(t) }),
			h.If(opened.Get, build[tb.id]),
		))
	}
	bar := h.Div(watchTabBar.Sheet(), h.Data("ec", "watch-tabs"), h.Div(tabs...),
		h.Button(watchTabClose.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-side-close"), h.Attr("aria-label", r.t("closePanel")), h.OnClick(func(h.Event) {
			r.sideOpen.Set(false)
			watchFocus(`[data-ec="watch-side-toggle"]`)
		}), wicon(ctx, "close")))
	return h.Aside(append(slices.Insert(panels, 2, h.Item(bar)), h.Attr("aria-label", r.t("panelLabel")))...)
}

// ---------- Chat ----------

func (r *watchRoom) chatPanel(ctx context.Context) h.Node {
	reactions := []h.Item{watchReacts.Sheet(), h.Data("ec", "watch-reacts"), h.Attr("role", "group"), h.Attr("aria-label", r.t("reactionsLabel"))}
	for _, e := range watch.Reactions {
		reactions = append(reactions, r.reactBtn(e))
	}
	return h.Div(watchChat.Sheet(),
		h.Div(watchChatScroll.Sheet(), h.Data("ec", "watch-chat-list"), h.TabIndex(0), h.Attr("role", "log"), h.Attr("aria-label", r.t("tabChat")),
			h.OnScroll(func(e h.Event) {
				away := e.ScrollTop() < -60 // the list grows upwards from 0
				if away != r.chatAway.Peek() {
					r.chatAway.Set(away)
				}
				if !away && r.chatNew.Peek() {
					r.chatNew.Set(false)
				}
			}),
			h.Div(watchChatInner.Sheet(),
				h.If(func(t *rx.Track) bool { return r.messages.Len(t) == 0 }, func(context.Context) h.Node { return h.P(watchQuiet.Sheet(), h.T(r.t("noMessages"))) }),
				h.ForEach(r.messages, r.messageRow),
			),
		),
		h.Div(watchChatFoot.Sheet(),
			h.If(r.chatNew.Get, func(ctx context.Context) h.Node {
				return h.Button(watchNewPill.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { r.rt.ScrollChat(0) }), h.T(r.t("newMessages")))
			}),
			// The phone's keyboard hides the controls, and with them what went wrong.
			h.If(func(t *rx.Track) bool { return r.keyboard.Get(t) && r.roomErr.Get(t) != "" }, func(context.Context) h.Node {
				return h.P(watchDeckErr.Sheet(), h.Attr("role", "alert"), h.Text(func(t *rx.Track) string { return watchErrText(r.lang, r.roomErr.Get(t)) }))
			}),
			h.P(watchTyping.Sheet(), h.Data("ec", "watch-typing"), h.Attr("aria-live", "polite"), h.Text(r.typingText.Get)),
			h.Div(reactions...),
			r.composer(ctx),
		),
	)
}

// before is the message above one, or a zero message.
func (r *watchRoom) before(id int64) watch.RoomMessage {
	for i := r.messages.PeekLen() - 1; i > 0; i-- {
		if m, ok := r.messages.PeekAt(i); ok && m.ID == id {
			prev, _ := r.messages.PeekAt(i - 1)
			return prev
		}
	}
	return watch.RoomMessage{}
}

func (r *watchRoom) memberNames() []string {
	all := r.members.PeekAll()
	names := make([]string, 0, len(all))
	for _, m := range all {
		names = append(names, m.Name)
	}
	return names
}

func (r *watchRoom) messageRow(ctx context.Context, row rx.Read[watch.RoomMessage]) h.Node {
	m := row.Peek()
	mine := m.AuthorID == r.youID.Peek()
	prev := r.before(m.ID)
	follows := prev.ID != 0 && prev.AuthorID == m.AuthorID && m.ReplyToID == 0 && m.SentAt-prev.SentAt < 180_000

	var words []h.Item
	named := false
	if !strings.Contains(m.Text, "@") {
		words = []h.Item{h.T(m.Text)}
	} else {
		for _, p := range watchMentionParts(m.Text, r.memberNames(), r.myName()) {
			if !p.Mention {
				words = append(words, h.T(p.Text))
				continue
			}
			named = named || (p.Me && !mine)
			words = append(words, h.Span(watchMention.Sheet(), h.T(p.Text)))
		}
	}

	items := []h.Item{watchMsg.Sheet(), h.Data("msg", strconv.FormatInt(m.ID, 10))}
	if mine {
		items = append(items, h.Data("mine", "yes"))
	}
	if named {
		items = append(items, h.Data("named", "yes"))
	}
	if follows {
		items = append(items, h.Data("follows", "yes"))
	} else {
		items = append(items, h.P(watchMsgHead.Sheet(), h.Strong(watchAuthor.Sheet(), h.T(m.AuthorName)), h.Elem("time", watchMsgTime.Sheet(), h.T(watchClock(r.lang, m.SentAt)))))
	}
	if m.ReplyToID != 0 {
		quote := r.t("replyGone")
		if q, ok := r.messages.Peek(m.ReplyToID); ok {
			quote = q.AuthorName + ": " + watchClip(q.Text, 80)
			if q.Spoiler {
				quote = q.AuthorName + ": " + r.t("spoilerHidden")
			}
		}
		items = append(items, h.Button(watchQuote.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { r.rt.ScrollChat(m.ReplyToID) }), wicon(ctx, "reply"), h.Span(watchClipLine.Sheet(), h.T(quote))))
	}

	text := func(context.Context) h.Node { return h.Span(words...) }
	body := h.None()
	if m.Spoiler {
		shown := rx.New(mine)
		body = h.IfElse(shown.Get, text, func(ctx context.Context) h.Node {
			return h.Button(watchSpoiler.Sheet(), h.Attr("type", "button"), h.OnClick(func(h.Event) { shown.Set(true) }), wicon(ctx, "eye"), h.T(r.t("revealSpoiler")))
		})
	} else {
		body = text(ctx)
	}
	line := []h.Item{watchMsgText.Sheet()}
	if m.VideoTimestamp != nil {
		at := *m.VideoTimestamp
		line = append(line, h.Button(watchStamp.Sheet(), h.Attr("type", "button"), h.Attr("title", r.t("goToTime")),
			h.BindBoolAttr("disabled", func(t *rx.Track) bool { return !r.canControlPlaySeek(t) }),
			h.OnClick(func(h.Event) { r.rt.SeekTo(at) }), h.T(watch.FormatDuration(at))))
	}
	line = append(line, body)
	items = append(items, h.Div(line...),
		h.Button(watchReplyBtn.Sheet(), h.Data("ec", "watch-reply"), h.Attr("type", "button"), h.Attr("aria-label", fmt.Sprintf(r.t("replyTo"), m.AuthorName)), h.OnClick(func(h.Event) {
			r.replyTo.Set(m.ID)
			watchFocus(`[data-ec="watch-input"]`)
		}), wicon(ctx, "reply")))
	return h.Div(items...)
}

func (r *watchRoom) composer(ctx context.Context) h.Node {
	complete := func(name string) {
		r.draft.Set(watchCompleteMention(r.draft.Peek(), name))
		watchFocus(`[data-ec="watch-input"]`)
	}
	// Only the names matter here, so typing a word that names nobody wakes nothing.
	matches := rx.NewMemo(ctx, func(t *rx.Track) string {
		return strings.Join(watchMentionMatches(r.draft.Get(t), r.memberNames(), r.myName(), r.t("everyone")), "\n")
	})
	first := func() string { name, _, _ := strings.Cut(matches.Peek(), "\n"); return name }
	send := func() {
		text := strings.TrimSpace(r.draft.Peek())
		if text == "" {
			return
		}
		replyID, sp, st := r.replyTo.Peek(), r.spoiler.Peek(), r.stampTime.Peek()
		cmd := watch.RoomCommand{Type: "chat", Text: text, ReplyToID: replyID, Spoiler: sp}
		if st && r.media.Peek() != nil {
			at := math.Floor(r.curTime.Peek())
			cmd.VideoTimestamp = &at
		}
		r.rt.Typing(false)
		rx.Batch(ctx, func() {
			r.draft.Set("")
			r.replyTo.Set(0)
			r.spoiler.Set(false)
			r.stampTime.Set(false)
		})
		r.rt.SendChat(cmd, func() {
			// Restore the unsent draft on a spotty network drop so the user never loses what they typed.
			if strings.TrimSpace(r.draft.Peek()) == "" {
				rx.Batch(ctx, func() {
					r.draft.Set(text)
					r.replyTo.Set(replyID)
					r.spoiler.Set(sp)
					r.stampTime.Set(st)
				})
			}
		})
	}
	// The keyboard stays up: pressing a button beside the field doesn't take its focus.
	keep := h.OnMouseDown(func(e h.Event) { e.PreventDefault() })
	toggle := func(sig *rx.Signal[bool], icon, label string) h.Node {
		return h.Button(watchCompBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t(label)), h.Attr("title", r.t(label)), keep,
			h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(sig.Get(t)) }),
			h.OnClick(func(h.Event) { sig.Set(!sig.Peek()) }), wicon(ctx, icon))
	}
	return h.Form(watchComposer.Sheet(), h.Data("ec", "watch-composer"), h.FormSubmit(nil, send),
		h.Key(matches.Get, func(_ context.Context, names string) h.Node {
			if names == "" {
				return h.None()
			}
			items := []h.Item{watchSuggest.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("mentionLabel"))}
			for _, n := range strings.Split(names, "\n") {
				items = append(items, h.Button(watchChip.Sheet(), h.Attr("type", "button"), keep, h.OnClick(func(h.Event) { complete(n) }), h.T("@"+n)))
			}
			return h.Div(items...)
		}),
		h.If(func(t *rx.Track) bool { return r.replyTo.Get(t) != 0 }, func(ctx context.Context) h.Node {
			return h.Div(watchReplying.Sheet(),
				h.Span(watchClipLine.Sheet(), h.Text(func(t *rx.Track) string {
					m, _ := r.messages.Peek(r.replyTo.Get(t))
					return fmt.Sprintf(r.t("replyingTo"), m.AuthorName)
				})),
				h.Button(watchCompBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t("cancelReply")), keep, h.OnClick(func(h.Event) { r.replyTo.Set(0) }), wicon(ctx, "close")))
		}),
		h.Div(watchCompRow.Sheet(),
			h.Input(watchInput.Sheet(), h.Data("ec", "watch-input"), h.Attr("type", "text"), h.Attr("autocomplete", "off"), h.Attr("enterkeyhint", "send"), h.Attr("maxlength", strconv.Itoa(watch.MaxMessageRunes)),
				h.Attr("aria-label", r.t("chatLabel")), h.Attr("placeholder", r.t("chatPlaceholder")), h.BindValue(r.draft),
				h.OnInput(func(e h.Event) { r.rt.Typing(e.Value() != "") }),
				h.OnBlur(func(h.Event) { r.rt.Typing(false) }),
				h.OnKeyDown(func(e h.Event) {
					switch {
					case e.Key() == "Tab" && !e.ShiftKey() && first() != "":
						e.PreventDefault()
						complete(first())
					case e.Key() == "Escape" && r.replyTo.Peek() != 0:
						e.PreventDefault() // so that it closes nothing else
						r.replyTo.Set(0)
					}
				}),
			),
			toggle(r.spoiler, "spoiler", "spoilerTag"),
			toggle(r.stampTime, "timestamp", "stampTime"),
			h.Button(watchSend.Sheet(), h.Attr("type", "submit"), h.Attr("aria-label", r.t("send")), h.Attr("title", r.t("send")), keep, wicon(ctx, "send")),
		),
	)
}

// ---------- People ----------

func (r *watchRoom) peoplePanel(ctx context.Context) h.Node {
	copied, mark := watchCopied(ctx)
	codeCopied, markCode := watchCopied(ctx)
	return h.Div(watchScroll.Sheet(),
		h.Div(watchInviteBox.Sheet(),
			h.Div(h.Span(watchSmall.Sheet(), h.T(r.t("roomCodeHeading"))), h.P(watchInviteCode.Sheet(), h.T(r.roomCode))),
			h.Div(watchRow.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{
					Label: kit.Fn(func(t *rx.Track) string {
						if copied.Get(t) {
							return r.t("copied")
						}
						return r.t("inviteFriends")
					}), Leading: cue("share"), Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.invite(mark) },
				}),
				kit.Button(ctx, kit.ButtonOpts{
					Label: kit.Fn(func(t *rx.Track) string {
						if codeCopied.Get(t) {
							return r.t("copied")
						}
						return r.t("copyCodeBtn")
					}), Leading: cue("copy"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { watchCopyText(r.roomCode, r.copied(markCode)) },
				}),
				watchCopiedNote(r.lang, codeCopied),
			),
		),
		h.If(func(t *rx.Track) bool { return r.isHost(t) && r.pending.Len(t) > 0 }, func(context.Context) h.Node {
			return h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("pendingRequests")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("pendingRequests"))), h.Ul(watchList.Sheet(), h.ForEach(r.pending, r.pendingRow)))
		}),
		h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("tabPeople")),
			h.H2(watchBlockTitle.Sheet(), h.Text(func(t *rx.Track) string {
				n := 0
				for _, m := range r.members.All(t) {
					if m.Online {
						n++
					}
				}
				return fmt.Sprintf(r.t("herePeople"), n, r.members.Len(t))
			})),
			h.If(r.hostAway.Get, func(context.Context) h.Node {
				return h.P(watchSmall.Sheet(), h.Data("ec", "watch-host-away"), h.T(r.t("hostAwayNote")))
			}),
			h.Ul(watchList.Sheet(), h.ForEach(r.members, r.memberRow)),
		),
		h.If(func(t *rx.Track) bool { return r.isHost(t) && r.removed.Len(t) > 0 }, func(context.Context) h.Node {
			return h.Section(watchBlock.Sheet(), h.Data("ec", "watch-removed"), h.Attr("aria-label", r.t("removedPeople")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("removedPeople"))),
				h.P(watchSmall.Sheet(), h.T(r.t("removedNote"))), h.Ul(watchList.Sheet(), h.ForEach(r.removed, r.removedRow)))
		}),
		h.IfElse(r.isHost, r.hostRules, func(context.Context) h.Node {
			return h.Section(watchBlock.Sheet(), h.H2(watchBlockTitle.Sheet(), h.T(r.t("controlModeLabel"))), h.P(watchZero.Sheet(), h.Text(func(t *rx.Track) string { return r.t("mode_" + string(r.controlMode.Get(t)) + "_note") })))
		}),
		h.Div(watchRow.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("leaveRoom")), Leading: cue("logout"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.Leave(r.lobby) }}),
			h.If(r.isOwner.Get, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("closeRoomBtn")), ConfirmLabel: kit.Lit(r.t("closeRoomSure")), Leading: cue("close"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.CloseRoom(r.lobby) }})
			}),
		),
	)
}

func (r *watchRoom) pendingRow(ctx context.Context, row rx.Read[watch.RoomMember]) h.Node {
	m := row.Peek()
	decide := func(yes bool) func() {
		return func() { r.rt.SendCommand(watch.RoomCommand{Type: "approveMember", MemberID: m.ID, Approve: yes}) }
	}
	return h.Li(watchPerson.Sheet(), h.Span(watchPersonName.Sheet(), h.T(m.Name)),
		kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("approve")), Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(r.t("approve") + " " + m.Name)}, OnClick: decide(true)}),
		kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("deny")), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(r.t("deny") + " " + m.Name)}, OnClick: decide(false)}),
	)
}

func (r *watchRoom) removedRow(ctx context.Context, row rx.Read[watch.RoomMember]) h.Node {
	m := row.Peek()
	return h.Li(watchPerson.Sheet(), h.Span(watchPersonName.Sheet(), h.T(m.Name)),
		kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("allowBack")), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(r.t("allowBack") + ": " + m.Name)}, OnClick: func() {
			r.rt.SendCommand(watch.RoomCommand{Type: "allowBack", MemberID: m.ID})
		}}),
	)
}

func (r *watchRoom) memberRow(ctx context.Context, row rx.Read[watch.RoomMember]) h.Node {
	id := row.Peek().ID
	open := rx.New(false)
	other := func(t *rx.Track) bool { return id != r.youID.Get(t) }
	act := func(kind string) func() {
		return func() {
			open.Set(false)
			r.rt.SendCommand(watch.RoomCommand{Type: kind, MemberID: id})
		}
	}
	return h.Li(watchPerson.Sheet(), h.Data("ec", "watch-member"),
		h.Span(watchOnline.Sheet(), h.Attr("aria-hidden", "true"), h.BindAttr("data-on", func(t *rx.Track) string {
			if row.Get(t).Online {
				return "yes"
			}
			return ""
		})),
		h.Span(watchPersonName.Sheet(),
			h.Span(h.Text(func(t *rx.Track) string { return row.Get(t).Name })),
			h.Span(watchSmall.Sheet(), h.Text(func(t *rx.Track) string {
				m := row.Get(t)
				var facts []string
				if !other(t) {
					facts = append(facts, r.t("youBadge"))
				}
				if !m.Online {
					facts = append(facts, r.t("away"))
				} else {
					if slices.Contains(r.bufferingIDs.Get(t), id) {
						facts = append(facts, r.t("memberBuffering"))
					}
					if m.Health == "struggling" {
						facts = append(facts, r.t("struggling"))
					}
				}
				return strings.Join(facts, ", ")
			})),
		),
		h.If(func(t *rx.Track) bool { return r.hostID.Get(t) == id }, func(context.Context) h.Node { return h.Span(watchHostTag.Sheet(), h.T(r.t("hostBadge"))) }),
		h.If(func(t *rx.Track) bool { return r.isHost(t) && other(t) }, func(ctx context.Context) h.Node {
			return h.Button(watchCompBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", fmt.Sprintf(r.t("actionsFor"), row.Peek().Name)),
				h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(open.Get(t)) }), h.OnClick(func(h.Event) { open.Set(!open.Peek()) }), wicon(ctx, "more"))
		}),
		h.If(func(t *rx.Track) bool { return open.Get(t) && r.isHost(t) && other(t) }, func(ctx context.Context) h.Node {
			return h.Div(watchPersonActs.Sheet(),
				h.If(func(t *rx.Track) bool { return r.hostID.Get(t) != id }, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("makeHost")), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: act("transferHost")})
				}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("kick")), ConfirmLabel: kit.Lit(r.t("kickSure")), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: act("kickMember")}),
			)
		}),
	)
}

// hostRules are who may control the video, and who may come in.
func (r *watchRoom) hostRules(ctx context.Context) h.Node {
	mode, pin, pinBusy := rx.New(string(r.controlMode.Peek())), rx.New(""), rx.New(false)
	pinSaved, markSaved := watchCopied(ctx)
	savePin := func() {
		if pinBusy.Peek() || strings.TrimSpace(pin.Peek()) == "" {
			return
		}
		pinBusy.Set(true)
		r.rt.SendThen(watch.RoomCommand{Type: "setPin", Pin: pin.Peek()}, func(code string) {
			pinBusy.Set(false)
			if code == "" { // a PIN that wasn't saved stays, to try again
				pin.Set("")
				markSaved(true)
			}
		})
	}
	return h.Section(watchBlock.Sheet(), h.Data("ec", "watch-rules"), h.Attr("aria-label", r.t("roomSettings")),
		// Someone else may change the rule while this is on screen.
		h.Attach(func(t *rx.Track, _ *h.ElRef) func() { mode.Set(string(r.controlMode.Get(t))); return nil }),
		h.H2(watchBlockTitle.Sheet(), h.T(r.t("roomSettings"))),
		kit.RadioGroup(ctx, kit.RadioGroupOpts{Legend: kit.Lit(r.t("controlModeLabel")), Name: "room_control_mode", Value: mode, Options: watchModeOptions(r.lang), OnChange: func(v string) {
			r.rt.SendThen(watch.RoomCommand{Type: "setControlMode", ControlMode: watch.ControlMode(v)}, func(code string) {
				if code != "" { // back to the rule that holds
					mode.Set(string(r.controlMode.Peek()))
				}
			})
		}}),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit(r.t("requireApproval")), On: r.requireApproval, OnChange: func(v bool) {
			r.rt.SendThen(watch.RoomCommand{Type: "setRequireApproval", RequireApproval: &v}, func(code string) {
				if code != "" {
					r.requireApproval.Set(!v)
				}
			})
		}}),
		h.Form(watchPinRow.Sheet(), h.FormSubmit(pinBusy.Get, savePin),
			kit.TextField(ctx, kit.TextFieldOpts{
				Label: kit.Fn(func(t *rx.Track) string {
					if r.hasPin.Get(t) {
						return r.t("pinChange")
					}
					return r.t("pinSet")
				}), Name: "new_pin", Value: pin, Autocomplete: "off", NoSpellcheck: true, Common: kit.Common{Attrs: []h.Item{h.Attr("maxlength", "32")}},
			}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("savePin")), Type: kit.TypeSubmit, Variant: kit.Secondary}),
		),
		h.P(watchSmall.Sheet(), h.Data("ec", "watch-status"), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
			if pinSaved.Get(t) {
				return r.t("pinSaved")
			}
			return ""
		})),
		h.If(r.hasPin.Get, func(ctx context.Context) h.Node {
			return h.Div(watchRow.Sheet(), h.Span(watchSmall.Sheet(), h.T(r.t("hasPinNote"))),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("removePin")), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.SendCommand(watch.RoomCommand{Type: "setPin"}) }}))
		}),
	)
}

// ---------- Library ----------

func (r *watchRoom) libraryPanel(ctx context.Context) h.Node {
	link, linkErr, linkBusy := rx.New(""), rx.New(""), rx.New(false)
	addLink := func() {
		if linkBusy.Peek() || strings.TrimSpace(link.Peek()) == "" {
			return
		}
		linkBusy.Set(true)
		linkErr.Set("")
		r.rt.AddYouTube(link.Peek(), func(code string) {
			linkBusy.Set(false)
			linkErr.Set(code)
			if code == "" {
				link.Set("")
			}
		})
	}
	// A guest finds no button in here, so the list itself takes the focus, or a
	// keyboard couldn't scroll it.
	forGuest := func(value string) rx.Getter[string] {
		return func(t *rx.Track) string {
			if r.isHost(t) {
				return ""
			}
			return value
		}
	}
	return h.Div(watchScroll.Sheet(), h.Data("ec", "watch-library"),
		h.BindAttr("tabindex", forGuest("0")), h.BindAttr("role", forGuest("group")), h.BindAttr("aria-label", forGuest(r.t("tabLibrary"))),
		h.OnMount(func(context.Context, *h.ElRef) { r.rt.LoadLibrary() }),
		h.If(r.isHost, func(ctx context.Context) h.Node {
			return h.Form(watchBlock.Sheet(), h.FormSubmit(linkBusy.Get, addLink),
				h.Div(watchPinRow.Sheet(),
					kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(r.t("addYouTube")), Name: "youtube", Placeholder: kit.Lit(r.t("youtubePh")), Value: link, InputMode: "url", Autocomplete: "off", NoSpellcheck: true}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("loadYouTube")), Type: kit.TypeSubmit, Variant: kit.Secondary, Busy: linkBusy.Get, BusyLabel: kit.Lit(r.t("loadingYouTube"))}),
				),
				watchErr(r.lang, linkErr.Get),
			)
		}),
		h.If(r.isOwner.Get, r.ownerShelf),
		h.If(func(t *rx.Track) bool { return !r.isHost(t) }, func(context.Context) h.Node { return h.P(watchSmall.Sheet(), h.T(r.t("libraryGuest"))) }),
		h.IfElse(r.libReady.Get, func(ctx context.Context) h.Node {
			return h.Fragment(
				h.If(func(t *rx.Track) bool { return r.libItems.Len(t) == 0 }, func(context.Context) h.Node {
					return h.P(watchQuiet.Sheet(), h.Text(func(t *rx.Track) string {
						if r.isOwner.Get(t) {
							return r.t("noVideosOwner")
						}
						return r.t("noVideos")
					}))
				}),
				h.Ul(watchList.Sheet(), h.ForEach(r.libItems, r.videoCard)),
			)
		}, func(context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return r.libErr.Get(t) == "" }, func(context.Context) h.Node {
				return h.P(watchQuiet.Sheet(), h.T(r.t("libraryLoading")))
			}, func(ctx context.Context) h.Node {
				return h.Div(watchBlock.Sheet(), watchErr(r.lang, r.libErr.Get),
					h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("retry")), Leading: cue("refresh"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
						r.libErr.Set("")
						r.rt.LoadLibrary()
					}})))
			})
		}),
	)
}

// ownerShelf is how videos get into the library, and how full it is.
func (r *watchRoom) ownerShelf(ctx context.Context) h.Node {
	taken := rx.New(uint64(0))
	return h.Div(watchBlock.Sheet(), h.Data("ec", "watch-shelf"),
		widgets.FileDrop(ctx, widgets.FileDropOpts{
			Title: kit.Lit(r.t("libraryUploadTitle")), Prompt: kit.Lit(r.t("libraryUploadHint")),
			Accept: ".mp4,.m4v,.mkv,.webm,.mov,.avi,.ts,.vtt,.srt", Multiple: true, Compact: true, Reset: taken,
			OnFiles: func(files []device.File) {
				if len(files) == 0 {
					return
				}
				r.rt.AddUploads(files)
				// The queue has them now; kept here too, they would look still to be sent.
				taken.Set(taken.Peek() + 1)
				watchFocus(`[data-ec="watch-shelf"] input[type="file"]`)
			},
		}),
		h.If(func(t *rx.Track) bool { return r.uploads.Len(t) > 0 }, func(context.Context) h.Node {
			return h.Ul(watchList.Sheet(), h.Attr("aria-label", r.t("uploadsLabel")), h.ForEach(r.uploads, r.uploadRow))
		}),
		h.Div(watchQuota.Sheet(),
			kit.Progress(ctx, kit.ProgressOpts{
				Label: kit.Fn(func(t *rx.Track) string {
					l := r.library.Get(t)
					return fmt.Sprintf(r.t("quotaUsed"), watch.FormatSize(l.UsedBytes), watch.FormatSize(l.QuotaBytes))
				}),
				Value: func(t *rx.Track) float64 {
					if l := r.library.Get(t); l.QuotaBytes > 0 {
						return math.Min(100, float64(l.UsedBytes)/float64(l.QuotaBytes)*100)
					}
					return 0
				},
			}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("rescan")), Leading: cue("refresh"), Variant: kit.Ghost, Busy: r.libBusy.Get, BusyLabel: kit.Lit(r.t("rescanning")), Common: kit.Common{Size: kit.SizeSm}, OnClick: r.rt.RescanLibrary}),
		),
	)
}

func (r *watchRoom) uploadRow(ctx context.Context, row rx.Read[watchUpload]) h.Node {
	id, name := row.Peek().ID, row.Peek().Name
	return h.Li(watchUploadRow.Sheet(),
		kit.Progress(ctx, kit.ProgressOpts{Label: kit.Lit(name), Value: func(t *rx.Track) float64 { return float64(row.Get(t).Pct) }}),
		h.Div(watchRow.Sheet(),
			h.Span(watchSmall.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
				u := row.Get(t)
				switch u.Status {
				case "running":
					if u.Pct >= 100 {
						return r.t("uploadChecking")
					}
					return fmt.Sprintf(r.t("uploadRunning"), u.Pct, watch.FormatSize(u.Size))
				case "failed":
					return watchErrText(r.lang, u.Err)
				}
				return r.t("upload_" + u.Status)
			})),
			h.If(func(t *rx.Track) bool { s := row.Get(t).Status; return s == "failed" || s == "canceled" }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("retry")), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.RetryUpload(id) }})
			}),
			h.If(func(t *rx.Track) bool { return row.Get(t).Status != "done" }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if row.Get(t).Status == "running" {
						return r.t("cancel")
					}
					return r.t("clear")
				}), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.DropUpload(id) }})
			}),
		),
	)
}

func (r *watchRoom) videoCard(ctx context.Context, row rx.Read[watch.MediaInfo]) h.Node {
	id := row.Peek().ID
	open := rx.New(false)
	current := func(t *rx.Track) bool { m := r.media.Get(t); return m != nil && m.ID == id }
	hasMore := func(t *rx.Track) bool { return row.Get(t).Described || r.isHost(t) }
	return h.Li(watchVideo.Sheet(), h.Data("ec", "watch-video"),
		h.BindAttr("data-current", func(t *rx.Track) string {
			if current(t) {
				return "yes"
			}
			return ""
		}),
		h.Div(watchPoster.Sheet(),
			h.Key(func(t *rx.Track) string {
				if m := row.Get(t); m.HasPoster {
					return watchMediaURL(r.roomCode, m, "poster")
				}
				return ""
			}, func(ctx context.Context, src string) h.Node {
				if src == "" {
					return wicon(ctx, "film")
				}
				return h.Img(watchPosterImg.Sheet(), h.Attr("src", src), h.Attr("alt", ""), h.Attr("loading", "lazy"), h.Attr("decoding", "async"), h.Attr("width", "160"), h.Attr("height", "90"))
			}),
			h.If(func(t *rx.Track) bool { m := row.Get(t); return m.Bookmark > 5 && m.Duration > 0 }, func(context.Context) h.Node {
				return h.Span(watchBookmark.Sheet(), h.Attr("aria-hidden", "true"), h.Attach(func(t *rx.Track, el *h.ElRef) func() {
					m := row.Get(t)
					watchSetCSSVars(el, map[string]string{"--seen": fmt.Sprintf("%.1f%%", math.Min(100, m.Bookmark/m.Duration*100))})
					return nil
				}))
			}),
		),
		h.Div(watchVideoText.Sheet(),
			h.H2(watchVideoTitle.Sheet(), h.Text(func(t *rx.Track) string { return row.Get(t).Title })),
			h.P(watchSmall.Sheet(), h.Text(func(t *rx.Track) string { return r.videoFacts(row.Get(t)) })),
			h.If(func(t *rx.Track) bool { return row.Get(t).Compat == watch.CompatConvert }, func(context.Context) h.Node { return h.P(watchWarn.Sheet(), h.T(r.t("mayNotPlay"))) }),
		),
		h.Div(watchVideoActs.Sheet(),
			h.IfElse(current, func(context.Context) h.Node { return h.Span(watchNow.Sheet(), h.T(r.t("nowPlaying"))) }, func(ctx context.Context) h.Node {
				return h.If(r.isHost, func(ctx context.Context) h.Node {
					label := func(t *rx.Track) string {
						if m := row.Get(t); m.Bookmark > 5 {
							return fmt.Sprintf(r.t("resumeFrom"), watch.FormatDuration(m.Bookmark))
						}
						return r.t("playThis")
					}
					// One for each video: the name says which.
					name := kit.Fn(func(t *rx.Track) string { return label(t) + ": " + row.Get(t).Title })
					return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(label), Leading: cue("play"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: name}, OnClick: func() { r.rt.SendCommand(watch.RoomCommand{Type: "load", MediaID: id}) }})
				})
			}),
			h.If(hasMore, func(ctx context.Context) h.Node {
				return h.Button(watchCompBtn.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", fmt.Sprintf(r.t("actionsFor"), row.Peek().Title)),
					h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(open.Get(t)) }), h.OnClick(func(h.Event) { open.Set(!open.Peek()) }), wicon(ctx, "more"))
			}),
		),
		h.If(open.Get, func(ctx context.Context) h.Node {
			small := func(o kit.ButtonOpts) h.Node {
				o.Common.Size = kit.SizeSm
				if o.Variant == kit.Primary {
					o.Variant = kit.Secondary
				}
				return kit.Button(ctx, o)
			}
			busy := func(t *rx.Track) bool { return r.metaBusy.Get(t) == id }
			return h.Div(watchVideoMore.Sheet(),
				h.If(func(t *rx.Track) bool { return row.Get(t).Described }, func(context.Context) h.Node {
					return small(kit.ButtonOpts{Label: kit.Lit(r.t("showDetails")), Leading: cue("info"), OnClick: func() { r.rt.Details(id, false) }})
				}),
				h.If(func(t *rx.Track) bool { return r.isHost(t) && r.library.Get(t).HasGlimmer }, func(context.Context) h.Node {
					return small(kit.ButtonOpts{Label: kit.Lit(r.t("findDetails")), Leading: cue("search"), Busy: busy, BusyLabel: kit.Lit(r.t("findingDetails")), OnClick: func() { r.rt.Details(id, true) }})
				}),
				h.If(func(t *rx.Track) bool { return r.isOwner.Get(t) && row.Get(t).Kind != "youtube" }, func(context.Context) h.Node {
					return small(kit.ButtonOpts{Label: kit.Lit(r.t("uploadSubs")), Leading: cue("upload"), Busy: r.subBusy.Get, BusyLabel: kit.Lit(r.t("uploadingSubs")), OnClick: func() { r.rt.PickSubtitle(id) }})
				}),
				h.If(r.isOwner.Get, func(context.Context) h.Node {
					return small(kit.ButtonOpts{Label: kit.Lit(r.t("deleteVideo")), ConfirmLabel: kit.Lit(r.t("deleteVideoSure")), Leading: cue("trash"), Variant: kit.Ghost, OnClick: func() { r.rt.DeleteMedia(id) }})
				}),
				h.If(func(t *rx.Track) bool { return r.metaErr.Get(t).ID == id }, func(context.Context) h.Node {
					return h.P(watchMoreNote.Sheet(), h.Attr("role", "alert"), h.Text(func(t *rx.Track) string { return watchErrText(r.lang, r.metaErr.Get(t).Code) }))
				}),
			)
		}),
	)
}

func (r *watchRoom) videoFacts(m watch.MediaInfo) string {
	var facts []string
	if m.Duration > 0 {
		facts = append(facts, watch.FormatDuration(m.Duration))
	}
	if m.Kind == "youtube" {
		facts = append(facts, "YouTube")
	}
	if m.Height > 0 {
		facts = append(facts, strconv.Itoa(m.Height)+"p")
	}
	if m.Size > 0 {
		facts = append(facts, watch.FormatSize(m.Size))
	}
	if len(m.Captions) > 0 {
		facts = append(facts, r.t("withSubs"))
	}
	return strings.Join(facts, ", ")
}

// ---------- Subtitles ----------

func (r *watchRoom) changeSubs(f func(*watchSubSettings)) {
	s := r.subSettings.Peek()
	f(&s)
	r.rt.UpdateSubSettings(s)
}

// pick is one of a few choices; on says whether it is the chosen one.
func (r *watchRoom) pick(on func(watchSubSettings) bool, press func(*watchSubSettings), items ...h.Item) h.Node {
	return h.Button(append([]h.Item{watchChip.Sheet(), h.Attr("type", "button"),
		h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(on(r.subSettings.Get(t))) }),
		h.OnClick(func(h.Event) { r.changeSubs(press) })}, items...)...)
}

func (r *watchRoom) subSlider(label string, lo, hi, step float64, get func(watchSubSettings) float64, set func(*watchSubSettings, float64), format func(float64) string) h.Node {
	return h.Div(watchField.Sheet(),
		h.Div(watchSliderHead.Sheet(), h.Span(h.T(r.t(label))), h.Elem("output", h.Text(func(t *rx.Track) string { return format(get(r.subSettings.Get(t))) }))),
		watchRange(r.t(label), lo, hi, step, func(t *rx.Track) float64 { return get(r.subSettings.Get(t)) }, func(v float64) {
			r.changeSubs(func(s *watchSubSettings) { set(s, v) })
		}),
	)
}

func (r *watchRoom) subsPanel(ctx context.Context) h.Node {
	percent := func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }
	seconds := func(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', 1, 64) + " s" }
	delay := func(v float64) string {
		switch {
		case v > 0.04:
			return fmt.Sprintf(r.t("subsLater"), seconds(v))
		case v < -0.04:
			return fmt.Sprintf(r.t("subsEarlier"), seconds(-v))
		}
		return r.t("subsInSync")
	}
	nudge := func(by float64, label, sign string) h.Node {
		return h.Button(watchStep.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t(label)), h.OnClick(func(h.Event) {
			r.changeSubs(func(s *watchSubSettings) { s.Delay = math.Max(-30, math.Min(30, math.Round((s.Delay+by)*10)/10)) })
		}), h.Span(h.Attr("aria-hidden", "true"), h.T(sign)))
	}

	presets := []h.Item{watchPresets.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("subsPresets"))}
	for _, p := range watchSubPresets {
		presets = append(presets, h.Button(watchPreset.Sheet(), h.Attr("type", "button"), h.Data("ec", "watch-preset"),
			h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(subPresetOf(r.subSettings.Get(t)) == p) }),
			h.OnClick(func(h.Event) { r.changeSubs(func(s *watchSubSettings) { *s = applySubPreset(*s, p) }) }),
			h.Span(watchPresetArt.Sheet(), h.Data("look", p), h.Attr("aria-hidden", "true"), h.Span(h.T("Aa"))), h.Span(h.T(r.t("preset_"+p)))))
	}
	colors := []h.Item{watchChips.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("subsColor"))}
	for _, c := range watchSubColors {
		colors = append(colors, h.Button(watchSwatch.Sheet(), h.Attr("type", "button"), h.Attr("aria-label", r.t(c.Key)), h.Attr("title", r.t(c.Key)), h.Data("color", c.Key),
			h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(r.subSettings.Get(t).Color == c.Hex) }),
			h.OnClick(func(h.Event) { r.changeSubs(func(s *watchSubSettings) { s.Color = c.Hex }) })))
	}
	fonts := []h.Item{watchChips.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("subsFont"))}
	for _, f := range []string{"sans", "serif", "mono"} {
		fonts = append(fonts, r.pick(func(s watchSubSettings) bool { return s.Font == f }, func(s *watchSubSettings) { s.Font = f }, h.T(r.t("font_"+f))))
	}
	fonts = append(fonts, r.pick(func(s watchSubSettings) bool { return s.Bold }, func(s *watchSubSettings) { s.Bold = !s.Bold }, h.T(r.t("subsBold"))))

	return h.Div(watchScroll.Sheet(), h.Data("ec", "watch-subs"),
		h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("subsTrack")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("subsTrack"))),
			h.Key(func(t *rx.Track) string {
				m := r.media.Get(t)
				if m == nil {
					return ""
				}
				return m.ID + "/" + m.Kind + "/" + m.CaptionsVersion + "/" + strconv.Itoa(len(m.Captions)) + strconv.FormatBool(r.isOwner.Get(t))
			}, func(ctx context.Context, _ string) h.Node { return r.tracks(ctx, r.media.Peek()) }),
		),
		h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("subsPresets")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("subsPresets"))), h.Div(presets...)),
		h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("subsTiming")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("subsTiming"))),
			h.Div(watchDelay.Sheet(),
				nudge(-0.5, "subsEarlierBtn", "−"),
				h.Elem("output", watchDelayOut.Sheet(), h.Text(func(t *rx.Track) string { return delay(r.subSettings.Get(t).Delay) })),
				nudge(0.5, "subsLaterBtn", "+"),
			),
			// The same delay, for a large or a very small step.
			watchRange(r.t("subsDelay"), -10, 10, 0.1, func(t *rx.Track) float64 { return r.subSettings.Get(t).Delay }, func(v float64) {
				r.changeSubs(func(s *watchSubSettings) { s.Delay = v })
			}),
			r.subSlider("subsStay", 0, 8, 0.5, func(s watchSubSettings) float64 { return s.Stay }, func(s *watchSubSettings, v float64) { s.Stay = v }, func(v float64) string {
				if v < 0.05 {
					return r.t("subsAsTimed")
				}
				return "+" + seconds(v)
			}),
			r.subSlider("subsStack", 1, 4, 1, func(s watchSubSettings) float64 { return float64(s.Stack) }, func(s *watchSubSettings, v float64) { s.Stack = int(v) }, func(v float64) string { return strconv.Itoa(int(v)) }),
		),
		h.Section(watchBlock.Sheet(), h.Attr("aria-label", r.t("subsLook")), h.H2(watchBlockTitle.Sheet(), h.T(r.t("subsLook"))),
			r.subSlider("subsSize", 0.6, 2.2, 0.05, func(s watchSubSettings) float64 { return s.Size }, func(s *watchSubSettings, v float64) { s.Size = v }, percent),
			r.subSlider("subsPosition", 2, 40, 1, func(s watchSubSettings) float64 { return s.Position }, func(s *watchSubSettings, v float64) { s.Position = v }, func(v float64) string { return fmt.Sprintf("%.0f%%", v) }),
			h.Div(watchField.Sheet(), h.Span(watchLabel.Sheet(), h.T(r.t("subsColor"))), h.Div(colors...)),
			h.Div(watchField.Sheet(), h.Span(watchLabel.Sheet(), h.T(r.t("subsFont"))), h.Div(fonts...)),
			r.subSlider("subsOutline", 0, 5, 0.5, func(s watchSubSettings) float64 { return s.Outline }, func(s *watchSubSettings, v float64) { s.Outline = v }, func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }),
			r.subSlider("subsBgOpacity", 0, 1, 0.05, func(s watchSubSettings) float64 { return s.BgOpacity }, func(s *watchSubSettings, v float64) { s.BgOpacity = v }, percent),
			r.subSlider("subsOpacity", 0.3, 1, 0.05, func(s watchSubSettings) float64 { return s.Opacity }, func(s *watchSubSettings, v float64) { s.Opacity = v }, percent),
		),
		h.Div(watchRow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("subsReset")), Leading: cue("refresh"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			r.changeSubs(func(s *watchSubSettings) {
				d := defaultWatchSubSettings()
				d.TrackIndex, d.Lang, d.Label = s.TrackIndex, s.Lang, s.Label
				*s = d
			})
		}})),
	)
}

func (r *watchRoom) tracks(ctx context.Context, m *watch.MediaInfo) h.Node {
	switch {
	case m == nil:
		return h.P(watchZero.Sheet(), h.T(r.t("subsNoVideo")))
	case m.Kind == "youtube":
		return h.P(watchZero.Sheet(), h.T(r.t("subsYouTube")))
	}
	track := func(i int, label string) h.Node {
		return r.pick(func(s watchSubSettings) bool { return s.TrackIndex == i }, func(s *watchSubSettings) { *s = chooseTrack(*s, m.Captions, i) }, h.T(label))
	}
	choices := []h.Item{watchChips.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", r.t("subsTrack"))}
	if len(m.Captions) > 0 {
		choices = append(choices, track(-2, r.t("auto")))
		for i, c := range m.Captions {
			choices = append(choices, track(i, watchTrackLabel(c)))
		}
		choices = append(choices, track(-1, r.t("subsOff")))
	} else {
		choices = append(choices, h.P(watchZero.Sheet(), h.T(r.t("subsNone"))))
	}
	manage := []h.Item{watchRow.Sheet()}
	if r.isOwner.Peek() {
		manage = append(manage, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("uploadSubs")), Leading: cue("upload"), Variant: kit.Secondary, Busy: r.subBusy.Get, BusyLabel: kit.Lit(r.t("uploadingSubs")), Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { r.rt.PickSubtitle(m.ID) }}))
		// The one on screen can be taken out of the library.
		manage = append(manage, h.If(func(t *rx.Track) bool { i := r.subSettings.Get(t).TrackIndex; return i >= 0 && i < len(m.Captions) }, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(r.t("deleteSubs")), ConfirmLabel: kit.Lit(r.t("deleteSubsSure")), Leading: cue("trash"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
				i := r.subSettings.Peek().TrackIndex
				r.changeSubs(func(s *watchSubSettings) { *s = chooseTrack(*s, nil, -2) })
				r.rt.DeleteSubtitle(m.ID, i)
			}})
		}))
	}
	return h.Fragment(h.Div(choices...), h.Div(manage...))
}
