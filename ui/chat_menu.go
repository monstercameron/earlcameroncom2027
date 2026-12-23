package ui

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The list that opens while a message is typed: "/" for prompts, skills,
// styles and actions, "@" for canvases, connectors and earlier chats.

type slashRow struct {
	Key, Name, About string
	Do               func(rest string) // rest is the message without what was typed to find it
}

// asking is what is being looked for: the mark, the words after it, and the
// message without them.
func asking(draft string) (mark, word, rest string) {
	if w, ok := strings.CutPrefix(draft, "/"); ok && !strings.Contains(w, "\n") && len(w) < 40 {
		return "/", strings.ToLower(strings.TrimSpace(w)), ""
	}
	i := strings.LastIndex(draft, "@")
	if i < 0 || i > 0 && !strings.ContainsAny(draft[i-1:i], " \n(") {
		return "", "", draft
	}
	if w := draft[i+1:]; len(w) < 40 && !strings.Contains(w, "\n") && !strings.HasSuffix(w, "  ") {
		return "@", strings.ToLower(strings.TrimSpace(w)), draft[:i]
	}
	return "", "", draft
}

func (c *chatState) slash(t *rx.Track) []slashRow {
	d := c.draft.Get(t)
	mark, word, _ := asking(d)
	if mark == "" || c.slashShut.Get(t) == d {
		return nil
	}
	l := c.shelf.Get(t)
	var out []slashRow
	add := func(key, name, about string, do func(string)) {
		if strings.Contains(strings.ToLower(name), word) {
			out = append(out, slashRow{key, name, about, do})
		}
	}
	if mark == "@" {
		if word != "" && strings.HasPrefix("files", word) {
			add("stored", "Files", "Attach one you used before", func(rest string) { c.draft.Set(rest); c.pickStored() })
		}
		for _, v := range l.Docs {
			add("canvas "+v.ID, v.Title, docKind(v.Kind)+" on a canvas", func(rest string) {
				c.draft.Set(rest)
				do(c, ChatUseCanvas, v.ID, c.addFile)
			})
		}
		for _, v := range l.Connectors {
			if v.On {
				if v.Data {
					add("files "+v.ID, v.Name+" files", "Attach something from this connector", func(rest string) { c.draft.Set(rest); c.connItems(v) })
				}
				add("connector "+v.ID, v.Name, "Connector", func(rest string) {
					c.draft.Set(rest + v.Name + " ")
					c.off.Update(func(o []string) []string {
						return slices.DeleteFunc(slices.Clone(o), func(n string) bool { return n == "mcp:"+v.Name })
					})
				})
			}
		}
		seen := map[string]bool{c.conv: true}
		talks := slices.Clone(c.items.Get(t))
		for _, v := range c.shelved.Get(t) {
			talks = append(talks, v.Items...)
		}
		n := 0
		for _, v := range talks {
			if seen[v.ID] || n == 5 {
				continue
			}
			seen[v.ID] = true
			before := len(out)
			add("chat "+v.ID, v.Title, "An earlier chat", func(rest string) {
				c.draft.Set(rest)
				do(c, ChatUseChat, v.ID, c.addFile)
			})
			n += len(out) - before
		}
		return out[:min(len(out), 10)]
	}
	for _, p := range l.Prompts {
		add("prompt "+p.ID, p.Name, cutText(p.Text, 90), func(string) { c.draft.Set(p.Text) })
	}
	for _, s := range l.Skills {
		add("skill "+s.ID, s.Name, "Skill. "+cutText(s.About, 80), func(string) { c.useSkill(s.ID, true); c.draft.Set("") })
	}
	for _, k := range l.Connectors {
		if k.On {
			for _, p := range k.Prompts {
				add("ask "+k.ID+p.Name, p.Title, k.Name+". "+cutText(p.About, 80), func(string) { c.draft.Set(""); c.connPrompt(k, p) })
			}
		}
	}
	act := func(name, about string, do func()) {
		add("do "+name, name, about, func(string) { c.draft.Set(""); do() })
	}
	act("Deep research", "Look into it from many sources and write a report", func() { c.research.Set(true) })
	act("Long job", "Plan it and carry it out in many steps, with a list that is ticked off", func() { c.work.Set(true) })
	act("Only some sites", "Choose where to look on the web", c.pickSites)
	act("Draw", "On a blank sheet, for Glimmer to see", c.drawBlank)
	if canSee(false) {
		act("Take a photo", "With this device's camera", c.takePicture)
	}
	if canSee(true) {
		act("Picture of my screen", "Show Glimmer a window or the whole screen", c.takeScreen)
	}
	if canListen() {
		act("Take notes from talk", "Write down a meeting or a lecture, and have notes made of it", c.takeNotes)
		if canSpeak() {
			act("Interpret", "Between two people who speak different languages", c.interpret)
		}
	}
	act("Study mode", "Learn something step by step, with questions back to you", func() { c.style.Set("learn") })
	act("Think longer", "Use the deepest thinking for the next messages", func() { c.effort.Set("xhigh") })
	act("Answer at once", "Skip the thinking", func() { c.effort.Set("none") })
	if c.conv != "" {
		act("Contents", "Go to one of your messages in this chat", c.contents)
		act("Find in this chat", "Look for words in all its messages", c.findHere)
	}
	act("New chat", "", func() { c.newChat() })
	act("Temporary chat", "Not listed or remembered", func() { c.newChat("temp", "1") })
	act("Shortcuts", "Keys that work on this page", c.shortcuts)
	for _, s := range append(chatStyles[:len(chatStyles):len(chatStyles)], ownStyles(l)...) {
		act(s.Name+" style", "How this chat is written", func() { c.style.Set(s.ID) })
	}
	return out[:min(len(out), 9)]
}

