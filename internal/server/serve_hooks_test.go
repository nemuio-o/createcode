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

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestHooksAndMCPEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	cc := filepath.Join(dir, ".createcode")
	if err := os.MkdirAll(cc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cc, "hooks.json"), []byte(`{"pre_tool":["gofmt -w ."]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cc, "mcp.json"), []byte(`{"servers":{"srv":{"command":"node","args":["s.js"],"env":{"TOKEN":"supersecret-value"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/hooks?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var hk struct {
		PreTool []string `json:"pre_tool"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&hk); err != nil || len(hk.PreTool) != 1 {
		t.Fatalf("hooks = %+v, err = %v", hk, err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(readAll(t, resp))
	resp.Body.Close()
	str := string(raw)
	if !strings.Contains(str, "envKeys") || !strings.Contains(str, "TOKEN") {
		t.Fatalf("mcp = %s", str)
	}
	if strings.Contains(str, "supersecret-value") {
		t.Fatalf("mcp leaked an env value: %s", str)
	}
}

func TestHooksEndpointIncludesTrustedClaudeEntries(t *testing.T) {
	isolateHomeDir(t)
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	t.Setenv("CREATECODE_SKILL_ROOTS", "")
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()

	writeServePluginFile(t, filepath.Join(pluginsRoot, "good", ".claude-plugin", "plugin.json"), `{"name":"good"}`)
	writeServePluginFile(t, filepath.Join(pluginsRoot, "good", "hooks", "hooks.json"),
		`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo good"}]}],"PostToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"echo post"}]}],"Stop":[{"hooks":[{"type":"command","command":"echo stop"}]}]}}`)
	writeServePluginFile(t, filepath.Join(pluginsRoot, "bad", ".claude-plugin", "plugin.json"), `{"name":"bad"}`)
	writeServePluginFile(t, filepath.Join(pluginsRoot, "bad", "hooks", "hooks.json"),
		`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"echo bad"}]}]}}`)
	if err := plugin.SetTrusted(dir, "good", true); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/hooks?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hooks status = %d", resp.StatusCode)
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"pre_tool", "post_tool", "pre_tool_hooks", "post_tool_hooks", "events", "warnings"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("missing %q in %v", key, raw)
		}
	}

	var pre []struct {
		Matcher string `json:"matcher"`
		Command string `json:"command"`
		Plugin  string `json:"plugin"`
	}
	if err := json.Unmarshal(raw["pre_tool_hooks"], &pre); err != nil {
		t.Fatal(err)
	}
	if len(pre) != 1 || pre[0].Plugin != "good" || pre[0].Matcher != "Bash" || pre[0].Command != "echo good" {
		t.Fatalf("pre_tool_hooks = %+v", pre)
	}
	if strings.Contains(string(raw["pre_tool_hooks"]), "bad") {
		t.Fatalf("untrusted hook leaked: %s", raw["pre_tool_hooks"])
	}

	var events []string
	if err := json.Unmarshal(raw["events"], &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0] != "Stop" {
		t.Fatalf("events = %v", events)
	}
	var warnings []string
	if err := json.Unmarshal(raw["warnings"], &warnings); err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 || !strings.Contains(strings.Join(warnings, "\n"), "Stop") {
		t.Fatalf("warnings = %v", warnings)
	}
}
