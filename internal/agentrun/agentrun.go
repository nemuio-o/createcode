package agentrun

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/memory"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

func ApprovalTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_APPROVAL_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 300 * time.Second
}

func NonInteractiveApprover(root string, backend approval.ApprovalBackend) approval.Approver {
	if backend != nil {
		return approval.LoadPolicy(&approval.AsyncApprover{Backend: backend, Timeout: ApprovalTimeout()}, root)
	}
	return approval.LoadPolicy(approval.Deny{}, root)
}

func SubAgentRunner(cfg config.Config, ws *tool.Workspace) func(context.Context, string) (string, error) {
	return func(ctx context.Context, prompt string) (string, error) {
		keys := cfg.APIKeys
		if len(keys) == 0 && strings.TrimSpace(cfg.APIKey) != "" {
			keys = []string{cfg.APIKey}
		}
		client := provider.ForModelWithKeys(cfg.BaseURL, keys, cfg.Model)
		ag := core.NewAgent(core.AgentOptions{
			Client:      client,
			Model:       cfg.Model,
			System:      "You are a focused sub-agent. Complete the delegated task and reply concisely.",
			Registry:    tool.ReadOnlyRegistry(ws),
			Approver:    NonInteractiveApprover(ws.Root, nil),
			BudgetSteps: cfg.BudgetSteps,
			Retries:     config.RetriesFromEnv(),
		})
		return ag.Run(provider.WithSessionID(ctx, ""), prompt)
	}
}

type InstructionSource struct {
	Path string
	Text string
}

var instructionNames = []string{"AGENTS.md", "CLAUDE.md", filepath.Join(".createcode", "AGENTS.md"), filepath.Join(".createcode", "memory.md")}

const maxHandoverInstructionBytes = 256 << 10

func InstructionFiles(root string) []InstructionSource {
	seen := map[string]bool{}
	var out []InstructionSource
	add := func(path, text string) {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		out = append(out, InstructionSource{Path: path, Text: text})
	}
	for _, name := range instructionNames {
		path := filepath.Join(root, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		add(path, string(data))
	}
	for _, source := range handoverInstructionSources(root) {
		add(source.Path, source.Text)
	}
	return out
}

func handoverInstructionSources(root string) []InstructionSource {
	files := config.HandoverFiles(root)
	if len(files) == 0 {
		return nil
	}
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		return nil
	}
	var out []InstructionSource
	for _, rel := range files {
		path, err := ws.ResolveRead(rel)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if len(data) > maxHandoverInstructionBytes {
			data = []byte(strings.ToValidUTF8(string(data[:maxHandoverInstructionBytes]), "") + "\n…(truncated)")
		}
		out = append(out, InstructionSource{Path: path, Text: string(data)})
	}
	return out
}

func ProjectRules(ws *tool.Workspace) string {
	return ProjectRulesForSession(ws, "")
}

func ProjectRulesForSession(ws *tool.Workspace, sessionID string) string {
	var parts []string
	for _, source := range InstructionFiles(ws.Root) {
		parts = append(parts, source.Text)
	}
	if notes := memory.FormatForPrompt(ws.Root, sessionID); strings.TrimSpace(notes) != "" {
		parts = append(parts, notes)
	}
	return strings.Join(parts, "\n\n")
}
