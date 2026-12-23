package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"

	"github.com/monstercameron/earlcameroncom2027/glyph"

	"strings"
	"testing"

	"github.com/monstercameron/earlcameroncom2027/content"
)

// Every language has every string, the site's and the widgets'.
func TestCatalogsComplete(t *testing.T) {
	b := bundle()
	for _, l := range langs {
		if missing := b.MissingKeys(l); len(missing) > 0 {
			t.Errorf("%s is missing %d keys: %v", l, len(missing), missing)
		}
		for k := range messages["en"] {
			if messages[l][k] == "" {
				t.Errorf("messages[%q] has no %q", l, k)
			}
		}
		for k := range messages[l] {
			if _, ok := messages["en"][k]; !ok {
				t.Errorf("messages[%q] has %q, which English does not", l, k)
			}
		}
	}
}

// Each translated content file lists the same projects in the same order.
func TestContentTranslationsAlign(t *testing.T) {
	for _, l := range langs[1:] {
		fav := content.FavoritesIn(l)
		if len(fav) != len(content.Favorites) {
			t.Fatalf("%s favorites: %d entries, English has %d", l, len(fav), len(content.Favorites))
		}
		for i, f := range fav {
			if f.Repo != content.Favorites[i].Repo || f.CodeURL() != content.Favorites[i].CodeURL() {
				t.Errorf("%s favorites[%d] is %s, English is %s", l, i, f.Repo, content.Favorites[i].Repo)
			}
		}
		work := content.WorkIn(l)
		if len(work) != len(content.Work) {
			t.Fatalf("%s work: %d entries, English has %d", l, len(work), len(content.Work))
		}
		for i, p := range work {
			if p.Repo != content.Work[i].Repo || p.Href != content.Work[i].Href {
				t.Errorf("%s work[%d] is %s, English is %s", l, i, p.Repo, content.Work[i].Repo)
			}
		}
	}
}

func TestLocalPath(t *testing.T) {
	for _, c := range []struct{ l, in, want string }{
		{"en", "/", "/"}, {"en", "/#work", "/#work"}, {"en", "/encores", "/encores"},
		{"es", "/", "/es"}, {"es", "/#work", "/es#work"}, {"es", "/encores", "/es/encores"}, {"es", "/encores#X", "/es/encores#X"},
	} {
		if got := localPath(c.l, c.in); got != c.want {
			t.Errorf("localPath(%q, %q) = %q, want %q", c.l, c.in, got, c.want)
		}
		if c.l == "es" && !strings.HasPrefix(c.in, "/#") {
			if l, p := splitLang(localPath(c.l, c.in)); l != c.l || p != c.in {
				t.Errorf("splitLang(%q) = %q, %q", localPath(c.l, c.in), l, p)
			}
		}
	}
}

// TestUsedGlyphsListed keeps usedGlyphs in step with the cue and Glyph calls.
func TestUsedGlyphsListed(t *testing.T) {
	listed := map[glyph.Name]bool{}
	for _, n := range usedGlyphs {
		listed[n] = true
		if _, ok := glyph.Describe(n); !ok {
			t.Errorf("usedGlyphs lists unknown glyph %q", n)
		}
	}
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`(?:cue\(|glyph.Opts\{Name: )"([a-z-]+)"`)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !listed[glyph.Name(m[1])] {
				t.Errorf("%s draws %q but usedGlyphs leaves it out", f, m[1])
			}
		}
	}
}

// The brief's email address survives the characters people type.
func TestMailto(t *testing.T) {
	body := "50% & más +1?\nline two"
	got := mailto("A & B", body)
	if strings.ContainsAny(got, " +\n") {
		t.Errorf("mailto has raw spaces, pluses or line breaks: %s", got)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if u.Opaque != email || u.Query().Get("subject") != "A & B" || u.Query().Get("body") != strings.ReplaceAll(body, "\n", "\r\n") {
		t.Errorf("mailto round trip: %s", got)
	}
}
