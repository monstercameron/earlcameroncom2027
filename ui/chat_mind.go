package ui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// What Glimmer knows about the owner, what a reply had to go on, and the
// stored files.

// ---- Memory ---------------------------------------------------------------------------------

const memoryAsk = "Write down everything you remember about me: instructions I've given you, facts about me and my work, my projects, and what I like and dislike. Put each on its own line starting with a dash, in my own words where you can. Don't sum up, group or leave anything out."

func (c *chatState) memory(ctx context.Context, l ChatLibrary) h.Node {
	scopes := []kit.Option{{Value: "", Label: kit.Lit("Everywhere")}}
	for _, p := range l.Projects {
		if p.Alone {
			scopes = append(scopes, kit.Option{Value: p.ID, Label: kit.Lit(projectName(p))})
		}
	}
	scope := rx.New(c.rc.PeekQuery("p"))
	if !slices.ContainsFunc(scopes, func(o kit.Option) bool { return o.Value == scope.Peek() }) {
		scope.Set("")
	}
	on, notes := c.asSaved(ctx, func(p ChatPrefs) bool { return p.Memory }), c.asSaved(ctx, func(p ChatPrefs) bool { return !p.NoNotes })
	return h.Div(chatStack.Sheet(),
		h.P(chatLead.Sheet(), h.T("What Glimmer knows about you comes from two places: facts it saved because you asked or because they'd clearly be useful, and notes it writes from your chats once a day. Temporary and locked chats never count.")),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Remember things between chats"), On: on, OnChange: func(v bool) { c.prefs(func(p *ChatPrefs) { p.Memory = v }, "Saved.") }}),
		kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Write notes from my chats"), On: notes, OnChange: func(v bool) { c.prefs(func(p *ChatPrefs) { p.NoNotes = !v }, "Saved.") }}),
		h.WhenItem(len(scopes) > 1, h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("What it knows in"), Value: scope, Options: scopes, OnChange: func(v string) { c.tidy("p", v) }}))),
		h.Div(h.Key(scope.Get, c.memoryOf)))
}

func (c *chatState) memoryOf(ctx context.Context, project string) h.Node {
	got, ready := rx.NewEqual(ChatMemory{}, never), rx.New(0)
	take := func(m ChatMemory) { got.Set(m); ready.Update(func(n int) int { return n + 1 }) }
	load := func() {
		app.Go(ctx, func(ctx context.Context) {
			if m, err := ChatMind.Call(ctx, project); err != nil {
				c.fail(err)
			} else {
				take(m)
			}
		})
	}
	load()
	return h.Div(h.Key(ready.Get, func(ctx context.Context, n int) h.Node {
		if n == 0 {
			return h.P(meta.Sheet(), h.T("Looking…"))
		}
		m := got.Peek()
		return h.Div(chatStack.Sheet(), h.H2(chatHead.Sheet(), h.T("Its notes")), c.memoryNotes(ctx, project, m, take),
			h.H2(chatHead.Sheet(), h.T("Facts it saved")), c.memoryFacts(ctx, project, m, load), c.memoryMove(ctx, project, m, load), c.memoryLog(ctx, m, load),
			h.WhenItem(project == "" && (len(m.Facts) > 0 || m.Notes != "" || len(m.Log) > 0), c.forgetAll(ctx, load)))
	}))
}

