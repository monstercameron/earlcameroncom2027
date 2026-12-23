package cards

import (
	"strings"
	"testing"
	"time"
)

func TestEvents(t *testing.T) {
	s, err := Read("show_events", []byte(`{"events":[{"title":"Catch, count; sum","start":"2027-01-05 09:00:00","where":"Pier 7","about":"Bring\nthe net `+strings.Repeat("é", 60)+`","repeat":"Weekly","until":"2027-03-01","remind":30},{"title":"Fair","start":"2027-02-01","end":"2027-02-03"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := Parse[Events](s)
	if v.Events[0].End != "2027-01-05T10:00" || v.Events[0].Said() != "Tuesday, 5 January 2027, 09:00 to 10:00, every week until 1 March 2027" || v.Events[1].Said() != "Monday, 1 February 2027 to Wednesday, 3 February 2027" {
		t.Error(v, v.Events[0].Said(), v.Events[1].Said())
	}
	f := ICS(v.Events, time.Unix(0, 0))
	for _, want := range []string{"DTSTART:20270105T090000\r\n", "DTEND:20270105T100000\r\n", `SUMMARY:Catch\, count\; sum`, `DESCRIPTION:Bring\nthe net`, "RRULE:FREQ=WEEKLY;UNTIL=20270301T235959\r\n", "TRIGGER:-PT30M\r\n", "DTSTART;VALUE=DATE:20270201\r\nDTEND;VALUE=DATE:20270204\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(f, want) {
			t.Error("no", want, "in", f)
		}
	}
	name := func(l []Happening) string {
		return strings.Split(strings.SplitN(ICS(l, time.Unix(0, 0)), "UID:", 3)[len(l)], "\r\n")[0]
	}
	if one, all := name(v.Events[1:]), name(v.Events); one != all {
		t.Error("the same event has two names:", one, all)
	}
	for _, l := range strings.Split(f, "\r\n") {
		if len(l) > 75 || strings.ContainsRune(l, '�') {
			t.Error("a line is too long, or broken in a letter:", l)
		}
	}
	if u := v.Events[1].Google(); !strings.Contains(u, "dates=20270201%2F20270204") {
		t.Error(u)
	}
	for _, bad := range []string{`{"events":[]}`, `{"events":[{"title":"","start":"2027-01-05"}]}`, `{"events":[{"title":"a","start":"tomorrow"}]}`, `{"events":[{"title":"a","start":"2027-01-05","end":"2027-01-05T10:00"}]}`, `{"events":[{"title":"a","start":"2027-01-05T10:00","end":"2027-01-05T09:00"}]}`, `{"events":[{"title":"a","start":"2027-01-05","repeat":"often"}]}`, `{"events":[{"title":"a","start":"2027-01-05T10:00:00Z"}]}`, `{"events":[{"title":"a","start":"2027-01-05T10:00+02:00"}]}`} {
		if _, err := Read("show_events", []byte(bad)); err == nil {
			t.Error("accepted", bad)
		}
	}
}
