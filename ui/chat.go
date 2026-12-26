package ui

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The chat page: Earl's own model, behind the editor's sign-in. Only Earl
// uses it, so it is English only, like the editor. Replies are written on
// the server; the page watches them (ChatWatch) and picks up where it left
// off after a reload or on another device.
//
// The address holds what is on screen, so reloading, going back and
// bookmarks all work:
//
//	c     the conversation
//	view  a panel in its place: search, chats, projects, project, documents,
//	      skills, tasks, files, memory, settings
//	s     what is searched for in that panel
//	p     the project being looked at, or that a new chat belongs to
//	m     the message to scroll to
//	a, v  the canvas beside the conversation, and its version
//	skill a skill for a new chat
//	q     the search in the list
//	list  hidden, when the list is folded away
//	show  archived or locked, to list those chats
//	temp  1 for a chat that isn't kept
//	k, e  the part of the notebook on screen, and the entry
//	mode  light or dark, as on every page
var chatParams = []string{"c", "m", "view", "s", "p", "a", "v", "skill", "q", "list", "show", "temp", "k", "e", "mode"}

func chatRoutes(mux *router.Mux) { mux.Handle("/chat", ChatPage) }

// chatState is one open chat page.
type chatState struct {
	ctx context.Context
	rc  *router.Context

	bell    *rx.Signal[[]ChatEvent] // reminders that wait to be seen
	items   *rx.Signal[[]ChatItem]
	shelf   *rx.Signal[ChatLibrary]
	unsaved *rx.Signal[int] // counts the changes that couldn't be saved
	wishes  []prefsWish     // changes to the preferences that aren't saved yet, in order
	query   *rx.Signal[string]
	find    int // counts list requests, so a slow one can't replace a newer one

	conv    string // the one on screen; "" is a new chat
	opening int    // counts opens, likewise
	loaded  string // the conversation whose messages are here
	title   *rx.Signal[string]
	turns   *rx.Signal[[]ChatTurn] // finished turns
	live    *rx.Signal[bool]       // a reply is being written
	steps   *rx.Signal[[]ChatStep] // of the live reply
	docs    *rx.Signal[[]ChatDocRef]
	editing *rx.Signal[string] // the message being edited

	draft       *rx.Signal[string]
	files       *rx.Signal[[]ChatFile]
	upload      *rx.Signal[int]
	quote       *rx.Signal[string]        // the passage the next message is about
	sideTick    *rx.Signal[int]           // goes up when a chat that a reply began has got on
	by          *rx.Signal[ChatSide]      // the chat that began this one
	picked      *rx.Signal[string]        // text selected in a reply
	queued      *rx.Signal[[]ChatWaiting] // sent when the current reply ends
	draftKey    string                    // where the message in the box is kept; "" while a chat opens
	savingDraft chan struct{}             // closed once the last draft is saved
	kept        ChatUnsent                // as it was last saved
	nextDraft   string                    // to start the next chat with
	sendNext    string                    // to send as soon as a new chat is open
	sending     bool
	temp        *rx.Signal[bool] // the chat isn't kept
	hear        func(bool)       // follow events, or not
	unwatch     func()           // lets go of the reply being followed
	watchWake   chan struct{}    // nudges a reconnecting watch() when the browser comes online
	timers      map[string]int
	long        map[string]string    // pasted texts that became files, by file
	drafting    *rx.Signal[drafting] // the canvas a reply is writing
	research    *rx.Signal[bool]
	work        *rx.Signal[bool]
	sites       *rx.Signal[string] // the only ones to look at, with commas between
	seeks       *finder
	talk        *voice
	notes       *notes
	shows       *showing
	hearing     *rx.Signal[bool]   // dictation is on
	dictated    int                // how often it was turned on
	held        *rx.Signal[bool]   // the reading is paused
	reading     *rx.Signal[string] // the turn being read aloud
	loud        aloudReply         // the reply that reads itself
	effort      *rx.Signal[string]
	style       *rx.Signal[string]
	skill       *rx.Signal[string]
	off         *rx.Signal[[]string]

	info       *rx.Signal[ChatItem] // the chat on screen
	shut       *rx.Signal[bool]     // it is locked
	personal   *rx.Signal[bool]     // a temporary chat may use what Glimmer knows
	ideas      *rx.Signal[[]string] // to begin with
	askedIdeas bool
	pop        *popup
	popWide    *popup
	away       *rx.Signal[bool]   // the newest text is out of view
	slashAt    *rx.Signal[int]    // the row of the "/" list that Enter picks
	slashShut  *rx.Signal[string] // the text it was dismissed at
	dropping   *rx.Signal[bool]   // files are being dragged over the page

	problem *rx.Signal[string]
	notice  *rx.Signal[string]
	drawer  *rx.Signal[bool] // the list, on phones
	follow  bool             // keep the newest text in view
	lastTop float64          // where the conversation was scrolled to
	scroll  *h.ElRef

	told      *longList[ChatTurn]               // the conversation, as drawn
	asked     map[string]bool                   // stubs on their way
	unfolded  map[string]bool                   // folds the reader opened
	listed    string                            // the filter the list on screen is for
	more      bool                              // there are more chats than are listed
	side      *h.ElRef                          // what scrolls in the list
	panelTop  *h.ElRef                          // and in a panel
	panelList func()                            // tells the long list in a panel that it scrolled
	editNext  string                            // the canvas to open in its editor
	bare      *rx.Signal[bool]                  // the chat has no messages
	rest      *rx.Signal[bool]                  // it is time for a break
	cards     map[string]any                    // what the reader has done with cards, by call
	flashKeys bool                              // the arrow keys turned to the next flashcard
	ghost     *ghost                            // how the message being typed may go on
	folds     *rx.Signal[string]                // parts of the list that are open or shut, see fold
	shelved   *rx.Signal[map[string]ChatListed] // the chats of projects, as far as loaded
	whole     map[string]bool                   // projects listed to the end
	drag      *rx.Signal[moving]                // what is being dragged in the list
	over      *rx.Signal[string]                // and what it is over
	cut       cutState
	pics      *opener              // the full-screen viewer
	benchErr  *rx.Signal[string]   // what went wrong in the program being tried
	docErr    *rx.Signal[pageErr]  // and in the page on the canvas
	docPick   *rx.Signal[string]   // text selected in the canvas
	docOpen   *canvasView          // the canvas beside the chat
	pointing  *rx.Signal[string]   // the canvas in whose page the owner points at something
	docFull   *rx.Signal[bool]     // the canvas has the whole window
	cite      *rx.Signal[citeCard] // the citation pointed at

	box     *h.ElRef
	findBox *h.ElRef
	hideBtn *h.ElRef
	showBtn *h.ElRef
}

func never[T any](a, b T) bool { return false }