func (c *chatState) memoryNotes(ctx context.Context, project string, m ChatMemory, take func(ChatMemory)) h.Node {
	editing, busy, text := rx.New(false), rx.New(false), rx.New(m.Notes)
	again := func() {
		busy.Set(true)
		c.problem.Set("")
		app.Go(c.ctx, func(ctx context.Context) {
			v, err := ChatSaveMind.Call(ctx, ChatMindIn{Project: project, Write: true})
			busy.Set(false)
			if err != nil {
				c.fail(err)
				return
			}
			take(v)
		})
	}
	put := func(s string) {
		do(c, ChatSaveMind, ChatMindIn{Project: project, Text: s}, func(v ChatMemory) { take(v); c.say("Saved.") })
	}
	when := ""
	if m.At > 0 && m.Notes != "" {
		when = "Written on " + shortDate(m.At) + "."
		if m.Owner {
			when = "Corrected by you on " + shortDate(m.At) + ". Glimmer keeps to that when it writes them again."
		}
	}
	return h.Div(h.IfElse(editing.Get, func(ctx context.Context) h.Node {
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Notes", "Change or remove whatever isn't right.", text, 8}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Save notes", func() { put(text.Peek()) }), c.small(ctx, "Cancel", func() { text.Set(m.Notes); editing.Set(false) })))
	}, func(ctx context.Context) h.Node {
		return h.Div(chatForm.Sheet(), h.WhenItem(m.Notes == "", h.P(meta.Sheet(), h.T("None yet. They need a few chats to go on."))),
			h.WhenItem(m.Notes != "", h.P(chatDraftText.Sheet(), h.T(strings.ReplaceAll(m.Notes, "**", "")))), h.WhenItem(when != "", h.P(meta.Sheet(), h.T(when))),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if busy.Get(t) {
						return "Reading your chats…"
					}
					return map[bool]string{true: "Write them now", false: "Write them again"}[m.Notes == ""]
				}), Variant: kit.Secondary, OnClick: again, Common: kit.Common{Size: kit.SizeSm, Disabled: busy.Get}}),
				c.small(ctx, "Correct them", func() { editing.Set(true) }), h.WhenItem(m.Notes != "", c.small(ctx, "Delete the notes", func() { put("") }))))
	}))
}

func (c *chatState) memoryFacts(ctx context.Context, project string, m ChatMemory, load func()) h.Node {
	find, fact := rx.New(""), rx.New("")
	seen := func(t *rx.Track) []ChatSnippet {
		w := strings.ToLower(strings.TrimSpace(find.Get(t)))
		var out []ChatSnippet
		for i := len(m.Facts) - 1; i >= 0; i-- {
			if strings.Contains(strings.ToLower(m.Facts[i].Text), w) {
				out = append(out, m.Facts[i])
			}
		}
		return out
	}
	put := func(id, text string) {
		do(c, ChatSaveSnippet, ChatSnippet{Kind: "memory", ID: id, Text: text, Project: project}, func(string) { load() })
	}
	return h.Div(chatForm.Sheet(),
		h.Div(chatLine.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Add something to remember"), Name: "fact", Value: fact, Common: kit.Common{Attrs: []h.Item{h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Enter" && !e.IsComposing() {
				e.PreventDefault()
				put("", fact.Peek())
			}
		})}}}), c.small(ctx, "Remember", func() { put("", fact.Peek()) })),
		h.WhenItem(len(m.Facts) > 8, kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Find a fact"), Name: "find-fact", Kind: kit.KindSearch, Value: find})),
		h.WhenItem(len(m.Facts) == 0, h.P(meta.Sheet(), h.T("Nothing yet. Say “remember that…” in a chat, or add it here."))),
		h.Ul(chatRows2.Sheet(), h.Attr("data-ec", "facts"), h.ForSlice(seen, func(s ChatSnippet) string { return s.ID }, nil, func(ctx context.Context, item rx.Read[ChatSnippet], _ rx.Read[int]) h.Node {
			s := item.Peek()
			return h.Li(chatFact.Sheet(), h.Span(h.T(s.Text)), h.Div(chatWaitActs.Sheet(),
				c.small(ctx, "Change", func() { c.askFor("Change this", "Fact", s.Text, "Save", func(v string) { put(s.ID, v) }) }),
				c.small(ctx, "Forget", func() {
					do(c, ChatEdit, ChatEditIn{Do: "remove", ID: s.ID, Value: "memory"}, func(struct{}) { load(); c.reloadShelf() })
				})))
		})))
}

