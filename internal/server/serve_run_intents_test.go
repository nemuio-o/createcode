package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunIntentsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, _, err := s.ledger.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Intent(ctx, id, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Intent(ctx, id, "ses_1", "bash"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/runs/" + id + "/intents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 2 {
		t.Fatalf("intents = %+v, err = %v", page.Items, err)
	}
}
