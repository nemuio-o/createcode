package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestListJobsCursor(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	for _, p := range []string{"a", "b", "c"} {
		if _, err := s.ledger.EnqueueJob(ctx, "ses_1", p, "plan", ""); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/jobs?limit=2")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("page = %+v", page)
	}
	resp2, err := http.Get(ts.URL + "/api/v1/jobs?limit=2&cursor=" + page.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var page2 struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&page2); err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if len(page2.Items) != 1 || page2.NextCursor != "" {
		t.Fatalf("page2 = %+v", page2)
	}
}

func TestListRunsExcludesJobs(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	if _, _, err := s.ledger.Begin(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.EnqueueJob(ctx, "ses_1", "p", "plan", ""); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/runs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("runs items = %d, want 1 (agent run only)", len(page.Items))
	}
}
