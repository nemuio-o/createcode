package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
)

func TestGitFileHistoryRouteScopesNestedWorkspaceAndReportsTruncation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repository := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repository
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	write := func(path string, contents []byte) {
		t.Helper()
		full := filepath.Join(repository, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(subject string) string {
		t.Helper()
		runGit("add", "-A")
		runGit("commit", "-q", "-m", subject)
		return runGit("rev-parse", "HEAD")
	}
	write("packages/app/src/old.go", []byte("package app\n"))
	commit("Add file")
	write("packages/app/src/old.go", []byte("package app\n\nconst value = 1\n"))
	commit("Edit file")
	if err := os.Rename(filepath.Join(repository, "packages", "app", "src", "old.go"), filepath.Join(repository, "packages", "app", "src", "main.go")); err != nil {
		t.Fatal(err)
	}
	renameHash := commit("Rename file")

	handler := newTestServer(t, 2, time.Second).handler()
	query := url.Values{
		"cwd":   {filepath.Join(repository, "packages", "app")},
		"path":  {"src/main.go"},
		"limit": {"2"},
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/git/file-history?"+query.Encode(), nil))
	if response.Code != http.StatusOK {
		t.Fatalf("file history = %d %s", response.Code, response.Body.String())
	}
	var page gitops.FileHistoryPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Path != "src/main.go" || page.Items[0].Hash != renameHash || page.Items[0].Subject != "Rename file" || !page.Truncated {
		t.Fatalf("nested workspace path or truncation incorrect: %+v", page)
	}

	query.Set("path", "../secret.txt")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/git/file-history?"+query.Encode(), nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("traversal path = %d, want 400: %s", response.Code, response.Body.String())
	}
}
