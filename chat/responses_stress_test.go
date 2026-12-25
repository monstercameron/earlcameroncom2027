//go:build !js || !wasm

package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sseEvent struct {
	seq   int64
	event string
	data  string
}

func makeDeltaEvent(seq int64, kind, delta string) sseEvent {
	b, _ := json.Marshal(map[string]any{
		"type":            kind,
		"sequence_number": seq,
		"delta":           delta,
	})
	return sseEvent{seq: seq, event: kind, data: string(b)}
}

func makeCreatedEvent(seq int64, id string) sseEvent {
	b, _ := json.Marshal(map[string]any{
		"type":            "response.created",
		"sequence_number": seq,
		"response":        map[string]any{"id": id},
	})
	return sseEvent{seq: seq, event: "response.created", data: string(b)}
}

func makeItemAddedEvent(seq int64, itemID, callID, name, args string) sseEvent {
	b, _ := json.Marshal(map[string]any{
		"type":            "response.output_item.added",
		"sequence_number": seq,
		"item": map[string]any{
			"id":        itemID,
			"type":      "function_call",
			"call_id":   callID,
			"name":      name,
			"arguments": args,
		},
	})
	return sseEvent{seq: seq, event: "response.output_item.added", data: string(b)}
}

func makeArgsDeltaEvent(seq int64, itemID, delta string) sseEvent {
	b, _ := json.Marshal(map[string]any{
		"type":            "response.function_call_arguments.delta",
		"sequence_number": seq,
		"item_id":         itemID,
		"delta":           delta,
	})
	return sseEvent{seq: seq, event: "response.function_call_arguments.delta", data: string(b)}
}

func makeCompletedEvent(seq int64, kind, id string, inTok, cached, outTok, reasonTok int) sseEvent {
	b, _ := json.Marshal(map[string]any{
		"type":            kind,
		"sequence_number": seq,
		"response": map[string]any{
			"id": id,
			"usage": map[string]any{
				"input_tokens":          inTok,
				"input_tokens_details":  map[string]any{"cached_tokens": cached},
				"output_tokens":         outTok,
				"output_tokens_details": map[string]any{"reasoning_tokens": reasonTok},
			},
		},
	})
	return sseEvent{seq: seq, event: kind, data: string(b)}
}

func writeSSEFrame(w io.Writer, ev sseEvent) error {
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.event, ev.data)
	return err
}

func hijackSSE(t *testing.T, w http.ResponseWriter) (net.Conn, *bufio.ReadWriter, bool) {
	t.Helper()
	hj, ok := w.(http.Hijacker)
	if !ok {
		t.Errorf("response writer does not implement http.Hijacker")
		return nil, nil, false
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		t.Errorf("hijack failed: %v", err)
		return nil, nil, false
	}
	_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n")
	return conn, rw, true
}

func forceDropConn(conn net.Conn) {
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
	_ = conn.Close()
}

type callCollector struct {
	think strings.Builder
	text  strings.Builder
	calls []ToolCall
}

func (c *callCollector) on(d Delta) {
	c.think.WriteString(d.Think)
	c.text.WriteString(d.Text)
	if d.Call != nil {
		for len(c.calls) <= d.Call.Index {
			c.calls = append(c.calls, ToolCall{Type: "function"})
		}
		tc := &c.calls[d.Call.Index]
		if d.Call.ID != "" {
			tc.ID = d.Call.ID
		}
		tc.Function.Name += d.Call.Name
		tc.Function.Arguments += d.Call.Args
	}
}

