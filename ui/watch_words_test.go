//go:build !js || !wasm

package ui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// Every message exists in both languages, takes the same values in both, and
// every key the code asks for is there. A missing key would show as itself.
func TestWatchWords(t *testing.T) {
	verbs := regexp.MustCompile(`%[a-z%]`)
	for _, pair := range [][2]string{{"en", "es"}, {"es", "en"}} {
		for key, v := range watchStrings[pair[0]] {
			other, ok := watchStrings[pair[1]][key]
			if !ok {
				t.Errorf("%q is in %s but not in %s", key, pair[0], pair[1])
				continue
			}
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s %q is empty", pair[0], key)
			}
			if a, b := verbs.FindAllString(v, -1), verbs.FindAllString(other, -1); !slices.Equal(a, b) {
				t.Errorf("%q takes %v in %s and %v in %s", key, a, pair[0], b, pair[1])
			}
		}
	}

	// A Spanish text that reads like the English one was most likely forgotten.
	same := []string{"auto", "hasPin", "hubBtn", "watchAdminBtn", "createPinLabel", "tabChat", "subsColor", "font_sans", "font_serif", "font_mono"}
	for key, v := range watchStrings["en"] {
		if watchStrings["es"][key] == v && !slices.Contains(same, key) {
			t.Errorf("%q reads %q in both languages", key, v)
		}
	}

	need := map[string]string{"skipSecond": "watchSkip", "skipSeconds": "watchSkip"}
	for _, m := range watchModes {
		need["mode_"+m], need["mode_"+m+"_note"] = "watchModes", "watchModes"
	}
	for _, p := range watchSubPresets {
		need["preset_"+p] = "watchSubPresets"
	}
	for _, c := range watchSubColors {
		need[c.Key] = "watchSubColors"
	}
	for _, f := range []string{"sans", "serif", "mono"} {
		need["font_"+f] = "fonts"
	}
	asked := []*regexp.Regexp{
		regexp.MustCompile(`\bwt\([^,()]+(?:\(\))?, "([A-Za-z_]+)"\)`),
		regexp.MustCompile(`\b(?:r|s|a|l)\.t\("([A-Za-z_]+)"\)`),
	}
	files, err := filepath.Glob("watch*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range asked {
			for _, m := range re.FindAllStringSubmatch(string(src), -1) {
				if !strings.HasSuffix(m[1], "_") { // "mode_" + m is covered above
					need[m[1]] = f
				}
			}
		}
		for _, m := range regexp.MustCompile(`Status(?:: | = )"([a-z]+)"`).FindAllStringSubmatch(string(src), -1) {
			need["upload_"+m[1]] = f
		}
	}
	if len(need) < 100 {
		t.Fatalf("found only %d keys in the source; the patterns no longer match it", len(need))
	}
	for key, from := range need {
		if _, ok := watchStrings["en"][key]; !ok {
			t.Errorf("%s asks for %q, which nobody wrote", from, key)
		}
	}
}

// The server's errors have their own words in both languages. Those that only
// the owner's API or a script can meet are allowed to read as the general one.
func TestWatchErrorWords(t *testing.T) {
	for _, code := range []string{"room_not_found", "pin_required", "site_locked", "youtube_failed", "enrich_failed", "media_network", "pin_wrong", "pin_throttled", "kicked", "denied_wait", "name_taken", "media_busy", "file_exists", "chat_slow_down"} {
		for _, lang := range []string{"en", "es"} {
			if watchErrText(lang, code) == wt(lang, "err_failed") {
				t.Errorf("%s has no words for %s", lang, code)
			}
		}
	}
	if watchErrText("es", "made_up") != wt("es", "err_failed") {
		t.Error("an unknown code should read as the general error")
	}
}

func TestWatchMentions(t *testing.T) {
	names := []string{"Ana", "Ana María", "Leo"}
	for _, c := range []struct {
		text string
		want []watchTextPart
	}{
		{"hello", []watchTextPart{{Text: "hello"}}},
		{"@Ana María, look", []watchTextPart{{Text: "@Ana María", Mention: true}, {Text: ", look"}}},
		{"hey @leo", []watchTextPart{{Text: "hey "}, {Text: "@leo", Mention: true, Me: true}}},
		{"@Leonor", []watchTextPart{{Text: "@Leonor"}}},
		{"@everyone @todos", []watchTextPart{{Text: "@everyone", Mention: true, Me: true}, {Text: " "}, {Text: "@todos", Mention: true, Me: true}}},
		{"ana@leo.example.com", []watchTextPart{{Text: "ana@leo.example.com"}}},
	} {
		if got := watchMentionParts(c.text, names, "Leo"); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.text, got, c.want)
		}
	}

	if got := watchMentionMatches("ok @an", names, "Leo", "everyone"); !slices.Equal(got, []string{"Ana", "Ana María"}) {
		t.Errorf("matches: %v", got)
	}
	if got := watchMentionMatches("@l", names, "Leo", "everyone"); got != nil {
		t.Errorf("people shouldn't be offered themselves: %v", got)
	}
	if got := watchMentionMatches("mail me at a@l", names, "", "everyone"); got != nil {
		t.Errorf("an address isn't a mention: %v", got)
	}
	if got := watchCompleteMention("ok @an", "Ana María"); got != "ok @Ana María " {
		t.Errorf("complete: %q", got)
	}
	if got := watchCompleteMention("ok", "Leo"); got != "ok @Leo " {
		t.Errorf("complete with nothing typed: %q", got)
	}
}

