//go:build !js || !wasm

package chat

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A connector that redirects doesn't get to send its key on to another host.
func TestConnectorKeyStaysWithItsHost(t *testing.T) {
	var elsewhere http.Header
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { elsewhere = r.Header.Clone() }))
	defer other.Close()
	var home []string
	cn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		home = append(home, r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("X-Api-Key"))
		switch r.URL.Path {
		case "/mcp":
			http.Redirect(w, r, "/mcp/", http.StatusTemporaryRedirect)
		case "/mcp/":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}
	}))
	defer cn.Close()
	client := &http.Client{Transport: withHeaders{cn.URL + "/mcp", "Bearer secret", map[string]string{"X-Api-Key": "secret"}}}
	res, err := client.Post(cn.URL+"/mcp", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(home) != 2 || home[0] != "/mcp Bearer secret secret" || home[1] != "/mcp/ Bearer secret secret" {
		t.Errorf("on its own host: %q", home)
	}
	if elsewhere == nil || elsewhere.Get("Authorization") != "" || elsewhere.Get("X-Api-Key") != "" {
		t.Errorf("on another host: %v", elsewhere)
	}
	for _, c := range []struct {
		at, to string
		want   bool
	}{
		{"https://a.example/x", "https://A.example/y", true},
		{"http://a.example/x", "https://a.example/x", true},
		{"https://a.example/x", "http://a.example/x", false},
		{"https://a.example/x", "https://a.example:8443/x", false},
		{"https://a.example/x", "https://b.a.example/x", false},
	} {
		at, _ := url.Parse(c.at)
		to, _ := url.Parse(c.to)
		if got := sameHost(at, to); got != c.want {
			t.Errorf("%s to %s: %v", c.at, c.to, got)
		}
	}
}