// ChatPage sends the page's frame and the Workspace header from the server and
// draws the chat in the browser: a private page needs no HTML for search
// engines. (It needs Werks 1.19: on 1.18 the nested live lists broke the page
// after a full load.) The header holds the chat's name and controls, so there
// is no second bar; they come with the chat.
func ChatPage(ctx context.Context, rc *router.Context) h.Node {
	ready, chat := rx.New(false), rx.New[*chatState](nil)
	open := func(t *rx.Track) bool { return chat.Get(t) != nil }
	mode, theme := newMode(ctx)
	m := pageMeta{Path: "/chat", Title: "Chat", Extra: []h.Item{head.Robots("noindex, nofollow")}}
	overlays, header := workspaceHeader(ctx, rc, wsHeaderOpts{
		Active: func(t *rx.Track) string {
			if rc.Query(t, "view") == "notebook" {
				return "notebook"
			}
			return "chat"
		},
		Trail: func(ctx context.Context) h.Node {
			return h.Div(chatTrail.Sheet(), h.Span(wsSep.Sheet(), h.Attr("aria-hidden", "true")), h.IfElse(open, func(ctx context.Context) h.Node { return chat.Peek().trail(ctx) }, func(context.Context) h.Node {
				return h.Span(wsHere.Sheet(), h.T(panelTitleOf(rc.PeekQuery("view"))))
			}))
		},
		Actions: func(ctx context.Context) h.Node {
			return h.Div(h.If(open, func(ctx context.Context) h.Node { return chat.Peek().acts(ctx) }))
		},
		// Chat and Notebook are one page: going between them keeps the
		// conversation.
		Go: func(key string) bool {
			c := chat.Peek()
			switch {
			case c == nil:
				return false
			case key == "notebook":
				c.nav("view", "notebook", "s", "", "a", "", "v", "")
			case key == "chat" && rc.PeekQuery("view") != "":
				c.nav("view", "", "s", "")
			default:
				return false
			}
			return true
		},
		Mode: mode, Theme: theme, Palette: rx.New(false),
	})
	return h.Div(shellStyle.Sheet(), h.BindAttr("data-theme", theme), chatFrame.Sheet(), h.Data("ec", "chat-frame"),
		h.Group(m.items(ctx)...),
		h.Div(bootBar.Sheet(), h.Attr("data-ec", "boot"), h.Attr("aria-hidden", "true"), h.Div(bootFill.Sheet())),
		h.A(skipLink.Sheet(), h.Href("#main"), h.T("Skip to the conversation")),
		h.Div(ds.SrOnly, h.Attr("data-fw-a11y-live", "polite"), h.Attr("aria-live", "polite"), h.Attr("aria-atomic", "true")),
		overlays,
		header,
		h.OnMount(func(context.Context, *h.ElRef) { ready.Set(true) }),
		h.Div(chatFill.Sheet(), h.If(ready.Get, func(ctx context.Context) h.Node { return chatPage(ctx, rc, mode, theme, chat) })),
	)
}

// panelTitleOf is what the header says until the chat is there.
func panelTitleOf(view string) string {
	if view != "" {
		return panelTitle(view)
	}
	return "Chat"
}

