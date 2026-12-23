//go:build !js

package ui

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

func TestFolder(t *testing.T) {
	b := storeZip([]packed{{"día/uno.txt", []byte("one")}, {"empty", nil}, {"b.bin", bytes.Repeat([]byte{7}, 70000)}})
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 3 {
		t.Fatal(err)
	}
	for i, want := range []int{3, 0, 70000} {
		r, err := z.File[i].Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r) // checks the sum too
		if err != nil || len(got) != want {
			t.Fatal(z.File[i].Name, len(got), err)
		}
	}
	if z.File[0].Name != "día/uno.txt" || z.File[0].NonUTF8 {
		t.Fatal(z.File[0].Name)
	}

	l := []folderItem{{path: "a/b/c.go", size: 5}, {path: ".git/config", size: 5}, {path: "x/node_modules/y.js", size: 5}, {path: "big.iso", size: folderFile + 1}, {path: "z.md", size: 9}}
	for i := range 5 {
		l = append(l, folderItem{path: fmt.Sprintf("d/%d.bin", i), size: 15 << 20})
	}
	keep, left := folderKeeps(l)
	names := ""
	for _, f := range keep {
		names += f.path + " "
	}
	if names != "z.md d/0.bin d/1.bin d/2.bin a/b/c.go " || left != 3 {
		t.Fatal(names, left)
	}
	if quoteGap != chat.QuoteGap {
		t.Fatal("the page and the server part passages differently")
	}
}
