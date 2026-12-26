package ui

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func workspaceRoutes(mux *router.Mux) {
	mux.Handle("/hub", router.Loaded(loadHubSummary, HubPage))
	mux.Handle("/admin/security", router.Loaded(loadSecurityData, AdminSecurityPage))
	mux.Handle("/watch/admin", router.Loaded(loadWatchAdmin, WatchAdminPage))
}

// wsPage describes one Workspace page to workspaceShell.
type wsPage struct {
	Key     string // its section, a key of workspaceDests
	Title   string // the document's title
	Crumb   string // its name in the breadcrumb; "" for the section's own page
	Actions slot   // its controls in the header; may be nil
}

// workspaceShell is the frame of every Workspace page but Chat and Notebook,
// which fill the window (ChatPage). Both have the same header.
func workspaceShell(ctx context.Context, p wsPage, body slot) h.Node {
	i18n.SyncDocumentLang(ctx)
	mode, theme := newMode(ctx)
	rc := router.From(ctx)
	m := pageMeta{Path: "/hub", Title: p.Title + ", workspace", Extra: []h.Item{head.Robots("noindex, nofollow")}}
	overlays, header := workspaceHeader(ctx, rc, wsHeaderOpts{
		Active: rx.Const(p.Key), Trail: wsTrail(p.Key, p.Crumb), Actions: p.Actions, Mode: mode, Theme: theme, Palette: rx.New(false),
	})
	return h.Div(
		shellStyle.Sheet(), wsFrame.Sheet(),
		h.BindAttr("data-theme", theme),
		h.Data("ec", "workspace"),
		h.Group(m.items(ctx)...),
		head.Preload("/fonts/italiana-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		head.Preload("/fonts/eb-garamond-latin-400-normal.woff2", "font", head.WithPreloadType("font/woff2"), head.WithCrossOrigin("anonymous")),
		h.Div(bootBar.Sheet(), h.Attr("data-ec", "boot"), h.Attr("aria-hidden", "true"), h.Div(bootFill.Sheet())),
		h.A(skipLink.Sheet(), h.Href("#main"), h.T(t(ctx, "skip"))),
		h.Div(ds.SrOnly, h.Attr("data-fw-a11y-live", "polite"), h.Attr("aria-live", "polite"), h.Attr("aria-atomic", "true")),
		overlays,
		header,
		h.Main(h.ID("main"), h.TabIndex(-1), mainFocus.Sheet(), wsMain.Sheet(), body(ctx)),
		widgets.BottomBar(ctx, widgets.BottomBarOpts{Label: kit.Lit("Main sections"), Items: workspaceBottomItems()}),
	)
}

// wsHeader is a page's heading. Its section is already in the bar above.
func wsHeader(ctx context.Context, id, title, lead string, actions ...slot) h.Node {
	right := h.None()
	if len(actions) > 0 {
		right = row(ctx, actions...)
	}
	return h.Header(wsHead.Sheet(),
		h.Div(wsTitleGroup.Sheet(),
			h.H1(wsTitle.Sheet(), h.ID(id), h.T(title)),
			h.P(wsLead.Sheet(), h.T(lead)),
		),
		right,
	)
}

func loadHubSummary(ctx context.Context, _ *router.Context) (HubSummaryOut, error) {
	return HubSummary.Call(ctx, struct{}{})
}

func wsMetricItem(num int, label string) h.Node {
	return h.Div(wsMetric.Sheet(),
		h.Span(wsMetricNum.Sheet(), h.T(strconv.Itoa(num))),
		h.Span(wsMetricLbl.Sheet(), h.T(label)),
	)
}

// HubPage is the unified owner workspace dashboard at /hub.
func HubPage(ctx context.Context, _ *router.Context, data rx.Read[HubSummaryOut]) h.Node {
	s := data.Peek()
	chatStatus := "Not configured"
	chatTone := widgets.ToneWarning
	if s.ChatConfigured {
		chatStatus = "Ready"
		chatTone = widgets.ToneSuccess
		if s.ChatModel != "" {
			chatStatus = s.ChatModel
		}
	}

	lockLabel, lockTone := "Open to guests", widgets.ToneSuccess
	if s.WatchLocked {
		lockLabel, lockTone = "Locked", widgets.ToneWarning
	}
	badge := func(label string, tone widgets.Tone) slot {
		return func(ctx context.Context) h.Node {
			return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(label), Tone: tone, Dot: true, Common: kit.Common{Size: kit.SizeSm}})
		}
	}
	metric := func(n int, label string) slot {
		return func(context.Context) h.Node { return wsMetricItem(n, label) }
	}
	tile := func(ctx context.Context, accent, title, text string, figures []slot, actions ...widgets.Action) h.Node {
		return h.Div(h.Data("ec", "ws-tile"), h.Data("ws-accent", accent), widgets.Card(ctx, widgets.CardOpts{
			Title:        kit.Lit(title),
			HeadingLevel: 2,
			Text:         kit.Lit(text),
			Body: func(ctx context.Context) h.Node {
				items := []h.Item{wsMetricRow.Sheet()}
				for _, f := range figures {
					items = append(items, f(ctx))
				}
				return h.Div(items...)
			},
			Actions: actions,
		}))
	}

	return workspaceShell(ctx, wsPage{Key: "hub", Title: "Hub"}, func(ctx context.Context) h.Node {
		return h.Section(wsStack.Sheet(), h.Attr("aria-labelledby", "hub-title"),
			wsHeader(ctx, "hub-title", "Hub", "What needs you today, across everything private."),
			h.Div(wsTiles.Sheet(),
				tile(ctx, "jobs", "Jobs", "Triage new leads, move applications along and tailor résumés.",
					[]slot{metric(s.JobsTotal, "Leads"), metric(s.JobsActive, "Active"), metric(s.JobsOverdue, "Overdue"), metric(s.JobsInterviews, "Interviews")},
					widgets.Action{ID: "jobs", Label: kit.Lit("Open board"), Href: "/jobs", Leading: cue("briefcase")},
					widgets.Action{ID: "triage", Label: kit.Lit("Triage leads"), Href: "/jobs/triage", Variant: kit.Secondary, Leading: cue("check-circle")}),
				tile(ctx, "chat", "Chat", "Talk to Glimmer, work on canvases and keep your notebook.",
					[]slot{metric(s.ActiveChats, "Active chats"), badge(chatStatus, chatTone)},
					widgets.Action{ID: "chat", Label: kit.Lit("New chat"), Href: "/chat", Leading: cue("chat")},
					widgets.Action{ID: "notebook", Label: kit.Lit("Open notebook"), Href: "/chat?view=notebook", Variant: kit.Secondary, Leading: cue("file")}),
				tile(ctx, "editor", "Editor", "Write, schedule and publish posts for the blog.",
					[]slot{metric(s.Published, "Published"), metric(s.Draft, "Drafts"), metric(s.Scheduled, "Scheduled")},
					widgets.Action{ID: "new-post", Label: kit.Lit("New post"), Href: "/admin/posts/new", Leading: cue("plus")},
					widgets.Action{ID: "editor", Label: kit.Lit("All posts"), Href: "/admin/posts", Variant: kit.Secondary, Leading: cue("edit")}),
				tile(ctx, "watch", "Watch", "Host the Screening Room: rooms, guests and videos.",
					[]slot{metric(s.WatchRooms, "Rooms"), metric(s.WatchViewers, "Viewers"), metric(s.WatchMedia, "Videos"), badge(lockLabel, lockTone)},
					widgets.Action{ID: "watch-lobby", Label: kit.Lit("Open lobby"), Href: "/watch", Leading: cue("play")},
					widgets.Action{ID: "watch-admin", Label: kit.Lit("Manage rooms"), Href: "/watch/admin", Variant: kit.Secondary, Leading: cue("sliders")}),
			),
		)
	})
}

