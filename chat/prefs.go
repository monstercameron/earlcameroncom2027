//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Prefs is how the owner wants to be answered, in every chat.
type Prefs struct {
	About   string `json:"about"`   // what Glimmer should know about them
	Respond string `json:"respond"` // how it should answer
	Memory  bool   `json:"memory"`

	Nick  string `json:"nick,omitempty"` // what to call them
	Work  string `json:"work,omitempty"`
	Tone  string `json:"tone,omitempty"`  // one of Tones
	Warm  int    `json:"warm,omitempty"`  // -1 less, 1 more; likewise below
	Eager int    `json:"eager,omitempty"` // enthusiasm
	Lists int    `json:"lists,omitempty"` // headings and lists
	Emoji int    `json:"emoji,omitempty"`

	NoIdeas  bool              `json:"noIdeas,omitempty"`  // don't suggest what to ask next
	NoDigest bool              `json:"noDigest,omitempty"` // don't gather notes from the chats
	NoRecap  bool              `json:"noRecap,omitempty"`  // don't sum up each month
	Lockdown bool              `json:"lockdown,omitempty"` // no web and no connectors, in any chat
	Quiet    string            `json:"quiet,omitempty"`    // hours without notifications, as 22:00-07:00
	Place    string            `json:"place,omitempty"`    // where they are
	Look     map[string]string `json:"look,omitempty"`     // the page's own: font, size, accent, voice, speed, breaks, how to say things
}

// Tones are the base personalities.
var Tones = map[string]string{
	"professional": "Be polished and precise, as with a respected colleague.",
	"friendly":     "Be warm and chatty, like a good friend who happens to know a lot.",
	"candid":       "Be direct and encouraging: say plainly what is weak and what would make it better.",
	"quirky":       "Be playful and imaginative, with an unexpected image or joke where it fits.",
	"efficient":    "Be terse and plain. No small talk, no recaps.",
	"nerdy":        "Be curious and enthusiastic about how things work, and share the interesting detail.",
	"dry":          "Be dry and gently sarcastic, but always help properly.",
}

func (c *Chat) Prefs(ctx context.Context) Prefs {
	p := Prefs{Memory: true}
	_ = json.Unmarshal([]byte(c.Store.Setting(ctx, "prefs")), &p)
	return p
}

func (c *Chat) SavePrefs(ctx context.Context, p Prefs) error {
	return c.ChangePrefs(ctx, func(v *Prefs) error { *v = p; return nil })
}

// ChangePrefs changes the owner's preferences as they are now, so that two
// changes at once are both kept.
func (c *Chat) ChangePrefs(ctx context.Context, fn func(*Prefs) error) error {
	c.prefMu.Lock()
	defer c.prefMu.Unlock()
	p := c.Prefs(ctx)
	if p.Look == nil {
		p.Look = map[string]string{}
	}
	shut := p.Lockdown
	if err := fn(&p); err != nil {
		return err
	}
	err := c.Store.SetSetting(ctx, "prefs", toJSON(p))
	if p.Lockdown != shut {
		c.followAll(ctx)
	}
	return err
}

// person is what the owner said about themselves.
func (p Prefs) person() string {
	var l []string
	if p.Nick != "" {
		l = append(l, "Call them "+p.Nick+".")
	}
	if p.Work != "" {
		l = append(l, "Their work: "+p.Work+".")
	}
	if p.Place != "" {
		l = append(l, "They are in "+p.Place+".")
	}
	if p.About != "" {
		l = append(l, p.About)
	}
	return strings.Join(l, "\n")
}

