package server

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/nemuio-o/createcode/internal/agentrun"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/providerpreset"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

func RunDueSchedules(ctx context.Context) (int, error) {
	st, err := session.OpenDefault()
	if err != nil {
		return 0, err
	}
	defer st.Close()
	return runDueSchedulesWith(ctx, st)
}

func runDueSchedulesWith(ctx context.Context, st *session.Store) (int, error) {
	sch, err := schedule.New(st.DB())
	if err != nil {
		return 0, err
	}
	now := time.Now()
	if _, err := sch.MarkStaleClaims(ctx, now.Add(-schedule.ClaimLease).UnixMilli()); err != nil {
		return 0, err
	}
	owner := fmt.Sprintf("pid-%d-%d", os.Getpid(), now.UnixNano())
	due, err := sch.ClaimOwned(ctx, now.UnixMilli(), owner)
	if err != nil {
		return 0, err
	}
	if len(due) > 0 {
		heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
		defer stopHeartbeat()
		go func() {
			ticker := time.NewTicker(schedule.ClaimLease / 3)
			defer ticker.Stop()
			for {
				select {
				case <-heartbeatCtx.Done():
					return
				case <-ticker.C:
					_ = sch.HeartbeatClaims(heartbeatCtx, owner, time.Now().UnixMilli())
				}
			}
		}()
	}
	ran := 0
	for _, item := range due {
		func() {
			cwd := item.Cwd
			if cwd == "" {
				cwd, _ = os.Getwd()
			}
			unlock, lockErr := LockWorkspace(ctx, st, item.SessionID, cwd)
			if lockErr != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			defer unlock()
			cfg := config.ResolveFor(cwd)
			cfg.Model = model.ResolveID(cfg.Model)
			unappliedModel := cfg.Model
			applied, applyErr := providerpreset.Apply(cfg)
			if applyErr != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			cfg, keyErr := config.RequireKey(applied)
			if keyErr != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			ws, err := tool.NewWorkspace(cwd)
			if err != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			ws.Profile = cfg.Profile
			sessionID := item.SessionID
			if sessionID == "" {
				sessionID, err = st.CreateProjectSession(ctx, "scheduled: "+item.Prompt, ws.Root, unappliedModel)
				if err != nil {
					_ = sch.SetStatus(ctx, item.ID, "failed")
					return
				}
			}
			history, err := st.History(ctx, sessionID)
			if err != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			client := provider.ForModelWithKeys(cfg.BaseURL, configKeyPool(cfg), cfg.Model)
			registry := tool.DefaultRegistry(ws)
			registry.Add(&tool.TaskTool{WS: ws, Runner: func(ctx context.Context, req tool.TaskRequest) (string, error) {
				return agentrun.SubAgentRunner(cfg, ws)(ctx, req.Prompt)
			}})
			for _, def := range plugin.LoadForRun(ws.Root).Tools {
				if _, exists := registry.Get(def.Name); !exists {
					registry.Add(tool.PluginTool{WS: ws, Def: def})
				}
			}
			if item.Mode != "build" {
				registry = tool.ReadOnlyRegistry(ws)
			}
			approver := agentrun.NonInteractiveApprover(ws.Root, approvalBackend{st: st, session: sessionID})
			var ledger *run.Store
			if l, lerr := run.New(st.DB()); lerr == nil {
				ledger = l
			}
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			ag := core.NewAgent(core.AgentOptions{
				Client:       client,
				Model:        cfg.Model,
				System:       agentrun.ProjectRules(ws),
				Registry:     registry,
				Approver:     approver,
				History:      history,
				SessionID:    sessionID,
				Ledger:       ledger,
				OnBegin:      func(runID, _ string) { go pollStop(runCtx, cancel, ledger, runID) },
				Hooks:        hooks.Load(ws.Root),
				BudgetTokens: cfg.BudgetTokens,
				BudgetSteps:  cfg.BudgetSteps,
				Fallback:     os.Getenv("CREATECODE_FALLBACK_MODEL"),
				Retries:      config.RetriesFromEnv(),
				Compact:      config.CompactFromEnv(),
			})
			_, runErr := ag.Run(runCtx, item.Prompt)
			if in, out := ag.Usage(); in+out > 0 {
				_ = st.AddUsage(ctx, sessionID, in, out)
			}
			if runErr != nil {
				_ = sch.SetStatus(ctx, item.ID, "failed")
				return
			}
			_ = st.AppendMessages(ctx, sessionID, ag.NewMessages())
			_ = sch.SetStatus(ctx, item.ID, "done")
			ran++
		}()
	}
	return ran, nil
}