func chatPage(ctx context.Context, rc *router.Context, mode *widgets.ModeToggle, theme rx.Getter[string], chat *rx.Signal[*chatState]) h.Node {
	c := &chatState{
		ctx: ctx, rc: rc, bell: rx.NewEqual([]ChatEvent{}, never), items: rx.NewEqual([]ChatItem{}, never), shelf: rx.NewEqual(ChatLibrary{}, never), query: rx.New(rc.PeekQuery("q")),
		conv: "\x00", title: rx.New(""), turns: rx.NewEqual([]ChatTurn{}, never), live: rx.New(false), steps: rx.NewEqual([]ChatStep{}, never),
		docs: rx.NewEqual([]ChatDocRef{}, never), editing: rx.New(""),
		draft: rx.New(""), files: rx.NewEqual([]ChatFile{}, never), upload: rx.New(0), quote: rx.New(""), sideTick: rx.New(0), by: rx.New(ChatSide{}), picked: rx.New(""), queued: rx.NewEqual([]ChatWaiting{}, never), temp: rx.New(false), timers: map[string]int{}, hear: func(bool) {}, unwatch: func() {}, watchWake: make(chan struct{}, 1), long: map[string]string{}, drafting: rx.New(drafting{}),
		research: rx.New(false), work: rx.New(false), sites: rx.New(""), hearing: rx.New(false), held: rx.New(false), reading: rx.New(""), loud: aloudReply{on: rx.New(false)}, effort: rx.New("medium"), style: rx.New(""), skill: rx.New(rc.PeekQuery("skill")),
		off: rx.NewEqual([]string{}, never), problem: rx.New(""), notice: rx.New(""), unsaved: rx.New(0), drawer: rx.New(false), follow: true,
		scroll: &h.ElRef{}, box: &h.ElRef{}, findBox: &h.ElRef{}, hideBtn: &h.ElRef{}, showBtn: &h.ElRef{},
		talk: newVoice(), notes: newNotes(), shows: newShowing(), seeks: newFinder(), info: rx.New(ChatItem{}), shut: rx.New(false), personal: rx.New(false), ideas: rx.NewEqual([]string{}, never), pop: newPopup(), popWide: newPopup(), away: rx.New(false), slashAt: rx.New(0), slashShut: rx.New(""), dropping: rx.New(false),
		benchErr: rx.New(""), docErr: rx.New(pageErr{}), docPick: rx.New(""), pointing: rx.New(""), docFull: rx.New(false), cite: rx.New(citeCard{}),
		bare: rx.New(false), rest: rx.New(false), cut: newCutState(), pics: newOpener(), asked: map[string]bool{}, unfolded: map[string]bool{}, cards: map[string]any{}, folds: rx.New(""), ghost: newGhost(), shelved: rx.NewEqual(map[string]ChatListed{}, never), whole: map[string]bool{}, drag: rx.New(moving{}), over: rx.New(""), side: &h.ElRef{}, panelTop: &h.ElRef{},
	}
	c.told = c.longTurns()
	// The address decides what is open.
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		id := rc.Query(t, "c")
		_, _ = rc.Query(t, "p"), rc.Query(t, "temp")
		if id != c.conv {
			c.open(id)
		} else if key := c.draftOf(""); id == "" && c.draftKey != key { // a chat not begun moves to another project
			if d := c.draft.Peek(); d == "" && len(c.files.Peek()) == 0 {
				c.open("")
			} else {
				c.keepUnder(key)
			}
		}
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if id := rc.Query(t, "m"); id != "" {
			c.seek(id)
		}
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if id := rc.Query(t, "skill"); rc.PeekQuery("c") == "" {
			c.skill.Set(id)
		}
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		_, _, _ = rc.Query(t, "p"), rc.Query(t, "show"), rc.Query(t, "view")
		c.refresh()
	})
	// A closed canvas stays in its panel until the panel has slid away.
	shown := rx.New(rc.PeekQuery("a"))
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if id := rc.Query(t, "a"); id != "" {
			shown.Set(id)
			return
		}
		rx.After(ctx, 600*time.Millisecond, func() {
			if rc.PeekQuery("a") == "" {
				shown.Set("")
			}
		})
	})
	c.reloadShelf()
	app.Go(ctx, func(ctx context.Context) {
		if why, err := ChatUp.Call(ctx, struct{}{}); err != nil {
			c.fail(err)
		} else if why != "" {
			c.problem.Set(why)
		}
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { // the list starts again as one types
		c.draft.Get(t)
		c.slashAt.Set(0)
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { c.guess(t) })
	chatHooks(ctx, c)
	c.followDevice(ctx, mode)
	c.followLockdown(ctx)
	c.minded(ctx)
	c.keepDrafts(ctx)
	c.listen(ctx)
	flag := func(key, value, attr string) h.Item {
		return h.BindAttr(attr, func(t *rx.Track) string {
			if rc.Query(t, key) == value {
				return value
			}
			return ""
		})
	}
	look := func(attr, key string) h.Item {
		return h.BindAttr(attr, func(t *rx.Track) string { return c.shelf.Get(t).Prefs.Look[key] })
	}
	rx.AfterCommit(ctx, func() { chat.Set(c) }) // the header's part of it
	return h.Div(chatShell.Sheet(), h.Attr("data-ec", "chat"), flag("list", "hidden", "data-list"),
		look("data-font", "font"), look("data-size", "size"), look("data-accent", "accent"),
		h.On("dragover", func(e h.Event) { e.PreventDefault() }), h.On("drop", c.dropFiles),
		h.BindAttr("data-doc", func(t *rx.Track) string {
			if rc.Query(t, "a") != "" {
				return "open"
			}
			return ""
		}),
		h.BindAttr("data-full", func(t *rx.Track) string {
			if c.docFull.Get(t) {
				return "yes"
			}
			return ""
		}),
		h.BindAttr("data-drawer", func(t *rx.Track) string {
			if c.drawer.Get(t) {
				return "open"
			}
			return ""
		}),
		h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" && c.drawer.Peek() {
				c.drawer.Set(false)
			} else if e.Key() == "Escape" && c.cut.pick.Peek() && !c.cut.open.Peek() {
				c.stopPicking()
			}
		}),
		h.BindAttr("data-picking", func(t *rx.Track) string {
			if c.cut.pick.Get(t) {
				return "yes"
			}
			return ""
		}),
		micMold(),
		h.Delegate("click", picSelector, c.openProse),
		h.Delegate("click", `a[data-file]`, c.openPlace),
		h.Delegate("click", blockSelector, c.blockDo),
		c.citation(),
		c.cutDialog(ctx, theme),
		c.pop.node(ctx, theme, widgets.WidthMd),
		c.popWide.node(ctx, theme, widgets.WidthFull),
		c.pics.node(ctx),
		c.bells(),
		h.Div(chatOut.Sheet(), h.If(c.dropping.Get, func(context.Context) h.Node {
			return h.Div(chatDropping.Sheet(), h.Attr("aria-hidden", "true"), h.T("Drop to add to your message"))
		})),
		c.sidebar(ctx),
		h.Div(chatVeil.Sheet(), h.Attr("data-ec", "veil"), h.Attr("aria-hidden", "true"), h.OnClick(func(h.Event) { c.drawer.Set(false) })),
		h.Div(chatMain.Sheet(),
			h.Main(chatCol.Sheet(), h.ID("main"), h.TabIndex(-1),
				h.Key(func(t *rx.Track) string { return rc.Query(t, "view") }, func(ctx context.Context, view string) h.Node {
					if view != "" {
						return h.Div(chatScroll.Sheet(), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", "Panel"), h.Ref(c.panelTop), h.On("scroll", func(h.Event) {
							if c.panelList != nil {
								c.panelList()
							}
						}), h.Div(chatThread.Sheet(), hue(placeHue[view]), c.panel(ctx, view)))
					}
					return h.Div(chatTalk.Sheet(), c.findBar(ctx),
						h.Div(chatScroll.Sheet(), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", "Conversation"), h.Ref(c.scroll),
							h.On("scroll", func(h.Event) { c.scrolled() }),
							h.OnMount(func(ctx context.Context, _ *h.ElRef) {
								if m := rc.PeekQuery("m"); m != "" && c.loaded != "" {
									c.seek(m) // back from a panel
									return
								}
								c.toEnd()
								if !touchOnly() {
									rx.After(ctx, 80*time.Millisecond, func() {
										if !menuOpen() {
											c.box.Focus()
										}
									})
								}
							}),
							h.Div(h.IfElse(c.shut.Get, c.shutPane, c.thread))),
						c.composer(ctx),
					)
				}),
			),
		),
		h.Div(chatSheet.Sheet(), h.Attr("data-ec", "doc"), h.BindAttr("role", func(t *rx.Track) string {
			if c.docFull.Get(t) {
				return "main"
			}
			return ""
		}), h.BindAttr("inert", func(t *rx.Track) string {
			if rc.Query(t, "a") == "" {
				return "inert"
			}
			return ""
		}), h.Key(shown.Get, func(ctx context.Context, id string) h.Node {
			if id == "" {
				return h.Div()
			}
			if id == draftCanvas {
				return c.draftPanel(ctx)
			}
			return c.canvas(ctx, id)
		})),
	)
}

