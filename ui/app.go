// Package ui is the earlcameron.com application: routes, pages and theme.
package ui

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// NewApp is the whole site in one application: development and tests.
//
// In production the client is three bundles, so visitors don't download the
// workspace or Screening Room: cmd/client is NewPublicApp, cmd/private is
// NewPrivateApp, and cmd/watch is NewWatchApp (cmd/server).
func NewApp() *app.App {
	return newApp("all", true, publicRoutes, privateRoutes, watchRoutes)
}

// NewPublicApp is everything visitors see.
func NewPublicApp() *app.App { return newApp("public", false, publicRoutes) }

// NewPrivateApp is the unified owner workspace (hub, editor, chat, jobs, watch
// admin). Links from it to other bundles load them afresh.
func NewPrivateApp() *app.App { return newApp("private", true, privateRoutes) }

// NewWatchApp is the lightweight Screening Room bundle (/watch and /watch/*,
// excluding /watch/admin).
func NewWatchApp() *app.App { return newApp("watch", false, watchRoutes) }

func publicRoutes(mux *router.Mux) {
	// Each page is served once per language; the URL alone sets the language.
	pages := map[string]func(context.Context, any) h.Node{"/": HomePage, "/encores": EncoresPage, "/services": ServicesPage}
	for _, l := range langs {
		for p, fn := range pages {
			handle := func(ctx context.Context, _ *router.Context) h.Node { return fn(withLang(ctx, l), nil) }
			if lp := localPath(l, p); lp == "/" {
				mux.HandleIndex(handle)
			} else {
				mux.Handle(lp, handle)
			}
		}
	}
	blogRoutes(mux)
}

func privateRoutes(mux *router.Mux) {
	adminRoutes(mux)
	chatRoutes(mux)
	workspaceRoutes(mux)
	jobsRoutes(mux)
}

// PrivatePath reports the paths NewPrivateApp serves.
func PrivatePath(p string) bool {
	for _, prefix := range []string{"/hub", "/admin", "/chat", "/jobs", "/watch/admin"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// WatchPath reports the paths NewWatchApp serves (/watch, /watch/*, /es/watch,
// /es/watch/*, excluding /watch/admin which belongs to PrivatePath).
func WatchPath(p string) bool {
	if PrivatePath(p) {
		return false
	}
	return p == "/watch" || strings.HasPrefix(p, "/watch/") || p == "/es/watch" || strings.HasPrefix(p, "/es/watch/")
}

func bundleOf(p string) string {
	switch {
	case PrivatePath(p):
		return "private"
	case WatchPath(p):
		return "watch"
	default:
		return "public"
	}
}

func newApp(kind string, private bool, routes ...func(*router.Mux)) *app.App {
	// Client navigations cross-fade (pageIn/pageOut in style.go), and focus
	// moves to the new page's main with its title announced (the live
	// region in page). Links keep the colour mode the address carries.
	mux := router.New(router.WithViewTransition(), router.WithA11yFocus(), router.StickyQuery(modeParam))
	for _, add := range routes {
		add(mux)
	}
	mux.ErrorPage(ErrorPage)
	mux.NotFound(func(ctx context.Context, rc *router.Context) h.Node {
		p := rc.Path(rx.Untracked())
		if kind != "all" && kind != bundleOf(p) && leaveFor(p) {
			return h.None() // another bundle's page: the browser is loading it
		}
		l, _ := splitLang(p)
		return NotFoundPage(withLang(ctx, l), p)
	})
	return app.New(mux,
		app.WithGlobalCSS(globalCSS(private, kind == "watch" || kind == "all" || private)...),
		// The URL alone sets the language.
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: langs, Bundle: bundle(), NoCookie: true, NoAcceptLanguage: true}),
		// Its JSON codec also reads the loader results that come down in the
		// page, so hydration doesn't fetch them again.
		app.WithRPC(API),
	)
}

// bundle merges, for each language, the strings of the three component
// packages and the site's own.
func bundle() *i18n.Bundle {
	b := i18n.NewBundle("en")
	for _, l := range langs {
		msgs := map[string]string{}
		for _, m := range []map[string]string{kit.Catalog(l), widgets.Catalog(l), charts.Catalog(l), messages[l]} {
			for k, v := range m {
				msgs[k] = v
			}
		}
		b.AddCatalog(l, i18n.Catalog{Messages: msgs, Plurals: kit.Plurals(l)})
	}
	return b
}
