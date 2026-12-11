package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestDiffCommentEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	done := make(chan struct{})
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		defer close(done)
		return sessionID, "test response", nil
	}
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("comment response did not start")
		}
	})
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// Add a comment.
	resp, err := postIdem(t, ts.URL+"/api/v1/sessions/"+id+"/comments", `{"file":"a.go","line":3,"body":"please fix"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add = %d, want 201", resp.StatusCode)
	}
	var created struct {
		Comment struct {
			ID int64 `json:"id"`
		} `json:"comment"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil || created.Comment.ID == 0 {
		t.Fatalf("created = %+v, err = %v", created, err)
	}
	resp.Body.Close()

	// List.
	resp, err = http.Get(ts.URL + "/api/v1/sessions/" + id + "/comments?file=a.go")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 {
		t.Fatalf("items = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()

	// Delete.
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/sessions/"+id+"/comments/1", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}

	// Deleting again is 404.
	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/sessions/"+id+"/comments/1", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", resp.StatusCode)
	}

	// Missing body is 400.
	resp, err = postIdem(t, ts.URL+"/api/v1/sessions/"+id+"/comments", `{"file":"a.go"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing body = %d, want 400", resp.StatusCode)
	}
}

func TestCommentResponseAdmissionDoesNotDuplicate(t *testing.T) {
	s := newTestServer(t, 4, time.Second)
	id, err := s.st.CreateSession(context.Background(), "review", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		calls.Add(1)
		close(started)
		<-release
		defer close(finished)
		return sessionID, "done", nil
	}
	t.Cleanup(func() {
		close(release)
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Error("response did not finish")
		}
	})
	path := "/api/v1/sessions/" + id + "/comments"
	invoke := func(method, path, body, key, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("If-Match", etag)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w
	}
	w := invoke("POST", path, `{"file":"a.go","line":2,"body":"check this","code":"return nil","revision":"base"}`, "comment-create", "")
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("response was not started")
	}
	var first struct {
		Comment struct {
			ID    int64  `json:"id"`
			RunID string `json:"response_run_id"`
		} `json:"comment"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.Comment.RunID == "" {
		t.Fatal("missing atomic run link")
	}
	w = invoke("POST", path, `{"file":"a.go","line":2,"body":"check this","code":"return nil","revision":"base"}`, "comment-create", "")
	if w.Code != 201 {
		t.Fatalf("replay: %d", w.Code)
	}
	item := path + "/1"
	w = invoke("POST", item+"/respond", `{}`, "response-retry", "")
	if w.Code != 202 || !strings.Contains(w.Body.String(), first.Comment.RunID) {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	list, _ := s.st.ListDiffComments(context.Background(), id, "")
	messages, _ := s.st.Messages(context.Background(), id)
	if len(list) != 1 || len(messages) != 1 || calls.Load() != 1 {
		t.Fatalf("duplicates comments=%d messages=%d calls=%d", len(list), len(messages), calls.Load())
	}
	w = invoke("PATCH", item, `{"resolved":true}`, "resolve-no-etag", "")
	if w.Code != 428 {
		t.Fatalf("missing ETag: %d", w.Code)
	}
	w = invoke("GET", item, "", "", "")
	etag := w.Header().Get("ETag")
	w = invoke("PATCH", item, `{"resolved":true}`, "resolve", etag)
	if w.Code != 200 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	w = invoke("PATCH", item, `{"resolved":false}`, "stale-resolve", etag)
	if w.Code != 412 {
		t.Fatalf("stale ETag: %d", w.Code)
	}
}

func TestFailedDiffCommentResponseCanRetryWithoutDuplicatingOrResolvingComment(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "review retry", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		if calls.Add(1) == 1 {
			return "", "", errors.New("synthetic provider failure")
		}
		return sessionID, "retried response", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/sessions/"+id+"/comments", `{"file":"a.go","line":2,"body":"check this","code":"return nil","revision":"base"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		resp.Body.Close()
		t.Fatalf("create comment: status=%d", resp.StatusCode)
	}
	var created struct {
		Comment struct {
			ID       int64  `json:"id"`
			RunID    string `json:"response_run_id"`
			Resolved bool   `json:"resolved"`
		} `json:"comment"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if created.Comment.ID == 0 || created.Comment.RunID == "" || created.Comment.Resolved {
		t.Fatalf("created comment = %+v, want saved, linked response, unresolved", created.Comment)
	}
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
	failed, err := s.ledger.GetRun(ctx, created.Comment.RunID)
	if err != nil || failed == nil || failed.Status != run.StatusFailed {
		t.Fatalf("initial response run = %+v, err=%v; want failed", failed, err)
	}

	commentPath := ts.URL + "/api/v1/sessions/" + id + "/comments/" + strconv.FormatInt(created.Comment.ID, 10)
	retry, err := http.NewRequest(http.MethodPost, commentPath+"/respond", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	retry.Header.Set("Idempotency-Key", "retry-response-only")
	retryResp, err := http.DefaultClient.Do(retry)
	if err != nil {
		t.Fatal(err)
	}
	var retried struct {
		Comment struct {
			ResponseRunID string `json:"response_run_id"`
			Resolved      bool   `json:"resolved"`
		} `json:"comment"`
		RunID string `json:"runID"`
	}
	if err := json.NewDecoder(retryResp.Body).Decode(&retried); err != nil {
		retryResp.Body.Close()
		t.Fatal(err)
	}
	retryResp.Body.Close()
	if retryResp.StatusCode != http.StatusAccepted || retried.RunID == "" || retried.RunID == created.Comment.RunID {
		t.Fatalf("retry response: status=%d body=%+v, want a distinct accepted run", retryResp.StatusCode, retried)
	}
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
	completed, err := s.ledger.GetRun(ctx, retried.RunID)
	if err != nil || completed == nil || completed.Status != run.StatusCompleted {
		t.Fatalf("retried response run = %+v, err=%v; want completed", completed, err)
	}
	comments, err := s.st.ListDiffComments(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) == 1 {
		comments[0], err = s.currentComment(ctx, id, comments[0].ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].ID != created.Comment.ID || comments[0].Resolved || comments[0].ResponseRunID != retried.RunID || comments[0].ResponseState != run.StatusCompleted {
		t.Fatalf("comments after retry = %+v, want same single unresolved comment linked to completed retry", comments)
	}
	if calls.Load() != 2 {
		t.Fatalf("assistant run calls = %d, want initial failure plus one response retry", calls.Load())
	}
}
