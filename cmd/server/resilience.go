//go:build !js || !wasm

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
)

// --- load shedding ---------------------------------------------------------

// newShedder caps how many pages render at once. Server-side rendering is the
// only work here that costs real CPU and memory per request; when the cap is
// reached a request waits up to wait for a slot, then gets a quick 503 with
// Retry-After instead of piling onto a slow server. Probes, hashed assets
// and public files never wait (they are cheap and must keep working).
func newShedder(max int, wait time.Duration, logger *slog.Logger) *app.ConcurrencyGate {
	var shed, lastLog atomic.Int64 // since the last log line, and when that was (unix nanos)
	queue := 1 << 16               // the wait is the limit, not the number waiting
	if wait <= 0 {
		queue = 0
	}
	return app.NewConcurrencyGateWith(app.ConcurrencyGateConfig{MaxInFlight: max, MaxQueue: queue, QueueTimeout: wait, RetryAfterSec: 2},
		app.GateExempt(func(r *http.Request) bool { return exemptFromShedding(r.URL.Path) }),
		app.GateOnShedFunc(func(r *http.Request) {
			if r.Context().Err() != nil { // the visitor left while queued
				return
			}
			n, now := shed.Add(1), time.Now().UnixNano()
			if last := lastLog.Load(); now-last > int64(10*time.Second) && lastLog.CompareAndSwap(last, now) {
				shed.Add(-n)
				logger.Warn("shedding load", "shed", n, "limit", max, "path", logPath(r.URL.Path))
			}
		}),
		app.GateOnShed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			if r.Method != http.MethodHead {
				_, _ = w.Write(busyPage)
			}
		})))
}

func exemptFromShedding(path string) bool {
	if path == "/healthz" || path == "/readyz" || strings.HasPrefix(path, "/_fw/") {
		return true
	}
	// Watch SSE streams, range media chunks, and streaming uploads are long-lived
	// I/O (not SSR renders) and have their own room/quota/auth guards.
	if path == "/watch/api/open" || path == "/watch/api/upload" {
		return true
	}
	if strings.HasPrefix(path, "/watch/api/rooms/") {
		return strings.HasSuffix(path, "/events") ||
			strings.Contains(path, "/media/") ||
			strings.HasSuffix(path, "/library/upload")
	}
	return false
}

// --- panics ----------------------------------------------------------------

// recoverPage turns a panic in rendering into a small self-contained error
// page and a log record with the panic value and stack. Wire's own recovery
// leaves the value out of the log.
// Once the response has started there is nothing safe to send, so the
// connection is aborted as net/http would.
func recoverPage(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &startedWriter{ResponseWriter: w}
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			if p == http.ErrAbortHandler {
				panic(p)
			}
			logger.ErrorContext(r.Context(), "handler panic",
				"panic", fmt.Sprint(p), "method", r.Method, "path", logPath(r.URL.Path),
				"stack", string(debug.Stack()))
			if tw.started {
				panic(http.ErrAbortHandler)
			}
			h := w.Header()
			for _, k := range []string{"Content-Encoding", "Content-Length", "ETag", "Last-Modified", "Vary"} {
				h.Del(k)
			}
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusInternalServerError)
			if r.Method != http.MethodHead {
				_, _ = w.Write(errorPage)
			}
		}()
		next.ServeHTTP(tw, r)
	})
}

