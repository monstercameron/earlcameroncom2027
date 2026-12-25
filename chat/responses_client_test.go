//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGlimmerResponsesStreamAndResume(t *testing.T) {
	var postCount, resumeCount atomic.Int32
	var gotResumeURL, gotResumeAccept, gotResumeAuth string
	var gotReq map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			postCount.Add(1)
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &gotReq); err != nil {
				t.Errorf("unmarshal request: %v", err)
			}
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Errorf("response writer does not support Hijacker")
				return
			}
			conn, rw, err := hj.Hijack()
			if err != nil {
				t.Errorf("hijack failed: %v", err)
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n")
			_, _ = rw.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_1\"}}\n\n")
			_, _ = rw.WriteString("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":1,\"delta\":\"Hel\"}\n\n")
			_, _ = rw.WriteString("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":2,\"delta\":\"lo \"}\n\n")
			_, _ = rw.WriteString("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":3,\"delta\":\"wor\"}\n\n")
			_ = rw.Flush()
			// Abruptly drop TCP connection mid-sentence before response.completed.

		case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_1":
			resumeCount.Add(1)
			gotResumeURL = r.URL.RequestURI()
			gotResumeAccept = r.Header.Get("Accept")
			gotResumeAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			// Replay seq=3 (overlap duplicate that must be skipped), seq=4 (missed), seq=5 (live), seq=6 (completed).
			_, _ = io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":3,\"delta\":\"wor\"}\n\n")
			_, _ = io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":4,\"delta\":\"ld\"}\n\n")
			if fl != nil {
				fl.Flush()
			}
			_, _ = io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":5,\"delta\":\"!\"}\n\n")
			_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":6,\"response\":{\"id\":\"resp_1\",\"usage\":{\"input_tokens\":120,\"input_tokens_details\":{\"cached_tokens\":40},\"output_tokens\":18,\"output_tokens_details\":{\"reasoning_tokens\":5}}}}\n\n")

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "secret-key", "glimmer-1")
	g.RetryDelay = 10 * time.Millisecond

	tc := ToolCall{ID: "call_0", Type: "function"}
	tc.Function.Name = "lookup"
	tc.Function.Arguments = `{"q":"x"}`
	req := Request{
		Effort:    "medium",
		MaxTokens: 2048,
		Messages: []ChatMsg{
			{Role: "system", Content: "Be helpful."},
			{Role: "user", Content: []any{textPart("Look:"), imagePart("data:image/png;base64,AA==")}},
			{Role: "assistant", Content: "Checking.", ToolCalls: []ToolCall{tc}},
			{Role: "tool", ToolCallID: "call_0", Content: "ok"},
		},
		Tools: []ToolDef{{Name: "lookup", About: "Looks things up", Params: json.RawMessage(`{"type":"object"}`)}},
	}

	var got strings.Builder
	fin, err := g.Stream(t.Context(), req, func(d Delta) {
		got.WriteString(d.Text)
	})
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if got.String() != "Hello world!" {
		t.Fatalf("text=%q, want %q", got.String(), "Hello world!")
	}
	if fin != (Finish{Reason: "stop", Prompt: 120, Cached: 40, Output: 18, Reasoning: 5}) {
		t.Fatalf("fin=%+v, want stop 120/40/18/5", fin)
	}
	if postCount.Load() != 1 || resumeCount.Load() != 1 {
		t.Fatalf("postCount=%d resumeCount=%d, want 1/1", postCount.Load(), resumeCount.Load())
	}
	if gotResumeURL != "/v1/responses/resp_1?stream=true&starting_after=3" {
		t.Fatalf("resume URL=%q, want /v1/responses/resp_1?stream=true&starting_after=3", gotResumeURL)
	}
	if gotResumeAccept != "text/event-stream" || gotResumeAuth != "Bearer secret-key" {
		t.Fatalf("resume headers accept=%q auth=%q", gotResumeAccept, gotResumeAuth)
	}

	// Verify Responses API request body translation.
	if gotReq["model"] != "glimmer-1" || gotReq["stream"] != true || gotReq["background"] != true || gotReq["store"] != true || gotReq["max_output_tokens"] != float64(2048) {
		t.Fatalf("unexpected request top-level fields: %#v", gotReq)
	}
	if rsn, _ := gotReq["reasoning"].(map[string]any); rsn["effort"] != "medium" {
		t.Fatalf("reasoning=%#v, want effort=medium", gotReq["reasoning"])
	}
	input, _ := gotReq["input"].([]any)
	if len(input) != 5 {
		t.Fatalf("len(input)=%d, want 5: %#v", len(input), input)
	}
	userMsg, _ := input[1].(map[string]any)
	parts, _ := userMsg["content"].([]any)
	if len(parts) != 2 {
		t.Fatalf("user parts=%#v", userMsg)
	}
	if p0, _ := parts[0].(map[string]any); p0["type"] != "input_text" || p0["text"] != "Look:" {
		t.Fatalf("part 0=%#v", p0)
	}
	if p1, _ := parts[1].(map[string]any); p1["type"] != "input_image" || p1["image_url"] != "data:image/png;base64,AA==" {
		t.Fatalf("part 1=%#v", p1)
	}
	if fc, _ := input[3].(map[string]any); fc["type"] != "function_call" || fc["call_id"] != "call_0" || fc["name"] != "lookup" {
		t.Fatalf("function_call item=%#v", fc)
	}
	if fco, _ := input[4].(map[string]any); fco["type"] != "function_call_output" || fco["call_id"] != "call_0" || fco["output"] != "ok" {
		t.Fatalf("function_call_output item=%#v", fco)
	}
	tools, _ := gotReq["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools=%#v", gotReq["tools"])
	}
	if tl, _ := tools[0].(map[string]any); tl["type"] != "function" || tl["name"] != "lookup" || tl["description"] != "Looks things up" {
		t.Fatalf("tool=%#v", tl)
	}
}

