package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// Who can open a canvas, and what each of them can do there.
func TestCanvasAccess(t *testing.T) {
	ctx := t.Context()
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer bs.Close()
	if _, err := ui.UseBlog(ctx, bs, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	token, err := bs.StartSession(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := chat.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	c, err := chat.New(ctx, cs, chat.NewGlimmer("http://127.0.0.1:1", "", ""), chat.NewWeb(""), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ui.UseChat(c)
	defer ui.UseChat(nil)
	h := ui.AdminSession(ui.ChatFiles(http.NotFoundHandler()))
	do := func(owner bool, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if owner {
			r.AddCookie(&http.Cookie{Name: ui.AdminCookie, Value: token})
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	cv, err := cs.SaveConv(ctx, chat.Conv{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	pic, err := cs.AddFile(ctx, chat.File{Name: "p.png", Mime: "image/png", Image: true}, []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := cs.AddFile(ctx, chat.File{Name: "q.png", Mime: "image/png", Image: true}, []byte("other"))
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := cs.PutCanvas(ctx, chat.Canvas{ConvID: cv.ID, Slug: "d", Kind: "markdown", Title: "D"}, "SECRET draft", "model")
	if err != nil {
		t.Fatal(err)
	}
	if doc, _, err = cs.PutCanvas(ctx, doc, "Final ![p]("+chat.FilePrefix+pic.ID+")", "model"); err != nil {
		t.Fatal(err)
	}
	app, _, err := cs.PutCanvas(ctx, chat.Canvas{ConvID: cv.ID, Slug: "a", Kind: "html", Title: "A </script>"}, "<!DOCTYPE html><html><head><title>x</title></head><body>hi</body></html>", "model")
	if err != nil {
		t.Fatal(err)
	}
	d, a := ui.CanvasPath+doc.ID, ui.CanvasPath+app.ID

	for _, access := range []string{chat.AccessOwner, chat.AccessLink, chat.AccessPublic} {
		for _, id := range []string{doc.ID, app.ID} {
			if err := cs.SetCanvasAccess(ctx, id, access); err != nil {
				t.Fatal(err)
			}
		}
		want := 200
		if access == chat.AccessOwner {
			want = 404
		}
		for _, p := range []string{d, d + "/file/" + pic.ID, a, a + "/embed", a + "/page"} {
			if w := do(false, "GET", p, ""); w.Code != want {
				t.Errorf("%q, visitor, %s: %d, want %d", access, p, w.Code, want)
			}
			if w := do(true, "GET", p, ""); w.Code != 200 {
				t.Errorf("%q, owner, %s: %d", access, p, w.Code)
			}
		}
		w := do(false, "GET", d, "")
		if listed := !strings.Contains(w.Header().Get("X-Robots-Tag")+w.Body.String(), "noindex"); listed != (access == chat.AccessPublic) {
			t.Errorf("%q: search engines may list it: %v", access, listed)
		}
		l, err := ui.PublicCanvases(ctx)
		if err != nil || (len(l) == 2) != (access == chat.AccessPublic) {
			t.Errorf("%q: %d in the sitemap, %v", access, len(l), err)
		}
		// Never for a visitor: older versions, the source, saved data, other pictures.
		if w := do(false, "GET", d+"?v=1", ""); strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("%q: a visitor can read an old version", access)
		}
		if w := do(false, "GET", d+"/file/"+other.ID, ""); w.Code != 404 {
			t.Errorf("%q: a visitor can read another picture: %d", access, w.Code)
		}
		if w := do(false, "GET", d+"/download", ""); w.Code != 404 {
			t.Errorf("%q: a visitor can download: %d", access, w.Code)
		}
		if w := do(false, "POST", a+"/state", `{"k":"v"}`); w.Code == 204 {
			t.Errorf("%q: a visitor can save", access)
		}
	}
	if w := do(true, "GET", d+"?v=1", ""); !strings.Contains(w.Body.String(), "SECRET") {
		t.Error("the owner can't read an old version")
	}
	if w := do(true, "POST", a+"/state", `{"k":"v"}`, "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Errorf("another site can save: %d", w.Code)
	}
	if w := do(true, "POST", a+"/state", `{"k":"</script>mine"}`); w.Code != 204 {
		t.Errorf("the owner can't save: %d", w.Code)
	}
	if w := do(true, "POST", a+"/state", `{"k":"`+strings.Repeat("x", chat.MaxCanvasState)+`"}`); w.Code != 413 {
		t.Errorf("too much was saved: %d", w.Code)
	}
	if b := do(true, "GET", a, "").Body.String(); !strings.Contains(b, "mine") || strings.Count(b, "</script>") != 1 {
		t.Error("the owner's page doesn't hold what was saved, or it breaks out of the script")
	}
	if strings.Contains(do(false, "GET", a, "").Body.String(), "mine") {
		t.Error("a visitor gets the owner's saved data")
	}
	if b := do(false, "GET", a+"/page", "").Body.String(); !strings.HasPrefix(b, "<!DOCTYPE html><html><head><script>") {
		t.Errorf("storage isn't ready before the page: %.60q", b)
	}
	// A shared form: anyone can add, only the owner can read.
	if _, _, err := cs.PutCanvas(ctx, app, `<script type="application/json" id="database">{"schema":["CREATE TABLE a(x TEXT)"],"queries":{"add":{"sql":"INSERT INTO a VALUES(:x)","who":"anyone"},"list":{"sql":"SELECT x FROM a"}}}</script>`, "model"); err != nil {
		t.Fatal(err)
	}
	add, list := `{"query":"add","values":{"x":"hello"}}`, `{"query":"list","values":{}}`
	if w := do(false, "POST", a+"/db", add); w.Code != 200 {
		t.Errorf("a visitor can't fill in the form: %d %s", w.Code, w.Body)
	}
	if w := do(false, "POST", a+"/db", list); w.Code == 200 || strings.Contains(w.Body.String(), "hello") {
		t.Errorf("a visitor reads the answers: %s", w.Body)
	}
	if w := do(true, "POST", a+"/db", list); !strings.Contains(w.Body.String(), "hello") {
		t.Errorf("the owner can't read the answers: %s", w.Body)
	}
	if w := do(false, "POST", a+"/db", add, "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Errorf("another site can fill in the form: %d", w.Code)
	}
	if w := do(false, "GET", a+"/data.db", ""); w.Code != 404 {
		t.Errorf("a visitor can download the database: %d", w.Code)
	}
	if w := do(true, "GET", a+"/data.db", ""); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "SQLite format 3") {
		t.Errorf("the owner can't download the database: %d", w.Code)
	}
	var busy atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 150 {
				if busy.Load() > 0 {
					return
				}
				if do(false, "POST", a+"/db", list).Code == 429 {
					busy.Add(1)
					return
				}
			}
		})
	}
	wg.Wait()
	if busy.Load() == 0 {
		t.Error("nothing slows a stranger down")
	}
	if err := cs.SetCanvasAccess(ctx, app.ID, chat.AccessOwner); err != nil {
		t.Fatal(err)
	}
	if w := do(false, "POST", a+"/db", add); w.Code != 404 {
		t.Errorf("a private page's form still answers: %d", w.Code)
	}
	if err := cs.SetCanvasAccess(ctx, app.ID, chat.AccessPublic); err != nil {
		t.Fatal(err)
	}
	if w := do(false, "GET", a+"/page", "", "Sec-Fetch-Dest", "document"); w.Code != 303 {
		t.Errorf("the page opens outside its frame: %d", w.Code)
	}
}
