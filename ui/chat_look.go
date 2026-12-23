package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// How Glimmer answers, how the page looks, and the voice that reads.

var chatTones = []kit.Option{{Value: "", Label: kit.Lit("Plain")}, {Value: "professional", Label: kit.Lit("Professional")}, {Value: "friendly", Label: kit.Lit("Friendly")},
	{Value: "candid", Label: kit.Lit("Candid")}, {Value: "quirky", Label: kit.Lit("Quirky")}, {Value: "efficient", Label: kit.Lit("Efficient")},
	{Value: "nerdy", Label: kit.Lit("Nerdy")}, {Value: "dry", Label: kit.Lit("Dry")}}

var chatFonts = []kit.Option{{Value: "", Label: kit.Lit("The site's (Garamond)")}, {Value: "sans", Label: kit.Lit("This device's")}, {Value: "dyslexic", Label: kit.Lit("OpenDyslexic")}}

var chatSizes = []kit.Option{{Value: "small", Label: kit.Lit("Small")}, {Value: "", Label: kit.Lit("Normal")}, {Value: "large", Label: kit.Lit("Large")}, {Value: "larger", Label: kit.Lit("Larger")}}

var chatAccents = []kit.Option{{Value: "", Label: kit.Lit("None")}, {Value: "cobalt", Label: kit.Lit("Blue")}, {Value: "emerald", Label: kit.Lit("Green")}, {Value: "red", Label: kit.Lit("Red")}, {Value: "yellow", Label: kit.Lit("Yellow")}}

var chatSpeeds = []kit.Option{{Value: "0.75", Label: kit.Lit("Slow")}, {Value: "", Label: kit.Lit("Normal")}, {Value: "1.25", Label: kit.Lit("Quick")}, {Value: "1.5", Label: kit.Lit("Quicker")}, {Value: "2", Label: kit.Lit("Twice as fast")}}

func (c *chatState) personality(ctx context.Context, p ChatPrefs) h.Node {
	nick, work, tone := rx.New(p.Nick), rx.New(p.Work), rx.New(p.Tone)
	about, respond, place := rx.New(p.About), rx.New(p.Respond), rx.New(p.Place)
	dial := func(label, less, more string, v int, set func(*ChatPrefs, int)) h.Node {
		s := rx.New(strconv.Itoa(v))
		return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit(label), Value: s, Options: []kit.Option{{Value: "-1", Label: kit.Lit(less)}, {Value: "0", Label: kit.Lit("As it comes")}, {Value: "1", Label: kit.Lit(more)}},
			OnChange: func(v string) {
				n, _ := strconv.Atoi(v)
				c.prefs(func(p *ChatPrefs) { set(p, n) }, "Saved.")
			}})
	}
	ideas := rx.New(!p.NoIdeas)
	return h.Div(chatForm.Sheet(),
		h.Div(chatGrid.Sheet(),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Personality"), Value: tone, Options: chatTones, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Tone = v }, "Saved.") }}),
			dial("Warmth", "Less", "More", p.Warm, func(p *ChatPrefs, n int) { p.Warm = n }),
			dial("Enthusiasm", "Less", "More", p.Eager, func(p *ChatPrefs, n int) { p.Eager = n }),
			dial("Headings and lists", "Fewer", "More", p.Lists, func(p *ChatPrefs, n int) { p.Lists = n }),
			dial("Emoji", "None", "More", p.Emoji, func(p *ChatPrefs, n int) { p.Emoji = n })),
		h.Div(chatGrid.Sheet(), c.fields(ctx, field{"What Glimmer should call you", "", nick, 0}, field{"Your work", "", work, 0})),
		c.fields(ctx, field{"About you", "What Glimmer should know: what you're building, what you already understand.", about, 3},
			field{"How to answer", "Length, format, anything to avoid.", respond, 3}),
		c.placeField(ctx, place),
		h.Div(c.save(ctx, "Save instructions", func() {
			c.prefs(func(p *ChatPrefs) {
				p.Nick, p.Work, p.About, p.Respond, p.Place = nick.Peek(), work.Peek(), about.Peek(), respond.Peek(), place.Peek()
			}, "Saved.")
		})),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Suggest what to say next"), On: ideas, OnChange: func(on bool) { c.prefs(func(p *ChatPrefs) { p.NoIdeas = !on }, "") }}), c.guessSwitch(ctx))
}