func ownStyles(l ChatLibrary) []struct{ ID, Name string } {
	var out []struct{ ID, Name string }
	for _, s := range l.Styles {
		out = append(out, struct{ ID, Name string }{s.ID, s.Name})
	}
	return out
}

func (c *chatState) usePick(r slashRow) {
	_, _, rest := asking(c.draft.Peek())
	r.Do(rest)
	if !c.pop.open.Peek() {
		c.box.Focus()
	}
}

// slashKey handles a key in the message box while the list is open.
func (c *chatState) slashKey(e h.Event) bool {
	l := c.slash(rx.Untracked())
	if len(l) == 0 {
		return false
	}
	at := min(c.slashAt.Peek(), len(l)-1)
	switch e.Key() {
	case "ArrowDown":
		c.slashAt.Set((at + 1) % len(l))
	case "ArrowUp":
		c.slashAt.Set((at + len(l) - 1) % len(l))
	case "Escape":
		c.slashShut.Set(c.draft.Peek())
	case "Enter", "Tab":
		if e.ShiftKey() || e.IsComposing() {
			return false
		}
		c.usePick(l[at])
	default:
		return false
	}
	e.PreventDefault()
	return true
}

func (c *chatState) slashList(ctx context.Context) h.Node {
	return h.Div(h.If(func(t *rx.Track) bool { return len(c.slash(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(chatSlash.Sheet(), h.ID("chat-slash"), h.Attr("role", "listbox"), h.Attr("aria-label", "Suggestions"), h.Attr("data-ec", "slash"),
			h.ForSlice(c.slash, func(r slashRow) string { return r.Key }, nil, func(ctx context.Context, item rx.Read[slashRow], at rx.Read[int]) h.Node {
				r := item.Peek()
				return h.Div(chatSlashRow.Sheet(), h.Attr("role", "option"), h.BindAttr("id", func(t *rx.Track) string { return slashID(at.Get(t)) }),
					h.BindAttr("aria-selected", func(t *rx.Track) string { return strconv.FormatBool(c.slashAt.Get(t) == at.Get(t)) }),
					h.On("mousedown", func(e h.Event) { e.PreventDefault() }), h.OnClick(func(h.Event) { c.usePick(item.Peek()) }), h.Strong(h.T(r.Name)), h.Span(meta.Sheet(), h.T(r.About)))
			}))
	}))
}

func slashID(i int) string { return "chat-slash-" + strconv.Itoa(i) }

// boxKey handles the other keys of the message box.
func (c *chatState) boxKey(e h.Event) {
	if c.slashKey(e) || c.ghostKey(e) {
		return
	}
	switch {
	case e.Key() == "Enter" && !e.ShiftKey() && !e.IsComposing() && !touchOnly():
		e.PreventDefault()
		c.sendDraft()
	case e.Key() == "Escape" && !e.ShiftKey() && c.live.Peek():
		e.PreventDefault()
		do(c, ChatStop, c.conv, nil)
	case e.Key() == "ArrowUp" && c.draft.Peek() == "" && len(c.files.Peek()) == 0 && c.editLast():
		e.PreventDefault()
	}
}

// ---- Always at hand in the list ---------------------------------------------------------

// keptAtHand is what is pinned besides chats, and the way to the locked ones.
func (c *chatState) keptAtHand(ctx context.Context) h.Node {
	return h.Div(h.Key(func(t *rx.Track) string {
		l := c.shelf.Get(t)
		k := strconv.Itoa(l.Locked) + strconv.FormatBool(l.Unlocked) + c.rc.Query(t, "show")
		if c.query.Get(t) != "" {
			return ""
		}
		for _, d := range l.Docs {
			if d.Pinned {
				k += "\x00" + d.ID + d.Title
			}
		}
		return k
	}, func(ctx context.Context, k string) h.Node {
		l, show := c.shelf.Peek(), c.rc.PeekQuery("show")
		if k == "" || show == "archived" {
			return h.Div()
		}
		items := []h.Item{}
		row := func(label h.Item, pairs ...string) h.Node {
			return h.Div(chatRowBox.Sheet(), h.Attr("data-ec", "chat-row"), c.linkAs(chatLink.Sheet(), label, pairs...))
		}
		if show == "locked" {
			return h.Div(h.Div(chatActs.Sheet(), c.small(ctx, "Lock them again", func() {
				do(c, ChatUnlock, "", func(struct{}) { c.nav("show", ""); c.reloadShelf() })
			})))
		}
		var ds []h.Item
		for _, d := range l.Docs {
			if d.Pinned {
				ds = append(ds, row(h.T(d.Title), "c", d.Conv, "a", d.ID))
			}
		}
		if len(ds) > 0 {
			items = append(append(items, h.H2(chatDay.Sheet(), h.T("Pinned canvases"))), ds...)
		}
		if l.Locked > 0 {
			items = append(items, h.Div(c.small(ctx, "Locked chats ("+strconv.Itoa(l.Locked)+")", func() {
				open := func() { c.nav("show", "locked", "p", "") }
				if c.shelf.Peek().Unlocked {
					open()
				} else {
					c.unlock(open)
				}
			})))
		}
		return h.Div(items...)
	}))
}

func projectName(p ChatProject) string { return strings.TrimSpace(p.Icon + " " + p.Name) }

// ---- Small things around the conversation ---------------------------------------------------

// jump goes back to the newest text.
func (c *chatState) jump(ctx context.Context) h.Node {
	return h.Div(chatJump.Sheet(), h.If(c.away.Get, func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Go to the latest"), Variant: kit.Secondary, OnClick: func() {
			c.toEnd()
			c.away.Set(false)
			c.box.Focus()
		}, Common: kit.Common{Size: kit.SizeSm}})
	}))
}

