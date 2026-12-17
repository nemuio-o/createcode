package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/mcp"
)

func isolateMCPManageEnv(t *testing.T) string {
	t.Helper()
	home := isolateHomeDir(t)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(home, ".createcode", "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(home, "secrets.json"))
	t.Setenv("CREATECODE_SECRETS_LOG", filepath.Join(home, "secrets.log"))
	t.Setenv("CREATECODE_KEY_AUDIT", filepath.Join(home, "keys.log"))
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	return home
}

func mcpManagePost(t *testing.T, s *server, root, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp?cwd="+url.QueryEscape(root), strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleMCP(rec, req)
	return rec
}

func mcpManageList(t *testing.T, s *server, root, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/mcp?cwd="+url.QueryEscape(root), nil)
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleMCP(rec, req)
	return rec
}

func mcpManageUpdate(t *testing.T, s *server, root, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/mcp?cwd="+url.QueryEscape(root), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleMCP(rec, req)
	return rec
}

func mcpManageDelete(t *testing.T, s *server, root, name, source, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	target := "/api/v1/mcp/" + url.PathEscape(name) + "?cwd=" + url.QueryEscape(root)
	if source != "" {
		target += "&source=" + url.QueryEscape(source)
	}
	req := httptest.NewRequest(http.MethodDelete, target, nil)
	req.SetPathValue("name", name)
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleMCPItem(rec, req)
	return rec
}

func mcpManageCheck(t *testing.T, s *server, root, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp/check?cwd="+url.QueryEscape(root), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleMCPCheck(rec, req)
	return rec
}

func mcpJSONID(raw json.RawMessage) string {
	return string(raw)
}

func fakeMCPHTTP(t *testing.T, onRequest func(*http.Request), tools string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onRequest != nil {
			onRequest(r)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05","capabilities":{}}}`, mcpJSONID(req.ID))
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":%s}}`, mcpJSONID(req.ID), tools)
		case "tools/call":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"pong"}]}}`, mcpJSONID(req.ID))
		default:
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{}}`, mcpJSONID(req.ID))
		}
	}))
}

func readMCPManageFile(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".createcode", "mcp.json"))
	if err != nil {
		t.Fatalf("read user mcp.json: %v", err)
	}
	return string(data)
}