func (c *chatState) looks(ctx context.Context, p ChatPrefs) h.Node {
	pick := func(label, key string, opts []kit.Option) h.Node {
		return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit(label), Value: rx.New(p.Look[key]), Options: opts, OnChange: func(v string) {
			c.prefs(func(p *ChatPrefs) { p.Look[key] = v }, "")
		}})
	}
	auto := c.asSaved(ctx, func(p ChatPrefs) bool { return p.Look["mode"] == "auto" })
	return h.Div(chatForm.Sheet(),
		h.Div(chatGrid.Sheet(), pick("Letters", "font", chatFonts), pick("Text size", "size", chatSizes), pick("Accent", "accent", chatAccents)),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Light or dark, as this device is set"), On: auto, OnChange: func(on bool) {
			c.prefs(func(p *ChatPrefs) {
				if p.Look["mode"] = ""; on {
					p.Look["mode"] = "auto"
				}
			}, "")
		}}))
}

func (c *chatState) voiceSettings(ctx context.Context, p ChatPrefs) h.Node {
	if !canSpeak() {
		return h.P(meta.Sheet(), h.T("This browser can't read aloud."))
	}
	list := rx.NewEqual([]kit.Option{}, never)
	first := kit.Option{Value: "", Label: kit.Lit("The browser's own choice")}
	voices(ctx, func(l []kit.Option) { list.Set(append([]kit.Option{first}, l...)) })
	voice, speed := rx.New(p.Look["voice"]), rx.New(p.Look["speed"])
	say, label := rx.New(p.Look["say"]), "Voice"
	if c.shelf.Peek().Speech.Has {
		label = "The browser's voice"
	}
	return h.Div(chatForm.Sheet(), c.ownVoice(ctx, p), h.Div(chatGrid.Sheet(),
		kit.Select(ctx, kit.SelectOpts{Label: kit.Lit(label), Value: voice, OptionsFn: list.Get, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look["voice"] = v }, "") }}),
		kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Speed"), Value: speed, Options: chatSpeeds, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look["speed"] = v }, "") }})),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Hear it"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			c.speak("This is how I'll sound when I read to you.", true, func() {})
		}})),
		c.otherVoices(ctx, p, list),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Read replies aloud as they are written"), On: c.asSaved(ctx, func(p ChatPrefs) bool { return p.Look["aloud"] == "on" }), OnChange: c.setAloud}),
		h.WhenItem(canListen(), h.Div(chatForm.Sheet(), h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("The language you speak"), Value: rx.New(p.Look["lang"]), Options: append([]kit.Option{{Value: "", Label: kit.Lit("The browser's")}}, speechLangs...),
			OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look["lang"] = v }, "") }})),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Let me interrupt by talking"), On: c.asSaved(ctx, func(p ChatPrefs) bool { return p.Look["barge"] != "off" }), OnChange: func(on bool) {
				c.prefs(func(p *ChatPrefs) { p.Look["barge"] = map[bool]string{true: "", false: "off"}[on] }, "")
			}}))),
		c.fields(ctx, field{"How to say names and words", "One on each line, such as: Werks = verks", say, 2}),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save how they're said"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			c.prefs(func(p *ChatPrefs) { p.Look["say"] = cutRunes(say.Peek(), 3000) }, "Saved.")
		}})))
}

