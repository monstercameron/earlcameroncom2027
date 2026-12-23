//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/push"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// What the owner is learning: flashcards from the chats, and the questions
// they missed in a quiz. A card that they know comes back after a day, then
// after longer and longer; one that they don't know comes back in ten
// minutes.

// Study is a deck being learned.
type Study struct {
	ID, Title, Conv string
	Cards           []StudyCard
	Taken           []string // the cards of the chats that it took in, which the owner may have changed since
	Updated         time.Time
	Hidden          bool // its chat is locked
}

func cardMark(f cards.Flash) string {
	sum := sha256.Sum256([]byte(f.Front + "\x00" + f.Back))
	return hex.EncodeToString(sum[:6])
}

type StudyCard struct {
	Front  string  `json:"front"`
	Back   string  `json:"back"`
	Due    int64   `json:"due,omitempty"`  // Unix seconds; 0 until it is first seen
	Gap    float64 `json:"gap,omitempty"`  // days it was last put off for
	Seen   int     `json:"seen,omitempty"` // how many times
	Missed int     `json:"missed,omitempty"`
	Was    string  `json:"was,omitempty"`  // its front in the chat, if the owner changed it
	Mine   bool    `json:"mine,omitempty"` // the owner wrote its back
	From   string  `json:"from,omitempty"` // the chat it came from, if that isn't the deck's, or byHand
}

const byHand = "-" // the owner added the card, so it is in no chat

// OpenStudy is the deck without the cards that come from locked chats, and
// whether any are left.
func (s *Store) OpenStudy(ctx context.Context, d Study) (Study, bool) {
	shut := map[string]bool{d.Conv: d.Hidden}
	d.Cards = slices.DeleteFunc(slices.Clone(d.Cards), func(c StudyCard) bool {
		from := cmp.Or(c.From, d.Conv)
		if _, ok := shut[from]; !ok {
			shut[from] = s.Locked(ctx, from)
		}
		return shut[from]
	})
	// A title from a locked chat isn't shown for the owner's own cards alone.
	if d.Hidden && !slices.ContainsFunc(d.Cards, func(c StudyCard) bool { return c.From != byHand }) {
		d.Cards = nil
	}
	return d, len(d.Cards) > 0
}

// OpenStudies are the decks as they can be shown while chats are locked.
func (s *Store) OpenStudies(ctx context.Context) ([]Study, error) {
	l, err := s.Studies(ctx)
	var out []Study
	for _, d := range l {
		if d, ok := s.OpenStudy(ctx, d); ok {
			out = append(out, d)
		}
	}
	return out, err
}

// DropStudy takes a deck away, or, unless all of it is meant, only the cards
// that are shown while chats are locked.
func (c *Chat) DropStudy(ctx context.Context, id string, all bool) error {
	c.studying.Lock()
	defer c.studying.Unlock()
	d, err := c.Store.StudyDeck(ctx, id)
	if err != nil {
		return err
	}
	var left []StudyCard
	if open, _ := c.Store.OpenStudy(ctx, d); !all {
		left = slices.DeleteFunc(d.Cards, func(k StudyCard) bool { return slices.Contains(open.Cards, k) })
	}
	d.Cards = left
	return c.Store.SaveStudy(ctx, d)
}

// forgetCards takes the cards of a chat out of the decks.
func (s *Store) forgetCards(ctx context.Context, conv string) error {
	l, err := s.Studies(ctx)
	for _, d := range l {
		n := len(d.Cards)
		d.Cards = slices.DeleteFunc(d.Cards, func(c StudyCard) bool { return cmp.Or(c.From, d.Conv) == conv })
		if len(d.Cards) < n {
			err = errors.Join(err, s.SaveStudy(ctx, d))
		}
	}
	return err
}

// Due is how many of the cards want to be practised at a time.
func (s Study) Due(at time.Time) (n int) {
	for _, c := range s.Cards {
		if c.Seen > 0 && c.Due <= at.Unix() {
			n++
		}
	}
	return
}

const mostStudied = 1000 // cards in a deck

func studyID(title string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(title))))
	return hex.EncodeToString(sum[:10])
}

const studyCols = `id, title, conv_id, cards, taken, updated_at, COALESCE((SELECT locked FROM conversations c WHERE c.id = studies.conv_id), 0)`

