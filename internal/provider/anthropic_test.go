package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type anthropicRequestBody struct {
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
	System    string `json:"system"`
	Messages  []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"input_schema"`
	} `json:"tools"`
}

func TestAnthropicChatRequestAndResponse(t *testing.T) {
	var got anthropicRequestBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %q", r.Method)
		}
		if got := r.Header.Get("x-api-key"); got != "ak" {
			t.Errorf("x-api-key = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got != "2023-06-01" {
			t.Errorf("anthropic-version = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content-type = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"content":[{"type":"text","text":"hello "},{"type":"text","text":"world"},{"type":"tool_use","id":"tu1","name":"read","input":{"path":"a"}}],"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`)
	}))
	defer srv.Close()

	messages := []Message{
		{Role: RoleSystem, Content: "sys one"},
		{Role: "developer", Content: "sys two"},
		{Role: RoleUser, Content: "hi"},
		{Role: RoleAssistant, Content: "thinking", ToolCalls: []ToolCall{{
			ID: "tu1", Type: "function", Function: FunctionCall{Name: "read", Arguments: `{"path":"a"}`},
		}}},
		{Role: RoleTool, ToolCallID: "tu1", Name: "read", Content: "file"},
		{Role: RoleTool, ToolCallID: "tu2", Name: "read", Content: "file2"},
	}
	tools := []Tool{{Type: "function", Function: ToolFunction{
		Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
	}}}

	resp, err := NewAnthropicClient(srv.URL, "ak").Chat(context.Background(), "claude-test", messages, tools)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "claude-test" {
		t.Fatalf("model = %q", got.Model)
	}
	if got.MaxTokens != 8192 {
		t.Fatalf("max_tokens = %d", got.MaxTokens)
	}
	if got.System != "sys one\n\nsys two" {
		t.Fatalf("system = %q", got.System)
	}
	if len(got.Messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(got.Messages))
	}
	if got.Messages[0].Role != "user" || string(got.Messages[0].Content) != `"hi"` {
		t.Fatalf("messages[0] = %s %s", got.Messages[0].Role, got.Messages[0].Content)
	}
	if got.Messages[1].Role != "assistant" {
		t.Fatalf("messages[1].role = %q", got.Messages[1].Role)
	}
	var blocks []anthropicBlock
	if err := json.Unmarshal(got.Messages[1].Content, &blocks); err != nil {
		t.Fatalf("assistant blocks: %v", err)
	}
	if len(blocks) != 2 || blocks[0].Type != "text" || blocks[1].Type != "tool_use" {
		t.Fatalf("assistant blocks = %+v", blocks)
	}
	if blocks[1].ID != "tu1" || blocks[1].Name != "read" || string(blocks[1].Input) != `{"path":"a"}` {
		t.Fatalf("tool_use block = %+v", blocks[1])
	}
	if got.Messages[2].Role != "user" {
		t.Fatalf("messages[2].role = %q", got.Messages[2].Role)
	}
	var results []anthropicBlock
	if err := json.Unmarshal(got.Messages[2].Content, &results); err != nil {
		t.Fatalf("tool_result blocks: %v", err)
	}
	if len(results) != 2 || results[0].Type != "tool_result" || results[0].ToolUseID != "tu1" || results[0].Content != "file" {
		t.Fatalf("tool_result blocks = %+v", results)
	}
	if results[1].ToolUseID != "tu2" {
		t.Fatalf("second tool_result = %+v", results[1])
	}
	if len(got.Tools) != 1 || got.Tools[0].Name != "read" || got.Tools[0].Description != "read a file" {
		t.Fatalf("tools = %+v", got.Tools)
	}
	if !strings.Contains(string(got.Tools[0].InputSchema), `"path"`) {
		t.Fatalf("input_schema = %s", got.Tools[0].InputSchema)
	}

	if resp.Choices[0].Message.Content != "hello world" {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if resp.Choices[0].FinishReason != "tool_use" {
		t.Fatalf("finish_reason = %q", resp.Choices[0].FinishReason)
	}
	if len(resp.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.Choices[0].Message.ToolCalls)
	}
	if tc := resp.Choices[0].Message.ToolCalls[0]; tc.ID != "tu1" || tc.Function.Name != "read" || tc.Function.Arguments != `{"path":"a"}` {
		t.Fatalf("tool call = %+v", tc)
	}
	if resp.Usage.PromptTokens != 5 || resp.Usage.CompletionTokens != 7 || resp.Usage.TotalTokens != 12 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

func TestAnthropicInvalidToolArgumentsFallBackToEmptyObject(t *testing.T) {
	var got anthropicRequestBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"}]}`)
	}))
	defer srv.Close()

	_, err := NewAnthropicClient(srv.URL, "ak").Chat(context.Background(), "claude-test", []Message{{
		Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "t", Function: FunctionCall{Name: "read", Arguments: "not json"}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []anthropicBlock
	if err := json.Unmarshal(got.Messages[0].Content, &blocks); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || string(blocks[0].Input) != "{}" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

func TestAnthropicErrorHidesBodyAndKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"bad key sk-secret"}}`)
	}))
	defer srv.Close()

	_, err := NewAnthropicClient(srv.URL, "sk-secret").Chat(context.Background(), "claude-test", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if strings.Contains(msg, "sk-secret") || strings.Contains(msg, "bad key") {
		t.Fatalf("error leaked body: %q", msg)
	}
	if !strings.Contains(msg, "401") {
		t.Fatalf("error = %q", msg)
	}
}

func TestAnthropicEmptyContentIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"content":[]}`)
	}))
	defer srv.Close()

	if _, err := NewAnthropicClient(srv.URL, "ak").Chat(context.Background(), "claude-test", nil, nil); err == nil {
		t.Fatal("expected an error for empty content")
	}
}
