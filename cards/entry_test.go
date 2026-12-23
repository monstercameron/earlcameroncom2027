package cards

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func fit(t *testing.T, e Entry) Entry {
	t.Helper()
	if err := e.Fit(); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEntryFit(t *testing.T) {
	e := fit(t, Entry{Kind: KindPlan, Title: " Dentist ", Day: "2027-01-05T09:30", End: "2027-01-05T10:00", Tags: []string{"#Health", "health", ""}})
	if e.Day != "2027-01-05" || e.Time != "09:30" || e.End != "2027-01-05" || e.EndTime != "10:00" || e.Title != "Dentist" || !slices.Equal(e.Tags, []string{"health"}) {
		t.Error(e)
	}
	trip := fit(t, Entry{Kind: KindTrip, Title: "Lisbon", Legs: []Leg{{Title: "Back", Kind: "flight", Day: "2027-03-09T18:00"}, {Title: "Out", Kind: "FLIGHT", Day: "2027-03-02T07:10", End: "2027-03-02T09:00"}, {Title: "Some day", Kind: "swim"}, {Title: "Hotel", Kind: "stay", Day: "2027-03-02", End: "2027-03-09"}}})
	if trip.Day != "2027-03-02" || trip.End != "2027-03-09" || trip.Legs[0].Title != "Hotel" || trip.Legs[3].Kind != "other" || trip.Legs[1].Kind != "flight" {
		t.Error(trip)
	}
	if n := fit(t, Entry{Kind: KindNote, Text: "## A thought\nmore"}); n.Title != "A thought" {
		t.Error(n.Title)
	}
	for _, bad := range []Entry{{Kind: "x", Title: "a"}, {Kind: KindNote}, {Kind: KindTodo}, {Kind: KindPlan, Title: "a"}, {Kind: KindPerson}, {Kind: KindJournal, Text: "a"}, {Kind: KindTodo, Title: "a", Day: "tomorrow"},
		{Kind: KindPlan, Title: "a", Day: "2027-01-05", End: "2027-01-04"}, {Kind: KindTodo, Title: "a", Day: "2027-01-05", Repeat: "hourly"}, {Kind: KindTodo, Title: "a", Alert: "soon"}, {Kind: KindPerson, Title: "a", Birthday: "2027-13-01"}, {Kind: KindTrip, Title: "a", Legs: []Leg{{}}}} {
		if bad.Fit() == nil {
			t.Error("taken", bad)
		}
	}
}

func TestEntryDays(t *testing.T) {
	for _, v := range []struct {
		e        Entry
		from, to string
		want     string
	}{
		{Entry{Day: "2027-01-05"}, "2027-01-01", "2027-01-31", "2027-01-05"},
		{Entry{Day: "2027-01-31", Repeat: "monthly"}, "2027-02-01", "2027-04-30", "2027-02-28 2027-03-31 2027-04-30"},
		{Entry{Day: "2024-02-29", Repeat: "yearly"}, "2025-01-01", "2028-12-31", "2025-02-28 2026-02-28 2027-02-28 2028-02-29"},
		{Entry{Day: "2027-01-01", Repeat: "weekdays"}, "2027-01-01", "2027-01-06", "2027-01-01 2027-01-04 2027-01-05 2027-01-06"},
		{Entry{Day: "2015-01-01", Repeat: "weekdays"}, "2027-01-02", "2027-01-05", "2027-01-04 2027-01-05"},
		{Entry{Day: "1999-01-01", Repeat: "daily"}, "2027-01-02", "2027-01-03", "2027-01-02 2027-01-03"},
		{Entry{Day: "2027-01-01", Repeat: "weekly", Until: "2027-01-14"}, "2027-01-01", "2027-02-28", "2027-01-01 2027-01-08"},
		{Entry{Kind: KindPerson, Birthday: "1984-03-14"}, "2027-01-01", "2028-12-31", "2027-03-14 2028-03-14"},
		{Entry{Kind: KindPerson, Birthday: "02-29"}, "2027-01-01", "2028-12-31", "2027-02-28 2028-02-29"},
		{Entry{Kind: KindTodo}, "2027-01-01", "2028-12-31", ""},
	} {
		if got := strings.Join(v.e.On(v.from, v.to), " "); got != v.want {
			t.Errorf("%+v: %s, not %s", v.e, got, v.want)
		}
	}
	if n := (Entry{Day: "2027-01-31", Repeat: "monthly"}).Next("2027-02-28"); n != "2027-03-31" {
		t.Error(n)
	}
}

func TestEntryRings(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2027, 1, 5, 8, 0, 0, 0, loc)
	for _, v := range []struct {
		e    Entry
		want string
	}{
		{Entry{Day: "2027-01-05", Time: "09:30", Alert: "30"}, "2027-01-05 09:00"},
		{Entry{Day: "2027-01-05", Time: "08:10", Alert: "30"}, ""}, // the moment has passed
		{Entry{Day: "2027-01-05", Alert: "0"}, "2027-01-05 09:00"},
		{Entry{Day: "2027-01-06", Alert: "1440"}, "2027-01-05 09:00"},
		{Entry{Day: "2027-01-01", Time: "07:00", Repeat: "daily", Alert: "0"}, "2027-01-06 07:00"},
		{Entry{Kind: KindPerson, Birthday: "1984-03-14", Alert: "0"}, "2027-03-14 09:00"},
		{Entry{Day: "2027-01-05", Time: "09:30"}, ""}, {Entry{Day: "2027-01-05", Time: "09:30", Alert: "5", Done: 1}, ""},
	} {
		got := ""
		if at := v.e.Rings(now); !at.IsZero() {
			got = at.Format("2006-01-02 15:04")
		}
		if got != v.want {
			t.Errorf("%+v rings at %q, not %q", v.e, got, v.want)
		}
	}
}

