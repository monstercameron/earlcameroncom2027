package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/earlcameroncom2027/glyph"
)

// The Screening Room: watching videos together. watch_lobby.go is the way in,
// watch_room.go the room, watch_panels.go what stands beside the video.

func watchRoutes(mux *router.Mux) {
	mux.Handle("/watch", func(ctx context.Context, rc *router.Context) h.Node {
		return WatchLobbyPage(withLang(ctx, "en"), rc)
	})
	mux.Handle("/es/watch", func(ctx context.Context, rc *router.Context) h.Node {
		return WatchLobbyPage(withLang(ctx, "es"), rc)
	})
	mux.Handle("/watch/{code}", func(ctx context.Context, rc *router.Context) h.Node {
		return WatchRoomPage(withLang(ctx, "en"), rc)
	})
	mux.Handle("/es/watch/{code}", func(ctx context.Context, rc *router.Context) h.Node {
		return WatchRoomPage(withLang(ctx, "es"), rc)
	})
}

func watchPathFor(lang, code string) string {
	base := "/watch"
	if lang == "es" {
		base = "/es/watch"
	}
	if code == "" {
		return base
	}
	return base + "/" + code
}

func watchOtherLang(lang string) string {
	if lang == "es" {
		return "en"
	}
	return "es"
}

// watchTicket is the admission ticket: whatever gets someone in, with the
// room's code on the stub. Its heading levels are the caller's.
func watchTicket(lang string, code rx.Getter[string], body ...h.Item) h.Node {
	return h.Div(watchTicketBox.Sheet(), h.Data("ec", "watch-ticket"),
		h.Div(append([]h.Item{watchTicketMain.Sheet()}, body...)...),
		h.Div(watchTicketStub.Sheet(), h.Data("ec", "watch-stub"),
			h.Span(watchStubLabel.Sheet(), h.T(wt(lang, "stubLabel"))),
			h.Span(watchStubCode.Sheet(),
				h.BindAttr("data-size", func(t *rx.Track) string {
					switch n := len([]rune(code(t))); {
					case n > 20:
						return "xl" // a random code
					case n > 11:
						return "long"
					}
					return ""
				}),
				h.Text(func(t *rx.Track) string {
					if c := code(t); c != "" {
						return c
					}
					return wt(lang, "stubEmpty")
				}),
			),
		),
	)
}

func watchLit(s string) rx.Getter[string] { return func(*rx.Track) string { return s } }

// watchErr is a line saying what went wrong, while code holds an error code.
func watchErr(lang string, code rx.Getter[string]) h.Node {
	return h.Div(h.Data("ec", "watch-alert"), h.Attr("role", "alert"), h.If(func(t *rx.Track) bool { return code(t) != "" }, func(context.Context) h.Node {
		return h.P(watchErrLine.Sheet(), h.Text(func(t *rx.Track) string { return watchErrText(lang, code(t)) }))
	}))
}

// watchModes are the three answers to "who runs the video?".
var watchModes = []string{"default", "strict_host", "shared"}

func watchModeOptions(lang string) []kit.Option {
	out := make([]kit.Option, 0, 3)
	for _, m := range watchModes {
		out = append(out, kit.Option{Value: m, Label: kit.Lit(wt(lang, "mode_"+m)), Description: kit.Lit(wt(lang, "mode_"+m+"_note"))})
	}
	return out
}

// watchCopied is a mark that something was copied; it goes after a moment.
func watchCopied(ctx context.Context) (done *rx.Signal[bool], mark func(ok bool)) {
	done = rx.New(false)
	reset := rx.NewDebouncer(ctx, ds.Duration("--fw-delay-feedback"), func() { done.Set(false) })
	return done, func(ok bool) {
		done.Set(ok)
		reset.Trigger()
	}
}

// watchCopiedNote tells a screen reader that something was copied. The button
// only changes its words, which few of them read out.
func watchCopiedNote(lang string, copied *rx.Signal[bool]) h.Node {
	return h.Span(ds.SrOnly, h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
		if copied.Get(t) {
			return wt(lang, "copied")
		}
		return ""
	}))
}

// watchToaster says what came of sharing a link. At a room's top it covers
// neither the controls nor the message someone is writing.
func watchToaster(ctx context.Context, lang string, mode rx.Getter[string], at widgets.ToastPosition) *widgets.Toaster {
	return widgets.NewToaster(ctx, widgets.ToasterOpts{Position: at, Common: kit.Common{Mode: mode, AriaLabel: kit.Lit(wt(lang, "notices")), Attrs: []h.Item{watchToastType.Sheet()}}})
}

