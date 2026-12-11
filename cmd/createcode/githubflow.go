package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/githubflow"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/worktree"
)

const githubHandleUsage = "usage: createcode github handle <event.json> [--repo-root DIR] [--yes] [--json] [--timeout DUR]"

// githubCmd handles GitHub webhook events without a UI.
func githubCmd(args []string) error {
	if len(args) == 0 || args[0] != "handle" {
		return fmt.Errorf("%s", githubHandleUsage)
	}
	eventPath, root := "", ""
	rootSet := false
	yes, jsonOut := false, false
	timeout := 30 * time.Minute
	for i := 1; i < len(args); i++ {
		a := args[i]
		value := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires a value", name)
			}
			v := args[i+1]
			if strings.TrimSpace(v) == "" || strings.HasPrefix(v, "--") {
				return "", fmt.Errorf("%s requires a value", name)
			}
			i++
			return v, nil
		}
		var err error
		switch {
		case a == "--yes":
			yes = true
		case a == "--json":
			jsonOut = true
		case a == "--repo-root":
			if root, err = value("--repo-root"); err != nil {
				return err
			}
			rootSet = true
		case strings.HasPrefix(a, "--repo-root="):
			root = strings.TrimPrefix(a, "--repo-root=")
			rootSet = true
		case a == "--timeout":
			v, verr := value("--timeout")
			if verr != nil {
				return verr
			}
			if timeout, err = time.ParseDuration(v); err != nil || timeout <= 0 {
				return fmt.Errorf("invalid --timeout %q", v)
			}
		case strings.HasPrefix(a, "--timeout="):
			v := strings.TrimPrefix(a, "--timeout=")
			if timeout, err = time.ParseDuration(v); err != nil || timeout <= 0 {
				return fmt.Errorf("invalid --timeout %q", v)
			}
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown github flag %q", a)
		default:
			if eventPath != "" {
				return fmt.Errorf("unexpected argument %q; %s", a, githubHandleUsage)
			}
			eventPath = a
		}
	}
	if eventPath == "" {
		return fmt.Errorf("%s", githubHandleUsage)
	}
	if rootSet {
		if strings.TrimSpace(root) == "" || strings.HasPrefix(root, "--") {
			return fmt.Errorf("--repo-root requires a value")
		}
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		root = cwd
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	root = abs
	if top, terr := gitTopLevel(root); terr == nil {
		root = top
	}
	data, err := os.ReadFile(eventPath)
	if err != nil {
		return err
	}
	ev, err := githubflow.ParseEvent(data)
	if err != nil {
		return err
	}

	base, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(base, timeout)
	defer cancel()

	res, err := githubflow.Handle(ctx, ev, githubflow.Deps{
		Runner:   github.Exec,
		Dir:      root,
		RepoRoot: root,
		Worktree: githubWorktree,
		Agent:    githubAgent(yes),
		Store:    githubflow.NewFileStore(filepath.Join(root, ".createcode", "githubflow", "processed.json")),
		Log: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "githubflow: "+format+"\n", args...)
		},
	})
	if err != nil {
		return err
	}
	if jsonOut {
		return printJSON(res)
	}
	if !res.Handled {
		fmt.Println("skipped:", res.Reason)
		return nil
	}
	fmt.Printf("handled PR #%d on %s (worktree %s)\n", ev.Number, res.Branch, res.Worktree)
	fmt.Println(res.Reply)
	return nil
}

// githubWorktree adds a detached worktree at the pull request head as GitHub
// exposes it (refs/pull/<n>/head), so a fork PR or a stale local branch with
// the same name cannot make the agent run on the wrong commit.
func githubWorktree(ctx context.Context, repoRoot, name string, ev githubflow.Event) (string, error) {
	ref := fmt.Sprintf("refs/pull/%d/head", ev.Number)
	if _, err := worktree.ResolveRef(ctx, repoRoot, ref); err != nil {
		if ferr := fetchPullRef(ctx, repoRoot, ev.Number); ferr != nil {
			return "", fmt.Errorf("resolve pull request #%d head: %w", ev.Number, ferr)
		}
	}
	sha, err := worktree.ResolveRef(ctx, repoRoot, ref)
	if err != nil {
		return "", fmt.Errorf("resolve pull request #%d head: %w", ev.Number, err)
	}
	return worktree.AssignDetached(ctx, repoRoot, name, sha)
}

func fetchPullRef(ctx context.Context, repoRoot string, number int) error {
	ref := fmt.Sprintf("refs/pull/%d/head", number)
	cmd := exec.CommandContext(ctx, "git", "fetch", "--no-tags", "origin", "+"+ref+":"+ref)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git fetch %s: %s: %w", ref, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// gitTopLevel returns the repository root for dir so every invocation from the
// same checkout shares one ledger and one worktree directory.
func gitTopLevel(dir string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	top := strings.TrimSpace(string(out))
	if top == "" {
		return "", fmt.Errorf("empty git top level for %s", dir)
	}
	return filepath.Abs(top)
}

// githubAgent builds a non-interactive agent for a mention-triggered run.
func githubAgent(auto bool) githubflow.AgentFunc {
	return func(ctx context.Context, dir, prompt string) (string, error) {
		cfg, err := config.LoadProfileFor(dir, "")
		if err != nil {
			return "", err
		}
		cfg.Model = resolveModelID(cfg.Model)
		ws, err := tool.NewWorkspace(dir)
		if err != nil {
			return "", err
		}
		ws.Profile = cfg.Profile
		toolsCfg, err := loadToolsConfig(ws.Root)
		if err != nil {
			return "", fmt.Errorf("tools config: %w", err)
		}
		var approver = nonInteractiveApprover(ws.Root, nil)
		if auto {
			approver = approvalAuto(ws.Root)
		}
		taskRuntime := newSubAgentRuntime(cfg, ws)
		ctx = taskRuntime.Context(ctx)
		registry := core.BuildRegistry(core.RegistryOptions{
			WS:         ws,
			Mode:       "build",
			Ctx:        ctx,
			MCP:        true,
			TaskRunner: taskRuntime.Run,
			ExtraTools: configuredTools(toolsCfg),
		})
		system := strings.TrimSpace(agent.ModePrompt("build") + "\n\n" + projectRules(ws))
		ag := core.NewAgent(core.AgentOptions{
			Client:       provider.ForModelWithKeys(cfg.BaseURL, configKeyPool(cfg), cfg.Model),
			Model:        cfg.Model,
			System:       system,
			Registry:     registry,
			Approver:     approver,
			Hooks:        hooks.Load(ws.Root),
			BudgetTokens: cfg.BudgetTokens,
			BudgetSteps:  cfg.BudgetSteps,
			Retries:      retriesFromEnv(),
			Compact:      compactFromEnv(),
		})
		applyPromptStrategy(ag, prompt, cfg.BudgetSteps)
		return ag.Run(ctx, prompt)
	}
}

func approvalAuto(root string) approval.Approver {
	return approval.LoadPolicy(approval.Auto{}, root)
}