func TestEntryMeetings(t *testing.T) {
	trip := fit(t, Entry{ID: "t", Kind: KindTrip, Title: "Lisbon", Day: "2027-03-02", End: "2027-03-09", Legs: []Leg{{Title: "Out", Kind: "flight", Day: "2027-03-02T07:10", End: "2027-03-02T09:00", Ref: "ABC"}, {Title: "Hotel", Kind: "stay", Day: "2027-03-02", End: "2027-03-09"}}})
	in := Agenda{From: "2027-03-01", To: "2027-03-03", Events: trip.Meetings("2027-03-01", "2027-03-03")}
	in.Events = append(in.Events, fit(t, Entry{ID: "p", Kind: KindPlan, Title: "Call", Day: "2027-03-02T08:00"}).Meetings(in.From, in.To)...)
	in.Events = append(in.Events, fit(t, Entry{ID: "q", Kind: KindPlan, Title: "Long", Day: "2027-02-20", End: "2027-03-02"}).Meetings(in.From, in.To)...)
	in.Events = append(in.Events, Entry{ID: "a", Kind: KindPerson, Title: "Ana", Birthday: "1984-03-03"}.Meetings(in.From, in.To)...)
	SortMeetings(in.Events)
	var got []string
	for _, d := range in.Days() {
		for _, m := range d.Events {
			got = append(got, d.Date[8:]+" "+m.Title+" "+m.Hours(d.Date))
		}
	}
	want := "01 Long All day|02 Long All day|02 Hotel All day|02 Lisbon All day|02 Out 07:10 to 09:00|02 Call 08:00|03 Lisbon All day|03 Ana's birthday (43) All day"
	if s := strings.Join(got, "|"); s != want {
		t.Error(s)
	}
	ics := ICS(trip.Happenings(), time.Now())
	if strings.Count(ics, "BEGIN:VEVENT") != 3 || !strings.Contains(ics, "Booking ABC") {
		t.Error(ics)
	}
}
