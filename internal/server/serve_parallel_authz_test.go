package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestParallelReplayRequiresTemporaryWorkspaceOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "server-admin-token"
	s.tempWorkspaceRoot = filepath.Join(t.TempDir(), "workspaces")
	for _, subject := range []struct{ name, token string }{
		{name: "owner", token: "owner-admin-token"},
		{name: "other", token: "other-admin-token"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), subject.name, "read write admin", hashToken(subject.token)); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(token, path, key string, body []byte) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data)
	}

	createBody := []byte(`{"title":"private parallel session","model":"model","workspaceType":"temporary"}`)
	status, response := post("owner-admin-token", "/api/v1/sessions", "create-private-parallel-session", createBody)
	if status != http.StatusCreated {
		t.Fatalf("temporary session create = %d: %s", status, response)
	}
	var owned struct {
		ID  string `json:"id"`
		CWD string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(response), &owned); err != nil {
		t.Fatal(err)
	}
	if owned.ID == "" || owned.CWD == "" {
		t.Fatalf("temporary session response lacks identity: %+v", owned)
	}

	var calls atomic.Int32
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, _, _ string) (string, string, error) {
		calls.Add(1)
		return "", "private-parallel-result", nil
	}
	parallelBody, err := json.Marshal(map[string]any{
		"sessionID": owned.ID,
		"cwd":       owned.CWD,
		"tasks":     []map[string]string{{"id": "one", "prompt": "run one isolated task"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, response = post("owner-admin-token", "/api/v1/parallel", "private-parallel-result", parallelBody)
	if status != http.StatusOK || !strings.Contains(response, "private-parallel-result") {
		t.Fatalf("owner parallel result = %d %s", status, response)
	}
	if calls.Load() != 1 {
		t.Fatalf("owner execution calls = %d, want 1", calls.Load())
	}

	status, response = post("other-admin-token", "/api/v1/parallel", "foreign-parallel-request", parallelBody)
	if status != http.StatusForbidden {
		t.Fatalf("foreign parallel request = %d %s, want 403", status, response)
	}
	if calls.Load() != 1 {
		t.Fatalf("foreign request caused another execution: calls=%d, want 1", calls.Load())
	}

	status, response = post("other-admin-token", "/api/v1/parallel", "private-parallel-result", parallelBody)
	if status != http.StatusForbidden {
		t.Fatalf("foreign parallel replay = %d %s, want 403", status, response)
	}
	if strings.Contains(response, "private-parallel-result") {
		t.Fatalf("foreign parallel replay disclosed the stored result: %s", response)
	}
	if calls.Load() != 1 {
		t.Fatalf("foreign replay caused another execution: calls=%d, want 1", calls.Load())
	}

	parallelBodyWithoutCWD, err := json.Marshal(map[string]any{
		"sessionID": owned.ID,
		"tasks":     []map[string]string{{"id": "one", "prompt": "run one isolated task"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, response = post("owner-admin-token", "/api/v1/parallel", "private-parallel-session-only", parallelBodyWithoutCWD)
	if status != http.StatusOK || !strings.Contains(response, "private-parallel-result") {
		t.Fatalf("owner session-only parallel result = %d %s", status, response)
	}
	if calls.Load() != 2 {
		t.Fatalf("owner session-only execution calls = %d, want 2", calls.Load())
	}
	status, response = post("other-admin-token", "/api/v1/parallel", "private-parallel-session-only", parallelBodyWithoutCWD)
	if status != http.StatusForbidden {
		t.Fatalf("foreign session-only parallel replay = %d %s, want 403", status, response)
	}
	if strings.Contains(response, "private-parallel-result") {
		t.Fatalf("foreign session-only replay disclosed the stored result: %s", response)
	}
	if calls.Load() != 2 {
		t.Fatalf("foreign session-only replay caused another execution: calls=%d, want 2", calls.Load())
	}
}
