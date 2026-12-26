//go:build !js || !wasm

package main

import (
	"context"
	"log/slog"
	"time"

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

// watchBoards keeps the saved employer searches fresh until ctx ends. The
// returned stop ends the watch and waits for a check in progress, so the
// database can be closed after it.
func watchBoards(ctx context.Context, s *jobs.Store) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.MonitorEmployerSearches(ctx, time.Hour)
	}()
	return func() {
		cancel()
		<-done
	}
}
