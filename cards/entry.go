package cards

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The kinds of things in the owner's notebook.
const (
	KindNote    = "note"
	KindJournal = "journal"
	KindTodo    = "todo"
	KindPlan    = "plan"
	KindTrip    = "trip"
	KindPerson  = "person"
)

// Kinds are all of them, in the order they are listed.
var Kinds = []string{KindTodo, KindPlan, KindTrip, KindNote, KindJournal, KindPerson}

// Entry is one of them. Days are 2027-01-05 and times 09:30, in the owner's
// time zone.
type Entry struct {
	ID    string   `json:"id,omitempty"`
	Kind  string   `json:"kind"`
	Title string   `json:"title,omitempty"` // a person's name; a journal page has none
	Text  string   `json:"text,omitempty"`  // Markdown
	Tags  []string `json:"tags,omitempty"`

	Day     string `json:"day,omitempty"` // of the journal page, when a to-do is due, or the first day
	Time    string `json:"time,omitempty"`
	End     string `json:"end,omitempty"` // the last day
	EndTime string `json:"end_time,omitempty"`
	Repeat  string `json:"repeat,omitempty"` // one of Repeats
	Until   string `json:"until,omitempty"`  // the last day it comes back
	Open    string `json:"open,omitempty"`   // of a to-do that comes back, the first day it isn't done on
	Alert   string `json:"alert,omitempty"`  // minutes before to say so, "" for never

	Where string `json:"where,omitempty"` // of a plan or trip; a person's address
	List  string `json:"list,omitempty"`  // the list a to-do is in
	Done  int64  `json:"done,omitempty"`  // when, in Unix seconds
	Pin   bool   `json:"pin,omitempty"`
	Legs  []Leg  `json:"legs,omitempty"` // of a trip

	Phones   []Line `json:"phones,omitempty"`
	Emails   []Line `json:"emails,omitempty"`
	Work     string `json:"work,omitempty"`
	Birthday string `json:"birthday,omitempty"` // 1984-03-14, or 03-14 without the year

	At      int64 `json:"at,omitempty"`      // when it was written, in Unix milliseconds
	Changed int64 `json:"changed,omitempty"` // and last changed
	Gone    int64 `json:"gone,omitempty"`    // and deleted
	Cut     bool  `json:"cut,omitempty"`     // Text is only its beginning
}

// Line is a number or an address with what it is, such as mobile.
type Line struct {
	Label string `json:"label,omitempty"`
	Value string `json:"value"`
}

// Leg is one thing on a trip.
type Leg struct {
	Kind    string `json:"kind,omitempty"` // one of LegKinds
	Title   string `json:"title"`
	Day     string `json:"day,omitempty"`
	Time    string `json:"time,omitempty"`
	End     string `json:"end,omitempty"`
	EndTime string `json:"end_time,omitempty"`
	Where   string `json:"where,omitempty"`
	Ref     string `json:"ref,omitempty"` // the booking's number
	Cost    string `json:"cost,omitempty"`
	Note    string `json:"note,omitempty"`
}

// LegKinds are what a leg can be, with how the page names them.
var LegKinds = [][2]string{{"flight", "Flight"}, {"train", "Train"}, {"bus", "Bus"}, {"ferry", "Ferry"}, {"car", "Car"}, {"stay", "Stay"}, {"food", "Food"}, {"see", "Visit"}, {"other", "Other"}}

// LegName is how the page names a kind of leg.
func LegName(kind string) string {
	for _, k := range LegKinds {
		if k[0] == kind {
			return k[1]
		}
	}
	return "Other"
}

// readDay takes a day, and a time if there is one after it.
func readDay(s string) (day, at string, err error) {
	if strings.TrimSpace(s) == "" {
		return "", "", nil
	}
	t, whole, err := when(s)
	if err != nil {
		return "", "", err
	}
	if day = t.Format(dayForm); !whole {
		at = t.Format("15:04")
	}
	return day, at, nil
}

// readTime takes a time on the 24-hour clock.
func readTime(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return "", errors.New("write a time on the 24-hour clock, such as 09:30; this isn't one: " + s)
	}
	return t.Format("15:04"), nil
}

