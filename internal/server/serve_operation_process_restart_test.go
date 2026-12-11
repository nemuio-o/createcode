package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

const processRestartHelperEnv = "CREATECODE_TEST_OPERATION_RESTART_HELPER"

// TestOperationProcessRestartHelperProcess serves the disposable API used by
// TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay. The parent
// kills this process deliberately while the first prompt executor is blocked.
func TestOperationProcessRestartHelperProcess(t *testing.T) {
	if os.Getenv(processRestartHelperEnv) != "1" {
		t.Skip("helper process")
	}

	dbPath := os.Getenv("CREATECODE_TEST_OPERATION_DB")
	workspaceRoot := os.Getenv("CREATECODE_TEST_OPERATION_WORKSPACES")
	markerPath := os.Getenv("CREATECODE_TEST_OPERATION_MARKER")
	readyPath := os.Getenv("CREATECODE_TEST_OPERATION_READY")
	blockPrompt := os.Getenv("CREATECODE_TEST_OPERATION_BLOCK_PROMPT") == "1"
	token := os.Getenv("CREATECODE_TEST_OPERATION_TOKEN")
	listenAddress := strings.TrimSpace(os.Getenv("CREATECODE_TEST_OPERATION_ADDR"))
	if listenAddress == "" {
		listenAddress = "127.0.0.1:0"
	}
	if dbPath == "" || workspaceRoot == "" || markerPath == "" || readyPath == "" {
		t.Fatal("helper process is missing an isolated path")
	}
	if err := os.MkdirAll(workspaceRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := session.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	// Mirror serveCmd startup recovery before exposing the API. On the second
	// helper process this classifies the killed prompt as unknown for the UI.
	expired, err := ledger.ExpireDeadLeases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := ledger.PrepareRecovery(context.Background(), time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(os.Stdout, "startup recovery pid=%d expired=%d runs=%d unknown=%d\n", os.Getpid(), expired, recovery.Runs, len(recovery.Unknown))
	runRows, err := ledger.ListRuns(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range runRows {
		fmt.Fprintf(os.Stdout, "startup run id=%s status=%s kind=%s\n", item.ID, item.Status, item.Kind)
	}
	srv := newServer(st, token, ledger, 2, time.Second)
	srv.tempWorkspaceRoot = workspaceRoot
	srv.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		marker, err := os.OpenFile(markerPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return "", "", err
		}
		_, writeErr := fmt.Fprintln(marker, "prompt-side-effect")
		closeErr := marker.Close()
		if writeErr != nil {
			return "", "", writeErr
		}
		if closeErr != nil {
			return "", "", closeErr
		}
		if blockPrompt {
			select {}
		}
		return sessionID, "local fake reply", nil
	}

	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyPath, []byte(listener.Addr().String()), 0o600); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	if err := (&http.Server{Handler: srv.handler()}).Serve(listener); err != nil && err != http.ErrServerClosed {
		t.Fatal(err)
	}
}

func TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "process-restart.db")
	workspaceRoot := filepath.Join(dir, "workspaces")
	markerPath := filepath.Join(dir, "prompt-side-effects.txt")
	readyPath := filepath.Join(dir, "ready.txt")
	var child *exec.Cmd
	var childOutput bytes.Buffer
	t.Cleanup(func() {
		if child != nil && child.Process != nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})

	startChild := func(blockPrompt bool) string {
		t.Helper()
		_ = os.Remove(readyPath)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(executable, "-test.run=^TestOperationProcessRestartHelperProcess$")
		cmd.Env = operationRestartHelperEnv(os.Environ(), map[string]string{
			processRestartHelperEnv:                  "1",
			"CREATECODE_TEST_OPERATION_DB":           dbPath,
			"CREATECODE_TEST_OPERATION_WORKSPACES":   workspaceRoot,
			"CREATECODE_TEST_OPERATION_MARKER":       markerPath,
			"CREATECODE_TEST_OPERATION_READY":        readyPath,
			"CREATECODE_TEST_OPERATION_BLOCK_PROMPT": map[bool]string{true: "1", false: "0"}[blockPrompt],
		})
		childOutput.Reset()
		cmd.Stdout = &childOutput
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		child = cmd
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if address, err := os.ReadFile(readyPath); err == nil && len(address) > 0 {
				return "http://" + strings.TrimSpace(string(address))
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = child.Process.Kill()
		_ = child.Wait()
		child = nil
		t.Fatalf("helper process did not become ready: %s", childOutput.String())
		return ""
	}
	stopChild := func() {
		t.Helper()
		if child == nil {
			return
		}
		_ = child.Process.Kill()
		_ = child.Wait()
		child = nil
	}

	baseURL := startChild(true)
	var targetURL atomic.Value
	targetURL.Store(baseURL)
	dropProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL.Load().(string)+r.URL.RequestURI(), r.Body)
		if err != nil {
			http.Error(w, "simulated lost response", http.StatusBadGateway)
			return
		}
		request.Header = r.Header.Clone()
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			http.Error(w, "simulated lost response", http.StatusBadGateway)
			return
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		// The server completed its operation, but the client only observes 502.
		http.Error(w, "simulated lost response", http.StatusBadGateway)
	}))
	defer dropProxy.Close()
	client := &http.Client{Timeout: 15 * time.Second}
	postThroughDropProxy := func(path, key string, body []byte) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, dropProxy.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	getOperation := func(base, operation, key string) struct {
		State      string `json:"state"`
		HTTPStatus int    `json:"httpStatus"`
		ID         string `json:"id"`
		CWD        string `json:"cwd"`
	} {
		t.Helper()
		resp, err := client.Get(base + "/api/v1/operations/" + operation + "/" + key)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct {
			State      string `json:"state"`
			HTTPStatus int    `json:"httpStatus"`
			ID         string `json:"id"`
			CWD        string `json:"cwd"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("operation status = %d %+v", resp.StatusCode, result)
		}
		return result
	}

	const createKey = "hard-restart-create"
	createBody := []byte(`{"title":"process recovery","model":"local-fake","workspaceType":"temporary"}`)
	if status := postThroughDropProxy("/api/v1/sessions", createKey, createBody); status != http.StatusBadGateway {
		t.Fatalf("client-observed session create status = %d, want simulated lost response 502", status)
	}
	created := getOperation(baseURL, "create-session", createKey)
	if created.State != "response-stored" || created.HTTPStatus != http.StatusCreated || created.ID == "" || created.CWD == "" {
		t.Fatalf("session create outcome = %+v", created)
	}

	promptBody, err := json.Marshal(map[string]any{
		"sessionID": created.ID,
		"cwd":       created.CWD,
		"prompt":    "perform one local fake side effect",
		"mode":      "ask",
		"async":     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const promptKey = "hard-restart-first-prompt"
	promptResult := make(chan int, 1)
	go func() { promptResult <- postThroughDropProxy("/api/v1/prompt", promptKey, promptBody) }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(markerPath); err == nil && strings.Contains(string(data), "prompt-side-effect") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if data, err := os.ReadFile(markerPath); err != nil || strings.Count(string(data), "prompt-side-effect") != 1 {
		t.Fatalf("fake side effect did not occur exactly once before process kill: data=%q err=%v", data, err)
	}
	stopChild()
	select {
	case status := <-promptResult:
		if status != http.StatusBadGateway {
			t.Fatalf("client-observed first prompt status = %d, want simulated lost response 502", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client did not observe the simulated lost prompt response after server termination")
	}

	baseURL = startChild(false)
	targetURL.Store(baseURL)
	recoveryResp, err := client.Get(baseURL + "/api/v1/recovery")
	if err != nil {
		t.Fatal(err)
	}
	var recovery struct {
		Items []run.Unknown `json:"items"`
	}
	decodeErr := json.NewDecoder(recoveryResp.Body).Decode(&recovery)
	_ = recoveryResp.Body.Close()
	if recoveryResp.StatusCode != http.StatusOK || decodeErr != nil {
		t.Fatalf("recovery list after hard process restart = status %d body %+v err %v", recoveryResp.StatusCode, recovery, decodeErr)
	}
	if len(recovery.Items) != 1 || recovery.Items[0].RunID == "" || recovery.Items[0].SessionID != created.ID || recovery.Items[0].Status != "interrupted_unknown" {
		t.Fatalf("recovery list after hard process restart = %+v; want the interrupted prompt owned by session %s; restarted server output: %s", recovery.Items, created.ID, childOutput.String())
	}
	createdAfterRestart := getOperation(baseURL, "create-session", createKey)
	if createdAfterRestart.State != "response-stored" || createdAfterRestart.ID != created.ID || createdAfterRestart.CWD != created.CWD {
		t.Fatalf("create outcome after process restart = %+v, before=%+v", createdAfterRestart, created)
	}
	promptAfterRestart := getOperation(baseURL, "prompt", promptKey)
	if promptAfterRestart.State != "response-stored" || promptAfterRestart.HTTPStatus != http.StatusAccepted {
		t.Fatalf("async prompt admission after process restart = %+v, want the stored 202 response", promptAfterRestart)
	}

	retryReq, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/prompt", bytes.NewReader(promptBody))
	if err != nil {
		t.Fatal(err)
	}
	retryReq.Header.Set("Content-Type", "application/json")
	retryReq.Header.Set("Idempotency-Key", promptKey)
	retryResp, err := client.Do(retryReq)
	if err != nil {
		t.Fatal(err)
	}
	retryBody, _ := io.ReadAll(retryResp.Body)
	_ = retryResp.Body.Close()
	if retryResp.StatusCode != http.StatusAccepted || retryResp.Header.Get("Idempotent-Replay") != "true" {
		t.Fatalf("async prompt retry = %d Idempotent-Replay=%q body=%s, want stored 202 without execution", retryResp.StatusCode, retryResp.Header.Get("Idempotent-Replay"), retryBody)
	}
	if data, err := os.ReadFile(markerPath); err != nil || strings.Count(string(data), "prompt-side-effect") != 1 {
		t.Fatalf("prompt side effect replayed after process restart: data=%q err=%v", data, err)
	}
}

func operationRestartHelperEnv(environment []string, values map[string]string) []string {
	result := make([]string, 0, len(environment)+len(values))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if _, replace := values[strings.ToUpper(name)]; !replace {
			result = append(result, entry)
		}
	}
	for name, value := range values {
		result = append(result, name+"="+value)
	}
	return result
}
