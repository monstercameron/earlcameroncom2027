//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/earlcameroncom2027/tools/qa/parrot"
)

type fnRoundTripper func(*http.Request) (*http.Response, error)

func (f fnRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGlimmerPreStreamRetry(t *testing.T) {
	okSSE := "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n"

	t.Run("503_then_ok", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" {
				http.NotFound(w, r)
				return
			}
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, "busy")
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, okSSE)
		}))
		t.Cleanup(srv.Close)
		g := NewGlimmer(srv.URL, "k", "m")
		g.RetryDelay = 15 * time.Millisecond

		var got strings.Builder
		if _, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(d Delta) {
			got.WriteString(d.Text)
		}); err != nil {
			t.Fatalf("Stream error: %v", err)
		}
		if attempts.Load() != 2 || got.String() != "hello" {
			t.Fatalf("attempts=%d text=%q, want 2 hello", attempts.Load(), got.String())
		}
	})

	t.Run("dropped_socket_then_ok", func(t *testing.T) {
		var attempts atomic.Int32
		var firstBody, secondBody []byte
		g := NewGlimmer("http://10.77.0.2:8787", "k", "m")
		g.RetryDelay = 15 * time.Millisecond
		g.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/v1/chat/completions" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
			b, _ := io.ReadAll(r.Body)
			if attempts.Add(1) == 1 {
				firstBody = b
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			}
			secondBody = b
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(okSSE)),
			}, nil
		})}

		var got strings.Builder
		if _, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "ping"}}}, func(d Delta) {
			got.WriteString(d.Text)
		}); err != nil {
			t.Fatalf("Stream error: %v", err)
		}
		if attempts.Load() != 2 || got.String() != "hello" || !bytes.Equal(firstBody, secondBody) {
			t.Fatalf("attempts=%d text=%q bodyEqual=%v", attempts.Load(), got.String(), bytes.Equal(firstBody, secondBody))
		}
	})

	for _, status := range []int{http.StatusUnauthorized, http.StatusBadRequest} {
		t.Run(fmt.Sprintf("%d_no_retry", status), func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"message":"nope"}}`)
			}))
			t.Cleanup(srv.Close)
			g := NewGlimmer(srv.URL, "k", "m")
			g.RetryDelay = 15 * time.Millisecond

			_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(Delta) {})
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != status {
				t.Fatalf("err=%v, want APIError status %d", err, status)
			}
			if attempts.Load() != 1 {
				t.Fatalf("attempts=%d, want 1", attempts.Load())
			}
		})
	}
}

func TestGlimmerStreamWatchdog(t *testing.T) {
	t.Run("silent_stall", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, ": open\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)
		g := NewGlimmer(srv.URL, "k", "m")
		g.StreamIdleTimeout = 50 * time.Millisecond

		start := time.Now()
		_, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(Delta) {})
		if err == nil || !strings.Contains(err.Error(), "stalled") {
			t.Fatalf("got err=%v, want stalled error", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("watchdog took too long: %v", elapsed)
		}
	})

	t.Run("keepalive_resets_watchdog", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			for range 4 {
				time.Sleep(25 * time.Millisecond)
				_, _ = io.WriteString(w, ": ping\n\n")
				if fl != nil {
					fl.Flush()
				}
			}
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"alive\"}}]}\n\ndata: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
		}))
		t.Cleanup(srv.Close)
		g := NewGlimmer(srv.URL, "k", "m")
		g.StreamIdleTimeout = 60 * time.Millisecond

		var got strings.Builder
		if _, err := g.Stream(t.Context(), Request{Messages: []ChatMsg{{Role: "user", Content: "hi"}}}, func(d Delta) {
			got.WriteString(d.Text)
		}); err != nil {
			t.Fatalf("Stream error with keepalives: %v", err)
		}
		if got.String() != "alive" {
			t.Fatalf("text=%q, want alive", got.String())
		}
	})
}

func TestPapersRetry(t *testing.T) {
	t.Run("search_recovers_from_503_and_drop", func(t *testing.T) {
		c, ctx := newChat(t), t.Context()
		if err := c.Store.SetSetting(ctx, libraryKey, `{"store":"vs_1","papers":[{"id":"f_1","file":"local_1","name":"notes.md","size":12,"at":1}]}`); err != nil {
			t.Fatal(err)
		}
		var attempts atomic.Int32
		var bodies []string
		l := NewLibrary("http://10.77.0.2:8792", "k", slog.New(slog.DiscardHandler))
		l.RetryDelay = 15 * time.Millisecond
		l.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			switch attempts.Add(1) {
			case 1:
				return &http.Response{
					StatusCode: http.StatusServiceUnavailable,
					Body:       io.NopCloser(strings.NewReader("busy")),
					Header:     http.Header{},
				}, nil
			case 2:
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"data":[{"file_id":"f_1","attributes":{"page":3},"content":[{"type":"text","text":"matched passage"}]}]}`)),
				}, nil
			}
		})}
		c.Library = l

		out, _, err := c.SearchPapers(ctx, "oil change", 5)
		if err != nil {
			t.Fatalf("SearchPapers error: %v", err)
		}
		if attempts.Load() != 3 || len(out) != 1 || out[0].Text != "matched passage" {
			t.Fatalf("attempts=%d out=%+v", attempts.Load(), out)
		}
		if len(bodies) != 3 || bodies[0] != bodies[1] || bodies[1] != bodies[2] {
			t.Fatalf("search request body was not cleanly replayed: %q", bodies)
		}
	})

	for _, tc := range []struct {
		name string
		rt   func() (*http.Response, error)
	}{
		{"503", func() (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("busy")), Header: http.Header{}}, nil
		}},
		{"drop", func() (*http.Response, error) {
			return nil, &url.Error{Op: "Post", URL: "http://10.77.0.2:8792/v1/files", Err: io.EOF}
		}},
	} {
		t.Run("add_paper_no_double_post_"+tc.name, func(t *testing.T) {
			c, ctx := newChat(t), t.Context()
			if err := c.Store.SetSetting(ctx, libraryKey, `{"store":"vs_1","papers":[]}`); err != nil {
				t.Fatal(err)
			}
			f, err := c.Store.AddFile(ctx, File{Name: "doc.txt", Mime: "text/plain", Text: "hello world"}, []byte("hello world"))
			if err != nil {
				t.Fatal(err)
			}
			var filePosts atomic.Int32
			l := NewLibrary("http://10.77.0.2:8792", "k", slog.New(slog.DiscardHandler))
			l.RetryDelay = 15 * time.Millisecond
			l.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPost && r.URL.Path == "/v1/files" {
					filePosts.Add(1)
					return tc.rt()
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
			})}
			c.Library = l

			if err := c.AddPaper(ctx, f.ID); err == nil {
				t.Fatal("expected AddPaper error")
			}
			if filePosts.Load() != 1 {
				t.Fatalf("POST /v1/files count=%d, want 1", filePosts.Load())
			}
		})
	}
}

