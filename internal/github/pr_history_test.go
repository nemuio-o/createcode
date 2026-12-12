package github

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPRHistoryListIsRepositoryScopedAndDetectsTruncation(t *testing.T) {
	var gotDir string
	var gotArgs []string
	runner := func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			t.Fatalf("command = %q", name)
		}
		gotDir, gotArgs = dir, args
		return []byte(`[
			{"number":3,"title":"Open","state":"OPEN","url":"https://github.com/owner/repo/pull/3","isDraft":true,"createdAt":"2026-10-30T10:00:00Z","closedAt":null,"mergedAt":null},
			{"number":2,"title":"Merged","state":"MERGED","url":"https://github.com/owner/repo/pull/2","isDraft":false,"createdAt":"2026-10-20T10:00:00Z","closedAt":"2026-10-21T11:00:00Z","mergedAt":"2026-10-21T11:00:00Z"},
			{"number":1,"title":"Closed","state":"CLOSED","url":"https://github.com/owner/repo/pull/1","isDraft":false,"createdAt":"2026-10-10T10:00:00Z","closedAt":"2026-10-11T11:00:00Z","mergedAt":null}
		]`), nil
	}
	got, err := PRHistoryList(context.Background(), runner, "selected-workspace", "owner/repo", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo != "owner/repo" || got.Limit != 2 || !got.Truncated || len(got.Items) != 2 {
		t.Fatalf("response = %+v", got)
	}
	if got.Items[0].CreatedAt == nil || !got.Items[0].CreatedAt.Equal(time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC)) || got.Items[1].MergedAt == nil {
		t.Fatalf("timestamps not parsed: %+v", got.Items)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"pr list", "--state all", "--limit 3", "--repo owner/repo", "createdAt", "closedAt", "mergedAt"} {
		if !strings.Contains(joined, want) {
			t.Errorf("gh args %q missing %q", joined, want)
		}
	}
	if gotDir != "selected-workspace" {
		t.Fatalf("gh working directory = %q", gotDir)
	}
}

func TestPRHistoryListRejectsUnsafeRepoAndIncompleteEvents(t *testing.T) {
	calls := 0
	runner := func(context.Context, string, string, ...string) ([]byte, error) {
		calls++
		return []byte(`[ {"number":1,"title":"Open","state":"OPEN","url":"https://github.com/owner/repo/pull/1","createdAt":"2026-10-30T10:00:00Z","closedAt":null,"mergedAt":null} ]`), nil
	}
	if _, err := PRHistoryList(context.Background(), runner, "workspace", "--repo/../../other", 100); err == nil {
		t.Fatal("unsafe repository accepted")
	}
	if calls != 0 {
		t.Fatal("runner called for invalid repository")
	}
	if _, err := PRHistoryList(context.Background(), runner, "workspace", "owner/repo", 100); err != nil {
		t.Fatalf("valid open PR without closure timestamps rejected: %v", err)
	}
	if calls != 1 {
		t.Fatalf("runner calls = %d", calls)
	}
	for _, malformed := range []string{
		`null`,
		`[{"number":1,"title":"Missing date","state":"OPEN"}]`,
		`[{"number":1,"title":"Wrong state","state":"UNKNOWN","createdAt":"2026-10-30T10:00:00Z"}]`,
		`[{"number":1,"title":"Closed without time","state":"CLOSED","createdAt":"2026-10-30T10:00:00Z","closedAt":null}]`,
		`[{"number":1,"title":"Merged without merge time","state":"MERGED","createdAt":"2026-10-30T10:00:00Z","closedAt":"2026-10-31T10:00:00Z","mergedAt":null}]`,
		`[{"number":1,"title":"Wrong repository link","state":"OPEN","url":"https://github.com/other/repo/pull/1","createdAt":"2026-10-30T10:00:00Z"}]`,
	} {
		badRunner := func(context.Context, string, string, ...string) ([]byte, error) { return []byte(malformed), nil }
		if _, err := PRHistoryList(context.Background(), badRunner, "workspace", "owner/repo", 100); err == nil {
			t.Errorf("malformed response accepted: %s", malformed)
		}
	}
}
