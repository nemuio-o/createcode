package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func mcpPost(t *testing.T, base, token string, payload any) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, base, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode response %q: %v", string(raw), err)
		}
	}
	return resp.StatusCode, out
}

func rpcErrorCode(out map[string]any) int {
	errValue, ok := out["error"].(map[string]any)
	if !ok {
		return 0
	}
	code, _ := errValue["code"].(float64)
	return int(code)
}

func TestMCPPublishResourcesAndPrompts(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "admin-token"
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "MCP demo", dir, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(context.Background(), sessionID, []provider.Message{{Role: provider.RoleUser, Content: "hello"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("workspace note"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(dir, ".createcode", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\ndescription: Demo skill\n---\nReview $ARGUMENTS"), 0o644); err != nil {
		t.Fatal(err)
	}
	templateDir := filepath.Join(dir, ".createcode", "templates")
	if err := os.MkdirAll(templateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templateDir, "task.md"), []byte("Do {{thing}}."), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/mcp?cwd=" + url.QueryEscape(dir)

	status, init := mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2024-11-05"},
	})
	if status != http.StatusOK || rpcErrorCode(init) != 0 {
		t.Fatalf("initialize = %d %v", status, init)
	}

	status, list := mcpPost(t, base, "read-token", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "resources/list"})
	if status != http.StatusOK || rpcErrorCode(list) != 0 {
		t.Fatalf("resources/list = %d %v", status, list)
	}
	resources, _ := list["result"].(map[string]any)["resources"].([]any)
	foundSession := false
	for _, item := range resources {
		switch item.(map[string]any)["uri"] {
		case "createcode://sessions/" + sessionID:
			foundSession = true
		}
	}
	if !foundSession {
		t.Fatalf("session resource missing: %v", resources)
	}

	for _, uri := range []string{"createcode://agents", "createcode://models", "createcode://sessions/" + sessionID, "createcode://sessions/" + sessionID + "/messages"} {
		status, read := mcpPost(t, base, "read-token", map[string]any{
			"jsonrpc": "2.0", "id": 3, "method": "resources/read", "params": map[string]any{"uri": uri},
		})
		if status != http.StatusOK || rpcErrorCode(read) != 0 {
			t.Fatalf("read %s = %d %v", uri, status, read)
		}
		contents, _ := read["result"].(map[string]any)["contents"].([]any)
		if len(contents) != 1 || contents[0].(map[string]any)["text"] == "" {
			t.Fatalf("contents for %s = %v", uri, contents)
		}
	}

	status, fileRead := mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "resources/read", "params": map[string]any{"uri": "createcode://files/notes.txt"},
	})
	if status != http.StatusOK || rpcErrorCode(fileRead) != 0 {
		t.Fatalf("file read = %d %v", status, fileRead)
	}
	contents := fileRead["result"].(map[string]any)["contents"].([]any)
	if contents[0].(map[string]any)["text"] != "workspace note" {
		t.Fatalf("file text = %v", contents[0])
	}

	status, denied := mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "resources/read", "params": map[string]any{"uri": "createcode://files/../secret"},
	})
	if status != http.StatusOK || rpcErrorCode(denied) != -32602 {
		t.Fatalf("traversal = %d %v", status, denied)
	}

	status, prompts := mcpPost(t, base, "read-token", map[string]any{"jsonrpc": "2.0", "id": 6, "method": "prompts/list"})
	if status != http.StatusOK || rpcErrorCode(prompts) != 0 {
		t.Fatalf("prompts/list = %d %v", status, prompts)
	}
	names := map[string]bool{}
	for _, item := range prompts["result"].(map[string]any)["prompts"].([]any) {
		names[item.(map[string]any)["name"].(string)] = true
	}
	if !names["skill:demo"] || !names["template:task"] {
		t.Fatalf("prompt names = %v", names)
	}

	status, got := mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "prompts/get",
		"params": map[string]any{"name": "skill:demo", "arguments": map[string]string{"arguments": "the diff"}},
	})
	if status != http.StatusOK || rpcErrorCode(got) != 0 {
		t.Fatalf("prompts/get = %d %v", status, got)
	}
	message := got["result"].(map[string]any)["messages"].([]any)[0].(map[string]any)
	if message["content"].(map[string]any)["text"] != "Review the diff" {
		t.Fatalf("prompt text = %v", message)
	}

	status, got = mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 8, "method": "prompts/get",
		"params": map[string]any{"name": "template:task", "arguments": map[string]string{"thing": "the work"}},
	})
	if status != http.StatusOK || rpcErrorCode(got) != 0 {
		t.Fatalf("template prompt = %d %v", status, got)
	}
	message = got["result"].(map[string]any)["messages"].([]any)[0].(map[string]any)
	if message["content"].(map[string]any)["text"] != "Do the work." {
		t.Fatalf("template text = %v", message)
	}

	status, unknown := mcpPost(t, base, "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "resources/read", "params": map[string]any{"uri": "createcode://sessions/ses_missing"},
	})
	if status != http.StatusOK || rpcErrorCode(unknown) != -32602 {
		t.Fatalf("unknown session = %d %v", status, unknown)
	}
}

