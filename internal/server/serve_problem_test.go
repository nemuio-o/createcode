package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode problem body: %v", err)
	}
	return body
}

func TestProblemServerFaultHidesDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "req-1")
	writeProblem(rec, http.StatusBadGateway, "github pr failed", "exit status 1: fatal: /secret/repo: token=abc")

	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	body := decodeProblem(t, rec)
	if rec.Code != http.StatusBadGateway || body["status"] != float64(http.StatusBadGateway) {
		t.Fatalf("status = %d body = %v", rec.Code, body["status"])
	}
	if got := body["detail"]; got != "the request could not be completed" {
		t.Fatalf("detail = %v, want the generic server fault text", got)
	}
	if got := body["title"]; got != "github pr failed" {
		t.Fatalf("title = %v, want the original title", got)
	}
	if got := body["instance"]; got != "req-1" {
		t.Fatalf("instance = %v, want the request id", got)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "/secret/repo") || strings.Contains(string(raw), "token=abc") {
		t.Fatalf("problem body leaks internal detail: %s", raw)
	}
}

func TestProblemClientFaultKeepsDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusBadRequest, "invalid body", "mode must be one of ask, plan, build")

	body := decodeProblem(t, rec)
	if got := body["detail"]; got != "mode must be one of ask, plan, build" {
		t.Fatalf("detail = %v, want the validation text", got)
	}
}

func TestProblemUntrustedClientFaultHidesDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "req-3")
	writeProblem(rec, http.StatusBadRequest, "git status failed",
		untrustedDetail(rec, fmt.Errorf("git status: exit status 128: fatal: %s is not a repository", `C:\secret\repo`)))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	body := decodeProblem(t, rec)
	if got := body["detail"]; got != "the operation failed" {
		t.Fatalf("detail = %v, want the generic client fault text", got)
	}
	if got := body["instance"]; got != "req-3" {
		t.Fatalf("instance = %v, want the request id", got)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), `C:\secret\repo`) || strings.Contains(string(raw), "fatal:") {
		t.Fatalf("problem body leaks command output: %s", raw)
	}
}

func TestProblemCodeServerFaultHidesDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "req-2")
	writeProblemCode(rec, http.StatusInternalServerError, "admit_failed", "sql: SELECT * FROM runs: no such table")

	body := decodeProblem(t, rec)
	if got := body["code"]; got != "admit_failed" {
		t.Fatalf("code = %v", got)
	}
	if got := body["detail"]; got != "the request could not be completed" {
		t.Fatalf("detail = %v, want the generic server fault text", got)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "SELECT") {
		t.Fatalf("problem body leaks SQL: %s", raw)
	}
}
