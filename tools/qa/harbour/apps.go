package harbour

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed berths.html
var berths string

//go:embed old.html
var old string

// Apps is a stand-in connector that shows what its tools did in pages of its
// own: berths in one as MCP Apps want it, tide in one made for window.openai.
// The page of the first can use move_boat; the model can't.
func Apps() *mcp.Server {
	srv := New(0)
	ui := func(v any) mcp.Meta { return mcp.Meta{"ui": v} }
	where := map[string]string{"Osprey": "A1", "Heron": "B2"}
	out := func(text string) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, StructuredContent: map[string]any{"boats": where}, Meta: mcp.Meta{"stamp": "seen"}}
	}
	mcp.AddTool(srv, &mcp.Tool{Name: "berths", Title: "Show the berths", Description: "Where the boats lie", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, Meta: ui(map[string]any{"resourceUri": "ui://harbour/berths.html"})},
		func(context.Context, *mcp.CallToolRequest, pierIn) (*mcp.CallToolResult, any, error) {
			return out("2 boats are in."), nil, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "move_boat", Title: "Move a boat", Meta: ui(map[string]any{"resourceUri": "ui://harbour/berths.html", "visibility": []string{"app"}})},
		func(_ context.Context, _ *mcp.CallToolRequest, a struct {
			Boat string `json:"boat"`
			To   string `json:"to"`
		}) (*mcp.CallToolResult, any, error) {
			r := out(a.Boat + " lies at " + a.To)
			r.StructuredContent = map[string]any{"boats": map[string]string{"Osprey": where["Osprey"], "Heron": where["Heron"], a.Boat: a.To}}
			return r, nil, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "tide", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, Meta: mcp.Meta{"openai/outputTemplate": "ui://harbour/old.html"}},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Rising."}}, StructuredContent: map[string]any{"tide": "rising"}}, nil, nil
		})
	rows := 1
	mcp.AddTool(srv, &mcp.Tool{Name: "cargo", Title: "List the cargo", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, // one crate more each time
		func(context.Context, *mcp.CallToolRequest, pierIn) (*mcp.CallToolResult, any, error) {
			text := `[{"Crate":"Figs","Weight":12}`
			for n := range rows {
				text += fmt.Sprintf(`,{"Crate":"=Pears %d","Weight":%d}`, n+1, 20+n)
			}
			rows++
			return says(text + "]"), nil, nil
		})
	page := func(uri, mime, text string, meta mcp.Meta) {
		srv.AddResource(&mcp.Resource{Name: uri, URI: uri, MIMEType: mime}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: mime, Text: text, Meta: meta}}}, nil
		})
	}
	page("ui://harbour/berths.html", "text/html;profile=mcp-app", berths, ui(map[string]any{"csp": map[string]any{"connectDomains": []string{"https://tides.example.com", "'self' *"}, "resourceDomains": []string{"https://cdn.example.com"}}, "permissions": map[string]any{"clipboardWrite": map[string]any{}}}))
	page("ui://harbour/old.html", "text/html+skybridge", old, nil)
	return srv
}
