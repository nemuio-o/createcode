package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/nemuio-o/createcode/internal/acp"
	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

// appServerCmd runs the JSON-RPC app-server on stdio. Stdout carries only
// JSON-RPC; diagnostics go to stderr.
func appServerCmd(args []string) error {
	fs := flag.NewFlagSet("app-server", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	model := fs.String("model", "", "override the session model")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("app-server takes no positional arguments")
	}

	cfg := config.ResolveFor("")
	defaultModel := cfg.Model
	if *model != "" {
		defaultModel = *model
	}
	srv := acp.New(acp.Options{
		Model: defaultModel,
		BudgetFactory: func(cwd string) (tokens, steps int) {
			resolved := config.ResolveFor(cwd)
			return resolved.BudgetTokens, resolved.BudgetSteps
		},
		Retries: retriesFromEnv(),
		RetriesConfigured: func() bool {
			raw, ok := os.LookupEnv("CREATECODE_RETRIES")
			return ok && strings.TrimSpace(raw) != ""
		}(),
		ClientFactory: func(cwd string) agent.Completer {
			c := config.ResolveFor(cwd)
			if *model != "" {
				c.Model = *model
			}
			return provider.ForModelWithKeys(c.BaseURL, configKeyPool(c), c.Model)
		},
		System: func(ws *tool.Workspace) string {
			return strings.TrimSpace(agent.ModePrompt(agent.ModeBuild) + "\n\n" + projectRules(ws))
		},
		Registry: func(ws *tool.Workspace) *tool.Registry {
			return core.BuildRegistry(core.RegistryOptions{
				WS:   ws,
				Mode: agent.ModeBuild,
				Ctx:  context.Background(),
				MCP:  true,
			})
		},
		Approver: func(ws *tool.Workspace) approval.Approver {
			return approval.LoadPolicy(approval.Auto{}, ws.Root)
		},
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := srv.Serve(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
