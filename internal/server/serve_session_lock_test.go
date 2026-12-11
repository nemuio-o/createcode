package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestConcurrentPromptSameSessionConflicts(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.st.CreateSession(context.Background(), "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		started <- struct{}{}
		<-release
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	prompt := func(key string) (*http.Response, error) {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt", strings.NewReader(`{"sessionID":"`+id+`","prompt":"hi"}`))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		return http.DefaultClient.Do(req)
	}

	first := make(chan int, 1)
	go func() {
		resp, err := prompt("lock-first")
		if err != nil {
			first <- -1
			return
		}
		resp.Body.Close()
		first <- resp.StatusCode
	}()
	<-started

	resp, err := prompt("lock-second")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second prompt = %d, want 409", resp.StatusCode)
	}

	close(release)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("first prompt = %d, want 200", code)
	}

	// The lock is released after the first run, so the session accepts prompts again.
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		return sessionID, "ok", nil
	}
	resp, err = prompt("lock-third")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt after release = %d, want 200", resp.StatusCode)
	}
}

func TestDeleteSessionRejectsLiveRun(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add("run_live", id, func() {})
	defer s.live.Remove("run_live")

	del := func() *http.Response {
		req, err := http.NewRequest(http.MethodDelete, "/api/v1/sessions/"+id, nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec.Result()
	}
	if resp := del(); resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete with live run = %d, want 409", resp.StatusCode)
	}
	s.live.Remove("run_live")
	if resp := del(); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete after run = %d, want 204", resp.StatusCode)
	}
}
