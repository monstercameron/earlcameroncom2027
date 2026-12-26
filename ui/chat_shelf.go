package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Skills, tasks and connectors: their panels and forms.

// ---- Skills -----------------------------------------------------------------------------------

// splitIDs is the list a comma-joined value holds.
func splitIDs(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' })
}

// skillsOn are the skills in use.
func (c *chatState) skillsOn(t *rx.Track) []ChatSkill {
	var out []ChatSkill
	for _, id := range splitIDs(c.skill.Get(t)) {
		for _, s := range c.shelf.Get(t).Skills {
			if s.ID == id {
				out = append(out, s)
			}
		}
	}
	return out
}

func skillNames(l []ChatSkill) string {
	names := make([]string, len(l))
	for i, s := range l {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}

// useSkill turns a skill on, with the thinking it asks for, or off.
func (c *chatState) useSkill(id string, on bool) {
	l := slices.DeleteFunc(splitIDs(c.skill.Peek()), func(o string) bool { return o == id })
	if on {
		l = append(l, id)
	}
	c.skill.Set(strings.Join(l, ","))
	for _, s := range c.shelf.Peek().Skills {
		if on && s.ID == id && s.Effort != "" {
			c.effort.Set(s.Effort)
		}
	}
}

func (c *chatState) skillForm(ctx context.Context, l ChatLibrary, s ChatSkill) h.Node {
	name, about, ins, st := rx.New(s.Name), rx.New(s.About), rx.New(s.Instructions), rx.New(strings.Join(s.Starters, "\n"))
	effort, off := rx.New(s.Effort), map[string]bool{}
	tools := []h.Item{chatRows2.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Tools it can use")}
	for _, t := range l.Tools {
		off[t.Name] = slices.Contains(s.Off, t.Name)
		tools = append(tools, kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit(t.Label), Checked: rx.New(!off[t.Name]), OnChange: func(on bool) { off[t.Name] = !on }}))
	}
	return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", name, 0}, field{"What it's for", "Glimmer goes by this when it decides whether to pick the skill up.", about, 0}, field{"Instructions", "How Glimmer should work when this skill is on.", ins, 5},
		field{"Conversation starters", "One on each line.", st, 2}),
		kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Thinking when it is on"), Value: effort, Options: append([]kit.Option{{Value: "", Label: kit.Lit("As it is set in the chat")}}, chatEfforts...)}),
		h.Div(h.Div(chatSub.Sheet(), h.Attr("aria-hidden", "true"), h.T("Tools it can use")), h.Div(tools...)),
		h.Div(c.save(ctx, "Save skill", func() {
			var starters []string
			for _, v := range strings.Split(st.Peek(), "\n") {
				if v = strings.TrimSpace(v); v != "" {
					starters = append(starters, v)
				}
			}
			no := []string{}
			for n, on := range off {
				if on {
					no = append(no, n)
				}
			}
			slices.Sort(no)
			do(c, ChatSaveSkill, ChatSkill{ID: s.ID, Name: name.Peek(), About: about.Peek(), Instructions: ins.Peek(), Starters: starters, Effort: effort.Peek(), Off: no, Asked: s.Asked}, func(string) { c.reloadShelf(); c.say("Skill saved.") })
		})))
}

func (c *chatState) skills(ctx context.Context, l ChatLibrary) h.Node {
	items := []h.Item{chatStack.Sheet(), h.P(chatLead.Sheet(), h.T("A skill is a way of working: instructions, reference files and starters. Glimmer picks up the ones that fit by itself. Type / in the message box to turn on any you want, several at once if you like.")),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(),
			h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("multiple", ""), h.Attr("accept", ".md,.zip,.skill"), device.BindFiles(func(fs []device.File) {
				for _, f := range fs {
					app.Go(c.ctx, func(ctx context.Context) {
						names, err := ChatSkillsFrom.Call(ctx, multipart(f), nil, nil)
						if err != nil {
							c.fail(err)
							return
						}
						c.reloadShelf()
						c.say("Added " + strings.Join(names, ", ") + ".")
					})
				}
			})), cue("plus")(ctx), h.Span(h.T("Add from a file"))),
			h.WhenItem(canSee(true), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Show Glimmer how"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: c.showHow})),
			h.WhenItem(len(l.Skills) > 0, c.small(ctx, "Save them all", func() { download("/chat/skills.zip") }))),
		h.P(meta.Sheet(), h.T("A file is a SKILL.md or a zip, as used by Claude and other assistants. Read what is in one before you trust it.")),
		h.WhenItem(canSee(true), h.P(meta.Sheet(), h.T("Or do something on your screen while Glimmer watches, and it writes the skill."))),
		fold(ctx, "New skill", len(l.Skills) == 0, func(ctx context.Context) h.Node { return c.skillForm(ctx, l, ChatSkill{}) })}
	for _, s := range l.Skills {
		auto := rx.New(!s.Asked)
		items = append(items, h.Section(chatCard.Sheet(), h.Attr("aria-label", s.Name), h.H2(chatCardName.Sheet(), h.T(s.Name)), h.P(meta.Sheet(), h.T(s.About)),
			h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Chat with it"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { c.newChat("skill", s.ID) }}),
				c.small(ctx, "Save as a file", func() { download("/chat/skills.zip?id=" + s.ID) })),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Glimmer may pick it up by itself"), On: auto, OnChange: func(on bool) {
				do(c, ChatEdit, ChatEditIn{Do: "skill", ID: s.ID, On: on}, func(struct{}) { c.reloadShelf() })
			}}),
			fold(ctx, "Instructions and files", false, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), c.skillForm(ctx, l, s), c.shelfFiles(ctx, "skill", s.ID, s.Files), c.remove(ctx, "skill", s.ID, "Delete this skill?"))
			})))
	}
	items = append(items, h.H2(chatHead.Sheet(), h.T("Saved prompts")), h.P(meta.Sheet(), h.T("Type / and part of the name to use one.")), c.snippets(ctx, "prompt", "prompt", l.Prompts))
	return h.Div(items...)
}

