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

func TestMemoryAndPluginsEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	cc := filepath.Join(dir, ".createcode")
	if err := os.MkdirAll(cc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cc, "memory.md"), []byte("remember this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cc, "plugins.json"), []byte(`{"tools":[{"name":"lint","description":"run lint","command":"make","args":["lint"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/memory?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var mem map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&mem); err != nil || mem["text"] != "remember this\n" {
		t.Fatalf("memory = %+v, err = %v", mem, err)
	}
	resp.Body.Close()

	// Append a note.
	resp, err = http.Post(ts.URL+"/api/v1/memory?cwd="+dir, "application/json", strings.NewReader(`{"text":"and this"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("append = %d, want 204", resp.StatusCode)
	}
	resp, err = http.Get(ts.URL + "/api/v1/memory?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(resp.Body).Decode(&mem); err != nil || !strings.Contains(mem["text"], "and this") {
		t.Fatalf("memory after append = %+v, err = %v", mem, err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/api/v1/plugins?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 || page.Items[0]["name"] != "lint" {
		t.Fatalf("plugins = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
}
