//go:build (!js || !wasm) && fwdev && !production

package ui

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// isDevLoopbackRequest enforces Lock 2 for the dev-mode login bypass:
//   - RemoteAddr must be loopback (127.0.0.0/8 or ::1).
//   - Host must be loopback (localhost, 127.0.0.1, ::1, optional port).
//   - Forwarded, X-Real-IP, CF-Connecting-IP, and True-Client-IP must be absent.
//   - X-Forwarded-For must be absent unless running inside `fw dev`
//     (FW_DEV_COMPONENTS=1), whose httputil.NewSingleHostReverseProxy appends a
//     single loopback client IP to X-Forwarded-For when proxying local traffic.
//     Multi-hop or non-loopback X-Forwarded-For values are always rejected.
func isDevLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !ap.Addr().Unmap().IsLoopback() {
		return false
	}
	if !isLoopbackHost(r.Host) {
		return false
	}
	for _, hdr := range []string{"Forwarded", "X-Real-IP", "CF-Connecting-IP", "True-Client-IP"} {
		if len(r.Header.Values(hdr)) > 0 {
			return false
		}
	}
	xff := r.Header.Values("X-Forwarded-For")
	if len(xff) > 0 {
		if os.Getenv("FW_DEV_COMPONENTS") != "1" || len(xff) != 1 || strings.Contains(xff[0], ",") {
			return false
		}
		addr, err := netip.ParseAddr(strings.TrimSpace(xff[0]))
		if err != nil || !addr.Unmap().IsLoopback() {
			return false
		}
	}
	return true
}

func isLoopbackHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

func init() {
	rpc.Handle(API, AdminDevSignIn, func(ctx context.Context, _ struct{}) (AdminStatus, error) {
		sess := sessionOf(ctx)
		if !sess.devLoopback {
			if blogBackend.log != nil {
				blogBackend.log.WarnContext(ctx, "dev login bypass rejected: non-loopback or proxied request")
			}
			return AdminStatus{}, rpc.Error(http.StatusForbidden, "dev_only", "Dev sign-in is only allowed on direct loopback requests.")
		}
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		label := "dev-bypass"
		if sess.agent != "" {
			label = "dev-bypass: " + sess.agent
		}
		tok, err := s.DevSession(ctx, label)
		if err != nil {
			return AdminStatus{}, internal(ctx, "dev_signin", err)
		}
		if blogBackend.log != nil {
			blogBackend.log.WarnContext(ctx, "dev login bypass used", "agent", sess.agent)
		}
		return AdminStatus{SignedIn: true}, setSession(ctx, blog.SignedIn{Token: tok})
	})
}
