package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestIdempotentPromptReplay(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var calls int32
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		atomic.AddInt32(&calls, 1)
		return "ses_1", "reply", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func() *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt", strings.NewReader(`{"prompt":"p"}`))
		req.Header.Set("Idempotency-Key", "k1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	first := post()
	b1, _ := io.ReadAll(first.Body)
	first.Body.Close()
	second := post()
	b2, _ := io.ReadAll(second.Body)
	second.Body.Close()

	if first.StatusCode != http.StatusOK || second.StatusCode != http.StatusOK {
		t.Fatalf("statuses = %d,%d", first.StatusCode, second.StatusCode)
	}
	if string(b1) != string(b2) {
		t.Fatalf("bodies differ: %s vs %s", b1, b2)
	}
	if second.Header.Get("Idempotent-Replay") != "true" {
		t.Fatal("second response not marked as a replay")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("runFn called %d times, want 1 (idempotent)", calls)
	}
}

func TestIdempotencyMismatch422(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "ses_1", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	post := func(body string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt", strings.NewReader(body))
		req.Header.Set("Idempotency-Key", "kd")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"prompt":"a"}`); code != http.StatusOK {
		t.Fatalf("first = %d", code)
	}
	if code := post(`{"prompt":"b"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch = %d, want 422", code)
	}
}

func TestIdempotencyInFlight409(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "ses_1", "ok", nil
	}
	// Pre-claim a pending record for the same scope/key.
	if ok, err := s.ledger.IdemClaim(context.Background(), "POST /api/v1/prompt|"+hashToken(s.token)+"|"+hashIdempotencyIdentity("anon"), "krun", "h", time.Now().UnixMilli()); err != nil || !ok {
		t.Fatalf("pre-claim = %v, %v", ok, err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/prompt", strings.NewReader(`{"prompt":"a"}`))
	req.Header.Set("Idempotency-Key", "krun")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
}

func TestPromptRequiresIdempotencyKey(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var calls int32
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		atomic.AddInt32(&calls, 1)
		return "ses_1", "reply", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/v1/prompt", "application/json", strings.NewReader(`{"prompt":"p"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no key = %d, want 400", resp.StatusCode)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("runFn called %d times, want 0 without a key", calls)
	}
}

func TestIdempotencyStorageFailureDoesNotExecuteRequest(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var calls int32
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		atomic.AddInt32(&calls, 1)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/terminals/term/input", strings.NewReader(`{"text":"marker"}`))
	req.Header.Set("Idempotency-Key", "storage-failure")
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	req = req.WithContext(ctx)
	res := httptest.NewRecorder()
	s.idempotency(next).ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want unavailable", res.Code)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("request executed %d times without a durable record", calls)
	}
}

func TestIdempotencyCompletesAfterClientAbort(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	scope := "POST /api/v1/sessions|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	ctx, cancel := context.WithCancel(context.Background())
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"ses_abort"}`)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", strings.NewReader(`{"title":"abort"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "abort-key")
	s.idempotency(next).ServeHTTP(httptest.NewRecorder(), req)

	rec, err := s.ledger.IdemGet(context.Background(), scope, "abort-key", time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if rec == nil || rec.Status != "201" || rec.Response != `{"id":"ses_abort"}` {
		t.Fatalf("record after client abort = %+v, want stored 201 response", rec)
	}
}

