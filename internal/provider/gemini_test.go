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

type geminiRequestBody struct {
	SystemInstruction *struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"systemInstruction"`
	Contents []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text         string `json:"text"`
			FunctionCall *struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"args"`
			} `json:"functionCall"`
			FunctionResponse *struct {
				Name     string         `json:"name"`
				Response map[string]any `json:"response"`
			} `json:"functionResponse"`
		} `json:"parts"`
	} `json:"contents"`
	Tools []struct {
		FunctionDeclarations []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"functionDeclarations"`
	} `json:"tools"`
}

func TestGeminiChatRequestAndResponse(t *testing.T) {
	var got geminiRequestBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.5-pro:generateContent" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("key"); got != "gk" {
			t.Errorf("key = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content-type = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"answer "},{"functionCall":{"name":"read","args":{"path":"a"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4,"totalTokenCount":7}}`)
	}))
	defer srv.Close()

	messages := []Message{
		{Role: RoleSystem, Content: "sys"},
		{Role: RoleUser, Content: "hi"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Function: FunctionCall{Name: "read", Arguments: `{"path":"a"}`}}}},
		{Role: RoleTool, ToolCallID: "c1", Name: "read", Content: "file"},
	}
	tools := []Tool{{Type: "function", Function: ToolFunction{
		Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object"}`),
	}}}

	resp, err := NewGeminiClient(srv.URL, "gk").Chat(context.Background(), "gemini-2.5-pro", messages, tools)
	if err != nil {
		t.Fatal(err)
	}
	if got.SystemInstruction == nil || len(got.SystemInstruction.Parts) != 1 || got.SystemInstruction.Parts[0].Text != "sys" {
		t.Fatalf("systemInstruction = %+v", got.SystemInstruction)
	}
	if len(got.Contents) != 3 {
		t.Fatalf("contents = %d", len(got.Contents))
	}
	if got.Contents[0].Role != "user" || got.Contents[0].Parts[0].Text != "hi" {
		t.Fatalf("contents[0] = %+v", got.Contents[0])
	}
	if got.Contents[1].Role != "model" || got.Contents[1].Parts[0].FunctionCall == nil || got.Contents[1].Parts[0].FunctionCall.Name != "read" {
		t.Fatalf("contents[1] = %+v", got.Contents[1])
	}
	if string(got.Contents[1].Parts[0].FunctionCall.Args) != `{"path":"a"}` {
		t.Fatalf("functionCall.args = %s", got.Contents[1].Parts[0].FunctionCall.Args)
	}
	if got.Contents[2].Role != "user" || got.Contents[2].Parts[0].FunctionResponse == nil {
		t.Fatalf("contents[2] = %+v", got.Contents[2])
	}
	fr := got.Contents[2].Parts[0].FunctionResponse
	if fr.Name != "read" || fr.Response["content"] != "file" {
		t.Fatalf("functionResponse = %+v", fr)
	}
	if len(got.Tools) != 1 || len(got.Tools[0].FunctionDeclarations) != 1 {
		t.Fatalf("tools = %+v", got.Tools)
	}
	if d := got.Tools[0].FunctionDeclarations[0]; d.Name != "read" || d.Description != "read a file" || string(d.Parameters) != `{"type":"object"}` {
		t.Fatalf("declaration = %+v", d)
	}

	if resp.Choices[0].Message.Content != "answer " {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if resp.Choices[0].FinishReason != "STOP" {
		t.Fatalf("finish reason = %q", resp.Choices[0].FinishReason)
	}
	if len(resp.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.Choices[0].Message.ToolCalls)
	}
	if tc := resp.Choices[0].Message.ToolCalls[0]; tc.Function.Name != "read" || tc.Function.Arguments != `{"path":"a"}` {
		t.Fatalf("tool call = %+v", tc)
	}
	if resp.Usage.PromptTokens != 3 || resp.Usage.CompletionTokens != 4 || resp.Usage.TotalTokens != 7 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

func TestGeminiErrorHidesBodyAndKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"message":"bad key gk-secret"}}`)
	}))
	defer srv.Close()

	_, err := NewGeminiClient(srv.URL, "gk-secret").Chat(context.Background(), "gemini-2.5-pro", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if strings.Contains(msg, "gk-secret") || strings.Contains(msg, "bad key") {
		t.Fatalf("error leaked body: %q", msg)
	}
	if !strings.Contains(msg, "403") {
		t.Fatalf("error = %q", msg)
	}
}

func TestGeminiEmptyContentIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"candidates":[{"content":{"parts":[]}}]}`)
	}))
	defer srv.Close()

	if _, err := NewGeminiClient(srv.URL, "gk").Chat(context.Background(), "gemini-2.5-pro", nil, nil); err == nil {
		t.Fatal("expected an error for empty content")
	}
}
