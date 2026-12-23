package cards

import "testing"

func TestRead(t *testing.T) {
	for _, c := range []struct {
		tool, args, want string
	}{
		{"ask_reader", `{"questions":[{"ask":"Which?","options":["a","a"," b "]}]}`, `{"questions":[{"ask":"Which?","kind":"one","options":["a","b"]}]}`},
		{"ask_reader", `{"questions":[{"ask":"Which?","options":["a"]}]}`, ""},
		{"ask_reader", `{}`, ""},
		{"make_quiz", `{"title":"T","questions":[{"ask":"2+2","options":["3","Four"],"answer":"four","why":"w"}]}`, `{"title":"T","questions":[{"ask":"2+2","options":["3","Four"],"answer":"Four","why":"w"}]}`},
		{"make_quiz", `{"title":"T","questions":[{"ask":"2+2","options":["3","4"],"answer":"5"}]}`, ""},
		{"make_flashcards", `{"title":"T","cards":[{"front":"a","back":""}]}`, ""},
		{"show_recipe", `{"title":"Soup","serves":0,"ingredients":[{"name":"water"}],"steps":[{"text":"Boil"}]}`, `{"title":"Soup","serves":1,"ingredients":[{"name":"water"}],"steps":[{"text":"Boil"}]}`},
		{"nothing", `{}`, ""},
	} {
		got, err := Read(c.tool, []byte(c.args))
		if (err != nil) != (c.want == "") || err == nil && got != c.want {
			t.Errorf("%s %s: %s, %v", c.tool, c.args, got, err)
		}
	}
}
