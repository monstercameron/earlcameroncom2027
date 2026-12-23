package cards

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Events are for the owner's calendar.
type Events struct {
	Events []Happening `json:"events"`
}

// Happening is an event. Start and End are 2027-01-05T09:00 in the owner's
// time zone, or 2027-01-05 for one that takes whole days, End then being the
// last of them.
type Happening struct {
	Title  string `json:"title"`
	Start  string `json:"start"`
	End    string `json:"end,omitempty"`
	Where  string `json:"where,omitempty"`
	About  string `json:"about,omitempty"`
	Repeat string `json:"repeat,omitempty"` // one of Repeats
	Until  string `json:"until,omitempty"`  // the last day it repeats
	Remind int    `json:"remind,omitempty"` // minutes before
}

// Repeats are how often an event can come back, and how calendars say it.
var Repeats = map[string]string{"daily": "FREQ=DAILY", "weekdays": "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", "weekly": "FREQ=WEEKLY", "fortnightly": "FREQ=WEEKLY;INTERVAL=2", "monthly": "FREQ=MONTHLY", "yearly": "FREQ=YEARLY"}

const (
	dayForm  = "2006-01-02"
	timeForm = "2006-01-02T15:04"
)

// when reads a day, or a time on it.
func when(s string) (t time.Time, whole bool, err error) {
	s = strings.Replace(strings.TrimSpace(s), " ", "T", 1)
	if t, err = time.Parse(dayForm, s); err == nil {
		return t, true, nil
	}
	if len(s) > 16 && s[len(s)-1] != ':' && zoned(s) {
		return t, false, errors.New("write times in the owner's own time zone, without Z or an offset at the end: " + s)
	}
	if len(s) > 16 && s[16] == ':' { // seconds
		s = s[:16]
	}
	if t, err = time.Parse(timeForm, s); err != nil {
		err = errors.New("write a time as 2027-01-05T09:00 in the owner's time zone, or 2027-01-05 for a whole day; this isn't one: " + s)
	}
	return t, false, err
}

func zoned(s string) bool {
	_, err := time.Parse("2006-01-02T15:04Z07:00", s)
	_, err2 := time.Parse(time.RFC3339, s)
	return err == nil || err2 == nil
}

func readEvents(v *Events) error {
	v.Events = v.Events[:min(len(v.Events), 50)]
	for i := range v.Events {
		e := &v.Events[i]
		if e.Title = strings.TrimSpace(e.Title); e.Title == "" {
			return errors.New("each event needs a title")
		}
		from, whole, err := when(e.Start)
		if err != nil {
			return err
		}
		form := timeForm
		if whole {
			form = dayForm
		}
		e.Start = from.Format(form)
		if e.End == "" && !whole {
			e.End = from.Add(time.Hour).Format(form)
		} else if e.End != "" {
			to, w, err := when(e.End)
			if err != nil {
				return err
			}
			if w != whole {
				return errors.New("start and end have to be both times or both days: " + e.Title)
			}
			if to.Before(from) || to.Equal(from) && !whole {
				return errors.New("it ends before it starts: " + e.Title)
			}
			e.End = to.Format(form)
		}
		if e.Repeat = strings.ToLower(strings.TrimSpace(e.Repeat)); e.Repeat != "" && Repeats[e.Repeat] == "" {
			return errors.New("repeat is daily, weekdays, weekly, fortnightly, monthly or yearly")
		}
		if e.Until != "" {
			to, _, err := when(e.Until)
			if err != nil {
				return err
			}
			e.Until = to.Format(dayForm)
		}
		e.Remind = min(max(e.Remind, 0), 40320)
	}
	return some(len(v.Events), "events")
}

// Times are when an event starts and ends, and whether it takes whole days.
// The end of those is the day after the last.
func (e Happening) Times() (from, to time.Time, whole bool) {
	from, whole, _ = when(e.Start)
	to = from
	if e.End != "" {
		to, _, _ = when(e.End)
	}
	if whole {
		to = to.AddDate(0, 0, 1)
	}
	return
}

