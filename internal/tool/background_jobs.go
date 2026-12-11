package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/bgjob"
	"github.com/nemuio-o/createcode/internal/denial"
)

const (
	defaultBackgroundLogLines = 20
	maxBackgroundLogLines     = 1000
	maxBackgroundTimeoutSec   = 24 * 60 * 60
)

// BackgroundJobsTool starts detached OS processes and reads their state later.
// It is deliberately separate from the async run queue: a bgjob has no agent
// run, no messages, and no turn budget; it is just a process with logs.
type BackgroundJobsTool struct {
	WS      *Workspace
	Manager *bgjob.Manager
}

func (BackgroundJobsTool) Name() string { return "background_jobs" }
func (BackgroundJobsTool) Description() string {
	return "Start and manage detached long-running commands (builds, tests, servers). action=start {command,args,cwd,timeout_sec} | list | get {id} | logs {id,tail_lines} | stop {id}. get returns status (running|exited|failed|timeout|killed), exit_code, elapsed_sec, and log tails. Unlike an async run, no agent turn is attached."
}
func (BackgroundJobsTool) RequiresApproval() bool { return true }
func (BackgroundJobsTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["start","list","get","logs","stop"]},"command":{"type":"string"},"args":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"timeout_sec":{"type":"integer","minimum":0,"maximum":86400},"id":{"type":"string"},"tail_lines":{"type":"integer","minimum":1,"maximum":1000}},"required":["action"]}`)
}

type backgroundJobArgs struct {
	Action     string   `json:"action"`
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	Cwd        string   `json:"cwd"`
	TimeoutSec int      `json:"timeout_sec"`
	ID         string   `json:"id"`
	TailLines  int      `json:"tail_lines"`
}

type backgroundJobView struct {
	bgjob.Job
	StdoutTail []string `json:"stdout_tail,omitempty"`
	StderrTail []string `json:"stderr_tail,omitempty"`
}

func (t BackgroundJobsTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a backgroundJobArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	m := t.Manager
	if m == nil {
		m = bgjob.Default()
	}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "start":
		return t.start(m, a)
	case "list":
		jobs, err := m.List()
		if err != nil {
			return Result{}, err
		}
		return jsonResult("background_jobs list", map[string]any{"jobs": jobs}, map[string]any{"jobs": jobs})
	case "get":
		return t.get(m, a.ID, a.TailLines)
	case "logs":
		logs, err := m.Logs(strings.TrimSpace(a.ID), backgroundTailLines(a.TailLines))
		if err != nil {
			return Result{}, err
		}
		return jsonResult("background_jobs logs", logs, map[string]any{"logs": logs})
	case "stop":
		job, err := m.Stop(strings.TrimSpace(a.ID))
		if err != nil {
			return Result{}, err
		}
		return jsonResult("background_jobs stop", job, map[string]any{"job": job})
	default:
		return Result{}, fmt.Errorf("unknown background_jobs action %q", a.Action)
	}
}

func (t BackgroundJobsTool) start(m *bgjob.Manager, a backgroundJobArgs) (Result, error) {
	command := strings.TrimSpace(a.Command)
	if command == "" {
		return Result{}, errors.New("background_jobs start needs command")
	}
	if a.TimeoutSec < 0 || a.TimeoutSec > maxBackgroundTimeoutSec {
		return Result{}, fmt.Errorf("timeout_sec must be between 0 and %d", maxBackgroundTimeoutSec)
	}
	dir, err := t.startDir(a.Cwd)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return Result{}, fmt.Errorf("cwd: %w", err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("cwd is not a directory: %s", dir)
	}
	patterns := t.denyCommands()
	line := strings.Join(append([]string{command}, a.Args...), " ")
	if t.commandDenied(patterns, command, a.Args) {
		return Result{}, fmt.Errorf("%s", denial.Detail("background_jobs", denial.Policy, fmt.Sprintf("command %q", line)))
	}
	job, err := m.Start(bgjob.StartOptions{
		Command: command,
		Args:    a.Args,
		Dir:     dir,
		Env:     mergeEnv(ProjectEnv(t.WS)),
		Timeout: time.Duration(a.TimeoutSec) * time.Second,
	})
	if err != nil {
		return Result{}, err
	}
	return jsonResult("background_jobs start", job, map[string]any{"job": job})
}

func (t BackgroundJobsTool) startDir(cwd string) (string, error) {
	if t.WS != nil {
		if strings.TrimSpace(cwd) == "" {
			return t.WS.Root, nil
		}
		resolved, err := t.WS.Resolve(cwd)
		if err != nil {
			return "", fmt.Errorf("cwd: %w", err)
		}
		return resolved, nil
	}
	if strings.TrimSpace(cwd) != "" {
		return cwd, nil
	}
	return os.Getwd()
}

func (t BackgroundJobsTool) denyCommands() []string {
	if t.WS == nil {
		return nil
	}
	return approval.LoadDenyCommands(t.WS.Root)
}

// commandDenied checks the whole command line, the executable's base name, and
// the payload after a shell launcher so path-qualified binaries and
// "cmd /C ..." / "sh -c ..." cannot slip past deny_cmd.
func (t BackgroundJobsTool) commandDenied(patterns []string, command string, args []string) bool {
	if len(patterns) == 0 {
		return false
	}
	fields := append([]string{command}, args...)
	candidates := []string{strings.Join(fields, " ")}
	base := filepath.Base(command)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if base != command {
		candidates = append(candidates, base)
		if stem != "" && stem != base {
			candidates = append(candidates, stem)
		}
	}
	candidates = append(candidates, strings.Join(append([]string{stem}, args...), " "))
	for _, candidate := range candidates {
		if approval.CommandDenied(patterns, candidate) {
			return true
		}
	}
	for _, payload := range shellPayload(command, args) {
		if approval.CommandDenied(patterns, payload) {
			return true
		}
	}
	return false
}

func shellPayload(command string, args []string) []string {
	base := strings.ToLower(filepath.Base(command))
	base = strings.TrimSuffix(base, filepath.Ext(base))
	switch base {
	case "cmd", "sh", "bash", "zsh", "dash", "ksh", "fish", "powershell", "pwsh":
	default:
		return nil
	}
	for i, arg := range args {
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "/") {
			continue
		}
		return []string{strings.Join(args[i:], " ")}
	}
	return nil
}

func (t BackgroundJobsTool) get(m *bgjob.Manager, id string, tailLines int) (Result, error) {
	job, err := m.Get(strings.TrimSpace(id))
	if err != nil {
		return Result{}, err
	}
	logs, err := m.Logs(job.ID, backgroundTailLines(tailLines))
	if err != nil {
		return Result{}, err
	}
	view := backgroundJobView{Job: *job, StdoutTail: logs.Stdout, StderrTail: logs.Stderr}
	return jsonResult("background_jobs get", view, map[string]any{"job": job})
}

func backgroundTailLines(n int) int {
	if n <= 0 {
		return defaultBackgroundLogLines
	}
	if n > maxBackgroundLogLines {
		return maxBackgroundLogLines
	}
	return n
}

func jsonResult(title string, payload any, metadata map[string]any) (Result, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}
	return Result{Title: title, Output: string(data), Metadata: metadata}, nil
}
