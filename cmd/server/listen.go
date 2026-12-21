//go:build !js || !wasm

package main

import (
	"context"
	"net"
	"syscall"
)

// listenTCP binds addr. With reusePort (REUSE_PORT=1, Linux) the socket sets
// SO_REUSEPORT, so a new server process can bind the same port and start
// taking connections while the old one drains after SIGTERM: a restart with
// no refused connections, for systemd or bare-metal deploys. (Containers on
// a published port get the same from the orchestrator instead.) HTTP/3 does
// not share its UDP port this way, since the kernel would split one QUIC
// connection's packets across the two processes; the new process's h3
// service retries until the old one lets go.
func listenTCP(ctx context.Context, addr string, reusePort bool) (net.Listener, error) {
	lc := net.ListenConfig{}
	if reusePort {
		lc.Control = func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) { serr = setReusePort(fd) }); err != nil {
				return err
			}
			return serr
		}
	}
	return lc.Listen(ctx, "tcp", addr)
}
