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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Glimmer is the model's OpenAI-style gateway.
type Glimmer struct {
	Base              string // http://host:port, without /v1
	Key               string
	Model             string
	HTTP              *http.Client
	RetryDelay        time.Duration // base backoff for pre-stream retries; defaults to 500ms
	StreamIdleTimeout time.Duration // max silence between SSE lines; defaults to 90s
	ResumeAttempts    int           // max mid-stream resume retries after a drop/stall; defaults to 6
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

func waitCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (g *Glimmer) retryDelay() time.Duration {
	if g.RetryDelay > 0 {
		return g.RetryDelay
	}
	return 500 * time.Millisecond
}

func (g *Glimmer) streamIdleTimeout() time.Duration {
	if g.StreamIdleTimeout > 0 {
		return g.StreamIdleTimeout
	}
	return 90 * time.Second
}

func (g *Glimmer) resumeAttempts() int {
	if g.ResumeAttempts > 0 {
		return g.ResumeAttempts
	}
	return 6
}

func responseInputContent(content any) any {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		out := make([]any, 0, len(c))
		for _, item := range c {
			m, ok := item.(map[string]any)
			if !ok {
				out = append(out, item)
				continue
			}
			switch m["type"] {
			case "text":
				out = append(out, map[string]any{"type": "input_text", "text": m["text"]})
			case "image_url":
				u := ""
				switch iu := m["image_url"].(type) {
				case string:
					u = iu
				case map[string]any:
					if s, ok := iu["url"].(string); ok {
						u = s
					}
				}
				if u != "" {
					out = append(out, map[string]any{"type": "input_image", "image_url": u})
				}
			default:
				out = append(out, m)
			}
		}
		return out
	default:
		return content
	}
}

func responseTextContent(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok && (m["type"] == "text" || m["type"] == "input_text" || m["type"] == "output_text") {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	case nil:
		return ""
	default:
		raw, err := json.Marshal(c)
		if err != nil {
			return fmt.Sprint(c)
		}
		return string(raw)
	}
}

func (g *Glimmer) responsesBody(r Request) map[string]any {
	if r.MaxTokens == 0 {
		r.MaxTokens = 16384
	}
	input := make([]any, 0, len(r.Messages))
	for _, m := range r.Messages {
		switch m.Role {
		case "system":
			input = append(input, map[string]any{"type": "message", "role": "system", "content": responseInputContent(m.Content)})
		case "user":
			input = append(input, map[string]any{"type": "message", "role": "user", "content": responseInputContent(m.Content)})
		case "assistant":
			if text := responseTextContent(m.Content); text != "" {
				input = append(input, map[string]any{"type": "message", "role": "assistant", "content": text})
			}
			for _, tc := range m.ToolCalls {
				input = append(input, map[string]any{
					"type":      "function_call",
					"call_id":   tc.ID,
					"name":      tc.Function.Name,
					"arguments": tc.Function.Arguments,
				})
			}
		case "tool":
			input = append(input, map[string]any{
				"type":    "function_call_output",
				"call_id": m.ToolCallID,
				"output":  responseTextContent(m.Content),
			})
		}
	}
	b := map[string]any{
		"model":             g.Model,
		"stream":            true,
		"background":        true,
		"store":             true,
		"max_output_tokens": r.MaxTokens,
		"input":             input,
	}
	if r.Effort != "" {
		b["reasoning"] = map[string]any{"effort": r.Effort}
	}
	if len(r.Tools) > 0 {
		ts := make([]any, 0, len(r.Tools))
		for _, t := range r.Tools {
			ts = append(ts, map[string]any{
				"type":        "function",
				"name":        t.Name,
				"description": t.About,
				"parameters":  t.Params,
			})
		}
		b["tools"] = ts
	}
	return b
}

func (g *Glimmer) post(ctx context.Context, body map[string]any) (*http.Response, error) {
	return g.postPath(ctx, "/v1/chat/completions", body)
}

