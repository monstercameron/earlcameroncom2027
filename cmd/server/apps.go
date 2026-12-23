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

// apps sends the editor and the chat their own client bundle, so visitors
// never download it. A development build has one bundle for everything.
func apps(opts []app.HandlerOption) http.Handler {
	private := assets.DistPrivate()
	if m, _ := fs.Glob(private, "*.wasm"); len(m) == 0 {
		return ui.NewApp().Handler(opts...)
	}
	pub := ui.NewPublicApp().Handler(opts...)
	// The private pages go uncompressed: they show text from the address
	// (?q=, ?next=) beside the owner's own, which is what BREACH needs.
	own := ui.NewPrivateApp().Handler(append(append([]app.HandlerOption{}, opts...), app.WithAssets(private), app.WithoutCompression())...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if name, ok := strings.CutPrefix(p, "/_fw/assets/"); ok {
			// Names carry a content hash, so a file is in one bundle or the
			// same in both.
			if _, err := fs.Stat(private, path.Clean(name)); err == nil {
				own.ServeHTTP(w, r)
				return
			}
		}
		if ui.PrivatePath(p) {
			own.ServeHTTP(w, r)
			return
		}
		pub.ServeHTTP(w, r)
	})
}