// ownVoice is about Glimmer's own voice and hearing, where the server has
// them.
func (c *chatState) ownVoice(ctx context.Context, p ChatPrefs) h.Node {
	s := c.shelf.Peek().Speech
	if !s.Has {
		return h.Div()
	}
	who := []kit.Option{{Value: "", Label: kit.Lit("Glimmer")}, {Value: "browser", Label: kit.Lit("This browser")}}
	pick := func(label, key string, l []kit.Option) h.Node {
		return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit(label), Value: rx.New(p.Look[key]), Options: l, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look[key] = v }, "") }})
	}
	names := []kit.Option{}
	for i, v := range s.Voices {
		o := kit.Option{Value: v, Label: kit.Lit(voiceName(v))}
		if i == 0 {
			o.Value = ""
		}
		names = append(names, o)
	}
	now := "Glimmer understands English and speaks " + strconv.Itoa(len(s.Langs)) + " languages. For any other, and whenever its speech can't be reached, this browser takes over. What you say to Glimmer isn't kept."
	if !s.On {
		now = "Glimmer's own speech isn't answering right now, so this browser speaks and listens in its place."
	}
	manner := rx.New(p.Look["manner"])
	return h.Div(chatForm.Sheet(), h.Attr("data-ec", "own-voice"), h.Div(chatGrid.Sheet(), pick("Who speaks", "speaks", who), pick("Who listens", "hears", who),
		h.WhenItem(len(names) > 0, pick("Glimmer's voice", "own", names))),
		h.P(meta.Sheet(), h.T(now)),
		c.fields(ctx, field{"How Glimmer should speak", "In words, such as: warm and unhurried, with a smile", manner, 0}),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save the way of speaking"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
			c.prefs(func(p *ChatPrefs) { p.Look["manner"] = cutRunes(strings.TrimSpace(manner.Peek()), 400) }, "Saved.")
		}})))
}

// voiceName is a voice's id as a name: uncle_fu is Uncle Fu.
func voiceName(id string) string {
	l := strings.FieldsFunc(id, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range l {
		r := []rune(w)
		l[i] = strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return strings.Join(l, " ")
}

// otherVoices are for replies in another language than the voice above
// speaks. Without one, the browser's first for the language is used.
func (c *chatState) otherVoices(ctx context.Context, p ChatPrefs, list *rx.Signal[[]kit.Option]) h.Node {
	langs := []kit.Option{{Value: "", Label: kit.Lit("Choose a language")}}
	for _, l := range speechLangs {
		if s := short(l.Value); langs[len(langs)-1].Value != s {
			langs = append(langs, kit.Option{Value: s, Label: kit.Lit(langName(s))})
		}
	}
	lang := rx.New("")
	return h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("A voice for replies in"), Value: lang, Options: langs}),
		h.Div(h.Key(lang.Get, func(ctx context.Context, lang string) h.Node {
			if lang == "" {
				return h.Div()
			}
			return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Voice for " + langName(lang)), Value: rx.New(p.Look["voice:"+lang]), OptionsFn: func(t *rx.Track) []kit.Option {
				out := []kit.Option{{Value: "", Label: kit.Lit("The first there is")}}
				for _, o := range list.Get(t) {
					l := o.Label.Resolve(ctx)
					if at := strings.LastIndex(l, ", "); at >= 0 && short(strings.ReplaceAll(l[at+2:], "_", "-")) == lang {
						out = append(out, o)
					}
				}
				return out
			}, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look["voice:"+lang] = v }, "") }})
		})))
}

// quietHours are when nothing notifies.
func (c *chatState) quietHours(ctx context.Context, p ChatPrefs) h.Node {
	from, to, on := "22:00", "07:00", rx.New(p.Quiet != "")
	if a, b, ok := strings.Cut(p.Quiet, "-"); ok {
		from, to = a, b
	}
	start, end := rx.New(from), rx.New(to)
	put := func() {
		c.prefs(func(p *ChatPrefs) {
			if p.Quiet = ""; on.Peek() {
				p.Quiet = start.Peek() + "-" + end.Peek()
			}
		}, "Saved.")
	}
	at := func(label, name string, v *rx.Signal[string]) h.Node {
		return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Kind: kit.DateClock, Value: v, OnChange: func(s string) {
			if s != "" {
				put()
			}
		}})
	}
	return h.Div(chatForm.Sheet(), kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("No notifications at night"), On: on, OnChange: func(bool) { put() }}),
		h.Div(h.If(on.Get, func(ctx context.Context) h.Node {
			return h.Div(chatGrid.Sheet(), at("From", "quiet-from", start), at("Until", "quiet-until", end))
		})))
}

