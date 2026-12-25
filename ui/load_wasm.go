//go:build js && wasm

package ui

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// detachLoad runs a router.Loaded loader through app.Go so its RPC calls get a
// context stripped of the caller's DOM event-dispatch scope. router/navigate.go
// derives navCtx and pageCtx from hc.ctx without jsutil.WithoutEventDispatch,
// so click navigations panic in rpc.awaitPromise under fw dev
// (GoWebFrameWerks#273).
func detachLoad[T any](fn func(context.Context, *router.Context) (T, error)) func(context.Context, *router.Context) (T, error) {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, rc *router.Context) (T, error) {
		var zero T
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		owner, _ := rx.OwnerFromContext(ctx)
		if owner != nil && owner.Disposed() {
			return zero, context.Canceled
		}
		type result struct {
			val T
			err error
		}
		ch := make(chan result, 1)
		var once sync.Once
		finish := func(r result) {
			once.Do(func() { ch <- r })
		}
		if owner != nil {
			// Guard against app.Go returning early if owner is disposed before
			// the spawned goroutine starts (pageCtx does not inherit navCtx cancellation).
			owner.OnCleanup(func() { finish(result{err: context.Canceled}) })
		}
		app.Go(ctx, func(detached context.Context) {
			var r result
			defer func() {
				if p := recover(); p != nil {
					finish(result{err: &app.PanicError{Value: p}})
					return
				}
				finish(r)
			}()
			r.val, r.err = fn(detached, rc)
		})
		select {
		case r := <-ch:
			return r.val, r.err
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
}
