//go:build !js

package glyph

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

func TestCatalogue(t *testing.T) {
	if len(All()) != len(registry) {
		t.Fatalf("All lists %d of %d glyphs; a glyph has an unknown category", len(All()), len(registry))
	}
	for _, c := range Categories {
		if len(In(c)) == 0 {
			t.Errorf("category %s is empty", c)
		}
	}
	for _, n := range Names() {
		info, _ := Describe(n)
		if info.Special == "" {
			t.Errorf("%s has no special animation described", n)
		}
		if !strings.Contains(fmtRules(), `svg[data-glyph="`+string(n)+`"]`) {
			t.Errorf("%s has no special CSS", n)
		}
	}
}

func fmtRules() string {
	var b strings.Builder
	b.WriteString(css.RenderGlobalCSS(Globals()))
	return b.String()
}

func TestRender(t *testing.T) {
	out := app.RenderNodeSSR(context.Background(), Glyph(context.Background(), Opts{Name: "trash", Label: kit.Lit("Delete"), Anim: AnimSpecial, Trigger: OnHover}), css.NewSink(), nil, nil)
	for _, want := range []string{`data-glyph="trash"`, `role="img"`, `aria-label="Delete"`, `data-anim="special"`, `data-trigger="hover"`, `data-p="lid"`, `pathLength="1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %s in %s", want, out)
		}
	}
}
