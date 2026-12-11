// Package core holds the execution pipelines shared by the command-line run
// path (cmd/createcode) and the serve path, so the two do not diverge.
package core

import (
	"context"
	"errors"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/tool"
)

// Auto-continue stop reasons recorded on the run ledger.
const (
	StopDone       = "done"
	StopMaxTurns   = "max-turns"
	StopCancelled  = "cancelled"
	StopError      = "error"
	StopNudgeLimit = agent.StopNudgeLimit
)

// TurnResult is one agent turn's outcome (reply plus summed usage).
type TurnResult struct {
	Reply      string
	In         int
	Out        int
	Err        error
	StopReason string
}

// TurnFunc runs one turn and reports its outcome.
type TurnFunc func(ctx context.Context, prompt string) TurnResult

// ObjectivePrompt prefixes the user prompt with the goal so the model sees the
// objective on the first turn. An empty goal leaves the prompt unchanged.
func ObjectivePrompt(goal, prompt string) string {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return prompt
	}
	return "Objective: " + goal + "\n\n" + prompt
}

// ContinuationPrompt asks the model to keep working when the completion
// condition is not met yet. It carries the harness marker so the model does not
// mistake the nudge for part of the task.
func ContinuationPrompt(goal string) string {
	return agent.HarnessContinuation(goal, "")
}

// RunTurns drives the auto-continue loop: it runs one turn at a time, evaluates
// done after each turn (when non-nil), and stops on success, the turn limit, or
// cancellation. Usage from every turn is summed. The returned reason is one of
// StopDone / StopMaxTurns / StopCancelled / StopError.
func RunTurns(ctx context.Context, maxTurns int, prompt, contPrompt string, run TurnFunc, done func(context.Context) bool) (last string, turns, in, out int, reason string, err error) {
	if maxTurns < 1 {
		maxTurns = 1
	}
	for {
		turns++
		res := run(ctx, prompt)
		in += res.In
		out += res.Out
		last = res.Reply
		if res.Err != nil {
			err = res.Err
			if ctx.Err() != nil || errors.Is(res.Err, context.Canceled) || errors.Is(res.Err, context.DeadlineExceeded) {
				reason = StopCancelled
			} else {
				reason = StopError
			}
			return
		}
		if done == nil {
			reason = res.StopReason
			if reason == "" {
				reason = StopDone
			}
			return
		}
		if done(ctx) {
			reason = StopDone
			return
		}
		if turns >= maxTurns {
			reason = StopMaxTurns
			return
		}
		prompt = contPrompt
	}
}

// DoneEvaluator reports whether the completion command exits 0 with the
// workspace as its current directory. It rejects command text that directly
// names a path outside the workspace/allowlist before launching the shell.
// This is a best-effort path check, not an OS sandbox or approval flow.
func DoneEvaluator(ws *tool.Workspace, cmd string) func(context.Context) bool {
	return func(ctx context.Context) bool {
		if ws == nil || ws.CheckCommand(cmd) != nil {
			return false
		}
		res, err := tool.RunShell(ctx, ws.Root, cmd)
		return err == nil && !res.IsError
	}
}
