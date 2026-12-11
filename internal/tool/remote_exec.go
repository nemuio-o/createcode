package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/remote"
)

const (
	defaultRemoteTimeout = 120 * time.Second
	maxRemoteTimeout     = time.Hour
)

// RemoteExecTool runs a command on an SSH host declared in
// ~/.createcode/ssh.json. The host alias is resolved by internal/remote; an
// arbitrary destination cannot be supplied through the tool arguments.
type RemoteExecTool struct {
	WS     *Workspace
	Runner *remote.Runner
}

func (RemoteExecTool) Name() string { return "remote_exec" }
func (RemoteExecTool) Description() string {
	return "Run a shell command on a configured SSH host: {host, command, timeout_sec, cwd}. Only aliases from ~/.createcode/ssh.json are allowed. Output is capped at 1MiB per stream."
}
func (RemoteExecTool) RequiresApproval() bool { return true }
func (RemoteExecTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"host":{"type":"string"},"command":{"type":"string"},"timeout_sec":{"type":"integer","minimum":1,"maximum":3600},"cwd":{"type":"string"}},"required":["host","command"]}`)
}

func (t RemoteExecTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Host       string `json:"host"`
		Command    string `json:"command"`
		TimeoutSec int    `json:"timeout_sec"`
		Cwd        string `json:"cwd"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	a.Host = strings.TrimSpace(a.Host)
	if a.Host == "" {
		return Result{}, fmt.Errorf("host is required")
	}
	if strings.TrimSpace(a.Command) == "" {
		return Result{}, fmt.Errorf("command is required")
	}
	timeout := defaultRemoteTimeout
	if a.TimeoutSec > 0 {
		timeout = time.Duration(a.TimeoutSec) * time.Second
	}
	if timeout > maxRemoteTimeout {
		timeout = maxRemoteTimeout
	}
	runner := t.Runner
	if runner == nil {
		runner = remote.NewRunner()
	}
	stdout, stderr, exit := runner.RunShell(ctx, a.Host, a.Cwd, a.Command, timeout)
	out := stdout
	if stderr != "" {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += stderr
	}
	res := Result{
		Title:    a.Host + ": " + a.Command,
		Output:   out,
		Stdout:   stdout,
		Stderr:   stderr,
		ExitCode: exit,
	}
	if exit != 0 {
		res.IsError = true
		if out == "" {
			res.Output = fmt.Sprintf("remote command failed with exit code %d", exit)
		}
	}
	return res, nil
}
