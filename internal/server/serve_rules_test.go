package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRulesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, ".createcode", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "go.md"), []byte("globs: **/*.go\n\nAlways run gofmt.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/rules?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct {
			Body string `json:"Body"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 {
		t.Fatalf("rules = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
	if page.Items[0].Body == "" {
		t.Fatalf("rule body empty: %+v", page.Items[0])
	}
}