func scanStudy(r scanner) (s Study, err error) {
	var cs, taken string
	var at int64
	if err = r.Scan(&s.ID, &s.Title, &s.Conv, &cs, &taken, &at, &s.Hidden); err == nil {
		s.Updated = time.UnixMilli(at)
		err = errors.Join(json.Unmarshal([]byte(cs), &s.Cards), json.Unmarshal([]byte(taken), &s.Taken))
	}
	return
}

// Studies are all the decks, the latest first.
func (s *Store) Studies(ctx context.Context) ([]Study, error) {
	return list(ctx, s, scanStudy, `SELECT `+studyCols+` FROM studies ORDER BY updated_at DESC, id`)
}

// StudyDeck is one deck.
func (s *Store) StudyDeck(ctx context.Context, id string) (Study, error) {
	return one(scanStudy(s.db.QueryRowContext(ctx, `SELECT `+studyCols+` FROM studies WHERE id = ?`, id)))
}

// SaveStudy keeps a deck, or takes it away when it has no cards.
func (s *Store) SaveStudy(ctx context.Context, d Study) error {
	if len(d.Cards) == 0 {
		return s.exec(ctx, `DELETE FROM studies WHERE id = ?`, d.ID)
	}
	return s.exec(ctx, `INSERT INTO studies (id, title, conv_id, cards, taken, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET title = excluded.title, cards = excluded.cards, taken = excluded.taken, updated_at = excluded.updated_at`, d.ID, d.Title, d.Conv, toJSON(d.Cards), toJSON(append([]string{}, d.Taken...)), s.now().UnixMilli())
}

// Learn notes whether the owner knew cards, by their fronts. The deck, of that title, begins
// with the first of its cards that is marked and takes in the rest of cs, each
// once: what the owner has changed or taken away since stays so.
func (c *Chat) Learn(ctx context.Context, title, conv string, cs []cards.Flash, fronts []string, knew bool) (Study, bool, error) {
	c.studying.Lock()
	defer c.studying.Unlock()
	title = clip(strings.Join(strings.Fields(title), " "), 120)
	if title == "" {
		title = "Flashcards"
	}
	d, err := c.Store.StudyDeck(ctx, studyID(title))
	fresh := errors.Is(err, ErrNotFound)
	if fresh {
		d = Study{ID: studyID(title), Title: title, Conv: conv}
	} else if err != nil {
		return d, false, err
	}
	for _, f := range cs {
		f.Front, f.Back = clip(strings.TrimSpace(f.Front), 2000), clip(strings.TrimSpace(f.Back), 4000)
		mark := cardMark(f)
		if slices.Contains(d.Taken, mark) {
			continue
		}
		if d.Taken = append(d.Taken, mark); len(d.Taken) > 4*mostStudied {
			d.Taken = d.Taken[1:]
		}
		if at := d.at(f.Front); at >= 0 {
			// The card belongs to the chat its back is from, or a locked chat's
			// would show.
			if k := &d.Cards[at]; !k.Mine && k.Back != f.Back {
				if k.Back, k.From = f.Back, ""; conv != d.Conv {
					k.From = conv
				}
			}
		} else if f.Front != "" && f.Back != "" && len(d.Cards) < mostStudied {
			k := StudyCard{Front: f.Front, Back: f.Back}
			if conv != d.Conv {
				k.From = conv
			}
			d.Cards = append(d.Cards, k)
		}
	}
	for _, front := range fronts {
		front = clip(strings.TrimSpace(front), 2000)
		at := d.at(front)
		if at < 0 && slices.ContainsFunc(cs, func(f cards.Flash) bool { return strings.EqualFold(clip(strings.TrimSpace(f.Front), 2000), front) }) {
			continue // the owner took it out of the deck
		}
		if at < 0 {
			return d, false, ErrNotFound
		}
		d.Cards[at].mark(knew, c.Store.now())
	}
	return d, fresh, c.Store.SaveStudy(ctx, d)
}

func (s Study) at(front string) int {
	if i := slices.IndexFunc(s.Cards, func(c StudyCard) bool { return strings.EqualFold(c.Front, front) }); i >= 0 {
		return i
	}
	return slices.IndexFunc(s.Cards, func(c StudyCard) bool { return c.Was != "" && strings.EqualFold(c.Was, front) })
}