// Said is when it is, in words.
func (e Happening) Said() string {
	from, to, whole := e.Times()
	day := func(t time.Time) string { return t.Format("Monday, 2 January 2006") }
	s := day(from)
	switch last := to.AddDate(0, 0, -1); {
	case whole && last.After(from):
		s += " to " + day(last)
	case whole:
	case to.Format(dayForm) == from.Format(dayForm):
		s += ", " + from.Format("15:04") + " to " + to.Format("15:04")
	default:
		s += ", " + from.Format("15:04") + " to " + day(to) + ", " + to.Format("15:04")
	}
	if e.Repeat != "" {
		s += ", " + map[string]string{"daily": "every day", "weekdays": "every weekday", "weekly": "every week", "fortnightly": "every other week", "monthly": "every month", "yearly": "every year"}[e.Repeat]
		if t, _, err := when(e.Until); err == nil {
			s += " until " + t.Format("2 January 2006")
		}
	}
	return s
}

func (e Happening) rule() string {
	if e.Repeat == "" {
		return ""
	}
	r := Repeats[e.Repeat]
	if t, _, err := when(e.Until); err == nil {
		r += ";UNTIL=" + t.Format("20060102")
		if _, _, whole := e.Times(); !whole {
			r += "T235959"
		}
	}
	return r
}

func (e Happening) stamps() (from, to string, whole bool) {
	a, b, whole := e.Times()
	form := "20060102T150405"
	if whole {
		form = "20060102"
	}
	return a.Format(form), b.Format(form), whole
}

// Google is the page of Google Calendar that adds the event.
func (e Happening) Google() string {
	from, to, _ := e.stamps()
	q := url.Values{"action": {"TEMPLATE"}, "text": {e.Title}, "dates": {from + "/" + to}}
	if e.About != "" {
		q.Set("details", e.About)
	}
	if e.Where != "" {
		q.Set("location", e.Where)
	}
	if r := e.rule(); r != "" {
		q.Set("recur", "RRULE:"+r)
	}
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

// ICS is the events as a file that calendars open. Times have no zone, which
// means the zone of whoever opens it.
func ICS(l []Happening, now time.Time) string {
	var b strings.Builder
	line := func(s string) { // at most 75 bytes, then it goes on after a space
		for len(s) > 74 {
			n := 74
			for !utf8.RuneStart(s[n]) {
				n--
			}
			b.WriteString(s[:n] + "\r\n")
			s = " " + s[n:]
		}
		b.WriteString(s + "\r\n")
	}
	text := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`).Replace
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Glimmer//Chat//EN")
	had := map[uint64]int{}
	for _, e := range l {
		from, to, whole := e.stamps()
		kind := ":"
		if whole {
			kind = ";VALUE=DATE:"
		}
		line("BEGIN:VEVENT")
		sum := uint64(14695981039346656037)
		for _, c := range []byte(e.Title + "\x00" + e.Start) { // the same event keeps its name when it is saved again
			sum = (sum ^ uint64(c)) * 1099511628211
		}
		line(fmt.Sprintf("UID:%016x-%d@glimmer", sum, had[sum]))
		had[sum]++
		line("DTSTAMP:" + now.UTC().Format("20060102T150405Z"))
		line("DTSTART" + kind + from)
		line("DTEND" + kind + to)
		line("SUMMARY:" + text(e.Title))
		if e.Where != "" {
			line("LOCATION:" + text(e.Where))
		}
		if e.About != "" {
			line("DESCRIPTION:" + text(e.About))
		}
		if r := e.rule(); r != "" {
			line("RRULE:" + r)
		}
		if e.Remind > 0 {
			line("BEGIN:VALARM")
			line("ACTION:DISPLAY")
			line("DESCRIPTION:" + text(e.Title))
			line(fmt.Sprintf("TRIGGER:-PT%dM", e.Remind))
			line("END:VALARM")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}

// Soonest puts events in the order they happen.
func Soonest(l []Happening) []Happening {
	return slices.SortedStableFunc(slices.Values(l), func(a, b Happening) int { return strings.Compare(a.Start, b.Start) })
}
