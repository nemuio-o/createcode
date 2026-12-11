package server

import (
	"context"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

// RunQueuedJobs claims and runs queued jobs until none remain. The serve loop
// passes its own live registry and limiter; `createcode queue run` gets fresh
// ones so a CLI process can drain the queue the same way.
func RunQueuedJobs(ctx context.Context, st *session.Store, ledger *run.Store) (int, error) {
	return runQueuedJobs(ctx, st, ledger, nil, nil, nil)
}
