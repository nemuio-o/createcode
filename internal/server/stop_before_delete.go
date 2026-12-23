package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

const (
	// codeRunActive marks a 409 that a repeat with stopRunning can get past.
	codeRunActive   = "run_active"
	sessionStopWait = 10 * time.Second
)

func stopRunningQuery(r *http.Request) bool {
	return r.URL.Query().Get("stopRunning") == "true"
}

// removeSessions calls remove, which must return a RunActiveError and change
// nothing when a session is running. With stop it ends those runs and tries
// again; without it, or when a run does not end, it answers 409. ok is false
// when an answer was already written; any other error is returned.
func (s *server) removeSessions(w http.ResponseWriter, r *http.Request, stop bool, remove func() error) (ok bool, err error) {
	for attempt := 0; ; attempt++ {
		err := remove()
		var active *session.RunActiveError
		if !errors.As(err, &active) {
			return true, err
		}
		if !stop {
			writeProblemCode(w, http.StatusConflict, codeRunActive, active.Error()+", or pass stopRunning=true")
			return false, nil
		}
		if attempt == 2 {
			writeProblemCode(w, http.StatusConflict, codeRunActive, "the run did not stop; nothing was deleted")
			return false, nil
		}
		s.stopSessionRuns(r.Context(), active.SessionIDs)
	}
}

// liveSessionError reports a run that is still winding down in this process,
// also after its row in the run table has ended.
func (s *server) liveSessionError(ids ...string) error {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	found := map[string]bool{}
	var active []string
	for _, sessionID := range s.live.Active() {
		if wanted[sessionID] && !found[sessionID] {
			found[sessionID] = true
			active = append(active, sessionID)
		}
	}
	if len(active) > 0 {
		return &session.RunActiveError{SessionIDs: active}
	}
	return nil
}

// stopSessionRuns asks every run of the sessions to stop and waits for them.
func (s *server) stopSessionRuns(ctx context.Context, sessionIDs []string) {
	wanted := map[string]bool{}
	for _, id := range sessionIDs {
		wanted[id] = true
	}
	for runID, sessionID := range s.live.Active() {
		if wanted[sessionID] {
			s.live.Cancel(runID)
		}
	}
	for _, id := range sessionIDs {
		if s.ledger != nil {
			if err := s.ledger.CancelPendingSession(ctx, id, "stopped before it started"); err != nil {
				log.Printf("warning: pending run stop for session %s: %v", id, err)
			}
			if _, err := s.ledger.RequestStopSession(ctx, id); err != nil {
				log.Printf("warning: run stop for session %s: %v", id, err)
			}
		}
		s.emitSession(id, "cancel", map[string]string{"session": id})
	}
	deadline := time.Now().Add(sessionStopWait)
	for s.sessionsRunning(ctx, sessionIDs) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	if s.ledger == nil {
		return
	}
	for _, id := range sessionIDs {
		if s.liveSessionError(id) != nil || !s.sessionsRunning(ctx, []string{id}) {
			continue
		}
		// The process that owned the run may be gone; this ends the thread's runs with no live lease.
		if err := s.ledger.ReconcileSession(ctx, id, time.Now().UnixMilli()); err != nil {
			log.Printf("warning: run reconcile before delete: %v", err)
		}
	}
}

func (s *server) sessionsRunning(ctx context.Context, sessionIDs []string) bool {
	if s.liveSessionError(sessionIDs...) != nil {
		return true
	}
	for _, id := range sessionIDs {
		if active, err := s.st.HasActiveRun(ctx, id); err != nil || active {
			return true
		}
	}
	return false
}