func TestSpeechRetry(t *testing.T) {
	t.Run("say_recovers_from_drop", func(t *testing.T) {
		var attempts atomic.Int32
		var firstBody, secondBody []byte
		s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 15 * time.Millisecond
		s.state.On = true
		s.asked = time.Now()
		s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			if attempts.Add(1) == 1 {
				firstBody = b
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			}
			secondBody = b
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"X-Audio-Sample-Rate": {"24000"}},
				Body:       io.NopCloser(bytes.NewReader([]byte{1, 2, 3, 4})),
			}, nil
		})}

		r, rate, err := s.Say(context.Background(), "Hello.", "ryan", "")
		if err != nil {
			t.Fatalf("Say error: %v", err)
		}
		got, _ := io.ReadAll(r)
		r.Close()
		if attempts.Load() != 2 || rate != 24000 || !bytes.Equal(got, []byte{1, 2, 3, 4}) || !bytes.Equal(firstBody, secondBody) {
			t.Fatalf("attempts=%d rate=%d got=%v bodyEqual=%v", attempts.Load(), rate, got, bytes.Equal(firstBody, secondBody))
		}
		if !s.State().On {
			t.Fatal("speech state marked offline despite recovering on retry")
		}
	})

	t.Run("write_recovers_from_drop", func(t *testing.T) {
		var attempts atomic.Int32
		s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 15 * time.Millisecond
		s.state.On = true
		s.asked = time.Now()
		s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			if attempts.Add(1) == 1 {
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"segments":[{"start":0.5,"text":"recovered"}]}`)),
			}, nil
		})}

		got, err := s.Write(context.Background(), wavOf(make([]int16, 1600)))
		if err != nil {
			t.Fatalf("Write error: %v", err)
		}
		if attempts.Load() != 2 || len(got) != 1 || got[0].Text != "recovered" {
			t.Fatalf("attempts=%d got=%+v", attempts.Load(), got)
		}
		if !s.State().On {
			t.Fatal("speech state marked offline despite recovering on retry")
		}
	})

	t.Run("hear_recovers_from_initial_dial_failure", func(t *testing.T) {
		b := &parrot.Bird{Key: "k"}
		srv := httptest.NewServer(b.Handler())
		t.Cleanup(srv.Close)

		s := NewSpeech(srv.URL, "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 15 * time.Millisecond
		baseRT := s.HTTP.Transport
		var dialAttempts atomic.Int32
		s.HTTP.Transport = fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/transcriptions/realtime") && dialAttempts.Add(1) == 1 {
				return nil, &url.Error{Op: "Get", URL: r.URL.String(), Err: io.EOF}
			}
			return baseRT.RoundTrip(r)
		})

		quiet := make([]int16, 16000)
		said := []string{}
		speakTo(t, s, "retry-ear", append(parrot.Tones("Signal restored", 16000), quiet...), &said)
		h := s.next(t, "retry-ear", len(said), nil, true)
		said = append(said, h.Said...)
		if h.Problem != "" {
			t.Fatalf("unexpected problem: %q", h.Problem)
		}
		if dialAttempts.Load() < 2 {
			t.Fatalf("dialAttempts=%d, want >= 2", dialAttempts.Load())
		}
		if strings.Join(said, "|") != "Signal restored" {
			t.Fatalf("said=%q, want %q", said, "Signal restored")
		}
	})

	t.Run("say_recovers_from_two_drops", func(t *testing.T) {
		var attempts atomic.Int32
		s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 10 * time.Millisecond
		s.state.On = true
		s.asked = time.Now()
		s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			if attempts.Add(1) <= 2 {
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"X-Audio-Sample-Rate": {"24000"}},
				Body:       io.NopCloser(bytes.NewReader([]byte{5, 6})),
			}, nil
		})}

		r, _, err := s.Say(context.Background(), "Hello.", "ryan", "")
		if err != nil {
			t.Fatalf("Say error after 2 drops: %v", err)
		}
		r.Close()
		if attempts.Load() != 3 {
			t.Fatalf("attempts=%d, want 3", attempts.Load())
		}
		if !s.State().On {
			t.Fatal("speech state marked offline despite recovering on 3rd attempt")
		}
	})

	t.Run("write_recovers_from_two_drops", func(t *testing.T) {
		var attempts atomic.Int32
		s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 10 * time.Millisecond
		s.state.On = true
		s.asked = time.Now()
		s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			if attempts.Add(1) <= 2 {
				return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: io.EOF}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"segments":[{"start":0.2,"text":"twice"}]}`)),
			}, nil
		})}

		got, err := s.Write(context.Background(), wavOf(make([]int16, 1600)))
		if err != nil {
			t.Fatalf("Write error after 2 drops: %v", err)
		}
		if attempts.Load() != 3 || len(got) != 1 || got[0].Text != "twice" {
			t.Fatalf("attempts=%d got=%+v", attempts.Load(), got)
		}
		if !s.State().On {
			t.Fatal("speech state marked offline despite recovering on 3rd attempt")
		}
	})

	for _, status := range []int{http.StatusBadGateway, http.StatusGatewayTimeout} {
		t.Run(fmt.Sprintf("say_retries_%d", status), func(t *testing.T) {
			var attempts atomic.Int32
			s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
			s.RetryDelay = 10 * time.Millisecond
			s.state.On = true
			s.asked = time.Now()
			s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.Body != nil {
					_, _ = io.Copy(io.Discard, r.Body)
				}
				if attempts.Add(1) == 1 {
					return &http.Response{
						StatusCode: status,
						Header:     http.Header{"Retry-After": {"1"}},
						Body:       io.NopCloser(strings.NewReader("gateway")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"X-Audio-Sample-Rate": {"24000"}},
					Body:       io.NopCloser(bytes.NewReader([]byte{7, 8})),
				}, nil
			})}
			r, _, err := s.Say(context.Background(), "Hi.", "ryan", "")
			if err != nil {
				t.Fatalf("Say error on %d: %v", status, err)
			}
			r.Close()
			if attempts.Load() != 2 {
				t.Fatalf("attempts=%d, want 2", attempts.Load())
			}
		})

		t.Run(fmt.Sprintf("write_retries_%d", status), func(t *testing.T) {
			var attempts atomic.Int32
			s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
			s.RetryDelay = 10 * time.Millisecond
			s.state.On = true
			s.asked = time.Now()
			s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.Body != nil {
					_, _ = io.Copy(io.Discard, r.Body)
				}
				if attempts.Add(1) == 1 {
					return &http.Response{
						StatusCode: status,
						Header:     http.Header{"Retry-After": {"1"}},
						Body:       io.NopCloser(strings.NewReader("gateway")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"text":"ok"}`)),
				}, nil
			})}
			got, err := s.Write(context.Background(), wavOf(make([]int16, 1600)))
			if err != nil {
				t.Fatalf("Write error on %d: %v", status, err)
			}
			if attempts.Load() != 2 || len(got) != 1 || got[0].Text != "ok" {
				t.Fatalf("attempts=%d got=%+v", attempts.Load(), got)
			}
		})
	}

	for _, status := range []int{http.StatusUnauthorized, http.StatusBadRequest} {
		t.Run(fmt.Sprintf("say_no_retry_%d", status), func(t *testing.T) {
			var attempts atomic.Int32
			s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
			s.RetryDelay = 10 * time.Millisecond
			s.state.On = true
			s.asked = time.Now()
			s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				attempts.Add(1)
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"nope"}}`)),
				}, nil
			})}
			if _, _, err := s.Say(context.Background(), "Hi.", "ryan", ""); err == nil {
				t.Fatalf("expected error for status %d", status)
			}
			if attempts.Load() != 1 {
				t.Fatalf("attempts=%d, want 1", attempts.Load())
			}
		})

		t.Run(fmt.Sprintf("write_no_retry_%d", status), func(t *testing.T) {
			var attempts atomic.Int32
			s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
			s.RetryDelay = 10 * time.Millisecond
			s.state.On = true
			s.asked = time.Now()
			s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				attempts.Add(1)
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"nope"}}`)),
				}, nil
			})}
			if _, err := s.Write(context.Background(), wavOf(make([]int16, 1600))); err == nil {
				t.Fatalf("expected error for status %d", status)
			}
			if attempts.Load() != 1 {
				t.Fatalf("attempts=%d, want 1", attempts.Load())
			}
		})
	}

	t.Run("again_matrix", func(t *testing.T) {
		for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
			if _, ok := again(&http.Response{StatusCode: status, Header: http.Header{}}, 0); !ok {
				t.Errorf("again(%d, 0) = false, want true", status)
			}
			if _, ok := again(&http.Response{StatusCode: status, Header: http.Header{}}, 3); ok {
				t.Errorf("again(%d, 3) = true, want false", status)
			}
		}
		for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
			if _, ok := again(&http.Response{StatusCode: status, Header: http.Header{}}, 0); ok {
				t.Errorf("again(%d, 0) = true, want false", status)
			}
		}
	})

	t.Run("hear_no_retry_on_401_403", func(t *testing.T) {
		for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
			var dialAttempts atomic.Int32
			s := NewSpeech("http://10.77.0.2:8793", "k", slog.New(slog.DiscardHandler))
			s.RetryDelay = 10 * time.Millisecond
			s.HTTP = &http.Client{Transport: fnRoundTripper(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/transcriptions/realtime") {
					dialAttempts.Add(1)
					return &http.Response{
						StatusCode: status,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"bad key"}}`)),
					}, nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
			})}
			id := fmt.Sprintf("auth-%d", status)
			var h Heard
			for i := 0; i < 40 && h.Problem == ""; i++ {
				h = s.next(t, id, 0, nil, false)
				time.Sleep(15 * time.Millisecond)
			}
			s.Drop(id)
			if h.Problem == "" || !strings.Contains(h.Problem, "SPEECH_KEY") {
				t.Fatalf("status=%d problem=%q, want SPEECH_KEY error", status, h.Problem)
			}
			if dialAttempts.Load() != 1 {
				t.Fatalf("status=%d dialAttempts=%d, want 1", status, dialAttempts.Load())
			}
		}
	})

	t.Run("hear_retries_on_502", func(t *testing.T) {
		b := &parrot.Bird{Key: "k"}
		srv := httptest.NewServer(b.Handler())
		t.Cleanup(srv.Close)

		s := NewSpeech(srv.URL, "k", slog.New(slog.DiscardHandler))
		s.RetryDelay = 10 * time.Millisecond
		baseRT := s.HTTP.Transport
		var dialAttempts atomic.Int32
		s.HTTP.Transport = fnRoundTripper(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/transcriptions/realtime") && dialAttempts.Add(1) == 1 {
				return &http.Response{
					StatusCode: http.StatusBadGateway,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("bad gateway")),
				}, nil
			}
			return baseRT.RoundTrip(r)
		})

		quiet := make([]int16, 16000)
		said := []string{}
		speakTo(t, s, "retry-502", append(parrot.Tones("Back up", 16000), quiet...), &said)
		h := s.next(t, "retry-502", len(said), nil, true)
		said = append(said, h.Said...)
		if h.Problem != "" {
			t.Fatalf("unexpected problem: %q", h.Problem)
		}
		if dialAttempts.Load() < 2 {
			t.Fatalf("dialAttempts=%d, want >= 2", dialAttempts.Load())
		}
		if strings.Join(said, "|") != "Back up" {
			t.Fatalf("said=%q, want %q", said, "Back up")
		}
	})
}
