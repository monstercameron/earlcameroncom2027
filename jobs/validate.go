//go:build !js || !wasm

package jobs

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The longest texts the tracker takes, in characters. They are far above what a
// real posting has; they keep one bad paste or tool call from filling the
// database and every list that shows it.
const (
	maxLine     = 1000    // a name, a title, a contact
	maxURL      = 4000    // an address
	maxProse    = 200_000 // a posting, a résumé, a letter
	maxSalary   = 1_000_000_000
	maxYears    = 80
	minDateYear = 1900
	maxDateYear = 2200
)

// plausibleYear refuses the dates a half-typed year makes: "0002-01-01" is a
// real date to time.Parse, and sorts before everything.
func plausibleYear(t time.Time) bool { return t.Year() >= minDateYear && t.Year() < maxDateYear }

// cleanText drops what no field should hold: broken UTF-8, NUL and the other
// control characters, and the marks that reverse the text after them. A title
// with one of those reads as something else wherever it is shown.
func cleanText(s string) string {
	drop := func(r rune) bool {
		switch {
		case r == '\n', r == '\t', r == '\r':
			return false
		case r < 0x20, r >= 0x7f && r < 0xa0:
			return true
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return true
		}
		return false
	}
	if utf8.ValidString(s) && !strings.ContainsFunc(s, drop) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if drop(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
}

// textIn is one text a caller sent and the most it may hold. Those that go on one
// line also lose their line breaks.
type textIn struct {
	label string
	text  *string
	max   int
}

// cleanFields cleans every text in place, and says which one is too long.
func cleanFields(fields ...textIn) error {
	for _, f := range fields {
		if f.text == nil || *f.text == "" {
			continue
		}
		v := cleanText(*f.text)
		if f.max <= maxURL {
			v = strings.Join(strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '\r' || r == '\t' }), " ")
		}
		if len(v) > f.max && utf8.RuneCountInString(v) > f.max {
			return InputError(fmt.Sprintf("%s must be %s characters or fewer.", f.label, thousands(f.max)))
		}
		*f.text = v
	}
	return nil
}

func thousands(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%s,%03d", thousands(n/1000), n%1000)
}

// cutText shortens s to at most n bytes without splitting a character.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