// memoryMove brings memories in from another assistant, or takes them out.
func (c *chatState) memoryMove(ctx context.Context, project string, m ChatMemory, load func()) h.Node {
	text := rx.New("")
	return h.Div(fold(ctx, "Bring memories from another assistant", false, func(ctx context.Context) h.Node {
		return h.Div(chatForm.Sheet(), h.P(h.T("Send this to ChatGPT, Claude or another assistant, then paste its answer below.")), h.P(chatAddress.Sheet(), h.T(memoryAsk)), h.Div(chatActs.Sheet(), chatLeft.Sheet(), copyButton(ctx, func() string { return memoryAsk })),
			c.fields(ctx, field{"Its answer", "Each line becomes one fact. Ones Glimmer already has are left out.", text, 5}),
			h.Div(c.save(ctx, "Add these", func() {
				do(c, ChatLearn, ChatMindIn{Project: project, Text: text.Peek()}, func(n int) { load(); c.say(count(n, "new fact") + " added.") })
			})))
	}), h.WhenItem(len(m.Facts) > 0, c.small(ctx, "Save the facts as a file", func() {
		var b strings.Builder
		for _, f := range m.Facts {
			b.WriteString("- " + strings.Join(strings.Fields(f.Text), " ") + "\n")
		}
		saveText("What Glimmer remembers.txt", "text/plain", b.String())
	})))
}

func (c *chatState) memoryLog(ctx context.Context, m ChatMemory, load func()) h.Node {
	if len(m.Log) == 0 {
		return h.Div()
	}
	return fold(ctx, "What has changed", false, func(ctx context.Context) h.Node {
		items := []h.Item{chatRows2.Sheet()}
		for _, v := range m.Log[:min(len(m.Log), 100)] {
			who := "Glimmer "
			if v.Mine {
				who = "You "
			}
			text := v.Text
			switch v.What {
			case "changed":
				text = v.Was + " → " + v.Text
			case "deleted":
				text = v.Was
			}
			items = append(items, h.Li(chatFound.Sheet(), h.Span(h.T(text)), h.Span(meta.Sheet(), h.T(who+map[string]string{"added": "saved this", "changed": "changed this", "deleted": "forgot this"}[v.What]+", "+shortDate(v.At))),
				h.WhenItem(v.Was != "", kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Put back"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Put back: " + cutText(v.Was, 60))}, OnClick: func() {
					do(c, ChatEdit, ChatEditIn{Do: "recall", ID: strconv.FormatInt(v.ID, 10)}, func(struct{}) { load(); c.reloadShelf(); c.say("Glimmer remembers it as it was.") })
				}}))))
		}
		return h.Ul(items...)
	})
}

func (c *chatState) forgetAll(ctx context.Context, load func()) h.Node {
	asking := rx.New(false)
	return h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
		return c.confirm(ctx, "Delete every fact, all the notes and this record for good, in the projects too?", func() { asking.Set(false) }, func() {
			do(c, ChatEdit, ChatEditIn{Do: "remove", ID: "*", Value: "memory"}, func(struct{}) { load(); c.reloadShelf(); c.say("Glimmer has forgotten everything about you.") })
		})
	}, func(ctx context.Context) h.Node {
		return c.small(ctx, "Forget everything", func() { asking.Set(true) })
	}))
}

// ---- What a reply used --------------------------------------------------------------------------

func usedLines(u ChatUsed) []string {
	var out []string
	add := func(ok bool, s string) {
		if ok {
			out = append(out, s)
		}
	}
	add(u.About, "What you wrote about yourself in Settings")
	add(u.Memories > 0, count(u.Memories, "fact")+" it remembers about you")
	add(u.Digest, "Its notes from your chats")
	add(u.Project != "", "The instructions and files of the project “"+u.Project+"”")
	add(len(u.Skills) > 0, "The skills "+strings.Join(u.Skills, ", "))
	add(u.Style != "", "The style “"+u.Style+"”")
	add(len(u.Files) > 0, "These files: "+strings.Join(u.Files, ", "))
	add(u.Brief, "A summary of the start of this chat, which is too long to read whole")
	return out
}

