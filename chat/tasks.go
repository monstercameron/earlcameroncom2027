//go:build !js || !wasm

package chat

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Tasks are questions Glimmer answers on a timetable. The answers are added
// to the task's own chat, which then shows as unread.

// Schedule asks the same thing again and again.
type Schedule struct {
	ID, Title, Prompt string
	Every             string // one of Everies
	Minute            int    // of the day, in TZ
	Weekday           int    // for week, when Days is empty; 0 is Sunday
	TZ                string
	Enabled           bool
	ConvID            string
	Next, Last        time.Time
	TaskOpts
}

// TaskOpts is what else a task is set to.
type TaskOpts struct {
	Date  string `json:"date,omitempty"`  // 2006-01-02: the day of a single run, or the first day of the others
	Day   int    `json:"day,omitempty"`   // of the month; the last one if the month is shorter
	Days  []int  `json:"days,omitempty"`  // of the week
	Step  int    `json:"step,omitempty"`  // every so many hours, days, weeks, months or years
	Ends  string `json:"ends,omitempty"`  // the last day
	Times int    `json:"times,omitempty"` // how many more runs; 0 means no end

	Watch    bool     `json:"watch,omitempty"` // speak up only when something has changed
	Fresh    bool     `json:"fresh,omitempty"` // a new chat every time
	Research bool     `json:"research,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	Project  string   `json:"project,omitempty"`
	Skills   []string `json:"skills,omitempty"`
	Hook     string   `json:"hook,omitempty"` // the secret end of its web address
	Open     bool     `json:"open,omitempty"` // connectors, and what is about the owner, are there for runs that something outside starts

	Conn      string `json:"conn,omitempty"` // it also runs when this thing of a connector changes
	Thing     string `json:"thing,omitempty"`
	ThingName string `json:"thingName,omitempty"`
}

// Everies are how often a task can run; never is for one that only runs when
// its web address is called or what it follows changes.
var Everies = []string{"once", "hour", "day", "weekday", "week", "month", "year", "never"}

const schedCols = `id, title, prompt, every, minute_of_day, weekday, tz, enabled, conv_id, next_at, last_at, opts`

func scanSched(r row) (Schedule, error) {
	var v Schedule
	var next, last int64
	var opts string
	err := r.Scan(&v.ID, &v.Title, &v.Prompt, &v.Every, &v.Minute, &v.Weekday, &v.TZ, &v.Enabled, &v.ConvID, &next, &last, &opts)
	_ = json.Unmarshal([]byte(opts), &v.TaskOpts)
	v.Next = ms(next)
	if last > 0 {
		v.Last = ms(last)
	}
	return v, err
}

func (s *Store) Schedules(ctx context.Context) ([]Schedule, error) {
	return list(ctx, s, scanSched, `SELECT `+schedCols+` FROM schedules ORDER BY enabled DESC, next_at`)
}

func (s *Store) Schedule(ctx context.Context, id string) (Schedule, error) {
	return one(scanSched(s.db.QueryRowContext(ctx, `SELECT `+schedCols+` FROM schedules WHERE id = ?`, id)))
}

func (s *Store) DueSchedules(ctx context.Context) ([]Schedule, error) {
	return list(ctx, s, scanSched, `SELECT `+schedCols+` FROM schedules WHERE enabled = 1 AND every != 'never' AND next_at <= ? ORDER BY next_at LIMIT 10`, s.now().UnixMilli())
}

func (s *Store) SaveSchedule(ctx context.Context, v Schedule) (string, error) {
	if v.ID == "" {
		v.ID = newID()
	}
	last := int64(0)
	if !v.Last.IsZero() {
		last = v.Last.UnixMilli()
	}
	return v.ID, s.exec(ctx, `INSERT INTO schedules (`+schedCols+`, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, prompt=excluded.prompt, every=excluded.every, minute_of_day=excluded.minute_of_day, weekday=excluded.weekday,
		tz=excluded.tz, enabled=excluded.enabled, conv_id=excluded.conv_id, next_at=excluded.next_at, last_at=excluded.last_at, opts=excluded.opts`,
		v.ID, v.Title, v.Prompt, v.Every, v.Minute, v.Weekday, v.TZ, v.Enabled, v.ConvID, v.Next.UnixMilli(), last, toJSON(v.TaskOpts), s.now().UnixMilli())
}

// ranNow notes when a task last ran, and leaves the rest as it is.
func (s *Store) ranNow(ctx context.Context, id string, at time.Time) error {
	return s.exec(ctx, `UPDATE schedules SET last_at = ? WHERE id = ?`, at.UnixMilli(), id)
}

// keepSeen keeps what a task saw of the thing it follows, unless it follows
// something else by now, or is gone.
func (s *Store) keepSeen(ctx context.Context, task string, v followed) error {
	return s.exec(ctx, `INSERT INTO settings (key, value) SELECT ?, ? FROM schedules WHERE id = ? AND json_extract(opts, '$.conn') = ? AND json_extract(opts, '$.thing') = ?
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, "followed:"+task, toJSON(v), task, v.Conn, v.URI)
}