// ---- Tasks ----------------------------------------------------------------------------------

var taskEvery = []kit.Option{{Value: "once", Label: kit.Lit("Once")}, {Value: "hour", Label: kit.Lit("Every hour")}, {Value: "day", Label: kit.Lit("Every day")}, {Value: "weekday", Label: kit.Lit("Monday to Friday")},
	{Value: "week", Label: kit.Lit("Every week")}, {Value: "month", Label: kit.Lit("Every month")}, {Value: "year", Label: kit.Lit("Every year")}, {Value: "never", Label: kit.Lit("Only when something happens")}}

func numberIn(s *rx.Signal[string], least int) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s.Peek()))
	return max(n, least)
}

func (c *chatState) taskForm(ctx context.Context, l ChatLibrary, k ChatTask) h.Node {
	if k.Every == "" {
		k.Every, k.Minute, k.Weekday, k.On = "day", 8*60, 1, true
	}
	num := func(n int) *rx.Signal[string] {
		if n == 0 {
			return rx.New("")
		}
		return rx.New(strconv.Itoa(n))
	}
	title, prompt, every := rx.New(k.Title), rx.New(k.Prompt), rx.New(k.Every)
	at, date, ends := rx.New(fmt.Sprintf("%02d:%02d", k.Minute/60, k.Minute%60)), rx.New(k.Date), rx.New(k.Ends)
	past, day, step, times := num(k.Minute%60), num(max(k.Day, 1)), num(max(k.Step, 1)), num(k.Times)
	watch, fresh, research := rx.New(k.Watch), rx.New(k.Fresh), rx.New(k.Research)
	effort, project, skills := rx.New(k.Effort), rx.New(k.Project), kit.NewList(k.Skills...)
	if len(k.Days) == 0 {
		k.Days = []int{k.Weekday}
	}
	on := kit.NewList()
	for _, d := range k.Days {
		on.Update(func(l []string) []string { return append(l, strconv.Itoa(d)) })
	}
	days, projects, all := []kit.Option{}, []kit.Option{{Value: "", Label: kit.Lit("None")}}, []kit.Option{}
	for d := 1; d <= 7; d++ {
		days = append(days, kit.Option{Value: strconv.Itoa(d % 7), Label: kit.Lit(time.Weekday(d % 7).String())})
	}
	for _, p := range l.Projects {
		if !p.Archived || p.ID == k.Project {
			projects = append(projects, kit.Option{Value: p.ID, Label: kit.Lit(projectName(p))})
		}
	}
	for _, s := range l.Skills {
		all = append(all, kit.Option{Value: s.ID, Label: kit.Lit(s.Name)})
	}
	small := func(label, name string, v *rx.Signal[string], hint string) h.Node {
		o := kit.TextFieldOpts{Label: kit.Lit(label), Name: name, Value: v, InputMode: "numeric"}
		if hint != "" {
			o.Description = kit.Lit(hint)
		}
		return kit.TextField(ctx, o)
	}
	clockField := func() h.Node {
		return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Time"), Name: "time", Value: at, Pattern: `[0-2]?\d:[0-5]\d`, InputMode: "numeric", Placeholder: kit.Lit("08:00")})
	}
	dateField := func(label, name string, v *rx.Signal[string]) h.Node {
		return kit.DateField(ctx, kit.DateFieldOpts{Label: kit.Lit(label), Name: name, Value: v, Clearable: true})
	}
	when := h.Div(h.Key(every.Get, func(ctx context.Context, e string) h.Node {
		switch e {
		case "never":
			return h.P(meta.Sheet(), h.T("Save it, then use “Web address” to have a program start it, or “Follow” to have it run when something in one of your connectors changes."))
		case "once":
			return h.Div(chatGrid.Sheet(), dateField("Day", "date", date), clockField())
		case "hour":
			return h.Div(chatGrid.Sheet(), small("Minutes past the hour", "past", past, ""), small("Every how many hours", "step", step, ""))
		case "weekday":
			return h.Div(chatGrid.Sheet(), clockField())
		case "week":
			return h.Div(chatForm.Sheet(), kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{Legend: kit.Lit("On"), Values: on, Options: days, Layout: kit.RadioInline}), h.Div(chatGrid.Sheet(), clockField(), small("Every how many weeks", "step", step, "")))
		case "month":
			return h.Div(chatGrid.Sheet(), small("Day of the month", "day", day, "31 is the last day."), clockField(), small("Every how many months", "step", step, ""))
		case "year":
			return h.Div(chatGrid.Sheet(), dateField("Day", "date", date), clockField(), small("Every how many years", "step", step, ""))
		}
		return h.Div(chatGrid.Sheet(), clockField(), small("Every how many days", "step", step, ""))
	}))
	put := func() {
		e, t := every.Peek(), ChatTask{ID: k.ID, Conv: k.Conv, Title: title.Peek(), Prompt: prompt.Peek(), TZ: localZone(), On: k.On || k.Next == 0}
		t.Every, t.ChatTaskOpts = e, ChatTaskOpts{Date: date.Peek(), Ends: ends.Peek(), Times: numberIn(times, 0), Watch: watch.Peek(), Fresh: fresh.Peek(), Research: research.Peek(), Effort: effort.Peek(), Project: project.Peek(), Skills: skills.Peek()}
		if e == "hour" {
			t.Minute = min(numberIn(past, 0), 59)
		} else {
			hh, mm, _ := strings.Cut(at.Peek(), ":")
			hr, e1 := strconv.Atoi(hh)
			mi, e2 := strconv.Atoi(mm)
			if e1 != nil || e2 != nil || hr > 23 || mi > 59 {
				c.problem.Set("Write the time as hours and minutes, such as 08:30.")
				return
			}
			t.Minute = hr*60 + mi
		}
		if e == "once" {
			t.Ends, t.Times = "", 0
		} else if e != "weekday" {
			t.Step = numberIn(step, 1)
		}
		if e == "week" {
			for _, d := range on.Peek() {
				n, _ := strconv.Atoi(d)
				t.Days = append(t.Days, n)
			}
			slices.Sort(t.Days)
			if len(t.Days) == 0 {
				c.problem.Set("Pick at least one day of the week.")
				return
			}
		}
		if e == "month" {
			t.Day = min(numberIn(day, 1), 31)
		}
		do(c, ChatSaveTask, t, func(string) { c.reloadShelf(); c.say("Task saved.") })
	}
	return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", title, 0}, field{"What to do", "Glimmer gets this message each time.", prompt, 3}),
		h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("How often"), Value: every, Options: taskEvery})), when,
		kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Only tell me when something has changed"), Checked: watch}),
		fold(ctx, "More options", false, func(ctx context.Context) h.Node {
			return h.Div(chatForm.Sheet(),
				h.Div(h.If(func(t *rx.Track) bool { e := every.Get(t); return e != "once" && e != "never" }, func(ctx context.Context) h.Node {
					return h.Div(chatGrid.Sheet(), h.WhenItem(every.Peek() != "year", dateField("First day", "first", date)), dateField("Last day", "ends", ends), small("Stop after this many runs", "times", times, "Leave empty to go on."))
				})),
				kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Start a new chat each time"), Checked: fresh}),
				kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Do deep research"), Checked: research}),
				h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Thinking"), Value: effort, Options: append([]kit.Option{{Value: "", Label: kit.Lit("As usual")}}, chatEfforts...)}),
					kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Project"), Value: project, Options: projects})),
				h.WhenItem(len(all) > 0, kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{Legend: kit.Lit("Skills"), Values: skills, Options: all, Layout: kit.RadioInline})))
		}),
		h.Div(c.save(ctx, "Save task", put)))
}

