//go:build !js || !wasm

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(new(bytes.Buffer), nil)) }

type fakeUp bool

func (f fakeUp) Up() bool { return bool(f) }

func TestAltSvcFollowsHTTP3(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for up, want := range map[bool]string{true: `h3=":443"; ma=86400`, false: "clear"} {
		rec := httptest.NewRecorder()
		altSvc(fakeUp(up), 443, 24*time.Hour, ok).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if got := rec.Header().Get("Alt-Svc"); got != want {
			t.Errorf("up=%v: Alt-Svc %q, want %q", up, got, want)
		}
	}
}

// HTTP/3 that cannot bind keeps retrying, is reported down, and comes up
// once the port is free, without anything returning an error.
func TestHTTP3FallsBackAndRetries(t *testing.T) {
	var mu sync.Mutex
	fails := 2
	h := newH3Service("127.0.0.1:0", nil, nil, quiet())
	h.minBackoff, h.maxBackoff = 5*time.Millisecond, 20*time.Millisecond
	bound := make(chan struct{})
	h.listen = func(string) (net.PacketConn, error) {
		mu.Lock()
		defer mu.Unlock()
		if fails > 0 {
			fails--
			return nil, errors.New("address already in use")
		}
		close(bound)
		return nil, errors.New("stop here") // the test only covers the retry loop
	}
	ctx, cancel := context.WithCancel(context.Background())
	go h.Run(ctx)
	select {
	case <-bound:
	case <-time.After(2 * time.Second):
		t.Fatal("never retried the bind")
	}
	if h.Up() {
		t.Fatal("reported up without a socket")
	}
	cancel()
	select {
	case <-h.done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop with its context")
	}
}

func TestShedderQueuesThenRejects(t *testing.T) {
	release := make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release })
	s := newShedder(1, 30*time.Millisecond, quiet())
	h := s.Wrap(slow)

	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	for s.InFlight() == 0 {
		time.Sleep(time.Millisecond)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/encores", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("over the cap: %d %v", rec.Code, rec.Header())
	}
	// Probes, assets, and long-lived Watch streams/media/uploads never wait on render slots.
	for _, p := range []string{
		"/readyz", "/healthz", "/_fw/assets/app.wasm",
		"/watch/api/open", "/watch/api/upload",
		"/watch/api/rooms/movie-night/events",
		"/watch/api/rooms/movie-night/media/abc/file",
		"/watch/api/rooms/movie-night/library/upload",
	} {
		done := make(chan struct{})
		go func() {
			s.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("%s waited for a render slot", p)
		}
	}
	close(release)
	// A slot frees up within the queue timeout: the request is served.
	s2 := newShedder(1, time.Second, quiet())
	hold := make(chan struct{})
	go s2.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	for s2.InFlight() == 0 {
		time.Sleep(time.Millisecond)
	}
	go func() { time.Sleep(20 * time.Millisecond); close(hold) }()
	rec = httptest.NewRecorder()
	s2.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 204 {
		t.Fatalf("queued request: %d", rec.Code)
	}
}

func TestRecoverPage(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	h := recoverPage(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		panic("render failed")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || rec.Header().Get("Content-Encoding") != "" || !strings.Contains(rec.Body.String(), "Something broke") {
		t.Fatalf("got %d %v %q", rec.Code, rec.Header(), rec.Body.String())
	}
	if !strings.Contains(logs.String(), "render failed") || !strings.Contains(logs.String(), "goroutine") {
		t.Fatalf("panic log lacks value or stack: %s", logs.String())
	}
	// After the response has started, the connection is aborted instead.
	started := recoverPage(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		panic("late")
	}))
	defer func() {
		if p := recover(); p != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want ErrAbortHandler", p)
		}
	}()
	started.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
}

// One record per request with what an operator needs; healthy probes only
// at debug; Wire's thinner record is dropped.
func TestAccessLog(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := accessLog(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write([]byte("hello"))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/encores", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/readyz", nil))
	slog.New(quietWire{logger.Handler()}).Info("http request complete", "status", 200)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want one record, got %d: %s", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"msg": "request", "method": "GET", "path": "/encores", "proto": "HTTP/1.1",
		"status": 200.0, "bytes": 5.0, "encoding": "br"} {
		if rec[k] != want {
			t.Errorf("%s = %v, want %v", k, rec[k], want)
		}
	}
}

func TestCertStoreReloads(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	writePair := func(cn string, notAfter time.Time) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		kb, _ := x509.MarshalECPrivateKey(key)
		_ = os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
		_ = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	}
	cn := func(s *certStore) string { c, _ := s.get(nil); return c.Leaf.Subject.CommonName }

	var logs bytes.Buffer
	s := fileCerts(certFile, keyFile, slog.New(slog.NewJSONHandler(&logs, nil)))
	writePair("one", time.Now().Add(90*24*time.Hour))
	if err := s.Reload("start"); err != nil {
		t.Fatal(err)
	}
	// A broken renewal keeps the working certificate.
	_ = os.WriteFile(certFile, []byte("garbage"), 0o600)
	if err := s.Reload("SIGHUP"); err == nil || cn(s) != "one" {
		t.Fatalf("bad file: err=%v, serving %q", err, cn(s))
	}
	// A good renewal on disk is picked up by the watcher; near expiry warns.
	time.Sleep(10 * time.Millisecond)
	writePair("two", time.Now().Add(3*24*time.Hour))
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(certFile, future, future)
	s.check()
	if cn(s) != "two" {
		t.Fatalf("watcher did not reload, serving %q", cn(s))
	}
	if !strings.Contains(logs.String(), "certificate expires soon") || !strings.Contains(logs.String(), "certificate reload failed") {
		t.Fatalf("missing log records: %s", logs.String())
	}
}

func TestSelfSignedRenewsBeforeExpiry(t *testing.T) {
	s := selfSignedCerts([]string{"localhost"}, quiet())
	if err := s.Reload("start"); err != nil {
		t.Fatal(err)
	}
	c, _ := s.get(nil)
	if s.stale(c.Leaf, time.Now()) {
		t.Fatal("fresh 30-day certificate reported stale")
	}
	c.Leaf.NotAfter = time.Now().Add(24 * time.Hour)
	if !s.stale(c.Leaf, time.Now()) {
		t.Fatal("certificate a day from expiry not renewed")
	}
}
