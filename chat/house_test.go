//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestHouse(t *testing.T) {
	c := newChat(t)
	ctx := context.Background()
	t.Cleanup(func() { house.Store(nil) })
	if _, ok := HouseStyle(); ok || strings.Contains(themeNames(), "house") || kitNow() != appKit {
		t.Fatal("a house style before there is one")
	}
	logo := must(c.Attach(ctx, "mark.png", picFile(t, true)))
	for _, bad := range []House{{Accent: "red", Paper: "FFFFFF", Ink: "000000"}, {Accent: "FFD84D", Paper: "FFFFFF", Ink: "CCCCCC"}, {Accent: "FFD84D", Paper: "FFFFFF", Ink: "111111", Logo: "nothere"}} {
		if c.SetHouse(ctx, bad) == nil {
			t.Error("accepted", bad)
		}
	}
	if err := c.SetHouse(ctx, House{Name: "Pier  7", Accent: "#ffd84d", Paper: "#FFFFFF", Ink: "#111111", Head: "Cambria", Body: "Wingdings", Rules: "Say boat, not vessel.", Logo: logo.ID}); err != nil {
		t.Fatal(err)
	}
	v, ok := HouseStyle()
	if !ok || v.Name != "Pier 7" || v.Accent != "FFD84D" || v.Body != "Georgia" || len(v.Mark) == 0 {
		t.Fatal(v)
	}
	th := themeOf("house")
	if th.Fill != "FFD84D" || th.OnAccent != "111111" || contrast(th.Accent, "FFFFFF") < 4.5 || contrast(th.Soft, "FFFFFF") < 4.5 {
		t.Error(th)
	}
	if !strings.Contains(themeNames(), "house") {
		t.Error(themeNames())
	}
	// It stays through a restart, and its logo through the tidying.
	if err := c.Store.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	house.Store(nil)
	c.loadHouse(ctx)
	if _, ok := HouseStyle(); !ok {
		t.Fatal("not read again")
	}
	c.Store.now = func() time.Time { return time.Now().Add(400 * 24 * time.Hour) }
	_ = c.Store.Tidy(ctx)
	if _, err := c.Store.File(ctx, logo.ID); err != nil {
		t.Error("the logo is gone:", err)
	}
	doc := parts(t, Docx("Catch", "# Fish\n\nText", nil))
	if !strings.Contains(doc["word/styles.xml"], `w:ascii="Cambria"`) || !strings.Contains(doc["word/document.xml"], "headerReference") || !strings.Contains(doc["word/_rels/header1.xml.rels"], "media/logo.png") || doc["word/media/logo.png"] == "" || !strings.Contains(doc["[Content_Types].xml"], "header1.xml") {
		t.Error(doc["word/styles.xml"][:600], doc["word/document.xml"])
	}
	deck := parts(t, PPTX("Catch", "@@ theme house\n# Fish\n---\n@@ layout section\n# Two", nil))
	if deck["ppt/media/logo.png"] == "" || !strings.Contains(deck["ppt/slides/_rels/slide1.xml.rels"], "logo.png") || strings.Contains(deck["ppt/slides/_rels/slide2.xml.rels"], "logo.png") || !strings.Contains(deck["ppt/slides/slide2.xml"], `"FFD84D"`) {
		t.Error(deck["ppt/slides/slide1.xml"], deck["ppt/slides/slide2.xml"])
	}
	for _, f := range []func(string, string, Pics) ([]byte, error){PDF, DeckPDF} {
		b, err := f("Catch", "@@ theme house\n# Fish\n\nText", nil)
		if err != nil || !bytes.Contains(b, []byte("/Subtype /Image")) {
			t.Error("no logo in the PDF", err)
		}
	}
	if !strings.Contains(Runnable("html", appTag), "--on-accent:light-dark(") {
		t.Error("an app without the colours")
	}
	ts := &toolSet{c: c, conv: must(c.Store.SaveConv(ctx, Conv{Title: "x"})), prefs: &Prefs{}}
	ts.fresh()
	if got, err := ts.named("html", `<img src="chatfile:logo">`); err != nil || got != `<img src="`+FilePrefix+logo.ID+`">` {
		t.Error(got, err)
	}
	if _, err := ts.named("html", `<img src="chatfile:logo.png">`); err == nil {
		t.Error("another file's name was taken for the logo")
	}
	if s := v.told(); !strings.Contains(s, "Say boat") || !strings.Contains(s, "@@ theme house") {
		t.Error(s)
	}
	if err := c.SetHouse(ctx, House{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := HouseStyle(); ok {
		t.Error("still there")
	}
	if name, _ := Deck("@@ theme house\n# A"); name != "house" || themeOf(name).Name != "plain" {
		t.Error("a deck forgets its theme when there is no house style", name)
	}
}