func (s *Store) DeleteSchedule(ctx context.Context, id string) error {
	return errors.Join(s.exec(ctx, `DELETE FROM schedules WHERE id = ?`, id), s.exec(ctx, `DELETE FROM settings WHERE key = ?`, "followed:"+id))
}

// TaskRun is one time a task ran.
type TaskRun struct {
	ID, Task, Conv, Msg string
	Status              string // running, done, failed or quiet (nothing had changed)
	Note                string // what it said, or what went wrong
	At                  time.Time
}

func (s *Store) TaskRuns(ctx context.Context, task string) ([]TaskRun, error) {
	return list(ctx, s, func(r row) (TaskRun, error) {
		var v TaskRun
		var at int64
		err := r.Scan(&v.ID, &v.Task, &v.Conv, &v.Msg, &v.Status, &v.Note, &at)
		v.At = ms(at)
		return v, err
	}, `SELECT id, task_id, conv_id, msg_id, status, note, at FROM task_runs WHERE task_id = ? ORDER BY at DESC, rowid DESC LIMIT 50`, task)
}

func (s *Store) saveTaskRun(ctx context.Context, v TaskRun) error {
	return errors.Join(s.exec(ctx, `INSERT INTO task_runs (id, task_id, conv_id, msg_id, status, note, at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET conv_id=excluded.conv_id, msg_id=excluded.msg_id, status=excluded.status, note=excluded.note`,
		v.ID, v.Task, v.Conv, v.Msg, v.Status, v.Note, s.now().UnixMilli()),
		s.exec(ctx, `DELETE FROM task_runs WHERE task_id = ?1 AND id NOT IN (SELECT id FROM task_runs WHERE task_id = ?1 ORDER BY at DESC, rowid DESC LIMIT 50)`, v.Task))
}

// NextRun is the first time after t the task is due, or the zero time if it
// is over.
func (v Schedule) NextRun(t time.Time) time.Time {
	loc, err := time.LoadLocation(v.TZ)
	if err != nil {
		loc = time.UTC
	}
	day := func(s string) (time.Time, bool) {
		d, err := time.ParseInLocation("2006-01-02", s, loc)
		return d, err == nil
	}
	from, dated := day(v.Date)
	ends, ending := day(v.Ends)
	if !dated {
		from = time.Date(2024, 1, 1, 0, 0, 0, 0, loc) // a Monday, to count steps from
	}
	step := max(v.Step, 1)
	l := t.In(loc)
	if dated && from.After(l) {
		l = from
	}
	days := func(a, b time.Time) int { // as the calendar counts, whatever the clocks do
		u := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
		return int(u(b).Sub(u(a)).Hours() / 24)
	}
	monday := func(t time.Time) time.Time { return t.AddDate(0, 0, -(int(t.Weekday())+6)%7) }
	on := v.Days
	if len(on) == 0 {
		on = []int{v.Weekday}
	}
	fits := func(d time.Time) bool {
		months := (d.Year()-from.Year())*12 + int(d.Month()-from.Month())
		last := time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, loc).Day()
		switch v.Every {
		case "once":
			return !dated || days(from, d) == 0
		case "weekday":
			return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
		case "week":
			return slices.Contains(on, int(d.Weekday())) && days(monday(from), monday(d))/7%step == 0
		case "month":
			return d.Day() == min(max(v.Day, 1), last) && months%step == 0
		case "year":
			return d.Month() == from.Month() && d.Day() == min(from.Day(), last) && months/12%step == 0
		}
		return days(from, d)%step == 0
	}
	for i := 0; i <= 366*max(1, min(step, 10))+31; i++ {
		d := time.Date(l.Year(), l.Month(), l.Day()+i, 12, 0, 0, 0, loc)
		if ending && days(ends, d) > 0 {
			break
		}
		if v.Every == "hour" {
			for h := 0; h < 24; h++ {
				next := time.Date(d.Year(), d.Month(), d.Day(), h, v.Minute%60, 0, 0, loc)
				if h%step == 0 && next.Hour() == h && next.After(t) {
					return next.UTC()
				}
			}
			continue
		}
		next := time.Date(d.Year(), d.Month(), d.Day(), v.Minute/60, v.Minute%60, 0, 0, loc)
		if fits(d) && next.After(t) {
			return next.UTC()
		}
	}
	return time.Time{}
}

