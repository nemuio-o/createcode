//go:build !windows

package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/risk"
)

func TestBashToolSandboxUnavailableDoesNotRun(t *testing.T) {
	root := t.TempDir()
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ws.ShellSandbox = &ShellSandbox{
		Risk:       &risk.Context{Root: root, ShellSandboxed: true},
		ScratchDir: t.TempDir(),
	}
	res, err := (BashTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"command":"echo marker > m.txt"}`))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !res.IsError || !strings.Contains(res.Output, "could not start") {
		t.Fatalf("result = %+v, want the sandbox could-not-start error", res)
	}
	if _, err := os.Stat(filepath.Join(root, "m.txt")); !os.IsNotExist(err) {
		t.Fatalf("command ran despite the missing sandbox: %v", err)
	}
}