func TestMCPPublishRequiresReadableToken(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "admin-token"
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)

	status, _ := mcpPost(t, ts.URL+"/mcp", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if status != http.StatusUnauthorized {
		t.Fatalf("tokenless /mcp = %d", status)
	}

	status, resp := mcpPost(t, ts.URL+"/mcp", "admin-token", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "initialize"})
	if status != http.StatusOK || rpcErrorCode(resp) != 0 {
		t.Fatalf("admin /mcp = %d %v", status, resp)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tools", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools endpoint = %d", rec.Code)
	}
}

func TestMCPPublishAuthorizationBoundaries(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "admin-token"
	ctx := context.Background()
	for subject, secret := range map[string]string{"reader": "read-token", "writer": "write-token", "other": "other-token"} {
		scopes := "read"
		if subject == "writer" {
			scopes = "write"
		}
		if err := s.st.SeedAPIToken(ctx, subject, scopes, hashToken(secret)); err != nil {
			t.Fatal(err)
		}
	}
	temp, err := s.st.CreateTemporarySession(ctx, hashToken("op-temp"), hashToken("req-temp"), s.tempWorkspaceRoot, "Temp", "m1", "reader")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, temp.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp.CWD, "secret.txt"), []byte("owned"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)

	readFile := func(token, sessionID string) map[string]any {
		link := ts.URL + "/mcp?cwd=" + url.QueryEscape(temp.CWD)
		if sessionID != "" {
			link += "&sessionID=" + url.QueryEscape(sessionID)
		}
		_, out := mcpPost(t, link, token, map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": map[string]any{"uri": "createcode://files/secret.txt"},
		})
		return out
	}
	if out := readFile("read-token", ""); rpcErrorCode(out) != -32602 {
		t.Fatalf("file read without session = %v", out)
	}
	if out := readFile("other-token", temp.ID); rpcErrorCode(out) != -32602 {
		t.Fatalf("file read as other subject = %v", out)
	}
	if out := readFile("read-token", temp.ID); rpcErrorCode(out) != 0 {
		t.Fatalf("owner file read = %v", out)
	}

	base := ts.URL + "/mcp?cwd=" + url.QueryEscape(temp.CWD) + "&sessionID=" + url.QueryEscape(temp.ID)
	if _, out := mcpPost(t, base, "other-token", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "resources/read", "params": map[string]any{"uri": "createcode://agents"},
	}); rpcErrorCode(out) != -32602 {
		t.Fatalf("agents as other subject = %v", out)
	}
	if _, out := mcpPost(t, base, "read-token", map[string]any{"jsonrpc": "2.0", "id": 3, "method": "prompts/list"}); rpcErrorCode(out) != 0 {
		t.Fatalf("owner prompts/list = %v", out)
	}
	noSession := ts.URL + "/mcp?cwd=" + url.QueryEscape(temp.CWD)
	if _, out := mcpPost(t, noSession, "read-token", map[string]any{"jsonrpc": "2.0", "id": 4, "method": "prompts/list"}); rpcErrorCode(out) != -32602 {
		t.Fatalf("prompts without session = %v", out)
	}

	if _, out := mcpPost(t, ts.URL+"/mcp", "other-token", map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "resources/read", "params": map[string]any{"uri": "createcode://sessions/" + temp.ID},
	}); rpcErrorCode(out) != -32602 {
		t.Fatalf("foreign session resource = %v", out)
	}
	if _, out := mcpPost(t, ts.URL+"/mcp", "read-token", map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "resources/read", "params": map[string]any{"uri": "createcode://sessions/" + temp.ID},
	}); rpcErrorCode(out) != 0 {
		t.Fatalf("owner session resource = %v", out)
	}

	if status, _ := mcpPost(t, ts.URL+"/mcp", "write-token", map[string]any{"jsonrpc": "2.0", "id": 7, "method": "initialize"}); status != http.StatusForbidden {
		t.Fatalf("write-only token /mcp = %d", status)
	}
}

func TestMCPPublishDeniesDatabaseBackup(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "admin-token"
	ctx := context.Background()
	if err := s.st.SeedAPIToken(ctx, "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	stored, err := session.Open(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := stored.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "copy.db"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/mcp?cwd=" + url.QueryEscape(dir)
	read := func(token string) map[string]any {
		_, out := mcpPost(t, base, token, map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": map[string]any{"uri": "createcode://files/copy.db"},
		})
		return out
	}
	if out := read("read-token"); rpcErrorCode(out) != -32602 {
		t.Fatalf("backup as reader = %v", out)
	}
	if out := read("admin-token"); rpcErrorCode(out) != 0 {
		t.Fatalf("backup as admin = %v", out)
	}
}
