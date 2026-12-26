package ui

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// The parts of /admin/security about signing in: the policy, the trusted
// devices and the sessions.

// tableOrNote is a table, or a line of text while it has no rows: an empty
// table is a set of headings for nothing.
func tableOrNote[T any](ctx context.Context, rows *rx.Signal[[]T], none string, o widgets.TableOpts[T]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return len(rows.Get(t)) == 0 }, func(ctx context.Context) h.Node {
		return h.P(wsLead.Sheet(), h.T(none))
	}, func(ctx context.Context) h.Node {
		o.Rows = rows
		return widgets.Table(ctx, o)
	})
}

// securityPolicy says how sign-in is protected, in the owner's words.
func securityPolicy(ctx context.Context) h.Node {
	rules := [][2]string{
		{"Password", "At least 12 characters. Only an Argon2id hash of it is stored."},
		{"Authenticator code", "A sign-in takes a six-digit code as well, unless the device is trusted. Each code works once."},
		{"Wrong tries", "Five in 15 minutes lock sign-in for everyone, for a minute at first and up to 15."},
		{"Sessions", "They end after 24 hours, after 12 hours without use, or when the browser closes."},
		{"Trusted devices", "For 30 days the password is enough and the session stays. Only a new code starts another 30."},
		{"API tokens", "Each takes your password to mint, opens only its scopes, and is stored as a hash."},
	}
	list := []h.Item{wsPolicy.Sheet()}
	for _, r := range rules {
		list = append(list, h.Div(wsPolicyItem.Sheet(), h.Dt(wsPlaceName.Sheet(), h.T(r[0])), h.Dd(wsPolicyText.Sheet(), h.T(r[1]))))
	}
	return h.Section(wsSection.Sheet(), h.Attr("aria-labelledby", "policy-title"),
		h.H2(wsSectionTitle.Sheet(), h.ID("policy-title"), h.T("Security policy")),
		h.Dl(list...),
	)
}

// place is a browser in a table: its name, whether it is this one, and what
// it calls itself.
func place(ctx context.Context, browser, agent, current string) h.Node {
	name := h.Div(wsPlaceName.Sheet(), h.T(browser))
	if current != "" {
		name = h.Div(wsPlaceName.Sheet(), h.T(browser),
			widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(current), Tone: widgets.ToneSuccess, Common: kit.Common{Size: kit.SizeSm}}))
	}
	if agent == "" {
		return h.Div(wsPlace.Sheet(), name)
	}
	return h.Div(wsPlace.Sheet(), name, h.Div(wsAgentCell.Sheet(), h.T(agent)))
}

// ask is a question before something that can't be undone.
type ask struct {
	title, text, yes string
	do               func(context.Context) error
}