func (c *chatState) showUsed(t ChatTurn) {
	c.pop.show("What this reply used", func(ctx context.Context) h.Node {
		var tools []string
		for _, s := range t.Steps {
			if s.Tool != nil && s.Tool.Label != "" && !slices.Contains(tools, s.Tool.Label) {
				tools = append(tools, s.Tool.Label)
			}
		}
		l := usedLines(*t.Used)
		if len(l) == 0 {
			l = []string{"Only what is in this chat"}
		}
		items := func(l []string) h.Node {
			out := []h.Item{chatPlan.Sheet()}
			for _, s := range l {
				out = append(out, h.Li(h.T(s)))
			}
			return h.Ul(out...)
		}
		return h.Div(chatForm.Sheet(), items(l), c.usedFacts(ctx, *t.Used), h.WhenItem(len(tools) > 0, h.Div(h.H3(chatSub.Sheet(), h.T("What it did")), items(tools))),
			h.WhenItem(t.Used.Full > 0, h.P(chatStepNote.Sheet(), h.Attr("data-ec", "full"), h.T("With this reply the chat took up "+strconv.Itoa(t.Used.Full)+"% of what Glimmer can read at once. When it is full, its beginning is summed up; you keep every message."))),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "See what it remembers", func() { c.pop.open.Set(false); c.nav("view", "memory", "a", "", "v", "") })))
	})
}

// ---- Stored files --------------------------------------------------------------------------------

func fileSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d kB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// storedFiles lists the stored files that match, with more at a button.
// row draws one; gone takes one off the list.
func (c *chatState) storedFiles(ctx context.Context, total bool, row func(ctx context.Context, f ChatStoredFile, gone func()) h.Node) h.Node {
	find, got, asked, turn := rx.New(""), rx.NewEqual(ChatStoredList{}, never), rx.New(false), 0
	load := func(more bool) {
		turn++
		n, in := turn, ChatStoredIn{Q: strings.TrimSpace(find.Peek())}
		have := got.Peek().Items
		if more && len(have) > 0 {
			in.After = have[len(have)-1].ID
		}
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatStored.Call(ctx, in)
			if n != turn {
				return
			}
			if err != nil {
				c.fail(err)
				return
			}
			if more {
				l.Items = append(slices.Clone(have), l.Items...)
			}
			asked.Set(true)
			got.Set(l)
		})
	}
	load(false)
	wait := 0
	return h.Div(chatForm.Sheet(),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Find a file"), Name: "find-file", Kind: kit.KindSearch, Value: find, OnInput: func(string) {
			wait++
			n := wait
			rx.After(ctx, 200*time.Millisecond, func() {
				if n == wait {
					load(false)
				}
			})
		}}),
		h.P(meta.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
			l := got.Get(t)
			switch {
			case !asked.Get(t):
				return "Looking…"
			case len(l.Items) == 0 && find.Get(t) != "":
				return "Nothing matches."
			case len(l.Items) == 0:
				return "There are no files yet."
			case total:
				return count(l.Files, "file") + " take " + fileSize(l.Bytes) + ". Everything else you have here, your chats and canvases, takes " + fileSize(l.DB) + "."
			}
			return ""
		})),
		h.Ul(chatRows2.Sheet(), h.ForSlice(func(t *rx.Track) []ChatStoredFile { return got.Get(t).Items }, func(f ChatStoredFile) string { return f.ID }, nil, func(ctx context.Context, item rx.Read[ChatStoredFile], _ rx.Read[int]) h.Node {
			f := item.Peek()
			return h.Li(chatFound.Sheet(), row(ctx, f, func() {
				got.Update(func(l ChatStoredList) ChatStoredList {
					l.Items = slices.DeleteFunc(slices.Clone(l.Items), func(o ChatStoredFile) bool { return o.ID == f.ID })
					l.Files, l.Bytes = l.Files-1, l.Bytes-f.Size
					return l
				})
			}))
		})),
		h.Div(h.If(func(t *rx.Track) bool { return got.Get(t).More }, func(ctx context.Context) h.Node { return c.small(ctx, "Show more", func() { load(true) }) })))
}

