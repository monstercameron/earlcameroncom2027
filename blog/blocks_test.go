//go:build !js || !wasm

package blog

import (
	"math"
	"strings"
	"testing"
)

func TestHighlightCode(t *testing.T) {
	c := HighlightCode(`go {2} title="main.go"`, "// Package main.\nfunc main() {\n\tfmt.Println(\"hi\", 42)\n}\n")
	if c.Lang != "go" || c.Label != "Go" || c.Title != "main.go" || len(c.Marked) != 1 || c.Marked[0] != 2 {
		t.Fatalf("header %+v", c)
	}
	if len(c.Lines) != 4 {
		t.Fatalf("%d lines: %+v", len(c.Lines), c.Lines)
	}
	classes := map[string]string{}
	for _, l := range c.Lines {
		for _, tok := range l {
			classes[strings.TrimSpace(tok.Text)] = tok.Class
		}
	}
	for text, want := range map[string]string{"// Package main.": "c", "func": "k", "main": "f", `"hi"`: "s", "42": "n"} {
		if classes[text] != want {
			t.Errorf("%q: class %q, want %q (%v)", text, classes[text], want, classes)
		}
	}
	// The text survives exactly, for Copy.
	var b strings.Builder
	for i, l := range c.Lines {
		if i > 0 {
			b.WriteString("\n")
		}
		for _, tok := range l {
			b.WriteString(tok.Text)
		}
	}
	if b.String() != c.Text {
		t.Fatalf("tokens %q != text %q", b.String(), c.Text)
	}
	for _, lang := range []string{"python", "js", "ts", "rust", "java", "c", "cpp", "csharp", "ruby", "php", "swift", "kotlin", "sql", "bash", "html", "css", "json", "yaml", "toml", "dockerfile", "diff", "markdown"} {
		if HighlightCode(lang, "x").Label == "" {
			t.Errorf("%s: no lexer", lang)
		}
	}
	if p := HighlightCode("", "plain\ntext"); p.Label != "" || len(p.Lines) != 2 {
		t.Fatalf("plain %+v", p)
	}
}

func TestParseChart(t *testing.T) {
	c := ParseChart("type: bar\ntitle: Build\nstacked: yes\nunit: s\n\nProject, Go, Rust\nCLI, 1.2, 3.4\nServer, 2, \n")
	if c.Error != "" || c.Type != "bar" || !c.Stacked || c.Unit != "s" || len(c.Labels) != 2 || len(c.Series) != 2 {
		t.Fatalf("%+v", c)
	}
	if c.Series[1].Name != "Rust" || c.Series[1].Values[0] != 3.4 || !math.IsNaN(c.Series[1].Values[1]) {
		t.Fatalf("series %+v", c.Series)
	}
	// A pasted Markdown table, no blank line, tab-free.
	m := ParseChart("type: pie\n| Kind | Share |\n|---|---|\n| A | 60% |\n| B | 40% |")
	if m.Error != "" || len(m.Labels) != 2 || m.Series[0].Values[0] != 60 {
		t.Fatalf("markdown table %+v", m)
	}
	for src, want := range map[string]string{
		"type: bubble\n\na,b\nx,1":  "isn't a chart type",
		"colour: red\n\na,b\nx,1":   "isn't a chart setting",
		"type: line\n\na,b\nx,oops": "line 4: “oops” isn't a number",
		"type: line":                "add a table",
		"type: pie\n\na,b\nx,-1":    "negative",
	} {
		if got := ParseChart(src).Error; !strings.Contains(got, want) {
			t.Errorf("%q: error %q, want %q", src, got, want)
		}
	}
}

