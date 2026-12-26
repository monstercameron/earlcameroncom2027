//go:build !js || !wasm

package ui

import (
	"context"
	"net/http"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/watch"
)

var (
	watchBackend *watch.Store
	watchHandler *watch.Handler
)

// UseWatch wires the Screening Room store and HTTP API handler into Package ui.
func UseWatch(s *watch.Store) {
	watchBackend = s
	if s == nil {
		watchHandler = nil
		return
	}
	watchHandler = watch.NewHandler(watch.HandlerDeps{
		Store:   s,
		IsOwner: IsOwner,
		VerifyUploadToken: func(ctx context.Context, raw string) (bool, error) {
			if blogBackend.store == nil {
				return false, nil
			}
			_, ok, err := blogBackend.store.VerifyToken(ctx, raw, blog.ScopeWatchUpload)
			return ok, err
		},
	})
}

// WatchFiles routes /watch/api/* requests straight to watch.Handler (bypassing
// Werks's 1 MB maxRPCBodyBytes limit for multi-GB uploads, Range media serving,
// X-Accel-Redirect, and SSE streams).
func WatchFiles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if watchHandler != nil && (r.URL.Path == "/watch/api" || len(r.URL.Path) > len("/watch/api/") && r.URL.Path[:len("/watch/api/")] == "/watch/api/") {
			watchHandler.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// watchHubSummary returns live Watch stats for the /hub dashboard when configured.
func watchHubSummary(ctx context.Context) (watch.Summary, bool) {
	if watchBackend == nil {
		return watch.Summary{}, false
	}
	return watchBackend.Summary(ctx), true
}

func init() {
	rpc.Handle(API, WatchAdminGet, func(ctx context.Context, _ struct{}) (watch.AdminState, error) {
		if !sessionOf(ctx).ok {
			return watch.AdminState{}, signedOut(ctx)
		}
		if watchBackend == nil {
			return watch.AdminState{}, rpc.Error(http.StatusServiceUnavailable, "watch_off", "Screening Room isn't initialized.")
		}
		return watchBackend.AdminState(ctx), nil
	})

	rpc.Handle(API, WatchAdminAct, func(ctx context.Context, in WatchAdminActIn) (watch.AdminState, error) {
		if !sessionOf(ctx).ok {
			return watch.AdminState{}, signedOut(ctx)
		}
		if watchBackend == nil {
			return watch.AdminState{}, rpc.Error(http.StatusServiceUnavailable, "watch_off", "Screening Room isn't initialized.")
		}
		var err error
		switch in.Action {
		case "setLock":
			err = watchBackend.SetSiteLocked(ctx, in.Locked)
		case "kick":
			err = watchBackend.KickMember(ctx, in.RoomID, in.MemberID, false)
		case "allowBack":
			if in.MemberID == "" { // which AllowBack takes for everyone
				return watch.AdminState{}, rpc.Error(http.StatusBadRequest, "bad_member", "Missing member ID.")
			}
			err = watchBackend.AllowBack(ctx, in.RoomID, in.MemberID)
		case "approve":
			err = watchBackend.ApproveMember(ctx, in.RoomID, in.MemberID)
		case "transferHost":
			err = watchBackend.TransferHost(ctx, in.RoomID, in.MemberID)
		case "closeRoom":
			err = watchBackend.CloseRoom(ctx, in.RoomID)
		case "closeAll":
			watchBackend.CloseAllRooms(ctx)
		case "setQuota":
			err = watchBackend.SetQuotaGB(ctx, in.QuotaGB)
		case "setRetention":
			_, err = watchBackend.SetRetentionConfig(ctx, watch.RetentionConfig{EmptyHours: in.EmptyHours, IdleHours: in.IdleHours})
		case "rescan":
			_, err = watchBackend.ScanLibrary(ctx)
		case "prune":
			watchBackend.PruneStaleRooms(ctx, watch.NowMS())
		case "deleteMedia":
			err = watchBackend.DeleteMedia(ctx, in.MediaID)
		default:
			return watch.AdminState{}, rpc.Error(http.StatusBadRequest, "bad_action", "Unknown Watch admin action.")
		}
		if err != nil {
			return watch.AdminState{}, rpc.Error(http.StatusBadRequest, "watch_err", err.Error())
		}
		return watchBackend.AdminState(ctx), nil
	})
}
