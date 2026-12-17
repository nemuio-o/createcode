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
	"github.com/nemuio-o/createcode/internal/providerpreset"
	"github.com/nemuio-o/createcode/internal/tool"
)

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
		PrepareModel: func(cwd, requested string) (string, agent.Completer, error) {
			c := config.ResolveFor(cwd)
			if strings.TrimSpace(requested) != "" {
				c.Model = requested
			} else if *model != "" {
				c.Model = *model
			}
			applied, err := providerpreset.Apply(c)
			if err != nil {
				return "", nil, err
			}
			c = applied
			return c.Model, provider.ForModelWithKeys(c.BaseURL, configKeyPool(c), c.Model), nil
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
