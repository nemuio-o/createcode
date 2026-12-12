package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakePublisher struct {
	sessions []Resource
	agents   any
	models   any
	session  any
	messages any
	files    map[string]string
	prompts  []Prompt
	fileHits []string
}

func (f *fakePublisher) Sessions(context.Context) ([]Resource, error) {
	return f.sessions, nil
}

func (f *fakePublisher) Agents(context.Context) (any, error) {
	if f.agents == nil {
		return map[string]any{"items": []any{}}, nil
	}
	return f.agents, nil
}

func (f *fakePublisher) Models(context.Context) (any, error) {
	if f.models == nil {
		return map[string]any{"items": []any{}}, nil
	}
	return f.models, nil
}

func (f *fakePublisher) Session(_ context.Context, id string) (any, error) {
	if f.session == nil || id != "ses_known" {
		return nil, ErrResourceNotFound
	}
	return f.session, nil
}

func (f *fakePublisher) Messages(_ context.Context, id string) (any, error) {
	if f.messages == nil || id != "ses_known" {
		return nil, ErrResourceNotFound
	}
	return f.messages, nil
}

func (f *fakePublisher) File(_ context.Context, rel string) ([]byte, error) {
	f.fileHits = append(f.fileHits, rel)
	body, ok := f.files[rel]
	if !ok {
		return nil, ErrResourceNotFound
	}
	return []byte(body), nil
}

func (f *fakePublisher) Prompts(context.Context) ([]Prompt, error) {
	return f.prompts, nil
}

type rpcResult struct {
	Result map[string]any
	Code   int
	Status int
}