func (c *chatState) stored(ctx context.Context, l ChatLibrary) h.Node {
	return h.Div(chatStack.Sheet(), h.P(chatLead.Sheet(), h.T("Every file you've attached and every file Glimmer has made for you. Type @files in the message box to use one again.")),
		c.storedFiles(ctx, true, func(ctx context.Context, f ChatStoredFile, gone func()) h.Node {
			asking := rx.New(false)
			var uses []h.Item
			for i, u := range f.Uses {
				if i > 0 {
					uses = append(uses, h.T(", "))
				}
				switch u.Kind {
				case "project":
					uses = append(uses, c.link(h.T("the project "+u.Name), "view", "project", "p", u.ID))
				case "skill":
					uses = append(uses, c.link(h.T("the skill "+u.Name), "view", "skills"))
				default:
					uses = append(uses, c.link(h.T(u.Name), "c", u.ID, "view", "", "p", ""))
				}
			}
			put := func(kind, id, name string) func() {
				return func() {
					do(c, ChatEdit, ChatEditIn{Do: "put", ID: f.ID, Value: kind + ":" + id}, func(struct{}) { c.reloadShelf(); c.say("Added to " + name + ".") })
				}
			}
			acts := []h.Item{chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Use in a message", func() { c.addFile(f.ChatFile); c.nav("view", ""); c.box.Focus() }), c.small(ctx, "Download", func() { download(fileURL(f.ChatFile)) })}
			if len(l.Projects) > 0 {
				acts = append(acts, c.small(ctx, "Add to a project", func() {
					c.pop.show("Add “"+f.Name+"” to", func(ctx context.Context) h.Node {
						items := []h.Item{chatForm.Sheet()}
						for _, p := range l.Projects {
							items = append(items, h.Div(c.small(ctx, projectName(p), func() { c.pop.open.Set(false); put("project", p.ID, p.Name)() })))
						}
						return h.Div(items...)
					})
				}))
			}
			acts = append(acts, c.small(ctx, "Delete", func() { asking.Set(true) }))
			return h.Div(h.IfElse(asking.Get, func(ctx context.Context) h.Node {
				q := "Delete this file for good?"
				if len(f.Uses) > 0 {
					q = "Delete this file for good? It's used in " + count(len(f.Uses), "place") + ", which stay without it."
				}
				return c.confirm(ctx, q, func() { asking.Set(false) }, func() {
					do(c, ChatEdit, ChatEditIn{Do: "remove", ID: f.ID, Value: "file"}, func(struct{}) { gone(); c.reloadShelf() })
				})
			}, func(ctx context.Context) h.Node {
				return h.Div(chatRemark.Sheet(), c.fileChip(f.ChatFile, func() []ChatFile { return []ChatFile{f.ChatFile} }), h.Span(meta.Sheet(), h.T(f.Name+", "+fileSize(f.Size)+", "+shortDate(f.At))),
					h.WhenItem(len(uses) > 0, h.Span(append([]h.Item{h.T("In ")}, uses...)...)), h.Div(acts...))
			}))
		}), h.WhenItem(l.Papers, h.Group(c.papers(ctx))))
}

// pickFile offers the stored files, and gives the ones picked to fn.
func (c *chatState) pickFile(title, button string, fn func(ChatFile)) {
	c.pop.show(title, func(ctx context.Context) h.Node {
		return c.storedFiles(ctx, false, func(ctx context.Context, f ChatStoredFile, _ func()) h.Node {
			used := rx.New(false)
			return h.Div(chatFact.Sheet(), h.Div(h.Div(h.T(f.Name)), h.Div(meta.Sheet(), h.T(fileSize(f.Size)+", "+shortDate(f.At)))), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
				if used.Get(t) {
					return "Added"
				}
				return button
			}), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, Disabled: used.Get, AriaLabel: kit.Lit(button + " " + f.Name)}, OnClick: func() { used.Set(true); fn(f.ChatFile) }}))
		})
	})
}

func (c *chatState) pickStored() {
	c.pickFile("Your files", "Attach", func(f ChatFile) {
		if !slices.ContainsFunc(c.files.Peek(), func(o ChatFile) bool { return o.ID == f.ID }) {
			c.addFile(f)
		}
	})
}

// ---- Reading aloud -----------------------------------------------------------------------------------

