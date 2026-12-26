//go:build !js || !wasm

package ui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

func init() {
	rpc.Handle(API, HubSummary, func(ctx context.Context, _ struct{}) (HubSummaryOut, error) {
		s, err := admin(ctx)
		if err != nil {
			return HubSummaryOut{}, err
		}
		var out HubSummaryOut
		posts, _, err := s.Posts(ctx, blog.ListQuery{WithDrafts: true, Limit: 200})
		if err != nil {
			return HubSummaryOut{}, internal(ctx, "hub.posts", err)
		}
		now := time.Now().UTC()
		for _, p := range posts {
			switch {
			case p.Draft():
				out.Draft++
			case p.Published.After(now):
				out.Scheduled++
			default:
				out.Published++
			}
		}
		tokens, err := s.ListTokens(ctx)
		if err != nil {
			return HubSummaryOut{}, internal(ctx, "hub.tokens", err)
		}
		for _, tk := range tokens {
			if tk.ExpiresAt.IsZero() || tk.ExpiresAt.After(now) {
				out.ActiveTokens++
			}
		}
		if chatBackend != nil {
			out.ChatConfigured = chatBackend.Model != nil
			if chatBackend.Model != nil {
				out.ChatModel = chatBackend.Model.Model
			}
			if chatBackend.Store != nil {
				if n, err := chatBackend.Store.ActiveConvCount(ctx); err == nil {
					out.ActiveChats = n
				}
			}
		}
		if jobsBackend != nil {
			if st, err := jobsBackend.HubStats(ctx); err == nil {
				out.JobsTotal = st.TotalLeads
				out.JobsActive = st.ActivePipeline
				out.JobsOverdue = st.OverdueFollowUps
				out.JobsInterviews = st.UpcomingInterview + st.Interviewing
			}
		}
		if ws, ok := watchHubSummary(ctx); ok {
			out.WatchLocked = ws.SiteLocked
			out.WatchRooms = ws.ActiveRooms
			out.WatchViewers = ws.ActiveViewers
			out.WatchMedia = ws.MediaCount
		}
		return out, nil
	})

	rpc.Handle(API, AdminTokens, func(ctx context.Context, _ struct{}) ([]APITokenInfo, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		list, err := s.ListTokens(ctx)
		if err != nil {
			return nil, internal(ctx, "tokens.list", err)
		}
		out := make([]APITokenInfo, 0, len(list))
		for _, tk := range list {
			out = append(out, toTokenInfo(tk))
		}
		return out, nil
	})

	rpc.Handle(API, AdminCreateToken, func(ctx context.Context, in CreateTokenIn) (CreatedTokenOut, error) {
		s, err := admin(ctx)
		if err != nil {
			return CreatedTokenOut{}, err
		}
		switch err := s.Confirm(ctx, blogBackend.throttle, in.Password); {
		case errors.Is(err, blog.ErrThrottled):
			return CreatedTokenOut{}, throttled(ctx)
		case errors.Is(err, blog.ErrBadCredentials), errors.Is(err, blog.ErrNoAuthor):
			return CreatedTokenOut{}, rpc.Error(http.StatusUnauthorized, "bad_password", "Password is incorrect.", map[string]string{"password": "Check your current password."})
		case err != nil:
			return CreatedTokenOut{}, internal(ctx, "tokens.verify", err)
		}
		var ttl time.Duration
		switch in.TTLDays {
		case 0:
			ttl = 0
		case 30, 90, 365:
			ttl = time.Duration(in.TTLDays) * 24 * time.Hour
		default:
			return CreatedTokenOut{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_ttl", "Choose a valid expiration window.", map[string]string{"ttl": "Choose Never, 30 days, 90 days, or 1 year."})
		}
		raw, info, err := s.CreateToken(ctx, in.Name, in.Scopes, ttl)
		switch {
		case errors.Is(err, blog.ErrInvalidTokenName):
			return CreatedTokenOut{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_name", "Enter a token name.", map[string]string{"name": "Required (up to 120 characters)."})
		case errors.Is(err, blog.ErrInvalidTokenScope):
			return CreatedTokenOut{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_scope", "Select at least one valid scope.", map[string]string{"scopes": "Choose at least one scope."})
		case errors.Is(err, blog.ErrInvalidTokenTTL):
			return CreatedTokenOut{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_ttl", "Choose a valid expiration window.", map[string]string{"ttl": "Expiration cannot be negative."})
		case err != nil:
			return CreatedTokenOut{}, internal(ctx, "tokens.create", err)
		}
		if blogBackend.log != nil {
			blogBackend.log.InfoContext(ctx, "api token created", "name", info.Name, "prefix", info.Prefix, "scopes", info.Scopes)
		}
		return CreatedTokenOut{Token: raw, Info: toTokenInfo(info)}, nil
	})

	rpc.Handle(API, AdminRevokeToken, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.RevokeToken(ctx, id); err != nil {
			return struct{}{}, internal(ctx, "tokens.revoke", err)
		}
		if blogBackend.log != nil {
			blogBackend.log.InfoContext(ctx, "api token revoked", "id", id)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, AdminSignIns, func(ctx context.Context, _ struct{}) ([]SignInOut, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		recs, err := s.RecentSignIns(ctx, 50)
		if err != nil {
			return nil, internal(ctx, "signins.list", err)
		}
		out := make([]SignInOut, 0, len(recs))
		for i, r := range recs {
			out = append(out, SignInOut{
				Row:   i,
				At:    r.At.Format(time.RFC3339),
				OK:    r.OK,
				Agent: r.Agent,
			})
		}
		return out, nil
	})

	rpc.Handle(API, AdminDevices, func(ctx context.Context, _ struct{}) ([]DeviceOut, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		list, err := s.ListTrustedDevices(ctx, sessionOf(ctx).device)
		if err != nil {
			return nil, internal(ctx, "devices.list", err)
		}
		out := make([]DeviceOut, 0, len(list))
		for _, d := range list {
			out = append(out, DeviceOut{ID: d.ID, Browser: browserName(d.Agent), Agent: d.Agent, Current: d.Current,
				CreatedAt: d.CreatedAt.Format(time.RFC3339), LastUsedAt: d.LastUsedAt.Format(time.RFC3339), ExpiresAt: d.ExpiresAt.Format(time.RFC3339)})
		}
		return out, nil
	})

	rpc.Handle(API, AdminRevokeDevice, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if id <= 0 { // 0 would be every device
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_device", "That device isn't on the list.")
		}
		return struct{}{}, revokeDevice(ctx, s, id)
	})

	rpc.Handle(API, AdminRevokeDevices, func(ctx context.Context, _ struct{}) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, revokeDevice(ctx, s, 0)
	})

	rpc.Handle(API, AdminSessions, func(ctx context.Context, _ struct{}) ([]SessionOut, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		list, err := s.Logins(ctx, sessionOf(ctx).token)
		if err != nil {
			return nil, internal(ctx, "sessions.list", err)
		}
		out := make([]SessionOut, 0, len(list))
		for _, l := range list {
			out = append(out, SessionOut{ID: l.ID, Browser: browserName(l.Agent), Agent: l.Agent, Current: l.Mine,
				CreatedAt: l.Created.UTC().Format(time.RFC3339), SeenAt: l.Seen.UTC().Format(time.RFC3339)})
		}
		return out, nil
	})

	rpc.Handle(API, AdminEndSession, func(ctx context.Context, id string) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if id == "" { // to the store that is every other session
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "invalid_session", "That session isn't on the list.")
		}
		return struct{}{}, endSession(ctx, s, id)
	})

	rpc.Handle(API, AdminEndSessions, func(ctx context.Context, _ struct{}) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, endSession(ctx, s, "")
	})
}

func endSession(ctx context.Context, s *blog.Store, id string) error {
	if err := s.EndLogin(ctx, id, sessionOf(ctx).token); err != nil && !errors.Is(err, blog.ErrNotFound) {
		return internal(ctx, "sessions.end", err)
	}
	return nil
}

func toTokenInfo(tk blog.TokenInfo) APITokenInfo {
	out := APITokenInfo{
		ID:        tk.ID,
		Name:      tk.Name,
		Prefix:    tk.Prefix,
		Scopes:    tk.Scopes,
		CreatedAt: tk.CreatedAt.Format(time.RFC3339),
	}
	if !tk.LastUsedAt.IsZero() {
		out.LastUsedAt = tk.LastUsedAt.Format(time.RFC3339)
	}
	if !tk.ExpiresAt.IsZero() {
		out.ExpiresAt = tk.ExpiresAt.Format(time.RFC3339)
	}
	return out
}