// When says how often a task runs, in words.
func (v Schedule) When() string {
	clock := fmt.Sprintf("%02d:%02d", v.Minute/60, v.Minute%60)
	each := func(unit string) string {
		if v.Step > 1 {
			return fmt.Sprintf("Every %d %ss", v.Step, unit)
		}
		return "Every " + unit
	}
	s, after := "", ""
	if v.Conn != "" {
		after = "when “" + v.ThingName + "” changes"
	}
	switch v.Every {
	case "never":
		switch {
		case after == "":
			return "When its web address is called"
		case v.Hook != "":
			return "When its web address is called, and " + after
		}
		return "W" + after[1:]
	case "once":
		if s = "Once"; v.Date != "" {
			s += " on " + v.Date
		}
	case "hour":
		clock = fmt.Sprintf("%d minutes past", v.Minute%60)
		s = each("hour")
	case "weekday":
		s = "Monday to Friday"
	case "week":
		on := v.Days
		if len(on) == 0 {
			on = []int{v.Weekday}
		}
		names := []string{}
		for _, d := range on {
			names = append(names, time.Weekday(d).String())
		}
		s = each("week") + " on " + strings.Join(names, ", ")
	case "month":
		s = each("month") + " on day " + fmt.Sprint(max(v.Day, 1))
	case "year":
		s = each("year")
		if d, err := time.Parse("2006-01-02", v.Date); err == nil {
			s += " on " + d.Format("2 January")
		}
	default:
		s = each("day")
	}
	s += ", " + clock
	if v.Ends != "" {
		s += ", until " + v.Ends
	}
	if v.Times > 0 {
		s += fmt.Sprintf(", %d more times", v.Times)
	}
	if after != "" {
		s += ", and " + after
	}
	return s
}

// SetTask checks a task, works out when it runs next and saves it.
func (c *Chat) SetTask(ctx context.Context, v Schedule) (Schedule, error) {
	v.Title, v.Prompt = clip(strings.TrimSpace(v.Title), 120), strings.TrimSpace(v.Prompt)
	if v.Prompt == "" {
		return v, errors.New("chat: a task needs something to ask")
	}
	if v.Title == "" {
		v.Title = firstWords(v.Prompt)
	}
	if !slices.Contains(Everies, v.Every) {
		return v, errors.New("chat: a task runs once, or every hour, day, weekday, week, month or year")
	}
	if _, err := time.LoadLocation(v.TZ); err != nil || v.TZ == "" {
		if v.TZ = c.Store.Setting(ctx, "tz"); v.TZ == "" {
			v.TZ = "UTC"
		}
	}
	for _, d := range []string{v.Date, v.Ends} {
		if _, err := time.Parse("2006-01-02", d); err != nil && d != "" {
			return v, errors.New("chat: a date is written as 2027-01-31")
		}
	}
	if v.Every == "year" && v.Date == "" {
		return v, errors.New("chat: a yearly task needs a date to start from")
	}
	v.Minute = min(max(v.Minute, 0), 24*60-1)
	if v.Every == "never" {
		v.Next = c.Store.now()
		if v.Hook == "" && v.Conn == "" {
			v.Hook = rand.Text()
		}
	} else if v.Next = v.NextRun(c.Store.now()); v.Next.IsZero() {
		if v.Enabled {
			return v, errors.New("chat: that time has passed, so the task would never run")
		}
		v.Next = c.Store.now()
	}
	var err error
	v.ID, err = c.Store.SaveSchedule(ctx, v)
	c.followAll(ctx)
	c.Tell(Event{Kind: "shelf"})
	return v, err
}

