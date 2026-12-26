//go:build !js || !wasm

package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// ?lang= is in front of every page, so its redirect must never leave the site.
func TestLangRedirectStaysHere(t *testing.T) {
	h := langParam(http.NotFoundHandler())
	for _, target := range []string{
		"//evil.example/?lang=en",
		"///evil.example/?lang=en",
		"/es//evil.example/x?lang=en",
		"/es///evil.example?lang=en",
		`/\evil.example/?lang=en`,
		`/es/\evil.example?lang=en`,
		"/%5Cevil.example/?lang=en",
		"/%2Fevil.example/?lang=en",
		"/es/%2F%2Fevil.example/?lang=en",
		"/%09/evil.example/?lang=en",
		"/es/%0d%0aSet-Cookie:x?lang=en",
	} {
		r := &http.Request{Method: http.MethodGet, Host: "earl.example", Header: http.Header{}}
		var err error
		if r.URL, err = url.ParseRequestURI(target); err != nil {
			t.Fatal(target, err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		to := w.Header().Get("Location")
		// As browsers read it: tabs and line ends go, and \ is /.
		seen := strings.ReplaceAll(strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(to), `\`, "/")
		if w.Code != http.StatusFound || !strings.HasPrefix(seen, "/") || strings.HasPrefix(seen, "//") {
			t.Errorf("%s: %d to %q", target, w.Code, to)
		}
	}
}

// An address that is itself the key to something stays out of the logs.
func TestLogsHideSecretAddresses(t *testing.T) {
	const secret = "s3cretKEY"
	for path, want := range map[string]string{
		"/hook/" + secret:                         "/hook/[redacted]",
		"/share/" + secret:                        "/share/[redacted]",
		"/share/" + secret + "/page":              "/share/[redacted]/page",
		"/canvas/" + secret + "/db":               "/canvas/[redacted]/db",
		"/watch/" + secret:                        "/watch/[redacted]",
		"/es/watch/" + secret:                     "/es/watch/[redacted]",
		"/watch/api/rooms/" + secret + "/command": "/watch/api/rooms/[redacted]/command",
		"/canvas/lib/x.js":                        "/canvas/lib/x.js",
		"/watch/admin":                            "/watch/admin",
		"/watch/api/status":                       "/watch/api/status",
		"/watch":                                  "/watch",
		"/hook/":                                  "/hook/",
		"/blog/a-post":                            "/blog/a-post",
	} {
		if got := logPath(path); got != want {
			t.Errorf("logPath(%q) = %q, want %q", path, got, want)
		}
	}
	var out bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&out, nil))
	h := accessLog(logger, recoverPage(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/hook/"+secret, nil))
	if got := out.String(); strings.Contains(got, secret) || strings.Count(got, "[redacted]") != 2 {
		t.Errorf("logged: %s", got)
	}
}
