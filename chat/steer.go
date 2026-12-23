//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Way is how the owner wants a message answered.
type Way struct {
	Research bool     `json:"research,omitempty"`
	Work     bool     `json:"work,omitempty"`  // a long job, done in many steps
	Sites    []string `json:"sites,omitempty"` // the only ones to look at
}

// steps is how many rounds of tool calls it gets before the model has to
// answer with what it has.
func (w Way) steps() int {
	switch {
	case w.Work:
		return 60
	case w.Research:
		return 45
	}
	return 14
}

const workHow = "Earl gave you a long job. First call plan_work with the steps it takes; then do them one after another, and call plan_work again with the whole list whenever a step is done or the plan changes. " +
	"Check your work as you go: run code, read back what you wrote, compare with what was asked. Decide small things yourself and say what you decided. Put results in documents, files or apps rather than in the chat. Don't stop to report progress and don't stop early. When everything is done, say in a few sentences what there is now and what Earl should look at."

// ---- While a reply is being written ------------------------------------------------------------------

// begin starts a round. Ending it early is up to steer and hurry until the
// model has started to call a tool.
func (r *Run) begin(cut context.CancelFunc) (last bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cut, r.calling, r.broke = cut, false, false
	if len(r.said) > 0 {
		r.breakOff()
	}
	return r.hurry
}

// breakOff ends the round. The caller holds mu.
func (r *Run) breakOff() {
	if r.cut != nil && !r.calling {
		r.broke = true
		r.cut()
	}
}

// ended is called when the model has stopped, and says whether that was
// breakOff's doing.
func (r *Run) ended() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cut()
	r.cut = nil
	return r.broke
}

// steer hands the reply something the owner adds to it. It is too late for
// that when the reply has ended.
func (r *Run) steer(s Step) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.said = append(r.said, s)
	r.breakOff()
	return true
}

// heard takes what the owner has added since the last time. If that is
// nothing and the reply is about to end, nothing more can be added.
func (r *Run) heard(ending bool) []Step {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.said
	r.said = nil
	if len(l) > 0 {
		r.hurry = false
	} else if ending {
		r.closed = true
	}
	return l
}

// QuoteGap is between the passages that one message is about.
const QuoteGap = "\n\n…\n\n"

func quoted(s string) string {
	l := strings.Split(s, QuoteGap)
	out := "About this passage:"
	if len(l) > 1 {
		out = "About these passages:"
	}
	for i, q := range l {
		if i > 0 {
			out += "\n"
		}
		out += "\n> " + strings.ReplaceAll(q, "\n", "\n> ")
	}
	return out + "\n\n"
}

// Steer adds a waiting message to the reply that is being written, instead
// of sending it afterwards.
func (c *Chat) Steer(ctx context.Context, id string) error {
	conv, err := c.Store.queued(ctx, id)
	if err != nil {
		return err
	}
	qs, err := c.Store.Queue(ctx, conv)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(qs, func(q Queued) bool { return q.ID == id })
	if at < 0 {
		return ErrNotFound
	}
	q := qs[at]
	if q.Note != "" { // a report isn't the owner's words
		return errors.New("chat: this can't be added to a reply; Glimmer answers it next")
	}
	text := q.Text
	if q.Quote != "" {
		text = quoted(q.Quote) + text
	}
	r := c.Running(conv)
	if r == nil {
		return c.SendNow(ctx, id)
	}
	back, err := c.Store.takeQueued(ctx, id)
	if err != nil {
		return err
	}
	if !r.steer(Step{Kind: "said", Text: text, Files: q.Files}) {
		if err := back(); err != nil {
			return err
		}
		if c.Running(conv) == nil { // the reply ended while the message was out of the queue
			return c.next(ctx, conv)
		}
		return nil // it is the next message in a moment
	}
	c.Tell(Event{Kind: "chat", Conv: conv})
	return nil
}

// Hurry has the reply answer with what it knows by now.
func (c *Chat) Hurry(conv string) {
	r := c.Running(conv)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hurry {
		return
	}
	r.hurry = true
	if n := len(r.msg.Steps); n == 0 || r.msg.Steps[n-1].Kind != "text" { // it isn't answering already
		r.breakOff()
	}
}

// spoken is what the owner added to a reply, for the model.
func (t *toolSet) spoken(ctx context.Context, s Step) ChatMsg {
	text := "(Earl adds this while you are at it. Take it in from here on, without starting over.)\n" + s.Text
	pics, files := []any{}, t.c.Store.Files(ctx, s.Files)
	text += picNames(files)
	for _, f := range files {
		t.files = append(t.files, f)
		ids := f.Pages
		if f.Image {
			ids = []string{f.ID}
		} else {
			text = t.showFile(f) + text
		}
		for _, id := range ids {
			pics = append(pics, t.c.picture(ctx, id)...)
		}
	}
	if len(pics) == 0 {
		return ChatMsg{Role: "user", Content: text}
	}
	return ChatMsg{Role: "user", Content: append([]any{textPart(text)}, pics...)}
}

// ---- The plan of a long job --------------------------------------------------------------------------

func planWords(data string) string {
	var w cards.Work
	_ = json.Unmarshal([]byte(data), &w)
	done := 0
	for _, s := range w.Steps {
		if s.Done {
			done++
		}
	}
	switch done {
	case 0:
		return "Planned the work"
	case len(w.Steps):
		return "Finished the plan"
	}
	return "Ticked off the plan"
}

// ---- When a message was sent ----------------------------------------------------------------------

// sentAt is said at the end of a message. It stays the same for good, so
// that the model can reuse what it has already read of the chat.
func sentAt(at time.Time, zone string) string {
	if at.IsZero() {
		return ""
	}
	return "\n\n(Sent " + inZone(at, zone).Format("Monday, January 2, 2006 at 15:04") + ")"
}

// ---- What it remembered ----------------------------------------------------------------------------

// likely picks the memories a reply is likely to have used: those that share
// words with it or with what it answers, the closest first.
func likely(ms []Memory, about string) []UsedFact {
	in := map[string]bool{}
	for _, w := range searchWords(strings.ToLower(about)) {
		if len([]rune(w)) > 3 {
			in[w] = true
		}
	}
	type scored struct {
		UsedFact
		n int
	}
	var l []scored
	for _, m := range ms {
		n := 0
		for _, w := range searchWords(strings.ToLower(m.Text)) {
			if in[w] {
				n++
			}
		}
		if n > 0 {
			l = append(l, scored{UsedFact{m.ID, clip(m.Text, 300)}, n})
		}
	}
	slices.SortStableFunc(l, func(a, b scored) int { return cmp.Compare(b.n, a.n) })
	out := []UsedFact{}
	for _, s := range l[:min(len(l), 12)] {
		out = append(out, s.UsedFact)
	}
	return out
}

// ---- Only some sites ------------------------------------------------------------------------------------

// onSites tells whether a page is on one of the sites; with none given,
// every page is.
func onSites(sites []string, raw string) bool {
	host := strings.ToLower(Host(raw))
	return len(sites) == 0 || slices.ContainsFunc(sites, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}

// CleanSites reads a list of sites as people write them.
func CleanSites(l []string) []string {
	var out []string
	for _, s := range l {
		for _, s := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
			if !strings.Contains(s, "://") {
				s = "https://" + s
			}
			if s = strings.TrimPrefix(Host(s), "www."); strings.Contains(s, ".") && !slices.Contains(out, s) && len(out) < 20 {
				out = append(out, s)
			}
		}
	}
	return out
}