// RunTasks checks for due tasks every half minute until ctx ends, and does
// what needs doing now and then.
func (c *Chat) RunTasks(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	tidied, digested := time.Now(), time.Now()
	for {
		c.safely("tasks", func() { c.dueTasks(ctx) })
		c.safely("notebook", func() { c.ringBell(ctx) })
		c.safely("follow", func() { c.followAll(ctx) })
		if time.Since(tidied) > time.Hour {
			tidied = time.Now()
			if err := c.Store.Tidy(ctx); err != nil {
				c.Log.Error("chat tidy", "err", err)
			}
		}
		if time.Since(digested) > 10*time.Minute {
			digested = time.Now()
			c.safely("digests", func() { c.dueDigests(ctx) })
			c.safely("recap", func() { c.dueRecap(ctx) })
			c.safely("study", func() { c.dueStudy(ctx) })
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *Chat) dueTasks(ctx context.Context) {
	due, err := c.Store.DueSchedules(ctx)
	if err != nil {
		c.Log.Error("chat tasks", "err", err)
		return
	}
	for _, s := range due {
		// The next time is set first, so a failure can't make it loop, and
		// runs missed while the server was off happen once, not many times.
		before := s
		s.Last, s.Next = c.Store.now(), s.NextRun(c.Store.now())
		if s.Times > 0 {
			s.Times--
			s.Enabled = s.Times > 0
		}
		if s.Every == "once" || s.Next.IsZero() {
			s.Enabled = false
		}
		if s.Next.IsZero() {
			s.Next = s.Last
		}
		if _, err := c.Store.SaveSchedule(ctx, s); err != nil {
			c.Log.Error("chat task not saved", "task", s.ID, "err", err)
			continue
		}
		if _, err := c.RunTask(ctx, s); errors.Is(err, ErrBusy) {
			// Its chat is still being answered: try again shortly.
			s.Next, s.Enabled, s.Times = c.Store.now().Add(time.Minute), true, before.Times
			_, _ = c.Store.SaveSchedule(ctx, s)
		} else if err != nil {
			c.Log.Warn("chat task failed", "task", s.ID, "err", err)
		}
		c.Tell(Event{Kind: "shelf"})
	}
}

// RunTask asks a task's question now.
func (c *Chat) RunTask(ctx context.Context, s Schedule) (Conv, error) { return c.runTask(ctx, s, "") }

// runTask adds a note to what it asks.
func (c *Chat) runTask(ctx context.Context, s Schedule, note string) (Conv, error) {
	cv, err := c.Store.Conv(ctx, s.ConvID)
	if err != nil || s.Fresh && !s.Watch { // the first time, or its chat was deleted
		title := s.Title
		if s.Fresh {
			title += ", " + inZone(c.Store.now(), s.TZ).Format("2 January")
		}
		if cv, err = c.Store.SaveConv(ctx, Conv{Title: title, Effort: "medium"}); err != nil {
			return cv, err
		}
		s.ConvID = cv.ID
		if _, err := c.Store.SaveSchedule(ctx, s); err != nil {
			return cv, err
		}
	}
	cv.Unread = !s.Watch
	if s.Effort != "" {
		cv.Effort = s.Effort
	}
	if _, err := c.Store.Project(ctx, s.Project); err == nil {
		cv.ProjectID = s.Project
	}
	if len(s.Skills) > 0 {
		cv.Skills = s.Skills
	}
	// Words from outside don't get to use what is private, nor do later runs
	// in a chat that has some.
	strange := note != ""
	if !strange && cv.Leaf != "" {
		if ms, err := c.Store.Messages(ctx, cv.ID); err != nil || outside(ms) {
			strange = true
		}
	}
	if strange {
		cv.skillOff = append(cv.skillOff, besideOutside...)
		cv.alone = !s.Open
	}
	return c.Send(ctx, Ask{Conv: cv, Sent: note, Parent: cv.Leaf, Text: strings.TrimSpace(s.Prompt + "\n\n" + note), Way: Way{Research: s.Research}, Task: &TaskRun{ID: newID(), Task: s.ID, Conv: cv.ID, Status: "running"}, Watch: s.Watch && cv.Leaf != ""})
}

func inZone(t time.Time, zone string) time.Time {
	if loc, err := time.LoadLocation(zone); err == nil {
		return t.In(loc)
	}
	return t
}

// NothingNew is what a watching task answers when nothing has changed.
const NothingNew = "NOTHING NEW"

func isNothingNew(text string) bool {
	return strings.Trim(strings.ToUpper(strings.TrimSpace(text)), "*_.` \n") == NothingNew
}

// taskDone records how a task's run went. A run that found nothing new takes
// its question and answer with it, and quiet is true.
func (c *Chat) taskDone(ctx context.Context, run TaskRun, watch bool, final Message) (quiet bool) {
	run.Msg, run.Status, run.Note = final.ID, "done", clip(strings.Join(strings.Fields(PlainText(final.Plain())), " "), 240)
	switch {
	case final.Status != "done":
		run.Status, run.Note = "failed", final.Error
		if final.Status == "stopped" {
			run.Note = "It was stopped."
		}
	case watch && isNothingNew(final.Plain()):
		if err := c.Store.CutMessages(ctx, final.ConvID, []string{final.Parent, final.ID}, true); err != nil {
			c.Log.Warn("chat task", "err", err)
			break
		}
		quiet, run.Msg, run.Status, run.Note = true, "", "quiet", "Nothing new."
	}
	if err := c.Store.saveTaskRun(ctx, run); err != nil {
		c.Log.Warn("chat task run not saved", "err", err)
	}
	c.Tell(Event{Kind: "shelf"})
	return quiet
}

// ---- From a chat -------------------------------------------------------------------

func (t *toolSet) listTasks(ctx context.Context) (string, error) {
	l, err := t.c.Store.Schedules(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, s := range l {
		if s.ConvID != t.conv.ID && t.c.Store.Locked(ctx, s.ConvID) {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s. %s (%s). ", s.ID, s.Title, s.When(), s.TZ)
		if s.Enabled && s.Every == "never" {
			b.WriteString("On. ")
		} else if s.Enabled {
			b.WriteString("Next: " + inZone(s.Next, s.TZ).Format("Mon 2 January 2006, 15:04") + ". ")
		} else {
			b.WriteString("Off or finished. ")
		}
		if s.ConvID != "" && s.ConvID == t.conv.ID {
			b.WriteString("Answers in this chat. ")
		}
		b.WriteString("Asks: " + clip(s.Prompt, 300) + "\n")
	}
	if b.Len() == 0 {
		return "There are no tasks.", nil
	}
	return b.String(), nil
}

func (t *toolSet) saveTask(ctx context.Context, raw string) (string, error) {
	var in struct {
		ID, Title, Prompt, Every, Time string
		Date, Ends                     *string
		Weekdays                       []string
		Day                            int `json:"day_of_month"`
		Step, Times                    int
		Watch, Research, On, Here      *bool
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return "", errors.New("the arguments don't have the right form: " + err.Error())
	}
	s := Schedule{Enabled: true, Minute: 9 * 60, Every: "day"}
	if in.ID != "" {
		var err error
		if s, err = t.c.Store.Schedule(ctx, in.ID); err != nil || s.ConvID != t.conv.ID && t.c.Store.Locked(ctx, s.ConvID) {
			return "", errors.New("there is no task with that id; list_tasks shows them")
		}
	} else if t.conv.ProjectID != "" {
		s.Project = t.conv.ProjectID
	}
	set := func(to *string, v string) {
		if v != "" {
			*to = v
		}
	}
	set(&s.Title, in.Title)
	set(&s.Prompt, in.Prompt)
	set(&s.Every, in.Every)
	if in.Date != nil {
		s.Date = *in.Date
	}
	if in.Ends != nil {
		s.Ends = *in.Ends
	}
	if in.Time != "" {
		at, err := time.Parse("15:04", in.Time)
		if err != nil {
			return "", errors.New("time is written as 18:30")
		}
		s.Minute = at.Hour()*60 + at.Minute()
	}
	if len(in.Weekdays) > 0 {
		s.Days = nil
		for _, w := range in.Weekdays {
			for d := range 7 {
				if len(w) >= 3 && strings.HasPrefix(strings.ToLower(time.Weekday(d).String()), strings.ToLower(w)) {
					s.Days = append(s.Days, d)
				}
			}
		}
	}
	if in.Day > 0 {
		s.Day = in.Day
	}
	if in.Step > 0 {
		s.Step = in.Step
	}
	if in.Times > 0 {
		s.Times = in.Times
	}
	for to, v := range map[*bool]*bool{&s.Watch: in.Watch, &s.Research: in.Research, &s.Enabled: in.On} {
		if v != nil {
			*to = *v
		}
	}
	if in.Here != nil {
		if *in.Here { // the chat stays in its project, wherever the owner moves it
			s.ConvID, s.Fresh, s.Project = t.conv.ID, false, ""
		} else if s.ConvID == t.conv.ID { // one that has a chat of its own keeps that
			s.ConvID = ""
		}
	}
	s, err := t.c.SetTask(ctx, s)
	if err != nil {
		return "", errors.New(strings.TrimPrefix(err.Error(), "chat: "))
	}
	if !s.Enabled {
		return "Saved, and it is off. Its id is " + s.ID + ".", nil
	}
	when := strings.ToLower(s.When()[:1]) + s.When()[1:]
	if s.Every == "never" { // no time of its own
		return fmt.Sprintf("Saved with the id %s. It runs %s. The owner can change it under Tasks.", s.ID, when), nil
	}
	return fmt.Sprintf("Saved with the id %s. It runs %s (%s), next on %s. The owner can change it under Tasks.", s.ID, when, s.TZ, inZone(s.Next, s.TZ).Format("Monday 2 January 2006 at 15:04")), nil
}
