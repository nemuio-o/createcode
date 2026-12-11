package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/mcp"
)

func initMCPRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "mcp.json"),
		[]byte(`{"servers":{"s":{"command":"echo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMCPCmdLifecycle(t *testing.T) {
	isolateHomeDir(t)
	dir := initMCPRepo(t)
	out := captureStdout(t, func() {
		if err := mcpCmd([]string{"list", "--cwd", dir}); err != nil {
			t.Fatalf("mcp list: %v", err)
		}
	})
	if !strings.Contains(out, "s [untrusted]") {
		t.Fatalf("list = %q, want s [untrusted]", out)
	}

	tr := captureStdout(t, func() {
		if err := mcpCmd([]string{"trust", "s", "--cwd=" + dir}); err != nil {
			t.Fatalf("mcp trust: %v", err)
		}
	})
	if !strings.Contains(tr, "s: trust") {
		t.Fatalf("trust output = %q", tr)
	}
	if err := mcpCmd([]string{"disable", "s", "--cwd", dir}); err != nil {
		t.Fatalf("mcp disable: %v", err)
	}
	out = captureStdout(t, func() {
		if err := mcpCmd([]string{"list", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("mcp list --json: %v", err)
		}
	})
	for _, want := range []string{`"Name": "s"`, `"Enabled": false`, `"Trusted": true`} {
		if !strings.Contains(out, want) {
			t.Fatalf("json = %q, want substring %q", out, want)
		}
	}
}

func TestMCPCmdExternalSource(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"),
		[]byte(`{"mcpServers":{"ext":{"command":"node"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mcpCmd([]string{"trust", "ext", "--cwd", dir}); err != nil {
		t.Fatalf("mcp trust ext: %v", err)
	}
	if !mcp.LoadTrust(dir).Has("claude-project", "ext") {
		t.Fatal("trust must be recorded under the definition's own source")
	}
	out := captureStdout(t, func() {
		if err := mcpCmd([]string{"list", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("mcp list: %v", err)
		}
	})
	for _, want := range []string{`"Name": "ext"`, `"Source": "claude-project"`, `"Trusted": true`} {
		if !strings.Contains(out, want) {
			t.Fatalf("json = %q, want substring %q", out, want)
		}
	}
	if err := mcpCmd([]string{"untrust", "ext", "--cwd", dir}); err != nil {
		t.Fatalf("mcp untrust ext: %v", err)
	}
	if mcp.LoadTrust(dir).Has("claude-project", "ext") {
		t.Fatal("untrust must drop the external entry")
	}
}

func TestMCPListJSONDoesNotExpandSecrets(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	t.Setenv("MCP_CLI_SECRET", "super-secret-value")
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"servers":{"s":{"command":"run","args":["--token","${MCP_CLI_SECRET}"],"env":{"T":"${MCP_CLI_SECRET}"},"url":"https://example.test/${MCP_CLI_SECRET}","headers":{"Authorization":"Bearer ${MCP_CLI_SECRET}"}}}}`
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "mcp.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := mcpCmd([]string{"list", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("mcp list --json: %v", err)
		}
	})
	if strings.Contains(out, "super-secret-value") {
		t.Fatalf("json leaked the expanded secret: %s", out)
	}
	if !strings.Contains(out, "${MCP_CLI_SECRET}") {
		t.Fatalf("json should keep the raw definition: %s", out)
	}
}

func TestMCPAddRemoveCmd(t *testing.T) {
	home := isolateHomeDir(t)
	dir := t.TempDir()

	out := captureStdout(t, func() {
		err := mcpCmd([]string{"add", "local", "--command", "node", "--arg", "s.js", "--env", "TOKEN=abc", "--cwd", dir, "--json"})
		if err != nil {
			t.Fatalf("mcp add local: %v", err)
		}
	})
	var added mcp.Mutation
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatalf("add json = %q: %v", out, err)
	}
	if added.Name != "local" || added.Scope != mcp.ScopeProject || added.Server.Command != "node" || added.Server.Env["TOKEN"] != "abc" {
		t.Fatalf("add result = %+v", added)
	}
	if added.Path != filepath.Join(dir, ".createcode", "mcp.json") {
		t.Fatalf("add path = %s", added.Path)
	}

	out = captureStdout(t, func() {
		if err := mcpCmd([]string{"list", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("mcp list: %v", err)
		}
	})
	if !strings.Contains(out, `"Name": "local"`) {
		t.Fatalf("list after add = %q", out)
	}

	if err := mcpCmd([]string{"add", "local", "--command", "other", "--cwd", dir}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate add err = %v", err)
	}
	if err := mcpCmd([]string{"add", "local", "--url", "https://example.test/mcp", "--force", "--cwd", dir}); err != nil {
		t.Fatalf("force add: %v", err)
	}
	entry, ok := mcp.Resolve(dir).Config.Lookup("local")
	if !ok || entry.Transport() != "http" || entry.Config.Command != "" {
		t.Fatalf("forced remote = %+v, ok=%v", entry, ok)
	}

	out = captureStdout(t, func() {
		if err := mcpCmd([]string{"remove", "local", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("mcp remove: %v", err)
		}
	})
	var removed mcp.RemoveResult
	if err := json.Unmarshal([]byte(out), &removed); err != nil {
		t.Fatalf("remove json = %q: %v", out, err)
	}
	if !removed.Removed || removed.Name != "local" {
		t.Fatalf("remove result = %+v", removed)
	}
	if _, ok := mcp.Resolve(dir).Config.Lookup("local"); ok {
		t.Fatal("removed server still resolves")
	}
	if err := mcpCmd([]string{"remove", "local", "--cwd", dir}); err == nil {
		t.Fatal("removing an unknown server must fail")
	}

	if err := os.Remove(filepath.Join(dir, ".createcode", "mcp.json")); err != nil {
		t.Fatal(err)
	}
	if err := mcpCmd([]string{"add", "user-level", "--command", "node", "--scope", "user", "--cwd", dir}); err != nil {
		t.Fatalf("user-scope add: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".createcode", "mcp.json")); err != nil {
		t.Fatalf("user-scope file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".createcode", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("user-scope add wrote the project config: %v", err)
	}
	if err := mcpCmd([]string{"remove", "user-level", "--scope", "user", "--cwd", dir}); err != nil {
		t.Fatalf("user-scope remove: %v", err)
	}
}

func TestMCPAddRemoveArgErrors(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	cases := [][]string{
		{"add", "--command", "node", "--cwd", dir},
		{"add", "x", "--cwd", dir},
		{"add", "x", "--command", "node", "--url", "https://example.test", "--cwd", dir},
		{"add", "x", "--command", "node", "--env", "NOVALUE", "--cwd", dir},
		{"add", "x", "--command", "--cwd", dir},
		{"add", "x", "--command", "node", "--scope", "global", "--cwd", dir},
		{"add", "x", "--command", "node", "--bogus", "--cwd", dir},
		{"remove", "--cwd", dir},
		{"remove", "x", "--bogus", "--cwd", dir},
		{"remove", "x", "--scope", "global", "--cwd", dir},
	}
	for _, args := range cases {
		if err := mcpCmd(args); err == nil {
			t.Fatalf("mcpCmd(%v): err = nil, want error", args)
		}
	}
}

func TestMCPCmdErrors(t *testing.T) {
	isolateHomeDir(t)
	dir := initMCPRepo(t)
	if err := mcpCmd(nil); err == nil {
		t.Fatalf("mcpCmd(nil): err = nil, want usage")
	}
	if err := mcpCmd([]string{"bogus"}); err == nil {
		t.Fatalf("unknown subcommand: err = nil, want usage")
	}
	if err := mcpCmd([]string{"trust"}); err == nil {
		t.Fatalf("trust without name: err = nil, want usage")
	}
	if err := mcpCmd([]string{"trust", "missing", "--cwd", dir}); err == nil {
		t.Fatalf("trust unknown server: err = nil, want error")
	}
	if err := mcpCmd([]string{"list", "--bogus"}); err == nil {
		t.Fatalf("unknown flag: err = nil, want usage")
	}
}

func TestMCPAuthCmdManualCode(t *testing.T) {
	home := isolateHomeDir(t)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(home, "config"))
	var srv *httptest.Server
	var verifier string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, srv.URL, srv.URL)
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"code_challenge_methods_supported":["S256"]}`,
			srv.URL, srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/register")
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"client_id":"cli-client"}`)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		verifier = r.PostForm.Get("code_verifier")
		if r.PostForm.Get("code") != "code-1" || verifier == "" || r.PostForm.Get("client_id") != "cli-client" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"access_token":"cli-access","refresh_token":"cli-refresh","token_type":"Bearer","expires_in":3600}`)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"servers":{"s":{"type":"http","url":%q}}}`, srv.URL)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "mcp.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() {
		if err := mcpCmd([]string{"auth", "s", "--code", "code-1", "--no-browser", "--cwd", dir}); err != nil {
			t.Fatalf("mcp auth: %v", err)
		}
	})
	if !strings.Contains(out, "Open this URL") || !strings.Contains(out, "authenticated s") {
		t.Fatalf("auth output = %q", out)
	}
	if verifier == "" {
		t.Fatal("token request did not carry a PKCE verifier")
	}
	tokens, err := mcp.LoadTokens("s")
	if err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken != "cli-access" || tokens.ClientID != "cli-client" {
		t.Fatalf("saved tokens = %+v", tokens)
	}
}
