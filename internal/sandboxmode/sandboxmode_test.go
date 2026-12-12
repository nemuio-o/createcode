package sandboxmode

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/tool"
)

func isolate(t *testing.T) string {
	t.Helper()
	t.Setenv("CREATECODE_SANDBOX_CONFIG", filepath.Join(t.TempDir(), "sandbox.json"))
	t.Setenv("CREATECODE_SANDBOX", "")
	return t.TempDir()
}

func TestSetupNonSandboxModeReturnsNilContext(t *testing.T) {
	root := isolate(t)
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, status := Setup(ws, approval.ModeAsk, []string{"src/"})
	if ctx != nil || ws.ShellSandbox != nil {
		t.Fatalf("ask mode must not build a risk context or sandbox the shell: ctx=%v shell=%v", ctx, ws.ShellSandbox)
	}
	if status.Mode != "ask" || status.Reason != "mode" || status.ShellSandboxed {
		t.Fatalf("status = %+v", status)
	}
}

func TestSetupSandboxModeSharesContextWithShell(t *testing.T) {
	root := isolate(t)
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, status := Setup(ws, approval.ModeSandbox, []string{"src/"})
	if ctx == nil || ctx.Root != ws.Root || len(ctx.PlanFiles) != 1 {
		t.Fatalf("risk context = %+v", ctx)
	}
	if runtime.GOOS != "windows" {
		if status.ShellSandboxed || status.Reason != "unsupported_os" || ws.ShellSandbox != nil {
			t.Fatalf("non-Windows must fall back to asking: %+v shell=%v", status, ws.ShellSandbox)
		}
		return
	}
	if !status.ShellSandboxed || ws.ShellSandbox == nil || ws.ShellSandbox.Risk != ctx {
		t.Fatalf("Windows must sandbox the shell with the same risk context: %+v", status)
	}
	if info, err := os.Stat(ws.ShellSandbox.ScratchDir); err != nil || !info.IsDir() {
		t.Fatalf("scratch dir missing: %v", err)
	}
}

func TestSandboxDisabledByEnvironment(t *testing.T) {
	root := isolate(t)
	t.Setenv("CREATECODE_SANDBOX", "off")
	status := Inspect(root, approval.ModeSandbox)
	if status.ShellSandboxed {
		t.Fatalf("CREATECODE_SANDBOX=off must turn the shell sandbox off: %+v", status)
	}
	if runtime.GOOS == "windows" && status.Reason != "disabled" {
		t.Fatalf("reason = %q, want disabled", status.Reason)
	}
}

func TestBrokenSandboxConfigFailsClosed(t *testing.T) {
	root := isolate(t)
	cfg := filepath.Join(t.TempDir(), "sandbox.json")
	if err := os.WriteFile(cfg, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SANDBOX_CONFIG", cfg)
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, status := Setup(ws, approval.ModeSandbox, nil)
	if status.ShellSandboxed || status.Reason != "config_error" || ws.ShellSandbox != nil {
		t.Fatalf("broken config must keep commands on the prompt path: %+v", status)
	}
	if ctx == nil || ctx.ShellSandboxed || len(ctx.AllowDomains) != 0 {
		t.Fatalf("risk context = %+v", ctx)
	}
}