func TestMCPAddURLSecretsListUpdateCheck(t *testing.T) {
	home := isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()

	var mu sync.Mutex
	var gotHeader string
	fake := fakeMCPHTTP(t, func(r *http.Request) {
		mu.Lock()
		gotHeader = r.Header.Get("Authorization")
		mu.Unlock()
	}, `[{"name":"echo","description":"Echo tool","inputSchema":{"type":"object"}}]`)
	defer fake.Close()

	const secret = "Bearer header-secret-value"
	body := fmt.Sprintf(`{"name":"remote one","url":%q,"headers":{"Authorization":%q}}`, fake.URL+"/mcp", secret)
	rec := mcpManagePost(t, s, root, body, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "header-secret-value") {
		t.Fatalf("create response leaked secret: %s", rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created["name"] != "remote one" || created["source"] != "createcode-user" || created["transport"] != "http" || created["trusted"] != true {
		t.Fatalf("created view = %v", created)
	}
	if created["disabledTools"] == nil {
		t.Fatalf("disabledTools missing: %v", created)
	}
	headerKeys, _ := created["headerKeys"].([]any)
	if len(headerKeys) != 1 || headerKeys[0] != "Authorization" {
		t.Fatalf("headerKeys = %v", created["headerKeys"])
	}
	raw := readMCPManageFile(t, home)
	if strings.Contains(raw, "header-secret-value") || strings.Contains(raw, `"headers"`) {
		t.Fatalf("mcp.json leaked or stored header values: %s", raw)
	}
	if !strings.Contains(raw, "secretHeaders") || !strings.Contains(raw, "Authorization") {
		t.Fatalf("mcp.json missing secret header name: %s", raw)
	}
	if got, err := config.GetSecret(mcp.SecretRef("remote one", "header", "Authorization")); err != nil || got != secret {
		t.Fatalf("stored secret = %q, %v", got, err)
	}

	list := mcpManageList(t, s, root, "read write admin", "127.0.0.1:12345")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), "header-secret-value") {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}
	if !strings.Contains(list.Body.String(), "Authorization") {
		t.Fatalf("list missing secret header key: %s", list.Body.String())
	}

	rec = mcpManageCheck(t, s, root, `{"name":"remote one"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
	}
	var checked mcpCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || checked.NeedsSignIn || len(checked.Tools) != 1 || !checked.Tools[0].Enabled {
		t.Fatalf("check result = %+v", checked)
	}
	if strings.Contains(rec.Body.String(), "header-secret-value") {
		t.Fatalf("check response leaked secret: %s", rec.Body.String())
	}
	mu.Lock()
	sent := gotHeader
	mu.Unlock()
	if sent != secret {
		t.Fatalf("loopback server header = %q, want %q", sent, secret)
	}

	rec = mcpManageUpdate(t, s, root, `{"name":"remote one","source":"createcode-user","disabledTools":["echo"]}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "header-secret-value") {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	var updated map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	disabled, _ := updated["disabledTools"].([]any)
	if len(disabled) != 1 || disabled[0] != "echo" {
		t.Fatalf("disabledTools = %v", updated["disabledTools"])
	}

	rec = mcpManageCheck(t, s, root, `{"name":"remote one"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("second check = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || len(checked.Tools) != 1 || checked.Tools[0].Enabled {
		t.Fatalf("disabled tool check = %+v", checked)
	}
}

func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("CC_MCP_HELPER") != "1" {
		return
	}
	if dump := os.Getenv("CC_MCP_DUMP"); dump != "" {
		_ = os.WriteFile(dump, []byte(os.Getenv("CC_MCP_SECRET")), 0o600)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 1<<20)
	out := bufio.NewWriter(os.Stdout)
	for in.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		switch req.Method {
		case "initialize":
			fmt.Fprintf(out, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05","capabilities":{}}}`+"\n", mcpJSONID(req.ID))
		case "tools/list":
			fmt.Fprintf(out, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","description":"Echo tool","inputSchema":{"type":"object"}}]}}`+"\n", mcpJSONID(req.ID))
		case "tools/call":
			fmt.Fprintf(out, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"pong"}]}}`+"\n", mcpJSONID(req.ID))
		default:
			fmt.Fprintf(out, `{"jsonrpc":"2.0","id":%s,"result":{}}`+"\n", mcpJSONID(req.ID))
		}
		_ = out.Flush()
	}
	os.Exit(0)
}

func TestMCPAddCommandSecretReachesChild(t *testing.T) {
	home := isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(t.TempDir(), "child-secret.txt")
	const secret = "stdio-env-secret-value"
	body, err := json.Marshal(map[string]any{
		"name":    "stdio one",
		"command": exe,
		"args":    []string{"-test.run=TestMCPHelperProcess"},
		"env": map[string]string{
			"CC_MCP_HELPER": "1",
			"CC_MCP_DUMP":   dump,
			"CC_MCP_SECRET": secret,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := mcpManagePost(t, s, root, string(body), "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), dump) {
		t.Fatalf("create response leaked a secret value: %s", rec.Body.String())
	}
	raw := readMCPManageFile(t, home)
	if strings.Contains(raw, secret) || strings.Contains(raw, dump) {
		t.Fatalf("mcp.json leaked a secret value: %s", raw)
	}
	if !strings.Contains(raw, "secretEnv") || strings.Contains(raw, `"env"`) {
		t.Fatalf("mcp.json must store only secret env names: %s", raw)
	}
	rec = mcpManageCheck(t, s, root, `{"name":"stdio one"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("check response leaked a secret value: %s", rec.Body.String())
	}
	var checked mcpCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || len(checked.Tools) != 1 || checked.Tools[0].Name != "echo" {
		t.Fatalf("check = %+v", checked)
	}
	got, err := os.ReadFile(dump)
	if err != nil {
		t.Fatalf("child did not dump env: %v", err)
	}
	if string(got) != secret {
		t.Fatalf("child env secret = %q, want %q", string(got), secret)
	}
	entry, ok := mcp.Resolve(root).Config.Lookup("stdio one")
	if !ok || entry.Config.Env["CC_MCP_SECRET"] != secret {
		t.Fatalf("resolved env secret = %+v", entry.Config.Env)
	}
}