// taskIdeas are filled in for a new task.
var taskIdeas = []ChatTask{
	{Title: "Morning brief", Prompt: "Write my brief for today, on one screen. Begin with what needs me: what I left open in our latest chats, and what my other tasks found since yesterday. Then the weather where I am, and three pieces of news that I would care about, with links. Leave out a part that has nothing in it.", Every: "weekday", Minute: 8 * 60},
	{Title: "Check in with me", Prompt: "Look over what I left open in our latest chats, my other tasks, the cards I should practise, and what you remember of my plans. If something needs me now and you haven't told me yet, say so in two or three sentences, with what you suggest. If there is nothing like that, there is nothing new.", Every: "hour", Minute: 0, ChatTaskOpts: ChatTaskOpts{Watch: true, Step: 4}},
	{Title: "Weekly review", Prompt: "Look back at our chats of the last seven days. List what I decided, what I left open, and what I should do next.", Every: "week", Minute: 17 * 60, ChatTaskOpts: ChatTaskOpts{Days: []int{5}}},
	{Title: "Watch a page", Prompt: "Read https://go.dev/doc/devel/release and tell me if there is a new release.", Every: "day", Minute: 9 * 60, ChatTaskOpts: ChatTaskOpts{Watch: true}},
	{Title: "Word of the day", Prompt: "Teach me one Spanish word: what it means, how it's said, and two sentences with it. Never repeat one.", Every: "day", Minute: 7*60 + 30},
}

