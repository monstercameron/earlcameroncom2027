package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// langs are the site's languages. English lives at the root and every other
// language under its own prefix (/es, /es/encores), so each page has one URL
// per language for search engines and for sharing.
var langs = []string{"en", "es"}

type langKey struct{}

// withLang binds the page's language: the i18n locale that the widgets read
// and the prefix that the site's own links carry.
func withLang(ctx context.Context, l string) context.Context {
	return context.WithValue(i18n.WithLocale(ctx, l), langKey{}, l)
}

// langOf is the page's language, English when unset.
func langOf(ctx context.Context) string {
	if l, ok := ctx.Value(langKey{}).(string); ok {
		return l
	}
	return "en"
}

// t is one of the site's strings in the page's language.
func t(ctx context.Context, key string, args ...i18n.Arg) string {
	return i18n.T(ctx, key, args...)
}

// msg is a site string for a widget label.
func msg(ctx context.Context, key string, args ...i18n.Arg) kit.Text {
	return kit.Lit(t(ctx, key, args...))
}

// href is an English site path in the page's language.
func href(ctx context.Context, p string) string { return localPath(langOf(ctx), p) }

// localPath maps an English path to language l: "/" to "/es", "/#work" to
// "/es#work" and "/encores" to "/es/encores".
func localPath(l, p string) string {
	if l == "en" {
		return p
	}
	switch {
	case p == "/":
		return "/" + l
	case strings.HasPrefix(p, "/#"):
		return "/" + l + p[1:]
	}
	return "/" + l + p
}

// splitLang splits a URL path into its language and English path.
func splitLang(p string) (string, string) {
	for _, l := range langs[1:] {
		if p == "/"+l {
			return l, "/"
		}
		if strings.HasPrefix(p, "/"+l+"/") {
			return l, p[len(l)+1:]
		}
	}
	return "en", p
}

// num groups digits the way each language does: 6,698 in English; in Spanish
// four digits stand alone and longer numbers group with a no-break space.
func num(ctx context.Context, n int) string {
	s := strconv.Itoa(n)
	sep := ","
	if langOf(ctx) == "es" {
		if len(s) <= 4 {
			return s
		}
		sep = "\u00a0"
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

var monthsES = [12]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// monthShort is a month's abbreviation: "Jun", "jun".
func monthShort(ctx context.Context, d time.Time) string {
	if langOf(ctx) == "es" {
		m := monthsES[d.Month()-1]
		if m == "septiembre" {
			return "sept"
		}
		return m[:3]
	}
	return d.Format("Jan")
}

// dayMonth is a short date: "Jun 2", "2 jun".
func dayMonth(ctx context.Context, d time.Time) string {
	if langOf(ctx) == "es" {
		return strconv.Itoa(d.Day()) + " " + monthShort(ctx, d)
	}
	return d.Format("Jan 2")
}

// monthYear is a month and year: "June 2023", "junio de 2023".
func monthYear(ctx context.Context, d time.Time) string {
	if langOf(ctx) == "es" {
		return monthsES[d.Month()-1] + " de " + strconv.Itoa(d.Year())
	}
	return d.Format("January 2006")
}

// commitsText is a commit count in words: "1 commit", "6,698 commits".
func commitsText(ctx context.Context, n int) string {
	if n == 1 {
		return t(ctx, "commits.one")
	}
	return t(ctx, "commits", i18n.Str("count", num(ctx, n)))
}
