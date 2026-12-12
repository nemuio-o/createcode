package github

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestBranchesUsesSelectedRepositoryAndRequiresExplicitProtectionState(t *testing.T) {
	var calls []string
	runner := func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			t.Fatalf("expected gh runner, got %q", name)
		}
		calls = append(calls, strings.Join(args, " "))
		switch {
		case strings.HasPrefix(strings.Join(args, " "), "repo view "):
			return []byte(`{"nameWithOwner":"octo/repo","defaultBranchRef":{"name":"main"}}`), nil
		case strings.Join(args, " ") == "api --method GET repos/octo/repo/branches -F per_page=100 -F page=1":
			return []byte(`[{"name":"feature/old","protected":false,"commit":{"sha":"0123456789012345678901234567890123456789","commit":{"committer":{"date":"2026-01-02T03:04:05Z"},"message":"old work\n\nbody"}}}]`), nil
		default:
			t.Fatalf("unexpected gh args: %v", args)
			return nil, nil
		}
	}
	snapshot, err := Branches(context.Background(), runner, t.TempDir(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Repository != "octo/repo" || snapshot.DefaultBranch != "main" || snapshot.Truncated || len(snapshot.Items) != 1 {
		t.Fatalf("branch snapshot = %+v", snapshot)
	}
	branch := snapshot.Items[0]
	if branch.Name != "feature/old" || branch.Protected || branch.LastCommitAt != "2026-01-02T03:04:05Z" || branch.Subject != "old work" {
		t.Fatalf("branch = %+v", branch)
	}
	if len(calls) != 2 || calls[1] != "api --method GET repos/octo/repo/branches -F per_page=100 -F page=1" {
		t.Fatalf("GitHub calls = %v", calls)
	}

	runner = func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		if args[0] == "repo" {
			return []byte(`{"nameWithOwner":"octo/repo","defaultBranchRef":{"name":"main"}}`), nil
		}
		return []byte(`[{"name":"feature/old","commit":{"sha":"0123456789012345678901234567890123456789","commit":{"committer":{"date":"2026-01-02T03:04:05Z"},"message":"old"}}}]`), nil
	}
	if _, err := Branches(context.Background(), runner, t.TempDir(), 100); err == nil || !strings.Contains(err.Error(), "incomplete branch metadata") {
		t.Fatalf("missing protected field must be unavailable, got err=%v", err)
	}
}

func TestBranchesBoundsPaginationAndMarksTruncated(t *testing.T) {
	var calls int
	runner := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		if args[0] == "repo" {
			return []byte(`{"nameWithOwner":"octo/repo","defaultBranchRef":{"name":"main"}}`), nil
		}
		calls++
		branches := make([]map[string]any, 100)
		for i := range branches {
			branches[i] = map[string]any{"name": "feature-" + strconv.Itoa(i), "protected": false, "commit": map[string]any{
				"sha": "0123456789012345678901234567890123456789", "commit": map[string]any{"committer": map[string]string{"date": "2026-01-02T03:04:05Z"}, "message": "subject"},
			}}
		}
		out, err := json.Marshal(branches)
		return out, err
	}
	snapshot, err := Branches(context.Background(), runner, t.TempDir(), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Items) != 50 || !snapshot.Truncated || calls != 1 {
		t.Fatalf("bounded branch snapshot len=%d truncated=%v calls=%d", len(snapshot.Items), snapshot.Truncated, calls)
	}
}
