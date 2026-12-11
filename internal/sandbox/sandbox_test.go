package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildEnvAllowlistDropsSecrets(t *testing.T) {
	t.Setenv("SANDBOX_TEST_SECRET_TOKEN", "top-secret")
	t.Setenv("SANDBOX_TEST_VISIBLE", "visible")
	env := BuildEnv([]string{"SANDBOX_TEST_VISIBLE"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "top-secret") {
		t.Fatalf("secret leaked into child env: %q", joined)
	}
	if !strings.Contains(joined, "SANDBOX_TEST_VISIBLE=visible") {
		t.Fatalf("allowlisted variable missing: %q", joined)
	}
	if !strings.Contains(joined, "PATH=") {
		t.Fatalf("minimal PATH missing: %q", joined)
	}
}

func TestBuildEnvExplicitAllowlistWins(t *testing.T) {
	t.Setenv("SANDBOX_TEST_SECRET_TOKEN", "explicit")
	env := BuildEnv([]string{"SANDBOX_TEST_SECRET_TOKEN"})
	if !strings.Contains(strings.Join(env, "\n"), "SANDBOX_TEST_SECRET_TOKEN=explicit") {
		t.Fatalf("explicit allowlist entry was dropped: %q", env)
	}
}

func TestDiffTreesReportsOnlyOutsideAllowlist(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := captureTrees(context.Background(), []string{root})

	if err := os.MkdirAll(filepath.Join(root, "allowed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "allowed", "new.txt"), []byte("allowed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "blocked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "blocked", "new.txt"), []byte("blocked"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "existing.txt")); err != nil {
		t.Fatal(err)
	}
	after := captureTrees(context.Background(), []string{root})

	violations, incomplete := diffTrees(before, after, root, []string{"allowed"})
	if incomplete {
		t.Fatal("inspection unexpectedly incomplete")
	}
	got := map[string]string{}
	for _, v := range violations {
		got[strings.ToLower(filepath.Clean(v.Path))] = v.Change
	}
	blocked := strings.ToLower(filepath.Clean(filepath.Join(root, "blocked", "new.txt")))
	if got[blocked] != "created" {
		t.Fatalf("blocked write not reported: %+v", violations)
	}
	allowed := strings.ToLower(filepath.Clean(filepath.Join(root, "allowed", "new.txt")))
	if _, ok := got[allowed]; ok {
		t.Fatalf("allowed write was reported: %+v", violations)
	}
	existing := strings.ToLower(filepath.Clean(filepath.Join(root, "existing.txt")))
	if got[existing] != "deleted" {
		t.Fatalf("deletion not reported: %+v", violations)
	}
}

func TestCaptureTreesScopesToInspectDirs(t *testing.T) {
	root := t.TempDir()
	observed := filepath.Join(root, "observed")
	ignored := filepath.Join(root, "ignored")
	for _, dir := range []string{observed, ignored} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := captureTrees(context.Background(), []string{observed})
	for _, dir := range []string{observed, ignored} {
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	after := captureTrees(context.Background(), []string{observed})
	violations, incomplete := diffTrees(before, after, root, nil)
	if incomplete {
		t.Fatal("inspection unexpectedly incomplete")
	}
	if len(violations) != 1 {
		t.Fatalf("violations = %+v, want only the observed root", violations)
	}
	if filepath.Clean(violations[0].Path) != filepath.Clean(filepath.Join(observed, "file.txt")) {
		t.Fatalf("reported path = %q", violations[0].Path)
	}
}

func TestCaptureTreesStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	snapshot := captureTrees(ctx, []string{t.TempDir()})
	if !snapshot.incomplete {
		t.Fatal("canceled inspection was not marked incomplete")
	}
}
