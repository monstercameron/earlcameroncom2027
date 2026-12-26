package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// The Workspace has one header, the same on every page:
//
//	Earl Cameron | ← Section / Page     Hub Chat Notebook …     actions  Jump  theme  sign out
//
// The switcher sits in the middle column, so no title or action moves it: each
// section is always in the same place. What the left column says is where one
// is, and its arrow goes one step up. Below 64rem the switcher, theme and sign
// out move into a drawer behind the menu button.

// wsDest is one section of the Workspace.
type wsDest struct {
	Key      string
	Label    string
	Href     string
	Icon     glyph.Name
	Keywords string
	Bottom   bool // also in the bar at the bottom of phones, which holds five
}

var workspaceDests = []wsDest{
	{Key: "hub", Label: "Hub", Href: "/hub", Icon: "home", Keywords: "overview dashboard home workspace", Bottom: true},
	{Key: "chat", Label: "Chat", Href: "/chat", Icon: "chat", Keywords: "glimmer assistant ai messages", Bottom: true},
	{Key: "notebook", Label: "Notebook", Href: "/chat?view=notebook", Icon: "file", Keywords: "planner notes journal trips people"},
	{Key: "jobs", Label: "Jobs", Href: "/jobs", Icon: "briefcase", Keywords: "job search pipeline triage resume applications", Bottom: true},
	// The section is the room's controls, which are in the Workspace; the lobby
	// guests see is one press further.
	{Key: "watch", Label: "Watch", Href: "/watch/admin", Icon: "play", Keywords: "screening room admin lock rooms moderation video", Bottom: true},
	{Key: "editor", Label: "Editor", Href: "/admin/posts", Icon: "edit", Keywords: "blog posts drafts publish writing", Bottom: true},
	{Key: "security", Label: "Security", Href: "/admin/security", Icon: "lock", Keywords: "api tokens mcp sign ins password"},
}

func wsDestOf(key string) wsDest {
	for _, d := range workspaceDests {
		if d.Key == key {
			return d
		}
	}
	return workspaceDests[0]
}

func wsAccentGlyph(key string, icon glyph.Name) slot {
	return func(ctx context.Context) h.Node {
		return h.Span(wsNavGlyph.Sheet(), h.Data("ws-accent", key), h.Attr("aria-hidden", "true"), cue(icon)(ctx))
	}
}

// wsHeaderOpts is what differs between the pages.
type wsHeaderOpts struct {
	Active  rx.Getter[string] // the key of the section on screen
	Trail   slot              // where one is, beside the wordmark
	Actions slot              // the page's own controls; may be nil
	// Go takes over a press on a section, for a page that can get there without
	// losing its state. False leaves it to the router.
	Go      func(key string) bool
	Mode    *widgets.ModeToggle
	Theme   rx.Getter[string]
	Palette *rx.Signal[bool]
}