func TestGlimmerResponsesMultiDropChaos(t *testing.T) {
	events := []sseEvent{
		makeCreatedEvent(0, "resp_chaos_4"),
		// Reasoning (seq 1..4) — drop after seq 2
		makeDeltaEvent(1, "response.reasoning_text.delta", "Step 1: "),
		makeDeltaEvent(2, "response.reasoning_text.delta", "analyze "),
		makeDeltaEvent(3, "response.reasoning_text.delta", "request and "),
		makeDeltaEvent(4, "response.reasoning_text.delta", "call tools."),
		// Text (seq 5..8) — drop after seq 6
		makeDeltaEvent(5, "response.output_text.delta", "Checking "),
		makeDeltaEvent(6, "response.output_text.delta", "weather "),
		makeDeltaEvent(7, "response.output_text.delta", "and time "),
		makeDeltaEvent(8, "response.output_text.delta", "now.\n"),
		// Tool calls (seq 9..16) — drop after seq 13 (mid tool-call JSON args)
		makeItemAddedEvent(9, "fc_1", "call_w", "get_weather", `{"city":`),
		makeArgsDeltaEvent(10, "fc_1", `"San `),
		makeArgsDeltaEvent(11, "fc_1", `Francisco",`),
		makeItemAddedEvent(12, "fc_2", "call_t", "get_time", ""),
		makeArgsDeltaEvent(13, "fc_1", `"units":"`),
		makeArgsDeltaEvent(14, "fc_1", `metric"}`),
		makeArgsDeltaEvent(15, "fc_2", `{"tz":"America/`),
		makeArgsDeltaEvent(16, "fc_2", `Los_Angeles"}`),
		// Drop right after seq 16 (before response.completed seq 17)
		makeCompletedEvent(17, "response.completed", "resp_chaos_4", 345, 120, 88, 19),
	}

	// Cut points on each connection (inclusive last seq emitted before forced TCP drop).
	dropAfter := []int64{2, 6, 13, 16}
	var (
		mu          sync.Mutex
		connIdx     int
		postCount   int
		resumeCount int
		gotAfter    []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			postCount++
			idx := connIdx
			connIdx++
			mu.Unlock()

			conn, rw, ok := hijackSSE(t, w)
			if !ok {
				return
			}
			cut := dropAfter[idx]
			for _, ev := range events {
				if ev.seq > cut {
					break
				}
				_ = writeSSEFrame(rw, ev)
			}
			_ = rw.Flush()
			forceDropConn(conn)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_chaos_4":
			resumeCount++
			afterStr := r.URL.Query().Get("starting_after")
			gotAfter = append(gotAfter, afterStr)
			after, _ := strconv.ParseInt(afterStr, 10, 64)
			idx := connIdx
			connIdx++
			mu.Unlock()

			// Replay 2 overlapping duplicate events (seq <= after) on every reconnect.
			startSeq := after - 1
			if startSeq < 0 {
				startSeq = 0
			}
			if idx < len(dropAfter) {
				conn, rw, ok := hijackSSE(t, w)
				if !ok {
					return
				}
				cut := dropAfter[idx]
				for _, ev := range events {
					if ev.seq < startSeq {
						continue
					}
					if ev.seq > cut {
						break
					}
					_ = writeSSEFrame(rw, ev)
				}
				_ = rw.Flush()
				forceDropConn(conn)
				return
			}

			w.Header().Set("Content-Type", "text/event-stream")
			for _, ev := range events {
				if ev.seq < startSeq {
					continue
				}
				_ = writeSSEFrame(w, ev)
			}

		default:
			mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "chaos-secret", "glimmer-1")
	g.RetryDelay = 10 * time.Millisecond
	g.StreamIdleTimeout = 5 * time.Second
	g.ResumeAttempts = 6

	var col callCollector
	fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "go"}}}, col.on)
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}

	wantThink := "Step 1: analyze request and call tools."
	wantText := "Checking weather and time now.\n"
	if col.think.String() != wantThink {
		t.Fatalf("think=%q, want %q", col.think.String(), wantThink)
	}
	if col.text.String() != wantText {
		t.Fatalf("text=%q, want %q", col.text.String(), wantText)
	}
	if len(col.calls) != 2 {
		t.Fatalf("len(calls)=%d, want 2: %+v", len(col.calls), col.calls)
	}
	if col.calls[0].ID != "call_w" || col.calls[0].Function.Name != "get_weather" || col.calls[0].Function.Arguments != `{"city":"San Francisco","units":"metric"}` {
		t.Fatalf("call[0]=%+v", col.calls[0])
	}
	if col.calls[1].ID != "call_t" || col.calls[1].Function.Name != "get_time" || col.calls[1].Function.Arguments != `{"tz":"America/Los_Angeles"}` {
		t.Fatalf("call[1]=%+v", col.calls[1])
	}
	wantFin := Finish{Reason: "tool_calls", Prompt: 345, Cached: 120, Output: 88, Reasoning: 19}
	if fin != wantFin {
		t.Fatalf("fin=%+v, want %+v", fin, wantFin)
	}
	if postCount != 1 || resumeCount != 4 {
		t.Fatalf("postCount=%d resumeCount=%d, want 1/4", postCount, resumeCount)
	}
	wantAfter := []string{"2", "6", "13", "16"}
	if strings.Join(gotAfter, ",") != strings.Join(wantAfter, ",") {
		t.Fatalf("starting_after sequence=%v, want %v", gotAfter, wantAfter)
	}
}

