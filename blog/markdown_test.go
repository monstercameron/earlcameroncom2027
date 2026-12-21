//go:build !js || !wasm

package blog

import (
	"strings"
	"testing"
)

func TestMarkdownIsSafe(t *testing.T) {
	r := Markdown("# Diseño\n\n<script>alert(1)</script>\n\n[x](javascript:alert(1)) <img src=x onerror=alert(1)>\n\n![pic](/blog/img/0123456789abcdef01234567.webp)\n\n## Diseño\n\n### Detalle\n\n[out](https://example.com)",
		map[string][2]int{"0123456789abcdef01234567.webp": {1600, 900}})
	for _, bad := range []string{"<script", "javascript:", "onerror=", "<img src=\"x\""} {
		if strings.Contains(r.HTML, bad) {
			t.Errorf("unsafe output %q in:\n%s", bad, r.HTML)
		}
	}
	for _, want := range []string{`<h2 id="diseno">Diseño</h2>`, `<h2 id="diseno-2">`, `<h3 id="detalle">`, `width="1600" height="900"`, `loading="lazy"`, `rel="noopener"`} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("missing %q in:\n%s", want, r.HTML)
		}
	}
	if len(r.Headings) != 3 || r.Headings[1].Level != 2 || r.Headings[1].ID != "diseno-2" || r.Headings[2].Level != 3 {
		t.Errorf("headings: %+v", r.Headings)
	}
}

func TestExcerpt(t *testing.T) {
	if got := Excerpt("# Title\n\nFirst **bold** paragraph here.\n\nSecond.", 200); got != "First bold paragraph here." {
		t.Errorf("got %q", got)
	}
	if got := Excerpt("one two three four five six", 12); got != "one two…" {
		t.Errorf("got %q", got)
	}
}

func TestHeadingTextHasNoEntities(t *testing.T) {
	r := Markdown("## What's next -- soon", nil)
	if len(r.Headings) != 1 || r.Headings[0].Text != "What’s next – soon" {
		t.Fatalf("headings: %+v", r.Headings)
	}
}

func TestMediaBlocks(t *testing.T) {
	a, b := "aaaaaaaaaaaaaaaaaaaaaaaa.webp", "bbbbbbbbbbbbbbbbbbbbbbbb.webp"
	sizes := map[string][2]int{a: {2400, 1600}}
	src := "Intro.\n\n" +
		"![A harbour](/blog/img/" + a + " \"Dawn\")\n\n" +
		"Middle with an inline ![icon](/blog/img/" + b + ") picture.\n\n" +
		"![Wide](/blog/img/" + a + " \"Wide caption\") {.banner}\n\n" +
		"![One](/blog/img/" + a + ")\n![Two](/blog/img/" + b + " \"Second\")\n\n" +
		"![Solo gallery](/blog/img/" + b + ") {.gallery}\n\n" +
		"End."
	r := Markdown(src, sizes)
	var kinds []string
	for _, bl := range r.Blocks {
		if bl.Media != nil {
			kinds = append(kinds, string(bl.Media.Kind))
		} else {
			kinds = append(kinds, "html")
		}
	}
	want := "html figure html banner gallery figure html"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("blocks %q, want %q", got, want)
	}
	fig := r.Blocks[1].Media.Pictures[0]
	if fig.Alt != "A harbour" || fig.Caption != "Dawn" || fig.Width != 2400 || fig.Height != 1600 {
		t.Fatalf("figure %+v", fig)
	}
	if g := r.Blocks[4].Media.Pictures; len(g) != 2 || g[1].Caption != "Second" || g[1].Width != 0 {
		t.Fatalf("gallery %+v", g)
	}
	if !strings.Contains(r.Blocks[2].HTML, `<img src="/blog/img/`+b) {
		t.Fatalf("inline picture lost: %s", r.Blocks[2].HTML)
	}
	// The feed gets every picture as a figure, and no markers leak into prose.
	if strings.Count(r.HTML, "<figure>") != 5 || !strings.Contains(r.HTML, "<figcaption>Wide caption</figcaption>") {
		t.Fatalf("feed html %s", r.HTML)
	}
	for _, bl := range r.Blocks {
		if strings.Contains(bl.HTML, "ec-media") {
			t.Fatalf("marker leaked: %s", bl.HTML)
		}
	}
}

func TestMediaMarkersCantBeForged(t *testing.T) {
	r := Markdown("<!--ec-media:0-->x<!--/ec-media-->\n\ntext", nil)
	for _, bl := range r.Blocks {
		if bl.Media != nil {
			t.Fatalf("forged block %+v", r.Blocks)
		}
	}
}

func TestExcerptSkipsPictures(t *testing.T) {
	if got := Excerpt("![A long description](/x.webp)\n\nThe real first line.", 80); got != "The real first line." {
		t.Fatalf("excerpt %q", got)
	}
}