// manner is how the owner likes to be answered.
func (p Prefs) manner() string {
	l := []string{}
	if t := Tones[p.Tone]; t != "" {
		l = append(l, t)
	}
	add := func(v int, less, more string) {
		if v < 0 {
			l = append(l, less)
		} else if v > 0 {
			l = append(l, more)
		}
	}
	add(p.Warm, "Keep a neutral, matter-of-fact tone.", "Be warmer and more personal than usual.")
	add(p.Eager, "Stay calm; no excitement or exclamation marks.", "Show energy and enthusiasm.")
	add(p.Lists, "Write in paragraphs. Use headings and lists only when nothing else works.", "Structure answers with headings and lists so they can be scanned.")
	add(p.Emoji, "Never use emoji.", "Use emoji freely.")
	if p.Respond != "" {
		l = append(l, p.Respond)
	}
	return strings.Join(l, "\n")
}

// ---- Suggestions --------------------------------------------------------------

// followUps are messages the owner might send next.
func (c *Chat) followUps(ctx context.Context, ask, reply string) []string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	t, err := c.Model.Ask(ctx, "none", "You suggest next messages. Given the end of a conversation, write eight short messages the person might send next, the three most useful first, from their side, in their language: under nine words each, specific to what was said, all different and beginning with different words. One on each line, with no numbers or quotes.",
		"They wrote:\n"+clip(ask, 1500)+"\n\nThe answer:\n"+clip(reply, 5000), 300)
	if err != nil {
		return nil
	}
	return ideaLines(t, 8) // three are offered; the rest finish what they type
}

func ideaLines(t string, n int) []string {
	var out []string
	for _, l := range strings.Split(t, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•0123456789.) "))
		if l = strings.Trim(l, `"“”`); l != "" && len([]rune(l)) <= 120 && len(out) < n {
			out = append(out, l)
		}
	}
	return out
}

// plainIdeas are for when there is nothing to go by, or no model.
var plainIdeas = []string{"Help me plan my week", "Explain something I've always wondered about", "Turn my rough notes into a clear page", "Make a small web page I can use"}

// Ideas are messages to begin a chat with, thought up once a day from what
// Glimmer remembers and what was talked about lately.
func (c *Chat) Ideas(ctx context.Context) []string {
	var kept struct {
		Day   string
		Ideas []string
	}
	_ = json.Unmarshal([]byte(c.Store.Setting(ctx, "ideas")), &kept)
	day := c.Store.now().Format("2006-01-02")
	if kept.Day == day && len(kept.Ideas) > 0 {
		return kept.Ideas
	}
	p := c.Prefs(ctx)
	if p.NoIdeas {
		return plainIdeas
	}
	var b strings.Builder
	if p.Memory {
		ms, _ := c.Store.MemoriesIn(ctx, "")
		for _, m := range ms[max(0, len(ms)-30):] {
			b.WriteString("- " + m.Text + "\n")
		}
	}
	cs, _, _ := c.Store.Convs(ctx, Filter{}, "", 15)
	for _, v := range cs {
		b.WriteString("- They talked about: " + v.Title + "\n")
	}
	if len(cs) < 3 {
		return plainIdeas
	}
	go func() { // the page doesn't wait; tomorrow's visit has them
		ctx, cancel := context.WithTimeout(c.ctx, 40*time.Second)
		defer cancel()
		t, err := c.Model.Ask(ctx, "none", "You suggest next messages. Write four short messages this person might like to start a new conversation with today, from their side: under ten words, varied, concrete, and useful to them. One on each line, with no numbers or quotes.", b.String(), 300)
		if l := ideaLines(t, 4); err == nil && len(l) > 1 {
			kept.Day, kept.Ideas = day, l
			_ = c.Store.SetSetting(ctx, "ideas", toJSON(kept))
		}
	}()
	if len(kept.Ideas) > 0 {
		return kept.Ideas
	}
	return plainIdeas
}

// StyleFrom describes how a sample is written, as a writing style.
func (c *Chat) StyleFrom(ctx context.Context, sample string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return c.Model.Ask(ctx, "low", "You describe writing styles. From the sample, write instructions another writer could follow to sound the same: tone, sentence length and rhythm, words, structure, punctuation, and what it avoids. Six short sentences at most, in the second person (“Write…”). Don't mention the sample or its subject.", clip(sample, 20_000), 600)
}
