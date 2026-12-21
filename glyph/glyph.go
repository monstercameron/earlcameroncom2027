// Package glyph is a set of current-colour SVG glyphs in the GoWebFrameWidgets
// style: drawn on a 24-unit grid with round strokes, sized by kit.Size, named
// for assistive technology or marked decorative, and coloured, weighted and
// animated through options rather than CSS.
//
// Every glyph has two kinds of motion. The generic animations (Spin, Pulse,
// Pop, Bounce, Shake, Wiggle, Float, Draw, Fade) work on any glyph. Each
// glyph also has a special animation of its own, chosen with AnimSpecial: the
// trash lid lifts, the bell swings, the check draws itself. Trigger says when
// either plays: once on load, on hover of the glyph or of the link or button
// around it, in a loop, or while Active is true. Stateful glyphs (menu, chevron,
// play, eye, ...) also change shape while Active is true, with or without an
// animation. Readers who ask for reduced motion get every state change at
// once and no animation.
//
// The package is written to drop into GoWebFrameWidgets as widgets/glyph; the
// only app-side wiring is appending Globals() to the app's global CSS.
package glyph

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Name selects a glyph.
type Name string

// Category groups glyphs by what they are for.
type Category string

// The categories, in catalogue order.
const (
	Navigation    Category = "navigation"
	Actions       Category = "actions"
	Status        Category = "status"
	Display       Category = "display"
	Communication Category = "communication"
	Media         Category = "media"
	Code          Category = "code"
	Files         Category = "files"
)

// Categories lists every category in catalogue order.
var Categories = []Category{Navigation, Actions, Status, Display, Communication, Media, Code, Files}

// Weight is the stroke weight.
type Weight string

// The weights. Regular (the zero value) suits body text; Thin suits large
// display sizes and Bold small ones.
const (
	Regular Weight = ""
	Thin    Weight = "thin"
	Bold    Weight = "bold"
)

// Tone is the glyph's colour: the surrounding text colour by default, or a
// palette token.
type Tone string

// The tones.
const (
	Inherit Tone = ""
	Soft    Tone = "soft"
	Accent  Tone = "accent"
	Emerald Tone = "emerald"
	Cobalt  Tone = "cobalt"
	Red     Tone = "red"
	Amber   Tone = "amber"
)

// Anim is an animation: one of the generic ones, or the glyph's own.
type Anim string

// The animations.
const (
	NoAnim      Anim = ""
	AnimSpecial Anim = "special" // the glyph's own animation
	AnimSpin    Anim = "spin"
	AnimPulse   Anim = "pulse"
	AnimPop     Anim = "pop"
	AnimBounce  Anim = "bounce"
	AnimShake   Anim = "shake"
	AnimWiggle  Anim = "wiggle"
	AnimFloat   Anim = "float"
	AnimDraw    Anim = "draw" // strokes draw themselves in
	AnimFade    Anim = "fade"
)

// GenericAnims lists the animations every glyph supports, for pickers.
var GenericAnims = []Anim{AnimSpin, AnimPulse, AnimPop, AnimBounce, AnimShake, AnimWiggle, AnimFloat, AnimDraw, AnimFade}

// Trigger says when the animation plays.
type Trigger string

// The triggers.
const (
	OnLoad   Trigger = ""       // once, when the glyph mounts
	OnHover  Trigger = "hover"  // while the glyph, or the link or button around it, is hovered or focused
	Loop     Trigger = "loop"   // continuously
	OnActive Trigger = "active" // each time Active becomes true
)

// Speed scales the animation's duration.
type Speed string

// The speeds.
const (
	Normal Speed = ""
	Fast   Speed = "fast"
	Slow   Speed = "slow"
)

// Opts parameterises a glyph. Give Label for a glyph that stands alone as an
// image, or set Decorative when it sits beside text or inside a named control.
// Each option has a reactive twin (WeightFn, ToneFn, ...) that overrides it.
type Opts struct {
	kit.Common
	Name       Name
	Label      kit.Text
	Decorative bool
	// Inline sizes the glyph to the surrounding text (1.2em) instead of the
	// control icon size, for glyphs inside sentences, links and labels.
	Inline bool

	Weight   Weight
	WeightFn rx.Getter[string]
	Tone     Tone
	ToneFn   rx.Getter[string]
	// AccentTone colours the glyph's accent part (the dot of info, the spark
	// of a sparkle, the unread dot of a bell), a splash against Tone.
	AccentTone   Tone
	AccentToneFn rx.Getter[string]

	Anim      Anim
	AnimFn    rx.Getter[string]
	Trigger   Trigger
	TriggerFn rx.Getter[string]
	Speed     Speed
	SpeedFn   rx.Getter[string]

	// Active is the state of a stateful glyph (menu becomes close, chevron
	// turns, play becomes pause, eye closes) and the OnActive trigger.
	Active rx.Getter[bool]
	// MirrorRTL flips a directional glyph in right-to-left locales. Nil
	// uses the glyph's own default: arrows and chevrons mirror, others don't.
	MirrorRTL *bool
}

