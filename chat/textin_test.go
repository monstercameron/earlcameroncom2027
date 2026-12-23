package chat

import (
	"context"
	"strings"
	"testing"
)

func TestAsText(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"utf-8":       {"café", "café"},
		"windows":     {"caf\xe9 \x93oui\x94 \x80 5", "café “oui” € 5"},
		"utf-16 le":   {"\xff\xfeN\x00a\x00\xef\x00v\x00e\x00", "Naïve"},
		"utf-16 be":   {"\xfe\xff\x00N\x00a\x00\xef\x00v\x00e", "Naïve"},
		"without bom": {"N\x00a\x00m\x00e\x00,\x00A\x00g\x00e\x00", "Name,Age"},
	} {
		if got, ok := asText([]byte(c.in)); !ok || string(got) != c.want {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	for _, bad := range []string{"\x89PNG\r\n\x1a\n\x00\x00", "\x01\x02\x03\xff\xfe", "\xe9\xe8\xe0\xf0", "abc\x00\x00\x00\x00\x00"} {
		if got, ok := asText([]byte(bad)); ok {
			t.Errorf("%q was read as %q", bad, got)
		}
	}
	o, err := OpenFile("kasse.csv", []byte("Tag;Betrag\nM\xfcller;1.234,50\nB;-3,5\n"), nil)
	if err != nil || o.Content != "Tag,Betrag\nMüller,1234.50\nB,-3.5\n" {
		t.Errorf("%v %q", err, o.Content)
	}
	if o, _ = OpenFile("k.csv", []byte("a;b\n1.5;2,5\n"), nil); o.Content != "a,b\n1.5,\"2,5\"\n" {
		t.Errorf("%q", o.Content)
	}
	c := newChat(t)
	f, err := c.Attach(context.Background(), "old.txt", []byte("caf\xe9"))
	if err != nil || f.Text != "café" || !strings.HasPrefix(f.Mime, "text/plain") || f.Size != 5 {
		t.Errorf("%+v %v", f, err)
	}
}
