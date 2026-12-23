//go:build !js || !wasm

package chat

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

func TestStudy(t *testing.T) {
	c := newChat(t)
	ctx := context.Background()
	now := time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC)
	c.Store.now = func() time.Time { return now }
	deck := []cards.Flash{{Front: "bow", Back: "front"}, {Front: "stern", Back: "back"}, {Front: "keel", Back: "spine"}}
	d, fresh, err := c.Learn(ctx, " Boat  parts ", "", deck, []string{"bow"}, true)
	if err != nil || !fresh || d.Title != "Boat parts" || len(d.Cards) != 3 || d.Cards[0].Gap != 1 {
		t.Fatal(d, fresh, err)
	}
	d, fresh, _ = c.Learn(ctx, "boat parts", "", deck, []string{"Bow"}, true) // again at once
	if fresh || d.Cards[0].Gap != 1 || len(d.Cards) != 3 {
		t.Error("knowing it twice in a row counts double", d)
	}
	d, _, _ = c.Learn(ctx, "Boat parts", "", nil, []string{"stern"}, false)
	if d.Due(now) != 0 || d.Due(now.Add(11*time.Minute)) != 1 || d.Cards[1].Missed != 1 {
		t.Error(d)
	}
	var gaps []float64
	for range 8 {
		now = now.Add(400 * 24 * time.Hour)
		d, _, _ = c.Learn(ctx, "Boat parts", "", nil, []string{"bow"}, true)
		gaps = append(gaps, d.Cards[0].Gap)
	}
	if gaps[0] < 2 || gaps[1] <= gaps[0] || gaps[7] != 365 {
		t.Error(gaps)
	}
	if _, _, err := c.Learn(ctx, "Boat parts", "", nil, []string{"mast"}, true); err == nil {
		t.Error("marked a card that isn't there")
	}
	s, err := c.studied(ctx)
	if err != nil || !strings.Contains(s, "Boat parts: 3 cards, 2 seen, 1 well known, 1 due now.") || !strings.Contains(s, "missed 1 of 1 times: stern = back") {
		t.Error(s, err)
	}
	for _, v := range []struct {
		front string
		to    cards.Flash
		ok    bool
	}{{"keel", cards.Flash{Front: "Keel", Back: "the spine"}, true}, {"", cards.Flash{Front: "KEEL", Back: "x"}, false}, {"", cards.Flash{Front: "mast", Back: "pole"}, true}, {"nothing", cards.Flash{}, false}, {"stern", cards.Flash{}, true}, {"bow", cards.Flash{Front: "bow"}, false}} {
		if err := c.ChangeCard(ctx, d.ID, v.front, v.to); (err == nil) != v.ok {
			t.Error(v, err)
		}
	}
	if d, _ = c.Store.StudyDeck(ctx, d.ID); len(d.Cards) != 3 || d.Cards[1].Back != "the spine" || d.Cards[2].Front != "mast" {
		t.Error(d.Cards)
	}
	// What was changed or taken away stays so when the chat's cards are marked again.
	d, _, err = c.Learn(ctx, "Boat parts", "", append(deck, cards.Flash{Front: "helm", Back: "wheel"}), []string{"keel", "stern"}, true)
	if err != nil || len(d.Cards) != 4 || d.at("stern") >= 0 || d.Cards[d.at("keel")].Back != "the spine" || d.Cards[d.at("keel")].Seen != 1 {
		t.Error(d.Cards, err)
	}
	if err := c.ChangeCard(ctx, d.ID, "Keel", cards.Flash{Front: "the keel", Back: "the spine"}); err != nil {
		t.Error(err)
	}
	if d, _, err = c.Learn(ctx, "Boat parts", "", deck, []string{"keel"}, true); err != nil || len(d.Cards) != 4 || d.Cards[d.at("the keel")].Seen != 2 {
		t.Error(d.Cards, err)
	}
	_ = c.ChangeCard(ctx, d.ID, "helm", cards.Flash{})
	// It goes along in a backup.
	rows, err := c.Store.dump(ctx, "studies")
	if err != nil || len(rows) != 1 {
		t.Error(rows, err)
	}
	if err := c.Store.SaveStudy(ctx, Study{ID: d.ID}); err != nil {
		t.Error(err)
	}
	if n, _ := c.StudyDue(ctx); n != 0 {
		t.Error("still there")
	}
}
