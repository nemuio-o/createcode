package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/run"
)

// A thread can outlive the provider its model came from. Sending there must end
// with the reason, not wait forever or answer with an unexplained 500.
func TestPromptForRemovedProviderFailsWithReason(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	s.runFn = nil
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "old", t.TempDir(), "gone::some-model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"sessionID":"`+id+`","prompt":"p","mode":"plan"}`)
	if err != nil {
		t.Fatal(err)
	}
	var problem struct {
		Detail string `json:"detail"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&problem)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(problem.Detail, `"gone"`) {
		t.Fatalf("sync prompt = %d %q", resp.StatusCode, problem.Detail)
	}

	resp, err = postIdem(t, ts.URL+"/api/v1/prompt", `{"sessionID":"`+id+`","prompt":"p2","mode":"plan","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	problem.Detail = ""
	_ = json.NewDecoder(resp.Body).Decode(&problem)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(problem.Detail, `"gone"`) {
		t.Fatalf("async prompt = %d %q", resp.StatusCode, problem.Detail)
	}

	// Removed between accepting and starting: the run ends with the reason.
	runID, err := s.ledger.AdmitRunWithAgent(ctx, id, "p3", "plan", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.startAsyncRun(runID, id, "", "p3", nil, nil, nil, "plan", "", promptPlan{}, "", false, nil, func() {})
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(waitCtx); err != nil {
		t.Fatal(err)
	}
	got, err := s.ledger.GetRun(ctx, runID)
	if err != nil || got == nil {
		t.Fatalf("run = %v, %v", got, err)
	}
	if got.Status != run.StatusFailed || !strings.Contains(got.Error, "not connected") {
		t.Fatalf("run status = %q, error = %q", got.Status, got.Error)
	}
}

func TestCustomProviderKeyNeedsHTTPSOffThisMachine(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	if err := config.SetUserConfig("providers.custom", `[{"id":"lab","name":"Lab","baseURL":"http://llm.example.com/v1","protocol":"openai"}]`); err != nil {
		t.Fatal(err)
	}
	rec := callProviderItem(t, s, http.MethodPut, "lab", `{"name":"Lab","baseURL":"http://llm.example.com/v1","protocol":"openai","apiKey":"test-key"}`, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("key over plain http = %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("custom-lab"); len(keys) != 0 {
		t.Fatal("the key was stored")
	}
}

func TestModelsSayWhenVisionIsUnknown(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	if err := config.SetUserConfig("providers.custom", `[{"id":"lab","name":"Lab","baseURL":"http://localhost:5555/v1","protocol":"openai"}]`); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveList("lab", []model.Listed{{ID: "nobody-knows"}}); err != nil {
		t.Fatal(err)
	}
	for _, item := range modelItems(t, s) {
		if item["id"] != "lab::nobody-knows" {
			continue
		}
		if item["visionKnown"] != false || item["vision"] != false {
			t.Fatalf("item = %#v", item)
		}
		if _, guessed := item["contextWindow"]; guessed {
			t.Fatalf("context size was guessed: %#v", item)
		}
		return
	}
	t.Fatal("model is missing")
}