func TestIdempotencyDeletesClaimWhenHandlerWritesNothing(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	scope := "POST /api/v1/prompt|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	ctx, cancel := context.WithCancel(context.Background())
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		cancel()
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(`{"prompt":"p"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "silent-cancel")
	s.idempotency(next).ServeHTTP(httptest.NewRecorder(), req)

	rec, err := s.ledger.IdemGet(context.Background(), scope, "silent-cancel", time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if rec != nil {
		t.Fatalf("record after silent cancel = %+v, want none", rec)
	}
}

func TestIdempotencyDoesNotStoreCanceledFailure(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	scope := "POST /api/v1/prompt|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	ctx, cancel := context.WithCancel(context.Background())
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		writeProblem(w, http.StatusNotFound, "not found", "no session")
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(`{"prompt":"p"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "canceled-failure")
	s.idempotency(next).ServeHTTP(httptest.NewRecorder(), req)

	rec, err := s.ledger.IdemGet(context.Background(), scope, "canceled-failure", time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if rec != nil {
		t.Fatalf("record after canceled failure = %+v, want none", rec)
	}
}

func TestIdempotencyStatusCanResolveSessionCreationAndPrompt(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	now := time.Now().UnixMilli()
	for _, operation := range []struct {
		name, path, key string
	}{
		{name: "create-session", path: "/api/v1/sessions", key: "create-status"},
		{name: "prompt", path: "/api/v1/prompt", key: "prompt-status"},
	} {
		scope := "POST " + operation.path + "|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
		if claimed, err := s.ledger.IdemClaim(context.Background(), scope, operation.key, "request-hash", now); err != nil || !claimed {
			t.Fatalf("claim %s: %v %v", operation.name, claimed, err)
		}
		if err := s.ledger.IdemComplete(context.Background(), scope, operation.key, http.StatusCreated, `{"id":"session-1"}`); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, operation := range []struct{ name, key string }{{"create-session", "create-status"}, {"prompt", "prompt-status"}} {
		resp, err := http.Get(ts.URL + "/api/v1/operations/" + operation.name + "/" + operation.key)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			State      string `json:"state"`
			HTTPStatus int    `json:"httpStatus"`
			ID         string `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			resp.Body.Close()
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || result.State != "response-stored" || result.HTTPStatus != http.StatusCreated {
			t.Fatalf("%s status = %d, %+v", operation.name, resp.StatusCode, result)
		}
		if operation.name == "create-session" && result.ID != "session-1" {
			t.Fatalf("create-session id = %q", result.ID)
		}
	}
}

func TestIdempotencyStatusDistinguishesUnacceptedTemporarySession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	scope := "POST /api/v1/sessions|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	if _, err := s.ledger.IdemClaim(context.Background(), scope, "expired-status", "hash", time.Now().Add(-run.IdemTTL-time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/operations/create-session/expired-status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || result.State != "not-accepted" {
		t.Fatalf("expired status = %d, %+v", resp.StatusCode, result)
	}
}

func TestExpiredPromptOperationStatusRemainsUnknown(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	scope := "POST /api/v1/prompt|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	key := "expired-prompt-status"
	createdAt := time.Now().Add(-run.IdemTTL - time.Minute).UnixMilli()
	if claimed, err := s.ledger.IdemClaim(context.Background(), scope, key, "prompt-hash", createdAt); err != nil || !claimed {
		t.Fatalf("claim expired prompt: claimed=%v err=%v", claimed, err)
	}
	if err := s.ledger.IdemComplete(context.Background(), scope, key, http.StatusOK, `{"session":"session-1"}`); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/operations/prompt/" + key)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || result.State != "unknown" {
		t.Fatalf("expired prompt status = %d, %+v", resp.StatusCode, result)
	}
	if record, err := s.ledger.IdemGet(context.Background(), scope, key, time.Now().UnixMilli()); err != nil || record != nil {
		t.Fatalf("expired prompt record = %+v, err=%v; expected expired record removed", record, err)
	}
}

func TestIdempotencyStatusFindsCommittedTemporarySessionWithoutLedgerResponse(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	key := "committed-without-response"
	sess, err := s.st.CreateTemporarySession(context.Background(), hashToken(s.token+"\x00"+key), "request-hash", t.TempDir(), "task", "model", "admin")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/operations/create-session/" + key)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		State string `json:"state"`
		ID    string `json:"id"`
		CWD   string `json:"cwd"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || result.State != "session-reserved" || result.ID != sess.ID || result.CWD != sess.CWD {
		t.Fatalf("committed status = %d, %+v", resp.StatusCode, result)
	}
}

func TestIdempotencyScopeHashesToken(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-secret"
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(`{"prompt":"safe"}`))
	req.Header.Set("Authorization", "Bearer root-secret")
	req.Header.Set("Idempotency-Key", "scope-token-check")
	s.idempotency(next).ServeHTTP(httptest.NewRecorder(), req)

	var scope string
	if err := s.st.DB().QueryRow(`SELECT scope FROM idempotency WHERE key='scope-token-check'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(scope, "root-secret") {
		t.Fatalf("idempotency scope leaks the raw token: %q", scope)
	}
	if !strings.Contains(scope, "|"+hashToken("root-secret")+"|") {
		t.Fatalf("idempotency scope = %q, want a hashed-token suffix", scope)
	}
}
