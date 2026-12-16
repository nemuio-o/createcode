package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/nemuio-o/createcode/internal/audit"
	"github.com/nemuio-o/createcode/internal/core"
	modelcatalog "github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

const stopMaxTurns = core.StopMaxTurns

const resumeInstruction = "Continue the same goal from the current workspace state. The previous attempt reached its turn limit; do not repeat work that is already complete."

func loadAuditSpec(cwd, goal, path string, commands []string) (*audit.Spec, error) {
	if strings.TrimSpace(path) == "" && len(commands) == 0 {
		return nil, nil
	}
	var spec audit.Spec
	if value := strings.TrimSpace(path); value != "" {
		if strings.HasPrefix(value, "{") {
			loaded, err := audit.Parse([]byte(value))
			if err != nil {
				return nil, fmt.Errorf("audit spec: %w", err)
			}
			spec = loaded
		} else {
			resolved := path
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(cwd, resolved)
			}
			loaded, err := audit.LoadFile(resolved)
			if err != nil {
				return nil, err
			}
			spec = loaded
		}
	}
	for i, command := range commands {
		spec.Checks = append(spec.Checks, audit.ShellCheck(fmt.Sprintf("audit-cmd-%d", i+1), command))
	}
	if spec.Goal == "" {
		spec.Goal = goal
	}
	if len(spec.Checks) == 0 {
		return nil, fmt.Errorf("audit spec has no checks (fail-closed)")
	}
	for i := range spec.Checks {
		if spec.Checks[i].Name == "" {
			spec.Checks[i].Name = fmt.Sprintf("check-%d", i+1)
		}
		if spec.Checks[i].Cwd == "" {
			spec.Checks[i].Cwd = cwd
		} else if !filepath.IsAbs(spec.Checks[i].Cwd) {
			spec.Checks[i].Cwd = filepath.Join(cwd, spec.Checks[i].Cwd)
		}
	}
	return &spec, nil
}

type resumePlan struct {
	RunID     string
	SessionID string
	Goal      string
	DoneCmd   string
	CWD       string
	Mode      string
	AgentName string
	MaxTurns  int
}

func loadResumePlanFrom(ctx context.Context, st *session.Store, ledger *run.Store, live *run.LiveRegistry, runID string, turnOverride int, override bool) (resumePlan, error) {
	if st == nil || ledger == nil {
		return resumePlan{}, fmt.Errorf("run ledger unavailable")
	}
	r, err := ledger.GetRun(ctx, runID)
	if err != nil {
		return resumePlan{}, err
	}
	if r == nil {
		return resumePlan{}, fmt.Errorf("run %s not found", runID)
	}
	if r.Kind != "agent" {
		return resumePlan{}, resumeRejected("run %s is not an agent run", runID)
	}
	if strings.TrimSpace(r.Goal) == "" || strings.TrimSpace(r.DoneCmd) == "" {
		return resumePlan{}, resumeRejected("run %s has no goal plan to resume", runID)
	}
	switch r.Status {
	case run.StatusCompleted:
		return resumePlan{}, resumeRejected("goal already completed; nothing to resume")
	case run.StatusRunning, run.StatusInterrupted:
		return resumePlan{}, resumeRejected("run %s has an unknown outcome; reconcile it manually instead of resuming", runID)
	case run.StatusFailed:
	default:
		return resumePlan{}, resumeRejected("run %s is %s, not a bounded goal stop", runID, r.Status)
	}
	if r.StopReason != stopMaxTurns {
		return resumePlan{}, resumeRejected("run %s stopped by %q, not the turn limit", runID, r.StopReason)
	}
	if live == nil {
		live = run.Live()
	}
	if _, active := live.Active()[runID]; active {
		return resumePlan{}, resumeRejected("run %s is still active", runID)
	}
	intents, err := ledger.ListIntentsByRun(ctx, runID, 0)
	if err != nil {
		return resumePlan{}, err
	}
	for _, it := range intents {
		if it.Outcome == "" {
			return resumePlan{}, resumeRejected("run %s has an unfinished %s intent; its outcome is unknown", runID, it.Tool)
		}
	}
	cwd, err := runWorkspacePath(ctx, st, *r)
	if err != nil {
		if errors.Is(err, errRunWorkspaceMissing) {
			return resumePlan{}, resumeRejected("run %s has no recorded workspace", runID)
		}
		return resumePlan{}, err
	}
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return resumePlan{}, resumeRejected("run %s workspace %q is not available", runID, cwd)
	}
	turns := r.MaxTurns
	if override {
		turns = turnOverride
	}
	if turns < 1 {
		turns = 1
	}
	return resumePlan{
		RunID:     r.ID,
		SessionID: r.SessionID,
		Goal:      r.Goal,
		DoneCmd:   r.DoneCmd,
		CWD:       cwd,
		Mode:      r.Mode,
		AgentName: r.AgentName,
		MaxTurns:  turns,
	}, nil
}