func (c *chatState) tasks(ctx context.Context, l ChatLibrary) h.Node {
	ideas := []h.Item{chatIdeas.Sheet(), h.Attr("role", "group"), h.Attr("aria-label", "Ideas for tasks"), h.Attr("data-ec", "ideas")}
	for _, k := range taskIdeas {
		ideas = append(ideas, h.Button(chatIdea.Sheet(), h.Attr("type", "button"), h.T(k.Title), h.OnClick(func(h.Event) {
			k.On = true
			c.popWide.show("New task", func(ctx context.Context) h.Node { return c.taskForm(ctx, l, k) })
		})))
	}
	items := []h.Item{chatStack.Sheet(), h.P(chatLead.Sheet(), h.T("A task asks Glimmer something at a set time, once or again and again. Each answer goes to the task's chat, which shows as new, and you get a notification if they are on. You can also just ask for one in a chat: “remind me on Friday to…”.")),
		h.P(meta.Sheet(), h.T("The site's server and the model both have to be running at the time.")),
		fold(ctx, "New task", len(l.Tasks) == 0, func(ctx context.Context) h.Node { return c.taskForm(ctx, l, ChatTask{}) }), h.Div(ideas...)}
	for _, k := range l.Tasks {
		next := "Paused."
		if k.On && k.Every == "never" {
			next = "Waiting."
		} else if k.On {
			next = "Next on " + time.Unix(k.Next, 0).Format("Monday 2 January at 15:04") + "."
		} else if k.Every == "once" {
			next = "Done or paused."
		}
		flip := "Pause"
		if !k.On {
			flip = "Resume"
		}
		items = append(items, h.Section(chatCard.Sheet(), h.Attr("aria-label", k.Title), h.H2(chatCardName.Sheet(), h.T(k.Title)), h.P(meta.Sheet(), h.T(k.When+". "+next)),
			h.WhenItem(k.Trouble != "", h.P(meta.Sheet(), h.Attr("data-ec", "trouble"), h.T(k.Trouble))),
			h.Div(chatActs.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Run now"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
					r := k
					r.Now = true
					do(c, ChatSaveTask, r, func(string) {
						c.reloadShelf()
						c.refresh()
						c.say("It's running. The answer will be in the task's chat.")
					})
				}}),
				c.small(ctx, flip, func() {
					r := k
					r.On = !k.On
					do(c, ChatSaveTask, r, func(string) { c.reloadShelf() })
				}),
				h.WhenItem(k.Conv != "", c.small(ctx, "Open its chat", func() { c.openChat(k.Conv) })),
				c.small(ctx, "Web address", func() { c.taskHook(k) }),
				h.WhenItem(k.Conn != "" || len(l.Connectors) > 0, c.small(ctx, "Follow", func() { c.taskFollow(l, k) })),
				c.small(ctx, "Past runs", func() { c.taskRuns(k) })),
			fold(ctx, "Change", false, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), c.taskForm(ctx, l, k), c.remove(ctx, "task", k.ID, "Delete this task? Its chat is kept."))
			})))
	}
	return h.Div(items...)
}

// taskHook shows the address that runs a task when a program calls it.
func (c *chatState) taskHook(k ChatTask) {
	set := func(on bool, said string) {
		c.pop.open.Set(false)
		do(c, ChatEdit, ChatEditIn{Do: "hook", ID: k.ID, On: on}, func(struct{}) { c.reloadShelf(); c.say(said) })
	}
	c.pop.show("Web address of “"+k.Title+"”", func(ctx context.Context) h.Node {
		if k.Hook == "" {
			return h.Div(chatForm.Sheet(), h.P(h.T("With a web address, another program can run this task: a build that failed, a form that was filled in, a button on your phone. What it sends is given to Glimmer to look at.")),
				h.Div(c.save(ctx, "Make an address", func() { set(true, "The task has a web address now.") })))
		}
		at := pageOrigin() + "/hook/" + k.Hook
		line := "curl -d 'What happened' " + at
		return h.Div(chatForm.Sheet(), h.P(h.T("Anyone who has this address can run the task, so treat it like a password. It takes a POST request, with up to 64 kB of text.")),
			h.Pre(chatIO.Sheet(), h.TabIndex(0), h.Attr("data-ec", "hook"), h.T(at)), h.Div(chatActs.Sheet(), chatLeft.Sheet(), copyButton(ctx, func() string { return at })),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Let these runs use my connectors and what is about me"), On: rx.New(k.Open), Common: kit.Common{Description: kit.Lit("Off is safer: what is sent may be written to trick Glimmer into passing something on.")}, OnChange: func(on bool) {
				do(c, ChatEdit, ChatEditIn{Do: "hookopen", ID: k.ID, On: on}, func(struct{}) { c.reloadShelf() })
			}}),
			h.H3(chatSub.Sheet(), h.T("From a terminal")), h.Pre(chatIO.Sheet(), h.TabIndex(0), h.T(line)),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), copyButton(ctx, func() string { return line }), c.small(ctx, "Make a new address", func() { set(true, "The old address no longer works.") }),
				h.WhenItem(k.Every != "never", c.small(ctx, "Take the address away", func() { set(false, "The address no longer works.") }))))
	})
}

