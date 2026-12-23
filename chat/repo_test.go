package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseRepo(t *testing.T) {
	for in, want := range map[string]string{
		"owner/name":                                     "https://github.com/owner/name",
		"github.com/owner/name.git":                      "https://github.com/owner/name",
		"git@github.com:owner/name.git":                  "https://github.com/owner/name",
		"https://github.com/o/n/issues/4":                "https://github.com/o/n",
		"https://github.com/o/n/tree/dev/a/b":            "https://github.com/o/n/tree/dev/a/b",
		"https://github.com/o/n/blob/main/a/b.go":        "https://github.com/o/n/tree/main/a",
		"https://gitlab.com/g/sub/n/-/tree/v2/docs":      "https://gitlab.com/g/sub/n/-/tree/v2/docs",
		"https://gitlab.com/g/sub/n":                     "https://gitlab.com/g/sub/n",
		"https://codeberg.org/o/n/src/branch/main/x":     "https://codeberg.org/o/n/src/branch/main/x",
		"https://bitbucket.org/o/n/src/main/lib/":        "https://bitbucket.org/o/n/src/main/lib",
		"https://github.com/o":                           "",
		"https://gitlab.com/g":                           "",
		"https://evil.example/o/n":                       "",
		"https://github.com/o/..":                        "",
		"https://github.com/o/n%2F..%2Fx":                "https://github.com/o/n",
		"https://github.com.evil.example/owner/name":     "",
		"https://github.com@evil.example/owner/name":     "",
		"https://github.com/o/n%3Fa=b/tree/main/folder1": "",
	} {
		r, err := parseRepo(in)
		if err != nil {
			if want != "" {
				t.Error(in, err)
			}
			continue
		}
		if got := r.String(); got != want {
			t.Errorf("%s: %s, want %q", in, got, want)
		}
	}
}

func TestRepo(t *testing.T) {
	line := "func Main() int { return 40 + 2 }"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/o/n/HEAD" {
			http.NotFound(w, r)
			return
		}
		z := zip.NewWriter(w)
		for n, s := range map[string]string{"README.md": "# The thing", "cmd/main.go": "package main\n\n" + line + "\n", "cmd/tool/x.go": "package tool // zebra", ".git/config": "secret", "big.txt": strings.Repeat("a", repoFile+1), "long.txt": strings.Repeat("lorem ipsum ", 9000)} {
			f, _ := z.Create("n-main/" + n)
			fmt.Fprint(f, s)
		}
		_ = z.SetComment("0123456789abcdef0123")
		_ = z.Close()
	}))
	defer srv.Close()
	old := repoHosts["github.com"]
	repoHosts["github.com"] = srv.URL + "/%s/%s"
	defer func() { repoHosts["github.com"] = old }()
	c := newChat(t)
	c.Web = NewWeb("")
	c.Web.AllowPrivate = true
	ctx := context.Background()
	set := &toolSet{c: c}
	call := set.do1(ctx, Call{Name: "get_repository", Args: `{"address":"https://github.com/o/n"}`})
	if call.Status != "done" || len(call.Files) != 1 || !strings.Contains(call.Result, "commit 0123456789ab") || !strings.Contains(call.Result, "without 1 that are too big") || !strings.Contains(call.Result, "- cmd/main.go") || !strings.Contains(call.Result, "# The thing") || strings.Contains(call.Result, "secret") {
		t.Fatalf("%+v", call)
	}
	call = set.do1(ctx, Call{Name: "read_file", Args: `{"name":"o-n.zip/cmd/main.go"}`})
	if !strings.Contains(call.Result, line) || strings.Contains(call.Result, "zebra") {
		t.Errorf("%+v", call)
	}
	call = set.do1(ctx, Call{Name: "read_file", Args: `{"name":"o-n.zip/cmd"}`})
	if !strings.Contains(call.Result, "2 files:\ncmd/main.go\ncmd/tool/x.go") {
		t.Errorf("%+v", call)
	}
	call = set.do1(ctx, Call{Name: "read_file", Args: `{"name":"o-n.zip/nope.go"}`})
	if call.Status == "done" {
		t.Errorf("%+v", call)
	}
	call = set.do1(ctx, Call{Name: "search_files", Args: `{"query":"lorem"}`})
	if !strings.Contains(call.Result, "o-n.zip/long.txt, from") {
		t.Errorf("%+v", call)
	}
	if call = set.do1(ctx, Call{Name: "get_repository", Args: `{"address":"https://github.com/o/gone"}`}); call.Status == "done" || !strings.Contains(call.Result, "no such public repository") {
		t.Errorf("%+v", call)
	}

	pr, err := c.Store.SaveProject(ctx, Project{Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.AddRepo(ctx, pr, "https://github.com/o/n/tree/HEAD/cmd")
	if err != nil || f.Name != "o-n-cmd.zip" || strings.Contains(f.Text, "The thing") {
		t.Fatal(f.Name, f.Text, err)
	}
	g, err := c.Refresh(ctx, pr, f.ID)
	if err != nil || g.ID == f.ID || g.Name != f.Name || g.Origin != f.Origin {
		t.Fatal(g, err)
	}
	p, _ := c.Store.Project(ctx, pr)
	if len(p.Files) != 1 || p.Files[0].ID != g.ID {
		t.Error("the old copy should be gone", p.Files)
	}
}

func TestPhotosPDF(t *testing.T) {
	pic := func(w, h int) []byte {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range im.Pix {
			im.Pix[i] = 200
		}
		im.Set(3, 3, color.Black)
		var b bytes.Buffer
		_ = jpeg.Encode(&b, im, nil)
		return b.Bytes()
	}
	c := newChat(t)
	ctx := context.Background()
	var ids []string
	for i, b := range [][]byte{pic(300, 500), pic(700, 200)} {
		f, err := c.Attach(ctx, fmt.Sprintf("page %d.jpg", i+1), b)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, f.ID)
	}
	f, err := c.JoinPhotos(ctx, ids)
	if err != nil || f.Name != "page 1 (2 pages).pdf" || f.Mime != "application/pdf" || len(f.Pages) == 0 {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := c.JoinPhotos(ctx, nil); err == nil {
		t.Error("no pictures should be an error")
	}
	if _, err := PhotosPDF([][]byte{[]byte("not one")}); err == nil {
		t.Error("that isn't a picture")
	}
	p := RunCode(ctx, `photosPDF(["a.jpg", "b.jpg"], "scan.pdf"); mergePDF(["scan.pdf", "a.jpg"], "all.pdf")`, []Blob{{"a.jpg", pic(300, 500)}, {"b.jpg", pic(500, 300)}}, nil)
	if p.Err != "" || len(p.Files) != 2 {
		t.Fatalf("%+v", p.Err)
	}
	if d, err := readPDF(p.Files[len(p.Files)-1].Data); err != nil || !strings.Contains(d.Text+fmt.Sprint(len(d.Scans)), "3") {
		t.Error(err, d.Text, len(d.Scans))
	}
}

func TestQuoted(t *testing.T) {
	if s := quoted("one\ntwo"); s != "About this passage:\n> one\n> two\n\n" {
		t.Errorf("%q", s)
	}
	if s := quoted("one" + QuoteGap + "two"); s != "About these passages:\n> one\n\n> two\n\n" {
		t.Errorf("%q", s)
	}
}
