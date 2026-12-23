package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// ChatHouse is the house style: how what Glimmer makes should look. Colours
// are #rrggbb; without an accent there is none.
type ChatHouse struct {
	Name   string    `json:"name,omitempty"`
	Accent string    `json:"accent,omitempty"`
	Paper  string    `json:"paper,omitempty"`
	Ink    string    `json:"ink,omitempty"`
	Head   string    `json:"head,omitempty"`
	Body   string    `json:"body,omitempty"`
	Rules  string    `json:"rules,omitempty"`
	Logo   *ChatFile `json:"logo,omitempty"`
	Deck   *ChatFile `json:"deck,omitempty"` // the PowerPoint file that slides are made with
}

// houseFonts are chat.HouseFonts, which the browser's program can't see.
var houseFonts = []string{"Georgia", "Garamond", "Cambria", "Times New Roman", "Calibri", "Arial", "Verdana", "Trebuchet MS", "Century Gothic", "Segoe UI"}

func (c *chatState) houseStyle(ctx context.Context, now ChatHouse) h.Node {
	set := now.Accent != ""
	if !set {
		now = ChatHouse{Accent: "#1f4fbf", Paper: "#ffffff", Ink: "#1d2327", Head: "Georgia", Body: "Calibri"}
	}
	name, rules := rx.New(now.Name), rx.New(now.Rules)
	accent, paper, ink := rx.New(now.Accent), rx.New(now.Paper), rx.New(now.Ink)
	head, body := rx.New(now.Head), rx.New(now.Body)
	same := func(a, b *ChatFile) bool { return a == b }
	logo, deck := rx.NewEqual(now.Logo, same), rx.NewEqual(now.Deck, same)
	color := func(label string, v *rx.Signal[string]) h.Node {
		return kit.ColorField(ctx, kit.ColorFieldOpts{Label: kit.Lit(label), Value: v, ShowHex: true})
	}
	fonts := []kit.Option{}
	for _, f := range houseFonts {
		fonts = append(fonts, kit.Option{Value: f, Label: kit.Lit(f)})
	}
	keep := func(v ChatHouse, said string) {
		do(c, ChatSaveHouse, v, func(struct{}) { c.say(said); c.reloadShelf() })
	}
	return h.Div(chatForm.Sheet(), h.Attr("data-ec", "house"),
		h.P(meta.Sheet(), h.T("The colours, typefaces, logo and rules for what Glimmer makes. Word files, PDFs, slides and small apps take them on by themselves, and Glimmer keeps to them in the rest. PDFs keep their own typeface.")),
		c.fields(ctx, field{"Whose style it is", "A name, such as your company's.", name, 0}),
		h.Div(chatGrid.Sheet(), color("Accent", accent), color("Background", paper), color("Text", ink)),
		h.Div(chatGrid.Sheet(),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Typeface of headings"), Value: head, Options: fonts}),
			kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("Typeface of text"), Value: body, Options: fonts})),
		h.Div(h.Key(logo.Get, func(ctx context.Context, f *ChatFile) h.Node {
			pick := h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", "image/*"), device.BindFiles(func(fs []device.File) {
				c.attach(fs[:min(len(fs), 1)], nil, func(v ChatFile) {
					if !v.Image {
						c.problem.Set("The logo has to be a picture.")
						return
					}
					logo.Set(&v)
				})
			})), cue("plus")(ctx), h.Span(h.T("Choose a logo")))
			if f == nil {
				return h.Div(pick)
			}
			return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(chatChip.Sheet(), c.fileChip(*f, func() []ChatFile { return []ChatFile{*f} })), c.small(ctx, "Take the logo off", func() { logo.Set(nil) }))
		})),
		h.Div(h.Key(deck.Get, func(ctx context.Context, f *ChatFile) h.Node {
			if f == nil {
				return h.Div(h.Label(chatPick.Sheet(), h.Input(ds.SrOnly, h.Attr("type", "file"), h.Attr("accept", ".pptx,.potx"), device.BindFiles(func(fs []device.File) {
					c.attach(fs[:min(len(fs), 1)], nil, func(v ChatFile) { deck.Set(&v) })
				})), cue("plus")(ctx), h.Span(h.T("Choose a PowerPoint template"))),
					h.P(meta.Sheet(), h.T("Slides in the house style are saved with its layouts, pictures and typefaces. A finished presentation does too: its own slides are left out.")))
			}
			return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.Span(chatChip.Sheet(), c.fileChip(*f, func() []ChatFile { return []ChatFile{*f} })), c.small(ctx, "Take the template off", func() { deck.Set(nil) }))
		})),
		c.fields(ctx, field{"Rules", "Tone, words to use or avoid, how a report is built, what goes on the first page.", rules, 3}),
		h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.save(ctx, "Save the house style", func() {
			keep(ChatHouse{Name: name.Peek(), Accent: accent.Peek(), Paper: paper.Peek(), Ink: ink.Peek(), Head: head.Peek(), Body: body.Peek(), Rules: rules.Peek(), Logo: logo.Peek(), Deck: deck.Peek()}, "The house style is saved.")
		}), h.WhenItem(set, c.small(ctx, "Stop using it", func() { keep(ChatHouse{}, "There is no house style now.") }))))
}