// go changes the address: each pair is a parameter and its value, "" to
// drop it. Everything else stays.
func (c *chatState) address(pairs ...string) string {
	q := url.Values{}
	for _, k := range chatParams {
		if v := c.rc.PeekQuery(k); v != "" {
			q.Set(k, v)
		}
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			q.Del(pairs[i])
		} else {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	if q.Get("view") != "notebook" {
		q.Del("k")
		q.Del("e")
	}
	if s := q.Encode(); s != "" {
		return "/chat?" + s
	}
	return "/chat"
}

func (c *chatState) nav(pairs ...string) {
	c.rc.Navigate(c.address(pairs...), router.WithScroll(false))
}

// tidy is nav without a step in the history.
func (c *chatState) tidy(pairs ...string) {
	c.rc.Navigate(c.address(pairs...), router.WithReplace(), router.WithScroll(false))
}

// newChat starts afresh, in the project on screen if there is one.
func (c *chatState) newChat(pairs ...string) {
	c.drawer.Set(false)
	c.nav(append([]string{"c", "", "m", "", "view", "", "s", "", "a", "", "v", "", "temp", "", "skill", ""}, pairs...)...)
	c.focusBox(c.ctx)
}

func (c *chatState) openChat(id string) {
	c.drawer.Set(false)
	c.nav("c", id, "m", "", "view", "", "s", "", "a", "", "v", "", "temp", "", "skill", "")
}

// open loads the conversation the address names.
func (c *chatState) open(id string) {
	c.keepDraft()
	c.loudOpen(id)
	c.conv = id
	c.opening++
	c.unwatch()
	n := c.opening
	next := c.nextDraft
	c.nextDraft = ""
	if v := strings.TrimSpace(c.rc.PeekQuery("ask")); v != "" { // a link can write the message, but not send it
		if id == "" {
			next = cutRunes(v, 20_000)
			c.say("This came with the link. Read it before you send it.")
		}
		c.tidy("ask", "")
	}
	c.useDraft("", ChatUnsent{Text: next})
	c.problem.Set("")
	c.editing.Set("")
	c.queued.Set([]ChatWaiting{})
	c.drafting.Set(drafting{})
	c.temp.Set(id == "" && c.rc.PeekQuery("temp") == "1")
	c.live.Set(false)
	c.bare.Set(id == "")
	c.stopPicking()
	c.shut.Set(false)
	c.away.Set(false)
	c.info.Set(ChatItem{})
	c.loaded = ""
	if id == "" {
		c.title.Set("")
		c.turns.Set([]ChatTurn{})
		c.by.Set(ChatSide{})
		c.docs.Set([]ChatDocRef{})
		c.skill.Set(c.rc.PeekQuery("skill"))
		key := c.draftOf("")
		c.sendIt()
		app.Go(c.ctx, func(ctx context.Context) {
			d := ChatUnsent{Key: key}
			if key != "" {
				d, _ = ChatDraft.Call(ctx, key)
			}
			if n != c.opening {
				return
			}
			if c.draft.Peek() == "" && len(c.files.Peek()) == 0 {
				c.useDraft(key, d)
			} else { // the reader was quicker
				c.draftKey = key
			}
		})
		return
	}
	saving := c.savingDraft
	app.Go(c.ctx, func(ctx context.Context) {
		c.draftSaved(ctx, saving)
		th, err := ChatOpen.Call(ctx, id)
		if n != c.opening {
			return
		}
		if err != nil {
			c.turns.Set([]ChatTurn{})
			c.title.Set("")
			if c.shut.Set(statusOf(err) == 423); !c.shut.Peek() {
				c.fail(err)
			}
			return
		}
		c.follow = true
		c.loaded = id
		c.show(th)
		if th.Project != "" && !c.folded(rx.Untracked(), "p:"+th.Project) {
			c.fold("p:"+th.Project, true) // so that the list shows where it is
		}
		if c.draft.Peek() == "" && len(c.files.Peek()) == 0 {
			c.useDraft(id, th.Draft)
		} else {
			c.draftKey = id
		}
		if m := c.rc.PeekQuery("m"); m != "" {
			c.seek(m)
		} else {
			c.toEnd()
		}
		if c.rc.PeekQuery("a") == draftCanvas {
			c.tidy("a", th.Canvas, "v", "")
		}
		if th.Canvas != "" && c.rc.PeekQuery("a") == "" && c.rc.PeekQuery("view") == "" && wide() {
			c.tidy("a", th.Canvas, "v", "") // as it was left
		}
		if c.live.Peek() {
			c.watch()
		}
	})
}

// show puts a thread on screen; a last turn still running becomes the live
// one.
func (c *chatState) show(th ChatThread) {
	turns, running := th.Turns, false
	if n := len(turns); n > 0 && turns[n-1].Status == "running" {
		c.steps.Set(turns[n-1].Steps) // watch starts these again from the top
		running, turns = true, turns[:n-1]
	}
	c.title.Set(th.Title)
	c.info.Set(th.ChatItem)
	c.temp.Set(th.Temp)
	if th.By != nil {
		c.by.Set(*th.By)
	} else {
		c.by.Set(ChatSide{})
	}
	c.queued.Set(th.Queue)
	c.docs.Set(th.Docs)
	if th.Effort != "" {
		c.effort.Set(th.Effort)
	}
	c.style.Set(th.Style)
	c.skill.Set(th.Skill)
	c.off.Set(th.Off)
	c.turns.Set(fillStubs(turns, c.turns.Peek()))
	c.bare.Set(len(th.Turns) == 0)
	c.live.Set(running)
	if n := len(th.Turns); n > 0 && !running && !th.Turns[n-1].Mine {
		c.voiceTurn(th.Turns[n-1]) // it may have been over before anyone could watch it
		c.loudTurn(th.Turns[n-1])
	}
}

func (c *chatState) atEnd() bool {
	return c.scroll.ScrollHeight()-c.scroll.ScrollTop()-c.scroll.ClientHeight() < 90
}

// scrolled follows the newest text again at the end, and stops when the
// reader scrolls up. (Growing text also moves the end away; that is not the
// reader.)
func (c *chatState) scrolled() {
	top := c.scroll.ScrollTop()
	if c.atEnd() {
		c.follow = true
	} else if top < c.lastTop-1 {
		c.follow = false
	}
	c.away.Set(c.scroll.ScrollHeight()-top-c.scroll.ClientHeight() > 400)
	c.lastTop = top
	c.told.scrolled()
	c.relight()
}

func (c *chatState) toEnd() {
	c.follow = true
	rx.AfterCommit(c.ctx, func() { c.scroll.SetScrollTop(c.scroll.ScrollHeight()) })
}

// focusBox puts the cursor in the message box, except on phones, where the
// keyboard would cover the page.
func (c *chatState) focusBox(ctx context.Context) {
	if !touchOnly() {
		rx.After(ctx, 80*time.Millisecond, c.box.Focus)
	}
}

// fail shows an error above the message box.
func (c *chatState) fail(err error) {
	if statusOf(err) == 401 {
		c.rc.Navigate("/admin/login?next=" + url.QueryEscape(c.address()))
		return
	}
	if errors.Is(err, context.Canceled) {
		return // what asked for it has gone
	}
	c.problem.Set(messageOf(err))
}

// say shows a short confirmation for a while.
func (c *chatState) say(s string) {
	c.notice.Set(s)
	rx.After(c.ctx, 4*time.Second, func() {
		if c.notice.Peek() == s {
			c.notice.Set("")
		}
	})
}

// do runs a call and then fn, or shows what went wrong.
func do[In, Out any](c *chatState, a *rpc.ActionDef[In, Out], in In, fn func(Out)) {
	c.problem.Set("")
	app.Go(c.ctx, func(ctx context.Context) {
		out, err := a.Call(ctx, in)
		if err != nil {
			c.fail(err)
			return
		}
		if fn != nil {
			fn(out)
		}
	})
}

func (c *chatState) reloadShelf() {
	app.Go(c.ctx, func(ctx context.Context) {
		if l, err := ChatShelf.Call(ctx, struct{}{}); err == nil {
			c.shelf.Set(l)
		}
	})
}

// refresh reloads the list for the current search, project or archive.
func (c *chatState) refresh() {
	c.find++
	n := c.find
	in := c.filter()
	c.loadProjects()
	if same := in.Q + "\x00" + c.rc.PeekQuery("show"); same == c.listed {
		in.Limit = len(c.items.Peek()) // as far as the reader has scrolled
	} else {
		c.listed = same
		c.side.SetScrollTop(0)
	}
	app.Go(c.ctx, func(ctx context.Context) {
		l, err := ChatList.Call(ctx, in)
		if n != c.find {
			return
		}
		if err == nil {
			c.more = l.More
			c.items.Set(l.Items)
		} else if in.Locked && statusOf(err) == 423 { // the ten minutes are over
			c.more = false
			c.items.Set([]ChatItem{})
			c.tidy("show", "")
		}
	})
}

func (c *chatState) filter() ChatListIn {
	show := c.rc.PeekQuery("show")
	return ChatListIn{Q: c.query.Peek(), Archived: show == "archived", Locked: show == "locked", Loose: c.query.Peek() == "" && show == "", Limit: listPage}
}

// listPage is how many chats the list loads at a time.
const listPage = 100

// moreChats loads the next page when the reader comes near the end.
func (c *chatState) moreChats(_, to int) {
	l := c.items.Peek()
	if !c.more || len(l) == 0 || to < len(l)-20 || c.plain(rx.Untracked()) && c.shutTo(rx.Untracked())("chats") {
		return
	}
	c.more = false // until this answers
	n, in := c.find, c.filter()
	in.After = l[len(l)-1].ID
	app.Go(c.ctx, func(ctx context.Context) {
		next, err := ChatList.Call(ctx, in)
		if n != c.find {
			return
		}
		if err != nil {
			c.more = true
			return
		}
		c.more = next.More
		c.items.Update(func(l []ChatItem) []ChatItem {
			have := map[string]bool{}
			for _, it := range l {
				have[it.ID] = true
			}
			l = append([]ChatItem{}, l...)
			for _, it := range next.Items {
				if !have[it.ID] {
					l = append(l, it)
				}
			}
			return l
		})
	})
}

// watch follows the running reply. Werks v1.27.1 (#287) auto-reconnects
// streams by default, so we opt into SingleAttempt here: watchReply replays
// from the top without LastEventID, so silent reconnection would duplicate
// streamed text. Our OnDone loop calls ChatOpen to reconcile and restarts
// watch cleanly, waking early on browser online events via watchWake.
func (c *chatState) watch() {
	conv, opened, finished, fresh := c.conv, c.opening, false, true
	here := func() bool { return c.conv == conv && c.opening == opened }
	ctx, cancel := context.WithCancel(c.ctx)
	c.unwatch()
	c.unwatch = cancel
	ChatWatch.SubscribeWith(ctx, conv, func(p ChatPatch) {
		if p.Done != nil && p.Title != "" {
			c.items.Update(func(l []ChatItem) []ChatItem {
				l = append([]ChatItem{}, l...)
				for i := range l {
					if l[i].ID == conv {
						l[i].Title, l[i].Running = p.Title, false
					}
				}
				return l
			})
		}
		if !here() {
			cancel()
			return
		}
		if !finished {
			c.hear(false) // the events come with the reply
		}
		switch {
		case p.Event != nil:
			if !finished {
				c.heard(*p.Event)
			}
			return
		case p.Done == nil && p.Kind == "": // only says it is still there
			return
		case p.Done != nil:
			c.title.Set(p.Title)
			c.info.Update(func(it ChatItem) ChatItem { it.Title = p.Title; return it })
			if finished { // the name is known now, and what could be said next
				if len(p.Done.Ideas) > 0 {
					c.turns.Update(func(l []ChatTurn) []ChatTurn {
						l = append([]ChatTurn{}, l...)
						for i := range l {
							if l[i].ID == p.Done.ID {
								l[i].Ideas = p.Done.Ideas
							}
						}
						return l
					})
				}
			} else {
				finished = true
				c.hear(true)
				c.turns.Update(func(l []ChatTurn) []ChatTurn { return append(append([]ChatTurn{}, l...), *p.Done) })
				c.live.Set(false)
				for _, s := range p.Done.Steps { // a quick reply comes without its parts
					if s.Tool != nil && s.Tool.Doc != nil && s.Tool.Status == "done" {
						c.wrote(*s.Tool.Doc)
					}
				}
				c.endDraft()
				c.replied(*p.Done)
			}
		default:
			c.steps.Update(func(l []ChatStep) []ChatStep {
				if fresh {
					fresh, l = false, nil
				}
				l = append([]ChatStep{}, l...)
				for len(l) <= p.Step {
					l = append(l, ChatStep{})
				}
				s := &l[p.Step]
				s.Kind, s.MS = p.Kind, p.MS
				switch p.Kind {
				case "think", "note", "said":
					s.Text += p.Think
					if len(p.Files) > 0 {
						s.Files = p.Files
					}
				case "text":
					s.Blocks = append(append([]string{}, s.Blocks[:min(p.From, len(s.Blocks))]...), p.Blocks...)
				case "tool":
					if p.Tool == nil {
						s.Tool = c.write(s.Tool, p)
						break
					}
					s.Tool = p.Tool
					if p.Tool != nil && p.Tool.Doc != nil && p.Tool.Status == "done" {
						c.wrote(*p.Tool.Doc)
					}
				}
				return l
			})
		}
		if c.follow {
			c.toEnd()
		}
	}, nil, rpc.SingleAttempt(), rpc.OnDone(func(rpc.StreamResult) {
		if finished || c.ctx.Err() != nil {
			return
		}
		if ctx.Err() == nil || !here() {
			c.hear(true)
		}
		if ctx.Err() != nil || !here() {
			return
		}
		const (
			reconnFirst = time.Second
			reconnMax   = 15 * time.Second
			banner      = "Connection dropped — reconnecting…"
		)
		app.Go(ctx, func(ctx context.Context) {
			wait, shown := reconnFirst, false
			defer func() {
				if shown && here() && c.ctx.Err() == nil && c.problem.Peek() == banner {
					c.problem.Set("")
				}
			}()
			for {
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-c.watchWake:
					timer.Stop()
					wait = reconnFirst
				case <-ctx.Done():
					timer.Stop()
					return
				}
				if finished || ctx.Err() != nil || !here() {
					return
				}
				th, err := ChatOpen.Call(ctx, conv)
				if finished || ctx.Err() != nil || !here() {
					return
				}
				if err != nil {
					if statusOf(err) == 401 {
						c.fail(err)
						return
					}
					if !shown {
						c.problem.Set(banner)
						shown = true
					}
					wait = min(wait*2, reconnMax)
					continue
				}
				if c.problem.Peek() == banner {
					c.problem.Set("")
				}
				shown = false
				c.show(th)
				if c.live.Peek() {
					c.watch()
				}
				return
			}
		})
	}))
}

