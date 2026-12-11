package server

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/trigger"
)

type triggerWatcher struct {
	cancel    context.CancelFunc
	sessionID string
	config    string
}

// restoreTriggerWatchers reconnects persisted rules after restart. A session
// supplies temporary-workspace ownership when one exists; ordinary project
// roots remain usable even when their old sessions were archived or removed.
func (s *server) restoreTriggerWatchers(ctx context.Context, watchDirs []string) {
	sessions, err := s.st.ListSessions(ctx)
	if err != nil {
		log.Printf("warning: trigger session scan: %v", err)
	}
	sessionFor := func(root string) string {
		for _, candidate := range sessions {
			if candidate.CWD != "" && sameWorkspacePath(candidate.CWD, root) {
				return candidate.ID
			}
		}
		return ""
	}
	for _, dir := range watchDirs {
		s.updateTriggerWatcher(dir, sessionFor(dir), trigger.Load(dir))
	}
	projects, err := s.st.ListProjects(ctx)
	if err != nil {
		log.Printf("warning: trigger workspace scan: %v", err)
		return
	}
	for _, project := range projects {
		cfg := trigger.Load(project.Path)
		if len(cfg.Triggers) == 0 {
			continue
		}
		s.updateTriggerWatcher(project.Path, sessionFor(project.Path), cfg)
	}
}

func triggerWorkspaceKey(root string) string {
	absolute, err := filepath.Abs(root)
	if err == nil {
		root = absolute
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return filepath.Clean(root)
}

// updateTriggerWatcher atomically replaces the process-local watcher for one
// workspace. trigger.Watch snapshots files at startup, so replacing it after a
// config write also starts from the current tree and does not replay old edits.
func (s *server) updateTriggerWatcher(root, sessionID string, cfg trigger.Config) {
	key := triggerWorkspaceKey(root)
	encoded, _ := json.Marshal(cfg)
	configKey := string(encoded)
	s.triggerWatchMu.Lock()
	if s.triggerWatchers == nil {
		s.triggerWatchers = make(map[string]*triggerWatcher)
	}
	if current := s.triggerWatchers[key]; current != nil {
		if current.sessionID == sessionID && current.config == configKey {
			s.triggerWatchMu.Unlock()
			return
		}
		current.cancel()
		delete(s.triggerWatchers, key)
	}
	if len(cfg.Triggers) == 0 || s.backgroundCtx == nil || s.backgroundCtx.Err() != nil || s.ledger == nil || s.triggerWatchClose {
		s.triggerWatchMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.backgroundCtx)
	watcher := &triggerWatcher{cancel: cancel, sessionID: sessionID, config: configKey}
	s.triggerWatchers[key] = watcher
	s.backgroundWorkers.Add(1)
	s.triggerWatchMu.Unlock()

	log.Printf("watching %s (%d trigger(s))", root, len(cfg.Triggers))
	go func() {
		defer s.backgroundWorkers.Done()
		if err := trigger.Watch(ctx, root, cfg, 2*time.Second, func(ev trigger.Event) {
			s.triggerWatchMu.Lock()
			active := s.triggerWatchers[key] == watcher
			s.triggerWatchMu.Unlock()
			if !active || ctx.Err() != nil {
				return
			}
			if sessionID != "" {
				sess, err := s.st.GetSession(ctx, sessionID)
				if err != nil || !sameWorkspacePath(sess.CWD, root) {
					return
				}
			}
			if err := s.checkWorkspaceSession(ctx, root, sessionID); err != nil {
				return
			}
			unlock, err := s.lockPromptWorkspace(ctx, sessionID, root)
			if err != nil {
				return
			}
			_, enqueueErr := s.ledger.EnqueueJob(ctx, sessionID, ev.Trigger.Prompt, agent.ModePlan, root)
			unlock()
			if enqueueErr != nil && ctx.Err() == nil {
				log.Printf("warning: trigger enqueue: %v", enqueueErr)
			}
		}); err != nil && ctx.Err() == nil {
			log.Printf("warning: trigger watcher %s stopped: %v", root, err)
		}
	}()
}
