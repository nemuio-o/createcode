package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestToolsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/tools?cwd=" + t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools = %d, want 200", resp.StatusCode)
	}
	var page struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) == 0 {
		t.Fatalf("items = %+v, err = %v", page.Items, err)
	}
	found := false
	planWrite := false
	for _, it := range page.Items {
		if it.Name == "bash" {
			found = true
		}
		if it.Name == "plan_write" {
			planWrite = true
		}
	}
	if !found {
		t.Fatalf("bash tool missing: %+v", page.Items)
	}
	if !planWrite {
		t.Fatalf("plan_write missing: %+v", page.Items)
	}
}