// wrote opens a document the reply has just written, once per document.
func (c *chatState) wrote(d ChatDocRef) {
	known := false
	if c.docErr.Peek().ID == d.ID {
		c.docErr.Set(pageErr{}) // it was about the version before
	}
	c.docs.Update(func(l []ChatDocRef) []ChatDocRef {
		l = append([]ChatDocRef{}, l...)
		for i := range l {
			if l[i].ID == d.ID {
				l[i], known = d, true
			}
		}
		if !known {
			l = append(l, d)
		}
		return l
	})
	c.drafting.Set(drafting{})
	if a := c.rc.PeekQuery("a"); !known && !d.Inline && wide() || a == d.ID || a == draftCanvas {
		c.tidy("a", d.ID, "v", "")
	}
}

// replied runs when a reply ends: it notifies, and sends what was queued.
func (c *chatState) replied(t ChatTurn) {
	c.refresh()
	for k := range c.unfolded {
		if strings.HasPrefix(k, "live ") {
			delete(c.unfolded, k)
		}
	}
	c.voiceTurn(t)
	c.loudTurn(t)
	notifyReply(c.title.Peek(), t.Text)
	for _, s := range t.Steps {
		if s.Tool != nil && (s.Tool.Doc != nil || slices.Contains([]string{"remember", "forget", "save_task", "delete_task", "save_skill"}, s.Tool.Name)) {
			c.reloadShelf()
			break
		}
	}
	if len(c.queued.Peek()) > 0 {
		c.sync() // the server has sent the next one
	}
}