// lookBack is the monthly recap, and the reminder to take a break.
func (c *chatState) lookBack(ctx context.Context, p ChatPrefs) h.Node {
	recap, breaks, busy := c.asSaved(ctx, func(p ChatPrefs) bool { return !p.NoRecap }), rx.New(p.Look["breaks"]), rx.New(false)
	return h.Div(chatForm.Sheet(), kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Sum up each month in a chat"), On: recap, OnChange: func(on bool) { c.prefs(func(p *ChatPrefs) { p.NoRecap = !on }, "Saved.") }}),
		h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			if busy.Get(t) {
				return "Looking back…"
			}
			return "Sum up this month so far"
		}), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}, OnClick: func() {
			busy.Set(true)
			c.problem.Set("")
			app.Go(c.ctx, func(ctx context.Context) {
				id, err := ChatRecap.Call(ctx, struct{}{})
				busy.Set(false)
				if err != nil {
					c.fail(err)
					return
				}
				c.refresh()
				c.openChat(id)
			})
		}})),
		h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Remind me to take a break"), Value: breaks, Options: chatBreaks, OnChange: func(v string) { c.prefs(func(p *ChatPrefs) { p.Look["breaks"] = v }, "Saved.") }})))
}

// followDevice keeps the page as light or dark as the device, when asked to.
func (c *chatState) followDevice(ctx context.Context, mode *widgets.ModeToggle) {
	now := ""
	auto := rx.NewMemo(ctx, func(t *rx.Track) bool { return c.shelf.Get(t).Prefs.Look["mode"] == "auto" })
	deviceMode(ctx, func(m string) {
		now = m
		if auto.Get(rx.Untracked()) {
			mode.Set(m)
		}
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if auto.Get(t) && now != "" {
			mode.Set(now)
		}
	})
}

// followLockdown keeps the browser from sending speech to its maker, and
// loads the connectors' pages again, which may have sites open to them.
func (c *chatState) followLockdown(ctx context.Context) {
	shut := rx.NewMemo(ctx, func(t *rx.Track) bool { return c.shelf.Get(t).Prefs.Shut })
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) { keepSpeechHere(shut.Get(t)) })
	rx.OnCleanup(ctx, leaveSound)
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		keepOwn(ownOf(c.shelf.Get(t)), c.talk.late.Set, c.problem.Set)
	})
}

// styleMaker writes a style from a sample of the owner's writing.
func (c *chatState) styleMaker(ctx context.Context) h.Node {
	return fold(ctx, "Make a style from your writing", false, func(ctx context.Context) h.Node {
		sample, name, text, busy := rx.New(""), rx.New(""), rx.New(""), rx.New(false)
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Something you wrote", "A few paragraphs are enough.", sample, 5}),
			h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
				if busy.Get(t) {
					return "Reading it…"
				}
				return "Describe how it's written"
			}), Variant: kit.Secondary, Common: kit.Common{Disabled: busy.Get}, OnClick: func() {
				busy.Set(true)
				c.problem.Set("")
				app.Go(c.ctx, func(ctx context.Context) {
					s, err := ChatStyleFrom.Call(ctx, sample.Peek())
					busy.Set(false)
					if err != nil {
						c.fail(err)
						return
					}
					text.Set(s)
				})
			}})),
			h.Div(h.If(func(t *rx.Track) bool { return text.Get(t) != "" }, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Style", "Change anything that isn't right.", text, 4}, field{"Style name", "", name, 0}),
					h.Div(c.save(ctx, "Save style", func() {
						do(c, ChatSaveSnippet, ChatSnippet{Kind: "style", Name: name.Peek(), Text: text.Peek()}, func(string) { c.reloadShelf(); c.say("Saved.") })
					})))
			})))
	})
}