// taskFollow has a task run when something in a connector changes.
func (c *chatState) taskFollow(l ChatLibrary, k ChatTask) {
	c.pop.show("What “"+k.Title+"” follows", func(ctx context.Context) h.Node {
		conns := []kit.Option{}
		for _, v := range l.Connectors {
			if v.On || v.ID == k.Conn {
				conns = append(conns, kit.Option{Value: v.ID, Label: kit.Lit(v.Name)})
			}
		}
		if len(conns) == 0 {
			return h.P(h.T("None of your connectors is on. Turn one on under Connectors."))
		}
		first := k.Conn
		if first == "" {
			first = conns[0].Value
		}
		conn, thing, at, state := rx.New(first), rx.New(k.Thing), rx.New(""), rx.New("")
		const typed = " "
		var list []ChatConnItem
		rev := rx.New(0) // of list
		rx.Effect(ctx, func(ctx context.Context, t *rx.Track) {
			id := conn.Get(t)
			state.Set("Looking at what it has…")
			app.Go(ctx, func(ctx context.Context) {
				got, err := ChatConnItems.Call(ctx, id)
				if ctx.Err() != nil {
					return
				}
				state.Set("")
				if err != nil {
					state.Set(messageOf(err))
				}
				if known := slices.ContainsFunc(got, func(v ChatConnItem) bool { return v.URI == thing.Peek() }); !known {
					if id == k.Conn && k.Thing != "" {
						at.Set(k.Thing)
						thing.Set(typed)
					} else if len(got) > 0 {
						thing.Set(got[0].URI)
					} else {
						thing.Set(typed)
					}
				}
				list = got
				rev.Set(rev.Peek() + 1)
			})
		})
		put := func(in ChatFollowIn, said string) {
			state.Set("One moment…")
			app.Go(c.ctx, func(ctx context.Context) {
				if _, err := ChatFollow.Call(ctx, in); err != nil {
					state.Set(messageOf(err))
					return
				}
				c.pop.open.Set(false)
				c.reloadShelf()
				c.say(said)
			})
		}
		return h.Div(chatForm.Sheet(), h.P(h.T("The task runs whenever this changes, and Glimmer is shown what is different.")),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Connector"), Value: conn, Options: conns}),
			h.Div(h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
				things := []kit.Option{}
				for _, v := range list {
					things = append(things, kit.Option{Value: v.URI, Label: kit.Lit(cutText(v.Name, 80))})
				}
				return kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("What to follow"), Value: thing, Options: append(things, kit.Option{Value: typed, Label: kit.Lit("Something else, by its address")})})
			})),
			h.Div(h.If(func(t *rx.Track) bool { return thing.Get(t) == typed }, func(ctx context.Context) h.Node {
				return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Address"), Name: "uri", Value: at, Common: kit.Common{Description: kit.Lit("As the connector writes it, such as tickets://open/42.")}})
			})),
			h.P(meta.Sheet(), h.Attr("role", "status"), h.Text(state.Get)),
			kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Let these runs use my connectors and what is about me"), On: rx.New(k.Open), Common: kit.Common{Description: kit.Lit("Off is safer: what changed may have been written to trick Glimmer into passing something on.")}, OnChange: func(on bool) {
				do(c, ChatEdit, ChatEditIn{Do: "hookopen", ID: k.ID, On: on}, func(struct{}) { c.reloadShelf() })
			}}),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Follow it", func() {
				in := ChatFollowIn{Task: k.ID, Conn: conn.Peek(), URI: thing.Peek()}
				if in.URI == typed {
					if in.URI = strings.TrimSpace(at.Peek()); in.URI == "" {
						state.Set("Write its address first.")
						return
					}
				}
				for _, v := range list {
					if v.URI == in.URI {
						in.Name = v.Name
					}
				}
				put(in, "The task runs when that changes.")
			}), h.WhenItem(k.Conn != "", c.small(ctx, "Stop following", func() { put(ChatFollowIn{Task: k.ID}, "The task doesn't follow it any more.") }))))
	})
}

func (c *chatState) taskRuns(k ChatTask) {
	c.pop.show("Past runs of “"+k.Title+"”", func(ctx context.Context) h.Node {
		runs, ready := rx.NewEqual([]ChatTaskRun{}, never), rx.New(false)
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatRuns.Call(ctx, k.ID)
			if err != nil {
				c.fail(err)
			}
			runs.Set(l)
			ready.Set(true)
		})
		return h.Div(h.Key(ready.Get, func(ctx context.Context, on bool) h.Node {
			if !on {
				return h.P(meta.Sheet(), h.T("Looking…"))
			}
			if len(runs.Peek()) == 0 {
				return h.P(meta.Sheet(), h.T("It hasn't run yet."))
			}
			items := []h.Item{chatRows2.Sheet()}
			for _, r := range runs.Peek() {
				how := map[string]string{"running": "Running", "done": "Done", "failed": "Didn't work", "quiet": "Nothing had changed"}[r.Status]
				when := time.Unix(r.At, 0).Format("Mon 2 January, 15:04")
				head := h.Node(h.Span(h.T(when)))
				if r.Conv != "" && r.Msg != "" && r.Status != "quiet" {
					head = h.A(chatUnder.Sheet(), h.Href(messageURL(r.Conv, r.Msg, "")), h.T(when), h.OnClick(func(e h.Event) {
						if plainClick(e) {
							e.PreventDefault()
							c.pop.open.Set(false)
							c.nav("c", r.Conv, "m", r.Msg, "view", "", "a", "", "v", "")
						}
					}))
				}
				items = append(items, h.Li(chatFound.Sheet(), head, h.Span(meta.Sheet(), h.T(how)), h.WhenItem(r.Note != "", h.Span(h.T(cutText(r.Note, 220))))))
			}
			return h.Ul(items...)
		}))
	})
}

