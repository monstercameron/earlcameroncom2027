//go:build !js || !wasm

package chat

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"strings"
	"testing"
)

func TestArchive(t *testing.T) {
	c := newChat(t)
	pic := redPic("red.jpg")
	z, err := writeZip([]Blob{{"src/main.go", []byte("package main // apricot")}, {"data/sales.csv", []byte("item,sold\npear,3\nplum,4\n")}, {"photos/a.png", pic}, {"photos/b.png", pic},
		{"__MACOSX/x", []byte("no")}, {".git/config", []byte("no")}, {"blob.bin", []byte{0, 1, 2, 255}}, {"notes.docx", Docx("Notes", "# Notes\n\nThe quince is ripe.", nil)}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.Attach(context.Background(), "work.zip", z)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"6 files:", "- src/main.go (", "--- src/main.go ---\npackage main // apricot", "- blob.bin (4 bytes, not text)", "The quince is ripe.", "a picture"} {
		if !strings.Contains(f.Text, want) {
			t.Errorf("no %q in\n%s", want, f.Text)
		}
	}
	if strings.Contains(f.Text, "MACOSX") || strings.Contains(f.Text, ".git") || f.Mime != "application/zip" || len(f.Pages) != 1 { // the same picture is kept once
		t.Errorf("%s %d pages\n%s", f.Mime, len(f.Pages), f.Text)
	}

	p := RunCode(context.Background(), `const l = unzip("work.zip"); print(l.length, l[0]); const rows = readCSV(extract("work.zip", "data/sales.csv")); print(sum(rows.map(r => r.sold))); print(readText(extract("work.zip", "notes.docx"))); writeFile("a.txt", "hi"); writeZIP("both", ["a.txt", "work.zip"])`, []Blob{{"work.zip", z}}, nil)
	if p.Err != "" || !strings.Contains(p.Out, "6 src/main.go\n7\n") || !strings.Contains(p.Out, "quince") || len(p.Files) != 2 || p.Files[1].Name != "both.zip" {
		t.Fatalf("%+v", p)
	}
	if l, err := unpack("both.zip", p.Files[1].Data); err != nil || len(l) != 2 || l[0].Path != "a.txt" {
		t.Errorf("%v %v", l, err)
	}
	if p := RunCode(context.Background(), `extract("work.zip", "nothing")`, []Blob{{"work.zip", z}}, nil); !strings.Contains(p.Err, "there is no") {
		t.Error(p.Err)
	}
}

func TestTarball(t *testing.T) {
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	_ = w.WriteHeader(&tar.Header{Name: "../../etc/hello.txt", Size: 5, Mode: 0o600, Typeflag: tar.TypeReg})
	_, _ = w.Write([]byte("hello"))
	_ = w.Close()
	_ = g.Close()
	d, err := ReadDoc("x.tar.gz", b.Bytes())
	if err != nil || !strings.Contains(d.Text, "--- etc/hello.txt ---\nhello") {
		t.Fatal(d.Text, err)
	}
	var one bytes.Buffer
	g = gzip.NewWriter(&one)
	_, _ = g.Write([]byte("a log line"))
	_ = g.Close()
	if d, err := ReadDoc("server.log.gz", one.Bytes()); err != nil || !strings.Contains(d.Text, "--- server.log ---\na log line") {
		t.Fatal(d.Text, err)
	}
}

func TestOfficePictures(t *testing.T) {
	pics := func(string) []byte { return redPic("red.jpg") }
	for name, data := range map[string][]byte{"a.docx": Docx("A", "# A\n\n![](red.jpg)", pics), "a.pptx": PPTX("A", "# A\n\n![](red.jpg)", pics)} {
		if d, err := ReadDoc(name, data); err != nil || len(d.Scans) != 1 || d.Scans[0].Name != "picture 1.jpg" {
			t.Errorf("%s: %d pictures, %v", name, len(d.Scans), err)
		}
	}
}
