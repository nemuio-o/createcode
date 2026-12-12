package server

import (
	"context"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func RunQueuedJobs(ctx context.Context, st *session.Store, ledger *run.Store) (int, error) {
	return runQueuedJobs(ctx, st, ledger, nil, nil, nil)
}