// ---- Connectors ---------------------------------------------------------------------------------

func (c *chatState) connected(name string, v ChatConnected) {
	c.reloadShelf()
	switch {
	case v.SignIn:
		c.say(name + " is saved. Sign in to it to use it.")
		c.signIn(v.ID)
	case v.Problem != "":
		c.problem.Set(name + " is saved, but it can't be used yet. " + v.Problem)
	default:
		c.say("Connected. It offers " + count(len(v.Tools), "tool") + ": " + cutText(strings.Join(v.Tools, ", "), 160))
	}
}

// signIn starts a connector's sign-in. Browsers only open a tab at a click,
// so it is offered as a link.
func (c *chatState) signIn(id string) {
	c.pop.show("Sign in to the connector", func(ctx context.Context) h.Node {
		page, why := rx.New(""), rx.New("")
		app.Go(ctx, func(ctx context.Context) {
			p, err := ChatSignIn.Call(ctx, ChatSignInIn{ID: id, Origin: pageOrigin()})
			switch {
			case err != nil:
				why.Set(messageOf(err))
			case p == "":
				c.pop.open.Set(false)
				c.reloadShelf()
				c.say("Connected. It didn't ask for a sign-in.")
			default:
				page.Set(p)
			}
		})
		return h.Div(chatForm.Sheet(), h.Div(h.Key(func(t *rx.Track) string { return page.Get(t) + why.Get(t) }, func(ctx context.Context, _ string) h.Node {
			switch {
			case why.Peek() != "":
				return h.P(h.T(why.Peek() + " If it needs a client ID, make one in its developer settings with the address " + pageOrigin() + "/chat/oauth, and add it to the connector."))
			case page.Peek() == "":
				return h.P(meta.Sheet(), h.Attr("role", "status"), h.T("Asking the connector where to sign in…"))
			}
			return h.Div(chatForm.Sheet(), h.P(h.T("Its own page opens in a new tab. When you've agreed there, come back here.")),
				h.Div(c.save(ctx, "Open the sign-in page", func() { openTab(page.Peek()); c.pop.open.Set(false) })))
		})))
	})
}

func (c *chatState) connectors(ctx context.Context, l []ChatConnector) h.Node {
	form := func(ctx context.Context, k ChatConnector) h.Node {
		name, link, auth := rx.New(k.Name), rx.New(k.URL), rx.New("")
		client, secret := rx.New(k.Client), rx.New("")
		var hs []string
		for n := range k.Headers {
			hs = append(hs, n+": (kept)")
		}
		slices.Sort(hs)
		headers := rx.New(strings.Join(hs, "\n"))
		hint := "Only if it needs one. It is kept on the server."
		if k.HasAuth {
			hint = "One is saved. Write another to replace it."
		}
		put := func(on bool) func() {
			return func() {
				v := ChatConnector{ID: k.ID, Name: name.Peek(), URL: link.Peek(), Auth: auth.Peek(), On: on, Client: client.Peek(), Secret: secret.Peek(), Headers: map[string]string{}}
				for _, s := range strings.Split(headers.Peek(), "\n") {
					if n, val, _ := strings.Cut(s, ":"); strings.TrimSpace(s) != "" {
						if val = strings.TrimSpace(val); val == "(kept)" {
							val = ""
						}
						v.Headers[strings.TrimSpace(n)] = val
					}
				}
				if on {
					c.say("Connecting…")
				}
				do(c, ChatSaveConnector, v, func(got ChatConnected) {
					if on {
						c.connected(v.Name, got)
						return
					}
					c.reloadShelf()
					c.say("Switched off.")
				})
			}
		}
		return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Name", "", name, 0}, field{"Server address", "Such as https://example.com/mcp", link, 0}, field{"Access token", hint, auth, 0}),
			fold(ctx, "More ways to sign in", len(hs) > 0, func(ctx context.Context) h.Node {
				return h.Div(chatForm.Sheet(), c.fields(ctx, field{"Extra headers", "One on each line, as Name: value.", headers, 2},
					field{"Client ID", "For a sign-in page that doesn't hand one out. Its return address is " + pageOrigin() + "/chat/oauth", client, 0}, field{"Client secret", "Only if there is one. It is kept on the server.", secret, 0}))
			}),
			h.Div(chatActs.Sheet(), c.save(ctx, "Connect", put(true)), h.WhenItem(k.On, c.small(ctx, "Switch off", put(false)))))
	}
	items := []h.Item{fold(ctx, "New connector", false, func(ctx context.Context) h.Node { return form(ctx, ChatConnector{}) })}
	for _, k := range l {
		state := " (off)"
		if k.On {
			state = ""
		}
		items = append(items, fold(ctx, k.Name+state, c.unfolded["connector "+k.ID], func(ctx context.Context) h.Node {
			acts := []h.Item{chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Check it again", func() {
				do(c, ChatConnect, k.ID, func(v ChatConnected) { c.connected(k.Name, v) })
			})}
			if !k.HasAuth {
				label := "Sign in"
				if k.Signed {
					label = "Sign in again"
				}
				acts = append(acts, c.small(ctx, label, func() { c.signIn(k.ID) }))
			}
			if k.Data {
				acts = append(acts, c.small(ctx, "Its files", func() { c.connItems(k) }))
			}
			ask := "Remove this connector?"
			if slices.ContainsFunc(k.Skills, func(s ChatConnSkill) bool { return s.Have != "" }) {
				ask = "Remove this connector, and the skills you added from it?"
			}
			return h.Div(chatForm.Sheet(), h.Div(acts...), c.connTools(ctx, k), c.connSkills(ctx, k), form(ctx, k), c.remove(ctx, "connector", k.ID, ask))
		}))
	}
	return h.Div(items...)
}