func TestMCPAddValidationAndAccess(t *testing.T) {
	home := isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()

	tooManyArgs := make([]string, maxMCPArgs+1)
	for i := range tooManyArgs {
		tooManyArgs[i] = "a"
	}
	tooManyArgsBody, _ := json.Marshal(map[string]any{"name": "x", "command": "echo", "args": tooManyArgs})
	tooManyEnv := map[string]string{}
	for i := 0; i < maxMCPEnv+1; i++ {
		tooManyEnv[fmt.Sprintf("K%d", i)] = "v"
	}
	tooManyEnvBody, _ := json.Marshal(map[string]any{"name": "x", "command": "echo", "env": tooManyEnv})
	tooManyHeaders := map[string]string{}
	for i := 0; i < maxMCPHeaders+1; i++ {
		tooManyHeaders[fmt.Sprintf("X-H%d", i)] = "v"
	}
	tooManyHeadersBody, _ := json.Marshal(map[string]any{"name": "x", "url": "https://example.test/mcp", "headers": tooManyHeaders})

	cases := []struct {
		name string
		body string
	}{
		{"bad json", `{"name":`},
		{"unknown field", `{"name":"a","command":"echo","extra":1}`},
		{"two objects", `{"name":"a","command":"echo"} {"name":"b","command":"echo"}`},
		{"empty name", `{"name":"   ","command":"echo"}`},
		{"bad name", `{"name":"bad/name","command":"echo"}`},
		{"long name", `{"name":"` + strings.Repeat("a", 65) + `","command":"echo"}`},
		{"both", `{"name":"x","url":"https://example.test/mcp","command":"echo"}`},
		{"neither", `{"name":"x"}`},
		{"ftp", `{"name":"x","url":"ftp://example.test/mcp"}`},
		{"no host", `{"name":"x","url":"https:///mcp"}`},
		{"credentials", `{"name":"x","url":"https://u:p@example.test/mcp"}`},
		{"fragment", `{"name":"x","url":"https://example.test/mcp#f"}`},
		{"plain remote", `{"name":"x","url":"http://example.com/mcp"}`},
		{"args with url", `{"name":"x","url":"https://example.test/mcp","args":["a"]}`},
		{"env with url", `{"name":"x","url":"https://example.test/mcp","env":{"A":"b"}}`},
		{"headers with command", `{"name":"x","command":"echo","headers":{"A":"b"}}`},
		{"empty header value", `{"name":"x","url":"https://example.test/mcp","headers":{"A":""}}`},
		{"empty env value", `{"name":"x","command":"echo","env":{"A":"  "}}`},
		{"bad env name", `{"name":"x","command":"echo","env":{"A=B":"v"}}`},
		{"reserved host", `{"name":"x","url":"https://example.test/mcp","headers":{"Host":"v"}}`},
		{"reserved length", `{"name":"x","url":"https://example.test/mcp","headers":{"content-length":"1"}}`},
		{"reserved transfer", `{"name":"x","url":"https://example.test/mcp","headers":{"Transfer-Encoding":"chunked"}}`},
		{"reserved connection", `{"name":"x","url":"https://example.test/mcp","headers":{"Connection":"keep-alive"}}`},
		{"bad header name", `{"name":"x","url":"https://example.test/mcp","headers":{"Bad Header":"v"}}`},
		{"control in command", `{"name":"x","command":"echo\u0001"}`},
		{"control in args", `{"name":"x","command":"echo","args":["a\u0001b"]}`},
		{"control in env value", `{"name":"x","command":"echo","env":{"A":"a\u0001b"}}`},
		{"control in header value", `{"name":"x","url":"https://example.test/mcp","headers":{"A":"a\u0001b"}}`},
		{"too many args", string(tooManyArgsBody)},
		{"too many env", string(tooManyEnvBody)},
		{"too many headers", string(tooManyHeadersBody)},
		{"oversized body", `{"name":"x","command":"echo","args":["` + strings.Repeat("a", 70<<10) + `"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := mcpManagePost(t, s, root, tc.body, "read write admin", "127.0.0.1:12345")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
		})
	}
	if _, err := os.Stat(filepath.Join(home, ".createcode", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("refused adds must not create mcp.json: %v", err)
	}

	rec := mcpManagePost(t, s, root, `{"name":"x","command":"echo"}`, "read write", "127.0.0.1:12345")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin create = %d, want 403", rec.Code)
	}
	rec = mcpManagePost(t, s, root, `{"name":"x","command":"echo","env":{"TOKEN":"v"}}`, "read write admin", "192.0.2.5:12345")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "secure connection") {
		t.Fatalf("insecure transport = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPAddDuplicateAcrossSources(t *testing.T) {
	home := isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"dup":{"command":"echo"}}}`)

	rec := mcpManagePost(t, s, root, `{"name":"dup","url":"https://example.test/mcp"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate across sources = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".createcode", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("duplicate add wrote user mcp.json: %v", err)
	}
	rec = mcpManagePost(t, s, root, `{"name":"fresh","command":"echo","env":{"TOKEN":"fresh-secret"}}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("fresh create = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManagePost(t, s, root, `{"name":"fresh","command":"echo"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate same name = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPRemoveCleansAndRefusesForeignSources(t *testing.T) {
	home := isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()

	rec := mcpManagePost(t, s, root, `{"name":"cleanup","command":"echo","env":{"TOKEN":"cleanup-secret"}}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if err := mcp.SaveTokens("cleanup", &mcp.OAuthTokens{AccessToken: "access-token", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := mcp.SavePendingAuth(&mcp.PendingAuth{ServerName: "cleanup", State: "state", CodeVerifier: "verifier", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := mcp.SaveClientRegistration("cleanup", &mcp.ClientRegistration{ClientID: "client-1"}); err != nil {
		t.Fatal(err)
	}
	if !mcp.LoadTrust(root).Has("createcode-user", "cleanup") {
		t.Fatal("added server was not trusted")
	}
	if value, _ := config.GetSecret(mcp.SecretRef("cleanup", "env", "TOKEN")); value != "cleanup-secret" {
		t.Fatalf("secret not stored: %q", value)
	}

	rec = mcpManageDelete(t, s, root, "cleanup", "createcode-user", "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	var removed map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &removed); err != nil {
		t.Fatal(err)
	}
	if removed["name"] != "cleanup" || removed["removed"] != true {
		t.Fatalf("delete body = %v", removed)
	}
	if _, ok := mcp.Resolve(root).Config.Lookup("cleanup"); ok {
		t.Fatal("definition still resolves")
	}
	if mcp.LoadTrust(root).Has("createcode-user", "cleanup") {
		t.Fatal("trust entry still present")
	}
	if value, _ := config.GetSecret(mcp.SecretRef("cleanup", "env", "TOKEN")); value != "" {
		t.Fatalf("secret still stored: %q", value)
	}
	if _, err := mcp.LoadTokens("cleanup"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tokens still present: %v", err)
	}
	if _, err := mcp.LoadPendingAuth("cleanup"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending auth still present: %v", err)
	}
	if _, err := mcp.LoadClientRegistration("cleanup"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("client registration still present: %v", err)
	}
	if raw := readMCPManageFile(t, home); strings.Contains(raw, "cleanup") || strings.Contains(raw, "cleanup-secret") {
		t.Fatalf("mcp.json still has removed server: %s", raw)
	}

	writeServeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"claude-srv":{"command":"echo"}}}`)
	rec = mcpManageDelete(t, s, root, "claude-srv", "claude-user", "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "defined elsewhere") || !strings.Contains(rec.Body.String(), "claude-user") {
		t.Fatalf("foreign delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := mcp.Resolve(root).Config.Lookup("claude-srv"); !ok {
		t.Fatal("foreign server must remain")
	}
	rec = mcpManageDelete(t, s, root, "missing", "", "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown delete = %d %s", rec.Code, rec.Body.String())
	}

	writeServeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"proj":{"command":"echo"}}}`)
	rec = mcpManageDelete(t, s, root, "proj", "createcode", "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("project delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := mcp.Resolve(root).Config.Lookup("proj"); ok {
		t.Fatal("project definition still resolves")
	}
}

func TestMCPCheckStatesAndRedaction(t *testing.T) {
	isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()

	// Successful server with a long description and a secret header.
	const headerSecret = "check-header-secret"
	var mu sync.Mutex
	var sawHeader string
	okServer := fakeMCPHTTP(t, func(r *http.Request) {
		mu.Lock()
		sawHeader = r.Header.Get("X-Api-Key")
		mu.Unlock()
	}, `[{"name":"echo","description":"`+strings.Repeat("d", 400)+`","inputSchema":{"type":"object"}}]`)
	defer okServer.Close()
	body := fmt.Sprintf(`{"name":"ok","url":%q,"headers":{"X-Api-Key":%q}}`, okServer.URL+"/mcp", headerSecret)
	if rec := mcpManagePost(t, s, root, body, "read write admin", "127.0.0.1:12345"); rec.Code != http.StatusCreated {
		t.Fatalf("create ok = %d %s", rec.Code, rec.Body.String())
	}
	rec := mcpManageCheck(t, s, root, `{"name":"ok"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("check ok = %d %s", rec.Code, rec.Body.String())
	}
	var checked mcpCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || checked.NeedsSignIn || len(checked.Tools) != 1 || checked.Tools[0].Name != "echo" || !checked.Tools[0].Enabled {
		t.Fatalf("ok check = %+v", checked)
	}
	if len([]rune(checked.Tools[0].Description)) != 300 {
		t.Fatalf("description length = %d, want 300", len([]rune(checked.Tools[0].Description)))
	}
	mu.Lock()
	if sawHeader != headerSecret {
		t.Fatalf("loopback header = %q", sawHeader)
	}
	mu.Unlock()

	// 401 needs sign-in.
	unauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer unauth.Close()
	if rec := mcpManagePost(t, s, root, fmt.Sprintf(`{"name":"unauth","url":%q}`, unauth.URL), "read write admin", "127.0.0.1:12345"); rec.Code != http.StatusCreated {
		t.Fatalf("create unauth = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManageCheck(t, s, root, `{"name":"unauth"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tools":[]`) {
		t.Fatalf("401 check = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.OK || !checked.NeedsSignIn || checked.Message == "" {
		t.Fatalf("401 result = %+v", checked)
	}

	// Unreachable server.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	if rec := mcpManagePost(t, s, root, fmt.Sprintf(`{"name":"down","url":"http://%s/mcp"}`, addr), "read write admin", "127.0.0.1:12345"); rec.Code != http.StatusCreated {
		t.Fatalf("create down = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManageCheck(t, s, root, `{"name":"down"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("unreachable check = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.OK || checked.NeedsSignIn || checked.Message == "" {
		t.Fatalf("unreachable result = %+v", checked)
	}

	// Missing command.
	const missingCommand = "definitely-not-a-real-mcp-command-xyz"
	if rec := mcpManagePost(t, s, root, fmt.Sprintf(`{"name":"missing-cmd","command":%q}`, missingCommand), "read write admin", "127.0.0.1:12345"); rec.Code != http.StatusCreated {
		t.Fatalf("create missing cmd = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManageCheck(t, s, root, `{"name":"missing-cmd"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tools":[]`) {
		t.Fatalf("missing command check = %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.OK || checked.NeedsSignIn || checked.Message != "command not found: "+missingCommand {
		t.Fatalf("missing command result = %+v", checked)
	}

	// Error message redacts saved header values.
	const leakSecret = "super-secret-key-value"
	leakServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "server echoed "+leakSecret, http.StatusInternalServerError)
	}))
	defer leakServer.Close()
	body = fmt.Sprintf(`{"name":"leaky","url":%q,"headers":{"X-Api-Key":%q}}`, leakServer.URL+"/mcp", leakSecret)
	rec = mcpManagePost(t, s, root, body, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), leakSecret) {
		t.Fatalf("create leaky = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManageCheck(t, s, root, `{"name":"leaky"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), leakSecret) {
		t.Fatalf("leaky check leaked secret: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.OK || checked.Message == "" {
		t.Fatalf("leaky result = %+v", checked)
	}

	// Untrusted or disabled servers return 409.
	writeServeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"untrusted":{"type":"http","url":"https://example.test/mcp"}}}`)
	rec = mcpManageCheck(t, s, root, `{"name":"untrusted"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("untrusted check = %d %s", rec.Code, rec.Body.String())
	}
	if rec := mcpManageUpdate(t, s, root, `{"name":"ok","source":"createcode-user","enabled":false}`, "read write admin", "127.0.0.1:12345"); rec.Code != http.StatusOK {
		t.Fatalf("disable ok = %d %s", rec.Code, rec.Body.String())
	}
	rec = mcpManageCheck(t, s, root, `{"name":"ok"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("disabled check = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPDisabledToolsUpdateRules(t *testing.T) {
	isolateMCPManageEnv(t)
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"ext":{"command":"echo"}}}`)
	rec := mcpManageUpdate(t, s, root, `{"name":"ext","source":"claude-project","disabledTools":["echo"]}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("non-native disabledTools = %d %s", rec.Code, rec.Body.String())
	}

	writeServeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"native":{"command":"echo"}}}`)
	tooMany := make([]string, maxMCPDisabledTools+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("tool-%d", i)
	}
	body, _ := json.Marshal(map[string]any{"name": "native", "source": "createcode", "disabledTools": tooMany})
	rec = mcpManageUpdate(t, s, root, string(body), "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("too many disabledTools = %d %s", rec.Code, rec.Body.String())
	}
	body, _ = json.Marshal(map[string]any{"name": "native", "source": "createcode", "disabledTools": []string{strings.Repeat("a", 129)}})
	rec = mcpManageUpdate(t, s, root, string(body), "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("long disabled tool name = %d %s", rec.Code, rec.Body.String())
	}

	before, _ := mcp.Resolve(root).Config.Lookup("native")
	rec = mcpManageUpdate(t, s, root, `{"name":"native","source":"createcode","disabledTools":["echo"]}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("disabledTools update = %d %s", rec.Code, rec.Body.String())
	}
	after, _ := mcp.Resolve(root).Config.Lookup("native")
	if mcp.DefinitionDigest(before.Config) != mcp.DefinitionDigest(after.Config) {
		t.Fatal("disabledTools must not change the definition digest")
	}
	if len(after.Config.DisabledTools) != 1 || after.Config.DisabledTools[0] != "echo" {
		t.Fatalf("disabledTools not stored: %+v", after.Config.DisabledTools)
	}
}

func TestMCPRemoveProjectKeepsUserSecretsAndReservedNames(t *testing.T) {
	isolateMCPManageEnv(t)
	root := t.TempDir()
	s := &server{}
	for _, name := range []string{"auth", "Check", ".", ".."} {
		body := fmt.Sprintf(`{"name":%q,"url":"https://mcp.example.test/mcp"}`, name)
		if rec := mcpManagePost(t, s, root, body, "admin", "127.0.0.1:1"); rec.Code != http.StatusBadRequest {
			t.Fatalf("name %q status = %d", name, rec.Code)
		}
	}
	ref := mcp.SecretRef("docs", "header", "Authorization")
	if _, err := config.ReplaceSecretKey(ref, "sample-value"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	project := `{"servers":{"docs":{"type":"http","url":"https://mcp.example.test/mcp","secretHeaders":["Authorization"]}}}`
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := mcpManageDelete(t, s, root, "docs", mcp.SourceCreateCode, "admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("remove status = %d: %s", rec.Code, rec.Body)
	}
	secrets, err := config.LoadSecrets()
	if err != nil || secrets[ref] != "sample-value" {
		t.Fatalf("removing a project server touched the user's saved value (err %v)", err)
	}
}
