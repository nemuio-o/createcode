package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

const pluginToolsJSON = `{"tools":[{"name":"echo","description":"d","command":"echo","args":["hi"]}]}`

func TestLoad(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"tools":[{"name":"echo","description":"d","command":"echo","args":["hi"]}]}`
	if err := os.WriteFile(filepath.Join(root, ".createcode", "plugins.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(root)
	if len(cfg.Tools) != 1 || cfg.Tools[0].Name != "echo" || cfg.Tools[0].Command != "echo" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	if len(Load(t.TempDir()).Tools) != 0 {
		t.Fatal("expected no tools without a config file")
	}
}

func TestLoadForRunUntrustedFolderRegistersNothing(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "plugins.json"), []byte(pluginToolsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := len(Load(root).Tools); got != 1 {
		t.Fatalf("Load must still list the tools for display, got %d", got)
	}
	if got := LoadForRun(root); len(got.Tools) != 0 {
		t.Fatalf("an untrusted folder must register no plugin tools, got %+v", got.Tools)
	}
}

func TestLoadForRunTrustedFolderLoadsTools(t *testing.T) {
	root := t.TempDir()
	workspacetrust.TrustForTest(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "plugins.json"), []byte(pluginToolsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadForRun(root)
	if len(got.Tools) != 1 || got.Tools[0].Name != "echo" {
		t.Fatalf("a trusted folder must register its plugin tools, got %+v", got.Tools)
	}
}