var toolRules = []kit.Option{{Value: "allow", Label: kit.Lit("Allow")}, {Value: "ask", Label: kit.Lit("Ask me first")}, {Value: "never", Label: kit.Lit("Never")}}

// connTools says what Glimmer may do with each of a connector's tools.
func (c *chatState) connTools(ctx context.Context, k ChatConnector) h.Node {
	if len(k.Tools) == 0 {
		return h.P(meta.Sheet(), h.T("Its tools are listed here once it is connected."))
	}
	set := func(rule string, tools ...ChatConnTool) {
		c.unfolded["connector "+k.ID] = true
		app.Go(c.ctx, func(ctx context.Context) {
			for _, t := range tools {
				if _, err := ChatEdit.Call(ctx, ChatEditIn{Do: "rule", ID: k.ID, Value: t.Name + " " + rule}); err != nil {
					c.fail(err)
					return
				}
			}
			c.reloadShelf()
		})
	}
	items := []h.Item{chatRows2.Sheet()}
	for _, t := range k.Tools {
		about := cutText(t.About, 160)
		if t.Reads {
			about = strings.TrimSpace("Only reads. " + about)
		}
		items = append(items, h.Li(chatFact.Sheet(), h.Div(h.Div(h.T(t.Title)), h.Div(meta.Sheet(), h.T(about))),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("What to do about " + t.Title), HideLabel: true, Value: rx.New(t.Rule), Options: toolRules, Common: kit.Common{Size: kit.SizeSm}, OnChange: func(v string) { set(v, t) }})))
	}
	return fold(ctx, count(len(k.Tools), "tool"), c.unfolded["connector "+k.ID], func(ctx context.Context) h.Node {
		return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T("Glimmer asks you before it uses a tool that might change something, unless you say otherwise.")),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Allow all", func() { set("allow", k.Tools...) }), c.small(ctx, "Ask about all", func() { set("ask", k.Tools...) }), c.small(ctx, "As they come", func() { set("", k.Tools...) })),
			h.Div(h.Attr("data-ec", "rules"), h.Ul(items...)))
	})
}

// connSkills lists the skills a connector offers. Glimmer uses one only after
// the owner has read it and added it.
func (c *chatState) connSkills(ctx context.Context, k ChatConnector) h.Node {
	if len(k.Skills) == 0 {
		return h.Div()
	}
	items := []h.Item{chatRows2.Sheet(), h.Attr("data-ec", "conn-skills")}
	for _, s := range k.Skills {
		label, about := "Look at it", s.About
		switch s.Have {
		case "yes":
			label, about = "Look again", strings.TrimSpace("Added. "+about)
		case "old":
			label, about = "See what is new", strings.TrimSpace("Changed since you added it; Glimmer still uses yours. "+about)
		}
		items = append(items, h.Li(chatFact.Sheet(), h.Div(h.Div(h.T(s.Name)), h.Div(meta.Sheet(), h.T(cutText(about, 220)))),
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(label + ": " + s.Name)}, OnClick: func() { c.seeSkill(k, s) }})))
	}
	return fold(ctx, count(len(k.Skills), "skill"), c.unfolded["connector "+k.ID], func(context.Context) h.Node { return h.Ul(items...) })
}

