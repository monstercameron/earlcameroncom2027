//go:build !js || !wasm

package ui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/chat"
)

// plainErr shows the owner an error that was written for them.
func plainErr(err error) error {
	if err == nil || errors.Is(err, chat.ErrNotFound) || errors.Is(err, context.Canceled) {
		return err
	}
	return rpc.Error(http.StatusUnprocessableEntity, "refused", sentence(err))
}

func sentence(err error) string {
	s := strings.TrimSuffix(err.Error(), ".")
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func init() {
	chatQuery(ChatAgenda, func(ctx context.Context, c *chat.Chat, in ChatAgendaIn) (ChatAgendaOut, error) {
		if _, err := time.LoadLocation(in.TZ); err == nil && in.TZ != "" && c.Store.Setting(ctx, "tz") == "" {
			_ = c.Store.SetSetting(ctx, "tz", in.TZ)
		}
		a, err := c.Agenda(ctx, in.From, in.To)
		out := ChatAgendaOut{Agenda: a}
		if errors.Is(err, chat.ErrNoGoogle) {
			out.Problem = "Your Google calendar isn't connected yet, so this is what is in your notebook, and Glimmer's tasks."
		} else if errors.Is(err, context.Canceled) {
			return out, err
		} else if err != nil {
			out.Problem = sentence(err)
		}
		return out, nil
	})
	chatAction(ChatSaveGoogle, func(ctx context.Context, c *chat.Chat, in ChatGoogleIn) (struct{}, error) {
		if len(in.Client)+len(in.Secret) > 10_000 {
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "too_long", "That is too much to save.")
		}
		return struct{}{}, plainErr(c.SaveGoogle(ctx, in.Client, in.Secret))
	})
	chatAction(ChatGoogleTo, func(ctx context.Context, c *chat.Chat, origin string) (string, error) {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			return "", chat.ErrNotFound
		}
		page, err := c.SignInGoogle(ctx, u.Scheme+"://"+u.Host+"/chat/oauth")
		if p, e := url.Parse(page); err == nil && page != "" && (e != nil || p.Scheme != "https" && p.Scheme != "http") {
			return "", rpc.Error(http.StatusBadGateway, "google", "Google's sign-in page has an address that can't be opened.")
		}
		return page, plainErr(err)
	})
	chatAction(ChatGoogleOut, func(ctx context.Context, c *chat.Chat, _ struct{}) (struct{}, error) {
		return struct{}{}, c.SignOutGoogle(ctx)
	})
	chatQuery(ChatPapers, func(ctx context.Context, c *chat.Chat, _ struct{}) ([]ChatPaper, error) {
		l, err := c.Papers(ctx)
		out := []ChatPaper{}
		for _, p := range l {
			out = append(out, ChatPaper{ID: p.ID, Name: p.Name, URL: chat.FilePrefix + p.File, State: p.Status, Why: p.Why})
		}
		return out, plainErr(err)
	})
	chatAction(ChatFixPaper, func(ctx context.Context, c *chat.Chat, in ChatPaperFix) (struct{}, error) {
		if in.Drop != "" {
			return struct{}{}, plainErr(c.DropPaper(ctx, in.Drop))
		}
		return struct{}{}, plainErr(c.AddPaper(ctx, in.Add))
	})
}