// workspaceHeader is the header, and the drawer and palette it opens. The
// latter go before it, out of the page's flow.
func workspaceHeader(ctx context.Context, rc *router.Context, o wsHeaderOpts) (overlays, header h.Node) {
	drawer := rx.New(false)
	overlays = h.Div(wsOverlays.Sheet(), workspacePalette(ctx, rc, o), widgets.Drawer(ctx, widgets.DrawerOpts{
		Edge: widgets.EdgeStart,
		SurfaceOpts: widgets.SurfaceOpts{
			Open: drawer, Title: kit.Lit("Workspace"), Dismissible: true, Common: kit.Common{Mode: o.Theme},
			Body: func(ctx context.Context) h.Node {
				done := func() { drawer.Set(false) }
				return h.Div(wsMenu.Sheet(), h.Data("ec", "ws-menu"),
					h.Nav(append([]h.Item{wsMenuNav.Sheet(), h.Attr("aria-label", "Workspace sections")}, wsLinks(ctx, rc, o, done)...)...),
					h.Div(wsMenuFoot.Sheet(),
						router.Link("/", wsMenuLink.Sheet(), cue("arrow-left")(ctx), h.Span(h.T("Public site"))),
						h.Div(wsMenuRow.Sheet(),
							kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign out"), Leading: cue("logout"), Variant: kit.Secondary, OnClick: func() { ownerSignOut(ctx, rc) }}),
							o.Mode.Node(ctx),
						),
					),
				)
			},
		},
	}))

	actions := h.None()
	if o.Actions != nil {
		actions = h.Div(wsActions.Sheet(), h.Data("ec", "ws-actions"), o.Actions(ctx))
	}
	header = h.Header(wsBar.Sheet(), h.Data("ec", "ws-header"),
		h.Div(wsBarStart.Sheet(),
			h.Span(wsNarrow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open the Workspace menu"), IconOnly: true, Leading: cue("menu"), Variant: kit.Ghost,
				Common: kit.Common{Size: kit.SizeSm}, Expanded: drawer.Get, OnClick: func() { drawer.Set(true) }})),
			router.Link("/", wsBrand.Sheet(), h.Data("ec", "ws-brand"), h.Attr("title", "Go to the public site"), h.T("Earl Cameron")),
			o.Trail(ctx),
		),
		h.Nav(append([]h.Item{wsNav.Sheet(), h.Attr("aria-label", "Workspace"), h.Data("ec", "ws-nav")}, wsLinks(ctx, rc, o, nil)...)...),
		h.Div(wsBarEnd.Sheet(), h.Data("ec", "ws-end"),
			actions,
			// Its name is the word one sees, so that saying it presses it (WCAG
			// 2.5.3); the title adds what it is for.
			h.Span(wsJump.Sheet(), h.Data("ec", "ws-jump"), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Jump"), Leading: cue("search"), Shortcut: "Ctrl+K", Variant: kit.Secondary,
				Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Attr("title", "Jump to a page")}}, OnClick: func() { o.Palette.Set(true) }})),
			h.Span(wsWide.Sheet(), o.Mode.Node(ctx)),
			h.Span(wsWide.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Sign out"), IconOnly: true, Leading: cue("logout"), Variant: kit.Ghost,
				Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Data("ec", "act-signout"), h.Attr("title", "Sign out")}}, OnClick: func() { ownerSignOut(ctx, rc) }})),
		),
	)
	return overlays, header
}

// wsLinks are the sections, for the header and for the drawer. They mark the
// current one themselves: Chat and Notebook are one address but for ?view=.
func wsLinks(ctx context.Context, rc *router.Context, o wsHeaderOpts, done func()) []h.Item {
	out := make([]h.Item, 0, len(workspaceDests))
	for _, d := range workspaceDests {
		out = append(out, h.A(wsLink.Sheet(), h.Data("ws-accent", d.Key), h.Data("ec", "ws-link"), h.Href(d.Href),
			h.BindAttr("aria-current", func(t *rx.Track) string {
				if o.Active(t) == d.Key {
					return "page"
				}
				return ""
			}),
			h.OnClick(func(e h.Event) {
				if !plainClick(e) || rc == nil {
					return
				}
				e.PreventDefault()
				if done != nil {
					done()
				}
				if o.Go == nil || !o.Go(d.Key) {
					goPage(rc, d.Href)
				}
			}),
			cue(d.Icon)(ctx), h.Span(h.Data("label", d.Label), h.T(d.Label))))
	}
	return out
}