func TestParseVideo(t *testing.T) {
	for in, want := range map[string]Video{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1m30s": {Provider: "youtube", ID: "dQw4w9WgXcQ", Start: 90},
		"https://youtu.be/dQw4w9WgXcQ?t=42":                   {Provider: "youtube", ID: "dQw4w9WgXcQ", Start: 42},
		"https://youtube.com/shorts/dQw4w9WgXcQ":              {Provider: "youtube", ID: "dQw4w9WgXcQ", Vertical: true},
		"https://vimeo.com/76979871":                          {Provider: "vimeo", ID: "76979871"},
		"https://vimeo.com/76979871/abcdef1234":               {Provider: "vimeo", ID: "76979871", Hash: "abcdef1234"},
		"/blog/video/aaaaaaaaaaaaaaaaaaaaaaaa.mp4":            {Src: "/blog/video/aaaaaaaaaaaaaaaaaaaaaaaa.mp4"},
	} {
		got, ok := ParseVideo(in)
		if !ok || got.Provider != want.Provider || got.ID != want.ID || got.Start != want.Start || got.Vertical != want.Vertical || got.Hash != want.Hash {
			t.Errorf("%s: %+v %v", in, got, ok)
		}
		if want.Src != "" && got.Src != want.Src {
			t.Errorf("%s: src %q", in, got.Src)
		}
	}
	for _, bad := range []string{"https://www.youtube.com/watch?v=short", "https://example.com/x", "/blog/img/a.webp", "javascript:alert(1)//.mp4", "https://vimeo.com/channels/staff"} {
		if _, ok := ParseVideo(bad); ok {
			t.Errorf("%s accepted", bad)
		}
	}
	v, _ := ParseVideo("https://youtu.be/dQw4w9WgXcQ?t=5")
	if v.EmbedURL() != "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?autoplay=1&rel=0&playsinline=1&start=5" {
		t.Fatal(v.EmbedURL())
	}
}

func TestBlocksInMarkdown(t *testing.T) {
	src := "Intro.\n\n```go\nfunc f() {}\n```\n\n```chart\ntype: line\n\nx, y\na, 1\nb, 2\n```\n\n" +
		"![A demo](https://www.youtube.com/watch?v=dQw4w9WgXcQ \"Demo\")\n\nA link to ![a video](https://youtu.be/dQw4w9WgXcQ) inline.\n"
	r := Markdown(src, nil)
	var kinds []string
	for _, b := range r.Blocks {
		switch {
		case b.Code != nil:
			kinds = append(kinds, "code:"+b.Code.Lang)
		case b.Chart != nil:
			kinds = append(kinds, "chart:"+b.Chart.Type)
		case b.Media != nil:
			kinds = append(kinds, string(b.Media.Kind)+":"+b.Media.Video.Provider)
		default:
			kinds = append(kinds, "html")
		}
	}
	if got := strings.Join(kinds, " "); got != "html code:go chart:line video:youtube html" {
		t.Fatalf("blocks %s", got)
	}
	if !strings.Contains(r.HTML, `<pre><code class="language-go">func f() {}</code></pre>`) || !strings.Contains(r.HTML, "<table>") ||
		!strings.Contains(r.HTML, `<a href="https://www.youtube.com/watch?v=dQw4w9WgXcQ">A demo</a>`) {
		t.Fatalf("feed html %s", r.HTML)
	}
}

func TestFeedHTMLHasNoMarkers(t *testing.T) {
	r := Markdown("Text\n\n```go\nfunc main() {}\n```\n\n![A video](https://youtu.be/jNQXAC9IVRw)\n", nil)
	if strings.Contains(r.HTML, "ec-media") {
		t.Fatalf("feed HTML keeps the block markers:\n%s", r.HTML)
	}
	if !strings.Contains(r.HTML, `<code class="language-go">`) || !strings.Contains(r.HTML, "youtube.com/watch?v=jNQXAC9IVRw") {
		t.Fatalf("feed HTML lost the fallbacks:\n%s", r.HTML)
	}
	if len(r.Blocks) != 3 {
		t.Fatalf("got %d blocks, want 3", len(r.Blocks))
	}
}
