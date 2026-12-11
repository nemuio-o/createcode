package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestCreateSessionAndFirstPromptOperationStatusSurviveStoreRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "restart.db")
	workspaceRoot := filepath.Join(dir, "workspaces")
	var promptExecutions atomic.Int32

	var st *session.Store
	var srv *server
	var httpServer *httptest.Server
	open := func() {
		t.Helper()
		var err error
		st, err = session.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		ledger, err := run.New(st.DB())
		if err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		srv = newServer(st, "", ledger, 2, time.Second)
		srv.tempWorkspaceRoot = workspaceRoot
		srv.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
			promptExecutions.Add(1)
			return sessionID, "local fake reply", nil
		}
		httpServer = httptest.NewServer(srv.handler())
	}
	closeCurrent := func() {
		t.Helper()
		if httpServer != nil {
			httpServer.Close()
			httpServer = nil
		}
		if srv != nil {
			srv.terminals.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := srv.waitAsyncRuns(ctx); err != nil {
				t.Errorf("server work did not settle before SQLite close: %v", err)
			}
			cancel()
			srv = nil
		}
		if st != nil {
			if err := st.Close(); err != nil {
				t.Errorf("close session store: %v", err)
			}
			st = nil
		}
	}
	t.Cleanup(closeCurrent)

	open()
	const createKey = "restart-create-session"
	createReq, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v1/sessions", strings.NewReader(`{"title":"restart task","model":"local-fake","workspaceType":"temporary"}`))
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Idempotency-Key", createKey)
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID  string `json:"id"`
		CWD string `json:"cwd"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		createResp.Body.Close()
		t.Fatal(err)
	}
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated || created.ID == "" || created.CWD == "" {
		t.Fatalf("create response = %d %+v", createResp.StatusCode, created)
	}

	const promptKey = "restart-first-prompt"
	promptBody, err := json.Marshal(map[string]string{
		"sessionID": created.ID,
		"cwd":       created.CWD,
		"prompt":    "first prompt",
		"mode":      "ask",
	})
	if err != nil {
		t.Fatal(err)
	}
	promptReq, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v1/prompt", strings.NewReader(string(promptBody)))
	if err != nil {
		t.Fatal(err)
	}
	promptReq.Header.Set("Content-Type", "application/json")
	promptReq.Header.Set("Idempotency-Key", promptKey)
	promptResp, err := http.DefaultClient.Do(promptReq)
	if err != nil {
		t.Fatal(err)
	}
	if promptResp.StatusCode != http.StatusOK {
		body := make([]byte, 4096)
		n, _ := promptResp.Body.Read(body)
		promptResp.Body.Close()
		t.Fatalf("first prompt response = %d %s", promptResp.StatusCode, body[:n])
	}
	// Discard the successful response to model a client that cannot observe it.
	promptResp.Body.Close()
	if got := promptExecutions.Load(); got != 1 {
		t.Fatalf("prompt executions before restart = %d, want 1", got)
	}

	closeCurrent()
	open()

	status := func(operation, key string) struct {
		State      string `json:"state"`
		HTTPStatus int    `json:"httpStatus"`
		ID         string `json:"id"`
	} {
		t.Helper()
		resp, err := http.Get(httpServer.URL + "/api/v1/operations/" + operation + "/" + key)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct {
			State      string `json:"state"`
			HTTPStatus int    `json:"httpStatus"`
			ID         string `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s operation status = %d %+v", operation, resp.StatusCode, result)
		}
		return result
	}
	createStatus := status("create-session", createKey)
	if createStatus.State != "response-stored" || createStatus.HTTPStatus != http.StatusCreated || createStatus.ID != created.ID {
		t.Fatalf("create status after restart = %+v", createStatus)
	}
	promptStatus := status("prompt", promptKey)
	if promptStatus.State != "response-stored" || promptStatus.HTTPStatus != http.StatusOK {
		t.Fatalf("prompt status after restart = %+v", promptStatus)
	}

	// Retrying the unseen first-prompt result with the same key returns the
	// stored response and does not invoke the runner a second time.
	retryReq, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v1/prompt", strings.NewReader(string(promptBody)))
	if err != nil {
		t.Fatal(err)
	}
	retryReq.Header.Set("Content-Type", "application/json")
	retryReq.Header.Set("Idempotency-Key", promptKey)
	retryResp, err := http.DefaultClient.Do(retryReq)
	if err != nil {
		t.Fatal(err)
	}
	retryResp.Body.Close()
	if retryResp.StatusCode != http.StatusOK || retryResp.Header.Get("Idempotent-Replay") != "true" {
		t.Fatalf("prompt retry = %d, Idempotent-Replay=%q", retryResp.StatusCode, retryResp.Header.Get("Idempotent-Replay"))
	}
	if got := promptExecutions.Load(); got != 1 {
		t.Fatalf("prompt executions after retry = %d, want 1", got)
	}
}
