// Package hooks runs configured commands around tool execution
// (<workspace>/.createcode/hooks.json and trusted Claude plugin hooks).
package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

const (
	defaultHookTimeout = 60
	maxHookTimeout     = 600
)

// Entry is one hook from a Claude plugin.
type Entry struct {
	Matcher string `json:"matcher"`
	Command string `json:"command"`
	Plugin  string `json:"plugin"`
	Timeout int    `json:"-"`
}

type Config struct {
	PreTool         []string `json:"pre_tool"`
	PostTool        []string `json:"post_tool"`
	PreCompact      []string `json:"pre_compact"`
	OnComplete      []string `json:"on_complete"`
	PreToolHooks    []Entry  `json:"pre_tool_hooks"`
	PostToolHooks   []Entry  `json:"post_tool_hooks"`
	PreCompactHooks []Entry  `json:"pre_compact_hooks"`
}

type Runner struct {
	root     string
	cfg      Config
	warnings []string
	events   []string
}

// Load reads <root>/.createcode/hooks.json (missing/invalid => no hooks) and
// the hooks of trusted Claude plugins.
func Load(root string) *Runner {
	r := &Runner{root: root}
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "hooks.json"))
	if err == nil && !workspacetrust.IsTrusted(root) {
		// Restricted Mode: repository hooks run shell commands, so they wait
		// for an explicit trust grant.
		r.warnings = append(r.warnings, "Restricted Mode: .createcode/hooks.json is ignored until you trust this folder (createcode trust grant)")
		r.loadClaude()
		return r
	}
	if err != nil {
		r.loadClaude()
		return r
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil {
		r.loadClaude()
		return r
	}
	r.cfg = cfg
	r.loadClaude()
	return r
}

func (r *Runner) Configured() bool {
	return len(r.cfg.PreTool) > 0 || len(r.cfg.PostTool) > 0 || len(r.cfg.PreCompact) > 0 ||
		len(r.cfg.OnComplete) > 0 ||
		len(r.cfg.PreToolHooks) > 0 || len(r.cfg.PostToolHooks) > 0 || len(r.cfg.PreCompactHooks) > 0
}

// Config returns the runner's configured hooks (a copy).
func (r *Runner) Config() Config {
	if r == nil {
		return Config{}
	}
	cfg := Config{
		PreTool:         append([]string(nil), r.cfg.PreTool...),
		PostTool:        append([]string(nil), r.cfg.PostTool...),
		PreCompact:      append([]string(nil), r.cfg.PreCompact...),
		OnComplete:      append([]string(nil), r.cfg.OnComplete...),
		PreToolHooks:    append([]Entry(nil), r.cfg.PreToolHooks...),
		PostToolHooks:   append([]Entry(nil), r.cfg.PostToolHooks...),
		PreCompactHooks: append([]Entry(nil), r.cfg.PreCompactHooks...),
	}
	return cfg
}

// Warnings returns a copy of the plugin hook load warnings.
func (r *Runner) Warnings() []string {
	if r == nil {
		return []string{}
	}
	return append([]string{}, r.warnings...)
}

