//go:build !js || !wasm

package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestACMEConfig(t *testing.T) {
	t.Setenv("ACME_DOMAINS", " earlcameron.com, www.earlcameron.com ,")
	t.Setenv("ACME_CACHE", t.TempDir())
	t.Setenv("ACME_DIRECTORY", "http://127.0.0.1:1/dir") // never reached in time
	c := loadConfig()
	if len(c.acmeDomains) != 2 || c.acmeDomains[1] != "www.earlcameron.com" || !c.tls() {
		t.Fatalf("domains %q, tls %v", c.acmeDomains, c.tls())
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tc, challenge, err := acmeConfig(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if tc.GetCertificate == nil || len(tc.NextProtos) != 1 || tc.NextProtos[0] != "acme-tls/1" {
		t.Fatalf("tls config: %+v", tc)
	}
	h := challenge(redirectToHTTPS(443, http.NotFoundHandler()))
	for path, want := range map[string]int{
		"/encores":                      http.StatusPermanentRedirect, // everything else still redirects
		"/.well-known/acme-challenge/x": http.StatusNotFound,          // answered by autocert: no such token
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://earlcameron.com"+path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}

func TestACMEBadCAFile(t *testing.T) {
	c := config{acmeDomains: []string{"a.test"}, acmeCache: t.TempDir(), acmeDirectory: "https://x/dir", acmeCAFile: "/nonexistent"}
	if _, _, err := acmeConfig(context.Background(), c, slog.Default()); err == nil {
		t.Fatal("want an error for a missing ACME_CA_FILE")
	}
}