// def is one glyph's drawing and description.
type def struct {
	name     Name
	cat      Category
	mirror   bool   // flips in RTL by default
	stateful bool   // changes shape while Active
	special  string // what its own animation does, for docs and pickers
	shapes   func() []h.Item
}

var (
	registry = map[Name]def{}
	order    []Name
	rules    = map[Name][]css.GlobalRule{}
)

// register adds a glyph; category files call it from init.
func register(d def) {
	if _, dup := registry[d.name]; dup {
		panic("glyph: " + string(d.name) + " registered twice")
	}
	registry[d.name] = d
	order = append(order, d.name)
}

// addCSS adds rules for the special animation and states of the glyph
// registered last.
func addCSS(rs ...css.GlobalRule) {
	n := order[len(order)-1]
	rules[n] = append(rules[n], rs...)
}

// All lists every glyph, grouped by category in catalogue order.
func All() []Name {
	out := make([]Name, 0, len(order))
	for _, c := range Categories {
		out = append(out, In(c)...)
	}
	return out
}

// In lists a category's glyphs in the order they were registered.
func In(c Category) []Name {
	var out []Name
	for _, n := range order {
		if registry[n].cat == c {
			out = append(out, n)
		}
	}
	return out
}

// Info describes a glyph: its category, what its special animation does, and
// whether it changes shape with Active.
type Info struct {
	Name     Name
	Category Category
	Special  string
	Stateful bool
	Mirrors  bool
}

// Describe returns a glyph's Info; ok is false for an unknown name.
func Describe(n Name) (Info, bool) {
	d, ok := registry[n]
	return Info{Name: d.name, Category: d.cat, Special: d.special, Stateful: d.stateful, Mirrors: d.mirror}, ok
}

// Names lists every registered name, sorted, for tests and docs.
func Names() []Name {
	out := append([]Name(nil), order...)
	slices.Sort(out)
	return out
}

var glyphStyle = ds.Lazy{Build: func() css.Sheet {
	return kit.SizedSheet(css.Decls("display: inline-block; flex: none; inline-size: var(--c-icon); block-size: var(--c-icon); vertical-align: middle; overflow: visible; color: currentColor; stroke: currentColor; stroke-width: var(--glyph-stroke, 1.75); stroke-linecap: round; stroke-linejoin: round; fill: none"),
		css.AttrSel(`[data-weight="thin"]`, css.Decls("--glyph-stroke: 1.25")),
		css.AttrSel(`[data-weight="bold"]`, css.Decls("--glyph-stroke: 2.25")),
		css.AttrSel(`[data-tone="soft"]`, css.Decls("color: var(--fw-fg-soft)")),
		css.AttrSel(`[data-tone="accent"]`, css.Decls("color: var(--fw-accent)")),
		css.AttrSel(`[data-tone="emerald"]`, css.Decls("color: var(--fw-emerald)")),
		css.AttrSel(`[data-tone="cobalt"]`, css.Decls("color: var(--fw-cobalt)")),
		css.AttrSel(`[data-tone="red"]`, css.Decls("color: var(--fw-red)")),
		css.AttrSel(`[data-tone="amber"]`, css.Decls("color: var(--fw-amber)")),
		css.AttrSel(`[data-accent="soft"]`, css.Decls("--glyph-accent: var(--fw-fg-soft)")),
		css.AttrSel(`[data-accent="accent"]`, css.Decls("--glyph-accent: var(--fw-accent)")),
		css.AttrSel(`[data-accent="emerald"]`, css.Decls("--glyph-accent: var(--fw-emerald)")),
		css.AttrSel(`[data-accent="cobalt"]`, css.Decls("--glyph-accent: var(--fw-cobalt)")),
		css.AttrSel(`[data-accent="red"]`, css.Decls("--glyph-accent: var(--fw-red)")),
		css.AttrSel(`[data-accent="amber"]`, css.Decls("--glyph-accent: var(--fw-amber)")),
		css.AttrSel(`[data-speed="fast"]`, css.Decls("--glyph-speed: 0.6")),
		css.AttrSel(`[data-speed="slow"]`, css.Decls("--glyph-speed: 1.8")),
		css.AttrSel(`[data-trigger="loop"]`, css.Decls("--glyph-iter: infinite")),
		css.AttrSel(`[data-inline]`, css.Decls("--c-icon: 1.2em; vertical-align: -0.2em")),
	)
}}

