package ui

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

func TestTint(t *testing.T) {
	for _, tt := range []struct{ lang, src, want string }{
		{"go", "// hi\nfunc Add(a int) string { return `x\ny` + \"é\\\"\" }", `<c>// hi</c> <k>func</k> <f>Add</f>(a int) string { <k>return</k> <s>` + "`x y`" + `</s> + <s>"é\""</s> }`},
		{"python", "def f(x): # say\n  return '''a\n'''", `<k>def</k> <f>f</f>(x): <c># say</c>   <k>return</k> <s>'''a '''</s>`},
		{"json", `{"a": [1.5, true, "b"]}`, `{<a>"a"</a>: [<n>1.5</n>, <n>true</n>, <s>"b"</s>]}`},
		{"sql", "SELECT a FROM t -- all", `<k>SELECT</k> a <k>FROM</k> t <c>-- all</c>`},
		{"react", "return <Box.Big a={1}>x</Box.Big>; a < b", `<k>return</k> <g><Box.Big</g> a={<n>1</n>}>x<g></Box.Big</g>>; a < b`},
		{"html", `<p class="a" hidden>1 &amp; 2</p><style>.a{color:#fff;top:0}</style><script>let a=1</script><!-- c -->`, `<g><p</g> <a>class</a>=<s>"a"</s> <a>hidden</a><g>></g>1 <n>&amp;</n> 2<g></p</g><g>></g><g><style</g><g>></g><g>.a</g>{<a>color</a>:<n>#fff</n>;<a>top</a>:<n>0</n>}<g></style</g><g>></g><g><script</g><g>></g><k>let</k> a=<n>1</n><g></script</g><g>></g><c><!-- c --></c>`},
		{"yaml", "max-size: 5 # five\nurl: a#b", `<a>max-size</a>: <n>5</n> <c># five</c> <a>url</a>: a#b`},
		{"markdown", "# T\nx\n```\n# no\n```\n", "<h># T </h>x <s>``` </s><s># no </s><s>``` </s>"},
		{"brainfuck", "<+>", "<+>"},
	} {
		got := tint(tt.lang, tt.src)
		plain := html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(got, ""))
		if plain != tt.src {
			t.Errorf("%s: the code changed: %q", tt.lang, plain)
		}
		short := regexp.MustCompile(`<span data-t="(.)">([^<]*)</span>`).ReplaceAllString(got, "\x01$1\x02$2\x01/$1\x02")
		short = strings.NewReplacer("\x01", "<", "\x02", ">", "\n", " ").Replace(html.UnescapeString(short))
		if short != tt.want {
			t.Errorf("%s:\n%s\nwant\n%s", tt.lang, short, tt.want)
		}
	}
	for _, lang := range []string{"go", "js", "tsx", "html", "css", "sh", "json", "yaml", "markdown", "c"} { // half-typed code
		for _, src := range []string{"\"", "'''", "/*", "<", "</", "<a b='", "<style", "<style>a{b:", "<script>`", "@", "#", "1.", "é<ü", "```", "&", "a\\", "<!--", "<!"} {
			if got := html.UnescapeString(regexp.MustCompile(`</?span[^>]*>`).ReplaceAllString(tint(lang, src), "")); got != src {
				t.Errorf("%s: %q became %q", lang, src, got)
			}
		}
	}
}
