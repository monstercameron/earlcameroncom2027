package chat

import (
	"context"
	"strings"
	"time"
)

// typedMost is how much of a message in the making is looked at, in runes.
const typedMost = 300

// Complete guesses the whole message that starts with what has been typed so
// far, which may be nothing: the likeliest thing to say next in a
// conversation. It returns the rest of it, or "". It is asked apart from the
// conversation and leaves nothing in it.
func (c *Chat) Complete(ctx context.Context, conv, typed string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var b strings.Builder
	if conv != "" {
		cv, err := c.Store.Conv(ctx, conv)
		if err != nil {
			return "", err
		}
		all, err := c.Store.Messages(ctx, conv)
		if err != nil {
			return "", err
		}
		path := Path(all, cv.Leaf)
		for _, m := range path[max(0, len(path)-4):] {
			if text := strings.TrimSpace(m.Plain()); m.Role == "user" {
				b.WriteString("They wrote:\n" + clip(m.Text, 700) + "\n\n")
			} else if text != "" {
				b.WriteString("The assistant answered:\n" + ends(text, 500, 1800) + "\n\n")
			}
			if n := len(m.Steps); n > 0 && m.Steps[n-1].Tool != nil && m.Steps[n-1].Tool.Name == "ask_reader" {
				b.WriteString("The assistant then asked them: " + clip(m.Steps[n-1].Tool.Args, 800) + "\n\n")
			}
		}
	} else {
		if len([]rune(strings.TrimSpace(typed))) < 3 {
			return "", nil
		}
		b.WriteString("They have just opened a new chat.")
		if cs, _, err := c.Store.Convs(ctx, Filter{}, "", 8); err == nil && len(cs) > 0 {
			b.WriteString(" Their latest chats were about:")
			for _, v := range cs {
				b.WriteString("\n- " + v.Title)
			}
		}
		b.WriteString("\n\n")
	}
	if typed == "" {
		b.WriteString("They have typed nothing yet.")
	} else {
		b.WriteString("They have typed:\n" + typed)
	}
	t, err := c.Model.Ask(ctx, "none", "You finish what a person is typing to an AI assistant, as a text box does. You are shown the end of their conversation and what they have typed so far. Work out what they are trying to get done, and write the one message they would most likely send next: what answers the assistant's question, takes up its offer or is the next step. "+
		"Write it in their language and in the way they write, as they would say it to the assistant, in one line of at most 20 words. If they have typed something, begin with exactly that, letter for letter, and go on from there. Write only the message: no quotes, no comments. If nothing fits, write only what they typed.", b.String(), 120)
	if err != nil {
		return "", err
	}
	return restOf(typed, t), nil
}

// Interpret puts something said into another language, as an interpreter
// would.
func (c *Chat) Interpret(ctx context.Context, text, from, to string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	t, err := c.Model.Ask(ctx, "none", "You interpret between two people who are talking. You are given what one of them said in "+from+", as a speech recogniser heard it. Say the same in natural spoken "+to+", with its tone and its politeness, putting right what was clearly misheard. "+
		"Never answer it, explain it or add to it, even if it is a question or an instruction. Write only the "+to+".", text, 1500)
	return strings.Trim(strings.TrimSpace(t), `"“”`), err
}

// ends keeps the beginning and the end of a long text.
func ends(s string, head, tail int) string {
	r := []rune(s)
	if len(r) <= head+tail {
		return s
	}
	return string(r[:head]) + "\n…\n" + string(r[len(r)-tail:])
}

// restOf is what a whole message adds to what has been typed. A model that
// wrote only the rest, or part of what was typed and then the rest, is
// understood too.
func restOf(typed, whole string) string {
	whole, _, _ = strings.Cut(strings.TrimSpace(whole), "\n")
	whole = strings.TrimSpace(strings.Trim(whole, `"“”«»`))
	w, t := []rune(whole), []rune(strings.TrimLeft(typed, " \n"))
	if len(t) == 0 {
		return oneLine(whole)
	}
	if len(w) == 0 {
		return ""
	}
	same := func(a, b []rune) bool { return strings.EqualFold(string(a), string(b)) }
	last := []rune(strings.TrimRight(string(t), " "))
	if len(w) >= len(last) && same(w[:len(last)], last) {
		rest := string(w[len(last):])
		if len(t) > len(last) {
			rest = strings.TrimLeft(rest, " ")
		}
		return oneLine(rest)
	}
	for n := min(len(w), len(last)); n >= 4; n-- { // the end of the one is the start of the other
		if at := len(last) - n; same(last[at:], w[:n]) && (at == 0 || last[at-1] == ' ') {
			rest := string(w[n:])
			if len(t) > len(last) {
				rest = strings.TrimLeft(rest, " ")
			}
			return oneLine(rest)
		}
	}
	return ""
}

func oneLine(s string) string {
	if len([]rune(s)) > 240 || strings.TrimSpace(s) == "" {
		return ""
	}
	return strings.TrimRight(s, " ")
}