func TestGlimmerResponsesSilentBlackholeWatchdogResume(t *testing.T) {
	var (
		postCount   atomic.Int32
		resumeCount atomic.Int32
		gotURI      atomic.Value
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			postCount.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_stall_1"))
			_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "A"))
			_ = writeSSEFrame(w, makeDeltaEvent(2, "response.output_text.delta", "B"))
			_ = writeSSEFrame(w, makeDeltaEvent(3, "response.output_text.delta", "C"))
			if fl != nil {
				fl.Flush()
			}
			// Silent WireGuard blackhole: keep socket open with zero bytes until client closes.
			<-r.Context().Done()

		case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_stall_1":
			resumeCount.Add(1)
			gotURI.Store(r.URL.RequestURI())
			w.Header().Set("Content-Type", "text/event-stream")
			// Replay seq=3 duplicate plus remaining deltas and completion.
			_ = writeSSEFrame(w, makeDeltaEvent(3, "response.output_text.delta", "C"))
			_ = writeSSEFrame(w, makeDeltaEvent(4, "response.output_text.delta", "D"))
			_ = writeSSEFrame(w, makeDeltaEvent(5, "response.output_text.delta", "E"))
			_ = writeSSEFrame(w, makeCompletedEvent(6, "response.completed", "resp_stall_1", 10, 0, 5, 0))

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "k", "m")
	g.StreamIdleTimeout = 80 * time.Millisecond
	g.RetryDelay = 10 * time.Millisecond

	start := time.Now()
	var got strings.Builder
	fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "ping"}}}, func(d Delta) {
		got.WriteString(d.Text)
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if got.String() != "ABCDE" {
		t.Fatalf("text=%q, want ABCDE", got.String())
	}
	if fin != (Finish{Reason: "stop", Prompt: 10, Output: 5}) {
		t.Fatalf("fin=%+v", fin)
	}
	if postCount.Load() != 1 || resumeCount.Load() != 1 {
		t.Fatalf("postCount=%d resumeCount=%d, want 1/1", postCount.Load(), resumeCount.Load())
	}
	if uri, _ := gotURI.Load().(string); uri != "/v1/responses/resp_stall_1?stream=true&starting_after=3" {
		t.Fatalf("resume URI=%q, want /v1/responses/resp_stall_1?stream=true&starting_after=3", uri)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("stall recovery took too long: %v", elapsed)
	}
}

