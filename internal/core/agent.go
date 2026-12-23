package core

import (
	"context"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/tool"
)

type AgentOptions struct {
	Client    agent.Completer
	Model     string
	System    string
	Registry  *tool.Registry
	Approver  approval.Approver
	History   []provider.Message
	SessionID string

	AdoptRunID string

	RunID   string
	LeaseID string

	ParentRunID string

	Ledger *run.Store

	RawLedger    agent.Ledger
	Live         *run.LiveRegistry
	Cancel       context.CancelFunc
	OnBegin      func(runID, sessionID string)
	OnBeginOwned func(runID, leaseID, sessionID string)
	Hooks        *hooks.Runner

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

	Goal     string
	NextStep func() string

	Nudge    bool
	NudgeMax int
}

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
	if !config.RetriesConfigured() {
		ag.RetryTransient()
	}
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
