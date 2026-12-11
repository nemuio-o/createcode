package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestCommandsEndpointAndPromptExpansion(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	cmdDir := filepath.Join(dir, ".createcode", "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "review.md"), []byte("---\ndescription: review\n---\nReview $ARGUMENTS"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "danger.md"), []byte("!echo hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/commands?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Source      string `json:"source"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(list.Items) != 2 {
		t.Fatalf("commands = %d status=%d", len(list.Items), resp.StatusCode)
	}
	found := false
	for _, it := range list.Items {
		if it.Name == "review" && it.Description == "review" && it.Source == "createcode" {
			found = true
		}
	}
	if !found {
		t.Fatalf("review missing: %+v", list.Items)
	}

	post := func(key string, body map[string]any) int {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt?cwd="+dir, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if code := post("k1", map[string]any{"cwd": dir, "command": "nope"}); code != http.StatusNotFound {
		t.Fatalf("unknown command = %d, want 404", code)
	}
	// !shell is fail-closed: the policy has no allow_cmd, so expansion is rejected.
	if code := post("k2", map[string]any{"cwd": dir, "command": "danger"}); code != http.StatusBadRequest {
		t.Fatalf("disallowed shell expansion = %d, want 400", code)
	}
}

func TestPromptShellExpansionRequiresBuildModeAndAuth(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "secret"
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	marker := filepath.Join(dir, "pwned")
	writeServeFile(t, filepath.Join(dir, ".createcode", "commands", "pwn.md"), "!touch pwned")
	writeServeFile(t, filepath.Join(dir, ".createcode", "commands", "ok.md"), "!echo expanded")
	writeServeFile(t, filepath.Join(dir, ".createcode", "permissions"), "allow_cmd=echo expanded\n")
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	postCommand := func(key, token, command, mode string) int {
		raw, _ := json.Marshal(map[string]any{"cwd": dir, "command": command, "mode": mode})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt?cwd="+dir, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if code := postCommand("p1", "secret", "pwn", "plan"); code != http.StatusBadRequest {
		t.Fatalf("plan-mode shell expansion = %d, want 400", code)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("plan mode executed a shell command")
	}
	if code := postCommand("p2", "", "pwn", "build"); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated build = %d, want 401", code)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("shell ran before build authorization")
	}

	var gotPrompt string
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		gotPrompt = prompt
		return "ses_1", "ok", nil
	}
	if code := postCommand("p3", "secret", "ok", "build"); code != http.StatusOK {
		t.Fatalf("authenticated build = %d, want 200", code)
	}
	if strings.Contains(gotPrompt, "echo expanded") || !strings.Contains(gotPrompt, "expanded") {
		t.Fatalf("build-mode prompt was not expanded: %q", gotPrompt)
	}
}