// answered shows a reply that has just been asked for.
func (c *chatState) answered(conv string) {
	c.askedHere(conv, false)
	if conv != c.conv {
		c.tidy("c", conv, "temp", "", "skill", "", "view", "")
	} else {
		c.tidy("m", "")
		c.open(conv)
	}
	c.refresh()
}

// send posts a message with the settings on screen.
// lost runs if the message doesn't go.
func (c *chatState) send(in ChatSendIn, then func(), lost ...func()) {
	fail := func(problem string) {
		if problem != "" {
			c.problem.Set(problem)
		}
		for _, f := range lost {
			f()
		}
	}
	if c.sending || c.upload.Peek() > 0 || strings.TrimSpace(in.Text) == "" && len(in.Files) == 0 {
		fail("")
		return
	}
	if c.conv != "" && c.loaded != c.conv {
		fail("This chat is still opening. Try again in a moment.")
		return
	}
	if c.live.Peek() && !in.Queue {
		fail("A reply is still being written. Stop it first, then send this.")
		return
	}
	if c.hearing.Peek() {
		c.hearing.Set(false)
		stopListening()
	}
	in.TZ = localZone()
	in.Conv, in.Effort, in.Style, in.Off, in.Skill = c.conv, c.effort.Peek(), c.style.Peek(), c.off.Peek(), c.skill.Peek()
	if c.conv == "" {
		in.Project, in.Temp, in.Personal = c.rc.PeekQuery("p"), c.rc.PeekQuery("temp") == "1", c.personal.Peek()
	}
	c.sending = true
	c.problem.Set("")
	opened, waits := c.opening, c.live.Peek()
	app.Go(c.ctx, func(ctx context.Context) {
		conv, err := ChatSend.Call(ctx, in)
		c.sending = false
		if err != nil {
			c.fail(err)
			fail("")
			return
		}
		if opened != c.opening { // another chat is on screen by now
			c.refresh()
			return
		}
		if then != nil {
			then()
		}
		if waits {
			c.askedHere(conv, true)
			c.sync()
			return
		}
		c.answered(conv)
	})
}

func (c *chatState) sendDraft() {
	parent := ""
	if l := c.turns.Peek(); len(l) > 0 {
		parent = l[len(l)-1].ID
	}
	var ids []string
	for _, f := range c.files.Peek() {
		ids = append(ids, f.ID)
	}
	c.send(ChatSendIn{Parent: parent, Text: c.draft.Peek(), Quote: c.quote.Peek(), Files: ids, ChatWay: c.way(), Queue: c.live.Peek()}, func() {
		c.draft.Set("")
		c.quote.Set("")
		c.files.Set([]ChatFile{})
		c.setWay(ChatWay{})
		c.keepDraft()
	})
}

// retry asks for another version of a reply, with the settings on screen.
func (c *chatState) retry(reply, hint string) {
	if c.live.Peek() || c.sending {
		return
	}
	in := ChatRetryIn{Reply: reply, Effort: c.effort.Peek(), Style: c.style.Peek(), Off: c.off.Peek(), Skill: c.skill.Peek(), Hint: hint}
	if hint == "think" {
		in.Hint, in.Effort = "", "xhigh"
	}
	do(c, ChatRetry, in, c.answered)
}

// attach uploads files and gives each one to add.
func (c *chatState) attach(files []device.File, fields map[string]string, add func(ChatFile)) {
	for _, f := range files {
		if recorded(f) {
			c.openRecording(f)
			continue
		}
		c.upload.Update(func(n int) int { return n + 1 })
		app.Go(c.ctx, func(ctx context.Context) {
			defer c.upload.Update(func(n int) int { return n - 1 })
			v, err := ChatAttach.Call(ctx, multipart(f), fields, nil)
			if err != nil {
				c.problem.Set(f.Name + ": " + messageOf(err))
				return
			}
			add(v)
		})
	}
}

// dropFiles attaches what is dropped anywhere on the page.
func (c *chatState) dropFiles(e h.Event) {
	e.PreventDefault()
	c.dropping.Set(false)
	f, dirs := device.FilesFromDrop(e), droppedFolders()
	for _, d := range dirs {
		c.attachFolder(d, nil, c.addFile)
		f = slices.DeleteFunc(f, func(f device.File) bool { return f.Name == d.name })
	}
	if c.attach(f, nil, c.addFile); len(f)+len(dirs) > 0 {
		if c.rc.PeekQuery("view") != "" {
			c.say("Added to the message you're writing.")
		}
	}
}

func multipart(f device.File) rpc.MultipartFile {
	mf := rpc.MultipartFile{Field: "file", Filename: f.Name, ContentType: f.Type, Size: f.Size, Body: f.Reader()}
	if b, ok := f.JSBlob(); ok {
		mf.Blob = b
	}
	return mf
}

// addFile attaches to the message being written.
func (c *chatState) addFile(v ChatFile) {
	c.files.Update(func(l []ChatFile) []ChatFile { return append(append([]ChatFile{}, l...), v) })
}

// pastedName calls a pasted text by its first words, so that several can be
// told apart, by the owner and by the model.
func pastedName(text string) string {
	l := strings.FieldsFunc(cutRunes(strings.TrimSpace(text), 300), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’' && r != '-'
	})
	name := strings.Trim(strings.Join(l[:min(len(l), 6)], " "), "-' ")
	if name = cutRunes(name, 40); name == "" {
		name = "text"
	}
	return "Pasted text (" + name + ").txt"
}

