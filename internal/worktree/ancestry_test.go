package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeAncestryShowsCommittedOverlapWithoutReadingDirtyFiles(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	gitTest(t, repo, "init", "-b", "main")
	gitTest(t, repo, "config", "user.name", "CreateCode test")
	gitTest(t, repo, "config", "user.email", "createcode@example.invalid")
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "shared.txt")
	gitTest(t, repo, "commit", "-m", "base")
	base := strings.TrimSpace(gitTest(t, repo, "rev-parse", "HEAD"))

	currentPath := filepath.Join(t.TempDir(), "current")
	otherPath := filepath.Join(t.TempDir(), "other")
	childPath := filepath.Join(t.TempDir(), "child")
	gitTest(t, repo, "worktree", "add", "-b", "current-branch", currentPath, base)
	gitTest(t, repo, "worktree", "add", "-b", "other-branch", otherPath, base)
	for _, change := range []struct{ dir, body, name string }{
		{currentPath, "current\n", "current change"},
		{otherPath, "other\n", "other change"},
	} {
		if err := os.WriteFile(filepath.Join(change.dir, "shared.txt"), []byte(change.body), 0o600); err != nil {
			t.Fatal(err)
		}
		gitTest(t, change.dir, "add", "shared.txt")
		gitTest(t, change.dir, "commit", "-m", change.name)
	}
	// The child starts at the current branch head and then adds one more commit.
	gitTest(t, repo, "worktree", "add", "-b", "child-branch", childPath, strings.TrimSpace(gitTest(t, currentPath, "rev-parse", "HEAD")))
	if err := os.WriteFile(filepath.Join(childPath, "child.txt"), []byte("child only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, childPath, "add", "child.txt")
	gitTest(t, childPath, "commit", "-m", "child follows current")

	// Uncommitted paths must not be represented as commit overlap or a merge conflict.
	for _, dir := range []string{currentPath, otherPath} {
		if err := os.WriteFile(filepath.Join(dir, "uncommitted.txt"), []byte(dir), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := List(ctx, currentPath)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := AnalyzeAncestry(ctx, currentPath, entries, currentPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if graph.Truncated || graph.Partial || len(graph.Nodes) != 4 || len(graph.Edges) != 3 {
		t.Fatalf("graph completeness = %+v", graph)
	}
	nodeByID := make(map[string]AncestryNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodeByID[node.ID] = node
		if !validCommitID(node.Head) {
			t.Fatalf("worktree HEAD was not recorded: %+v", node)
		}
	}
	byBranch := map[string]AncestryEdge{}
	for _, edge := range graph.Edges {
		byBranch[nodeByID[edge.To].Branch] = edge
	}
	diverged := byBranch["other-branch"]
	if diverged.Relation != "diverged" || diverged.BaseCommit != base || diverged.CurrentAhead != 1 || diverged.OtherAhead != 1 {
		t.Fatalf("diverged edge = %+v", diverged)
	}
	if strings.Join(diverged.OverlapPaths, ",") != "shared.txt" || diverged.OverlapTruncated {
		t.Fatalf("committed overlap = %+v", diverged)
	}
	if strings.Contains(strings.Join(diverged.OverlapPaths, ","), "uncommitted.txt") {
		t.Fatalf("uncommitted data leaked into graph: %+v", diverged)
	}
	child := byBranch["child-branch"]
	if child.Relation != "current_ancestor" || child.BaseCommit != strings.TrimSpace(gitTest(t, currentPath, "rev-parse", "HEAD")) || child.CurrentAhead != 0 || child.OtherAhead != 1 || len(child.OverlapPaths) != 0 {
		t.Fatalf("ancestor edge = %+v", child)
	}
	if status := gitTest(t, currentPath, "status", "--porcelain"); !strings.Contains(status, "uncommitted.txt") {
		t.Fatalf("analysis modified the selected worktree: %q", status)
	}
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
	return string(out)
}
