//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestOldFiles(t *testing.T) {
	read := func(n string) []byte { return must(os.ReadFile("testdata/" + n)) }
	for _, n := range []string{"book.xls", "book.ods"} {
		b := read(n)
		d, err := ReadDoc(n, b)
		if err != nil {
			t.Fatal(n, err)
		}
		for _, want := range []string{"## Sheet: Catch", "| 0 | Boat number 0 with a rather long name — ñ  | 2026-01-01 | 0.25 |", "| 899 | Boat number 899 with a rather long name — ñ xxxxxxxxxxxxxxxxxxx | 2026-01-04 | 899.25 |", "## Sheet: Total", "| Words | ab |", "| Yes | TRUE |", "| Half | 0.5 |"} {
			if !strings.Contains(d.Text, want) {
				t.Errorf("%s: no %q in %s … %s", n, want, d.Text[:300], d.Text[len(d.Text)-300:])
			}
		}
		o, err := OpenFile(n, b, nil)
		if err != nil || o.Kind != "sheet" || !strings.Contains(o.Content, "=== Total ===") || strings.Contains(o.Content, "=SUM(Catch!D2:D901)") != (n == "book.ods") {
			t.Error(n, err, o.Kind, o.Content[max(0, len(o.Content)-300):], o.Note)
		}
		p := RunCode(context.Background(), `readXLSX("`+n+`", "Total")[0].Value`, []Blob{{Name: n, Data: b}}, nil)
		if p.Err != "" || !strings.Contains(p.Out, "404775") {
			t.Error(n, p)
		}
	}
	d, err := ReadDoc("letter.doc", read("letter.doc"))
	if err != nil || !strings.Contains(d.Text, "Dear Ana — thank you, señora. Site") || strings.Contains(d.Text, "HYPERLINK") {
		t.Error(err, d.Text)
	}
	o, err := OpenFile("deck.odp", read("deck.odp"), nil)
	if err != nil || o.Kind != "slides" {
		t.Fatal(err, o)
	}
	if _, l := Deck(o.Content); len(l) != 2 || !strings.HasPrefix(l[0].Body, "# Catch") || l[0].Notes != "Say hello" || !strings.Contains(l[1].Body, "One") {
		t.Error(o.Content)
	}
	if _, err := ReadDoc("x.doc", append([]byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"), make([]byte, 600)...)); err == nil {
		t.Error("read a broken file")
	}
}

func TestLetters(t *testing.T) {
	pic := base64.StdEncoding.EncodeToString(mailPic())
	eml := strings.ReplaceAll(`From: =?UTF-8?Q?Ana_Nu=C3=B1ez?= <ana@example.com>
To: crew@example.com
Subject: =?iso-8859-1?B?RWwgYmFyY28g8Q==?=
Date: Tue, 5 Jan 2027 09:00:00 +0000
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="a"

--a
Content-Type: multipart/alternative; boundary="b"

--b
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Ma=F1ana we sail.=
 Be there.
--b
Content-Type: text/html; charset=utf-8

<p>Not this one</p>
--b--
--a
Content-Type: text/csv; name="catch.csv"
Content-Disposition: attachment; filename="catch.csv"
Content-Transfer-Encoding: base64

ZGF5LGZpc2gK
MSw5Cg==
--a
Content-Type: image/png; name="boat.png"
Content-Transfer-Encoding: base64

`+pic+`
--a--
`, "\n", "\r\n")
	d, err := ReadDoc("mail.eml", []byte(eml))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"From: Ana Nuñez <ana@example.com>", "Subject: El barco ñ", "Mañana we sail. Be there.", "--- Attached: catch.csv ---\nday,fish\n1,9", "Attached: boat.png (a picture)"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("no %q in %s", want, d.Text)
		}
	}
	if strings.Contains(d.Text, "Not this one") || len(d.Scans) != 1 {
		t.Error(d.Text, len(d.Scans))
	}
	if d, err = ReadDoc("page.eml", []byte("Subject: Hi\nContent-Type: text/html\n\n<style>p{}</style><p>Only <b>this</b></p>")); err != nil || !strings.Contains(d.Text, "Only this") || strings.Contains(d.Text, "p{}") {
		t.Error(err, d.Text)
	}
	u := func(s string) (b []byte) {
		for _, c := range utf16.Encode([]rune(s)) {
			b = append(b, byte(c), byte(c>>8))
		}
		return
	}
	l := outlook(map[string][]byte{"__substg1.0_0037001F": u("Boats"), "__substg1.0_0C1A001F": u("Ana"), "__substg1.0_5D01001F": u("ana@example.com"), "__substg1.0_1000001F": u("We sail.\r\n"), "__attach_version1.0_#00000000/__substg1.0_3707001F": u("n.txt"), "__attach_version1.0_#00000000/__substg1.0_37010102": []byte("a note")}, []string{"__attach_version1.0_#00000000/__substg1.0_37010102"})
	if s := readLetter(l, 0).Text; !strings.Contains(s, "From: Ana <ana@example.com>\nSubject: Boats\n\nWe sail.") || !strings.Contains(s, "Attached: n.txt ---\na note") {
		t.Error(s)
	}
}

func TestNotebook(t *testing.T) {
	src := `{"cells":[{"cell_type":"markdown","source":["# Catch\n","A look."]},{"cell_type":"code","source":"print(1)","outputs":[{"output_type":"stream","text":["1\n"]},{"output_type":"display_data","data":{"image/png":"` + base64.StdEncoding.EncodeToString(mailPic()) + `","text/plain":["<Figure>"]}},{"output_type":"error","ename":"ValueError","evalue":"no fish","traceback":[]}]}],"metadata":{"kernelspec":{"language":"python"}},"nbformat":4}`
	d, err := ReadDoc("catch.ipynb", []byte(src))
	if err != nil || len(d.Scans) != 1 || !strings.Contains(d.Text, "# Catch\nA look.\n\n```python\nprint(1)\n```\n\n```text\n1\n```") || !strings.Contains(d.Text, "ValueError: no fish") || strings.Contains(d.Text, "Figure>") {
		t.Error(err, len(d.Scans), d.Text)
	}
	if o, err := OpenFile("catch.ipynb", []byte(src), nil); err != nil || o.Kind != "markdown" {
		t.Error(o, err)
	}
	if _, err := ReadDoc("x.ipynb", []byte(`{"a":1}`)); err == nil {
		t.Error("that isn't a notebook")
	}
}

func FuzzOldFiles(f *testing.F) {
	for _, n := range []string{"book.xls", "letter.doc"} {
		b, _ := os.ReadFile("testdata/" + n)
		f.Add(n, b)
	}
	f.Fuzz(func(t *testing.T, n string, b []byte) { _, _ = ReadDoc(n, b) })
}

// mailPic is a picture large enough to be worth showing.
func mailPic() []byte {
	im := image.NewNRGBA(image.Rect(0, 0, 80, 60))
	for i := range im.Pix {
		im.Pix[i] = byte(i%251) | 3
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}