// ---- One project --------------------------------------------------------------------------

var projectIcons = []string{"", "📁", "📚", "💼", "🎨", "🎵", "🧪", "🛠️", "💻", "📈", "✈️", "🏠", "🌱", "🍳", "⚽", "❤️", "🎓", "📝"}

func (c *chatState) projectForm(ctx context.Context, p ChatProject, saved func(string)) h.Node {
	name, about, ins, icon, hue, alone := rx.New(p.Name), rx.New(p.About), rx.New(p.Instructions), rx.New(p.Icon), rx.New(p.Hue), rx.New(p.Alone)
	icons := []kit.Option{}
	for _, i := range projectIcons {
		o := kit.Option{Value: i, Label: kit.Lit(i)}
		if i == "" {
			o.Label = kit.Lit("None")
		}
		icons = append(icons, o)
	}
	return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", name, 0}, field{"What it's for", "", about, 0}, field{"Instructions", "What Glimmer should know and do in every chat here.", ins, 4}),
		h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Icon"), Value: icon, Options: icons}), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Colour"), Value: hue, Options: chatAccents})),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Keep its own memories, apart from the rest"), On: alone}),
		h.Div(c.save(ctx, "Save project", func() {
			do(c, ChatSaveProject, ChatProject{ID: p.ID, Name: name.Peek(), About: about.Peek(), Instructions: ins.Peek(), Icon: icon.Peek(), Hue: hue.Peek(), Alone: alone.Peek()}, func(id string) {
				c.reloadShelf()
				c.say("Project saved.")
				if saved != nil {
					saved(id)
				}
			})
		})))
}

func hueOf(hue string) h.Item {
	if v, ok := partVar[hue]; ok {
		return h.Group(v.Sheet(), chatHued.Sheet())
	}
	return h.Group()
}

func (c *chatState) projects(ctx context.Context, l ChatLibrary) h.Node {
	items := []h.Item{chatStack.Sheet(), h.P(chatLead.Sheet(), h.T("A project keeps chats, files and instructions for one piece of work together. Glimmer reads its files and instructions in every chat inside it.")),
		fold(ctx, "New project", len(l.Projects) == 0, func(ctx context.Context) h.Node {
			return c.projectForm(ctx, ChatProject{}, func(id string) { c.nav("view", "project", "p", id) })
		})}
	card := func(p ChatProject) h.Node {
		return h.Section(chatCard.Sheet(), hueOf(p.Hue), h.Attr("aria-label", p.Name),
			h.H2(chatCardName.Sheet(), c.link(h.T(projectName(p)), "view", "project", "p", p.ID)), h.WhenItem(p.About != "", h.P(chatSay.Sheet(), h.T(p.About))),
			h.P(meta.Sheet(), h.T(count(p.Chats, "chat")+", "+count(len(p.Files), "file"))))
	}
	var old []h.Item
	for _, first := range []bool{true, false} {
		for _, p := range l.Projects {
			switch {
			case p.Pinned != first:
			case p.Archived:
				old = append(old, card(p))
			default:
				items = append(items, card(p))
			}
		}
	}
	if len(old) > 0 {
		items = append(items, fold(ctx, "Archived projects", false, func(context.Context) h.Node { return h.Div(append([]h.Item{chatStack.Sheet()}, old...)...) }))
	}
	return h.Div(items...)
}

