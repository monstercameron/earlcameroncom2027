package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestPrivateAddresses(t *testing.T) {
	for s, want := range map[string]bool{"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.0.0.1": false, "10.77.0.2": false, "192.168.1.20": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.100.1.1": false, "::1": false, "fd00::1": false, "fe80::1": false, "::ffff:192.168.0.1": false, "0.0.0.0": false, "64:ff9b::c0a8:1": false} {
		if got := public(netip.MustParseAddr(s)); got != want {
			t.Errorf("public(%s) = %v", s, got)
		}
	}
	w := NewWeb("")
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	if _, err := w.Read(context.Background(), srv.URL); !errors.Is(err, errPrivate) || hit {
		t.Errorf("local server was read: %v", err)
	}
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com", "http://"} {
		if _, err := w.Read(context.Background(), u); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
}

func TestReadPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Tide tables</title></head><body><nav><a href="/">Home</a></nav><article><h1>Tide tables</h1>` +
			strings.Repeat(`<p>High tide in Miami is at noon, and it matters to sailors who plan around it.</p>`, 12) + `<script>evil()</script></article></body></html>`))
	}))
	defer srv.Close()
	w := NewWeb("")
	w.AllowPrivate = true
	p, err := w.Read(context.Background(), srv.URL)
	if err != nil || p.Title != "Tide tables" || !strings.Contains(p.Text, "High tide") || strings.Contains(p.Text, "evil") {
		t.Errorf("%+v %v", p, err)
	}
}
