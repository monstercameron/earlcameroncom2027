//go:build !js || !wasm

package ui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/cards"
	"github.com/monstercameron/earlcameroncom2027/chat"
)

// shorten cuts long texts, for a list.
func shorten(l []cards.Entry) {
	for i := range l {
		if s := cutText(l[i].Text, 280); s != l[i].Text {
			l[i].Text, l[i].Cut = s, true
		}
	}
}

func init() {
	chatQuery(ChatBook, func(ctx context.Context, c *chat.Chat, in ChatBookIn) ([]cards.Entry, error) {
		l, err := c.FindEntries(ctx, chat.EntryFilter{Kinds: in.Kinds, IDs: in.IDs, Query: in.Q, List: in.List, Tag: in.Tag, From: in.From, To: in.To, Done: in.Done || in.Gone, Gone: in.Gone, Most: 10_000})
		if err != nil {
			return nil, plainErr(err)
		}
		shorten(l)
		if l == nil {
			l = []cards.Entry{}
		}
		return l, err
	})
	chatQuery(ChatBookPage, func(ctx context.Context, c *chat.Chat, in ChatBookAt) (out ChatBookPaper, err error) {
		if in.Day != "" {
			if out.Entry, err = c.Store.JournalPage(ctx, in.Day); errors.Is(err, chat.ErrNotFound) {
				out.Entry, err = cards.Entry{Kind: cards.KindJournal, Day: in.Day}, nil
			}
		} else {
			out.Entry, err = c.Store.Entry(ctx, in.ID)
		}
		if err != nil {
			return out, err
		}
		e := out.Entry
		out.Blocks = chat.Blocks(e.Text, nil)
		switch e.Kind {
		case cards.KindTrip:
			out.Beside, err = c.Store.Entries(ctx, chat.EntryFilter{Kinds: []string{cards.KindTodo}, List: e.Title, Done: true})
			slices.SortStableFunc(out.Beside, func(a, b cards.Entry) int { return int(a.At - b.At) })
		case cards.KindJournal:
			if len(e.Day) != 10 {
				break
			}
			all, err := c.Store.Entries(ctx, chat.EntryFilter{Kinds: []string{cards.KindJournal}})
			if err != nil {
				return out, err
			}
			out.Beside = slices.DeleteFunc(all, func(o cards.Entry) bool { return o.Day >= e.Day || !strings.HasSuffix(o.Day, e.Day[4:]) })
		}
		shorten(out.Beside)
		return out, err
	})
	chatAction(ChatSaveEntry, func(ctx context.Context, c *chat.Chat, in cards.Entry) (cards.Entry, error) {
		if in.ID != "" && in.Changed == 0 {
			return in, rpc.Error(http.StatusUnprocessableEntity, "refused", "Open it again before you save it.")
		}
		in.At, in.Gone = 0, 0 // the server's own
		e, err := c.SaveEntry(ctx, in)
		return e, plainErr(err)
	})
	chatAction(ChatBookDo, func(ctx context.Context, c *chat.Chat, in ChatBookDoIn) (e cards.Entry, err error) {
		switch in.Do {
		case "tick", "untick":
			e, err = c.Tick(ctx, in.ID, in.Do == "tick")
		case "pin", "unpin":
			e, err = c.ChangeEntry(ctx, in.ID, func(e *cards.Entry) error { e.Pin = in.Do == "pin"; return nil })
		case "delete", "back":
			err = c.DropEntry(ctx, in.ID, in.Do == "back")
		case "erase":
			err = c.Store.EraseEntry(ctx, in.ID)
		default:
			err = chat.ErrNotFound
		}
		return e, plainErr(err)
	})
	chatAction(ChatAddPeople, func(ctx context.Context, c *chat.Chat, src string) (ChatAdded, error) {
		if len(src) > 20<<20 {
			return ChatAdded{}, rpc.Error(http.StatusUnprocessableEntity, "too_long", "That file is too big. Export the contacts without their pictures.")
		}
		n, had, err := c.AddCards(ctx, src)
		return ChatAdded{New: n, Had: had}, plainErr(err)
	})
	chatQuery(ChatBookFile, func(ctx context.Context, c *chat.Chat, in ChatBookAt) (ChatBookSaved, error) {
		var l []cards.Entry
		name := map[string]string{cards.KindPerson: "People", cards.KindNote: "Notes", cards.KindJournal: "Journal", cards.KindTrip: "Trips", cards.KindPlan: "Plans"}[in.Kind]
		if in.ID != "" {
			e, err := c.Store.Entry(ctx, in.ID)
			if err != nil {
				return ChatBookSaved{}, err
			}
			l, in.Kind, name = []cards.Entry{e}, e.Kind, entryName(e)
		} else {
			var err error
			if l, err = c.Store.Entries(ctx, chat.EntryFilter{Kinds: []string{in.Kind}, Most: 50_000}); err != nil {
				return ChatBookSaved{}, err
			}
		}
		if name = strings.Trim(strings.Map(func(r rune) rune {
			if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
				return ' '
			}
			return r
		}, name), " ."); name == "" {
			name = "Notebook"
		}
		out := ChatBookSaved{Name: name}
		switch in.Kind {
		case cards.KindPerson:
			slices.SortFunc(l, func(a, b cards.Entry) int { return strings.Compare(a.Title, b.Title) })
			out.Name, out.Type, out.Text = name+".vcf", "text/vcard", chat.WriteCards(l)
		case cards.KindPlan, cards.KindTrip, cards.KindTodo:
			var evs []cards.Happening
			for _, e := range l {
				evs = append(evs, e.Happenings()...)
			}
			if len(evs) == 0 {
				return out, rpc.Error(http.StatusUnprocessableEntity, "empty", "Nothing in it has a day yet, so there is nothing for a calendar.")
			}
			out.Name, out.Type, out.Text = name+".ics", "text/calendar", cards.ICS(evs, time.Now())
		default:
			var b strings.Builder
			for i, e := range l {
				if i > 0 {
					b.WriteString("\n\n")
				}
				b.WriteString("# " + entryName(e) + "\n\n")
				if len(e.Tags) > 0 {
					b.WriteString("#" + strings.Join(e.Tags, " #") + "\n\n")
				}
				b.WriteString(e.Text)
			}
			out.Name, out.Type, out.Text = name+".md", "text/markdown", b.String()+"\n"
		}
		return out, nil
	})
}
