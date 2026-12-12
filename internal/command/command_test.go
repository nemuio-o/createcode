package command

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/tool"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesSourcesAndNamespaces(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".claude", "commands", "review.md"), "---\ndescription: review it\n---\nClaude review $ARGUMENTS")
	write(t, filepath.Join(root, ".createcode", "commands", "review.md"), "Native review")
	write(t, filepath.Join(root, ".createcode", "commands", "git", "commit.md"), "---\nagent: builder\n---\ncommit body")
	write(t, filepath.Join(root, ".opencode", "commands", "notes.md"), "notes")

	cmds, warnings := Load(root)
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if len(cmds) != 3 {
		t.Fatalf("commands = %d, want 3: %+v", len(cmds), cmds)
	}
	review, ok := Find(cmds, "REVIEW")
	if !ok || review.Body != "Native review" || review.Source != "createcode" {
		t.Fatalf("native command should win: %+v", review)
	}
	commit, ok := Find(cmds, "git:commit")
	if !ok || commit.Agent != "builder" {
		t.Fatalf("namespace/frontmatter = %+v", commit)
	}
}

func TestExpandArgumentsIncludesAndShell(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "notes.txt"), "file-contents")
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	c := Command{Body: "Review $1 then $ARGUMENTS\n@notes.txt\n!echo hi"}
	got, err := Expand(c, "alpha beta", ws, root, func(cmd string) bool { return cmd == "echo hi" })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Review alpha then alpha beta", "file-contents", "hi"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expanded = %q, missing %q", got, want)
		}
	}
}

func TestExpandShellFailsClosed(t *testing.T) {
	c := Command{Body: "!echo pwned"}
	if _, err := Expand(c, "", nil, "", nil); err == nil {
		t.Fatal("shell expansion without an allowing policy must fail")
	}
	if _, err := Expand(c, "", nil, "", func(string) bool { return false }); err == nil {
		t.Fatal("shell expansion rejected by policy must fail")
	}
}

func TestExpandShellRunsInRoot(t *testing.T) {
	root := t.TempDir()
	t.Chdir(t.TempDir())
	shellCmd := "pwd"
	if runtime.GOOS == "windows" {
		shellCmd = "cd"
	}
	got, err := Expand(Command{Body: "!" + shellCmd}, "", nil, root, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(strings.TrimSpace(got))
	if err != nil {
		t.Fatalf("stat %q: %v", got, err)
	}
	if !os.SameFile(want, gotInfo) {
		t.Fatalf("shell ran in %q, want %q", gotInfo.Name(), want.Name())
	}
}

func TestExpandAppendsArgumentsWithoutPlaceholder(t *testing.T) {
	got, err := Expand(Command{Body: "do the thing"}, "extra", nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "do the thing\n\nextra" {
		t.Fatalf("expanded = %q", got)
	}
}
