//go:build !js || !wasm

// Package chat is the private chat page's server side: conversations in
// SQLite, the connection to Earl's own model (Glimmer), the tools it can use,
// and replies that run on the server whether or not a tab is watching.
// Server-only.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Glimmer is the model's OpenAI-style gateway.
type Glimmer struct {
	Base  string // http://host:port, without /v1
	Key   string
	Model string
	HTTP  *http.Client
}

// NewGlimmer returns a client with no overall timeout (replies run for
// minutes) but a short one for connecting, so an offline PC shows at once.
func NewGlimmer(base, key, model string) *Glimmer {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 6 * time.Second, KeepAlive: 20 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Minute, // a very long prompt is read before the first byte
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Glimmer{Base: strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1"), Key: key, Model: model, HTTP: &http.Client{Transport: tr}}
}

// ChatMsg is one message in the model's format. Content is a string or a
// list of parts.
type ChatMsg struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ToolDef describes a tool to the model. Params is a JSON schema.
type ToolDef struct {
	Name, About string
	Params      json.RawMessage
}

// Part helpers for messages with images.
func textPart(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
func imagePart(dataURL string) map[string]any {
	return map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURL}}
}

// Request is one call to the model.
type Request struct {
	Messages  []ChatMsg
	Tools     []ToolDef
	Effort    string // none, low, medium, high or xhigh
	MaxTokens int
}

// Delta is a piece of a streamed reply.
type Delta struct {
	Think, Text string
	Call        *CallDelta
}

// CallDelta is a piece of a tool call; Index says which one.
type CallDelta struct {
	Index          int
	ID, Name, Args string
}

// Finish is how a call ended.
type Finish struct {
	Reason                            string // stop, length or tool_calls
	Prompt, Cached, Output, Reasoning int
}

// ErrOffline means the model server can't be reached.
var ErrOffline = errors.New("the model server can't be reached")

// APIError is a refusal from the gateway.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("the model server said %d: %s", e.Status, e.Message)
}

func (g *Glimmer) body(r Request, stream bool) map[string]any {
	if r.MaxTokens == 0 {
		r.MaxTokens = 16384
	}
	b := map[string]any{"model": g.Model, "messages": r.Messages, "max_tokens": r.MaxTokens, "stream": stream}
	if r.Effort != "" {
		b["reasoning_effort"] = r.Effort
	}
	if stream {
		b["stream_options"] = map[string]any{"include_usage": true}
	}
	if len(r.Tools) > 0 {
		var ts []any
		for _, t := range r.Tools {
			ts = append(ts, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.About, "parameters": t.Params}})
		}
		b["tools"] = ts
	}
	return b
}

func (g *Glimmer) post(ctx context.Context, body map[string]any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Base+"/v1/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := g.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrOffline, scrub(err))
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		text := strings.TrimSpace(string(msg))
		if json.Unmarshal(msg, &e) == nil && e.Error.Message != "" {
			text = e.Error.Message
		}
		if res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout {
			return nil, fmt.Errorf("%w (%d)", ErrOffline, res.StatusCode)
		}
		return nil, &APIError{Status: res.StatusCode, Message: text}
	}
	return res, nil
}

// scrub drops the address from a dial error: it is for the log, not people.
func scrub(err error) error {
	var op *net.OpError
	if errors.As(err, &op) {
		return op.Err
	}
	return err
}

type usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
	In         struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	Out struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// Stream runs a request and calls on for every piece.
func (g *Glimmer) Stream(ctx context.Context, r Request, on func(Delta)) (Finish, error) {
	res, err := g.post(ctx, g.body(r, true))
	if err != nil {
		return Finish{}, err
	}
	defer res.Body.Close()
	var fin Finish
	done := false
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			done = true
			break
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning_content"`
					Calls     []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				Finish string `json:"finish_reason"`
			} `json:"choices"`
			Usage *usage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue
		}
		if ch.Error != nil {
			return fin, &APIError{Status: 500, Message: ch.Error.Message}
		}
		if ch.Usage != nil {
			fin.Prompt, fin.Cached, fin.Output, fin.Reasoning = ch.Usage.Prompt, ch.Usage.In.Cached, ch.Usage.Completion, ch.Usage.Out.Reasoning
		}
		for _, c := range ch.Choices {
			if c.Delta.Reasoning != "" || c.Delta.Content != "" {
				on(Delta{Think: c.Delta.Reasoning, Text: c.Delta.Content})
			}
			for _, t := range c.Delta.Calls {
				on(Delta{Call: &CallDelta{Index: t.Index, ID: t.ID, Name: t.Function.Name, Args: t.Function.Arguments}})
			}
			if c.Finish != "" {
				fin.Reason, done = c.Finish, true
			}
		}
	}
	if ctx.Err() != nil {
		return fin, ctx.Err()
	}
	if err := sc.Err(); err != nil {
		return fin, fmt.Errorf("the connection to the model dropped: %w", scrub(err))
	}
	if !done {
		return fin, errors.New("the model stopped mid-reply without finishing")
	}
	return fin, nil
}

// Ask runs a short request and returns its text, for titles and the like.
//
// The model thinks a little even when it is told not to, so there is room
// for that besides maxTokens.
func (g *Glimmer) Ask(ctx context.Context, effort, system, user string, maxTokens int) (string, error) {
	maxTokens += 1500
	var out strings.Builder
	_, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "system", Content: system}, {Role: "user", Content: user}}, Effort: effort, MaxTokens: maxTokens},
		func(d Delta) { out.WriteString(d.Text) })
	return strings.TrimSpace(out.String()), err
}

// Healthy reports whether the gateway answers.
func (g *Glimmer) Healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.Base+"/v1/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Key)
	res, err := g.HTTP.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return errors.New("the model server refused the key")
	}
	if res.StatusCode != http.StatusOK {
		return ErrOffline
	}
	return nil
}
