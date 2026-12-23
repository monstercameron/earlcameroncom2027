//go:build !js || !wasm

package chat

import (
	"os"
	"strings"
	"testing"
)

func TestApp(t *testing.T) {
	for in, want := range map[string]string{
		`<p>Hi</p>`: "<title>A &amp; B</title>" + appTag,
		`<!doctype html><html lang="fr"><head><title>x</title></head><body></body></html>`: `<head>` + appTag + `<title>x`,
		`<html><body>x</body></html>`:                    `<html><head>` + appTag + `</head><body>`,
		`<html><head>` + appTag + `</head><body></body>`: `<html><head>` + appTag + `</head><body>`,
	} {
		got := AppPage("A & B", "nonsense!", in)
		if !strings.Contains(got, want) || strings.Count(got, appTag) != 1 || !IsApp("html", got) {
			t.Errorf("%s: %s", in, got)
		}
		if r := Runnable("html", got); !strings.Contains(r, "data-value") || strings.Contains(r, `src="glimmer-app`) || !strings.Contains(r, "@font-face") {
			t.Errorf("the kit isn't in %.200s", r)
		}
	}
	if !strings.Contains(AppPage("T", "es", "<p>"), `<html lang="es">`) {
		t.Error("lang")
	}
	for in, want := range map[string]string{
		`<input name="a"><output data-value="a * 2"></output>`:         "",
		`<input name="a"><output data-value="a * ">`:                   "isn't an expression",
		`<input name="a"><p data-show="a >">`:                          "data-show",
		`<input id="a"><output data-value="a * 2"></output>`:           "give each input a name",
		`<script>app.change(v => { x( })</script>`:                     "a script has a mistake",
		`<script>app.change(v => v.a)</script><output data-value=1>`:   "",
		`<script type="application/json" id="database">{}</script>x`:   "",
		`<input name="a"><output data-value='format(a, "money:EUR")'>`: "",
	} {
		if got := checkCanvas(t.Context(), "html", AppPage("x", "", in)); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q", in, got)
		}
	}
	// The kit itself is sound once its comments are gone.
	if err := parses(kitComment.ReplaceAllString(appJS, "")); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile("kit/app.js"); len(b) > 30_000 {
		t.Error("the kit is too large to put in every page")
	}
}

// The model reads the notes on a document with their codes, and settles them.
func TestSettleNotes(t *testing.T) {
	c, ctx := newChat(t), t.Context()
	cv, _ := c.Store.SaveConv(ctx, Conv{Title: "x"})
	a, _, err := c.Store.PutCanvas(ctx, Canvas{ConvID: cv.ID, Slug: "plan", Kind: "markdown", Title: "Plan"}, "One two", "")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := c.Store.AddComment(ctx, a.ID, Comment{By: "owner", Quote: "two", Text: "make it three"})
	ts := &toolSet{c: c, conv: cv}
	run := func(args string) string { return ts.do1(ctx, Call{Name: "comment_document", Args: args}).Result }
	if got := run(`{"name":"plan"}`); !strings.Contains(got, "["+id+"]") {
		t.Fatal(got)
	}
	if got := run(`{"name":"plan","done":["` + id + `","nope"]}`); !strings.Contains(got, "Marked as done: make it three") || !strings.Contains(got, "no note with the code nope") {
		t.Fatal(got)
	}
	if got := run(`{"name":"plan"}`); !strings.Contains(got, "no open notes") {
		t.Fatal(got)
	}
}
