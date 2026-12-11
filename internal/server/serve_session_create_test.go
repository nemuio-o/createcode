package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSessionCreateEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/sessions", `{"title":"hello"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.ID == "" {
		t.Fatalf("created = %+v, err = %v", out, err)
	}
	resp.Body.Close()

	// It appears in the list.
	resp, err = http.Get(ts.URL + "/api/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 {
		t.Fatalf("list = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
}