// pasteFile attaches a long text that was pasted, instead of putting it in
// the box.
func (c *chatState) pasteFile(text string) {
	name := pastedName(text)
	for n := 2; slices.ContainsFunc(c.files.Peek(), func(f ChatFile) bool { return f.Name == name }); n++ {
		name = strings.TrimSuffix(pastedName(text), ").txt") + " " + strconv.Itoa(n) + ").txt"
	}
	c.upload.Update(func(n int) int { return n + 1 })
	app.Go(c.ctx, func(ctx context.Context) {
		defer c.upload.Update(func(n int) int { return n - 1 })
		v, err := ChatAttach.Call(ctx, rpc.MultipartFile{Field: "file", Filename: name, ContentType: "text/plain", Size: int64(len(text)), Body: strings.NewReader(text)}, nil, nil)
		if err != nil {
			c.fail(err)
			return
		}
		c.long[v.ID] = text
		c.addFile(v)
	})
}

func photosIn(l []ChatFile) (ids []string) {
	for _, f := range l {
		if f.Image {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

// joinPhotos swaps the attached pictures for one PDF with a page for each,
// for paper that was photographed page by page.
func (c *chatState) joinPhotos() {
	ids := photosIn(c.files.Peek())
	c.upload.Update(func(n int) int { return n + 1 })
	app.Go(c.ctx, func(ctx context.Context) {
		defer c.upload.Update(func(n int) int { return n - 1 })
		f, err := ChatJoinPhotos.Call(ctx, ids)
		if err != nil {
			c.fail(err)
			return
		}
		c.files.Update(func(l []ChatFile) []ChatFile {
			return append(slices.DeleteFunc(slices.Clone(l), func(f ChatFile) bool { return slices.Contains(ids, f.ID) }), f)
		})
		c.say("The pictures are one PDF now.")
	})
}

// unfile puts a pasted text back in the box.
func (c *chatState) unfile(f ChatFile) {
	c.dropFile(f.ID)
	c.draft.Update(func(s string) string { return strings.TrimLeft(s+"\n"+c.long[f.ID], "\n") })
	c.box.Focus()
}

func (c *chatState) dropFile(id string) {
	c.files.Update(func(l []ChatFile) []ChatFile {
		return slices.DeleteFunc(slices.Clone(l), func(f ChatFile) bool { return f.ID == id })
	})
}

// hideList folds the list away on wide screens, or brings it back. Focus
// follows to the button that undoes it, once the fold has finished.
func (c *chatState) hideList(on bool) {
	next, v := c.hideBtn, ""
	if on {
		next, v = c.showBtn, "hidden"
	}
	c.tidy("list", v)
	rx.After(c.ctx, 350*time.Millisecond, next.Focus)
}

// ---- The list ---------------------------------------------------------------------

type chatRow struct {
	Item  ChatItem
	Head  string // a heading above this row
	Fold  string // a heading that folds what is under it, and no chat
	Group string // where it can be moved about: pinned, project:ID or chats
	Spot  string // the first and last of a group can't go further: first, last or only
}

// KeyString makes a row a list key: any change redraws it.
func (r chatRow) KeyString() string {
	i := r.Item
	return strings.Join([]string{i.ID, i.Title, r.Head, strconv.FormatBool(i.Pinned), strconv.FormatBool(i.Running), strconv.FormatBool(i.Unread), i.Project, r.Fold, r.Group, r.Spot}, "\x00")
}

// chatRows puts pinned chats first and dates the rest. shut says which part
// is folded; without it nothing folds or moves.
func chatRows(items []ChatItem, now time.Time, shut func(string) bool) []chatRow {
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()) }
	var pinned, rest []chatRow
	last := ""
	for _, it := range items {
		if it.Pinned {
			r := chatRow{Item: it}
			if shut != nil {
				r.Group = "pinned"
			} else if len(pinned) == 0 {
				r.Head = "Pinned"
			}
			pinned = append(pinned, r)
			continue
		}
		ago := int(day(now).Sub(day(time.Unix(it.At, 0).In(now.Location()))).Hours()/24 + 0.5)
		label := "Older"
		switch {
		case ago <= 0:
			label = "Today"
		case ago == 1:
			label = "Yesterday"
		case ago < 7:
			label = "This week"
		case ago < 30:
			label = "This month"
		}
		r := chatRow{Item: it}
		if label != last {
			r.Head, last = label, label
		}
		if shut != nil {
			r.Group = "chats"
		}
		rest = append(rest, r)
	}
	if shut == nil {
		return append(pinned, rest...)
	}
	spots(pinned)
	var out []chatRow
	for _, part := range []struct {
		name string
		rows []chatRow
	}{{"Pinned", pinned}, {"Chats", rest}} {
		if len(part.rows) == 0 {
			continue
		}
		out = append(out, chatRow{Fold: part.name, Group: strings.ToLower(part.name)})
		if !shut(strings.ToLower(part.name)) {
			out = append(out, part.rows...)
		}
	}
	return out
}

func spots(l []chatRow) {
	for i := range l {
		switch first, last := i == 0, i == len(l)-1; {
		case first && last:
			l[i].Spot = "only"
		case first:
			l[i].Spot = "first"
		case last:
			l[i].Spot = "last"
		}
	}
}

func (c *chatState) projectName(t *rx.Track) string {
	id := c.rc.Query(t, "p")
	for _, p := range c.shelf.Get(t).Projects {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

func (c *chatState) sidebar(ctx context.Context) h.Node {
	rows := rx.NewMemoEqual(ctx, never, func(t *rx.Track) []chatRow {
		if !c.plain(t) {
			return chatRows(c.items.Get(t), time.Now(), nil)
		}
		c.folds.Get(t)
		return chatRows(c.items.Get(t), time.Now(), c.shutTo(t))
	})
	chats := &longList[chatRow]{
		scroll: c.side, items: rows.Get, space: gapChats.Sheet(), near: c.moreChats,
		key: func(r chatRow) string {
			if r.Fold != "" {
				return "fold " + r.Fold
			}
			return r.Item.ID
		},
		same: func(a, b chatRow) bool { return a.KeyString() == b.KeyString() },
		guess: func(r chatRow, _ float64) float64 {
			if r.Fold != "" {
				return 44
			}
			if r.Head != "" {
				return 88
			}
			return 38
		},
		draw: func(ctx context.Context, row rx.Read[longPart[chatRow]]) h.Node {
			return h.Div(h.Key(func(t *rx.Track) chatRow { return row.Get(t).Row }, func(ctx context.Context, r chatRow) h.Node { return c.row(ctx, r) }))
		},
	}
	place := func(label, view string, more ...h.Item) h.Node {
		return h.Li(h.Group(more...), h.A(chatPlace.Sheet(), h.Attr("data-ec", "place"), hue(placeHue[view]), h.Href("/chat?view="+view), h.BindAttr("aria-current", func(t *rx.Track) string {
			if c.rc.Query(t, "view") == view {
				return "page"
			}
			return ""
		}), h.OnClick(func(e h.Event) {
			if plainClick(e) {
				e.PreventDefault()
				c.drawer.Set(false)
				c.nav("view", view, "a", "", "v", "")
			}
		}), h.T(label)))
	}
	return h.Nav(chatSide.Sheet(), h.Attr("data-ec", "chats"), h.Attr("aria-label", "Chats"),
		h.Div(chatSideTop.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("New chat"), Leading: cue("plus"), Variant: kit.Secondary, Block: true, OnClick: func() { c.newChat() }}),
			h.Span(chatOnlyNarrow.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Close the list"), IconOnly: true, Leading: cue("close"), Variant: kit.Ghost, OnClick: func() { c.drawer.Set(false) }})),
			h.Span(chatOnlyWide.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Hide chats"), IconOnly: true, Leading: cue("panel"), Variant: kit.Ghost,
				OnClick: func() { c.hideList(true) }, Common: kit.Common{Attrs: []h.Item{h.Ref(c.hideBtn), h.Attr("title", "Hide chats")}}})),
		),
		h.Div(h.Attr("data-ec", "chat-find"), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Search chats"), HideLabel: true, Name: "q", Kind: kit.KindSearch, Value: c.query, Placeholder: kit.Lit("Search chats"), Clearable: true,
			Common: kit.Common{Attrs: []h.Item{h.Ref(c.findBox)}}, OnInput: func(string) { c.refresh() },
			OnChange: func(s string) { c.tidy("q", s); c.refresh() }})),
		h.Div(chatList.Sheet(), h.Ref(c.side), h.On("scroll", func(h.Event) { chats.scrolled() }),
			h.Div(h.If(func(t *rx.Track) bool {
				return c.rc.Query(t, "show") != ""
			}, func(ctx context.Context) h.Node {
				return h.Div(chatFilter.Sheet(), h.Span(h.Text(func(t *rx.Track) string {
					if c.rc.Query(t, "show") == "locked" {
						return "Locked chats"
					}
					return "Archived chats"
				})), c.small(ctx, "Show all", func() { c.nav("show", "") }))
			})),
			h.Div(h.If(func(t *rx.Track) bool { return c.query.Get(t) != "" }, func(ctx context.Context) h.Node {
				return c.small(ctx, "Search everything", func() {
					c.drawer.Set(false)
					c.nav("view", "search", "s", c.query.Peek(), "a", "", "v", "")
				})
			})),
			c.keptAtHand(ctx),
			c.sideProjects(ctx),
			chats.node(ctx),
			h.Div(h.If(func(t *rx.Track) bool { return len(c.items.Get(t)) == 0 }, func(context.Context) h.Node {
				return h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
					if c.query.Get(t) != "" {
						return "Nothing matches."
					}
					return "Your chats will be listed here."
				}))
			})),
		),
		h.Ul(chatPlaces.Sheet(), place("Search", "search"), place("All chats", "chats"), place("Projects", "projects"), place("Canvases", "documents"), place("Skills", "skills"), place("Calendar", "calendar"), place("Notebook", "notebook"), place("Tasks", "tasks"), place("Study", "study", h.BindAttr("hidden", func(t *rx.Track) string {
			if c.shelf.Get(t).Decks > 0 || c.rc.Query(t, "view") == "study" {
				return ""
			}
			return "hidden"
		})), place("Files", "files"), place("Memory", "memory"), place("Settings", "settings")),
	)
}