// Glyph renders a glyph. An unknown Name renders an empty frame and, in
// development builds, a warning.
func Glyph(ctx context.Context, o Opts) h.Node {
	d, ok := registry[o.Name]
	if !ok && ds.Dev {
		println("[glyph] unknown Name " + strconv.Quote(string(o.Name)))
	}
	if ds.Dev && !o.Decorative && o.Label.Zero() {
		println("[glyph] " + string(o.Name) + ": set Label for a glyph that stands alone, or Decorative beside text")
	}
	items := []h.Item{
		glyphStyle.Sheet(),
		h.Attr("data-glyph", string(o.Name)), h.Attr("data-cat", string(d.cat)),
		h.Attr("viewBox", "0 0 24 24"), h.Attr("focusable", "false"),
		attr("data-weight", string(o.Weight), o.WeightFn),
		attr("data-tone", string(o.Tone), o.ToneFn),
		attr("data-accent", string(o.AccentTone), o.AccentToneFn),
		attr("data-anim", string(o.Anim), o.AnimFn),
		attr("data-trigger", string(o.Trigger), o.TriggerFn),
		attr("data-speed", string(o.Speed), o.SpeedFn),
	}
	if o.Inline {
		// No size attribute, so the coarse-pointer control size can't win.
		items = append(items, h.Attr("data-inline", ""))
	} else {
		items = append(items, o.SizeAttr())
	}
	if o.Active != nil {
		active := o.Active
		items = append(items, h.BindAttr("data-active", func(t *rx.Track) string { return strconv.FormatBool(active(t)) }))
	}
	if mirror := d.mirror; o.MirrorRTL != nil && *o.MirrorRTL || o.MirrorRTL == nil && mirror {
		locale := i18n.Locale(ctx)
		items = append(items, h.BindAttr("data-mirror", func(t *rx.Track) string { return strconv.FormatBool(i18n.Dir(locale(t)) == "rtl") }))
	}
	if o.Decorative || o.Label.Zero() {
		items = append(items, h.Aria("hidden", "true"))
	} else {
		items = append(items, h.Role("img"), o.Label.Attr(ctx, "aria-label"))
	}
	if o.ID != "" {
		items = append(items, h.ID(o.ID))
	}
	items = append(items, o.Attrs...)
	if ok {
		items = append(items, d.shapes()...)
	}
	return o.Themed(h.Elem("svg", items...), false)
}

// attr is a static or reactive data attribute; empty static values are left out.
func attr(name, v string, fn rx.Getter[string]) h.Item {
	if fn != nil {
		return h.BindAttr(name, fn)
	}
	if v == "" {
		return h.Group()
	}
	return h.Attr(name, v)
}

// ---- Shapes ----------------------------------------------------------------
//
// Every shape carries pathLength="1", so stroke-dash animations (Draw, and the
// special animations that draw a part) are the same at any size. A part name
// lets a glyph's CSS move one piece of it.

// shape options.
type opt func(*[]h.Item)

// part names a piece of the glyph for its animation.
func part(n string) opt { return func(i *[]h.Item) { *i = append(*i, h.Attr("data-p", n)) } }

// accent draws the shape in the accent tone.
func accent() opt { return func(i *[]h.Item) { *i = append(*i, h.Attr("data-accent-part", "")) } }

// filled fills the shape instead of stroking it.
func filled() opt { return func(i *[]h.Item) { *i = append(*i, h.Attr("data-fill", "")) } }

func shape(tag string, attrs []h.Item, opts []opt) h.Item {
	items := append([]h.Item{h.Attr("pathLength", "1")}, attrs...)
	for _, o := range opts {
		o(&items)
	}
	return h.Elem(tag, items...)
}

// p is a path.
func p(d string, opts ...opt) h.Item { return shape("path", []h.Item{h.Attr("d", d)}, opts) }

// c is a circle.
func c(cx, cy, r float64, opts ...opt) h.Item {
	return shape("circle", []h.Item{n("cx", cx), n("cy", cy), n("r", r)}, opts)
}

// r is a rectangle with rounded corners.
func r(x, y, w, ht, rx float64, opts ...opt) h.Item {
	return shape("rect", []h.Item{n("x", x), n("y", y), n("width", w), n("height", ht), n("rx", rx)}, opts)
}

