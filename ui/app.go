// Package ui is the earlcameron.com application: routes, pages and theme.
package ui

import (
	"context"
	"encoding/json"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// NewApp builds the application used by both the server and the client.
func NewApp() *app.App {
	// Client navigations cross-fade (pageIn/pageOut in style.go), and focus
	// moves to the new page's main with its title announced (the live
	// region in page).
	mux := router.New(router.WithViewTransition(), router.WithA11yFocus())
	// Each page is served once per language; the URL alone sets the language.
	pages := map[string]func(context.Context, any) h.Node{"/": HomePage, "/encores": EncoresPage}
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
	adminRoutes(mux)
	mux.ErrorPage(ErrorPage)
	mux.NotFound(func(ctx context.Context, rc *router.Context) h.Node {
		p := rc.Path(rx.Untracked())
		l, _ := splitLang(p)
		return NotFoundPage(withLang(ctx, l), p)
	})
	return app.New(mux,
		app.WithGlobalCSS(globalCSS()...),
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: langs, Bundle: bundle()}),
		app.WithRPC(API),
		// Loader results come down in the page, so hydration doesn't fetch
		// them again (encoding/json is already in the client for RPC).
		app.WithBootCodec(jsonCodec{}),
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

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)        { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, dst any) error { return json.Unmarshal(data, dst) }
