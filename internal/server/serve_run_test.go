package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func getOperation(t *testing.T, ts *httptest.Server, id string) map[string]any {
	t.Helper()
	resp, err := http.Get(ts.URL + "/api/v1/runs/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// path values are not passed by plain Internet clients through a mux pattern
	// unless the request path matches; it does.
	var op map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&op); err != nil {
		t.Fatal(err)
	}
	return op
}

func TestGetRunOperation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	if op := getOperation(t, ts, id); op["done"] != false {
		t.Fatalf("pending op = %+v", op)
	}

	if err := s.ledger.SetRunResponse(ctx, id, "hello"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(ctx, id, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	op := getOperation(t, ts, id)
	if op["done"] != true || op["response"] != "hello" {
		t.Fatalf("completed op = %+v", op)
	}
	if _, ok := op["error"]; ok {
		t.Fatalf("completed op must not carry an error: %+v", op)
	}

	fid, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunError(ctx, fid, "boom"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(ctx, fid, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	fop := getOperation(t, ts, fid)
	if fop["done"] != true || fop["error"] != "boom" {
		t.Fatalf("failed op = %+v", fop)
	}
	if _, ok := fop["response"]; ok {
		t.Fatalf("failed op must not carry a response: %+v", fop)
	}
}

func TestGetRunNotFound(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/runs/run_missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
