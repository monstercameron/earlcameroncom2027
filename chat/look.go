//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// drawWait is how long a browser has to draw a page for the model.
var drawWait = 30 * time.Second

var eyesWait = 150 * time.Millisecond

// lookAt shows the model a page that it wrote. The owner's browser draws it,
// so the chat has to be open somewhere.
func (t *toolSet) lookAt(ctx context.Context, call *Call, name string, phone bool, pages []any) error {
	a, err := t.canvas(ctx, name)
	if err != nil {
		return err
	}
	if a.Kind == "slides" || a.Kind == "markdown" {
		return t.leaf(ctx, call, a, pages)
	}
	if !slices.Contains([]string{"html", "react", "svg", "diagram", "sheet", "board"}, a.Kind) {
		return errors.New("only pages, drawings, diagrams, sheets, whiteboards, documents and slides can be looked at")
	}
	seen := false
	for range 20 { // a page that has just sent the message may still be connecting
		t.run.mu.Lock()
		seen = t.run.eyes > 0
		t.run.mu.Unlock()
		if seen || ctx.Err() != nil {
			break
		}
		time.Sleep(eyesWait)
	}
	if !seen {
		return errors.New("nobody has the chat open, so there is no browser to draw it; go by its source")
	}
	call.Label = "Looked at “" + a.Title + "”"
	if phone {
		call.Label += " on a phone"
	}
	id, err := t.wait(ctx, *call, "running", cards.Look{Doc: a.ID, Title: a.Title, Phone: phone}, drawWait)
	if err != nil {
		return errors.New("the page couldn't be drawn in time; go by its source")
	}
	f, err := t.c.Store.File(ctx, id)
	if err != nil || !f.Image {
		return errors.New("the page couldn't be drawn; go by its source")
	}
	call.Files, t.files = append(call.Files, f.ID), append(t.files, f)
	t.pics = append(t.pics, t.c.picture(ctx, f.ID)...)
	call.Result = fmt.Sprintf("Here is version %d as a browser draws it%s, shown to you and to the reader. Look for text that is cut off, overlaps or is hard to read, and for things that are missing; fix what is wrong.", a.Versions, map[bool]string{true: " on a phone", false: ""}[phone])
	return nil
}

// leaf shows the model pages of a document or slides that it wrote, as they
// are when they are printed. That needs no browser.
func (t *toolSet) leaf(ctx context.Context, call *Call, a Canvas, pages []any) error {
	text, _, err := t.c.Store.CanvasContent(ctx, a.ID, 0)
	if err != nil {
		return err
	}
	render, one := PDF, "page"
	if a.Kind == "slides" {
		render, one = DeckPDF, "slide"
	}
	data, err := render(a.Title, text, func(id string) []byte { return t.c.Pic(ctx, id) })
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		pages = []any{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}
	}
	var saw []string
	for _, v := range pages[:min(len(pages), 6)] {
		n, _ := v.(float64)
		j, err := PDFPage(data, int(n)-1, 96)
		if err != nil {
			continue
		}
		saw = append(saw, fmt.Sprint(int(n)))
		t.pics = append(t.pics, imagePart("data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(j)))
	}
	if len(saw) == 0 {
		return errors.New("there is no such " + one)
	}
	if len(saw) > 1 {
		one += "s"
	}
	list := one + " " + strings.Join(saw, ", ")
	call.Label = "Looked at " + list + " of “" + a.Title + "”"
	call.Result = fmt.Sprintf("Here is version %d, %s, in this order, as printed. Look for text that is cut off, overlaps or runs on to another page, and for pictures that are missing; fix what is wrong.", a.Versions, list)
	return nil
}
