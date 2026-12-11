package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGitHubBranchEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.gh = func(_ context.Context, _ string, name string, _ ...string) ([]byte, error) {
		if name != "git" {
			t.Fatalf("expected git, got %q", name)
		}
		return []byte("main\n"), nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/github/branch")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out["branch"] != "main" {
		t.Fatalf("branch = %+v, err = %v", out, err)
	}
}
