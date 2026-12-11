package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/worktree"
)

// isolateCmd validation paths (no worktree/git work).
func TestIsolateCmdValidation(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no command", nil, "usage"},
		{"dash only", []string{"--"}, "usage"},
		{"unknown flag", []string{"--nope", "--", "echo", "hi"}, "usage"},
		{"name missing value", []string{"--name"}, "--name requires a value"},
		{"cwd missing value", []string{"--cwd"}, "--cwd requires a value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := isolateCmd(tc.args)
			if err == nil {
				t.Fatalf("isolateCmd(%v) = nil, want error containing %q", tc.args, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("isolateCmd(%v) error = %q, want substring %q", tc.args, err.Error(), tc.want)
			}
		})
	}
}

func TestIsolateCmdRunsInStrictRunnerAndAllowsOnlySelectedReadRoot(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("strict isolate runner requires Windows AppContainer")
	}
	base, err := os.MkdirTemp(os.TempDir(), "cci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	source := filepath.Join(base, "repo")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	cliTestGit(t, source, "init")
	cliTestGit(t, source, "config", "user.name", "CLI isolate fixture")
	cliTestGit(t, source, "config", "user.email", "cli-isolate@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("source\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cliTestGit(t, source, "add", "tracked.txt")
	cliTestGit(t, source, "commit", "-m", "fixture")

	readRoot := filepath.Join(base, "allowed-read")
	if err := os.Mkdir(readRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(readRoot, "readme.txt"), []byte("allowed from CLI\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	isolateRoot := filepath.Join(base, "isolates")
	t.Setenv("CREATECODE_ISOLATE_ROOT", isolateRoot)
	command := `type "` + filepath.Join(readRoot, "readme.txt") + `"`
	if err := isolateCmd([]string{"--cwd", source, "--name", "cli-probe", "--allow-read-dir", readRoot, "--", command}); err != nil {
		t.Fatalf("isolateCmd: %v", err)
	}
	clonePath, err := worktree.IsolatedClonePath(isolateRoot, source, "cli-probe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(clonePath); !os.IsNotExist(err) {
		t.Fatalf("temporary CLI clone was not cleaned: %v", err)
	}
}

func cliTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}
