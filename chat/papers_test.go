package chat

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type errRoundTripper struct{ err error }

func (e errRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

func TestPapersSanitizesErrors(t *testing.T) {
	const rawHost = "10.77.0.2:8792"
	const bearer = "super-secret-rag-token"
	l := NewLibrary("http://"+rawHost, bearer, slog.New(slog.DiscardHandler))
	l.RetryDelay = time.Millisecond
	l.HTTP.Transport = errRoundTripper{err: &url.Error{
		Op:  "Get",
		URL: "http://" + rawHost + "/v1/vector_stores",
		Err: io.EOF,
	}}
	if err := l.do(context.Background(), http.MethodGet, "/vector_stores", "", nil, nil); !errors.Is(err, errLibrary) {
		t.Fatalf("got %v, want errLibrary", err)
	} else if s := err.Error(); strings.Contains(s, rawHost) || strings.Contains(s, bearer) {
		t.Fatalf("leaked internal detail in %q", s)
	}

	// Malformed base URL must also fail with errLibrary without leaking the address.
	bad := NewLibrary("http://"+rawHost+"\x7f", bearer, slog.New(slog.DiscardHandler))
	if err := bad.do(context.Background(), http.MethodGet, "/vector_stores", "", nil, nil); !errors.Is(err, errLibrary) {
		t.Fatalf("bad URL got %v, want errLibrary", err)
	} else if s := err.Error(); strings.Contains(s, rawHost) || strings.Contains(s, bearer) {
		t.Fatalf("leaked internal detail in %q", s)
	}
}

func TestGlimmerScrub(t *testing.T) {
	const rawHost = "10.77.0.2:8787"
	urlEOF := &url.Error{Op: "Post", URL: "http://" + rawHost + "/v1/chat/completions", Err: io.EOF}
	if got := scrub(urlEOF).Error(); strings.Contains(got, rawHost) || got != io.EOF.Error() {
		t.Fatalf("scrub(urlEOF) = %q, want %q", got, io.EOF.Error())
	}
	opErr := &url.Error{Op: "Post", URL: "http://" + rawHost + "/v1/chat/completions", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	if got := scrub(opErr).Error(); strings.Contains(got, rawHost) || got != "connection refused" {
		t.Fatalf("scrub(opErr) = %q, want %q", got, "connection refused")
	}
}
