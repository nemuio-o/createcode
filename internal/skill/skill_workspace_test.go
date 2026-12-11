package skill

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func writeSkill(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func markGitRoot(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func skillByName(t *testing.T, skills []Skill, name string) Skill {
	t.Helper()
	for _, s := range skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("skill %q missing: %+v", name, skills)
	return Skill{}
}

func TestDiscoverWorkspaceOriginsAndUserRootsOverride(t *testing.T) {
	project := t.TempDir()
	markGitRoot(t, project)
	writeSkill(t, filepath.Join(project, ".createcode", "skills"), "native-one", "native")
	writeSkill(t, filepath.Join(project, ".claude", "skills"), "claude-one", "claude")
	writeSkill(t, filepath.Join(project, ".agents", "skills"), "agents-one", "agents")
	writeSkill(t, filepath.Join(project, ".opencode", "skills"), "opencode-one", "opencode")
	userRoot := t.TempDir()
	writeSkill(t, userRoot, "user-one", "user")
	t.Setenv("CREATECODE_SKILL_ROOTS", userRoot)
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")

	skills := DiscoverWorkspace(project)
	want := map[string]string{
		"native-one":   "native",
		"claude-one":   "claude",
		"agents-one":   "claude",
		"opencode-one": "opencode",
		"user-one":     "claude",
	}
	for name, origin := range want {
		if got := skillByName(t, skills, name).Origin; got != origin {
			t.Fatalf("%s origin = %q, want %q", name, got, origin)
		}
	}
}

func TestDiscoverWorkspaceProjectPrecedence(t *testing.T) {
	project := t.TempDir()
	markGitRoot(t, project)
	writeSkill(t, filepath.Join(project, ".createcode", "skills"), "same", "project")
	userRoot := t.TempDir()
	writeSkill(t, userRoot, "same", "user")
	t.Setenv("CREATECODE_SKILL_ROOTS", userRoot)
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")

	count := 0
	for _, s := range DiscoverWorkspace(project) {
		if s.Name == "same" {
			count++
			if s.Origin != "native" || s.Body != "project" {
				t.Fatalf("project skill should win: %+v", s)
			}
		}
	}
	if count != 1 {
		t.Fatalf("%q found %d times", "same", count)
	}
}

func TestDiscoverWorkspaceWalksToGitRoot(t *testing.T) {
	repo := t.TempDir()
	markGitRoot(t, repo)
	writeSkill(t, filepath.Join(repo, ".claude", "skills"), "ancestor", "ancestor")
	writeSkill(t, filepath.Join(repo, ".createcode", "skills"), "same", "repo")
	nested := filepath.Join(repo, "sub", "deep")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(nested, ".createcode", "skills"), "same", "nested")
	t.Setenv("CREATECODE_SKILL_ROOTS", "")
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")

	skills := DiscoverWorkspace(nested)
	if got := skillByName(t, skills, "ancestor").Origin; got != "claude" {
		t.Fatalf("ancestor origin = %q", got)
	}
	if got := skillByName(t, skills, "same").Body; got != "nested" {
		t.Fatalf("closest skill should win: %q", got)
	}
}

func TestDiscoverWorkspacePluginSkillsAreNamespaced(t *testing.T) {
	project := t.TempDir()
	markGitRoot(t, project)
	pluginDir := filepath.Join(project, ".claude", "plugins", "p")
	if err := os.MkdirAll(filepath.Join(pluginDir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, ".claude-plugin", "plugin.json"), []byte(`{"name":"p"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(pluginDir, "skills"), "alpha", "plugin skill")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	if err := plugin.SetTrusted(project, "p", true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SKILL_ROOTS", "")
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")

	s := skillByName(t, DiscoverWorkspace(project), "p:alpha")
	if s.Origin != "plugin" || s.Plugin != "p" || s.Body != "plugin skill" {
		t.Fatalf("plugin skill = %+v", s)
	}
}
