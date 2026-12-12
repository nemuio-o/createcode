package github

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func TestReleaseListBoundsAndMarksTruncatedWindow(t *testing.T) {
	var gotArgs []string
	runner := func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		if dir != "workspace" || name != "gh" {
			t.Fatalf("runner target = %q %q", dir, name)
		}
		gotArgs = args
		return []byte(`[{"tagName":"v3","name":"Three","publishedAt":"2026-03-01T00:00:00Z","isPrerelease":false,"isDraft":false},{"tagName":"v2-beta","name":"Two beta","publishedAt":"2026-02-01T00:00:00Z","isPrerelease":true,"isDraft":false},{"tagName":"v1","name":"One","publishedAt":"2026-01-01T00:00:00Z","isPrerelease":false,"isDraft":false}]`), nil
	}
	releases, truncated, err := ReleaseList(context.Background(), runner, "workspace", "owner/repo", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 2 || !truncated || releases[0].TagName != "v3" || !releases[1].IsPrerelease {
		t.Fatalf("releases=%+v truncated=%t", releases, truncated)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"release list", "--exclude-drafts", "--order desc", "--limit 3", "--repo owner/repo", "publishedAt", "isPrerelease"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
}

func TestReleaseListRejectsUnsafeRepositoryBeforeRunningCLI(t *testing.T) {
	called := false
	runner := func(context.Context, string, string, ...string) ([]byte, error) {
		called = true
		return nil, nil
	}
	if _, _, err := ReleaseList(context.Background(), runner, "workspace", "--repo/../../other", 100); err == nil {
		t.Fatal("invalid repository accepted")
	}
	if called {
		t.Fatal("CLI called for invalid repository")
	}
}

func TestRepositoryFromRemoteAcceptsGitHubAndRejectsOtherHosts(t *testing.T) {
	for _, remote := range []string{
		"https://github.com/Owner/Repo.git",
		"git@github.com:Owner/Repo.git",
		"ssh://git@github.com/Owner/Repo.git",
	} {
		repo, ok := RepositoryFromRemote(remote)
		if !ok || repo != "Owner/Repo" {
			t.Errorf("RepositoryFromRemote(%q) = %q, %v", remote, repo, ok)
		}
	}
	for _, remote := range []string{
		"https://evil.example/Owner/Repo.git",
		"https://github.com.evil.example/Owner/Repo.git",
		"https://github.com:8443/Owner/Repo.git",
		"file:///Owner/Repo.git",
	} {
		if repo, ok := RepositoryFromRemote(remote); ok {
			t.Errorf("RepositoryFromRemote(%q) unexpectedly accepted %q", remote, repo)
		}
	}
}

func TestReleaseListRejectsIncompleteOrDraftMetadata(t *testing.T) {
	for _, response := range []string{
		`null`,
		`[{"tagName":"v1","publishedAt":"2026-03-01T00:00:00Z","isDraft":false}]`,
		`[{"tagName":"v1","publishedAt":"not-a-date","isPrerelease":false,"isDraft":false}]`,
		`[{"tagName":"v1","publishedAt":"2026-03-01T00:00:00Z","isPrerelease":false,"isDraft":true}]`,
	} {
		runner := func(context.Context, string, string, ...string) ([]byte, error) { return []byte(response), nil }
		if _, _, err := ReleaseList(context.Background(), runner, "workspace", "owner/repo", 100); err == nil {
			t.Errorf("ReleaseList accepted %s", response)
		}
	}
}

func TestReleaseNotesReadsOnlyExplicitBoundedTagsAndReturnsTruncation(t *testing.T) {
	var calls int
	runner := func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		calls++
		if dir != "workspace" || name != "gh" || len(args) < 5 || args[0] != "release" || args[1] != "view" || args[3] != "--repo" || args[4] != "owner/repo" {
			t.Fatalf("unexpected invocation: dir=%q name=%q args=%q", dir, name, args)
		}
		if !strings.Contains(strings.Join(args, " "), "0:8192") || !strings.Contains(strings.Join(args, " "), "bodyTruncated") {
			t.Fatalf("release notes were not bounded in gh: %q", args)
		}
		tag := args[2]
		truncated := tag == "v2"
		return []byte(`{"isDraft":false,"isPrerelease":false,"name":"` + tag + `","publishedAt":"2026-03-01T00:00:00Z","tagName":"` + tag + `","body":"## Fixes\n- Fixed it","bodyTruncated":` + strconv.FormatBool(truncated) + `}`), nil
	}
	releases, err := ReleaseNotes(context.Background(), runner, "workspace", "owner/repo", []string{"v3", "v2"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(releases) != 2 || releases[0].TagName != "v3" || releases[0].Body == nil || *releases[0].Body == "" || releases[0].BodyTruncated == nil || *releases[0].BodyTruncated ||
		releases[1].BodyTruncated == nil || !*releases[1].BodyTruncated || releases[1].URL != "https://github.com/owner/repo/releases/tag/v2" {
		t.Fatalf("calls=%d releases=%+v", calls, releases)
	}
}

func TestReleaseNotesRejectsInvalidSelectionBeforeRunningCLI(t *testing.T) {
	calls := 0
	runner := func(context.Context, string, string, ...string) ([]byte, error) {
		calls++
		return nil, nil
	}
	for _, tags := range [][]string{{"v1"}, {"v1", "v1"}, {"--repo", "v2"}, {"v1", "../other"}, {"v1", "v2", "v3", "v4", "v5"}} {
		if _, err := ReleaseNotes(context.Background(), runner, "workspace", "owner/repo", tags); err == nil {
			t.Errorf("ReleaseNotes accepted tags %q", tags)
		}
	}
	if calls != 0 {
		t.Fatalf("CLI called %d times for invalid selections", calls)
	}
}

func TestReleaseNotesRejectsMismatchedOrInvalidMetadata(t *testing.T) {
	for _, response := range []string{
		`{"isDraft":true,"isPrerelease":false,"name":"One","publishedAt":"2026-03-01T00:00:00Z","tagName":"v1","body":"notes","bodyTruncated":false}`,
		`{"isDraft":false,"isPrerelease":false,"name":"One","publishedAt":"not-a-date","tagName":"v1","body":"notes","bodyTruncated":false}`,
		`{"isDraft":false,"isPrerelease":false,"name":"One","publishedAt":"2026-03-01T00:00:00Z","tagName":"other","body":"notes","bodyTruncated":false}`,
		`{"isDraft":false,"isPrerelease":false,"name":"One","publishedAt":"2026-03-01T00:00:00Z","tagName":"v1","body":"notes"}`,
	} {
		runner := func(context.Context, string, string, ...string) ([]byte, error) { return []byte(response), nil }
		if _, err := ReleaseNotes(context.Background(), runner, "workspace", "owner/repo", []string{"v1", "v2"}); err == nil {
			t.Errorf("ReleaseNotes accepted %s", response)
		}
	}
}
