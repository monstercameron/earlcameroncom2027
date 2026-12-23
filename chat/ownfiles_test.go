//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func picFile(t *testing.T, clear bool) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for i := range im.Pix {
		im.Pix[i] = 255
	}
	im.Set(1, 1, color.NRGBA{200, 0, 0, 255})
	if clear {
		im.Set(0, 0, color.NRGBA{0, 0, 0, 0})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestOwnFiles(t *testing.T) {
	c := newChat(t)
	ctx := context.Background()
	photo := must(c.Attach(ctx, "my boat (1).jpg", picFile(t, false)))
	logo := must(c.Attach(ctx, "logo.png", picFile(t, true)))
	trips := must(c.Attach(ctx, "trips.csv", []byte("a,b\n1,2\n")))
	ts := &toolSet{c: c, conv: must(c.Store.SaveConv(ctx, Conv{Title: "x"})), msg: "m", prefs: &Prefs{}}
	ts.fresh()
	ts.files = []File{photo, logo, trips}
	page := `<img src="chatfile:my boat (1).jpg"><img src='chatfile:logo.png'><style>a{background:url(chatfile:my%20boat%20%281%29.jpg)}</style><script>fetch("chatfile:Trips.csv")</script>`
	got, err := ts.named("html", page)
	if err != nil || strings.Contains(got, "chatfile") || strings.Count(got, FilePrefix+photo.ID) != 2 || !strings.Contains(got, `fetch("`+FilePrefix+trips.ID+`")`) {
		t.Fatal(err, got)
	}
	out := c.Carried(ctx, got)
	if strings.Count(out, "data:image/jpeg;base64,") != 2 || strings.Count(out, "data:image/png;base64,") != 1 || !strings.Contains(out, `fetch("data:text/csv;base64,`) {
		t.Error(clip(out, 600))
	}
	if v := c.Carried(ctx, FilePrefix+"0000000000000000"); v != FilePrefix+"0000000000000000" {
		t.Error(v)
	}
	if _, err := ts.named("html", `<img src="chatfile:car.jpg">`); err == nil || !strings.Contains(err.Error(), "car.jpg") || !strings.Contains(err.Error(), "logo.png") {
		t.Error(err)
	}
	if s, err := ts.named("code", `"chatfile:x"`); err != nil || s != `"chatfile:x"` {
		t.Error(s, err)
	}
	r := ts.do1(ctx, Call{Name: "write_document", Args: `{"name":"p","title":"P","kind":"html","content":"<img src=\"chatfile:logo.png\">"}`})
	text, _, _ := c.Store.CanvasContent(ctx, r.Doc, 0)
	if text != `<img src="`+FilePrefix+logo.ID+`">` {
		t.Error(r.Result, text)
	}
	r = ts.do1(ctx, Call{Name: "edit_document", Args: `{"name":"p","old_text":"<img","new_text":"<img src=\"chatfile:my boat (1).jpg\"><img"}`})
	if text, _, _ = c.Store.CanvasContent(ctx, r.Doc, 0); !strings.Contains(text, photo.ID) {
		t.Error(r.Result, text)
	}
	if n := picNames([]File{photo, trips, logo}); !strings.Contains(n, "in this order: my boat (1).jpg, logo.png") {
		t.Error(n)
	}
}