// respell writes words as the owner wants them said: rules has one on each
// line, such as "Werks = verks".
func respell(text, rules string) string {
	for _, l := range strings.Split(rules, "\n") {
		word, as, ok := strings.Cut(l, "=")
		if word, as = strings.TrimSpace(word), strings.TrimSpace(as); !ok || word == "" || as == "" {
			continue
		}
		re, err := regexp.Compile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(word) + `($|[^\pL\pN])`)
		if err != nil {
			continue
		}
		for range 2 { // neighbours share the space between them
			text = re.ReplaceAllString(text, "${1}"+strings.ReplaceAll(as, "$", "$$")+"${2}")
		}
	}
	return text
}

// ---- A break ---------------------------------------------------------------------------------------------

var chatBreaks = []kit.Option{{Value: "", Label: kit.Lit("Never")}, {Value: "30", Label: kit.Lit("After half an hour")}, {Value: "60", Label: kit.Lit("After an hour")}, {Value: "120", Label: kit.Lit("After two hours")}}

// minded counts how long the page has been in use without a pause, and says
// when it is time for one.
func (c *chatState) minded(ctx context.Context) {
	minutes, away, seen := 0, 0, true
	onVisible(ctx, func(on bool) { seen = on })
	var tick func()
	tick = func() {
		rx.After(ctx, time.Minute, func() {
			if seen {
				minutes, away = minutes+1, 0
			} else if away++; away >= 5 {
				minutes = 0
			}
			if n := numberIn(rx.New(c.shelf.Peek().Prefs.Look["breaks"]), 0); n > 0 && minutes >= n {
				minutes = 0
				c.rest.Set(true)
			}
			tick()
		})
	}
	tick()
}

func (c *chatState) restNote(ctx context.Context) h.Node {
	return h.Div(h.If(c.rest.Get, func(ctx context.Context) h.Node {
		return h.Div(chatFilter.Sheet(), h.Attr("role", "status"), h.Span(h.T("You've been here a while. A good moment for a break?")), c.small(ctx, "Thanks", func() { c.rest.Set(false) }))
	}))
}

// fullNote says when a chat has nearly reached what can be read at once.
func (c *chatState) fullNote(ctx context.Context) h.Node {
	full := func(t *rx.Track) string {
		l := c.turns.Get(t)
		if len(l) == 0 || l[len(l)-1].Used == nil || l[len(l)-1].Used.Full < 75 {
			return ""
		}
		return strconv.Itoa(l[len(l)-1].Used.Full)
	}
	return h.Div(h.If(func(t *rx.Track) bool { return full(t) != "" }, func(context.Context) h.Node {
		return h.P(chatSay.Sheet(), h.Attr("data-ec", "nearly-full"), h.Text(func(t *rx.Track) string {
			return "This chat is " + full(t) + "% full. When it is full, its beginning is summed up for Glimmer. A new chat for a new subject is quicker."
		}))
	}))
}

// ---- Research while it runs ---------------------------------------------------------------------------------

// researching says how far a research reply has come.
func (c *chatState) researching(ctx context.Context) h.Node {
	is := func(t *rx.Track) bool {
		l := c.turns.Get(t)
		return len(l) > 0 && l[len(l)-1].Research
	}
	return h.Div(h.If(is, func(ctx context.Context) h.Node {
		clock1 := seconds(ctx)
		return h.P(chatStepNote.Sheet(), h.Attr("data-ec", "progress"), h.Text(func(t *rx.Track) string {
			looked, read, sites := 0, 0, map[string]bool{}
			for _, s := range c.steps.Get(t) {
				if s.Tool == nil {
					continue
				}
				switch s.Tool.Name {
				case "web_search", "search_wikipedia", "search_files", "search_past_chats":
					looked++
				case "read_page", "read_file", "see_pages":
					read++
				}
				for _, v := range s.Tool.Sources {
					sites[v.Site] = true
				}
			}
			out := "Researching for " + clock(clock1.Get(t))
			if looked > 0 {
				out += ", " + count(looked, "search")
			}
			if read > 0 {
				out += ", " + count(read, "page") + " read"
			}
			if len(sites) > 0 {
				out += ", " + count(len(sites), "site")
			}
			return out + ". You can close this page; it goes on without you."
		}))
	}))
}
