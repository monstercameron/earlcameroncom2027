package chat

import (
	"strings"
	"testing"
)

func TestCitedFiles(t *testing.T) {
	src := FileSources([]File{{ID: "a1", Name: "Annual Report, 2026.pdf"}, {ID: "b2", Name: "notes.txt"}, {ID: "c3", Name: "pasted text"}})
	src = append(src, Source{N: 1, URL: "https://example.com/", Title: "Example"})
	for _, c := range []struct{ in, want, not string }{
		{"Up 4% [Annual Report, 2026.pdf, page 3].", `href="/chat/file/a1#page=3" target="_blank" data-at="/chat/file/a1#page=3" data-file="Annual Report, 2026.pdf" data-mark="Annual Report, 2026.pdf, page 3">Annual Report, 2026.pdf, page 3</a>.`, "[Annual"},
		{"Up [annual report, 2026.pdf p. 12]", `/chat/file/a1#page=12"`, "["},
		{"Up [Annual Report, 2026.pdf, pages 3-5]", `/chat/file/a1#page=3" target="_blank" data-at="/chat/file/a1#page=3" data-file="Annual Report, 2026.pdf" data-mark="Annual Report, 2026.pdf, pages 3-5">Annual Report, 2026.pdf, pages 3–5</a>`, "["},
		{"Up [Annual Report, 2026.pdf, pages 3 and 5]", `data-mark="">page 5</a>`, "["},
		{"Up [Annual Report, 2026.pdf, slides 2, 4]", `, slide 2</a> <a`, "["},
		{"It [notes.txt] is", `href="/chat/file/b2"`, "["},
		{"It [`notes.txt`] is", `href="/chat/file/b2"`, "["},
		{"Both [notes.txt; Annual Report, 2026.pdf, page 2] say", `href="/chat/file/a1#page=2"`, "["},
		{"No [other.pdf, page 2] here", "[other.pdf, page 2]", "data-file"},
		{"Not [notes.txt](https://x.y)", `href="https://x.y"`, "data-file"},
		{"Web [1] too", `data-n="1"`, "data-file"},
		{"- [ ] notes.txt", "checkbox", "data-file"},
		{"`[notes.txt]`", "<code>[notes.txt]</code>", "data-file"},
	} {
		got := HTML(c.in, src)
		if !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%q:\n%s\nwant %q, not %q", c.in, got, c.want, c.not)
		}
	}
	if id, page := CiteFile("/chat/file/a1#page=3"); id != "a1" || page != 3 {
		t.Error(id, page)
	}
	if !CitesFiles("x [a.pdf, page 2]") || CitesFiles("x [1] and [ ] or arr[i]") {
		t.Error("CitesFiles")
	}
}

func TestPlaceIn(t *testing.T) {
	pdf := File{Name: "r.pdf", Text: "--- Page 1 ---\nThe harbour opened in 1911. It\nwas small.\n\n--- Page 2 ---\nIn 2026 the harbour took 412 ships\nand earned 3 million pounds. Seals are common on the outer wall."}
	for _, c := range []struct {
		page int
		said string
		want Place
	}{
		{2, "The harbour took 412 ships last year", Place{2, "In 2026 the harbour took 412 ships and earned 3 million pounds."}},
		{0, "The harbour opened in 1911", Place{1, "The harbour opened in 1911."}},
		{1, "Something else entirely", Place{Page: 1}},
		{0, "Something else entirely", Place{}},
	} {
		if got := PlaceIn(pdf, c.page, c.said); got != c.want {
			t.Errorf("%d %q: %+v", c.page, c.said, got)
		}
	}
	if got := PlaceIn(File{Text: "Buy milk and bread today\nThe boiler is serviced in March 2027"}, 0, "Your boiler gets its service in March 2027"); got.Text != "The boiler is serviced in March 2027" {
		t.Errorf("%+v", got)
	}
}