// sentAt is when a message was sent.
func sentAt(at int64) h.Node {
	if at == 0 {
		return h.Span()
	}
	t, now := time.Unix(at, 0), time.Now()
	short := t.Format("15:04")
	if t.Format("2006-01-02") != now.Format("2006-01-02") {
		short = t.Format("2 Jan, 15:04")
		if t.Year() != now.Year() {
			short = t.Format("2 Jan 2006, 15:04")
		}
	}
	return h.Time(meta.Sheet(), h.Attr("datetime", t.UTC().Format(time.RFC3339)), h.Attr("title", t.Format("Monday 2 January 2006 at 15:04")), h.T(short))
}

// seconds counts up while something runs.
func seconds(ctx context.Context) *rx.Signal[int] {
	n := rx.New(0)
	var tick func()
	tick = func() {
		rx.After(ctx, time.Second, func() {
			n.Update(func(v int) int { return v + 1 })
			tick()
		})
	}
	tick()
	return n
}

func (c *chatState) personalSwitch(ctx context.Context) h.Node {
	return h.Div(h.If(func(t *rx.Track) bool { return c.temp.Get(t) }, func(ctx context.Context) h.Node {
		return kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Use what Glimmer knows about me"), On: c.personal})
	}))
}

// startIdeas are offered in an empty chat.
func (c *chatState) startIdeas(ctx context.Context) h.Node {
	c.loadIdeas()
	return h.Div(h.If(func(t *rx.Track) bool {
		return len(c.skillsOn(t)) == 0 && !c.temp.Get(t) && len(c.ideas.Get(t)) > 0
	}, func(ctx context.Context) h.Node { return c.ideaRow(ctx, "Ideas to begin with", c.ideas.Peek()) }))
}