// readBirthday takes a day with its year or without.
func readBirthday(s string) (string, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "--")
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse(dayForm, s); err == nil {
		return t.Format(dayForm), nil
	}
	if t, err := time.Parse(dayForm, "2024-"+s); err == nil { // a leap year
		return t.Format("01-02"), nil
	}
	return "", errors.New("write a birthday as 1984-03-14, or 03-14 without the year; this isn't one: " + s)
}

func short(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func lines(l []Line) []Line {
	var out []Line
	for _, v := range l[:min(len(l), 20)] {
		if v.Value = short(v.Value, 200); v.Value != "" {
			out = append(out, Line{short(v.Label, 40), v.Value})
		}
	}
	return out
}

// days puts two days with their times in order: a time in the day itself
// counts, and the end can be left out.
func days(day, at, end, endAt *string) error {
	for _, v := range [][2]*string{{day, at}, {end, endAt}} {
		d, t, err := readDay(*v[0])
		if err != nil {
			return err
		}
		if t == "" {
			if t, err = readTime(*v[1]); err != nil {
				return err
			}
		}
		*v[0], *v[1] = d, t
	}
	if *day == "" {
		*end, *endAt = "", ""
		return nil
	}
	if *endAt != "" && *end == "" {
		*end = *day
	}
	if *end == *day && *endAt == "" {
		*end = ""
	}
	if *end != "" && (*end < *day || *end == *day && *at != "" && *endAt <= *at) {
		return errors.New("it ends before it starts")
	}
	return nil
}

// Fit checks an entry and puts it in the form it is kept in.
func (e *Entry) Fit() error {
	if !slices.Contains(Kinds, e.Kind) {
		return errors.New("there is no such kind of entry")
	}
	e.Title = strings.Join(strings.Fields(short(e.Title, 300)), " ")
	e.Text = strings.TrimSpace(e.Text)
	if len(e.Text) > 400_000 {
		return errors.New("that is too long for the notebook; a canvas holds more")
	}
	e.Where, e.List, e.Work = short(e.Where, 500), short(e.List, 60), short(e.Work, 200)
	var tags []string
	for _, t := range e.Tags {
		if t = strings.ToLower(short(strings.TrimLeft(strings.TrimSpace(t), "#"), 40)); t != "" && !slices.Contains(tags, t) && len(tags) < 20 {
			tags = append(tags, t)
		}
	}
	e.Tags = tags
	if err := days(&e.Day, &e.Time, &e.End, &e.EndTime); err != nil {
		return err
	}
	if e.Repeat = strings.ToLower(strings.TrimSpace(e.Repeat)); e.Repeat != "" && Repeats[e.Repeat] == "" {
		return errors.New("it can come back daily, weekdays, weekly, fortnightly, monthly or yearly")
	}
	until, _, err := readDay(e.Until)
	if err != nil {
		return err
	}
	if e.Until = until; e.Repeat == "" || e.Day == "" {
		e.Repeat, e.Until, e.Open = "", "", ""
	}
	if e.Open, _, err = readDay(e.Open); err != nil {
		return err
	}
	if e.Alert != "" {
		n, err := strconv.Atoi(strings.TrimSpace(e.Alert))
		if err != nil || n < 0 {
			return errors.New("the reminder is a number of minutes before")
		}
		e.Alert = strconv.Itoa(min(n, 40320))
	}
	if e.Birthday, err = readBirthday(e.Birthday); err != nil {
		return err
	}
	e.Phones, e.Emails = lines(e.Phones), lines(e.Emails)
	if e.Kind != KindTrip {
		e.Legs = nil
	}
	e.Legs = slices.Clone(e.Legs[:min(len(e.Legs), 200)])
	for i := range e.Legs {
		l := &e.Legs[i]
		l.Title, l.Where, l.Ref, l.Cost, l.Note = short(l.Title, 200), short(l.Where, 300), short(l.Ref, 80), short(l.Cost, 60), short(l.Note, 2000)
		if l.Kind = strings.ToLower(l.Kind); !slices.ContainsFunc(LegKinds, func(k [2]string) bool { return k[0] == l.Kind }) {
			l.Kind = "other"
		}
		if l.Title == "" {
			return errors.New("each part of a trip needs a title")
		}
		if err := days(&l.Day, &l.Time, &l.End, &l.EndTime); err != nil {
			return errors.New(l.Title + ": " + err.Error())
		}
	}
	slices.SortStableFunc(e.Legs, func(a, b Leg) int { // those without a day go last
		return cmp.Or(cmp.Compare(cmp.Or(a.Day, "9"), cmp.Or(b.Day, "9")), strings.Compare(a.Time, b.Time))
	})
	switch e.Kind {
	case KindNote:
		if e.Title == "" {
			first, _, _ := strings.Cut(e.Text, "\n")
			e.Title = short(strings.Trim(first, "#*_> "), 80)
		}
		if e.Title == "" {
			return errors.New("the note is empty")
		}
	case KindJournal:
		if e.Title = ""; e.Day == "" {
			return errors.New("a journal page needs its day")
		}
		e.Time, e.End, e.EndTime, e.Repeat, e.Until = "", "", "", "", ""
	case KindPerson:
		if e.Title == "" {
			return errors.New("each person needs a name")
		}
	case KindPlan, KindTrip:
		if e.Kind == KindTrip && e.Day == "" && len(e.Legs) > 0 { // as long as its parts say
			e.Day = e.Legs[0].Day
			for _, l := range e.Legs {
				e.End = max(e.End, l.Day, l.End)
			}
			if e.End == e.Day {
				e.End = ""
			}
		}
		if e.Kind == KindPlan && e.Day == "" {
			return errors.New("a plan needs its day; without one it is a to-do")
		}
		fallthrough
	case KindTodo:
		if e.Title == "" {
			return errors.New("it needs a title")
		}
	}
	return nil
}

// nth is the day an entry comes back on for the nth time, or its own for 0.
// Months without that day have it on their last.
func (e Entry) nth(n int) (time.Time, bool) {
	d, err := time.Parse(dayForm, e.Day)
	if err != nil {
		return d, false
	}
	months := func(k int) time.Time {
		first := time.Date(d.Year(), d.Month()+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
		return first.AddDate(0, 0, min(d.Day(), first.AddDate(0, 1, -1).Day())-1)
	}
	switch e.Repeat {
	case "daily":
		return d.AddDate(0, 0, n), true
	case "weekdays":
		for ; n > 0; n-- {
			for d = d.AddDate(0, 0, 1); d.Weekday() == time.Saturday || d.Weekday() == time.Sunday; {
				d = d.AddDate(0, 0, 1)
			}
		}
		return d, true
	case "weekly":
		return d.AddDate(0, 0, 7*n), true
	case "fortnightly":
		return d.AddDate(0, 0, 14*n), true
	case "monthly":
		return months(n), true
	case "yearly":
		return months(12 * n), true
	}
	return d, n == 0
}

// On are the days it starts on between two, both counted.
func (e Entry) On(from, to string) []string {
	if e.Kind == KindPerson { // on birthdays
		if e.Birthday == "" {
			return nil
		}
		b := e.Birthday
		if len(b) == 5 {
			b = "1904-" + b // a leap year
		}
		e = Entry{Day: b, Repeat: "yearly"}
	}
	if e.Day == "" {
		return nil
	}
	n := 0
	if start, err := time.Parse(dayForm, e.Day); err == nil { // it can have begun long ago
		if f, err := time.Parse(dayForm, from); err == nil && f.After(start) {
			if gap := int(f.Sub(start).Hours()/24) - 40; gap > 0 {
				n = map[string]int{"daily": gap, "weekdays": gap / 7 * 5, "weekly": gap / 7, "fortnightly": gap / 14, "monthly": gap / 31, "yearly": gap / 366}[e.Repeat]
			}
		}
	}
	var out []string
	for ; len(out) < 400; n++ {
		d, ok := e.nth(n)
		s := d.Format(dayForm)
		if !ok || s > to || e.Until != "" && s > e.Until {
			break
		}
		if s >= from && s >= e.Open {
			out = append(out, s)
		}
	}
	return out
}

// Next is the first day after one that it comes back on, or "".
func (e Entry) Next(after string) string {
	d, err := time.Parse(dayForm, after)
	if err != nil {
		return ""
	}
	if l := e.On(d.AddDate(0, 0, 1).Format(dayForm), d.AddDate(1, 1, 0).Format(dayForm)); len(l) > 0 {
		return l[0]
	}
	return ""
}

// Due is the day a to-do has to be done by: of one that comes back, the
// first that is still open.
func (e Entry) Due() string {
	if e.Repeat == "" || e.Day == "" {
		return e.Day
	}
	from := max(e.Day, e.Open)
	d, err := time.Parse(dayForm, from)
	if err != nil {
		return e.Day
	}
	if l := e.On(from, d.AddDate(1, 1, 0).Format(dayForm)); len(l) > 0 {
		return l[0]
	}
	return e.Day
}

// morning is when a reminder of a whole day counts from.
const morning = "09:00"

// Rings is when it next wants to be told of after now, or the zero time.
func (e Entry) Rings(now time.Time) time.Time {
	before, err := strconv.Atoi(e.Alert)
	if e.Alert == "" || err != nil || e.Done != 0 || e.Gone != 0 {
		return time.Time{}
	}
	from := now.Add(-24 * time.Hour).Format(dayForm)
	for _, d := range e.On(from, now.AddDate(1, 2, 0).Format(dayForm)) {
		at, err := time.ParseInLocation(timeForm, d+"T"+cmp.Or(e.Time, morning), now.Location())
		if err != nil {
			continue
		}
		if at = at.Add(-time.Duration(before) * time.Minute); at.After(now) {
			return at
		}
	}
	return time.Time{}
}

// Age is how old somebody gets on a birthday, or 0.
func (e Entry) Age(day string) int {
	if len(e.Birthday) != 10 || len(day) != 10 {
		return 0
	}
	a, _ := strconv.Atoi(e.Birthday[:4])
	b, _ := strconv.Atoi(day[:4])
	return max(b-a, 0)
}

// Meetings are what an entry puts on the days between two.
func (e Entry) Meetings(from, to string) []Meeting {
	if e.Done != 0 || e.Gone != 0 {
		return nil
	}
	m := Meeting{ID: e.Kind + "-" + e.ID, Title: e.Title, Where: e.Where, About: e.Text, Kind: e.Kind}
	stamp := func(day, at string) string {
		if at == "" {
			return day
		}
		return day + "T" + at
	}
	var out []Meeting
	switch e.Kind {
	case KindTodo:
		m.Free = true
		for _, d := range e.On(from, to) {
			m.ID, m.Start = e.Kind+"-"+e.ID+"-"+d, stamp(d, e.Time)
			m.End = m.Start
			out = append(out, m)
		}
	case KindPerson:
		m.Free, m.Where, m.About = true, "", ""
		for _, d := range e.On(from, to) {
			m.ID, m.Start, m.Title = e.Kind+"-"+e.ID+"-"+d, d, e.Title+"'s birthday"
			if n := e.Age(d); n > 0 {
				m.Title += " (" + strconv.Itoa(n) + ")"
			}
			out = append(out, m)
		}
	case KindPlan, KindTrip:
		first, err := time.Parse(dayForm, e.Day)
		if err != nil {
			return nil
		}
		long := 0
		if last, err := time.Parse(dayForm, e.End); err == nil {
			long = int(last.Sub(first).Hours() / 24)
		}
		early, err := time.Parse(dayForm, from)
		if err != nil {
			return nil
		}
		m.Free = e.Kind == KindTrip
		for _, d := range e.On(early.AddDate(0, 0, -long).Format(dayForm), to) {
			day, _ := time.Parse(dayForm, d)
			last := day.AddDate(0, 0, long).Format(dayForm)
			m.ID, m.Start, m.End = e.Kind+"-"+e.ID+"-"+d, stamp(d, e.Time), stamp(last, e.EndTime)
			if e.Time == "" || e.EndTime == "" { // whole days, or one point in time
				if m.End = last; e.Time != "" {
					m.End = m.Start
				}
			}
			out = append(out, m)
		}
		for i, l := range e.Legs {
			if l.Day == "" || l.Day > to || max(l.Day, l.End) < from {
				continue
			}
			v := Meeting{ID: "leg-" + e.ID + "-" + strconv.Itoa(i), Title: l.Title, Where: l.Where, Kind: KindTrip, Free: l.Time == "" || l.Kind == "stay", Start: stamp(l.Day, l.Time), End: stamp(cmp.Or(l.End, l.Day), l.EndTime)}
			if l.Ref != "" {
				v.About = "Booking " + l.Ref
			}
			if l.Kind == "stay" { // it is one day's news when one gets there
				v.End = v.Start
			} else if l.Time == "" {
				v.End = cmp.Or(l.End, l.Day)
			} else if l.EndTime == "" {
				v.End = v.Start
			}
			out = append(out, v)
		}
	}
	return out
}

// Happenings are an entry as events for other calendars.
func (e Entry) Happenings() []Happening {
	stamp := func(day, at string) string {
		if at == "" {
			return day
		}
		return day + "T" + at
	}
	one := func(title, where, about, day, at, end, endAt string) (Happening, bool) {
		if day == "" {
			return Happening{}, false
		}
		v := Happening{Title: title, Where: where, About: about, Start: stamp(day, at)}
		if at == "" {
			v.End = cmp.Or(end, day)
		} else if endAt != "" {
			v.End = stamp(cmp.Or(end, day), endAt)
		} else {
			t, _ := time.Parse(timeForm, v.Start)
			v.End = t.Add(time.Hour).Format(timeForm)
		}
		return v, true
	}
	var out []Happening
	if v, ok := one(e.Title, e.Where, e.Text, e.Day, e.Time, e.End, e.EndTime); ok && e.Kind != KindJournal {
		v.Repeat, v.Until = e.Repeat, e.Until
		v.Remind, _ = strconv.Atoi(e.Alert)
		out = append(out, v)
	}
	for _, l := range e.Legs {
		about := l.Note
		if l.Ref != "" {
			about = strings.TrimSpace("Booking " + l.Ref + "\n" + about)
		}
		if v, ok := one(l.Title, l.Where, about, l.Day, l.Time, l.End, l.EndTime); ok {
			out = append(out, v)
		}
	}
	return out
}

// Says is when a to-do, plan or trip is, in words.
func (e Entry) Says() string {
	if e.Day == "" {
		return ""
	}
	day := func(s string) string {
		t, _ := time.Parse(dayForm, s)
		return t.Format("Mon 2 Jan 2006")
	}
	s := day(e.Day)
	if e.Time != "" {
		s += ", " + e.Time
	}
	switch {
	case e.End != "" && e.End != e.Day:
		if s += " to " + day(e.End); e.EndTime != "" {
			s += ", " + e.EndTime
		}
	case e.EndTime != "":
		s += " to " + e.EndTime
	}
	if e.Repeat != "" {
		s += ", " + map[string]string{"daily": "every day", "weekdays": "every weekday", "weekly": "every week", "fortnightly": "every other week", "monthly": "every month", "yearly": "every year"}[e.Repeat]
		if e.Until != "" {
			s += " until " + day(e.Until)
		}
	}
	return s
}

// BookView is a part of the notebook that a reply shows: some entries by
// their ids, or those that fit. The page has them as they are now.
type BookView struct {
	Title   string   `json:"title,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	List    string   `json:"list,omitempty"`
	Tag     string   `json:"tag,omitempty"`
	Query   string   `json:"query,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
	IDs     []string `json:"ids,omitempty"`
	Entries []Entry  `json:"entries,omitempty"` // as they were then
}

// Kept is what Glimmer wrote in the notebook, as the card in a reply.
type Kept struct {
	Entries []Entry `json:"entries"`
}
