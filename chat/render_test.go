package chat

import (
	"strings"
	"testing"
)

func TestBlocks(t *testing.T) {
	src := []Source{{N: 1, URL: "https://www.example.com/a?b=1&c=2", Title: `A "page"`}}
	for _, c := range []struct{ in, want, not string }{
		{"It costs $5 to $10 today.", "$5 to $10", "<math"},
		{"Euler: $e^{i\\pi} + 1 = 0$.", "<math", "$"},
		{"So \\(x^2\\) and\n\n$$\n\\frac{a}{b}\n$$\n\nend", "<mfrac", "$$"},
		{"\\[ \\int_0^1 x\\,dx \\]", "<math", `\[`},
		{"Broken $\\frac{a}{$ here", "Broken", ""},
		{"True [1], not [2] or [1](https://x.y).", `data-md="cite" href="https://www.example.com/a?b=1&amp;c=2"`, `>[1]<`},
		{"<script>alert(1)</script>", "&lt;script&gt;", "<script"},
		{"hi <img src=x onerror=alert(1)> there", "&lt;img", "<img"},
		{"[x](javascript:alert(1))", `href="#"`, "javascript"},
		{"![secret](https://evil.example/?q=private)", "<a ", "<img"},
		{"![chart](/chat/file/abc)", `<img src="/chat/file/abc"`, ""},
		{"![a \"b\"](/chat/file/abc)", `<a data-md="pic" data-src="/chat/file/abc" data-alt="a &#34;b&#34;" href="/chat/file/abc"`, ""},
		{"[![chart](/chat/file/abc)](https://go.dev)", `<img src="/chat/file/abc"`, `data-md="pic"`},
		{"| a | b |\n|---|---|\n| 1 | 2 |", `<div data-md="table"`, ""},
		{"- [x] done\n- [ ] not", `checked=""`, ""},
		{"```go\nfunc main() {}\n```", `<span data-t="k">func</span>`, ""},
		{"```python\nprint('unfinished", `data-do="code-copy"`, ""},
		{"one\ntwo", "one<br />", ""},
		{"~~old~~ https://go.dev", "<del>old</del>", ""},
	} {
		got := HTML(c.in, src)
		if !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%q:\n%s\nwant %q, not %q", c.in, got, c.want, c.not)
		}
	}
	if n := len(Blocks("one\n\ntwo\n\n- a\n- b", nil)); n != 3 {
		t.Errorf("%d blocks", n)
	}
}

func BenchmarkBlocks(b *testing.B) {
	s := strings.Repeat("Some **bold** text with `code` and a [link](https://go.dev).\n\n```go\nfunc f(x int) int { return x * 2 }\n```\n\n", 40)
	for b.Loop() {
		Blocks(s, nil)
	}
}
