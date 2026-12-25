package ui

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// sections are the home-page sections the menu links to, in page order.
var sections = []string{"repertoire", "rehearsal", "encores", "biography", "engagements"}

// inSection marks a menu link as current while its section is being read.
func inSection(id string) rx.Getter[bool] {
	return func(t *rx.Track) bool { return currentSection(t) == id }
}

// onEncores marks Side projects as current on the Encores page and while the
// home page's Encores section is being read.
func onEncores(ctx context.Context) rx.Getter[bool] {
	rc := router.From(ctx)
	return func(t *rx.Track) bool {
		if rc != nil {
			if _, p := splitLang(rc.Path(t)); p == "/encores" {
				return true
			}
		}
		return currentSection(t) == "encores"
	}
}

// onServices marks Services as current on the Commissions page.
func onServices(ctx context.Context) rx.Getter[bool] {
	rc := router.From(ctx)
	return func(t *rx.Track) bool {
		if rc == nil {
			return false
		}
		_, p := splitLang(rc.Path(t))
		return p == "/services"
	}
}

// onBlog marks Blog as current on every blog page.
func onBlog(ctx context.Context) rx.Getter[bool] {
	rc := router.From(ctx)
	return func(t *rx.Track) bool {
		if rc == nil {
			return false
		}
		_, p := splitLang(rc.Path(t))
		return p == "/blog" || strings.HasPrefix(p, "/blog/")
	}
}

// onAdmin marks Editor as current on every admin page.
func onAdmin(ctx context.Context) rx.Getter[bool] {
	rc := router.From(ctx)
	return func(t *rx.Track) bool {
		if rc == nil {
			return false
		}
		_, p := splitLang(rc.Path(t))
		return p == "/admin" || strings.HasPrefix(p, "/admin/")
	}
}