// newSignedInPlaces holds the trusted devices and the sessions, which change
// each other, and draws them.
func newSignedInPlaces(ctx context.Context, deviceRows []DeviceOut, sessionRows []SessionOut) slot {
	devices := rx.NewEqual(deviceRows, func(a, b []DeviceOut) bool { return false })
	sessions := rx.NewEqual(sessionRows, func(a, b []SessionOut) bool { return false })
	rc := router.From(ctx)

	open, busy, failed := rx.New(false), rx.New(false), rx.New("")
	asked := rx.NewEqual(ask{}, func(a, b ask) bool { return false })
	first := func(q ask) {
		failed.Set("")
		asked.Set(q)
		open.Set(true)
	}
	refresh := func(ctx context.Context) {
		if l, err := AdminDevices.Call(ctx, struct{}{}); err == nil {
			devices.Set(l)
		}
		if l, err := AdminSessions.Call(ctx, struct{}{}); err == nil {
			sessions.Set(l)
		}
	}
	confirm := func() {
		do := asked.Peek().do
		if busy.Peek() || do == nil {
			return
		}
		busy.Set(true)
		failed.Set("")
		app.Go(ctx, func(ctx context.Context) {
			err := do(ctx)
			busy.Set(false)
			if err != nil {
				failed.Set(messageOf(err))
				return
			}
			open.Set(false)
			refresh(ctx)
		})
	}

	small := func(ctx context.Context, label, name string, icon glyph.Name, press func()) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Leading: cue(icon), Variant: kit.Ghost,
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(name)}, OnClick: press})
	}
	deviceCols := []widgets.Column[DeviceOut]{
		{ID: "browser", Title: kit.Lit("Browser / Agent"), RowHeader: true, Cell: func(ctx context.Context, r DeviceOut) h.Node {
			current := ""
			if r.Current {
				current = "Current device"
			}
			return place(ctx, r.Browser, r.Agent, current)
		}},
		{ID: "since", Title: kit.Lit("Trusted since"), NoWrap: true, Value: func(r DeviceOut) string { return fmtShortTime(r.CreatedAt) }},
		{ID: "used", Title: kit.Lit("Last used"), NoWrap: true, Value: func(r DeviceOut) string { return fmtShortTime(r.LastUsedAt) }},
		{ID: "expires", Title: kit.Lit("Expires"), NoWrap: true, Value: func(r DeviceOut) string { return fmtShortTime(r.ExpiresAt) }},
		{ID: "actions", Title: kit.Lit("Actions"), Align: widgets.AlignEnd, Cell: func(ctx context.Context, r DeviceOut) h.Node {
			text := r.Browser + " is signed out at once, and its next sign-in takes a code."
			if r.Current {
				text = "You stay signed in here for up to 24 hours. The next sign-in takes a code."
			}
			return small(ctx, "Revoke", "Revoke "+r.Browser+", trusted since "+fmtShortTime(r.CreatedAt), "trash", func() {
				first(ask{"Revoke this device?", text, "Revoke device", func(ctx context.Context) error {
					_, err := AdminRevokeDevice.Call(ctx, r.ID)
					return err
				}})
			})
		}},
	}
	sessionCols := []widgets.Column[SessionOut]{
		{ID: "browser", Title: kit.Lit("Browser / Agent"), RowHeader: true, Cell: func(ctx context.Context, r SessionOut) h.Node {
			current := ""
			if r.Current {
				current = "Current session"
			}
			return place(ctx, r.Browser, r.Agent, current)
		}},
		{ID: "in", Title: kit.Lit("Signed in"), NoWrap: true, Value: func(r SessionOut) string { return fmtShortTime(r.CreatedAt) }},
		{ID: "seen", Title: kit.Lit("Last seen"), NoWrap: true, Value: func(r SessionOut) string { return fmtShortTime(r.SeenAt) }},
		{ID: "actions", Title: kit.Lit("Actions"), Align: widgets.AlignEnd, Cell: func(ctx context.Context, r SessionOut) h.Node {
			if r.Current {
				return small(ctx, "Sign out", "Sign out of this session", "logout", func() { ownerSignOut(ctx, rc) })
			}
			return small(ctx, "Sign out", "Sign out "+r.Browser+", signed in "+fmtShortTime(r.CreatedAt), "logout", func() {
				first(ask{"Sign this browser out?", r.Browser + " loses access at once. If it is a trusted device it can sign in again with the password, until you revoke it.", "Sign out", func(ctx context.Context) error {
					_, err := AdminEndSession.Call(ctx, r.ID)
					return err
				}})
			})
		}},
	}

	return func(ctx context.Context) h.Node {
		return h.Div(wsPlaces.Sheet(),
			h.Div(wsSection.Sheet(), h.Data("ec", "devices"),
				h.Div(wsSectionHead.Sheet(),
					h.H2(wsSectionTitle.Sheet(), h.T("Trusted devices")),
					h.If(func(t *rx.Track) bool { return len(devices.Get(t)) > 0 }, func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Revoke all trusted devices"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
							first(ask{"Revoke all trusted devices?", "Every one is signed out at once, and its next sign-in takes a code. This browser stays signed in, for up to 24 hours.", "Revoke all", func(ctx context.Context) error {
								_, err := AdminRevokeDevices.Call(ctx, struct{}{})
								return err
							}})
						}})
					}),
				),
				tableOrNote(ctx, devices, "No trusted devices. Every sign-in takes a code.", widgets.TableOpts[DeviceOut]{
					Title: kit.Lit("Trusted devices"), Columns: deviceCols, Striped: true, Stack: true,
					Key: func(r DeviceOut) string { return strconv.FormatInt(r.ID, 10) },
				}),
			),
			h.Div(wsSection.Sheet(), h.Data("ec", "sessions"),
				h.Div(wsSectionHead.Sheet(),
					h.H2(wsSectionTitle.Sheet(), h.T("Active sessions")),
					h.If(func(t *rx.Track) bool { return len(sessions.Get(t)) > 1 }, func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign out other devices"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
							first(ask{"Sign out other devices?", "Every session but this one ends at once. Trusted devices can sign in again with the password, until you revoke them.", "Sign out others", func(ctx context.Context) error {
								_, err := AdminEndSessions.Call(ctx, struct{}{})
								return err
							}})
						}})
					}),
				),
				tableOrNote(ctx, sessions, "No active sessions.", widgets.TableOpts[SessionOut]{
					Title: kit.Lit("Active sessions"), Columns: sessionCols, Striped: true, Stack: true,
					Key: func(r SessionOut) string { return r.ID },
				}),
			),
			widgets.Dialog(ctx, widgets.DialogOpts{
				SurfaceOpts: widgets.SurfaceOpts{
					Open:  open,
					Title: kit.Fn(func(t *rx.Track) string { return asked.Get(t).title }),
					Text:  kit.Fn(func(t *rx.Track) string { return asked.Get(t).text }),
					Width: widgets.WidthSm, Dismissible: true,
					Body: func(ctx context.Context) h.Node { return problem(failed) },
					Actions: []widgets.Action{
						{ID: "cancel", Label: kit.Lit("Cancel"), Variant: kit.Secondary, OnClick: func() { open.Set(false) }},
						{ID: "confirm", Label: kit.Fn(func(t *rx.Track) string { return asked.Get(t).yes }), Variant: kit.Danger, Busy: busy.Get, Keep: true, OnClick: confirm},
					},
				},
				Alert: true,
			}),
		)
	}
}