func plainClick(e h.Event) bool {
	return e.Button() == 0 && !e.CtrlKey() && !e.MetaKey() && !e.ShiftKey()
}

func (c *chatState) row(ctx context.Context, r chatRow) h.Node {
	if r.Fold != "" {
		return h.Div(c.dropHere(r.Group, ""), c.foldHead(r.Fold, strings.ToLower(r.Fold)))
	}
	it := r.Item
	mode := rx.New("") // "", rename or naming
	return h.Div(c.movable(moving{ID: it.ID, Group: r.Group}), c.dropHere(r.Group, it.ID),
		h.WhenItem(r.Head != "", h.H2(chatDay.Sheet(), h.T(r.Head))),
		h.IfElse(func(t *rx.Track) bool { return mode.Get(t) != "" }, func(ctx context.Context) h.Node {
			if mode.Peek() == "naming" {
				return h.P(chatNaming.Sheet(), h.Attr("role", "status"), h.Attr("data-busy", "yes"), signature(ctx), h.Span(h.T("Finding a better name…")))
			}
			name, ref := rx.New(it.Title), &h.ElRef{}
			app.Go(ctx, func(context.Context) { ref.Focus() })
			return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("New name"), Name: "name", Value: name, OnChange: func(string) {
				if mode.Peek() == "" {
					return
				}
				mode.Set("")
				if t := strings.TrimSpace(name.Peek()); t != "" && t != it.Title {
					c.edit(ChatEditIn{Do: "rename", ID: it.ID, Value: t})()
				}
			}, Common: kit.Common{Attrs: []h.Item{h.Ref(ref), h.OnKeyDown(func(e h.Event) {
				if e.Key() == "Escape" {
					mode.Set("")
				}
			})}}})
		}, func(ctx context.Context) h.Node {
			return h.Div(chatRowBox.Sheet(), h.Attr("data-ec", "chat-row"),
				h.A(chatLink.Sheet(), h.Href("/chat?c="+url.QueryEscape(it.ID)), h.BindAttr("aria-current", func(t *rx.Track) string {
					if c.rc.Query(t, "c") == it.ID && c.rc.Query(t, "view") == "" {
						return "page"
					}
					return ""
				}), h.OnClick(func(e h.Event) {
					if plainClick(e) {
						e.PreventDefault()
						c.openChat(it.ID)
					}
				}), h.T(it.Title),
					h.WhenItem(it.Running, h.Span(chatDot.Sheet(), h.Attr("title", "Still writing"))),
					h.WhenItem(it.Unread, h.Span(chatDot.Sheet(), partVar["cobalt"].Sheet(), h.Span(ds.SrOnly, h.T(" (new)"))))),
				h.Div(h.Key(c.projectNames, func(ctx context.Context, _ string) h.Node { // it lists the projects
					return widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Lit("Options for " + it.Title), Icon: "⋯", IconOnly: true, NoCaret: true, Variant: kit.Ghost,
						Common: kit.Common{Size: kit.SizeSm},
						Items: c.placeMenu(r, c.chatMenu(it, func() { mode.Set("rename") }, func(on bool) {
							if on {
								mode.Set("naming")
							} else {
								mode.Set("")
							}
						}))})
				})),
			)
		}),
	)
}

// confirm takes something's place until the owner decides: what is deleted
// can't be brought back. Focus starts on the safe choice.
func (c *chatState) confirm(ctx context.Context, question string, cancel, yes func()) h.Node {
	ref := &h.ElRef{}
	app.Go(ctx, func(context.Context) { ref.Focus() })
	return h.Div(chatConfirm.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", question),
		h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" {
				cancel()
			}
		}),
		h.Span(h.T(question)),
		h.Div(chatActs.Sheet(),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), Variant: kit.Danger, Common: kit.Common{Size: kit.SizeSm}, OnClick: yes}),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Keep"), Variant: kit.Ghost, OnClick: cancel, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.Ref(ref)}}})),
	)
}
