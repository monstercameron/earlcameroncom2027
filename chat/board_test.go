package chat

import (
	"strings"
	"testing"
)

func overlap(a, b BoardItem) bool {
	return *a.X < *b.X+b.W && *b.X < *a.X+a.W && *a.Y < *b.Y+b.H && *b.Y < *a.Y+a.H
}

func TestBoard(t *testing.T) {
	src := `{"id":"a1","type":"area","text":"Ideas"}
{"id":"a2","type":"area","text":"Risks","color":"pink"}
` + "[\n" + `{"id":"n1","type":"note","text":"Ask the crew","in":"a1"},
{"id":"n2","type":"note","text":"Rain","in":"a2"}
{"id":"n3","type":"note","text":"Paint","in":"a1"}
{"id":"n4","type":"note","text":"Oil","in":"a1"}
{"id":"s1","type":"box","text":"Start"}
{"id":"s2","type":"diamond","text":"Dry?","x":900.4,"y":-20}
{"id":"s3","type":"ellipse","text":"Sail"}
{"id":"l1","type":"arrow","from":"s1","to":"s3","text":"then"}
{"id":"p1","type":"pen","points":[[1.2,2],[3,4]]}
`
	l, err := Board(src)
	if err != nil || len(l) != 11 {
		t.Fatal(len(l), err)
	}
	by := map[string]BoardItem{}
	for _, it := range l {
		by[it.ID] = it
		if it.solid() && (!it.placed() || it.W == 0 || it.H == 0) {
			t.Errorf("no place: %+v", it)
		}
	}
	if *by["s2"].X != 900 || *by["s2"].Y != -20 {
		t.Error("moved what had a place")
	}
	for i, a := range l {
		for _, b := range l[i+1:] {
			if !a.solid() || !b.solid() || !overlap(a, b) {
				continue
			}
			if a.Type != "area" || b.In != a.ID {
				t.Errorf("%s lies on %s", a.ID, b.ID)
			}
		}
		if a.In != "" {
			o := by[a.In]
			if *a.X < *o.X || *a.Y < *o.Y || *a.X+a.W > *o.X+o.W || *a.Y+a.H > *o.Y+o.H {
				t.Errorf("%s sticks out of %s", a.ID, o.ID)
			}
		}
	}
	if *by["s3"].X <= *by["s1"].X {
		t.Error("an arrow goes to the right")
	}
	text := BoardText(l)
	if again, err := Board(text); err != nil || BoardText(again) != text {
		t.Error("it doesn't stay as it is", err)
	}
	// More notes make an area grow.
	more := text + strings.Repeat(`{"id":"X","type":"note","in":"a1"}`+"\n", 1)
	for i := range 12 {
		more += `{"id":"m` + itoa(i) + `","type":"note","in":"a1"}` + "\n"
	}
	l, _ = Board(more)
	for i, a := range l {
		for _, b := range l[i+1:] {
			if a.Type == "note" && b.Type == "note" && overlap(a, b) {
				t.Errorf("%s lies on %s", a.ID, b.ID)
			}
		}
	}
	for bad, want := range map[string]string{
		`{"id":"a","type":"note"`:                                     "line 1: it isn't one JSON object",
		`{"id":"a","type":"star"}`:                                    `the type "star"`,
		`{"type":"note"}`:                                             "needs an id",
		"\n" + `{"id":"a","type":"arrow","from":"b"}`:                 "line 2: an arrow needs",
		`{"id":"a","type":"arrow","from":"b","to":"c"}`:               "isn't there",
		`{"id":"a","type":"note"}` + "\n" + `{"id":"a","type":"box"}`: "used twice",
	} {
		if _, err := Board(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestEditBoard(t *testing.T) {
	x := 10
	src := settled("board", `{"id":"a","type":"note","text":"<one> & two"}
{"id":"b","type":"note"}
{"id":"l","type":"arrow","from":"a","to":"b"}`)
	if !strings.Contains(src, "<one> & two") {
		t.Fatal(src)
	}
	got, err := EditBoard(src, BoardEdit{Items: []BoardItem{{ID: "a", Type: "note", Text: "new", X: &x, Y: &x, W: 50, H: 50}, {ID: "c", Type: "box", X: &x, Y: &x}}})
	if err != nil || !strings.HasPrefix(got, `{"id":"a","type":"note","text":"new","x":10,"y":10,"w":50,"h":50}`) || !strings.Contains(got, `"id":"c"`) {
		t.Fatal(got, err)
	}
	got, err = EditBoard(got, BoardEdit{Do: "all", All: []BoardEdit{{Gone: []string{"b"}}, {Gone: []string{"c"}}}})
	if err != nil || strings.Count(got, "\n") != 1 {
		t.Fatal(got, err) // the arrow goes with the note
	}
	if back, _ := EditBoard(got, BoardEdit{Do: "restore", Text: src}); back != src {
		t.Fatal(back)
	}
	for _, e := range []BoardEdit{{Do: "dance"}, {Items: []BoardItem{{ID: "z", Type: "star"}}}, {Items: []BoardItem{{ID: "z", Type: "pen", Points: [][2]int{{1, 1}}}}}} {
		if _, err := EditBoard(src, e); err == nil {
			t.Errorf("%+v", e)
		}
	}
	if _, err := EditBoard("nonsense", BoardEdit{Gone: []string{"a"}}); err == nil {
		t.Error("it would lose the text")
	}
}