func callRPC(t *testing.T, handler http.Handler, method string, params any) rpcResult {
	t.Helper()
	payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		payload["params"] = params
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body))))
	var out struct {
		Result map[string]any `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v (%s)", method, err, rec.Body.String())
		}
	}
	res := rpcResult{Result: out.Result, Status: rec.Code}
	if out.Error != nil {
		res.Code = out.Error.Code
	}
	return res
}

func newTestRPCServer(pub Publisher) *RPCServer {
	return &RPCServer{Publisher: pub, Version: "test"}
}

func TestRPCServerInitialize(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})
	got := callRPC(t, srv, "initialize", map[string]any{"protocolVersion": "2024-11-05"})
	if got.Code != 0 {
		t.Fatalf("initialize error = %d", got.Code)
	}
	if got.Result["protocolVersion"] != "2024-11-05" {
		t.Fatalf("protocolVersion = %v", got.Result["protocolVersion"])
	}
	caps, ok := got.Result["capabilities"].(map[string]any)
	if !ok || caps["resources"] == nil || caps["prompts"] == nil {
		t.Fatalf("capabilities = %v", got.Result["capabilities"])
	}
	info, ok := got.Result["serverInfo"].(map[string]any)
	if !ok || info["name"] != "createcode" || info["version"] != "test" {
		t.Fatalf("serverInfo = %v", got.Result["serverInfo"])
	}
}

func TestRPCServerResourcesListAndRead(t *testing.T) {
	pub := &fakePublisher{
		sessions: []Resource{{URI: "createcode://sessions/ses_known", Name: "Demo", MIMEType: "application/json"}},
		agents:   map[string]any{"items": []any{map[string]any{"name": "reviewer"}}},
		models:   map[string]any{"items": []any{map[string]any{"id": "m1"}}},
		session:  map[string]any{"id": "ses_known", "title": "Demo"},
		messages: map[string]any{"session": "ses_known", "items": []any{}},
		files:    map[string]string{"notes/readme.txt": "hello", "raw.bin": "\xff\xfe"},
	}
	srv := newTestRPCServer(pub)

	list := callRPC(t, srv, "resources/list", nil)
	if list.Code != 0 {
		t.Fatalf("resources/list error = %d", list.Code)
	}
	items, _ := list.Result["resources"].([]any)
	if len(items) != 3 {
		t.Fatalf("resources = %v", list.Result["resources"])
	}

	for _, uri := range []string{URIAgents, URIModels, "createcode://sessions/ses_known", "createcode://sessions/ses_known/messages"} {
		read := callRPC(t, srv, "resources/read", map[string]any{"uri": uri})
		if read.Code != 0 {
			t.Fatalf("resources/read %s error = %d", uri, read.Code)
		}
		contents, _ := read.Result["contents"].([]any)
		if len(contents) != 1 {
			t.Fatalf("contents for %s = %v", uri, read.Result["contents"])
		}
		content := contents[0].(map[string]any)
		if content["uri"] != uri || content["mimeType"] != "application/json" || content["text"] == "" {
			t.Fatalf("content for %s = %v", uri, content)
		}
	}

	read := callRPC(t, srv, "resources/read", map[string]any{"uri": "createcode://files/notes/readme.txt"})
	if read.Code != 0 {
		t.Fatalf("file read error = %d", read.Code)
	}
	contents := read.Result["contents"].([]any)
	content := contents[0].(map[string]any)
	if content["text"] != "hello" || content["mimeType"] != "text/plain; charset=utf-8" {
		t.Fatalf("file content = %v", content)
	}
	if len(pub.fileHits) != 1 || pub.fileHits[0] != "notes/readme.txt" {
		t.Fatalf("file hits = %v", pub.fileHits)
	}

	read = callRPC(t, srv, "resources/read", map[string]any{"uri": "createcode://files/raw.bin"})
	if read.Code != 0 {
		t.Fatalf("binary read error = %d", read.Code)
	}
	contents = read.Result["contents"].([]any)
	content = contents[0].(map[string]any)
	if content["blob"] != "//4=" || content["mimeType"] != "application/octet-stream" {
		t.Fatalf("binary content = %v", content)
	}
	if _, hasText := content["text"]; hasText {
		t.Fatalf("binary content must not use text: %v", content)
	}
}

func TestRPCServerTemplates(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})
	got := callRPC(t, srv, "resources/templates/list", nil)
	if got.Code != 0 {
		t.Fatalf("templates error = %d", got.Code)
	}
	templates, _ := got.Result["resourceTemplates"].([]any)
	if len(templates) != 3 {
		t.Fatalf("templates = %v", got.Result["resourceTemplates"])
	}
	seen := map[string]bool{}
	for _, item := range templates {
		seen[item.(map[string]any)["uriTemplate"].(string)] = true
	}
	for _, want := range []string{"createcode://sessions/{id}", "createcode://sessions/{id}/messages", "createcode://files/{path}"} {
		if !seen[want] {
			t.Fatalf("missing template %q in %v", want, seen)
		}
	}
}

func TestRPCServerUnknownURI(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})
	for _, uri := range []string{
		"createcode://unknown",
		"createcode://sessions/ses_missing",
		"createcode://sessions/ses_missing/messages",
		"createcode://files/missing.txt",
		"https://example.test/agents",
		"createcode://agents/extra",
	} {
		got := callRPC(t, srv, "resources/read", map[string]any{"uri": uri})
		if got.Code != -32602 {
			t.Fatalf("%s code = %d, want -32602", uri, got.Code)
		}
	}
}

func TestRPCServerRejectsPathTraversal(t *testing.T) {
	pub := &fakePublisher{files: map[string]string{"ok.txt": "ok"}}
	srv := newTestRPCServer(pub)
	for _, uri := range []string{
		"createcode://files/../secret",
		"createcode://files/%2e%2e/secret",
		"createcode://files/a/../../secret",
		"createcode://files/C:/Windows/secret",
		"createcode://files//server/share",
		"createcode://files/..",
		"createcode://files/.",
	} {
		got := callRPC(t, srv, "resources/read", map[string]any{"uri": uri})
		if got.Code != -32602 {
			t.Fatalf("%s code = %d, want -32602", uri, got.Code)
		}
	}
	if len(pub.fileHits) != 0 {
		t.Fatalf("publisher saw unsafe paths: %v", pub.fileHits)
	}
}

func TestRPCServerPrompts(t *testing.T) {
	pub := &fakePublisher{prompts: []Prompt{{
		Name:        "skill:demo",
		Description: "Demo skill",
		Arguments:   []PromptArgument{{Name: "arguments", Description: "value for $ARGUMENTS"}},
		Render: func(arguments map[string]string) string {
			return "rendered:" + arguments["arguments"]
		},
	}}}
	srv := newTestRPCServer(pub)

	list := callRPC(t, srv, "prompts/list", nil)
	if list.Code != 0 {
		t.Fatalf("prompts/list error = %d", list.Code)
	}
	prompts, _ := list.Result["prompts"].([]any)
	if len(prompts) != 1 || prompts[0].(map[string]any)["name"] != "skill:demo" {
		t.Fatalf("prompts = %v", list.Result["prompts"])
	}

	got := callRPC(t, srv, "prompts/get", map[string]any{
		"name":      "skill:demo",
		"arguments": map[string]string{"arguments": "x"},
	})
	if got.Code != 0 {
		t.Fatalf("prompts/get error = %d", got.Code)
	}
	messages, _ := got.Result["messages"].([]any)
	content := messages[0].(map[string]any)["content"].(map[string]any)
	if content["text"] != "rendered:x" {
		t.Fatalf("prompt text = %v", content["text"])
	}

	unknown := callRPC(t, srv, "prompts/get", map[string]any{"name": "skill:missing"})
	if unknown.Code != -32602 {
		t.Fatalf("unknown prompt code = %d, want -32602", unknown.Code)
	}
}

func TestRPCServerEmptyLists(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})
	list := callRPC(t, srv, "resources/list", nil)
	resources, ok := list.Result["resources"].([]any)
	if !ok || len(resources) != 2 {
		t.Fatalf("resources = %v (ok=%t)", list.Result["resources"], ok)
	}
	promptList := callRPC(t, srv, "prompts/list", nil)
	prompts, ok := promptList.Result["prompts"].([]any)
	if !ok || len(prompts) != 0 {
		t.Fatalf("prompts = %v (ok=%t)", promptList.Result["prompts"], ok)
	}
}

func TestRPCServerProtocolErrors(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})

	unknown := callRPC(t, srv, "tools/list", nil)
	if unknown.Code != -32601 {
		t.Fatalf("unknown method code = %d", unknown.Code)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{")))
	var parseErr struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parseErr); err != nil || parseErr.Error.Code != -32700 {
		t.Fatalf("parse error = %d (%v)", parseErr.Error.Code, err)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":""}`)))
	var invalid struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &invalid); err != nil || invalid.Error.Code != -32600 {
		t.Fatalf("invalid request = %d (%v)", invalid.Error.Code, err)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)))
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification = %d body=%q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d", rec.Code)
	}
}

