package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/parrot"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// Glimmer's voice and hearing are the owner's alone, and no other site's.
func TestSpeech(t *testing.T) {
	ctx, quiet := t.Context(), slog.New(slog.DiscardHandler)
	bs, err := blog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer bs.Close()
	if _, err := ui.UseBlog(ctx, bs, quiet); err != nil {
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
	c, err := chat.New(ctx, cs, chat.NewGlimmer("http://127.0.0.1:1", "", ""), chat.NewWeb(""), quiet)
	if err != nil {
		t.Fatal(err)
	}
	ui.UseChat(c)
	defer ui.UseChat(nil)
	srv := httptest.NewServer(ui.AdminSession(ui.ChatFiles(http.NotFoundHandler())))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(owner bool, method, path string, body []byte, hdr ...string) (*http.Response, []byte, error) {
		r, _ := http.NewRequest(method, srv.URL+"/chat/speech/"+path, bytes.NewReader(body))
		if owner {
			r.AddCookie(&http.Cookie{Name: ui.AdminCookie, Value: token})
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return res, b, err
	}
	hello := []byte(`{"text":"Bring oars.","voice":"serena","style":"calmly","speed":1}`)
	if res, _, _ := do(true, "POST", "say", hello); res.StatusCode != 404 {
		t.Errorf("without a speech server: %d", res.StatusCode)
	}

	bird := &parrot.Bird{Key: "sesame"}
	far := httptest.NewServer(bird.Handler())
	defer far.Close()
	c.UseSpeech(chat.NewSpeech(far.URL, "sesame", quiet))
	pcm := func(s []int16) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.LittleEndian, s)
		return b.Bytes()
	}
	for _, p := range []string{"say", "hear?id=12345678", "write", "warm", "ear.js"} {
		method := "POST"
		if p == "ear.js" {
			method = "GET"
		}
		if res, _, _ := do(false, method, p, hello); res.StatusCode != http.StatusSeeOther {
			t.Errorf("a visitor gets %s: %d", p, res.StatusCode)
		}
		if p == "ear.js" {
			continue
		}
		for _, from := range []string{"cross-site", "same-site"} {
			if res, _, _ := do(true, "POST", p, hello, "Sec-Fetch-Site", from); res.StatusCode != 403 {
				t.Errorf("%s from a %s page: %d", p, from, res.StatusCode)
			}
		}
		if res, _, _ := do(true, "GET", p, nil); res.StatusCode != 405 {
			t.Errorf("GET %s: %d", p, res.StatusCode)
		}
	}
	if len(bird.Said()) != 0 {
		t.Error("somebody else had something read out")
	}
	if res, b, _ := do(true, "GET", "ear.js", nil); !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") || !strings.Contains(string(b), `registerProcessor("ec-ear"`) {
		t.Errorf("%s %.80s", res.Header.Get("Content-Type"), b)
	}

	res, b, err := do(true, "POST", "say", hello, "Sec-Fetch-Site", "same-origin")
	if want := pcm(parrot.Tones("Bring oars.", 24000)); err != nil || res.Header.Get("X-Audio-Sample-Rate") != "24000" || !bytes.Equal(b, want) {
		t.Errorf("%d bytes at %s, %v", len(b), res.Header.Get("X-Audio-Sample-Rate"), err)
	}
	if l := bird.Said(); len(l) != 1 || l[0].Voice != "serena" || l[0].Instructions != "calmly" {
		t.Errorf("%+v", l)
	}
	if _, fast, err := do(true, "POST", "say", []byte(`{"text":"Bring oars.","speed":2}`)); err != nil || len(fast) > len(b)*2/3 || len(fast) < len(b)/3 {
		t.Errorf("at twice the speed: %d bytes of %d, %v", len(fast), len(b), err)
	}
	for k, v := range res.Header {
		if strings.Contains(strings.Join(v, " "), "sesame") {
			t.Errorf("the key is in %s", k)
		}
	}
	bird.Mode("cut")
	if _, _, err := do(true, "POST", "say", []byte(`{"text":"High at noon, low at six, and high again."}`)); err == nil {
		t.Error("the browser can't tell that it broke off")
	}
	bird.Mode("busy")
	if res, b, _ := do(true, "POST", "say", hello); res.StatusCode != 503 || !strings.Contains(string(b), "memory") || strings.HasPrefix(string(b), "chat:") {
		t.Errorf("%d %s", res.StatusCode, b)
	}
	bird.Mode("")

	var h chat.Heard
	_, b, _ = do(true, "POST", "hear?id=12345678&have=0&end=1", pcm(append(parrot.Tones("tide at nine", 16000), make([]int16, 1600)...)))
	if err := json.Unmarshal(b, &h); err != nil || strings.Join(h.Said, "|") != "tide at nine" || !h.Over {
		t.Errorf("%s", b)
	}
	if res, _, _ := do(true, "POST", "hear?id=1", nil); res.StatusCode != 400 {
		t.Errorf("an ear without a name: %d", res.StatusCode)
	}
	if res, _, _ := do(true, "POST", "hear?id=12345678&drop=1", nil); res.StatusCode != 204 {
		t.Errorf("dropped: %d", res.StatusCode)
	}
	if res, _, _ := do(true, "POST", "hear?id=12345678", make([]byte, chat.HearMost+1)); res.StatusCode != 413 {
		t.Errorf("too much sound: %d", res.StatusCode)
	}
	if res, _, _ := do(true, "POST", "write", []byte("not sound")); res.StatusCode != 503 {
		t.Errorf("no WAV file: %d", res.StatusCode)
	}
}
