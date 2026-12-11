package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

// maxRunTimeoutSeconds is the largest wall-clock limit a single run may set.
const maxRunTimeoutSeconds = 24 * 60 * 60

// errWallClockTimeout is the context cause installed when a run exceeds its
// wall-clock limit. It is distinct from an intentional cancellation so the run
// can end as failed instead of cancelled.
var errWallClockTimeout = errors.New("wall-clock timeout")

type runTimeoutKey struct{}

func withRunTimeout(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, runTimeoutKey{}, d)
}

func runTimeoutFromContext(ctx context.Context) time.Duration {
	if d, ok := ctx.Value(runTimeoutKey{}).(time.Duration); ok {
		return d
	}
	return 0
}

// wallClockTimedOut reports whether a context ended because of the wall-clock
// limit rather than an intentional cancellation.
func wallClockTimedOut(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errWallClockTimeout)
}

func wallClockErrorText(d time.Duration) string {
	return fmt.Sprintf("wall-clock timeout after %s", d)
}

// parseRunTimeoutEnv reads CREATECODE_RUN_TIMEOUT as a Go duration. Empty and
// "0" mean no limit; an invalid value also means no limit and is logged once.
func parseRunTimeoutEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CREATECODE_RUN_TIMEOUT"))
	if raw == "" || raw == "0" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Printf("CREATECODE_RUN_TIMEOUT=%q is not a valid duration; wall-clock run timeout disabled", raw)
		return 0
	}
	if max := time.Duration(maxRunTimeoutSeconds) * time.Second; d > max {
		log.Printf("CREATECODE_RUN_TIMEOUT=%q exceeds the 24h maximum; clamped", raw)
		return max
	}
	return d
}

// effectiveRunTimeout resolves a per-request timeout in seconds against the
// server default. Zero selects the default.
func (s *server) effectiveRunTimeout(seconds int) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return s.runTimeout
}

// finalizeWallClock overwrites the run result after a wall-clock timeout so the
// run ends failed with a stable reason and message, regardless of how the
// executor classified the deadline. It runs unowned because the executor may
// already have released its lease.
func (s *server) finalizeWallClock(ctx context.Context, runID string, d time.Duration) {
	if s.ledger == nil || runID == "" || !wallClockTimedOut(ctx) {
		return
	}
	finishCtx := context.WithoutCancel(ctx)
	turns := 0
	if rn, err := s.ledger.GetRun(finishCtx, runID); err == nil && rn != nil {
		turns = rn.Turns
	}
	_ = s.ledger.SetRunError(finishCtx, runID, wallClockErrorText(d))
	_ = s.ledger.SetRunProgress(finishCtx, runID, turns, "wall-clock")
	_ = s.ledger.Finish(finishCtx, runID, run.StatusFailed)
}

// handleRunLimits reports the server's default run timeout and the maximum a
// single run may request.
func (s *server) handleRunLimits(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"defaultTimeoutSeconds": int(s.runTimeout / time.Second),
		"maxTimeoutSeconds":     maxRunTimeoutSeconds,
	})
}
