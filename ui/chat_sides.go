package ui

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Chats that a reply began, side by side.

var sideStates = map[string]string{"": "Starting", "waiting": "Waiting for its turn", "running": "Working", "done": "Finished", "failed": "Failed", "stopped": "Stopped"}

func atWork(l []ChatSide) bool {
	return slices.ContainsFunc(l, func(s ChatSide) bool { return s.Status == "" || s.Status == "waiting" || s.Status == "running" })
}

// sides shows how far the chats are, each with a way in.
func (c *chatState) sides(ctx context.Context, v cards.Sides) h.Node {
	first := []ChatSide{}
	for _, s := range v.Chats {
		first = append(first, ChatSide{ID: s.ID, Title: s.Title})
	}
	list, turn := rx.NewEqual(first, slices.Equal), 0
	rx.Effect(ctx, func(ctx context.Context, t *rx.Track) {
		_, _ = c.sideTick.Get(t), c.live.Get(t)
		turn++
		n := turn
		app.Go(ctx, func(ctx context.Context) {
			if l, err := ChatSides.Call(ctx, v.Batch); err == nil && n == turn && len(l) > 0 {
				list.Set(l)
			}
		})
	})
	names := []string{}
	for _, s := range v.Chats {
		names = append(names, s.Title)
	}
	return slip("Side by side: "+cutText(strings.Join(names, ", "), 120), hue(plum), slipTitle("Side by side"),
		h.Ul(chatRows2.Sheet(), h.Attr("data-ec", "sides"), h.ForSlice(list.Get, func(s ChatSide) string { return s.ID }, nil, func(ctx context.Context, item rx.Read[ChatSide], _ rx.Read[int]) h.Node {
			id := item.Peek().ID
			return h.Li(chatFact.Sheet(), h.Div(h.Div(h.Text(func(t *rx.Track) string { return item.Get(t).Title })), h.Div(meta.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
				s := item.Get(t)
				out := sideStates[s.Status]
				if s.Note != "" {
					out += ". " + cutText(s.Note, 160)
				}
				return out
			}))), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Open"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Open " + item.Peek().Title)}, OnClick: func() { c.openChat(id) }}))
		})),
		h.Div(h.If(func(t *rx.Track) bool { return atWork(list.Get(t)) }, func(ctx context.Context) h.Node {
			return h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Stop them", func() { do(c, ChatStopSides, v.Batch, nil) }))
		})))
}

// begunBy leads back from a chat that a reply began.
func (c *chatState) begunBy(ctx context.Context) h.Node {
	return h.Div(h.If(func(t *rx.Track) bool { return c.by.Get(t).ID != "" }, func(ctx context.Context) h.Node {
		return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Attr("data-ec", "begun-by"), h.Span(meta.Sheet(), h.T("Glimmer began this chat to do part of the work.")),
			c.small(ctx, "Back to where it began", func() { c.openChat(c.by.Peek().ID) }))
	}))
}
