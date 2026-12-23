//go:build !js || !wasm

package ui

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// Locked chats open after the owner gives the password again, for ten
// minutes from the last time one was used, on that device only.

const unlockFor = 10 * time.Minute

type unlockSet struct {
	mu    sync.Mutex
	until map[string]time.Time // by session
}

var unlocks = &unlockSet{until: map[string]time.Time{}}

var errLocked = rpc.Error(http.StatusLocked, "locked", "This is locked. Give your password to open it.")

func (u *unlockSet) set(ctx context.Context, on bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for k, t := range u.until {
		if time.Now().After(t) {
			delete(u.until, k)
		}
	}
	if tok := sessionOf(ctx).token; on {
		u.until[tok] = time.Now().Add(unlockFor)
	} else {
		delete(u.until, tok)
	}
}

func (u *unlockSet) open(ctx context.Context) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return time.Now().Before(u.until[sessionOf(ctx).token])
}

// openable refuses a locked chat until the password has been given, and
// keeps it open while it is used.
func openable(ctx context.Context, cv chat.Conv) error {
	if !cv.Locked {
		return nil
	}
	if !unlocks.open(ctx) {
		return errLocked
	}
	unlocks.set(ctx, true)
	return nil
}

// mayUse refuses a chat, and mayShow a canvas, that is locked.
func mayUse(ctx context.Context, c *chat.Chat, conv string) error {
	cv, err := c.Store.Conv(ctx, conv)
	if err != nil {
		return err
	}
	return openable(ctx, cv)
}

func mayShow(ctx context.Context, c *chat.Chat, id string) error {
	a, err := c.Store.Canvas(ctx, id)
	if err != nil {
		return err
	}
	return openable(ctx, chat.Conv{Locked: a.Hidden})
}

func findAll(ctx context.Context, c *chat.Chat, q string) (ChatFound, error) {
	out := ChatFound{Chats: []ChatItem{}, Hits: []ChatHit{}, Docs: []ChatDocRef{}, Projects: []ChatProject{}, Files: []ChatFile{}}
	q = strings.TrimSpace(q)
	if q == "" {
		return out, nil
	}
	hits, err := c.Store.Search(ctx, q, false, 40)
	if err != nil {
		return out, err
	}
	for _, h := range hits {
		out.Hits = append(out.Hits, ChatHit{Conv: h.Conv, Title: h.Title, Msg: h.Msg, Mine: h.Role == "user", Match: h.Text, At: h.At.Unix()})
	}
	has := func(texts ...string) bool {
		all := strings.ToLower(strings.Join(texts, " "))
		for _, w := range strings.Fields(strings.ToLower(q)) {
			if !strings.Contains(all, w) {
				return false
			}
		}
		return true
	}
	cs, _, err := c.Store.Convs(ctx, chat.Filter{Query: q}, "", 200)
	if err != nil {
		return out, err
	}
	for _, v := range cs {
		if has(v.Title) && len(out.Chats) < 20 {
			out.Chats = append(out.Chats, toItem(c, v))
		}
	}
	as, err := c.Store.FindCanvases(ctx, q)
	if err != nil {
		return out, err
	}
	for _, a := range as {
		if !a.Hidden && len(out.Docs) < 20 {
			out.Docs = append(out.Docs, toDocRef(a, 0))
		}
	}
	ps, err := c.Store.Projects(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range ps {
		if has(p.Name, p.About, p.Instructions) {
			out.Projects = append(out.Projects, ChatProject{ID: p.ID, Name: p.Name, Icon: p.Icon, About: p.About, Chats: p.Chats})
		}
	}
	if out.Book, err = c.Store.Entries(ctx, chat.EntryFilter{Query: q, Done: true, Most: 30}); err != nil {
		return out, err
	}
	shorten(out.Book)
	fs, err := c.Store.FindFiles(ctx, q, 20)
	out.Files = append(out.Files, toFiles(fs)...)
	return out, err
}