func (c *chatState) project(ctx context.Context, l ChatLibrary) h.Node {
	id := c.rc.PeekQuery("p")
	at := -1
	for i, p := range l.Projects {
		if p.ID == id {
			at = i
		}
	}
	if at < 0 {
		return h.P(h.T("This project isn't there. "), c.small(ctx, "All projects", func() { c.nav("view", "projects", "p", "") }))
	}
	p := l.Projects[at]
	flip := func(on bool, yes, no string) string {
		if on {
			return yes
		}
		return no
	}
	edit := func(what string, on bool) func() {
		return func() { do(c, ChatEdit, ChatEditIn{Do: what, ID: p.ID, On: on}, func(struct{}) { c.reloadShelf() }) }
	}
	chats := rx.NewEqual([]ChatItem{}, never)
	app.Go(ctx, func(ctx context.Context) {
		if v, err := ChatList.Call(ctx, ChatListIn{Project: p.ID, Placed: true, Limit: listPage}); err == nil {
			chats.Set(v.Items)
		}
	})
	first := rx.New("")
	begin := func() {
		text := first.Peek()
		if strings.TrimSpace(text) == "" {
			return
		}
		c.newChat("p", p.ID)
		rx.After(c.ctx, 300*time.Millisecond, func() {
			c.draft.Set(text)
			c.sendDraft()
		})
	}
	docs, tasks := []h.Item{chatRows2.Sheet()}, []h.Item{chatRows2.Sheet()}
	for _, d := range l.Docs {
		if d.Project == p.ID {
			docs = append(docs, h.Li(chatFound.Sheet(), c.link(h.T(d.Title), "c", d.Conv, "view", "", "a", d.ID, "v", ""), h.Span(meta.Sheet(), h.T(docKind(d.Kind)+", "+shortDate(d.At)))))
		}
	}
	for _, t := range l.Tasks {
		if t.Project == p.ID {
			tasks = append(tasks, h.Li(chatFound.Sheet(), c.link(h.T(t.Title), "view", "tasks", "p", ""), h.Span(meta.Sheet(), h.T(t.When))))
		}
	}
	return h.Div(chatStack.Sheet(),
		h.Div(chatHued.Sheet(), hueOf(p.Hue), h.H2(chatHello.Sheet(), h.T(projectName(p))), h.WhenItem(p.About != "", h.P(chatLead.Sheet(), h.T(p.About)))),
		h.Form(chatForm.Sheet(), h.FormSubmit(func(*rx.Track) bool { return false }, begin), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Start a chat in this project"), Name: "first", Value: first, Multiline: true, Rows: 2, AutoGrow: true, Common: kit.Common{Attrs: []h.Item{h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Enter" && !e.ShiftKey() && !e.IsComposing() {
				e.PreventDefault()
				begin()
			}
		})}}}), h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Send"), Type: "submit", Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}}), c.small(ctx, "Open an empty chat", func() { c.newChat("p", p.ID) }))),
		h.Div(chatActs.Sheet(),
			c.small(ctx, flip(p.Pinned, "Unpin", "Pin to the top"), edit("pinproject", !p.Pinned)), c.small(ctx, flip(p.Archived, "Unarchive", "Archive"), edit("archiveproject", !p.Archived))),
		h.Section(h.H2(chatHead.Sheet(), h.T("Chats")), h.Div(h.Key(func(t *rx.Track) int { return len(chats.Get(t)) }, func(ctx context.Context, n int) h.Node {
			if n == 0 {
				return h.P(meta.Sheet(), h.T("None yet."))
			}
			items := []h.Item{chatRows2.Sheet()}
			for _, v := range chats.Peek() {
				items = append(items, h.Li(chatFound.Sheet(), c.link(h.T(v.Title), "c", v.ID), h.Span(meta.Sheet(), h.T(shortDate(v.At)))))
			}
			return h.Ul(items...)
		}))),
		h.WhenItem(len(docs) > 1, h.Section(h.H2(chatHead.Sheet(), h.T("Canvases")), h.Ul(docs...))),
		h.WhenItem(len(tasks) > 1, h.Section(h.H2(chatHead.Sheet(), h.T("Tasks")), h.Ul(tasks...))),
		c.shelfFiles(ctx, "project", p.ID, p.Files),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, flip(p.Alone, "What it remembers", "What Glimmer remembers"), func() { c.nav("view", "memory", "p", flip(p.Alone, p.ID, "")) })),
		fold(ctx, "Name, instructions and look", false, func(ctx context.Context) h.Node { return c.projectForm(ctx, p, nil) }),
		c.remove(ctx, "project", p.ID, "Delete this project? Its chats are kept."))
}
