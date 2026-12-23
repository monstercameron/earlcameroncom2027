package cards

import (
	"slices"
	"strings"
	"time"
)

// Agenda is what the owner's own calendars have on some days. From and To
// are 2027-01-05, and To is the last of them.
type Agenda struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Today  string    `json:"today,omitempty"`
	Events []Meeting `json:"events"`
	Cut    bool      `json:"cut,omitempty"`    // there are more than fit
	Missed []string  `json:"missed,omitempty"` // calendars that couldn't be read
}

// Meeting is an event in a calendar. Start and End are as in Happening.
type Meeting struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Start    string   `json:"start"`
	End      string   `json:"end,omitempty"`
	Where    string   `json:"where,omitempty"`
	About    string   `json:"about,omitempty"`
	Calendar string   `json:"calendar,omitempty"` // when it isn't the owner's main one
	Link     string   `json:"link,omitempty"`     // its page, an http or https address
	Call     string   `json:"call,omitempty"`     // where to join it, the same
	With     []string `json:"with,omitempty"`
	State    string   `json:"state,omitempty"` // "maybe", or "asked" for an invitation without an answer
	Free     bool     `json:"free,omitempty"`  // it doesn't take up the time
	Task     bool     `json:"task,omitempty"`  // Glimmer's own, set up in the chat
	Kind     string   `json:"kind,omitempty"`  // that of the entry in the notebook, if it is from there
}

// AgendaDay is a day with what is on it, soonest first.
type AgendaDay struct {
	Date   string
	Events []Meeting
}

func (m Meeting) times() (from, to time.Time, whole bool) {
	return Happening{Start: m.Start, End: m.End}.Times()
}

// On says whether it takes place on a day, or goes on during it.
func (m Meeting) On(day string) bool {
	d, err := time.Parse(dayForm, day)
	if err != nil {
		return false
	}
	from, to, _ := m.times()
	next := d.AddDate(0, 0, 1)
	return from.Before(next) && (to.After(d) || !from.Before(d))
}

// Hours is when it is on a day, in words.
func (m Meeting) Hours(day string) string {
	from, to, whole := m.times()
	d, _ := time.Parse(dayForm, day)
	before, after := from.Before(d), to.After(d.AddDate(0, 0, 1))
	switch {
	case whole || before && after:
		return "All day"
	case before:
		return "Until " + to.Format("15:04")
	case after:
		return "From " + from.Format("15:04")
	case !to.After(from):
		return from.Format("15:04")
	}
	return from.Format("15:04") + " to " + to.Format("15:04")
}

// Days are all days from the first to the last, also those without anything.
func (a Agenda) Days() []AgendaDay {
	from, err := time.Parse(dayForm, a.From)
	to, err2 := time.Parse(dayForm, a.To)
	if err != nil || err2 != nil {
		return nil
	}
	var out []AgendaDay
	for d := from; !d.After(to) && len(out) < 400; d = d.AddDate(0, 0, 1) {
		day := AgendaDay{Date: d.Format(dayForm)}
		for _, e := range a.Events {
			if e.On(day.Date) {
				day.Events = append(day.Events, e)
			}
		}
		out = append(out, day)
	}
	return out
}

// Clashes are the pairs on a day that take up the same time.
func (d AgendaDay) Clashes() [][2]Meeting {
	var out [][2]Meeting
	busy := func(m Meeting) bool { return !m.Free && !m.Task && len(m.Start) > len(dayForm) }
	for i, a := range d.Events {
		for _, b := range d.Events[i+1:] {
			if !busy(a) || !busy(b) {
				continue
			}
			from, to, _ := a.times()
			from2, to2, _ := b.times()
			if from.Before(to2) && from2.Before(to) {
				out = append(out, [2]Meeting{a, b})
			}
		}
	}
	return out
}

// SortMeetings puts whole days first, then what starts soonest.
func SortMeetings(l []Meeting) {
	slices.SortStableFunc(l, func(a, b Meeting) int {
		if c := strings.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return strings.Compare(a.Title, b.Title)
	})
}