func TestRPCServerBatch(t *testing.T) {
	srv := newTestRPCServer(&fakePublisher{})

	rec := httptest.NewRecorder()
	batch := `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(batch)))
	var responses []struct {
		ID     any `json:"id"`
		Result any `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &responses); err != nil {
		t.Fatalf("decode batch: %v (%s)", err, rec.Body.String())
	}
	if len(responses) != 2 {
		t.Fatalf("batch responses = %d (%s)", len(responses), rec.Body.String())
	}
	if responses[0].ID != float64(1) || responses[0].Result == nil {
		t.Fatalf("first response = %+v", responses[0])
	}
	if responses[1].ID != float64(2) || responses[1].Error == nil || responses[1].Error.Code != -32601 {
		t.Fatalf("second response = %+v", responses[1])
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`[{"jsonrpc":"2.0","method":"notifications/initialized"}]`)))
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification batch = %d body=%q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`[]`)))
	var empty struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil || empty.Error.Code != -32600 {
		t.Fatalf("empty batch = %d (%v)", empty.Error.Code, err)
	}
}

func TestCleanRelativePath(t *testing.T) {
	valid := map[string]string{
		"a.txt":          "a.txt",
		"dir/a.txt":      "dir/a.txt",
		"dir//a.txt":     "dir/a.txt",
		"dir/./a.txt":    "dir/a.txt",
		`dir\windows.md`: "dir/windows.md",
	}
	for in, want := range valid {
		got, ok := CleanRelativePath(in)
		if !ok || got != want {
			t.Fatalf("CleanRelativePath(%q) = %q, %t; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", ".", "..", "../a", "a/../../b", "/abs", "C:/abs", "//server/share", "a\x00b"} {
		if got, ok := CleanRelativePath(in); ok {
			t.Fatalf("CleanRelativePath(%q) = %q, true; want rejected", in, got)
		}
	}
}