// seeSkill shows a connector's skill, with a button to add just that.
func (c *chatState) seeSkill(k ChatConnector, s ChatConnSkill) {
	c.popWide.show(s.Name+", from "+k.Name, func(ctx context.Context) h.Node {
		got, state := rx.NewEqual(ChatSkillSeen{}, never), rx.New("Fetching it…")
		ask := func(mark string) {
			app.Go(ctx, func(ctx context.Context) {
				v, err := ChatTakeSkill.Call(ctx, ChatSkillAsk{Conn: k.ID, URI: s.URI, Mark: mark})
				if err != nil {
					state.Set(messageOf(err))
					return
				}
				if state.Set(""); mark == "" {
					got.Set(v)
					return
				}
				c.popWide.open.Set(false)
				c.unfolded["connector "+k.ID] = true
				c.reloadShelf()
				c.say("Added the skill " + v.Name + ". Glimmer picks it up when it fits; type / to turn it on yourself.")
			})
		}
		ask("")
		return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.Attr("role", "status"), h.Text(state.Get)),
			h.Div(h.If(func(t *rx.Track) bool { return got.Get(t).Mark != "" }, func(ctx context.Context) h.Node {
				v := got.Peek()
				items := []h.Item{chatPlan.Sheet()}
				for _, f := range v.Files {
					items = append(items, h.Li(h.T(f)))
				}
				label := "Add this skill"
				if s.Have != "" {
					label = "Use this version"
				}
				return h.Div(chatForm.Sheet(), h.P(meta.Sheet(), h.T("These instructions are "+k.Name+"'s, not yours. Read them before you add them: Glimmer follows them whenever they fit.")),
					h.Pre(chatIO.Sheet(), chatIOTall.Sheet(), h.Attr("data-ec", "skill-text"), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", "Its instructions"), h.T(v.Text)),
					h.WhenItem(len(v.Files) > 0, h.Div(h.H3(chatSub.Sheet(), h.T("Its other files, "+fileSize(v.Size)+" in all")), h.Ul(items...))),
					h.Div(c.save(ctx, label, func() { state.Set("Adding it…"); ask(v.Mark) })))
			})))
	})
}

// connItems lists what a connector lets the owner attach.
func (c *chatState) connItems(k ChatConnector) {
	c.pop.show("Files from "+k.Name, func(ctx context.Context) h.Node {
		list, state, find := rx.NewEqual([]ChatConnItem{}, never), rx.New("Looking…"), rx.New("")
		app.Go(ctx, func(ctx context.Context) {
			l, err := ChatConnItems.Call(ctx, k.ID)
			if err != nil {
				state.Set(messageOf(err))
				return
			}
			if state.Set(""); len(l) == 0 {
				state.Set("It has nothing to attach.")
			}
			list.Set(l)
		})
		seen := func(t *rx.Track) []ChatConnItem {
			w := strings.ToLower(find.Get(t))
			var out []ChatConnItem
			for _, v := range list.Get(t) {
				if strings.Contains(strings.ToLower(v.Name+" "+v.About), w) && len(out) < 100 {
					out = append(out, v)
				}
			}
			return out
		}
		return h.Div(chatForm.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Find"), Name: "find", Kind: kit.KindSearch, Value: find}),
			h.P(meta.Sheet(), h.Attr("role", "status"), h.Text(state.Get)),
			h.Ul(chatRows2.Sheet(), h.ForSlice(seen, func(v ChatConnItem) string { return v.URI }, nil, func(ctx context.Context, item rx.Read[ChatConnItem], _ rx.Read[int]) h.Node {
				v := item.Peek()
				return h.Li(chatFact.Sheet(), h.Div(h.Div(h.T(v.Name)), h.Div(meta.Sheet(), h.T(cutText(v.About, 120)))), c.small(ctx, "Attach", func() {
					state.Set("Fetching " + v.Name + "…")
					app.Go(c.ctx, func(ctx context.Context) {
						f, err := ChatConnFile.Call(ctx, ChatConnAsk{ID: k.ID, URI: v.URI, Name: v.Name})
						if err != nil {
							state.Set(messageOf(err))
							return
						}
						c.addFile(f)
						state.Set(v.Name + " is attached to your message.")
					})
				}))
			})))
	})
}

// connPrompt puts a connector's prompt in the message box, after asking for
// what goes in its blanks.
func (c *chatState) connPrompt(k ChatConnector, p ChatConnPromptInfo) {
	fill := func(args map[string]string) {
		do(c, ChatConnPrompt, ChatConnAsk{ID: k.ID, Name: p.Name, Args: args}, func(s string) {
			c.draft.Set(strings.TrimSpace(s))
			c.box.Focus()
		})
	}
	if len(p.Args) == 0 {
		fill(nil)
		return
	}
	c.pop.show(p.Title, func(ctx context.Context) h.Node {
		f, wrong := c.cardFields(ctx, p.Args), rx.New("")
		return h.Div(chatForm.Sheet(), h.WhenItem(p.About != "", h.P(meta.Sheet(), h.T(p.About))), f.node, problem(wrong), h.Div(c.save(ctx, "Put it in the message", func() {
			got, why := f.read()
			if wrong.Set(why); why != "" {
				return
			}
			args := map[string]string{}
			for n, v := range got {
				args[n] = fmt.Sprint(v)
			}
			c.pop.open.Set(false)
			fill(args)
		})))
	})
}
