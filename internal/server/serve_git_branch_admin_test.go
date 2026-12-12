package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitBranchAdminCombinesLocalUpstreamAndGitHubProtectionReadOnly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(subject, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(subject+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runGit("add", name)
		runGit("commit", "-q", "-m", subject)
	}
	runGit("init", "-q", "-b", "main")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	commit("base", "base.txt")
	base := runGit("rev-parse", "HEAD")
	main := runGit("branch", "--show-current")
	runGit("checkout", "-q", "-b", "feature/stale")
	commit("local tip", "local.txt")
	localTip := runGit("rev-parse", "HEAD")
	runGit("update-ref", "refs/remotes/origin/feature/stale", base)
	runGit("remote", "add", "origin", "https://example.invalid/octo/repo.git")
	runGit("branch", "--set-upstream-to=origin/feature/stale", "feature/stale")
	runGit("checkout", "-q", main)
	commit("another remote branch", "main.txt")
	currentBefore := runGit("rev-parse", "HEAD")
	remoteTip := strings.Repeat("d", 40)

	s := newTestServer(t, 2, time.Second)
	s.gh = func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			return nil, fmt.Errorf("unexpected runner %q", name)
		}
		command := strings.Join(args, " ")
		switch command {
		case "repo view --json nameWithOwner,defaultBranchRef":
			return []byte(`{"nameWithOwner":"octo/repo","defaultBranchRef":{"name":"main"}}`), nil
		case "api --method GET repos/octo/repo/branches -F per_page=100 -F page=1":
			return []byte(fmt.Sprintf(`[
 {"name":"feature/stale","protected":false,"commit":{"sha":"%s","commit":{"committer":{"date":"2026-01-02T03:04:05Z"},"message":"remote tip"}}},
 {"name":"remote-only","protected":true,"commit":{"sha":"%s","commit":{"committer":{"date":"2026-01-03T03:04:05Z"},"message":"remote only tip"}}}
]`, remoteTip, currentBefore)), nil
		default:
			return nil, fmt.Errorf("unexpected gh args: %s", command)
		}
	}
	query := url.Values{"cwd": []string{root}}
	request := func() *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		s.handler().ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/git/branch-admin?"+query.Encode(), nil))
		return response
	}
	response := request()
	if response.Code != 200 {
		t.Fatalf("branch admin = %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Items []struct {
			Name             string `json:"name"`
			Local            bool   `json:"local"`
			Remote           bool   `json:"remote"`
			Commit           string `json:"commit"`
			Upstream         string `json:"upstream"`
			Ahead            *int   `json:"ahead"`
			Behind           *int   `json:"behind"`
			Protected        *bool  `json:"protected"`
			RemoteCommit     string `json:"remoteCommit"`
			RemoteLastCommit string `json:"remoteLastCommitAt"`
		} `json:"items"`
		RemoteAvailable bool   `json:"remoteAvailable"`
		Repository      string `json:"repository"`
		DefaultBranch   string `json:"defaultBranch"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.RemoteAvailable || body.Repository != "octo/repo" || body.DefaultBranch != "main" || len(body.Items) != 3 {
		t.Fatalf("branch admin response = %+v", body)
	}
	var feature, remoteOnly *struct {
		Name             string `json:"name"`
		Local            bool   `json:"local"`
		Remote           bool   `json:"remote"`
		Commit           string `json:"commit"`
		Upstream         string `json:"upstream"`
		Ahead            *int   `json:"ahead"`
		Behind           *int   `json:"behind"`
		Protected        *bool  `json:"protected"`
		RemoteCommit     string `json:"remoteCommit"`
		RemoteLastCommit string `json:"remoteLastCommitAt"`
	}
	for i := range body.Items {
		switch body.Items[i].Name {
		case "feature/stale":
			feature = &body.Items[i]
		case "remote-only":
			remoteOnly = &body.Items[i]
		}
	}
	if feature == nil || !feature.Local || !feature.Remote || feature.Commit != localTip || feature.RemoteCommit != remoteTip || feature.Upstream != "origin/feature/stale" || feature.Ahead == nil || *feature.Ahead != 1 || feature.Behind == nil || *feature.Behind != 0 || feature.Protected == nil || *feature.Protected {
		t.Fatalf("feature row = %+v", feature)
	}
	if feature.RemoteLastCommit != "2026-01-02T03:04:05Z" || remoteOnly == nil || remoteOnly.Local || !remoteOnly.Remote || remoteOnly.Protected == nil || !*remoteOnly.Protected {
		t.Fatalf("remote metadata = feature:%+v remote-only:%+v", feature, remoteOnly)
	}
	if got := runGit("rev-parse", "HEAD"); got != currentBefore {
		t.Fatalf("read-only branch snapshot changed HEAD: before=%s after=%s", currentBefore, got)
	}

	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte("GitHub unavailable"), errors.New("offline")
	}
	response = request()
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"remoteAvailable":false`) || !strings.Contains(response.Body.String(), `"protected":null`) {
		t.Fatalf("GitHub failure must preserve local data and unknown protection: %d %s", response.Code, response.Body.String())
	}
}