func (c *chatState) nextRow(ctx context.Context) h.Node {
	return h.Div(h.Key(func(t *rx.Track) string { return strings.Join(offered(c.nextIdeas(t)), "\x00") }, func(ctx context.Context, all string) h.Node {
		if all == "" {
			return h.Div()
		}
		return c.ideaRow(ctx, "What to say next", strings.Split(all, "\x00"))
	}))
}

// prefs changes the owner's preferences.
func (c *chatState) prefs(fn func(*ChatPrefs), said string) {
	// What was chosen and isn't saved yet counts as chosen, so that turning a
	// switch on and quickly off again are two changes.
	was := c.shelf.Peek().Prefs.with()
	for _, e := range c.wishes {
		was.take(e.Was, e.Now)
	}
	e := prefsWish{ChatPrefsEdit{Was: was, Now: was.with()}, said}
	fn(&e.Now)
	c.problem.Set("")
	if c.wishes = append(c.wishes, e); len(c.wishes) > 1 {
		return // the one being saved goes on with this one
	}
	app.Go(c.ctx, func(ctx context.Context) {
		for len(c.wishes) > 0 {
			e := c.wishes[0]
			_, err := ChatSavePrefs.Call(ctx, e.ChatPrefsEdit)
			c.wishes = c.wishes[1:]
			if err != nil {
				c.fail(err)
				c.unsaved.Update(func(n int) int { return n + 1 })
				continue
			}
			c.shelf.Update(func(l ChatLibrary) ChatLibrary {
				l.Prefs = l.Prefs.with()
				l.Prefs.take(e.Was, e.Now)
				return l
			})
			if e.said != "" {
				c.say(e.said)
			}
		}
	})
}

// asSaved is for a switch of a preference. It goes back when a change can't be
// saved: Lockdown that only looks to be on is worse than none.
func (c *chatState) asSaved(ctx context.Context, is func(ChatPrefs) bool) *rx.Signal[bool] {
	on := rx.New(is(c.shelf.Peek().Prefs))
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if c.unsaved.Get(t) > 0 {
			on.Set(is(c.shelf.Peek().Prefs))
		}
	})
	return on
}

type prefsWish struct {
	ChatPrefsEdit
	said string
}

// with is a copy that can be changed.
func (p ChatPrefs) with() ChatPrefs {
	look := map[string]string{}
	maps.Copy(look, p.Look)
	p.Look = look
	return p
}

// take makes the change from was to now, and leaves everything else: another
// device may have changed it since.
func (p *ChatPrefs) take(was, now ChatPrefs) {
	dst, a, b := reflect.ValueOf(p).Elem(), reflect.ValueOf(was), reflect.ValueOf(now)
	for i := range dst.NumField() {
		if a.Field(i).Comparable() && !a.Field(i).Equal(b.Field(i)) {
			dst.Field(i).Set(b.Field(i))
		}
	}
	for k := range was.Look {
		if _, ok := now.Look[k]; !ok {
			delete(p.Look, k)
		}
	}
	for k, v := range now.Look {
		if old := was.Look[k]; v != old {
			if k == "sites" { // a list: only what was added and taken away
				before, after, l := strings.Fields(old), strings.Fields(v), strings.Fields(p.Look[k])
				l = slices.DeleteFunc(l, func(s string) bool { return slices.Contains(before, s) && !slices.Contains(after, s) })
				for _, s := range after {
					if !slices.Contains(before, s) && !slices.Contains(l, s) {
						l = append(l, s)
					}
				}
				v = strings.Join(l, " ")
			}
			p.Look[k] = v
		}
	}
}
