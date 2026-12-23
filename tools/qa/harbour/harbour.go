// Package harbour is a stand-in connector (an MCP server) for tests: one tool
// that reads, one that changes things, one that asks the owner first, a prompt
// and a resource. SignIn puts it behind OAuth.
package harbour

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Mute makes harbours that can't tell of changes.
var Mute bool

var book struct {
	sync.Mutex
	lines []string
}

// Log is what the harbour log says.
func Log() string {
	book.Lock()
	defer book.Unlock()
	return strings.Join(append([]string{"Harbour log"}, book.lines...), "\n")
}

// Write adds a line to it, and tells whoever follows it at srv.
func Write(srv *mcp.Server, line string) {
	book.Lock()
	book.lines = append(book.lines, line)
	book.Unlock()
	_ = srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: "harbour://log"})
}

type pierIn struct {
	Pier string `json:"pier"`
}

func says(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// New makes one, with this many more tools that read.
func New(more int) *mcp.Server {
	caps := &mcp.ServerCapabilities{}
	caps.AddExtension("io.modelcontextprotocol/skills", map[string]any{})
	opts := &mcp.ServerOptions{Capabilities: caps}
	if !Mute {
		opts.SubscribeHandler = func(context.Context, *mcp.SubscribeRequest) error { return nil }
		opts.UnsubscribeHandler = func(context.Context, *mcp.UnsubscribeRequest) error { return nil }
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "harbour", Version: "1"}, opts)
	addSkills(srv)
	srv.AddResource(&mcp.Resource{Name: "log", Title: "Harbour log", URI: "harbour://log"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "harbour://log", Text: Log()}}}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "pier_status", Description: "Is a pier open?", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(_ context.Context, _ *mcp.CallToolRequest, a pierIn) (*mcp.CallToolResult, any, error) {
		return says(a.Pier + " is open"), nil, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "close_pier", Title: "Close a pier"}, func(_ context.Context, _ *mcp.CallToolRequest, a pierIn) (*mcp.CallToolResult, any, error) {
		return says(a.Pier + " is now closed"), nil, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "book", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, r *mcp.CallToolRequest, a pierIn) (*mcp.CallToolResult, any, error) {
		e, err := r.Session.Elicit(ctx, &mcp.ElicitParams{Message: "For how long?", RequestedSchema: json.RawMessage(`{"type":"object","properties":{"nights":{"type":"integer","title":"Nights","default":2},"side":{"type":"string","enum":["port","starboard"]},"dog":{"type":"boolean"}},"required":["side"]}`)})
		if err != nil {
			return nil, nil, err
		}
		return says(fmt.Sprintf("%s %v", e.Action, e.Content["nights"])), nil, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "stow", Title: "Stow cargo", Description: "Keeps a file and gives back its label", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(_ context.Context, _ *mcp.CallToolRequest, a struct {
		Data string `json:"data"`
		Note string `json:"note,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		b, err := base64.StdEncoding.DecodeString(a.Data)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("Stowed %d bytes. %s", len(b), a.Note)},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "harbour://cargo/label.csv", MIMEType: "text/csv", Blob: []byte("bytes,berth\n" + fmt.Sprint(len(b)) + ",9\n")}}}}, nil, nil
	})
	srv.AddResourceTemplate(&mcp.ResourceTemplate{Name: "tide table", URITemplate: "harbour://tides/{month}"}, func(_ context.Context, r *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: r.Params.URI, Text: "High at noon."}}}, nil
	})
	for i := range more {
		mcp.AddTool(srv, &mcp.Tool{Name: fmt.Sprintf("tide_%d", i), Description: "Tides of month " + fmt.Sprint(i), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return says("high"), nil, nil
		})
	}
	srv.AddPrompt(&mcp.Prompt{Name: "log_entry", Title: "Log entry", Arguments: []*mcp.PromptArgument{{Name: "day", Required: true}}}, func(_ context.Context, r *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: "Write the log for " + r.Params.Arguments["day"]}}}}, nil
	})
	srv.AddResource(&mcp.Resource{Name: "rules.md", URI: "harbour://rules.md"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "harbour://rules.md", Text: "No wake."}}}, nil
	})
	return srv
}

// Handler serves one over HTTP to requests that ok accepts.
func Handler(srv *mcp.Server, ok func(*http.Request) bool) http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok(r) {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// SignIn is a connector behind OAuth, with its own sign-in server. base gives
// its address, tokens last for so many seconds until they are renewed, and
// count is how many it has given out.
func SignIn(base func() string, lasts int) (serve http.Handler, count *int) {
	mux := http.NewServeMux()
	n := new(int)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return New(0) }, nil)
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Authorization"); a != fmt.Sprint("Bearer t", *n) {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base()+`/.well-known/oauth-protected-resource"`)
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"resource": base() + "/mcp", "authorization_servers": []string{base()}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"issuer": base(), "authorization_endpoint": base() + "/authorize", "token_endpoint": base() + "/token", "registration_endpoint": base() + "/register",
			"response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		in["client_id"] = "glimmer-1"
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(in)
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {"c0de"}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "glimmer-1" || r.Form.Get("grant_type") == "authorization_code" && (r.Form.Get("code") != "c0de" || r.Form.Get("code_verifier") == "") {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		left := lasts
		if r.Form.Get("grant_type") == "refresh_token" {
			if r.Form.Get("refresh_token") != "again" {
				http.Error(w, `{"error":"invalid_grant"}`, 400)
				return
			}
			left = 3600
		}
		*n++
		reply(w, map[string]any{"access_token": fmt.Sprint("t", *n), "token_type": "Bearer", "expires_in": left, "refresh_token": "again"})
	})
	return mux, n
}