// watchInvite hands over a room's invite link: to the phone's share sheet, or
// else to the clipboard. If neither works the link stays on screen.
func watchInvite(lang, code string, toaster *widgets.Toaster, copied func(bool)) {
	link := watchInviteURL(lang, code)
	toast := widgets.Toast{ID: "watch-invite", Text: kit.Lit(link)}
	watchShareLink(wt(lang, "title"), link, func(how string) {
		switch how {
		case watchLinkCopied:
			copied(true)
			toast.Title, toast.Tone = kit.Lit(wt(lang, "inviteCopied")), widgets.ToneSuccess
		case watchLinkFailed:
			toast.Title, toast.Tone, toast.Duration = kit.Lit(wt(lang, "inviteNotCopied")), widgets.ToneDanger, -1
		default: // the share sheet speaks for itself
			return
		}
		toaster.Show(toast)
	})
}

// ---------- Icons the glyph set doesn't have ----------

var watchIcons = map[string]string{
	"captions":     "M4.5 5h15A1.5 1.5 0 0 1 21 6.5v11a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5v-11A1.5 1.5 0 0 1 4.5 5zM10.5 10.3a2.2 2.2 0 1 0 0 3.4M17 10.3a2.2 2.2 0 1 0 0 3.4",
	"hand":         "M8 12.5V6.2a1.3 1.3 0 0 1 2.6 0V11M10.6 11V4.8a1.3 1.3 0 0 1 2.6 0V11M13.2 11V5.8a1.3 1.3 0 0 1 2.6 0V12M15.8 12V8.3a1.3 1.3 0 0 1 2.6 0V15a6 6 0 0 1-6 6h-.8a6 6 0 0 1-4.7-2.3L4 14.6a1.4 1.4 0 0 1 2.1-1.8L8 14.5",
	"mute":         "M4 9.5h3.5L12 5.5v13l-4.5-4H4zM16 9.5l5 5M21 9.5l-5 5",
	"reply":        "M10 6 4.5 11.5 10 17M4.5 11.5H14a5.5 5.5 0 0 1 5.5 5.5v1.5",
	"people":       "M9 11.5a3.25 3.25 0 1 0 0-6.5 3.25 3.25 0 0 0 0 6.5zM3 19a6 6 0 0 1 12 0M16 11.3a3 3 0 0 0 0-5.8M17.5 14.2A6 6 0 0 1 21 19",
	"more":         "M5.5 12h.01M12 12h.01M18.5 12h.01",
	"film":         "M4.5 5h15A1.5 1.5 0 0 1 21 6.5v11a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5v-11A1.5 1.5 0 0 1 4.5 5zM7.5 5v14M16.5 5v14M3 9.7h4.5M3 14.3h4.5M16.5 9.7H21M16.5 14.3H21",
	"pause-me":     "M8.5 5.5v13M13 5.5v5M17.5 17a2.25 2.25 0 1 0 0-4.5 2.25 2.25 0 0 0 0 4.5zM13.5 21a4 4 0 0 1 8 0",
	"shrink":       "M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5",
	"overlays":     "M5.5 4h13A1.5 1.5 0 0 1 20 5.5v10a1.5 1.5 0 0 1-1.5 1.5H9l-5 4V5.5A1.5 1.5 0 0 1 5.5 4zM12 13.5s-3.2-1.8-3.2-4a1.7 1.7 0 0 1 3.2-.8 1.7 1.7 0 0 1 3.2.8c0 2.200-3.200 4-3.200 4z",
	"spoiler":      "M4 4l16 16M9.900 5.800A9.800 9.800 0 0 1 12 5.500C18 5.500 21.500 12 21.500 12a16 16 0 0 1-3 3.700M6.300 7.500A15 15 0 0 0 2.500 12S6 18.500 12 18.500a9 9 0 0 0 4.200-1M9.700 10a3 3 0 0 0 4.200 4.200",
	"skip-back":    "M11.5 6.5 6 12l5.500 5.500M18.500 6.500 13 12l5.500 5.500",
	"skip-forward": "M12.500 6.500 18 12l-5.500 5.500M5.500 6.500 11 12l-5.500 5.500",
	"timestamp":    "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3.500 2",
}

// wicon draws one of watchIcons, or a glyph of the site's, at the size of the
// text around it.
func wicon(ctx context.Context, name string) h.Node {
	if d, ok := watchIcons[name]; ok {
		return h.Svg(watchIconBox.Sheet(), h.Data("icon", name), h.Attr("viewBox", "0 0 24 24"), h.Attr("aria-hidden", "true"), h.Attr("focusable", "false"),
			h.Elem("path", h.Attr("d", d)))
	}
	return h.Span(watchIconBox.Sheet(), h.Data("icon", name), h.Attr("aria-hidden", "true"), cue(glyph.Name(name))(ctx))
}

func wiconSlot(name string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node { return wicon(ctx, name) }
}
