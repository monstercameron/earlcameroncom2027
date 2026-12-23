package ui

import (
	"hash/fnv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Splashes of colour. The home page marks each movement with a short bar in
// one of the signature's colours; here each place, card and kind of entry
// has one, always the same. An element with a hue sets --part, and what
// draws a splash inside it uses that. A colour never says anything that the
// words don't.

const (
	emerald = "emerald"
	amber   = "yellow"
	cobalt  = "cobalt"
	red     = "red"
	plum    = "plum" // between cobalt and red, for lists longer than the signature
)

var hues = []string{emerald, amber, cobalt, red, plum}

func hue(name string) h.Item { return h.Attr("data-hue", name) }

// hueFor gives a name, such as a tag's, a colour that it keeps.
func hueFor(name string) string {
	f := fnv.New32a()
	_, _ = f.Write([]byte(name))
	return hues[f.Sum32()%uint32(len(hues))]
}

// placeHue is the colour of each place in the menu, and of its page.
var placeHue = map[string]string{"search": cobalt, "chats": emerald, "projects": amber, "project": amber, "documents": red, "skills": plum, "calendar": cobalt, "notebook": amber, "tasks": red, "study": emerald, "files": cobalt, "memory": plum, "settings": emerald}

// bookHue is that of each kind of entry. A meeting from Google has none of
// its own kind.
var bookHue = map[string]string{"": amber, cards.KindTodo: cobalt, cards.KindPlan: cobalt, cards.KindNote: amber, cards.KindJournal: red, cards.KindTrip: emerald, cards.KindPerson: plum}

var legHue = map[string]string{"flight": cobalt, "train": emerald, "bus": emerald, "ferry": emerald, "car": emerald, "stay": amber, "food": red}

const (
	splashTop = "linear-gradient(var(--part, transparent), var(--part, transparent)) no-repeat left top / 2.5rem var(--fw-border-width-accent)"
	fourParts = "linear-gradient(90deg, var(--fw-emerald) 0 25%, " + yellow + " 25% 50%, var(--ec-cobalt) 50% 75%, var(--ec-red) 75%)"
	hueTint   = "color-mix(in oklab, var(--part, transparent) 20%, transparent)"
)

var (
	chatFace  = sheet("display: inline-grid; place-items: center; inline-size: 2.25rem; block-size: 2.25rem; border-radius: 50%; background: color-mix(in oklab, var(--part) 26%, transparent); box-shadow: inset 0 0 0 var(--fw-border-width) var(--part); font-weight: 600; font-size: var(--fw-text-md); line-height: 1")
	chatFaced = sheet("display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 0 var(--fw-space-sm); padding-block: 0.5rem; border-block-end: var(--fw-border-width) solid var(--fw-border); overflow-wrap: anywhere")
	chatLate  = sheet("color: var(--ec-red); font-weight: 600")
)

// hueRules are the parts that a class of their own would only repeat.
var hueRules = []css.GlobalRule{
	css.Global(css.LayerBaseState, `[data-hue="emerald"]`, css.Decls("--part: var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-hue="yellow"]`, css.Decls("--part: "+yellow)),
	css.Global(css.LayerBaseState, `[data-hue="cobalt"]`, css.Decls("--part: var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-hue="red"]`, css.Decls("--part: var(--ec-red)")),
	css.Global(css.LayerBaseState, `[data-hue="plum"]`, css.Decls("--part: color-mix(in oklab, var(--ec-cobalt), var(--ec-red))")),
	// the menu
	css.Global(css.LayerBaseState, `[data-ec="place"]`, css.Decls("background: linear-gradient(var(--part), var(--part)) no-repeat 0 50% / var(--fw-border-width-accent) 0.9em")),
	css.Global(css.LayerBaseState, `[data-ec="chats"] [data-ec="place"]:is([aria-current="page"], :hover)`, css.Decls("background: linear-gradient(var(--part), var(--part)) no-repeat 0 50% / var(--fw-border-width-accent) 100%, "+hueTint)),
	// the message box carries the signature
	css.Global(css.LayerBaseState, `[data-ec="composer"]`, css.Decls("background: "+fourParts+" no-repeat var(--fw-space-md) 0 / 6rem var(--fw-border-width-accent), var(--fw-surface)")),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] > button`, css.Decls("border-inline-start: var(--fw-border-width-accent) solid var(--part)")),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] > button:nth-child(4n+1)`, css.Decls("--part: var(--fw-emerald)")),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] > button:nth-child(4n+2)`, css.Decls("--part: "+yellow)),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] > button:nth-child(4n+3)`, css.Decls("--part: var(--ec-cobalt)")),
	css.Global(css.LayerBaseState, `[data-ec="ideas"] > button:nth-child(4n+4)`, css.Decls("--part: var(--ec-red)")),
	// cards, and what is on a day
	css.Global(css.LayerBaseState, `[data-ec="calendar"] [data-day]`, css.Decls("background: "+splashTop)),
	css.Global(css.LayerBaseState, `:is([data-ec="card"], [data-ec="bell"])[data-hue]`, css.Decls("background: linear-gradient(var(--part), var(--part)) no-repeat var(--fw-space-lg) 0 / 4.5rem var(--fw-border-width-accent), var(--fw-surface)")),
	css.Global(css.LayerBaseState, `:is([data-ec="meeting"], [data-ec="leg"]) > :last-child`, css.Decls("padding-inline-start: var(--fw-space-sm); border-inline-start: var(--fw-border-width-accent) solid var(--part, var(--fw-border-strong))")),
	css.Global(css.LayerBaseState, `[data-ec="chat"] button[data-hue]`, css.Decls("border-color: var(--part); background: "+hueTint)),
	css.Global(css.LayerBaseState, `[data-ec="chat"] button[data-hue][aria-pressed="true"]`, css.Decls("background: color-mix(in oklab, var(--part) 45%, transparent)")),
	css.Global(css.LayerBaseState, `:is([data-ec="card"], [data-ec="entry"], [data-ec="meeting"], [data-ec="people"]) a:not([class])`, css.Decls("color: var(--ec-cobalt); text-underline-offset: 0.18em")),
}

// face is a person's first letter in their own colour, for a list.
func face(name string) h.Node {
	return h.Span(chatFace.Sheet(), hue(hueFor(name)), h.Attr("aria-hidden", "true"), h.T(strings.ToUpper(string([]rune(name + " ")[:1]))))
}
