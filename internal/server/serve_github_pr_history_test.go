package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitHubPRHistoryEndpointUsesSelectedWorkspaceAndMarksTruncation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "https://github.com/owner/repo.git"}} {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	var gotDir string
	var gotArgs []string
	s.gh = func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			return nil, fmt.Errorf("unexpected command %q", name)
		}
		gotDir, gotArgs = dir, args
		return []byte(`[
			{"number":2,"title":"Open PR","state":"OPEN","url":"https://github.com/owner/repo/pull/2","isDraft":false,"createdAt":"2026-10-31T10:00:00Z","closedAt":null,"mergedAt":null},
			{"number":1,"title":"Merged PR","state":"MERGED","url":"https://github.com/owner/repo/pull/1","isDraft":false,"createdAt":"2026-10-30T10:00:00Z","closedAt":"2026-10-31T10:00:00Z","mergedAt":"2026-10-31T10:00:00Z"}
		]`), nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/prs?history=1&cwd=" + url.QueryEscape(root) + "&limit=1")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET PR history = %d %s", response.StatusCode, body)
	}
	var payload struct {
		Repo      string `json:"repo"`
		Limit     int    `json:"limit"`
		Truncated bool   `json:"truncated"`
		Items     []struct {
			Number    int        `json:"number"`
			CreatedAt *time.Time `json:"createdAt"`
			MergedAt  *time.Time `json:"mergedAt"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Repo != "owner/repo" || payload.Limit != 1 || !payload.Truncated || len(payload.Items) != 1 || payload.Items[0].Number != 2 || payload.Items[0].CreatedAt == nil {
		t.Fatalf("payload = %+v", payload)
	}
	joined := strings.Join(gotArgs, " ")
	if filepath.Clean(gotDir) != filepath.Clean(root) || !strings.Contains(joined, "--state all") || !strings.Contains(joined, "--limit 2") || !strings.Contains(joined, "--repo owner/repo") || !strings.Contains(joined, "createdAt") || !strings.Contains(joined, "closedAt") || !strings.Contains(joined, "mergedAt") {
		t.Fatalf("gh invocation dir=%q args=%q", gotDir, gotArgs)
	}
}

func TestGitHubPRHistoryRequiresSelectedGitHubWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		t.Fatal("GitHub CLI called without a selected GitHub workspace")
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	for _, target := range []string{
		"/api/v1/github/prs?history=1",
		"/api/v1/github/prs?history=1&repo=owner/repo",
	} {
		response, err := http.Get(server.URL + target)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", target, response.StatusCode)
		}
	}
}

func TestGitHubPRHistoryRejectsRepositoryOverride(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "https://github.com/owner/repo.git"}} {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		t.Fatal("GitHub CLI called for a repository override")
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/prs?history=1&cwd=" + url.QueryEscape(root) + "&repo=other/repo")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET PR history with override = %d, want 400", response.StatusCode)
	}
}
