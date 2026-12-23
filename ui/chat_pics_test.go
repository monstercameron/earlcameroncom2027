//go:build !js

package ui

import (
	"testing"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// The client reads pictures back out of the HTML the server renders.
func TestOnlyPictures(t *testing.T) {
	for in, want := range map[string]int{
		"![a](/chat/file/1)": 1,
		"![a](/chat/file/1)\n![b](/chat/file/2) ![](/chat/file/3)": 3,
		"![a](/chat/file/1) and ![b](/chat/file/2)":                0,
		"Look: ![a](/chat/file/1)":                                 0,
		"[![a](/chat/file/1)](https://go.dev)":                     0,
		"![a](https://evil.example/1.png)":                         0,
		"- ![a](/chat/file/1)":                                     0,
		"Words.":                                                   0,
	} {
		if got := onlyPictures(chat.Blocks(in, nil)[0]); len(got) != want {
			t.Errorf("%q: %d pictures, want %d", in, len(got), want)
		}
	}
	got := onlyPictures(chat.Blocks(`![Tom & "Jo"](/chat/file/1)`, nil)[0])
	if got[0].Src != "/chat/file/1" || got[0].Alt.Resolve(t.Context()) != `Tom & "Jo"` {
		t.Errorf("%+v", got[0])
	}
}
