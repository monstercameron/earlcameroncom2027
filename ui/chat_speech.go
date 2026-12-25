package ui

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Glimmer's own voice and hearing: two models beside the chat model, reached
// through this server (chat/speech.go). Where they can't be used, for want of
// the language or because they don't answer, the browser speaks and listens
// as it did before there were any.

// ownSpeech is what of them the owner wants, and what they can do now.
type ownSpeech struct {
	Can         ChatSpeech
	Speak, Hear bool   // rather than the browser
	Voice       string // "" is the first
	Manner      string // how to speak, in words
}

func ownOf(l ChatLibrary) ownSpeech {
	look := l.Prefs.Look
	return ownSpeech{l.Speech, look["speaks"] != "browser", look["hears"] != "browser", look["own"], look["manner"]}
}

func (o ownSpeech) speaks(lang string) bool {
	return o.Can.On && o.Speak && (lang == "" || slices.Contains(o.Can.Langs, short(strings.ToLower(lang))))
}

// hears says whether it understands a language: English only.
func (o ownSpeech) hears(lang string) bool {
	return o.Can.On && o.Hear && short(strings.ToLower(lang)) == "en"
}

// speechErr records the HTTP status of a failed speech request (0 for network
// or fetch errors) alongside a message suitable for the owner.
type speechErr struct {
	status int
	msg    string
}

func (e speechErr) Error() string { return e.msg }

type speechErrKind int

const (
	speechErrUnrecoverable speechErrKind = iota
	speechErrRecoverable
	speechErrAuth
)

func isRecoverableSpeechStatus(status int) bool {
	switch status {
	case 0, 408, 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

func classifySpeechErr(err error) speechErrKind {
	if err == nil {
		return speechErrUnrecoverable
	}
	var se speechErr
	if !errors.As(err, &se) {
		return speechErrUnrecoverable
	}
	if se.status == 401 {
		return speechErrAuth
	}
	if isRecoverableSpeechStatus(se.status) {
		return speechErrRecoverable
	}
	return speechErrUnrecoverable
}

// The first stretch is short, so that the reading soon begins; the others are
// long enough to be spoken as one thought, and few enough for the server.
const (
	firstStretch = 260
	stretchMost  = 700
)

// stretches cuts a text into what is asked for at once, at the ends of
// paragraphs and sentences where it can.
func stretches(text string) (out []string) {
	most := firstStretch
	for text = strings.TrimSpace(text); text != ""; most = stretchMost {
		n := len(text)
		if n > most {
			for n = most; !utf8.RuneStart(text[n]); n-- {
			}
			if at := sentenceEnd(text[:n]); at > most/4 {
				n = at
			} else if at := sentenceEnd(text); at > 0 && nextEnd(text) <= 2*most {
				n = nextEnd(text)
			} else if at := strings.LastIndexByte(text[:n], ' '); at > 0 {
				n = at + 1
			}
		}
		if s := strings.TrimSpace(text[:n]); s != "" {
			out = append(out, s)
		}
		text = strings.TrimSpace(text[n:])
	}
	return
}

// nextEnd is where the first sentence of s ends.
func nextEnd(s string) int {
	for i := 0; i+1 < len(s); i++ {
		if sentenceEnd(s[:i+2]) > 0 {
			return i + 1
		}
	}
	return len(s)
}

// leftOf is what remains to be read of a text when its sound broke off after
// so many seconds: from the beginning of the sentence that was being read,
// as far as one can tell from how fast people speak.
func leftOf(text string, secs, rate float64) string {
	n := int(secs * 14 * max(rate, 0.1))
	if n >= len(text) {
		n = len(text) - 1
	}
	if n <= 0 {
		return text
	}
	for !utf8.RuneStart(text[n]) {
		n--
	}
	return strings.TrimSpace(text[sentenceEnd(text[:n]):])
}

// ---- Recordings ----

const (
	wavRate  = 16000
	wavPiece = 5 * 60 * wavRate // what is written down at once
	wavSeek  = 20 * wavRate     // how far back a pause to cut at is looked for
)

// wavOf is sound of 16 kHz and one channel as a file.
func wavOf(s []int16) []byte {
	n := len(s) * 2
	b := make([]byte, 0, 44+n)
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+n))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint32(b, wavRate)
	b = binary.LittleEndian.AppendUint32(b, wavRate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for _, v := range s {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	return b
}

// quietest is the middle of the stillest third of a second near the end of
// s, where cutting it goes through no word.
func quietest(s []int16) int {
	const w = wavRate / 3
	from := max(0, len(s)-wavSeek)
	if len(s)-from < w {
		return len(s)
	}
	best, least := len(s), int64(-1)
	for at := from; at+w <= len(s); at += w / 4 {
		sum := int64(0)
		for _, v := range s[at : at+w] {
			sum += int64(v) * int64(v)
		}
		if least < 0 || sum <= least {
			best, least = at+w/2, sum
		}
	}
	return best
}