// g groups shapes into one part.
func g(name string, items ...h.Item) h.Item {
	return h.Elem("g", append([]h.Item{h.Attr("data-p", name)}, items...)...)
}

func n(k string, v float64) h.Item { return h.Attr(k, strconv.FormatFloat(v, 'f', -1, 64)) }

// ---- Animation selectors ---------------------------------------------------

// motionOK gates all movement; state changes still apply under reduced motion.
const motionOK = "(prefers-reduced-motion: no-preference)"

// hosts are the elements whose hover or focus plays an OnHover glyph inside them.
const hosts = `:is(a, button, summary, label, [data-glyph-host]):is(:hover, :focus-visible)`

// playing selects part (empty for the glyph itself) of the glyphs matching
// base while their animation should run, under each trigger.
func playing(base, part string) string {
	sp := ""
	if part != "" {
		sp = " " + part
	}
	return base + `:is(:not([data-trigger]), [data-trigger=""], [data-trigger="loop"], [data-trigger="hover"]:hover, [data-trigger="active"][data-active="true"])` + sp +
		", " + hosts + " " + base + `[data-trigger="hover"]` + sp
}

// own selects a glyph whose special animation is chosen.
func own(name Name) string { return `svg[data-glyph="` + string(name) + `"][data-anim="special"]` }

// state selects a glyph while Active is true.
func state(name Name) string { return `svg[data-glyph="` + string(name) + `"][data-active="true"]` }

// glyphSel selects a glyph by name, whatever its options.
func glyphSel(name Name) string { return `svg[data-glyph="` + string(name) + `"]` }

// span is one animation in a list, with the glyph's speed and repeat applied.
func span(keyframes string, ms int, easing string, extra ...string) string {
	return strings.TrimPrefix(anim(keyframes, ms, easing, extra...), "animation: ")
}

// playMany runs several animations at once on part of the named glyph.
func playMany(name Name, part string, spans ...string) css.GlobalRule {
	return css.GlobalMedia(css.LayerBaseState, motionOK, playing(own(name), part), css.Decls("animation: "+strings.Join(spans, ", ")))
}

// anim is an animation shorthand with the glyph's speed and repeat applied.
func anim(keyframes string, ms int, easing string, extra ...string) string {
	s := keyframes + " calc(" + strconv.Itoa(ms) + "ms * var(--glyph-speed, 1)) " + easing + " var(--glyph-iter, 1)"
	if len(extra) > 0 {
		s += " " + strings.Join(extra, " ")
	}
	return "animation: " + s
}

// play runs keyframes on part of the named glyph when its special animation plays.
func play(name Name, part, keyframes string, ms int, easing string, extra ...string) css.GlobalRule {
	return css.GlobalMedia(css.LayerBaseState, motionOK, playing(own(name), part), css.Decls(anim(keyframes, ms, easing, extra...)))
}

// origin sets where a part turns or scales from, in grid units.
func origin(name Name, part string, x, y float64) css.GlobalRule {
	return css.Global(css.LayerBaseState, glyphSel(name)+" "+part, css.Decls("transform-box: view-box; transform-origin: "+fmtN(x)+"px "+fmtN(y)+"px"))
}

// whenActive applies decls to part of the named glyph while Active is true,
// with a transition when motion is welcome.
func whenActive(name Name, part, decls string, transition string) []css.GlobalRule {
	sp := ""
	if part != "" {
		sp = " " + part
	}
	return []css.GlobalRule{
		css.Global(css.LayerBaseState, state(name)+sp, css.Decls(decls)),
		css.GlobalMedia(css.LayerBaseState, motionOK, glyphSel(name)+sp, css.Decls("transition: "+transition)),
	}
}

// kf is a keyframes rule from offset/declaration pairs.
func kf(name string, stops ...string) css.GlobalRule {
	ks := make([]css.KeyframeStop, 0, len(stops)/2)
	for i := 0; i+1 < len(stops); i += 2 {
		ks = append(ks, css.KeyframeStop{Offset: stops[i], Rules: []css.Rule{css.Decls(stops[i+1])}})
	}
	return css.Keyframes(name, ks...)
}