func (g *Glimmer) postPath(ctx context.Context, path string, body map[string]any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	baseDelay := g.retryDelay()
	waits := [...]time.Duration{baseDelay, baseDelay * 3}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Base+path, bytes.NewReader(raw))
		if err != nil {
			return nil, ErrOffline
		}
		req.Header.Set("Authorization", "Bearer "+g.Key)
		req.Header.Set("Content-Type", "application/json")
		res, err := g.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt < len(waits) {
				g.HTTP.CloseIdleConnections()
				if err := waitCtx(ctx, waits[attempt]); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("%w: %v", ErrOffline, scrub(err))
		}
		if res.StatusCode == http.StatusOK {
			return res, nil
		}
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		res.Body.Close()
		if res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout {
			if attempt < len(waits) {
				g.HTTP.CloseIdleConnections()
				if err := waitCtx(ctx, waits[attempt]); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("%w (%d)", ErrOffline, res.StatusCode)
		}
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		text := strings.TrimSpace(string(msg))
		if json.Unmarshal(msg, &e) == nil && e.Error.Message != "" {
			text = e.Error.Message
		}
		return nil, &APIError{Status: res.StatusCode, Message: g.scrubMsg(text)}
	}
}

// scrub drops the URL and address from a transport error: it is for the log, not people.
func scrub(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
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

func newStreamWatchdog(idle time.Duration, body io.Closer) (reset func(), stop func() bool) {
	var (
		stalled atomic.Bool
		mu      sync.Mutex
		stopped bool
	)
	timer := time.AfterFunc(idle, func() {
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		stalled.Store(true)
		mu.Unlock()
		_ = body.Close()
	})
	reset = func() {
		mu.Lock()
		if !stopped {
			timer.Reset(idle)
		}
		mu.Unlock()
	}
	stop = func() bool {
		mu.Lock()
		stopped = true
		timer.Stop()
		s := stalled.Load()
		mu.Unlock()
		return s
	}
	return reset, stop
}

func (g *Glimmer) scrubMsg(msg string) string {
	msg = strings.TrimSpace(msg)
	if g.Key != "" {
		msg = strings.ReplaceAll(msg, g.Key, "[redacted]")
	}
	if g.Base != "" {
		msg = strings.ReplaceAll(msg, g.Base, "[model]")
	}
	return clip(msg, 500)
}

func streamEndError(stalled bool, scanErr error) error {
	if stalled {
		return errors.New("the connection to the model stalled")
	}
	if scanErr != nil {
		return fmt.Errorf("the connection to the model dropped: %w", scrub(scanErr))
	}
	return errors.New("the model stopped mid-reply without finishing")
}

// Stream runs a request and calls on for every piece. It prefers OpenAI's
// Responses API with background mode, automatic mid-stream resumption, and
// stop-triggered cancellation, falling back to /v1/chat/completions when the
// gateway returns 404 or 405.
func (g *Glimmer) Stream(ctx context.Context, r Request, on func(Delta)) (Finish, error) {
	res, err := g.postPath(ctx, "/v1/responses", g.responsesBody(r))
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusMethodNotAllowed) {
			return g.streamChatCompletions(ctx, r, on)
		}
		return Finish{}, err
	}
	return g.streamResponses(ctx, res, on)
}

