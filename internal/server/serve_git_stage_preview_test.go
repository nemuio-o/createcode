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

func TestGitStagePreviewRouteReturnsStateBoundWorktreeAndIndexHunks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	file := filepath.Join(root, "sample.txt")
	if err := os.WriteFile(file, []byte("first\nbase\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "--", "sample.txt")
	runGit("commit", "-q", "-m", "base")
	if err := os.WriteFile(file, []byte("first\nstaged\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "--", "sample.txt")
	if err := os.WriteFile(file, []byte("first\nstaged\nworktree\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	status, err := gitops.Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	handler := newTestServer(t, 2, time.Second).handler()
	request := func(layer string) *httptest.ResponseRecorder {
		t.Helper()
		query := url.Values{"cwd": {root}, "path": {"sample.txt"}, "layer": {layer}, "expectedState": {status.State}}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/git/stage-preview?"+query.Encode(), nil))
		return response
	}

	for _, layer := range []string{"worktree", "index"} {
		response := request(layer)
		if response.Code != http.StatusOK {
			t.Fatalf("GET stage-preview layer=%s = %d %s", layer, response.Code, response.Body.String())
		}
		var preview gitops.StageHunkPreview
		if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
			t.Fatal(err)
		}
		if !preview.Available || preview.Layer != layer || preview.Path != "sample.txt" || preview.State == "" || len(preview.Hunks) != 1 {
			t.Fatalf("stage preview layer=%s = %+v", layer, preview)
		}
	}

	invalid := request("unknown")
	if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "invalid Git layer") {
		t.Fatalf("invalid stage-preview layer = %d %s", invalid.Code, invalid.Body.String())
	}
}
