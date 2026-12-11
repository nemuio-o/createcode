package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/run"
)

const matrixSecret = "sk-matrix-secret-value"

func assertProblemMatrix(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("status = %d, want %d", resp.StatusCode, want)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q, want application/problem+json", ct)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var problem map[string]any
	if err := json.Unmarshal(body, &problem); err != nil {
		t.Fatalf("invalid problem body: %s (%v)", body, err)
	}
	if problem["status"] != float64(want) || problem["title"] == "" || problem["detail"] == "" || problem["instance"] == "" {
		t.Fatalf("problem = %v", problem)
	}
	text := string(body)
	for _, leak := range []string{matrixSecret, "fatal:", "stderr", "gh run list"} {
		if strings.Contains(text, leak) {
			t.Fatalf("response leaked %q: %s", leak, text)
		}
	}
}

func TestAPIFailureMatrix(t *testing.T) {
	t.Setenv("CREATECODE_API_KEY", matrixSecret)
	t.Setenv("CREATECODE_BASE_URL", "http://127.0.0.1:1/v1")
	s := newTestServer(t, 1, 50*time.Millisecond)
	s.token = "matrix-token"
	s.tempWorkspaceRoot = ""
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte("fatal: raw stderr " + matrixSecret), errors.New("exit status 128")
	}
	release := make(chan struct{})
	var started int32
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		atomic.AddInt32(&started, 1)
		<-release
		return "ses_matrix", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	defer close(release)

	request := func(method, path, body, key, origin string, auth bool) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+s.token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	t.Run("401", func(t *testing.T) {
		assertProblemMatrix(t, request(http.MethodGet, "/api/v1/sessions", "", "", "", false), http.StatusUnauthorized)
	})

	t.Run("403", func(t *testing.T) {
		assertProblemMatrix(t, request(http.MethodGet, "/api/v1/sessions", "", "", "http://evil.example", true), http.StatusForbidden)
	})

	t.Run("400", func(t *testing.T) {
		assertProblemMatrix(t, request(http.MethodPost, "/api/v1/sessions", "{bad", "matrix-400", "", true), http.StatusBadRequest)
	})

	t.Run("409", func(t *testing.T) {
		scope := "POST /api/v1/sessions|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("operator")
		if ok, err := s.ledger.IdemClaim(context.Background(), scope, "matrix-409", "hash", time.Now().UnixMilli()); err != nil || !ok {
			t.Fatalf("pre-claim = %v, %v", ok, err)
		}
		assertProblemMatrix(t, request(http.MethodPost, "/api/v1/sessions", `{"title":"a"}`, "matrix-409", "", true), http.StatusConflict)
	})

	t.Run("422", func(t *testing.T) {
		first := request(http.MethodPost, "/api/v1/sessions", `{"title":"a"}`, "matrix-422", "", true)
		first.Body.Close()
		if first.StatusCode != http.StatusCreated {
			t.Fatalf("first status = %d", first.StatusCode)
		}
		assertProblemMatrix(t, request(http.MethodPost, "/api/v1/sessions", `{"title":"b"}`, "matrix-422", "", true), http.StatusUnprocessableEntity)
	})

	t.Run("500", func(t *testing.T) {
		assertProblemMatrix(t, request(http.MethodPost, "/api/v1/sessions", `{"workspaceType":"temporary"}`, "matrix-500", "", true), http.StatusInternalServerError)
	})

	t.Run("502", func(t *testing.T) {
		assertProblemMatrix(t, request(http.MethodGet, "/api/v1/github/runs?repo=o/r", "", "", "", true), http.StatusBadGateway)
	})

	t.Run("503", func(t *testing.T) {
		first := request(http.MethodPost, "/api/v1/prompt", `{"prompt":"a","async":true}`, "matrix-503-a", "", true)
		first.Body.Close()
		if first.StatusCode != http.StatusAccepted {
			t.Fatalf("first prompt status = %d", first.StatusCode)
		}
		deadline := time.Now().Add(2 * time.Second)
		for atomic.LoadInt32(&started) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		assertProblemMatrix(t, request(http.MethodPost, "/api/v1/prompt", `{"prompt":"b","async":true}`, "matrix-503-b", "", true), http.StatusServiceUnavailable)
	})
}

func TestAPIFailureMatrixIdempotentResendAndDisconnect(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var calls int32
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, _ string, _, _, _ string) (string, string, error) {
		atomic.AddInt32(&calls, 1)
		return "ses_idem", "reply", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body, key string) (int, string, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data), resp.Header.Get("Idempotent-Replay")
	}

	firstStatus, firstBody, _ := post(`{"prompt":"p"}`, "matrix-resend")
	secondStatus, secondBody, replay := post(`{"prompt":"p"}`, "matrix-resend")
	if firstStatus != http.StatusOK || secondStatus != http.StatusOK || firstBody != secondBody || replay != "true" {
		t.Fatalf("resend status=%d/%d replay=%q bodies=%q/%q", firstStatus, secondStatus, replay, firstBody, secondBody)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("execution count = %d, want 1", calls)
	}

	// A client that disconnects after the handler commits still gets its
	// response stored for a later idempotent retry.
	scope := "POST /api/v1/sessions|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	ctx, cancel := context.WithCancel(context.Background())
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"ses_disconnect"}`)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", strings.NewReader(`{"title":"disconnect"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "matrix-disconnect")
	s.idempotency(next).ServeHTTP(httptest.NewRecorder(), req)
	record, err := s.ledger.IdemGet(context.Background(), scope, "matrix-disconnect", time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if record == nil || record.Status != "201" {
		t.Fatalf("record after disconnect = %+v", record)
	}

	// Provenance check: the github integration maps a failed CLI to 502 while
	// hiding its raw stderr.
	if _, err := github.Runs(context.Background(), func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte(fmt.Sprintf("fatal: %s", matrixSecret)), errors.New("exit 1")
	}, t.TempDir(), "o/r", "", 1); err == nil {
		t.Fatal("expected a github runner error")
	}
}