func TestGlimmerResponsesResumeOutageAndCounterReset(t *testing.T) {
	t.Run("503_and_drop_then_recover", func(t *testing.T) {
		var resumeHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
				conn, rw, ok := hijackSSE(t, w)
				if !ok {
					return
				}
				_ = writeSSEFrame(rw, makeCreatedEvent(0, "resp_outage"))
				_ = writeSSEFrame(rw, makeDeltaEvent(1, "response.output_text.delta", "part1-"))
				_ = rw.Flush()
				forceDropConn(conn)

			case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_outage":
				hit := resumeHits.Add(1)
				if hit <= 2 {
					hj, ok := w.(http.Hijacker)
					if !ok {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					conn, rw, err := hj.Hijack()
					if err != nil {
						return
					}
					_, _ = rw.WriteString("HTTP/1.1 503 Service Unavailable\r\nContent-Length: 4\r\nConnection: close\r\n\r\nbusy")
					_ = rw.Flush()
					forceDropConn(conn)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_ = writeSSEFrame(w, makeDeltaEvent(2, "response.output_text.delta", "part2"))
				_ = writeSSEFrame(w, makeCompletedEvent(3, "response.completed", "resp_outage", 20, 5, 10, 2))

			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		g.RetryDelay = 10 * time.Millisecond
		g.ResumeAttempts = 4

		var got strings.Builder
		fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(d Delta) {
			got.WriteString(d.Text)
		})
		if err != nil {
			t.Fatalf("Stream error: %v", err)
		}
		if got.String() != "part1-part2" || fin.Reason != "stop" || resumeHits.Load() != 3 {
			t.Fatalf("text=%q fin=%+v resumeHits=%d", got.String(), fin, resumeHits.Load())
		}
	})

	t.Run("attempt_counter_resets_when_seq_advances", func(t *testing.T) {
		// ResumeAttempts is only 2, yet there are 5 separate drops.
		// Because each reconnect advances lastSeq by at least 1 before dropping again,
		// the resume counter must reset and the stream must complete.
		const totalChunks = 6
		var resumeHits atomic.Int32
		var wantText strings.Builder
		for i := 1; i <= totalChunks; i++ {
			fmt.Fprintf(&wantText, "c%d|", i)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
				conn, rw, ok := hijackSSE(t, w)
				if !ok {
					return
				}
				_ = writeSSEFrame(rw, makeCreatedEvent(0, "resp_reset"))
				_ = writeSSEFrame(rw, makeDeltaEvent(1, "response.output_text.delta", "c1|"))
				_ = rw.Flush()
				forceDropConn(conn)

			case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_reset":
				hit := resumeHits.Add(1)
				after, _ := strconv.ParseInt(r.URL.Query().Get("starting_after"), 10, 64)
				// Inject one transient 503 on every other drop so we also verify full budget reset.
				if after == 3 && hit == 3 {
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = io.WriteString(w, "briefly down")
					return
				}
				next := after + 1
				if next < totalChunks {
					conn, rw, ok := hijackSSE(t, w)
					if !ok {
						return
					}
					_ = writeSSEFrame(rw, makeDeltaEvent(next, "response.output_text.delta", fmt.Sprintf("c%d|", next)))
					_ = rw.Flush()
					forceDropConn(conn)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_ = writeSSEFrame(w, makeDeltaEvent(next, "response.output_text.delta", fmt.Sprintf("c%d|", next)))
				_ = writeSSEFrame(w, makeCompletedEvent(next+1, "response.completed", "resp_reset", 50, 0, totalChunks, 0))

			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		g.RetryDelay = 5 * time.Millisecond
		g.ResumeAttempts = 2

		var got strings.Builder
		fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "long"}}}, func(d Delta) {
			got.WriteString(d.Text)
		})
		if err != nil {
			t.Fatalf("Stream error: %v", err)
		}
		if got.String() != wantText.String() || fin.Reason != "stop" {
			t.Fatalf("text=%q want=%q fin=%+v", got.String(), wantText.String(), fin)
		}
		if resumeHits.Load() < totalChunks-1 {
			t.Fatalf("resumeHits=%d, expected >= %d", resumeHits.Load(), totalChunks-1)
		}
	})
}