// A preset is recognised by its look, whatever the track and the timing.
func TestWatchSubtitlePresets(t *testing.T) {
	for _, p := range watchSubPresets {
		s := defaultWatchSubSettings()
		s.TrackIndex, s.Delay, s.Stay = 1, -2.5, 3
		s = applySubPreset(s, p)
		if got := subPresetOf(s); got != p {
			t.Errorf("%s reads as %q", p, got)
		}
		if s.TrackIndex != 1 || s.Delay != -2.5 || s.Stay != 3 {
			t.Errorf("%s changed the track or the timing: %+v", p, s)
		}
		if cleanSubSettings(s) != s {
			t.Errorf("%s doesn't survive being saved", p)
		}
		s.Size += 0.1
		if got := subPresetOf(s); got != "" {
			t.Errorf("adjusted %s still reads as %q", p, got)
		}
	}
	bad := cleanSubSettings(watchSubSettings{TrackIndex: -9, Size: 40, Position: -3, Color: "url(x)", Font: "x"})
	d := defaultWatchSubSettings()
	if bad.TrackIndex != -2 || bad.Size != d.Size || bad.Position != d.Position || bad.Color != d.Color || bad.Font != "sans" || bad.Stack != d.Stack {
		t.Errorf("out of range settings kept: %+v", bad)
	}
}

func TestWatchAutoTrack(t *testing.T) {
	tracks := []watch.CaptionRef{{Lang: "fr"}, {Lang: "es-MX"}, {Lang: "en"}}
	for _, c := range []struct {
		page, browser string
		want          int
	}{{"es", "en-US", 1}, {"en", "", 2}, {"de", "fr-CA", 0}, {"de", "it", 0}} {
		if got := watchAutoTrack(tracks, c.page, c.browser); got != c.want {
			t.Errorf("page %s, browser %s: got %d, want %d", c.page, c.browser, got, c.want)
		}
	}
}

// A guest meets only the way in: nothing about opening rooms, locking the site
// or who the owner is, and no inline styles, which the page's CSP refuses.
func TestWatchGuestLobby(t *testing.T) {
	_, _, _, h := setupWatchTest(t)
	inline := regexp.MustCompile(`\sstyle="`)
	for lang, p := range map[string]string{"en": "/watch?code=friday-film", "es": "/es/watch?code=friday-film"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		body := bodyOf(w.Body.String())
		for _, key := range []string{"createTitle", "siteLockLabel", "controlModeLabel", "watchAdminBtn"} {
			if strings.Contains(body, wt(lang, key)) {
				t.Errorf("guest GET %s shows %q", p, wt(lang, key))
			}
		}
		if strings.Contains(body, `value="Earl"`) {
			t.Errorf("guest GET %s is offered the owner's name", p)
		}
		if inline.MatchString(body) {
			t.Errorf("GET %s has an inline style", p)
		}
	}
}

func TestWatchTrackLabel(t *testing.T) {
	for _, c := range []struct {
		in   watch.CaptionRef
		want string
	}{
		{watch.CaptionRef{Lang: "es", Label: "Spanish"}, "Español"},
		{watch.CaptionRef{Lang: "es", Label: "Spanish (forced)"}, "Español (forced)"},
		{watch.CaptionRef{Lang: "es", Label: "Director's notes"}, "Director's notes"},
		{watch.CaptionRef{Lang: "sv"}, "SV"},
	} {
		if got := watchTrackLabel(c.in); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWatchMobilePerfHelpers(t *testing.T) {
	// Lite mode collapses 5-pass subtitle text-shadow to a single GPU-friendly shadow.
	s := defaultWatchSubSettings()
	s.Outline = 2
	fullShadow := subCueCSSVars(s, false)["--sub-shadow"]
	liteShadow := subCueCSSVars(s, true)["--sub-shadow"]
	if strings.Count(fullShadow, ",") < 4 {
		t.Fatalf("expected multi-pass full shadow, got %q", fullShadow)
	}
	if strings.Contains(liteShadow, ",") || liteShadow == "none" {
		t.Fatalf("expected single-pass lite shadow, got %q", liteShadow)
	}

	// setTime keeps curSec coarse (1 Hz) and flips isOver only at end of video.
	st := newWatchRoomState("perf-room", "en")
	st.playing.Set(true)
	st.duration.Set(100)
	st.setTime(12.25)
	if st.curSec.Peek() != 12 || st.isOver.Peek() {
		t.Fatalf("at 12.25s: curSec=%d isOver=%v", st.curSec.Peek(), st.isOver.Peek())
	}
	st.setTime(12.75)
	if st.curSec.Peek() != 12 || st.isOver.Peek() {
		t.Fatalf("at 12.75s: curSec=%d isOver=%v", st.curSec.Peek(), st.isOver.Peek())
	}
	st.setTime(99.6)
	if st.curSec.Peek() != 99 || !st.isOver.Peek() {
		t.Fatalf("at 99.6s: curSec=%d isOver=%v, want over=true", st.curSec.Peek(), st.isOver.Peek())
	}
}
