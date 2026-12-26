//go:build !js || !wasm

package watch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The owner's cookie comes along from other hosts under the same domain, so
// what changes something looks at where the request comes from.
func TestOwnersCookieFromAnotherPage(t *testing.T) {
	h := NewHandler(HandlerDeps{Store: openTestStore(t), IsOwner: func(context.Context) bool { return true }})
	send := func(method, path, header, value string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("not a video"))
		if header != "" {
			r.Header.Set(header, value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, path := range []string{"/watch/api/upload?name=a.mp4", "/watch/api/admin", "/watch/api/rooms"} {
		for _, from := range [][2]string{{"Sec-Fetch-Site", "same-site"}, {"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://other.example"}, {"Origin", "null"}} {
			if code := send(http.MethodPost, path, from[0], from[1]); code != http.StatusForbidden {
				t.Errorf("%s with %s: %s = %d, want 403", path, from[0], from[1], code)
			}
		}
		for _, from := range [][2]string{{"Sec-Fetch-Site", "same-origin"}, {"Origin", "http://example.com"}, {}} {
			if code := send(http.MethodPost, path, from[0], from[1]); code == http.StatusForbidden {
				t.Errorf("%s with %s: %s was refused", path, from[0], from[1])
			}
		}
	}
}

// An upload token is its own proof, from wherever it is sent.
func TestUploadTokenNeedsNoOrigin(t *testing.T) {
	h := NewHandler(HandlerDeps{Store: openTestStore(t), VerifyUploadToken: func(_ context.Context, raw string) (bool, error) { return raw == "good", nil }})
	for token, want := range map[string]int{"good": http.StatusCreated, "bad": http.StatusUnauthorized} {
		r := httptest.NewRequest(http.MethodPost, "/watch/api/upload?name=cli.mp4", strings.NewReader("video-data"))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != want {
			t.Errorf("%s token: %d, want %d: %s", token, w.Code, want, w.Body)
		}
	}
}

// The lobby tells a stranger nothing about the library.
func TestStatusKeepsTheLibraryToTheOwner(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.db.Exec(`INSERT INTO youtube_videos (id, youtube_id, title, added_at) VALUES ('a', 'b', 'c', 1)`); err != nil {
		t.Fatal(err)
	}
	for owner, want := range map[bool]int{true: 1, false: 0} {
		h := NewHandler(HandlerDeps{Store: s, IsOwner: func(context.Context) bool { return owner }})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/watch/api/status", nil))
		var st LobbyStatus
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.MediaCount != want || !owner && st.HasGlimmer {
			t.Errorf("owner=%v: %+v", owner, st)
		}
	}
}

// A playlist that calls itself a video can't have ffprobe fetch addresses.
func TestMediaToolsStayLocal(t *testing.T) {
	if len(localOnly) != 2 || localOnly[0] != "-protocol_whitelist" || strings.Contains(localOnly[1], "http") || strings.Contains(localOnly[1], "tcp") {
		t.Errorf("%q", localOnly)
	}
	if _, err := exec.LookPath(ffprobeBinary()); err != nil {
		t.Skip("no ffprobe here")
	}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "film.m3u8")
	if err := os.WriteFile(file, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\n"+srv.URL+"/x.ts\n#EXT-X-ENDLIST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := probeMedia(t.Context(), file, true); err == nil || asked.Load() != 0 {
		t.Errorf("ffprobe asked the address %d times, %v", asked.Load(), err)
	}
}
