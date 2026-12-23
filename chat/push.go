//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/push"
)

// Notifications reach the owner's devices through their browsers' push
// services, with no page open. The keys that sign them are made once and
// kept with the settings.

func (c *Chat) pushKeys(ctx context.Context) (push.VAPIDKeys, error) {
	c.pushMu.Lock()
	defer c.pushMu.Unlock()
	var k push.VAPIDKeys
	if json.Unmarshal([]byte(c.Store.Setting(ctx, "vapid")), &k) == nil && k.PublicKey != "" {
		return k, nil
	}
	made, err := push.GenerateVAPIDKeys()
	if err != nil {
		return k, err
	}
	return *made, c.Store.SetSetting(ctx, "vapid", toJSON(made))
}

// PushKey is the public key a browser subscribes with.
func (c *Chat) PushKey(ctx context.Context) (string, error) {
	k, err := c.pushKeys(ctx)
	return k.PublicKey, err
}

// nudge is Notify, but not in the hours the owner wants quiet.
func (c *Chat) nudge(ctx context.Context, m push.PushMessage) {
	if !c.quietNow(ctx) {
		_, _ = c.Notify(ctx, m)
	}
}

// quietNow tells whether these are the owner's quiet hours.
func (c *Chat) quietNow(ctx context.Context) bool {
	from, to, ok := strings.Cut(c.Prefs(ctx).Quiet, "-") // 22:00-07:00
	if !ok {
		return false
	}
	now := inZone(c.Store.now(), c.Store.Setting(ctx, "tz")).Format("15:04")
	if from <= to {
		return now >= from && now < to
	}
	return now >= from || now < to
}

// Notify sends a notification to every subscribed device, and forgets those
// that have unsubscribed. It returns how many took it.
func (c *Chat) Notify(ctx context.Context, m push.PushMessage) (int, error) {
	subs, err := c.Store.PushSubs(ctx)
	if err != nil || len(subs) == 0 {
		return 0, err
	}
	keys, err := c.pushKeys(ctx)
	if err != nil {
		return 0, err
	}
	m.Icon = "/apple-touch-icon.png"
	client := &http.Client{Timeout: 15 * time.Second}
	n := 0
	for _, raw := range subs {
		var s push.PushSubscription
		if json.Unmarshal([]byte(raw), &s) != nil {
			continue
		}
		_, e := push.Send(ctx, s, []byte(toJSON(m)), push.SendOptions{Subscriber: PushContact, VAPID: keys, TTL: 12 * time.Hour, Urgency: "high", HTTPClient: client})
		switch {
		case e == nil:
			n++
		case errors.Is(e, push.ErrSubscriptionExpired):
			_ = c.Store.DeletePush(ctx, s.Endpoint)
		default:
			err = e
			c.Log.WarnContext(ctx, "chat push", "err", e)
		}
	}
	if n > 0 {
		err = nil
	}
	return n, err
}

// PushContact says whose server is asking, which push services require.
const PushContact = "https://www.earlcameron.com"
