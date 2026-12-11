package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreviewEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"),
		[]byte(`{"scripts":{"dev":"vite --port 4321"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/preview?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Detected bool   `json:"detected"`
		URL      string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Detected || !strings.Contains(out.URL, "4321") {
		t.Fatalf("preview = %+v, err = %v", out, err)
	}
}
