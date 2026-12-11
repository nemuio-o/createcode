package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReconcileEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	// A stale running run (lease far in the past) is reaped by reconcile.
	id, _, err := s.ledger.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Intent(ctx, id, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB().ExecContext(ctx, `UPDATE process_lease SET expires_at=0 WHERE run_id=?`, id); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/reconcile", "")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Runs    int `json:"runs"`
		Intents int `json:"intents"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Runs != 1 {
		t.Fatalf("reconcile = %+v, err = %v", out, err)
	}
	resp.Body.Close()
}