var errRunWorkspaceMissing = errors.New("run has no recorded workspace")

func runWorkspacePath(ctx context.Context, st *session.Store, r run.Run) (string, error) {
	if cwd := r.CWD; strings.TrimSpace(cwd) != "" {
		return cwd, nil
	}
	if st == nil {
		return "", errRunWorkspaceMissing
	}
	sess, err := st.GetSession(ctx, r.SessionID)
	if err != nil {
		return "", err
	}
	if sess == nil || strings.TrimSpace(sess.CWD) == "" {
		return "", errRunWorkspaceMissing
	}
	return sess.CWD, nil
}

func resumeRejected(format string, args ...any) error {
	return fmt.Errorf("%w: %s", run.ErrResumeIneligible, fmt.Sprintf(format, args...))
}

func isResumeRejected(err error) bool {
	return errors.Is(err, run.ErrResumeIneligible)
}

type modelResolution struct {
	Model  string
	Source string
}

const (
	modelSourceConfig  = "config"
	modelSourceAgent   = "agent"
	modelSourceSession = "session"
	modelSourceFlag    = "flag"
	modelSourceEnv     = "env"
)

func resolveModelChoice(configModel, agentModel, sessionModel, flagModel, envModel string) modelResolution {
	choice := modelResolution{Model: modelcatalog.ResolveID(strings.TrimSpace(configModel)), Source: modelSourceConfig}
	for _, layer := range []struct {
		model  string
		source string
	}{
		{agentModel, modelSourceAgent},
		{sessionModel, modelSourceSession},
		{flagModel, modelSourceFlag},
		{envModel, modelSourceEnv},
	} {
		if strings.TrimSpace(layer.model) != "" {
			choice = modelResolution{Model: modelcatalog.ResolveID(strings.TrimSpace(layer.model)), Source: layer.source}
		}
	}
	return choice
}

func resolveConfiguredModel(configured, stored string) modelResolution {
	return resolveModelChoice(configured, "", stored, "", os.Getenv("CREATECODE_MODEL"))
}

func normalizeSessionModel(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("model is required")
	}
	if provider, rest, ok := strings.Cut(name, "::"); ok {
		if provider == "" {
			return "", fmt.Errorf("model must be a provider/model identifier")
		}
		for _, r := range provider {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			default:
				return "", fmt.Errorf("model provider must match [a-z0-9-]+")
			}
		}
		normalized, err := normalizeModelPart(rest, provider != "commandcode")
		if err != nil {
			return "", err
		}
		return provider + "::" + normalized, nil
	}
	return normalizeModelPart(name, false)
}

// normalizeModelPart checks a model name. Only the default provider uses the
// catalog; the names of the others are their own and stay as they are.
func normalizeModelPart(name string, own bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("model is required")
	}
	if _, ok := modelcatalog.Resolve(name); ok && !own {
		return modelcatalog.ResolveID(name), nil
	}
	if len(name) > 200 {
		return "", fmt.Errorf("model must be at most 200 characters")
	}
	if strings.Contains(name, "::") {
		return "", fmt.Errorf("model must be a provider/model identifier")
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.HasPrefix(name, ":") || strings.HasSuffix(name, ":") ||
		strings.Contains(name, "//") {
		return "", fmt.Errorf("model must be a provider/model identifier")
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("model must not contain whitespace or control characters")
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.', r == '/', r == ':', r == '@', r == '+':
		default:
			return "", fmt.Errorf("model contains an unsupported character %q", r)
		}
	}
	return name, nil
}

func auditCommandsFromJSON(raw json.RawMessage) ([]string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		if strings.TrimSpace(one) == "" {
			return nil, fmt.Errorf("audit command must not be empty")
		}
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("audit command must be a string or an array of strings")
	}
	out := make([]string, 0, len(many))
	for _, command := range many {
		if strings.TrimSpace(command) == "" {
			return nil, fmt.Errorf("audit command must not be empty")
		}
		out = append(out, command)
	}
	return out, nil
}
