package chat

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEditPage(t *testing.T) {
	const page = `<!doctype html><html><body class="a">
<h1 id="top" style='font: 12px "A;b"; color: red'>Old &amp; <em>worn</em> title</h1>
<ul><li>One<li>Two <b>bold</b></ul>
<p>Para<div><img src="x.png"><a href="/a">Go</a></div>
<script>const s = "<p>Made here</p>"; document.body.append("Twice", "Twice")</script></body></html>`
	at := func(tag string) int {
		for i, g := range pageTags(page) {
			if strings.HasPrefix(page[g.from:], tag) {
				return i
			}
		}
		t.Fatal(tag)
		return 0
	}
	for _, c := range []struct {
		name       string
		in         TouchEdit
		want, fail string
	}{
		{"a style with quotes in it", TouchEdit{Do: "style", At: at("<h1"), Tag: "h1", Style: map[string]string{"padding": "12px"}}, `style="font: 12px &#34;A;b&#34;; color: red; padding: 12px"`, ""},
		{"another tag", TouchEdit{Do: "remove", At: at("<h1"), Tag: "p"}, "", "changed meanwhile"},
		{"a picture", TouchEdit{Do: "picture", At: at("<img"), Text: "0123456789abcdef"}, `<img src="/chat/file/0123456789abcdef">`, ""},
		{"no picture", TouchEdit{Do: "picture", At: at("<img"), Text: "x"}, "", "isn't a picture"},
		{"not on a picture", TouchEdit{Do: "picture", At: at("<h1"), Text: "0123456789abcdef"}, "", "isn't a picture"},
		{"all, but for the bad one", TouchEdit{Do: "all", All: []json.RawMessage{json.RawMessage(`{"Do":"text","At":9999,"Old":"x y"}`), json.RawMessage(`{"Do":"text","At":-1,"Old":"Made here","Text":"Done"}`)}}, `"<p>Done</p>"`, ""},
		{"text", TouchEdit{Do: "text", At: at("<h1"), Old: "Old & ", Text: "New < & "}, `color: red'>New &lt; &amp; <em>`, ""},
		{"second text", TouchEdit{Do: "text", At: at("<h1"), Nth: 1, Old: " title", Text: "name"}, `</em> name</h1>`, ""},
		{"loose li", TouchEdit{Do: "text", At: at("<li>Two"), Old: "Two ", Text: "2"}, `<li>One<li>2 <b>bold</b></ul>`, ""},
		{"moved", TouchEdit{Do: "text", At: at("<li>Two"), Old: "Three", Text: "x"}, "", "ask Glimmer"},
		{"made", TouchEdit{Do: "text", At: -1, Old: "Made here", Text: "Done there"}, `"<p>Done there</p>"`, ""},
		{"made, by a tag that has a number", TouchEdit{Do: "text", At: at("<body"), Old: "Made here", Text: "Done"}, `"<p>Done</p>"`, ""},
		{"made twice", TouchEdit{Do: "text", At: -1, Old: "Twice", Text: "Once"}, "", "ask Glimmer"},
		{"made with a quote", TouchEdit{Do: "text", At: -1, Old: "Made here", Text: `a "b"`}, "", "ask Glimmer"},
		{"style", TouchEdit{Do: "style", At: at("<h1"), Style: map[string]string{"color": "#00ff00", "font-size": "20px"}}, `<h1 id="top" style="font: 12px &#34;A;b&#34;; color: #00ff00; font-size: 20px">`, ""},
		{"no style yet", TouchEdit{Do: "style", At: at("<img"), Style: map[string]string{"text-align": "center"}}, `<img src="x.png" style="text-align: center">`, ""},
		{"style away", TouchEdit{Do: "style", At: at("<h1"), Style: map[string]string{"color": ""}}, `style="font: 12px &#34;A;b&#34;">`, ""},
		{"bad style", TouchEdit{Do: "style", At: at("<h1"), Style: map[string]string{"color": "url(x)"}}, "", "isn't something"},
		{"style of what is made", TouchEdit{Do: "style", At: -1, Style: map[string]string{"color": "red"}}, "", "ask Glimmer"},
		{"link", TouchEdit{Do: "link", At: at("<a"), Text: "https://go.dev/?a=1&b=2"}, `<a href="https://go.dev/?a=1&amp;b=2">Go</a>`, ""},
		{"bad link", TouchEdit{Do: "link", At: at("<a"), Text: "javascript:alert(1)"}, "", "address"},
		{"remove", TouchEdit{Do: "remove", At: at("<li>One")}, `<ul><li>Two <b>`, ""},
		{"remove the last", TouchEdit{Do: "remove", At: at("<li>Two")}, `<ul><li>One</ul>`, ""},
		{"remove a loose p", TouchEdit{Do: "remove", At: at("<p>Para")}, "</ul>\n<div><img", ""},
		{"copy", TouchEdit{Do: "copy", At: at("<h1")}, "</h1>\n<h1 style=", ""},
		{"the whole", TouchEdit{Do: "remove", At: at("<body")}, "", "whole page"},
		{"gone", TouchEdit{Do: "remove", At: 99}, "", "opened again"},
		{"restore", TouchEdit{Do: "restore", Text: "<p>x"}, "<p>x", ""},
		{"many", TouchEdit{Do: "all", All: []json.RawMessage{json.RawMessage(`{"Do":"text","At":-1,"Old":"Made here","Text":"A1"}`), json.RawMessage(`{"Do":"text","At":-1,"Old":"A1","Text":"B2"}`)}}, "<p>B2</p>", ""},
	} {
		got, err := EditPage("html", page, c.in)
		if c.fail != "" {
			if err == nil || !strings.Contains(err.Error(), c.fail) {
				t.Errorf("%s: %v, want %q", c.name, err, c.fail)
			}
			continue
		}
		if err != nil || !strings.Contains(got, c.want) {
			t.Errorf("%s: %v\n%s\nwant %s", c.name, err, got, c.want)
		}
	}
	m := Marked(page)
	for _, want := range []string{`<h1 data-touch-at="2" id="top"`, `<body data-touch-at="1" class="a">`, `"<p>Made here</p>"`, `<!doctype html><html><body`} {
		if !strings.Contains(m, want) {
			t.Errorf("marked: no %s in\n%s", want, m)
		}
	}
	react := "export default function App() { const [n] = React.useState('Hello'); return <main><h1>It is late</h1>{n}</main> }"
	if got, err := EditPage("react", react, TouchEdit{Do: "text", At: -1, Old: "It is late", Text: "It's early"}); err != nil || !strings.Contains(got, "<h1>It's early</h1>") {
		t.Error(got, err)
	}
	if got, err := EditPage("react", react, TouchEdit{Do: "text", At: -1, Old: "Hello", Text: "Bye"}); err != nil || !strings.Contains(got, "'Bye'") {
		t.Error(got, err)
	}
	if _, err := EditPage("react", react, TouchEdit{Do: "text", At: -1, Old: "Hello", Text: "It's"}); err == nil {
		t.Error("a quote in a string went through")
	}
	svg := `<svg viewBox="0 0 9 9"><text x="1">Hi</text><rect width="3"/></svg>`
	if got, _ := EditPage("svg", svg, TouchEdit{Do: "style", At: 2, Style: map[string]string{"fill": "#123456"}}); !strings.Contains(got, `<rect width="3" style="fill: #123456"/>`) {
		t.Error(got)
	}
}
