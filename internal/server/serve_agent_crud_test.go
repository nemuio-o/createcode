package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestAgentCRUDEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// Create.
	resp, err := postIdem(t, ts.URL+"/api/v1/agents", `{"name":"bot","model":"m","mode":"build"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()

	// Missing name is 400.
	resp, err = postIdem(t, ts.URL+"/api/v1/agents", `{"model":"m"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no name = %d, want 400", resp.StatusCode)
	}

	// Duplicate.
	resp, err = postIdem(t, ts.URL+"/api/v1/agents/bot/duplicate", `{"to":"bot2"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("duplicate = %d, want 201", resp.StatusCode)
	}
	if dup, _ := s.st.GetAgent(context.Background(), "bot2"); dup == nil {
		t.Fatal("duplicated agent not created")
	}

	// Get one.
	resp, err = http.Get(ts.URL + "/api/v1/agents/bot")
	if err != nil {
		t.Fatal(err)
	}
	var ag map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&ag); err != nil || ag["name"] != "bot" {
		t.Fatalf("agent = %+v, err = %v", ag, err)
	}
	resp.Body.Close()

	// Delete.
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/agents/bot", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}

	// Second delete is 404.
	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/agents/bot", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", resp.StatusCode)
	}
}

func TestAgentUpdateRequiresAndAdvancesETag(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateAgent(context.Background(), "bot", "m1", "/tmp/work", "build", "system v1"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get, err := http.Get(ts.URL + "/api/v1/agents/bot")
	if err != nil {
		t.Fatal(err)
	}
	firstTag := get.Header.Get("ETag")
	get.Body.Close()
	if firstTag == "" {
		t.Fatal("agent detail did not return an ETag")
	}

	put := func(tag string, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/agents/bot", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "agent-update-test")
		if tag != "" {
			req.Header.Set("If-Match", tag)
		}
		resp, requestErr := http.DefaultClient.Do(req)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		return resp
	}

	resp := put("", `{"model":"m2","cwd":"/tmp/work","mode":"plan","system":"system v2"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match = %d, want 428", resp.StatusCode)
	}
	resp = put(`"stale"`, `{"model":"m2","cwd":"/tmp/work","mode":"plan","system":"system v2"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match = %d, want 412", resp.StatusCode)
	}
	resp = put(firstTag, `{"model":"m2","cwd":"/tmp/work","mode":"plan","system":"system v2"}`)
	secondTag := resp.Header.Get("ETag")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || secondTag == "" || secondTag == firstTag {
		t.Fatalf("update status=%d ETag=%q, want 200 and a changed ETag", resp.StatusCode, secondTag)
	}
	resp = put(firstTag, `{"model":"m3","cwd":"/tmp/work","mode":"build","system":"stale edit"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("reused If-Match = %d, want 412", resp.StatusCode)
	}
	updated, err := s.st.GetAgent(context.Background(), "bot")
	if err != nil || updated.Model != "m2" || updated.Mode != "plan" || updated.System != "system v2" {
		t.Fatalf("updated agent = %+v, err=%v", updated, err)
	}
}

func TestPromptRejectsUnknownAgentBeforeExecution(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	executed := false
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		executed = true
		return "ses_test", "ok", nil
	}
	tsrv := httptest.NewServer(s.handler())
	defer tsrv.Close()

	resp, err := postIdem(t, tsrv.URL+"/api/v1/prompt", `{"prompt":"hello","agentName":"missing"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown agent status = %d, want 404", resp.StatusCode)
	}
	if executed {
		t.Fatal("prompt executed despite unknown agent")
	}
}

func TestPromptCapturesSelectedAgentSnapshotWithoutChangingCWD(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateAgent(context.Background(), "reviewer", "model-agent", "/agent/cwd", "plan", "review instructions"); err != nil {
		t.Fatal(err)
	}
	var gotAgent session.AgentDef
	var gotCWD string
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, cwd, _, _ string) (string, string, error) {
		selected, ok := ctx.Value(selectedAgentKey{}).(session.AgentDef)
		if !ok {
			t.Fatal("selected Agent snapshot was not attached to run context")
		}
		gotAgent, gotCWD = selected, cwd
		return "ses_test", "ok", nil
	}
	tsrv := httptest.NewServer(s.handler())
	defer tsrv.Close()

	resp, err := postIdem(t, tsrv.URL+"/api/v1/prompt", `{"prompt":"hello","cwd":"/session/cwd","agentName":"reviewer"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt status = %d, want 200", resp.StatusCode)
	}
	if gotAgent.System != "review instructions" || gotAgent.Model != "model-agent" {
		t.Fatalf("selected Agent snapshot = %+v", gotAgent)
	}
	if gotCWD != "/session/cwd" {
		t.Fatalf("run cwd = %q, Agent cwd must not change an existing operation workspace", gotCWD)
	}
}

func TestAgentSystemInstructionsAppendWithoutChangingWorkspaceFields(t *testing.T) {
	selected := session.AgentDef{Name: "reviewer", CWD: "/agent/cwd", System: "Review instructions"}
	got := agentSystemInstructions("Workspace rules", selected)
	if got != "Workspace rules\n\nReview instructions" {
		t.Fatalf("system instructions = %q", got)
	}
	if selected.CWD != "/agent/cwd" {
		t.Fatalf("Agent definition was mutated: %+v", selected)
	}
}

func TestAsyncPromptUsesAgentDefinitionCapturedAtAdmission(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateAgent(context.Background(), "reviewer", "m1", "/agent/cwd", "plan", "old instructions"); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(gate)
		}
	}()
	got := make(chan session.AgentDef, 1)
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, _, _ string) (string, string, error) {
		<-gate
		selected, ok := ctx.Value(selectedAgentKey{}).(session.AgentDef)
		if !ok {
			t.Error("selected Agent snapshot was not attached to the async run")
		} else {
			got <- selected
		}
		return "ses_test", "ok", nil
	}
	tsrv := httptest.NewServer(s.handler())
	defer tsrv.Close()
	resp, err := postIdem(t, tsrv.URL+"/api/v1/prompt", `{"prompt":"hello","agentName":"reviewer","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("async prompt status = %d, want 202", resp.StatusCode)
	}
	runResult, err := http.Get(tsrv.URL + resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	var operation struct {
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.NewDecoder(runResult.Body).Decode(&operation); err != nil {
		t.Fatal(err)
	}
	runResult.Body.Close()
	if operation.Metadata["agentName"] != "reviewer" {
		t.Fatalf("run Agent attribution = %v, want reviewer", operation.Metadata["agentName"])
	}
	if err := s.st.UpdateAgent(context.Background(), "reviewer", "m2", "/changed/cwd", "build", "new instructions"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	released = true
	select {
	case selected := <-got:
		if selected.Model != "m1" || selected.Mode != "plan" || selected.CWD != "/agent/cwd" || selected.System != "old instructions" {
			t.Fatalf("async run used changed Agent definition: %+v", selected)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("async run did not receive the admitted Agent snapshot")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
}
