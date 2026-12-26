//go:build !js || !wasm

package main

import (
	"context"
	"log/slog"

	"github.com/monstercameron/earlcameroncom2027/chat"
	"github.com/monstercameron/earlcameroncom2027/jobs"
	"github.com/monstercameron/earlcameroncom2027/ui"
)

// openJobs opens DATA_DIR/jobs/jobs.db (100% SQLite-compatible with
// job_search.sqlite3), registers it with the UI RPCs & file/MCP handlers,
// and attaches passive read/update tools to Glimmer chat when active.
func openJobs(ctx context.Context, dir string, chatSvc *chat.Chat, logger *slog.Logger) (*jobs.Store, error) {
	s, err := jobs.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	ui.UseJobs(s)
	if chatSvc != nil {
		chatSvc.UseJobs(s)
	}
	if st, err := s.HubStats(ctx); err == nil {
		logger.Info("jobs on", "db", s.DBPath(), "leads", st.TotalLeads, "active", st.ActivePipeline, "overdue", st.OverdueFollowUps)
	}
	return s, nil
}
