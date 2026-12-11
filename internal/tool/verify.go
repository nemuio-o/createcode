package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// VerifyTool runs the project's configured verification command (never an
// arbitrary argument), so the agent can check its own work.
type VerifyTool struct{ WS *Workspace }

func (VerifyTool) Name() string { return "verify" }
func (VerifyTool) Description() string {
	return "Run the project's verification command (CREATECODE_VERIFY env or .createcode/verify)."
}
func (VerifyTool) RequiresApproval() bool { return false }
func (VerifyTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

func (t VerifyTool) Run(ctx context.Context, _ json.RawMessage) (Result, error) {
	cmd := VerifyCommand(t.WS)
	if cmd == "" {
		return Result{}, fmt.Errorf("no verify command configured (set CREATECODE_VERIFY or add .createcode/verify)")
	}
	res, err := RunShellEnv(ctx, t.WS.Root, cmd, ProjectEnv(t.WS))
	res.Title = "verify: " + cmd
	return res, err
}

// VerifyCommand resolves the verification command from CREATECODE_VERIFY or the
// first non-comment line of <workspace>/.createcode/verify.
func VerifyCommand(ws *Workspace) string {
	if c := strings.TrimSpace(os.Getenv("CREATECODE_VERIFY")); c != "" {
		return c
	}
	data, err := os.ReadFile(filepath.Join(ws.Root, ".createcode", "verify"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}
