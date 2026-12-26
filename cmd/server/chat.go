package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// secret reads a key from the file that NAME_FILE names, or from NAME.
func secret(name string, logger *slog.Logger) string {
	f := os.Getenv(name + "_FILE")
	if f == "" {
		return os.Getenv(name)
	}
	b, err := os.ReadFile(f)
	if err != nil {
		logger.Error("can't read "+name+"_FILE", "err", err)
	}
	return strings.TrimSpace(string(b))
}

// openChat connects the private chat page to Earl's own model. It needs
// GLIMMER_URL (the gateway, http://host:port) and the key, from
// GLIMMER_KEY_FILE or GLIMMER_KEY; the key never leaves the server. With
// BRAVE_API_KEY (or BRAVE_API_KEY_FILE) it can also search the web, and with
// SPEECH_URL and SPEECH_KEY (or SPEECH_KEY_FILE) it speaks and listens itself.
// RAG_URL and RAG_KEY (or RAG_KEY_FILE) are the store of documents it can
// search. Without GLIMMER_URL the page says chat isn't set up and everything
// else works as before.
func openChat(ctx context.Context, dir string, logger *slog.Logger) (*chat.Chat, func(), error) {
	base, key := strings.TrimSpace(os.Getenv("GLIMMER_URL")), secret("GLIMMER_KEY", logger)
	if base == "" || key == "" {
		logger.Info("chat off: GLIMMER_URL and GLIMMER_KEY_FILE aren't set")
		return nil, func() {}, nil
	}
	s, err := chat.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	c, err := chat.New(ctx, s, chat.NewGlimmer(base, key, env("GLIMMER_MODEL", "muse-glimmer-1.5")), chat.NewWeb(secret("BRAVE_API_KEY", logger)), logger)
	if err != nil {
		s.Close()
		return nil, nil, err
	}
	if base, key := strings.TrimSpace(os.Getenv("SPEECH_URL")), secret("SPEECH_KEY", logger); base != "" && key != "" {
		c.UseSpeech(chat.NewSpeech(base, key, logger))
	}
	if base, key := strings.TrimSpace(os.Getenv("RAG_URL")), secret("RAG_KEY", logger); base != "" && key != "" {
		c.Library = chat.NewLibrary(base, key, logger)
	}
	if base := os.Getenv("GOOGLE_STANDIN"); base != "" { // for tests: never Google itself
		c.UseGoogle(chat.NewGoogle(base))
	}
	ui.UseChat(c)
	go c.RunTasks(ctx)
	logger.Info("chat on", "model", c.Model.Model, "web_search", c.Web.BraveKey != "", "speech", c.Speech != nil, "library", c.Library != nil)
	return c, func() { _ = s.Close() }, nil
}