func TestGlimmerResponsesResume404StopsImmediatelyAndScrubs(t *testing.T) {
	const secretToken = "super-secret-bearer-token-9876"
	var resumeHits atomic.Int32
	var srvURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			conn, rw, ok := hijackSSE(t, w)
			if !ok {
				return
			}
			_ = writeSSEFrame(rw, makeCreatedEvent(0, "resp_evicted"))
			_ = writeSSEFrame(rw, makeDeltaEvent(1, "response.output_text.delta", "before-reboot"))
			_ = rw.Flush()
			forceDropConn(conn)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_evicted":
			resumeHits.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"not found at %s with token %s"}}`, srvURL, secretToken)

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	srvURL = srv.URL

	g := NewGlimmer(srv.URL, secretToken, "m")
	g.RetryDelay = 10 * time.Millisecond
	g.ResumeAttempts = 6

	var got strings.Builder
	_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(d Delta) {
		got.WriteString(d.Text)
	})
	if err == nil {
		t.Fatal("expected error when resume returns 404")
	}
	if resumeHits.Load() != 1 {
		t.Fatalf("resumeHits=%d, want 1 (must stop immediately on 404)", resumeHits.Load())
	}
	msg := err.Error()
	host := strings.TrimPrefix(srv.URL, "http://")
	if strings.Contains(msg, srv.URL) || strings.Contains(msg, host) || strings.Contains(msg, secretToken) {
		t.Fatalf("error leaked sensitive details: %q", msg)
	}
}

func TestGlimmerResponsesCancelActiveAndBackoff(t *testing.T) {
	t.Run("active_stream_cancel", func(t *testing.T) {
		var cancelled atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
				w.Header().Set("Content-Type", "text/event-stream")
				fl, _ := w.(http.Flusher)
				_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_cancel_active"))
				_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "hi"))
				if fl != nil {
					fl.Flush()
				}
				<-r.Context().Done()

			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses/resp_cancel_active/cancel":
				cancelled.Store(true)
				w.WriteHeader(http.StatusOK)

			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		start := time.Now()
		_, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "user", Content: "stop"}}}, func(d Delta) {
			if d.Text == "hi" {
				cancel()
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled", err)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("cancel took too long: %v", time.Since(start))
		}
		if !cancelled.Load() {
			t.Fatal("expected /cancel to be called")
		}
	})

	t.Run("active_stream_cancel_stops_buffered_events", func(t *testing.T) {
		var cancelled atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
				w.Header().Set("Content-Type", "text/event-stream")
				// Write delta1, delta2, and completed all in one burst so bufio.Scanner buffers them.
				_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_cancel_buf"))
				_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "one"))
				_ = writeSSEFrame(w, makeDeltaEvent(2, "response.output_text.delta", "two"))
				_ = writeSSEFrame(w, makeCompletedEvent(3, "response.completed", "resp_cancel_buf", 5, 0, 2, 0))

			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses/resp_cancel_buf/cancel":
				cancelled.Store(true)
				w.WriteHeader(http.StatusOK)

			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var got strings.Builder
		_, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "user", Content: "stop"}}}, func(d Delta) {
			got.WriteString(d.Text)
			if d.Text == "one" {
				cancel()
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled (buffered text=%q)", err, got.String())
		}
		if got.String() != "one" {
			t.Fatalf("received buffered deltas after cancel: got=%q, want %q", got.String(), "one")
		}
		if !cancelled.Load() {
			t.Fatal("expected /cancel to be called")
		}
	})

	t.Run("backoff_cancel", func(t *testing.T) {
		var cancelled atomic.Bool
		var resumeHits atomic.Int32
		dropped := make(chan struct{}, 1)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
				conn, rw, ok := hijackSSE(t, w)
				if !ok {
					return
				}
				_ = writeSSEFrame(rw, makeCreatedEvent(0, "resp_cancel_backoff"))
				_ = writeSSEFrame(rw, makeDeltaEvent(1, "response.output_text.delta", "partial"))
				_ = rw.Flush()
				forceDropConn(conn)
				select {
				case dropped <- struct{}{}:
				default:
				}

			case r.Method == http.MethodGet && r.URL.Path == "/v1/responses/resp_cancel_backoff":
				resumeHits.Add(1)
				http.NotFound(w, r)

			case r.Method == http.MethodPost && r.URL.Path == "/v1/responses/resp_cancel_backoff/cancel":
				cancelled.Store(true)
				w.WriteHeader(http.StatusOK)

			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		g.RetryDelay = 5 * time.Second

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			<-dropped
			time.Sleep(30 * time.Millisecond)
			cancel()
		}()

		start := time.Now()
		_, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "user", Content: "stop"}}}, func(Delta) {})
		elapsed := time.Since(start)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled", err)
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("backoff cancel took %v, want <200ms (must not wait 5s)", elapsed)
		}
		if resumeHits.Load() != 0 {
			t.Fatalf("resumeHits=%d, want 0", resumeHits.Load())
		}
		if !cancelled.Load() {
			t.Fatal("expected /cancel to be called")
		}
	})
}

func TestGlimmerResponsesConcurrentChaosStress(t *testing.T) {
	const total = 16
	const completing = 12

	type streamState struct {
		id         string
		shouldDrop []int64
		dropIdx    int
		events     []sseEvent
		wantText   string
		wantThink  string
		wantIn     int
		wantOut    int
		cancelled  atomic.Bool
	}

	rng := rand.New(rand.NewSource(42))
	var (
		mu     sync.Mutex
		states = make(map[string]*streamState, total)
		order  = make([]*streamState, total)
	)

	for i := range total {
		id := fmt.Sprintf("resp_conc_%02d", i)
		numDrops := 1 + rng.Intn(3) // 1..3 drops
		cuts := make([]int64, numDrops)
		// Sequence: 0=created, 1..2=think, 3..8=text, 9=completed
		pool := []int64{1, 2, 3, 4, 5, 6, 7, 8}
		rng.Shuffle(len(pool), func(a, b int) { pool[a], pool[b] = pool[b], pool[a] })
		chosen := pool[:numDrops]
		// Simple insertion sort
		for a := 1; a < len(chosen); a++ {
			for b := a; b > 0 && chosen[b] < chosen[b-1]; b-- {
				chosen[b], chosen[b-1] = chosen[b-1], chosen[b]
			}
		}
		copy(cuts, chosen)

		evs := []sseEvent{makeCreatedEvent(0, id)}
		var wantThink, wantText strings.Builder
		for s := int64(1); s <= 2; s++ {
			chunk := fmt.Sprintf("[t%d:%d]", i, s)
			wantThink.WriteString(chunk)
			evs = append(evs, makeDeltaEvent(s, "response.reasoning_text.delta", chunk))
		}
		for s := int64(3); s <= 8; s++ {
			chunk := fmt.Sprintf("<%d:%d>", i, s)
			wantText.WriteString(chunk)
			evs = append(evs, makeDeltaEvent(s, "response.output_text.delta", chunk))
		}
		inTok := 100 + i
		outTok := 20 + i
		evs = append(evs, makeCompletedEvent(9, "response.completed", id, inTok, 10, outTok, 3))

		st := &streamState{
			id:         id,
			shouldDrop: cuts,
			events:     evs,
			wantThink:  wantThink.String(),
			wantText:   wantText.String(),
			wantIn:     inTok,
			wantOut:    outTok,
		}
		states[id] = st
		order[i] = st
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			var body struct {
				Input []struct {
					Content string `json:"content"`
				} `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := ""
			if len(body.Input) > 0 {
				id = body.Input[0].Content
			}
			mu.Lock()
			st := states[id]
			var cut int64 = -1
			if st != nil && st.dropIdx < len(st.shouldDrop) {
				cut = st.shouldDrop[st.dropIdx]
				st.dropIdx++
			}
			mu.Unlock()
			if st == nil {
				http.NotFound(w, r)
				return
			}
			conn, rw, ok := hijackSSE(t, w)
			if !ok {
				return
			}
			for _, ev := range st.events {
				if cut >= 0 && ev.seq > cut {
					break
				}
				_ = writeSSEFrame(rw, ev)
			}
			_ = rw.Flush()
			forceDropConn(conn)

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/responses/") && !strings.HasSuffix(r.URL.Path, "/cancel"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/responses/")
			after, _ := strconv.ParseInt(r.URL.Query().Get("starting_after"), 10, 64)
			mu.Lock()
			st := states[id]
			var cut int64 = -1
			if st != nil && st.dropIdx < len(st.shouldDrop) {
				cut = st.shouldDrop[st.dropIdx]
				st.dropIdx++
			}
			mu.Unlock()
			if st == nil {
				http.NotFound(w, r)
				return
			}
			startSeq := after - 1
			if startSeq < 0 {
				startSeq = 0
			}
			if cut >= 0 {
				conn, rw, ok := hijackSSE(t, w)
				if !ok {
					return
				}
				for _, ev := range st.events {
					if ev.seq < startSeq {
						continue
					}
					if ev.seq > cut {
						break
					}
					_ = writeSSEFrame(rw, ev)
				}
				_ = rw.Flush()
				forceDropConn(conn)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, ev := range st.events {
				if ev.seq < startSeq {
					continue
				}
				_ = writeSSEFrame(w, ev)
			}

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cancel"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/responses/"), "/cancel")
			mu.Lock()
			st := states[id]
			mu.Unlock()
			if st != nil {
				st.cancelled.Store(true)
			}
			w.WriteHeader(http.StatusOK)

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	g := NewGlimmer(srv.URL, "conc-key", "m")
	g.RetryDelay = 5 * time.Millisecond
	g.StreamIdleTimeout = 5 * time.Second
	g.ResumeAttempts = 6

	errs := make(chan error, total)
	var wg sync.WaitGroup
	for i := range total {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st := order[i]
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			var col callCollector
			var seen int
			fin, err := g.Stream(ctx, Request{Messages: []ChatMsg{{Role: "user", Content: st.id}}}, func(d Delta) {
				col.on(d)
				seen++
				if i >= completing && seen == 2 {
					cancel()
				}
			})
			if i >= completing {
				if !errors.Is(err, context.Canceled) {
					errs <- fmt.Errorf("%s: got err=%v, want context.Canceled", st.id, err)
					return
				}
				if !st.cancelled.Load() {
					errs <- fmt.Errorf("%s: expected /cancel to be called", st.id)
					return
				}
				return
			}
			if err != nil {
				errs <- fmt.Errorf("%s: Stream error: %v", st.id, err)
				return
			}
			if col.think.String() != st.wantThink || col.text.String() != st.wantText {
				errs <- fmt.Errorf("%s: think=%q want=%q text=%q want=%q", st.id, col.think.String(), st.wantThink, col.text.String(), st.wantText)
				return
			}
			wantFin := Finish{Reason: "stop", Prompt: st.wantIn, Cached: 10, Output: st.wantOut, Reasoning: 3}
			if fin != wantFin {
				errs <- fmt.Errorf("%s: fin=%+v want=%+v", st.id, fin, wantFin)
				return
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestGlimmerResponsesEdgeCases(t *testing.T) {
	t.Run("incomplete_max_output_tokens_no_resume", func(t *testing.T) {
		var resumeHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				resumeHits.Add(1)
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_inc"))
			_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "cut"))
			_ = writeSSEFrame(w, makeCompletedEvent(2, "response.incomplete", "resp_inc", 15, 0, 100, 10))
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
		if got.String() != "cut" || fin != (Finish{Reason: "length", Prompt: 15, Output: 100, Reasoning: 10}) {
			t.Fatalf("text=%q fin=%+v", got.String(), fin)
		}
		if resumeHits.Load() != 0 {
			t.Fatalf("resumeHits=%d, want 0", resumeHits.Load())
		}
	})

	t.Run("failed_mid_stream_no_resume_and_scrubbed", func(t *testing.T) {
		const secret = "fail-secret-xyz"
		var resumeHits atomic.Int32
		var srvURL string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				resumeHits.Add(1)
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_fail"))
			_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "partial"))
			b, _ := json.Marshal(map[string]any{
				"type":            "response.failed",
				"sequence_number": 2,
				"response": map[string]any{
					"id":    "resp_fail",
					"error": map[string]any{"message": fmt.Sprintf("boom at %s key=%s", srvURL, secret)},
				},
			})
			_ = writeSSEFrame(w, sseEvent{seq: 2, event: "response.failed", data: string(b)})
		}))
		t.Cleanup(srv.Close)
		srvURL = srv.URL

		g := NewGlimmer(srv.URL, secret, "m")
		_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(Delta) {})
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != 500 {
			t.Fatalf("err=%v, want APIError 500", err)
		}
		if strings.Contains(apiErr.Message, srv.URL) || strings.Contains(apiErr.Message, secret) {
			t.Fatalf("APIError message leaked secret/base: %q", apiErr.Message)
		}
		if resumeHits.Load() != 0 {
			t.Fatalf("resumeHits=%d, want 0", resumeHits.Load())
		}
	})

	t.Run("cancelled_event_no_resume", func(t *testing.T) {
		var resumeHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				resumeHits.Add(1)
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_canc"))
			_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", "part"))
			b, _ := json.Marshal(map[string]any{
				"type":            "response.cancelled",
				"sequence_number": 2,
				"response":        map[string]any{"id": "resp_canc"},
			})
			_ = writeSSEFrame(w, sseEvent{seq: 2, event: "response.cancelled", data: string(b)})
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(Delta) {})
		if err == nil {
			t.Fatal("expected error for response.cancelled")
		}
		if resumeHits.Load() != 0 {
			t.Fatalf("resumeHits=%d, want 0", resumeHits.Load())
		}
	})

	t.Run("large_multiline_delta_over_128kb", func(t *testing.T) {
		line := strings.Repeat("0123456789abcdef", 8) + "\n" // 129 bytes
		big := strings.Repeat(line, 1600)                    // ~206 KB with newlines

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_ = writeSSEFrame(w, makeCreatedEvent(0, "resp_big"))
			_ = writeSSEFrame(w, makeDeltaEvent(1, "response.output_text.delta", big))
			_ = writeSSEFrame(w, makeCompletedEvent(2, "response.completed", "resp_big", 10, 0, 50000, 0))
		}))
		t.Cleanup(srv.Close)

		g := NewGlimmer(srv.URL, "k", "m")
		var got strings.Builder
		fin, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "big"}}}, func(d Delta) {
			got.WriteString(d.Text)
		})
		if err != nil {
			t.Fatalf("Stream error: %v", err)
		}
		if got.Len() != len(big) || got.String() != big {
			t.Fatalf("len(got)=%d, want %d", got.Len(), len(big))
		}
		if fin.Reason != "stop" {
			t.Fatalf("fin=%+v", fin)
		}
	})

	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} {
		t.Run(fmt.Sprintf("post_responses_%d_no_fallback_no_retry", status), func(t *testing.T) {
			const secret = "post-err-secret-42"
			var responsesHits, chatHits atomic.Int32
			var srvURL string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/responses":
					responsesHits.Add(1)
					w.WriteHeader(status)
					_, _ = fmt.Fprintf(w, `{"error":{"message":"rejected at %s key=%s"}}`, srvURL, secret)
				case "/v1/chat/completions":
					chatHits.Add(1)
					w.WriteHeader(http.StatusOK)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			srvURL = srv.URL

			g := NewGlimmer(srv.URL, secret, "m")
			g.RetryDelay = 10 * time.Millisecond
			_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(Delta) {})
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != status {
				t.Fatalf("err=%v, want APIError %d", err, status)
			}
			if strings.Contains(apiErr.Message, srv.URL) || strings.Contains(apiErr.Message, secret) {
				t.Fatalf("APIError message leaked secret/base: %q", apiErr.Message)
			}
			if responsesHits.Load() != 1 || chatHits.Load() != 0 {
				t.Fatalf("responsesHits=%d chatHits=%d, want 1/0", responsesHits.Load(), chatHits.Load())
			}
		})
	}
}
