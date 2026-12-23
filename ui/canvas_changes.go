package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/earlcameroncom2027/textdiff"
)

// changes compares a version with an earlier one. In the newest, each change
// can be put back by itself.
func (v *canvasView) changes(ctx context.Context, d ChatDocument) h.Node {
	from := rx.New(strconv.Itoa(d.N - 1))
	opts := []kit.Option{}
	for n := d.N - 1; n > 0 && len(opts) < 100; n-- {
		opts = append(opts, kit.Option{Value: strconv.Itoa(n), Label: kit.Lit("Version " + strconv.Itoa(n))})
	}
	return h.Div(chatForm.Sheet(), h.WhenItem(len(opts) > 1, h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Compared with"), Value: from, Options: opts}))),
		h.Div(h.Key(from.Get, func(ctx context.Context, from string) h.Node { return v.comparedWith(ctx, d, from) })))
}

func (v *canvasView) comparedWith(ctx context.Context, d ChatDocument, from string) h.Node {
	parts, ready := []textdiff.Part{}, rx.New(false)
	app.Go(ctx, func(ctx context.Context) {
		n, _ := strconv.Atoi(from)
		was, err := ChatDoc.Call(ctx, ChatDocIn{ID: d.ID, N: n})
		if err != nil {
			v.c.fail(err)
			return
		}
		parts = textdiff.Parts(was.Content, d.Content)
		ready.Set(true)
	})
	return h.Div(h.Key(ready.Get, func(ctx context.Context, on bool) h.Node {
		if !on {
			return h.P(meta.Sheet(), h.T("Comparing…"))
		}
		return v.diff(ctx, d, parts)
	}))
}

func (v *canvasView) diff(ctx context.Context, d ChatDocument, parts []textdiff.Part) h.Node {
	total := 0
	for _, p := range parts {
		if !p.Same {
			total++
		}
	}
	if total == 0 {
		return h.P(meta.Sheet(), h.T("Nothing changed in this version."))
	}
	back := rx.NewEqual(map[int]bool{}, never) // the changes to put back
	set := func(fn func(map[int]bool)) {
		m := map[int]bool{}
		for k := range back.Peek() {
			m[k] = true
		}
		fn(m)
		back.Set(m)
	}
	items := []h.Item{chatDiff.Sheet(), h.TabIndex(0), h.Attr("role", "region"), h.Attr("aria-label", "What changed")}
	line := func(s string) h.Node { return h.Span(h.T(s + "\n")) }
	nth := 0
	for i, p := range parts {
		if p.Same {
			l := p.Now
			const near = 3
			head, tail := l, []string(nil)
			if i > 0 && i < len(parts)-1 && len(l) > 2*near {
				head, tail = l[:near], l[len(l)-near:]
			} else if i == 0 && len(l) > near {
				head, tail = nil, l[len(l)-near:]
			} else if i == len(parts)-1 && len(l) > near {
				head = l[:near]
			}
			for _, s := range head {
				items = append(items, line(s))
			}
			if n := len(l) - len(head) - len(tail); n > 0 {
				items = append(items, h.Span(chatDiffGap.Sheet(), h.T(count(n, "line")+" the same\n")))
			}
			for _, s := range tail {
				items = append(items, line(s))
			}
			continue
		}
		nth++
		items = append(items, h.Div(chatDiffPart.Sheet(), h.Attr("data-ec", "change"), h.BindAttr("data-back", func(t *rx.Track) string {
			if back.Get(t)[i] {
				return "yes"
			}
			return ""
		}), h.Div(changed(p, d.Kind == "markdown" || d.Kind == "slides")),
			h.WhenItem(d.N == d.Of, kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Put back"), Variant: kit.Ghost, Pressed: func(t *rx.Track) bool { return back.Get(t)[i] },
				Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(fmt.Sprintf("Put back change %d of %d", nth, total))}, OnClick: func() {
					set(func(m map[int]bool) {
						if m[i] {
							delete(m, i)
						} else {
							m[i] = true
						}
					})
				}}))))
	}
	return h.Div(chatForm.Sheet(), h.Div(items...), h.WhenItem(d.N == d.Of, h.Div(h.IfElse(func(t *rx.Track) bool { return len(back.Get(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(chatActs.Sheet(), chatLeft.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
			return fmt.Sprintf("Save with %d of %d put back", len(back.Get(t)), total)
		}), Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}, OnClick: func() {
			text := textdiff.Join(parts, func(i int) bool { return back.Peek()[i] })
			do(v.c, ChatSaveDoc, ChatSaveDocIn{ID: d.ID, Content: text, N: d.N, Base: d.Content}, func(int) { v.done(ctx) })
		}}), v.c.small(ctx, "Keep them all", func() { back.Set(map[int]bool{}) }))
	}, func(ctx context.Context) h.Node {
		return h.Div(h.WhenItem(total > 1, v.c.small(ctx, "Put them all back", func() {
			set(func(m map[int]bool) {
				for i, p := range parts {
					if !p.Same {
						m[i] = true
					}
				}
			})
		})))
	}))))
}

// changed shows what a change took out and put in: prose word by word, and
// the rest line by line.
func changed(p textdiff.Part, prose bool) h.Item {
	var out []h.Item
	words := prose && len(p.Old) > 0 && len(p.Now) > 0
	mark := func(op byte, s string) h.Item {
		switch op {
		case '+':
			return h.Span(h.Attr("data-op", "+"), h.WhenItem(words, h.Attr("data-word", "")), h.Span(ds.SrOnly, h.T("Added: ")), h.T(s))
		case '-':
			return h.Span(h.Attr("data-op", "-"), h.WhenItem(words, h.Attr("data-word", "")), h.Span(ds.SrOnly, h.T("Removed: ")), h.T(s))
		}
		return h.Span(h.T(s))
	}
	if words {
		for _, l := range textdiff.Words(strings.Join(p.Old, "\n"), strings.Join(p.Now, "\n")) {
			out = append(out, mark(l.Op, l.Text))
		}
		return h.Group(out...)
	}
	for _, s := range p.Old {
		out = append(out, mark('-', s+"\n"))
	}
	for _, s := range p.Now {
		out = append(out, mark('+', s+"\n"))
	}
	return h.Group(out...)
}
