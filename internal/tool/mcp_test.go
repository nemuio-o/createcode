package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMCPConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "mcp.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMCPToolRefusesUntrusted(t *testing.T) {
	dir := t.TempDir()
	writeMCPConfig(t, dir, `{"servers":{"s":{"command":"definitely-not-a-real-binary-xyz"}}}`)
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"server":"s","tool":"t"}`))
	if err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("call untrusted: err = %v, want not trusted", err)
	}
	res, err := (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(res.Output, "not trusted") {
		t.Fatalf("list output = %q, want a not trusted note (must not start the server)", res.Output)
	}
}

func TestMCPToolRefusesDisabled(t *testing.T) {
	dir := t.TempDir()
	writeMCPConfig(t, dir, `{"servers":{"s":{"command":"echo","trusted":true,"disabled":true}}}`)
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"server":"s","tool":"t"}`))
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("call disabled: err = %v, want disabled", err)
	}
}

func TestMCPToolUntrustedListDoesNotStart(t *testing.T) {
	dir := t.TempDir()
	writeMCPConfig(t, dir, `{"servers":{"s":{"command":"definitely-not-a-real-binary-xyz","trusted":false}}}`)
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(nil))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if strings.Contains(res.Output, "start failed") {
		t.Fatalf("output = %q, untrusted server must not be started", res.Output)
	}
}
