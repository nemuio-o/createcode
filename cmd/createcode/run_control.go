package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

// Auto-continue stop reasons recorded on the run ledger. Kept as package-level
// names for cmd/createcode; the values live in internal/core.
const (
	stopDone      = core.StopDone
	stopMaxTurns  = core.StopMaxTurns
	stopCancelled = core.StopCancelled
	stopError     = core.StopError
)

// turnResult is one agent Run's outcome.
type turnResult struct {
	reply      string
	in         int
	out        int
	err        error
	stopReason string
}

// objectivePrompt prefixes the user prompt with the goal so the model sees the
// objective on the first turn. An empty goal leaves the prompt unchanged.
func objectivePrompt(goal, prompt string) string { return core.ObjectivePrompt(goal, prompt) }

// continuationPrompt asks the model to keep working when the completion
// condition is not met yet.
func continuationPrompt(goal string) string { return core.ContinuationPrompt(goal) }

// runTurns drives the auto-continue loop (see core.RunTurns), adapting the
// command-line turnResult to core.TurnResult.
func runTurns(ctx context.Context, maxTurns int, prompt, contPrompt string, run func(context.Context, string) turnResult, done func(context.Context) bool) (last string, turns, in, out int, reason string, err error) {
	adapted := func(c context.Context, p string) core.TurnResult {
		r := run(c, p)
		return core.TurnResult{Reply: r.reply, In: r.in, Out: r.out, Err: r.err, StopReason: r.stopReason}
	}
	return core.RunTurns(ctx, maxTurns, prompt, contPrompt, adapted, done)
}

// doneEvaluator reports whether the completion command exits 0 in the
// workspace.
func doneEvaluator(ws *tool.Workspace, cmd string) func(context.Context) bool {
	return core.DoneEvaluator(ws, cmd)
}

// resumePlan is the recorded goal plan a resumed run reuses. The workspace and
// completion command are not re-interpreted; only the turn budget may change.
type resumePlan struct {
	RunID     string
	SessionID string
	Goal      string
	DoneCmd   string
	CWD       string
	Mode      string
	AgentName string
	MaxTurns  int
}

const resumeInstruction = "Continue the same goal from the current workspace state. The previous attempt reached its turn limit; do not repeat work that is already complete."

// loadResumePlan validates that the recorded run stopped only because of the
// turn limit and that re-driving it cannot replay an unknown side effect.
func loadResumePlan(ctx context.Context, runID string, turnOverride int, override bool) (resumePlan, error) {
	st, err := store()
	if err != nil {
		return resumePlan{}, err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return resumePlan{}, err
	}
	return loadResumePlanFrom(ctx, st, ledger, run.Live(), runID, turnOverride, override)
}

func loadResumePlanFrom(ctx context.Context, st *session.Store, ledger *run.Store, live *run.LiveRegistry, runID string, turnOverride int, override bool) (resumePlan, error) {
	if st == nil || ledger == nil {
		return resumePlan{}, fmt.Errorf("run ledger unavailable")
	}
	r, err := ledger.GetRun(ctx, runID)
	if err != nil {
		return resumePlan{}, err
	}
	if r == nil {
		return resumePlan{}, fmt.Errorf("run %s not found", runID)
	}
	if r.Kind != "agent" {
		return resumePlan{}, resumeRejected("run %s is not an agent run", runID)
	}
	if strings.TrimSpace(r.Goal) == "" || strings.TrimSpace(r.DoneCmd) == "" {
		return resumePlan{}, resumeRejected("run %s has no goal plan to resume", runID)
	}
	switch r.Status {
	case run.StatusCompleted:
		return resumePlan{}, resumeRejected("goal already completed; nothing to resume")
	case run.StatusRunning, run.StatusInterrupted:
		return resumePlan{}, resumeRejected("run %s has an unknown outcome; reconcile it manually instead of resuming", runID)
	case run.StatusFailed:
	default:
		return resumePlan{}, resumeRejected("run %s is %s, not a bounded goal stop", runID, r.Status)
	}
	if r.StopReason != stopMaxTurns {
		return resumePlan{}, resumeRejected("run %s stopped by %q, not the turn limit", runID, r.StopReason)
	}
	if live == nil {
		live = run.Live()
	}
	if _, active := live.Active()[runID]; active {
		return resumePlan{}, resumeRejected("run %s is still active", runID)
	}
	intents, err := ledger.ListIntentsByRun(ctx, runID, 0)
	if err != nil {
		return resumePlan{}, err
	}
	for _, it := range intents {
		if it.Outcome == "" {
			return resumePlan{}, resumeRejected("run %s has an unfinished %s intent; its outcome is unknown", runID, it.Tool)
		}
	}
	cwd := r.CWD
	if strings.TrimSpace(cwd) == "" {
		sess, serr := st.GetSession(ctx, r.SessionID)
		if serr != nil {
			return resumePlan{}, serr
		}
		if sess == nil || strings.TrimSpace(sess.CWD) == "" {
			return resumePlan{}, resumeRejected("run %s has no recorded workspace", runID)
		}
		cwd = sess.CWD
	}
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return resumePlan{}, resumeRejected("run %s workspace %q is not available", runID, cwd)
	}
	turns := r.MaxTurns
	if override {
		turns = turnOverride
	}
	if turns < 1 {
		turns = 1
	}
	return resumePlan{
		RunID:     r.ID,
		SessionID: r.SessionID,
		Goal:      r.Goal,
		DoneCmd:   r.DoneCmd,
		CWD:       cwd,
		Mode:      r.Mode,
		AgentName: r.AgentName,
		MaxTurns:  turns,
	}, nil
}

func resumeRejected(format string, args ...any) error {
	return fmt.Errorf("%w: %s", run.ErrResumeIneligible, fmt.Sprintf(format, args...))
}

func isResumeRejected(err error) bool {
	return errors.Is(err, run.ErrResumeIneligible)
}
