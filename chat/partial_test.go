package chat

import (
	"encoding/json"
	"testing"
	"unicode/utf8"
)

func TestPartial(t *testing.T) {
	want := map[string]string{"name": "a-b", "title": `Say "hi" 😀`, "content": "line one\n\tñ </b> \\ end 😀"}
	raw, _ := json.Marshal(map[string]any{"a": []any{1, "x,}", map[string]int{"y": 2}}, "append": true, "name": want["name"], "title": want["title"], "content": want["content"]})
	got := Partial(string(raw))
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q", k, got[k])
		}
	}
	for i := range raw { // any beginning of it reads as a beginning of each value
		for k, v := range Partial(string(raw[:i])) {
			if !utf8.ValidString(v) || len(v) > len(want[k]) || want[k][:len(v)] != v {
				t.Fatalf("cut at %d: %s = %q", i, k, v)
			}
		}
	}
	for _, bad := range []string{"", "[]", `{"a"`, `{"a":`, `{"a":1`, `{x`, `{"a":"\u12`} {
		Partial(bad)
	}
}