type responsesUsage struct {
	InputTokens        int `json:"input_tokens"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokens        int `json:"output_tokens"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

func (g *Glimmer) streamResponses(ctx context.Context, res *http.Response, on func(Delta)) (Finish, error) {
	var (
		responseID        string
		lastSeq           int64 = -1
		callIndexByItemID       = map[string]int{}
		nextCallIdx       int
		sawToolCalls      bool
		fin               Finish
		done              bool
	)
	defer func() {
		if ctx.Err() != nil && responseID != "" && !done {
			g.cancelResponse(responseID)
		}
	}()

	maxResumes := g.resumeAttempts()
	resumeAttempt := 0
	for {
		progressed, stalled, scanErr, evErr := g.readResponsesStream(res.Body, &responseID, &lastSeq, callIndexByItemID, &nextCallIdx, &sawToolCalls, &fin, &done, on, ctx)
		_ = res.Body.Close()

		if done {
			if evErr != nil {
				return fin, evErr
			}
			return fin, nil
		}
		if ctx.Err() != nil {
			return fin, ctx.Err()
		}
		if responseID == "" {
			return fin, streamEndError(stalled, scanErr)
		}
		if progressed {
			resumeAttempt = 0
		}
		var err error
		res, resumeAttempt, err = g.resumeResponse(ctx, responseID, lastSeq, resumeAttempt, maxResumes, stalled, scanErr)
		if err != nil {
			return fin, err
		}
	}
}

func (g *Glimmer) readResponsesStream(
	body io.ReadCloser,
	responseID *string,
	lastSeq *int64,
	callIndexByItemID map[string]int,
	nextCallIdx *int,
	sawToolCalls *bool,
	fin *Finish,
	done *bool,
	on func(Delta),
	ctx context.Context,
) (progressed, stalled bool, scanErr, evErr error) {
	resetWatch, stopWatch := newStreamWatchdog(g.streamIdleTimeout(), body)
	defer stopWatch()

	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	eventType := ""
	for sc.Scan() {
		if ctx.Err() != nil {
			return progressed, false, nil, ctx.Err()
		}
		resetWatch()
		line := sc.Text()
		if line == "" {
			eventType = ""
			continue
		}
		if ev, ok := strings.CutPrefix(line, "event:"); ok {
			eventType = strings.TrimSpace(ev)
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			Type           string `json:"type"`
			SequenceNumber *int64 `json:"sequence_number"`
			Delta          string `json:"delta"`
			ItemID         string `json:"item_id"`
			Item           struct {
				ID        string `json:"id"`
				Type      string `json:"type"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"item"`
			Response struct {
				ID    string          `json:"id"`
				Usage *responsesUsage `json:"usage"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"response"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		kind := ev.Type
		if kind == "" {
			kind = eventType
		}
		if ev.SequenceNumber != nil {
			seq := *ev.SequenceNumber
			if seq <= *lastSeq {
				continue
			}
			*lastSeq = seq
			progressed = true
		}
		if *responseID == "" && ev.Response.ID != "" {
			*responseID = ev.Response.ID
		}
		switch kind {
		case "response.created", "response.in_progress":
			if *responseID == "" && ev.Response.ID != "" {
				*responseID = ev.Response.ID
			}
		case "response.reasoning_text.delta":
			if ev.Delta != "" {
				on(Delta{Think: ev.Delta})
			}
		case "response.output_text.delta":
			if ev.Delta != "" {
				on(Delta{Text: ev.Delta})
			}
		case "response.output_item.added":
			if ev.Item.Type == "function_call" {
				idx, ok := callIndexByItemID[ev.Item.ID]
				if !ok {
					idx = *nextCallIdx
					*nextCallIdx++
					if ev.Item.ID != "" {
						callIndexByItemID[ev.Item.ID] = idx
					}
				}
				*sawToolCalls = true
				if ev.Item.CallID != "" || ev.Item.Name != "" || ev.Item.Arguments != "" {
					on(Delta{Call: &CallDelta{Index: idx, ID: ev.Item.CallID, Name: ev.Item.Name, Args: ev.Item.Arguments}})
				}
			}
		case "response.function_call_arguments.delta":
			idx, ok := callIndexByItemID[ev.ItemID]
			if !ok {
				idx = *nextCallIdx
				*nextCallIdx++
				if ev.ItemID != "" {
					callIndexByItemID[ev.ItemID] = idx
				}
			}
			*sawToolCalls = true
			if ev.Delta != "" {
				on(Delta{Call: &CallDelta{Index: idx, Args: ev.Delta}})
			}
		case "response.completed", "response.incomplete":
			if ev.Response.Usage != nil {
				u := ev.Response.Usage
				fin.Prompt = u.InputTokens
				fin.Cached = u.InputTokensDetails.CachedTokens
				fin.Output = u.OutputTokens
				fin.Reasoning = u.OutputTokensDetails.ReasoningTokens
			}
			switch {
			case kind == "response.incomplete":
				fin.Reason = "length"
			case *sawToolCalls:
				fin.Reason = "tool_calls"
			default:
				fin.Reason = "stop"
			}
			*done = true
			return progressed, false, nil, nil
		case "response.failed":
			msg := ""
			switch {
			case ev.Response.Error != nil && ev.Response.Error.Message != "":
				msg = ev.Response.Error.Message
			case ev.Error != nil && ev.Error.Message != "":
				msg = ev.Error.Message
			case ev.Message != "":
				msg = ev.Message
			default:
				msg = "the model reply failed"
			}
			*done = true
			return progressed, false, nil, &APIError{Status: 500, Message: g.scrubMsg(msg)}
		case "response.cancelled":
			*done = true
			if ctx.Err() != nil {
				return progressed, false, nil, ctx.Err()
			}
			return progressed, false, nil, errors.New("the model reply was cancelled")
		}
	}
	return progressed, stopWatch(), sc.Err(), nil
}

func (g *Glimmer) resumeResponse(ctx context.Context, responseID string, lastSeq int64, attempt, maxResumes int, stalled bool, scanErr error) (*http.Response, int, error) {
	u := g.Base + "/v1/responses/" + url.PathEscape(responseID) + "?stream=true"
	if lastSeq >= 0 {
		u += "&starting_after=" + strconv.FormatInt(lastSeq, 10)
	}
	for attempt < maxResumes {
		delay := g.retryDelay()
		for i := 0; i < attempt && delay < 10*time.Second; i++ {
			delay *= 2
			if delay > 10*time.Second {
				delay = 10 * time.Second
			}
		}
		attempt++
		g.HTTP.CloseIdleConnections()
		if err := waitCtx(ctx, delay); err != nil {
			return nil, attempt, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, attempt, streamEndError(stalled, scanErr)
		}
		req.Header.Set("Authorization", "Bearer "+g.Key)
		req.Header.Set("Accept", "text/event-stream")
		res, err := g.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, attempt, ctx.Err()
			}
			continue
		}
		if res.StatusCode == http.StatusOK {
			return res, attempt, nil
		}
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		_ = res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, attempt, streamEndError(stalled, scanErr)
		}
		if res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout {
			continue
		}
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		text := strings.TrimSpace(string(msg))
		if json.Unmarshal(msg, &e) == nil && e.Error.Message != "" {
			text = e.Error.Message
		}
		return nil, attempt, &APIError{Status: res.StatusCode, Message: g.scrubMsg(text)}
	}
	return nil, attempt, streamEndError(stalled, scanErr)
}

func (g *Glimmer) cancelResponse(responseID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Base+"/v1/responses/"+url.PathEscape(responseID)+"/cancel", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+g.Key)
	res, err := g.HTTP.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	_ = res.Body.Close()
}

func (g *Glimmer) streamChatCompletions(ctx context.Context, r Request, on func(Delta)) (Finish, error) {
	res, err := g.post(ctx, g.body(r, true))
	if err != nil {
		return Finish{}, err
	}
	defer res.Body.Close()
	resetWatch, stopWatch := newStreamWatchdog(g.streamIdleTimeout(), res.Body)
	defer stopWatch()
	var fin Finish
	done := false
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		if ctx.Err() != nil {
			return fin, ctx.Err()
		}
		resetWatch()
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
			return fin, &APIError{Status: 500, Message: g.scrubMsg(ch.Error.Message)}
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
	if !done && stopWatch() {
		return fin, errors.New("the connection to the model stalled")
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
		return ErrOffline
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