type securityData struct {
	Tokens   []APITokenInfo `json:"tokens"`
	SignIns  []SignInOut    `json:"signIns"`
	Devices  []DeviceOut    `json:"devices"`
	Sessions []SessionOut   `json:"sessions"`
}

func loadSecurityData(ctx context.Context, _ *router.Context) (securityData, error) {
	tokens, err := AdminTokens.Call(ctx, struct{}{})
	if err != nil {
		return securityData{}, err
	}
	signIns, err := AdminSignIns.Call(ctx, struct{}{})
	if err != nil {
		return securityData{}, err
	}
	devices, err := AdminDevices.Call(ctx, struct{}{})
	if err != nil {
		return securityData{}, err
	}
	sessions, err := AdminSessions.Call(ctx, struct{}{})
	if err != nil {
		return securityData{}, err
	}
	return securityData{Tokens: tokens, SignIns: signIns, Devices: devices, Sessions: sessions}, nil
}

func fmtShortTime(iso string) string {
	if iso == "" {
		return "Never"
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// AdminSecurityPage shows the security policy, the trusted devices and the
// sessions, manages scoped owner API tokens and displays recent sign-in attempts.
func AdminSecurityPage(ctx context.Context, _ *router.Context, data rx.Read[securityData]) h.Node {
	d := data.Peek()
	tokens := rx.NewEqual(d.Tokens, func(a, b []APITokenInfo) bool { return false })
	signIns := rx.NewEqual(d.SignIns, func(a, b []SignInOut) bool { return false })

	name := rx.New("")
	scopes := kit.NewList("jobs:mcp")
	ttlStr := rx.New("0")
	password := rx.New("")
	busy := rx.New(false)
	formErr := rx.New("")
	fieldErrs := rx.NewEqual(map[string]string{}, func(a, b map[string]string) bool { return false })

	mintedToken := rx.New("")
	mintedName := rx.New("")
	copied := rx.New(false)

	revokeOpen := rx.New(false)
	revokeTargetID := rx.New(int64(0))
	revokeTargetName := rx.New("")
	revokeBusy := rx.New(false)
	revokeErr := rx.New("")

	refreshTokens := func(ctx context.Context) {
		if list, err := AdminTokens.Call(ctx, struct{}{}); err == nil {
			tokens.Set(list)
		}
	}

	submitCreate := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		formErr.Set("")
		fieldErrs.Set(map[string]string{})
		copied.Set(false)
		ttlDays, _ := strconv.Atoi(ttlStr.Peek())
		app.Go(ctx, func(ctx context.Context) {
			out, err := AdminCreateToken.Call(ctx, CreateTokenIn{
				Name:     name.Peek(),
				Scopes:   scopes.Peek(),
				TTLDays:  ttlDays,
				Password: password.Peek(),
			})
			busy.Set(false)
			password.Set("")
			if err != nil {
				formErr.Set(messageOf(err))
				fieldErrs.Set(fieldsOf(err))
				return
			}
			mintedToken.Set(out.Token)
			mintedName.Set(out.Info.Name)
			name.Set("")
			refreshTokens(ctx)
		})
	}

	confirmRevoke := func() {
		targetID := revokeTargetID.Peek()
		if revokeBusy.Peek() || targetID == 0 {
			return
		}
		revokeBusy.Set(true)
		revokeErr.Set("")
		app.Go(ctx, func(ctx context.Context) {
			_, err := AdminRevokeToken.Call(ctx, targetID)
			revokeBusy.Set(false)
			if err != nil {
				revokeErr.Set(messageOf(err))
				return
			}
			revokeOpen.Set(false)
			revokeTargetID.Set(0)
			revokeTargetName.Set("")
			refreshTokens(ctx)
		})
	}

	fieldErr := func(key string) (rx.Getter[bool], kit.Text) {
		return func(t *rx.Track) bool { return fieldErrs.Get(t)[key] != "" },
			kit.Fn(func(t *rx.Track) string { return fieldErrs.Get(t)[key] })
	}
	nameBad, nameErr := fieldErr("name")
	scopeBad, scopeErr := fieldErr("scopes")
	pwBad, pwErr := fieldErr("password")

	tokenCols := []widgets.Column[APITokenInfo]{
		{ID: "name", Title: kit.Lit("Name"), RowHeader: true, Value: func(r APITokenInfo) string { return r.Name }},
		{ID: "prefix", Title: kit.Lit("Prefix"), NoWrap: true, Cell: func(ctx context.Context, r APITokenInfo) h.Node {
			return h.Code(wsMono.Sheet(), h.T(r.Prefix+"…"))
		}},
		{ID: "scopes", Title: kit.Lit("Scopes"), Cell: func(ctx context.Context, r APITokenInfo) h.Node {
			items := []h.Item{wsScopeList.Sheet()}
			for _, sc := range r.Scopes {
				items = append(items, widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit(sc), Tone: widgets.ToneInfo, Square: true, Common: kit.Common{Size: kit.SizeSm}}))
			}
			return h.Div(items...)
		}},
		{ID: "created", Title: kit.Lit("Created"), NoWrap: true, Value: func(r APITokenInfo) string { return fmtShortTime(r.CreatedAt) }},
		{ID: "lastUsed", Title: kit.Lit("Last used"), NoWrap: true, Value: func(r APITokenInfo) string { return fmtShortTime(r.LastUsedAt) }},
		{ID: "expires", Title: kit.Lit("Expires"), NoWrap: true, Value: func(r APITokenInfo) string {
			if r.ExpiresAt == "" {
				return "Never"
			}
			return fmtShortTime(r.ExpiresAt)
		}},
		{ID: "actions", Title: kit.Lit("Actions"), Align: widgets.AlignEnd, Cell: func(ctx context.Context, r APITokenInfo) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Label:   kit.Lit("Revoke"),
				Leading: cue("trash"),
				Variant: kit.Ghost,
				Common:  kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Revoke " + r.Name)},
				OnClick: func() {
					revokeErr.Set("")
					revokeTargetID.Set(r.ID)
					revokeTargetName.Set(r.Name)
					revokeOpen.Set(true)
				},
			})
		}},
	}

	signInCols := []widgets.Column[SignInOut]{
		{ID: "at", Title: kit.Lit("Time"), NoWrap: true, Value: func(r SignInOut) string { return fmtShortTime(r.At) }},
		{ID: "status", Title: kit.Lit("Status"), Cell: func(ctx context.Context, r SignInOut) h.Node {
			if r.OK {
				return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Signed in"), Tone: widgets.ToneSuccess, Dot: true, Common: kit.Common{Size: kit.SizeSm}})
			}
			return widgets.Badge(ctx, widgets.BadgeOpts{Label: kit.Lit("Failed"), Tone: widgets.ToneDanger, Dot: true, Common: kit.Common{Size: kit.SizeSm}})
		}},
		{ID: "agent", Title: kit.Lit("Browser / Agent"), Cell: func(ctx context.Context, r SignInOut) h.Node {
			ag := r.Agent
			if ag == "" {
				ag = "—"
			}
			return h.Span(wsAgentCell.Sheet(), h.T(ag))
		}},
	}

	access := newSignedInPlaces(ctx, d.Devices, d.Sessions)
	return workspaceShell(ctx, wsPage{Key: "security", Title: "Security & Tokens"}, func(ctx context.Context) h.Node {
		return h.Section(wsStack.Sheet(), h.Attr("aria-labelledby", "security-title"),
			wsHeader(ctx, "security-title", "Security & Tokens",
				"See where you are signed in, revoke what you don't recognise, and mint bearer tokens for MCP and CLI uploaders."),

			h.If(func(t *rx.Track) bool { return mintedToken.Get(t) != "" }, func(ctx context.Context) h.Node {
				return h.Div(wsTokenReveal.Sheet(), h.Attr("role", "status"),
					widgets.Alert(ctx, widgets.AlertOpts{
						Tone:  widgets.ToneWarning,
						Title: kit.Fn(func(t *rx.Track) string { return "Token created: " + mintedName.Get(t) }),
						Text:  kit.Lit("Copy this token now — only its SHA-256 hash is stored, so it won't be shown again."),
					}),
					h.Div(wsTokenCodeRow.Sheet(),
						h.Code(wsTokenCode.Sheet(), h.Text(mintedToken.Get)),
						kit.Button(ctx, kit.ButtonOpts{
							Label: kit.Fn(func(t *rx.Track) string {
								if copied.Get(t) {
									return "Copied"
								}
								return "Copy token"
							}),
							Leading: cue("copy"),
							Common:  kit.Common{Size: kit.SizeMd},
							OnClick: func() {
								ds.Copy(mintedToken.Peek(), func(ok bool) {
									if ok {
										copied.Set(true)
									}
								})
							},
						}),
						kit.Button(ctx, kit.ButtonOpts{
							Label:   kit.Lit("Dismiss"),
							Variant: kit.Ghost,
							Common:  kit.Common{Size: kit.SizeMd},
							OnClick: func() {
								mintedToken.Set("")
								mintedName.Set("")
								copied.Set(false)
							},
						}),
					),
				)
			}),

			securityPolicy(ctx),
			access(ctx),

			widgets.Card(ctx, widgets.CardOpts{
				Eyebrow:      kit.Lit("New credential"),
				Title:        kit.Lit("Mint API token"),
				HeadingLevel: 2,
				Text:         kit.Lit("Confirm your current password to create a new scoped bearer token."),
				Body: func(ctx context.Context) h.Node {
					return h.Form(wsFormGrid.Sheet(), h.FormSubmit(busy.Get, submitCreate), accountName(),
						h.Div(wsFormRow.Sheet(),
							kit.TextField(ctx, kit.TextFieldOpts{
								Label:       kit.Lit("Token name"),
								Name:        "token_name",
								Placeholder: kit.Lit("e.g. Claude Code MCP"),
								Required:    true,
								MaxLength:   120,
								Value:       name,
								Invalid:     nameBad,
								Error:       nameErr,
							}),
							kit.Select(ctx, kit.SelectOpts{
								Label: kit.Lit("Expiration"),
								Value: ttlStr,
								Options: []kit.Option{
									{Value: "0", Label: kit.Lit("Never")},
									{Value: "30", Label: kit.Lit("30 days")},
									{Value: "90", Label: kit.Lit("90 days")},
									{Value: "365", Label: kit.Lit("1 year")},
								},
							}),
						),
						kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{
							Legend:   kit.Lit("Allowed scopes"),
							Name:     "scopes",
							Values:   scopes,
							Layout:   kit.RadioInline,
							Required: true,
							Min:      1,
							Invalid:  scopeBad,
							Error:    scopeErr,
							Options: []kit.Option{
								{Value: "jobs:mcp", Label: kit.Lit("jobs:mcp")},
								{Value: "watch:upload", Label: kit.Lit("watch:upload")},
							},
						}),
						kit.TextField(ctx, kit.TextFieldOpts{
							Label:        kit.Lit("Confirm current password"),
							Name:         "password",
							Kind:         kit.KindPassword,
							Revealable:   true,
							Required:     true,
							Autocomplete: "current-password",
							Value:        password,
							Invalid:      pwBad,
							Error:        pwErr,
						}),
						problem(formErr),
						h.Div(wsQuickActions.Sheet(),
							kit.Button(ctx, kit.ButtonOpts{
								Label:     kit.Lit("Mint token"),
								Type:      kit.TypeSubmit,
								Leading:   cue("plus"),
								Busy:      busy.Get,
								BusyLabel: kit.Lit("Minting…"),
								Common:    kit.Common{Attrs: []h.Item{ctaInk.Sheet()}},
							}),
						),
					)
				},
			}),

			h.Div(wsSection.Sheet(),
				h.H2(wsSectionTitle.Sheet(), h.T("Active API tokens")),
				tableOrNote(ctx, tokens, "No API tokens minted yet.", widgets.TableOpts[APITokenInfo]{
					Title:   kit.Lit("Active API tokens"),
					Columns: tokenCols,
					Key:     func(r APITokenInfo) string { return strconv.FormatInt(r.ID, 10) },
					Striped: true,
					Stack:   true,
				}),
			),

			h.Div(wsSection.Sheet(),
				h.H2(wsSectionTitle.Sheet(), h.T("Recent sign-in attempts")),
				tableOrNote(ctx, signIns, "No sign-in attempts recorded yet.", widgets.TableOpts[SignInOut]{
					Title:   kit.Lit("Recent sign-in attempts"),
					Columns: signInCols,
					Key:     func(r SignInOut) string { return strconv.Itoa(r.Row) },
					Striped: true,
					Dense:   true,
					Stack:   true,
				}),
			),

			widgets.Dialog(ctx, widgets.DialogOpts{
				SurfaceOpts: widgets.SurfaceOpts{
					Open:  revokeOpen,
					Title: kit.Lit("Revoke API token?"),
					Text: kit.Fn(func(t *rx.Track) string {
						return "Any client using \"" + revokeTargetName.Get(t) + "\" will lose access immediately."
					}),
					Width:       widgets.WidthSm,
					Dismissible: true,
					Body: func(ctx context.Context) h.Node {
						return problem(revokeErr)
					},
					Actions: []widgets.Action{
						{ID: "cancel", Label: kit.Lit("Cancel"), Variant: kit.Secondary, OnClick: func() { revokeOpen.Set(false) }},
						{ID: "confirm", Label: kit.Lit("Revoke token"), Variant: kit.Danger, Busy: revokeBusy.Get, Keep: true, OnClick: confirmRevoke},
					},
				},
				Alert: true,
			}),
		)
	})
}
