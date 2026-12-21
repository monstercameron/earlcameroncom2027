//go:build !js || !wasm

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// h3Service serves HTTP/3 over QUIC on the TLS port number, over UDP, and
// is never fatal: HTTP/3 is an upgrade that browsers discover through
// Alt-Svc, so when the UDP port cannot be bound (blocked, taken, no UDP
// published from the container) or the QUIC server dies, the site carries on
// over HTTP/1.1 and HTTP/2, stops advertising h3, and retries with backoff.
//
// Go 1.28's net/http has HTTP/3 internally but no public server
// (ListenAndServeTLS refuses Protocols with HTTP3), and Werks'
// app.ListenAndServeHTTP3 seam has no Shutdown or bind/serve split
// (GoWebFrameWerks#176), so quic-go serves it directly.
type h3Service struct {
	addr    string
	tls     *tls.Config
	handler http.Handler
	logger  *slog.Logger

	// listen binds the UDP socket; a field so tests can make it fail.
	listen     func(addr string) (net.PacketConn, error)
	minBackoff time.Duration
	maxBackoff time.Duration

	up     atomic.Bool
	mu     sync.Mutex
	srv    *http3.Server
	closed bool
	done   chan struct{}
}

func newH3Service(addr string, tc *tls.Config, h http.Handler, logger *slog.Logger) *h3Service {
	return &h3Service{
		addr: addr, tls: tc, handler: h, logger: logger,
		listen:     func(a string) (net.PacketConn, error) { return net.ListenPacket("udp", a) },
		minBackoff: time.Second,
		maxBackoff: 5 * time.Minute,
		done:       make(chan struct{}),
	}
}

// Up reports whether HTTP/3 is being served right now.
func (h *h3Service) Up() bool { return h.up.Load() }

// Run keeps HTTP/3 up until ctx ends or Shutdown is called.
func (h *h3Service) Run(ctx context.Context) {
	defer close(h.done)
	backoff := h.minBackoff
	for ctx.Err() == nil && !h.isClosed() {
		conn, err := h.listen(h.addr)
		if err != nil {
			h.logger.Warn("http3 unavailable, serving HTTP/1.1 and HTTP/2 only",
				"addr", h.addr, "err", err, "retry_in", backoff.String())
			if !sleep(ctx, backoff) {
				return
			}
			backoff = min(2*backoff, h.maxBackoff)
			continue
		}
		srv := h.server()
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			conn.Close()
			return
		}
		h.srv = srv
		h.mu.Unlock()

		h.up.Store(true)
		h.logger.Info("http3 serving", "addr", conn.LocalAddr().String())
		started := time.Now()
		err = srv.Serve(conn)
		h.up.Store(false)
		conn.Close()
		if ctx.Err() != nil || h.isClosed() {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = h.minBackoff // it ran fine for a while: retry promptly
		}
		h.logger.Error("http3 stopped, serving HTTP/1.1 and HTTP/2 only",
			"err", err, "retry_in", backoff.String())
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(2*backoff, h.maxBackoff)
	}
}

func (h *h3Service) server() *http3.Server {
	return &http3.Server{
		Handler:   h.handler,
		TLSConfig: http3.ConfigureTLSConfig(h.tls.Clone()),
		QUICConfig: &quic.Config{
			MaxIdleTimeout:        60 * time.Second,
			KeepAlivePeriod:       20 * time.Second,
			MaxIncomingStreams:    250,
			MaxIncomingUniStreams: 16,
		},
		MaxHeaderBytes:    64 << 10,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		Logger:            h.logger,
	}
}

func (h *h3Service) isClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

// Shutdown stops advertising and accepting HTTP/3, sends GOAWAY, and waits
// for open requests until ctx ends.
func (h *h3Service) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	h.closed = true
	srv := h.srv
	h.mu.Unlock()
	h.up.Store(false)
	if srv == nil {
		return nil
	}
	err := srv.Shutdown(ctx)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, quic.ErrServerClosed) {
		return nil
	}
	return err
}

// Close drops every QUIC connection at once, for when the drain deadline
// has passed.
func (h *h3Service) Close() error {
	h.mu.Lock()
	h.closed = true
	srv := h.srv
	h.mu.Unlock()
	h.up.Store(false)
	if srv == nil {
		return nil
	}
	return srv.Close()
}

// altSvc advertises HTTP/3 only while it is actually up, and tells clients
// to forget an earlier advertisement while it is down, so browsers never keep
// trying a dead UDP port for a day. It sits outside every other handler so
// public files, assets and errors carry it too, which Werks'
// WithHTTP3AltSvc does not do (GoWebFrameWerks#176).
func altSvc(h3 interface{ Up() bool }, port int, maxAge time.Duration, next http.Handler) http.Handler {
	up := `h3=":` + strconv.Itoa(port) + `"; ma=` + strconv.Itoa(int(maxAge/time.Second))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h3.Up() {
			w.Header().Set("Alt-Svc", up)
		} else {
			w.Header().Set("Alt-Svc", "clear")
		}
		next.ServeHTTP(w, r)
	})
}

// sleep waits d, or returns false when ctx ends first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
