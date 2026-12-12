package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestDefaultRunMode(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "config")
	modes, err := json.Marshal(map[string]string{
		dir:                       "build",
		filepath.Join(dir, "sub"): "architect",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("folder_modes = "+string(modes)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	if got := defaultRunMode(filepath.Join(dir, "sub"), ""); got != "architect" {
		t.Fatalf("most specific folder = %q, want architect", got)
	}
	if got := defaultRunMode(dir, ""); got != "build" {
		t.Fatalf("parent folder = %q, want build", got)
	}
	if got := defaultRunMode(dir, "plan"); got != "plan" {
		t.Fatalf("explicit mode = %q, want plan", got)
	}
	if got := defaultRunMode(filepath.Join(t.TempDir(), "elsewhere"), ""); got != "plan" {
		t.Fatalf("unmatched folder = %q, want plan", got)
	}
}

func TestHandlePromptUsesFolderModeWhenOmitted(t *testing.T) {
	project := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "config")
	modes, err := json.Marshal(map[string]string{project: "architect"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("folder_modes = "+string(modes)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	s := newTestServer(t, 2, time.Second)
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	sess, err := s.st.CreateSession(context.Background(), "folder mode", project, "model")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"sessionID":"`+sess+`","prompt":"p","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	var accepted map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		t.Fatal(err)
	}
	rec, err := s.ledger.GetRun(context.Background(), accepted["runID"])
	if err != nil || rec == nil {
		t.Fatalf("run = %+v, err = %v", rec, err)
	}
	if rec.Mode != "architect" {
		t.Fatalf("run mode = %q, want architect from folderModes", rec.Mode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestHandlePromptExplicitModeWinsOverFolderMode(t *testing.T) {
	project := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "config")
	modes, err := json.Marshal(map[string]string{project: "architect"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("folder_modes = "+string(modes)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	s := newTestServer(t, 2, time.Second)
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	sess, err := s.st.CreateSession(context.Background(), "explicit mode", project, "model")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"sessionID":"`+sess+`","prompt":"p","mode":"plan","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	var accepted map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		t.Fatal(err)
	}
	rec, err := s.ledger.GetRun(context.Background(), accepted["runID"])
	if err != nil || rec == nil {
		t.Fatalf("run = %+v, err = %v", rec, err)
	}
	if rec.Mode != "plan" {
		t.Fatalf("run mode = %q, want the explicit plan mode", rec.Mode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
}