type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (w *startedWriter) WriteHeader(code int) {
	if code >= 200 {
		w.started = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *startedWriter) Write(p []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(p)
}

func (w *startedWriter) Flush() {
	w.started = true
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *startedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func fallbackPage(title, body string) []byte {
	return []byte(`<!doctype html><html lang="en"><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1"><title>` + title + ` · Earl Cameron</title>` +
		`<style>body{font:18px/1.6 Georgia,serif;max-width:34rem;margin:18vh auto;padding:0 1.5rem;color:#1d1d1f;background:#fbfbf8}` +
		`h1{font-weight:400;font-size:2rem;margin:0 0 .5rem}a{color:#1747d1}@media(prefers-color-scheme:dark){body{color:#ececec;background:#121417}a{color:#8fb0ff}}</style>` +
		`<h1>` + title + `</h1><p>` + body + `</p><p><a href="/">earlcameron.com</a></p></html>`)
}

// logPath is a path as the logs may keep it. Whoever has the address of a
// hook, a shared chat, a canvas or a room can open it, so that part is left
// out: the logs are read, kept and copied by more than the site.
func logPath(p string) string {
	for _, prefix := range []string{"/hook/", "/share/", "/canvas/", "/watch/api/rooms/", "/watch/", "/es/watch/"} {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		key, more, sub := strings.Cut(rest, "/")
		if key == "" || prefix == "/canvas/" && key == "lib" || prefix == "/watch/" && (key == "admin" || key == "api") {
			return p
		}
		if sub {
			more = "/" + more
		}
		return prefix + "[redacted]" + more
	}
	return p
}

var (
	busyPage  = fallbackPage("Busy for a moment", "The site has more visitors than it can serve right now. Try again in a few seconds.")
	errorPage = fallbackPage("Something broke", "This page failed to render. It has been logged; try again, or start from the home page.")
)

// --- access log ------------------------------------------------------------

// accessLog writes one record per request: method, path, protocol, status,
// bytes, content coding, duration and Wire's request ID. Wire's own record
// has the same fields but one level for all: here failures log as errors, and
// healthy probes only at debug (the container health check alone is one every
// 15 s). So quietWire drops Wire's in favour of this one.
func accessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		cw := &countingWriter{ResponseWriter: w}
		defer func() {
			status := cw.status
			if status == 0 {
				status = http.StatusOK
			}
			if p := recover(); p != nil { // connection aborted mid-response
				status = 499
				defer panic(p)
			}
			level := slog.LevelInfo
			switch {
			case status >= 500:
				level = slog.LevelError
			case (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") && status == http.StatusOK:
				level = slog.LevelDebug
			}
			if !logger.Enabled(r.Context(), level) {
				return
			}
			attrs := []slog.Attr{
				slog.String("request_id", app.RequestIDFromContext(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", logPath(r.URL.Path)),
				slog.String("proto", r.Proto),
				slog.Int("status", status),
				slog.Int64("bytes", cw.bytes),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			}
			if enc := cw.encoding; enc != "" {
				attrs = append(attrs, slog.String("encoding", enc))
			}
			logger.LogAttrs(r.Context(), level, "request", attrs...)
		}()
		next.ServeHTTP(cw, r)
	})
}

type countingWriter struct {
	http.ResponseWriter
	status   int
	bytes    int64
	encoding string
}

func (w *countingWriter) WriteHeader(code int) {
	if code >= 200 && w.status == 0 {
		w.status = code
		w.encoding = w.Header().Get("Content-Encoding")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *countingWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *countingWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *countingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// quietWire drops Wire's per-request record, replaced by accessLog's.
type quietWire struct{ slog.Handler }

func (h quietWire) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Message == "http request complete" {
		return nil
	}
	return h.Handler.Handle(ctx, rec)
}

func (h quietWire) WithAttrs(as []slog.Attr) slog.Handler { return quietWire{h.Handler.WithAttrs(as)} }

func (h quietWire) WithGroup(name string) slog.Handler { return quietWire{h.Handler.WithGroup(name)} }

// newLogger reads LOG_LEVEL (debug, info, warn, error) and LOG_FORMAT (json,
// text).
func newLogger() *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if env("LOG_FORMAT", "json") == "text" {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(h)
}

// --- memory ----------------------------------------------------------------

// setMemoryLimit gives the garbage collector a soft limit of 90% of the
// container's memory limit when GOMEMLIMIT is not set, so a traffic spike
// makes it collect harder instead of the kernel killing the process.
func setMemoryLimit(logger *slog.Logger) {
	if os.Getenv("GOMEMLIMIT") != "" {
		logger.Info("memory limit", "gomemlimit", os.Getenv("GOMEMLIMIT"), "source", "env")
		return
	}
	b, err := os.ReadFile("/sys/fs/cgroup/memory.max")
	if err != nil {
		return
	}
	limit, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || limit <= 0 { // "max": no limit
		return
	}
	soft := limit / 10 * 9
	debug.SetMemoryLimit(soft)
	logger.Info("memory limit", "cgroup_bytes", limit, "gomemlimit_bytes", soft, "source", "cgroup")
}