// Events returns the unsupported Claude hook event names, sorted and deduped.
func (r *Runner) Events() []string {
	if r == nil {
		return []string{}
	}
	seen := make(map[string]bool, len(r.events))
	for _, e := range r.events {
		seen[e] = true
	}
	out := make([]string, 0, len(seen))
	for e := range seen {
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

type claudeHooksFile struct {
	Hooks map[string]json.RawMessage `json:"hooks"`
}

type claudeGroup struct {
	Matcher string       `json:"matcher"`
	Hooks   []claudeHook `json:"hooks"`
}

type claudeHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

func (r *Runner) loadClaude() {
	for _, p := range plugin.DiscoverClaude(r.root, plugin.UserRoots()...) {
		if !p.Trusted {
			continue
		}
		data, err := os.ReadFile(p.HooksPath)
		if err != nil {
			continue
		}
		var file claudeHooksFile
		if err := json.Unmarshal(data, &file); err != nil {
			r.warnings = append(r.warnings, fmt.Sprintf("plugin %s: invalid hooks file: %v", p.Name, err))
			continue
		}
		names := make([]string, 0, len(file.Hooks))
		for name := range file.Hooks {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			switch name {
			case "PreToolUse":
				r.cfg.PreToolHooks = append(r.cfg.PreToolHooks, r.parseGroups(name, file.Hooks[name], p.Name)...)
			case "PostToolUse":
				r.cfg.PostToolHooks = append(r.cfg.PostToolHooks, r.parseGroups(name, file.Hooks[name], p.Name)...)
			case "PreCompact":
				r.cfg.PreCompactHooks = append(r.cfg.PreCompactHooks, r.parseGroups(name, file.Hooks[name], p.Name)...)
			default:
				r.events = append(r.events, name)
				r.warnings = append(r.warnings, fmt.Sprintf("plugin %s: event %s is not supported; not executed", p.Name, name))
			}
		}
	}
}

func (r *Runner) parseGroups(event string, raw json.RawMessage, pluginName string) []Entry {
	var groups []claudeGroup
	if err := json.Unmarshal(raw, &groups); err != nil {
		r.warnings = append(r.warnings, fmt.Sprintf("plugin %s: invalid %s hooks: %v", pluginName, event, err))
		return nil
	}
	var out []Entry
	for _, g := range groups {
		for _, h := range g.Hooks {
			if h.Type != "command" {
				r.warnings = append(r.warnings, fmt.Sprintf("plugin %s: hook type %q is not supported; ignored", pluginName, h.Type))
				continue
			}
			if h.Command == "" {
				r.warnings = append(r.warnings, fmt.Sprintf("plugin %s: empty hook command ignored", pluginName))
				continue
			}
			out = append(out, Entry{Matcher: g.Matcher, Command: h.Command, Plugin: pluginName, Timeout: h.Timeout})
		}
	}
	return out
}

// PreTool runs the configured pre-tool commands. A failure blocks the tool.
func (r *Runner) PreTool(ctx context.Context, toolName string, args json.RawMessage) error {
	input := hookInput{event: "PreToolUse", toolName: toolName, args: args}
	for _, cmd := range r.cfg.PreTool {
		res, err := tool.RunShellInput(ctx, r.root, cmd, stdinPayload(input))
		if err != nil {
			return err
		}
		if res.IsError {
			return fmt.Errorf("pre_tool hook failed: %s", cmd)
		}
	}
	for _, e := range r.cfg.PreToolHooks {
		if !matches(e.Matcher, toolName) {
			continue
		}
		rr := r.runEntry(ctx, e, input)
		if rr.timedOut {
			return fmt.Errorf("plugin %s hook blocked %s: timed out after %ds", e.Plugin, toolName, rr.timeout)
		}
		if rr.err != nil {
			continue
		}
		switch {
		case rr.exitCode == 2:
			return fmt.Errorf("plugin %s hook blocked %s: %s", e.Plugin, toolName, firstBytes(rr.stderr, 2000))
		case rr.exitCode != 0:
			continue
		}
		var out struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
			Hook     struct {
				PermissionDecision       string `json:"permissionDecision"`
				PermissionDecisionReason string `json:"permissionDecisionReason"`
				Reason                   string `json:"reason"`
			} `json:"hookSpecificOutput"`
		}
		if json.Unmarshal([]byte(rr.stdout), &out) != nil {
			continue
		}
		if out.Decision == "block" {
			reason := out.Reason
			if reason == "" {
				reason = "blocked by hook"
			}
			return fmt.Errorf("plugin %s hook blocked %s: %s", e.Plugin, toolName, reason)
		}
		switch out.Hook.PermissionDecision {
		case "deny":
			reason := out.Hook.PermissionDecisionReason
			if reason == "" {
				reason = out.Hook.Reason
			}
			if reason == "" {
				reason = "denied by hook"
			}
			return fmt.Errorf("plugin %s hook blocked %s: %s", e.Plugin, toolName, reason)
		case "allow":
			continue
		}
	}
	return nil
}

// PostTool runs the configured post-tool commands; failures are ignored.
func (r *Runner) PostTool(ctx context.Context, toolName, output string, isError bool) {
	input := hookInput{event: "PostToolUse", toolName: toolName, output: output, isError: isError}
	for _, cmd := range r.cfg.PostTool {
		_, _ = tool.RunShellInput(ctx, r.root, cmd, stdinPayload(input))
	}
	for _, e := range r.cfg.PostToolHooks {
		if !matches(e.Matcher, toolName) {
			continue
		}
		_ = r.runEntry(ctx, e, input)
	}
}

// PreCompact runs before automatic history compaction. Failures are ignored:
// this event is observational and must not make compaction succeed or fail.
func (r *Runner) PreCompact(ctx context.Context, trigger string) {
	input := hookInput{event: "PreCompact", trigger: trigger}
	for _, cmd := range r.cfg.PreCompact {
		_, _ = tool.RunShellInput(ctx, r.root, cmd, stdinPayload(input))
	}
	for _, e := range r.cfg.PreCompactHooks {
		_ = r.runEntry(ctx, e, input)
	}
}

// OnComplete runs the configured completion commands after a run finishes.
// status is "completed", "failed" or "cancelled". Failures are ignored so a
// broken hook can never change the run's result.
func (r *Runner) OnComplete(ctx context.Context, runID, sessionID, status string) {
	if r == nil {
		return
	}
	env := []string{"CREATECODE_RUN_ID=" + runID, "CREATECODE_SESSION_ID=" + sessionID, "CREATECODE_RUN_STATUS=" + status}
	child := overrideEnv(os.Environ(), env)
	for _, cmd := range r.cfg.OnComplete {
		_, _ = tool.RunShellWithEnv(ctx, r.root, cmd, child)
	}
}

// overrideEnv returns base with the overrides applied, replacing any existing
// value for the same key. Keys fold to upper case on Windows, where the
// environment is case-insensitive.
func overrideEnv(base, overrides []string) []string {
	fold := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	keys := make(map[string]bool, len(overrides))
	for _, kv := range overrides {
		if k, _, ok := strings.Cut(kv, "="); ok {
			keys[fold(k)] = true
		}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok && keys[fold(k)] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, overrides...)
}

type entryResult struct {
	stdout   string
	stderr   string
	exitCode int
	timedOut bool
	timeout  int
	err      error
}

type hookInput struct {
	event    string
	toolName string
	args     json.RawMessage
	output   string
	isError  bool
	trigger  string
}

func (r *Runner) runEntry(ctx context.Context, e Entry, input hookInput) entryResult {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = defaultHookTimeout
	}
	if timeout > maxHookTimeout {
		timeout = maxHookTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	res, err := tool.RunShellInput(cctx, r.root, e.Command, stdinPayload(input))
	return entryResult{
		stdout:   res.Stdout,
		stderr:   res.Stderr,
		exitCode: res.ExitCode,
		timedOut: cctx.Err() == context.DeadlineExceeded,
		timeout:  timeout,
		err:      err,
	}
}

func stdinPayload(input hookInput) string {
	payload, err := json.Marshal(struct {
		HookEventName string          `json:"hook_event_name"`
		ToolName      string          `json:"tool_name,omitempty"`
		ToolInput     json.RawMessage `json:"tool_input,omitempty"`
		ToolOutput    string          `json:"tool_output,omitempty"`
		IsError       bool            `json:"is_error,omitempty"`
		Trigger       string          `json:"trigger,omitempty"`
	}{
		HookEventName: input.event,
		ToolName:      input.toolName,
		ToolInput:     input.args,
		ToolOutput:    input.output,
		IsError:       input.isError,
		Trigger:       input.trigger,
	})
	if err != nil {
		return ""
	}
	return string(payload) + "\n"
}

func matches(matcher, toolName string) bool {
	if matcher == "" || matcher == "*" {
		return true
	}
	if re, err := regexp.Compile("(?i)" + matcher); err == nil {
		return re.MatchString(toolName)
	}
	return strings.Contains(strings.ToLower(toolName), strings.ToLower(matcher))
}

func firstBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