func fmtN(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// ---- Globals ---------------------------------------------------------------

// Globals is the CSS for every glyph: parts, accents, the generic animations
// and each glyph's special animation and states. Append it to the app's
// global CSS once, or use GlobalsFor to ship only the glyphs the app draws.
func Globals() []css.GlobalRule { return GlobalsFor(order...) }

// GlobalsFor is Globals for the named glyphs only. A glyph left out still
// draws, weights, tones and plays the generic animations; only its special
// animation and Active states are missing.
func GlobalsFor(names ...Name) []css.GlobalRule {
	base := []css.GlobalRule{
		css.Global(css.LayerBaseState, `svg[data-glyph] [data-fill]`, css.Decls("fill: currentColor; stroke: none")),
		css.Global(css.LayerBaseState, `svg[data-glyph] [data-accent-part]`, css.Decls("stroke: var(--glyph-accent, currentColor)")),
		css.Global(css.LayerBaseState, `svg[data-glyph] [data-accent-part][data-fill]`, css.Decls("fill: var(--glyph-accent, currentColor); stroke: none")),
		css.Global(css.LayerBaseState, `svg[data-glyph] [data-p]`, css.Decls("transform-box: view-box; transform-origin: 12px 12px")),
		css.Global(css.LayerBaseState, `svg[data-glyph][data-mirror="true"]`, css.Decls("transform: scaleX(-1)")),
	}
	generic := []css.GlobalRule{
		kf("glyph-spin", "to", "transform: rotate(1turn)"),
		kf("glyph-pulse", "50%", "transform: scale(1.14); opacity: 0.72"),
		kf("glyph-pop", "from", "transform: scale(0.4); opacity: 0", "60%", "transform: scale(1.12); opacity: 1", "to", "transform: none"),
		kf("glyph-bounce", "0%, 100%", "transform: none", "35%", "transform: translateY(-22%)", "55%", "transform: translateY(4%)", "75%", "transform: translateY(-6%)"),
		kf("glyph-shake", "0%, 100%", "transform: none", "20%, 60%", "transform: translateX(-10%)", "40%, 80%", "transform: translateX(10%)"),
		kf("glyph-wiggle", "0%, 100%", "transform: none", "25%", "transform: rotate(-14deg)", "75%", "transform: rotate(14deg)"),
		kf("glyph-float", "0%, 100%", "transform: none", "50%", "transform: translateY(-14%)"),
		kf("glyph-draw", "from", "stroke-dashoffset: 1"),
		kf("glyph-fill-in", "from", "opacity: 0"),
		kf("glyph-fade", "from", "opacity: 0"),
		kf("glyph-draw-part", "from", "stroke-dashoffset: 1"),
		kf("glyph-pop-part", "from", "transform: scale(0)", "70%", "transform: scale(1.25)"),
		kf("glyph-twinkle", "0%, 100%", "transform: scale(1); opacity: 1", "40%", "transform: scale(0.3) rotate(45deg); opacity: 0.2"),
	}
	g := func(a Anim, part, decl string) css.GlobalRule {
		return css.GlobalMedia(css.LayerBaseState, motionOK, playing(`svg[data-glyph][data-anim="`+string(a)+`"]`, part), css.Decls(decl))
	}
	generic = append(generic,
		g(AnimSpin, "", anim("glyph-spin", 800, "linear")),
		g(AnimPulse, "", anim("glyph-pulse", 900, "var(--fw-ease-in-out)")),
		g(AnimPop, "", anim("glyph-pop", 420, "var(--fw-ease-spring)", "both")),
		g(AnimBounce, "", anim("glyph-bounce", 700, "var(--fw-ease-out)")),
		g(AnimShake, "", anim("glyph-shake", 420, "var(--fw-ease-in-out)")),
		g(AnimWiggle, "", anim("glyph-wiggle", 520, "var(--fw-ease-in-out)")),
		g(AnimFloat, "", anim("glyph-float", 1600, "var(--fw-ease-in-out)")),
		g(AnimDraw, ":is(path, circle, rect, line, polyline):not([data-fill])", "stroke-dasharray: 1; "+anim("glyph-draw", 900, "var(--fw-ease-out)", "both")),
		g(AnimDraw, "[data-fill]", anim("glyph-fill-in", 900, "var(--fw-ease-out)", "both")),
		g(AnimFade, "", anim("glyph-fade", 600, "var(--fw-ease-out)", "both")),
	)
	out := append(base, generic...)
	for _, n := range names {
		out = append(out, rules[n]...)
	}
	return out
}

// rest sets a part's resting style, whatever the glyph's options.
func rest(name Name, part, decls string) css.GlobalRule {
	return css.Global(css.LayerBaseState, glyphSel(name)+" "+part, css.Decls(decls))
}

// drawable lets a part be drawn in with stroke-dashoffset; with pathLength 1
// a dash of 1 is the whole stroke, so nothing changes at rest.
func drawable(name Name, part string) css.GlobalRule {
	return rest(name, part, "stroke-dasharray: 1")
}

// after is an animation-delay argument for play.
func after(ms int) string { return strconv.Itoa(ms) + "ms" }
