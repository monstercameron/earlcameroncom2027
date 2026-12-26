package main

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"

	assets "github.com/monstercameron/earlcameroncom2027"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// apps sends each area its own client bundle: public visitors download only
// cmd/client, the owner workspace uses cmd/private, and the Screening Room
// uses cmd/watch. A development build has one bundle for everything.
func apps(opts []app.HandlerOption) http.Handler {
	private := assets.DistPrivate()
	watch := assets.DistWatch()
	pm, _ := fs.Glob(private, "*.wasm")
	wm, _ := fs.Glob(watch, "*.wasm")
	if len(pm) == 0 || len(wm) == 0 {
		return ui.NewApp().Handler(opts...)
	}
	pub := ui.NewPublicApp().Handler(opts...)
	// The private pages go uncompressed: they show text from the address
	// (?q=, ?next=) beside the owner's own, which is what BREACH needs.
	own := ui.NewPrivateApp().Handler(append(append([]app.HandlerOption{}, opts...), app.WithAssets(private), app.WithoutCompression())...)
	wt := ui.NewWatchApp().Handler(append(append([]app.HandlerOption{}, opts...), app.WithAssets(watch))...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if name, ok := strings.CutPrefix(p, "/_fw/assets/"); ok {
			// Names carry a content hash, so a file is in one bundle or the
			// same across bundles.
			clean := path.Clean(name)
			if _, err := fs.Stat(private, clean); err == nil {
				own.ServeHTTP(w, r)
				return
			}
			if _, err := fs.Stat(watch, clean); err == nil {
				wt.ServeHTTP(w, r)
				return
			}
		}
		if ui.PrivatePath(p) {
			own.ServeHTTP(w, r)
			return
		}
		if ui.WatchPath(p) {
			wt.ServeHTTP(w, r)
			return
		}
		pub.ServeHTTP(w, r)
	})
}
