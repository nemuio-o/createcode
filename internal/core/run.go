package core

import (
	"context"
	"errors"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/tool"
)

const (
	StopDone       = "done"
	StopMaxTurns   = "max-turns"
	StopCancelled  = "cancelled"
	StopError      = "error"
	StopNudgeLimit = agent.StopNudgeLimit
)

type TurnResult struct {
	Reply      string
	In         int
	Out        int
	Err        error
	StopReason string
}

type TurnFunc func(ctx context.Context, prompt string) TurnResult

func ObjectivePrompt(goal, prompt string) string {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return prompt
	}
	return "Objective: " + goal + "\n\n" + prompt
}

func ContinuationPrompt(goal string) string {
	return agent.HarnessContinuation(goal, "")
}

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

func DoneEvaluator(ws *tool.Workspace, cmd string) func(context.Context) bool {
	return func(ctx context.Context) bool {
		if ws == nil || ws.CheckCommand(cmd) != nil {
			return false
		}
		res, err := tool.RunShell(ctx, ws.Root, cmd)
		return err == nil && !res.IsError
	}
}
