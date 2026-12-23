//go:build !js || !wasm

package chat

import (
	"context"
	"errors"
	"net/http"
)

// Lockdown keeps everything here: Glimmer has no web, no connectors, no
// calendar and no mail, and
// the server asks nobody outside anything for the chats. It holds for
// replies at work, tasks and the chats that they start.

// ErrLockdown is why something outside can't be reached.
var ErrLockdown = errors.New("lockdown is on, so nothing outside this server can be reached. It can be turned off under Settings, Safety")

// Lockdown says whether it is on.
func (c *Chat) Lockdown(ctx context.Context) bool { return c.Prefs(ctx).Lockdown }

// outward are the tools that ask something outside.
var outward = []string{"web_search", "read_page", "lookups", "calendar", "mail"}

// gate lets requests out while lockdown is off. Connections that are open
// already meet it too.
type gate struct {
	shut func(context.Context) bool
	next http.RoundTripper
}

func (g gate) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.shut != nil && g.shut(context.WithoutCancel(r.Context())) {
		return nil, ErrLockdown
	}
	return g.next.RoundTrip(r)
}

func (c *Chat) gated(next http.RoundTripper) http.RoundTripper { return gate{c.Lockdown, next} }

// do sends a request, and says plainly when lockdown stops it.
func (w *Web) do(r *http.Request) (*http.Response, error) {
	res, err := w.client.Do(r)
	if errors.Is(err, ErrLockdown) {
		return nil, ErrLockdown
	}
	return res, err
}
