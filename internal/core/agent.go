package core

import (
	"context"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/tool"
)

// AgentOptions carries the settings the CLI and serve paths share when building
// an agent. The registry, system prompt and approver are prepared by the caller,
// since they differ between the two paths.
type AgentOptions struct {
	Client    agent.Completer
	Model     string
	System    string
	Registry  *tool.Registry
	Approver  approval.Approver
	History   []provider.Message
	SessionID string
	// AdoptRunID, when set, makes the agent adopt an already-admitted run (HTTP
	// LRO) instead of creating a new run row.
	AdoptRunID string
	// RunID and LeaseID attach an already-running run owned by an orchestrator.
	RunID   string
	LeaseID string
	// ParentRunID links a queue-executed Agent Run to its durable job row.
	ParentRunID string
	// Ledger, when set, is wrapped in a live store (Live/Cancel/OnBegin apply).
	Ledger *run.Store
	// RawLedger, when set, is used directly as the agent ledger (no live
	// registry); it takes precedence over Ledger.
	RawLedger    agent.Ledger
	Live         *run.LiveRegistry
	Cancel       context.CancelFunc
	OnBegin      func(runID, sessionID string)
	OnBeginOwned func(runID, leaseID, sessionID string)
	Hooks        *hooks.Runner
	// SharedBudget, when non-nil, is a token pool shared across concurrent
	// agents. Callers should leave BudgetTokens zero when the pool owns the limit.
	SharedBudget agent.TokenBudget
	BudgetTokens int
	BudgetSteps  int
	Fallback     string
	Retries      int
	Compact      int
	Effort       string
	MaxTurns     int
	Continuation string
	Done         func(context.Context) bool
	// Goal, when set, is included in continuation nudges. NextStep optionally
	// reports the next incomplete todo for the nudge's remaining-steps line.
	Goal     string
	NextStep func() string
	// Nudge enables idle auto-continue when a text-only turn ends without a
	// completion declaration. NudgeMax bounds consecutive nudges.
	Nudge    bool
	NudgeMax int
}

// NewAgent builds an agent and applies the configuration shared by every run
// path: history, ledger (with a live store), hooks, budget/steps, fallback
// model, retries and compaction.
func NewAgent(opts AgentOptions) *agent.Agent {
	ag := agent.New(opts.Client, opts.Model, opts.System, opts.Registry, opts.Approver)
	ag.SetHistory(opts.History)
	if opts.AdoptRunID != "" {
		ag.SetAdoptRunID(opts.AdoptRunID)
	}
	if opts.RunID != "" || opts.LeaseID != "" {
		ag.SetRunOwnership(opts.RunID, opts.LeaseID)
	}
	if opts.ParentRunID != "" {
		ag.SetParentRunID(opts.ParentRunID)
	}
	switch {
	case opts.RawLedger != nil:
		ag.SetLedger(opts.RawLedger, opts.SessionID)
	case opts.Ledger != nil:
		ls := &run.LiveStore{Store: opts.Ledger, Reg: opts.Live, Cancel: opts.Cancel}
		ls.OnBegin = opts.OnBegin
		ls.OnBeginOwned = opts.OnBeginOwned
		ag.SetLedger(ls, opts.SessionID)
	}
	if opts.Hooks != nil && opts.Hooks.Configured() {
		ag.SetHooks(opts.Hooks)
	}
	if opts.SharedBudget != nil {
		ag.SetSharedBudget(opts.SharedBudget)
	}
	ag.SetBudget(opts.BudgetTokens)
	ag.SetMaxSteps(opts.BudgetSteps)
	if opts.Fallback != "" {
		ag.SetFallback(opts.Fallback)
	}
	ag.SetRetries(opts.Retries)
	if opts.Compact > 0 {
		ag.SetCompact(opts.Compact)
	}
	if opts.Effort != "" {
		ag.SetEffort(opts.Effort)
	}
	if opts.Goal != "" {
		ag.SetGoal(opts.Goal)
	}
	if opts.NextStep != nil {
		ag.SetNextStep(opts.NextStep)
	}
	if opts.Done != nil {
		ag.SetAutoContinue(opts.MaxTurns, opts.Continuation, opts.Done)
	}
	if opts.Nudge {
		ag.SetAutoContinueNudge(true, opts.NudgeMax)
	}
	return ag
}
