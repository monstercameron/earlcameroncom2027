package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStretches(t *testing.T) {
	s := strings.Repeat("Herons stand still in the water. ", 60) + "\n\n" + strings.Repeat("é", 1800) + "\nThe end."
	l := stretches(s)
	if len(l) < 4 || len(l[0]) > firstStretch || !strings.HasSuffix(l[0], ".") {
		t.Errorf("%d, the first is %q", len(l), l[0])
	}
	all := ""
	for _, p := range l {
		if len(p) > 2*stretchMost || !strings.Contains(p, "é") && !strings.HasSuffix(p, ".") || p != strings.ToValidUTF8(p, "?") {
			t.Errorf("%d: %q", len(p), p)
		}
		all += p
	}
	bare := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if bare(all) != bare(s) {
		t.Error("something was lost")
	}
	if l := stretches(" \n "); len(l) != 0 {
		t.Errorf("%q", l)
	}
	if l := stretches("Yes."); len(l) != 1 || l[0] != "Yes." {
		t.Errorf("%q", l)
	}
}

func TestLeftOf(t *testing.T) {
	const s = "The first sentence is here. The second comes after it. And a third."
	for _, v := range []struct {
		secs, rate float64
		want       string
	}{{0, 1, s}, {1, 1, s}, {3, 1, "The second comes after it. And a third."}, {1.5, 2, "The second comes after it. And a third."}, {60, 1, "And a third."}} {
		if got := leftOf(s, v.secs, v.rate); got != v.want {
			t.Errorf("after %v s: %q", v.secs, got)
		}
	}
	if leftOf("", 3, 1) != "" {
		t.Error("nothing is left of nothing")
	}
}

func TestQuietest(t *testing.T) {
	s := make([]int16, 60*wavRate)
	for i := range s {
		if at := float64(i) / wavRate; at < 50 || at > 51 {
			s[i] = int16(i%200*50 - 5000)
		}
	}
	if at := float64(quietest(s)) / wavRate; at < 50 || at > 51 {
		t.Errorf("it is cut at %.1f s", at)
	}
	if n := quietest(s[:100]); n != 100 {
		t.Errorf("a short one is cut at %d", n)
	}
	if b := wavOf(s[:100]); len(b) != 244 || string(b[:4]) != "RIFF" {
		t.Errorf("%d bytes", len(b))
	}
}

func TestOwnSpeech(t *testing.T) {
	l := ChatLibrary{Speech: ChatSpeech{Has: true, On: true, Langs: []string{"en", "es"}}}
	if o := ownOf(l); !o.speaks("") || !o.speaks("es-MX") || o.speaks("nl") || !o.hears("en-GB") || o.hears("es-ES") || o.hears("") {
		t.Errorf("%+v", o)
	}
	l.Prefs.Look = map[string]string{"speaks": "browser", "hears": "browser"}
	if o := ownOf(l); o.speaks("en") || o.hears("en-US") {
		t.Error("the owner wants the browser's")
	}
	if ownOf(ChatLibrary{Speech: ChatSpeech{Has: true}}).speaks("en") {
		t.Error("it doesn't answer")
	}
}

func TestSpliced(t *testing.T) {
	for _, c := range []struct {
		before, heard, after, want string
		caret                      int
	}{
		{"", "one two", "", "one two", 7},
		{"zero", "one", "", "zero one", 8},
		{"zero ", "one", "two", "zero one two", 8},
		{"zero", "one", ", two", "zero one, two", 8},
		{"zero\n", "one", "\ntwo", "zero\none\ntwo", 8},
		{"zero", "", "two", "zerotwo", 4},
	} {
		if got, at := spliced(c.before, c.heard, c.after); got != c.want || at != c.caret {
			t.Errorf("spliced(%q, %q, %q) = %q, %d; want %q, %d", c.before, c.heard, c.after, got, at, c.want, c.caret)
		}
	}
}

func TestUnread(t *testing.T) {
	all := "The tide is low. The boats lie"
	text, at := unread(all, 0, false)
	if text != "The tide is low." {
		t.Fatalf("first: %q", text)
	}
	if text, again := unread("The", at, false); text != "" || again != at { // it comes again from the top
		t.Fatalf("again: %q, %d", text, again)
	}
	if text, _ := unread(all+" on the sand.", at, true); text != "The boats lie on the sand." {
		t.Fatalf("rest: %q", text)
	}
	if text, _ := unread("ab→cd", 3, true); text != "→cd" { // never from the middle of a letter
		t.Fatalf("letters: %q", text)
	}
}

func TestSpeechErrorClassification(t *testing.T) {
	for _, status := range []int{0, 408, 429, 500, 502, 503, 504} {
		if !isRecoverableSpeechStatus(status) {
			t.Errorf("isRecoverableSpeechStatus(%d) = false, want true", status)
		}
		err := speechErr{status: status, msg: "transient"}
		if got := classifySpeechErr(err); got != speechErrRecoverable {
			t.Errorf("classifySpeechErr(status=%d) = %v, want recoverable", status, got)
		}
		if got := classifySpeechErr(fmt.Errorf("wrapped: %w", err)); got != speechErrRecoverable {
			t.Errorf("classifySpeechErr(wrapped status=%d) = %v, want recoverable", status, got)
		}
	}

	if isRecoverableSpeechStatus(401) {
		t.Errorf("isRecoverableSpeechStatus(401) = true, want false")
	}
	if got := classifySpeechErr(speechErr{status: 401, msg: "signed out"}); got != speechErrAuth {
		t.Errorf("classifySpeechErr(401) = %v, want auth", got)
	}
	if got := classifySpeechErr(fmt.Errorf("wrapped: %w", speechErr{status: 401, msg: "signed out"})); got != speechErrAuth {
		t.Errorf("classifySpeechErr(wrapped 401) = %v, want auth", got)
	}

	for _, status := range []int{400, 403, 404, 413, 422} {
		if isRecoverableSpeechStatus(status) {
			t.Errorf("isRecoverableSpeechStatus(%d) = true, want false", status)
		}
		if got := classifySpeechErr(speechErr{status: status, msg: "bad"}); got != speechErrUnrecoverable {
			t.Errorf("classifySpeechErr(status=%d) = %v, want unrecoverable", status, got)
		}
	}

	if got := classifySpeechErr(errors.New("local decode error")); got != speechErrUnrecoverable {
		t.Errorf("classifySpeechErr(plain error) = %v, want unrecoverable", got)
	}
	if got := classifySpeechErr(nil); got != speechErrUnrecoverable {
		t.Errorf("classifySpeechErr(nil) = %v, want unrecoverable", got)
	}
}
