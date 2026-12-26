package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// said is one request to a scripted model, and turn what it answers.
type said struct {
	System, Last string // the instructions, and the last message
	All          string
	Tools        []string
	Results      []string // what tools have returned since the last question
}

type turn struct {
	Text string
	Call string // a tool's name, a space and its arguments
	Fail string
	Wait func() // before it answers
}

// following is a Chat whose model answers as fn says.
func following(t *testing.T, fn func(said) turn) *Chat {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var in struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []struct{ Function struct{ Name string } }
		}
		_ = json.Unmarshal(raw, &in)
		q := said{All: string(raw)}
		for i, m := range in.Messages {
			var s string
			if json.Unmarshal(m.Content, &s) != nil {
				s = string(m.Content)
			}
			switch {
			case i == 0 && m.Role == "system":
				q.System = s
			case m.Role == "tool":
				q.Results = append(q.Results, s)
			case m.Role == "user" && !strings.HasPrefix(s, "("):
				q.Last, _, _ = strings.Cut(s, "\n\n(Sent ")
				q.Results = nil
			}
		}
		for _, d := range in.Tools {
			q.Tools = append(q.Tools, d.Function.Name)
		}
		mu.Lock()
		a := fn(q)
		mu.Unlock()
		if a.Wait != nil {
			a.Wait()
		}
		send := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b) }
		one := func(delta map[string]any, why any) {
			send(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": why}}})
		}
		why := "stop"
		switch {
		case a.Fail != "":
			http.Error(w, `{"error":{"message":`+toJSON(a.Fail)+`}}`, 400)
			return
		case a.Call != "":
			name, args, _ := strings.Cut(a.Call, " ")
			one(map[string]any{"content": a.Text, "tool_calls": []any{map[string]any{"index": 0, "id": "k" + newID(), "function": map[string]any{"name": name, "arguments": args}}}}, nil)
			why = "tool_calls"
		default:
			one(map[string]any{"content": a.Text}, nil)
		}
		one(map[string]any{}, why)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := New(t.Context(), s, NewGlimmer(srv.URL, "k", "m"), NewWeb(""), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	c.Web.AllowPrivate = true
	return c
}

func chatting(q said) bool { return strings.HasPrefix(q.System, "You are Glimmer") }

// put sends a message at the end of a conversation and returns the reply.
func put(t *testing.T, c *Chat, cv Conv, text string) (Conv, Message) {
	t.Helper()
	ctx := context.Background()
	if cv.ID != "" {
		now, err := c.Store.Conv(ctx, cv.ID)
		if err != nil {
			t.Fatal(err)
		}
		cv.Leaf = now.Leaf
	}
	cv, err := c.Send(ctx, Ask{Conv: cv, Parent: cv.Leaf, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	now, _ := c.Store.Conv(ctx, cv.ID)
	m, err := c.Store.Message(ctx, now.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	return now, m
}

func TestMemories(t *testing.T) {
	var last said
	c := following(t, func(q said) turn {
		if !chatting(q) {
			if strings.Contains(q.System, "You keep notes") {
				return turn{Text: "### Work\nEarl builds boats."}
			}
			return turn{Text: "Fine"}
		}
		last = q
		if name, args, ok := strings.Cut(q.Last, " "); ok && slices.Contains(q.Tools, name) && len(q.Results) == 0 {
			return turn{Call: name + " " + args}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	alone, _ := c.Store.SaveProject(ctx, Project{Name: "Secret", Alone: true})
	open, _ := c.Store.SaveProject(ctx, Project{Name: "Open"})
	put(t, c, Conv{}, `remember {"fact":"Likes herons"}`)
	put(t, c, Conv{ProjectID: alone}, `remember {"fact":"Builds a submarine"}`)
	ms, _ := c.Store.Memories(ctx)
	if len(ms) != 2 || ms[0].Project != "" || ms[1].Project != alone {
		t.Fatalf("%+v", ms)
	}
	// A project that keeps to itself sees its own memories and nobody else does.
	put(t, c, Conv{ProjectID: alone}, "hello")
	if !strings.Contains(last.System, "submarine") || strings.Contains(last.System, "herons") {
		t.Error("the project's chat has the wrong memories")
	}
	put(t, c, Conv{ProjectID: open}, "hello")
	if strings.Contains(last.System, "submarine") || !strings.Contains(last.System, "herons") {
		t.Error("an ordinary project's chat has the wrong memories")
	}
	// Corrected and forgotten from a chat; one of another scope can't be.
	put(t, c, Conv{}, `remember {"fact":"Likes egrets","replaces":"`+ms[0].ID+`"}`)
	_, m := put(t, c, Conv{}, `forget {"code":"`+ms[1].ID+`"}`)
	if m.Steps[0].Tool.Status != "failed" {
		t.Error("an ordinary chat could forget a project's own memory")
	}
	ms, _ = c.Store.Memories(ctx)
	if len(ms) != 2 || ms[0].Text != "Likes egrets" {
		t.Errorf("%+v", ms)
	}
	put(t, c, Conv{}, `forget {"code":"`+ms[0].ID+`"}`)
	log, _ := c.Store.MemoryLog(ctx)
	what := ""
	for _, l := range log {
		what += l.What + " " + l.By + ","
	}
	if what != "deleted model,changed model,added model,added model," {
		t.Error(what)
	}
	// Past chats keep to the same border.
	if s, _ := c.pastChats(ctx, "submarine", "", ""); strings.Contains(s, "submarine\"") {
		t.Error("an ordinary chat found the project's chat")
	}
	if s, _ := c.pastChats(ctx, "submarine", "", alone); !strings.Contains(s, "submarine") {
		t.Error("the project can't find its own chat")
	}
	// The digest.
	d, err := c.WriteDigest(ctx, "")
	if err != nil || d.Text != "### Work\nEarl builds boats." {
		t.Fatal(d, err)
	}
	_, m = put(t, c, Conv{}, "hello")
	if !strings.Contains(last.System, "Earl builds boats") || m.Used == nil || !m.Used.Digest {
		t.Errorf("no digest: %+v", m.Used)
	}
	p := c.Prefs(ctx)
	p.NoDigest = true
	_ = c.SavePrefs(ctx, p)
	if put(t, c, Conv{}, "hello"); strings.Contains(last.System, "Earl builds boats") {
		t.Error("the digest is still used when it is off")
	}
	// In from another assistant.
	n, err := c.ImportMemories(ctx, "# About you\n- Lives in Porto\n* [2025-01-02] - Has two cats\n1. lives in porto\n```\nWork:\n", "")
	if err != nil || n != 2 {
		t.Error(n, err)
	}
	ms, _ = c.Store.MemoriesIn(ctx, "")
	if len(ms) != 2 || ms[0].Text != "Lives in Porto" || ms[1].Text != "Has two cats" {
		t.Errorf("%+v", ms)
	}
	if err := c.Store.DeleteMemory(ctx, "*", "owner"); err != nil {
		t.Fatal(err)
	}
	log, _ = c.Store.MemoryLog(ctx)
	if ms, _ = c.Store.Memories(ctx); len(ms)+len(log) != 0 || c.Store.Digest(ctx, "").Text != "" {
		t.Error("forgetting everything left something")
	}
}

func TestSkills(t *testing.T) {
	var last said
	c := following(t, func(q said) turn {
		if chatting(q) {
			last = q
		}
		if chatting(q) && strings.HasPrefix(q.Last, "review") && len(q.Results) == 0 {
			return turn{Call: `use_skill {"name":"house-style"}`}
		}
		if chatting(q) && strings.HasPrefix(q.Last, "save") && len(q.Results) == 0 {
			return turn{Call: `save_skill {"name":"House style","about":"How we write","instructions":"No adverbs at all."}`}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	var b bytes.Buffer
	src := map[string]string{
		"pack/house/SKILL.md":  "---\nname: house-style\ndescription: >\n  How we write.\n  Use it for letters.\nlicense: MIT\n---\n\n# Rules\n\nNo adverbs.\n",
		"pack/house/words.txt": "utilise → use",
		"pack/other/SKILL.md":  "---\nname: \"counting\"\ndescription: Count things\n---\nCount.",
		"pack/other/font.ttf":  "\x00\x01\x00\x00junk",
		"pack/readme.md":       "not a skill",
	}
	zipOf(t, &b, src)
	names, err := c.ImportSkills(ctx, b.Bytes())
	if err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
	all, _ := c.Store.Skills(ctx)
	if len(all) != 2 || all[1].Name != "House style" || all[1].About != "How we write. Use it for letters." || all[1].Instructions != "# Rules\n\nNo adverbs." {
		t.Fatalf("%+v", all)
	}
	house, _ := c.Store.Skill(ctx, all[1].ID)
	if len(house.Files) != 1 || house.Files[0].Name != "words.txt" {
		t.Errorf("%+v", house.Files)
	}
	// Glimmer picks it up when it fits.
	_, m := put(t, c, Conv{}, "review my letter")
	if !strings.Contains(m.Steps[0].Tool.Result, "No adverbs.") || !strings.Contains(m.Steps[0].Tool.Result, "utilise") || !slices.Contains(m.Used.Skills, "House style") {
		t.Errorf("%+v %+v", m.Steps[0].Tool, m.Used)
	}
	// Switched off, it isn't offered. Several can be on at once.
	house.Off = true
	if _, err := c.Store.SaveSkill(ctx, house); err != nil {
		t.Fatal(err)
	}
	put(t, c, Conv{}, "hello")
	if strings.Contains(last.System, "House style") || !strings.Contains(last.System, "Counting") {
		t.Error("the list of skills is wrong")
	}
	cv, _ := put(t, c, Conv{Skills: []string{all[0].ID, all[1].ID}}, "hello")
	if !strings.Contains(last.System, "No adverbs.") || !strings.Contains(last.System, "Skill: Counting") {
		t.Error("both skills should be on")
	}
	if err := c.Store.DeleteSkill(ctx, all[0].ID); err != nil {
		t.Fatal(err)
	}
	if cv, _ = c.Store.Conv(ctx, cv.ID); len(cv.Skills) != 1 {
		t.Errorf("%v", cv.Skills)
	}
	// Made in a chat, over the one of that name; and out and in again.
	put(t, c, Conv{}, "save this")
	b.Reset()
	if err := c.ZipSkills(ctx, &b); err != nil {
		t.Fatal(err)
	}
	_ = c.Store.DeleteSkill(ctx, house.ID)
	if names, err := c.ImportSkills(ctx, b.Bytes()); err != nil || len(names) != 1 || names[0] != "House style" {
		t.Fatal(names, err)
	}
	all, _ = c.Store.Skills(ctx)
	if house, _ = c.Store.Skill(ctx, all[0].ID); house.Instructions != "No adverbs at all." || len(house.Files) != 1 {
		t.Errorf("%+v", house)
	}
	if _, err := c.ImportSkills(ctx, []byte("just text")); err == nil {
		t.Error("that isn't a skill")
	}
}

func TestNextRun(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	now := at("2026-12-22 10:00") // a Tuesday
	for _, x := range []struct {
		s    Schedule
		want string
	}{
		{Schedule{Every: "day", Minute: 540}, "2026-12-23 09:00"},
		{Schedule{Every: "once", Minute: 660}, "2026-12-22 11:00"},
		{Schedule{Every: "once", Minute: 540, TaskOpts: TaskOpts{Date: "2027-03-01"}}, "2027-03-01 09:00"},
		{Schedule{Every: "once", Minute: 540, TaskOpts: TaskOpts{Date: "2026-12-01"}}, ""},
		{Schedule{Every: "weekday", Minute: 0, TaskOpts: TaskOpts{Date: "2026-12-26"}}, "2026-12-28 00:00"},
		{Schedule{Every: "week", Weekday: 1}, "2026-12-28 00:00"},
		{Schedule{Every: "week", TaskOpts: TaskOpts{Days: []int{5, 4}}}, "2026-12-24 00:00"},
		{Schedule{Every: "week", TaskOpts: TaskOpts{Days: []int{2}, Step: 2, Date: "2026-12-15"}}, "2026-12-29 00:00"},
		{Schedule{Every: "month", TaskOpts: TaskOpts{Day: 31, Date: "2027-02-01"}}, "2027-02-28 00:00"},
		{Schedule{Every: "month", TaskOpts: TaskOpts{Day: 15, Step: 3, Date: "2026-12-01"}}, "2027-03-15 00:00"},
		{Schedule{Every: "year", TaskOpts: TaskOpts{Date: "2020-02-29"}}, "2027-02-28 00:00"},
		{Schedule{Every: "day", TaskOpts: TaskOpts{Step: 3, Date: "2026-12-20"}}, "2026-12-23 00:00"},
		{Schedule{Every: "day", Minute: 540, TaskOpts: TaskOpts{Ends: "2026-12-22"}}, ""},
		{Schedule{Every: "hour", Minute: 15}, "2026-12-22 10:15"},
		{Schedule{Every: "hour", Minute: 0, TaskOpts: TaskOpts{Step: 6}}, "2026-12-22 12:00"},
		{Schedule{Every: "day", Minute: 540, TZ: "America/New_York"}, "2026-12-22 14:00"},
	} {
		got := x.s.NextRun(now)
		if x.want == "" {
			if !got.IsZero() {
				t.Errorf("%+v: %v, want never", x.s, got)
			}
		} else if !got.Equal(at(x.want)) {
			t.Errorf("%+v: %v, want %s", x.s, got, x.want)
		}
	}
}

func TestTasks(t *testing.T) {
	answer := "The price is 10."
	c := following(t, func(q said) turn {
		if chatting(q) && strings.HasPrefix(q.Last, "save_task ") && len(q.Results) == 0 {
			return turn{Call: q.Last}
		}
		if chatting(q) && len(q.Results) > 0 {
			return turn{Text: q.Results[0]}
		}
		return turn{Text: answer}
	})
	ctx := context.Background()
	// A run still looks at the clock while it winds down, so setting it has to
	// be safe.
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC).UnixMilli())
	c.Store.now = func() time.Time { return time.UnixMilli(clock.Load()).UTC() }
	_ = c.Store.SetSetting(ctx, "tz", "America/New_York")
	_, m := put(t, c, Conv{}, `save_task {"title":"Price","prompt":"What does it cost?","every":"day","time":"09:00","times":4,"watch":true}`)
	if !strings.Contains(m.Plain(), "next on Tuesday 22 December 2026 at 09:00") {
		t.Fatal(m.Plain())
	}
	soon := func(what string, ok func() bool) {
		t.Helper()
		for range 1000 {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(what)
	}
	ran := 0
	due := func() Schedule {
		t.Helper()
		clock.Add((24 * time.Hour).Milliseconds())
		c.dueTasks(ctx)
		l, _ := c.Store.Schedules(ctx)
		wait(t, c, l[0].ConvID)
		ran++
		// The chat is free a moment before the run is written down.
		soon("the run was never recorded", func() bool {
			runs, _ := c.Store.TaskRuns(ctx, l[0].ID)
			return len(runs) == ran && runs[0].Status != "running"
		})
		return l[0]
	}
	s := due()
	runs, _ := c.Store.TaskRuns(ctx, s.ID)
	if len(runs) != 1 || runs[0].Status != "done" || runs[0].Note != answer || s.Times != 3 {
		t.Fatalf("%+v %+v", runs, s)
	}
	cv, _ := c.Store.Conv(ctx, s.ConvID)
	if !cv.Unread {
		t.Error("the answer should be unread")
	}
	_ = c.Store.MarkRead(ctx, cv.ID)
	leaf := cv.Leaf
	answer = "*Nothing new.*"
	due()
	cv, _ = c.Store.Conv(ctx, s.ConvID)
	all, _ := c.Store.Messages(ctx, s.ConvID)
	runs, _ = c.Store.TaskRuns(ctx, s.ID)
	if cv.Leaf != leaf || len(all) != 2 || cv.Unread || runs[0].Status != "quiet" {
		t.Errorf("nothing new should leave no trace: %+v, %d messages, %+v", cv, len(all), runs)
	}
	answer = "It is 12 now."
	due()
	soon("a change should be told", func() bool { // marked after the run is recorded
		cv, _ = c.Store.Conv(ctx, s.ConvID)
		return cv.Leaf != leaf && cv.Unread
	})
	if s = due(); s.Enabled {
		t.Error("it had only so many runs")
	}
	for _, bad := range []Schedule{{Prompt: ""}, {Prompt: "x", Every: "decade"}, {Prompt: "x", Every: "once", Enabled: true, TaskOpts: TaskOpts{Date: "2020-01-01"}}, {Prompt: "x", Every: "year", Enabled: true}, {Prompt: "x", Every: "day", TaskOpts: TaskOpts{Ends: "soon"}}} {
		if _, err := c.SetTask(ctx, bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestCards(t *testing.T) {
	c := following(t, func(q said) turn {
		if !chatting(q) {
			return turn{Text: "Trip"}
		}
		if len(q.Results) == 0 && strings.HasPrefix(q.Last, "ask") {
			return turn{Call: `ask_reader {"questions":[{"ask":"When?","kind":"one","options":["May","June"]}]}`}
		}
		if len(q.Results) == 0 && strings.HasPrefix(q.Last, "quiz") {
			return turn{Call: `make_quiz {"title":"Q","questions":[{"ask":"2+2?","options":["3","4"],"answer":"4","why":"count"}]}`}
		}
		return turn{Text: "done"}
	})
	cv, m := put(t, c, Conv{}, "ask me")
	if len(m.Steps) != 1 || !strings.Contains(m.Steps[0].Tool.Data, "June") || !asks(m) {
		t.Fatalf("the reply should end with the card: %+v", m.Steps)
	}
	if _, m = put(t, c, cv, "May"); m.Plain() != "done" {
		t.Errorf("%+v", m)
	}
	if _, m = put(t, c, cv, "quiz me"); len(m.Steps) != 2 || m.Steps[0].Tool.Data == "" || asks(m) {
		t.Errorf("a quiz doesn't end the reply: %+v", m.Steps)
	}
}

func TestResearch(t *testing.T) {
	var last said
	c := following(t, func(q said) turn {
		if !chatting(q) {
			return turn{Text: "x"}
		}
		last = q
		if strings.Contains(q.System, "call propose_plan") {
			return turn{Call: `propose_plan {"title":"Herons","steps":["Where they live"]}`}
		}
		return turn{Text: "report"}
	})
	ctx := context.Background()
	cv, err := c.Send(ctx, Ask{Text: "herons", Research: true})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	cv, _ = c.Store.Conv(ctx, cv.ID)
	if _, err = c.Send(ctx, Ask{Conv: cv, Parent: cv.Leaf, Text: "Start", Research: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	if cv, _ = c.Store.Conv(ctx, cv.ID); !strings.Contains(last.System, "write_document (kind markdown)") || !slices.Contains(last.Tools, "search_wikipedia") {
		t.Error("it should begin once the plan is agreed")
	}
	if m, _ := c.Store.Message(ctx, cv.Leaf); m.Plain() != "report" {
		t.Errorf("%+v", m)
	}
	// Nobody is there to agree when a task does it.
	if cv, err = c.RunTask(ctx, Schedule{ID: must(c.Store.SaveSchedule(ctx, Schedule{Title: "r", Prompt: "herons", Every: "day"})), Title: "r", Prompt: "herons", TaskOpts: TaskOpts{Research: true}}); err != nil {
		t.Fatal(err)
	}
	wait(t, c, cv.ID)
	if strings.Contains(last.System, "call propose_plan") || slices.Contains(last.Tools, "ask_reader") {
		t.Error("a task asked for a plan")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestLongChats(t *testing.T) {
	old := longPrompt
	defer func() { longPrompt = old }()
	longPrompt = 30_000
	var last said
	sums, refuse := 0, false
	c := following(t, func(q said) turn {
		if strings.Contains(q.System, "You sum up the beginning") {
			sums++
			if !strings.Contains(q.Last, "the password is heron") && !strings.Contains(q.Last, "SUMMARY") {
				t.Error("the summary misses the start")
			}
			return turn{Text: "SUMMARY: heron"}
		}
		if !chatting(q) {
			return turn{Text: "x"}
		}
		last = q
		if refuse && !strings.Contains(q.All, "SUMMARY") {
			return turn{Fail: "This model's maximum context length is 10 tokens"}
		}
		return turn{Text: "ok"}
	})
	cv, _ := put(t, c, Conv{}, "the password is heron")
	for range 12 {
		cv, _ = put(t, c, cv, strings.Repeat("long talk ", 450))
	}
	cv, m := put(t, c, cv, "what was it?")
	if sums == 0 || !strings.Contains(last.All, "SUMMARY: heron") || strings.Contains(last.All, "the password is") || size([]ChatMsg{{Content: last.All}}) > longPrompt*5/2 {
		t.Errorf("summed up %d times, %d characters", sums, size([]ChatMsg{{Content: last.All}}))
	}
	if !m.Used.Brief || cv.Leaf == "" {
		t.Error("the reply doesn't say so")
	}
	all, _ := c.Store.Messages(context.Background(), cv.ID)
	if len(all) != 28 {
		t.Errorf("%d messages are left", len(all))
	}
	// The gateway's own refusal has the same effect.
	longPrompt, refuse = 1<<30, true
	cv, _ = put(t, c, Conv{}, "the password is heron")
	_ = cv
	refuse = false
	for range 5 {
		cv, _ = put(t, c, cv, "more")
	}
	refuse = true
	if _, m = put(t, c, cv, "and now?"); m.Status != "done" || m.Steps[0].Kind != "note" {
		t.Errorf("%+v", m)
	}
}

func TestLongFiles(t *testing.T) {
	old := shelfRoom
	defer func() { shelfRoom = old }()
	shelfRoom = 5000
	var last said
	c := following(t, func(q said) turn {
		if chatting(q) {
			last = q
		}
		switch len(q.Results) {
		case 0:
			return turn{Call: `search_files {"query":"where does the heron nest"}`}
		case 1:
			return turn{Call: `read_file {"name":"book.txt","from":50000}`}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	var b strings.Builder
	for i := range 3000 {
		if fmt.Fprintf(&b, "Line %d is about nothing at all.\n", i); i == 2000 {
			b.WriteString("The heron nests in the old mill.\n")
		}
	}
	f, err := c.Attach(ctx, "book.txt", []byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	small, _ := c.Attach(ctx, "note.txt", []byte("A short note."))
	pr, _ := c.Store.SaveProject(ctx, Project{Name: "P"})
	_ = c.Store.ProjectFile(ctx, pr, f.ID, true)
	_ = c.Store.ProjectFile(ctx, pr, small.ID, true)
	_, m := put(t, c, Conv{ProjectID: pr}, "where?")
	if strings.Contains(last.System, "Line 2000") || !strings.Contains(last.System, "A short note.") || !strings.Contains(last.System, "search_files") {
		t.Error("the prompt holds the wrong part of the files")
	}
	if !strings.Contains(m.Steps[0].Tool.Result, "old mill") || !strings.HasPrefix(m.Steps[0].Tool.Result, "## book.txt, from character ") {
		t.Errorf("%.300s", m.Steps[0].Tool.Result)
	}
	if r := m.Steps[1].Tool.Result; !strings.Contains(r, "Read on with from set to 90000") {
		t.Errorf("%.100s … %s", r, r[len(r)-100:])
	}
}

func TestLookups(t *testing.T) {
	c := following(t, func(said) turn { return turn{} })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case strings.HasPrefix(r.URL.Path, "/wiki"):
			_, _ = io.WriteString(w, `{"query":{"pages":[{"index":2,"title":"Egret","extract":"A bird."},{"index":1,"title":"Heron","extract":"A long bird.","fullurl":"https://en.wikipedia.org/wiki/Heron","touched":"2026-01-02T00:00:00Z"}]}}`)
		case r.URL.Path == "/place" && q.Get("name") == "Portland":
			_, _ = io.WriteString(w, `{"results":[{"name":"Portland","admin1":"Oregon","country":"United States","timezone":"America/Los_Angeles","latitude":45.5,"longitude":-122.6},{"name":"Portland","admin1":"Maine","country":"United States","timezone":"America/New_York","latitude":43.6,"longitude":-70.2}]}`)
		case r.URL.Path == "/place":
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/weather" && q.Get("latitude") == "43.6000":
			_, _ = io.WriteString(w, `{"current":{"temperature_2m":10,"weather_code":61},"daily":{"time":["2026-12-22"],"weather_code":[61],"temperature_2m_max":[12],"temperature_2m_min":[3],"precipitation_probability_max":[80]}}`)
		case strings.HasPrefix(r.URL.Path, "/rates/"):
			_, _ = io.WriteString(w, `{"rates":{"2026-06-01":{"EUR":0.8},"2026-12-21":{"EUR":0.9}}}`)
		default:
			http.Error(w, "no", 404)
		}
	}))
	defer srv.Close()
	a, b, d, e := wikiAPI, placeAPI, weatherAPI, ratesAPI
	defer func() { wikiAPI, placeAPI, weatherAPI, ratesAPI = a, b, d, e }()
	wikiAPI, placeAPI, weatherAPI, ratesAPI = srv.URL+"/wiki", srv.URL+"/place", srv.URL+"/weather", srv.URL+"/rates/"
	ts := &toolSet{c: c}
	ts.fresh()
	run := func(name, args string) Call { return ts.do1(t.Context(), Call{Name: name, Args: args}) }
	if r := run("search_wikipedia", `{"query":"heron"}`); r.Status != "done" || r.Sources[0].Title != "Heron (Wikipedia)" || !strings.Contains(r.Result, "[1] Heron") {
		t.Errorf("%+v", r)
	}
	if r := run("weather", `{"place":"Portland, ME"}`); r.Status != "done" || !strings.Contains(r.Result, "Portland, Maine, United States now: Rain, 10 °C (50 °F)") || r.Data == "" {
		t.Errorf("%+v", r)
	}
	if r := run("weather", `{"place":"Nowhere"}`); r.Status != "failed" {
		t.Errorf("%+v", r)
	}
	if r := run("exchange_rate", `{"from":"usd","to":"eur","amount":200}`); !strings.Contains(r.Result, "200 USD = 180 EUR") || len(r.Charts) != 1 {
		t.Errorf("%+v", r)
	}
	c.Store.now = func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }
	if r := run("time_in", `{"place":"Portland, Maine"}`); !strings.Contains(r.Result, "07:00 on Tuesday") {
		t.Errorf("%+v", r)
	}
	if r := run("time_in", `{"place":"Asia/Tokyo"}`); !strings.Contains(r.Result, "21:00") {
		t.Errorf("%+v", r)
	}
}

func TestQuietHours(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	at := func(h int) { c.Store.now = func() time.Time { return time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC) } }
	for _, x := range []struct {
		quiet string
		hour  int
		want  bool
	}{{"22:00-07:00", 23, true}, {"22:00-07:00", 6, true}, {"22:00-07:00", 7, false}, {"09:00-17:00", 12, true}, {"09:00-17:00", 18, false}, {"", 3, false}} {
		_ = c.SavePrefs(ctx, Prefs{Quiet: x.quiet})
		if at(x.hour); c.quietNow(ctx) != x.want {
			t.Errorf("%s at %d", x.quiet, x.hour)
		}
	}
}

func TestRecap(t *testing.T) {
	c := following(t, func(q said) turn {
		if strings.Contains(q.System, "look back at a month") {
			return turn{Text: "### Boats\nYou built one."}
		}
		return turn{Text: "ok"}
	})
	ctx := context.Background()
	c.Store.now = func() time.Time { return time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC) }
	for i := range 6 {
		cv, _ := c.Store.SaveConv(ctx, Conv{Title: fmt.Sprint("Boat ", i)})
		_ = c.Store.Save(ctx, Message{ID: newID(), ConvID: cv.ID, Role: "user", Status: "done", Body: Body{Text: "hull"}})
	}
	c.dueRecap(ctx) // the first time only notes the month
	c.Store.now = func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) }
	c.dueRecap(ctx)
	c.dueRecap(ctx)
	hits, _ := c.Store.Search(ctx, "built one", false, 10)
	if len(hits) != 1 || hits[0].Title != "Your November 2026" || !strings.Contains(must(c.Store.Message(ctx, hits[0].Msg)).Plain(), "| 6 | 6 | 0 | 0 |") {
		t.Errorf("%+v", hits)
	}
}