func (c *StudyCard) mark(knew bool, now time.Time) {
	c.Seen++
	if !knew {
		c.Missed++
		c.Gap, c.Due = 0, now.Add(10*time.Minute).Unix()
		return
	}
	if now.Unix() < c.Due && c.Gap >= 1 { // known again before its time: that proves little
		return
	}
	if c.Gap = min(c.Gap*2.3, 365); c.Gap < 1 {
		c.Gap = 1
	}
	c.Due = now.Add(time.Duration(c.Gap * float64(24*time.Hour))).Unix()
}

// ChangeCard changes a card of a deck, takes it away when back is "", or adds
// one when front is "".
func (c *Chat) ChangeCard(ctx context.Context, id, front string, to cards.Flash) error {
	c.studying.Lock()
	defer c.studying.Unlock()
	d, err := c.Store.StudyDeck(ctx, id)
	if err != nil {
		return err
	}
	at := d.at(front)
	to.Front, to.Back = clip(strings.TrimSpace(to.Front), 2000), clip(strings.TrimSpace(to.Back), 4000)
	switch {
	case front != "" && at < 0:
		return ErrNotFound
	case front != "" && to.Front == "" && to.Back == "":
		d.Cards = slices.Delete(d.Cards, at, at+1)
	case to.Front == "" || to.Back == "":
		return errors.New("A card needs both sides.")
	case d.at(to.Front) >= 0 && d.at(to.Front) != at:
		return errors.New("There is a card with that front already.")
	case front == "":
		if len(d.Cards) >= mostStudied {
			return errors.New("This deck is full.")
		}
		d.Cards = append(d.Cards, StudyCard{Front: to.Front, Back: to.Back, Mine: true, From: byHand})
	default:
		k := &d.Cards[at]
		if k.Was = cmp.Or(k.Was, k.Front); strings.EqualFold(k.Was, to.Front) {
			k.Was = ""
		}
		k.Mine = k.Mine || k.Back != to.Back
		k.Front, k.Back = to.Front, to.Back
	}
	return c.Store.SaveStudy(ctx, d)
}

// StudyDue is how many decks there are, and how many cards want practice.
func (c *Chat) StudyDue(ctx context.Context) (decks, due int) {
	l, _ := c.Store.Studies(ctx)
	for _, d := range l {
		due += d.Due(c.Store.now())
	}
	return len(l), due
}

// dueStudy reminds the owner once a day of what to practise, if they asked.
func (c *Chat) dueStudy(ctx context.Context) {
	if c.Prefs(ctx).Look["study"] != "daily" {
		return
	}
	now := inZone(c.Store.now(), c.Store.Setting(ctx, "tz"))
	day := now.Format("2006-01-02")
	if now.Hour() < 9 || c.Store.Setting(ctx, "study") == day {
		return
	}
	_ = c.Store.SetSetting(ctx, "study", day)
	if _, n := c.StudyDue(ctx); n > 0 {
		what := "1 card is"
		if n > 1 {
			what = fmt.Sprintf("%d cards are", n)
		}
		c.nudge(ctx, push.PushMessage{Title: "Time to practise", Body: what + " due.", Tag: "study", URL: "/chat?view=study"})
	}
}

// studied tells the model what the owner is learning and what they miss.
func (c *Chat) studied(ctx context.Context) (string, error) {
	l, err := c.Store.OpenStudies(ctx)
	if err != nil || len(l) == 0 {
		return "The owner isn't learning anything with flashcards yet.", err
	}
	var b strings.Builder
	now := c.Store.now()
	for _, d := range l {
		seen, firm := 0, 0
		weak := []StudyCard{}
		for _, v := range d.Cards {
			if v.Seen > 0 {
				seen++
			}
			if v.Gap >= 7 {
				firm++
			}
			if v.Missed > 0 && v.Gap < 7 {
				weak = append(weak, v)
			}
		}
		fmt.Fprintf(&b, "%s: %d cards, %d seen, %d well known, %d due now.\n", d.Title, len(d.Cards), seen, firm, d.Due(now))
		slices.SortStableFunc(weak, func(a, b StudyCard) int { return cmp.Compare(b.Missed, a.Missed) })
		for _, v := range weak[:min(len(weak), 15)] {
			fmt.Fprintf(&b, "- missed %d of %d times: %s = %s\n", v.Missed, v.Seen, clip(v.Front, 200), clip(v.Back, 300))
		}
	}
	return clip(b.String(), 12000), nil
}
