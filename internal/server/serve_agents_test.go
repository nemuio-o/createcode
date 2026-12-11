package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestAgentsAndProjectsEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	if _, err := s.st.CreateAgent(ctx, "bot", "m", "", "build", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertProject(ctx, "/tmp/proj", "proj"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(path string) []map[string]any {
		resp, err := http.Get(ts.URL + path)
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
		return page.Items
	}

	if items := get("/api/v1/agents"); len(items) != 1 || items[0]["name"] != "bot" {
		t.Fatalf("agents = %+v", items)
	}
	if items := get("/api/v1/projects"); len(items) != 1 || items[0]["path"] != "/tmp/proj" {
		t.Fatalf("projects = %+v", items)
	}
}

func TestProjectWriteEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/projects", `{"path":"/tmp/other","name":"other"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}
	// Missing path is 400.
	resp, err = http.Post(ts.URL+"/api/v1/projects", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no path = %d, want 400", resp.StatusCode)
	}
	// Favorite.
	resp, err = http.Post(ts.URL+"/api/v1/projects/favorite", "application/json", strings.NewReader(`{"path":"/tmp/other","favorite":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("favorite = %d, want 204", resp.StatusCode)
	}
	items, err := s.st.ListProjects(context.Background())
	if err != nil || len(items) != 1 || !items[0].Favorite {
		t.Fatalf("projects = %+v, err = %v", items, err)
	}

	// Delete.
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/projects?path=/tmp/other", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	items, _ = s.st.ListProjects(context.Background())
	if len(items) != 0 {
		t.Fatalf("projects after delete = %+v", items)
	}
}

func writeAgentsTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type agentListPage struct {
	Items       []map[string]any `json:"items"`
	FileItems   []map[string]any `json:"fileItems"`
	PluginItems []map[string]any `json:"pluginItems"`
}

func getAgentList(t *testing.T, base, root string) agentListPage {
	t.Helper()
	resp, err := http.Get(base + "/api/v1/agents?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("agents status = %d", resp.StatusCode)
	}
	var page agentListPage
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if page.FileItems == nil || page.PluginItems == nil {
		t.Fatalf("fileItems/pluginItems must be arrays, got %+v", page)
	}
	return page
}

func TestAgentsEndpointFileAndPluginItems(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	writeAgentsTestFile(t, filepath.Join(root, ".createcode", "agents", "x.md"),
		"---\nmodel: file-model\nmode: plan\ndescription: x agent\n---\nx body")

	userRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", userRoot)
	pluginDir := filepath.Join(userRoot, "plug")
	writeAgentsTestFile(t, filepath.Join(pluginDir, ".claude-plugin", "plugin.json"), `{"name":"plug"}`)
	writeAgentsTestFile(t, filepath.Join(pluginDir, "agents", "reviewer.md"),
		"---\nmodel: plugin-model\nmode: plan\n---\nplugin body")
	if err := plugin.SetTrusted(root, "plug", true); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	page := getAgentList(t, ts.URL, root)
	if len(page.FileItems) != 1 || page.FileItems[0]["name"] != "x" || page.FileItems[0]["model"] != "file-model" ||
		page.FileItems[0]["mode"] != "plan" || page.FileItems[0]["description"] != "x agent" {
		t.Fatalf("fileItems = %+v", page.FileItems)
	}
	if len(page.PluginItems) != 1 || page.PluginItems[0]["name"] != "plug:reviewer" ||
		page.PluginItems[0]["model"] != "plugin-model" || page.PluginItems[0]["mode"] != "plan" ||
		page.PluginItems[0]["plugin"] != "plug" {
		t.Fatalf("pluginItems = %+v", page.PluginItems)
	}

	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		return "ses_1", "ok", nil
	}
	body, _ := json.Marshal(map[string]string{"prompt": "hi", "cwd": root, "agentName": "plug:reviewer"})
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		t.Fatalf("plugin agent name was treated as missing: %d %+v", resp.StatusCode, out)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt status = %d, want 200", resp.StatusCode)
	}
}

func TestAgentsEndpointEmptyItemsAreArrays(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Setenv("CREATECODE_PLUGIN_ROOTS", t.TempDir())
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	page := getAgentList(t, ts.URL, t.TempDir())
	if len(page.FileItems) != 0 || len(page.PluginItems) != 0 {
		t.Fatalf("page = %+v, want empty arrays", page)
	}
}
