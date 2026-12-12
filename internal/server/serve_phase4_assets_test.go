package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTemplatesHonorCwd(t *testing.T) {
	t.Setenv("CREATECODE_TEMPLATES", t.TempDir())
	root := t.TempDir()
	dir := filepath.Join(root, ".createcode", "templates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "review.md"), []byte("# Review"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/templates?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out struct {
		Items []string `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0] != "review" {
		t.Fatalf("items = %v, want [review] from the cwd", out.Items)
	}
}

func TestWorkflowsHonorCwd(t *testing.T) {
	root := t.TempDir()
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	create, err := postIdem(t, ts.URL+"/api/v1/workflows?cwd="+url.QueryEscape(root), `{"name":"demo","steps":["echo hi"]}`)
	if err != nil {
		t.Fatal(err)
	}
	create.Body.Close()
	if create.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", create.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(root, ".createcode", "workflows", "demo.json")); err != nil {
		t.Fatalf("workflow not written under cwd: %v", err)
	}

	resp, err := http.Get(ts.URL + "/api/v1/workflows?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Items []string `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0] != "demo" {
		t.Fatalf("items = %v, want [demo] from the cwd", out.Items)
	}

	one, err := http.Get(ts.URL + "/api/v1/workflows/demo?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer one.Body.Close()
	if one.StatusCode != http.StatusOK {
		t.Fatalf("read status = %d, want 200", one.StatusCode)
	}
}
