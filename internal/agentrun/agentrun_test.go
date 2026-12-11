package agentrun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/tool"
)

// writeConfig writes a project config file that sets the handover file list.
func writeConfig(t *testing.T, root string, lines ...string) {
	t.Helper()
	dir := filepath.Join(root, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstructionFilesIncludesHandoverFiles(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	root := t.TempDir()
	writeConfig(t, root, "handover.files = docs/HANDOFF.md, missing.md")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "Follow the project rules.\n")
	writeFile(t, filepath.Join(root, "docs", "HANDOFF.md"), "Continue the parser rewrite.\n")

	sources := InstructionFiles(root)
	var joined strings.Builder
	for _, source := range sources {
		joined.WriteString(source.Text)
		joined.WriteString("\n---\n")
	}
	text := joined.String()
	if !strings.Contains(text, "Continue the parser rewrite.") {
		t.Fatalf("handover text missing from instruction files: %q", text)
	}
	if !strings.Contains(text, "Follow the project rules.") {
		t.Fatalf("AGENTS.md text missing: %q", text)
	}
	if strings.Count(text, "Continue the parser rewrite.") != 1 {
		t.Fatalf("handover text was duplicated: %q", text)
	}
	// The handover file is exposed under its workspace-relative path.
	found := false
	for _, source := range sources {
		if strings.HasSuffix(filepath.ToSlash(source.Path), "docs/HANDOFF.md") {
			found = true
		}
	}
	if !found {
		t.Fatalf("handover source path not reported: %+v", sources)
	}
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if rules := ProjectRulesForSession(ws, ""); !strings.Contains(rules, "Continue the parser rewrite.") {
		t.Fatalf("project rules missing handover text: %q", rules)
	}
}

func TestInstructionFilesSkipsHandoverOutsideRoot(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, root, `handover.files = ../escape.md`)
	writeFile(t, filepath.Join(base, "escape.md"), "outside-secret-marker\n")

	for _, source := range InstructionFiles(root) {
		if strings.Contains(source.Text, "outside-secret-marker") {
			t.Fatalf("instruction files read a file outside the workspace: %+v", source)
		}
	}
}

func TestInstructionFilesCapsHandoverSize(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	root := t.TempDir()
	writeConfig(t, root, "handover.files = BIG.md")
	writeFile(t, filepath.Join(root, "BIG.md"), strings.Repeat("x", maxHandoverInstructionBytes+4096))

	var handover *InstructionSource
	for _, source := range InstructionFiles(root) {
		if strings.HasSuffix(filepath.ToSlash(source.Path), "BIG.md") {
			copy := source
			handover = &copy
		}
	}
	if handover == nil {
		t.Fatal("handover source not found")
	}
	if len(handover.Text) > maxHandoverInstructionBytes+64 {
		t.Fatalf("handover text was not capped: %d bytes", len(handover.Text))
	}
	if !strings.Contains(handover.Text, "…(truncated)") {
		t.Fatalf("capped handover text is missing the truncation marker")
	}
}
