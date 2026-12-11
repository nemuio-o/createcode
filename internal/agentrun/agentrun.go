// Package agentrun builds agent runs from resolved configuration and a
// workspace: the project rule files, the sub-agent task runner and the
// approver used when no human is at the terminal. The CLI and the HTTP server
// share it.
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

// ApprovalTimeout is the async-approval wait, from CREATECODE_APPROVAL_TIMEOUT
// seconds (default 300).
func ApprovalTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_APPROVAL_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 300 * time.Second
}

// NonInteractiveApprover builds the approver for paths with no human at the
// terminal: deny-unless-allowed by policy, plus async approval when a backend
// is available to record and resolve requests.
func NonInteractiveApprover(root string, backend approval.ApprovalBackend) approval.Approver {
	if backend != nil {
		return approval.LoadPolicy(&approval.AsyncApprover{Backend: backend, Timeout: ApprovalTimeout()}, root)
	}
	return approval.LoadPolicy(approval.Deny{}, root)
}

// SubAgentRunner builds the runner a task tool uses to delegate work to a
// read-only sub-agent.
func SubAgentRunner(cfg config.Config, ws *tool.Workspace) func(context.Context, string) (string, error) {
	return func(ctx context.Context, prompt string) (string, error) {
		client := provider.New(cfg.BaseURL, cfg.APIKey)
		ag := core.NewAgent(core.AgentOptions{
			Client:      client,
			Model:       cfg.Model,
			System:      "You are a focused sub-agent. Complete the delegated task and reply concisely.",
			Registry:    tool.ReadOnlyRegistry(ws),
			Approver:    NonInteractiveApprover(ws.Root, nil),
			BudgetSteps: cfg.BudgetSteps,
			Retries:     config.RetriesFromEnv(),
		})
		return ag.Run(ctx, prompt)
	}
}

// InstructionSource is one instruction file that applies to a workspace.
type InstructionSource struct {
	Path string
	Text string
}

// instructionNames are the project instruction files, in the order they are
// given to the model.
var instructionNames = []string{"AGENTS.md", "CLAUDE.md", filepath.Join(".createcode", "AGENTS.md"), filepath.Join(".createcode", "memory.md")}

// maxHandoverInstructionBytes caps how much of one handover file is read into
// the prompt, matching the handover screen's per-file limit.
const maxHandoverInstructionBytes = 256 << 10

// InstructionFiles returns the project instruction files that exist and are
// non-empty, de-duplicated by body, in prompt order. The handover files named
// in the workspace settings are read last, like AGENTS.md.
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

// handoverInstructionSources reads the handover files configured for root.
// Paths are confined to the workspace (including symlink escapes), missing
// files are skipped, and each file is size-capped.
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

// ProjectRules returns the project instruction files that apply to ws, joined
// with blank lines and de-duplicated.
func ProjectRules(ws *tool.Workspace) string {
	return ProjectRulesForSession(ws, "")
}

// ProjectRulesForSession adds the session-scoped memory notes to the project
// instruction files.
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
