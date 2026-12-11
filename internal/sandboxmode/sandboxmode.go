// Package sandboxmode decides whether sandbox mode applies to a workspace and
// builds the shared risk context the approver and the bash tool both use.
package sandboxmode

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/risk"
	"github.com/nemuio-o/createcode/internal/sandbox"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

// Status describes how sandbox mode applies to one workspace.
type Status struct {
	Mode             string   `json:"mode"`           // approval mode in effect: sandbox|ask|classify|bypass
	ShellSandboxed   bool     `json:"shellSandboxed"` // bash runs inside the OS sandbox
	Platform         string   `json:"platform"`       // runtime.GOOS
	Reason           string   `json:"reason,omitempty"`
	Trusted          bool     `json:"trusted"`
	AutoAllowDomains int      `json:"autoAllowDomains"`
	ProtectedPaths   []string `json:"protectedPaths"`
}

// Setup builds the shared risk context for a run and, when the shell sandbox is
// active, attaches it to ws so BashTool sees it before the registry is built.
// The returned context is nil when the approval mode is not sandbox.
func Setup(ws *tool.Workspace, mode approval.Mode, planFiles []string) (*risk.Context, Status) {
	if ws == nil {
		return nil, Status{
			Mode:           string(mode),
			Platform:       runtime.GOOS,
			ProtectedPaths: risk.ProtectedPaths(),
		}
	}
	status, domains := inspect(ws.Root, mode)
	ctx := &risk.Context{
		Root:           ws.Root,
		ShellSandboxed: status.ShellSandboxed,
		PlanFiles:      planFiles,
		AllowDomains:   domains,
	}
	if mode != approval.ModeSandbox {
		return nil, status
	}
	if status.ShellSandboxed {
		dir, err := scratchDir(ws.Root)
		if err != nil {
			status.ShellSandboxed = false
			status.Reason = "config_error"
			ctx.ShellSandboxed = false
			return ctx, status
		}
		ws.ShellSandbox = &tool.ShellSandbox{Risk: ctx, ScratchDir: dir}
	}
	return ctx, status
}

// Inspect reports how sandbox mode applies to root without touching a
// workspace.
func Inspect(root string, mode approval.Mode) Status {
	status, _ := inspect(root, mode)
	return status
}

func inspect(root string, mode approval.Mode) (Status, []string) {
	status := Status{
		Mode:           string(mode),
		Platform:       runtime.GOOS,
		ProtectedPaths: risk.ProtectedPaths(),
		Trusted:        strings.TrimSpace(root) != "" && workspacetrust.IsTrusted(root),
	}
	cfg, err := sandbox.Load()
	if err != nil {
		status.Reason = "config_error"
		return status, nil
	}
	status.AutoAllowDomains = len(cfg.AutoAllowDomains)
	switch {
	case mode != approval.ModeSandbox:
		status.Reason = "mode"
	case !sandbox.ShellSupported():
		status.Reason = "unsupported_os"
	case shellDisabledByEnv():
		status.Reason = "disabled"
	default:
		status.ShellSandboxed = true
	}
	return status, cfg.AutoAllowDomains
}

// shellDisabledByEnv reports whether CREATECODE_SANDBOX explicitly turns the
// shell sandbox off.
func shellDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_SANDBOX"))) {
	case "off", "0", "false":
		return true
	}
	return false
}

// scratchDir returns the per-workspace scratch directory used for temp and
// cache files outside the workspace. Its name is a short hash of the canonical
// root so two workspaces never share one.
func scratchDir(root string) (string, error) {
	key := root
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha256.Sum256([]byte(key))
	dir := filepath.Join(os.TempDir(), "createcode-sandbox", hex.EncodeToString(sum[:])[:16])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}
