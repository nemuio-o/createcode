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

func TestGitHubReleasesEndpointUsesSelectedWorkspaceAndBoundedRead(t *testing.T) {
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
		return []byte(`[{"tagName":"v3","name":"Three","publishedAt":"2026-03-01T00:00:00Z","isPrerelease":false,"isDraft":false},{"tagName":"v2-beta","name":"Two beta","publishedAt":"2026-02-01T00:00:00Z","isPrerelease":true,"isDraft":false},{"tagName":"v1","name":"One","publishedAt":"2026-01-01T00:00:00Z","isPrerelease":false,"isDraft":false}]`), nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/releases?cwd=" + url.QueryEscape(root) + "&limit=2")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET releases = %d %s", response.StatusCode, body)
	}
	var payload struct {
		Repo      string `json:"repo"`
		Limit     int    `json:"limit"`
		Truncated bool   `json:"truncated"`
		Items     []struct {
			TagName      string `json:"tagName"`
			IsPrerelease bool   `json:"isPrerelease"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Repo != "owner/repo" || payload.Limit != 2 || !payload.Truncated || len(payload.Items) != 2 || payload.Items[1].TagName != "v2-beta" || !payload.Items[1].IsPrerelease {
		t.Fatalf("payload = %+v", payload)
	}
	if filepath.Clean(gotDir) != filepath.Clean(root) || !strings.Contains(strings.Join(gotArgs, " "), "--repo owner/repo") {
		t.Fatalf("gh invocation dir=%q args=%q", gotDir, gotArgs)
	}
}

func TestGitHubReleasesEndpointRequiresGitHubOrigin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	command := exec.Command("git", "-C", root, "init", "--quiet")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		t.Fatal("GitHub CLI called without a configured origin")
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/releases?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET releases without origin = %d", response.StatusCode)
	}
}

func TestGitHubReleasesEndpointRejectsNonGitHubOriginBeforeCLI(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "https://example.com/owner/repo.git"}} {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		t.Fatal("GitHub CLI called for a non-GitHub origin")
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/releases?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET releases with non-GitHub origin = %d", response.StatusCode)
	}
}

func TestGitHubReleasesEndpointRequiresExplicitWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		t.Fatal("GitHub CLI called without an explicit workspace")
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/releases")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET releases without cwd = %d", response.StatusCode)
	}
}

func TestGitHubReleasesEndpointReturnsOnlyExplicitComparisonNotes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "https://github.com/owner/repo.git"}} {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	var gotTags []string
	s.gh = func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		if filepath.Clean(dir) != filepath.Clean(root) || name != "gh" || len(args) < 5 || args[0] != "release" || args[1] != "view" || args[3] != "--repo" || args[4] != "owner/repo" {
			return nil, fmt.Errorf("unexpected release request: dir=%q command=%q args=%q", dir, name, args)
		}
		tag := args[2]
		gotTags = append(gotTags, tag)
		return []byte(`{"isDraft":false,"isPrerelease":false,"name":"` + tag + `","publishedAt":"2026-03-01T00:00:00Z","tagName":"` + tag + `","body":"## Fixes\n- Safe text","bodyTruncated":false}`), nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	endpoint := server.URL + "/api/v1/github/releases?cwd=" + url.QueryEscape(root) + "&tag=v3&tag=v2"
	response, err := http.Get(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET release comparison = %d %s", response.StatusCode, body)
	}
	var payload struct {
		Repo  string `json:"repo"`
		Items []struct {
			TagName       string `json:"tagName"`
			Body          string `json:"body"`
			BodyTruncated bool   `json:"bodyTruncated"`
			URL           string `json:"url"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Repo != "owner/repo" || strings.Join(gotTags, ",") != "v3,v2" || len(payload.Items) != 2 ||
		payload.Items[0].Body != "## Fixes\n- Safe text" || payload.Items[0].BodyTruncated || payload.Items[1].URL != "https://github.com/owner/repo/releases/tag/v2" {
		t.Fatalf("payload=%+v requested tags=%q", payload, gotTags)
	}
}

func TestGitHubReleaseComparisonRejectsInvalidTagCountBeforeCLI(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "https://github.com/owner/repo.git"}} {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	called := false
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		called = true
		return nil, nil
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/github/releases?cwd=" + url.QueryEscape(root) + "&tag=v1")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest || called {
		t.Fatalf("status=%d CLI called=%t", response.StatusCode, called)
	}
}