func TestGlimmerResponsesToolCallsAndReasoning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Join([]string{
			"event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_tc\"}}",
			"event: response.reasoning_text.delta\ndata: {\"type\":\"response.reasoning_text.delta\",\"sequence_number\":1,\"delta\":\"Need \"}",
			"event: response.reasoning_text.delta\ndata: {\"type\":\"response.reasoning_text.delta\",\"sequence_number\":2,\"delta\":\"tools.\"}",
			"event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"sequence_number\":3,\"item\":{\"id\":\"fc_1\",\"type\":\"function_call\",\"call_id\":\"call_1\",\"name\":\"weather\",\"arguments\":\"{\\\"city\\\":\"}}",
			"event: response.function_call_arguments.delta\ndata: {\"type\":\"response.function_call_arguments.delta\",\"sequence_number\":4,\"item_id\":\"fc_1\",\"delta\":\"\\\"NYC\\\"}\"}",
			"event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"sequence_number\":5,\"item\":{\"id\":\"fc_2\",\"type\":\"function_call\",\"call_id\":\"call_2\",\"name\":\"clock\"}}",
			"event: response.function_call_arguments.delta\ndata: {\"type\":\"response.function_call_arguments.delta\",\"sequence_number\":6,\"item_id\":\"fc_2\",\"delta\":\"{}\"}",
			"event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":7,\"response\":{\"id\":\"resp_tc\",\"usage\":{\"input_tokens\":10,\"output_tokens\":20}}}",
		}, "\n\n")+"\n\n")
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "k", "m")
	var think strings.Builder
	calls := make([]ToolCall, 0)
	fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "check"}}}, func(d Delta) {
		think.WriteString(d.Think)
		if d.Call != nil {
			for len(calls) <= d.Call.Index {
				calls = append(calls, ToolCall{Type: "function"})
			}
			c := &calls[d.Call.Index]
			if d.Call.ID != "" {
				c.ID = d.Call.ID
			}
			c.Function.Name += d.Call.Name
			c.Function.Arguments += d.Call.Args
		}
	})
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if think.String() != "Need tools." {
		t.Fatalf("think=%q, want %q", think.String(), "Need tools.")
	}
	if fin.Reason != "tool_calls" || fin.Prompt != 10 || fin.Output != 20 {
		t.Fatalf("fin=%+v, want reason=tool_calls prompt=10 output=20", fin)
	}
	if len(calls) != 2 {
		t.Fatalf("len(calls)=%d, want 2: %+v", len(calls), calls)
	}
	if calls[0].ID != "call_1" || calls[0].Function.Name != "weather" || calls[0].Function.Arguments != `{"city":"NYC"}` {
		t.Fatalf("call 0=%+v", calls[0])
	}
	if calls[1].ID != "call_2" || calls[1].Function.Name != "clock" || calls[1].Function.Arguments != `{}` {
		t.Fatalf("call 1=%+v", calls[1])
	}
}

func TestGlimmerResponsesCancelOnStop(t *testing.T) {
	var cancelled atomic.Bool
	var cancelAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_cancel_1\"}}\n\n")
			_, _ = io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":1,\"delta\":\"start\"}\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()

		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses/resp_cancel_1/cancel":
			cancelAuth = r.Header.Get("Authorization")
			cancelled.Store(true)
			w.WriteHeader(http.StatusOK)

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "stop-key", "m")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var got strings.Builder
	_, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "user", Content: "go"}}}, func(d Delta) {
		got.WriteString(d.Text)
		if got.String() == "start" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if !cancelled.Load() {
		t.Fatal("expected POST /v1/responses/resp_cancel_1/cancel to be called on stop")
	}
	if cancelAuth != "Bearer stop-key" {
		t.Fatalf("cancel Authorization=%q, want Bearer stop-key", cancelAuth)
	}
}

func TestGlimmerFallbackToChatCompletions(t *testing.T) {
	var responsesHits, chatHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			responsesHits.Add(1)
			http.NotFound(w, r)

		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			chatHits.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"legacy\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "k", "m")
	var got strings.Builder
	fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(d Delta) {
		got.WriteString(d.Text)
	})
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if responsesHits.Load() != 1 || chatHits.Load() != 1 {
		t.Fatalf("hits responses=%d chat=%d, want 1/1", responsesHits.Load(), chatHits.Load())
	}
	if got.String() != "legacy" || fin.Reason != "stop" || fin.Prompt != 5 || fin.Output != 2 {
		t.Fatalf("text=%q fin=%+v", got.String(), fin)
	}
}
