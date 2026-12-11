package agentdef

import (
	"os"
	"path/filepath"
	"testing"
)

func writeAgentFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListIncludesClaudeAgentDirs(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeAgentFile(t, Dir(root), "project-cc", "project createcode")
	writeAgentFile(t, ClaudeDir(root), "project-claude", "project claude")
	writeAgentFile(t, UserDir(), "user-cc", "user createcode")
	writeAgentFile(t, ClaudeUserDir(), "user-claude", "user claude")

	names, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"project-cc": true, "project-claude": true, "user-cc": true, "user-claude": true}
	if len(names) != len(want) {
		t.Fatalf("List = %v, want %d names", names, len(want))
	}
	for _, n := range names {
		if !want[n] {
			t.Fatalf("unexpected name %q in %v", n, names)
		}
	}
}

func TestLoadCreatecodeWinsOverClaude(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeAgentFile(t, Dir(root), "shared", "---\ndescription: from createcode\nmodel: cc-model\n---\ncreatecode body")
	writeAgentFile(t, ClaudeDir(root), "shared", "---\ndescription: from claude\nmodel: claude-model\n---\nclaude body")

	def, err := Load(root, "shared")
	if err != nil {
		t.Fatal(err)
	}
	if def.Model != "cc-model" || def.System != "createcode body" {
		t.Fatalf(".createcode should win: %+v", def)
	}
}

func TestLoadClaudeProjectWinsOverUser(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeAgentFile(t, ClaudeDir(root), "rev", "---\ndescription: project\n---\nproject claude")
	writeAgentFile(t, ClaudeUserDir(), "rev", "---\ndescription: user\n---\nuser claude")

	def, err := Load(root, "rev")
	if err != nil {
		t.Fatal(err)
	}
	if def.System != "project claude" {
		t.Fatalf("project .claude should win over user .claude: %+v", def)
	}
}

func TestParseClaudeFrontMatterFields(t *testing.T) {
	def := Parse("file-name", []byte("---\nname: code-reviewer\ndescription: Reviews code\ntools: read, grep\nmodel: sonnet\n---\nbody"))
	if def.Name != "code-reviewer" {
		t.Fatalf("Name = %q", def.Name)
	}
	if def.Description != "Reviews code" {
		t.Fatalf("Description = %q", def.Description)
	}
	if len(def.Tools) != 2 || def.Tools[0] != "read" || def.Tools[1] != "grep" {
		t.Fatalf("Tools = %v", def.Tools)
	}
	if def.Model != "" {
		t.Fatalf("Claude Code model alias should map to empty, got %q", def.Model)
	}
}
