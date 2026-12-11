package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLogsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, _, err := s.ledger.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Intent(ctx, id, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/logs?session=ses_1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Runs    []map[string]any `json:"runs"`
		Intents []map[string]any `json:"intents"`
		Jobs    []map[string]any `json:"jobs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Runs) != 1 || len(out.Intents) != 1 {
		t.Fatalf("logs = runs %d intents %d", len(out.Runs), len(out.Intents))
	}
}

func TestLogsEndpointSince(t *testing.T) {
	isolateLogs(t)
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, _, err := s.ledger.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB().ExecContext(ctx, `UPDATE run SET time_created=? WHERE id=?`,
		time.Now().Add(-2*time.Hour).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleLogs(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs?since=1h", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Runs   []map[string]any `json:"runs"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Runs) != 0 || len(out.Events) != 0 {
		t.Fatalf("since=1h kept old rows: runs=%d events=%d", len(out.Runs), len(out.Events))
	}
}

func TestLogsEndpointInvalidSince(t *testing.T) {
	isolateLogs(t)
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handleLogs(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs?since=bogus", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
