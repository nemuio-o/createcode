package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestProjectNewCreatesAndRegisters(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body := `{"parent":` + quoteJSON(home) + `,"name":"proj","git":false}`
	resp, err := postIdem(t, ts.URL+"/api/v1/projects/new", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var out struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "proj")
	if out.Path != target || out.Name != "proj" {
		t.Fatalf("created = %+v, want %s", out, target)
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		t.Fatalf("project folder was not created: %v", err)
	}
	projects, err := s.st.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, project := range projects {
		if project.Path == target {
			found = true
		}
	}
	if !found {
		t.Fatalf("project %s was not registered: %+v", target, projects)
	}
}

func TestProjectNewRejectsBadInput(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) int {
		t.Helper()
		resp, err := postIdem(t, ts.URL+"/api/v1/projects/new", body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"parent":` + quoteJSON(home) + `,"name":"../x"}`); code != http.StatusBadRequest {
		t.Fatalf("bad name = %d, want 400", code)
	}
	outside := t.TempDir()
	if code := post(`{"parent":` + quoteJSON(outside) + `,"name":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("parent outside home = %d, want 400", code)
	}
	if err := os.Mkdir(filepath.Join(home, "dup"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code := post(`{"parent":` + quoteJSON(home) + `,"name":"dup"}`); code != http.StatusConflict {
		t.Fatalf("existing target = %d, want 409", code)
	}
}

func TestProjectNewRunsGitInit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body := `{"parent":` + quoteJSON(home) + `,"name":"repo","git":true}`
	resp, err := postIdem(t, ts.URL+"/api/v1/projects/new", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(home, "repo", ".git")); err != nil {
		t.Fatalf(".git was not created: %v", err)
	}
}

func TestProjectScanFindsDepthTwo(t *testing.T) {
	home := isolateHomeDir(t)
	writeServeFile(t, filepath.Join(home, "projA", "go.mod"), "module a\n")
	writeServeFile(t, filepath.Join(home, "nested", "projB", "package.json"), "{}\n")
	if err := os.MkdirAll(filepath.Join(home, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/projects/scan?root=" + urlQuery(home))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Items []scannedProject `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, item := range out.Items {
		names[item.Name] = true
	}
	if !names["projA"] || !names["projB"] {
		t.Fatalf("scan items = %+v, want projA and projB", out.Items)
	}
	if names["plain"] || names["nested"] {
		t.Fatalf("scan must only return folders with project markers: %+v", out.Items)
	}

	outside := t.TempDir()
	resp2, err := http.Get(ts.URL + "/api/v1/projects/scan?root=" + urlQuery(outside))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("outside root = %d, want 400", resp2.StatusCode)
	}
}
