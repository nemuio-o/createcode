package session

import (
	"context"
	"database/sql"
	"fmt"
)

// RunActiveError is returned instead of deleting or trashing a session that has
// a pending or running run. Stop the run first.
type RunActiveError struct {
	SessionIDs []string
}

func (e *RunActiveError) Error() string {
	if len(e.SessionIDs) == 1 {
		return fmt.Sprintf("session %s has an active run; stop it first", e.SessionIDs[0])
	}
	return fmt.Sprintf("%d sessions have an active run; stop them first", len(e.SessionIDs))
}

// refuseActiveTx returns a RunActiveError when any of ids has an active run.
func refuseActiveTx(ctx context.Context, tx *sql.Tx, ids []string) error {
	exists, err := tableExistsTx(ctx, tx, "run")
	if err != nil || !exists {
		return err
	}
	running, err := queryStringIDs(ctx, tx, `SELECT DISTINCT session_id FROM run WHERE status IN ('pending','running')`)
	if err != nil {
		return err
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	var active []string
	for _, id := range running {
		if wanted[id] {
			active = append(active, id)
		}
	}
	if len(active) > 0 {
		return &RunActiveError{SessionIDs: active}
	}
	return nil
}