// wsTrail says where a page is: its section, and below that the page, with a
// way back. On wide screens a section's own page says nothing here, because
// the switcher already marks it.
func wsTrail(key, page string) slot {
	d := wsDestOf(key)
	return func(ctx context.Context) h.Node {
		if page == "" {
			return h.Span(wsHere.Sheet(), wsNarrow.Sheet(), h.Data("ec", "ws-here"), h.T(d.Label))
		}
		return h.Nav(wsCrumbs.Sheet(), h.Attr("aria-label", "Breadcrumb"), h.Data("ec", "ws-crumbs"),
			h.Span(wsSep.Sheet(), h.Attr("aria-hidden", "true")),
			router.Link(d.Href, wsBack.Sheet(), h.Data("ec", "ws-back"), h.Data("ws-accent", key), cue("arrow-left")(ctx), h.Span(h.Span(ds.SrOnly, h.T("Back to ")), h.T(d.Label))),
			h.Span(wsSlash.Sheet(), h.Attr("aria-hidden", "true"), h.T("/")),
			h.Span(wsHere.Sheet(), h.Data("ec", "ws-here"), h.Attr("aria-current", "page"), h.Attr("title", page), h.T(page)),
		)
	}
}

// goPage goes to another page from a press. Navigate waits for the page's data,
// and a wait inside the browser's own event call never ends: the tab hangs. A
// goroutine of its own lets the call return, as router.Link does (Werks #291).
func goPage(rc *router.Context, href string) { go rc.Navigate(href) }

// ownerSignOut ends the session and goes to the sign-in page.
func ownerSignOut(ctx context.Context, rc *router.Context) {
	app.Go(ctx, func(ctx context.Context) {
		_, _ = AdminSignOut.Call(ctx, struct{}{})
		forgetOwner()
		forgetLocal(draftKey)
		forgetLocal(notesKey)
		if rc != nil {
			rc.Navigate("/admin/login", router.WithReplace())
		}
	})
}

func workspaceBottomItems() []widgets.BottomBarItem {
	var out []widgets.BottomBarItem
	for _, d := range workspaceDests {
		if d.Bottom {
			out = append(out, widgets.BottomBarItem{ID: d.Key, Label: kit.Lit(d.Label), Href: d.Href, Leading: wsAccentGlyph(d.Key, d.Icon)})
		}
	}
	return out
}

func workspaceCommands(ctx context.Context, rc *router.Context) []widgets.Command {
	goTo := func(href string) func() {
		return func() {
			if rc != nil {
				goPage(rc, href)
			}
		}
	}
	var cmds []widgets.Command
	add := func(group, id, label, words string, icon slot, run func()) {
		cmds = append(cmds, widgets.Command{ID: id, Label: kit.Lit(label), Group: kit.Lit(group), Keywords: words, Leading: icon, OnRun: run})
	}
	for _, d := range workspaceDests {
		add("Workspace", d.Key, d.Label, d.Keywords, wsAccentGlyph(d.Key, d.Icon), goTo(d.Href))
	}
	for _, tab := range jobsSubTabs[1:] { // the first is the section itself
		add("Jobs", "jobs-"+tab.Key, "Jobs: "+tab.Label, "job search", wsAccentGlyph("jobs", tab.Icon), goTo(tab.Href))
	}
	add("Actions", "new-post", "New post", "write draft create article blog", wsAccentGlyph("editor", "plus"), goTo("/admin/posts/new"))
	add("Actions", "watch-lobby", "Open the Watch lobby", "screening room party join room", wsAccentGlyph("watch", "play"), func() { loadPage("/watch") })
	add("Actions", "public-site", "Go to the public site", "earl cameron home portfolio", cue("arrow-left"), goTo("/"))
	add("Actions", "sign-out", "Sign out", "logout exit session", cue("logout"), func() { ownerSignOut(ctx, rc) })
	return cmds
}

// workspacePalette is the Ctrl+K list of every place in the Workspace.
func workspacePalette(ctx context.Context, rc *router.Context, o wsHeaderOpts) h.Node {
	return widgets.CommandPalette(ctx, widgets.CommandOpts{
		Common:        kit.Common{Mode: o.Theme},
		Open:          o.Palette,
		ListHeight:    widgets.PopupHeightTall,
		Hotkey:        "Control+k",
		GroupHeadings: true,
		Placeholder:   kit.Lit("Jump to a page or action"),
		Empty:         kit.Lit("Nothing matches. Try a section name, such as Jobs."),
		Commands:      workspaceCommands(ctx, rc),
	})
}
